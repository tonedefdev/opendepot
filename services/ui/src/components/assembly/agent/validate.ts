import type { AgentDiagnostic, AgentDocument, AgentLink, AgentNode } from "./types";
import { AGENT_MAX_DEPTH, AGENT_MAX_FANOUT, AGENT_MAX_ITERATIONS, AGENT_MAX_UNTIL_CHARS } from "./types";

export interface AgentValidationOptions {
  /** MCP server keys (`namespace/name`) flagged for exfiltration risk by scans or Jev. */
  flaggedMcpServers?: ReadonlySet<string>;
}

type Adjacency = Map<string, string[]>;

function addEdge(map: Adjacency, from: string, to: string) {
  const list = map.get(from);
  if (list) {
    list.push(to);
  } else {
    map.set(from, [to]);
  }
}

/** Returns the nodes reachable from `start` through one or more edges of `adj`. */
export function reachableFrom(adj: Adjacency, start: string): Set<string> {
  const seen = new Set<string>();
  const stack = [...(adj.get(start) ?? [])];
  while (stack.length > 0) {
    const id = stack.pop() as string;
    if (seen.has(id)) {
      continue;
    }
    seen.add(id);
    stack.push(...(adj.get(id) ?? []));
  }
  return seen;
}

function linkPath(link: AgentLink): string {
  return `links/${link.id}`;
}

function diag(
  code: string,
  message: string,
  extra: Partial<Pick<AgentDiagnostic, "nodeId" | "path">> = {},
  severity: "error" | "warning" = "error",
): AgentDiagnostic {
  return { code, severity, message, ...extra };
}

/** Checks the link type, the endpoint kinds, and the leaf rule for one link. Returns null when the link is well formed. */
function checkLinkShape(link: AgentLink, nodes: Map<string, AgentNode>): AgentDiagnostic | null {
  const from = nodes.get(link.from);
  const to = nodes.get(link.to);
  if (!from || !to) {
    return null;
  }
  if (from.kind !== "agent") {
    return diag(
      "leaf_outgoing",
      `${from.kind} node "${from.id}" cannot have outgoing links.`,
      { nodeId: from.id, path: linkPath(link) },
    );
  }
  const expected: Record<AgentLink["type"], AgentNode["kind"]> = {
    uses: "skill",
    calls: "mcpServer",
    delegates: "agent",
    retry: "agent",
  };
  if (to.kind !== expected[link.type]) {
    return diag(
      "link_kind",
      `A ${link.type} link must point to a ${expected[link.type]} node, not ${to.kind}.`,
      { nodeId: from.id, path: linkPath(link) },
    );
  }
  return null;
}

function checkRetryLink(link: AgentLink): AgentDiagnostic[] {
  const diags: AgentDiagnostic[] = [];
  const iterations = link.maxIterations;
  if (
    iterations === undefined ||
    !Number.isInteger(iterations) ||
    iterations < 1 ||
    iterations > AGENT_MAX_ITERATIONS
  ) {
    diags.push(
      diag("retry_iterations", `Retry link "${link.id}" needs maxIterations from 1 to ${AGENT_MAX_ITERATIONS}.`, {
        path: linkPath(link),
      }),
    );
  }
  if (link.until !== undefined && [...link.until].length > AGENT_MAX_UNTIL_CHARS) {
    diags.push(
      diag(
        "until_too_long",
        `Retry link "${link.id}" has an until condition longer than ${AGENT_MAX_UNTIL_CHARS} characters.`,
        { path: linkPath(link) },
      ),
    );
  }
  return diags;
}

function checkContextOutputs(link: AgentLink): AgentDiagnostic | null {
  const hasOutputs = (link.outputs ?? []).length > 0;
  if (link.context === "outputs" && !hasOutputs) {
    return diag("context_outputs", `Delegates link "${link.id}" uses context "outputs" but lists no outputs.`, {
      path: linkPath(link),
    });
  }
  if (link.context !== "outputs" && hasOutputs) {
    return diag("context_outputs", `Delegates link "${link.id}" lists outputs but its context is not "outputs".`, {
      path: linkPath(link),
    });
  }
  return null;
}

function checkParallelGroups(links: AgentLink[]): AgentDiagnostic[] {
  const groups = new Map<string, AgentLink[]>();
  for (const link of links) {
    if (link.type === "delegates" && link.group) {
      const members = groups.get(link.group) ?? [];
      members.push(link);
      groups.set(link.group, members);
    }
  }

  const diags: AgentDiagnostic[] = [];
  for (const [group, members] of groups) {
    const source = members[0].from;
    const offender = members.find((link) => link.from !== source || link.mode !== "parallel");
    if (offender) {
      diags.push(
        diag(
          "parallel_group",
          `Parallel group "${group}" needs every link to share one source agent and use mode "parallel".`,
          { path: linkPath(offender) },
        ),
      );
    }
  }
  return diags;
}

/** Warns when a full-transcript delegate also calls an MCP server flagged for exfiltration risk. */
function checkFullTranscript(
  link: AgentLink,
  nodes: Map<string, AgentNode>,
  callTargets: Adjacency,
  flagged: ReadonlySet<string>,
): AgentDiagnostic | null {
  if (link.type !== "delegates" || link.context !== "full-transcript") {
    return null;
  }
  for (const target of callTargets.get(link.to) ?? []) {
    const ref = nodes.get(target)?.ref;
    if (ref && flagged.has(`${ref.namespace}/${ref.name}`)) {
      return diag(
        "risk_full_transcript",
        `Delegates link "${link.id}" sends the full transcript to "${link.to}", which calls flagged MCP server "${ref.name}".`,
        { path: linkPath(link) },
        "warning",
      );
    }
  }
  return null;
}

