package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/tonedefdev/opendepot/pkg/jev"
	"k8s.io/client-go/rest"
)

// agentSuggestTestPath is the suggest endpoint path.
const agentSuggestTestPath = "/opendepot/agents/v1/suggest"

// agentSuggestTestTask is the task text used across tests. It must never appear in logs.
const agentSuggestTestTask = "find a reviewer for pull requests"

// agentSuggestPost calls the suggest handler directly with a raw JSON body.
func agentSuggestPost(t *testing.T, handler *jevAgentHandler, body string) *httptest.ResponseRecorder {
	t.Helper()

	request := httptest.NewRequest(http.MethodPost, "http://registry.example.com"+agentSuggestTestPath, strings.NewReader(body))
	recorder := httptest.NewRecorder()
	handler.HandleSuggest(recorder, request)

	return recorder
}

// agentSuggestTestBody encodes a suggest request.
func agentSuggestTestBody(t *testing.T, task, kind string) string {
	t.Helper()

	payload, err := json.Marshal(agentSuggestRequest{Task: task, Kind: kind})
	if err != nil {
		t.Fatalf("marshal suggest body: %v", err)
	}

	return string(payload)
}

// agentSuggestTestSetup returns the handler and the fake Jev for a public-only caller. The catalog API is served
// from fixture.
func agentSuggestTestSetup(t *testing.T, fixture agentCatalogTestFixture, secrets map[string]map[string]string) (*jevAgentHandler, *fakeJev) {
	t.Helper()

	api := jevTestAPI(t, secrets, fixture)
	browseAgentTestSetup(t, api, false, false)

	client := &fakeJev{}

	return newJevAgentHandler(client, "jev-default"), client
}

// agentSuggestCandidateNames returns the names of the candidates Jev received.
func agentSuggestCandidateNames(client *fakeJev) []string {
	names := make([]string, 0, len(client.candidates))
	for _, candidate := range client.candidates {
		names = append(names, candidate.Name)
	}

	return names
}

func TestAgentSuggestRejectsInvalidRequests(t *testing.T) {
	handler, client := agentSuggestTestSetup(t, jevTestFixture(), jevTestDefaultSecret)

	cases := []struct {
		name     string
		body     string
		status   int
		wantCode string
	}{
		{name: "invalid JSON", body: "{", status: http.StatusBadRequest, wantCode: "invalid_request"},
		{name: "unknown field", body: `{"task":"x","kind":"any","extra":1}`, status: http.StatusBadRequest, wantCode: "invalid_request"},
		{name: "trailing data", body: `{"task":"x","kind":"any"} {}`, status: http.StatusBadRequest, wantCode: "invalid_request"},
		{name: "empty task", body: agentSuggestTestBody(t, "", "any"), status: http.StatusBadRequest, wantCode: "task_required"},
		{name: "whitespace task", body: agentSuggestTestBody(t, "   ", "any"), status: http.StatusBadRequest, wantCode: "task_required"},
		{
			name:     "task over 2 KiB",
			body:     agentSuggestTestBody(t, strings.Repeat("a", jev.MaxTaskBytes+1), "any"),
			status:   http.StatusBadRequest,
			wantCode: "task_too_large",
		},
		{name: "invalid kind", body: agentSuggestTestBody(t, "task", "widget"), status: http.StatusBadRequest, wantCode: "invalid_kind"},
		{
			name:     "body over 16 KiB",
			body:     `{"task":"` + strings.Repeat("a", agentSuggestMaxBodyBytes) + `","kind":"any"}`,
			status:   http.StatusRequestEntityTooLarge,
			wantCode: "request_too_large",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder := agentSuggestPost(t, handler, tc.body)
			if recorder.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, tc.status, recorder.Body.String())
			}

			var got agentAPIError
			if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode error body: %v", err)
			}

			if got.Error != tc.wantCode {
				t.Fatalf("code = %q, want %q", got.Error, tc.wantCode)
			}
		})
	}

	if client.suggestCalls != 0 {
		t.Fatalf("Jev was called %d times for invalid requests", client.suggestCalls)
	}
}

func TestAgentSuggestAcceptsTaskAtLimit(t *testing.T) {
	handler, client := agentSuggestTestSetup(t, jevTestFixture(), jevTestDefaultSecret)

	task := strings.Repeat("a", jev.MaxTaskBytes)
	recorder := agentSuggestPost(t, handler, agentSuggestTestBody(t, task, "any"))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", recorder.Code, recorder.Body.String())
	}

	if client.suggestCalls != 1 {
		t.Fatalf("Jev calls = %d, want 1", client.suggestCalls)
	}
}

