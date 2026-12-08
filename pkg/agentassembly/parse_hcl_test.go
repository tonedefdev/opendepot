package agentassembly

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

const hclHeader = "opendepot {\n  registry = \"registry.example.com\"\n  targets  = [\"copilot\"]\n}\n"

// withoutMCPServers drops the mcp_server nodes and the calls links to them. agents-md does not export either.
func withoutMCPServers(doc Document) Document {
	mcp := map[string]bool{}

	var nodes []Node
	for _, n := range doc.Nodes {
		if n.Kind == KindMCPServer {
			mcp[n.ID] = true

			continue
		}

		nodes = append(nodes, n)
	}

	var links []Link

	for _, l := range doc.Links {
		if mcp[l.To] {
			continue
		}

		links = append(links, l)
	}

	doc.Nodes = nodes
	doc.Links = links

	return doc
}

func mustParseHCL(t *testing.T, src []byte) Document {
	t.Helper()

	doc, err := ParseHCL(src)

	if err != nil {
		t.Fatalf("ParseHCL: %v\n%s", err, src)
	}

	return doc
}

// TestParseHCLRoundTripMatchesDigest exports the fixture for every target and parses it back. The fixture carries UI
// labels, a Jev decision, and link IDs that are not canonical, so the digest must still match.
func TestParseHCLRoundTripMatchesDigest(t *testing.T) {
	for _, target := range validTargets {
		t.Run(target, func(t *testing.T) {
			doc := loadFixture(t)
			doc.Target = target

			if target == TargetAgentsMD {
				doc = withoutMCPServers(doc)
			}

			out, err := RenderHCL(doc, target, testRegistry)

			if err != nil {
				t.Fatalf("RenderHCL: %v", err)
			}

			parsed := mustParseHCL(t, out)

			if parsed.Target != target {
				t.Fatalf("Target = %q, want %q", parsed.Target, target)
			}

			diags, err := ValidateExport(parsed, Options{})

			if err != nil {
				t.Fatalf("ValidateExport: %v", err)
			}

			if HasErrors(diags) {
				t.Fatalf("parsed document has validation errors: %+v", diags)
			}

			if got, want := mustDigest(t, parsed), mustDigest(t, doc); got != want {
				t.Fatalf("digest of the parsed opendepot.hcl = %s, want %s", got, want)
			}
		})
	}
}

func TestParseHCLAssignsCanonicalLinkIDs(t *testing.T) {
	out, err := RenderHCL(loadFixture(t), TargetCopilot, testRegistry)

	if err != nil {
		t.Fatalf("RenderHCL: %v", err)
	}

	parsed := mustParseHCL(t, out)

	if len(parsed.Links) == 0 {
		t.Fatal("parsed document has no links")
	}

	for _, l := range parsed.Links {
		if l.ID != CanonicalLinkID(l) {
			t.Errorf("link ID = %q, want %q", l.ID, CanonicalLinkID(l))
		}

		if l.Decision != nil {
			t.Errorf("parsed link %q has a decision", l.ID)
		}
	}

	for _, n := range parsed.Nodes {
		if n.Label != "" {
			t.Errorf("parsed node %q has label %q", n.ID, n.Label)
		}
	}

	if findLink(&parsed, "delegates:planner:reviewer") == nil {
		t.Fatal("planner's delegates link to reviewer must be named delegates:planner:reviewer")
	}
}

