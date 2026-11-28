package schematic

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/tonedefdev/opendepot/pkg/hclschema"
)

// ImportOptions controls how a bundle is validated on import.
type ImportOptions struct {
	// ModuleContracts holds the contracts of the Tofu module nodes, keyed by node ID.
	ModuleContracts map[string]hclschema.Contract

	// FlaggedMCPServers is passed through to the agent validator. See ValidateOptions.
	FlaggedMCPServers map[string]bool
}

// ParseAndValidateBundle treats data as untrusted and returns the bundle only when it passes every check. The
// checks are the size caps, strict decoding, the bundle header, the document digest, metadata sanitization, and
// document validation. Each failure has a stable Code, which CodeOf returns.
func ParseAndValidateBundle(data []byte, opts ImportOptions) (*Bundle, error) {
	if len(data) > MaxBundleBytes {
		return nil, newError(CodeOversizedBundle, "bundle is %d bytes, the limit is %d", len(data), MaxBundleBytes)
	}

	var b Bundle
	if err := decodeStrict(data, &b); err != nil {
		return nil, wrapError(CodeInvalidBundle, err)
	}

	if b.APIVersion != APIVersion || b.Kind != Kind || b.SchemaVersion != SchemaVersion {
		return nil, newError(CodeInvalidBundle, "unsupported bundle apiVersion, kind, or schemaVersion")
	}

	if b.AssemblyKind != AssemblyKindTofu && b.AssemblyKind != AssemblyKindAgent {
		return nil, newError(CodeInvalidAssemblyKind, "assemblyKind must be %q or %q", AssemblyKindTofu, AssemblyKindAgent)
	}

	if len(b.Document) > MaxDocumentBytes {
		return nil, newError(
			CodeOversizedDocument, "document is %d bytes, the limit is %d", len(b.Document), MaxDocumentBytes,
		)
	}

	digest, err := Digest(b.Document)
	if err != nil {
		return nil, wrapError(CodeInvalidDocument, err)
	}

	if digest != b.Digest {
		return nil, newError(CodeDigestMismatch, "bundle digest does not match the document")
	}

	meta, err := SanitizeMetadata(b.Metadata)
	if err != nil {
		return nil, err
	}

	b.Metadata = meta

	diags, err := ValidateDocument(b.AssemblyKind, b.Tutorial, b.Document, ValidateOptions(opts))
	if err != nil {
		return nil, wrapError(CodeInvalidDocument, err)
	}

	if HasErrors(diags) {
		return nil, &Error{Code: CodeInvalidDocument, Message: "document has rule violations", Diagnostics: diags}
	}

	return &b, nil
}

// RemapNamespaces returns a copy of document in which each namespace that is a key of nsMap is replaced by its
// value. It rewrites the namespace of agent node refs and of Tofu module and provider nodes. The values of nsMap
// must be DNS labels.
func RemapNamespaces(assemblyKind string, document json.RawMessage, nsMap map[string]string) (json.RawMessage, error) {
	for from, to := range nsMap {
		if !dnsLabelPattern.MatchString(to) {
			return nil, newError(CodeInvalidNamespace, "namespace %q is not a DNS label", to)
		}

		if !dnsLabelPattern.MatchString(from) {
			return nil, newError(CodeInvalidNamespace, "namespace %q is not a DNS label", from)
		}
	}

	dec := json.NewDecoder(bytes.NewReader(document))
	dec.UseNumber()

	var root map[string]any
	if err := dec.Decode(&root); err != nil {
		return nil, newError(CodeInvalidDocument, "document is malformed: %v", err)
	}

	switch assemblyKind {
	case AssemblyKindAgent:
		remapItems(root["nodes"], nsMap, func(item map[string]any) map[string]any {
			kind, _ := item["kind"].(string)
			if _, ok := agentRefKinds[kind]; !ok {
				return nil
			}

			ref, _ := item["ref"].(map[string]any)
			return ref
		})
	case AssemblyKindTofu:
		remapItems(root["modules"], nsMap, func(item map[string]any) map[string]any { return item })
		remapItems(root["providers"], nsMap, func(item map[string]any) map[string]any { return item })
	default:
		return nil, newError(CodeInvalidAssemblyKind, "assemblyKind must be %q or %q", AssemblyKindTofu, AssemblyKindAgent)
	}

	out, err := json.Marshal(root)
	if err != nil {
		return nil, wrapError(CodeInvalidDocument, err)
	}

	return out, nil
}

// remapItems applies nsMap to the namespace field of each object in items. target returns the object that holds
// the namespace field for an item, or nil to skip it.
func remapItems(items any, nsMap map[string]string, target func(map[string]any) map[string]any) {
	list, _ := items.([]any)
	for _, raw := range list {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}

		holder := target(item)
		if holder == nil {
			continue
		}

		ns, _ := holder["namespace"].(string)
		if to, ok := nsMap[ns]; ok {
			holder["namespace"] = to
		}
	}
}

// Remap rewrites the namespaces of the bundle document with nsMap and recomputes the digest. The bundle must be
// one returned by ParseAndValidateBundle or ExportBundle.
func (b *Bundle) Remap(nsMap map[string]string) error {
	document, err := RemapNamespaces(b.AssemblyKind, b.Document, nsMap)
	if err != nil {
		return err
	}

	digest, err := Digest(document)
	if err != nil {
		return wrapError(CodeInvalidDocument, fmt.Errorf("digest: %w", err))
	}

	b.Document = document
	b.Digest = digest

	return nil
}
