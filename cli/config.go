package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/hashicorp/go-version"
	"github.com/hashicorp/hcl/v2/gohcl"
	"github.com/hashicorp/hcl/v2/hclparse"
)

const configFileName = "opendepot.hcl"

var (
	fingerprintPattern = regexp.MustCompile(`^[0-9A-F]{40}$`)
	nodeIDPattern      = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)
	validTargets       = map[string]bool{targetCopilot: true, targetClaude: true, targetCodex: true, targetGrok: true, targetAntigravity: true, targetAgentsMD: true}
)

type entryKind string

const (
	kindSkill entryKind = "agent_skill"
	kindAgent entryKind = "agent"
	kindMCP   entryKind = "mcp_server"
)

func (k entryKind) plural() string {
	switch k {
	case kindSkill:
		return "skills"
	case kindMCP:
		return "mcpservers"
	}

	return "agents"
}

func (k entryKind) singular() string {
	switch k {
	case kindSkill:
		return "skill"
	case kindMCP:
		return "mcpserver"
	}

	return "agent"
}

type configFile struct {
	Opendepot  *opendepotBlock `hcl:"opendepot,block"`
	Skills     []entryBlock    `hcl:"agent_skill,block"`
	Agents     []agentBlock    `hcl:"agent,block"`
	MCPServers []mcpBlock      `hcl:"mcp_server,block"`
	Hooks      []hookBlock     `hcl:"hook,block"`
}

type opendepotBlock struct {
	Targets  []string `hcl:"targets,optional"`
	Registry *string  `hcl:"registry,optional"`
}

type entryBlock struct {
	Name       string  `hcl:"name,label"`
	Source     string  `hcl:"source"`
	Version    string  `hcl:"version"`
	Scope      string  `hcl:"scope,optional"`
	SigningKey *string `hcl:"signing_key,optional"`
	Path       *string `hcl:"path,optional"`
}

// agentBlock is an opendepot.hcl agent block. It installs like an entryBlock and also carries the agent's inline
// workflow: the entry flag, the skills it uses, and the delegates, retry, and calls links it declares.
type agentBlock struct {
	Name       string           `hcl:"name,label"`
	Source     string           `hcl:"source"`
	Version    string           `hcl:"version"`
	Scope      string           `hcl:"scope,optional"`
	SigningKey *string          `hcl:"signing_key,optional"`
	Path       *string          `hcl:"path,optional"`
	Entry      bool             `hcl:"entry,optional"`
	Uses       []string         `hcl:"uses,optional"`
	Delegates  []delegatesBlock `hcl:"delegates,block"`
	Retry      []retryBlock     `hcl:"retry,block"`
	Calls      []callsBlock     `hcl:"calls,block"`
}

// delegatesBlock is a delegates link inside an agent block. Its label is the target agent.
type delegatesBlock struct {
	Name    string   `hcl:"name,label"`
	Mode    string   `hcl:"mode"`
	Context string   `hcl:"context"`
	Outputs []string `hcl:"outputs,optional"`
	Group   string   `hcl:"group,optional"`
}

// retryBlock is a retry link inside an agent block. Its label is the target agent.
type retryBlock struct {
	Name          string `hcl:"name,label"`
	MaxIterations int    `hcl:"max_iterations"`
	Until         string `hcl:"until"`
}

// callsBlock is a calls link inside an agent block. Its label is the target mcp_server node ID.
type callsBlock struct {
	Name  string   `hcl:"name,label"`
	Tools []string `hcl:"tools,optional"`
}

// mcpBlock is an opendepot.hcl mcp_server block. Its label is namespace/name, and the registry host comes from the
// project. The optional id is the node ID that the workflow's calls links name, and it defaults to the name.
type mcpBlock struct {
	Name         string   `hcl:"name,label"`
	ID           *string  `hcl:"id,optional"`
	Version      string   `hcl:"version"`
	Scope        string   `hcl:"scope,optional"`
	Destinations []string `hcl:"destinations"`
}

