package schematic

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tonedefdev/opendepot/api/v1alpha1"
	"github.com/tonedefdev/opendepot/pkg/hclschema"
)

const (
	testNamespace  = "acme"
	testModuleName = "vault"
)

var exportedAt = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func testExportedFrom() ExportedFrom {
	return ExportedFrom{Host: "opendepot.example.com", Namespace: "platform", Name: "landing-zone", Generation: 3}
}

// mutateDocument decodes doc, applies fn, and returns the re-encoded document.
func mutateDocument(t *testing.T, doc json.RawMessage, fn func(map[string]any)) json.RawMessage {
	t.Helper()

	var m map[string]any
	if err := json.Unmarshal(doc, &m); err != nil {
		t.Fatalf("unmarshal document: %v", err)
	}

	fn(m)

	out, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal document: %v", err)
	}

	return out
}

// mutateBundle decodes bundle, applies fn to its top-level map, and returns the re-encoded bundle.
func mutateBundle(t *testing.T, bundle []byte, fn func(map[string]any)) []byte {
	t.Helper()

	var m map[string]any
	if err := json.Unmarshal(bundle, &m); err != nil {
		t.Fatalf("unmarshal bundle: %v", err)
	}

	fn(m)

	out, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal bundle: %v", err)
	}

	return out
}

func builtInDocument(t *testing.T, file string) json.RawMessage {
	t.Helper()

	spec, ok := loadBuiltIns(t)[file]
	if !ok {
		t.Fatalf("built-in %s not found", file)
	}

	return json.RawMessage(spec.Document.Raw)
}

func exportAgentLoop(t *testing.T) []byte {
	t.Helper()

	bundle, err := ExportBundle(ExportInput{
		Name:         "agent-code-review-loop",
		DisplayName:  "Code review loop",
		Description:  "Coder and reviewer.",
		Tags:         []string{"agent", "retry"},
		AssemblyKind: AssemblyKindAgent,
		Document:     builtInDocument(t, "agent-code-review-loop.json"),
		ExportedFrom: testExportedFrom(),
		ExportedAt:   exportedAt,
	})
	if err != nil {
		t.Fatalf("ExportBundle: %v", err)
	}

	return bundle
}

func TestRoundTripPreservesBundle(t *testing.T) {
	data := exportAgentLoop(t)

	bundle, err := ParseAndValidateBundle(data, ImportOptions{})
	if err != nil {
		t.Fatalf("ParseAndValidateBundle: %v", err)
	}

	if bundle.Metadata.Name != "agent-code-review-loop" || bundle.Metadata.DisplayName != "Code review loop" {
		t.Fatalf("metadata not preserved: %+v", bundle.Metadata)
	}

	if bundle.Metadata.ExportedFrom != testExportedFrom() {
		t.Fatalf("exportedFrom = %+v", bundle.Metadata.ExportedFrom)
	}

	if bundle.APIVersion != APIVersion || bundle.Kind != Kind || bundle.SchemaVersion != SchemaVersion {
		t.Fatalf("header not preserved: %+v", bundle)
	}

	if bundle.Tutorial {
		t.Fatalf("tutorial = true, want false")
	}

	digest, err := Digest(bundle.Document)
	if err != nil {
		t.Fatalf("Digest: %v", err)
	}

	if digest != bundle.Digest {
		t.Fatalf("digest %q does not match document digest %q", bundle.Digest, digest)
	}
}

func TestParseRejectsTamperedDigest(t *testing.T) {
	data := exportAgentLoop(t)

	tamperedDoc := mutateBundle(t, data, func(m map[string]any) {
		doc := m["document"].(map[string]any)
		doc["target"] = "codex"
		m["document"] = doc
	})

	_, err := ParseAndValidateBundle(tamperedDoc, ImportOptions{})
	if CodeOf(err) != CodeDigestMismatch {
		t.Fatalf("tampered document code = %q, want %q", CodeOf(err), CodeDigestMismatch)
	}

	tamperedDigest := mutateBundle(t, data, func(m map[string]any) {
		m["digest"] = "sha256:" + strings.Repeat("0", 64)
	})

	_, err = ParseAndValidateBundle(tamperedDigest, ImportOptions{})
	if CodeOf(err) != CodeDigestMismatch {
		t.Fatalf("tampered digest code = %q, want %q", CodeOf(err), CodeDigestMismatch)
	}
}

