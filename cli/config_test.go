package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mustLoadProject(t *testing.T, body string) *project {
	t.Helper()

	path := filepath.Join(t.TempDir(), configFileName)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", configFileName, err)
	}

	proj, err := loadConfig(path)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}

	return proj
}

func TestLoadConfigRegistryDefault(t *testing.T) {
	proj := mustLoadProject(t, `
opendepot {
  registry = "registry.example.com"
}

agent_skill "tools" {
  source  = "registry.example.com/platform/tools"
  version = ">= 1.0.0"
  scope   = "project"
}
`)

	if proj.registry != "registry.example.com" {
		t.Fatalf("registry = %q, want registry.example.com", proj.registry)
	}

	if proj.entries[0].source != "registry.example.com/platform/tools" {
		t.Fatalf("source changed: %q", proj.entries[0].source)
	}
}

func TestLoadConfigRegistryOmitted(t *testing.T) {
	proj := mustLoadProject(t, `
agent_skill "tools" {
  source  = "registry.example.com/platform/tools"
  version = ">= 1.0.0"
  scope   = "project"
}
`)

	if proj.registry != "" {
		t.Fatalf("registry = %q, want empty", proj.registry)
	}
}

func TestLoadConfigRegistryInvalid(t *testing.T) {
	tests := map[string]string{
		"empty":          `registry = ""`,
		"with path":      `registry = "registry.example.com/platform"`,
		"leading slash":  `registry = "/registry.example.com"`,
		"trailing slash": `registry = "registry.example.com/"`,
	}

	for name, attr := range tests {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), configFileName)
			body := "opendepot {\n  " + attr + "\n}\n"
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				t.Fatalf("write %s: %v", configFileName, err)
			}

			if _, err := loadConfig(path); err == nil {
				t.Fatalf("loadConfig with %s: expected error", attr)
			}
		})
	}
}

func TestValidateRegistryHost(t *testing.T) {
	if host, err := validateRegistryHost("registry.example.com:8443"); err != nil || host != "registry.example.com:8443" {
		t.Fatalf("validateRegistryHost(valid) = %q, %v", host, err)
	}

	for _, host := range []string{"", "a/b", "/a", "a/"} {
		if _, err := validateRegistryHost(host); err == nil {
			t.Fatalf("validateRegistryHost(%q): expected error", host)
		}
	}
}

func TestResolveListRegistryPrecedence(t *testing.T) {
	proj := &project{
		registry: "default.example.com",
		entries: []entry{
			{source: "inferred.example.com/ns/one"},
		},
	}

	got, err := resolveListRegistry("explicit.example.com", proj)
	if err != nil || got != "explicit.example.com" {
		t.Fatalf("explicit: got %q, %v; want explicit.example.com", got, err)
	}

	got, err = resolveListRegistry("", proj)
	if err != nil || got != "default.example.com" {
		t.Fatalf("project default: got %q, %v; want default.example.com", got, err)
	}

	proj.registry = ""
	got, err = resolveListRegistry("", proj)
	if err != nil || got != "inferred.example.com" {
		t.Fatalf("inferred: got %q, %v; want inferred.example.com", got, err)
	}
}

func TestResolveListRegistryExplicitWithoutProject(t *testing.T) {
	got, err := resolveListRegistry("registry.example.com", nil)
	if err != nil || got != "registry.example.com" {
		t.Fatalf("got %q, %v; want registry.example.com", got, err)
	}
}

func TestResolveListRegistryExplicitValidated(t *testing.T) {
	proj := &project{registry: "default.example.com"}

	if _, err := resolveListRegistry("registry.example.com/ns", proj); err == nil {
		t.Fatal("expected error for invalid explicit registry")
	}
}

func TestResolveListRegistryInfersSingleHost(t *testing.T) {
	proj := mustLoadProject(t, `
agent_skill "one" {
  source  = "registry.example.com/platform/one"
  version = ">= 1.0.0"
  scope   = "project"
}

agent "two" {
  source  = "registry.example.com/platform/two"
  version = ">= 1.0.0"
  scope   = "project"
}
`)

	got, err := resolveListRegistry("", proj)
	if err != nil || got != "registry.example.com" {
		t.Fatalf("got %q, %v; want registry.example.com", got, err)
	}
}