// hookBlock is an opendepot.hcl hook block. Its label is the harness that reads the hook. The hook reads the
// workflow from opendepot.hcl itself, so the block takes no attributes.
type hookBlock struct {
	Harness string `hcl:"harness,label"`
}

// entry is a validated opendepot.hcl agent_skill, agent, or mcp_server block.
type entry struct {
	kind       entryKind
	name       string
	source     string
	constraint string
	signingKey string
	scope      string
	path       string
	managed    string
	mcpTargets []installTarget
}

// project is the validated contents of opendepot.hcl.
type project struct {
	targets    []string
	registry   string
	entries    []entry
	mcpServers []entry
	hooks      []hookEntry
}

// hookEntry is a validated opendepot.hcl hook block. The harness is the one whose hook reads the workflow from
// opendepot.hcl.
type hookEntry struct {
	harness string
}

func loadConfig(path string) (*project, error) {
	raw, err := readBoundedAssemblyFile(path)
	if err != nil {
		return nil, err
	}

	parser := hclparse.NewParser()
	file, diags := parser.ParseHCL(raw, path)
	if diags.HasErrors() {
		return nil, fmt.Errorf("parse %s: %s", path, diags.Error())
	}

	var cfg configFile
	diags = gohcl.DecodeBody(file.Body, nil, &cfg)
	if diags.HasErrors() {
		return nil, fmt.Errorf("decode %s: %s", path, diags.Error())
	}

	proj := &project{}
	if cfg.Opendepot != nil {
		for _, t := range cfg.Opendepot.Targets {
			if !validTargets[t] {
				return nil, fmt.Errorf("%s: unknown target %q; must be copilot, claude, codex, grok, antigravity, or agents-md", path, t)
			}
		}

		proj.targets = cfg.Opendepot.Targets

		if cfg.Opendepot.Registry != nil {
			host, err := validateRegistryHost(*cfg.Opendepot.Registry)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}

			proj.registry = host
		}
	}

	seenNames := map[string]bool{}
	seenSources := map[string]bool{}
	add := func(kind entryKind, blocks []entryBlock) error {
		for _, b := range blocks {
			e, err := newEntry(kind, b)
			if err != nil {
				return fmt.Errorf("%s %q: %w", kind, b.Name, err)
			}

			if seenNames[b.Name] {
				return fmt.Errorf("duplicate block name %q", b.Name)
			}

			if seenSources[e.source] {
				return fmt.Errorf("duplicate source %q", e.source)
			}

			seenNames[b.Name] = true
			seenSources[e.source] = true
			proj.entries = append(proj.entries, e)
		}

		return nil
	}

	if err := add(kindSkill, cfg.Skills); err != nil {
		return nil, err
	}

	agents := make([]entryBlock, 0, len(cfg.Agents))
	for _, a := range cfg.Agents {
		agents = append(agents, a.entryBlock())
	}

	if err := add(kindAgent, agents); err != nil {
		return nil, err
	}

	if len(cfg.MCPServers) > 0 {
		host := proj.registry
		if host == "" {
			resolved, err := resolveListRegistry("", proj)
			if err != nil {
				return nil, fmt.Errorf("%s: mcp_server blocks need a registry host: %w", path, err)
			}

			host = resolved
		}

		seenManaged := map[string]bool{}
		for _, b := range cfg.MCPServers {
			e, err := newMCPEntry(b, host)
			if err != nil {
				return nil, fmt.Errorf("%s %q: %w", kindMCP, b.Name, err)
			}

			if seenNames[b.Name] {
				return nil, fmt.Errorf("duplicate block name %q", b.Name)
			}

			if seenSources[e.source] {
				return nil, fmt.Errorf("duplicate source %q", e.source)
			}

			if seenManaged[e.managed] {
				return nil, fmt.Errorf("duplicate managed server name %q", e.managed)
			}

			seenNames[b.Name] = true
			seenSources[e.source] = true
			seenManaged[e.managed] = true
			proj.mcpServers = append(proj.mcpServers, e)
		}
	}

	seenHooks := map[string]bool{}
	for _, b := range cfg.Hooks {
		h, err := newHookEntry(b)
		if err != nil {
			return nil, fmt.Errorf("%s hook %q: %w", path, b.Harness, err)
		}

		if seenHooks[h.harness] {
			return nil, fmt.Errorf("%s: duplicate hook %q", path, b.Harness)
		}

		seenHooks[h.harness] = true
		proj.hooks = append(proj.hooks, h)
	}

	return proj, nil
}