func TestParseRejectsOversizedBundle(t *testing.T) {
	data := make([]byte, MaxBundleBytes+1)

	_, err := ParseAndValidateBundle(data, ImportOptions{})
	if CodeOf(err) != CodeOversizedBundle {
		t.Fatalf("code = %q, want %q", CodeOf(err), CodeOversizedBundle)
	}
}

func TestParseRejectsOversizedDocument(t *testing.T) {
	padding := strings.Repeat("a", MaxDocumentBytes)
	doc := json.RawMessage(`{"target":"copilot","nodes":[],"pad":"` + padding + `"}`)

	digest, err := Digest(doc)
	if err != nil {
		t.Fatalf("Digest: %v", err)
	}

	bundle, err := Encode(Bundle{
		APIVersion: APIVersion,
		Kind:       Kind,
		Metadata: BundleMetadata{
			Name: "big", DisplayName: "Big", ExportedAt: exportedAt, ExportedFrom: testExportedFrom(),
		},
		AssemblyKind:  AssemblyKindAgent,
		SchemaVersion: SchemaVersion,
		Document:      doc,
		Digest:        digest,
	})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}

	_, err = ParseAndValidateBundle(bundle, ImportOptions{})
	if CodeOf(err) != CodeOversizedDocument {
		t.Fatalf("code = %q, want %q", CodeOf(err), CodeOversizedDocument)
	}
}

func TestEncodeRejectsOversizedBundle(t *testing.T) {
	doc := json.RawMessage(`{"target":"copilot","nodes":[]}`)

	_, err := Encode(Bundle{
		Metadata: BundleMetadata{Description: strings.Repeat("a", MaxBundleBytes)},
		Document: doc,
	})
	if CodeOf(err) != CodeOversizedBundle {
		t.Fatalf("code = %q, want %q", CodeOf(err), CodeOversizedBundle)
	}
}

func TestParseRejectsUnknownFields(t *testing.T) {
	data := mutateBundle(t, exportAgentLoop(t), func(m map[string]any) {
		m["extra"] = true
	})

	_, err := ParseAndValidateBundle(data, ImportOptions{})
	if CodeOf(err) != CodeInvalidBundle {
		t.Fatalf("code = %q, want %q", CodeOf(err), CodeInvalidBundle)
	}
}

func TestParseRejectsTrailingData(t *testing.T) {
	data := append(exportAgentLoop(t), []byte(` {}`)...)

	_, err := ParseAndValidateBundle(data, ImportOptions{})
	if CodeOf(err) != CodeInvalidBundle {
		t.Fatalf("code = %q, want %q", CodeOf(err), CodeInvalidBundle)
	}
}

func TestParseRejectsInvalidHeader(t *testing.T) {
	data := mutateBundle(t, exportAgentLoop(t), func(m map[string]any) {
		m["kind"] = "NotABundle"
	})

	_, err := ParseAndValidateBundle(data, ImportOptions{})
	if CodeOf(err) != CodeInvalidBundle {
		t.Fatalf("code = %q, want %q", CodeOf(err), CodeInvalidBundle)
	}

	data = mutateBundle(t, exportAgentLoop(t), func(m map[string]any) {
		m["assemblyKind"] = "Pulumi"
	})

	_, err = ParseAndValidateBundle(data, ImportOptions{})
	if CodeOf(err) != CodeInvalidAssemblyKind {
		t.Fatalf("code = %q, want %q", CodeOf(err), CodeInvalidAssemblyKind)
	}
}

func TestParseRejectsUnknownDocumentFields(t *testing.T) {
	doc := mutateDocument(t, builtInDocument(t, "agent-code-review-loop.json"), func(m map[string]any) {
		m["surprise"] = "value"
	})

	_, err := ParseAndValidateBundle(exportAgentLoopWithDocument(t, doc), ImportOptions{})
	if err == nil {
		t.Fatalf("expected an error for an unknown document field")
	}
}

func exportAgentLoopWithDocument(t *testing.T, doc json.RawMessage) []byte {
	t.Helper()

	digest, err := Digest(doc)
	if err != nil {
		t.Fatalf("Digest: %v", err)
	}

	data, err := Encode(Bundle{
		APIVersion: APIVersion,
		Kind:       Kind,
		Metadata: BundleMetadata{
			Name: "loop", DisplayName: "Loop", ExportedAt: exportedAt, ExportedFrom: testExportedFrom(),
		},
		AssemblyKind:  AssemblyKindAgent,
		SchemaVersion: SchemaVersion,
		Document:      doc,
		Digest:        digest,
	})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}

	return data
}

