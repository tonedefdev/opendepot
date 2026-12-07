package agentassembly

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// pinnedVersion matches an exact semantic version. A constraint such as "~> 1.2" does not match.
var pinnedVersion = regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`)

var hclBlockTypes = map[string]string{
	KindAgent:     "agent",
	KindSkill:     "agent_skill",
	KindMCPServer: "mcp_server",
}

// RenderHCL returns the pinned opendepot.hcl for the document. It writes an opendepot block with the registry and the
// one target, and one block for each node. Each agent and agent_skill block is labeled by node ID and has a source of
// registryHost/namespace/name. An agent block also carries its workflow inline: entry = true on the entry agent, uses
// for its agent_skill links, and delegates, retry, and calls blocks for its other links. Each mcp_server block is
// labeled namespace/name, with destinations set to the target. It carries an id only when its node ID differs from its
// name. Two mcp_server nodes with the same namespace/name are an error, because the label must be unique.
// Every block has scope = "project". Each version must be an exact version. RenderHCL does not resolve constraints, so
// the export step must pin them first. For agents-md, mcp_server nodes and calls links are not exported, and a comment
// says so. For every other target, the last block is a bare hook block. It refuses a document with validation errors,
// and a document with any placeholder node.
func RenderHCL(doc Document, target, registryHost string) ([]byte, error) {
	if target == "" {
		target = doc.Target
	}

	if !slices.Contains(validTargets, target) {
		return nil, fmt.Errorf("agentassembly: unknown export target %q", target)
	}

	if registryHost == "" {
		return nil, errors.New("agentassembly: registry host is required")
	}

	if err := exportGate(doc); err != nil {
		return nil, err
	}

	g := newGraph(doc)

	var b strings.Builder
	fmt.Fprintf(&b, "opendepot {\n  registry = %s\n  targets  = [%s]\n}\n", hclQuote(registryHost), hclQuote(target))
	mcpLabels := map[string]bool{}
	for _, id := range g.ids {
		n := g.nodes[id]
		if !pinnedVersion.MatchString(n.Ref.Version) {
			return nil, fmt.Errorf("agentassembly: node %q version %q is not pinned to an exact version", id, n.Ref.Version)
		}

		if n.Kind == KindMCPServer {
			if target == TargetAgentsMD {
				fmt.Fprintf(&b, "\n# mcp_server %s is not exported for agents-md, which has no MCP destination.\n",
					n.Ref.Namespace+"/"+n.Ref.Name)

				continue
			}

			label := n.Ref.Namespace + "/" + n.Ref.Name
			if mcpLabels[label] {
				return nil, fmt.Errorf("agentassembly: mcp_server label %q is used by more than one node; namespace/name must be unique", label)
			}

			mcpLabels[label] = true
			blk := hclBlock{kind: hclBlockTypes[KindMCPServer], label: hclQuote(label)}

			if n.ID != n.Ref.Name {
				blk.attrs = append(blk.attrs, hclAttr{"id", hclQuote(n.ID)})
			}

			blk.attrs = append(blk.attrs,
				hclAttr{"version", hclQuote(n.Ref.Version)},
				hclAttr{"scope", hclQuote("project")},
				hclAttr{"destinations", hclList([]string{target})},
			)
			b.WriteString("\n")
			blk.write(&b, "")

			continue
		}

		blk := hclBlock{
			kind:  hclBlockTypes[n.Kind],
			label: hclQuote(id),
			attrs: []hclAttr{
				{"source", hclQuote(registryHost + "/" + n.Ref.Namespace + "/" + n.Ref.Name)},
				{"version", hclQuote(n.Ref.Version)},
				{"scope", hclQuote("project")},
			},
		}

		if n.Kind == KindAgent {
			if n.Entry {
				blk.attrs = append(blk.attrs, hclAttr{"entry", "true"})
			}

			uses, children := agentWorkflow(g, id, target)

			if len(uses) > 0 {
				blk.attrs = append(blk.attrs, hclAttr{"uses", hclList(uses)})
			}

			blk.children = children
		}

		b.WriteString("\n")
		blk.write(&b, "")
	}

	if target != TargetAgentsMD {
		b.WriteString("\n")
		hclBlock{kind: "hook", label: hclQuote(target)}.write(&b, "")
	}

	return []byte(b.String()), nil
}

// hclBlock is one block of opendepot.hcl. Its attributes are aligned on the longest key. Its child blocks follow the
// attributes, and each one is preceded by a blank line.
type hclBlock struct {
	kind     string
	label    string
	attrs    []hclAttr
	children []hclBlock
}

// hclAttr is one attribute of an hclBlock. Its value is already written as HCL.
type hclAttr struct {
	key   string
	value string
}

func (blk hclBlock) write(b *strings.Builder, indent string) {
	header := blk.kind

	if blk.label != "" {
		header += " " + blk.label
	}

	if len(blk.attrs) == 0 && len(blk.children) == 0 {
		fmt.Fprintf(b, "%s%s {}\n", indent, header)

		return
	}

	fmt.Fprintf(b, "%s%s {\n", indent, header)

	width := 0

	for _, a := range blk.attrs {
		width = max(width, len(a.key))
	}

	for _, a := range blk.attrs {
		fmt.Fprintf(b, "%s  %-*s = %s\n", indent, width, a.key, a.value)
	}

	for _, c := range blk.children {
		b.WriteString("\n")
		c.write(b, indent+"  ")
	}

	fmt.Fprintf(b, "%s}\n", indent)
}

// agentWorkflow returns the agent_skill IDs that an agent uses, and the delegates, retry, and calls blocks of its
// other links, in that order. The output does not depend on the order of the links. Calls blocks are omitted for
// agents-md, because it has no mcp_server blocks to call.
func agentWorkflow(g *graph, from, target string) ([]string, []hclBlock) {
	links := slices.Clone(g.out[from])
	slices.SortFunc(links, compareLinks)

	var uses []string
	var delegates, retries, calls []hclBlock

	for _, l := range links {
		switch l.Type {
		case LinkUses:
			uses = append(uses, l.To)
		case LinkDelegates:
			delegates = append(delegates, delegatesBlock(l))
		case LinkRetry:
			retries = append(retries, hclBlock{kind: "retry", label: hclQuote(l.To), attrs: []hclAttr{
				{"max_iterations", strconv.Itoa(l.MaxIterations)},
				{"until", hclQuote(l.Until)},
			}})
		case LinkCalls:
			if target == TargetAgentsMD {
				continue
			}

			blk := hclBlock{kind: "calls", label: hclQuote(l.To)}

			if len(l.Tools) > 0 {
				blk.attrs = []hclAttr{{"tools", hclList(sortedCopy(l.Tools))}}
			}

			calls = append(calls, blk)
		}
	}

	return uses, slices.Concat(delegates, retries, calls)
}

func delegatesBlock(l Link) hclBlock {
	blk := hclBlock{kind: "delegates", label: hclQuote(l.To), attrs: []hclAttr{
		{"mode", hclQuote(l.Mode)},
		{"context", hclQuote(l.Context)},
	}}

	if len(l.Outputs) > 0 {
		blk.attrs = append(blk.attrs, hclAttr{"outputs", hclList(sortedCopy(l.Outputs))})
	}

	if l.Group != "" {
		blk.attrs = append(blk.attrs, hclAttr{"group", hclQuote(l.Group)})
	}

	return blk
}

// hclList writes items as an HCL list of quoted strings.
func hclList(items []string) string {
	quoted := make([]string, 0, len(items))

	for _, item := range items {
		quoted = append(quoted, hclQuote(item))
	}

	return "[" + strings.Join(quoted, ", ") + "]"
}

// hclQuote writes s as an HCL quoted string. It escapes the quote, backslash, and control characters, and it escapes
// the ${ and %{ template openers so that the value is always a literal.
func hclQuote(s string) string {
	escaper := strings.NewReplacer(
		`\`, `\\`,
		`"`, `\"`,
		"\n", `\n`,
		"\r", `\r`,
		"\t", `\t`,
		"${", "$${",
		"%{", "%%{",
	)

	return `"` + escaper.Replace(s) + `"`
}
