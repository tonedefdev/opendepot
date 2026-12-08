package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	opendepotv1alpha1 "github.com/tonedefdev/opendepot/api/v1alpha1"
	"github.com/tonedefdev/opendepot/pkg/agentassembly"
	"github.com/tonedefdev/opendepot/pkg/hclschema/assemblyexport"
	"github.com/tonedefdev/opendepot/pkg/jev"
	"k8s.io/client-go/rest"
)

// assemblyTestRegistryHost is the registry host used to render exported HCL.
const assemblyTestRegistryHost = "registry.example.com"

// assemblyTestAdvisePath and assemblyTestExportPath are the assembly endpoints.
const (
	assemblyTestAdvisePath = "http://registry.example.com/opendepot/ui/v1/assembly/agent/advise"
	assemblyTestExportPath = "http://registry.example.com/opendepot/ui/v1/assembly/agent/export"
)

// assemblyTestRef references a team catalog item at version 1.0.0.
func assemblyTestRef(name string) agentassembly.Ref {
	return agentassembly.Ref{Namespace: "team", Name: name, Version: "1.0.0"}
}

// assemblyTestGraph is a valid assembly of public catalog items. The planner uses notes, delegates to the worker, and
// the worker retries the planner.
func assemblyTestGraph() agentassembly.Document {
	return agentassembly.Document{
		Target: agentassembly.TargetCopilot,
		Nodes: []agentassembly.Node{
			{ID: "planner", Kind: agentassembly.KindAgent, Ref: assemblyTestRef("public-agent"), Entry: true, Label: "Planner"},
			{ID: "worker", Kind: agentassembly.KindAgent, Ref: assemblyTestRef("worker-agent"), Label: "Worker"},
			{ID: "notes", Kind: agentassembly.KindSkill, Ref: assemblyTestRef("public-skill"), Label: "Notes"},
		},
		Links: []agentassembly.Link{
			{ID: "uses-notes", From: "planner", To: "notes", Type: agentassembly.LinkUses},
			{ID: "delegate-worker", From: "planner", To: "worker", Type: agentassembly.LinkDelegates,
				Mode: agentassembly.ModeSubagent, Context: agentassembly.ContextSummary},
			{ID: "retry-planner", From: "worker", To: "planner", Type: agentassembly.LinkRetry,
				MaxIterations: 3, Until: "tests pass"},
		},
	}
}

// assemblyTestBody encodes an assembly graph request.
func assemblyTestBody(t *testing.T, graph agentassembly.Document) string {
	t.Helper()

	payload, err := json.Marshal(agentAssemblyGraphRequest{Graph: graph})
	if err != nil {
		t.Fatalf("marshal assembly body: %v", err)
	}

	return string(payload)
}

// assemblyTestSetup returns the advise handler and the fake Jev for a public-only caller. The catalog API is served
// from fixture, and the exported HCL renders against assemblyTestRegistryHost.
func assemblyTestSetup(t *testing.T, fixture agentCatalogTestFixture, secrets map[string]map[string]string) (*jevAgentHandler, *fakeJev) {
	t.Helper()

	api := jevTestAPI(t, secrets, fixture)
	browseAgentTestSetup(t, api, false, false)
	assemblyTestWithLimits(t, 2<<20, 100)

	originalHost := opendepotRegistryHost
	host := assemblyTestRegistryHost
	opendepotRegistryHost = &host
	t.Cleanup(func() { opendepotRegistryHost = originalHost })

	client := &fakeJev{}

	return newJevAgentHandler(client, "jev-default"), client
}

// assemblyTestAdvise posts a raw body to the advise handler.
func assemblyTestAdvise(handler *jevAgentHandler, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, assemblyTestAdvisePath, strings.NewReader(body))
	recorder := httptest.NewRecorder()
	handler.HandleAssemblyAdvise(recorder, request)

	return recorder
}

// assemblyTestExport posts a raw body to the export handler.
func assemblyTestExport(body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, assemblyTestExportPath, strings.NewReader(body))
	recorder := httptest.NewRecorder()
	handleAgentAssemblyExport(recorder, request)

	return recorder
}

// assemblyTestDecodeError decodes an assembly error body.
func assemblyTestDecodeError(t *testing.T, recorder *httptest.ResponseRecorder) assemblyexport.ErrorResponse {
	t.Helper()

	var response assemblyexport.ErrorResponse
	if err := json.NewDecoder(recorder.Body).Decode(&response); err != nil {
		t.Fatalf("decode assembly error: %v body=%s", err, recorder.Body.String())
	}

	return response
}

// assemblyTestDecodeAdvise decodes an advise response.
func assemblyTestDecodeAdvise(t *testing.T, recorder *httptest.ResponseRecorder) agentAssemblyAdviseResponse {
	t.Helper()

	var response agentAssemblyAdviseResponse
	if err := json.NewDecoder(recorder.Body).Decode(&response); err != nil {
		t.Fatalf("decode advise response: %v body=%s", err, recorder.Body.String())
	}

	return response
}