func TestResolveListRegistryAmbiguousHostsNotInferred(t *testing.T) {
	proj := mustLoadProject(t, `
agent_skill "one" {
  source  = "b.example.com/platform/one"
  version = ">= 1.0.0"
  scope   = "project"
}

agent "two" {
  source  = "a.example.com/platform/two"
  version = ">= 1.0.0"
  scope   = "project"
}
`)

	got, err := resolveListRegistry("", proj)
	if err == nil {
		t.Fatalf("expected ambiguity error, got registry %q", got)
	}

	if got != "" {
		t.Fatalf("ambiguous inference returned %q", got)
	}

	if !strings.Contains(err.Error(), "a.example.com, b.example.com") || !strings.Contains(err.Error(), "--registry") {
		t.Fatalf("error = %q, want sorted hosts and --registry hint", err)
	}
}

func TestResolveListRegistryDefaultOverridesAmbiguousSources(t *testing.T) {
	proj := mustLoadProject(t, `
opendepot {
  registry = "a.example.com"
}

agent_skill "one" {
  source  = "a.example.com/platform/one"
  version = ">= 1.0.0"
  scope   = "project"
}

agent "two" {
  source  = "b.example.com/platform/two"
  version = ">= 1.0.0"
  scope   = "project"
}
`)

	got, err := resolveListRegistry("", proj)
	if err != nil || got != "a.example.com" {
		t.Fatalf("got %q, %v; want a.example.com", got, err)
	}
}

func TestResolveListRegistryNoRegistry(t *testing.T) {
	tests := map[string]*project{
		"nil project": nil,
		"no sources":  {},
	}

	for name, proj := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := resolveListRegistry("", proj)
			if err == nil {
				t.Fatalf("expected error, got registry %q", got)
			}

			if !strings.Contains(err.Error(), "--registry") {
				t.Fatalf("error = %q, want --registry instruction", err)
			}
		})
	}
}

func TestLoadOptionalProjectMissingFile(t *testing.T) {
	proj, err := loadOptionalProject(filepath.Join(t.TempDir(), configFileName))
	if err != nil {
		t.Fatalf("loadOptionalProject(missing): %v", err)
	}

	if proj != nil {
		t.Fatal("loadOptionalProject(missing) returned a project")
	}

	got, err := resolveListRegistry("registry.example.com", proj)
	if err != nil || got != "registry.example.com" {
		t.Fatalf("explicit without project file: got %q, %v", got, err)
	}
}

func TestLoadConfigMCPServerBlock(t *testing.T) {
	proj := mustLoadProject(t, `opendepot {
  registry = "registry.example.com"
}

mcp_server "acme/tool" {
  version = ">= 1.0.0"
  scope = "project"
  destinations = ["copilot", "claude", "codex", "tools/custom.json"]
}
`)

	if len(proj.mcpServers) != 1 {
		t.Fatalf("mcpServers = %d, want 1", len(proj.mcpServers))
	}

	e := proj.mcpServers[0]
	if e.kind != kindMCP || e.source != "registry.example.com/acme/tool" || e.name != "tool" {
		t.Fatalf("entry = %+v", e)
	}

	if e.managed != "opendepot-acme-tool" || e.constraint != ">= 1.0.0" {
		t.Fatalf("managed = %q, constraint = %q", e.managed, e.constraint)
	}

	var labels []string
	for _, target := range e.mcpTargets {
		labels = append(labels, target.label+"="+target.path)
	}

	want := "copilot=.vscode/mcp.json,claude=.mcp.json,codex=.codex/config.toml,path=tools/custom.json"
	if got := strings.Join(labels, ","); got != want {
		t.Fatalf("targets = %s, want %s", got, want)
	}

	targets, err := proj.installTargets(e)
	if err != nil || len(targets) != len(e.mcpTargets) {
		t.Fatalf("installTargets = %v, %v", targets, err)
	}
}

func hclBlock(header string, attrs ...string) string {
	return header + " {\n  " + strings.Join(attrs, "\n  ") + "\n}"
}

