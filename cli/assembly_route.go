package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"
	"github.com/tonedefdev/opendepot/pkg/agentassembly"
)

const (
	routeExitAllow = 0
	routeExitDeny  = 2
	routeExitError = 1

	defaultRouteState   = ".opendepot/assembly-state.json"
	maxRouteSummary     = 4 << 10
	routeJevTimeout     = 3 * time.Second
	maxRouteStateBytes  = 1 << 20
	maxRouteHandoffBody = 1 << 20
	routeFormatText     = "text"
	routeFormatCopilot  = "copilot-hook"
	routeFormatClaude   = "claude-hook"
	routeFormatGrok     = "grok-hook"
	routeJevStopCode    = "jev_stop"
)

type routeOptions struct {
	assembly    string
	from        string
	to          string
	link        string
	state       string
	jev         bool
	registry    string
	summaryFile string
	format      string
	digest      string
}

type routeHandoffRequest struct {
	AssemblyDigest string                 `json:"assemblyDigest"`
	Graph          agentassembly.Document `json:"graph"`
	From           string                 `json:"from"`
	To             string                 `json:"to"`
	LinkID         string                 `json:"linkId"`
	Iteration      int                    `json:"iteration"`
	Summary        string                 `json:"summary,omitempty"`
}

type routeHandoffResponse struct {
	Proceed            bool    `json:"proceed"`
	Probability        float64 `json:"probability"`
	RecommendedContext string  `json:"recommendedContext"`
	Model              string  `json:"model"`
	Fallback           bool    `json:"fallback"`
	Code               string  `json:"code,omitempty"`
	Reason             string  `json:"reason,omitempty"`
}

// assemblyRouteCommand returns the `assembly route` hook. The hook exits with the code from runAssemblyRoute, so
// deny decisions reach the calling platform as exit status 2 while usage and operational errors stay at 1.
func assemblyRouteCommand(a *app) *cobra.Command {
	var opts routeOptions
	cmd := &cobra.Command{
		Use:   "route",
		Short: "Check a hand-off between assembly nodes; text exits 2 to deny, hook formats print JSON and exit 0; 1 is an error",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			code, err := a.runAssemblyRoute(cmd.Context(), opts)
			if err != nil {
				return err
			}

			if code != routeExitAllow {
				a.exit(code)
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&opts.assembly, "assembly", "", "path to the assembly.json file (required)")
	cmd.Flags().StringVar(&opts.from, "from", "", "id of the node handing off work (required)")
	cmd.Flags().StringVar(&opts.to, "to", "", "id of the node receiving work (required)")
	cmd.Flags().StringVar(&opts.link, "link", "", "id of the link to route through; defaults to any link from --from to --to")
	cmd.Flags().StringVar(&opts.state, "state", defaultRouteState, "path to the retry counter state file")
	cmd.Flags().BoolVar(&opts.jev, "jev", false, "ask the registry for a live stop-retrying decision; unreachable registries fall back to the saved decision")
	cmd.Flags().StringVar(&opts.registry, "registry", "", "registry host for --jev; defaults to the project registry")
	cmd.Flags().StringVar(&opts.summaryFile, "summary-file", "", "file with a hand-off summary sent with --jev (first 4 KiB only)")
	cmd.Flags().StringVar(&opts.format, "format", routeFormatText, "deny output: text (stderr), copilot-hook, claude-hook, or grok-hook (JSON on stdout)")
	cmd.Flags().StringVar(&opts.digest, "digest", "", "assembly digest recorded at apply; a different digest denies with reason digest_mismatch; empty skips the check for text and denies for hook formats")

	for _, f := range []string{"assembly", "from", "to"} {
		_ = cmd.MarkFlagRequired(f)
	}

	return cmd
}

// runAssemblyRoute evaluates one hand-off and returns the exit code. A non-nil error means the check could not run
// and the caller should exit 1.
func (a *app) runAssemblyRoute(ctx context.Context, opts routeOptions) (int, error) {
	switch opts.format {
	case routeFormatText, routeFormatCopilot, routeFormatClaude, routeFormatGrok:
	default:
		return routeExitError, fmt.Errorf("assembly route: unknown --format %q", opts.format)
	}

	raw, err := os.ReadFile(opts.assembly)
	if err != nil {
		return routeExitError, fmt.Errorf("assembly route: read assembly: %w", err)
	}

	var m agentassembly.AssemblyManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return routeExitError, fmt.Errorf("assembly route: parse assembly: %w", err)
	}

	if opts.format != routeFormatText && opts.digest == "" {
		return a.routeDeny(opts.format, "the digest is missing; pass --digest from apply", agentassembly.RouteCodeDigestMismatch)
	}

	if opts.digest != "" && opts.digest != m.Digest {
		return a.routeDeny(opts.format, "assembly.json changed after apply; re-apply to refresh the hook", agentassembly.RouteCodeDigestMismatch)
	}

	state, err := loadRouteState(opts.state)
	if err != nil {
		return routeExitError, err
	}

	req := agentassembly.RouteRequest{From: opts.from, To: opts.to, LinkID: opts.link}
	decision := agentassembly.Route(m, req, state)
	if !decision.Allowed {
		return a.routeDeny(opts.format, decision.Reason, decision.Code)
	}

	if opts.jev {
		stop, reason, err := a.routeJev(ctx, opts, m, decision)
		if err != nil {
			return routeExitError, err
		}

		if stop {
			return a.routeDeny(opts.format, reason, routeJevStopCode)
		}
	}

	if decision.LinkType == agentassembly.LinkRetry {
		if err := saveRouteState(opts.state, state.Apply(decision)); err != nil {
			return routeExitError, err
		}
	}

	return routeExitAllow, nil
}

