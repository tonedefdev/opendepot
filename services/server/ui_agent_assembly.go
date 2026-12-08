package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"k8s.io/client-go/kubernetes"

	opendepotv1alpha1 "github.com/tonedefdev/opendepot/api/v1alpha1"
	"github.com/tonedefdev/opendepot/pkg/agentassembly"
	"github.com/tonedefdev/opendepot/pkg/hclschema/assemblyexport"
	"github.com/tonedefdev/opendepot/pkg/jev"
	opendepotUtils "github.com/tonedefdev/opendepot/pkg/utils"
)

// agentAssemblyMaxAdviseLinks caps the delegates and retry links that one advise request may send to Jev.
const agentAssemblyMaxAdviseLinks = 32

// agentAssemblyAdvisedSource and agentAssemblyDeterministicSource mark where an advisory came from.
const (
	agentAssemblyAdvisedSource       = "jev"
	agentAssemblyDeterministicSource = "deterministic"
)

// agentAssemblyJevUnavailableNotice tells the caller that the advice is deterministic because Jev was not used.
const agentAssemblyJevUnavailableNotice = "Jev is unavailable. Advice is deterministic and based on the authored graph only."

// agentAssemblyFlaggedRiskLevels are the scan risk levels that flag an MCP server as unsafe for full transcripts.
var agentAssemblyFlaggedRiskLevels = map[string]bool{"high": true, "critical": true}

// agentAssemblyGraphRequest is the body of the assembly advise and export endpoints.
type agentAssemblyGraphRequest struct {
	Graph agentassembly.Document `json:"graph"`
}

// agentAssemblyAdvisory is the advice for one delegates or retry link.
type agentAssemblyAdvisory struct {
	LinkID                  string   `json:"linkId"`
	From                    string   `json:"from"`
	To                      string   `json:"to"`
	Type                    string   `json:"type"`
	Source                  string   `json:"source"`
	Mode                    string   `json:"mode"`
	Context                 string   `json:"context"`
	ExfiltrationProbability float64  `json:"exfiltrationProbability,omitempty"`
	OverlapProbability      float64  `json:"overlapProbability,omitempty"`
	RiskFlags               []string `json:"riskFlags,omitempty"`
}

// agentAssemblyAdviseResponse is the body returned by the assembly advise endpoint.
type agentAssemblyAdviseResponse struct {
	Model       string                      `json:"model,omitempty"`
	Fallback    bool                        `json:"fallback"`
	Notice      string                      `json:"notice,omitempty"`
	Advisories  []agentAssemblyAdvisory     `json:"advisories"`
	Diagnostics []assemblyexport.Diagnostic `json:"diagnostics"`
}

// jevAgentAdvice is the result of advising every link through Jev.
type jevAgentAdvice struct {
	advisories []agentAssemblyAdvisory
	flagged    map[string]bool
	model      string
}

