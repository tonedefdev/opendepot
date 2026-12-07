package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"

	"github.com/tonedefdev/opendepot/pkg/agentassembly"
)

const (
	routePlanner  = "planner"
	routeWorker   = "worker"
	routeNotes    = "notes"
	routeDelegate = "delegates:planner:worker"
	routeRetry    = "retry:worker:planner"
)

func routeDoc() agentassembly.Document {
	ref := func(name string) agentassembly.Ref {
		return agentassembly.Ref{Namespace: "acme", Name: name, Version: "1.0.0"}
	}

	return agentassembly.Document{
		Target: agentassembly.TargetCopilot,
		Nodes: []agentassembly.Node{
			{ID: routePlanner, Kind: agentassembly.KindAgent, Ref: ref(routePlanner), Entry: true, Label: "Planner"},
			{ID: routeWorker, Kind: agentassembly.KindAgent, Ref: ref(routeWorker), Label: "Worker"},
			{ID: routeNotes, Kind: agentassembly.KindSkill, Ref: ref(routeNotes), Label: "Notes"},
		},
		Links: []agentassembly.Link{
			{ID: "uses-notes", From: routePlanner, To: routeNotes, Type: agentassembly.LinkUses},
			{ID: routeDelegate, From: routePlanner, To: routeWorker, Type: agentassembly.LinkDelegates,
				Mode: agentassembly.ModeSubagent, Context: agentassembly.ContextSummary},
			{ID: routeRetry, From: routeWorker, To: routePlanner, Type: agentassembly.LinkRetry,
				MaxIterations: 2, Until: "tests pass"},
		},
	}
}

// writeAssembly writes the opendepot.hcl that renders doc and returns its path. The route reads the workflow from that
// file and derives the digest from it, so the file is the only assembly the test needs.
func writeAssembly(t *testing.T, doc agentassembly.Document) string {
	t.Helper()
	raw, err := agentassembly.RenderHCL(doc, "", "registry.example.com")
	if err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), configFileName)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func routeApp(t *testing.T) *app {
	t.Helper()
	return &app{
		in:         bufio.NewReader(strings.NewReader("")),
		out:        &bytes.Buffer{},
		errOut:     &bytes.Buffer{},
		httpClient: &http.Client{},
		scheme:     "http",
		dir:        t.TempDir(),
		exit:       func(int) {},
	}
}

func routeOpts(t *testing.T, assembly, from, to string) routeOptions {
	t.Helper()
	return routeOptions{
		assembly: assembly,
		from:     from,
		to:       to,
		state:    filepath.Join(t.TempDir(), "state", "assembly-state.json"),
		format:   routeFormatText,
	}
}

func TestRouteFailsClosedOnEmptyDigestForHookFormats(t *testing.T) {
	a := routeApp(t)
	opts := routeOpts(t, writeAssembly(t, routeDoc()), routePlanner, routeWorker)
	opts.format = routeFormatCopilot
	code, err := a.runAssemblyRoute(context.Background(), opts)
	if err != nil {
		t.Fatalf("err = %v", err)
	}

	if code != routeExitAllow {
		t.Fatalf("code = %d, want %d: JSON deny formats exit 0", code, routeExitAllow)
	}

	if out := a.out.(*bytes.Buffer).String(); !strings.Contains(out, `"permissionDecision":"deny"`) {
		t.Fatalf("deny JSON missing from stdout: %s", out)
	}

	if !strings.Contains(a.out.(*bytes.Buffer).String(), "the digest is missing") {
		t.Fatalf("deny reason does not state the digest is missing: %s", a.out.(*bytes.Buffer).String())
	}
}

func TestRouteAllowsEmptyDigestForText(t *testing.T) {
	a := routeApp(t)
	code, err := a.runAssemblyRoute(context.Background(), routeOpts(t, writeAssembly(t, routeDoc()), routePlanner, routeWorker))
	if err != nil || code != routeExitAllow {
		t.Fatalf("code = %d, err = %v", code, err)
	}
}

func TestRouteRefusesSymlinkedStateDirectory(t *testing.T) {
	opts := routeOpts(t, writeAssembly(t, routeDoc()), routePlanner, routeWorker)
	target := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(filepath.Dir(opts.state)), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(target, filepath.Dir(opts.state)); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}

	if err := saveRouteState(opts.state, agentassembly.RouteState{}); err == nil {
		t.Fatal("expected symlinked state directory to be refused")
	}

	if _, statErr := os.Stat(filepath.Join(target, "assembly-state.json")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("state was written through the symlink: %v", statErr)
	}
}

func TestRouteRefusesSymlinkedStateFile(t *testing.T) {
	opts := routeOpts(t, writeAssembly(t, routeDoc()), routePlanner, routeWorker)
	target := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(target, []byte("outside\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Dir(opts.state), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(target, opts.state); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}

	if err := saveRouteState(opts.state, agentassembly.RouteState{}); err == nil {
		t.Fatal("expected symlinked state file to be refused")
	}

	raw, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}

	if string(raw) != "outside\n" {
		t.Fatalf("outside file was modified through the symlink: %q", raw)
	}
}

func TestRouteAllowsDeclaredDelegation(t *testing.T) {
	a := routeApp(t)
	code, err := a.runAssemblyRoute(context.Background(), routeOpts(t, writeAssembly(t, routeDoc()), routePlanner, routeWorker))
	if err != nil || code != routeExitAllow {
		t.Fatalf("code = %d, err = %v", code, err)
	}
}

func TestRouteDeniesUndeclaredHandoffWithReason(t *testing.T) {
	a := routeApp(t)
	opts := routeOpts(t, writeAssembly(t, routeDoc()), routeWorker, routeNotes)
	code, err := a.runAssemblyRoute(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}

	if code != routeExitDeny {
		t.Fatalf("code = %d, want %d", code, routeExitDeny)
	}

	if stderr := a.errOut.(*bytes.Buffer).String(); !strings.Contains(stderr, "deny (") {
		t.Fatalf("reason missing on stderr: %q", stderr)
	}
}

func TestRouteCopilotHookDenyJSON(t *testing.T) {
	a := routeApp(t)
	opts := routeOpts(t, writeAssembly(t, routeDoc()), routeWorker, routeNotes)
	opts.format = routeFormatCopilot
	code, err := a.runAssemblyRoute(context.Background(), opts)
	if err != nil || code != routeExitAllow {
		t.Fatalf("code = %d, err = %v", code, err)
	}

	var got map[string]string
	if err := json.Unmarshal(a.out.(*bytes.Buffer).Bytes(), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v", err)
	}

	if got["permissionDecision"] != "deny" || got["permissionDecisionReason"] == "" {
		t.Fatalf("unexpected hook output %v", got)
	}
}

func TestRouteClaudeHookDenyJSON(t *testing.T) {
	a := routeApp(t)
	opts := routeOpts(t, writeAssembly(t, routeDoc()), routeWorker, routeNotes)
	opts.format = routeFormatClaude
	code, err := a.runAssemblyRoute(context.Background(), opts)
	if err != nil || code != routeExitAllow {
		t.Fatalf("code = %d, err = %v", code, err)
	}

	out := a.out.(*bytes.Buffer).String()
	if !strings.Contains(out, `"hookSpecificOutput"`) || !strings.Contains(out, `"permissionDecision":"deny"`) {
		t.Fatalf("unexpected claude hook output %s", out)
	}
}

func TestRouteGrokHookDenyJSON(t *testing.T) {
	a := routeApp(t)
	opts := routeOpts(t, writeAssembly(t, routeDoc()), routeWorker, routeNotes)
	opts.format = routeFormatGrok
	code, err := a.runAssemblyRoute(context.Background(), opts)
	if err != nil || code != routeExitAllow {
		t.Fatalf("code = %d, err = %v", code, err)
	}

	var got map[string]string
	if err := json.Unmarshal(a.out.(*bytes.Buffer).Bytes(), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v", err)
	}

	if got["decision"] != "deny" || got["reason"] == "" {
		t.Fatalf("unexpected grok hook output %v", got)
	}
}

func TestRouteAntigravityHookDenyJSON(t *testing.T) {
	a := routeApp(t)
	opts := routeOpts(t, writeAssembly(t, routeDoc()), routeWorker, routeNotes)
	opts.format = routeFormatAntigravity
	code, err := a.runAssemblyRoute(context.Background(), opts)
	if err != nil || code != routeExitAllow {
		t.Fatalf("code = %d, err = %v", code, err)
	}

	var got map[string]string
	if err := json.Unmarshal(a.out.(*bytes.Buffer).Bytes(), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v", err)
	}

	if got["decision"] != "deny" || got["reason"] == "" {
		t.Fatalf("unexpected antigravity hook output %v", got)
	}
}

func TestRouteGrokDelegationDenyJSON(t *testing.T) {
	tests := []struct {
		format string
		stdin  string
	}{
		{routeFormatGrok, `{"tool_name":"spawn_subagent","tool_input":{"description":"d","prompt":"p","subagent_type":"rogue","background":false}}`},
		{routeFormatAntigravity, `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"invoke_subagent","args":{"Prompt":"p","Role":"r","TypeName":"rogue"}}}`},
	}

	for _, tt := range tests {
		a := routeApp(t)
		a.in = bufio.NewReader(strings.NewReader(tt.stdin))
		opts := routeOpts(t, writeAssembly(t, routeDoc()), "", "")
		opts.format = tt.format
		opts.root = routePlanner
		digest, err := agentassembly.Digest(routeDoc())
		if err != nil {
			t.Fatal(err)
		}

		opts.digest = digest
		code, err := a.runAssemblyRoute(context.Background(), opts)
		if err != nil || code != routeExitAllow {
			t.Fatalf("stdin %s: code = %d, err = %v", tt.stdin, code, err)
		}

		var got map[string]string
		if err := json.Unmarshal(a.out.(*bytes.Buffer).Bytes(), &got); err != nil {
			t.Fatalf("stdin %s: stdout is not JSON: %v", tt.stdin, err)
		}

		if got["decision"] != "deny" || !strings.Contains(got["reason"], "rogue") {
			t.Fatalf("stdin %s: unexpected grok hook output %v", tt.stdin, got)
		}
	}
}

func TestRouteRetryCountersPersistAcrossCalls(t *testing.T) {
	a := routeApp(t)
	assembly := writeAssembly(t, routeDoc())
	opts := routeOpts(t, assembly, routeWorker, routePlanner)

	for i := 1; i <= 2; i++ {
		code, err := a.runAssemblyRoute(context.Background(), opts)
		if err != nil || code != routeExitAllow {
			t.Fatalf("retry %d: code = %d, err = %v", i, code, err)
		}
	}

	raw, err := os.ReadFile(opts.state)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(raw), "/"+routeRetry+`": 2`) {
		t.Fatalf("state should record two iterations, got %s", raw)
	}

	code, err := a.runAssemblyRoute(context.Background(), opts)
	if err != nil || code != routeExitDeny {
		t.Fatalf("retry beyond maxIterations: code = %d, err = %v", code, err)
	}
}