// assemblyTestUnzip returns the files of an exported archive by path.
func assemblyTestUnzip(t *testing.T, data []byte) map[string][]byte {
	t.Helper()

	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("open archive: %v", err)
	}

	files := make(map[string][]byte, len(reader.File))
	for _, file := range reader.File {
		rc, err := file.Open()
		if err != nil {
			t.Fatalf("open archive entry %s: %v", file.Name, err)
		}

		content, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read archive entry %s: %v", file.Name, err)
		}

		files[file.Name] = content
	}

	return files
}

// assemblyTestWithLimits swaps the request limits for the duration of the test.
func assemblyTestWithLimits(t *testing.T, maxBytes int64, maxNodes int) {
	t.Helper()

	originalBytes := opendepotAssemblyMaxRequestBytes
	originalNodes := opendepotAssemblyMaxNodes
	bytesLimit := maxBytes
	nodesLimit := maxNodes
	opendepotAssemblyMaxRequestBytes = &bytesLimit
	opendepotAssemblyMaxNodes = &nodesLimit
	t.Cleanup(func() {
		opendepotAssemblyMaxRequestBytes = originalBytes
		opendepotAssemblyMaxNodes = originalNodes
	})
}

func TestAssemblyAdviseRejectsInvalidRequests(t *testing.T) {
	handler, _ := assemblyTestSetup(t, jevTestFixture(), jevTestDefaultSecret)

	invalidGraph := assemblyTestGraph()
	invalidGraph.Links[1].Type = "bogus"

	cases := []struct {
		name string
		body string
	}{
		{name: "malformed JSON", body: "{"},
		{name: "unknown field", body: `{"graph":{},"extra":true}`},
		{name: "trailing data", body: assemblyTestBody(t, assemblyTestGraph()) + " {}"},
		{name: "invalid graph", body: assemblyTestBody(t, invalidGraph)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder := assemblyTestAdvise(handler, tc.body)
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestAssemblyAdviseRejectsTooManyLinks(t *testing.T) {
	handler, client := assemblyTestSetup(t, jevTestFixture(), jevTestDefaultSecret)

	graph := assemblyTestGraph()
	graph.Links = nil
	for i := range 33 {
		graph.Links = append(graph.Links, agentassembly.Link{
			ID: fmt.Sprintf("delegate-%02d", i), From: "planner", To: "worker",
			Type: agentassembly.LinkDelegates, Mode: agentassembly.ModeSubagent, Context: agentassembly.ContextSummary,
		})
	}

	recorder := assemblyTestAdvise(handler, assemblyTestBody(t, graph))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", recorder.Code, recorder.Body.String())
	}

	if response := assemblyTestDecodeError(t, recorder); response.Error != "too_many_links" {
		t.Fatalf("expected too_many_links, got %q", response.Error)
	}

	if client.linkCalls != 0 {
		t.Fatalf("expected no Jev calls, got %d", client.linkCalls)
	}
}

func TestAssemblyAdviseAcceptsThirtyTwoLinks(t *testing.T) {
	handler, _ := assemblyTestSetup(t, jevTestFixture(), jevTestDefaultSecret)

	graph := assemblyTestGraph()
	graph.Links = nil
	for i := range 32 {
		graph.Links = append(graph.Links, agentassembly.Link{
			ID: fmt.Sprintf("delegate-%02d", i), From: "planner", To: "worker",
			Type: agentassembly.LinkDelegates, Mode: agentassembly.ModeSubagent, Context: agentassembly.ContextSummary,
		})
	}

	recorder := assemblyTestAdvise(handler, assemblyTestBody(t, graph))
	if recorder.Code == http.StatusBadRequest {
		if response := assemblyTestDecodeError(t, recorder); response.Error == "too_many_links" {
			t.Fatalf("32 links must not be rejected by the link cap")
		}
	}
}

func TestAssemblyAdviseRejectsTooManyNodes(t *testing.T) {
	handler, _ := assemblyTestSetup(t, jevTestFixture(), jevTestDefaultSecret)
	assemblyTestWithLimits(t, 2<<20, 2)

	recorder := assemblyTestAdvise(handler, assemblyTestBody(t, assemblyTestGraph()))
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestAssemblyAdviseRejectsOversizedBody(t *testing.T) {
	handler, _ := assemblyTestSetup(t, jevTestFixture(), jevTestDefaultSecret)
	assemblyTestWithLimits(t, 16, 100)

	recorder := assemblyTestAdvise(handler, assemblyTestBody(t, assemblyTestGraph()))
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestAssemblyAdviseWithJevReturnsAdvisories(t *testing.T) {
	handler, client := assemblyTestSetup(t, jevTestFixture(), jevTestDefaultSecret)
	client.linkFlags = []string{"low-overlap"}

	recorder := assemblyTestAdvise(handler, assemblyTestBody(t, assemblyTestGraph()))
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}

	response := assemblyTestDecodeAdvise(t, recorder)
	if response.Fallback || response.Notice != "" {
		t.Fatalf("expected a live Jev response, got fallback=%t notice=%q", response.Fallback, response.Notice)
	}

	if response.Model != jev.Model {
		t.Fatalf("expected model %q, got %q", jev.Model, response.Model)
	}

	if len(response.Advisories) != 2 {
		t.Fatalf("expected 2 advisories, got %d", len(response.Advisories))
	}

	for _, advisory := range response.Advisories {
		if advisory.Source != agentAssemblyAdvisedSource {
			t.Fatalf("expected source %q, got %q", agentAssemblyAdvisedSource, advisory.Source)
		}
	}

	if client.linkCalls != 2 {
		t.Fatalf("expected 2 AdviseLink calls, got %d", client.linkCalls)
	}

	if len(response.Diagnostics) != 0 {
		t.Fatalf("expected no diagnostics, got %+v", response.Diagnostics)
	}
}

func TestAssemblyAdviseWithoutLinksSkipsJev(t *testing.T) {
	handler, client := assemblyTestSetup(t, jevTestFixture(), jevTestDefaultSecret)

	graph := assemblyTestGraph()
	graph.Links = graph.Links[:1]

	recorder := assemblyTestAdvise(handler, assemblyTestBody(t, graph))
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}

	response := assemblyTestDecodeAdvise(t, recorder)
	if len(response.Advisories) != 0 || response.Fallback {
		t.Fatalf("expected no advisories and no fallback, got %+v", response)
	}

	if client.linkCalls != 0 {
		t.Fatalf("expected no Jev calls, got %d", client.linkCalls)
	}
}

func TestAssemblyAdviseFallsBackWhenJevUnavailable(t *testing.T) {
	handler, client := assemblyTestSetup(t, jevTestFixture(), map[string]map[string]string{})

	recorder := assemblyTestAdvise(handler, assemblyTestBody(t, assemblyTestGraph()))
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}

	response := assemblyTestDecodeAdvise(t, recorder)
	if !response.Fallback || response.Notice != agentAssemblyJevUnavailableNotice {
		t.Fatalf("expected fallback with notice, got fallback=%t notice=%q", response.Fallback, response.Notice)
	}

	if len(response.Advisories) != 2 {
		t.Fatalf("expected 2 deterministic advisories, got %d", len(response.Advisories))
	}

	for _, advisory := range response.Advisories {
		if advisory.Source != agentAssemblyDeterministicSource {
			t.Fatalf("expected deterministic source, got %q", advisory.Source)
		}
	}

	if client.linkCalls != 0 {
		t.Fatalf("expected no Jev calls, got %d", client.linkCalls)
	}
}

func TestAssemblyAdviseFallsBackWhenJevCallFails(t *testing.T) {
	handler, client := assemblyTestSetup(t, jevTestFixture(), jevTestDefaultSecret)
	client.linkErr = errors.New("jev down")

	recorder := assemblyTestAdvise(handler, assemblyTestBody(t, assemblyTestGraph()))
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}

	response := assemblyTestDecodeAdvise(t, recorder)
	if !response.Fallback || response.Notice == "" {
		t.Fatalf("expected fallback with notice, got %+v", response)
	}

	if strings.Contains(recorder.Body.String(), "jev down") {
		t.Fatalf("Jev error text leaked into the response")
	}
}

