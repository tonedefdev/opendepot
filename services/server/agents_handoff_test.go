package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tonedefdev/opendepot/pkg/agentassembly"
	"github.com/tonedefdev/opendepot/pkg/jev"
	"k8s.io/client-go/rest"
)

// agentHandoffTestPath is the handoff endpoint.
const agentHandoffTestPath = "http://registry.example.com/opendepot/agents/v1/handoff"

// agentHandoffTestRequest builds a handoff request for the graph, computing its digest.
func agentHandoffTestRequest(t *testing.T, graph agentassembly.Document, from, to, linkID string, iteration int, summary string) agentHandoffRequest {
	t.Helper()

	digest, err := agentassembly.Digest(graph)
	if err != nil {
		t.Fatalf("digest graph: %v", err)
	}

	return agentHandoffRequest{
		AssemblyDigest: digest,
		Graph:          graph,
		From:           from,
		To:             to,
		LinkID:         linkID,
		Iteration:      iteration,
		Summary:        summary,
	}
}

// agentHandoffTestBody encodes a handoff request.
func agentHandoffTestBody(t *testing.T, request agentHandoffRequest) string {
	t.Helper()

	payload, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("marshal handoff body: %v", err)
	}

	return string(payload)
}

// agentHandoffTestPost posts a raw body to the handoff handler.
func agentHandoffTestPost(handler *jevAgentHandler, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, agentHandoffTestPath, strings.NewReader(body))
	recorder := httptest.NewRecorder()
	handler.HandleHandoff(recorder, request)

	return recorder
}

// agentHandoffTestDecode decodes a handoff response.
func agentHandoffTestDecode(t *testing.T, recorder *httptest.ResponseRecorder) agentHandoffResponse {
	t.Helper()

	var response agentHandoffResponse
	if err := json.NewDecoder(recorder.Body).Decode(&response); err != nil {
		t.Fatalf("decode handoff response: %v body=%s", err, recorder.Body.String())
	}

	return response
}

// agentHandoffTestSetup returns the handoff handler and fake Jev for a public-only caller over jevTestFixture.
func agentHandoffTestSetup(t *testing.T, secrets map[string]map[string]string) (*jevAgentHandler, *fakeJev) {
	t.Helper()

	return assemblyTestSetup(t, jevTestFixture(), secrets)
}

func TestAgentHandoffRejectsInvalidRequests(t *testing.T) {
	handler, _ := agentHandoffTestSetup(t, jevTestDefaultSecret)
	valid := agentHandoffTestRequest(t, assemblyTestGraph(), "worker", "planner", "retry-planner", 0, "")

	noDigest := valid
	noDigest.AssemblyDigest = ""

	noLink := valid
	noLink.LinkID = ""

	negative := valid
	negative.Iteration = -1

	oversized := valid
	oversized.Summary = strings.Repeat("s", 4097)

	cases := []struct {
		name string
		body string
		want int
	}{
		{name: "malformed JSON", body: "{", want: http.StatusBadRequest},
		{name: "unknown field", body: `{"assemblyDigest":"x","linkId":"y","extra":1}`, want: http.StatusBadRequest},
		{name: "trailing data", body: agentHandoffTestBody(t, valid) + " {}", want: http.StatusBadRequest},
		{name: "missing digest", body: agentHandoffTestBody(t, noDigest), want: http.StatusBadRequest},
		{name: "missing link", body: agentHandoffTestBody(t, noLink), want: http.StatusBadRequest},
		{name: "negative iteration", body: agentHandoffTestBody(t, negative), want: http.StatusBadRequest},
		{name: "summary over 4 KiB", body: agentHandoffTestBody(t, oversized), want: http.StatusBadRequest},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder := agentHandoffTestPost(handler, tc.body)
			if recorder.Code != tc.want {
				t.Fatalf("expected %d, got %d: %s", tc.want, recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestAgentHandoffAcceptsSummaryAtLimit(t *testing.T) {
	handler, client := agentHandoffTestSetup(t, jevTestDefaultSecret)

	summary := strings.Repeat("s", jev.MaxSummaryBytes)
	request := agentHandoffTestRequest(t, assemblyTestGraph(), "worker", "planner", "retry-planner", 0, summary)

	recorder := agentHandoffTestPost(handler, agentHandoffTestBody(t, request))
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}

	if client.retryInput.Summary != summary {
		t.Fatalf("expected the summary to reach Jev")
	}
}

func TestAgentHandoffRejectsOversizedBodyAndTooManyNodes(t *testing.T) {
	handler, _ := agentHandoffTestSetup(t, jevTestDefaultSecret)
	request := agentHandoffTestRequest(t, assemblyTestGraph(), "worker", "planner", "retry-planner", 0, "")

	assemblyTestWithLimits(t, 16, 100)
	if recorder := agentHandoffTestPost(handler, agentHandoffTestBody(t, request)); recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for an oversized body, got %d", recorder.Code)
	}

	assemblyTestWithLimits(t, 2<<20, 1)
	if recorder := agentHandoffTestPost(handler, agentHandoffTestBody(t, request)); recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for too many nodes, got %d", recorder.Code)
	}
}

func TestAgentHandoffDeniesWithoutJev(t *testing.T) {
	handler, client := agentHandoffTestSetup(t, jevTestDefaultSecret)

	cases := []struct {
		name      string
		graph     agentassembly.Document
		digest    string
		from, to  string
		linkID    string
		iteration int
		code      string
	}{
		{name: "retry exhausted", from: "worker", to: "planner", linkID: "retry-planner", iteration: 3, code: agentassembly.RouteCodeRetryExhausted},
		{name: "undeclared link", from: "planner", to: "worker", linkID: "missing-link", code: agentassembly.RouteCodeLinkUndeclared},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := agentHandoffTestRequest(t, assemblyTestGraph(), tc.from, tc.to, tc.linkID, tc.iteration, "")
			if tc.digest != "" {
				request.AssemblyDigest = tc.digest
			}

			recorder := agentHandoffTestPost(handler, agentHandoffTestBody(t, request))
			if recorder.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
			}

			response := agentHandoffTestDecode(t, recorder)
			if response.Proceed || response.Code != tc.code || response.Reason == "" {
				t.Fatalf("expected a deny with code %q, got %+v", tc.code, response)
			}
		})
	}

	if client.retryCalls != 0 {
		t.Fatalf("Jev must not be consulted after a deterministic deny, got %d calls", client.retryCalls)
	}
}