func TestParseHCLRoutesDeclaredDelegation(t *testing.T) {
	out, err := RenderHCL(loadFixture(t), TargetCopilot, testRegistry)

	if err != nil {
		t.Fatalf("RenderHCL: %v", err)
	}

	parsed := mustParseHCL(t, out)
	m := AssemblyManifest{Digest: mustDigest(t, parsed), Graph: parsed}

	if d := Route(m, RouteRequest{From: "planner", To: "reviewer"}, nil); !d.Allowed {
		t.Fatalf("declared delegation must be allowed: %+v", d)
	}

	if d := Route(m, RouteRequest{From: "writer", To: "planner"}, nil); d.Allowed || d.Code != RouteCodeLinkUndeclared {
		t.Fatalf("undeclared call must be denied with %s: %+v", RouteCodeLinkUndeclared, d)
	}

	edited := parsed
	edited.Links = slices.Clone(parsed.Links)
	findLink(&edited, "delegates:planner:scanner").Mode = ModeHandoff

	if d := Route(AssemblyManifest{Digest: m.Digest, Graph: edited}, RouteRequest{From: "planner", To: "scanner"},
		nil); d.Allowed || d.Code != RouteCodeDigestMismatch {
		t.Fatalf("an edited opendepot.hcl must be denied with %s: %+v", RouteCodeDigestMismatch, d)
	}
}

// TestParseHCLDerivesEntryForSingleAgent checks that a minimal file with one agent and no entry flag is still a valid
// export, because the one agent with no incoming delegates is the entry.
func TestParseHCLDerivesEntryForSingleAgent(t *testing.T) {
	src := hclHeader + `
agent "solo" {
  source  = "registry.example.com/acme/solo"
  version = "1.0.0"
  scope   = "project"
}

hook "copilot" {}
`

	parsed := mustParseHCL(t, []byte(src))

	if len(parsed.Nodes) != 1 || !parsed.Nodes[0].Entry {
		t.Fatalf("the single agent must be derived as the entry: %+v", parsed.Nodes)
	}

	diags, err := ValidateExport(parsed, Options{})

	if err != nil {
		t.Fatalf("ValidateExport: %v", err)
	}

	if HasErrors(diags) {
		t.Fatalf("minimal single-agent document must pass ValidateExport: %+v", diags)
	}
}

// TestParseHCLKeepsEntryFlagsWhenAmbiguous checks that two root agents with no entry flag are not guessed at. They
// stay unflagged, so ValidateExport reports the entry count.
func TestParseHCLKeepsEntryFlagsWhenAmbiguous(t *testing.T) {
	src := hclHeader + `
agent "first" {
  source  = "registry.example.com/acme/first"
  version = "1.0.0"
  scope   = "project"
}

agent "second" {
  source  = "registry.example.com/acme/second"
  version = "1.0.0"
  scope   = "project"
}

hook "copilot" {}
`

	parsed := mustParseHCL(t, []byte(src))

	diags, err := ValidateExport(parsed, Options{})

	if err != nil {
		t.Fatalf("ValidateExport: %v", err)
	}

	if !slices.Contains(codes(diags), CodeEntryCount) {
		t.Fatalf("two unflagged roots must report %s: %+v", CodeEntryCount, diags)
	}
}

func TestParseHCLMCPServerNodeIDs(t *testing.T) {
	src := hclHeader + `
mcp_server "acme/github" {
  version      = "1.0.0"
  scope        = "project"
  destinations = ["copilot"]
}

mcp_server "other/search" {
  id           = "search-other"
  version      = "2.0.0"
  scope        = "project"
  destinations = ["copilot"]
}

hook "copilot" {}
`

	parsed := mustParseHCL(t, []byte(src))

	byRef := map[string]Node{}

	for _, n := range parsed.Nodes {
		byRef[n.Ref.Namespace+"/"+n.Ref.Name] = n
	}

	github, ok := byRef["acme/github"]

	if !ok || github.ID != "github" || github.Kind != KindMCPServer || github.Ref.Version != "1.0.0" {
		t.Fatalf("mcp_server without id must default to its name, got %+v", github)
	}

	search, ok := byRef["other/search"]

	if !ok || search.ID != "search-other" {
		t.Fatalf("mcp_server id must override the node ID, got %+v", search)
	}
}

