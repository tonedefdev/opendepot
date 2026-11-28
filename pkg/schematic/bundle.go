package schematic

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"time"
)

// Bundle format constants.
const (
	// MediaType is the media type of a Schematic bundle.
	MediaType = "application/vnd.opendepot.schematic.v1+json"

	// APIVersion and Kind identify a Schematic bundle.
	APIVersion = "opendepot.defdev.io/v1alpha1"
	Kind       = "SchematicBundle"

	// SchemaVersion is the version of the Schematic document format.
	SchemaVersion = "opendepot.schematic.v1"

	// AssemblyKindTofu and AssemblyKindAgent are the assembly kinds that a document can describe.
	AssemblyKindTofu  = "Tofu"
	AssemblyKindAgent = "Agent"

	// MaxBundleBytes is the largest bundle that the library accepts.
	MaxBundleBytes = 512 << 10

	// MaxDocumentBytes is the largest document that the library accepts.
	MaxDocumentBytes = 256 << 10
)

// Bundle is the portable form of a Schematic.
type Bundle struct {
	APIVersion    string          `json:"apiVersion"`
	Kind          string          `json:"kind"`
	Metadata      BundleMetadata  `json:"metadata"`
	AssemblyKind  string          `json:"assemblyKind"`
	SchemaVersion string          `json:"schemaVersion"`
	Tutorial      bool            `json:"tutorial,omitempty"`
	Document      json.RawMessage `json:"document"`
	Digest        string          `json:"digest"`
}

// BundleMetadata describes a bundle. Its strings are sanitized on export and again on import.
type BundleMetadata struct {
	Name         string       `json:"name"`
	DisplayName  string       `json:"displayName"`
	Description  string       `json:"description,omitempty"`
	Tags         []string     `json:"tags,omitempty"`
	ExportedAt   time.Time    `json:"exportedAt"`
	ExportedFrom ExportedFrom `json:"exportedFrom"`
}

// ExportedFrom records where a bundle was exported from.
type ExportedFrom struct {
	Host       string `json:"host"`
	Namespace  string `json:"namespace"`
	Name       string `json:"name"`
	Generation int64  `json:"generation"`
}

// Encode returns the JSON form of b. It fails with oversized_bundle when the result is larger than MaxBundleBytes.
func Encode(b Bundle) ([]byte, error) {
	data, err := json.Marshal(b)
	if err != nil {
		return nil, wrapError(CodeInvalidBundle, err)
	}

	if len(data) > MaxBundleBytes {
		return nil, newError(CodeOversizedBundle, "bundle is %d bytes, the limit is %d", len(data), MaxBundleBytes)
	}

	return data, nil
}

// decodeStrict decodes exactly one JSON value into v. It rejects unknown fields and trailing data.
func decodeStrict(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	if err := dec.Decode(v); err != nil {
		return err
	}

	if _, err := dec.Token(); err != io.EOF {
		return errTrailingData
	}

	return nil
}

var errTrailingData = errors.New("unexpected data after the JSON value")
