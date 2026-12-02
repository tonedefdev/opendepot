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

export interface AgentNodePosition {
  x: number;
  y: number;
}

export type AgentCanvasLayout = Record<string, AgentNodePosition>;

function isPosition(value: unknown): value is AgentNodePosition {
  return isRecord(value) && Number.isFinite(value.x) && Number.isFinite(value.y);
}

/**
 * Restores the canvas node positions stored beside a draft. Positions live in a `layout` field next to the
 * document rather than on the nodes, because the server rejects unknown node fields. `parseAgentDocument`
 * ignores the field, so it never reaches the export, advise, or Schematic payloads.
 */
export function parseAgentLayout(raw: string | null): AgentCanvasLayout {
  if (!raw) return {};
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!isRecord(parsed) || !isRecord(parsed.layout)) return {};
    const layout: AgentCanvasLayout = {};
    for (const [id, position] of Object.entries(parsed.layout)) {
      if (isPosition(position)) layout[id] = { x: position.x, y: position.y };
    }
    return layout;
  } catch {
    return {};
  }
}

export function loadAgentLayout(): AgentCanvasLayout {
  return parseAgentLayout(localStorage.getItem(AGENT_STORAGE_KEY));
}

/**
 * Saves a draft. Callers that load a document from elsewhere (the tour, a Schematic) omit `layout`, which
 * drops the old positions so the canvas lays the new graph out from scratch.
 */
export function saveAgentDocument(doc: AgentDocument, layout?: AgentCanvasLayout) {
  localStorage.setItem(AGENT_STORAGE_KEY, JSON.stringify(layout ? { ...doc, layout } : doc));
}

export function loadAssemblyKind(): AssemblyCanvasKind {
  const stored = localStorage.getItem(ASSEMBLY_KIND_STORAGE_KEY);
  return isAssemblyCanvasKind(stored) ? stored : "tofu";
}

export function saveAssemblyKind(kind: AssemblyCanvasKind) {
  localStorage.setItem(ASSEMBLY_KIND_STORAGE_KEY, kind);
}
