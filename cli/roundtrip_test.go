package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// roundTripCase is one export harness. Its golden ZIP is applied as shipped, and the registry serves the agent bodies
// from the same ZIP.
type roundTripCase struct {
	target     string
	planner    string
	worker     string
	installed  []string
	hook       string
	hookDir    string
	format     string
	denyMarker string
	delegate   string
	rogue      string
	skill      string
	rogueSkill string
}

// hostRewrite sends the HCL's registry host and namespace to the loopback registry, so the exported HCL is used
// without edits.
type hostRewrite struct {
	host string
	base http.RoundTripper
}

func (h hostRewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.URL.Host = h.host
	clone.Host = h.host
	clone.URL.Path = strings.Replace(clone.URL.Path, "/opendepot/agents/v1/team/", "/opendepot/agents/v1/acme/", 1)

	return h.base.RoundTrip(clone)
}

// unzipInto extracts every file of the ZIP at zipPath into dir and returns the contents by path.
func unzipInto(t *testing.T, zipPath, dir string) map[string][]byte {
	t.Helper()
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}

	defer r.Close()
	files := map[string][]byte{}
	for _, f := range r.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}

		content, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}

		target := filepath.Join(dir, f.Name)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(target, content, 0o644); err != nil {
			t.Fatal(err)
		}

		files[f.Name] = content
	}

	return files
}

// publishRoundTrip seeds the registry with the two agent bodies from the golden ZIP and the standard skill.
func publishRoundTrip(t *testing.T, reg *fakeRegistry, files map[string][]byte, tc roundTripCase) {
	t.Helper()
	reg.publish(t, kindAgent, "public-agent", release{version: "1.0.0", files: map[string]string{"public-agent" + filepath.Ext(tc.planner): string(files[tc.planner])}})
	reg.publish(t, kindAgent, "worker-agent", release{version: "1.0.0", files: map[string]string{"worker-agent" + filepath.Ext(tc.worker): string(files[tc.worker])}})
	reg.publish(t, kindSkill, "public-skill", release{version: "1.0.0", files: map[string]string{"SKILL.md": skillDoc}})
}

// routeCheck is one route call from a harness payload, and whether the route must deny it.
type routeCheck struct {
	name    string
	payload string
	deny    bool
}

// hookRoute returns the flags of the first OpenDepot route command in the hook file at path, so the test routes with
// the exact arguments that apply wrote.
func hookRoute(t *testing.T, path string) map[string]string {
	t.Helper()
	var doc any
	if err := json.Unmarshal([]byte(readFile(t, path)), &doc); err != nil {
		t.Fatalf("parse hook file %s: %v", path, err)
	}

	cmd := findHookCommand(doc)
	if cmd == "" {
		t.Fatalf("hook file %s has no %q command", path, hookOwnedPrefix)
	}

	fields := strings.Fields(strings.TrimPrefix(cmd, hookOwnedPrefix))
	flags := map[string]string{}
	for i := 0; i+1 < len(fields); i += 2 {
		flags[fields[i]] = fields[i+1]
	}

	for _, f := range []string{"--assembly", "--digest", "--root", "--format"} {
		if flags[f] == "" {
			t.Fatalf("hook command %q has no %s", cmd, f)
		}
	}

	return flags
}

// findHookCommand returns the first string in the decoded JSON document that starts with the OpenDepot route command.
func findHookCommand(v any) string {
	switch x := v.(type) {
	case string:
		if strings.HasPrefix(x, hookOwnedPrefix) {
			return x
		}
	case map[string]any:
		for _, c := range x {
			if s := findHookCommand(c); s != "" {
				return s
			}
		}
	case []any:
		for _, c := range x {
			if s := findHookCommand(c); s != "" {
				return s
			}
		}
	}

	return ""
}