func TestAgentHandoffRejectsDigestMismatch(t *testing.T) {
	handler, client := agentHandoffTestSetup(t, jevTestDefaultSecret)

	request := agentHandoffTestRequest(t, assemblyTestGraph(), "worker", "planner", "retry-planner", 0, "")
	request.AssemblyDigest = "sha256:bogus"

	recorder := agentHandoffTestPost(handler, agentHandoffTestBody(t, request))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", recorder.Code, recorder.Body.String())
	}

	if !strings.Contains(recorder.Body.String(), `"digest_mismatch"`) {
		t.Fatalf("expected digest_mismatch error, got %s", recorder.Body.String())
	}

	if client.retryCalls != 0 {
		t.Fatalf("Jev must not be consulted on a digest mismatch, got %d calls", client.retryCalls)
	}
}

func TestAgentHandoffDelegateUsesSavedDecision(t *testing.T) {
	handler, client := agentHandoffTestSetup(t, jevTestDefaultSecret)

	graph := assemblyTestGraph()
	graph.Links[1].Decision = &agentassembly.Decision{DecidedBy: agentassembly.DecidedByJev, Model: "saved-model", Confidence: 0.7}
	request := agentHandoffTestRequest(t, graph, "planner", "worker", "delegate-worker", 0, "")

	recorder := agentHandoffTestPost(handler, agentHandoffTestBody(t, request))
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}

	response := agentHandoffTestDecode(t, recorder)
	if !response.Proceed || !response.Fallback {
		t.Fatalf("expected proceed with fallback, got %+v", response)
	}

	if response.Probability != 0.7 || response.Model != "saved-model" || response.RecommendedContext != agentassembly.ContextSummary {
		t.Fatalf("expected the saved decision, got %+v", response)
	}

	if client.retryCalls != 0 {
		t.Fatalf("delegates must not call Jev, got %d retry calls", client.retryCalls)
	}
}

func TestAgentHandoffRetryUsesJev(t *testing.T) {
	handler, client := agentHandoffTestSetup(t, jevTestDefaultSecret)
	client.retryResult = &jev.RetryAdvice{
		Model:              jev.Model,
		ProceedProbability: 0.9,
		Proceed:            true,
		RecommendedContext: agentassembly.ContextOutputs,
	}

	request := agentHandoffTestRequest(t, assemblyTestGraph(), "worker", "planner", "retry-planner", 0, "tests are red")

	recorder := agentHandoffTestPost(handler, agentHandoffTestBody(t, request))
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}

	response := agentHandoffTestDecode(t, recorder)
	if response.Fallback || !response.Proceed || response.Probability != 0.9 || response.Model != jev.Model {
		t.Fatalf("expected a live Jev decision, got %+v", response)
	}

	if response.RecommendedContext != agentassembly.ContextOutputs {
		t.Fatalf("expected Jev's context, got %q", response.RecommendedContext)
	}

	if client.retryInput.Until != "tests pass" || client.retryInput.Summary != "tests are red" {
		t.Fatalf("expected the link's until and the summary, got %+v", client.retryInput)
	}
}

