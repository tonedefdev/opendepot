package schematic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tonedefdev/opendepot/api/v1alpha1"
)

const builtInDir = "../../chart/opendepot/files/schematics"

// loadBuiltIns returns the built-in Schematic specs keyed by file name.
func loadBuiltIns(t *testing.T) map[string]v1alpha1.SchematicSpec {
	t.Helper()

	paths, err := filepath.Glob(filepath.Join(builtInDir, "*.json"))
	if err != nil {
		t.Fatalf("glob built-in schematics: %v", err)
	}

	if len(paths) != 4 {
		t.Fatalf("expected 4 built-in schematics, found %d", len(paths))
	}

	specs := make(map[string]v1alpha1.SchematicSpec, len(paths))
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}

		var spec v1alpha1.SchematicSpec
		if err := decodeStrict(data, &spec); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}

		specs[filepath.Base(path)] = spec
	}

	return specs
}

func TestBuiltInSchematicsPassValidation(t *testing.T) {
	for name, spec := range loadBuiltIns(t) {
		t.Run(name, func(t *testing.T) {
			document := json.RawMessage(spec.Document.Raw)

			diags, err := ValidateDocument(spec.AssemblyKind, spec.Tutorial, document, ValidateOptions{})
			if err != nil {
				t.Fatalf("ValidateDocument: %v", err)
			}

			if HasErrors(diags) {
				t.Fatalf("built-in has error diagnostics: %+v", diags)
			}

			digest, err := Digest(document)
			if err != nil {
				t.Fatalf("Digest: %v", err)
			}

			if len(digest) != len("sha256:")+64 {
				t.Fatalf("unexpected digest %q", digest)
			}

			refs, err := References(spec.AssemblyKind, document)
			if err != nil {
				t.Fatalf("References: %v", err)
			}

			if len(refs) == 0 {
				t.Fatalf("expected references")
			}

			hasPlaceholder := false
			for _, ref := range refs {
				if ref.State == refStatePlaceholder {
					hasPlaceholder = true
				}
			}

			if hasPlaceholder != spec.Tutorial {
				t.Fatalf("placeholder references = %v, want tutorial = %v", hasPlaceholder, spec.Tutorial)
			}

			if spec.Tutorial {
				if err := CheckFileExport(spec.AssemblyKind, document); CodeOf(err) != CodePlaceholderNotExportable {
					t.Fatalf("tutorial file export code = %q, want %q", CodeOf(err), CodePlaceholderNotExportable)
				}
			} else if err := CheckFileExport(spec.AssemblyKind, document); err != nil {
				t.Fatalf("CheckFileExport: %v", err)
			}

			exported, err := ExportBundle(ExportInput{
				Name:         name[:len(name)-len(".json")],
				DisplayName:  spec.DisplayName,
				Description:  spec.Description,
				Tags:         spec.Tags,
				AssemblyKind: spec.AssemblyKind,
				Tutorial:     spec.Tutorial,
				Document:     document,
				ExportedFrom: ExportedFrom{Host: "opendepot.example.com", Namespace: "builtin", Name: "example"},
				ExportedAt:   time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			})
			if err != nil {
				t.Fatalf("ExportBundle: %v", err)
			}

			bundle, err := ParseAndValidateBundle(exported, ImportOptions{})
			if err != nil {
				t.Fatalf("ParseAndValidateBundle: %v", err)
			}

			exportedDigest, err := Digest(bundle.Document)
			if err != nil {
				t.Fatalf("Digest of exported document: %v", err)
			}

			if bundle.Digest != exportedDigest {
				t.Fatalf("bundle digest = %q, want %q", bundle.Digest, exportedDigest)
			}
		})
	}
}
