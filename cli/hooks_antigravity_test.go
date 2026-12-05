package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplyWritesAntigravityHookAtProjectPath(t *testing.T) {
	isolateHome(t)
	reg := newFakeRegistry(t)
	publishStandard(t, reg)
	dir := t.TempDir()
	writeHookProject(t, dir, reg.host, `"antigravity"`, "\nhook \"antigravity\" {\n  assembly = \"assembly.json\"\n}\n")
	writeHookAssembly(t, dir)

	var out bytes.Buffer
	a := testApp(reg, dir)
	a.out = &out
	if err := a.applyProject(context.Background(), applyOptions{}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	hook := readFile(t, filepath.Join(dir, antigravityHookPath))
	for _, want := range []string{`"PreToolUse"`, `"matcher": "invoke_subagent|read_file"`, "--format antigravity-hook", "--digest " + testHookDigest} {
		if !strings.Contains(hook, want) {
			t.Fatalf("antigravity hook is missing %q:\n%s", want, hook)
		}
	}

	if _, err := os.Stat(filepath.Join(dir, ".agents", "trusted_folders.toml")); err == nil {
		t.Fatal("apply wrote an antigravity trust store")
	}
}

func TestAntigravityHookMergeIsIdempotentAndKeepsForeignEntries(t *testing.T) {
	existing := `{"hooks":{"PreToolUse":[{"matcher":"run_command","hooks":[{"type":"command","command":"lint.sh"}]}]}}`
	commands := []string{"opendepot assembly route --assembly assembly.json --digest " + testHookDigest + " --from a --to b --link l1 --format antigravity-hook"}

	first, err := antigravityHookWriter.merge([]byte(existing), commands)
	if err != nil {
		t.Fatalf("merge: %v", err)
	}

	if !strings.Contains(string(first), "lint.sh") {
		t.Fatalf("foreign entry was dropped:\n%s", first)
	}

	second, err := antigravityHookWriter.merge(first, commands)
	if err != nil {
		t.Fatalf("second merge: %v", err)
	}

	if !bytes.Equal(first, second) {
		t.Fatalf("re-merge changed the file:\n%s\n---\n%s", first, second)
	}
}

func TestApplyKeepsUnparseableAntigravityHookFile(t *testing.T) {
	isolateHome(t)
	reg := newFakeRegistry(t)
	publishStandard(t, reg)
	dir := t.TempDir()
	writeHookProject(t, dir, reg.host, `"antigravity"`, "\nhook \"antigravity\" {\n  assembly = \"assembly.json\"\n}\n")
	writeHookAssembly(t, dir)

	hookPath := filepath.Join(dir, antigravityHookPath)
	if err := os.MkdirAll(filepath.Dir(hookPath), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(hookPath, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := testApp(reg, dir).applyProject(context.Background(), applyOptions{}); err == nil {
		t.Fatal("apply succeeded over an unparseable antigravity hook file")
	}

	if got := readFile(t, hookPath); got != "{not json" {
		t.Fatalf("unparseable antigravity hook file was overwritten: %q", got)
	}
}