func TestAgentHandoffRetryJevCanStopAllowedRetry(t *testing.T) {
	handler, client := agentHandoffTestSetup(t, jevTestDefaultSecret)
	client.retryResult = &jev.RetryAdvice{Model: jev.Model, ProceedProbability: 0.1, Proceed: false}

	request := agentHandoffTestRequest(t, assemblyTestGraph(), "worker", "planner", "retry-planner", 0, "")

	response := agentHandoffTestDecode(t, agentHandoffTestPost(handler, agentHandoffTestBody(t, request)))
	if response.Proceed || response.Fallback {
		t.Fatalf("expected Jev's stop decision, got %+v", response)
	}
}

func TestAgentHandoffRetryFallsBack(t *testing.T) {
	cases := []struct {
		name    string
		secrets map[string]map[string]string
		setup   func(client *fakeJev)
		noAPI   bool
	}{
		{name: "Jev unavailable", secrets: map[string]map[string]string{}},
		{name: "Jev call fails", secrets: jevTestDefaultSecret, setup: func(client *fakeJev) { client.retryErr = errors.New("jev down") }},
		{name: "cluster client unavailable", secrets: jevTestDefaultSecret, noAPI: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler, client := agentHandoffTestSetup(t, tc.secrets)
			if tc.setup != nil {
				tc.setup(client)
			}

			if tc.noAPI {
				original := inClusterConfig
				inClusterConfig = func() (*rest.Config, error) {
					return nil, errors.New("no in-cluster config")
				}
				t.Cleanup(func() { inClusterConfig = original })
			}

			request := agentHandoffTestRequest(t, assemblyTestGraph(), "worker", "planner", "retry-planner", 0, "")

			recorder := agentHandoffTestPost(handler, agentHandoffTestBody(t, request))
			if recorder.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
			}

			response := agentHandoffTestDecode(t, recorder)
			if !response.Proceed || !response.Fallback {
				t.Fatalf("expected the saved decision with fallback, got %+v", response)
			}

			if response.RecommendedContext != agentassembly.ContextTaskOnly {
				t.Fatalf("expected the task-only default for an unset context, got %q", response.RecommendedContext)
			}
		})
	}
}

func TestAgentHandoffNeverLogsSummaryOrToken(t *testing.T) {
	logs := jevTestCaptureLogs(t)
	handler, client := agentHandoffTestSetup(t, jevTestDefaultSecret)
	client.retryErr = errors.New("jev down")

	request := agentHandoffTestRequest(t, assemblyTestGraph(), "worker", "planner", "retry-planner", 0, "secret-handoff-summary")

	recorder := agentHandoffTestPost(handler, agentHandoffTestBody(t, request))
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}

	for _, forbidden := range []string{"secret-handoff-summary", jevTestToken} {
		if strings.Contains(logs.String(), forbidden) {
			t.Fatalf("logs contain %q", forbidden)
		}
	}
}

func TestAgentHandoffLinkLookup(t *testing.T) {
	graph := assemblyTestGraph()

	if link, ok := agentHandoffLink(graph, "retry-planner"); !ok || link.Type != agentassembly.LinkRetry {
		t.Fatalf("expected the retry link, got %+v (ok=%t)", link, ok)
	}

	if _, ok := agentHandoffLink(graph, "absent"); ok {
		t.Fatalf("expected a missing link to be reported")
	}
}

func TestAgentHandoffSavedResponseDefaults(t *testing.T) {
	bare := agentHandoffSavedResponse(agentassembly.Link{ID: "retry-planner"})
	if !bare.Proceed || !bare.Fallback || bare.RecommendedContext != agentassembly.ContextTaskOnly || bare.Probability != 0 || bare.Model != "" {
		t.Fatalf("unexpected defaults for a link without a decision: %+v", bare)
	}

	decided := agentHandoffSavedResponse(agentassembly.Link{
		ID:       "delegate-worker",
		Context:  agentassembly.ContextFullTranscript,
		Decision: &agentassembly.Decision{Model: "m", Confidence: 0.4},
	})
	if decided.RecommendedContext != agentassembly.ContextFullTranscript || decided.Probability != 0.4 || decided.Model != "m" {
		t.Fatalf("unexpected saved decision response: %+v", decided)
	}
}