// HandleAssemblyAdvise serves POST /opendepot/ui/v1/assembly/agent/advise. It validates the graph, resolves every node
// against the caller's visibility, and returns one advisory per delegates or retry link. Jev is called once per link.
// When Jev is unavailable, the response holds deterministic advice and a notice.
func (h *jevAgentHandler) HandleAssemblyAdvise(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")

	graph, ok := decodeAgentAssemblyGraph(w, r)
	if !ok {
		return
	}

	advisable := agentAssemblyAdvisable(graph)
	if len(advisable) > agentAssemblyMaxAdviseLinks {
		writeAssemblyError(w, http.StatusBadRequest, assemblyexport.ErrorResponse{
			Error:   "too_many_links",
			Message: fmt.Sprintf("Assembly advice accepts at most %d delegates or retry links", agentAssemblyMaxAdviseLinks),
		})

		return
	}

	binding, allAccess, ok := browseAuthCheck(w, r)
	if !ok {
		return
	}

	cs, err := browseSAClient()
	if err != nil {
		writeAssemblyError(w, http.StatusInternalServerError, assemblyexport.ErrorResponse{Error: "internal_error", Message: "Failed to create the service account client"})

		return
	}

	items, err := buildAgentCatalogItems(cs, r, "", binding, allAccess)
	if err != nil {
		writeAssemblyError(w, http.StatusInternalServerError, assemblyexport.ErrorResponse{Error: "internal_error", Message: "Failed to list the catalog"})

		return
	}

	resolved, unresolved := agentAssemblyResolveNodes(graph, items)
	scanFlags := agentAssemblyScanFlags(resolved)

	if _, err := agentassembly.Validate(graph, agentassembly.Options{FlaggedMCPServers: scanFlags}); err != nil {
		writeAssemblyError(w, http.StatusBadRequest, assemblyexport.ErrorResponse{Error: "invalid_graph", Message: err.Error()})

		return
	}

	response := agentAssemblyAdviseResponse{
		Advisories: agentAssemblyDeterministicAdvisories(advisable),
	}
	flagged := scanFlags

	if len(advisable) > 0 {
		advice, ok := h.adviseWithJev(r.Context(), cs, binding, graph, resolved, advisable)
		if ok {
			response.Advisories = advice.advisories
			response.Model = advice.model
			flagged = mergeAgentAssemblyFlags(scanFlags, advice.flagged)
		} else {
			response.Fallback = true
			response.Notice = agentAssemblyJevUnavailableNotice
		}
	}

	diags, err := agentassembly.Validate(graph, agentassembly.Options{FlaggedMCPServers: flagged})
	if err != nil {
		writeAssemblyError(w, http.StatusBadRequest, assemblyexport.ErrorResponse{Error: "invalid_graph", Message: err.Error()})

		return
	}

	response.Diagnostics = agentAssemblyDiagnostics(append(unresolved, diags...))
	writeJSONValue(w, http.StatusOK, response)
}

// adviseWithJev calls Jev once for each advisable link whose endpoints resolve. It reports false when Jev is
// unavailable, so the caller falls back to deterministic advice for the whole request.
func (h *jevAgentHandler) adviseWithJev(ctx context.Context, cs *kubernetes.Clientset, binding *opendepotv1alpha1.GroupBinding, graph agentassembly.Document, resolved map[string]AgentCatalogItem, links []agentassembly.Link) (jevAgentAdvice, bool) {
	token, err := resolveJevToken(ctx, cs, binding, h.defaultSecretName)
	if err != nil {
		return jevAgentAdvice{}, false
	}

	advice := jevAgentAdvice{
		advisories: make([]agentAssemblyAdvisory, 0, len(links)),
		flagged:    make(map[string]bool),
	}

	for _, link := range links {
		from, fromOK := resolved[link.From]
		to, toOK := resolved[link.To]
		if !fromOK || !toOK {
			advice.advisories = append(advice.advisories, agentAssemblyDeterministicAdvisory(link))

			continue
		}

		result, err := h.jev.AdviseLink(ctx, token,
			agentAssemblyProfile(graph, resolved, link.From, from),
			agentAssemblyProfile(graph, resolved, link.To, to))
		if err != nil {
			logger.Info("jev: link advice unavailable; using deterministic advice", "links", len(links))

			return jevAgentAdvice{}, false
		}

		if slices.Contains(result.RiskFlags, jev.FlagExfiltrationRisk) {
			for _, item := range agentAssemblyEdges(graph, resolved, link.To, agentassembly.LinkCalls) {
				if item.Kind == agentCatalogKindMCPServer {
					advice.flagged[agentassembly.RefKey(item.Namespace, item.Name)] = true
				}
			}
		}

		advice.model = result.Model
		advice.advisories = append(advice.advisories, agentAssemblyAdvisory{
			LinkID:                  link.ID,
			From:                    link.From,
			To:                      link.To,
			Type:                    link.Type,
			Source:                  agentAssemblyAdvisedSource,
			Mode:                    result.RecommendedMode,
			Context:                 result.RecommendedContext,
			ExfiltrationProbability: result.ExfiltrationProbability,
			OverlapProbability:      result.OverlapProbability,
			RiskFlags:               result.RiskFlags,
		})
	}

	logger.Info("jev: assembly advice", "model", advice.model, "links", len(links))

	return advice, true
}

// agentAssemblyExportTargets are the harnesses an assembly export can render. An export renders only the harness
// named in the request target, and an empty or unknown target is rejected before the catalog is read.
var agentAssemblyExportTargets = []string{
	agentassembly.TargetCopilot,
	agentassembly.TargetClaude,
	agentassembly.TargetCodex,
	agentassembly.TargetGrok,
	agentassembly.TargetAntigravity,
	agentassembly.TargetAgentsMD,
}

