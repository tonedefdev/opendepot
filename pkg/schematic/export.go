package schematic

import (
	"encoding/json"
	"time"

	"github.com/tonedefdev/opendepot/pkg/agentassembly"
	"github.com/tonedefdev/opendepot/pkg/hclschema"
)

// ExportInput is a Schematic to export as a bundle.
type ExportInput struct {
	Name         string
	DisplayName  string
	Description  string
	Tags         []string
	AssemblyKind string
	Tutorial     bool
	Document     json.RawMessage
	ExportedFrom ExportedFrom
	ExportedAt   time.Time

	// ModuleContracts holds the authoritative contracts of the Tofu module nodes, keyed by node ID. The contracts
	// decide which module inputs are sensitive.
	ModuleContracts map[string]hclschema.Contract

	// FlaggedMCPServers is passed through to the agent validator. See ValidateOptions.
	FlaggedMCPServers map[string]bool
}

// ExportBundle sanitizes the document of in, validates it, and returns the bundle as JSON. A tutorial bundle can
// keep placeholder nodes. Sanitizing removes the default of each sensitive Tofu variable and the literal value of
// each sensitive module input. The digest covers the sanitized document.
func ExportBundle(in ExportInput) ([]byte, error) {
	document, err := sanitizeDocument(in.AssemblyKind, in.Document, in.ModuleContracts)
	if err != nil {
		return nil, err
	}

	opts := ValidateOptions{ModuleContracts: in.ModuleContracts, FlaggedMCPServers: in.FlaggedMCPServers}

	diags, err := ValidateDocument(in.AssemblyKind, in.Tutorial, document, opts)
	if err != nil {
		return nil, err
	}

	if HasErrors(diags) {
		return nil, &Error{Code: CodeInvalidDocument, Message: "document has rule violations", Diagnostics: diags}
	}

	meta, err := SanitizeMetadata(BundleMetadata{
		Name:         in.Name,
		DisplayName:  in.DisplayName,
		Description:  in.Description,
		Tags:         in.Tags,
		ExportedAt:   in.ExportedAt,
		ExportedFrom: in.ExportedFrom,
	})
	if err != nil {
		return nil, err
	}

	digest, err := Digest(document)
	if err != nil {
		return nil, err
	}

	return Encode(Bundle{
		APIVersion:    APIVersion,
		Kind:          Kind,
		Metadata:      meta,
		AssemblyKind:  in.AssemblyKind,
		SchemaVersion: SchemaVersion,
		Tutorial:      in.Tutorial,
		Document:      document,
		Digest:        digest,
	})
}

// CheckFileExport returns an error when document can't be exported to an OpenTofu or agent file. A placeholder
// node always blocks file export, even in a tutorial.
func CheckFileExport(assemblyKind string, document json.RawMessage) error {
	switch assemblyKind {
	case AssemblyKindAgent:
		var doc agentassembly.Document
		if err := decodeStrict(document, &doc); err != nil {
			return newError(CodeInvalidDocument, "agent document is malformed: %v", err)
		}

		for _, n := range doc.Nodes {
			if n.Placeholder != nil {
				return newError(CodePlaceholderNotExportable, "placeholder node %s cannot be exported", n.ID)
			}
		}

		return nil
	case AssemblyKindTofu:
		var doc TofuDocument
		if err := decodeStrict(document, &doc); err != nil {
			return newError(CodeInvalidDocument, "tofu document is malformed: %v", err)
		}

		if doc.hasPlaceholders() {
			return newError(CodePlaceholderNotExportable, "placeholder nodes cannot be exported")
		}

		return nil
	}

	return newError(CodeInvalidAssemblyKind, "assemblyKind must be %q or %q", AssemblyKindTofu, AssemblyKindAgent)
}

// sanitizeDocument returns the export form of document for assemblyKind.
func sanitizeDocument(
	assemblyKind string, document json.RawMessage, contracts map[string]hclschema.Contract,
) (json.RawMessage, error) {
	switch assemblyKind {
	case AssemblyKindAgent:
		return document, nil
	case AssemblyKindTofu:
		var doc TofuDocument
		if err := decodeStrict(document, &doc); err != nil {
			return nil, newError(CodeInvalidDocument, "tofu document is malformed: %v", err)
		}

		sanitized, err := json.Marshal(sanitizeTofu(doc, contracts))
		if err != nil {
			return nil, wrapError(CodeInvalidDocument, err)
		}

		return sanitized, nil
	}

	return nil, newError(CodeInvalidAssemblyKind, "assemblyKind must be %q or %q", AssemblyKindTofu, AssemblyKindAgent)
}
