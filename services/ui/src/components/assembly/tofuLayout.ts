/** Gap between layout columns. Wide enough for a wire label to sit between two nodes. */
export const TOFU_LAYOUT_COLUMN_GAP = 200;
/** Gap between nodes stacked in one column. */
export const TOFU_LAYOUT_ROW_GAP = 40;
const FALLBACK_WIDTH = 300;
const FALLBACK_HEIGHT = 160;

export interface TofuLayoutNode {
  id: string;
  /** Measured size from ReactFlow. Unmeasured nodes fall back to a typical node size. */
  width?: number | null;
  height?: number | null;
}

export interface TofuLayoutEdge {
  source: string;
  target: string;
}

/**
 * Lays the Tofu canvas out left to right in dependency order. A node's column is the longest chain of wires
 * that leads into it, so variables and providers come first and each module sits right of everything it reads.
 * Within a column, nodes are ordered by the average row of their inputs to cut down on crossing wires, then
 * stacked top to bottom using their measured heights. Unwired nodes land in the first column.
 */
export function layoutTofuGraph(nodes: TofuLayoutNode[], edges: TofuLayoutEdge[]): Record<string, { x: number; y: number }> {
  const ids = new Set(nodes.map((node) => node.id));
  const incoming = new Map<string, string[]>();
  for (const edge of edges) {
    if (!ids.has(edge.source) || !ids.has(edge.target) || edge.source === edge.target) continue;
    incoming.set(edge.target, [...(incoming.get(edge.target) ?? []), edge.source]);
  }

  // Longest path from a source. A node already on the stack is part of a cycle, which a valid canvas never
  // has, so that wire is ignored rather than looping forever.
  const column = new Map<string, number>();
  const visiting = new Set<string>();
  const columnOf = (id: string): number => {
    const known = column.get(id);
    if (known !== undefined) return known;
    if (visiting.has(id)) return -1;
    visiting.add(id);
    const parents = incoming.get(id) ?? [];
    const depth = parents.length === 0 ? 0 : Math.max(...parents.map(columnOf)) + 1;
    visiting.delete(id);
    column.set(id, Math.max(depth, 0));
    return Math.max(depth, 0);
  };
  nodes.forEach((node) => columnOf(node.id));

  const columns: TofuLayoutNode[][] = [];
  for (const node of nodes) {
    const index = column.get(node.id) ?? 0;
    (columns[index] ??= []).push(node);
  }

  const positions: Record<string, { x: number; y: number }> = {};
  const centerY = new Map<string, number>();
  let x = 0;
  columns.forEach((members, index) => {
    const ordered =
      index === 0
        ? members
        : [...members].sort((a, b) => averageParentCenter(a.id) - averageParentCenter(b.id));
    let y = 0;
    for (const node of ordered) {
      const height = node.height ?? FALLBACK_HEIGHT;
      positions[node.id] = { x, y };
      centerY.set(node.id, y + height / 2);
      y += height + TOFU_LAYOUT_ROW_GAP;
    }
    x += Math.max(...members.map((node) => node.width ?? FALLBACK_WIDTH)) + TOFU_LAYOUT_COLUMN_GAP;
  });

  function averageParentCenter(id: string): number {
    const parents = (incoming.get(id) ?? []).filter((parent) => centerY.has(parent));
    if (parents.length === 0) return Number.MAX_SAFE_INTEGER;
    return parents.reduce((sum, parent) => sum + (centerY.get(parent) as number), 0) / parents.length;
  }

  return positions;
}