// handleAgentAssemblyExport serves POST /opendepot/ui/v1/assembly/agent/export. It validates the graph for export, pins
// every reference to an exact servable version, and returns agent-assembly.zip with the rendered platform files,
// opendepot.hcl, assembly.json, and README.md.
func handleAgentAssemblyExport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")

	graph, ok := decodeAgentAssemblyGraph(w, r)
	if !ok {
		return
	}

	if !slices.Contains(agentAssemblyExportTargets, graph.Target) {
		writeAssemblyError(w, http.StatusBadRequest, assemblyexport.ErrorResponse{
			Error:       "invalid_request",
			Message:     "Assembly export target must be copilot, claude, codex, grok, antigravity, or agents-md",
			Diagnostics: []assemblyexport.Diagnostic{{Code: "invalid_target", Message: "target is empty or not supported"}},
		})

		return
	}

	binding, allAccess, ok := browseAuthCheck(w, r)
	if !ok {
		return
	}

	cs, err := browseSAClient()
	if err != nil {
		writeAssemblyError(w, http.StatusInternalServerError, assemblyexport.ErrorResponse{Error: "internal_error", Message: "Failed to create the service account client"})

		return
	}

	items, err := buildAgentCatalogItems(cs, r, "", binding, allAccess)
	if err != nil {
		writeAssemblyError(w, http.StatusInternalServerError, assemblyexport.ErrorResponse{Error: "internal_error", Message: "Failed to list the catalog"})

		return
	}

	versions, err := agentCatalogVersions(cs, r)
	if err != nil {
		writeAssemblyError(w, http.StatusInternalServerError, assemblyexport.ErrorResponse{Error: "internal_error", Message: "Failed to list the versions"})

		return
	}

	resolved, unresolved := agentAssemblyResolveNodes(graph, items)
	pinned, pinDiags := agentAssemblyPinVersions(graph, resolved, versions)
	unresolved = append(unresolved, pinDiags...)

	diags, err := agentassembly.ValidateExport(pinned, agentassembly.Options{FlaggedMCPServers: agentAssemblyScanFlags(resolved)})
	if err != nil {
		writeAssemblyError(w, http.StatusBadRequest, assemblyexport.ErrorResponse{Error: "invalid_graph", Message: err.Error()})

		return
	}

	diags = append(unresolved, diags...)
	if len(diags) > 0 && (agentassembly.HasErrors(diags) || len(unresolved) > 0) {
		writeAssemblyError(w, http.StatusUnprocessableEntity, assemblyexport.ErrorResponse{
			Error:       "validation_failed",
			Message:     "Assembly export has validation errors",
			Diagnostics: agentAssemblyDiagnostics(diags),
		})

		return
	}

	archive, err := buildAgentAssemblyArchive(pinned, *opendepotRegistryHost)
	if err != nil {
		var exportErr *agentassembly.ExportError
		response := assemblyexport.ErrorResponse{Error: "export_failed", Message: "Assembly could not be rendered for the selected target"}
		if errors.As(err, &exportErr) {
			response.Diagnostics = agentAssemblyDiagnostics(exportErr.Diagnostics)
		}

		writeAssemblyError(w, http.StatusUnprocessableEntity, response)

		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="agent-assembly.zip"`)
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(archive); err != nil {
		logger.Error("failed to write agent assembly archive", "error", err)
	}
}

// buildAgentAssemblyArchive renders the pinned graph for its target and packs the files into a ZIP archive.
func buildAgentAssemblyArchive(pinned agentassembly.Document, registryHost string) ([]byte, error) {
	files, err := agentassembly.Render(pinned, pinned.Target)
	if err != nil {
		return nil, fmt.Errorf("render agent assembly: %w", err)
	}

	hcl, err := agentassembly.RenderHCL(pinned, pinned.Target, registryHost)
	if err != nil {
		return nil, fmt.Errorf("render agent assembly hcl: %w", err)
	}

	digest, err := agentassembly.Digest(pinned)
	if err != nil {
		return nil, fmt.Errorf("digest agent assembly: %w", err)
	}

	manifest, err := json.MarshalIndent(agentassembly.AssemblyManifest{Digest: digest, Graph: pinned}, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal agent assembly manifest: %w", err)
	}

	files = append(files,
		agentassembly.File{Path: "opendepot.hcl", Content: hcl},
		agentassembly.File{Path: "assembly.json", Content: append(manifest, '\n')},
		agentassembly.File{Path: "README.md", Content: []byte(agentAssemblyReadme(digest, pinned.Target))},
	)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, file := range files {
		entry, err := zw.Create(file.Path)
		if err != nil {
			return nil, fmt.Errorf("create archive entry: %w", err)
		}

		if _, err := entry.Write(file.Content); err != nil {
			return nil, fmt.Errorf("write archive entry: %w", err)
		}
	}

	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("close archive: %w", err)
	}

	return buf.Bytes(), nil
}

// agentAssemblyHook describes the hook wiring for one harness. The JSON holds a %[1]s placeholder for the route command.
type agentAssemblyHook struct {
	path    string
	format  string
	json    string
	payload string
	deny    string
	trust   string
	label   string
}

// agentAssemblyHooks lists the harnesses that have a hook. agents-md has no hook, so it has no entry.
var agentAssemblyHooks = map[string]agentAssemblyHook{
	agentassembly.TargetCopilot: {
		path:   ".github/hooks/opendepot.json",
		format: "copilot-hook",
		json: `{
  "version": 1,
  "hooks": {
    "preToolUse": [
      {"type": "command", "matcher": "task", "bash": "%[1]s"},
      {"type": "command", "matcher": "skill", "bash": "%[1]s"}
    ]
  }
}`,
		payload: "The route reads the delegation target from agent_type and the skill from skill.",
		deny:    `{"permissionDecision": "deny", "permissionDecisionReason": "..."}`,
		trust:   "Headless runs need --trust-folder for the repo hooks to load. Interactive trust prompts are not checked; check the Copilot CLI if it asks.",
		label:   "verified with the real model (Step 16b) and payload replay (Step 16a) (delegation; skill not verified)",
	},
	agentassembly.TargetClaude: {
		path:   ".claude/settings.json",
		format: "claude-hook",
		json: `{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Agent|Task|Skill",
        "hooks": [{"type": "command", "command": "%[1]s"}]
      }
    ]
  }
}`,
		payload: "The route reads the delegation target from tool_input.subagent_type.",
		deny:    `{"hookSpecificOutput": {"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": "..."}}`,
		trust:   "Trust prompt behavior for the Claude Code hook is unverified; check Claude Code if it asks.",
		label:   "verified with the real model (Step 16b) and payload replay (Step 16a) (delegation and skill)",
	},
	agentassembly.TargetCodex: {
		path:   ".codex/hooks.json",
		format: "claude-hook",
		json: `{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Agent|Skill|Bash|collaborationspawn_agent",
        "hooks": [{"type": "command", "command": "%[1]s"}]
      }
    ]
  }
}`,
		payload: "The route reads the delegation target from tool_input.agent_type and Bash skill reads from tool_input.command.",
		deny:    `{"hookSpecificOutput": {"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": "..."}}`,
		trust:   "Run /hooks in Codex to review and trust the hook before it runs.",
		label:   "payload replay (Step 16a) PASS; live gate (16b) PASS (delegation gate, worker spawn not observed; skill via Bash)",
	},
	agentassembly.TargetGrok: {
		path:   ".grok/hooks/opendepot.json",
		format: "grok-hook",
		json: `{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "spawn_subagent|read_file",
        "hooks": [{"type": "command", "command": "%[1]s"}]
      }
    ]
  }
}`,
		payload: "The route reads the delegation target from tool_input.subagent_type and the skill file from tool_input.target_file.",
		deny:    `{"decision": "deny", "reason": "..."}`,
		trust:   "Run /hooks-trust in Grok to trust the hook before it runs.",
		label:   "verified with the real model (Step 16b) and payload replay (Step 16a) (delegation and skill)",
	},
	agentassembly.TargetAntigravity: {
		path:   ".agents/hooks.json",
		format: "antigravity-hook",
		json: `{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "invoke_subagent|read_file",
        "hooks": [{"type": "command", "command": "%[1]s"}]
      }
    ]
  }
}`,
		payload: "The route reads the delegation target from toolCall.args.TypeName and the skill file from toolCall.args.Path. Antigravity runs the hook from the .agents directory, so the command passes --assembly ../assembly.json, relative to that directory.",
		deny:    `{"decision": "deny", "reason": "..."}`,
		trust:   "Trust prompt behavior for the Antigravity hook is unverified; check Antigravity if it asks.",
		label:   "verified with the real model (Step 16b) and payload replay (Step 16a) (delegation and skill)",
	},
}

// agentAssemblyReadme describes how to install the exported agents and wire the assembly route command.
func agentAssemblyReadme(digest, target string) string {
	return fmt.Sprintf(`# Agent assembly

