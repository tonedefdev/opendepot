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
	writeHookProject(t, dir, reg.host, `"antigravity"`, "\nhook \"antigravity\" {}\n")
	digest := writeHookAssembly(t, dir, hookReviewerWorkflow(reg.host, "  uses    = [\"lint\"]\n"))

	var out bytes.Buffer
	a := testApp(reg, dir)
	a.out = &out
	if err := a.applyProject(context.Background(), applyOptions{}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	hook := readFile(t, filepath.Join(dir, antigravityHookPath))
	for _, want := range []string{`"PreToolUse"`, `"matcher": "invoke_subagent|read_file"`, "--format antigravity-hook", "--assembly ../opendepot.hcl", "--digest " + digest} {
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
	commands := []string{"opendepot assembly route --assembly opendepot.hcl --digest " + testHookDigest + " --from a --to b --link l1 --format antigravity-hook"}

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
	writeHookProject(t, dir, reg.host, `"antigravity"`, "\nhook \"antigravity\" {}\n")
	writeHookAssembly(t, dir, hookReviewerWorkflow(reg.host, ""))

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

func TestAntigravityHookAssemblyPathIsRelativeToHookDir(t *testing.T) {
	isolateHome(t)
	reg := newFakeRegistry(t)
	publishStandard(t, reg)
	dir := t.TempDir()
	writeHookProject(t, dir, reg.host, `"antigravity"`, "\nhook \"antigravity\" {}\n")
	writeHookAssembly(t, dir, hookReviewerWorkflow(reg.host, ""))

	if err := testApp(reg, dir).applyProject(context.Background(), applyOptions{}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	hook := readFile(t, filepath.Join(dir, antigravityHookPath))
	if !strings.Contains(hook, "--assembly ../opendepot.hcl --digest ") {
		t.Fatalf("antigravity hook does not name the assembly from .agents:\n%s", hook)
	}
}

func TestHookAssemblyPathFromRunDir(t *testing.T) {
	tests := []struct {
		name     string
		runDir   string
		assembly string
		want     string
	}{
		{name: "project root hook keeps the path", runDir: "", assembly: configFileName, want: configFileName},
		{name: "antigravity hook dir is the parent", runDir: ".agents", assembly: configFileName, want: "../opendepot.hcl"},
		{name: "nested assembly from hook dir", runDir: ".agents", assembly: "sub/opendepot.hcl", want: "../sub/opendepot.hcl"},
		{name: "absolute assembly is kept", runDir: ".agents", assembly: "/opt/opendepot.hcl", want: "/opt/opendepot.hcl"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := hookAssemblyPath(tt.runDir, tt.assembly)
			if err != nil {
				t.Fatalf("hookAssemblyPath: %v", err)
			}

			if got != tt.want {
				t.Fatalf("hookAssemblyPath(%q, %q) = %q, want %q", tt.runDir, tt.assembly, got, tt.want)
			}
		})
	}
}
