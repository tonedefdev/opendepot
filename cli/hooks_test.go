package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testHookDigest = "sha256:abc123"

func TestMergeMatcherHooksKeepsForeignAndIsIdempotent(t *testing.T) {
	existing := `{"theme":"dark","hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"lint.sh"}]},{"matcher":"Agent","hooks":[{"type":"command","command":"opendepot assembly route --assembly old.json"}]}]}}`
	command := "opendepot assembly route --assembly assembly.json --digest " + testHookDigest + " --root a --format claude"

	first, err := mergeMatcherHooks(claudeHookPath, claudeHookMatcher, []byte(existing), []string{command})
	if err != nil {
		t.Fatalf("merge: %v", err)
	}

	for _, want := range []string{"lint.sh", `"theme": "dark"`, "--root a"} {
		if !strings.Contains(string(first), want) {
			t.Fatalf("merged file missing %q:\n%s", want, first)
		}
	}

	if strings.Contains(string(first), "old.json") {
		t.Fatalf("owned handler from the previous apply was kept:\n%s", first)
	}

	second, err := mergeMatcherHooks(claudeHookPath, claudeHookMatcher, first, []string{command})
	if err != nil {
		t.Fatalf("second merge: %v", err)
	}

	if !bytes.Equal(first, second) {
		t.Fatalf("re-merge changed the file:\n%s\n---\n%s", first, second)
	}
}

func TestMergeCopilotHooksReplacesOwnedEntries(t *testing.T) {
	existing := `{"version":1,"hooks":{"preToolUse":[{"type":"command","bash":"echo hi"},{"type":"command","matcher":"task","bash":"opendepot assembly route --assembly old.json"}]}}`
	command := "opendepot assembly route --assembly assembly.json --digest " + testHookDigest + " --root a --format copilot"

	out, err := mergeCopilotHooks([]byte(existing), []string{command})
	if err != nil {
		t.Fatalf("merge: %v", err)
	}

	got := string(out)
	if !strings.Contains(got, "echo hi") || !strings.Contains(got, "--root a") {
		t.Fatalf("merged file is wrong:\n%s", got)
	}

	if strings.Contains(got, "old.json") {
		t.Fatalf("owned entry from the previous apply was kept:\n%s", got)
	}
}

func TestMergeCopilotHooksNewFileGetsVersion(t *testing.T) {
	command := "opendepot assembly route --assembly assembly.json --digest " + testHookDigest + " --root a --format copilot"

	out, err := mergeCopilotHooks(nil, []string{command})
	if err != nil {
		t.Fatalf("merge: %v", err)
	}

	got := string(out)
	if !strings.Contains(got, `"version": 1`) || !strings.Contains(got, `"matcher": "task"`) || !strings.Contains(got, `"matcher": "skill"`) {
		t.Fatalf("new file is wrong:\n%s", got)
	}
}