// routeDeny writes the reason in the requested format and returns the deny exit code.
func (a *app) routeDeny(format, reason, code string) (int, error) {
	switch format {
	case routeFormatCopilot:
		enc := json.NewEncoder(a.out)
		if err := enc.Encode(map[string]string{
			"permissionDecision":       "deny",
			"permissionDecisionReason": reason,
		}); err != nil {
			return routeExitError, err
		}
	case routeFormatClaude:
		enc := json.NewEncoder(a.out)
		if err := enc.Encode(map[string]any{
			"hookSpecificOutput": map[string]string{
				"hookEventName":            "PreToolUse",
				"permissionDecision":       "deny",
				"permissionDecisionReason": reason,
			},
		}); err != nil {
			return routeExitError, err
		}
	case routeFormatGrok:
		enc := json.NewEncoder(a.out)
		if err := enc.Encode(map[string]string{"decision": "deny", "reason": reason}); err != nil {
			return routeExitError, err
		}
	default:
		fmt.Fprintf(a.errOut, "deny (%s): %s\n", code, reason)
	}

	return routeExitDeny, nil
}

// routeJev asks the registry for a live decision with a short timeout. It returns stop=true only when the registry
// says to stop retrying. Any failure to reach the registry leaves the saved decision in place, so the deterministic
// allow stands.
func (a *app) routeJev(ctx context.Context, opts routeOptions, m agentassembly.AssemblyManifest, d agentassembly.RouteDecision) (bool, string, error) {
	summary, err := readRouteSummary(opts.summaryFile)
	if err != nil {
		return false, "", err
	}

	proj, err := loadOptionalProject(a.path(configFileName))
	if err != nil {
		return false, "", err
	}

	host, err := resolveListRegistry(opts.registry, proj)
	if err != nil {
		return false, "", nil
	}

	jctx, cancel := context.WithTimeout(ctx, routeJevTimeout)
	defer cancel()

	resp, err := a.postHandoff(jctx, host, routeHandoffRequest{
		AssemblyDigest: m.Digest,
		Graph:          m.Graph,
		From:           opts.from,
		To:             opts.to,
		LinkID:         d.LinkID,
		Iteration:      d.Iteration,
		Summary:        summary,
	})
	if err != nil {
		return false, "", nil
	}

	if resp.Proceed {
		return false, "", nil
	}

	reason := resp.Reason
	if reason == "" {
		reason = "Jev recommends stopping retries on this link"
	}

	return true, reason, nil
}

