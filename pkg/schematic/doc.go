/*
Copyright 2026 Tony Owens.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// Package schematic validates Schematic documents and moves them in and out of portable bundles.
//
// A Schematic document is either an agent assembly (assemblyKind "Agent", checked by pkg/agentassembly) or an
// OpenTofu assembly (assemblyKind "Tofu", checked by pkg/hclschema/assemblyexport). ValidateDocument dispatches to
// the matching validator and maps its diagnostics onto v1alpha1.SchematicDiagnostic.
//
// A bundle wraps a document with metadata and a sha256 digest of the canonical JSON of the document. ExportBundle
// sanitizes a document before it is bundled. ParseAndValidateBundle treats its input as untrusted and checks size
// limits, unknown fields, the digest, metadata, and the document itself.
package schematic
