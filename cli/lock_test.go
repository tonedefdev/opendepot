package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLockRoundTrip(t *testing.T) {
	lock := &lockFile{
		Skills: []lockEntry{{
			Source:      "registry.example.com/acme/lint",
			Version:     "1.2.0",
			Constraints: ">= 1.0.0",
			SigningKey:  "0123456789ABCDEF0123456789ABCDEF01234567",
			Signature:   "sha256:1111",
			Hashes:      []string{"h1:abc=", "zh:def"},
			Installed: []lockInstalled{
				{Target: "copilot", Path: "/Users/example/.copilot/skills/lint", Hash: "h1:abc="},
				{Target: "claude", Path: "/Users/example/.claude/skills/lint", Hash: "h1:abc="},
			},
		}},
		Agents: []lockEntry{{
			Source:      "registry.example.com/acme/reviewer",
			Version:     "0.3.0",
			Constraints: "~> 0.3",
			SigningKey:  "0123456789ABCDEF0123456789ABCDEF01234567",
			Signature:   "sha256:2222",
			Hashes:      []string{"h1:xyz=", "zh:123"},
			Installed: []lockInstalled{
				{Target: "agents-md", Path: "AGENTS.md", Hash: "h1:block="},
			},
		}},
	}

	first := renderLock(lock)
	path := filepath.Join(t.TempDir(), lockFileName)
	if err := os.WriteFile(path, first, 0o644); err != nil {
		t.Fatal(err)
	}

	loaded, err := loadLock(path)
	if err != nil {
		t.Fatalf("loadLock: %v", err)
	}

	second := renderLock(loaded)
	if string(first) != string(second) {
		t.Fatalf("lock round-trip changed the file:\n%s\n---\n%s", first, second)
	}

	if got := loaded.Skills[0].hash("zh:"); got != "zh:def" {
		t.Fatalf("zh hash = %q, want zh:def", got)
	}

	if !strings.Contains(string(first), `agent_skill "registry.example.com/acme/lint"`) {
		t.Fatalf("lock missing agent_skill block:\n%s", first)
	}

	if !strings.Contains(string(first), `agent "registry.example.com/acme/reviewer"`) {
		t.Fatalf("lock missing agent block:\n%s", first)
	}
}

func TestLoadLockMissingFileIsEmpty(t *testing.T) {
	lock, err := loadLock(filepath.Join(t.TempDir(), lockFileName))
	if err != nil {
		t.Fatalf("loadLock: %v", err)
	}

	if len(lock.Skills) != 0 || len(lock.Agents) != 0 {
		t.Fatalf("expected empty lock, got %+v", lock)
	}
}

func TestLockRoundTripMCPServers(t *testing.T) {
	lock := &lockFile{
		MCPServers: []lockEntry{
			{
				Source:      "registry.example.com/acme/tool",
				Version:     "1.0.0",
				Constraints: ">= 1.0.0",
				SigningKey:  "0123456789ABCDEF0123456789ABCDEF01234567",
				Signature:   "sha256:3333",
				Hashes:      []string{"h1:dir=", "zh:archive"},
				Installed: []lockInstalled{
					{Target: targetVendor, Path: ".opendepot/mcp/acme/tool/1.0.0", Hash: "h1:dir="},
					{Target: "copilot", Path: ".vscode/mcp.json", Hash: "sha256:cfg"},
				},
			},
			{
				Source:       "registry.example.com/acme/image",
				Version:      "2.0.0",
				Constraints:  ">= 2.0.0",
				OCIDigest:    "sha256:abababababababababababababababababababababababababababababababab",
				OCIReference: "registry.example.com/acme/image@sha256:abababababababababababababababababababababababababababababababab",
				Installed: []lockInstalled{
					{Target: "claude", Path: ".mcp.json", Hash: "sha256:cfg2"},
				},
			},
		},
	}

	first := renderLock(lock)
	path := filepath.Join(t.TempDir(), lockFileName)
	if err := os.WriteFile(path, first, 0o644); err != nil {
		t.Fatal(err)
	}

	loaded, err := loadLock(path)
	if err != nil {
		t.Fatalf("loadLock: %v", err)
	}

	if second := renderLock(loaded); string(first) != string(second) {
		t.Fatalf("mcp_server round-trip changed the file:\n%s\n---\n%s", first, second)
	}

	if len(loaded.MCPServers) != 2 {
		t.Fatalf("mcp_server entries = %d, want 2", len(loaded.MCPServers))
	}

	image := loaded.MCPServers[0]
	if image.Source != "registry.example.com/acme/image" {
		image = loaded.MCPServers[1]
	}

	if image.OCIDigest != lock.MCPServers[1].OCIDigest || image.OCIReference != lock.MCPServers[1].OCIReference {
		t.Fatalf("image entry lost OCI fields: %+v", image)
	}

	if len(image.Hashes) != 0 {
		t.Fatalf("image entry recorded archive hashes: %+v", image.Hashes)
	}

	if !strings.Contains(string(first), `mcp_server "registry.example.com/acme/tool"`) {
		t.Fatalf("lock missing mcp_server block:\n%s", first)
	}
}