Assembly digest: %s
Target: %s

## Install

Copy the platform agent files in this archive into your repository, following the path of each file. Copy
opendepot.hcl into the directory where you run OpenDepot, and keep assembly.json next to it.

## Wire the route

The harness hook runs opendepot assembly route for each delegation and skill read. The hook passes the digest from
assembly.json, the root agent ID, and the harness format. The command reads the caller and the target from the hook
payload on stdin and returns whether the call is allowed. Send each delegation and skill read through the route
before the agent runs it.
%s`, digest, target, agentAssemblyHookSection(digest, target))
}

// agentAssemblyHookSection renders the hook file, command, examples, trust step, and verification label for the
// selected harness. It returns an empty string for a harness without a hook.
func agentAssemblyHookSection(digest, target string) string {
	hook, ok := agentAssemblyHooks[target]
	if !ok {
		return ""
	}

	// Antigravity runs the hook from the hook directory, so the assembly path is relative to it.
	assemblyPath := "assembly.json"
	if target == agentassembly.TargetAntigravity {
		assemblyPath = "../assembly.json"
	}

	command := fmt.Sprintf("opendepot assembly route --assembly %s --digest %s --root <root> --format %s", assemblyPath, digest, hook.format)

	return fmt.Sprintf(`
## Hook

Apply writes these entries into %s in your repository and merges them with any hook entries already in that file. It
does not replace the file. The file contains:

