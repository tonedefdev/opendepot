package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// agentsServer serves the discovery document for an agents.v1 registry and sends every other request to handler.
func agentsServer(t *testing.T, handler http.HandlerFunc) (*app, string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/terraform.json" {
			_ = json.NewEncoder(w).Encode(map[string]any{"agents.v1": "/opendepot/agents/v1/"})
			return
		}

		handler(w, r)
	}))
	t.Cleanup(srv.Close)

	host := strings.TrimPrefix(srv.URL, "http://")
	a := &app{
		in:         bufio.NewReader(strings.NewReader("")),
		out:        &bytes.Buffer{},
		errOut:     &bytes.Buffer{},
		httpClient: srv.Client(),
		scheme:     "http",
		dir:        t.TempDir(),
		tokenFor:   func(string) string { return "" },
	}

	return a, host
}

func TestSuggestPostsTaskInBodyNotURL(t *testing.T) {
	const task = "review pull requests for secrets"
	var gotBody suggestRequest
	var gotAuth, gotPath, gotQuery string
	a, host := agentsServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		gotAuth = r.Header.Get("Authorization")
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}

		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}

		_ = json.NewEncoder(w).Encode(map[string]any{
			"model":            "jev-test",
			"namedProbability": 0.8,
			"suggestions": []map[string]any{
				{"kind": "agent", "namespace": "acme", "name": "reviewer", "latestVersion": "1.2.0", "fits": 0.91, "reason": "reviews code"},
			},
		})
	})
	a.tokenFor = func(string) string { return "test-token" }

	err := a.suggest(context.Background(), "  "+task+"  ", suggestOptions{kind: "agent", registry: host})
	if err != nil {
		t.Fatal(err)
	}

	if gotPath != "/opendepot/agents/v1/suggest" || gotQuery != "" {
		t.Fatalf("path = %q query = %q", gotPath, gotQuery)
	}

	if gotBody.Task != task || gotBody.Kind != "agent" {
		t.Fatalf("body = %+v", gotBody)
	}

	if gotAuth != "Bearer test-token" {
		t.Fatalf("authorization = %q", gotAuth)
	}

	out := a.out.(*bytes.Buffer).String()
	for _, want := range []string{"KIND", "acme/reviewer", "1.2.0", "0.91", "reviews code"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestSuggestJSONOutput(t *testing.T) {
	a, host := agentsServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = w.Write([]byte(`{"model":"m","namedProbability":0.5,"suggestions":[{"kind":"mcpserver","namespace":"acme","name":"gh","fits":0.7}]}`))
	})

	if err := a.suggest(context.Background(), "task", suggestOptions{registry: host, json: true}); err != nil {
		t.Fatal(err)
	}

	var got suggestResponse
	if err := json.Unmarshal(a.out.(*bytes.Buffer).Bytes(), &got); err != nil {
		t.Fatalf("output is not JSON: %v", err)
	}

	if len(got.Suggestions) != 1 || got.Suggestions[0].Name != "gh" || got.Model != "m" {
		t.Fatalf("unexpected output %+v", got)
	}
}

func TestSuggestNoResultsMessage(t *testing.T) {
	a, host := agentsServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = w.Write([]byte(`{"model":"m","namedProbability":0,"suggestions":[]}`))
	})

	if err := a.suggest(context.Background(), "task", suggestOptions{registry: host}); err != nil {
		t.Fatal(err)
	}

	if out := a.out.(*bytes.Buffer).String(); !strings.Contains(out, "no matching") {
		t.Fatalf("unexpected output %q", out)
	}
}

func TestSuggestDefaultsKindToAny(t *testing.T) {
	var kind string
	a, host := agentsServer(t, func(w http.ResponseWriter, r *http.Request) {
		var body suggestRequest
		_ = json.NewDecoder(r.Body).Decode(&body)
		kind = body.Kind
		_, _ = w.Write([]byte(`{"suggestions":[]}`))
	})

	if err := a.suggest(context.Background(), "task", suggestOptions{registry: host}); err != nil {
		t.Fatal(err)
	}

	if kind != suggestKindAny {
		t.Fatalf("kind = %q, want %q", kind, suggestKindAny)
	}
}

func TestSuggestRejectsBadInputBeforeRequest(t *testing.T) {
	calls := 0
	a, host := agentsServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
	})

	tests := []struct {
		name string
		task string
		opts suggestOptions
	}{
		{"empty task", "   ", suggestOptions{registry: host}},
		{"task too large", strings.Repeat("x", maxSuggestTaskBytes+1), suggestOptions{registry: host}},
		{"invalid kind", "task", suggestOptions{kind: "tool", registry: host}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := a.suggest(context.Background(), tt.task, tt.opts); err == nil {
				t.Fatal("expected an error")
			}
		})
	}

	if calls != 0 {
		t.Fatalf("validation must run before any request, got %d calls", calls)
	}
}

func TestSuggestRequiresRegistry(t *testing.T) {
	a := &app{out: &bytes.Buffer{}, dir: t.TempDir()}
	err := a.suggest(context.Background(), "task", suggestOptions{})
	if err == nil || !strings.Contains(err.Error(), "no registry") {
		t.Fatalf("want errNoRegistry, got %v", err)
	}
}

func TestSuggestReportsServerErrors(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		wantErr string
	}{
		{"api error", http.StatusBadRequest, `{"error":"task_too_large","message":"task is too large"}`, "task_too_large"},
		{"unavailable", http.StatusServiceUnavailable, `{"error":"jev_unavailable","message":"try later"}`, "jev_unavailable"},
		{"plain failure", http.StatusInternalServerError, `boom`, "500"},
		{"bad json", http.StatusOK, `not json`, "decode response"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, host := agentsServer(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			})

			err := a.suggest(context.Background(), "task", suggestOptions{registry: host})
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("want error containing %q, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestSuggestUnreachableRegistry(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	host := strings.TrimPrefix(srv.URL, "http://")
	srv.Close()

	a := &app{out: &bytes.Buffer{}, scheme: "http", httpClient: &http.Client{}, dir: t.TempDir()}
	if err := a.suggest(context.Background(), "task", suggestOptions{registry: host}); err == nil {
		t.Fatal("expected an error when the registry is unreachable")
	}
}

func TestSuggestRejectsInvalidRegistryHost(t *testing.T) {
	a := &app{out: &bytes.Buffer{}, dir: t.TempDir()}
	if err := a.suggest(context.Background(), "task", suggestOptions{registry: "bad host/../x"}); err == nil {
		t.Fatal("expected an invalid registry error")
	}
}