func TestParseRejectsInvalidMetadata(t *testing.T) {
	data := mutateBundle(t, exportAgentLoop(t), func(m map[string]any) {
		meta := m["metadata"].(map[string]any)
		meta["name"] = "../etc"
		m["metadata"] = meta
	})

	_, err := ParseAndValidateBundle(data, ImportOptions{})
	if CodeOf(err) != CodeInvalidMetadata {
		t.Fatalf("code = %q, want %q", CodeOf(err), CodeInvalidMetadata)
	}
}

func TestExportRejectsInvalidAssemblyKind(t *testing.T) {
	_, err := ExportBundle(ExportInput{
		Name:         "bad",
		DisplayName:  "Bad",
		AssemblyKind: "Pulumi",
		Document:     builtInDocument(t, "agent-code-review-loop.json"),
		ExportedFrom: testExportedFrom(),
		ExportedAt:   exportedAt,
	})
	if CodeOf(err) != CodeInvalidAssemblyKind {
		t.Fatalf("code = %q, want %q", CodeOf(err), CodeInvalidAssemblyKind)
	}
}

func TestExportRejectsInvalidMetadata(t *testing.T) {
	_, err := ExportBundle(ExportInput{
		Name:         "bad name",
		DisplayName:  "Bad",
		AssemblyKind: AssemblyKindAgent,
		Document:     builtInDocument(t, "agent-code-review-loop.json"),
		ExportedFrom: testExportedFrom(),
		ExportedAt:   exportedAt,
	})
	if CodeOf(err) != CodeInvalidMetadata {
		t.Fatalf("code = %q, want %q", CodeOf(err), CodeInvalidMetadata)
	}
}

func TestExportStripsSensitiveVariableDefault(t *testing.T) {
	doc := json.RawMessage(`{
		"schemaVersion": "assembly.export.v1",
		"variables": [
			{"nodeId": "token", "name": "token", "type": {"kind": "string"}, "hasDefault": true,
				"default": {"kind": "string", "literal": "\"hunter2\""}}
		],
		"modules": [],
		"providers": []
	}`)

	doc = mutateDocument(t, doc, func(m map[string]any) {
		vars := m["variables"].([]any)
		vars[0].(map[string]any)["sensitive"] = true
	})

	bundle, err := ExportBundle(ExportInput{
		Name:         "secrets",
		DisplayName:  "Secrets",
		AssemblyKind: AssemblyKindTofu,
		Document:     doc,
		ExportedFrom: testExportedFrom(),
		ExportedAt:   exportedAt,
	})
	if err != nil {
		t.Fatalf("ExportBundle: %v", err)
	}

	parsed, err := ParseAndValidateBundle(bundle, ImportOptions{})
	if err != nil {
		t.Fatalf("ParseAndValidateBundle: %v", err)
	}

	if strings.Contains(string(parsed.Document), "hunter2") {
		t.Fatalf("sensitive default was not stripped: %s", parsed.Document)
	}
}

func TestExportStripsSensitiveModuleLiteral(t *testing.T) {
	contract := hclschema.Contract{
		SchemaVersion: "assembly.module.v1",
		Module: hclschema.ContractModule{
			Namespace: testNamespace, Name: testModuleName, Provider: "aws", Version: "1.0.0",
		},
		Variables: []hclschema.ContractVariable{
			{Name: "api_key", Type: json.RawMessage(`"string"`), Sensitive: true},
		},
		Outputs:       []hclschema.ContractOutput{},
		Compatibility: hclschema.Compatibility{Grade: "full"},
		Provenance:    hclschema.Provenance{DerivedAt: exportedAt.Format(time.RFC3339)},
	}

	doc := json.RawMessage(`{
		"schemaVersion": "assembly.export.v1",
		"variables": [],
		"modules": [{
			"nodeId": "vault",
			"namespace": "acme",
			"name": "vault",
			"version": "1.0.0",
			"localName": "vault",
			"values": {
				"api_key": {"kind": "scalar", "value": {"mode": "literal", "literal": "\"s3cr3t-literal\""}}
			},
			"multiplicity": {"kind": "none"}
		}],
		"providers": []
	}`)

	bundle, err := ExportBundle(ExportInput{
		Name:            "vault-module",
		DisplayName:     "Vault",
		AssemblyKind:    AssemblyKindTofu,
		Document:        doc,
		ModuleContracts: map[string]hclschema.Contract{testModuleName: contract},
		ExportedFrom:    testExportedFrom(),
		ExportedAt:      exportedAt,
	})
	if err != nil {
		t.Fatalf("ExportBundle: %v", err)
	}

	if strings.Contains(string(bundle), "s3cr3t-literal") {
		t.Fatalf("sensitive module literal was not stripped")
	}
}

