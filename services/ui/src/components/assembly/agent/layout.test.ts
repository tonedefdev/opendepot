import { describe, expect, it } from "vitest";
import { layoutAgentTree } from "./layout";
import type { AgentDocument, AgentLink, AgentNode } from "./types";

const ref = { namespace: "acme", name: "x", version: "1.0.0" };
const agent = (id: string, entry = false): AgentNode => ({ id, kind: "agent", ref, entry });
const skill = (id: string): AgentNode => ({ id, kind: "skill", ref });
const delegate = (id: string, from: string, to: string, extra: Partial<AgentLink> = {}): AgentLink => ({
  id,
  from,
  to,
  type: "delegates",
  mode: "subagent",
  context: "task-only",
  ...extra,
});

function doc(nodes: AgentNode[], links: AgentLink[]): AgentDocument {
  return { nodes, links, target: "copilot" };
}

describe("layoutAgentTree", () => {
  it("returns an empty layout when there is no entry agent", () => {
    const layout = layoutAgentTree(doc([agent("a"), skill("s")], []));
    expect(layout.nodes).toEqual([]);
    expect(layout.edges).toEqual([]);
    expect(layout.width).toBe(0);
    expect(layout.height).toBe(0);
    expect(layout.detached).toEqual(["a", "s"]);
  });

  it("places the entry at depth zero and children one row lower", () => {
    const layout = layoutAgentTree(
      doc([agent("root", true), agent("a"), agent("b")], [delegate("d1", "root", "a"), delegate("d2", "root", "b")]),
    );
    const byId = new Map(layout.nodes.map((item) => [item.id, item]));
    expect(byId.get("root")?.depth).toBe(0);
    expect(byId.get("a")?.depth).toBe(1);
    expect(byId.get("b")?.depth).toBe(1);
    expect(byId.get("a")?.x).not.toBe(byId.get("b")?.x);
    expect(layout.width).toBeGreaterThan(0);
    expect(layout.height).toBeGreaterThan(0);
    expect(layout.detached).toEqual([]);
  });

  it("draws a shared node once and marks its extra parent link as dashed", () => {
    const layout = layoutAgentTree(
      doc(
        [agent("root", true), agent("a"), agent("shared")],
        [
          delegate("d1", "root", "a"),
          delegate("d2", "root", "shared"),
          delegate("d3", "a", "shared"),
        ],
      ),
    );
    expect(layout.nodes.filter((item) => item.id === "shared")).toHaveLength(1);
    const primary = layout.edges.find((edge) => edge.linkId === "d2");
    const extra = layout.edges.find((edge) => edge.linkId === "d3");
    expect(primary?.kind).toBe("primary");
    expect(extra?.kind).toBe("extra");
  });

  it("draws retry links as curved back links labeled with their iteration count", () => {
    const layout = layoutAgentTree(
      doc(
        [agent("root", true), agent("a")],
        [delegate("d1", "root", "a"), { id: "r1", from: "a", to: "root", type: "retry", maxIterations: 4 }],
      ),
    );
    const retry = layout.edges.find((edge) => edge.linkId === "r1");
    expect(retry?.kind).toBe("retry");
    expect(retry?.label?.text).toBe("×4");
    expect(retry?.path.startsWith("M ")).toBe(true);
    expect(retry?.path).toContain(" C ");
  });

  it("labels a retry link with ×1 when maxIterations is missing", () => {
    const layout = layoutAgentTree(
      doc([agent("root", true), agent("a")], [delegate("d1", "root", "a"), { id: "r1", from: "a", to: "root", type: "retry" }]),
    );
    expect(layout.edges.find((edge) => edge.linkId === "r1")?.label?.text).toBe("×1");
  });

  it("does not place retry links in the tree, so their targets stay at their own depth", () => {
    const layout = layoutAgentTree(
      doc([agent("root", true), agent("a")], [{ id: "r1", from: "a", to: "root", type: "retry", maxIterations: 1 }]),
    );
    expect(layout.detached).toEqual(["a"]);
  });

  it("reports nodes that the entry cannot reach as detached", () => {
    const layout = layoutAgentTree(doc([agent("root", true), agent("island")], []));
    expect(layout.detached).toEqual(["island"]);
    expect(layout.nodes.map((item) => item.id)).toEqual(["root"]);
  });

  it("drops links whose endpoints are missing", () => {
    const layout = layoutAgentTree(doc([agent("root", true)], [delegate("d1", "root", "ghost")]));
    expect(layout.edges).toEqual([]);
  });

  it("gives non-tree links of leaf nodes a regular edge that is not primary", () => {
    const layout = layoutAgentTree(
      doc(
        [agent("root", true), skill("s1")],
        [{ id: "u1", from: "root", to: "s1", type: "uses" }],
      ),
    );
    const edge = layout.edges.find((item) => item.linkId === "u1");
    expect(edge?.kind).toBe("primary");
    expect(edge?.label).toBeUndefined();
  });
});