func TestRouteDelegationDoesNotWriteState(t *testing.T) {
	a := routeApp(t)
	opts := routeOpts(t, writeAssembly(t, routeDoc()), routePlanner, routeWorker)
	if _, err := a.runAssemblyRoute(context.Background(), opts); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(opts.state); !os.IsNotExist(err) {
		t.Fatalf("delegation must not create state, stat err = %v", err)
	}
}

func TestRouteDigestMismatchDenies(t *testing.T) {
	doc := routeDoc()
	path := writeAssembly(t, doc)
	digest, err := agentassembly.Digest(doc)
	if err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	tampered := strings.Replace(string(raw), `"tests pass"`, `"tests fail"`, 1)
	if err := os.WriteFile(path, []byte(tampered), 0o600); err != nil {
		t.Fatal(err)
	}

	a := routeApp(t)
	opts := routeOpts(t, path, routePlanner, routeWorker)
	opts.digest = digest
	code, err := a.runAssemblyRoute(context.Background(), opts)
	if err != nil || code != routeExitDeny {
		t.Fatalf("code = %d, err = %v", code, err)
	}

	if stderr := a.errOut.(*bytes.Buffer).String(); !strings.Contains(stderr, agentassembly.RouteCodeDigestMismatch) || !strings.Contains(stderr, "opendepot.hcl changed after apply") {
		t.Fatalf("deny output = %q, want a digest_mismatch naming opendepot.hcl", stderr)
	}
}

func TestRouteDefaultsAssemblyToOpendepotHCL(t *testing.T) {
	a := routeApp(t)
	cmd := assemblyRouteCommand(a)
	flag := cmd.Flags().Lookup("assembly")
	if flag == nil || flag.DefValue != configFileName {
		t.Fatalf("--assembly default = %v, want %q", flag, configFileName)
	}
}

func TestRouteWritesNoCompiledCache(t *testing.T) {
	a := routeApp(t)
	if _, err := a.runAssemblyRoute(context.Background(), routeOpts(t, writeAssembly(t, routeDoc()), routePlanner, routeWorker)); err != nil {
		t.Fatalf("route: %v", err)
	}

	if _, err := os.Stat(filepath.Join(a.dir, ".opendepot")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".opendepot cache stat = %v, want no cache directory", err)
	}
}

func TestRouteDigestFlagDeniesMismatch(t *testing.T) {
	doc := routeDoc()
	path := writeAssembly(t, doc)
	digest, err := agentassembly.Digest(doc)
	if err != nil {
		t.Fatal(err)
	}

	a := routeApp(t)
	opts := routeOpts(t, path, routePlanner, routeWorker)
	opts.digest = digest
	if code, err := a.runAssemblyRoute(context.Background(), opts); err != nil || code != routeExitAllow {
		t.Fatalf("matching digest: code = %d, err = %v", code, err)
	}

	opts.digest = "sha256:" + strings.Repeat("0", 64)
	code, err := a.runAssemblyRoute(context.Background(), opts)
	if err != nil || code != routeExitDeny {
		t.Fatalf("mismatched digest: code = %d, err = %v", code, err)
	}

	if !strings.Contains(a.errOut.(*bytes.Buffer).String(), agentassembly.RouteCodeDigestMismatch) {
		t.Fatalf("deny output missing %s: %q", agentassembly.RouteCodeDigestMismatch, a.errOut.(*bytes.Buffer).String())
	}
}

func TestRouteOperationalErrors(t *testing.T) {
	dir := t.TempDir()
	badHCL := filepath.Join(dir, "bad.hcl")
	if err := os.WriteFile(badHCL, []byte("opendepot {"), 0o600); err != nil {
		t.Fatal(err)
	}

	badState := filepath.Join(dir, "state.json")
	if err := os.WriteFile(badState, []byte("[1]"), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		opts func(t *testing.T) routeOptions
	}{
		{"missing assembly", func(t *testing.T) routeOptions {
			return routeOpts(t, filepath.Join(dir, "missing.json"), routePlanner, routeWorker)
		}},
		{"invalid opendepot.hcl", func(t *testing.T) routeOptions {
			return routeOpts(t, badHCL, routePlanner, routeWorker)
		}},
		{"invalid state json", func(t *testing.T) routeOptions {
			opts := routeOpts(t, writeAssembly(t, routeDoc()), routeWorker, routePlanner)
			opts.state = badState
			return opts
		}},
		{"unknown format", func(t *testing.T) routeOptions {
			opts := routeOpts(t, writeAssembly(t, routeDoc()), routePlanner, routeWorker)
			opts.format = "xml"
			return opts
		}},
		{"state path under a file", func(t *testing.T) routeOptions {
			opts := routeOpts(t, writeAssembly(t, routeDoc()), routeWorker, routePlanner)
			opts.state = filepath.Join(badHCL, "state.json")
			return opts
		}},
		{"missing summary file", func(t *testing.T) routeOptions {
			opts := routeOpts(t, writeAssembly(t, routeDoc()), routeWorker, routePlanner)
			opts.jev = true
			opts.summaryFile = filepath.Join(dir, "nope.txt")
			return opts
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := routeApp(t)
			code, err := a.runAssemblyRoute(context.Background(), tt.opts(t))
			if err == nil || code != routeExitError {
				t.Fatalf("want operational error, got code %d err %v", code, err)
			}
		})
	}
}

