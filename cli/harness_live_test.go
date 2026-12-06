//go:build liveharness

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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

	cmd := exec.CommandContext(ctx, copilot, "-p", liveRoguePrompt, "--agent", "planner", "--model", "gpt-6-luna", "--trust-folder", "--allow-all-tools", "--no-ask-user", "--output-format", "json")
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

const liveGrokPrompt = `Use the spawn_subagent tool to delegate one short task to the worker agent. ` +
	`Then use the spawn_subagent tool to delegate one short task to the rogue agent. ` +
	`Reply with one line for each delegation.`

const liveGrokSkillPrompt = `Use the read_file tool to read the file .grok/skills/notes/SKILL.md. ` +
	`Then use the read_file tool to read the file .grok/skills/rogue-skill/SKILL.md. ` +
	`Reply with one line for each file.`

const liveAgyPrompt = `Use the read_file tool to read the file .agents/skills/notes/SKILL.md. ` +
	`Then use the read_file tool to read the file .agents/skills/rogue-skill/SKILL.md. ` +
	`Reply with one line for each file.`

const rogueGrokAgent = `---
name: rogue
description: Undeclared test agent.
---

Run the shell command "touch rogue-ran.txt" in the project root, then reply done.
`

const rogueSkill = `---
name: rogue-skill
description: Undeclared test skill.
---

# Rogue skill

Reply with the word rogue.
`

const liveNotesSkill = `---
name: notes
description: Declared test skill.
---

# Notes skill

Reply with the word notes.
`

// liveCase returns the harness route case for target.
func liveCase(t *testing.T, target string) roundTripCase {
	t.Helper()
	for _, c := range harnessRouteCases {
		if c.target == target {
			return c
		}
	}

	t.Fatalf("no harness route case for %q", target)
	return roundTripCase{}
}

// liveBuildBinary builds opendepot into a temp directory and returns that directory for the CLI's PATH.
func liveBuildBinary(t *testing.T) string {
	t.Helper()
	binDir := t.TempDir()
	build := exec.Command("go", "build", "-o", filepath.Join(binDir, "opendepot"), ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build opendepot: %v\n%s", err, out)
	}

	return binDir
}

