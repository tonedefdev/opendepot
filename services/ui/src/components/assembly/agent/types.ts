/**
 * Agent assembly document types. These mirror the Go types in
 * `pkg/agentassembly/model.go` and the JSON shapes used by
 * `services/server/ui_agent_assembly.go`.
 */

export type AgentNodeKind = "agent" | "skill" | "mcpServer";
export type AgentLinkType = "uses" | "calls" | "delegates" | "retry";
export type AgentDelegateMode = "subagent" | "handoff" | "parallel";
export type AgentDelegateContext = "task-only" | "summary" | "full-transcript" | "outputs";
export type AgentExportTarget = "copilot" | "claude" | "codex" | "grok" | "antigravity" | "agents-md";

export const AGENT_EXPORT_TARGETS: readonly AgentExportTarget[] = [
  "copilot",
  "claude",
  "codex",
  "grok",
  "antigravity",
  "agents-md",
];
export const AGENT_DELEGATE_MODES: readonly AgentDelegateMode[] = ["subagent", "handoff", "parallel"];
export const AGENT_DELEGATE_CONTEXTS: readonly AgentDelegateContext[] = [
  "task-only",
  "summary",
  "full-transcript",
  "outputs",
];

export const AGENT_MAX_DEPTH = 5;
export const AGENT_MAX_FANOUT = 8;
export const AGENT_MAX_ITERATIONS = 10;
export const AGENT_MAX_UNTIL_CHARS = 512;

export interface AgentRef {
  namespace: string;
  name: string;
  version: string;
}

export interface AgentNode {
  id: string;
  kind: AgentNodeKind;
  ref: AgentRef;
  entry?: boolean;
  label?: string;
  placeholder?: boolean;
}

export interface AgentDecision {
  decidedBy: "jev" | "user";
  model: string;
  probabilities: { subagent: number; handoff: number; parallel: number };
  confidence: number;
  riskFlags?: string[];
  decidedAt: string;
}

export interface AgentLink {
  id: string;
  from: string;
  to: string;
  type: AgentLinkType;
  tools?: string[];
  mode?: AgentDelegateMode;
  context?: AgentDelegateContext;
  outputs?: string[];
  group?: string;
  maxIterations?: number;
  until?: string;
  decision?: AgentDecision;
}

export interface AgentDocument {
  nodes: AgentNode[];
  links: AgentLink[];
  target: AgentExportTarget;
  tutorial?: boolean;
}

/** Stable diagnostic codes shared with `pkg/agentassembly`. */
export type AgentDiagnosticCode =
  | "entry_count"
  | "delegate_cycle"
  | "retry_not_ancestor"
  | "retry_iterations"
  | "handoff_return"
  | "leaf_outgoing"
  | "link_kind"
  | "depth_limit"
  | "fanout_limit"
  | "parallel_group"
  | "context_outputs"
  | "ref_unresolved"
  | "placeholder_not_exportable"
  | "risk_full_transcript";

export type AgentDiagnosticSeverity = "error" | "warning";

export interface AgentDiagnostic {
  code: AgentDiagnosticCode | string;
  severity?: AgentDiagnosticSeverity;
  message: string;
  path?: string;
  nodeId?: string;
}

/** One advisory per delegates or retry link, as returned by the advise endpoint. */
export interface AgentAdvisory {
  linkId: string;
  from: string;
  to: string;
  type: AgentLinkType;
  source: "jev" | "deterministic";
  mode?: AgentDelegateMode;
  context?: AgentDelegateContext;
  exfiltrationProbability?: number;
  overlapProbability?: number;
  riskFlags?: string[];
  /** Mode probabilities. The current server does not return these; the UI renders them only when present. */
  probabilities?: { subagent: number; handoff: number; parallel: number };
}

export interface AgentAdviseResponse {
  model?: string;
  fallback: boolean;
  notice?: string;
  advisories: AgentAdvisory[];
  diagnostics: AgentDiagnostic[];
}

export interface AgentExportErrorResponse {
  error: string;
  message: string;
  diagnostics?: AgentDiagnostic[];
}

export const EMPTY_AGENT_DOCUMENT: AgentDocument = {
  nodes: [],
  links: [],
  target: "copilot",
};