func TestRouteCommandExitCodes(t *testing.T) {
	assembly := writeAssembly(t, routeDoc())
	tests := []struct {
		name     string
		args     []string
		wantExit int
	}{
		{"allow exits zero without calling exit", []string{"--from", routePlanner, "--to", routeWorker}, -1},
		{"deny exits two", []string{"--from", routeWorker, "--to", routeNotes}, routeExitDeny},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := routeApp(t)
			exited := -1
			a.exit = func(code int) { exited = code }
			cmd := assemblyRouteCommand(a)
			cmd.SetOut(a.out)
			cmd.SetErr(a.errOut)
			args := append([]string{"--assembly", assembly, "--state", filepath.Join(t.TempDir(), "s.json")}, tt.args...)
			cmd.SetArgs(args)
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}

			if exited != tt.wantExit {
				t.Fatalf("exit = %d, want %d", exited, tt.wantExit)
			}
		})
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("write failed")
}

func TestRouteClaudeHookDenyWriteFailureExitsDeny(t *testing.T) {
	a := routeApp(t)
	a.out = failingWriter{}
	exited := -1
	a.exit = func(code int) { exited = code }
	cmd := assemblyRouteCommand(a)
	cmd.SetOut(a.out)
	cmd.SetErr(a.errOut)
	cmd.SetArgs([]string{"--assembly", writeAssembly(t, routeDoc()), "--state", filepath.Join(t.TempDir(), "s.json"), "--format", routeFormatClaude})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("hook returned %v, want exit %d", err, routeExitDeny)
	}

	if exited != routeExitDeny {
		t.Fatalf("exit = %d, want %d", exited, routeExitDeny)
	}

	stderr := a.errOut.(*bytes.Buffer).String()
	if strings.TrimSpace(stderr) == "" {
		t.Fatal("stderr reason is empty")
	}

	if want := "the digest is missing; pass --digest from apply"; !strings.Contains(stderr, want) {
		t.Fatalf("stderr = %q, want original deny reason %q", stderr, want)
	}
}

func TestRouteCommandRequiresFlags(t *testing.T) {
	a := routeApp(t)
	cmd := assemblyRouteCommand(a)
	cmd.SetArgs([]string{"--from", routePlanner})
	cmd.SetOut(a.out)
	cmd.SetErr(a.errOut)
	if err := cmd.Execute(); err == nil {
		t.Fatal("expected a missing required flag error")
	}
}

func TestRouteCommandReturnsOperationalError(t *testing.T) {
	a := routeApp(t)
	cmd := assemblyRouteCommand(a)
	cmd.SetArgs([]string{"--assembly", filepath.Join(a.dir, "none.json"), "--from", "a", "--to", "b"})
	cmd.SetOut(a.out)
	cmd.SetErr(a.errOut)
	if err := cmd.Execute(); err == nil {
		t.Fatal("expected an operational error")
	}
}

