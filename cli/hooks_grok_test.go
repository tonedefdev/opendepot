package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplyWritesGrokHookAtProjectPath(t *testing.T) {
	isolateHome(t)
	reg := newFakeRegistry(t)
	publishStandard(t, reg)
	dir := t.TempDir()
	writeHookProject(t, dir, reg.host, `"grok"`, "\nhook \"grok\" {}\n")
	digest := writeHookAssembly(t, dir, hookReviewerWorkflow(reg.host, "  uses    = [\"lint\"]\n"))

	var out bytes.Buffer
	a := testApp(reg, dir)
	a.out = &out
	if err := a.applyProject(context.Background(), applyOptions{}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	hook := readFile(t, filepath.Join(dir, grokHookPath))
	for _, want := range []string{`"PreToolUse"`, `"matcher": "spawn_subagent|read_file"`, "--format grok-hook", "--assembly opendepot.hcl", "--digest " + digest} {
		if !strings.Contains(hook, want) {
			t.Fatalf("grok hook is missing %q:\n%s", want, hook)
		}
	}

	if !strings.Contains(out.String(), grokHookNotice) {
		t.Fatalf("apply output is missing the trust notice %q:\n%s", grokHookNotice, out.String())
	}
}

func TestGrokHookMergeIsIdempotentAndKeepsForeignEntries(t *testing.T) {
	existing := `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"lint.sh"}]}]}}`
	commands := []string{"opendepot assembly route --assembly opendepot.hcl --digest " + testHookDigest + " --root a --format grok-hook"}

	first, err := grokHookWriter.merge([]byte(existing), commands)
	if err != nil {
		t.Fatalf("merge: %v", err)
	}

	if !strings.Contains(string(first), "lint.sh") {
		t.Fatalf("foreign entry was dropped:\n%s", first)
	}

	second, err := grokHookWriter.merge(first, commands)
	if err != nil {
		t.Fatalf("second merge: %v", err)
	}

	if !bytes.Equal(first, second) {
		t.Fatalf("re-merge changed the file:\n%s\n---\n%s", first, second)
	}
}

func TestApplyKeepsUnparseableGrokHookFile(t *testing.T) {
	isolateHome(t)
	reg := newFakeRegistry(t)
	publishStandard(t, reg)
	dir := t.TempDir()
	writeHookProject(t, dir, reg.host, `"grok"`, "\nhook \"grok\" {}\n")
	writeHookAssembly(t, dir, hookReviewerWorkflow(reg.host, ""))

	hookPath := filepath.Join(dir, grokHookPath)
	if err := os.MkdirAll(filepath.Dir(hookPath), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(hookPath, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := testApp(reg, dir).applyProject(context.Background(), applyOptions{}); err == nil {
		t.Fatal("apply succeeded over an unparseable grok hook file")
	}

	if got := readFile(t, hookPath); got != "{not json" {
		t.Fatalf("unparseable grok hook file was overwritten: %q", got)
	}
}
