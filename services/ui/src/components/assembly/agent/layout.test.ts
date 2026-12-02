import { describe, expect, it } from "vitest";
import { AGENT_NODE_WIDTH, LAYOUT_COLUMN_STEP, autoLayoutAgentGraph, findOpenPosition, reachableFromEntry } from "./layout";
import type { AgentDocument, AgentLink, AgentNode } from "./types";

const ref = { namespace: "acme", name: "x", version: "1.0.0" };
const agent = (id: string, entry = false): AgentNode => ({ id, kind: "agent", ref, entry });
const skill = (id: string): AgentNode => ({ id, kind: "skill", ref });
const delegate = (id: string, from: string, to: string): AgentLink => ({
  id,
  from,
  to,
  type: "delegates",
  mode: "subagent",
  context: "task-only",
});

function doc(nodes: AgentNode[], links: AgentLink[]): AgentDocument {
  return { nodes, links, target: "copilot" };
}

describe("autoLayoutAgentGraph", () => {
  it("lays the tree out left to right and centers a parent on its children", () => {
    const { positions, detached } = autoLayoutAgentGraph(
      doc(
        [agent("root", true), agent("a"), agent("b"), skill("s")],
        [delegate("d1", "root", "a"), delegate("d2", "root", "b"), { id: "u1", from: "a", to: "s", type: "uses" }],
      ),
    );
    expect(detached).toEqual([]);
    expect(positions.root.x).toBe(0);
    expect(positions.a.x).toBe(LAYOUT_COLUMN_STEP);
    expect(positions.s.x).toBe(LAYOUT_COLUMN_STEP * 2);
    expect(positions.a.y).not.toBe(positions.b.y);
    expect(positions.root.y).toBe((positions.a.y + positions.b.y) / 2);
  });

  it("places a node reached by two links once, under the first link", () => {
    const { positions } = autoLayoutAgentGraph(
      doc(
        [agent("root", true), agent("a"), agent("shared")],
        [delegate("d1", "root", "a"), delegate("d2", "root", "shared"), delegate("d3", "a", "shared")],
      ),
    );
    expect(positions.shared.x).toBe(LAYOUT_COLUMN_STEP);
  });

  it("ignores retry links for placement and puts unreachable nodes below the tree", () => {
    const { positions, detached } = autoLayoutAgentGraph(
      doc([agent("root", true), agent("a"), skill("island")], [{ id: "r1", from: "a", to: "root", type: "retry", maxIterations: 1 }]),
    );
    expect(detached).toEqual(["a", "island"]);
    expect(positions.a.y).toBeGreaterThan(positions.root.y);
    expect(positions.island.y).toBe(positions.a.y);
    expect(positions.island.x).toBeGreaterThan(positions.a.x);
  });

  it("positions every node in a grid when there is no entry agent", () => {
    const { positions, detached } = autoLayoutAgentGraph(doc([agent("a"), skill("s")], [delegate("d1", "a", "ghost")]));
    expect(detached).toEqual(["a", "s"]);
    expect(positions.a).toEqual({ x: 0, y: 0 });
    expect(positions.s).toEqual({ x: LAYOUT_COLUMN_STEP, y: 0 });
  });
});

describe("reachableFromEntry", () => {
  it("includes the entry and every node it reaches, but not retry-only targets", () => {
    const graph = doc(
      [agent("root", true), agent("a"), agent("b")],
      [delegate("d1", "root", "a"), { id: "r1", from: "a", to: "b", type: "retry", maxIterations: 2 }],
    );
    expect([...reachableFromEntry(graph)].sort()).toEqual(["a", "root"]);
  });

  it("is empty without an entry agent", () => {
    expect(reachableFromEntry(doc([agent("a")], [])).size).toBe(0);
  });
});

describe("findOpenPosition", () => {
  const rect = (x: number, y: number) => ({ x, y, width: AGENT_NODE_WIDTH, height: 120 });

  it("uses the target when nothing is in the way", () => {
    expect(findOpenPosition({ x: 10, y: 20 }, [rect(1000, 1000)])).toEqual({ x: 10, y: 20 });
  });

  it("moves right of an occupied target before trying left or up", () => {
    const first = findOpenPosition({ x: 0, y: 0 }, [rect(0, 0)]);
    expect(first.y).toBe(0);
    expect(first.x).toBeGreaterThan(AGENT_NODE_WIDTH);
  });

  it("never returns a slot that overlaps an existing node", () => {
    const occupied = [rect(0, 0)];
    for (let i = 0; i < 8; i += 1) {
      const next = findOpenPosition({ x: 0, y: 0 }, occupied);
      expect(occupied.some((item) => item.x === next.x && item.y === next.y)).toBe(false);
      occupied.push(rect(next.x, next.y));
    }
  });
});
