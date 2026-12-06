package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlanWritesNothing(t *testing.T) {
	isolateHome(t)
	reg := newFakeRegistry(t)
	publishStandard(t, reg)

	dir := t.TempDir()
	writeProject(t, dir, reg.host, "")
	var buf bytes.Buffer
	a := testApp(reg, dir)
	a.out = &buf

	if err := a.applyProject(context.Background(), applyOptions{dryRun: true, noPrompt: true}); err != nil {
		t.Fatalf("plan: %v", err)
	}

	assertNoWrites(t, dir)
	out := buf.String()
	if !strings.Contains(out, "reviewer") || !strings.Contains(out, "lint") {
		t.Fatalf("plan did not list the entries:\n%s", out)
	}

	if !strings.Contains(out, "No changes written") {
		t.Fatalf("plan did not state that nothing was written:\n%s", out)
	}
}

func TestPlanReportsNoChangesAfterInit(t *testing.T) {
	isolateHome(t)
	reg := newFakeRegistry(t)
	publishStandard(t, reg)

	dir := t.TempDir()
	writeProject(t, dir, reg.host, "")
	if err := testApp(reg, dir).applyProject(context.Background(), applyOptions{}); err != nil {
		t.Fatalf("init: %v", err)
	}

	var buf bytes.Buffer
	a := testApp(reg, dir)
	a.out = &buf
	if err := a.applyProject(context.Background(), applyOptions{dryRun: true, noPrompt: true}); err != nil {
		t.Fatalf("plan: %v", err)
	}

	if !strings.Contains(buf.String(), "No changes.") {
		t.Fatalf("expected no changes after init:\n%s", buf.String())
	}
}

func TestPlanShowsNewerRemoteVersionUntilUpgrade(t *testing.T) {
	isolateHome(t)
	reg := newFakeRegistry(t)
	reg.publish(t, kindSkill, "lint", release{version: "1.0.0", files: map[string]string{"SKILL.md": skillDoc}})

	dir := t.TempDir()
	writeSkillProject(t, dir, reg.host, ">= 1.0.0, < 2.0.0")
	if err := testApp(reg, dir).applyProject(context.Background(), applyOptions{}); err != nil {
		t.Fatalf("init: %v", err)
	}

	before := readFile(t, filepath.Join(dir, lockFileName))
	reg.publish(t, kindSkill, "lint", release{version: "1.1.0", files: map[string]string{"SKILL.md": skillDoc}})

	var buf bytes.Buffer
	a := testApp(reg, dir)
	a.out = &buf
	if err := a.applyProject(context.Background(), applyOptions{dryRun: true, noPrompt: true}); err != nil {
		t.Fatalf("plan: %v", err)
	}

	if !strings.Contains(buf.String(), "1.1.0 is available (locked 1.0.0)") {
		t.Fatalf("plan did not report the newer version:\n%s", buf.String())
	}

	if after := readFile(t, filepath.Join(dir, lockFileName)); after != before {
		t.Fatal("plan rewrote the lock file")
	}

	buf.Reset()
	if err := a.applyProject(context.Background(), applyOptions{dryRun: true, noPrompt: true, upgrade: true}); err != nil {
		t.Fatalf("plan upgrade: %v", err)
	}

	if !strings.Contains(buf.String(), "1.0.0 → 1.1.0") {
		t.Fatalf("upgrade plan did not show the version change:\n%s", buf.String())
	}

	if after := readFile(t, filepath.Join(dir, lockFileName)); after != before {
		t.Fatal("upgrade plan rewrote the lock file")
	}
}