func TestExportKeepsNonSensitiveModuleLiteral(t *testing.T) {
	contract := hclschema.Contract{
		SchemaVersion: "assembly.module.v1",
		Module:        hclschema.ContractModule{Namespace: testNamespace, Name: "vault", Provider: "aws", Version: "1.0.0"},
		Variables:     []hclschema.ContractVariable{{Name: "region", Type: json.RawMessage(`"string"`)}},
		Outputs:       []hclschema.ContractOutput{},
		Compatibility: hclschema.Compatibility{Grade: "full"},
		Provenance:    hclschema.Provenance{DerivedAt: exportedAt.Format(time.RFC3339)},
	}

	doc := json.RawMessage(`{
		"schemaVersion": "assembly.export.v1",
		"variables": [],
		"modules": [{
			"nodeId": "vault",
			"namespace": "acme",
			"name": "vault",
			"version": "1.0.0",
			"localName": "vault",
			"values": {
				"region": {"kind": "scalar", "value": {"mode": "literal", "literal": "\"us-east-1\""}}
			},
			"multiplicity": {"kind": "none"}
		}],
		"providers": []
	}`)

	bundle, err := ExportBundle(ExportInput{
		Name:            "vault-region",
		DisplayName:     "Vault",
		AssemblyKind:    AssemblyKindTofu,
		Document:        doc,
		ModuleContracts: map[string]hclschema.Contract{testModuleName: contract},
		ExportedFrom:    testExportedFrom(),
		ExportedAt:      exportedAt,
	})
	if err != nil {
		t.Fatalf("ExportBundle: %v", err)
	}

	if !strings.Contains(string(bundle), "us-east-1") {
		t.Fatalf("non-sensitive module literal was stripped")
	}
}

func TestSanitizeMetadata(t *testing.T) {
	meta, err := SanitizeMetadata(BundleMetadata{
		Name:         "ok-name",
		DisplayName:  "Hello\x00 <script>alert(1)</script>World\x07",
		Description:  "Line one\nLine two\x01 <script src=x></script>",
		Tags:         []string{"dup", "dup", " two "},
		ExportedFrom: ExportedFrom{Host: "opendepot.example.com:8443", Namespace: "platform", Name: "root"},
	})
	if err != nil {
		t.Fatalf("SanitizeMetadata: %v", err)
	}

	if strings.ContainsAny(meta.DisplayName, "\x00\x07") || strings.Contains(strings.ToLower(meta.DisplayName), "script") {
		t.Fatalf("displayName not sanitized: %q", meta.DisplayName)
	}

	if strings.Contains(strings.ToLower(meta.Description), "script") || strings.Contains(meta.Description, "\x01") {
		t.Fatalf("description not sanitized: %q", meta.Description)
	}

	if !strings.Contains(meta.Description, "Line one\nLine two") {
		t.Fatalf("description lost its line break: %q", meta.Description)
	}

	if strings.Join(meta.Tags, ",") != "dup,two" {
		t.Fatalf("tags = %v, want trimmed and deduplicated", meta.Tags)
	}
}