func TestAssemblyAdviseHidesUnavailableReferences(t *testing.T) {
	handler, _ := assemblyTestSetup(t, jevTestFixture(), jevTestDefaultSecret)

	graph := assemblyTestGraph()
	graph.Nodes = append(graph.Nodes,
		agentassembly.Node{ID: "hidden", Kind: agentassembly.KindSkill, Ref: assemblyTestRef("internal-skill"), Label: "Hidden"},
		agentassembly.Node{ID: "missing", Kind: agentassembly.KindSkill, Ref: assemblyTestRef("missing-skill"), Label: "Missing"},
	)

	recorder := assemblyTestAdvise(handler, assemblyTestBody(t, graph))
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}

	body := recorder.Body.String()
	for _, leaked := range []string{"internal-skill", "missing-skill"} {
		if strings.Contains(body, leaked) {
			t.Fatalf("response leaked %q: %s", leaked, body)
		}
	}

	response := assemblyTestDecodeAdvise(t, recorder)
	unresolved := map[string]bool{}
	for _, diag := range response.Diagnostics {
		if diag.Code == "ref_unresolved" {
			unresolved[diag.NodeID] = true
		}
	}

	if !unresolved["hidden"] || !unresolved["missing"] {
		t.Fatalf("expected ref_unresolved for hidden and missing nodes, got %+v", response.Diagnostics)
	}
}