func (a *app) postHandoff(ctx context.Context, host string, body routeHandoffRequest) (routeHandoffResponse, error) {
	var out routeHandoffResponse
	reg, err := a.newRegistries().get(ctx, host)
	if err != nil {
		return out, err
	}

	u, err := reg.resolve("handoff")
	if err != nil {
		return out, err
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return out, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(payload))
	if err != nil {
		return out, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if token := a.token(host); token != "" && req.URL.Host == host {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	res, err := a.httpClient.Do(req)
	if err != nil {
		return out, fmt.Errorf("handoff %s: %w", host, err)
	}

	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return out, fmt.Errorf("handoff %s: %w", host, &httpStatusError{url: u, status: res.Status, code: res.StatusCode})
	}

	raw, err := io.ReadAll(io.LimitReader(res.Body, maxRouteHandoffBody))
	if err != nil {
		return out, fmt.Errorf("handoff %s: read response: %w", host, err)
	}

	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("handoff %s: decode response: %w", host, err)
	}

	return out, nil
}

// readRouteSummary returns the first 4 KiB of the summary file. An empty path means no summary.
func readRouteSummary(path string) (string, error) {
	if path == "" {
		return "", nil
	}

	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("assembly route: open summary: %w", err)
	}

	defer f.Close()
	buf, err := io.ReadAll(io.LimitReader(f, maxRouteSummary))
	if err != nil {
		return "", fmt.Errorf("assembly route: read summary: %w", err)
	}

	return string(buf), nil
}

// loadRouteState reads the retry counters. A missing file means no retries have been recorded. The path must not be a
// symlink, and the read stops one byte past the limit so an oversized file is refused without being read whole.
func loadRouteState(path string) (agentassembly.RouteState, error) {
	state := agentassembly.RouteState{}
	if err := refuseSymlinkedPath(path); err != nil {
		return nil, fmt.Errorf("assembly route: state path: %w", err)
	}

	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}

	if err != nil {
		return nil, fmt.Errorf("assembly route: read state: %w", err)
	}

	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxRouteStateBytes+1))
	if err != nil {
		return nil, fmt.Errorf("assembly route: read state: %w", err)
	}

	if len(raw) > maxRouteStateBytes {
		return nil, fmt.Errorf("assembly route: state file %s is too large", path)
	}

	if err := json.Unmarshal(raw, &state); err != nil {
		return nil, fmt.Errorf("assembly route: parse state %s: %w", path, err)
	}

	if state == nil {
		state = agentassembly.RouteState{}
	}

	return state, nil
}

// refuseSymlinkedPath refuses path when an existing component of it, or of its parent, is a symlink.
// The entry directly under the root is exempt because system aliases such as macOS /var and /tmp are
// symlinks that only root can create.
func refuseSymlinkedPath(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}

	for cur := abs; filepath.Dir(cur) != cur && filepath.Dir(cur) != string(filepath.Separator); cur = filepath.Dir(cur) {
		info, err := os.Lstat(cur)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}

		if err != nil {
			return err
		}

		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to follow symlink %s", cur)
		}
	}

	return nil
}

// saveRouteState writes the retry counters, creating the parent directory when needed.
func saveRouteState(path string, state agentassembly.RouteState) error {
	raw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("assembly route: encode state: %w", err)
	}

	if err := refuseSymlinkedPath(path); err != nil {
		return fmt.Errorf("assembly route: state path: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("assembly route: create state directory: %w", err)
	}

	if err := writeFileNoFollow(path, append(raw, '\n'), 0o600); err != nil {
		return fmt.Errorf("assembly route: write state: %w", err)
	}

	return nil
}