func TestLoadConfigMCPUserScopeTargetsHome(t *testing.T) {
	isolateHome(t)
	home := os.Getenv("HOME")
	proj := mustLoadProject(t, `opendepot {
  registry = "registry.example.com"
}

mcp_server "acme/tool" {
  version = ">= 1.0.0"
  scope = "user"
  destinations = ["copilot", "claude"]
}
`)

	targets, err := proj.installTargets(proj.mcpServers[0])
	if err != nil {
		t.Fatalf("installTargets: %v", err)
	}

	want := []string{filepath.Join(home, ".copilot", "mcp-config.json"), filepath.Join(home, ".claude.json")}
	if len(targets) != len(want) {
		t.Fatalf("installTargets = %+v, want %d targets", targets, len(want))
	}

	for i, target := range targets {
		if target.path != want[i] {
			t.Fatalf("target %d path = %q, want %q", i, target.path, want[i])
		}
	}
}

func TestLoadConfigHookBlocks(t *testing.T) {
	tests := map[string]struct {
		block string
		want  string
	}{
		"copilot":          {block: hclBlock(`hook "copilot"`, `assembly = ".opendepot/assembly.json"`)},
		"antigravity":      {block: hclBlock(`hook "antigravity"`, `assembly = ".opendepot/assembly.json"`)},
		"missing assembly": {block: hclBlock(`hook "copilot"`), want: `assembly`},
		"scope":            {block: hclBlock(`hook "copilot"`, `assembly = ".opendepot/assembly.json"`, `scope = "project"`), want: `Unsupported argument`},
		"agents-md":        {block: hclBlock(`hook "agents-md"`, `assembly = ".opendepot/assembly.json"`), want: `agents-md has no hook`},
		"unknown harness":  {block: hclBlock(`hook "gemini"`, `assembly = ".opendepot/assembly.json"`), want: `unknown hook harness "gemini"`},
		"absolute path":    {block: hclBlock(`hook "copilot"`, `assembly = "/tmp/assembly.json"`), want: `must be a relative path inside the project`},
		"escaping path":    {block: hclBlock(`hook "copilot"`, `assembly = "../assembly.json"`), want: `must be a relative path inside the project`},
		"duplicate label":  {block: hclBlock(`hook "copilot"`, `assembly = ".opendepot/assembly.json"`) + "\n" + hclBlock(`hook "copilot"`, `assembly = ".opendepot/other.json"`), want: `duplicate hook "copilot"`},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), configFileName)
			if err := os.WriteFile(path, []byte(tc.block+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}

			_, err := loadConfig(path)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("loadConfig: %v", err)
				}

				return
			}

			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("loadConfig error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestLoadConfigHookRejectsSymlinkedAssembly(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "real"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(filepath.Join(dir, "real"), filepath.Join(dir, "linked")); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}

	path := filepath.Join(dir, configFileName)
	body := hclBlock(`hook "copilot"`, `assembly = "linked/assembly.json"`) + "\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := loadConfig(path); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("loadConfig error = %v, want a symlink refusal", err)
	}
}

func TestLoadConfigMCPServerInvalid(t *testing.T) {
	const prefix = "opendepot {\n  registry = \"registry.example.com\"\n}\n\n"
	cases := map[string]string{
		"label without slash":    hclBlock(`mcp_server "tool"`, `version = ">= 1.0.0"`, `scope = "project"`, `destinations = ["copilot"]`),
		"bad version":            hclBlock(`mcp_server "acme/tool"`, `version = "nope"`, `scope = "project"`, `destinations = ["copilot"]`),
		"empty destinations":     hclBlock(`mcp_server "acme/tool"`, `version = ">= 1.0.0"`, `scope = "project"`, `destinations = []`),
		"unknown destination":    hclBlock(`mcp_server "acme/tool"`, `version = ">= 1.0.0"`, `scope = "project"`, `destinations = ["gemini"]`),
		"traversal destination":  hclBlock(`mcp_server "acme/tool"`, `version = ">= 1.0.0"`, `scope = "project"`, `destinations = ["../x.json"]`),
		"custom not json/toml":   hclBlock(`mcp_server "acme/tool"`, `version = ">= 1.0.0"`, `scope = "project"`, `destinations = ["tools/x.yaml"]`),
		"custom is named file":   hclBlock(`mcp_server "acme/tool"`, `version = ">= 1.0.0"`, `scope = "project"`, `destinations = [".vscode/mcp.json"]`),
		"custom is lock file":    hclBlock(`mcp_server "acme/tool"`, `version = ">= 1.0.0"`, `scope = "project"`, `destinations = ["opendepot.lock.hcl"]`),
		"duplicate destination":  hclBlock(`mcp_server "acme/tool"`, `version = ">= 1.0.0"`, `scope = "project"`, `destinations = ["copilot", "copilot"]`),
		"two custom paths":       hclBlock(`mcp_server "acme/tool"`, `version = ">= 1.0.0"`, `scope = "project"`, `destinations = ["a.json", "b.json"]`),
		"duplicate managed name": hclBlock(`mcp_server "acme/tool"`, `version = ">= 1.0.0"`, `scope = "project"`, `destinations = ["copilot"]`) + "\n" + hclBlock(`mcp_server "acme/tool"`, `version = ">= 1.0.0"`, `scope = "project"`, `destinations = ["claude"]`),
		"targets is not a field": hclBlock(`mcp_server "acme/tool"`, `version = ">= 1.0.0"`, `scope = "project"`, `targets = ["copilot"]`),
	}

	for name, block := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), configFileName)
			if err := os.WriteFile(path, []byte(prefix+block+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}

			if _, err := loadConfig(path); err == nil {
				t.Fatalf("loadConfig accepted %s", name)
			}
		})
	}
}