func TestAgentSuggestSendsOnlyAvailableVisibleItems(t *testing.T) {
	handler, client := agentSuggestTestSetup(t, jevTestFixture(), jevTestDefaultSecret)

	recorder := agentSuggestPost(t, handler, agentSuggestTestBody(t, agentSuggestTestTask, "any"))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", recorder.Code, recorder.Body.String())
	}

	names := agentSuggestCandidateNames(client)
	for _, want := range []string{"public-skill", "public-agent", "worker-agent"} {
		if !slices.Contains(names, want) {
			t.Fatalf("candidates %v missing %q", names, want)
		}
	}

	for _, hidden := range []string{"internal-skill", "secret-skill", "blocked-skill"} {
		if slices.Contains(names, hidden) {
			t.Fatalf("candidates %v must not include %q", names, hidden)
		}
	}

	if client.shortlist != jev.DefaultShortlist {
		t.Fatalf("shortlist = %d, want %d", client.shortlist, jev.DefaultShortlist)
	}
}

func TestAgentSuggestKindFilter(t *testing.T) {
	handler, client := agentSuggestTestSetup(t, jevTestFixture(), jevTestDefaultSecret)

	recorder := agentSuggestPost(t, handler, agentSuggestTestBody(t, agentSuggestTestTask, agentCatalogKindAgent))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", recorder.Code, recorder.Body.String())
	}

	for _, candidate := range client.candidates {
		if candidate.Kind != agentCatalogKindAgent {
			t.Fatalf("candidate %q has kind %q, want agent", candidate.Name, candidate.Kind)
		}
	}

	if len(client.candidates) != 2 {
		t.Fatalf("candidates = %d, want 2 agents", len(client.candidates))
	}
}

func TestAgentSuggestEmptyPoolSkipsJev(t *testing.T) {
	handler, client := agentSuggestTestSetup(t, jevTestFixture(), jevTestDefaultSecret)

	recorder := agentSuggestPost(t, handler, agentSuggestTestBody(t, agentSuggestTestTask, agentCatalogKindMCPServer))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", recorder.Code, recorder.Body.String())
	}

	var response agentSuggestResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if len(response.Suggestions) != 0 || response.Model != jev.Model {
		t.Fatalf("response = %+v, want no suggestions and model %q", response, jev.Model)
	}

	if client.suggestCalls != 0 {
		t.Fatalf("Jev calls = %d, want 0 for an empty pool", client.suggestCalls)
	}
}

func TestAgentSuggestReturnsRankedItems(t *testing.T) {
	handler, client := agentSuggestTestSetup(t, jevTestFixture(), jevTestDefaultSecret)
	client.suggestResult = &jev.SuggestResult{
		Model:            "jev-test-model",
		NamedProbability: 0.75,
		Suggestions: []jev.Suggestion{
			{Index: 0, Fits: 0.9, Reason: "best fit"},
			{Index: -1, Fits: 0.5, Reason: "negative index"},
			{Index: 999, Fits: 0.4, Reason: "out of range"},
		},
	}

	recorder := agentSuggestPost(t, handler, agentSuggestTestBody(t, agentSuggestTestTask, "any"))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", recorder.Code, recorder.Body.String())
	}

	var response agentSuggestResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if response.Model != "jev-test-model" || response.NamedProbability != 0.75 {
		t.Fatalf("model or probability = %q/%v, want jev-test-model/0.75", response.Model, response.NamedProbability)
	}

	if len(response.Suggestions) != 1 {
		t.Fatalf("suggestions = %d, want 1 valid index", len(response.Suggestions))
	}

	got := response.Suggestions[0]
	if got.Name != client.candidates[0].Name || got.Kind != client.candidates[0].Kind {
		t.Fatalf("suggestion = %s/%s, want first candidate %s/%s", got.Kind, got.Name, client.candidates[0].Kind, client.candidates[0].Name)
	}

	if got.Reason != "best fit" || got.Fits != 0.9 {
		t.Fatalf("suggestion reason/fits = %q/%v, want best fit/0.9", got.Reason, got.Fits)
	}

	if got.Status != AgentAvailabilityAvailable {
		t.Fatalf("suggestion status = %q, want available", got.Status)
	}
}

func TestAgentSuggestDefaultsEmptyModel(t *testing.T) {
	handler, client := agentSuggestTestSetup(t, jevTestFixture(), jevTestDefaultSecret)
	client.suggestResult = &jev.SuggestResult{}

	recorder := agentSuggestPost(t, handler, agentSuggestTestBody(t, agentSuggestTestTask, "any"))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", recorder.Code, recorder.Body.String())
	}

	var response agentSuggestResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if response.Model != jev.Model {
		t.Fatalf("model = %q, want %q", response.Model, jev.Model)
	}
}

