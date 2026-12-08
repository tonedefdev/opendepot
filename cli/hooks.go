package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/tonedefdev/opendepot/pkg/agentassembly"
)

// hookOwnedPrefix starts the command of every hook handler that OpenDepot writes. A hook handler with any other
// command belongs to the user and is kept as written.
const hookOwnedPrefix = "opendepot assembly route"

// hookArgPattern limits the values written into a handler command. The harness runs that command through a shell.
var hookArgPattern = regexp.MustCompile(`^[A-Za-z0-9._/:-]+$`)

// hookWriter describes how one harness reads its project hook file. merge returns the file content with the owned
// handlers replaced by commands, or nil when the file should not exist.
type hookWriter struct {
	path   string
	format string
	notice string
	// runDir is the directory, relative to the project root, that the harness runs the hook from. An empty runDir
	// means the project root, and the assembly path is written as given.
	runDir string
	merge  func(existing []byte, commands []string) ([]byte, error)
}

// hookWriters maps each harness that has a verified hook writer to that writer. A hook block for any other harness
// fails at apply.
var hookWriters = map[string]hookWriter{
	targetCopilot:     copilotHookWriter,
	targetClaude:      claudeHookWriter,
	targetCodex:       codexHookWriter,
	targetGrok:        grokHookWriter,
	targetAntigravity: antigravityHookWriter,
}

// routeCommand returns the assembly route handler command that every gated tool shares. The command names no caller
// and no target. The route reads both from the harness payload on stdin, and it falls back to the root when the
// payload has no agent identity. The workflow is parsed from opendepot.hcl in memory, and the digest of that workflow
// is recorded in the command, so an edited opendepot.hcl denies with digest_mismatch until apply runs again. The
// assembly is read from the project root, and the command names it as the hook sees it from runDir.
func (a *app) routeCommand(assembly, format, runDir string) (string, error) {
	if err := a.ensureNoSymlinks(assembly); err != nil {
		return "", err
	}

	raw, err := readBoundedAssemblyFile(a.path(assembly))
	if err != nil {
		return "", fmt.Errorf("read assembly %s: %w", assembly, err)
	}

	doc, err := agentassembly.ParseHCL(raw)
	if err != nil {
		return "", fmt.Errorf("parse assembly %s: %w", assembly, err)
	}

	diags, err := agentassembly.ValidateExport(doc, agentassembly.Options{})
	if err != nil {
		return "", fmt.Errorf("assembly %s: %w", assembly, err)
	}

	if agentassembly.HasErrors(diags) {
		return "", fmt.Errorf("assembly %s: workflow has validation errors", assembly)
	}

	digest, err := agentassembly.Digest(doc)
	if err != nil {
		return "", fmt.Errorf("assembly %s: %w", assembly, err)
	}

	root, err := hookRoot(doc)
	if err != nil {
		return "", fmt.Errorf("assembly %s: %w", assembly, err)
	}

	hookAssembly, err := hookAssemblyPath(runDir, assembly)
	if err != nil {
		return "", fmt.Errorf("assembly %s: %w", assembly, err)
	}

	for _, v := range []string{hookAssembly, digest, root} {
		if !hookArgPattern.MatchString(v) {
			return "", fmt.Errorf("assembly %s: value %q cannot be used in a hook command", assembly, v)
		}
	}

	return fmt.Sprintf("%s --assembly %s --digest %s --root %s --format %s",
		hookOwnedPrefix, hookAssembly, digest, root, format), nil
}

// hookAssemblyPath returns the project-relative assembly path as seen from runDir, the directory the harness runs the
// hook from. An empty runDir or an absolute assembly path is returned unchanged.
func hookAssemblyPath(runDir, assembly string) (string, error) {
	if runDir == "" || filepath.IsAbs(assembly) {
		return assembly, nil
	}

	rel, err := filepath.Rel(runDir, assembly)
	if err != nil {
		return "", err
	}

	return filepath.ToSlash(rel), nil
}

// hookRoot returns the entry agent: the single agent with no incoming delegates link. Retry links are back-edges,
// not entry points. Any other count is an error, because the route would have no caller for a payload that carries no agent identity.
func hookRoot(g agentassembly.Document) (string, error) {
	called := map[string]bool{}
	for _, l := range g.Links {
		if l.Type == agentassembly.LinkDelegates {
			called[l.To] = true
		}
	}

	var roots []string
	for _, n := range g.Nodes {
		if n.Kind == agentassembly.KindAgent && !called[n.ID] {
			roots = append(roots, n.ID)
		}
	}

	if len(roots) != 1 {
		return "", fmt.Errorf("found %d agents with no incoming delegates link, want exactly 1 root agent", len(roots))
	}

	return roots[0], nil
}

