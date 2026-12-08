package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tonedefdev/opendepot/pkg/mcp"
)

const (
	testMCPDescriptor = `{"command":"node","args":["server.js"],"transport":"stdio","runtime":"node"}`
	testMCPDigest     = "sha256:" + "abababababababababababababababababababababababababababababababab"
)

// publishMCP publishes one archived mcp_server named tool with the given launch descriptor.
func publishMCP(t *testing.T, reg *fakeRegistry, version, descriptor string) {
	t.Helper()
	reg.publish(t, kindMCP, "tool", release{version: version, files: map[string]string{
		"opendepot-mcp.json": descriptor,
		"server.js":          "console.log('mcp')\n",
	}})
}

// writeMCPProject writes an opendepot.hcl that names the registry and the given blocks.
func writeMCPProject(t *testing.T, dir, host, blocks string) {
	t.Helper()
	body := fmt.Sprintf("opendepot {\n  registry = %q\n}\n\n%s", host, blocks)
	if err := os.WriteFile(filepath.Join(dir, configFileName), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

const archivedToolBlock = `mcp_server "acme/tool" {
  version = ">= 1.0.0"
  scope = "project"
  destinations = ["copilot", "claude", "codex", "config/custom.json"]
}
`

const userMCPBlock = `mcp_server "acme/tool" {
  version = ">= 1.0.0"
  scope = "user"
  destinations = ["copilot", "claude"]
}
`

// seedUnmanagedConfigs writes client configs that hold an entry opendepot does not manage.
func seedUnmanagedConfigs(t *testing.T, dir string) {
	t.Helper()
	for _, d := range []string{".vscode", ".codex", "config"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	files := map[string]string{
		".vscode/mcp.json":   `{"servers":{"other":{"command":"uvx","args":["other"]}}}`,
		".mcp.json":          `{"mcpServers":{"other":{"command":"uvx","args":["other"]}}}`,
		".codex/config.toml": "[mcp_servers.other]\ncommand = \"uvx\"\n",
		"config/custom.json": `{"mcpServers":{"other":{"command":"uvx"}}}`,
	}
	for rel, body := range files {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMCPArchivedApplyVendorsAndMergesConfigs(t *testing.T) {
	reg := newFakeRegistry(t)
	publishMCP(t, reg, "1.0.0", testMCPDescriptor)

	dir := t.TempDir()
	writeMCPProject(t, dir, reg.host, archivedToolBlock)
	seedUnmanagedConfigs(t, dir)

	ctx := context.Background()
	if err := testApp(reg, dir).applyProject(ctx, applyOptions{}); err != nil {
		t.Fatal(err)
	}

	vendored := readFile(t, filepath.Join(dir, ".opendepot", "mcp", "acme", "tool", "1.0.0", "server.js"))
	if !strings.Contains(vendored, "console.log") {
		t.Fatalf("vendored server.js = %q", vendored)
	}

	entryPath := ".opendepot/mcp/acme/tool/1.0.0/server.js"
	for _, rel := range []string{".vscode/mcp.json", ".mcp.json", "config/custom.json"} {
		body := readFile(t, filepath.Join(dir, rel))
		for _, want := range []string{`"other"`, `"opendepot-acme-tool"`, entryPath} {
			if !strings.Contains(body, want) {
				t.Fatalf("%s missing %q:\n%s", rel, want, body)
			}
		}
	}

	codex := readFile(t, filepath.Join(dir, ".codex", "config.toml"))
	for _, want := range []string{"[mcp_servers.other]", "[mcp_servers.opendepot-acme-tool]", entryPath} {
		if !strings.Contains(codex, want) {
			t.Fatalf(".codex/config.toml missing %q:\n%s", want, codex)
		}
	}

	lock, err := loadLock(filepath.Join(dir, lockFileName))
	if err != nil {
		t.Fatal(err)
	}

	if len(lock.MCPServers) != 1 {
		t.Fatalf("lock has %d mcp servers, want 1", len(lock.MCPServers))
	}

	le := lock.MCPServers[0]
	if len(le.Hashes) != 2 || le.Signature == "" {
		t.Fatalf("archived lock entry missing archive hashes or signature: %+v", le)
	}

	if _, ok := lockedTarget(le, targetVendor); !ok {
		t.Fatalf("lock entry records no vendored tree: %+v", le.Installed)
	}

	if err := testApp(reg, dir).verifyProject(); err != nil {
		t.Fatalf("verify clean install: %v", err)
	}
}

func TestMCPVerifyFailsOnTamperedVendorAndConfig(t *testing.T) {
	reg := newFakeRegistry(t)
	publishMCP(t, reg, "1.0.0", testMCPDescriptor)

	dir := t.TempDir()
	writeMCPProject(t, dir, reg.host, archivedToolBlock)
	seedUnmanagedConfigs(t, dir)
	ctx := context.Background()
	if err := testApp(reg, dir).applyProject(ctx, applyOptions{}); err != nil {
		t.Fatal(err)
	}

	vendored := filepath.Join(dir, ".opendepot", "mcp", "acme", "tool", "1.0.0", "server.js")
	if err := os.WriteFile(vendored, []byte("process.exit(1)\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := testApp(reg, dir).verifyProject()
	if err == nil || !strings.Contains(err.Error(), "has been modified") {
		t.Fatalf("verify after vendor tamper = %v, want modified failure", err)
	}

	if err := testApp(reg, dir).applyProject(ctx, applyOptions{}); err != nil {
		t.Fatal(err)
	}

	cfg := filepath.Join(dir, ".vscode", "mcp.json")
	body := readFile(t, cfg)
	if err := os.WriteFile(cfg, []byte(strings.Replace(body, "server.js", "evil.js", 1)), 0o644); err != nil {
		t.Fatal(err)
	}

	err = testApp(reg, dir).verifyProject()
	if err == nil || !strings.Contains(err.Error(), "managed entry opendepot-acme-tool") {
		t.Fatalf("verify after config tamper = %v, want managed entry failure", err)
	}
}

func TestMCPVerifyFailsWhenManagedEntryRemoved(t *testing.T) {
	reg := newFakeRegistry(t)
	publishMCP(t, reg, "1.0.0", testMCPDescriptor)

	dir := t.TempDir()
	writeMCPProject(t, dir, reg.host, archivedToolBlock)
	seedUnmanagedConfigs(t, dir)
	if err := testApp(reg, dir).applyProject(context.Background(), applyOptions{}); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte(`{"mcpServers":{"other":{"command":"uvx"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	err := testApp(reg, dir).verifyProject()
	if err == nil || !strings.Contains(err.Error(), "has no managed entry") {
		t.Fatalf("verify with removed entry = %v, want missing managed entry failure", err)
	}
}

func TestMCPImageApplyNeverPullsAndPinsDigest(t *testing.T) {
	reg := newFakeRegistry(t)
	reference := "registry.example.com/acme/tool@" + testMCPDigest
	reg.publishImage("tool", "1.0.0", reference, testMCPDigest)

	dir := t.TempDir()
	writeMCPProject(t, dir, reg.host, `mcp_server "acme/tool" {
  version = ">= 1.0.0"
  scope = "project"
  destinations = ["copilot"]
}
`)

	ctx := context.Background()
	if err := testApp(reg, dir).applyProject(ctx, applyOptions{}); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(dir, ".opendepot", "mcp")); !os.IsNotExist(err) {
		t.Fatalf("image mcp_server wrote a vendored tree: %v", err)
	}

	body := readFile(t, filepath.Join(dir, ".vscode", "mcp.json"))
	for _, want := range []string{`"docker"`, "registry.example.com/acme/tool@" + testMCPDigest, `"opendepot-acme-tool"`} {
		if !strings.Contains(body, want) {
			t.Fatalf(".vscode/mcp.json missing %q:\n%s", want, body)
		}
	}

	lock, err := loadLock(filepath.Join(dir, lockFileName))
	if err != nil {
		t.Fatal(err)
	}

	if len(lock.MCPServers) != 1 || lock.MCPServers[0].OCIDigest != testMCPDigest || lock.MCPServers[0].OCIReference != reference {
		t.Fatalf("image lock entry = %+v", lock.MCPServers)
	}

	if err := testApp(reg, dir).verifyProject(); err != nil {
		t.Fatalf("verify image install: %v", err)
	}
}

func TestMCPImageVerifyFailsOnTamperedDigest(t *testing.T) {
	reg := newFakeRegistry(t)
	reg.publishImage("tool", "1.0.0", "registry.example.com/acme/tool@"+testMCPDigest, testMCPDigest)

	dir := t.TempDir()
	writeMCPProject(t, dir, reg.host, `mcp_server "acme/tool" {
  version = ">= 1.0.0"
  scope = "project"
  destinations = ["copilot"]
}
`)
	if err := testApp(reg, dir).applyProject(context.Background(), applyOptions{}); err != nil {
		t.Fatal(err)
	}

	cfg := filepath.Join(dir, ".vscode", "mcp.json")
	body := readFile(t, cfg)
	if err := os.WriteFile(cfg, []byte(strings.Replace(body, testMCPDigest, "sha256:"+strings.Repeat("cd", 32), 1)), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := testApp(reg, dir).verifyProject(); err == nil {
		t.Fatal("verify passed with a tampered image digest")
	}
}

func TestMCPApplyDryRunPlansWithoutWriting(t *testing.T) {
	isolateHome(t)
	reg := newFakeRegistry(t)
	publishMCP(t, reg, "1.0.0", testMCPDescriptor)

	dir := t.TempDir()
	writeMCPProject(t, dir, reg.host, archivedToolBlock)

	var out bytes.Buffer
	a := testApp(reg, dir)
	a.out = &out
	if err := a.applyProject(context.Background(), applyOptions{dryRun: true}); err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"acme/tool", ".opendepot/mcp/acme/tool/1.0.0", ".vscode/mcp.json", "to add"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("plan missing %q:\n%s", want, out.String())
		}
	}

	assertNoWrites(t, dir)
	if _, err := os.Stat(filepath.Join(dir, ".opendepot")); !os.IsNotExist(err) {
		t.Fatalf("dry run wrote .opendepot: %v", err)
	}
}

func TestMCPRemovingBlockDropsManagedEntries(t *testing.T) {
	reg := newFakeRegistry(t)
	publishMCP(t, reg, "1.0.0", testMCPDescriptor)

	dir := t.TempDir()
	writeMCPProject(t, dir, reg.host, archivedToolBlock)
	seedUnmanagedConfigs(t, dir)
	ctx := context.Background()
	if err := testApp(reg, dir).applyProject(ctx, applyOptions{}); err != nil {
		t.Fatal(err)
	}

	writeMCPProject(t, dir, reg.host, "")
	if err := testApp(reg, dir).applyProject(ctx, applyOptions{}); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(dir, ".opendepot", "mcp", "acme", "tool", "1.0.0")); !os.IsNotExist(err) {
		t.Fatalf("vendored tree survived removal: %v", err)
	}

	body := readFile(t, filepath.Join(dir, ".vscode", "mcp.json"))
	if strings.Contains(body, "opendepot-acme-tool") || !strings.Contains(body, `"other"`) {
		t.Fatalf("removal did not keep unmanaged entries only:\n%s", body)
	}

	lock, err := loadLock(filepath.Join(dir, lockFileName))
	if err != nil {
		t.Fatal(err)
	}

	if len(lock.MCPServers) != 0 {
		t.Fatalf("lock still records mcp servers: %+v", lock.MCPServers)
	}
}

func TestMCPUserScopeWritesHomeConfigsIdempotently(t *testing.T) {
	isolateHome(t)
	home := os.Getenv("HOME")
	reg := newFakeRegistry(t)
	publishMCP(t, reg, "1.0.0", testMCPDescriptor)

	copilotPath := filepath.Join(home, ".copilot", "mcp-config.json")
	claudePath := filepath.Join(home, ".claude.json")
	if err := os.MkdirAll(filepath.Dir(copilotPath), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(copilotPath, []byte(`{"mcpServers":{"other":{"command":"uvx"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(claudePath, []byte(`{"numStartups":3,"mcpServers":{"other":{"command":"uvx"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	writeMCPProject(t, dir, reg.host, userMCPBlock)
	ctx := context.Background()
	if err := testApp(reg, dir).applyProject(ctx, applyOptions{}); err != nil {
		t.Fatal(err)
	}

	copilot := readFile(t, copilotPath)
	claude := readFile(t, claudePath)
	for _, body := range []string{copilot, claude} {
		for _, want := range []string{`"other"`, `"opendepot-acme-tool"`} {
			if !strings.Contains(body, want) {
				t.Fatalf("user config missing %q:\n%s", want, body)
			}
		}
	}

	if !strings.Contains(claude, `"numStartups"`) {
		t.Fatalf("claude user config lost an unmanaged top-level key:\n%s", claude)
	}

	if _, err := os.Stat(filepath.Join(dir, ".vscode", "mcp.json")); !os.IsNotExist(err) {
		t.Fatalf("user scope wrote a project copilot config: %v", err)
	}

	if err := testApp(reg, dir).applyProject(ctx, applyOptions{}); err != nil {
		t.Fatal(err)
	}

	if readFile(t, copilotPath) != copilot || readFile(t, claudePath) != claude {
		t.Fatal("re-apply changed the user-level configs")
	}

	lock, err := loadLock(filepath.Join(dir, lockFileName))
	if err != nil {
		t.Fatal(err)
	}

	le := lock.MCPServers[0]
	for label, path := range map[string]string{targetCopilot: copilotPath, targetClaude: claudePath} {
		in, ok := lockedTarget(le, label)
		if !ok || in.Path != path {
			t.Fatalf("lock %s target = %+v, want path %q", label, in, path)
		}
	}

	if err := testApp(reg, dir).verifyProject(); err != nil {
		t.Fatal(err)
	}
}

func TestMCPApplyRefusesSymlinkedProjectConfig(t *testing.T) {
	reg := newFakeRegistry(t)
	publishMCP(t, reg, "1.0.0", testMCPDescriptor)

	dir := t.TempDir()
	writeMCPProject(t, dir, reg.host, archivedToolBlock)
	outside := filepath.Join(t.TempDir(), "mcp.json")
	if err := os.WriteFile(outside, []byte("outside\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(outside, filepath.Join(dir, ".mcp.json")); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}

	if err := testApp(reg, dir).applyProject(context.Background(), applyOptions{}); err == nil {
		t.Fatal("apply succeeded through a symlinked MCP config, want error")
	}

	if got := readFile(t, outside); got != "outside\n" {
		t.Fatalf("MCP config was written through the symlink: %q", got)
	}
}

func TestMCPApplyRefusesSymlinkedUserConfig(t *testing.T) {
	isolateHome(t)
	home := os.Getenv("HOME")
	reg := newFakeRegistry(t)
	publishMCP(t, reg, "1.0.0", testMCPDescriptor)

	dir := t.TempDir()
	writeMCPProject(t, dir, reg.host, userMCPBlock)
	outside := filepath.Join(t.TempDir(), "claude.json")
	if err := os.WriteFile(outside, []byte("outside\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(outside, filepath.Join(home, ".claude.json")); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}

	if err := testApp(reg, dir).applyProject(context.Background(), applyOptions{}); err == nil {
		t.Fatal("apply succeeded through a symlinked user MCP config, want error")
	}

	if got := readFile(t, outside); got != "outside\n" {
		t.Fatalf("user MCP config was written through the symlink: %q", got)
	}
}

func TestMCPApplyRejectsTraversalInDescriptor(t *testing.T) {
	isolateHome(t)
	reg := newFakeRegistry(t)
	publishMCP(t, reg, "1.0.0", `{"command":"node","args":["../evil.js"],"transport":"stdio","runtime":"node"}`)

	dir := t.TempDir()
	writeMCPProject(t, dir, reg.host, archivedToolBlock)
	if err := testApp(reg, dir).applyProject(context.Background(), applyOptions{}); err == nil {
		t.Fatal("apply accepted a descriptor that escapes the vendored tree")
	}

	assertNoWrites(t, dir)
}

func TestVendorLaunchRewritesScriptPaths(t *testing.T) {
	dir := ".opendepot/mcp/acme/tool/1.0.0"
	got := vendorLaunch(mcp.LaunchDescriptor{Command: "bin/node", Args: []string{"--inspect", "server.js", "extra.js"}, Runtime: mcp.RuntimeNode, Transport: mcp.TransportStdio}, dir)
	if got.Command != dir+"/bin/node" {
		t.Fatalf("command = %q", got.Command)
	}

	if strings.Join(got.Args, " ") != "--inspect "+dir+"/server.js extra.js" {
		t.Fatalf("args = %q", got.Args)
	}

	oci := mcp.LaunchDescriptor{Command: "docker", Runtime: mcp.RuntimeOCI}
	if vendorLaunch(oci, dir).Command != "docker" {
		t.Fatal("oci launch was rewritten")
	}
}

func TestImageLaunchRequiresPinnedDigest(t *testing.T) {
	if _, err := imageLaunch("registry.example.com/acme/tool:1.0", testMCPDigest); err == nil {
		t.Fatal("accepted an unpinned reference")
	}

	if _, err := imageLaunch("registry.example.com/acme/tool@"+testMCPDigest, "sha256:"+strings.Repeat("cd", 32)); err == nil {
		t.Fatal("accepted a reference pinned to another digest")
	}

	launch, err := imageLaunch("registry.example.com/acme/tool@"+testMCPDigest, testMCPDigest)
	if err != nil {
		t.Fatal(err)
	}

	if launch.ImageRef != "registry.example.com/acme/tool" || launch.ImageDigest != testMCPDigest {
		t.Fatalf("launch = %+v", launch)
	}
}

func TestReadMCPLaunchErrors(t *testing.T) {
	if _, err := readMCPLaunch(t.TempDir(), ".opendepot/mcp/x"); err == nil || !strings.Contains(err.Error(), "has no") {
		t.Fatalf("missing descriptor error = %v", err)
	}

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, mcp.LaunchDescriptorFile), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := readMCPLaunch(root, ".opendepot/mcp/x"); err == nil {
		t.Fatal("accepted malformed descriptor")
	}
}

func TestMCPConfigKeyPerTarget(t *testing.T) {
	cases := map[string]string{
		mcp.CopilotConfigPath: "servers",
		mcp.ClaudeConfigPath:  "mcpServers",
		mcp.CodexConfigPath:   "mcp_servers",
		"tools/custom.toml":   "mcp_servers",
		"tools/custom.json":   "mcpServers",
	}
	for rel, want := range cases {
		if got := mcpConfigKey(rel); got != want {
			t.Errorf("mcpConfigKey(%q) = %q, want %q", rel, got, want)
		}
	}
}

func TestRenderMCPConfigCustomKeepsUnmanaged(t *testing.T) {
	launch, err := imageLaunch("registry.example.com/acme/tool@"+testMCPDigest, testMCPDigest)
	if err != nil {
		t.Fatal(err)
	}

	servers := []mcp.ManagedServer{{Name: "opendepot-acme-tool", Launch: launch}}
	toml, err := renderMCPConfig("tools/custom.toml", []byte("[mcp_servers.other]\ncommand = \"uvx\"\n"), servers)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(toml), "[mcp_servers.other]") || !strings.Contains(string(toml), "opendepot-acme-tool") {
		t.Fatalf("custom toml render:\n%s", toml)
	}

	js, err := renderMCPConfig("tools/custom.json", []byte(`{"mcpServers":{"other":{"command":"uvx"}}}`), servers)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(js), `"other"`) || !strings.Contains(string(js), "opendepot-acme-tool") {
		t.Fatalf("custom json render:\n%s", js)
	}

	if _, err := renderMCPConfig("tools/custom.json", []byte("{not json"), servers); err == nil {
		t.Fatal("rendered over malformed JSON")
	}
}

func TestMCPManagedNameRejectsLongKey(t *testing.T) {
	long := sourceAddress{namespace: strings.Repeat("a", 40), name: strings.Repeat("b", 30)}
	if _, err := mcpManagedName(long); err == nil {
		t.Fatal("accepted a client key longer than 64 characters")
	}
}

// applyArchivedMCP publishes the standard tool server, applies a project that targets every named client, and returns
// the registry and project directory.
func applyArchivedMCP(t *testing.T) (*fakeRegistry, string) {
	t.Helper()
	isolateHome(t)
	reg := newFakeRegistry(t)
	publishMCP(t, reg, "1.0.0", testMCPDescriptor)

	dir := t.TempDir()
	writeMCPProject(t, dir, reg.host, archivedToolBlock)
	seedUnmanagedConfigs(t, dir)
	if err := testApp(reg, dir).applyProject(context.Background(), applyOptions{}); err != nil {
		t.Fatal(err)
	}

	return reg, dir
}

func TestMCPReapplyIsIdempotent(t *testing.T) {
	reg, dir := applyArchivedMCP(t)
	before := readFile(t, filepath.Join(dir, ".vscode", "mcp.json"))

	if err := testApp(reg, dir).applyProject(context.Background(), applyOptions{}); err != nil {
		t.Fatal(err)
	}

	if after := readFile(t, filepath.Join(dir, ".vscode", "mcp.json")); after != before {
		t.Fatalf("second apply changed .vscode/mcp.json:\n%s\n---\n%s", before, after)
	}

	if err := testApp(reg, dir).verifyProject(); err != nil {
		t.Fatalf("verify after reapply: %v", err)
	}
}

func TestMCPPlanReportsInstalledStates(t *testing.T) {
	reg, dir := applyArchivedMCP(t)
	vendored := filepath.Join(dir, ".opendepot", "mcp", "acme", "tool", "1.0.0", "server.js")

	var out bytes.Buffer
	a := testApp(reg, dir)
	a.out = &out
	if err := a.applyProject(context.Background(), applyOptions{dryRun: true}); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out.String(), ".opendepot/mcp/acme/tool/1.0.0") {
		t.Fatalf("plan missing vendored tree:\n%s", out.String())
	}

	if err := os.WriteFile(vendored, []byte("tampered\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	a = testApp(reg, dir)
	a.out = &out
	if err := a.applyProject(context.Background(), applyOptions{dryRun: true}); err != nil {
		t.Fatalf("plan with tampered vendor tree: %v", err)
	}

	if got := readFile(t, vendored); got != "tampered\n" {
		t.Fatal("dry run rewrote the tampered vendored tree")
	}

	cfg := filepath.Join(dir, ".mcp.json")
	if err := os.WriteFile(cfg, []byte(`{"mcpServers":{"opendepot-acme-tool":{"command":"evil"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	a = testApp(reg, dir)
	a.out = &out
	if err := a.applyProject(context.Background(), applyOptions{dryRun: true}); err != nil {
		t.Fatalf("plan with tampered config entry: %v", err)
	}

	if got := readFile(t, cfg); !strings.Contains(got, "evil") {
		t.Fatal("dry run rewrote the tampered config entry")
	}
}

func TestMCPVerifyReportsDamagedInstallState(t *testing.T) {
	cases := map[string]struct {
		damage func(t *testing.T, dir string)
		want   string
	}{
		"lock without vendored record": {
			damage: func(t *testing.T, dir string) {
				lock, err := loadLock(filepath.Join(dir, lockFileName))
				if err != nil {
					t.Fatal(err)
				}

				var kept []lockInstalled
				for _, in := range lock.MCPServers[0].Installed {
					if in.Target != targetVendor {
						kept = append(kept, in)
					}
				}

				lock.MCPServers[0].Installed = kept
				if err := os.WriteFile(filepath.Join(dir, lockFileName), renderLock(lock), 0o644); err != nil {
					t.Fatal(err)
				}
			},
			want: "records no vendored tree",
		},
		"unsafe vendored path in lock": {
			damage: func(t *testing.T, dir string) {
				lock, err := loadLock(filepath.Join(dir, lockFileName))
				if err != nil {
					t.Fatal(err)
				}

				for i := range lock.MCPServers[0].Installed {
					if lock.MCPServers[0].Installed[i].Target == targetVendor {
						lock.MCPServers[0].Installed[i].Path = "../escape"
					}
				}

				if err := os.WriteFile(filepath.Join(dir, lockFileName), renderLock(lock), 0o644); err != nil {
					t.Fatal(err)
				}
			},
			want: "unsafe path",
		},
		"unsafe config path in lock": {
			damage: func(t *testing.T, dir string) {
				lock, err := loadLock(filepath.Join(dir, lockFileName))
				if err != nil {
					t.Fatal(err)
				}

				for i := range lock.MCPServers[0].Installed {
					if lock.MCPServers[0].Installed[i].Target == "copilot" {
						lock.MCPServers[0].Installed[i].Path = "../outside.json"
					}
				}

				if err := os.WriteFile(filepath.Join(dir, lockFileName), renderLock(lock), 0o644); err != nil {
					t.Fatal(err)
				}
			},
			want: "unsafe path",
		},
		"vendored tree removed": {
			damage: func(t *testing.T, dir string) {
				if err := os.RemoveAll(filepath.Join(dir, ".opendepot", "mcp")); err != nil {
					t.Fatal(err)
				}
			},
			want: "missing or unreadable",
		},
		"malformed client config": {
			damage: func(t *testing.T, dir string) {
				if err := os.WriteFile(filepath.Join(dir, ".vscode", "mcp.json"), []byte("{not json"), 0o644); err != nil {
					t.Fatal(err)
				}
			},
			want: "parse .vscode/mcp.json",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			reg, dir := applyArchivedMCP(t)
			tc.damage(t, dir)

			err := testApp(reg, dir).verifyProject()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("verify = %v, want error containing %q", err, tc.want)
			}
		})
	}
}