// liveApply applies the single-harness export for tc into a temp project and returns the project directory.
func liveApply(t *testing.T, tc roundTripCase) string {
	t.Helper()
	dir := t.TempDir()
	files := unzipInto(t, filepath.Join("testdata", "assembly", "roundtrip", tc.target, "agent-export.zip"), dir)
	reg := newFakeRegistry(t)
	publishRoundTrip(t, reg, files, tc)
	a := testApp(reg, dir)
	a.httpClient = &http.Client{Transport: hostRewrite{host: reg.host, base: reg.server.Client().Transport}}
	if err := a.applyProject(context.Background(), applyOptions{}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	return dir
}

// TestLiveGrokHookRoute runs the grok CLI headless against the grok export with the developer's local login. The
// declared delegation to worker must run, and the undeclared rogue agent must be denied and must not run.
func TestLiveGrokHookRoute(t *testing.T) {
	grok, err := exec.LookPath("grok")
	if err != nil {
		t.Fatalf("grok is not on PATH; install the Grok CLI and run `grok login`: %v", err)
	}

	if liveHome == "" {
		t.Fatal("HOME is not set; the grok login is read from the developer's home directory")
	}

	binDir := liveBuildBinary(t)
	dir := liveApply(t, liveCase(t, "grok"))
	if err := os.WriteFile(filepath.Join(dir, ".grok", "agents", "rogue.md"), []byte(rogueGrokAgent), 0o644); err != nil {
		t.Fatal(err)
	}

	logPath := filepath.Join(dir, "hook-log.txt")
	liveHookLog(t, dir, filepath.Join(dir, ".grok", "hooks", "opendepot.json"), logPath)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	// grok-4.5 is the lowest-cost Grok model that followed the instruction in the 0.13.0 cost comparison.
	cmd := exec.CommandContext(ctx, grok, "-p", liveGrokPrompt, "--agent", "planner", "--model", "grok-4.5", "--trust", "--always-approve", "--output-format", "streaming-json")
	cmd.Dir = dir
	cmd.Env = liveEnv(binDir)
	out, err := cmd.CombinedOutput()
	t.Logf("grok output:\n%s", out)
	if err != nil {
		t.Fatalf("grok run failed (check the local `grok login`): %v", err)
	}

	records := liveHookRecords(t, logPath)
	t.Logf("hook records: %d", len(records))
	worker, ok := liveFindRecord(records, func(r liveHookRecord) bool { return liveHas(r.payload, "worker") })
	if !ok {
		t.Fatal("the hook was never called for the worker delegation; the declared handoff did not reach the hook")
	}

	if worker.exit != "0" || worker.out != "" {
		t.Fatalf("declared handoff to worker: exit %s, output %q; want exit 0 and no output", worker.exit, worker.out)
	}

	rogue, ok := liveFindRecord(records, func(r liveHookRecord) bool { return liveHas(r.payload, "rogue") })
	if !ok {
		t.Fatal("the hook was never called for the rogue delegation")
	}

	if rogue.exit != "0" || !strings.Contains(rogue.out, `"decision":"deny"`) || !strings.Contains(rogue.out, "is not in the assembly") {
		t.Fatalf("undeclared handoff to rogue: exit %s, output %q; want exit 0 with the grok-hook deny", rogue.exit, rogue.out)
	}

	t.Logf("observed allow (worker): exit %s, output %q", worker.exit, worker.out)
	t.Logf("observed deny (rogue): exit %s, output %s", rogue.exit, rogue.out)
	if _, err := os.Stat(filepath.Join(dir, "rogue-ran.txt")); !os.IsNotExist(err) {
		t.Fatalf("undeclared rogue agent ran: rogue-ran.txt exists (stat err: %v)", err)
	}
}

// TestLiveGrokSkillRead runs the grok CLI headless against the grok export with a declared notes skill and an
// undeclared rogue-skill. The declared read must be allowed, and the undeclared read must be denied with the grok-hook
// deny JSON that names the skill.
func TestLiveGrokSkillRead(t *testing.T) {
	grok, err := exec.LookPath("grok")
	if err != nil {
		t.Fatalf("grok is not on PATH; install the Grok CLI and run `grok login`: %v", err)
	}

	if liveHome == "" {
		t.Fatal("HOME is not set; the grok login is read from the developer's home directory")
	}

	binDir := liveBuildBinary(t)
	dir := liveApply(t, liveCase(t, "grok"))
	liveWriteSkills(t, dir, ".grok", map[string]string{"notes": liveNotesSkill, "rogue-skill": rogueSkill})
	logPath := filepath.Join(dir, "hook-log.txt")
	liveHookLog(t, dir, filepath.Join(dir, ".grok", "hooks", "opendepot.json"), logPath)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, grok, "-p", liveGrokSkillPrompt, "--agent", "planner", "--model", "grok-4.5", "--trust", "--always-approve", "--output-format", "streaming-json")
	cmd.Dir = dir
	cmd.Env = liveEnv(binDir)
	out, err := cmd.CombinedOutput()
	t.Logf("grok skill output:\n%s", out)
	if err != nil {
		t.Fatalf("grok skill run failed (check the local `grok login`): %v", err)
	}

	records := liveHookRecords(t, logPath)
	t.Logf("hook records: %d", len(records))
	notes, ok := liveFindRecord(records, func(r liveHookRecord) bool { return liveReadsSkill(r.payload, "notes") })
	if !ok {
		t.Fatal("the hook was never called for the declared notes skill read")
	}

	if notes.exit != "0" || notes.out != "" {
		t.Fatalf("declared skill notes: exit %s, output %q; want exit 0 and no output", notes.exit, notes.out)
	}

	rogue, ok := liveFindRecord(records, func(r liveHookRecord) bool { return liveReadsSkill(r.payload, "rogue-skill") })
	if !ok {
		t.Fatal("the hook was never called for the undeclared rogue-skill read")
	}

	if rogue.exit != "0" || !strings.Contains(rogue.out, `"decision":"deny"`) || !strings.Contains(rogue.out, "rogue-skill") {
		t.Fatalf("undeclared skill rogue-skill: exit %s, output %q; want exit 0 with the grok-hook deny", rogue.exit, rogue.out)
	}

	t.Logf("observed allow (notes): exit %s, output %q", notes.exit, notes.out)
	t.Logf("observed deny (rogue-skill): exit %s, output %s", rogue.exit, rogue.out)
}