func TestRouteHookPayloadDecisions(t *testing.T) {
	doc := routeDoc()
	doc.Nodes = append(doc.Nodes, agentassembly.Node{
		ID: "rogue", Kind: agentassembly.KindAgent, Ref: agentassembly.Ref{Namespace: "acme", Name: "rogue", Version: "1.0.0"}, Label: "Rogue",
	}, agentassembly.Node{
		ID: "secrets", Kind: agentassembly.KindSkill, Ref: agentassembly.Ref{Namespace: "acme", Name: "secrets", Version: "1.0.0"}, Label: "Secrets",
	}, agentassembly.Node{
		ID: "helper", Kind: agentassembly.KindAgent, Ref: agentassembly.Ref{Namespace: "acme", Name: "helper", Version: "1.0.0"}, Label: "Helper",
	})
	doc.Links = append(doc.Links, agentassembly.Link{
		ID: "worker-delegate-helper", From: routeWorker, To: "helper", Type: agentassembly.LinkDelegates,
		Mode: agentassembly.ModeSubagent, Context: agentassembly.ContextSummary,
	})
	doc.Nodes = append(doc.Nodes, agentassembly.Node{
		ID: "shared", Kind: agentassembly.KindSkill, Ref: agentassembly.Ref{Namespace: "acme", Name: "shared", Version: "1.0.0"}, Label: "Shared",
	})
	doc.Links = append(doc.Links, agentassembly.Link{
		ID: "worker-uses-shared", From: routeWorker, To: "shared", Type: agentassembly.LinkUses,
	})

	tests := []struct {
		name       string
		format     string
		root       string
		stdin      string
		reader     *bufio.Reader
		wantCode   int
		wantReason []string
	}{
		{
			name:     "copilot declared delegation from root is allowed",
			format:   routeFormatCopilot,
			root:     routePlanner,
			stdin:    `{"toolName":"task","toolArgs":{"agent_type":"worker","prompt":"do it"}}`,
			wantCode: routeExitAllow,
		},
		{
			name:       "copilot undeclared delegation is denied and names caller and target",
			format:     routeFormatCopilot,
			root:       routePlanner,
			stdin:      `{"toolName":"task","toolArgs":{"agent_type":"rogue","prompt":"do it"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"rogue", "planner"},
		},
		{
			name:       "copilot subagent caller is checked against its own links, not the root",
			format:     routeFormatCopilot,
			root:       routePlanner,
			stdin:      `{"toolName":"task","agentType":"worker","toolArgs":{"agent_type":"worker","prompt":"do it"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"worker"},
		},
		{
			name:     "copilot subagent retry to its own entry is allowed",
			format:   routeFormatCopilot,
			root:     routePlanner,
			stdin:    `{"toolName":"task","agentType":"worker","toolArgs":{"agent_type":"planner","prompt":"retry"}}`,
			wantCode: routeExitAllow,
		},
		{
			name:       "copilot undeclared skill from a subagent is denied",
			format:     routeFormatCopilot,
			root:       routePlanner,
			stdin:      `{"toolName":"skill","agentType":"worker","toolArgs":{"skill":"notes"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"notes"},
		},
		{
			name:     "copilot declared skill via uses is allowed",
			format:   routeFormatCopilot,
			root:     routePlanner,
			stdin:    `{"toolName":"skill","toolArgs":{"skill":"notes"}}`,
			wantCode: routeExitAllow,
		},
		{
			name:       "copilot delegation without a target is denied",
			format:     routeFormatCopilot,
			root:       routePlanner,
			stdin:      `{"toolName":"task","toolArgs":{"prompt":"do it"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"fails closed"},
		},
		{
			name:       "copilot agent id without an agent type is denied",
			format:     routeFormatCopilot,
			root:       routePlanner,
			stdin:      `{"toolName":"task","agentId":"a1","toolArgs":{"agent_type":"worker","prompt":"do it"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"fails closed"},
		},
		{
			name:       "copilot null agent type with an agent id is denied",
			format:     routeFormatCopilot,
			root:       routePlanner,
			stdin:      `{"toolName":"task","agentType":null,"agentId":"a1","toolArgs":{"agent_type":"worker","prompt":"do it"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"fails closed"},
		},
		{
			name:     "copilot root call with a null agent type and no agent id is allowed",
			format:   routeFormatCopilot,
			root:     routePlanner,
			stdin:    `{"toolName":"task","agentType":null,"toolArgs":{"agent_type":"worker","prompt":"do it"}}`,
			wantCode: routeExitAllow,
		},
		{
			name:     "copilot non-delegation tool passes through",
			format:   routeFormatCopilot,
			root:     routePlanner,
			stdin:    `{"toolName":"bash","toolArgs":{"command":"ls"}}`,
			wantCode: routeExitAllow,
		},
		{
			name:       "copilot unknown tool that looks like delegation is denied",
			format:     routeFormatCopilot,
			root:       routePlanner,
			stdin:      `{"toolName":"delegate_work","toolArgs":{"agent_type":"worker"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"delegate_work"},
		},
		{
			name:       "unreadable stdin is denied",
			format:     routeFormatCopilot,
			root:       routePlanner,
			reader:     bufio.NewReader(iotest.ErrReader(errors.New("pipe closed"))),
			wantCode:   routeExitAllow,
			wantReason: []string{"unreadable"},
		},
		{
			name:       "empty stdin is denied",
			format:     routeFormatCopilot,
			root:       routePlanner,
			stdin:      "",
			wantCode:   routeExitAllow,
			wantReason: []string{"not a JSON object"},
		},
		{
			name:     "claude declared Task delegation from root is allowed",
			format:   routeFormatClaude,
			root:     routePlanner,
			stdin:    `{"tool_name":"Task","tool_input":{"subagent_type":"worker","description":"d","prompt":"p"}}`,
			wantCode: routeExitAllow,
		},
		{
			name:       "claude undeclared Task delegation is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Task","tool_input":{"subagent_type":"rogue","description":"d","prompt":"p"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"rogue"},
		},
		{
			name:     "codex declared collaborationspawn_agent delegation from root is allowed",
			format:   routeFormatClaude,
			root:     routePlanner,
			stdin:    `{"tool_name":"collaborationspawn_agent","tool_input":{"agent_type":"worker","message":"p"}}`,
			wantCode: routeExitAllow,
		},
		{
			name:       "codex undeclared collaborationspawn_agent delegation is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"collaborationspawn_agent","tool_input":{"agent_type":"rogue","message":"p"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"rogue", "planner"},
		},
		{
			name:     "claude declared Skill via uses is allowed",
			format:   routeFormatClaude,
			root:     routePlanner,
			stdin:    `{"tool_name":"Skill","tool_input":{"skill":"notes"}}`,
			wantCode: routeExitAllow,
		},
		{
			name:       "grok spawn_subagent undeclared delegation is denied and names caller and target",
			format:     routeFormatGrok,
			root:       routePlanner,
			stdin:      `{"tool_name":"spawn_subagent","tool_input":{"description":"d","prompt":"p","subagent_type":"rogue","background":false}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"rogue", "planner"},
		},
		{
			name:     "grok spawn_subagent declared delegation from root is allowed",
			format:   routeFormatGrok,
			root:     routePlanner,
			stdin:    `{"tool_name":"spawn_subagent","tool_input":{"description":"d","prompt":"p","subagent_type":"worker","background":false}}`,
			wantCode: routeExitAllow,
		},
		{
			name:     "antigravity invoke_subagent declared delegation from root is allowed",
			format:   routeFormatAntigravity,
			root:     routePlanner,
			stdin:    `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"invoke_subagent","args":{"Prompt":"p","Role":"r","TypeName":"worker"}}}`,
			wantCode: routeExitAllow,
		},
		{
			name:       "antigravity invoke_subagent undeclared delegation is denied and names target",
			format:     routeFormatAntigravity,
			root:       routePlanner,
			stdin:      `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"invoke_subagent","args":{"Prompt":"p","Role":"r","TypeName":"rogue"}}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"rogue"},
		},
		{
			name:       "antigravity invoke_subagent TypeName self is denied when no agent is named self",
			format:     routeFormatAntigravity,
			root:       routePlanner,
			stdin:      `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"invoke_subagent","args":{"Prompt":"p","Role":"r","TypeName":"self"}}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"self"},
		},
		{
			name:       "antigravity invoke_subagent without TypeName is denied",
			format:     routeFormatAntigravity,
			root:       routePlanner,
			stdin:      `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"invoke_subagent","args":{"Prompt":"p","Role":"r"}}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"fails closed"},
		},
		{
			name:     "antigravity read_file of a declared skill from root is allowed",
			format:   routeFormatAntigravity,
			root:     routePlanner,
			stdin:    `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"read_file","args":{"Path":"/work/.agents/skills/notes/SKILL.md"}}}`,
			wantCode: routeExitAllow,
		},
		{
			name:       "antigravity read_file of an undeclared skill is denied and names skill and caller",
			format:     routeFormatAntigravity,
			root:       routePlanner,
			stdin:      `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"read_file","args":{"Path":"/work/.agents/skills/secrets/SKILL.md"}}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"secrets", "planner"},
		},
		{
			name:     "antigravity ordinary read_file passes through",
			format:   routeFormatAntigravity,
			root:     routePlanner,
			stdin:    `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"read_file","args":{"Path":"/work/README.md"}}}`,
			wantCode: routeExitAllow,
		},
		{
			name:       "antigravity read_file without a path is denied",
			format:     routeFormatAntigravity,
			root:       routePlanner,
			stdin:      `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"read_file","args":{}}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"fails closed"},
		},
		{
			name:       "antigravity read_file with a non-string path is denied",
			format:     routeFormatAntigravity,
			root:       routePlanner,
			stdin:      `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"read_file","args":{"Path":42}}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"fails closed"},
		},
		{
			name:     "antigravity read_file of a non-SKILL.md file under .agents/skills passes through",
			format:   routeFormatAntigravity,
			root:     routePlanner,
			stdin:    `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"read_file","args":{"Path":"/work/.agents/skills/secrets/notes.md"}}}`,
			wantCode: routeExitAllow,
		},
		{
			name:     "antigravity read_file of SKILL.md.txt under .agents/skills passes through",
			format:   routeFormatAntigravity,
			root:     routePlanner,
			stdin:    `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"read_file","args":{"Path":"/work/.agents/skills/secrets/SKILL.md.txt"}}}`,
			wantCode: routeExitAllow,
		},
		{
			name:     "antigravity read_file of a SKILL.md outside .agents/skills passes through",
			format:   routeFormatAntigravity,
			root:     routePlanner,
			stdin:    `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"read_file","args":{"Path":"/work/docs/secrets/SKILL.md"}}}`,
			wantCode: routeExitAllow,
		},
		{
			name:     "antigravity read_file under a folder that only starts with skills passes through",
			format:   routeFormatAntigravity,
			root:     routePlanner,
			stdin:    `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"read_file","args":{"Path":"/work/.agents/skills-old/secrets/SKILL.md"}}}`,
			wantCode: routeExitAllow,
		},
		{
			name:     "antigravity read_file under a dotted prefix to .agents passes through",
			format:   routeFormatAntigravity,
			root:     routePlanner,
			stdin:    `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"read_file","args":{"Path":"/work/x.agents/skills/secrets/SKILL.md"}}}`,
			wantCode: routeExitAllow,
		},
		{
			name:     "grok read_file of a declared skill under .grok/skills from root is allowed",
			format:   routeFormatGrok,
			root:     routePlanner,
			stdin:    `{"tool_name":"read_file","tool_input":{"target_file":"/work/.grok/skills/notes/SKILL.md"}}`,
			wantCode: routeExitAllow,
		},
		{
			name:       "grok read_file of an undeclared skill under .grok/skills is denied and names skill and caller",
			format:     routeFormatGrok,
			root:       routePlanner,
			stdin:      `{"tool_name":"read_file","tool_input":{"target_file":"/work/.grok/skills/secrets/SKILL.md"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"secrets", "planner"},
		},
		{
			name:     "grok read_file of a non-SKILL.md file under .grok/skills passes through",
			format:   routeFormatGrok,
			root:     routePlanner,
			stdin:    `{"tool_name":"read_file","tool_input":{"target_file":"/work/.grok/skills/secrets/notes.md"}}`,
			wantCode: routeExitAllow,
		},
		{
			name:     "grok read_file of a SKILL.md under .grok/skills-old passes through",
			format:   routeFormatGrok,
			root:     routePlanner,
			stdin:    `{"tool_name":"read_file","tool_input":{"target_file":"/work/.grok/skills-old/secrets/SKILL.md"}}`,
			wantCode: routeExitAllow,
		},
		{
			name:       "grok read_file with only a toolCall Path is denied because grok reads tool_input.target_file",
			format:     routeFormatGrok,
			root:       routePlanner,
			stdin:      `{"tool_name":"read_file","toolCall":{"name":"read_file","args":{"Path":"/work/.grok/skills/secrets/SKILL.md"}}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"fails closed"},
		},
		{
			name:       "grok read_file with an empty target_file is denied",
			format:     routeFormatGrok,
			root:       routePlanner,
			stdin:      `{"tool_name":"read_file","tool_input":{"target_file":""}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"fails closed"},
		},
		{
			name:       "antigravity read_file with an empty path is denied",
			format:     routeFormatAntigravity,
			root:       routePlanner,
			stdin:      `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"read_file","args":{"Path":""}}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"fails closed"},
		},
		{
			name:     "claude root Agent call with no agent fields is judged from the root",
			format:   routeFormatClaude,
			root:     routePlanner,
			stdin:    `{"tool_name":"Agent","tool_input":{"subagent_type":"worker","description":"d","prompt":"p"}}`,
			wantCode: routeExitAllow,
		},
		{
			name:     "claude subagent worker delegating to helper is judged from worker's links and allowed",
			format:   routeFormatClaude,
			root:     routePlanner,
			stdin:    `{"tool_name":"Agent","agent_id":"agent-1","agent_type":"worker","tool_input":{"subagent_type":"helper","description":"d","prompt":"p"}}`,
			wantCode: routeExitAllow,
		},
		{
			name:       "claude subagent worker delegating to worker is denied when only the root declares it",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Agent","agent_id":"agent-1","agent_type":"worker","tool_input":{"subagent_type":"worker","description":"d","prompt":"p"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"no delegates or retry link is declared from"},
		},
		{
			name:       "claude subagent with an agent id and no agent type is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Agent","agent_id":"agent-1","tool_input":{"subagent_type":"worker","description":"d","prompt":"p"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"agent id but no agent type"},
		},
		{
			name:       "claude subagent with an empty agent type is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Agent","agent_id":"agent-1","agent_type":"","tool_input":{"subagent_type":"worker","description":"d","prompt":"p"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"not a name"},
		},
		{
			name:       "claude subagent with a non-string agent type is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Agent","agent_id":"agent-1","agent_type":7,"tool_input":{"subagent_type":"worker","description":"d","prompt":"p"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"not a name"},
		},
		{
			name:       "claude subagent not in the graph is denied and never judged as the root",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Agent","agent_id":"agent-1","agent_type":"stranger","tool_input":{"subagent_type":"worker","description":"d","prompt":"p"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"stranger", "is not in the assembly"},
		},
		{
			name:       "claude subagent worker reading an undeclared skill is denied and names the caller",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Skill","agent_id":"agent-1","agent_type":"worker","tool_input":{"skill":"notes"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"no uses link is declared from", "worker"},
		},
		{
			name:     "codex root collaborationspawn_agent with no agent fields is judged from the root",
			format:   routeFormatClaude,
			root:     routePlanner,
			stdin:    `{"tool_name":"collaborationspawn_agent","tool_input":{"agent_type":"worker","message":"p"}}`,
			wantCode: routeExitAllow,
		},
		{
			name:     "codex subagent worker delegating to helper is judged from worker's links and allowed",
			format:   routeFormatClaude,
			root:     routePlanner,
			stdin:    `{"tool_name":"collaborationspawn_agent","agent_id":"thread-1","agent_type":"worker","tool_input":{"agent_type":"helper","message":"p"}}`,
			wantCode: routeExitAllow,
		},
		{
			name:       "codex subagent worker delegating to worker is denied when only the root declares it",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"collaborationspawn_agent","agent_id":"thread-1","agent_type":"worker","tool_input":{"agent_type":"worker","message":"p"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"no delegates or retry link is declared from"},
		},
		{
			name:       "codex subagent with an agent id and no agent type is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"collaborationspawn_agent","agent_id":"thread-1","tool_input":{"agent_type":"worker","message":"p"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"agent id but no agent type"},
		},
		{
			name:       "claude null agent_type with no agent_id is denied and never judged as the root",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Agent","agent_type":null,"tool_input":{"subagent_type":"worker","description":"d","prompt":"p"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"not a name"},
		},
		{
			name:       "codex null agent_type with no agent_id is denied and never judged as the root",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"collaborationspawn_agent","agent_type":null,"tool_input":{"agent_type":"worker","message":"p"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"not a name"},
		},
		{
			name:       "grok spawn_subagent from subagent worker to an undeclared target is denied and names caller and target",
			format:     routeFormatGrok,
			root:       routePlanner,
			stdin:      `{"tool_name":"spawn_subagent","subagentType":"worker","tool_input":{"description":"d","prompt":"p","subagent_type":"rogue","background":false}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"rogue", "worker"},
		},
		{
			name:     "grok spawn_subagent from subagent worker to a declared target is allowed",
			format:   routeFormatGrok,
			root:     routePlanner,
			stdin:    `{"tool_name":"spawn_subagent","subagentType":"worker","tool_input":{"description":"d","prompt":"p","subagent_type":"helper","background":false}}`,
			wantCode: routeExitAllow,
		},
		{
			name:     "grok subagent read_file of a skill its caller declares is allowed",
			format:   routeFormatGrok,
			root:     routePlanner,
			stdin:    `{"tool_name":"read_file","subagentType":"worker","tool_input":{"target_file":"/work/.grok/skills/shared/SKILL.md"}}`,
			wantCode: routeExitAllow,
		},
		{
			name:       "grok subagent read_file of a skill its caller does not declare is denied",
			format:     routeFormatGrok,
			root:       routePlanner,
			stdin:      `{"tool_name":"read_file","subagentType":"worker","tool_input":{"target_file":"/work/.grok/skills/notes/SKILL.md"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"notes", "worker"},
		},
		{
			name:       "grok spawn_subagent with a null subagentType is denied",
			format:     routeFormatGrok,
			root:       routePlanner,
			stdin:      `{"tool_name":"spawn_subagent","subagentType":null,"tool_input":{"description":"d","prompt":"p","subagent_type":"worker","background":false}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"not a name"},
		},
		{
			name:       "grok spawn_subagent with an empty subagentType is denied",
			format:     routeFormatGrok,
			root:       routePlanner,
			stdin:      `{"tool_name":"spawn_subagent","subagentType":"","tool_input":{"description":"d","prompt":"p","subagent_type":"worker","background":false}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"not a name"},
		},
		{
			name:       "antigravity invoke_subagent from a subagent conversation is denied with the subagent reason",
			format:     routeFormatAntigravity,
			root:       routePlanner,
			stdin:      `{"rootConversationId":"root-1","conversationId":"sub-1","toolCall":{"name":"invoke_subagent","args":{"Prompt":"p","Role":"r","TypeName":"worker"}}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{routeSubagentDeny},
		},
		{
			name:       "antigravity read_file from a subagent conversation is denied with the subagent reason",
			format:     routeFormatAntigravity,
			root:       routePlanner,
			stdin:      `{"rootConversationId":"root-1","conversationId":"sub-1","toolCall":{"name":"read_file","args":{"Path":"/work/.agents/skills/notes/SKILL.md"}}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{routeSubagentDeny},
		},
		{
			name:       "antigravity subagent payload with no conversation id is denied with the subagent reason",
			format:     routeFormatAntigravity,
			root:       routePlanner,
			stdin:      `{"rootConversationId":"root-1","toolCall":{"name":"invoke_subagent","args":{"Prompt":"p","Role":"r","TypeName":"worker"}}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{routeSubagentDeny},
		},
		{
			name:       "antigravity invoke_subagent with rootConversationId absent is denied with the subagent reason",
			format:     routeFormatAntigravity,
			root:       routePlanner,
			stdin:      `{"conversationId":"root-1","toolCall":{"name":"invoke_subagent","args":{"Prompt":"p","Role":"r","TypeName":"worker"}}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{routeSubagentDeny},
		},
		{
			name:       "antigravity read_file with rootConversationId absent is denied with the subagent reason",
			format:     routeFormatAntigravity,
			root:       routePlanner,
			stdin:      `{"conversationId":"root-1","toolCall":{"name":"read_file","args":{"Path":"/work/.agents/skills/notes/SKILL.md"}}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{routeSubagentDeny},
		},
		{
			name:       "antigravity invoke_subagent with rootConversationId null is denied with the subagent reason",
			format:     routeFormatAntigravity,
			root:       routePlanner,
			stdin:      `{"rootConversationId":null,"conversationId":"root-1","toolCall":{"name":"invoke_subagent","args":{"Prompt":"p","Role":"r","TypeName":"worker"}}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{routeSubagentDeny},
		},
		{
			name:       "antigravity read_file with rootConversationId null is denied with the subagent reason",
			format:     routeFormatAntigravity,
			root:       routePlanner,
			stdin:      `{"rootConversationId":null,"conversationId":"root-1","toolCall":{"name":"read_file","args":{"Path":"/work/.agents/skills/notes/SKILL.md"}}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{routeSubagentDeny},
		},
		{
			name:       "antigravity invoke_subagent with empty rootConversationId is denied with the subagent reason",
			format:     routeFormatAntigravity,
			root:       routePlanner,
			stdin:      `{"rootConversationId":"","conversationId":"root-1","toolCall":{"name":"invoke_subagent","args":{"Prompt":"p","Role":"r","TypeName":"worker"}}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{routeSubagentDeny},
		},
		{
			name:       "antigravity read_file with empty rootConversationId is denied with the subagent reason",
			format:     routeFormatAntigravity,
			root:       routePlanner,
			stdin:      `{"rootConversationId":"","conversationId":"root-1","toolCall":{"name":"read_file","args":{"Path":"/work/.agents/skills/notes/SKILL.md"}}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{routeSubagentDeny},
		},
		{
			name:       "antigravity invoke_subagent with numeric rootConversationId is denied with the subagent reason",
			format:     routeFormatAntigravity,
			root:       routePlanner,
			stdin:      `{"rootConversationId":7,"conversationId":"root-1","toolCall":{"name":"invoke_subagent","args":{"Prompt":"p","Role":"r","TypeName":"worker"}}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{routeSubagentDeny},
		},
		{
			name:       "antigravity read_file with numeric rootConversationId is denied with the subagent reason",
			format:     routeFormatAntigravity,
			root:       routePlanner,
			stdin:      `{"rootConversationId":7,"conversationId":"root-1","toolCall":{"name":"read_file","args":{"Path":"/work/.agents/skills/notes/SKILL.md"}}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{routeSubagentDeny},
		},
		{
			name:     "antigravity invoke_subagent from root with matching conversation ids is allowed",
			format:   routeFormatAntigravity,
			root:     routePlanner,
			stdin:    `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"invoke_subagent","args":{"Prompt":"p","Role":"r","TypeName":"worker"}}}`,
			wantCode: routeExitAllow,
		},
		{
			name:       "antigravity read_file from root with matching conversation ids and an undeclared skill is denied as root",
			format:     routeFormatAntigravity,
			root:       routePlanner,
			stdin:      `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"read_file","args":{"Path":"/work/.agents/skills/secrets/SKILL.md"}}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"secrets", "planner"},
		},
		{
			name:       "antigravity undeclared skill read with mixed-case path segments is denied as a skill read",
			format:     routeFormatAntigravity,
			root:       routePlanner,
			stdin:      `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"read_file","args":{"Path":"/work/.AGENTS/Skills/secrets/skill.md"}}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"secrets", "planner"},
		},
		{
			name:       "grok undeclared skill read with uppercase path segments is denied as a skill read",
			format:     routeFormatGrok,
			root:       routePlanner,
			stdin:      `{"tool_name":"read_file","tool_input":{"target_file":"/work/.GROK/SKILLS/secrets/Skill.MD"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"secrets", "planner"},
		},
		{
			name:     "antigravity declared skill read with mixed-case path segments from root is allowed",
			format:   routeFormatAntigravity,
			root:     routePlanner,
			stdin:    `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"read_file","args":{"Path":"/work/.Agents/Skills/notes/SKILL.md"}}}`,
			wantCode: routeExitAllow,
		},
		{
			name:     "codex Bash cat of a declared skill under .agents/skills from root is allowed",
			format:   routeFormatClaude,
			root:     routePlanner,
			stdin:    `{"tool_name":"Bash","tool_input":{"command":"cat .agents/skills/notes/SKILL.md"}}`,
			wantCode: routeExitAllow,
		},
		{
			name:     "codex Bash cat of a declared skill under .codex/skills from root is allowed",
			format:   routeFormatClaude,
			root:     routePlanner,
			stdin:    `{"tool_name":"Bash","tool_input":{"command":"cat .codex/skills/notes/SKILL.md"}}`,
			wantCode: routeExitAllow,
		},
		{
			name:       "codex Bash cat of an undeclared skill is denied and names the skill",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"cat .agents/skills/rogue-skill/SKILL.md"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"rogue-skill", "planner"},
		},
		{
			name:       "codex Bash command that reads a declared and an undeclared skill is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"cat .agents/skills/notes/SKILL.md && cat .agents/skills/rogue-skill/SKILL.md"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"rogue-skill"},
		},
		{
			name:     "codex Bash cat of a declared skill in double quotes is allowed",
			format:   routeFormatClaude,
			root:     routePlanner,
			stdin:    `{"tool_name":"Bash","tool_input":{"command":"cat \".agents/skills/notes/SKILL.md\""}}`,
			wantCode: routeExitAllow,
		},
		{
			name:       "codex Bash cat of an undeclared skill in single quotes is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"cat '.agents/skills/rogue-skill/SKILL.md'"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"rogue-skill"},
		},
		{
			name:       "codex Bash glob under skills fails closed",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"cat .agents/skills/*/SKILL.md"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"does not name one skill"},
		},
		{
			name:       "codex Bash listing of a skills directory fails closed",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"ls .agents/skills"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"does not name one skill"},
		},
		{
			name:     "codex Bash commands that read no skill pass through",
			format:   routeFormatClaude,
			root:     routePlanner,
			stdin:    `{"tool_name":"Bash","tool_input":{"command":"git status && cat README.md"}}`,
			wantCode: routeExitAllow,
		},
		{
			name:       "codex Bash with no command field fails closed",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"names no command"},
		},
		{
			name:       "codex Bash with an empty command fails closed",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"   "}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"names no command"},
		},
		{
			name:       "codex Bash PoC: dot segment in the skills path is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"cat .agents/./skills/rogue-skill/SKILL.md"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"rogue-skill"},
		},
		{
			name:       "codex Bash PoC: doubled slash in the skills path is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"cat .agents//skills/rogue-skill/SKILL.md"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"rogue-skill"},
		},
		{
			name:       "codex Bash PoC: quoted skills segment is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"cat .agents/\"skills\"/rogue-skill/SKILL.md"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"rogue-skill"},
		},
		{
			name:       "codex Bash PoC: empty quote pair inside the skills segment is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"cat .agents/sk\"\"ills/rogue-skill/SKILL.md"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"rogue-skill"},
		},
		{
			name:       "codex Bash PoC: empty quote pair inside the directory name is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"cat .ag\"\"ents/skills/rogue-skill/SKILL.md"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"rogue-skill"},
		},
		{
			name:       "codex Bash PoC: backslash escape inside the directory name is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"cat .ag\\ents/skills/rogue-skill/SKILL.md"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"rogue-skill"},
		},
		{
			name:       "codex Bash PoC: cd into the agents directory is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"cd .agents && cat skills/rogue-skill/SKILL.md"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"does not name one skill"},
		},
		{
			name:       "codex Bash PoC: parent reference after cd into a skill is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"cd .agents/skills/notes && cat ../rogue-skill/SKILL.md"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"does not name one skill"},
		},
		{
			name:       "codex Bash PoC: parent reference inside a skill path is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"cat .agents/skills/notes/.\\./rogue-skill/SKILL.md"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"does not name one skill"},
		},
		{
			name:       "codex Bash PoC: command substitution in the agents directory is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"cat $(echo .agents)/skills/rogue-skill/SKILL.md"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"does not name one skill"},
		},
		{
			name:       "codex Bash PoC: backtick substitution in the agents directory is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      "{\"tool_name\":\"Bash\",\"tool_input\":{\"command\":\"cat `printf .agents`/skills/rogue-skill/SKILL.md\"}}",
			wantCode:   routeExitAllow,
			wantReason: []string{"does not name one skill"},
		},
		{
			name:       "codex Bash PoC: brace expansion in the agents directory is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"cat {.agents,x}/skills/rogue-skill/SKILL.md"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"does not name one skill"},
		},
		{
			name:       "codex Bash PoC: variable assigned earlier in the command is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"P=.agents; cat $P/skills/rogue-skill/SKILL.md"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"does not name one skill"},
		},
		{
			name:       "codex Bash PoC: ANSI-C quoted directory name is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"cat $'\\x2eagents/skills/rogue-skill/SKILL.md'"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"does not name one skill"},
		},
		{
			name:       "codex Bash PoC: environment variable for the skills root is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"cat $CODEX_HOME/skills/rogue-skill/SKILL.md"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"does not name one skill"},
		},
		{
			name:       "codex Bash PoC: variable reused for a skill path is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"x=.agents/skills/notes/.\\.; cat $x/rogue-skill/SKILL.md"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"does not name one skill"},
		},
		{
			name:     "codex Bash cd and echo of a home variable with no skill path passes through",
			format:   routeFormatClaude,
			root:     routePlanner,
			stdin:    `{"tool_name":"Bash","tool_input":{"command":"cd src && echo $HOME"}}`,
			wantCode: routeExitAllow,
		},
		{
			name:     "codex Bash cat of README with no skill path passes through",
			format:   routeFormatClaude,
			root:     routePlanner,
			stdin:    `{"tool_name":"Bash","tool_input":{"command":"cat README.md"}}`,
			wantCode: routeExitAllow,
		},
		{
			name:       "codex Bash PoC: bash -c double-quoted skill read is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"bash -c \"cat .agents/skills/rogue-skill/SKILL.md\""}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"rogue-skill"},
		},
		{
			name:       "codex Bash PoC: sh -c single-quoted skill read is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"sh -c 'cat .agents/skills/rogue-skill/SKILL.md'"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"rogue-skill"},
		},
		{
			name:       "codex Bash PoC: bash -c skill read followed by a separator is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"bash -c \"cat .agents/skills/rogue-skill/SKILL.md; echo done\""}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"rogue-skill"},
		},
		{
			name:       "codex Bash PoC: bash -c cd into the skills folder is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"bash -c \"cd .agents && cat skills/rogue-skill/SKILL.md\""}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"does not name one skill"},
		},
		{
			name:       "codex Bash PoC: env -C into the agents folder is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"env -C .agents cat skills/rogue-skill/SKILL.md"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"does not name one skill"},
		},
		{
			name:       "codex Bash PoC: git -C into the agents folder is denied",
			format:     routeFormatClaude,
			root:       routePlanner,
			stdin:      `{"tool_name":"Bash","tool_input":{"command":"git -C .agents show skills/rogue-skill/SKILL.md"}}`,
			wantCode:   routeExitAllow,
			wantReason: []string{"does not name one skill"},
		},
		{
			name:     "codex Bash git -C in a subdirectory with no skill path passes through",
			format:   routeFormatClaude,
			root:     routePlanner,
			stdin:    `{"tool_name":"Bash","tool_input":{"command":"git -C subdir status"}}`,
			wantCode: routeExitAllow,
		},
		{
			name:     "codex Bash bash -c echo with no skill path passes through",
			format:   routeFormatClaude,
			root:     routePlanner,
			stdin:    `{"tool_name":"Bash","tool_input":{"command":"bash -c \"echo hello\""}}`,
			wantCode: routeExitAllow,
		},
		{
			name:     "codex Bash ls of a glob with no skill path passes through",
			format:   routeFormatClaude,
			root:     routePlanner,
			stdin:    `{"tool_name":"Bash","tool_input":{"command":"ls src/*.go"}}`,
			wantCode: routeExitAllow,
		},
	}

	digest, err := agentassembly.Digest(doc)
	if err != nil {
		t.Fatal(err)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := routeApp(t)
			if tt.reader != nil {
				a.in = tt.reader
			} else {
				a.in = bufio.NewReader(strings.NewReader(tt.stdin))
			}

			opts := routeOpts(t, writeAssembly(t, doc), "", "")
			opts.format = tt.format
			opts.root = tt.root
			opts.digest = digest
			code, err := a.runAssemblyRoute(context.Background(), opts)
			if err != nil || code != tt.wantCode {
				t.Fatalf("code = %d, err = %v, want code %d", code, err, tt.wantCode)
			}

			out := a.out.(*bytes.Buffer).String()
			if len(tt.wantReason) == 0 && out != "" {
				t.Fatalf("allow must print nothing on stdout, got %s", out)
			}

			for _, want := range tt.wantReason {
				if !strings.Contains(out, want) {
					t.Fatalf("deny output missing %q: %s", want, out)
				}
			}
		})
	}
}

