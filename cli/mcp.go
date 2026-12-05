package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/tonedefdev/opendepot/pkg/mcp"
)

// targetVendor is the lock target label for the vendored tree of an archived mcp_server.
const targetVendor = "vendor"

// antigravityMCPPath is the project-level Antigravity MCP config. It holds servers under the mcpServers key.
const antigravityMCPPath = agentsHomeDir + "/mcp_config.json"

// mcpNamedPaths maps the named mcp_server targets to project-level client config files.
var mcpNamedPaths = map[string]string{
	targetCopilot:     mcp.CopilotConfigPath,
	targetClaude:      mcp.ClaudeConfigPath,
	targetCodex:       mcp.CodexConfigPath,
	targetGrok:        grokProjectDir + "/config.toml",
	targetAntigravity: antigravityMCPPath,
}

// mcpUserPaths maps the mcp_server targets that support scope = "user" to config files relative to the home directory.
var mcpUserPaths = map[string]string{
	targetCopilot: mcp.CopilotUserConfigPath,
	targetClaude:  mcp.ClaudeUserConfigPath,
	targetGrok:    grokProjectDir + "/config.toml",
}

// managedNamePattern matches a client key that pkg/mcp treats as managed.
var managedNamePattern = regexp.MustCompile(`^opendepot-[a-z0-9][a-z0-9-]*$`)

// mcpManagedName returns the client key used for an MCP server: opendepot-<namespace>-<name>.
func mcpManagedName(src sourceAddress) (string, error) {
	name := "opendepot-" + src.namespace + "-" + src.name
	if len(name) > 64 || !managedNamePattern.MatchString(name) {
		return "", fmt.Errorf("mcp server %s/%s cannot be used as a client key %q", src.namespace, src.name, name)
	}

	return name, nil
}

// mcpVendorDir is the project-relative directory that holds one archived mcp_server version.
func mcpVendorDir(src sourceAddress, version string) string {
	return path.Join(".opendepot", "mcp", src.namespace, src.name, version)
}

// imageLaunch builds the pinned OCI launch for an image mcp_server. The reference must carry the locked digest.
// The image is never pulled. The client runs it by digest.
func imageLaunch(reference, digest string) (mcp.LaunchDescriptor, error) {
	ref, pinned, ok := strings.Cut(reference, "@")
	if !ok || pinned != digest {
		return mcp.LaunchDescriptor{}, fmt.Errorf("image reference is not pinned to digest %s", digest)
	}

	launch := mcp.LaunchDescriptor{Transport: mcp.TransportStdio, Runtime: mcp.RuntimeOCI, ImageRef: ref, ImageDigest: digest}
	if err := launch.Validate(); err != nil {
		return mcp.LaunchDescriptor{}, err
	}

	return launch, nil
}

// readMCPLaunch reads the opendepot-mcp.json of an extracted archive and rewrites its script paths to the vendored
// directory. The rewritten descriptor must still pass validation, which rejects any path that escapes the tree.
func readMCPLaunch(root, dir string) (mcp.LaunchDescriptor, error) {
	data, err := os.ReadFile(filepath.Join(root, mcp.LaunchDescriptorFile))
	if errors.Is(err, os.ErrNotExist) {
		return mcp.LaunchDescriptor{}, fmt.Errorf("archive has no %s", mcp.LaunchDescriptorFile)
	}

	if err != nil {
		return mcp.LaunchDescriptor{}, err
	}

	desc, err := mcp.ParseLaunchDescriptor(data)
	if err != nil {
		return mcp.LaunchDescriptor{}, err
	}

	launch := vendorLaunch(desc, dir)
	if err := launch.Validate(); err != nil {
		return mcp.LaunchDescriptor{}, fmt.Errorf("vendored launch: %w", err)
	}

	return launch, nil
}

// vendorLaunch points a node or python command and its first script argument at the vendored directory.
func vendorLaunch(d mcp.LaunchDescriptor, dir string) mcp.LaunchDescriptor {
	if d.Runtime != mcp.RuntimeNode && d.Runtime != mcp.RuntimePython {
		return d
	}

	if strings.Contains(d.Command, "/") {
		d.Command = dir + "/" + d.Command
	}

	args := slices.Clone(d.Args)
	for i, arg := range args {
		if strings.HasPrefix(arg, "-") {
			continue
		}

		args[i] = dir + "/" + arg
		break
	}

	d.Args = args
	return d
}

