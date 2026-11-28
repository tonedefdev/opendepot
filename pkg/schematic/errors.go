package schematic

import (
	"errors"
	"fmt"

	"github.com/tonedefdev/opendepot/api/v1alpha1"
)

// Stable error codes. Clients match on these strings, so they must not change.
const (
	CodeOversizedBundle          = "oversized_bundle"
	CodeOversizedDocument        = "oversized_document"
	CodeInvalidBundle            = "invalid_bundle"
	CodeInvalidAssemblyKind      = "invalid_assembly_kind"
	CodeDigestMismatch           = "digest_mismatch"
	CodeInvalidMetadata          = "invalid_metadata"
	CodeInvalidDocument          = "invalid_document"
	CodeInvalidNamespace         = "invalid_namespace"
	CodeTooManyReferences        = "too_many_references"
	CodePlaceholderNotAllowed    = "placeholder_not_allowed"
	CodePlaceholderNotExportable = "placeholder_not_exportable"
	CodePlaceholderUnknownNode   = "placeholder_unknown_node"
)

// Error is a failure with a stable code. Diagnostics carry the rule violations behind an invalid document.
type Error struct {
	Code        string
	Message     string
	Diagnostics []v1alpha1.SchematicDiagnostic
}

// Error implements the error interface. The message never contains document content.
func (e *Error) Error() string {
	return fmt.Sprintf("schematic: %s: %s", e.Code, e.Message)
}

// CodeOf returns the stable code of err, or "" when err is not an *Error.
func CodeOf(err error) string {
	var target *Error
	if errors.As(err, &target) {
		return target.Code
	}

	return ""
}

// DiagnosticsOf returns the diagnostics attached to err, or nil when err is not an *Error.
func DiagnosticsOf(err error) []v1alpha1.SchematicDiagnostic {
	var target *Error
	if errors.As(err, &target) {
		return target.Diagnostics
	}

	return nil
}

func newError(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

func wrapError(code string, err error) *Error {
	return &Error{Code: code, Message: err.Error()}
}