func TestParseHookJSONRejectsInvalidFiles(t *testing.T) {
	command := "opendepot assembly route --assembly assembly.json --digest " + testHookDigest + " --root a --format claude"
	for name, content := range map[string]string{
		"truncated":        "{",
		"trailing data":    `{"hooks":{}} x`,
		"not an object":    `[1,2]`,
		"hooks not object": `{"hooks":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := mergeMatcherHooks(claudeHookPath, claudeHookMatcher, []byte(content), []string{command})
			if err == nil {
				t.Fatalf("merge of %q succeeded, want an error", content)
			}
		})
	}
}

func writeRouteAssembly(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "assembly.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRouteCommandDerivesRootFromGraph(t *testing.T) {
	dir := t.TempDir()
	body := `{"digest":"` + testHookDigest + `","graph":{` +
		`"nodes":[{"id":"a","kind":"agent"},{"id":"b","kind":"agent"},{"id":"c","kind":"agent"},{"id":"s","kind":"skill"}],` +
		`"links":[{"id":"l1","from":"a","to":"b","type":"delegates"},{"id":"l2","from":"b","to":"c","type":"retry"},{"id":"l3","from":"a","to":"s","type":"uses"}]}}`
	writeRouteAssembly(t, dir, body)

	cmd, err := (&app{dir: dir}).routeCommand("assembly.json", routeFormatClaude)
	if err != nil {
		t.Fatalf("routeCommand: %v", err)
	}

	want := hookOwnedPrefix + " --assembly assembly.json --digest " + testHookDigest + " --root a --format claude-hook"
	if cmd != want {
		t.Fatalf("command = %q, want %q", cmd, want)
	}
}

func TestRouteCommandForRootWithoutLinksHasNoTarget(t *testing.T) {
	dir := t.TempDir()
	body := `{"digest":"` + testHookDigest + `","graph":{"nodes":[{"id":"solo","kind":"agent"}],"links":[]}}`
	writeRouteAssembly(t, dir, body)

	cmd, err := (&app{dir: dir}).routeCommand("assembly.json", routeFormatCopilot)
	if err != nil {
		t.Fatalf("routeCommand: %v", err)
	}

	if !strings.Contains(cmd, "--root solo") || strings.Contains(cmd, "--to") {
		t.Fatalf("command %q must name the root and no fixed target", cmd)
	}
}

func TestRouteCommandRejectsAmbiguousOrUnsafeRoot(t *testing.T) {
	for name, body := range map[string]string{
		"missing digest": `{"graph":{"nodes":[{"id":"a","kind":"agent"}],"links":[]}}`,
		"two roots":      `{"digest":"` + testHookDigest + `","graph":{"nodes":[{"id":"a","kind":"agent"},{"id":"b","kind":"agent"}],"links":[]}}`,
		"no agent":       `{"digest":"` + testHookDigest + `","graph":{"nodes":[{"id":"s","kind":"skill"}],"links":[]}}`,
		"unsafe root":    `{"digest":"` + testHookDigest + `","graph":{"nodes":[{"id":"a b","kind":"agent"}],"links":[]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeRouteAssembly(t, dir, body)

			if _, err := (&app{dir: dir}).routeCommand("assembly.json", routeFormatClaude); err == nil {
				t.Fatal("routeCommand succeeded, want an error")
			}
		})
	}
}

func TestApplyWritesHookForRootWithoutLinks(t *testing.T) {
	isolateHome(t)
	reg := newFakeRegistry(t)
	publishStandard(t, reg)
	dir := t.TempDir()
	writeHookProject(t, dir, reg.host, `"copilot"`, "\nhook \"copilot\" {\n  assembly = \"assembly.json\"\n}\n")
	writeRouteAssembly(t, dir, `{"digest":"`+testHookDigest+`","graph":{"nodes":[{"id":"solo","kind":"agent"}],"links":[]}}`)

	if err := testApp(reg, dir).applyProject(context.Background(), applyOptions{}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	got := readFile(t, filepath.Join(dir, copilotHookPath))
	if !strings.Contains(got, "--root solo") || !strings.Contains(got, `"matcher": "skill"`) || strings.Contains(got, "--to") {
		t.Fatalf("hook for a root without links is wrong:\n%s", got)
	}
}

func TestApplyRejectsAmbiguousHookRoot(t *testing.T) {
	isolateHome(t)
	reg := newFakeRegistry(t)
	publishStandard(t, reg)
	dir := t.TempDir()
	writeHookProject(t, dir, reg.host, `"copilot"`, "\nhook \"copilot\" {\n  assembly = \"assembly.json\"\n}\n")
	writeRouteAssembly(t, dir, `{"digest":"`+testHookDigest+`","graph":{"nodes":[{"id":"a","kind":"agent"},{"id":"b","kind":"agent"}],"links":[]}}`)

	err := testApp(reg, dir).applyProject(context.Background(), applyOptions{})
	if err == nil || !strings.Contains(err.Error(), "root agent") {
		t.Fatalf("apply error = %v, want one naming the root agent", err)
	}

	assertNoWrites(t, dir)
}
