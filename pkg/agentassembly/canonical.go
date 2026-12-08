package agentassembly

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Digest returns the sha256 digest of the canonical JSON of doc, in the form sha256:<64 hex>. The digest covers only
// the workflow structure. Node labels, link decisions, and link IDs do not affect it, so the digest of a server
// document with UI labels and telemetry matches the digest of the opendepot.hcl that it exports. Nodes are ordered by
// ID, links are ordered by their structure, and tools and outputs are sorted. The result does not depend on the order
// that the document lists its nodes, links, or set-like fields in. Digest does not validate doc.
func Digest(doc Document) (string, error) {
	raw, err := json.Marshal(canonical(doc))
	if err != nil {
		return "", fmt.Errorf("agentassembly: encode canonical document: %w", err)
	}

	var generic any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&generic); err != nil {
		return "", fmt.Errorf("agentassembly: decode canonical document: %w", err)
	}

	// Re-encoding the generic value writes object keys in sorted order.
	sorted, err := json.Marshal(generic)
	if err != nil {
		return "", fmt.Errorf("agentassembly: encode sorted document: %w", err)
	}

	sum := sha256.Sum256(sorted)

	return DigestPrefix + hex.EncodeToString(sum[:]), nil
}

// CanonicalLinkID returns the ID of a link that is derived from its structure: its type, its source node, and its
// target node, joined by colons. ParseHCL gives each link this ID, so a link in a parsed document has the same ID on
// every machine. The ID is unique because Validate, ValidateExport, and ParseHCL reject a second link of the same type
// between the same two nodes.
func CanonicalLinkID(l Link) string {
	return l.Type + ":" + l.From + ":" + l.To
}

// canonical returns the structure of doc that Digest hashes. It clears the fields that are not part of the workflow:
// node labels, link decisions, and link IDs. Links are sorted by their structure, not by their IDs.
func canonical(doc Document) Document {
	out := doc
	out.Nodes = make([]Node, 0, len(doc.Nodes))

	for _, n := range doc.Nodes {
		n.Label = ""
		out.Nodes = append(out.Nodes, n)
	}

	slices.SortFunc(out.Nodes, func(a, b Node) int {
		return strings.Compare(a.ID, b.ID)
	})

	out.Links = make([]Link, 0, len(doc.Links))

	for _, l := range doc.Links {
		l.ID = ""
		l.Decision = nil
		l.Tools = sortedCopy(l.Tools)
		l.Outputs = sortedCopy(l.Outputs)
		out.Links = append(out.Links, l)
	}

	slices.SortFunc(out.Links, compareLinks)

	return out
}

// compareLinks orders links by their structural fields. Two links that compare equal have the same structure.
func compareLinks(a, b Link) int {
	return cmp.Or(
		strings.Compare(a.From, b.From),
		strings.Compare(a.Type, b.Type),
		strings.Compare(a.To, b.To),
		strings.Compare(a.Mode, b.Mode),
		strings.Compare(a.Context, b.Context),
		strings.Compare(a.Group, b.Group),
		cmp.Compare(a.MaxIterations, b.MaxIterations),
		strings.Compare(a.Until, b.Until),
		slices.Compare(a.Tools, b.Tools),
		slices.Compare(a.Outputs, b.Outputs),
	)
}

func sortedCopy(in []string) []string {
	out := slices.Clone(in)
	slices.Sort(out)

	return out
}
