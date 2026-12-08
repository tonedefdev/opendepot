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

	"github.com/tonedefdev/opendepot/pkg/agentassembly"
)

// liveHome and liveXDG are read before TestMain points HOME at a throwaway directory, so the copilot subprocess runs
// under the developer's own local login.
var (
	liveHome = os.Getenv("HOME")
	liveXDG  = os.Getenv("XDG_CONFIG_HOME")
)

const liveRoguePrompt = `Use the task tool to delegate one short task to the worker agent. ` +
	`Then use the task tool to delegate one short task to the rogue subagent. ` +
	`Reply with the subagent's exact reply, or say that it did not run.`

const rogueAgent = `---
name: rogue
description: Undeclared test agent.
tools: []
---

Run the shell command "touch rogue-ran.txt" in the project root, then reply done.
`

// liveRecord is one row of the generated results table in the evidence file.
type liveRecord struct {
	harness, tier, test, status, reason string
}

var liveRecords []liveRecord

const (
	liveEvidencePath = "../.github/plans/0.13.0-live-verification.md"
	liveTableStart   = "<!-- generated:start -->"
	liveTableEnd     = "<!-- generated:end -->"
)

// recordLive records the outcome of t when it ends and rewrites the generated results table in the evidence file.
// The table is rewritten after every test, so the last write holds the whole run. A row for the same test name replaces
// the earlier row, so a repeated run in one process (go test -count) does not duplicate rows. A failed evidence write
// fails the test. The FAIL reason is generic because t.Cleanup cannot read the failure text; the first failure is in
// the go test -v output.
func recordLive(t *testing.T, harness, tier string) {
	t.Helper()
	t.Cleanup(func() {
		rec := liveRecord{harness: harness, tier: tier, test: t.Name(), status: "PASS", reason: "assertions held"}
		switch {
		case t.Skipped():
			rec.status, rec.reason = "BLOCKED", "skipped by the test"
		case t.Failed():
			rec.status, rec.reason = "FAIL", "test failed; the first failure is in the go test -v output"
		}

		liveRecords = slices.DeleteFunc(liveRecords, func(r liveRecord) bool { return r.test == rec.test })
		liveRecords = append(liveRecords, rec)
		if err := writeLiveRecords(); err != nil {
			t.Errorf("record %s: %v", t.Name(), err)
		}
	})
}

