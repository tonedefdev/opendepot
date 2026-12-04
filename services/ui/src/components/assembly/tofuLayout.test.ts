import { describe, expect, it } from "vitest";
import { TOFU_LAYOUT_COLUMN_GAP, TOFU_LAYOUT_ROW_GAP, layoutTofuGraph } from "./tofuLayout";

describe("layoutTofuGraph", () => {
  it("puts each node one column right of the deepest node that feeds it", () => {
    const positions = layoutTofuGraph(
      [
        { id: "region", width: 300, height: 100 },
        { id: "vpc", width: 340, height: 200 },
        { id: "eks", width: 340, height: 200 },
      ],
      [
        { source: "region", target: "vpc" },
        { source: "vpc", target: "eks" },
        { source: "region", target: "eks" },
      ],
    );
    expect(positions.region).toEqual({ x: 0, y: 0 });
    expect(positions.vpc).toEqual({ x: 300 + TOFU_LAYOUT_COLUMN_GAP, y: 0 });
    expect(positions.eks.x).toBe(300 + TOFU_LAYOUT_COLUMN_GAP + 340 + TOFU_LAYOUT_COLUMN_GAP);
  });

  it("stacks a column by measured height and orders it by where its inputs sit", () => {
    const positions = layoutTofuGraph(
      [
        { id: "a", width: 300, height: 100 },
        { id: "b", width: 300, height: 120 },
        { id: "fromB", width: 300, height: 80 },
        { id: "fromA", width: 300, height: 80 },
      ],
      [
        { source: "b", target: "fromB" },
        { source: "a", target: "fromA" },
      ],
    );
    expect(positions.b.y).toBe(100 + TOFU_LAYOUT_ROW_GAP);
    expect(positions.fromA.y).toBe(0);
    expect(positions.fromB.y).toBe(80 + TOFU_LAYOUT_ROW_GAP);
  });

  it("keeps unwired nodes in the first column and ignores wires to missing nodes and cycles", () => {
    const positions = layoutTofuGraph(
      [{ id: "lonely" }, { id: "a" }, { id: "b" }],
      [
        { source: "ghost", target: "lonely" },
        { source: "a", target: "b" },
        { source: "b", target: "a" },
      ],
    );
    expect(positions.lonely.x).toBe(0);
    expect(Object.keys(positions).sort()).toEqual(["a", "b", "lonely"]);
    expect(positions.a.x).not.toBe(positions.b.x);
  });
});