// newHookEntry validates a hook block. The label must name a harness with a hook.
func newHookEntry(b hookBlock) (hookEntry, error) {
	if b.Harness == targetAgentsMD {
		return hookEntry{}, fmt.Errorf("agents-md has no hook")
	}

	if !hookHarnesses[b.Harness] {
		return hookEntry{}, fmt.Errorf("unknown hook harness %q; must be copilot, claude, codex, grok, or antigravity", b.Harness)
	}

	return hookEntry{harness: b.Harness}, nil
}

// entryBlock returns the install fields of an agent block. The workflow fields do not install anything.
func (b agentBlock) entryBlock() entryBlock {
	return entryBlock{Name: b.Name, Source: b.Source, Version: b.Version, Scope: b.Scope, SigningKey: b.SigningKey, Path: b.Path}
}

// loadOptionalProject returns the project at path, or nil when no opendepot.hcl exists.
func loadOptionalProject(path string) (*project, error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	return loadConfig(path)
}

// validateRegistryHost checks that host is a bare registry host. It uses the same
// host/namespace/name parsing as source addresses.
func validateRegistryHost(host string) (string, error) {
	if host == "" {
		return "", fmt.Errorf("registry host must not be empty")
	}

	if _, err := parseSource(host + "/namespace/name"); err != nil {
		return "", fmt.Errorf("registry %q must be a bare host name", host)
	}

	return host, nil
}

// resolveListRegistry picks the registry used by listing commands. The order is the explicit
// --registry value, the project default registry, then the single host shared by all project
// sources. proj may be nil when no opendepot.hcl exists. Ambiguous or missing hosts are errors.
func resolveListRegistry(explicit string, proj *project) (string, error) {
	if explicit != "" {
		return validateRegistryHost(explicit)
	}

	if proj == nil {
		return "", errNoRegistry
	}

	if proj.registry != "" {
		return proj.registry, nil
	}

	hosts := map[string]bool{}
	for _, e := range proj.entries {
		src, err := parseSource(e.source)
		if err != nil {
			return "", err
		}

		hosts[src.host] = true
	}

	switch len(hosts) {
	case 0:
		return "", errNoRegistry
	case 1:
		for host := range hosts {
			return host, nil
		}
	}

	names := make([]string, 0, len(hosts))
	for host := range hosts {
		names = append(names, host)
	}

	sort.Strings(names)

	return "", fmt.Errorf("project sources use multiple registry hosts (%s); pass --registry to choose one", strings.Join(names, ", "))
}

var errNoRegistry = errors.New("no registry could be determined: pass --registry, or set registry in the opendepot block of opendepot.hcl")

// Install scopes. A block's scope decides whether its files are written under the project or the user's home.
const (
	scopeProject = "project"
	scopeUser    = "user"
)

// hookHarnesses are the harness labels a hook block may name.
var hookHarnesses = map[string]bool{
	targetCopilot:     true,
	targetClaude:      true,
	targetCodex:       true,
	targetGrok:        true,
	targetAntigravity: true,
}

// projectCopilotDir is the project folder that holds Copilot skills and agents.
const projectCopilotDir = ".github"

// validateScope requires scope to be "project" or "user". The value has no default, so a missing scope is an error.
func validateScope(scope string) error {
	switch scope {
	case "":
		return fmt.Errorf(`scope is required; set scope = "project" or "user"`)
	case scopeProject, scopeUser:
		return nil
	default:
		return fmt.Errorf(`invalid scope %q; must be "project" or "user"`, scope)
	}
}