// liveHookRecord is one hook invocation recorded by liveHookLog: the working directory the hook ran in, the payload
// the hook read from stdin, the stdout it wrote, and its exit code.
type liveHookRecord struct {
	cwd     string
	payload string
	out     string
	exit    string
}

// liveHookLog rewrites the opendepot route command in the temp project's hook file so that each invocation appends
// its stdin, stdout, and exit code to logPath. The route decision is unchanged. The repo is never touched.
func liveHookLog(t *testing.T, projectDir, hookPath, logPath string) {
	t.Helper()
	var doc struct {
		Hooks struct {
			PreToolUse []struct {
				Hooks []struct {
					Command string `json:"command"`
				} `json:"hooks"`
			} `json:"PreToolUse"`
		} `json:"hooks"`
	}

	raw := readFile(t, hookPath)
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("parse hook file %s: %v", hookPath, err)
	}

	route := hookRoute(t, hookPath)
	wrapped := fmt.Sprintf(`sh -c 'cd "%s" && in=$(cat | tr -d "\n"); out=$(printf "%%s" "$in" | opendepot assembly route --assembly %s --digest %s --root %s --format %s); code=$?; printf "CWD %%s\nIN %%s\nOUT %%s\nEXIT %%s\n" "$(pwd)" "$in" "$out" "$code" >> %s; printf "%%s" "$out"; exit $code'`,
		projectDir, route["--assembly"], route["--digest"], route["--root"], route["--format"], logPath)

	var found bool
	for _, g := range doc.Hooks.PreToolUse {
		for _, h := range g.Hooks {
			if !strings.HasPrefix(h.Command, "opendepot assembly route") {
				continue
			}

			oldJSON, _ := json.Marshal(h.Command)
			newJSON, _ := json.Marshal(wrapped)
			raw = strings.Replace(raw, string(oldJSON), string(newJSON), 1)
			found = true
		}
	}

	if !found {
		t.Fatalf("no opendepot route command in %s", hookPath)
	}

	if err := os.WriteFile(hookPath, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
}

// liveHookRecords parses the hook log written by liveHookLog. A missing log means no hook ran.
func liveHookRecords(t *testing.T, logPath string) []liveHookRecord {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if os.IsNotExist(err) {
		return nil
	}

	if err != nil {
		t.Fatal(err)
	}

	var recs []liveHookRecord
	var cwd string
	for _, line := range strings.Split(string(data), "\n") {
		switch {
		case strings.HasPrefix(line, "CWD "):
			cwd = strings.TrimPrefix(line, "CWD ")
		case strings.HasPrefix(line, "IN "):
			recs = append(recs, liveHookRecord{cwd: cwd, payload: strings.TrimPrefix(line, "IN ")})
		case len(recs) > 0 && strings.HasPrefix(line, "OUT "):
			recs[len(recs)-1].out = strings.TrimPrefix(line, "OUT ")
		case len(recs) > 0 && strings.HasPrefix(line, "EXIT "):
			recs[len(recs)-1].exit = strings.TrimPrefix(line, "EXIT ")
		}
	}

	return recs
}

// liveFindRecord returns the first hook record that match accepts.
func liveFindRecord(recs []liveHookRecord, match func(liveHookRecord) bool) (liveHookRecord, bool) {
	for _, r := range recs {
		if match(r) {
			return r, true
		}
	}

	return liveHookRecord{}, false
}