// mcpEntryFields are the launch fields that identify a managed client entry. The client type is left out so JSON
// and TOML entries that launch the same way hash the same.
type mcpEntryFields struct {
	Command string   `json:"command,omitempty"`
	Args    []string `json:"args,omitempty"`
	URL     string   `json:"url,omitempty"`
}

// mcpEntryHash fingerprints one managed client entry.
func mcpEntryHash(command string, args []string, url string) (string, error) {
	data, err := json.Marshal(mcpEntryFields{Command: command, Args: args, URL: url})
	if err != nil {
		return "", err
	}

	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// expectedMCPHash is the hash of the managed entry that a launch descriptor renders.
func expectedMCPHash(launch mcp.LaunchDescriptor) (string, error) {
	se, err := launch.Entry()
	if err != nil {
		return "", err
	}

	return mcpEntryHash(se.Command, se.Args, se.URL)
}

// mcpConfigKey is the table that holds managed servers in a client config file.
func mcpConfigKey(rel string) string {
	switch rel {
	case mcp.CopilotConfigPath:
		return "servers"
	case mcp.ClaudeConfigPath:
		return "mcpServers"
	case mcp.CodexConfigPath:
		return "mcp_servers"
	}

	if strings.HasSuffix(rel, ".toml") {
		return "mcp_servers"
	}

	return "mcpServers"
}

// renderMCPConfig merges the managed servers into one client config file and leaves unmanaged entries in place.
func renderMCPConfig(rel string, existing []byte, servers []mcp.ManagedServer) ([]byte, error) {
	switch rel {
	case mcp.CopilotConfigPath:
		return mcp.RenderCopilot(existing, servers)
	case mcp.ClaudeConfigPath:
		return mcp.RenderClaude(existing, servers)
	case mcp.CodexConfigPath:
		return mcp.RenderCodex(existing, servers)
	case antigravityMCPPath:
		return mcp.RenderCustom(existing, "mcpServers", servers)
	}

	if strings.HasSuffix(rel, ".toml") {
		return mcp.RenderCodex(existing, servers)
	}

	return mcp.RenderCustom(existing, "mcpServers", servers)
}

// mcpConfigHash reads the managed entry name from a client config file and hashes it. found is false when the file
// or the entry does not exist.
func (a *app) mcpConfigHash(rel, name string) (string, bool, error) {
	if err := a.ensureNoSymlinks(rel); err != nil {
		return "", false, err
	}

	data, err := readOptional(a.path(rel))
	if err != nil {
		return "", false, err
	}

	if data == nil {
		return "", false, nil
	}

	var doc map[string]any
	if strings.HasSuffix(rel, ".toml") {
		err = toml.Unmarshal(data, &doc)
	} else {
		err = json.Unmarshal(data, &doc)
	}

	if err != nil {
		return "", false, fmt.Errorf("parse %s: %w", rel, err)
	}

	servers, _ := doc[mcpConfigKey(rel)].(map[string]any)
	raw, ok := servers[name].(map[string]any)
	if !ok {
		return "", false, nil
	}

	command, _ := raw["command"].(string)
	url, _ := raw["url"].(string)
	var args []string
	list, _ := raw["args"].([]any)
	for _, v := range list {
		arg, ok := v.(string)
		if !ok {
			return "", false, fmt.Errorf("%s: args of %s must be strings", rel, name)
		}

		args = append(args, arg)
	}

	hash, err := mcpEntryHash(command, args, url)
	return hash, true, err
}

// installVendor writes the verified tree of an archived mcp_server to its vendored directory.
func (a *app) installVendor(s *stagedEntry) error {
	if err := a.ensureNoSymlinks(s.vendorDir); err != nil {
		return err
	}

	dst := a.path(s.vendorDir)
	hash, err := dirHashTree(dst)
	if err == nil && hash == s.h1 {
		return nil
	}

	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	if err := os.RemoveAll(dst); err != nil {
		return err
	}

	return copyTree(s.root, dst)
}

// installMCP writes the vendored trees of archived servers, then merges every managed entry into its config file.
// Config files that a previous apply wrote but the current project no longer names are rewritten too, so their
// managed entries are removed.
func (a *app) installMCP(staged []*stagedEntry, prev *lockFile) error {
	for _, s := range staged {
		if s.kind != kindMCP || s.image {
			continue
		}

		if err := a.installVendor(s); err != nil {
			return fmt.Errorf("%s: install to %s: %w", s.source, s.vendorDir, err)
		}
	}

	desired := map[string][]mcp.ManagedServer{}
	for _, s := range staged {
		if s.kind != kindMCP {
			continue
		}

		for _, t := range s.targets {
			desired[t.path] = append(desired[t.path], mcp.ManagedServer{Name: s.managed, Launch: s.launch})
		}
	}

	paths := map[string]bool{}
	for rel := range desired {
		paths[rel] = true
	}

	for _, e := range prev.MCPServers {
		for _, in := range e.Installed {
			if in.Target != targetVendor {
				paths[filepath.Clean(in.Path)] = true
			}
		}
	}

	rels := make([]string, 0, len(paths))
	for rel := range paths {
		rels = append(rels, rel)
	}

	sort.Strings(rels)
	for _, rel := range rels {
		if err := a.ensureNoSymlinks(rel); err != nil {
			return err
		}

		existing, err := readOptional(a.path(rel))
		if err != nil {
			return err
		}

		if existing == nil && len(desired[rel]) == 0 {
			continue
		}

		out, err := renderMCPConfig(rel, existing, desired[rel])
		if err != nil {
			return fmt.Errorf("render %s: %w", rel, err)
		}

		if bytes.Equal(out, existing) {
			continue
		}

		if err := os.MkdirAll(filepath.Dir(a.path(rel)), 0o755); err != nil {
			return err
		}

		if err := writeFileNoFollow(a.path(rel), out, 0o644); err != nil {
			return err
		}
	}

	return nil
}

// mcpLockEntry records one applied mcp_server. An archived server records its archive hashes, signing key, and
// vendored tree. An image records only its pinned reference and digest.
func (a *app) mcpLockEntry(s *stagedEntry) (lockEntry, error) {
	le := lockEntry{Source: s.source, Version: s.version, Constraints: s.constraint}
	if s.image {
		le.OCIDigest = s.ociDigest
		le.OCIReference = s.ociReference
	} else {
		le.SigningKey = s.pinnedKey
		le.Signature = s.signature
		le.Hashes = []string{s.h1, s.zh}
		sort.Strings(le.Hashes)
		le.Installed = append(le.Installed, lockInstalled{Target: targetVendor, Path: s.vendorDir, Hash: s.h1})
	}

	for _, t := range s.targets {
		hash, found, err := a.mcpConfigHash(t.path, s.managed)
		if err != nil {
			return lockEntry{}, err
		}

		if !found {
			return lockEntry{}, fmt.Errorf("%s has no managed entry %s", t.path, s.managed)
		}

		le.Installed = append(le.Installed, lockInstalled{Target: t.label, Path: t.path, Hash: hash})
	}

	return le, nil
}

// lockedTarget returns the installed record with the given target label.
func lockedTarget(e lockEntry, label string) (lockInstalled, bool) {
	for _, in := range e.Installed {
		if in.Target == label {
			return in, true
		}
	}

	return lockInstalled{}, false
}

// verifyMCP checks one locked mcp_server. An archived server's vendored tree must match its h1 hash, and the
// descriptor it holds must render the same managed entry in every config file. An image's managed entries must match
// the locked digest. It returns the number of checked targets and any failures.
func (a *app) verifyMCP(e lockEntry) (int, []string) {
	src, err := parseSource(e.Source)
	if err != nil {
		return 0, []string{fmt.Sprintf("%s: %v", e.Source, err)}
	}

	managed, err := mcpManagedName(src)
	if err != nil {
		return 0, []string{fmt.Sprintf("%s: %v", e.Source, err)}
	}

	checked := 0
	var launch mcp.LaunchDescriptor
	if e.OCIReference != "" {
		launch, err = imageLaunch(e.OCIReference, e.OCIDigest)
	} else {
		launch, checked, err = a.verifyVendor(e)
	}

	if err != nil {
		return checked, []string{fmt.Sprintf("%s: %v", e.Source, err)}
	}

	expected, err := expectedMCPHash(launch)
	if err != nil {
		return checked, []string{fmt.Sprintf("%s: %v", e.Source, err)}
	}

	var failures []string
	for _, t := range e.Installed {
		if t.Target == targetVendor {
			continue
		}

		checked++
		if !safeInstallPath(t.Path) {
			failures = append(failures, fmt.Sprintf("%s: unsafe path %q in lock file", e.Source, t.Path))
			continue
		}

		cur, found, err := a.mcpConfigHash(t.Path, managed)
		switch {
		case err != nil:
			failures = append(failures, fmt.Sprintf("%s: %s: %v", e.Source, t.Path, err))
		case !found:
			failures = append(failures, fmt.Sprintf("%s: %s has no managed entry %s", e.Source, t.Path, managed))
		case cur != expected || cur != t.Hash:
			failures = append(failures, fmt.Sprintf("%s: managed entry %s in %s has been modified", e.Source, managed, t.Path))
		}
	}

	return checked, failures
}

// verifyVendor checks the vendored tree of an archived mcp_server and returns the launch its descriptor defines.
func (a *app) verifyVendor(e lockEntry) (mcp.LaunchDescriptor, int, error) {
	vendor, ok := lockedTarget(e, targetVendor)
	if !ok {
		return mcp.LaunchDescriptor{}, 0, errors.New("lock file records no vendored tree")
	}

	if !safeInstallPath(vendor.Path) {
		return mcp.LaunchDescriptor{}, 1, fmt.Errorf("unsafe path %q in lock file", vendor.Path)
	}

	hash, err := a.installedHash(kindSkill, vendor.Path)
	switch {
	case err != nil:
		return mcp.LaunchDescriptor{}, 1, fmt.Errorf("%s is missing or unreadable", vendor.Path)
	case hash != vendor.Hash:
		return mcp.LaunchDescriptor{}, 1, fmt.Errorf("%s has been modified", vendor.Path)
	}

	data, err := os.ReadFile(a.path(filepath.Join(vendor.Path, mcp.LaunchDescriptorFile)))
	if err != nil {
		return mcp.LaunchDescriptor{}, 1, fmt.Errorf("%s is missing or unreadable", mcp.LaunchDescriptorFile)
	}

	desc, err := mcp.ParseLaunchDescriptor(data)
	if err != nil {
		return mcp.LaunchDescriptor{}, 1, err
	}

	launch := vendorLaunch(desc, vendor.Path)
	if err := launch.Validate(); err != nil {
		return mcp.LaunchDescriptor{}, 1, err
	}

	return launch, 1, nil
}

// planVendor compares the vendored tree of an archived mcp_server with the staged archive and the lock file.
func (a *app) planVendor(s *stagedEntry, locked string) (string, error) {
	if err := a.ensureNoSymlinks(s.vendorDir); err != nil {
		return "", err
	}

	cur, err := a.installedHash(kindSkill, s.vendorDir)
	if errors.Is(err, os.ErrNotExist) {
		return planAdd, nil
	}

	if err != nil {
		return "", err
	}

	switch cur {
	case s.h1:
		return planSame, nil
	case locked:
		return planChange, nil
	}

	return planOverwrite, nil
}

// planMCPTarget compares one managed entry in a client config file with the launch the project would render.
func (a *app) planMCPTarget(s *stagedEntry, t installTarget, locked string) (string, error) {
	expected, err := expectedMCPHash(s.launch)
	if err != nil {
		return "", err
	}

	cur, found, err := a.mcpConfigHash(t.path, s.managed)
	switch {
	case err != nil:
		return "", err
	case !found:
		return planAdd, nil
	case cur == expected:
		return planSame, nil
	case cur == locked:
		return planChange, nil
	}

	return planOverwrite, nil
}