func TestSanitizeMetadataRejectsUnsafeValues(t *testing.T) {
	valid := BundleMetadata{
		Name:         "ok",
		DisplayName:  "OK",
		ExportedFrom: ExportedFrom{Host: "host.example.com", Namespace: "ns", Name: "name"},
	}

	cases := map[string]func(*BundleMetadata){
		"bad name":          func(m *BundleMetadata) { m.Name = "Bad Name" },
		"empty display":     func(m *BundleMetadata) { m.DisplayName = "" },
		"long display":      func(m *BundleMetadata) { m.DisplayName = strings.Repeat("a", maxDisplayNameRunes+1) },
		"long description":  func(m *BundleMetadata) { m.Description = strings.Repeat("a", maxDescriptionRunes+1) },
		"too many tags":     func(m *BundleMetadata) { m.Tags = make([]string, maxTags+1) },
		"uppercase tag":     func(m *BundleMetadata) { m.Tags = []string{"Alpha"} },
		"script-only tag":   func(m *BundleMetadata) { m.Tags = []string{"<script>x</script>"} },
		"traversal host":    func(m *BundleMetadata) { m.ExportedFrom.Host = "../evil" },
		"bad exported ns":   func(m *BundleMetadata) { m.ExportedFrom.Namespace = "Bad_NS" },
		"bad exported name": func(m *BundleMetadata) { m.ExportedFrom.Name = "../name" },
	}

	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			meta := valid
			meta.ExportedFrom = valid.ExportedFrom
			mutate(&meta)

			_, err := SanitizeMetadata(meta)
			if CodeOf(err) != CodeInvalidMetadata {
				t.Fatalf("code = %q, want %q (err=%v)", CodeOf(err), CodeInvalidMetadata, err)
			}
		})
	}
}

func TestSanitizeMetadataAcceptsBoundaries(t *testing.T) {
	_, err := SanitizeMetadata(BundleMetadata{
		Name:         "ok",
		DisplayName:  strings.Repeat("a", maxDisplayNameRunes),
		Description:  strings.Repeat("a", maxDescriptionRunes),
		Tags:         []string{"one"},
		ExportedFrom: ExportedFrom{Host: "host.example.com", Namespace: "ns", Name: "name"},
	})
	if err != nil {
		t.Fatalf("SanitizeMetadata at the limits: %v", err)
	}
}

func TestRemapNamespacesAgent(t *testing.T) {
	doc := builtInDocument(t, "agent-code-review-loop.json")

	remapped, err := RemapNamespaces(AssemblyKindAgent, doc, map[string]string{testNamespace: "team-a"})
	if err != nil {
		t.Fatalf("RemapNamespaces: %v", err)
	}

	refs, err := References(AssemblyKindAgent, remapped)
	if err != nil {
		t.Fatalf("References: %v", err)
	}

	for _, ref := range refs {
		if ref.Namespace != "team-a" {
			t.Fatalf("namespace not remapped: %+v", ref)
		}
	}
}

func TestRemapNamespacesTofu(t *testing.T) {
	doc := builtInDocument(t, "tofu-lambda-for-each.json")

	remapped, err := RemapNamespaces(AssemblyKindTofu, doc, map[string]string{"terraform-aws-modules": "tf-mods"})
	if err != nil {
		t.Fatalf("RemapNamespaces: %v", err)
	}

	namespaces, err := Namespaces(AssemblyKindTofu, remapped)
	if err != nil {
		t.Fatalf("Namespaces: %v", err)
	}

	joined := strings.Join(namespaces, ",")
	if strings.Contains(joined, "terraform-aws-modules") || !strings.Contains(joined, "tf-mods") {
		t.Fatalf("namespaces after remap = %v", namespaces)
	}
}

func TestRemapNamespacesRejectsInvalidNamespace(t *testing.T) {
	doc := builtInDocument(t, "agent-code-review-loop.json")

	_, err := RemapNamespaces(AssemblyKindAgent, doc, map[string]string{testNamespace: "Bad_NS"})
	if CodeOf(err) != CodeInvalidNamespace {
		t.Fatalf("code = %q, want %q", CodeOf(err), CodeInvalidNamespace)
	}
}

func TestRemapNamespacesRejectsInvalidDocument(t *testing.T) {
	_, err := RemapNamespaces(AssemblyKindAgent, json.RawMessage(`[1,2]`), map[string]string{testNamespace: "x"})
	if err == nil {
		t.Fatalf("expected an error for a non-object document")
	}
}

func TestBundleRemapUpdatesDigest(t *testing.T) {
	bundle, err := ParseAndValidateBundle(exportAgentLoop(t), ImportOptions{})
	if err != nil {
		t.Fatalf("ParseAndValidateBundle: %v", err)
	}

	if err := bundle.Remap(map[string]string{testNamespace: "team-b"}); err != nil {
		t.Fatalf("Remap: %v", err)
	}

	digest, err := Digest(bundle.Document)
	if err != nil {
		t.Fatalf("Digest: %v", err)
	}

	if digest != bundle.Digest {
		t.Fatalf("digest after remap = %q, want %q", bundle.Digest, digest)
	}

	if err := bundle.Remap(map[string]string{"team-b": "Not Valid"}); CodeOf(err) != CodeInvalidNamespace {
		t.Fatalf("invalid remap code = %q", CodeOf(err))
	}
}

