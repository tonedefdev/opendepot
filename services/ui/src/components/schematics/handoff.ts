import type { AgentDocument } from "@/components/assembly/agent/types";
import {
  parseAgentDocument,
  saveAgentDocument,
  saveAssemblyKind,
} from "@/components/assembly/agent/storage";
import {
  SCHEMATIC_SCHEMA_VERSION,
  type Schematic,
  type SchematicAssemblyKind,
  type SchematicBundle,
} from "@/lib/schematicsApi";

/** Canvas route the Schematic catalog hands users to after loading a document. */
export const ASSEMBLY_CANVAS_HREF = "/assembly";

/** Pending Tofu document consumed by the Tofu canvas on its next mount. */
export const TOFU_HANDOFF_STORAGE_KEY = "opendepot:assembly:schematic-handoff";

/** Warning shown before a handoff replaces the draft already stored in the canvas. */
export const CANVAS_REPLACE_WARNING =
  "Opening a Schematic replaces the draft currently stored in the Assembly Line canvas in this browser.";

/** Note shown with every export so users know what leaves the cluster. */
export const EXPORT_SENSITIVE_NOTE =
  "Sensitive defaults and literal sensitive values are stripped from the bundle on export. Review the file before sharing it.";

export function schematicDisplayName(schematic: Schematic): string {
  return schematic.spec.displayName || schematic.metadata.name;
}

/** Triggers a browser download for a Blob without leaving the page. */
export function downloadBlob(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = filename;
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  URL.revokeObjectURL(url);
}

/** Parses a bundle file chosen in the browser. Throws a user-facing Error when the shape is wrong. */
export function parseBundleText(text: string): SchematicBundle {
  let parsed: unknown;
  try {
    parsed = JSON.parse(text);
  } catch {
    throw new Error("The file is not valid JSON.");
  }
  if (!parsed || typeof parsed !== "object") {
    throw new Error("The file is not a Schematic bundle.");
  }
  const candidate = parsed as Partial<SchematicBundle>;
  if (
    candidate.schemaVersion !== SCHEMATIC_SCHEMA_VERSION ||
    (candidate.assemblyKind !== "Tofu" && candidate.assemblyKind !== "Agent") ||
    !candidate.metadata ||
    typeof candidate.metadata.name !== "string" ||
    candidate.document === undefined
  ) {
    throw new Error("The file is not a Schematic bundle for this release.");
  }
  return candidate as SchematicBundle;
}

/** Converts a Schematic into the Agent canvas draft. Returns null for Tofu documents. */
export function agentDocumentFromSchematic(schematic: Schematic): AgentDocument | null {
  if (schematic.spec.assemblyKind !== "Agent") {
    return null;
  }
  return parseAgentDocument(JSON.stringify(schematic.spec.document));
}

/**
 * Stores the Schematic in the canvas draft storage so the canvas picks it up on navigation.
 * Agent documents are written immediately. Tofu documents are queued for the Tofu canvas.
 */
export function openSchematicInCanvas(
  kind: SchematicAssemblyKind,
  document: unknown,
  tutorial: boolean,
): void {
  if (kind === "Agent") {
    saveAgentDocument({ ...parseAgentDocument(JSON.stringify(document)), tutorial });
    saveAssemblyKind("agent");
    return;
  }
  localStorage.setItem(TOFU_HANDOFF_STORAGE_KEY, JSON.stringify({ document, tutorial }));
  saveAssemblyKind("tofu");
}