func TestLoadConfigScope(t *testing.T) {
	tests := map[string]struct {
		block string
		want  string
	}{
		"skill project": {block: hclBlock(`agent_skill "tools"`, `source = "registry.example.com/platform/tools"`, `version = ">= 1.0.0"`, `scope = "project"`)},
		"skill user":    {block: hclBlock(`agent_skill "tools"`, `source = "registry.example.com/platform/tools"`, `version = ">= 1.0.0"`, `scope = "user"`)},
		"agent user":    {block: hclBlock(`agent "reviewer"`, `source = "registry.example.com/platform/reviewer"`, `version = ">= 1.0.0"`, `scope = "user"`)},
		"mcp user":      {block: hclBlock(`mcp_server "acme/tool"`, `version = ">= 1.0.0"`, `scope = "user"`, `destinations = ["codex"]`), want: `has no user-level layout`},
		"mcp user path": {block: hclBlock(`mcp_server "acme/tool"`, `version = ">= 1.0.0"`, `scope = "user"`, `destinations = ["tools/custom.json"]`), want: `has no user-level layout`},
		"path user":     {block: hclBlock(`agent "reviewer"`, `source = "registry.example.com/platform/reviewer"`, `version = ">= 1.0.0"`, `scope = "user"`, `path = "tools/reviewer.md"`), want: `requires scope = "project"`},
		"skill missing": {block: hclBlock(`agent_skill "tools"`, `source = "registry.example.com/platform/tools"`, `version = ">= 1.0.0"`), want: `scope is required`},
		"agent missing": {block: hclBlock(`agent "reviewer"`, `source = "registry.example.com/platform/reviewer"`, `version = ">= 1.0.0"`), want: `scope is required`},
		"mcp missing":   {block: hclBlock(`mcp_server "acme/tool"`, `version = ">= 1.0.0"`, `destinations = ["copilot"]`), want: `scope is required`},
		"skill empty":   {block: hclBlock(`agent_skill "tools"`, `source = "registry.example.com/platform/tools"`, `version = ">= 1.0.0"`, `scope = ""`), want: `scope is required`},
		"skill invalid": {block: hclBlock(`agent_skill "tools"`, `source = "registry.example.com/platform/tools"`, `version = ">= 1.0.0"`, `scope = "global"`), want: `invalid scope "global"`},
		"mcp invalid":   {block: hclBlock(`mcp_server "acme/tool"`, `version = ">= 1.0.0"`, `scope = "Project"`, `destinations = ["copilot"]`), want: `invalid scope "Project"`},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			prefix := "opendepot {\n  registry = \"registry.example.com\"\n}\n\n"
			path := filepath.Join(t.TempDir(), configFileName)
			if err := os.WriteFile(path, []byte(prefix+tc.block+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}

			_, err := loadConfig(path)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("loadConfig: %v", err)
				}

				return
			}

			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("loadConfig error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestLoadConfigMCPServerNeedsRegistry(t *testing.T) {
	path := filepath.Join(t.TempDir(), configFileName)
	body := `mcp_server "acme/tool" {
  version = ">= 1.0.0"
  scope = "project"
  destinations = ["copilot"]
}
`

	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := loadConfig(path); err == nil {
		t.Fatal("loadConfig accepted mcp_server without a registry host")
	}
}
