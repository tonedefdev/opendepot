package agentassembly

import (
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2/gohcl"
	"github.com/hashicorp/hcl/v2/hclparse"
)

// hclFile is the opendepot.hcl schema that ParseHCL reads. It lists every attribute and block that the CLI reads, so a
// file that the CLI accepts parses here too. Unknown blocks and attributes are rejected.
type hclFile struct {
	Opendepot  *hclOpendepot `hcl:"opendepot,block"`
	Skills     []hclSkill    `hcl:"agent_skill,block"`
	Agents     []hclAgent    `hcl:"agent,block"`
	MCPServers []hclMCP      `hcl:"mcp_server,block"`
	Hooks      []hclHook     `hcl:"hook,block"`
}

type hclOpendepot struct {
	Targets  []string `hcl:"targets,optional"`
	Registry *string  `hcl:"registry,optional"`
}

type hclSkill struct {
	Name       string  `hcl:"name,label"`
	Source     string  `hcl:"source"`
	Version    string  `hcl:"version"`
	Scope      *string `hcl:"scope,optional"`
	SigningKey *string `hcl:"signing_key,optional"`
	Path       *string `hcl:"path,optional"`
}

type hclAgent struct {
	Name       string         `hcl:"name,label"`
	Source     string         `hcl:"source"`
	Version    string         `hcl:"version"`
	Scope      *string        `hcl:"scope,optional"`
	SigningKey *string        `hcl:"signing_key,optional"`
	Path       *string        `hcl:"path,optional"`
	Entry      bool           `hcl:"entry,optional"`
	Uses       []string       `hcl:"uses,optional"`
	Delegates  []hclDelegates `hcl:"delegates,block"`
	Retry      []hclRetry     `hcl:"retry,block"`
	Calls      []hclCalls     `hcl:"calls,block"`
}

type hclDelegates struct {
	Name    string   `hcl:"name,label"`
	Mode    string   `hcl:"mode"`
	Context string   `hcl:"context"`
	Outputs []string `hcl:"outputs,optional"`
	Group   string   `hcl:"group,optional"`
}

type hclRetry struct {
	Name          string `hcl:"name,label"`
	MaxIterations int    `hcl:"max_iterations"`
	Until         string `hcl:"until"`
}

type hclCalls struct {
	Name  string   `hcl:"name,label"`
	Tools []string `hcl:"tools,optional"`
}

type hclMCP struct {
	Name         string   `hcl:"name,label"`
	ID           *string  `hcl:"id,optional"`
	Version      string   `hcl:"version"`
	Scope        *string  `hcl:"scope,optional"`
	Destinations []string `hcl:"destinations"`
}

type hclHook struct {
	Harness string `hcl:"harness,label"`
}

// ParseHCL reads opendepot.hcl into the agent assembly that RenderHCL writes. It returns the agents, skills, and MCP
// servers of the file, with Document.Target set to the first target of the opendepot block. Node labels and link
// decisions are empty, and each link has the ID from CanonicalLinkID. The digest of the result equals the digest of
// the document that was exported, whatever labels, decisions, or link IDs that document carried. ParseHCL does not
// validate the graph, so the caller runs ValidateExport before it routes or applies the graph.
func ParseHCL(src []byte) (Document, error) {
	file, diags := hclparse.NewParser().ParseHCL(src, "opendepot.hcl")
	if diags.HasErrors() {
		return Document{}, structural("parse opendepot.hcl: %s", diags.Error())
	}

	var cfg hclFile
	if diags := gohcl.DecodeBody(file.Body, nil, &cfg); diags.HasErrors() {
		return Document{}, structural("decode opendepot.hcl: %s", diags.Error())
	}

	if cfg.Opendepot == nil {
		return Document{}, structural("opendepot.hcl needs an opendepot block")
	}

	if len(cfg.Opendepot.Targets) == 0 {
		return Document{}, structural("the opendepot block needs at least one target")
	}

	doc := Document{Target: cfg.Opendepot.Targets[0]}
	nodes := map[string]bool{}
	links := map[string]bool{}

	for _, s := range cfg.Skills {
		ref, err := parseSourceRef(s.Name, s.Source)

		if err != nil {
			return Document{}, err
		}

		ref.Version = s.Version

		if err := addNode(&doc, nodes, Node{ID: s.Name, Kind: KindSkill, Ref: ref}); err != nil {
			return Document{}, err
		}
	}

	for _, a := range cfg.Agents {
		ref, err := parseSourceRef(a.Name, a.Source)

		if err != nil {
			return Document{}, err
		}

		ref.Version = a.Version

		if err := addNode(&doc, nodes, Node{ID: a.Name, Kind: KindAgent, Ref: ref, Entry: a.Entry}); err != nil {
			return Document{}, err
		}

		if err := addAgentLinks(&doc, links, a); err != nil {
			return Document{}, err
		}
	}

	for _, m := range cfg.MCPServers {
		ref, err := parseMCPLabel(m.Name)

		if err != nil {
			return Document{}, err
		}

		ref.Version = m.Version

		id := ref.Name

		if m.ID != nil {
			id = *m.ID
		}

		if err := addNode(&doc, nodes, Node{ID: id, Kind: KindMCPServer, Ref: ref}); err != nil {
			return Document{}, err
		}
	}

	deriveEntry(&doc)

	return doc, nil
}