func TestAssemblyAdviseWithJevDeterministicForUnresolvedEndpoint(t *testing.T) {
	fixture := jevTestFixture()
	api := jevTestAPI(t, jevTestDefaultSecret, fixture)
	browseAgentTestSetup(t, api, true, false)

	client := &fakeJev{}
	handler := newJevAgentHandler(client, "jev-default")
	cs := jevTestClientset(t, api)
	graph := assemblyTestGraph()
	resolved := map[string]AgentCatalogItem{
		"planner": {Kind: agentCatalogKindAgent, Namespace: "team", Name: "public-agent"},
		"worker":  {Kind: agentCatalogKindAgent, Namespace: "team", Name: "worker-agent"},
	}
	links := []agentassembly.Link{
		{ID: "delegate-worker", From: "planner", To: "worker", Type: agentassembly.LinkDelegates, Mode: agentassembly.ModeHandoff, Context: agentassembly.ContextFullTranscript},
		{ID: "retry-gone", From: "worker", To: "gone", Type: agentassembly.LinkRetry},
	}

	advice, ok := handler.adviseWithJev(context.Background(), cs, nil, graph, resolved, links)
	if !ok {
		t.Fatalf("expected Jev advice")
	}

	if client.linkCalls != 1 {
		t.Fatalf("expected one Jev call for the resolved link, got %d", client.linkCalls)
	}

	if len(advice.advisories) != 2 {
		t.Fatalf("expected 2 advisories, got %d", len(advice.advisories))
	}

	if advice.advisories[1].Source != agentAssemblyDeterministicSource {
		t.Fatalf("expected deterministic advice for the unresolved link, got %q", advice.advisories[1].Source)
	}
}

func TestAssemblyAdviseWithJevFlagsExfiltrationRisk(t *testing.T) {
	fixture := jevTestFixture()
	api := jevTestAPI(t, jevTestDefaultSecret, fixture)
	browseAgentTestSetup(t, api, true, false)

	client := &fakeJev{linkFlags: []string{jev.FlagExfiltrationRisk}}
	handler := newJevAgentHandler(client, "jev-default")
	cs := jevTestClientset(t, api)

	graph := assemblyTestGraph()
	graph.Nodes = append(graph.Nodes, agentassembly.Node{
		ID: "github", Kind: agentassembly.KindMCPServer, Ref: assemblyTestRef("github"), Label: "GitHub",
	})
	graph.Links = append(graph.Links, agentassembly.Link{
		ID: "calls-github", From: "worker", To: "github", Type: agentassembly.LinkCalls, Tools: []string{"issues"},
	})

	resolved := map[string]AgentCatalogItem{
		"planner": {Kind: agentCatalogKindAgent, Namespace: "team", Name: "public-agent"},
		"worker":  {Kind: agentCatalogKindAgent, Namespace: "team", Name: "worker-agent"},
		"github":  {Kind: agentCatalogKindMCPServer, Namespace: "team", Name: "github", RiskLevel: "low"},
	}
	links := []agentassembly.Link{
		{ID: "delegate-worker", From: "planner", To: "worker", Type: agentassembly.LinkDelegates, Mode: agentassembly.ModeSubagent, Context: agentassembly.ContextSummary},
	}

	advice, ok := handler.adviseWithJev(context.Background(), cs, nil, graph, resolved, links)
	if !ok {
		t.Fatalf("expected Jev advice")
	}

	if !advice.flagged[agentassembly.RefKey("team", "github")] {
		t.Fatalf("expected the MCP server called by the delegate target to be flagged, got %+v", advice.flagged)
	}
}

func TestAssemblyExportReturnsArchive(t *testing.T) {
	assemblyTestSetup(t, jevTestFixture(), jevTestDefaultSecret)

	graph := assemblyTestGraph()
	graph.Nodes[0].Ref.Version = "latest"

	recorder := assemblyTestExport(assemblyTestBody(t, graph))
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
	}

	if got := recorder.Header().Get("Content-Type"); got != "application/zip" {
		t.Fatalf("expected application/zip, got %q", got)
	}

	if got := recorder.Header().Get("Content-Disposition"); !strings.Contains(got, "agent-assembly.zip") {
		t.Fatalf("expected agent-assembly.zip attachment, got %q", got)
	}

	files := assemblyTestUnzip(t, recorder.Body.Bytes())
	for _, name := range []string{"opendepot.hcl", "README.md"} {
		if _, ok := files[name]; !ok {
			t.Fatalf("archive is missing %s; files: %v", name, assemblyTestFileNames(files))
		}
	}

	if _, ok := files["assembly.json"]; ok {
		t.Fatalf("archive must not contain assembly.json; files: %v", assemblyTestFileNames(files))
	}

	if len(files) <= 3 {
		t.Fatalf("archive holds no platform agent files; files: %v", assemblyTestFileNames(files))
	}

	parsed, err := agentassembly.ParseHCL(files["opendepot.hcl"])
	if err != nil {
		t.Fatalf("parse opendepot.hcl: %v", err)
	}

	if parsed.Nodes[0].Ref.Version != "1.0.0" {
		t.Fatalf("expected the latest version pinned to 1.0.0, got %q", parsed.Nodes[0].Ref.Version)
	}

	digest, err := agentassembly.Digest(parsed)
	if err != nil {
		t.Fatalf("digest parsed opendepot.hcl: %v", err)
	}

	if !strings.Contains(string(files["README.md"]), "Assembly digest: "+digest+"\n") {
		t.Fatalf("opendepot.hcl digest %q does not match the pinned digest in README.md", digest)
	}

	if !strings.Contains(string(files["README.md"]), digest) {
		t.Fatalf("README.md does not name the assembly digest")
	}

	if !strings.Contains(string(files["README.md"]), "opendepot assembly route") {
		t.Fatalf("README.md does not explain the route command")
	}

	if !strings.Contains(string(files["opendepot.hcl"]), assemblyTestRegistryHost) {
		t.Fatalf("opendepot.hcl does not reference the registry host")
	}
}