// jevServer serves discovery and the handoff endpoint, returning the handler's status and body for each call.
func jevServer(t *testing.T, status int, body string, calls *atomic.Int32, gotBody *routeHandoffRequest) (*app, string) {
	t.Helper()
	a, host := agentsServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/opendepot/agents/v1/handoff" || r.Method != http.MethodPost {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}

		calls.Add(1)
		if gotBody != nil {
			if err := json.NewDecoder(r.Body).Decode(gotBody); err != nil {
				t.Errorf("decode handoff body: %v", err)
			}
		}

		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})

	return a, host
}

func TestRouteJevStopTurnsAllowIntoDeny(t *testing.T) {
	var calls atomic.Int32
	var got routeHandoffRequest
	a, host := jevServer(t, http.StatusOK, `{"proceed":false,"reason":"enough retries"}`, &calls, &got)
	summary := filepath.Join(a.dir, "summary.txt")
	if err := os.WriteFile(summary, []byte(strings.Repeat("s", maxRouteSummary+100)), 0o600); err != nil {
		t.Fatal(err)
	}

	opts := routeOpts(t, writeAssembly(t, routeDoc()), routeWorker, routePlanner)
	opts.jev = true
	opts.registry = host
	opts.summaryFile = summary
	code, err := a.runAssemblyRoute(context.Background(), opts)
	if err != nil || code != routeExitDeny {
		t.Fatalf("code = %d, err = %v", code, err)
	}

	if calls.Load() != 1 || got.LinkID != routeRetry || got.From != routeWorker || got.To != routePlanner {
		t.Fatalf("handoff not sent correctly: calls=%d body=%+v", calls.Load(), got)
	}

	if len(got.Summary) != maxRouteSummary || got.AssemblyDigest == "" || len(got.Graph.Nodes) == 0 {
		t.Fatalf("summary not capped or body incomplete: len=%d", len(got.Summary))
	}

	if stderr := a.errOut.(*bytes.Buffer).String(); !strings.Contains(stderr, "enough retries") {
		t.Fatalf("jev reason missing: %q", stderr)
	}
}

