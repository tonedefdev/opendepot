import type { AgentDelegateContext, AgentDelegateMode, AgentLink, AgentLinkType, AgentNode, AgentNodeKind } from "./types";

/** The node kind each link type must point at. Mirrors `checkLinkShape` in validate.ts. */
export const LINK_TARGET_KIND: Record<AgentLinkType, AgentNodeKind> = {
  uses: "skill",
  calls: "mcpServer",
  delegates: "agent",
  retry: "agent",
};

/** The link type a new connection gets from the kind of node it is dropped on. Agent targets start as delegates. */
export const DEFAULT_LINK_TYPE: Record<AgentNodeKind, AgentLinkType> = {
  skill: "uses",
  mcpServer: "calls",
  agent: "delegates",
};

export const NODE_ID_PREFIX: Record<AgentNodeKind, string> = {
  agent: "agent",
  skill: "skill",
  mcpServer: "mcp",
};

/** HCL-style prefix shown before a node name, matching `module.` and `provider.` on the Tofu canvas. */
export const NODE_PREFIX_LABEL: Record<AgentNodeKind, string> = {
  agent: "agent.",
  skill: "skill.",
  mcpServer: "mcp.",
};

export const NODE_KIND_LABEL: Record<AgentNodeKind, string> = {
  agent: "Agent",
  skill: "Skill",
  mcpServer: "MCP server",
};

/** Registry route segment for each node kind's detail page. */
export const NODE_ROUTE_KIND: Record<AgentNodeKind, string> = {
  agent: "agent",
  skill: "skill",
  mcpServer: "mcpserver",
};

/** Kind accents. Agents take the primary accent, skills the bridge hue, and MCP servers the provider amber. */
export const NODE_KIND_COLOR: Record<AgentNodeKind, string> = {
  agent: "var(--od-accent)",
  skill: "var(--od-assembly-variable)",
  mcpServer: "var(--mui-palette-warning-main)",
};

export const DELEGATE_MODE_HELP: Record<AgentDelegateMode, string> = {
  subagent: "Runs the task and returns control to the source agent.",
  handoff: "Transfers control to the target. The source does not resume.",
  parallel: "Runs alongside the other parallel delegates in the same group.",
};

export const DELEGATE_CONTEXT_HELP: Record<AgentDelegateContext, string> = {
  "task-only": "Only the delegated task.",
  summary: "A summary of the conversation so far.",
  "full-transcript": "The whole conversation. Review this for data exposure.",
  outputs: "Only the named outputs of the source agent.",
};

export function nextId(prefix: string, taken: Set<string>): string {
  let index = 1;
  while (taken.has(`${prefix}-${index}`)) {
    index += 1;
  }
  return `${prefix}-${index}`;
}

/** Type-specific fields a new link of `type` starts with. */
export function linkDefaults(type: AgentLinkType): Partial<AgentLink> {
  switch (type) {
    case "calls":
      return { tools: [] };
    case "delegates":
      return { mode: "subagent", context: "task-only" };
    case "retry":
      return { maxIterations: 1, until: "" };
    default:
      return {};
  }
}

/** Switches a link to another type, dropping fields that only applied to the old type. */
export function retypeLink(link: AgentLink, type: AgentLinkType): AgentLink {
  if (link.type === type) return link;
  return { id: link.id, from: link.from, to: link.to, type, ...linkDefaults(type) };
}

export function nodeDisplayName(node: AgentNode): string {
  return node.ref.name || node.label || node.id;
}

/** Compact edge label: the type plus the one or two fields that decide what the link does. */
export function linkSummary(link: AgentLink): string {
  switch (link.type) {
    case "uses":
      return "uses";
    case "calls": {
      const count = link.tools?.length ?? 0;
      if (count === 0) return "calls · all tools";
      return `calls · ${count} ${count === 1 ? "tool" : "tools"}`;
    }
    case "delegates": {
      const parts: string[] = [link.mode ?? "subagent", link.context ?? "task-only"];
      if (link.group) parts.push(link.group);
      return parts.join(" · ");
    }
    case "retry":
      return `retry ×${link.maxIterations ?? 1}`;
  }
}

/** Splits a comma-separated list, trimming entries and dropping empty ones. */
export function parseList(value: string): string[] {
  return value
    .split(",")
    .map((item) => item.trim())
    .filter((item) => item.length > 0);
}