// assemblyTestFileNames returns the sorted-enough list of archive names for failure messages.
func assemblyTestFileNames(files map[string][]byte) []string {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}

	return names
}

func TestAssemblyExportTargets(t *testing.T) {
	assemblyTestSetup(t, jevTestFixture(), jevTestDefaultSecret)

	for _, target := range []string{agentassembly.TargetClaude, agentassembly.TargetAgentsMD} {
		t.Run(target, func(t *testing.T) {
			graph := assemblyTestGraph()
			graph.Target = target

			recorder := assemblyTestExport(assemblyTestBody(t, graph))
			if recorder.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d: %s", recorder.Code, recorder.Body.String())
			}

			files := assemblyTestUnzip(t, recorder.Body.Bytes())
			if !strings.Contains(string(files["README.md"]), "Target: "+target) {
				t.Fatalf("README.md does not name target %q", target)
			}
		})
	}
}

func TestAssemblyExportRejectsInvalidValidation(t *testing.T) {
	placeholder := assemblyTestGraph()
	placeholder.Nodes = append(placeholder.Nodes, agentassembly.Node{
		ID: "todo", Kind: agentassembly.KindAgent, Label: "Todo",
		Placeholder: &agentassembly.Placeholder{Description: "choose an agent"},
	})

	hidden := assemblyTestGraph()
	hidden.Nodes[2].Ref = assemblyTestRef("internal-skill")

	unpinned := assemblyTestGraph()
	unpinned.Nodes[2].Ref.Version = "9.9.9"

	cases := []struct {
		name  string
		graph agentassembly.Document
	}{
		{name: "placeholder", graph: placeholder},
		{name: "hidden reference", graph: hidden},
		{name: "unavailable version", graph: unpinned},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assemblyTestSetup(t, jevTestFixture(), jevTestDefaultSecret)

			recorder := assemblyTestExport(assemblyTestBody(t, tc.graph))
			if recorder.Code != http.StatusUnprocessableEntity && recorder.Code != http.StatusBadRequest {
				t.Fatalf("expected 422 or 400, got %d: %s", recorder.Code, recorder.Body.String())
			}

			if strings.Contains(recorder.Body.String(), "internal-skill") {
				t.Fatalf("response leaked a hidden reference: %s", recorder.Body.String())
			}
		})
	}
}

func TestAssemblyExportHiddenReferenceIsValidationFailure(t *testing.T) {
	assemblyTestSetup(t, jevTestFixture(), jevTestDefaultSecret)

	graph := assemblyTestGraph()
	graph.Nodes[2].Ref = assemblyTestRef("internal-skill")

	recorder := assemblyTestExport(assemblyTestBody(t, graph))
	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d: %s", recorder.Code, recorder.Body.String())
	}

	response := assemblyTestDecodeError(t, recorder)
	if response.Error != "validation_failed" || len(response.Diagnostics) == 0 {
		t.Fatalf("expected validation_failed with diagnostics, got %+v", response)
	}
}

func TestAssemblyExportRejectsInvalidTarget(t *testing.T) {
	assemblyTestSetup(t, jevTestFixture(), jevTestDefaultSecret)

	graph := assemblyTestGraph()
	graph.Target = "bogus"

	recorder := assemblyTestExport(assemblyTestBody(t, graph))
	if recorder.Code == http.StatusOK {
		t.Fatalf("expected an export failure for an unknown target")
	}
}

func TestAssemblyExportRejectsMalformedRequests(t *testing.T) {
	assemblyTestSetup(t, jevTestFixture(), jevTestDefaultSecret)
	assemblyTestWithLimits(t, 16, 100)

	if recorder := assemblyTestExport(assemblyTestBody(t, assemblyTestGraph())); recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for an oversized body, got %d", recorder.Code)
	}

	assemblyTestWithLimits(t, 2<<20, 1)
	if recorder := assemblyTestExport(assemblyTestBody(t, assemblyTestGraph())); recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for too many nodes, got %d", recorder.Code)
	}

	assemblyTestWithLimits(t, 2<<20, 100)
	if recorder := assemblyTestExport("{"); recorder.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for malformed JSON, got %d", recorder.Code)
	}

	if recorder := assemblyTestExport(assemblyTestBody(t, assemblyTestGraph()) + " {}"); recorder.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for trailing data, got %d", recorder.Code)
	}
}