func TestPlanFlagsLocallyEditedFileWithoutOverwriting(t *testing.T) {
	isolateHome(t)
	reg := newFakeRegistry(t)
	publishStandard(t, reg)

	dir := t.TempDir()
	writeProject(t, dir, reg.host, "")
	if err := testApp(reg, dir).applyProject(context.Background(), applyOptions{}); err != nil {
		t.Fatalf("init: %v", err)
	}

	lock, err := loadLock(filepath.Join(dir, lockFileName))
	if err != nil {
		t.Fatal(err)
	}

	var copilot string
	for _, in := range lock.Skills[0].Installed {
		if in.Target == "copilot" {
			copilot = in.Path
		}
	}

	installed := filepath.Join(copilot, "SKILL.md")
	const edited = "---\nname: lint\ndescription: Hand edited\n---\nHand edit\n"
	if err := os.WriteFile(installed, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	a := testApp(reg, dir)
	a.out = &buf
	err = a.applyProject(context.Background(), applyOptions{dryRun: true, noPrompt: true})
	if err == nil || !strings.Contains(err.Error(), copilot) {
		t.Fatalf("plan did not refuse the hand-edited file without --force: %v", err)
	}

	if got := readFile(t, installed); got != edited {
		t.Fatalf("plan overwrote the hand-edited file:\n%s", got)
	}

	buf.Reset()
	if err := a.applyProject(context.Background(), applyOptions{dryRun: true, noPrompt: true, force: true}); err != nil {
		t.Fatalf("plan with --force: %v", err)
	}

	if !strings.Contains(buf.String(), "edited locally; will be overwritten") {
		t.Fatalf("plan did not flag the hand-edited file:\n%s", buf.String())
	}

	if got := readFile(t, installed); got != edited {
		t.Fatalf("plan with --force overwrote the hand-edited file:\n%s", got)
	}
}

const handEditedSkill = "---\nname: lint\ndescription: Hand edited\n---\nHand edit\n"

// handEditCopilotSkill installs the project, then hand-edits the Copilot copy of the lint skill. It returns the
// installed directory that the error names and the path of the edited SKILL.md.
func handEditCopilotSkill(t *testing.T, dir string, reg *fakeRegistry) (string, string) {
	t.Helper()
	if err := testApp(reg, dir).applyProject(context.Background(), applyOptions{}); err != nil {
		t.Fatalf("init: %v", err)
	}

	lock, err := loadLock(filepath.Join(dir, lockFileName))
	if err != nil {
		t.Fatal(err)
	}

	for _, in := range lock.Skills[0].Installed {
		if in.Target == "copilot" {
			installed := filepath.Join(in.Path, "SKILL.md")
			if err := os.WriteFile(installed, []byte(handEditedSkill), 0o644); err != nil {
				t.Fatal(err)
			}

			return in.Path, installed
		}
	}

	t.Fatal("lock file has no copilot install for the lint skill")
	return "", ""
}

func TestApplyRefusesLocallyEditedFileWithoutForce(t *testing.T) {
	isolateHome(t)
	reg := newFakeRegistry(t)
	publishStandard(t, reg)

	dir := t.TempDir()
	writeProject(t, dir, reg.host, "")
	copilot, installed := handEditCopilotSkill(t, dir, reg)

	err := testApp(reg, dir).applyProject(context.Background(), applyOptions{})
	if err == nil || !strings.Contains(err.Error(), copilot) {
		t.Fatalf("apply did not refuse the hand-edited file without --force: %v", err)
	}

	if got := readFile(t, installed); got != handEditedSkill {
		t.Fatalf("apply overwrote the hand-edited file without --force:\n%s", got)
	}
}

func TestApplyOverwritesLocallyEditedFileWithForce(t *testing.T) {
	isolateHome(t)
	reg := newFakeRegistry(t)
	publishStandard(t, reg)

	dir := t.TempDir()
	writeProject(t, dir, reg.host, "")
	_, installed := handEditCopilotSkill(t, dir, reg)

	if err := testApp(reg, dir).applyProject(context.Background(), applyOptions{force: true}); err != nil {
		t.Fatalf("apply with --force: %v", err)
	}

	if got := readFile(t, installed); got == handEditedSkill {
		t.Fatal("apply with --force did not overwrite the hand-edited file")
	}
}

func TestPlanReportsStaleRemovals(t *testing.T) {
	isolateHome(t)
	reg := newFakeRegistry(t)
	publishStandard(t, reg)

	dir := t.TempDir()
	writeProject(t, dir, reg.host, "")
	if err := testApp(reg, dir).applyProject(context.Background(), applyOptions{}); err != nil {
		t.Fatalf("init: %v", err)
	}

	writeSkillProject(t, dir, reg.host, ">= 1.0.0")
	var buf bytes.Buffer
	a := testApp(reg, dir)
	a.out = &buf
	if err := a.applyProject(context.Background(), applyOptions{dryRun: true, noPrompt: true}); err != nil {
		t.Fatalf("plan: %v", err)
	}

	if !strings.Contains(buf.String(), "no longer managed by opendepot.hcl") {
		t.Fatalf("plan did not report the removed entry:\n%s", buf.String())
	}

	if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), ".copilot", "agents")); err != nil {
		t.Fatalf("plan removed the agent install: %v", err)
	}
}

func TestPlanRefusesFallbackWithoutWrites(t *testing.T) {
	isolateHome(t)
	reg := newFakeRegistry(t)
	reg.publish(t, kindSkill, "lint", release{version: "1.0.0", files: map[string]string{"SKILL.md": skillDoc}})
	reg.publish(t, kindSkill, "lint", release{version: "2.0.0", blocked: true, files: map[string]string{"SKILL.md": skillDoc}})

	dir := t.TempDir()
	writeSkillProject(t, dir, reg.host, ">= 1.0.0")
	err := testApp(reg, dir).applyProject(context.Background(), applyOptions{dryRun: true, noPrompt: true})
	if err == nil || !strings.Contains(err.Error(), "--allow-older-versions") {
		t.Fatalf("plan should refuse the fallback, got %v", err)
	}

	assertNoWrites(t, dir)
}

