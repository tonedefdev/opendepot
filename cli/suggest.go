package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"text/tabwriter"
)

const (
	maxSuggestTaskBytes     = 2048
	maxSuggestResponseBytes = 1 << 20
	suggestKindAny          = "any"
)

var validSuggestKinds = map[string]bool{
	"skill":        true,
	"agent":        true,
	"mcpserver":    true,
	suggestKindAny: true,
}

type suggestOptions struct {
	kind     string
	registry string
	json     bool
}

type suggestRequest struct {
	Task string `json:"task"`
	Kind string `json:"kind"`
}

type suggestItem struct {
	Kind          string  `json:"kind"`
	Namespace     string  `json:"namespace"`
	Name          string  `json:"name"`
	LatestVersion string  `json:"latestVersion,omitempty"`
	Description   string  `json:"description,omitempty"`
	Fits          float64 `json:"fits"`
	Reason        string  `json:"reason,omitempty"`
}

type suggestResponse struct {
	Model            string        `json:"model"`
	NamedProbability float64       `json:"namedProbability"`
	Suggestions      []suggestItem `json:"suggestions"`
}

type suggestAPIError struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}

// suggest asks the registry to rank skills, agents, and MCP servers against task. The task is sent only in the JSON
// body, never in the URL.
func (a *app) suggest(ctx context.Context, task string, opts suggestOptions) error {
	task = strings.TrimSpace(task)
	if task == "" {
		return fmt.Errorf("suggest: a task description is required")
	}

	if len(task) > maxSuggestTaskBytes {
		return fmt.Errorf("suggest: task must be at most %d bytes", maxSuggestTaskBytes)
	}

	kind := opts.kind
	if kind == "" {
		kind = suggestKindAny
	}

	if !validSuggestKinds[kind] {
		return fmt.Errorf("suggest: invalid --kind %q: use skill, agent, mcpserver, or any", kind)
	}

	proj, err := loadOptionalProject(a.path(configFileName))
	if err != nil {
		return err
	}

	host, err := resolveListRegistry(opts.registry, proj)
	if err != nil {
		return err
	}

	reg, err := a.newRegistries().get(ctx, host)
	if err != nil {
		return err
	}

	u, err := reg.resolve("suggest")
	if err != nil {
		return err
	}

	resp, err := a.postSuggest(ctx, u, host, suggestRequest{Task: task, Kind: kind})
	if err != nil {
		return err
	}

	if opts.json {
		enc := json.NewEncoder(a.out)
		enc.SetIndent("", "  ")
		return enc.Encode(resp)
	}

	a.printSuggestions(resp)
	return nil
}

func (a *app) postSuggest(ctx context.Context, rawURL, host string, body suggestRequest) (suggestResponse, error) {
	var out suggestResponse
	payload, err := json.Marshal(body)
	if err != nil {
		return out, fmt.Errorf("suggest: encode request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(payload))
	if err != nil {
		return out, fmt.Errorf("suggest: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if req.URL.Host == host {
		if token := a.token(host); token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
	}

	res, err := a.httpClient.Do(req)
	if err != nil {
		return out, fmt.Errorf("suggest %s: %w", host, err)
	}

	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxSuggestResponseBytes))
	if err != nil {
		return out, fmt.Errorf("suggest %s: read response: %w", host, err)
	}

	if res.StatusCode != http.StatusOK {
		var apiErr suggestAPIError
		if json.Unmarshal(raw, &apiErr) == nil && apiErr.Error != "" {
			return out, fmt.Errorf("suggest %s: %s: %s", host, apiErr.Error, apiErr.Message)
		}

		return out, fmt.Errorf("suggest %s: %w", host, &httpStatusError{url: rawURL, status: res.Status, code: res.StatusCode})
	}

	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("suggest %s: decode response: %w", host, err)
	}

	return out, nil
}

func (a *app) printSuggestions(resp suggestResponse) {
	if len(resp.Suggestions) == 0 {
		fmt.Fprintln(a.out, "no matching skills, agents, or MCP servers found")
		return
	}

	tw := tabwriter.NewWriter(a.out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "KIND\tNAME\tVERSION\tFITS\tREASON")
	for _, s := range resp.Suggestions {
		fmt.Fprintf(tw, "%s\t%s/%s\t%s\t%.2f\t%s\n",
			sanitizeText(s.Kind),
			sanitizeText(s.Namespace),
			sanitizeText(s.Name),
			sanitizeText(s.LatestVersion),
			s.Fits,
			sanitizeText(s.Reason),
		)
	}

	tw.Flush()
}
