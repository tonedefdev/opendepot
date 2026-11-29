import { AGENT_EXPORT_TARGETS, EMPTY_AGENT_DOCUMENT, type AgentDocument } from "./types";

/** Each canvas kind keeps its own draft so switching between Tofu and Agent preserves both. */
export const AGENT_STORAGE_KEY = "opendepot:assembly:agent:v1";
export const ASSEMBLY_KIND_STORAGE_KEY = "opendepot:assembly:kind";
export const ASSEMBLY_KIND_EVENT = "opendepot:assembly:kind-change";

export type AssemblyCanvasKind = "tofu" | "agent";

export function isAssemblyCanvasKind(value: unknown): value is AssemblyCanvasKind {
  return value === "tofu" || value === "agent";
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** Restores a stored draft. Anything that does not look like a document falls back to an empty draft. */
export function parseAgentDocument(raw: string | null): AgentDocument {
  if (!raw) {
    return EMPTY_AGENT_DOCUMENT;
  }
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!isRecord(parsed) || !Array.isArray(parsed.nodes) || !Array.isArray(parsed.links)) {
      return EMPTY_AGENT_DOCUMENT;
    }
    const target = AGENT_EXPORT_TARGETS.find((item) => item === parsed.target) ?? "copilot";
    return {
      nodes: parsed.nodes as AgentDocument["nodes"],
      links: parsed.links as AgentDocument["links"],
      target,
      tutorial: parsed.tutorial === true,
    };
  } catch {
    return EMPTY_AGENT_DOCUMENT;
  }
}

export function loadAgentDocument(): AgentDocument {
  return parseAgentDocument(localStorage.getItem(AGENT_STORAGE_KEY));
}

export function saveAgentDocument(doc: AgentDocument) {
  localStorage.setItem(AGENT_STORAGE_KEY, JSON.stringify(doc));
}

export function loadAssemblyKind(): AssemblyCanvasKind {
  const stored = localStorage.getItem(ASSEMBLY_KIND_STORAGE_KEY);
  return isAssemblyCanvasKind(stored) ? stored : "tofu";
}

export function saveAssemblyKind(kind: AssemblyCanvasKind) {
  localStorage.setItem(ASSEMBLY_KIND_STORAGE_KEY, kind);
}