func TestPlaceholderRules(t *testing.T) {
	tutorial := builtInDocument(t, "tutorial-agent-basics.json")

	diags, err := ValidateDocument(AssemblyKindAgent, true, tutorial, ValidateOptions{})
	if err != nil {
		t.Fatalf("ValidateDocument tutorial: %v", err)
	}

	if HasErrors(diags) {
		t.Fatalf("tutorial agent should accept placeholders: %+v", diags)
	}

	diags, err = ValidateDocument(AssemblyKindAgent, false, tutorial, ValidateOptions{})
	if err != nil {
		t.Fatalf("ValidateDocument non-tutorial: %v", err)
	}

	if !HasErrors(diags) {
		t.Fatalf("non-tutorial agent with placeholders should fail")
	}

	tofu := builtInDocument(t, "tutorial-tofu-basics.json")

	diags, err = ValidateDocument(AssemblyKindTofu, false, tofu, ValidateOptions{})
	if err != nil {
		t.Fatalf("ValidateDocument tofu non-tutorial: %v", err)
	}

	if !HasErrors(diags) || !hasCode(diags, CodePlaceholderNotAllowed) {
		t.Fatalf("non-tutorial tofu with placeholders should report %s: %+v", CodePlaceholderNotAllowed, diags)
	}

	if err := CheckFileExport(AssemblyKindTofu, tofu); CodeOf(err) != CodePlaceholderNotExportable {
		t.Fatalf("file export code = %q, want %q", CodeOf(err), CodePlaceholderNotExportable)
	}

	if err := CheckFileExport(AssemblyKindAgent, tutorial); CodeOf(err) != CodePlaceholderNotExportable {
		t.Fatalf("agent file export code = %q, want %q", CodeOf(err), CodePlaceholderNotExportable)
	}

	if err := CheckFileExport(AssemblyKindAgent, builtInDocument(t, "agent-code-review-loop.json")); err != nil {
		t.Fatalf("CheckFileExport non-placeholder agent: %v", err)
	}

	bundle := exportTutorialTofu(t, tofu)

	if _, err := ParseAndValidateBundle(bundle, ImportOptions{}); err != nil {
		t.Fatalf("tutorial bundle should import: %v", err)
	}

	nonTutorial := mutateBundle(t, bundle, func(m map[string]any) {
		m["tutorial"] = false
	})

	if _, err := ParseAndValidateBundle(nonTutorial, ImportOptions{}); CodeOf(err) != CodeInvalidDocument {
		t.Fatalf("non-tutorial bundle code = %q, want %q", CodeOf(err), CodeInvalidDocument)
	}
}

func TestDanglingProviderBindingIsRejected(t *testing.T) {
	doc := mutateDocument(t, builtInDocument(t, "tutorial-tofu-basics.json"), func(m map[string]any) {
		modules := m["modules"].([]any)
		bindings := modules[0].(map[string]any)["providerBindings"].(map[string]any)
		bindings["aws"] = map[string]any{"providerNodeId": "missing"}
	})

	diags, err := ValidateDocument(AssemblyKindTofu, true, doc, ValidateOptions{})
	if err != nil {
		t.Fatalf("ValidateDocument: %v", err)
	}

	if !hasCode(diags, "dangling_provider_binding") {
		t.Fatalf("expected dangling_provider_binding: %+v", diags)
	}
}

func TestPlaceholderUnknownNode(t *testing.T) {
	doc := mutateDocument(t, builtInDocument(t, "tutorial-tofu-basics.json"), func(m map[string]any) {
		placeholders := m["placeholders"].(map[string]any)
		placeholders["ghost"] = map[string]any{"description": "not in the canvas"}
	})

	diags, err := ValidateDocument(AssemblyKindTofu, true, doc, ValidateOptions{})
	if err != nil {
		t.Fatalf("ValidateDocument: %v", err)
	}

	if !hasCode(diags, CodePlaceholderUnknownNode) {
		t.Fatalf("expected %s: %+v", CodePlaceholderUnknownNode, diags)
	}
}