func newEntry(kind entryKind, b entryBlock) (entry, error) {
	if b.Name == "" {
		return entry{}, fmt.Errorf("block label must not be empty")
	}

	if _, err := parseSource(b.Source); err != nil {
		return entry{}, err
	}

	if _, err := version.NewConstraint(b.Version); err != nil {
		return entry{}, fmt.Errorf("invalid version constraint %q: %w", b.Version, err)
	}

	if err := validateScope(b.Scope); err != nil {
		return entry{}, err
	}

	e := entry{kind: kind, name: b.Name, source: b.Source, constraint: b.Version, scope: b.Scope}
	if b.SigningKey != nil {
		key := strings.ToUpper(strings.TrimSpace(*b.SigningKey))
		if !fingerprintPattern.MatchString(key) {
			return entry{}, fmt.Errorf("signing_key must be a 40-hex fingerprint")
		}

		e.signingKey = key
	}

	if b.Path != nil {
		p := filepath.Clean(*b.Path)
		if p == "." || !filepath.IsLocal(p) || p == agentsMDFile {
			return entry{}, fmt.Errorf("path %q must be a relative path inside the project", *b.Path)
		}

		if b.Scope == scopeUser {
			return entry{}, fmt.Errorf(`path %q is project-relative; a custom path requires scope = "project"`, *b.Path)
		}

		e.path = p
	}

	return e, nil
}

// newMCPEntry validates an mcp_server block. The source is host/namespace/name, and the managed client key is
// opendepot-<namespace>-<name>.
func newMCPEntry(b mcpBlock, host string) (entry, error) {
	if strings.Count(b.Name, "/") != 1 {
		return entry{}, fmt.Errorf("block label must be namespace/name")
	}

	if b.ID != nil && !nodeIDPattern.MatchString(*b.ID) {
		return entry{}, fmt.Errorf("id %q must match %s", *b.ID, nodeIDPattern.String())
	}

	src, err := parseSource(host + "/" + b.Name)
	if err != nil {
		return entry{}, err
	}

	if _, err := version.NewConstraint(b.Version); err != nil {
		return entry{}, fmt.Errorf("invalid version constraint %q: %w", b.Version, err)
	}

	if err := validateScope(b.Scope); err != nil {
		return entry{}, err
	}

	managed, err := mcpManagedName(src)
	if err != nil {
		return entry{}, err
	}

	if len(b.Destinations) == 0 {
		return entry{}, fmt.Errorf("destinations must not be empty")
	}

	var targets []installTarget
	seen := map[string]bool{}
	custom := 0
	for _, t := range b.Destinations {
		target, err := validMCPTarget(t)
		if err != nil {
			return entry{}, err
		}

		if b.Scope == scopeUser {
			if _, ok := mcpUserPaths[target.label]; !ok {
				return entry{}, fmt.Errorf(`destination %q has no user-level layout; scope = "user" supports only copilot, claude, and grok`, t)
			}
		}

		if seen[target.label] {
			return entry{}, fmt.Errorf("duplicate destination %q", t)
		}

		if target.label == targetCustom {
			custom++
		}

		seen[target.label] = true
		targets = append(targets, target)
	}

	if custom > 1 {
		return entry{}, fmt.Errorf("at most one custom path is allowed per mcp_server")
	}

	return entry{
		kind:       kindMCP,
		name:       src.name,
		source:     host + "/" + b.Name,
		constraint: b.Version,
		scope:      b.Scope,
		managed:    managed,
		mcpTargets: targets,
	}, nil
}

// validMCPTarget resolves one mcp_server target. The named targets map to project-level config files. A custom
// target is a relative .json or .toml path inside the project that is not one of the named files.
func validMCPTarget(t string) (installTarget, error) {
	if p, ok := mcpNamedPaths[t]; ok {
		return installTarget{label: t, path: p}, nil
	}

	clean := filepath.Clean(t)
	if !filepath.IsLocal(clean) || clean == "." || clean == agentsMDFile || clean == configFileName || clean == lockFileName {
		return installTarget{}, fmt.Errorf("destination %q must be copilot, claude, codex, grok, antigravity, or a relative .json or .toml path inside the project", t)
	}

	if !strings.HasSuffix(clean, ".json") && !strings.HasSuffix(clean, ".toml") {
		return installTarget{}, fmt.Errorf("destination %q must be copilot, claude, codex, grok, antigravity, or a relative .json or .toml path inside the project", t)
	}

	for _, p := range mcpNamedPaths {
		if p == clean {
			return installTarget{}, fmt.Errorf("destination %q is a named destination; use its name instead", t)
		}
	}

	return installTarget{label: targetCustom, path: clean}, nil
}

