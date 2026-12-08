package agentassembly

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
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
// registryHost/namespace/name. Each mcp_server block is labeled namespace/name, with destinations set to the target. Two mcp_server nodes with the same
// namespace/name are an error, because the label must be unique.
// Every block has scope = "project". Each version must be an exact version. RenderHCL does not resolve constraints, so
// the export step must pin them first. For agents-md, mcp_server nodes are not exported, and a comment says so. For
// every other target, the last block is one hook block that names assembly.json. It refuses a document with validation
// errors, and a document with any placeholder node.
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
			fmt.Fprintf(&b, "\nmcp_server %s {\n  version      = %s\n  scope        = \"project\"\n  destinations = [%s]\n}\n",
				hclQuote(label), hclQuote(n.Ref.Version), hclQuote(target))

			continue
		}

		source := registryHost + "/" + n.Ref.Namespace + "/" + n.Ref.Name
		fmt.Fprintf(&b, "\n%s %s {\n  source  = %s\n  version = %s\n  scope   = \"project\"\n}\n",
			hclBlockTypes[n.Kind], hclQuote(id), hclQuote(source), hclQuote(n.Ref.Version))
	}

	if target != TargetAgentsMD {
		fmt.Fprintf(&b, "\nhook %s {\n  assembly = \"assembly.json\"\n}\n", hclQuote(target))
	}

	return []byte(b.String()), nil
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
