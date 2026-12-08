package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tonedefdev/opendepot/pkg/mcp"
)

func TestGrokTargetInstallsToProjectFolders(t *testing.T) {
	p := &project{targets: []string{targetGrok}}

	cases := []struct {
		name string
		e    entry
		want string
	}{
		{name: "skill", e: entry{kind: kindSkill, name: "lint", scope: scopeProject}, want: ".grok/skills/lint"},
		{name: "agent", e: entry{kind: kindAgent, name: "reviewer", scope: scopeProject}, want: ".grok/agents/reviewer.md"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := p.installTargets(tc.e)
			if err != nil {
				t.Fatalf("installTargets() error = %v", err)
			}

			if len(got) != 1 || got[0].path != tc.want || got[0].label != targetGrok {
				t.Fatalf("installTargets() = %+v, want one grok target at %q", got, tc.want)
			}

			if !safeInstallPath(got[0].path) {
				t.Fatalf("grok target %q is rejected by safeInstallPath", got[0].path)
			}
		})
	}
}

func TestGrokUserSkillAndAgentResolveToSpikeLayout(t *testing.T) {
	isolateHome(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}

	p := &project{targets: []string{targetGrok}}

	cases := []struct {
		name string
		e    entry
		want string
	}{
		{name: "skill", e: entry{kind: kindSkill, name: "lint", scope: scopeUser}, want: filepath.Join(home, ".grok", "skills", "lint")},
		{name: "agent", e: entry{kind: kindAgent, name: "reviewer", scope: scopeUser}, want: filepath.Join(home, ".grok", "agents", "reviewer.md")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := p.installTargets(tc.e)
			if err != nil {
				t.Fatalf("installTargets() error = %v", err)
			}

			if len(got) != 1 || got[0].path != tc.want || got[0].label != targetGrok {
				t.Fatalf("installTargets() = %+v, want one grok target at %q", got, tc.want)
			}

			if !safeInstallPath(got[0].path) {
				t.Fatalf("grok user target %q is rejected by safeInstallPath", got[0].path)
			}
		})
	}
}

func TestGrokAgentTargetRejectsTOMLFormat(t *testing.T) {
	if agentTargetAccepts(targetGrok, true) {
		t.Fatal("agentTargetAccepts(grok, toml) = true, want false")
	}

	if !agentTargetAccepts(targetGrok, false) {
		t.Fatal("agentTargetAccepts(grok, markdown) = false, want true")
	}
}

func TestGrokMCPDestinationIsConfigTOML(t *testing.T) {
	target, err := validMCPTarget(targetGrok)
	if err != nil {
		t.Fatalf("validMCPTarget(grok) error = %v", err)
	}

	if target.label != targetGrok || target.path != filepath.Join(grokProjectDir, "config.toml") {
		t.Fatalf("validMCPTarget(grok) = %+v, want .grok/config.toml", target)
	}

	if !safeInstallPath(target.path) {
		t.Fatalf("grok MCP path %q is rejected by safeInstallPath", target.path)
	}

	e, err := newMCPEntry(mcpBlock{Name: "acme/docs", Version: "1.0.0", Scope: scopeProject, Destinations: []string{targetGrok}}, "registry.example.com")
	if err != nil {
		t.Fatalf("newMCPEntry(grok, project) error = %v", err)
	}

	got, err := (&project{}).installTargets(e)
	if err != nil || len(got) != 1 || got[0].path != filepath.Join(grokProjectDir, "config.toml") {
		t.Fatalf("installTargets(grok mcp) = %+v, %v, want .grok/config.toml", got, err)
	}
}

func TestGrokUserMCPResolvesToSpikeLayout(t *testing.T) {
	isolateHome(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}

	e, err := newMCPEntry(mcpBlock{Name: "acme/docs", Version: "1.0.0", Scope: scopeUser, Destinations: []string{targetGrok}}, "registry.example.com")
	if err != nil {
		t.Fatalf("newMCPEntry(grok, user) error = %v", err)
	}

	want := filepath.Join(home, ".grok", "config.toml")
	got, err := (&project{}).installTargets(e)
	if err != nil || len(got) != 1 || got[0].path != want {
		t.Fatalf("installTargets(grok user mcp) = %+v, %v, want %q", got, err, want)
	}

	if !safeInstallPath(want) {
		t.Fatalf("grok user MCP path %q is rejected by safeInstallPath", want)
	}
}

func TestGrokMCPConfigRendersCodexTable(t *testing.T) {
	servers := []mcp.ManagedServer{{
		Name: "opendepot-acme-docs",
		Launch: mcp.LaunchDescriptor{
			Command:   "node",
			Args:      []string{"docs.js"},
			Transport: mcp.TransportStdio,
			Runtime:   mcp.RuntimeNode,
		},
	}}

	out, err := renderMCPConfig(filepath.Join(grokProjectDir, "config.toml"), nil, servers)
	if err != nil {
		t.Fatalf("renderMCPConfig() error = %v", err)
	}

	if !strings.Contains(string(out), "[mcp_servers.opendepot-acme-docs]") {
		t.Fatalf("renderMCPConfig() = %s, want a [mcp_servers] table", out)
	}
}

func TestGrokIsAValidTarget(t *testing.T) {
	if !validTargets[targetGrok] {
		t.Fatal("validTargets does not include grok")
	}
}
