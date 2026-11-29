import { describe, expect, it } from "vitest";
import { hasBlockingDiagnostics, reachableFrom, validateAgentDocument } from "./validate";
import type { AgentDocument, AgentLink, AgentNode } from "./types";

const ref = { namespace: "acme", name: "x", version: "1.0.0" };

function agent(id: string, entry = false): AgentNode {
  return { id, kind: "agent", ref, entry, label: id };
}

function skill(id: string): AgentNode {
  return { id, kind: "skill", ref, label: id };
}

function mcp(id: string): AgentNode {
  return { id, kind: "mcpServer", ref, label: id };
}

function doc(nodes: AgentNode[], links: AgentLink[]): AgentDocument {
  return { nodes, links, target: "copilot" };
}

function codes(document: AgentDocument, options?: Parameters<typeof validateAgentDocument>[1]) {
  return validateAgentDocument(document, options).map((item) => item.code);
}

const delegate = (id: string, from: string, to: string, extra: Partial<AgentLink> = {}): AgentLink => ({
  id,
  from,
  to,
  type: "delegates",
  mode: "subagent",
  context: "task-only",
  ...extra,
});

describe("validateAgentDocument", () => {
  it("accepts a well formed tree", () => {
    const document = doc(
      [agent("root", true), agent("child"), skill("s1"), mcp("m1")],
      [
        delegate("d1", "root", "child"),
        { id: "u1", from: "child", to: "s1", type: "uses" },
        { id: "c1", from: "child", to: "m1", type: "calls", tools: [] },
      ],
    );
    expect(validateAgentDocument(document)).toEqual([]);
    expect(hasBlockingDiagnostics([])).toBe(false);
  });

  it("reports entry_count when there is no entry agent or more than one", () => {
    expect(codes(doc([agent("a")], []))).toContain("entry_count");
    expect(codes(doc([agent("a", true), agent("b", true)], []))).toContain("entry_count");
  });

  it("reports delegate_cycle for a cycle of delegates links, including a self loop", () => {
    const cycle = doc(
      [agent("a", true), agent("b")],
      [delegate("d1", "a", "b"), delegate("d2", "b", "a")],
    );
    expect(codes(cycle)).toContain("delegate_cycle");
    const selfLoop = doc([agent("a", true)], [delegate("d1", "a", "a")]);
    expect(codes(selfLoop)).toContain("delegate_cycle");
  });

  it("reports retry_not_ancestor when the retry target does not reach the source", () => {
    const document = doc(
      [agent("a", true), agent("b")],
      [{ id: "r1", from: "b", to: "a", type: "retry", maxIterations: 2 }],
    );
    expect(codes(document)).toContain("retry_not_ancestor");
  });

  it("accepts a retry link that targets an ancestor", () => {
    const document = doc(
      [agent("a", true), agent("b")],
      [delegate("d1", "a", "b"), { id: "r1", from: "b", to: "a", type: "retry", maxIterations: 3, until: "done" }],
    );
    expect(codes(document)).not.toContain("retry_not_ancestor");
  });

  it("reports retry_iterations for values outside 1 to 10 or missing", () => {
    const low = doc([agent("a", true)], [{ id: "r1", from: "a", to: "a", type: "retry", maxIterations: 0 }]);
    const high = doc([agent("a", true)], [{ id: "r1", from: "a", to: "a", type: "retry", maxIterations: 11 }]);
    const missing = doc([agent("a", true)], [{ id: "r1", from: "a", to: "a", type: "retry" }]);
    expect(codes(low)).toContain("retry_iterations");
    expect(codes(high)).toContain("retry_iterations");
    expect(codes(missing)).toContain("retry_iterations");
  });

  it("reports until_too_long when the exit condition exceeds 512 characters", () => {
    const document = doc(
      [agent("a", true), agent("b")],
      [delegate("d1", "a", "b"), { id: "r1", from: "b", to: "a", type: "retry", maxIterations: 1, until: "x".repeat(513) }],
    );
    expect(codes(document)).toContain("until_too_long");
  });

  it("reports handoff_return when a handoff target can reach an ancestor", () => {
    const document = doc(
      [agent("root", true), agent("mid"), agent("leaf")],
      [
        delegate("d1", "root", "mid"),
        delegate("d2", "mid", "leaf"),
        delegate("d3", "leaf", "root", { mode: "subagent" }),
        delegate("d4", "root", "leaf", { mode: "handoff" }),
      ],
    );
    expect(codes(document)).toContain("handoff_return");
  });

  it("does not report handoff_return for a handoff into an unrelated branch", () => {
    const document = doc(
      [agent("root", true), agent("a"), agent("b")],
      [delegate("d1", "root", "a"), delegate("d2", "root", "b", { mode: "handoff" })],
    );
    expect(codes(document)).not.toContain("handoff_return");
  });

  it("reports leaf_outgoing when a skill or MCP server has an outgoing link", () => {
    const document = doc(
      [agent("a", true), skill("s1"), agent("b")],
      [{ id: "u1", from: "s1", to: "b", type: "delegates" }],
    );
    expect(codes(document)).toContain("leaf_outgoing");
  });

  it("reports link_kind when a link points at the wrong node kind", () => {
    const document = doc(
      [agent("a", true), skill("s1"), mcp("m1")],
      [
        { id: "u1", from: "a", to: "m1", type: "uses" },
        { id: "c1", from: "a", to: "s1", type: "calls" },
        { id: "d1", from: "a", to: "s1", type: "delegates" },
      ],
    );
    const found = validateAgentDocument(document).filter((item) => item.code === "link_kind");
    expect(found.map((item) => item.path)).toEqual(["links/u1", "links/c1", "links/d1"]);
  });

  it("reports depth_limit for a node more than five delegation levels from the entry", () => {
    const nodes = [agent("n0", true), agent("n1"), agent("n2"), agent("n3"), agent("n4"), agent("n5"), agent("n6")];
    const links = nodes.slice(1).map((node, index) => delegate(`d${index}`, nodes[index].id, node.id));
    const result = validateAgentDocument(doc(nodes, links));
    const depth = result.filter((item) => item.code === "depth_limit");
    expect(depth.map((item) => item.nodeId)).toEqual(["n6"]);
  });

  it("does not loop forever on a delegate cycle when measuring depth", () => {
    const document = doc(
      [agent("a", true), agent("b")],
      [delegate("d1", "a", "b"), delegate("d2", "b", "a")],
    );
    expect(() => validateAgentDocument(document)).not.toThrow();
  });

  it("reports fanout_limit above eight delegates links from one agent", () => {
    const children = Array.from({ length: 9 }, (_, index) => agent(`c${index}`));
    const links = children.map((child, index) => delegate(`d${index}`, "root", child.id));
    const result = validateAgentDocument(doc([agent("root", true), ...children], links));
    expect(result.find((item) => item.code === "fanout_limit")?.nodeId).toBe("root");
  });

  it("reports parallel_group when members differ in source or mode", () => {
    const document = doc(
      [agent("root", true), agent("a"), agent("b")],
      [
        delegate("d1", "root", "a", { mode: "parallel", group: "g" }),
        delegate("d2", "root", "b", { mode: "subagent", group: "g" }),
      ],
    );
    expect(codes(document)).toContain("parallel_group");
  });

  it("accepts a parallel group that shares one source and mode", () => {
    const document = doc(
      [agent("root", true), agent("a"), agent("b")],
      [
        delegate("d1", "root", "a", { mode: "parallel", group: "g" }),
        delegate("d2", "root", "b", { mode: "parallel", group: "g" }),
      ],
    );
    expect(codes(document)).not.toContain("parallel_group");
  });

  it("reports context_outputs when outputs and context disagree", () => {
    const missing = doc([agent("root", true), agent("a")], [delegate("d1", "root", "a", { context: "outputs" })]);
    const forbidden = doc(
      [agent("root", true), agent("a")],
      [delegate("d1", "root", "a", { context: "summary", outputs: ["report"] })],
    );
    const valid = doc(
      [agent("root", true), agent("a")],
      [delegate("d1", "root", "a", { context: "outputs", outputs: ["report"] })],
    );
    expect(codes(missing)).toContain("context_outputs");
    expect(codes(forbidden)).toContain("context_outputs");
    expect(codes(valid)).not.toContain("context_outputs");
  });

  it("reports placeholder_not_exportable for placeholder nodes", () => {
    const placeholder: AgentNode = { ...agent("p"), placeholder: true };
    const result = validateAgentDocument(doc([agent("a", true), placeholder], []));
    expect(result.find((item) => item.code === "placeholder_not_exportable")?.nodeId).toBe("p");
    expect(hasBlockingDiagnostics(result)).toBe(true);
  });

  it("warns with risk_full_transcript without blocking export", () => {
    const document = doc(
      [agent("root", true), agent("a"), mcp("m1")],
      [
        delegate("d1", "root", "a", { context: "full-transcript" }),
        { id: "c1", from: "a", to: "m1", type: "calls", tools: [] },
      ],
    );
    const result = validateAgentDocument(document, { flaggedMcpServers: new Set(["acme/x"]) });
    const warnings = result.filter((item) => item.code === "risk_full_transcript");
    expect(warnings).toHaveLength(1);
    expect(warnings[0].severity).toBe("warning");
    expect(hasBlockingDiagnostics(warnings)).toBe(false);
  });

  it("does not warn when no MCP server is flagged", () => {
    const document = doc(
      [agent("root", true), agent("a"), mcp("m1")],
      [
        delegate("d1", "root", "a", { context: "full-transcript" }),
        { id: "c1", from: "a", to: "m1", type: "calls", tools: [] },
      ],
    );
    expect(codes(document)).not.toContain("risk_full_transcript");
    expect(codes(document, { flaggedMcpServers: new Set() })).not.toContain("risk_full_transcript");
  });

  it("ignores links whose endpoints are missing, leaving that to the server", () => {
    const document = doc([agent("a", true)], [delegate("d1", "a", "ghost")]);
    expect(codes(document)).not.toContain("delegate_cycle");
  });

  it("does not flag retry edges as cycles", () => {
    const document = doc(
      [agent("a", true), agent("b")],
      [delegate("d1", "a", "b"), { id: "r1", from: "b", to: "a", type: "retry", maxIterations: 1 }],
    );
    expect(codes(document)).not.toContain("delegate_cycle");
  });
});

describe("reachableFrom", () => {
  it("returns nodes reachable by one or more edges", () => {
    const adj = new Map([
      ["a", ["b"]],
      ["b", ["c"]],
    ]);
    expect([...reachableFrom(adj, "a")].sort()).toEqual(["b", "c"]);
    expect(reachableFrom(adj, "c").size).toBe(0);
  });
});