func TestParseHCLRejectsDuplicateMCPServerNodeIDs(t *testing.T) {
	src := hclHeader + `
mcp_server "acme/github" {
  version      = "1.0.0"
  destinations = ["copilot"]
}

mcp_server "other/github" {
  version      = "1.0.0"
  destinations = ["copilot"]
}

hook "copilot" {}
`

	_, err := ParseHCL([]byte(src))

	if !errors.Is(err, ErrInvalidDocument) || !strings.Contains(err.Error(), `node id "github" is duplicated`) {
		t.Fatalf("ParseHCL() error = %v, want a duplicated node ID error", err)
	}
}

func TestParseHCLRejectsMalformedDocuments(t *testing.T) {
	agent := func(name, body string) string {
		return "\nagent \"" + name + "\" {\n  source  = \"registry.example.com/acme/" + name + "\"\n" +
			"  version = \"1.0.0\"\n  scope   = \"project\"\n" + body + "}\n"
	}

	tests := []struct {
		name string
		src  string
		want string
	}{
		{"malformed syntax", hclHeader + "agent \"planner\" {\n", "parse opendepot.hcl"},
		{"missing opendepot block", agent("planner", "") + "hook \"copilot\" {}\n", "needs an opendepot block"},
		{"missing targets", "opendepot {\n  registry = \"registry.example.com\"\n}\n" + agent("planner", ""),
			"needs at least one target"},
		{"empty targets", "opendepot {\n  targets = []\n}\n" + agent("planner", ""), "needs at least one target"},
		{"source without namespace", hclHeader + "agent \"planner\" {\n  source  = \"registry.example.com/planner\"\n" +
			"  version = \"1.0.0\"\n}\n", "must be <registry>/<namespace>/<name>"},
		{"source with empty segment", hclHeader + "agent \"planner\" {\n  source  = \"registry.example.com//planner\"\n" +
			"  version = \"1.0.0\"\n}\n", "must be <registry>/<namespace>/<name>"},
		{"hook with assembly attribute", hclHeader + agent("planner", "") +
			"hook \"copilot\" {\n  assembly = \"assembly.json\"\n}\n", "Unsupported argument"},
		{"unknown top-level block", hclHeader + agent("planner", "") + "widget \"x\" {}\n", "Unsupported block type"},
		{"unknown agent attribute", hclHeader + agent("planner", "  colour  = \"red\"\n"), "Unsupported argument"},
		{"delegates missing mode", hclHeader + agent("planner", "\n  delegates \"worker\" {\n    context = \"summary\"\n  }\n"),
			"Missing required argument"},
		{"duplicate delegates", hclHeader + agent("planner", "\n  delegates \"worker\" {\n    mode    = \"subagent\"\n"+
			"    context = \"summary\"\n  }\n\n  delegates \"worker\" {\n    mode    = \"handoff\"\n"+
			"    context = \"task-only\"\n  }\n"), "is declared more than once"},
		{"duplicate retry", hclHeader + agent("worker", "\n  retry \"planner\" {\n    max_iterations = 2\n"+
			"    until          = \"done\"\n  }\n\n  retry \"planner\" {\n    max_iterations = 3\n"+
			"    until          = \"done\"\n  }\n"), "is declared more than once"},
		{"duplicate uses", hclHeader + agent("planner", "  uses    = [\"notes\", \"notes\"]\n"),
			"is declared more than once"},
		{"mcp label without namespace", hclHeader + "mcp_server \"github\" {\n  version      = \"1.0.0\"\n" +
			"  destinations = [\"copilot\"]\n}\n", "must be namespace/name"},
		{"agent and skill share an ID", hclHeader + agent("notes", "") +
			"agent_skill \"notes\" {\n  source  = \"registry.example.com/acme/notes\"\n  version = \"1.0.0\"\n}\n",
			"is duplicated"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseHCL([]byte(tt.src))

			if !errors.Is(err, ErrInvalidDocument) {
				t.Fatalf("ParseHCL() error = %v, want ErrInvalidDocument", err)
			}

			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("ParseHCL() error = %q, want it to contain %q", err, tt.want)
			}
		})
	}
}