// isOwnedHook reports whether a hook handler is one that OpenDepot wrote.
func isOwnedHook(h any) bool {
	m, ok := h.(map[string]any)
	if !ok {
		return false
	}

	for _, key := range []string{"command", "bash", "powershell"} {
		if s, ok := m[key].(string); ok && strings.HasPrefix(s, hookOwnedPrefix) {
			return true
		}
	}

	return false
}

// parseHookJSON decodes a hook file. An empty file is an empty object. A file that does not parse is an error, and
// OpenDepot never overwrites it.
func parseHookJSON(path string, existing []byte) (map[string]any, error) {
	if len(bytes.TrimSpace(existing)) == 0 {
		return map[string]any{}, nil
	}

	invalid := fmt.Errorf("%s is not valid JSON; fix or remove it, OpenDepot will not overwrite it", path)
	dec := json.NewDecoder(bytes.NewReader(existing))
	dec.UseNumber()

	var root map[string]any
	if err := dec.Decode(&root); err != nil {
		return nil, invalid
	}

	if _, err := dec.Token(); err != io.EOF {
		return nil, invalid
	}

	if root == nil {
		root = map[string]any{}
	}

	return root, nil
}

// renderHookJSON encodes a merged hook file. Nothing is written when the file did not exist and nothing is left to
// keep.
func renderHookJSON(root map[string]any, existing []byte) ([]byte, error) {
	if len(root) == 0 && len(bytes.TrimSpace(existing)) == 0 {
		return nil, nil
	}

	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, err
	}

	return append(out, '\n'), nil
}

// hookObject returns the hooks object of a hook file. A missing object is an empty one.
func hookObject(root map[string]any, path string) (map[string]any, error) {
	v, ok := root["hooks"]
	if !ok {
		return map[string]any{}, nil
	}

	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: hooks must be an object; fix or remove it, OpenDepot will not overwrite it", path)
	}

	return m, nil
}

// hookArray returns the array under key. A missing key is an empty array.
func hookArray(obj map[string]any, key, path string) ([]any, error) {
	v, ok := obj[key]
	if !ok {
		return nil, nil
	}

	arr, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("%s: %s must be an array; fix or remove it, OpenDepot will not overwrite it", path, key)
	}

	return arr, nil
}

// mergeMatcherHooks merges the handlers into the matcher groups under hooks.PreToolUse. Owned handlers are removed
// from every group, groups emptied by that removal are dropped, and foreign groups are kept as written. The commands
// go into one new group with the matcher.
func mergeMatcherHooks(path, matcher string, existing []byte, commands []string) ([]byte, error) {
	root, err := parseHookJSON(path, existing)
	if err != nil {
		return nil, err
	}

	hooks, err := hookObject(root, path)
	if err != nil {
		return nil, err
	}

	groups, err := hookArray(hooks, "PreToolUse", path)
	if err != nil {
		return nil, err
	}

	var kept []any
	for _, g := range groups {
		group, ok := g.(map[string]any)
		if !ok {
			kept = append(kept, g)
			continue
		}

		inner, err := hookArray(group, "hooks", path)
		if err != nil {
			return nil, err
		}

		var foreign []any
		for _, h := range inner {
			if !isOwnedHook(h) {
				foreign = append(foreign, h)
			}
		}

		if len(foreign) == 0 && len(inner) > 0 {
			continue
		}

		if len(foreign) < len(inner) {
			group["hooks"] = foreign
		}

		kept = append(kept, group)
	}

	if len(commands) > 0 {
		handlers := make([]any, 0, len(commands))
		for _, c := range commands {
			handlers = append(handlers, map[string]any{"type": "command", "command": c})
		}

		kept = append(kept, map[string]any{"matcher": matcher, "hooks": handlers})
	}

	if len(kept) == 0 {
		delete(hooks, "PreToolUse")
	} else {
		hooks["PreToolUse"] = kept
	}

	if len(hooks) == 0 {
		delete(root, "hooks")
	} else {
		root["hooks"] = hooks
	}

	return renderHookJSON(root, existing)
}