/**
 * Validates an agent assembly document in the browser. The stable codes match `pkg/agentassembly`.
 * `ref_unresolved` is only produced by the server, so it is not checked here.
 */
export function validateAgentDocument(
  doc: AgentDocument,
  options: AgentValidationOptions = {},
): AgentDiagnostic[] {
  const diags: AgentDiagnostic[] = [];
  const nodes = new Map(doc.nodes.map((node) => [node.id, node]));

  const entries = doc.nodes.filter((node) => node.kind === "agent" && node.entry);
  if (entries.length !== 1) {
    diags.push(diag("entry_count", `Exactly one entry agent is required; found ${entries.length}.`));
  }

  for (const node of doc.nodes) {
    if (node.placeholder) {
      diags.push(
        diag("placeholder_not_exportable", `Placeholder "${node.id}" must be replaced before export.`, {
          nodeId: node.id,
        }),
      );
    }
  }

  const delegateAdj: Adjacency = new Map();
  const delegateRev: Adjacency = new Map();
  const callTargets: Adjacency = new Map();
  const fanout = new Map<string, number>();

  for (const link of doc.links) {
    if (link.type === "calls" && nodes.has(link.from) && nodes.has(link.to)) {
      addEdge(callTargets, link.from, link.to);
    }
  }

  const flagged = options.flaggedMcpServers ?? new Set<string>();
  for (const link of doc.links) {
    const shape = checkLinkShape(link, nodes);
    if (shape) {
      diags.push(shape);
      continue;
    }
    if (!nodes.has(link.from) || !nodes.has(link.to)) {
      continue;
    }

    if (link.type === "retry") {
      diags.push(...checkRetryLink(link));
    }
    if (link.type === "delegates") {
      const outputs = checkContextOutputs(link);
      if (outputs) {
        diags.push(outputs);
      }
      addEdge(delegateAdj, link.from, link.to);
      addEdge(delegateRev, link.to, link.from);
      fanout.set(link.from, (fanout.get(link.from) ?? 0) + 1);
    }
    const risk = checkFullTranscript(link, nodes, callTargets, flagged);
    if (risk) {
      diags.push(risk);
    }
  }

  for (const link of doc.links) {
    if (link.type === "delegates" && nodes.has(link.from) && nodes.has(link.to)) {
      if (link.from === link.to || reachableFrom(delegateAdj, link.to).has(link.from)) {
        diags.push(
          diag("delegate_cycle", `Delegates link "${link.id}" closes a cycle.`, {
            nodeId: link.from,
            path: linkPath(link),
          }),
        );
      }
    }
    if (link.type === "retry" && nodes.has(link.from) && nodes.has(link.to)) {
      if (!reachableFrom(delegateAdj, link.to).has(link.from)) {
        diags.push(
          diag(
            "retry_not_ancestor",
            `Retry link "${link.id}" must target an agent that reaches "${link.from}" through delegates links.`,
            { nodeId: link.from, path: linkPath(link) },
          ),
        );
      }
    }
    if (link.type === "delegates" && link.mode === "handoff" && nodes.has(link.to)) {
      const ancestors = reachableFrom(delegateRev, link.to);
      const descendants = reachableFrom(delegateAdj, link.to);
      const returns = [...ancestors].some((id) => descendants.has(id));
      if (returns) {
        diags.push(
          diag(
            "handoff_return",
            `Handoff target "${link.to}" can reach one of its ancestors through delegates links.`,
            { nodeId: link.to, path: linkPath(link) },
          ),
        );
      }
    }
  }

  diags.push(...checkParallelGroups(doc.links));

  for (const [agentId, count] of fanout) {
    if (count > AGENT_MAX_FANOUT) {
      diags.push(
        diag("fanout_limit", `Agent "${agentId}" has ${count} delegates links; the limit is ${AGENT_MAX_FANOUT}.`, {
          nodeId: agentId,
        }),
      );
    }
  }

  const depth = longestDelegationDepth(doc.nodes, delegateAdj, entries[0]?.id);
  for (const [id, d] of depth) {
    if (d > AGENT_MAX_DEPTH) {
      diags.push(
        diag("depth_limit", `Node "${id}" is ${d} delegation levels from the entry agent; the limit is ${AGENT_MAX_DEPTH}.`, {
          nodeId: id,
        }),
      );
    }
  }

  return diags;
}

/**
 * Longest delegates path from the entry agent to every reachable node. Relaxation is capped at the node count so
 * a cycle cannot loop forever; `delegate_cycle` reports the cycle itself.
 */
function longestDelegationDepth(
  nodes: AgentNode[],
  adj: Adjacency,
  entryId: string | undefined,
): Map<string, number> {
  const depth = new Map<string, number>();
  if (!entryId) {
    return depth;
  }
  depth.set(entryId, 0);
  const cap = nodes.length + 1;
  for (let pass = 0; pass < cap; pass++) {
    let changed = false;
    for (const [from, targets] of adj) {
      const base = depth.get(from);
      if (base === undefined) {
        continue;
      }
      for (const to of targets) {
        const next = base + 1;
        if (next > (depth.get(to) ?? -1) && next <= cap) {
          depth.set(to, next);
          changed = true;
        }
      }
    }
    if (!changed) {
      break;
    }
  }
  return depth;
}

/** True when any error-severity diagnostic blocks export. Warnings never block. */
export function hasBlockingDiagnostics(diagnostics: AgentDiagnostic[]): boolean {
  return diagnostics.some((item) => (item.severity ?? "error") === "error");
}