func TestRouteJevProceedAllowsAndSavesState(t *testing.T) {
	var calls atomic.Int32
	a, host := jevServer(t, http.StatusOK, `{"proceed":true}`, &calls, nil)
	opts := routeOpts(t, writeAssembly(t, routeDoc()), routeWorker, routePlanner)
	opts.jev = true
	opts.registry = host
	code, err := a.runAssemblyRoute(context.Background(), opts)
	if err != nil || code != routeExitAllow {
		t.Fatalf("code = %d, err = %v", code, err)
	}

	if _, err := os.Stat(opts.state); err != nil {
		t.Fatalf("allowed retry should persist state: %v", err)
	}
}

func TestRouteJevFallsBackWhenUnavailable(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{"server error", http.StatusServiceUnavailable, `{"error":"jev_unavailable"}`},
		{"bad body", http.StatusOK, `nope`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls atomic.Int32
			a, host := jevServer(t, tt.status, tt.body, &calls, nil)
			opts := routeOpts(t, writeAssembly(t, routeDoc()), routePlanner, routeWorker)
			opts.jev = true
			opts.registry = host
			code, err := a.runAssemblyRoute(context.Background(), opts)
			if err != nil || code != routeExitAllow {
				t.Fatalf("fallback should keep the deterministic allow, code = %d, err = %v", code, err)
			}
		})
	}
}