func TestAgentSuggestJevUnavailable(t *testing.T) {
	cases := []struct {
		name    string
		secrets map[string]map[string]string
		jevErr  error
	}{
		{name: "no token configured", secrets: map[string]map[string]string{}},
		{name: "Jev call fails", secrets: jevTestDefaultSecret, jevErr: errors.New("upstream said secret-body")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logs := jevTestCaptureLogs(t)
			handler, client := agentSuggestTestSetup(t, jevTestFixture(), tc.secrets)
			client.suggestErr = tc.jevErr

			recorder := agentSuggestPost(t, handler, agentSuggestTestBody(t, agentSuggestTestTask, "any"))
			if recorder.Code != http.StatusServiceUnavailable {
				t.Fatalf("status = %d, want 503: %s", recorder.Code, recorder.Body.String())
			}

			var got agentAPIError
			if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode error body: %v", err)
			}

			if got.Error != ErrJevUnavailable.Error() {
				t.Fatalf("code = %q, want %q", got.Error, ErrJevUnavailable.Error())
			}

			if strings.Contains(recorder.Body.String(), "secret-body") || strings.Contains(logs.String(), "secret-body") {
				t.Fatalf("upstream error text leaked: body=%s logs=%s", recorder.Body.String(), logs.String())
			}
		})
	}
}

func TestAgentSuggestCatalogFailures(t *testing.T) {
	t.Run("catalog list fails", func(t *testing.T) {
		fixture := jevTestFixture()
		fixture.failing = "skills"
		handler, client := agentSuggestTestSetup(t, fixture, jevTestDefaultSecret)

		recorder := agentSuggestPost(t, handler, agentSuggestTestBody(t, agentSuggestTestTask, "any"))
		if recorder.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500: %s", recorder.Code, recorder.Body.String())
		}

		if !strings.Contains(recorder.Body.String(), "catalog_unavailable") {
			t.Fatalf("body = %s, want catalog_unavailable", recorder.Body.String())
		}

		if client.suggestCalls != 0 {
			t.Fatalf("Jev calls = %d, want 0", client.suggestCalls)
		}
	})

	t.Run("service account client fails", func(t *testing.T) {
		handler, client := agentSuggestTestSetup(t, jevTestFixture(), jevTestDefaultSecret)
		original := inClusterConfig
		inClusterConfig = func() (*rest.Config, error) { return nil, errors.New("no cluster") }
		t.Cleanup(func() { inClusterConfig = original })

		recorder := agentSuggestPost(t, handler, agentSuggestTestBody(t, agentSuggestTestTask, "any"))
		if recorder.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500: %s", recorder.Code, recorder.Body.String())
		}

		if client.suggestCalls != 0 {
			t.Fatalf("Jev calls = %d, want 0", client.suggestCalls)
		}
	})
}

func TestAgentSuggestNeverLogsTaskText(t *testing.T) {
	logs := jevTestCaptureLogs(t)
	handler, client := agentSuggestTestSetup(t, jevTestFixture(), jevTestDefaultSecret)
	client.suggestResult = &jev.SuggestResult{
		Model:       jev.Model,
		Suggestions: []jev.Suggestion{{Index: 0, Reason: "ok"}},
	}

	recorder := agentSuggestPost(t, handler, agentSuggestTestBody(t, agentSuggestTestTask, "any"))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", recorder.Code, recorder.Body.String())
	}

	if strings.Contains(logs.String(), agentSuggestTestTask) {
		t.Fatalf("logs contain task text: %s", logs.String())
	}

	if !strings.Contains(logs.String(), jev.Model) {
		t.Fatalf("logs = %s, want the Jev model", logs.String())
	}
}

func TestAgentSuggestPoolFiltersAndCapsCandidates(t *testing.T) {
	items := make([]AgentCatalogItem, 0, jev.MaxCandidates+10)
	for index := range jev.MaxCandidates + 10 {
		status := AgentAvailabilityAvailable
		kind := agentCatalogKindSkill
		if index%10 == 0 {
			status = AgentAvailabilityBlocked
		}

		if index%3 == 0 {
			kind = agentCatalogKindAgent
		}

		items = append(items, AgentCatalogItem{Kind: kind, Name: fmt.Sprintf("item-%d", index), Status: status})
	}

	pool := agentSuggestPool(items, agentSuggestAnyKind)
	if len(pool) != jev.MaxCandidates {
		t.Fatalf("pool = %d, want cap %d", len(pool), jev.MaxCandidates)
	}

	for _, item := range pool {
		if item.Status != AgentAvailabilityAvailable {
			t.Fatalf("pool contains %s with status %q", item.Name, item.Status)
		}
	}

	agents := agentSuggestPool(items, agentCatalogKindAgent)
	for _, item := range agents {
		if item.Kind != agentCatalogKindAgent {
			t.Fatalf("agent pool contains %s of kind %q", item.Name, item.Kind)
		}
	}

	if len(agentSuggestPool(nil, agentSuggestAnyKind)) != 0 {
		t.Fatalf("empty catalog must give an empty pool")
	}
}

func TestAgentSuggestKindAllowed(t *testing.T) {
	for _, kind := range []string{agentCatalogKindSkill, agentCatalogKindAgent, agentCatalogKindMCPServer, agentSuggestAnyKind} {
		if !agentSuggestKindAllowed(kind) {
			t.Fatalf("kind %q must be allowed", kind)
		}
	}

	for _, kind := range []string{"", "Skill", "widget"} {
		if agentSuggestKindAllowed(kind) {
			t.Fatalf("kind %q must be rejected", kind)
		}
	}
}