// installTarget is a resolved install destination. The label is recorded in the lock file.
type installTarget struct {
	label string
	path  string
}

// installTargets resolves where an entry is installed. A custom path replaces the default targets. The scope picks
// the layout: project scope writes under the project, and user scope writes under the home directory. Agent targets
// are filtered by entry format once the archive is staged. See agentTargetAccepts.
func (p *project) installTargets(e entry) ([]installTarget, error) {
	if e.kind == kindMCP {
		if e.scope != scopeUser {
			return e.mcpTargets, nil
		}

		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("resolve home directory for user scope: %w", err)
		}

		var targets []installTarget
		for _, t := range e.mcpTargets {
			targets = append(targets, installTarget{label: t.label, path: filepath.Join(home, mcpUserPaths[t.label])})
		}

		return targets, nil
	}

	if e.path != "" {
		return []installTarget{{label: targetCustom, path: e.path}}, nil
	}

	if e.scope != scopeProject && e.scope != scopeUser {
		return nil, fmt.Errorf("entry %s has invalid scope %q; must be \"project\" or \"user\"", e.name, e.scope)
	}

	base := ""
	if e.scope == scopeUser {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("resolve home directory for user scope: %w", err)
		}

		base = home
	}

	var targets []installTarget
	skippedAgentsMD := false
	for _, t := range p.targets {
		if t == targetAgentsMD {
			if e.scope == scopeProject {
				targets = append(targets, installTarget{label: t, path: agentsMDFile})
			} else {
				skippedAgentsMD = true
			}

			continue
		}

		if t == targetAntigravity && e.scope == scopeUser {
			return nil, fmt.Errorf("%s has no user-level layout; set scope = \"project\" for %s", t, e.name)
		}

		switch t {
		case targetCopilot, targetClaude:
			root := claudeHomeDir
			file := e.name + ".md"
			if t == targetCopilot {
				root = copilotHomeDir
				file = e.name + ".agent.md"
				if e.scope == scopeProject {
					root = projectCopilotDir
				}
			}

			if e.kind == kindSkill {
				targets = append(targets, installTarget{label: t, path: filepath.Join(base, root, "skills", e.name)})
			} else {
				targets = append(targets, installTarget{label: t, path: filepath.Join(base, root, "agents", file)})
			}
		case targetCodex:
			if e.kind == kindSkill {
				targets = append(targets, installTarget{label: t, path: filepath.Join(base, agentsHomeDir, "skills", e.name)})
			} else {
				targets = append(targets, installTarget{label: t, path: filepath.Join(base, codexHomeDir, "agents", e.name+".toml")})
			}
		case targetGrok:
			if e.kind == kindSkill {
				targets = append(targets, installTarget{label: t, path: filepath.Join(base, grokProjectDir, "skills", e.name)})
			} else {
				targets = append(targets, installTarget{label: t, path: filepath.Join(base, grokProjectDir, "agents", e.name+".md")})
			}
		case targetAntigravity:
			if e.kind == kindSkill {
				targets = append(targets, installTarget{label: t, path: filepath.Join(agentsHomeDir, "skills", e.name)})
			} else {
				targets = append(targets, installTarget{label: t, path: filepath.Join(agentsHomeDir, "agents", e.name+".md")})
			}
		}
	}

	if len(targets) == 0 && !skippedAgentsMD {
		return nil, fmt.Errorf("no install targets for %s at scope %q: set targets in the opendepot block or a path on the entry", e.name, e.scope)
	}

	return targets, nil
}