func TestPlanWithAllowOlderVersionsShowsWarningWithoutWrites(t *testing.T) {
	isolateHome(t)
	reg := newFakeRegistry(t)
	reg.publish(t, kindSkill, "lint", release{version: "1.0.0", files: map[string]string{"SKILL.md": skillDoc}})
	overlay := overlayLintVersions(reg)
	overlay.set(nil, unavailableCandidate{Version: "2.0.0", Status: statusRejected, Reasons: []string{"Superseded"}})

	dir := t.TempDir()
	writeSkillProject(t, dir, reg.host, ">= 1.0.0")
	var buf bytes.Buffer
	a := testApp(reg, dir)
	a.out = &buf
	if err := a.applyProject(context.Background(), applyOptions{dryRun: true, noPrompt: true, allowOlderVersions: true}); err != nil {
		t.Fatalf("plan with --allow-older-versions: %v", err)
	}

	assertNoWrites(t, dir)
	out := buf.String()
	if !strings.Contains(out, "⚠") || !strings.Contains(out, "version 2.0.0 is rejected") || !strings.Contains(out, "No changes written") {
		t.Fatalf("plan output missing fallback warning:\n%s", out)
	}
}

func TestPlanLockedBlockedVersionRequiresUpgradeWithoutWrites(t *testing.T) {
	isolateHome(t)
	reg := newFakeRegistry(t)
	reg.publish(t, kindSkill, "lint", release{version: "1.0.0", files: map[string]string{"SKILL.md": skillDoc}})
	reg.publish(t, kindSkill, "lint", release{version: "2.0.0", files: map[string]string{"SKILL.md": skillDoc}})
	overlay := overlayLintVersions(reg)

	dir := t.TempDir()
	writeSkillProject(t, dir, reg.host, ">= 1.0.0")
	if err := testApp(reg, dir).applyProject(context.Background(), applyOptions{}); err != nil {
		t.Fatalf("initial apply: %v", err)
	}

	before := readFile(t, filepath.Join(dir, lockFileName))
	overlay.set([]string{"2.0.0"}, unavailableCandidate{Version: "2.0.0", Status: statusBlocked, Reasons: []string{"cvss above threshold"}})
	err := testApp(reg, dir).applyProject(context.Background(), applyOptions{dryRun: true, noPrompt: true, upgrade: true})
	if err == nil || !strings.Contains(err.Error(), "--allow-older-versions") {
		t.Fatalf("plan --upgrade should refuse the fallback, got %v", err)
	}

	if got := readFile(t, filepath.Join(dir, lockFileName)); got != before {
		t.Fatal("plan changed the lock file")
	}

	err = testApp(reg, dir).applyProject(context.Background(), applyOptions{dryRun: true, noPrompt: true, allowOlderVersions: true})
	if err == nil || !strings.Contains(err.Error(), "lock file pins this version") {
		t.Fatalf("plan with only --allow-older-versions should not re-resolve the lock, got %v", err)
	}
}

func TestPlanHintNamesAllowOlderVersionsWhenNewerIsBlocked(t *testing.T) {
	isolateHome(t)
	reg := newFakeRegistry(t)
	reg.publish(t, kindSkill, "lint", release{version: "1.0.0", files: map[string]string{"SKILL.md": skillDoc}})

	dir := t.TempDir()
	writeSkillProject(t, dir, reg.host, ">= 1.0.0")
	if err := testApp(reg, dir).applyProject(context.Background(), applyOptions{}); err != nil {
		t.Fatalf("init: %v", err)
	}

	before := readFile(t, filepath.Join(dir, lockFileName))
	reg.publish(t, kindSkill, "lint", release{version: "1.1.0", files: map[string]string{"SKILL.md": skillDoc}})
	reg.publish(t, kindSkill, "lint", release{version: "2.0.0", blocked: true, files: map[string]string{"SKILL.md": skillDoc}})

	var buf bytes.Buffer
	a := testApp(reg, dir)
	a.out = &buf
	if err := a.applyProject(context.Background(), applyOptions{dryRun: true, noPrompt: true}); err != nil {
		t.Fatalf("plan: %v", err)
	}

	if !strings.Contains(buf.String(), "1.1.0 is available (locked 1.0.0); run apply --upgrade --allow-older-versions to move to it") {
		t.Fatalf("plan hint does not name --allow-older-versions:\n%s", buf.String())
	}

	err := a.applyProject(context.Background(), applyOptions{dryRun: true, noPrompt: true, upgrade: true})
	if err == nil || !strings.Contains(err.Error(), "version 1.1.0 satisfies") || !strings.Contains(err.Error(), "--allow-older-versions") {
		t.Fatalf("apply --upgrade should refuse the version the plan hint names, got %v", err)
	}

	if err := a.applyProject(context.Background(), applyOptions{dryRun: true, noPrompt: true, upgrade: true, allowOlderVersions: true}); err != nil {
		t.Fatalf("apply --upgrade --allow-older-versions: %v", err)
	}

	if got := readFile(t, filepath.Join(dir, lockFileName)); got != before {
		t.Fatal("plan changed the lock file")
	}
}
