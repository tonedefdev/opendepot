//go:build liveharness

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// hookRouteCommands returns every OpenDepot route handler command in the hook file at path.
func hookRouteCommands(t *testing.T, path string) []string {
	t.Helper()
	var root any
	if err := json.Unmarshal([]byte(readFile(t, path)), &root); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}

	var commands []string
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for _, child := range x {
				walk(child)
			}
		case []any:
			for _, child := range x {
				walk(child)
			}
		case string:
			if strings.HasPrefix(x, hookOwnedPrefix) {
				commands = append(commands, x)
			}
		}
	}

	walk(root)
	return commands
}

// routeArgs returns the flags of a hook route command, without the leading command words.
func routeArgs(command string) []string {
	return strings.Fields(strings.TrimPrefix(command, hookOwnedPrefix))
}

// undeclaredRouteArgs retargets the hand-off to the notes node and drops the link ID, so no delegates or retry link
// covers it.
func undeclaredRouteArgs(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--link":
			i++
		case "--to":
			out = append(out, "--to", "notes")
			i++
		default:
			out = append(out, args[i])
		}
	}

	return out
}

// runHookRoute runs one hook route command in process, the way the platform runs the hook, and returns the exit
// code and the output.
func runHookRoute(t *testing.T, args []string) (int, string) {
	t.Helper()
	stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
	code := routeExitAllow
	a := &app{out: stdout, errOut: stderr, exit: func(c int) { code = c }}
	cmd := assemblyRouteCommand(a)
	cmd.SetArgs(append(args, "--state", filepath.Join(t.TempDir(), "state.json")))
	if err := cmd.Execute(); err != nil {
		t.Fatalf("route %v: %v", args, err)
	}

	return code, stdout.String() + stderr.String()
}

// assertDenyJSON checks that out is the deny decision in the JSON shape of format, with nothing else in it.
func assertDenyJSON(t *testing.T, format, out string) {
	t.Helper()
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%s deny output is not JSON: %v\n%s", format, err, out)
	}

	decisionKey, reasonKey := "permissionDecision", "permissionDecisionReason"
	body := got
	topLevel := 2
	wantKeys := []string{decisionKey, reasonKey}
	switch format {
	case routeFormatCopilot:
	case routeFormatClaude:
		inner, ok := got["hookSpecificOutput"].(map[string]any)
		if !ok {
			t.Fatalf("claude-hook deny: want hookSpecificOutput object, got %s", out)
		}

		if inner["hookEventName"] != "PreToolUse" {
			t.Fatalf("claude-hook deny: hookEventName = %v, want PreToolUse", inner["hookEventName"])
		}

		body, topLevel = inner, 1
		wantKeys = append(wantKeys, "hookEventName")
	case routeFormatGrok:
		decisionKey, reasonKey = "decision", "reason"
		wantKeys = []string{decisionKey, reasonKey}
	default:
		t.Fatalf("format %q has no JSON deny shape", format)
	}

	if len(got) != topLevel || len(body) != len(wantKeys) {
		t.Fatalf("%s deny: unexpected shape %s", format, out)
	}

	for _, k := range wantKeys {
		if _, ok := body[k]; !ok {
			t.Fatalf("%s deny: missing %q in %s", format, k, out)
		}
	}

	if body[decisionKey] != "deny" {
		t.Fatalf("%s deny: %s = %v, want deny", format, decisionKey, body[decisionKey])
	}

	if reason, _ := body[reasonKey].(string); reason == "" {
		t.Fatalf("%s deny: empty %s in %s", format, reasonKey, out)
	}
}

// TestLiveHarnessMockHookRoute applies each harness's golden single-harness ZIP, then runs every route command that
// its hook file wrote. The declared hand-off is allowed, and the undeclared hand-off is denied in the harness format.
func TestLiveHarnessMockHookRoute(t *testing.T) {
	for _, tc := range roundTripCases() {
		if tc.hook == "" {
			continue
		}

		t.Run(tc.target, func(t *testing.T) {
			isolateHome(t)
			dir := t.TempDir()
			files := unzipInto(t, filepath.Join("testdata", "assembly", "roundtrip", tc.target, "agent-export.zip"), dir)

			reg := newFakeRegistry(t)
			publishRoundTrip(t, reg, files, tc)
			a := testApp(reg, dir)
			a.httpClient = &http.Client{Transport: hostRewrite{host: reg.host, base: reg.server.Client().Transport}}
			if err := a.applyProject(context.Background(), applyOptions{}); err != nil {
				t.Fatalf("apply: %v", err)
			}

			t.Chdir(dir)
			commands := hookRouteCommands(t, filepath.Join(dir, tc.hook))
			if len(commands) == 0 {
				t.Fatalf("hook %s has no OpenDepot route handler", tc.hook)
			}

			for _, command := range commands {
				args := routeArgs(command)
				if !slices.Contains(args, tc.format) {
					t.Fatalf("hook command %q does not use format %s", command, tc.format)
				}

				if code, out := runHookRoute(t, slices.Clone(args)); code != routeExitAllow || out != "" {
					t.Fatalf("declared handoff: exit %d, output %q; want exit 0 and no output", code, out)
				}

				code, out := runHookRoute(t, undeclaredRouteArgs(args))
				if code != routeExitDeny {
					t.Fatalf("undeclared handoff: exit %d, output %q; want exit 2", code, out)
				}

				if tc.format == routeFormatText {
					if !strings.Contains(out, tc.denyMarker) {
						t.Fatalf("undeclared handoff: output %q; want %q", out, tc.denyMarker)
					}

					continue
				}

				assertDenyJSON(t, tc.format, out)
				if !strings.Contains(out, tc.denyMarker) {
					t.Fatalf("undeclared handoff: output %q; want %q", out, tc.denyMarker)
				}
			}
		})
	}
}