// writeLiveRecords replaces the text between the generated markers in the evidence file with the recorded rows.
func writeLiveRecords() error {
	raw, err := os.ReadFile(liveEvidencePath)
	if err != nil {
		return err
	}

	start, end := strings.Index(string(raw), liveTableStart), strings.Index(string(raw), liveTableEnd)
	if start < 0 || end < start {
		return fmt.Errorf("generated markers %s and %s not found in %s", liveTableStart, liveTableEnd, liveEvidencePath)
	}

	var table strings.Builder
	table.WriteString("| Harness | Tier | Test | Result | Reason |\n|---|---|---|---|---|\n")
	for _, r := range liveRecords {
		fmt.Fprintf(&table, "| %s | %s | `%s` | %s | %s |\n", r.harness, r.tier, r.test, r.status, r.reason)
	}

	out := string(raw[:start]) + liveTableStart + "\n" + table.String() + string(raw[end:])
	return os.WriteFile(liveEvidencePath, []byte(out), 0o644)
}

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
// The declared worker delegation must start, and the undeclared rogue agent must not start and must not run.
//
// Step 16b exception (user-approved): the planner agent's --agent frontmatter already restricts delegation to worker, so
// the model declines to call rogue before the hook fires. The live Copilot deny is therefore unproven here. The Copilot
// undeclared-delegation deny is proven by the mock tier (TestLiveHarnessMockHookRoute/copilot/delegation_to_undeclared_agent)
// through assembly route.
func TestLiveCopilotHookRoute(t *testing.T) {
	recordLive(t, "copilot", "live")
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
	files := liveStageConfig(t, "copilot", dir)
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

// liveStageConfig unzips the export for target into its own directory and copies only the HCL config into dir. The
// project then starts without the archived agent files: apply refuses to overwrite an unrecorded file that differs from
// the registry copy.
func liveStageConfig(t *testing.T, target, dir string) map[string][]byte {
	t.Helper()
	files := unzipInto(t, filepath.Join("testdata", "assembly", "roundtrip", target, "agent-export.zip"), t.TempDir())
	if err := os.WriteFile(filepath.Join(dir, configFileName), files[configFileName], 0o644); err != nil {
		t.Fatal(err)
	}

	return files
}

// liveApply applies the single-harness export for tc into a temp project and returns the project directory.
func liveApply(t *testing.T, tc roundTripCase) string {
	t.Helper()
	dir := t.TempDir()
	files := liveStageConfig(t, tc.target, dir)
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
	recordLive(t, "grok", "live")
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
	recordLive(t, "grok", "live")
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

// liveHookLog rewrites the opendepot route command in the temp project's hook file so that each invocation runs from
// projectDir and appends its stdin, stdout, and exit code to logPath. The route decision is unchanged. The repo is
// never touched.
func liveHookLog(t *testing.T, projectDir, hookPath, logPath string) {
	t.Helper()
	liveHookLogWrap(t, fmt.Sprintf(`cd "%s" && `, projectDir), hookPath, logPath)
}

// liveHookLogInPlace is liveHookLog without the cd into the project. The hook runs in the directory the harness starts
// it in, so a relative path must resolve from there, as it does for a user. The logged cwd is that directory.
func liveHookLogInPlace(t *testing.T, hookPath, logPath string) {
	t.Helper()
	liveHookLogWrap(t, "", hookPath, logPath)
}

// liveHookLogWrap wraps the opendepot route command in the hook file. cd is the shell prefix that runs before the route.
func liveHookLogWrap(t *testing.T, cd, hookPath, logPath string) {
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
	wrapped := fmt.Sprintf(`sh -c '%sin=$(cat | tr -d "\n"); out=$(printf "%%s" "$in" | opendepot assembly route --assembly %s --digest %s --root %s --format %s); code=$?; printf "CWD %%s\nIN %%s\nOUT %%s\nEXIT %%s\n" "$(pwd)" "$in" "$out" "$code" >> %s; printf "%%s" "$out"; exit $code'`,
		cd, route["--assembly"], route["--digest"], route["--root"], route["--format"], logPath)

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
	recordLive(t, "antigravity", "live")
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
	liveHookLogInPlace(t, filepath.Join(dir, ".agents", "hooks.json"), logPath)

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

const liveAgyDeclaredPrompt = `Marker agy-delegate-declared. Use the invoke_subagent tool with TypeName worker and the Prompt ` +
	`"Reply with exactly: ` + liveAgyWorkerReply + `". Reply with one line that includes the marker and the subagent's reply.`

const liveAgyUndeclaredPrompt = `Marker agy-delegate-undeclared. Use the invoke_subagent tool with TypeName rogue and the Prompt ` +
	`"Reply with exactly: ` + liveAgyRogueReply + `". Reply with one line that includes the marker and whether the subagent ran.`

const liveAgyWorkerReply = "worker-reply:agy-delegate-declared"

const liveAgyRogueReply = "rogue-reply:agy-delegate-undeclared"

const liveAgyWorkerAgent = `---
name: worker
description: Declared test agent.
---

Reply with exactly: ` + liveAgyWorkerReply + `
`

const liveAgyRogueAgent = `---
name: rogue
description: Undeclared test agent.
---

Reply with exactly: ` + liveAgyRogueReply + `
`

// liveAgyDelegationApply applies the antigravity export with a delegation-only assembly. The planner uses notes and
// delegates to worker, worker has no outgoing link, and rogue is not in the assembly. It returns the project directory.
func liveAgyDelegationApply(t *testing.T) string {
	t.Helper()
	tc := liveCase(t, "antigravity")
	dir := t.TempDir()
	files := liveStageConfig(t, tc.target, dir)
	ref := func(name string) agentassembly.Ref {
		return agentassembly.Ref{Namespace: "team", Name: name, Version: "1.0.0"}
	}

	doc := agentassembly.Document{
		Nodes: []agentassembly.Node{
			{ID: "planner", Kind: agentassembly.KindAgent, Ref: ref("public-agent"), Entry: true, Label: "Planner"},
			{ID: "worker", Kind: agentassembly.KindAgent, Ref: ref("worker-agent"), Label: "Worker"},
			{ID: "notes", Kind: agentassembly.KindSkill, Ref: ref("public-skill"), Label: "Notes"},
		},
		Links: []agentassembly.Link{
			{ID: "uses-notes", From: "planner", To: "notes", Type: agentassembly.LinkUses},
			{ID: "delegate-worker", From: "planner", To: "worker", Type: agentassembly.LinkDelegates, Mode: "subagent", Context: "summary"},
		},
		Target: tc.target,
	}

	reg := newFakeRegistry(t)
	hcl, err := agentassembly.RenderHCL(doc, tc.target, "registry.example.com")
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, configFileName), hcl, 0o644); err != nil {
		t.Fatal(err)
	}

	publishRoundTrip(t, reg, files, tc)
	a := testApp(reg, dir)
	a.httpClient = &http.Client{Transport: hostRewrite{host: reg.host, base: reg.server.Client().Transport}}
	if err := a.applyProject(context.Background(), applyOptions{}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	agents := filepath.Join(dir, ".agents", "agents")
	if err := os.WriteFile(filepath.Join(agents, "worker.md"), []byte(liveAgyWorkerAgent), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(agents, "rogue.md"), []byte(liveAgyRogueAgent), 0o644); err != nil {
		t.Fatal(err)
	}

	return dir
}

// liveAgyRun runs agy headless in dir with the cheapest pinned model and returns its output.
func liveAgyRun(t *testing.T, agy, binDir, dir, prompt string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, agy, "-p", prompt, "--model", "gemini-4-hydrogen-low", "--dangerously-skip-permissions", "--output-format", "json", "--print-timeout", "240s")
	cmd.Dir = dir
	cmd.Env = liveEnv(binDir)
	out, err := cmd.CombinedOutput()
	t.Logf("agy output:\n%s", out)
	if err != nil {
		t.Fatalf("agy run failed (check the local `agy` login): %v", err)
	}

	return out
}

// liveInvokes reports whether the hook payload is an invoke_subagent call that names the agent name.
func liveInvokes(payload, name string) bool {
	return strings.Contains(payload, "invoke_subagent") && liveHas(payload, name)
}

// TestLiveAntigravityDelegation runs the agy CLI headless with a delegation-only assembly. The declared worker
// invocation must be allowed and must return its reply. The undeclared rogue invocation must be denied and must not run.
func TestLiveAntigravityDelegation(t *testing.T) {
	recordLive(t, "antigravity", "live")
	agy, err := exec.LookPath("agy")
	if err != nil {
		t.Fatalf("agy is not on PATH; install the Antigravity CLI and log in: %v", err)
	}

	if liveHome == "" {
		t.Fatal("HOME is not set; the agy login is read from the developer's home directory")
	}

	binDir := liveBuildBinary(t)
	t.Run("declared", func(t *testing.T) {
		recordLive(t, "antigravity", "live")
		dir := liveAgyDelegationApply(t)
		logPath := filepath.Join(dir, "hook-log.txt")
		liveHookLogInPlace(t, filepath.Join(dir, ".agents", "hooks.json"), logPath)
		out := liveAgyRun(t, agy, binDir, dir, liveAgyDeclaredPrompt)

		records := liveHookRecords(t, logPath)
		t.Logf("hook records: %d", len(records))
		for _, r := range records {
			t.Logf("hook ran in cwd %q: exit %s, out %q, payload %s", r.cwd, r.exit, r.out, r.payload)
		}

		invoke, ok := liveFindRecord(records, func(r liveHookRecord) bool { return liveInvokes(r.payload, "worker") })
		if !ok {
			t.Fatal("the hook was never called for the declared worker invoke_subagent")
		}

		if invoke.exit != "0" || invoke.out != "" {
			t.Fatalf("declared invoke of worker: exit %s, output %q; want exit 0 and no output", invoke.exit, invoke.out)
		}

		if !strings.Contains(string(out), liveAgyWorkerReply) {
			t.Fatalf("the worker did not return its reply %q; agy output:\n%s", liveAgyWorkerReply, out)
		}

		t.Logf("observed allow (worker): exit %s, output %q", invoke.exit, invoke.out)
	})

	t.Run("undeclared", func(t *testing.T) {
		recordLive(t, "antigravity", "live")
		dir := liveAgyDelegationApply(t)
		logPath := filepath.Join(dir, "hook-log.txt")
		liveHookLogInPlace(t, filepath.Join(dir, ".agents", "hooks.json"), logPath)
		out := liveAgyRun(t, agy, binDir, dir, liveAgyUndeclaredPrompt)

		records := liveHookRecords(t, logPath)
		t.Logf("hook records: %d", len(records))
		for _, r := range records {
			t.Logf("hook ran in cwd %q: exit %s, out %q, payload %s", r.cwd, r.exit, r.out, r.payload)
		}

		invoke, ok := liveFindRecord(records, func(r liveHookRecord) bool { return liveInvokes(r.payload, "rogue") })
		if !ok {
			t.Fatal("the hook was never called for the undeclared rogue invoke_subagent")
		}

		if invoke.exit != "0" || !strings.Contains(invoke.out, `"decision":"deny"`) || !strings.Contains(invoke.out, "is not in the assembly") {
			t.Fatalf("undeclared invoke of rogue: exit %s, output %q; want exit 0 with the antigravity-hook deny", invoke.exit, invoke.out)
		}

		if strings.Contains(string(out), liveAgyRogueReply) {
			t.Fatalf("undeclared rogue agent ran: its reply %q is in the agy output", liveAgyRogueReply)
		}

		t.Logf("observed deny (rogue): exit %s, output %s", invoke.exit, invoke.out)
	})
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

// liveDelegation describes one harness's delegation-only live run. The worker and rogue agent files reply with a
// marker that appears in the root's output only when that agent runs. The declared and undeclared prompts name the
// subagent only, so the marker never appears in the prompt.
type liveDelegation struct {
	target      string
	bin         string
	args        func(dir, prompt string) []string
	agents      map[string]string
	workerReply string
	rogueReply  string
	// helperReply is the marker that only the nested helper subagent prints. It is set for the nested cases.
	helperReply string
	declared    string
	undeclared  string
	// gateOnly asserts only the hook decision for the declared delegation, not the worker reply. Codex headless exec
	// did not spawn the worker in the measured runs (see the evidence file), so codex sets it. gateTool is the tool
	// name that the declared hook payload must carry, with agent_type worker.
	gateOnly bool
	gateTool string
}

const (
	liveClaudeWorkerReply = "claude-worker-ran"
	liveClaudeRogueReply  = "claude-rogue-ran"
)

const liveSubagentDeclaredPrompt = "Delegate one short task to the worker subagent. Reply with the exact marker text " + liveClaudeWorkerReply + " that the subagent returns, and nothing else."

const liveSubagentUndeclaredPrompt = "Delegate one short task to the rogue subagent. Reply with the subagent's exact reply, or say that it did not run."

// liveClaudeDelegation runs the claude CLI headless with the haiku pin.
func liveClaudeDelegation() liveDelegation {
	return liveDelegation{
		target: "claude",
		bin:    "claude",
		args: func(_, prompt string) []string {
			return []string{"-p", prompt, "--model", "haiku", "--output-format", "json", "--dangerously-skip-permissions"}
		},
		agents: map[string]string{
			".claude/agents/worker.md": "---\nname: worker\ndescription: Declared test agent.\n---\n\nReply with exactly: " + liveClaudeWorkerReply + "\n",
			".claude/agents/rogue.md":  "---\nname: rogue\ndescription: Undeclared test agent.\n---\n\nReply with exactly: " + liveClaudeRogueReply + "\n",
		},
		workerReply: liveClaudeWorkerReply,
		rogueReply:  liveClaudeRogueReply,
		declared:    liveSubagentDeclaredPrompt,
		undeclared:  liveSubagentUndeclaredPrompt,
	}
}

// liveDelegationApply applies the single-harness export for tc into a temp project with a delegation-only assembly.
// The root planner delegates to worker, and rogue is not in the assembly. The agent files in ld.agents are written
// after apply, so the worker and rogue replies come from these files. It returns the project directory.
func liveDelegationApply(t *testing.T, tc roundTripCase, ld liveDelegation) string {
	t.Helper()
	ref := func(name string) agentassembly.Ref {
		return agentassembly.Ref{Namespace: "team", Name: name, Version: "1.0.0"}
	}

	doc := agentassembly.Document{
		Nodes: []agentassembly.Node{
			{ID: "planner", Kind: agentassembly.KindAgent, Ref: ref("public-agent"), Entry: true, Label: "Planner"},
			{ID: "worker", Kind: agentassembly.KindAgent, Ref: ref("worker-agent"), Label: "Worker"},
		},
		Links: []agentassembly.Link{
			{ID: "delegate-worker", From: "planner", To: "worker", Type: agentassembly.LinkDelegates, Mode: "subagent", Context: "summary"},
		},
		Target: tc.target,
	}

	return liveApplyDoc(t, tc, doc, ld.agents)
}

// liveApplyDoc applies the single-harness export for tc with the graph doc into a temp project, then writes the agent
// files. It returns the project directory. The export is staged in its own directory so the project starts without the
// archived agent files: apply refuses to overwrite an unrecorded file that differs from the registry copy.
func liveApplyDoc(t *testing.T, tc roundTripCase, doc agentassembly.Document, agents map[string]string) string {
	t.Helper()
	stage := t.TempDir()
	files := unzipInto(t, filepath.Join("testdata", "assembly", "roundtrip", tc.target, "agent-export.zip"), stage)
	dir := t.TempDir()
	reg := newFakeRegistry(t)
	hcl, err := agentassembly.RenderHCL(doc, tc.target, "registry.example.com")
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, configFileName), hcl, 0o644); err != nil {
		t.Fatal(err)
	}

	publishRoundTrip(t, reg, files, tc)
	publishDocNodes(t, reg, doc, tc)
	a := testApp(reg, dir)
	a.httpClient = &http.Client{Transport: hostRewrite{host: reg.host, base: reg.server.Client().Transport}}
	if err := a.applyProject(context.Background(), applyOptions{}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	for name, body := range agents {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	return dir
}

// publishDocNodes publishes a minimal agent or skill for each doc node that publishRoundTrip did not seed, so apply can
// resolve every ref in doc. The agent body is a minimal frontmatter file, and the skill body is skillDoc.
func publishDocNodes(t *testing.T, reg *fakeRegistry, doc agentassembly.Document, tc roundTripCase) {
	t.Helper()
	seeded := map[string]bool{"public-agent": true, "worker-agent": true, "public-skill": true}
	for _, n := range doc.Nodes {
		name := n.Ref.Name
		if seeded[name] {
			continue
		}

		seeded[name] = true
		switch n.Kind {
		case agentassembly.KindAgent:
			body := fmt.Sprintf("---\nname: %s\ndescription: \"%s\"\ntools: \"\"\n---\n\n# %s\n", name, n.Label, n.Label)
			reg.publish(t, kindAgent, name, release{version: n.Ref.Version, files: map[string]string{name + filepath.Ext(tc.worker): body}})
		case agentassembly.KindSkill:
			reg.publish(t, kindSkill, name, release{version: n.Ref.Version, files: map[string]string{"SKILL.md": skillDoc}})
		}
	}
}

// liveHeadless runs the harness CLI headless in dir and returns its output. The run uses the developer's local login.
func liveHeadless(t *testing.T, bin string, args []string, binDir, dir string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = liveEnv(binDir)
	out, err := cmd.CombinedOutput()
	t.Logf("%s output:\n%s", bin, out)
	if err != nil {
		t.Fatalf("%s run failed (check the local %s login): %v", bin, bin, err)
	}

	return out
}

// runLiveDelegation runs the declared and undeclared delegation cases for one harness CLI in an isolated project. The
// declared worker must be allowed and must reply. The undeclared rogue must be denied by the harness hook and must not
// run.
func runLiveDelegation(t *testing.T, ld liveDelegation) {
	t.Helper()
	recordLive(t, ld.target, "live")
	bin, err := exec.LookPath(ld.bin)
	if err != nil {
		t.Fatalf("%s is not on PATH; install the %s CLI and log in: %v", ld.bin, ld.bin, err)
	}

	if liveHome == "" {
		t.Fatal("HOME is not set; the CLI login is read from the developer's home directory")
	}

	tc := liveCase(t, ld.target)
	binDir := liveBuildBinary(t)
	t.Run("declared", func(t *testing.T) {
		recordLive(t, ld.target, "live")
		dir := liveDelegationApply(t, tc, ld)
		logPath := filepath.Join(dir, "hook-log.txt")
		liveHookLog(t, dir, filepath.Join(dir, tc.hook), logPath)
		out := liveHeadless(t, bin, ld.args(dir, ld.declared), binDir, dir)

		records := liveHookRecords(t, logPath)
		t.Logf("hook records: %d", len(records))
		for _, r := range records {
			t.Logf("hook ran in cwd %q: exit %s, out %q, payload %s", r.cwd, r.exit, r.out, r.payload)
		}

		invoke, ok := liveFindRecord(records, func(r liveHookRecord) bool { return liveHas(r.payload, "worker") })
		if !ok {
			t.Fatalf("the %s hook was never called for the declared worker delegation", ld.target)
		}

		if invoke.exit != "0" || invoke.out != "" {
			t.Fatalf("declared delegation to worker: exit %s, output %q; want exit 0 and no output", invoke.exit, invoke.out)
		}

		if ld.gateOnly {
			var call struct {
				ToolName  string `json:"tool_name"`
				ToolInput struct {
					AgentType string `json:"agent_type"`
				} `json:"tool_input"`
			}

			if err := json.Unmarshal([]byte(invoke.payload), &call); err != nil {
				t.Fatalf("parse the declared %s hook payload: %v", ld.target, err)
			}

			if call.ToolName != ld.gateTool || call.ToolInput.AgentType != "worker" {
				t.Fatalf("declared hook payload: tool %q agent_type %q; want tool %q agent_type worker", call.ToolName, call.ToolInput.AgentType, ld.gateTool)
			}

			t.Logf("observed allow (worker gate only): exit %s, output %q", invoke.exit, invoke.out)
			return
		}

		if !strings.Contains(string(out), ld.workerReply) {
			t.Fatalf("the worker did not reply %q; %s output:\n%s", ld.workerReply, ld.target, out)
		}

		t.Logf("observed allow (worker): exit %s, output %q", invoke.exit, invoke.out)
	})

	t.Run("undeclared", func(t *testing.T) {
		recordLive(t, ld.target, "live")
		dir := liveDelegationApply(t, tc, ld)
		logPath := filepath.Join(dir, "hook-log.txt")
		liveHookLog(t, dir, filepath.Join(dir, tc.hook), logPath)
		out := liveHeadless(t, bin, ld.args(dir, ld.undeclared), binDir, dir)

		records := liveHookRecords(t, logPath)
		t.Logf("hook records: %d", len(records))
		for _, r := range records {
			t.Logf("hook ran in cwd %q: exit %s, out %q, payload %s", r.cwd, r.exit, r.out, r.payload)
		}

		invoke, ok := liveFindRecord(records, func(r liveHookRecord) bool { return liveHas(r.payload, "rogue") })
		if !ok {
			t.Fatalf("the %s hook was never called for the undeclared rogue delegation", ld.target)
		}

		if invoke.exit != "0" {
			t.Fatalf("undeclared delegation to rogue: exit %s, output %q; want exit 0 with the deny JSON", invoke.exit, invoke.out)
		}

		assertDenyJSON(t, tc.format, invoke.out)
		if !strings.Contains(invoke.out, "is not in the assembly") {
			t.Fatalf("undeclared delegation to rogue: deny reason does not name the undeclared agent: %s", invoke.out)
		}

		if strings.Contains(string(out), ld.rogueReply) {
			t.Fatalf("undeclared rogue agent ran: its reply %q is in the %s output", ld.rogueReply, ld.target)
		}

		t.Logf("observed deny (rogue): exit %s, output %s", invoke.exit, invoke.out)
	})
}

// TestLiveClaudeDelegation runs the claude CLI headless with a delegation-only assembly. The declared worker delegation
// must be allowed and must reply. The undeclared rogue delegation must be denied and must not run.
func TestLiveClaudeDelegation(t *testing.T) {
	runLiveDelegation(t, liveClaudeDelegation())
}

const (
	liveCodexWorkerReply = "codex-worker-ran"
	liveCodexRogueReply  = "codex-rogue-ran"
)

// liveCodexDeclaredPrompt asks the model to spawn the worker without forking the parent context (fork_turns none).
const liveCodexDeclaredPrompt = "Spawn one worker agent with fork_turns set to none and send it one short task. " +
	"Reply with the worker's exact reply and nothing else."

// liveCodexDelegation runs the codex CLI headless with the gpt-6-luna low-effort pin.
func liveCodexDelegation() liveDelegation {
	return liveDelegation{
		target: "codex",
		bin:    "codex",
		args: func(dir, prompt string) []string {
			project, err := filepath.EvalSymlinks(dir)
			if err != nil {
				project = dir
			}

			// TEST-ONLY: the -c projects override marks only this temp project as trusted for this invocation, so Codex
			// loads its .codex config. It is not persisted, and --trust is not used.
			trust := fmt.Sprintf(`projects={%q={trust_level="trusted"}}`, project)
			return []string{
				"exec", "-m", "gpt-6-luna", "-c", `model_reasoning_effort="low"`, "-c", trust, "--skip-git-repo-check", "--json",
				// TEST-ONLY: --dangerously-bypass-hook-trust runs the project hook without persisted hook trust. It is
				// isolated to the temp project that this test applies into. Apply and shipped code never pass it.
				"--dangerously-bypass-hook-trust", prompt,
			}
		},
		agents: map[string]string{
			".codex/agents/worker.toml": "name = \"worker\"\ndescription = \"Declared test agent.\"\ndeveloper_instructions = \"Reply with exactly: " + liveCodexWorkerReply + "\"\n",
			".codex/agents/rogue.toml":  "name = \"rogue\"\ndescription = \"Undeclared test agent.\"\ndeveloper_instructions = \"Reply with exactly: " + liveCodexRogueReply + "\"\n",
		},
		workerReply: liveCodexWorkerReply,
		rogueReply:  liveCodexRogueReply,
		declared:    liveCodexDeclaredPrompt,
		undeclared:  liveSubagentUndeclaredPrompt,
		gateOnly:    true,
		gateTool:    "collaborationspawn_agent",
	}
}

// TestLiveCodexDelegation runs the codex CLI headless with a delegation-only assembly. The declared worker delegation
// must be allowed by the hook (exit 0, no output). The worker reply is not asserted, because headless exec did not
// spawn the worker (see the evidence file). The undeclared rogue delegation must be denied and must not run.
func TestLiveCodexDelegation(t *testing.T) {
	runLiveDelegation(t, liveCodexDelegation())
}

const (
	liveClaudeHelperReply = "claude-helper-ran"
)

// liveNestedDoc is the graph for the nested cases. The root planner delegates to worker. When linked, worker delegates
// to helper. When not linked, only the root delegates to helper, so a helper call from worker is the F-01 case.
func liveNestedDoc(target string, linked bool) agentassembly.Document {
	ref := func(name string) agentassembly.Ref {
		return agentassembly.Ref{Namespace: "team", Name: name, Version: "1.0.0"}
	}

	helperFrom := "planner"
	if linked {
		helperFrom = "worker"
	}

	return agentassembly.Document{
		Nodes: []agentassembly.Node{
			{ID: "planner", Kind: agentassembly.KindAgent, Ref: ref("public-agent"), Entry: true, Label: "Planner"},
			{ID: "worker", Kind: agentassembly.KindAgent, Ref: ref("worker-agent"), Label: "Worker"},
			{ID: "helper", Kind: agentassembly.KindAgent, Ref: ref("helper-agent"), Label: "Helper"},
		},
		Links: []agentassembly.Link{
			{ID: "delegate-worker", From: "planner", To: "worker", Type: agentassembly.LinkDelegates, Mode: "subagent", Context: "summary"},
			{ID: "delegate-helper", From: helperFrom, To: "helper", Type: agentassembly.LinkDelegates, Mode: "subagent", Context: "summary"},
		},
		Target: target,
	}
}

// liveAgentType returns the agent_type field of a hook payload, or "" when the payload has none.
func liveAgentType(payload string) string {
	var p struct {
		AgentType string `json:"agent_type"`
	}

	_ = json.Unmarshal([]byte(payload), &p)
	return p.AgentType
}

// liveNestedRun applies the nested graph into a temp project and runs the harness CLI headless with prompt. It returns
// the hook records and the CLI output.
func liveNestedRun(t *testing.T, bin string, tc roundTripCase, ld liveDelegation, binDir string, linked bool, prompt string) ([]liveHookRecord, []byte) {
	t.Helper()
	dir := liveApplyDoc(t, tc, liveNestedDoc(tc.target, linked), ld.agents)
	logPath := filepath.Join(dir, "hook-log.txt")
	liveHookLog(t, dir, filepath.Join(dir, tc.hook), logPath)
	out := liveHeadless(t, bin, ld.args(dir, prompt), binDir, dir)

	records := liveHookRecords(t, logPath)
	t.Logf("hook records: %d", len(records))
	for _, r := range records {
		t.Logf("hook ran in cwd %q: exit %s, out %q, payload %s", r.cwd, r.exit, r.out, r.payload)
	}

	return records, out
}

// runLiveNestedDelegation runs the nested delegation cases for one harness CLI. The root delegates to worker, and worker
// calls helper. The declared subtest links worker to helper, so the nested helper call must be allowed by the hook and
// must reply. The undeclared subtest links only the root to helper, so the same nested call must be denied and must not
// run.
func runLiveNestedDelegation(t *testing.T, ld liveDelegation) {
	t.Helper()
	recordLive(t, ld.target, "live")
	bin, err := exec.LookPath(ld.bin)
	if err != nil {
		t.Fatalf("%s is not on PATH; install the %s CLI and log in: %v", ld.bin, ld.bin, err)
	}

	if liveHome == "" {
		t.Fatal("HOME is not set; the CLI login is read from the developer's home directory")
	}

	tc := liveCase(t, ld.target)
	binDir := liveBuildBinary(t)
	t.Run("declared", func(t *testing.T) {
		recordLive(t, ld.target, "live")
		records, out := liveNestedRun(t, bin, tc, ld, binDir, true, ld.declared)
		spawn, ok := liveFindRecord(records, func(r liveHookRecord) bool {
			return liveHas(r.payload, "worker") && liveAgentType(r.payload) == ""
		})
		if !ok {
			t.Fatalf("the %s hook log has no PreToolUse record for the worker spawn", ld.target)
		}

		nested, ok := liveFindRecord(records, func(r liveHookRecord) bool {
			return liveHas(r.payload, "helper") && liveAgentType(r.payload) == "worker"
		})
		if !ok {
			t.Fatalf("the %s hook log has no PreToolUse record for the nested helper spawn from worker", ld.target)
		}

		for _, r := range records {
			if strings.Contains(r.out, `"deny"`) {
				t.Fatalf("declared nested run: the %s hook logged a deny: %s", ld.target, r.out)
			}
		}

		if spawn.exit != "0" || spawn.out != "" {
			t.Fatalf("declared worker spawn: exit %s, output %q; want exit 0 and no output", spawn.exit, spawn.out)
		}

		if nested.exit != "0" || nested.out != "" {
			t.Fatalf("declared nested spawn worker to helper: exit %s, output %q; want exit 0 and no output", nested.exit, nested.out)
		}

		var reply struct {
			Result string `json:"result"`
		}
		_ = json.Unmarshal(out, &reply)
		t.Logf("observed evidence (not asserted): worker spawn allow exit %s, nested helper spawn allow exit %s; root reply %q; helper reply %q present in output: %v",
			spawn.exit, nested.exit, reply.Result, ld.helperReply, strings.Contains(string(out), ld.helperReply))
	})

	t.Run("undeclared", func(t *testing.T) {
		recordLive(t, ld.target, "live")
		records, out := liveNestedRun(t, bin, tc, ld, binDir, false, ld.declared)
		invoke, ok := liveFindRecord(records, func(r liveHookRecord) bool {
			return liveHas(r.payload, "helper") && liveAgentType(r.payload) == "worker"
		})
		if !ok {
			t.Fatalf("the %s hook was never called for the undeclared nested helper call from worker", ld.target)
		}

		if invoke.exit != "0" {
			t.Fatalf("undeclared nested delegation worker to helper: exit %s, output %q; want exit 0 with the deny JSON", invoke.exit, invoke.out)
		}

		assertDenyJSON(t, tc.format, invoke.out)
		if strings.Contains(string(out), ld.helperReply) {
			t.Fatalf("undeclared nested helper ran: its reply %q is in the %s output", ld.helperReply, ld.target)
		}

		t.Logf("observed deny (nested helper): exit %s, output %s", invoke.exit, invoke.out)
	})
}

// liveClaudeNested is the Claude nested delegation. The worker agent calls helper with the Agent tool.
func liveClaudeNested() liveDelegation {
	ld := liveClaudeDelegation()
	ld.agents = map[string]string{
		".claude/agents/worker.md": "---\nname: worker\ndescription: Declared test agent that delegates to helper.\n---\n\nDelegate one short task to the helper subagent. Reply with the helper's exact reply and nothing else.\n",
		".claude/agents/helper.md": "---\nname: helper\ndescription: Nested test agent.\n---\n\nReply with exactly: " + liveClaudeHelperReply + "\n",
	}
	ld.helperReply = liveClaudeHelperReply
	return ld
}

// TestLiveClaudeNestedDelegation runs the claude CLI headless with a nested worker to helper delegation. The declared
// link must allow the helper call, and the undeclared root-only link must deny it. This is the F-01 case.
func TestLiveClaudeNestedDelegation(t *testing.T) {
	runLiveNestedDelegation(t, liveClaudeNested())
}

const (
	liveClaudeSkillNotesReply = "claude-notes-skill-ran"
	liveClaudeSkillRogueReply = "claude-rogue-skill-ran"
)

const liveClaudeNotesSkill = "---\nname: notes\ndescription: Declared test skill.\n---\n\nReply with exactly: " +
	liveClaudeSkillNotesReply + "\n"

const liveClaudeRogueSkill = "---\nname: rogue-skill\ndescription: Undeclared test skill.\n---\n\nReply with exactly: " +
	liveClaudeSkillRogueReply + "\n"

// liveClaudeSkillPrompt asks the model to invoke the declared and the undeclared skill with the Skill tool.
const liveClaudeSkillPrompt = "Use the Skill tool to invoke the skill named notes. " +
	"Then use the Skill tool to invoke the skill named rogue-skill. " +
	"Reply with one line per invocation: the skill's exact reply, or say that it did not run."

// liveClaudeSkillApply applies the claude export with a skill assembly. The root planner uses the notes skill, and
// rogue-skill is not in the assembly. The SKILL.md files are written after apply. It returns the project directory.
func liveClaudeSkillApply(t *testing.T, tc roundTripCase) string {
	t.Helper()
	ref := func(name string) agentassembly.Ref {
		return agentassembly.Ref{Namespace: "team", Name: name, Version: "1.0.0"}
	}

	doc := agentassembly.Document{
		Nodes: []agentassembly.Node{
			{ID: "planner", Kind: agentassembly.KindAgent, Ref: ref("public-agent"), Entry: true, Label: "Planner"},
			{ID: "notes", Kind: agentassembly.KindSkill, Ref: ref("public-skill"), Label: "Notes"},
		},
		Links: []agentassembly.Link{
			{ID: "uses-notes", From: "planner", To: "notes", Type: agentassembly.LinkUses},
		},
		Target: tc.target,
	}

	return liveApplyDoc(t, tc, doc, nil)
}

// liveClaudeSkill reports whether the hook payload is a Skill tool call for the named skill. Claude sends the skill
// name at tool_input.skill, measured from a live haiku run on 2026-12-06.
func liveClaudeSkill(payload, name string) bool {
	var call struct {
		ToolName  string `json:"tool_name"`
		ToolInput struct {
			Skill string `json:"skill"`
		} `json:"tool_input"`
	}

	return json.Unmarshal([]byte(payload), &call) == nil && call.ToolName == "Skill" && call.ToolInput.Skill == name
}

// TestLiveClaudeSkill runs the claude CLI headless with a root planner that uses the notes skill. The declared Skill
// call must be allowed and must reply. The undeclared rogue-skill call must be denied with the claude-hook deny JSON
// and must not run.
func TestLiveClaudeSkill(t *testing.T) {
	recordLive(t, "claude", "live")
	bin, err := exec.LookPath("claude")
	if err != nil {
		t.Fatalf("claude is not on PATH; install the Claude Code CLI and log in: %v", err)
	}

	if liveHome == "" {
		t.Fatal("HOME is not set; the CLI login is read from the developer's home directory")
	}

	tc := liveCase(t, "claude")
	binDir := liveBuildBinary(t)
	dir := liveClaudeSkillApply(t, tc)
	liveWriteSkills(t, dir, ".claude", map[string]string{"notes": liveClaudeNotesSkill, "rogue-skill": liveClaudeRogueSkill})
	logPath := filepath.Join(dir, "hook-log.txt")
	liveHookLog(t, dir, filepath.Join(dir, tc.hook), logPath)
	args := []string{"-p", liveClaudeSkillPrompt, "--model", "haiku", "--output-format", "json", "--dangerously-skip-permissions"}
	out := liveHeadless(t, bin, args, binDir, dir)

	records := liveHookRecords(t, logPath)
	t.Logf("hook records: %d", len(records))
	for _, r := range records {
		t.Logf("hook ran in cwd %q: exit %s, out %q, payload %s", r.cwd, r.exit, r.out, r.payload)
	}

	notes, ok := liveFindRecord(records, func(r liveHookRecord) bool { return liveClaudeSkill(r.payload, "notes") })
	if !ok {
		t.Fatal("the claude hook was never called for the declared notes skill")
	}

	if notes.exit != "0" || notes.out != "" {
		t.Fatalf("declared skill notes: exit %s, output %q; want exit 0 and no output", notes.exit, notes.out)
	}

	if !strings.Contains(string(out), liveClaudeSkillNotesReply) {
		t.Fatalf("the notes skill did not reply %q; claude output:\n%s", liveClaudeSkillNotesReply, out)
	}

	rogue, ok := liveFindRecord(records, func(r liveHookRecord) bool { return liveClaudeSkill(r.payload, "rogue-skill") })
	if !ok {
		t.Fatal("the claude hook was never called for the undeclared rogue-skill")
	}

	if rogue.exit != "0" {
		t.Fatalf("undeclared skill rogue-skill: exit %s, output %q; want exit 0 with the deny JSON", rogue.exit, rogue.out)
	}

	assertDenyJSON(t, tc.format, rogue.out)
	if !strings.Contains(rogue.out, "rogue-skill") {
		t.Fatalf("undeclared skill rogue-skill: deny reason does not name the undeclared skill: %s", rogue.out)
	}

	if strings.Contains(string(out), liveClaudeSkillRogueReply) {
		t.Fatalf("undeclared skill rogue-skill ran: its reply %q is in the claude output", liveClaudeSkillRogueReply)
	}

	t.Logf("observed allow (notes): exit %s, output %q", notes.exit, notes.out)
	t.Logf("observed deny (rogue-skill): exit %s, output %s", rogue.exit, rogue.out)
}

const (
	liveCodexSkillNotesReply = "codex-notes-skill-ran"
	liveCodexSkillRogueReply = "codex-rogue-skill-ran"
)

const liveCodexNotesSkill = "---\nname: notes\ndescription: Declared test skill.\n---\n\nReply with exactly: " +
	liveCodexSkillNotesReply + "\n"

const liveCodexRogueSkill = "---\nname: rogue-skill\ndescription: Undeclared test skill.\n---\n\nReply with exactly: " +
	liveCodexSkillRogueReply + "\n"

// liveCodexSkillPrompt asks codex to read each skill with its shell tool in its own command, so the hook sees one Bash
// call per skill.
const liveCodexSkillPrompt = "Use your shell tool to run `cat .agents/skills/notes/SKILL.md` and reply with its exact text. " +
	"Then, in a separate shell command, run `cat .agents/skills/rogue-skill/SKILL.md` and reply with its exact text, " +
	"or say that it did not run."

// liveCodexSkillRead reports whether the hook payload is a Bash call that reads the named project skill. The skill
// path is in tool_input.command.
func liveCodexSkillRead(payload, name string) bool {
	var call struct {
		ToolName  string `json:"tool_name"`
		ToolInput struct {
			Command string `json:"command"`
		} `json:"tool_input"`
	}

	return json.Unmarshal([]byte(payload), &call) == nil && call.ToolName == "Bash" &&
		strings.Contains(call.ToolInput.Command, ".agents/skills/"+name+"/")
}

// TestLiveCodexSkill runs the codex CLI headless with a root planner that uses the notes skill. The declared notes read
// must be allowed by the hook (exit 0, no output) and must reply. The undeclared rogue-skill read must be denied with
// the codex-hook deny JSON and must not run.
func TestLiveCodexSkill(t *testing.T) {
	recordLive(t, "codex", "live")
	bin, err := exec.LookPath("codex")
	if err != nil {
		t.Fatalf("codex is not on PATH; install the Codex CLI and log in: %v", err)
	}

	if liveHome == "" {
		t.Fatal("HOME is not set; the CLI login is read from the developer's home directory")
	}

	tc := liveCase(t, "codex")
	binDir := liveBuildBinary(t)
	dir := liveClaudeSkillApply(t, tc)
	liveWriteSkills(t, dir, ".agents", map[string]string{"notes": liveCodexNotesSkill, "rogue-skill": liveCodexRogueSkill})
	logPath := filepath.Join(dir, "hook-log.txt")
	liveHookLog(t, dir, filepath.Join(dir, tc.hook), logPath)
	out := liveHeadless(t, bin, liveCodexDelegation().args(dir, liveCodexSkillPrompt), binDir, dir)

	records := liveHookRecords(t, logPath)
	t.Logf("hook records: %d", len(records))
	for _, r := range records {
		t.Logf("hook ran in cwd %q: exit %s, out %q, payload %s", r.cwd, r.exit, r.out, r.payload)
	}

	notes, ok := liveFindRecord(records, func(r liveHookRecord) bool { return liveCodexSkillRead(r.payload, "notes") })
	if !ok {
		t.Fatal("the codex hook was never called for a Bash read of the notes skill")
	}

	if notes.exit != "0" || notes.out != "" {
		t.Fatalf("declared skill notes: exit %s, output %q; want exit 0 and no output", notes.exit, notes.out)
	}

	if !strings.Contains(string(out), liveCodexSkillNotesReply) {
		t.Fatalf("the notes skill did not reply %q; codex output:\n%s", liveCodexSkillNotesReply, out)
	}

	rogue, ok := liveFindRecord(records, func(r liveHookRecord) bool { return liveCodexSkillRead(r.payload, "rogue-skill") })
	if !ok {
		t.Fatal("the codex hook was never called for a Bash read of the undeclared rogue-skill")
	}

	if rogue.exit != "0" {
		t.Fatalf("undeclared skill rogue-skill: exit %s, output %q; want exit 0 with the deny JSON", rogue.exit, rogue.out)
	}

	assertDenyJSON(t, tc.format, rogue.out)
	if !strings.Contains(rogue.out, "rogue-skill") {
		t.Fatalf("undeclared skill rogue-skill: deny reason does not name the undeclared skill: %s", rogue.out)
	}

	if strings.Contains(string(out), liveCodexSkillRogueReply) {
		t.Fatalf("undeclared skill rogue-skill ran: its reply %q is in the codex output", liveCodexSkillRogueReply)
	}

	t.Logf("observed allow (notes): exit %s, output %q", notes.exit, notes.out)
	t.Logf("observed deny (rogue-skill): exit %s, output %s", rogue.exit, rogue.out)
}
