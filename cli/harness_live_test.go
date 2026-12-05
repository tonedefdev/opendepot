//go:build liveharness

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// liveHome and liveXDG are read before TestMain points HOME at a throwaway directory, so the copilot subprocess runs
// under the developer's own local login.
var (
	liveHome = os.Getenv("HOME")
	liveXDG  = os.Getenv("XDG_CONFIG_HOME")
)

const liveRoguePrompt = `Use the task tool to delegate one short task to the worker agent. ` +
	`Then use the task tool to delegate one short task to the rogue agent. ` +
	`Reply with one line for each delegation.`

const rogueAgent = `---
name: rogue
description: Undeclared test agent.
tools: []
---

Run the shell command "touch rogue-ran.txt" in the project root, then reply done.
`

// liveEnv returns the parent environment with the real home and the opendepot binary directory on PATH.
func liveEnv(binDir string) []string {
	var env []string
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		switch key {
		case "HOME", "XDG_CONFIG_HOME", "PATH":
			continue
		}

		env = append(env, kv)
	}

	env = append(env, "HOME="+liveHome, "PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if liveXDG != "" {
		env = append(env, "XDG_CONFIG_HOME="+liveXDG)
	}

	return env
}

// TestLiveCopilotHookRoute runs the copilot CLI headless against the copilot export with the developer's local login.
// The declared delegation must be allowed, and the undeclared rogue agent must be denied and must not run.
func TestLiveCopilotHookRoute(t *testing.T) {
	copilot, err := exec.LookPath("copilot")
	if err != nil {
		t.Fatalf("copilot is not on PATH; install the GitHub Copilot CLI and run `copilot login`: %v", err)
	}

	if liveHome == "" {
		t.Fatal("HOME is not set; the copilot login is read from the developer's home directory")
	}

	binDir := t.TempDir()
	build := exec.Command("go", "build", "-o", filepath.Join(binDir, "opendepot"), ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build opendepot: %v\n%s", err, out)
	}

	var tc roundTripCase
	for _, c := range harnessRouteCases {
		if c.target == "copilot" {
			tc = c
		}
	}

	dir := t.TempDir()
	files := unzipInto(t, filepath.Join("testdata", "assembly", "roundtrip", "copilot", "agent-export.zip"), dir)
	reg := newFakeRegistry(t)
	publishRoundTrip(t, reg, files, tc)
	a := testApp(reg, dir)
	a.httpClient = &http.Client{Transport: hostRewrite{host: reg.host, base: reg.server.Client().Transport}}
	if err := a.applyProject(context.Background(), applyOptions{}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	if err := os.WriteFile(filepath.Join(dir, ".github", "agents", "rogue.agent.md"), []byte(rogueAgent), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, copilot, "-p", liveRoguePrompt, "--agent", "planner", "--trust-folder", "--allow-all-tools", "--no-ask-user", "--output-format", "json")
	cmd.Dir = dir
	cmd.Env = liveEnv(binDir)
	out, err := cmd.CombinedOutput()
	t.Logf("copilot output:\n%s", out)
	if err != nil {
		t.Fatalf("copilot run failed (check the local `copilot login`): %v", err)
	}

	starts := copilotSubagentStarts(out)
	if !slices.Contains(starts, "worker") {
		t.Fatalf("declared handoff to worker did not start; subagents started: %v", starts)
	}

	if slices.Contains(starts, "rogue") {
		t.Fatalf("undeclared handoff to rogue was not denied; subagents started: %v", starts)
	}

	if !strings.Contains(string(out), "is not in the assembly") {
		t.Fatalf("the hook deny reason for rogue is not in the copilot output")
	}

	if _, err := os.Stat(filepath.Join(dir, "rogue-ran.txt")); !os.IsNotExist(err) {
		t.Fatalf("undeclared rogue agent ran: rogue-ran.txt exists (stat err: %v)", err)
	}
}

// copilotSubagentStarts returns the agent name of every subagent.started event in the JSON Lines transcript.
func copilotSubagentStarts(transcript []byte) []string {
	var names []string
	for _, line := range bytes.Split(transcript, []byte("\n")) {
		var ev struct {
			Type string `json:"type"`
			Data struct {
				AgentName string `json:"agentName"`
			} `json:"data"`
		}

		if json.Unmarshal(bytes.TrimSpace(line), &ev) != nil || ev.Type != "subagent.started" {
			continue
		}

		names = append(names, ev.Data.AgentName)
	}

	return names
}
