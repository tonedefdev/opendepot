import type { AgentDocument, AgentLink, AgentLinkType, AgentNode } from "./types";

export const LAYOUT_NODE_WIDTH = 184;
export const LAYOUT_NODE_HEIGHT = 64;
export const LAYOUT_COLUMN_GAP = 220;
export const LAYOUT_ROW_GAP = 128;
export const LAYOUT_PADDING = 32;
const RETRY_CURVE_OFFSET = 96;

export type AgentLayoutEdgeKind = "primary" | "extra" | "retry";

export interface AgentLayoutNode {
  id: string;
  node: AgentNode;
  depth: number;
  /** Top-left corner in canvas coordinates. */
  x: number;
  y: number;
}

export interface AgentLayoutEdge {
  linkId: string;
  from: string;
  to: string;
  type: AgentLinkType;
  kind: AgentLayoutEdgeKind;
  /** SVG path data for the edge. */
  path: string;
  /** Anchor for the edge label, if the edge has one. */
  label?: { text: string; x: number; y: number };
}

export interface AgentLayout {
  nodes: AgentLayoutNode[];
  edges: AgentLayoutEdge[];
  width: number;
  height: number;
  /** Ids of nodes that cannot be reached from the entry agent through tree links. */
  detached: string[];
}

interface TreeIndex {
  children: Map<string, string[]>;
  parentLink: Map<string, string>;
  depth: Map<string, number>;
}

function buildTree(entryId: string, nodeIds: Set<string>, links: AgentLink[]): TreeIndex {
  const children = new Map<string, string[]>();
  const parentLink = new Map<string, string>();
  const depth = new Map<string, number>([[entryId, 0]]);
  const queue = [entryId];

  while (queue.length > 0) {
    const current = queue.shift() as string;
    for (const link of links) {
      if (link.from !== current || link.type === "retry" || !nodeIds.has(link.to) || depth.has(link.to)) {
        continue;
      }
      depth.set(link.to, (depth.get(current) ?? 0) + 1);
      parentLink.set(link.to, link.id);
      const list = children.get(current) ?? [];
      list.push(link.to);
      children.set(current, list);
      queue.push(link.to);
    }
  }

  return { children, parentLink, depth };
}

/** Assigns each leaf a column and centers every parent over its children. */
function assignColumns(entryId: string, tree: TreeIndex): Map<string, number> {
  const columns = new Map<string, number>();
  let nextLeaf = 0;
  const visit = (id: string): number => {
    const kids = tree.children.get(id) ?? [];
    if (kids.length === 0) {
      const column = nextLeaf;
      nextLeaf += 1;
      columns.set(id, column);
      return column;
    }
    const kidColumns = kids.map(visit);
    const column = (kidColumns[0] + kidColumns[kidColumns.length - 1]) / 2;
    columns.set(id, column);
    return column;
  };
  visit(entryId);
  return columns;
}

function curvedPath(sx: number, sy: number, tx: number, ty: number): string {
  return `M ${sx} ${sy} C ${sx} ${(sy + ty) / 2}, ${tx} ${(sy + ty) / 2}, ${tx} ${ty}`;
}

function backLinkPath(sx: number, sy: number, tx: number, ty: number): string {
  const bulge = Math.max(sx, tx) + RETRY_CURVE_OFFSET;
  return `M ${sx} ${sy} C ${bulge} ${sy}, ${bulge} ${ty}, ${tx} ${ty}`;
}

/**
 * Lays out the agent graph as a tree rooted at the entry agent. Each node is drawn once at its first tree position.
 * Other incoming links to a node are drawn as dashed `extra` edges. Retry links are drawn as curved back links
 * labeled `×N`. Nodes that the entry cannot reach are returned in `detached` and are not placed.
 */
export function layoutAgentTree(doc: AgentDocument): AgentLayout {
  const nodes = new Map(doc.nodes.map((node) => [node.id, node]));
  const validLinks = doc.links.filter((link) => nodes.has(link.from) && nodes.has(link.to));
  const entry = doc.nodes.find((node) => node.kind === "agent" && node.entry);

  if (!entry) {
    return {
      nodes: [],
      edges: [],
      width: 0,
      height: 0,
      detached: doc.nodes.map((node) => node.id),
    };
  }

  const tree = buildTree(entry.id, new Set(nodes.keys()), validLinks);
  const columns = assignColumns(entry.id, tree);

  const layoutNodes: AgentLayoutNode[] = [];
  for (const [id, column] of columns) {
    const depth = tree.depth.get(id) ?? 0;
    layoutNodes.push({
      id,
      node: nodes.get(id) as AgentNode,
      depth,
      x: LAYOUT_PADDING + column * LAYOUT_COLUMN_GAP,
      y: LAYOUT_PADDING + depth * LAYOUT_ROW_GAP,
    });
  }
  const byId = new Map(layoutNodes.map((item) => [item.id, item]));

  const edges: AgentLayoutEdge[] = [];
  for (const link of validLinks) {
    const source = byId.get(link.from);
    const target = byId.get(link.to);
    if (!source || !target) {
      continue;
    }

    if (link.type === "retry") {
      const sx = source.x + LAYOUT_NODE_WIDTH;
      const sy = source.y + LAYOUT_NODE_HEIGHT / 2;
      const tx = target.x + LAYOUT_NODE_WIDTH;
      const ty = target.y + LAYOUT_NODE_HEIGHT / 2;
      edges.push({
        linkId: link.id,
        from: link.from,
        to: link.to,
        type: link.type,
        kind: "retry",
        path: backLinkPath(sx, sy, tx, ty),
        label: {
          text: `×${link.maxIterations ?? 1}`,
          x: Math.max(sx, tx) + RETRY_CURVE_OFFSET * 0.75,
          y: (sy + ty) / 2,
        },
      });
      continue;
    }

    const isPrimary = tree.parentLink.get(link.to) === link.id;
    const sx = source.x + LAYOUT_NODE_WIDTH / 2;
    const sy = source.y + LAYOUT_NODE_HEIGHT;
    const tx = target.x + LAYOUT_NODE_WIDTH / 2;
    const ty = target.y;
    edges.push({
      linkId: link.id,
      from: link.from,
      to: link.to,
      type: link.type,
      kind: isPrimary ? "primary" : "extra",
      path: curvedPath(sx, sy, tx, ty),
    });
  }

  const detached = doc.nodes.filter((node) => !byId.has(node.id)).map((node) => node.id);
  const maxColumn = Math.max(0, ...columns.values());
  const maxDepth = Math.max(0, ...layoutNodes.map((item) => item.depth));

  return {
    nodes: layoutNodes,
    edges,
    width: LAYOUT_PADDING * 2 + (maxColumn + 1) * LAYOUT_COLUMN_GAP,
    height: LAYOUT_PADDING * 2 + maxDepth * LAYOUT_ROW_GAP + LAYOUT_NODE_HEIGHT,
    detached,
  };
}