func TestRoundTripAgentAssemblyExport(t *testing.T) {
	cases := []roundTripCase{
		{
			target:     "copilot",
			planner:    ".github/agents/planner.agent.md",
			worker:     ".github/agents/worker.agent.md",
			installed:  []string{".github/agents/planner.agent.md", ".github/agents/worker.agent.md"},
			hook:       ".github/hooks/opendepot.json",
			format:     routeFormatCopilot,
			denyMarker: `"permissionDecision":"deny"`,
			delegate:   `{"toolName":"task","toolArgs":{"agent_type":"worker"}}`,
			rogue:      `{"toolName":"task","toolArgs":{"agent_type":"rogue"}}`,
			skill:      `{"toolName":"skill","toolArgs":{"skill":"notes"}}`,
			rogueSkill: `{"toolName":"skill","toolArgs":{"skill":"rogue-skill"}}`,
		},
		{
			target:     "claude",
			planner:    ".claude/agents/planner.md",
			worker:     ".claude/agents/worker.md",
			installed:  []string{".claude/agents/planner.md", ".claude/agents/worker.md"},
			hook:       ".claude/settings.json",
			format:     routeFormatClaude,
			denyMarker: `"permissionDecision":"deny"`,
			// The Task and Skill payload shapes are doc-sourced and UNVERIFIED LIVE.
			delegate:   `{"tool_name":"Task","tool_input":{"subagent_type":"worker"}}`,
			rogue:      `{"tool_name":"Task","tool_input":{"subagent_type":"rogue"}}`,
			skill:      `{"tool_name":"Skill","tool_input":{"skill":"notes"}}`,
			rogueSkill: `{"tool_name":"Skill","tool_input":{"skill":"rogue-skill"}}`,
		},
		{
			target:     "codex",
			planner:    ".codex/agents/planner.toml",
			worker:     ".codex/agents/worker.toml",
			installed:  []string{".codex/agents/planner.toml", ".codex/agents/worker.toml"},
			hook:       ".codex/hooks.json",
			format:     routeFormatClaude,
			denyMarker: `"permissionDecision":"deny"`,
			// The codex delegation payload is measured from a live codex run: tool_name collaborationspawn_agent, target
			// at tool_input.agent_type. The codex skill payload was not measured, so only delegation is covered.
			delegate: `{"tool_name":"collaborationspawn_agent","tool_input":{"agent_type":"worker"}}`,
			rogue:    `{"tool_name":"collaborationspawn_agent","tool_input":{"agent_type":"rogue"}}`,
		},
		{
			target:     "grok",
			planner:    ".grok/agents/planner.md",
			worker:     ".grok/agents/worker.md",
			installed:  []string{".grok/agents/planner.md", ".grok/agents/worker.md"},
			hook:       ".grok/hooks/opendepot.json",
			format:     routeFormatGrok,
			denyMarker: `"decision":"deny"`,
			delegate:   `{"tool_name":"spawn_subagent","tool_input":{"subagent_type":"worker"}}`,
			rogue:      `{"tool_name":"spawn_subagent","tool_input":{"subagent_type":"rogue"}}`,
		},
		{
			target:     "antigravity",
			planner:    ".agents/agents/planner.md",
			worker:     ".agents/agents/worker.md",
			installed:  []string{".agents/agents/planner.md", ".agents/agents/worker.md"},
			hook:       ".agents/hooks.json",
			hookDir:    ".agents",
			format:     routeFormatAntigravity,
			denyMarker: `"decision":"deny"`,
			delegate:   `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"invoke_subagent","args":{"TypeName":"worker"}}}`,
			rogue:      `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"invoke_subagent","args":{"TypeName":"rogue"}}}`,
			skill:      `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"read_file","args":{"Path":"/tmp/x/.agents/skills/notes/SKILL.md"}}}`,
			rogueSkill: `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"read_file","args":{"Path":"/tmp/x/.agents/skills/rogue-skill/SKILL.md"}}}`,
		},
		{
			target:    "agents-md",
			planner:   "planner/AGENTS.md",
			worker:    "worker/AGENTS.md",
			installed: []string{agentsMDFile},
		},
	}

	for _, tc := range cases {
		t.Run(tc.target, func(t *testing.T) {
			isolateHome(t)
			dir := t.TempDir()
			files := unzipInto(t, filepath.Join("testdata", "assembly", "roundtrip", tc.target, "agent-export.zip"), dir)
			hclBefore := readFile(t, filepath.Join(dir, configFileName))

			// The archive carries the agent files without an install record. Apply refuses to overwrite an unrecorded
			// file that differs from the registry copy, so the project starts without them.
			for _, p := range []string{tc.planner, tc.worker} {
				if err := os.Remove(filepath.Join(dir, p)); err != nil && !os.IsNotExist(err) {
					t.Fatal(err)
				}
			}

			reg := newFakeRegistry(t)
			publishRoundTrip(t, reg, files, tc)
			a := testApp(reg, dir)
			a.httpClient = &http.Client{Transport: hostRewrite{host: reg.host, base: reg.server.Client().Transport}}
			if err := a.applyProject(context.Background(), applyOptions{}); err != nil {
				t.Fatalf("apply: %v", err)
			}

			if hclAfter := readFile(t, filepath.Join(dir, configFileName)); hclAfter != hclBefore {
				t.Fatalf("%s changed during apply", configFileName)
			}

			for _, p := range tc.installed {
				if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
					t.Fatalf("missing installed file %s: %v", p, err)
				}
			}

			if tc.hook == "" {
				for _, other := range cases {
					if other.hook == "" {
						continue
					}

					if _, err := os.Stat(filepath.Join(dir, other.hook)); !os.IsNotExist(err) {
						t.Fatalf("agents-md wrote hook file %s: %v", other.hook, err)
					}
				}
			} else if _, err := os.Stat(filepath.Join(dir, tc.hook)); err != nil {
				t.Fatalf("missing hook file %s: %v", tc.hook, err)
			}

			if tc.hook == "" {
				return
			}

			hook := hookRoute(t, filepath.Join(dir, tc.hook))
			if hook["--format"] != tc.format {
				t.Fatalf("hook format %q, want %q", hook["--format"], tc.format)
			}

			// The hook runs from hookDir, so a relative --assembly resolves from there, not from the project root.
			hookCwd := filepath.Join(dir, tc.hookDir)
			stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
			a.out, a.errOut = stdout, stderr
			state := filepath.Join(t.TempDir(), "state.json")
			route := func(payload string) (int, error) {
				a.in = bufio.NewReader(strings.NewReader(payload))
				stdout.Reset()
				stderr.Reset()
				return a.runAssemblyRoute(context.Background(), routeOptions{
					assembly: filepath.Join(hookCwd, hook["--assembly"]),
					digest:   hook["--digest"],
					root:     hook["--root"],
					state:    state,
					format:   hook["--format"],
				})
			}

			checks := []routeCheck{
				{name: "delegation to worker", payload: tc.delegate},
				{name: "delegation to undeclared agent", payload: tc.rogue, deny: true},
			}

			if tc.skill != "" {
				checks = append(checks,
					routeCheck{name: "declared skill", payload: tc.skill},
					routeCheck{name: "undeclared skill", payload: tc.rogueSkill, deny: true},
				)
			}

			for _, c := range checks {
				t.Run(c.name, func(t *testing.T) {
					code, err := route(c.payload)
					if err != nil {
						t.Fatal(err)
					}

					out := stdout.String() + stderr.String()
					if !c.deny {
						if code != routeExitAllow || out != "" {
							t.Fatalf("exit %d, output %q; want exit %d and no output", code, out, routeExitAllow)
						}

						return
					}

					if code != routeExitAllow || !strings.Contains(stdout.String(), tc.denyMarker) {
						t.Fatalf("exit %d, stdout %q; want exit %d with %q on stdout", code, stdout.String(), routeExitAllow, tc.denyMarker)
					}
				})
			}
		})
	}
}
