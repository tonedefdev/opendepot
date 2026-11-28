package schematic

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/tonedefdev/opendepot/api/v1alpha1"
	"github.com/tonedefdev/opendepot/pkg/agentassembly"
)

// Reference kinds and states. They match the Schematic CRD enums.
const (
	refKindModule    = "Module"
	refKindProvider  = "Provider"
	refKindSkill     = "Skill"
	refKindAgent     = "Agent"
	refKindMCPServer = "MCPServer"

	refStateMissing     = "Missing"
	refStatePlaceholder = "Placeholder"
)

// maxReferences is the most references that a Schematic status can hold.
const maxReferences = 256

// References returns the resources that document refers to. The result is sorted and has no duplicates. A
// reference to a placeholder node has the Placeholder state. The other references have the Missing state, because
// the server resolves them against the cluster later.
func References(assemblyKind string, document json.RawMessage) ([]v1alpha1.SchematicReference, error) {
	var refs []v1alpha1.SchematicReference
	switch assemblyKind {
	case AssemblyKindAgent:
		agentRefs, err := agentReferences(document)
		if err != nil {
			return nil, err
		}

		refs = agentRefs
	case AssemblyKindTofu:
		tofuRefs, err := tofuReferences(document)
		if err != nil {
			return nil, err
		}

		refs = tofuRefs
	default:
		return nil, newError(CodeInvalidAssemblyKind, "assemblyKind must be %q or %q", AssemblyKindTofu, AssemblyKindAgent)
	}

	return sortAndDedupe(refs)
}

// Namespaces returns the sorted, distinct namespaces that document refers to.
func Namespaces(assemblyKind string, document json.RawMessage) ([]string, error) {
	refs, err := References(assemblyKind, document)
	if err != nil {
		return nil, err
	}

	seen := map[string]bool{}
	var namespaces []string
	for _, ref := range refs {
		if seen[ref.Namespace] {
			continue
		}

		seen[ref.Namespace] = true
		namespaces = append(namespaces, ref.Namespace)
	}

	slices.Sort(namespaces)

	return namespaces, nil
}

func agentReferences(document json.RawMessage) ([]v1alpha1.SchematicReference, error) {
	var doc agentassembly.Document
	if err := decodeStrict(document, &doc); err != nil {
		return nil, newError(CodeInvalidDocument, "agent document is malformed: %v", err)
	}

	refs := make([]v1alpha1.SchematicReference, 0, len(doc.Nodes))
	for _, n := range doc.Nodes {
		kind, ok := agentRefKinds[n.Kind]
		if !ok {
			continue
		}

		refs = append(refs, newReference(kind, n.Ref.Namespace, n.Ref.Name, n.Ref.Version, n.Placeholder != nil))
	}

	return refs, nil
}

var agentRefKinds = map[string]string{
	agentassembly.KindAgent:     refKindAgent,
	agentassembly.KindSkill:     refKindSkill,
	agentassembly.KindMCPServer: refKindMCPServer,
}

func tofuReferences(document json.RawMessage) ([]v1alpha1.SchematicReference, error) {
	var doc TofuDocument
	if err := decodeStrict(document, &doc); err != nil {
		return nil, newError(CodeInvalidDocument, "tofu document is malformed: %v", err)
	}

	refs := make([]v1alpha1.SchematicReference, 0, len(doc.Modules)+len(doc.Providers))
	for _, m := range doc.Modules {
		_, placeholder := doc.Placeholders[m.NodeID]
		refs = append(refs, newReference(refKindModule, m.Namespace, m.Name, m.Version, placeholder))
	}

	for _, p := range doc.Providers {
		_, placeholder := doc.Placeholders[p.NodeID]
		refs = append(refs, newReference(refKindProvider, p.Namespace, p.Name, p.Version, placeholder))
	}

	return refs, nil
}

func newReference(kind, namespace, name, version string, placeholder bool) v1alpha1.SchematicReference {
	state := refStateMissing
	if placeholder {
		state = refStatePlaceholder
	}

	return v1alpha1.SchematicReference{Kind: kind, Namespace: namespace, Name: name, Version: version, State: state}
}

// sortAndDedupe orders refs by kind, namespace, name, and version, drops duplicates, and enforces the status limit.
func sortAndDedupe(refs []v1alpha1.SchematicReference) ([]v1alpha1.SchematicReference, error) {
	slices.SortFunc(refs, func(a, b v1alpha1.SchematicReference) int {
		return strings.Compare(refSortKey(a), refSortKey(b))
	})

	out := make([]v1alpha1.SchematicReference, 0, len(refs))
	for i, ref := range refs {
		if i > 0 && refSortKey(refs[i-1]) == refSortKey(ref) {
			continue
		}

		out = append(out, ref)
	}

	if len(out) > maxReferences {
		return nil, newError(CodeTooManyReferences, "a Schematic can refer to at most %d resources", maxReferences)
	}

	return out, nil
}

func refSortKey(r v1alpha1.SchematicReference) string {
	return strings.Join([]string{r.Kind, r.Namespace, r.Name, r.Version, r.State}, "\x00")
}