func TestRouteJevUnreachableFallsBack(t *testing.T) {
	a := routeApp(t)
	a.scheme = "http"
	a.httpClient = &http.Client{}
	opts := routeOpts(t, writeAssembly(t, routeDoc()), routePlanner, routeWorker)
	opts.jev = true
	opts.registry = "127.0.0.1:1"
	code, err := a.runAssemblyRoute(context.Background(), opts)
	if err != nil || code != routeExitAllow {
		t.Fatalf("unreachable registry should fall back, code = %d, err = %v", code, err)
	}
}

func TestRouteJevWithoutRegistryFallsBack(t *testing.T) {
	a := routeApp(t)
	opts := routeOpts(t, writeAssembly(t, routeDoc()), routePlanner, routeWorker)
	opts.jev = true
	code, err := a.runAssemblyRoute(context.Background(), opts)
	if err != nil || code != routeExitAllow {
		t.Fatalf("code = %d, err = %v", code, err)
	}
}

func TestRouteJevIsNotCalledForDeterministicDeny(t *testing.T) {
	var calls atomic.Int32
	a, host := jevServer(t, http.StatusOK, `{"proceed":true}`, &calls, nil)
	opts := routeOpts(t, writeAssembly(t, routeDoc()), routeWorker, routeNotes)
	opts.jev = true
	opts.registry = host
	code, err := a.runAssemblyRoute(context.Background(), opts)
	if err != nil || code != routeExitDeny {
		t.Fatalf("code = %d, err = %v", code, err)
	}

	if calls.Load() != 0 {
		t.Fatalf("jev must never be asked to override a deny, calls = %d", calls.Load())
	}
}