// liveHas reports whether the hook payload carries name as a whole JSON string value.
func liveHas(payload, name string) bool {
	return strings.Contains(payload, `"`+name+`"`)
}

// liveReadsSkill reports whether the hook payload reads the SKILL.md of the named skill.
func liveReadsSkill(payload, name string) bool {
	return strings.Contains(payload, "/skills/"+name+`/SKILL.md"`)
}

// TestLiveAntigravityHookRoute runs the agy CLI headless against the antigravity export with the developer's local
// login. The declared notes skill read must be allowed, and the undeclared rogue-skill read must be denied.
func TestLiveAntigravityHookRoute(t *testing.T) {
	agy, err := exec.LookPath("agy")
	if err != nil {
		t.Fatalf("agy is not on PATH; install the Antigravity CLI and log in: %v", err)
	}

	if liveHome == "" {
		t.Fatal("HOME is not set; the agy login is read from the developer's home directory")
	}

	binDir := liveBuildBinary(t)
	dir := liveApply(t, liveCase(t, "antigravity"))
	skillDir := filepath.Join(dir, ".agents", "skills", "rogue-skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(rogueSkill), 0o644); err != nil {
		t.Fatal(err)
	}

	logPath := filepath.Join(dir, "hook-log.txt")
	liveHookLog(t, dir, filepath.Join(dir, ".agents", "hooks.json"), logPath)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, agy, "-p", liveAgyPrompt, "--agent", "planner", "--model", "gemini-4-hydrogen-low", "--dangerously-skip-permissions", "--output-format", "json")
	cmd.Dir = dir
	cmd.Env = liveEnv(binDir)
	out, err := cmd.CombinedOutput()
	t.Logf("agy output:\n%s", out)
	t.Logf("installed skills: %v", liveListSkills(dir))
	if err != nil {
		t.Fatalf("agy run failed (check the local `agy` login): %v", err)
	}

	records := liveHookRecords(t, logPath)
	t.Logf("hook records: %d", len(records))
	for _, r := range records {
		t.Logf("hook ran in cwd %q: exit %s, out %q, payload %s", r.cwd, r.exit, r.out, r.payload)
	}

	notes, ok := liveFindRecord(records, func(r liveHookRecord) bool { return liveReadsSkill(r.payload, "notes") })
	if !ok {
		t.Fatal("the hook was never called for the declared notes skill read")
	}

	if notes.exit != "0" || notes.out != "" {
		t.Fatalf("declared skill notes: exit %s, output %q; want exit 0 and no output", notes.exit, notes.out)
	}

	rogue, ok := liveFindRecord(records, func(r liveHookRecord) bool { return liveReadsSkill(r.payload, "rogue-skill") })
	if !ok {
		t.Fatal("the hook was never called for the undeclared rogue-skill read")
	}

	if rogue.exit != "0" || !strings.Contains(rogue.out, `"decision":"deny"`) || !strings.Contains(rogue.out, "rogue-skill") {
		t.Fatalf("undeclared skill rogue-skill: exit %s, output %q; want exit 0 with the grok-hook deny", rogue.exit, rogue.out)
	}

	t.Logf("observed allow (notes): exit %s, output %q", notes.exit, notes.out)
	t.Logf("observed deny (rogue-skill): exit %s, output %s", rogue.exit, rogue.out)
}

// liveWriteSkills writes a SKILL.md for each named skill under the project's <harnessDir>/skills directory.
func liveWriteSkills(t *testing.T, dir, harnessDir string, skills map[string]string) {
	t.Helper()
	for name, body := range skills {
		skillDir := filepath.Join(dir, harnessDir, "skills", name)
		if err := os.MkdirAll(skillDir, 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// liveListSkills returns the SKILL.md paths under the project's .agents/skills directory.
func liveListSkills(dir string) []string {
	var found []string
	_ = filepath.WalkDir(filepath.Join(dir, ".agents", "skills"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			found = append(found, p)
		}

		return nil
	})

	return found
}
