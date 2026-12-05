package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testHookDigest = "sha256:abc123"

func TestMergeMatcherHooksKeepsForeignAndIsIdempotent(t *testing.T) {
	existing := `{"theme":"dark","hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"lint.sh"}]},{"matcher":"Agent","hooks":[{"type":"command","command":"opendepot assembly route --assembly old.json"}]}]}}`
	commands := []string{"opendepot assembly route --assembly assembly.json --digest " + testHookDigest + " --from a --to b --link l1 --format claude"}

	first, err := mergeMatcherHooks(claudeHookPath, claudeHookMatcher, []byte(existing), commands)
	if err != nil {
		t.Fatalf("merge: %v", err)
	}

	for _, want := range []string{"lint.sh", `"theme": "dark"`, "--link l1"} {
		if !strings.Contains(string(first), want) {
			t.Fatalf("merged file missing %q:\n%s", want, first)
		}
	}

	if strings.Contains(string(first), "old.json") {
		t.Fatalf("owned handler from the previous apply was kept:\n%s", first)
	}

	second, err := mergeMatcherHooks(claudeHookPath, claudeHookMatcher, first, commands)
	if err != nil {
		t.Fatalf("second merge: %v", err)
	}

	if !bytes.Equal(first, second) {
		t.Fatalf("re-merge changed the file:\n%s\n---\n%s", first, second)
	}
}

func TestMergeCopilotHooksReplacesOwnedEntries(t *testing.T) {
	existing := `{"version":1,"hooks":{"preToolUse":[{"type":"command","bash":"echo hi"},{"type":"command","matcher":"task","bash":"opendepot assembly route --assembly old.json"}]}}`
	commands := []string{"opendepot assembly route --assembly assembly.json --digest " + testHookDigest + " --from a --to b --link l1 --format copilot"}

	out, err := mergeCopilotHooks([]byte(existing), commands)
	if err != nil {
		t.Fatalf("merge: %v", err)
	}

	got := string(out)
	if !strings.Contains(got, "echo hi") || !strings.Contains(got, "--link l1") {
		t.Fatalf("merged file is wrong:\n%s", got)
	}

	if strings.Contains(got, "old.json") {
		t.Fatalf("owned entry from the previous apply was kept:\n%s", got)
	}
}

func TestMergeCopilotHooksNewFileGetsVersion(t *testing.T) {
	commands := []string{"opendepot assembly route --assembly assembly.json --digest " + testHookDigest + " --from a --to b --link l1 --format copilot"}

	out, err := mergeCopilotHooks(nil, commands)
	if err != nil {
		t.Fatalf("merge: %v", err)
	}

	if !strings.Contains(string(out), `"version": 1`) || !strings.Contains(string(out), `"matcher": "task"`) {
		t.Fatalf("new file is wrong:\n%s", out)
	}
}

func TestParseHookJSONRejectsInvalidFiles(t *testing.T) {
	for name, content := range map[string]string{
		"truncated":        "{",
		"trailing data":    `{"hooks":{}} x`,
		"not an object":    `[1,2]`,
		"hooks not object": `{"hooks":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := mergeMatcherHooks(claudeHookPath, claudeHookMatcher, []byte(content), nil)
			if err == nil {
				t.Fatalf("merge of %q succeeded, want an error", content)
			}
		})
	}
}

func TestRouteCommandsOneHandlerPerLink(t *testing.T) {
	dir := t.TempDir()
	body := `{"digest":"` + testHookDigest + `","graph":{"links":[` +
		`{"id":"l1","from":"a","to":"b","type":"delegates"},` +
		`{"id":"l2","from":"b","to":"c","type":"retry"}]}}`
	if err := os.WriteFile(filepath.Join(dir, "assembly.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	cmds, err := (&app{dir: dir}).routeCommands("assembly.json", routeFormatClaude)
	if err != nil {
		t.Fatalf("routeCommands: %v", err)
	}

	if len(cmds) != 2 {
		t.Fatalf("got %d commands, want 2: %v", len(cmds), cmds)
	}

	for _, c := range cmds {
		if !strings.HasPrefix(c, hookOwnedPrefix) || !strings.Contains(c, "--digest "+testHookDigest) {
			t.Fatalf("command %q is missing the owned prefix or the digest", c)
		}
	}
}

func TestRouteCommandsRejectsMissingDigestAndUnsafeValues(t *testing.T) {
	for name, body := range map[string]string{
		"missing digest": `{"graph":{"links":[{"id":"l1","from":"a","to":"b","type":"delegates"}]}}`,
		"unsafe node":    `{"digest":"` + testHookDigest + `","graph":{"links":[{"id":"l1","from":"a b","to":"b","type":"delegates"}]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "assembly.json"), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}

			if _, err := (&app{dir: dir}).routeCommands("assembly.json", routeFormatClaude); err == nil {
				t.Fatal("routeCommands succeeded, want an error")
			}
		})
	}
}