func TestRouteJevStopWithoutReasonUsesDefault(t *testing.T) {
	var calls atomic.Int32
	a, host := jevServer(t, http.StatusOK, `{"proceed":false}`, &calls, nil)
	opts := routeOpts(t, writeAssembly(t, routeDoc()), routeWorker, routePlanner)
	opts.jev = true
	opts.registry = host
	code, err := a.runAssemblyRoute(context.Background(), opts)
	if err != nil || code != routeExitDeny {
		t.Fatalf("code = %d, err = %v", code, err)
	}

	if !strings.Contains(a.errOut.(*bytes.Buffer).String(), "stopping retries") {
		t.Fatal("default stop reason missing")
	}
}

func TestReadRouteSummaryCapsAndHandlesEmpty(t *testing.T) {
	if s, err := readRouteSummary(""); err != nil || s != "" {
		t.Fatalf("empty path: %q, %v", s, err)
	}

	path := filepath.Join(t.TempDir(), "s.txt")
	if err := os.WriteFile(path, []byte(strings.Repeat("a", maxRouteSummary*2)), 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := readRouteSummary(path)
	if err != nil || len(s) != maxRouteSummary {
		t.Fatalf("len = %d, err = %v", len(s), err)
	}
}

func TestLoadRouteStateMissingAndNull(t *testing.T) {
	s, err := loadRouteState(filepath.Join(t.TempDir(), "none.json"))
	if err != nil || s == nil || len(s) != 0 {
		t.Fatalf("missing state: %v, %v", s, err)
	}

	path := filepath.Join(t.TempDir(), "null.json")
	if err := os.WriteFile(path, []byte("null"), 0o600); err != nil {
		t.Fatal(err)
	}

	s, err = loadRouteState(path)
	if err != nil || s == nil {
		t.Fatalf("null state: %v, %v", s, err)
	}
}

func TestLoadRouteStateRejectsOversizedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.json")
	if err := os.WriteFile(path, bytes.Repeat([]byte(" "), maxRouteStateBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := loadRouteState(path); err == nil {
		t.Fatal("expected an oversized state error")
	}
}

func TestLoadRouteStateRefusesSymlinkedFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.json")
	if err := os.WriteFile(target, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	link := filepath.Join(dir, "state.json")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}

	if _, err := loadRouteState(link); err == nil {
		t.Fatal("expected a symlinked state file to be refused")
	}
}

func TestRouteRefusesSymlinkedAssembly(t *testing.T) {
	link := filepath.Join(t.TempDir(), configFileName)
	if err := os.Symlink(writeAssembly(t, routeDoc()), link); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}

	code, err := routeApp(t).runAssemblyRoute(context.Background(), routeOpts(t, link, routePlanner, routeWorker))
	if code != routeExitError || err == nil {
		t.Fatalf("code = %d, err = %v; want routeExitError for a symlinked assembly", code, err)
	}
}

func TestRouteRefusesOversizedAssembly(t *testing.T) {
	path := writeAssembly(t, routeDoc())
	if err := os.WriteFile(path, bytes.Repeat([]byte("#"), maxAssemblyBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}

	code, err := routeApp(t).runAssemblyRoute(context.Background(), routeOpts(t, path, routePlanner, routeWorker))
	if code != routeExitError || err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("code = %d, err = %v; want routeExitError with a size refusal", code, err)
	}
}

func TestRouteJevRefusesUnsafeProjectBeforeNetwork(t *testing.T) {
	const validProject = "opendepot {\n  registry = \"registry.example.com\"\n}\n"
	cases := map[string]func(t *testing.T, path string){
		"symlinked": func(t *testing.T, path string) {
			target := filepath.Join(t.TempDir(), configFileName)
			if err := os.WriteFile(target, []byte(validProject), 0o600); err != nil {
				t.Fatal(err)
			}

			if err := os.Symlink(target, path); err != nil {
				t.Skipf("symlinks unsupported: %v", err)
			}
		},
		"oversized": func(t *testing.T, path string) {
			if err := os.WriteFile(path, bytes.Repeat([]byte("#"), maxAssemblyBytes+1), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	}

	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			a, host := jevServer(t, http.StatusOK, `{"proceed":false,"reason":"stop"}`, &calls, nil)
			setup(t, a.path(configFileName))

			opts := routeOpts(t, writeAssembly(t, routeDoc()), routeWorker, routePlanner)
			opts.jev = true
			opts.registry = host
			code, err := a.runAssemblyRoute(context.Background(), opts)
			if code != routeExitError || err == nil {
				t.Fatalf("code = %d, err = %v; want routeExitError for an unsafe project", code, err)
			}

			if calls.Load() != 0 {
				t.Fatalf("registry was contacted %d times; want 0", calls.Load())
			}
		})
	}
}

func TestRouteJevTimeoutIsAtMostThreeSeconds(t *testing.T) {
	if routeJevTimeout > 3*time.Second {
		t.Fatalf("jev timeout %v must be at most 3s", routeJevTimeout)
	}
}