func TestAssemblyExportCatalogFailures(t *testing.T) {
	for _, failing := range []string{"versions", "skills"} {
		t.Run(failing, func(t *testing.T) {
			fixture := jevTestFixture()
			fixture.failing = failing
			assemblyTestSetup(t, fixture, jevTestDefaultSecret)

			recorder := assemblyTestExport(assemblyTestBody(t, assemblyTestGraph()))
			if recorder.Code != http.StatusInternalServerError {
				t.Fatalf("expected 500, got %d: %s", recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestAssemblyAdviseCatalogFailure(t *testing.T) {
	fixture := jevTestFixture()
	fixture.failing = "skills"
	handler, _ := assemblyTestSetup(t, fixture, jevTestDefaultSecret)

	recorder := assemblyTestAdvise(handler, assemblyTestBody(t, assemblyTestGraph()))
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestAssemblyClientFailures(t *testing.T) {
	handler, _ := assemblyTestSetup(t, jevTestFixture(), jevTestDefaultSecret)

	originalInClusterConfig := inClusterConfig
	inClusterConfig = func() (*rest.Config, error) {
		return nil, errors.New("no in-cluster config")
	}
	t.Cleanup(func() { inClusterConfig = originalInClusterConfig })

	if recorder := assemblyTestAdvise(handler, assemblyTestBody(t, assemblyTestGraph())); recorder.Code != http.StatusInternalServerError {
		t.Fatalf("advise: expected 500, got %d", recorder.Code)
	}

	if recorder := assemblyTestExport(assemblyTestBody(t, assemblyTestGraph())); recorder.Code != http.StatusInternalServerError {
		t.Fatalf("export: expected 500, got %d", recorder.Code)
	}
}

func TestBuildAgentAssemblyArchiveRejectsUnknownTarget(t *testing.T) {
	graph := assemblyTestGraph()
	graph.Target = "bogus"

	if _, err := buildAgentAssemblyArchive(graph, assemblyTestRegistryHost); err == nil {
		t.Fatalf("expected an error for an unknown target")
	}
}

func TestAgentAssemblyScanFlags(t *testing.T) {
	resolved := map[string]AgentCatalogItem{
		"critical": {Kind: agentCatalogKindMCPServer, Namespace: "team", Name: "a", RiskLevel: "Critical"},
		"high":     {Kind: agentCatalogKindMCPServer, Namespace: "team", Name: "b", RiskLevel: "high"},
		"low":      {Kind: agentCatalogKindMCPServer, Namespace: "team", Name: "c", RiskLevel: "low"},
		"skill":    {Kind: agentCatalogKindSkill, Namespace: "team", Name: "d", RiskLevel: "high"},
	}

	flagged := agentAssemblyScanFlags(resolved)
	if len(flagged) != 2 || !flagged[agentassembly.RefKey("team", "a")] || !flagged[agentassembly.RefKey("team", "b")] {
		t.Fatalf("expected only high and critical MCP servers to be flagged, got %+v", flagged)
	}
}

func TestMergeAgentAssemblyFlags(t *testing.T) {
	merged := mergeAgentAssemblyFlags(map[string]bool{"a": true}, map[string]bool{"b": true})
	if len(merged) != 2 || !merged["a"] || !merged["b"] {
		t.Fatalf("expected the union of both sets, got %+v", merged)
	}
}

func TestAgentAssemblyAdvisable(t *testing.T) {
	links := agentAssemblyAdvisable(assemblyTestGraph())
	if len(links) != 2 {
		t.Fatalf("expected delegates and retry links only, got %d", len(links))
	}

	for _, link := range links {
		if link.Type != agentassembly.LinkDelegates && link.Type != agentassembly.LinkRetry {
			t.Fatalf("unexpected advisable link type %q", link.Type)
		}
	}
}

func TestAgentAssemblyCatalogKind(t *testing.T) {
	cases := map[string]string{
		agentassembly.KindAgent:     agentCatalogKindAgent,
		agentassembly.KindSkill:     agentCatalogKindSkill,
		agentassembly.KindMCPServer: agentCatalogKindMCPServer,
	}

	for nodeKind, want := range cases {
		got, ok := agentAssemblyCatalogKind(nodeKind)
		if !ok || got != want {
			t.Fatalf("node kind %q: expected %q, got %q (ok=%t)", nodeKind, want, got, ok)
		}
	}

	if _, ok := agentAssemblyCatalogKind("unknown"); ok {
		t.Fatalf("expected an unknown node kind to be rejected")
	}
}

func TestAgentAssemblyResolveNodesSkipsPlaceholders(t *testing.T) {
	graph := assemblyTestGraph()
	graph.Nodes = append(graph.Nodes,
		agentassembly.Node{ID: "todo", Kind: agentassembly.KindAgent, Placeholder: &agentassembly.Placeholder{Description: "choose"}},
		agentassembly.Node{ID: "odd", Kind: "unknown", Ref: assemblyTestRef("public-skill")},
	)

	items := []AgentCatalogItem{
		{Kind: agentCatalogKindAgent, Namespace: "team", Name: "public-agent", Status: AgentAvailabilityAvailable},
	}

	resolved, diags := agentAssemblyResolveNodes(graph, items)
	if _, ok := resolved["planner"]; !ok {
		t.Fatalf("expected the available planner to resolve")
	}

	if _, ok := resolved["todo"]; ok {
		t.Fatalf("placeholder must not resolve")
	}

	unresolved := map[string]bool{}
	for _, diag := range diags {
		unresolved[diag.NodeID] = true
	}

	if !unresolved["odd"] || !unresolved["worker"] || unresolved["todo"] {
		t.Fatalf("unexpected unresolved nodes: %+v", diags)
	}
}

func TestAgentAssemblyEdgesAndProfile(t *testing.T) {
	graph := assemblyTestGraph()
	graph.Nodes = append(graph.Nodes, agentassembly.Node{ID: "github", Kind: agentassembly.KindMCPServer, Ref: assemblyTestRef("github")})
	graph.Links = append(graph.Links, agentassembly.Link{ID: "calls-github", From: "planner", To: "github", Type: agentassembly.LinkCalls, Tools: []string{"x"}})

	resolved := map[string]AgentCatalogItem{
		"planner": {Kind: agentCatalogKindAgent, Namespace: "team", Name: "public-agent", Description: "plans"},
		"notes":   {Kind: agentCatalogKindSkill, Namespace: "team", Name: "public-skill", Description: "notes"},
		"github":  {Kind: agentCatalogKindMCPServer, Namespace: "team", Name: "github"},
	}

	profile := agentAssemblyProfile(graph, resolved, "planner", resolved["planner"])
	if profile.Name != "public-agent" || profile.Description != "plans" {
		t.Fatalf("unexpected profile identity: %+v", profile)
	}

	if len(profile.Tools) != 1 || profile.Tools[0] != "github" {
		t.Fatalf("expected the MCP server as a tool, got %+v", profile.Tools)
	}

	if len(profile.Skills) != 1 || profile.Skills[0].Name != "public-skill" {
		t.Fatalf("expected the skill, got %+v", profile.Skills)
	}

	if edges := agentAssemblyEdges(graph, resolved, "planner", agentassembly.LinkUses); len(edges) != 1 {
		t.Fatalf("expected one uses edge, got %d", len(edges))
	}
}

func TestAgentAssemblyDeterministicAdvisoryDefaults(t *testing.T) {
	defaults := agentAssemblyDeterministicAdvisory(agentassembly.Link{ID: "l", From: "a", To: "b", Type: agentassembly.LinkRetry})
	if defaults.Mode != agentassembly.ModeSubagent || defaults.Context != agentassembly.ContextTaskOnly {
		t.Fatalf("expected subagent and task-only defaults, got %+v", defaults)
	}

	authored := agentAssemblyDeterministicAdvisory(agentassembly.Link{
		ID: "l", From: "a", To: "b", Type: agentassembly.LinkDelegates, Mode: agentassembly.ModeHandoff, Context: agentassembly.ContextFullTranscript,
	})
	if authored.Mode != agentassembly.ModeHandoff || authored.Context != agentassembly.ContextFullTranscript || authored.Source != agentAssemblyDeterministicSource {
		t.Fatalf("expected authored values, got %+v", authored)
	}

	if advisories := agentAssemblyDeterministicAdvisories([]agentassembly.Link{{ID: "l"}, {ID: "m"}}); len(advisories) != 2 {
		t.Fatalf("expected one advisory per link, got %d", len(advisories))
	}
}

func TestAgentAssemblyExactVersion(t *testing.T) {
	item := AgentCatalogItem{Kind: agentCatalogKindAgent, Namespace: "team", Name: "public-agent", LatestVersion: "1.0.0"}
	versions := []opendepotv1alpha1.Version{
		agentCatalogVersion(opendepotv1alpha1.OpenDepotAgent, "team", "public-agent", "1.0.0", true),
	}

	if version, ok := agentAssemblyExactVersion(item, "", versions); !ok || version != "1.0.0" {
		t.Fatalf("empty constraint should pin latest, got %q %t", version, ok)
	}

	if version, ok := agentAssemblyExactVersion(item, "latest", versions); !ok || version != "1.0.0" {
		t.Fatalf("latest constraint should pin latest, got %q %t", version, ok)
	}

	if version, ok := agentAssemblyExactVersion(item, "1.0.0", versions); !ok || version != "1.0.0" {
		t.Fatalf("exact constraint should match, got %q %t", version, ok)
	}

	if _, ok := agentAssemblyExactVersion(item, "9.9.9", versions); ok {
		t.Fatalf("an absent version must not match")
	}

	if _, ok := agentAssemblyExactVersion(AgentCatalogItem{Kind: agentCatalogKindAgent, Namespace: "team", Name: "public-agent"}, "", versions); ok {
		t.Fatalf("an item without a latest version must not pin")
	}
}

func TestAgentAssemblyPinVersionsReportsUnpinnable(t *testing.T) {
	graph := assemblyTestGraph()
	graph.Nodes[2].Ref.Version = "9.9.9"

	resolved := map[string]AgentCatalogItem{
		"planner": {Kind: agentCatalogKindAgent, Namespace: "team", Name: "public-agent", LatestVersion: "1.0.0"},
		"notes":   {Kind: agentCatalogKindSkill, Namespace: "team", Name: "public-skill", LatestVersion: "1.0.0"},
	}
	versions := []opendepotv1alpha1.Version{
		agentCatalogVersion(opendepotv1alpha1.OpenDepotAgent, "team", "public-agent", "1.0.0", true),
		agentCatalogVersion(opendepotv1alpha1.OpenDepotSkill, "team", "public-skill", "1.0.0", true),
	}

	pinned, diags := agentAssemblyPinVersions(graph, resolved, versions)
	if len(diags) != 1 || diags[0].NodeID != "notes" {
		t.Fatalf("expected one unresolved diagnostic for notes, got %+v", diags)
	}

	if pinned.Nodes[0].Ref.Version != "1.0.0" {
		t.Fatalf("expected the planner pinned to 1.0.0, got %q", pinned.Nodes[0].Ref.Version)
	}

	if graph.Nodes[0].Ref.Version != "1.0.0" || graph.Nodes[2].Ref.Version != "9.9.9" {
		t.Fatalf("pinning must not mutate the caller's graph")
	}
}

func TestAgentAssemblyDiagnosticsPath(t *testing.T) {
	diags := agentAssemblyDiagnostics([]agentassembly.Diagnostic{
		{Code: "x", Message: "node", NodeID: "n1"},
		{Code: "y", Message: "link", LinkID: "l1"},
	})

	if diags[0].Path != "" || diags[0].NodeID != "n1" {
		t.Fatalf("unexpected node diagnostic: %+v", diags[0])
	}

	if diags[1].Path != "links/l1" {
		t.Fatalf("expected links/l1 path, got %q", diags[1].Path)
	}
}

func TestAgentAssemblyReadme(t *testing.T) {
	readme := agentAssemblyReadme("sha256:abc", agentassembly.TargetClaude)

	for _, want := range []string{"sha256:abc", "Target: claude", "opendepot assembly route", ".claude/settings.json", "--format claude-hook", "verified with the real model (Step 16b) and payload replay (Step 16a) (delegation and skill)"} {
		if !strings.Contains(readme, want) {
			t.Fatalf("README missing %q", want)
		}
	}

	for _, unwanted := range []string{".codex/hooks.json", ".grok/hooks", "--from", "--to"} {
		if strings.Contains(readme, unwanted) {
			t.Fatalf("claude README must not contain %q", unwanted)
		}
	}
}

func TestAgentAssemblyReadmeHookPerTarget(t *testing.T) {
	tests := []struct {
		target string
		path   string
		format string
		label  string
		trust  string
	}{
		{agentassembly.TargetCopilot, ".github/hooks/opendepot.json", "copilot-hook", "verified with the real model (Step 16b) and payload replay (Step 16a) (delegation; skill not verified)", "Headless runs need --trust-folder for the repo hooks to load. Interactive trust prompts are not checked; check the Copilot CLI if it asks."},
		{agentassembly.TargetClaude, ".claude/settings.json", "claude-hook", "verified with the real model (Step 16b) and payload replay (Step 16a) (delegation and skill)", "Trust prompt behavior for the Claude Code hook is unverified; check Claude Code if it asks."},
		{agentassembly.TargetCodex, ".codex/hooks.json", "claude-hook", "payload replay (Step 16a) PASS; live gate (16b) PASS (delegation gate, worker spawn not observed; skill via Bash)", "Run /hooks in Codex to review and trust the hook before it runs."},
		{agentassembly.TargetGrok, ".grok/hooks/opendepot.json", "grok-hook", "verified with the real model (Step 16b) and payload replay (Step 16a) (delegation and skill)", "Run /hooks-trust in Grok to trust the hook before it runs."},
		{agentassembly.TargetAntigravity, ".agents/hooks.json", "antigravity-hook", "verified with the real model (Step 16b) and payload replay (Step 16a) (delegation and skill)", "Trust prompt behavior for the Antigravity hook is unverified; check Antigravity if it asks."},
	}

	for _, tt := range tests {
		t.Run(tt.target, func(t *testing.T) {
			readme := agentAssemblyReadme("sha256:abc", tt.target)

			for _, want := range []string{
				"## Hook",
				"merges them with any hook entries already in that file. It",
				"does not replace the file.",
				"Apply substitutes the root agent ID for the <root> placeholder",
				tt.path,
				"--digest sha256:abc --root <root> --format " + tt.format,
				"- --digest: the digest recorded at apply. Hook formats require it and deny when it is empty.",
				"- 2: the call is denied, for the text format only.",
				"- 1: the check did not run because of an error. This is not a deny.",
				"Declared:",
				"Undeclared:",
				"OpenDepot never writes a trust store",
				tt.trust,
				"Verification: " + tt.label,
			} {
				if !strings.Contains(readme, want) {
					t.Fatalf("README missing %q", want)
				}
			}

			for _, unwanted := range []string{"Copy the hook file", "if it asks before the first run"} {
				if strings.Contains(readme, unwanted) {
					t.Fatalf("README must not contain %q", unwanted)
				}
			}
		})
	}

	readme := agentAssemblyReadme("sha256:abc", agentassembly.TargetAgentsMD)

	for _, unwanted := range []string{"## Hook", "Verification:", "--format"} {
		if strings.Contains(readme, unwanted) {
			t.Fatalf("agents-md README must not contain %q", unwanted)
		}
	}
}
