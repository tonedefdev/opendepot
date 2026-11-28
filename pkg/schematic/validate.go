package schematic

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/tonedefdev/opendepot/api/v1alpha1"
	"github.com/tonedefdev/opendepot/pkg/agentassembly"
	"github.com/tonedefdev/opendepot/pkg/hclschema"
	"github.com/tonedefdev/opendepot/pkg/hclschema/assemblyexport"
)

// Diagnostic limits. They match the Schematic status fields.
const (
	maxDiagnosticPathRunes    = 256
	maxDiagnosticMessageRunes = 512
)

// ValidateOptions carries the facts that the server knows and the document does not.
type ValidateOptions struct {
	// ModuleContracts holds the authoritative contracts of the Tofu module nodes, keyed by node ID. A module whose
	// contract is missing is not checked against its inputs.
	ModuleContracts map[string]hclschema.Contract

	// FlaggedMCPServers holds the MCP servers that are flagged for exfiltration risk. Keys are
	// agentassembly.RefKey(namespace, name).
	FlaggedMCPServers map[string]bool
}

// ValidateDocument checks document against the rules for assemblyKind. It returns the rule violations and
// warnings as diagnostics. The error is non-nil only when the document is malformed, or is too large, or has an
// unknown assembly kind. Callers reject the document when HasErrors reports true.
//
// Placeholder nodes are allowed only when tutorial is true.
func ValidateDocument(
	assemblyKind string, tutorial bool, document json.RawMessage, opts ValidateOptions,
) ([]v1alpha1.SchematicDiagnostic, error) {
	if len(document) > MaxDocumentBytes {
		return nil, newError(CodeOversizedDocument, "document is %d bytes, the limit is %d", len(document), MaxDocumentBytes)
	}

	switch assemblyKind {
	case AssemblyKindAgent:
		return validateAgent(tutorial, document, opts)
	case AssemblyKindTofu:
		return validateTofu(tutorial, document, opts)
	}

	return nil, newError(CodeInvalidAssemblyKind, "assemblyKind must be %q or %q", AssemblyKindTofu, AssemblyKindAgent)
}

// HasErrors reports whether any diagnostic has the Error severity.
func HasErrors(diags []v1alpha1.SchematicDiagnostic) bool {
	for _, d := range diags {
		if d.Severity == agentassembly.SeverityError {
			return true
		}
	}

	return false
}

func validateAgent(
	tutorial bool, document json.RawMessage, opts ValidateOptions,
) ([]v1alpha1.SchematicDiagnostic, error) {
	var doc agentassembly.Document
	if err := decodeStrict(document, &doc); err != nil {
		return nil, newError(CodeInvalidDocument, "agent document is malformed: %v", err)
	}

	raw, err := agentassembly.Validate(doc, agentassembly.Options{FlaggedMCPServers: opts.FlaggedMCPServers})
	if err != nil {
		return nil, newError(CodeInvalidDocument, "agent document is malformed: %v", err)
	}

	diags := make([]v1alpha1.SchematicDiagnostic, 0, len(raw))
	for _, d := range raw {
		// Placeholder rules are reported below, with the code that the Schematic API uses.
		if d.Code == agentassembly.CodePlaceholderNotExportable {
			continue
		}

		diags = append(diags, diagnostic(d.Code, agentPath(d), d.Message, d.Severity))
	}

	if !tutorial {
		for _, n := range doc.Nodes {
			if n.Placeholder != nil {
				diags = append(diags, placeholderNotAllowed(fmt.Sprintf("nodes[%s]", n.ID), n.ID))
			}
		}
	}

	return diags, nil
}

func validateTofu(
	tutorial bool, document json.RawMessage, opts ValidateOptions,
) ([]v1alpha1.SchematicDiagnostic, error) {
	var doc TofuDocument
	if err := decodeStrict(document, &doc); err != nil {
		return nil, newError(CodeInvalidDocument, "tofu document is malformed: %v", err)
	}

	var diags []v1alpha1.SchematicDiagnostic
	for _, id := range doc.placeholderIDs() {
		if !doc.hasNode(id) {
			diags = append(diags, diagnostic(CodePlaceholderUnknownNode, "placeholders["+id+"]",
				"placeholder "+id+" does not match a module or provider node", agentassembly.SeverityError))
		}
	}

	if !tutorial {
		for _, id := range doc.placeholderIDs() {
			diags = append(diags, placeholderNotAllowed("placeholders["+id+"]", id))
		}
	}

	request := doc.request()
	documents := assemblyexport.AuthoritativeDocuments{Modules: doc.moduleContracts(opts.ModuleContracts)}

	_, built := assemblyexport.BuildModel(request, "", documents)
	for _, d := range built {
		// Without authoritative documents, these codes only say that the server has not resolved the node yet. A
		// binding to a provider node that the document declares is resolved the same way.
		if d.Code == "module_unavailable" || d.Code == "provider_unavailable" {
			continue
		}

		if d.Code == "dangling_provider_binding" && doc.bindsDeclaredProvider(d.NodeID, d.Path) {
			continue
		}

		diags = append(diags, diagnostic(d.Code, d.Path, d.Message, agentassembly.SeverityError))
	}

	return diags, nil
}

func placeholderNotAllowed(path, nodeID string) v1alpha1.SchematicDiagnostic {
	return diagnostic(CodePlaceholderNotAllowed, path,
		"placeholder node "+nodeID+" is allowed only in tutorial Schematics", agentassembly.SeverityError)
}

func agentPath(d agentassembly.Diagnostic) string {
	switch {
	case d.NodeID != "":
		return "nodes[" + d.NodeID + "]"
	case d.LinkID != "":
		return "links[" + d.LinkID + "]"
	}

	return ""
}

func diagnostic(code, path, message, severity string) v1alpha1.SchematicDiagnostic {
	return v1alpha1.SchematicDiagnostic{
		Code:     code,
		Path:     truncateRunes(path, maxDiagnosticPathRunes),
		Message:  truncateRunes(message, maxDiagnosticMessageRunes),
		Severity: severity,
	}
}

func truncateRunes(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}

	return string(runes[:limit])
}

// placeholderIDs returns the sorted node IDs of the placeholders.
func (d TofuDocument) placeholderIDs() []string {
	ids := make([]string, 0, len(d.Placeholders))
	for id := range d.Placeholders {
		ids = append(ids, id)
	}

	slices.Sort(ids)

	return ids
}

// hasNode reports whether id is the node ID of a module or provider.
func (d TofuDocument) hasNode(id string) bool {
	for _, m := range d.Modules {
		if m.NodeID == id {
			return true
		}
	}

	for _, p := range d.Providers {
		if p.NodeID == id {
			return true
		}
	}

	return false
}

// bindsDeclaredProvider reports whether the provider binding at path of the module nodeID points at a provider node
// that the document declares. The path has the form modules[i].providerBindings.<localName>.
func (d TofuDocument) bindsDeclaredProvider(nodeID, path string) bool {
	_, localName, ok := strings.Cut(path, ".providerBindings.")
	if !ok {
		return false
	}

	for _, m := range d.Modules {
		if m.NodeID != nodeID {
			continue
		}

		binding, exists := m.ProviderBindings[localName]
		if !exists {
			return false
		}

		for _, p := range d.Providers {
			if p.NodeID == binding.ProviderNodeID {
				return true
			}
		}
	}

	return false
}