// parseSourceRef reads the namespace and name from a source of registryHost/namespace/name. The registry host is not
// part of the graph.
func parseSourceRef(id, source string) (Ref, error) {
	parts := strings.Split(source, "/")

	if len(parts) < 3 || slices.Contains(parts, "") {
		return Ref{}, structural("node %q source %q must be <registry>/<namespace>/<name>", id, source)
	}

	return Ref{Namespace: parts[len(parts)-2], Name: parts[len(parts)-1]}, nil
}

// parseMCPLabel reads the namespace and name from an mcp_server label of namespace/name.
func parseMCPLabel(label string) (Ref, error) {
	namespace, name, ok := strings.Cut(label, "/")

	if !ok || namespace == "" || name == "" || strings.Contains(name, "/") {
		return Ref{}, structural("mcp_server label %q must be namespace/name", label)
	}

	return Ref{Namespace: namespace, Name: name}, nil
}

func addNode(doc *Document, seen map[string]bool, n Node) error {
	if seen[n.ID] {
		return structural("node id %q is duplicated", n.ID)
	}

	seen[n.ID] = true
	doc.Nodes = append(doc.Nodes, n)

	return nil
}

// addAgentLinks adds the uses, delegates, retry, and calls links that are written inside an agent block.
func addAgentLinks(doc *Document, seen map[string]bool, a hclAgent) error {
	for _, skill := range a.Uses {
		if err := addLink(doc, seen, Link{From: a.Name, To: skill, Type: LinkUses}); err != nil {
			return err
		}
	}

	for _, d := range a.Delegates {
		err := addLink(doc, seen, Link{From: a.Name, To: d.Name, Type: LinkDelegates,
			Mode: d.Mode, Context: d.Context, Outputs: d.Outputs, Group: d.Group})

		if err != nil {
			return err
		}
	}

	for _, r := range a.Retry {
		err := addLink(doc, seen, Link{From: a.Name, To: r.Name, Type: LinkRetry,
			MaxIterations: r.MaxIterations, Until: r.Until})

		if err != nil {
			return err
		}
	}

	for _, c := range a.Calls {
		if err := addLink(doc, seen, Link{From: a.Name, To: c.Name, Type: LinkCalls, Tools: c.Tools}); err != nil {
			return err
		}
	}

	return nil
}

// addLink gives the link its canonical ID and appends it. A second link of the same type between the same two nodes
// is an error, because the canonical ID would not be unique.
func addLink(doc *Document, seen map[string]bool, l Link) error {
	l.ID = CanonicalLinkID(l)

	if seen[l.ID] {
		return structural("%s link from %q to %q is declared more than once", l.Type, l.From, l.To)
	}

	seen[l.ID] = true
	doc.Links = append(doc.Links, l)

	return nil
}

// deriveEntry marks the one agent with no incoming delegates link as the entry, when no agent declares entry = true.
// When the file has several such agents, the flags stay unset, and ValidateExport reports the entry count.
func deriveEntry(doc *Document) {
	for _, n := range doc.Nodes {
		if n.Entry {
			return
		}
	}

	delegated := map[string]bool{}
	for _, l := range doc.Links {
		if l.Type == LinkDelegates {
			delegated[l.To] = true
		}
	}

	roots := 0
	root := 0

	for i, n := range doc.Nodes {
		if n.Kind == KindAgent && !delegated[n.ID] {
			roots++
			root = i
		}
	}

	if roots == 1 {
		doc.Nodes[root].Entry = true
	}
}