func exportTutorialTofu(t *testing.T, doc json.RawMessage) []byte {
	t.Helper()

	bundle, err := ExportBundle(ExportInput{
		Name:         "tutorial-tofu-basics",
		DisplayName:  "Tutorial",
		AssemblyKind: AssemblyKindTofu,
		Tutorial:     true,
		Document:     doc,
		ExportedFrom: testExportedFrom(),
		ExportedAt:   exportedAt,
	})
	if err != nil {
		t.Fatalf("ExportBundle tutorial: %v", err)
	}

	return bundle
}

func TestReferencesAreSortedAndDeduplicated(t *testing.T) {
	doc := json.RawMessage(`{
		"target": "copilot",
		"nodes": [
			{"id": "b", "kind": "agent", "ref": {"namespace": "acme", "name": "zed", "version": "1.0.0"}, "entry": true},
			{"id": "a", "kind": "agent", "ref": {"namespace": "acme", "name": "alpha", "version": "1.0.0"}, "entry": false},
			{"id": "c", "kind": "agent", "ref": {"namespace": "acme", "name": "alpha", "version": "1.0.0"}, "entry": false}
		],
		"links": []
	}`)

	refs, err := References(AssemblyKindAgent, doc)
	if err != nil {
		t.Fatalf("References: %v", err)
	}

	if len(refs) != 2 {
		t.Fatalf("refs = %+v, want 2 after dedupe", refs)
	}

	if refs[0].Name != "alpha" || refs[1].Name != "zed" {
		t.Fatalf("refs not sorted: %+v", refs)
	}

	for _, ref := range refs {
		if ref.State != "Missing" {
			t.Fatalf("state = %q, want Missing", ref.State)
		}
	}
}

func TestReferencesRejectsUnknownKind(t *testing.T) {
	if _, err := References("Pulumi", json.RawMessage(`{}`)); CodeOf(err) != CodeInvalidAssemblyKind {
		t.Fatalf("code = %q", CodeOf(err))
	}

	if _, err := Namespaces("Pulumi", json.RawMessage(`{}`)); err == nil {
		t.Fatalf("Namespaces should reject an unknown kind")
	}
}

func TestTooManyReferences(t *testing.T) {
	modules := make([]string, 0, maxReferences+1)
	for i := 0; i <= maxReferences; i++ {
		id := strconv.Itoa(i)
		modules = append(modules, fmt.Sprintf(
			`{"nodeId":"m%[1]s","namespace":"acme","name":"mod%[1]s","version":"1.0.0","localName":"m%[1]s",`+
				`"values":{},"multiplicity":{"kind":"none"}}`, id,
		))
	}

	doc := json.RawMessage(`{"schemaVersion":"assembly.export.v1","variables":[],"modules":[` +
		strings.Join(modules, ",") + `],"providers":[]}`)

	_, err := References(AssemblyKindTofu, doc)
	if CodeOf(err) != CodeTooManyReferences {
		t.Fatalf("code = %q, want %q", CodeOf(err), CodeTooManyReferences)
	}
}

func TestErrorHelpers(t *testing.T) {
	if CodeOf(nil) != "" {
		t.Fatalf("CodeOf(nil) should be empty")
	}

	if CodeOf(json.Unmarshal([]byte(`{`), new(map[string]any))) != "" {
		t.Fatalf("CodeOf for a foreign error should be empty")
	}

	if DiagnosticsOf(nil) != nil {
		t.Fatalf("DiagnosticsOf(nil) should be nil")
	}

	diags := []v1alpha1.SchematicDiagnostic{{Code: "x", Severity: "Error", Message: "m"}}
	err := &Error{Code: CodeInvalidDocument, Message: "bad", Diagnostics: diags}

	if got := DiagnosticsOf(err); len(got) != 1 || got[0].Code != "x" {
		t.Fatalf("DiagnosticsOf = %+v", got)
	}

	if err.Error() == "" {
		t.Fatalf("Error() should not be empty")
	}
}

func TestDigestRejectsInvalidJSON(t *testing.T) {
	if _, err := Digest(json.RawMessage(`{`)); err == nil {
		t.Fatalf("Digest should reject invalid JSON")
	}
}

func hasCode(diags []v1alpha1.SchematicDiagnostic, code string) bool {
	for _, d := range diags {
		if d.Code == code {
			return true
		}
	}

	return false
}
