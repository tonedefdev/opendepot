package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tonedefdev/opendepot/pkg/agentassembly"
)

const testHookDigest = "sha256:abc123"

func TestMergeMatcherHooksKeepsForeignAndIsIdempotent(t *testing.T) {
	existing := `{"theme":"dark","hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"lint.sh"}]},{"matcher":"Agent","hooks":[{"type":"command","command":"opendepot assembly route --assembly old.json"}]}]}}`
	command := "opendepot assembly route --assembly opendepot.hcl --digest " + testHookDigest + " --root a --format claude"

	first, err := mergeMatcherHooks(claudeHookPath, claudeHookMatcher, []byte(existing), []string{command})
	if err != nil {
		t.Fatalf("merge: %v", err)
	}

	for _, want := range []string{"lint.sh", `"theme": "dark"`, "--root a"} {
		if !strings.Contains(string(first), want) {
			t.Fatalf("merged file missing %q:\n%s", want, first)
		}
	}

	if strings.Contains(string(first), "old.json") {
		t.Fatalf("owned handler from the previous apply was kept:\n%s", first)
	}

	second, err := mergeMatcherHooks(claudeHookPath, claudeHookMatcher, first, []string{command})
	if err != nil {
		t.Fatalf("second merge: %v", err)
	}

	if !bytes.Equal(first, second) {
		t.Fatalf("re-merge changed the file:\n%s\n---\n%s", first, second)
	}
}