~~~json
%s
~~~

The hook runs this command. Apply substitutes the root agent ID for the <root> placeholder when it writes the hook
file, so <root> is only a placeholder in this README:

~~~sh
%s
~~~

The route arguments are:

- --assembly: the path to the assembly.json that apply wrote.
- --digest: the digest recorded at apply. Hook formats require it and deny when it is empty.
- --root: the root agent ID, the caller when a hook payload has no agent identity.
- --format: the hook format for the harness.

The exit codes are:

- 0: the call is allowed. For the JSON hook formats, a deny is also exit 0 and is printed as JSON on stdout.
- 2: the call is denied, for the text format only. The reason is printed to stderr.
- 1: the check did not run because of an error. This is not a deny.

%s

Declared: a delegation from the root to a declared agent is allowed. The hook prints nothing and exits 0.

Undeclared: a delegation to an agent with no link from the caller is denied. The hook writes the deny decision to
stdout and exits 0, and the subagent does not start:

~~~json
%s
~~~

%s OpenDepot never writes a trust store, so the trust step is yours.

Verification: %s
`, hook.path, fmt.Sprintf(hook.json, command), command, hook.payload, hook.deny, hook.trust, hook.label)
}

// decodeAgentAssemblyGraph reads the assembly graph from the request body and enforces the request limits. It
// writes the error response and returns false when the request is not acceptable.
func decodeAgentAssemblyGraph(w http.ResponseWriter, r *http.Request) (agentassembly.Document, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, *opendepotAssemblyMaxRequestBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	var request agentAssemblyGraphRequest
	if err := decoder.Decode(&request); err != nil {
		status := http.StatusBadRequest
		code := "invalid_request"
		if strings.Contains(err.Error(), "request body too large") {
			status = http.StatusRequestEntityTooLarge
			code = "request_too_large"
		}

		writeAssemblyError(w, status, assemblyexport.ErrorResponse{Error: code, Message: "Assembly request is invalid", Diagnostics: []assemblyexport.Diagnostic{{Code: code, Message: err.Error()}}})

		return agentassembly.Document{}, false
	}

	if err := ensureJSONEOF(decoder); err != nil {
		writeAssemblyError(w, http.StatusBadRequest, assemblyexport.ErrorResponse{Error: "invalid_request", Message: "Assembly request contains trailing data"})

		return agentassembly.Document{}, false
	}

	if len(request.Graph.Nodes) > *opendepotAssemblyMaxNodes {
		writeAssemblyError(w, http.StatusRequestEntityTooLarge, assemblyexport.ErrorResponse{
			Error:   "too_many_nodes",
			Message: fmt.Sprintf("Assembly exceeds the %d node limit", *opendepotAssemblyMaxNodes),
		})

		return agentassembly.Document{}, false
	}

	return request.Graph, true
}

// agentAssemblyAdvisable returns the delegates and retry links, which are the links that receive advice.
func agentAssemblyAdvisable(graph agentassembly.Document) []agentassembly.Link {
	var links []agentassembly.Link
	for _, link := range graph.Links {
		if link.Type == agentassembly.LinkDelegates || link.Type == agentassembly.LinkRetry {
			links = append(links, link)
		}
	}

	return links
}

// agentAssemblyCatalogKind maps an assembly node kind to its catalog kind.
func agentAssemblyCatalogKind(nodeKind string) (string, bool) {
	switch nodeKind {
	case agentassembly.KindAgent:
		return agentCatalogKindAgent, true
	case agentassembly.KindSkill:
		return agentCatalogKindSkill, true
	case agentassembly.KindMCPServer:
		return agentCatalogKindMCPServer, true
	}

	return "", false
}

// agentAssemblyItemKey is the lookup key of a catalog item.
func agentAssemblyItemKey(kind, namespace, name string) string {
	return kind + "/" + namespace + "/" + name
}

// agentAssemblyResolveNodes maps each graph node to the caller's available catalog item. A node that is missing,
// hidden, or not available gets a ref_unresolved diagnostic that names only the node. Placeholders are not resolved.
func agentAssemblyResolveNodes(graph agentassembly.Document, items []AgentCatalogItem) (map[string]AgentCatalogItem, []agentassembly.Diagnostic) {
	index := make(map[string]AgentCatalogItem, len(items))
	for _, item := range items {
		index[agentAssemblyItemKey(item.Kind, item.Namespace, item.Name)] = item
	}

	resolved := make(map[string]AgentCatalogItem, len(graph.Nodes))
	var diags []agentassembly.Diagnostic
	for _, node := range graph.Nodes {
		if node.Placeholder != nil {
			continue
		}

		kind, ok := agentAssemblyCatalogKind(node.Kind)
		if ok {
			item, found := index[agentAssemblyItemKey(kind, node.Ref.Namespace, node.Ref.Name)]
			if found && item.Status == AgentAvailabilityAvailable {
				resolved[node.ID] = item

				continue
			}
		}

		diags = append(diags, agentassembly.RefUnresolved(node.ID, "reference is not available to the caller"))
	}

	return resolved, diags
}

// agentAssemblyScanFlags returns the MCP servers whose scan risk level flags them for full transcripts.
func agentAssemblyScanFlags(resolved map[string]AgentCatalogItem) map[string]bool {
	flagged := make(map[string]bool)
	for _, item := range resolved {
		if item.Kind == agentCatalogKindMCPServer && agentAssemblyFlaggedRiskLevels[strings.ToLower(item.RiskLevel)] {
			flagged[agentassembly.RefKey(item.Namespace, item.Name)] = true
		}
	}

	return flagged
}

// mergeAgentAssemblyFlags returns the union of two flagged sets.
func mergeAgentAssemblyFlags(a, b map[string]bool) map[string]bool {
	merged := make(map[string]bool, len(a)+len(b))
	for key := range a {
		merged[key] = true
	}

	for key := range b {
		merged[key] = true
	}

	return merged
}

// agentAssemblyEdges returns the resolved items that agentID links to through links of linkType.
func agentAssemblyEdges(graph agentassembly.Document, resolved map[string]AgentCatalogItem, agentID, linkType string) []AgentCatalogItem {
	var items []AgentCatalogItem
	for _, link := range graph.Links {
		if link.From != agentID || link.Type != linkType {
			continue
		}

		if item, ok := resolved[link.To]; ok {
			items = append(items, item)
		}
	}

	return items
}

// agentAssemblyProfile describes an agent to Jev from its resolved catalog item and its calls and uses links.
func agentAssemblyProfile(graph agentassembly.Document, resolved map[string]AgentCatalogItem, agentID string, item AgentCatalogItem) jev.AgentProfile {
	profile := jev.AgentProfile{Name: item.Name, Description: item.Description}
	for _, tool := range agentAssemblyEdges(graph, resolved, agentID, agentassembly.LinkCalls) {
		if tool.Kind == agentCatalogKindMCPServer {
			profile.Tools = append(profile.Tools, tool.Name)
		}
	}

	for _, skill := range agentAssemblyEdges(graph, resolved, agentID, agentassembly.LinkUses) {
		if skill.Kind == agentCatalogKindSkill {
			profile.Skills = append(profile.Skills, jev.SkillProfile{Name: skill.Name, Description: skill.Description})
		}
	}

	return profile
}

// agentAssemblyDeterministicAdvisories returns the deterministic advice for every advisable link.
func agentAssemblyDeterministicAdvisories(links []agentassembly.Link) []agentAssemblyAdvisory {
	advisories := make([]agentAssemblyAdvisory, 0, len(links))
	for _, link := range links {
		advisories = append(advisories, agentAssemblyDeterministicAdvisory(link))
	}

	return advisories
}

// agentAssemblyDeterministicAdvisory returns the authored mode and context of a link, or the defaults when none are set.
func agentAssemblyDeterministicAdvisory(link agentassembly.Link) agentAssemblyAdvisory {
	mode := link.Mode
	if mode == "" {
		mode = agentassembly.ModeSubagent
	}

	context := link.Context
	if context == "" {
		context = agentassembly.ContextTaskOnly
	}

	return agentAssemblyAdvisory{
		LinkID:  link.ID,
		From:    link.From,
		To:      link.To,
		Type:    link.Type,
		Source:  agentAssemblyDeterministicSource,
		Mode:    mode,
		Context: context,
	}
}

// agentAssemblyPinVersions returns a copy of the graph whose resolved references name exact servable versions. A
// constraint of "" or "latest" pins the catalog's latest version. An unpinnable node gets a ref_unresolved diagnostic.
func agentAssemblyPinVersions(graph agentassembly.Document, resolved map[string]AgentCatalogItem, versions []opendepotv1alpha1.Version) (agentassembly.Document, []agentassembly.Diagnostic) {
	pinned := graph
	pinned.Nodes = slices.Clone(graph.Nodes)

	var diags []agentassembly.Diagnostic
	for i, node := range pinned.Nodes {
		item, ok := resolved[node.ID]
		if !ok {
			continue
		}

		version, ok := agentAssemblyExactVersion(item, node.Ref.Version, versions)
		if !ok {
			diags = append(diags, agentassembly.RefUnresolved(node.ID, "version is not available to the caller"))

			continue
		}

		pinned.Nodes[i].Ref.Version = version
	}

	return pinned, diags
}

// agentAssemblyExactVersion returns the exact servable version of a catalog item that matches the requested constraint.
func agentAssemblyExactVersion(item AgentCatalogItem, requested string, versions []opendepotv1alpha1.Version) (string, bool) {
	requested = strings.TrimSpace(requested)
	if requested == "" || requested == "latest" {
		return item.LatestVersion, item.LatestVersion != ""
	}

	kind := agentCatalogKind(item.Kind)
	want := opendepotUtils.SanitizeVersion(requested)
	for i := range versions {
		version := &versions[i]
		if version.Namespace != item.Namespace || !agentVersionServable(version, kind, item.Name) {
			continue
		}

		if opendepotUtils.SanitizeVersion(version.Spec.Version) == want {
			return version.Spec.Version, true
		}
	}

	return "", false
}

// agentAssemblyDiagnostics converts assembly diagnostics to the assembly error shape. A link diagnostic is reported
// by its path.
func agentAssemblyDiagnostics(diags []agentassembly.Diagnostic) []assemblyexport.Diagnostic {
	out := make([]assemblyexport.Diagnostic, 0, len(diags))
	for _, diag := range diags {
		item := assemblyexport.Diagnostic{Code: diag.Code, Message: diag.Message, NodeID: diag.NodeID}
		if diag.LinkID != "" {
			item.Path = "links/" + diag.LinkID
		}

		out = append(out, item)
	}

	return out
}
