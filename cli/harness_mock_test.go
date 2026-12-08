//go:build liveharness

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// harnessRouteCases are the five hook harnesses. Each payload is a tool call in the shape that the harness sends to
// its hook, as assembly_route.go reads it. The Codex delegation payload is measured from a live codex run: tool_name
// collaborationspawn_agent, target at tool_input.agent_type. The Claude delegation row uses the Task form (tool_name
// Task, target at tool_input.subagent_type), which is the spec format and not the measured live shape. The measured
// live Claude delegation shape is tool_name Agent, target at tool_input.subagent_type. The Agent shape has no mock row
// because the live test TestLiveClaudeDelegation already covers it against the real CLI, and the route is the same for
// Task and Agent, so a mock row would repeat that check. The Claude skill payload is
// measured from a live claude run: tool_name Skill, target at tool_input.skill. The Codex skill row is a
// route-contract fixture, not a measured payload: a headless codex run exposed no skill tool and read SKILL.md with
// Bash, so no Codex Skill-tool payload exists to measure.
var harnessRouteCases = []roundTripCase{
	{
		target:     "copilot",
		planner:    ".github/agents/planner.agent.md",
		worker:     ".github/agents/worker.agent.md",
		hook:       ".github/hooks/opendepot.json",
		format:     routeFormatCopilot,
		delegate:   `{"toolName":"task","toolArgs":{"agent_type":"worker"}}`,
		rogue:      `{"toolName":"task","toolArgs":{"agent_type":"rogue"}}`,
		skill:      `{"toolName":"skill","toolArgs":{"skill":"notes"}}`,
		rogueSkill: `{"toolName":"skill","toolArgs":{"skill":"rogue-skill"}}`,
	},
	{
		target:     "claude",
		planner:    ".claude/agents/planner.md",
		worker:     ".claude/agents/worker.md",
		hook:       ".claude/settings.json",
		format:     routeFormatClaude,
		delegate:   `{"tool_name":"Task","tool_input":{"subagent_type":"worker"}}`,
		rogue:      `{"tool_name":"Task","tool_input":{"subagent_type":"rogue"}}`,
		skill:      `{"tool_name":"Skill","tool_input":{"skill":"notes"}}`,
		rogueSkill: `{"tool_name":"Skill","tool_input":{"skill":"rogue-skill"}}`,
	},
	{
		target:     "codex",
		planner:    ".codex/agents/planner.toml",
		worker:     ".codex/agents/worker.toml",
		hook:       ".codex/hooks.json",
		format:     routeFormatClaude,
		delegate:   `{"tool_name":"collaborationspawn_agent","tool_input":{"agent_type":"worker"}}`,
		rogue:      `{"tool_name":"collaborationspawn_agent","tool_input":{"agent_type":"rogue"}}`,
		skill:      `{"tool_name":"Skill","tool_input":{"skill":"notes"}}`,
		rogueSkill: `{"tool_name":"Skill","tool_input":{"skill":"rogue-skill"}}`,
	},
	{
		target:   "grok",
		planner:  ".grok/agents/planner.md",
		worker:   ".grok/agents/worker.md",
		hook:     ".grok/hooks/opendepot.json",
		format:   routeFormatGrok,
		delegate: `{"tool_name":"spawn_subagent","tool_input":{"subagent_type":"worker"}}`,
		rogue:    `{"tool_name":"spawn_subagent","tool_input":{"subagent_type":"rogue"}}`,
	},
	{
		target:     "antigravity",
		planner:    ".agents/agents/planner.md",
		worker:     ".agents/agents/worker.md",
		hook:       ".agents/hooks.json",
		format:     routeFormatAntigravity,
		delegate:   `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"invoke_subagent","args":{"TypeName":"worker"}}}`,
		rogue:      `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"invoke_subagent","args":{"TypeName":"rogue"}}}`,
		skill:      `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"read_file","args":{"Path":"/tmp/x/.agents/skills/notes/SKILL.md"}}}`,
		rogueSkill: `{"rootConversationId":"root-1","conversationId":"root-1","toolCall":{"name":"read_file","args":{"Path":"/tmp/x/.agents/skills/rogue-skill/SKILL.md"}}}`,
	},
}

// codexBashNotesRead and codexBashRogueRead are the Codex Bash payloads for a skill read, measured from the live run in
// TestLiveCodexSkill: tool_name Bash, the command at tool_input.command.
const (
	codexBashNotesRead = `{"tool_name":"Bash","tool_input":{"command":"cat .agents/skills/notes/SKILL.md"}}`
	codexBashRogueRead = `{"tool_name":"Bash","tool_input":{"command":"cat .agents/skills/rogue-skill/SKILL.md"}}`
)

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
	case routeFormatGrok, routeFormatAntigravity:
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

// TestLiveHarnessMockHookRoute applies each harness's golden single-harness ZIP and routes the payloads that the
// harness sends to the hook file that apply wrote. The declared delegation and skill are allowed with no output. The
// undeclared ones are denied with the harness deny JSON on stdout, and the exit code is 0.
func TestLiveHarnessMockHookRoute(t *testing.T) {
	for _, tc := range harnessRouteCases {
		t.Run(tc.target, func(t *testing.T) {
			recordLive(t, tc.target, "mock")
			isolateHome(t)
			stage := t.TempDir()
			files := unzipInto(t, filepath.Join("testdata", "assembly", "roundtrip", tc.target, "agent-export.zip"), stage)
			dir := t.TempDir()
			for _, name := range []string{configFileName, "assembly.json"} {
				if err := os.WriteFile(filepath.Join(dir, name), files[name], 0o644); err != nil {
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

			hook := hookRoute(t, filepath.Join(dir, tc.hook))
			if hook["--format"] != tc.format {
				t.Fatalf("hook format %q, want %q", hook["--format"], tc.format)
			}

			// The hook's --assembly is relative to the directory the harness runs the hook from, not the project root.
			runDir := hookWriters[tc.target].runDir
			stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
			a.out, a.errOut = stdout, stderr
			state := filepath.Join(t.TempDir(), "state.json")
			route := func(payload string) (int, error) {
				a.in = bufio.NewReader(strings.NewReader(payload))
				stdout.Reset()
				stderr.Reset()
				return a.runAssemblyRoute(context.Background(), routeOptions{
					assembly: filepath.Join(dir, runDir, hook["--assembly"]),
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

			// Codex reads a skill through its Bash tool. These are the measured payloads from TestLiveCodexSkill.
			if tc.target == "codex" {
				checks = append(checks,
					routeCheck{name: "declared skill read through bash", payload: codexBashNotesRead},
					routeCheck{name: "undeclared skill read through bash", payload: codexBashRogueRead, deny: true},
				)
			}

			for _, c := range checks {
				t.Run(c.name, func(t *testing.T) {
					recordLive(t, tc.target, "mock")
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

					if code != routeExitAllow || stderr.Len() != 0 {
						t.Fatalf("exit %d, output %q; want exit %d with the deny JSON on stdout", code, out, routeExitAllow)
					}

					assertDenyJSON(t, tc.format, stdout.String())
				})
			}
		})
	}
}