func TestWriteHooksRefusesSymlinkAtHookPath(t *testing.T) {
	project := t.TempDir()
	outside := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(outside, []byte("outside\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(project, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(outside, filepath.Join(project, claudeHookPath)); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}

	a := &app{out: &bytes.Buffer{}, dir: project}
	plans := []plannedHook{{harness: targetClaude, writer: claudeHookWriter, content: []byte("hook\n"), changed: true}}
	if err := a.writeHooks(plans); err == nil {
		t.Fatal("writeHooks() succeeded through a symlink at the hook path, want error")
	}

	got, err := os.ReadFile(outside)
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != "outside\n" {
		t.Fatalf("writeHooks() wrote through the symlink: %q", got)
	}
}

func TestCodexHookMatcherIncludesDelegationTool(t *testing.T) {
	out, err := mergeMatcherHooks(codexHookPath, codexHookMatcher, nil, []string{"opendepot assembly route --root a --format claude"})
	if err != nil {
		t.Fatalf("merge: %v", err)
	}

	if want := `"matcher": "Agent|Skill|Bash|collaborationspawn_agent"`; !strings.Contains(string(out), want) {
		t.Fatalf("codex hook file missing %q:\n%s", want, out)
	}
}

func TestMergeCopilotHooksReplacesOwnedEntries(t *testing.T) {
	existing := `{"version":1,"hooks":{"preToolUse":[{"type":"command","bash":"echo hi"},{"type":"command","matcher":"task","bash":"opendepot assembly route --assembly old.json"}]}}`
	command := "opendepot assembly route --assembly opendepot.hcl --digest " + testHookDigest + " --root a --format copilot"

	out, err := mergeCopilotHooks([]byte(existing), []string{command})
	if err != nil {
		t.Fatalf("merge: %v", err)
	}

	got := string(out)
	if !strings.Contains(got, "echo hi") || !strings.Contains(got, "--root a") {
		t.Fatalf("merged file is wrong:\n%s", got)
	}

	if strings.Contains(got, "old.json") {
		t.Fatalf("owned entry from the previous apply was kept:\n%s", got)
	}
}

func TestMergeCopilotHooksNewFileGetsVersion(t *testing.T) {
	command := "opendepot assembly route --assembly opendepot.hcl --digest " + testHookDigest + " --root a --format copilot"

	out, err := mergeCopilotHooks(nil, []string{command})
	if err != nil {
		t.Fatalf("merge: %v", err)
	}

	got := string(out)
	if !strings.Contains(got, `"version": 1`) || !strings.Contains(got, `"matcher": "task"`) || !strings.Contains(got, `"matcher": "skill"`) {
		t.Fatalf("new file is wrong:\n%s", got)
	}
}

func TestParseHookJSONRejectsInvalidFiles(t *testing.T) {
	command := "opendepot assembly route --assembly opendepot.hcl --digest " + testHookDigest + " --root a --format claude"
	for name, content := range map[string]string{
		"truncated":        "{",
		"trailing data":    `{"hooks":{}} x`,
		"not an object":    `[1,2]`,
		"hooks not object": `{"hooks":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := mergeMatcherHooks(claudeHookPath, claudeHookMatcher, []byte(content), []string{command})
			if err == nil {
				t.Fatalf("merge of %q succeeded, want an error", content)
			}
		})
	}
}

// routeTestHeader is the opendepot block of the route test fixtures.
const routeTestHeader = "opendepot {\n  registry = \"registry.example.com\"\n  targets  = [\"claude\"]\n}\n\n"

// routeTestSkill returns an agent_skill block for the route test fixtures.
func routeTestSkill(name string) string {
	return "agent_skill \"" + name + "\" {\n  source  = \"registry.example.com/acme/" + name + "\"\n  version = \"1.0.0\"\n  scope   = \"project\"\n}\n\n"
}

// routeTestAgent returns an agent block for the route test fixtures. The workflow is the inline body of the block.
func routeTestAgent(name, workflow string) string {
	return "agent \"" + name + "\" {\n  source  = \"registry.example.com/acme/" + name + "\"\n  version = \"1.0.0\"\n  scope   = \"project\"\n" + workflow + "}\n\n"
}

// writeRouteAssembly writes body as opendepot.hcl and returns the digest of the workflow that body declares.
func writeRouteAssembly(t *testing.T, dir, body string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, configFileName), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	return hclDigest(t, []byte(body))
}

// hclDigest returns the digest of the workflow that opendepot.hcl raw declares.
func hclDigest(t *testing.T, raw []byte) string {
	t.Helper()
	doc, err := agentassembly.ParseHCL(raw)
	if err != nil {
		t.Fatalf("ParseHCL: %v", err)
	}

	digest, err := agentassembly.Digest(doc)
	if err != nil {
		t.Fatalf("Digest: %v", err)
	}

	return digest
}

func TestRouteCommandDerivesRootFromGraph(t *testing.T) {
	dir := t.TempDir()
	body := routeTestHeader +
		routeTestSkill("s") +
		routeTestAgent("a", "  entry = true\n  uses = [\"s\"]\n  delegates \"b\" {\n    mode = \"subagent\"\n    context = \"summary\"\n  }\n") +
		routeTestAgent("b", "  delegates \"c\" {\n    mode = \"subagent\"\n    context = \"summary\"\n  }\n  retry \"a\" {\n    max_iterations = 2\n    until = \"tests pass\"\n  }\n") +
		routeTestAgent("c", "")
	digest := writeRouteAssembly(t, dir, body)

	cmd, err := (&app{dir: dir}).routeCommand(configFileName, routeFormatClaude, "")
	if err != nil {
		t.Fatalf("routeCommand: %v", err)
	}

	want := hookOwnedPrefix + " --assembly opendepot.hcl --digest " + digest + " --root a --format claude-hook"
	if cmd != want {
		t.Fatalf("command = %q, want %q", cmd, want)
	}
}

func TestRouteCommandForRootWithoutLinksHasNoTarget(t *testing.T) {
	dir := t.TempDir()
	writeRouteAssembly(t, dir, routeTestHeader+routeTestAgent("solo", ""))

	cmd, err := (&app{dir: dir}).routeCommand(configFileName, routeFormatCopilot, "")
	if err != nil {
		t.Fatalf("routeCommand: %v", err)
	}

	if !strings.Contains(cmd, "--root solo") || strings.Contains(cmd, "--to") {
		t.Fatalf("command %q must name the root and no fixed target", cmd)
	}
}

func TestRouteCommandRejectsAmbiguousOrUnsafeRoot(t *testing.T) {
	for name, body := range map[string]string{
		"two roots":   routeTestHeader + routeTestAgent("a", "") + routeTestAgent("b", ""),
		"no agent":    routeTestHeader + routeTestSkill("s"),
		"unsafe root": routeTestHeader + routeTestAgent("a b", ""),
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeRouteAssembly(t, dir, body)

			if _, err := (&app{dir: dir}).routeCommand(configFileName, routeFormatClaude, ""); err == nil {
				t.Fatal("routeCommand succeeded, want an error")
			}
		})
	}
}

func TestRouteCommandRejectsMissingOpendepotHCL(t *testing.T) {
	dir := t.TempDir()
	if _, err := (&app{dir: dir}).routeCommand(configFileName, routeFormatClaude, ""); err == nil {
		t.Fatal("routeCommand succeeded without opendepot.hcl, want an error")
	}
}

func TestRouteCommandRefusesSymlinkedOpendepotHCL(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	writeRouteAssembly(t, outside, routeTestHeader+routeTestAgent("a", ""))
	if err := os.Symlink(filepath.Join(outside, configFileName), filepath.Join(dir, configFileName)); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}

	if _, err := (&app{dir: dir}).routeCommand(configFileName, routeFormatClaude, ""); err == nil {
		t.Fatal("routeCommand succeeded through a symlinked opendepot.hcl, want an error")
	}
}

func TestRouteCommandRefusesOversizedOpendepotHCL(t *testing.T) {
	dir := t.TempDir()
	body := routeTestHeader + routeTestAgent("a", "") + "# " + strings.Repeat("x", maxAssemblyBytes) + "\n"
	if err := os.WriteFile(filepath.Join(dir, configFileName), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := (&app{dir: dir}).routeCommand(configFileName, routeFormatClaude, "")
	if err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("routeCommand error = %v, want a size refusal", err)
	}
}

func TestHookRootCountsOnlyDelegatesLinks(t *testing.T) {
	agents := func(ids ...string) []agentassembly.Node {
		nodes := make([]agentassembly.Node, 0, len(ids))
		for _, id := range ids {
			nodes = append(nodes, agentassembly.Node{ID: id, Kind: agentassembly.KindAgent})
		}

		return nodes
	}

	for _, tc := range []struct {
		name    string
		graph   agentassembly.Document
		want    string
		wantErr string
	}{
		{
			name: "delegate with retry back-edge resolves the entry agent",
			graph: agentassembly.Document{
				Nodes: agents("planner", "worker"),
				Links: []agentassembly.Link{
					{ID: "l1", From: "planner", To: "worker", Type: agentassembly.LinkDelegates},
					{ID: "l2", From: "worker", To: "planner", Type: agentassembly.LinkRetry},
				},
			},
			want: "planner",
		},
		{
			name: "retry link alone does not make an agent a non-root",
			graph: agentassembly.Document{
				Nodes: agents("a", "b"),
				Links: []agentassembly.Link{{ID: "l1", From: "a", To: "b", Type: agentassembly.LinkRetry}},
			},
			wantErr: "found 2 agents",
		},
		{
			name: "delegates cycle with no entry agent is a zero-root error",
			graph: agentassembly.Document{
				Nodes: agents("a", "b"),
				Links: []agentassembly.Link{
					{ID: "l1", From: "a", To: "b", Type: agentassembly.LinkDelegates},
					{ID: "l2", From: "b", To: "a", Type: agentassembly.LinkDelegates},
				},
			},
			wantErr: "found 0 agents",
		},
		{
			name:    "two agents with no links are ambiguous",
			graph:   agentassembly.Document{Nodes: agents("a", "b")},
			wantErr: "found 2 agents",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := hookRoot(tc.graph)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("hookRoot error = %v, want one containing %q", err, tc.wantErr)
				}

				return
			}

			if err != nil {
				t.Fatalf("hookRoot: %v", err)
			}

			if got != tc.want {
				t.Fatalf("hookRoot = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestApplyWritesHookForRootWithoutLinks(t *testing.T) {
	isolateHome(t)
	reg := newFakeRegistry(t)
	publishStandard(t, reg)
	dir := t.TempDir()
	writeHookProject(t, dir, reg.host, `"copilot"`, "\nhook \"copilot\" {}\n")
	writeHookAssembly(t, dir, hookReviewerWorkflow(reg.host, ""))

	if err := testApp(reg, dir).applyProject(context.Background(), applyOptions{}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	got := readFile(t, filepath.Join(dir, copilotHookPath))
	if !strings.Contains(got, "--root reviewer") || !strings.Contains(got, `"matcher": "skill"`) || strings.Contains(got, "--to") {
		t.Fatalf("hook for a root without links is wrong:\n%s", got)
	}
}

func TestApplyRejectsAmbiguousHookRoot(t *testing.T) {
	isolateHome(t)
	reg := newFakeRegistry(t)
	publishStandard(t, reg)
	reg.publish(t, kindAgent, "planner", release{version: "1.0.0", files: map[string]string{"planner.md": agentDoc}})
	dir := t.TempDir()
	writeHookProject(t, dir, reg.host, `"copilot"`, "\nhook \"copilot\" {}\n")
	writeHookAssembly(t, dir, "\nagent \"reviewer\" {\n  source  = \""+reg.host+"/acme/reviewer\"\n  version = \"1.0.0\"\n  scope   = \"project\"\n}\n\nagent \"planner\" {\n  source  = \""+reg.host+"/acme/planner\"\n  version = \"1.0.0\"\n  scope   = \"project\"\n}\n")

	err := testApp(reg, dir).applyProject(context.Background(), applyOptions{})
	if err == nil || !strings.Contains(err.Error(), "validation errors") {
		t.Fatalf("apply error = %v, want one reporting the workflow validation errors", err)
	}

	assertNoWrites(t, dir)
}
