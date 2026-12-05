package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tonedefdev/opendepot/pkg/mcp"
)

func TestAntigravityTargetInstallsToProjectFolders(t *testing.T) {
	p := &project{targets: []string{targetAntigravity}}

	cases := []struct {
		name string
		e    entry
		want string
	}{
		{name: "skill", e: entry{kind: kindSkill, name: "lint", scope: scopeProject}, want: ".agents/skills/lint"},
		{name: "agent", e: entry{kind: kindAgent, name: "reviewer", scope: scopeProject}, want: ".agents/agents/reviewer.md"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := p.installTargets(tc.e)
			if err != nil {
				t.Fatalf("installTargets() error = %v", err)
			}

			if len(got) != 1 || got[0].path != filepath.FromSlash(tc.want) || got[0].label != targetAntigravity {
				t.Fatalf("installTargets() = %+v, want one antigravity target at %q", got, tc.want)
			}

			if !safeInstallPath(got[0].path) {
				t.Fatalf("antigravity target %q is rejected by safeInstallPath", got[0].path)
			}
		})
	}
}

func TestAntigravityTargetRejectsUserScope(t *testing.T) {
	p := &project{targets: []string{targetAntigravity}}

	_, err := p.installTargets(entry{kind: kindAgent, name: "reviewer", scope: scopeUser})
	if err == nil || !strings.Contains(err.Error(), "antigravity has no user-level layout") {
		t.Fatalf("installTargets(antigravity, user) error = %v, want a user-level layout error", err)
	}
}

func TestAntigravityIsAValidTarget(t *testing.T) {
	if !validTargets[targetAntigravity] {
		t.Fatal("validTargets does not include antigravity")
	}
}

func TestAntigravityMCPDestinationIsProjectConfigOnly(t *testing.T) {
	target, err := validMCPTarget(targetAntigravity)
	if err != nil {
		t.Fatalf("validMCPTarget(antigravity) error = %v", err)
	}

	if target.label != targetAntigravity || target.path != antigravityMCPPath {
		t.Fatalf("validMCPTarget(antigravity) = %+v, want .agents/mcp_config.json", target)
	}

	if !safeInstallPath(target.path) {
		t.Fatalf("antigravity MCP path %q is rejected by safeInstallPath", target.path)
	}

	_, err = newMCPEntry(mcpBlock{Name: "acme/docs", Version: "1.0.0", Scope: scopeUser, Destinations: []string{targetAntigravity}}, "registry.example.com")
	if err == nil || !strings.Contains(err.Error(), "no user-level layout") {
		t.Fatalf("newMCPEntry(antigravity, user) error = %v, want a user-level layout error", err)
	}
}

func TestAntigravityMCPConfigMergesMCPServers(t *testing.T) {
	existing := []byte(`{"mcpServers":{"other":{"command":"keep"}}}`)
	servers := []mcp.ManagedServer{{
		Name: "opendepot-acme-docs",
		Launch: mcp.LaunchDescriptor{
			Command:   "node",
			Args:      []string{"docs.js"},
			Transport: mcp.TransportStdio,
			Runtime:   mcp.RuntimeNode,
		},
	}}

	out, err := renderMCPConfig(antigravityMCPPath, existing, servers)
	if err != nil {
		t.Fatalf("renderMCPConfig() error = %v", err)
	}

	var doc struct {
		MCPServers map[string]map[string]any `json:"mcpServers"`
	}

	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("renderMCPConfig() produced invalid JSON: %v", err)
	}

	if _, ok := doc.MCPServers["other"]; !ok {
		t.Fatalf("renderMCPConfig() dropped an unmanaged server: %s", out)
	}

	if _, ok := doc.MCPServers["opendepot-acme-docs"]; !ok {
		t.Fatalf("renderMCPConfig() did not add the managed server: %s", out)
	}
}

func TestClaimInstallPathSharedContent(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "reviewer.md"), []byte("# reviewer\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	same := &stagedEntry{entry: entry{kind: kindAgent, source: "acme/one"}, pkgName: "reviewer", root: root}
	other := &stagedEntry{entry: entry{kind: kindAgent, source: "acme/two"}, pkgName: "reviewer", root: root}
	claims := map[string]installClaim{}

	if err := claimInstallPath(claims, same, ".agents/agents/reviewer.md"); err != nil {
		t.Fatalf("claimInstallPath() first claim error = %v", err)
	}

	if err := claimInstallPath(claims, other, ".agents/agents/reviewer.md"); err != nil {
		t.Fatalf("claimInstallPath() identical content error = %v, want deduplication", err)
	}

	changed := t.TempDir()
	if err := os.WriteFile(filepath.Join(changed, "reviewer.md"), []byte("# different\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	diff := &stagedEntry{entry: entry{kind: kindAgent, source: "acme/three"}, pkgName: "reviewer", root: changed}
	err := claimInstallPath(claims, diff, ".agents/agents/reviewer.md")
	if err == nil || !strings.Contains(err.Error(), "different content") || !strings.Contains(err.Error(), "acme/one") {
		t.Fatalf("claimInstallPath() different content error = %v, want a conflict naming acme/one", err)
	}
}

func TestClaimInstallPathSharedSkill(t *testing.T) {
	claims := map[string]installClaim{}
	first := &stagedEntry{entry: entry{kind: kindSkill, source: "acme/lint"}, h1: "h1:aaa"}
	second := &stagedEntry{entry: entry{kind: kindSkill, source: "acme/lint-copy"}, h1: "h1:aaa"}
	third := &stagedEntry{entry: entry{kind: kindSkill, source: "acme/lint-fork"}, h1: "h1:bbb"}

	if err := claimInstallPath(claims, first, ".agents/skills/lint"); err != nil {
		t.Fatalf("claimInstallPath() first claim error = %v", err)
	}

	if err := claimInstallPath(claims, second, ".agents/skills/lint"); err != nil {
		t.Fatalf("claimInstallPath() identical skill error = %v, want deduplication", err)
	}

	err := claimInstallPath(claims, third, ".agents/skills/lint")
	if err == nil || !strings.Contains(err.Error(), "different content") {
		t.Fatalf("claimInstallPath() different skill error = %v, want a conflict", err)
	}
}
