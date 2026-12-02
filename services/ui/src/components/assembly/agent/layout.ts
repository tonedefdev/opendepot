import type { AgentDocument, AgentLink } from "./types";
import type { AgentCanvasLayout } from "./storage";

/** Rendered node width on the canvas. Heights vary with content, so rows use a fixed step. */
export const AGENT_NODE_WIDTH = 260;
/** Leaves a 200px gap between columns so a link label fits between the nodes it joins. */
export const LAYOUT_COLUMN_STEP = 460;
export const LAYOUT_ROW_STEP = 160;
export const LAYOUT_ORIGIN = { x: 0, y: 0 };
/** Nodes the entry cannot reach are laid out in a grid this many columns wide, below the tree. */
const DETACHED_COLUMNS = 4;

export interface AgentAutoLayout {
  positions: AgentCanvasLayout;
  /** Ids of nodes the entry agent cannot reach through uses, calls, or delegates links. */
  detached: string[];
}

interface Tree {
  children: Map<string, string[]>;
  depth: Map<string, number>;
}

function treeLinks(doc: AgentDocument): AgentLink[] {
  const ids = new Set(doc.nodes.map((node) => node.id));
  return doc.links.filter((link) => link.type !== "retry" && ids.has(link.from) && ids.has(link.to));
}

/** Breadth-first spanning tree from the entry. Each node is placed under the first link that reaches it. */
function buildTree(entryId: string, links: AgentLink[]): Tree {
  const children = new Map<string, string[]>();
  const depth = new Map<string, number>([[entryId, 0]]);
  const queue = [entryId];
  while (queue.length > 0) {
    const current = queue.shift() as string;
    for (const link of links) {
      if (link.from !== current || depth.has(link.to)) continue;
      depth.set(link.to, (depth.get(current) ?? 0) + 1);
      children.set(current, [...(children.get(current) ?? []), link.to]);
      queue.push(link.to);
    }
  }
  return { children, depth };
}

/** Returns the ids reachable from the entry agent, including the entry itself. Empty when there is no entry. */
export function reachableFromEntry(doc: AgentDocument): Set<string> {
  const entry = doc.nodes.find((node) => node.kind === "agent" && node.entry);
  if (!entry) return new Set();
  return new Set(buildTree(entry.id, treeLinks(doc)).depth.keys());
}

/**
 * Lays the graph out left to right, like the Tofu canvas: the entry agent sits in the first column and each
 * link moves one column right. Leaves take consecutive rows and every parent is centered on its children.
 * Retry links are back links, so they never affect placement. Unreachable nodes go in a grid below the tree.
 */
export function autoLayoutAgentGraph(doc: AgentDocument): AgentAutoLayout {
  const positions: AgentCanvasLayout = {};
  const entry = doc.nodes.find((node) => node.kind === "agent" && node.entry);
  let nextRow = 0;

  if (entry) {
    const tree = buildTree(entry.id, treeLinks(doc));
    const visit = (id: string): number => {
      const kids = tree.children.get(id) ?? [];
      let row: number;
      if (kids.length === 0) {
        row = nextRow;
        nextRow += 1;
      } else {
        const rows = kids.map(visit);
        row = (rows[0] + rows[rows.length - 1]) / 2;
      }
      positions[id] = {
        x: LAYOUT_ORIGIN.x + (tree.depth.get(id) ?? 0) * LAYOUT_COLUMN_STEP,
        y: LAYOUT_ORIGIN.y + row * LAYOUT_ROW_STEP,
      };
      return row;
    };
    visit(entry.id);
  }

  const detached = doc.nodes.filter((node) => !(node.id in positions)).map((node) => node.id);
  // Leave a blank row between the tree and the unreachable nodes so the gap reads as "not connected".
  const detachedTop = nextRow === 0 ? 0 : nextRow + 0.5;
  detached.forEach((id, index) => {
    positions[id] = {
      x: LAYOUT_ORIGIN.x + (index % DETACHED_COLUMNS) * LAYOUT_COLUMN_STEP,
      y: LAYOUT_ORIGIN.y + (detachedTop + Math.floor(index / DETACHED_COLUMNS)) * LAYOUT_ROW_STEP,
    };
  });

  return { positions, detached };
}

export interface CanvasRect {
  x: number;
  y: number;
  width: number;
  height: number;
}

/** Height assumed for a node that has not been measured yet. */
export const AGENT_NODE_ESTIMATED_HEIGHT = 120;
/** Side-by-side slots keep the same 200px gap as layout columns so a link label fits between them. */
const OPEN_SLOT_GAP_X = LAYOUT_COLUMN_STEP - AGENT_NODE_WIDTH;
const OPEN_SLOT_GAP_Y = 40;

/**
 * Finds the slot closest to `target` where a new node does not overlap any existing node. Slots form a grid
 * one node plus a gap apart, searched ring by ring, preferring right and down over left and up.
 */
export function findOpenPosition(target: { x: number; y: number }, occupied: CanvasRect[]): { x: number; y: number } {
  const width = AGENT_NODE_WIDTH;
  const height = AGENT_NODE_ESTIMATED_HEIGHT;
  const stepX = width + OPEN_SLOT_GAP_X;
  const stepY = height + OPEN_SLOT_GAP_Y;
  const padX = OPEN_SLOT_GAP_X / 2;
  const padY = OPEN_SLOT_GAP_Y / 2;
  const isOpen = (x: number, y: number) =>
    occupied.every(
      (rect) =>
        x + width + padX <= rect.x || x >= rect.x + rect.width + padX || y + height + padY <= rect.y || y >= rect.y + rect.height + padY,
    );

  for (let ring = 0; ring <= 12; ring += 1) {
    const candidates: Array<{ dx: number; dy: number }> = [];
    for (let dy = -ring; dy <= ring; dy += 1) {
      for (let dx = -ring; dx <= ring; dx += 1) {
        if (Math.max(Math.abs(dx), Math.abs(dy)) === ring) candidates.push({ dx, dy });
      }
    }
    candidates.sort(
      (a, b) => Math.hypot(a.dx, a.dy) - Math.hypot(b.dx, b.dy) || Number(a.dy < 0) - Number(b.dy < 0) || Number(a.dx < 0) - Number(b.dx < 0),
    );
    for (const { dx, dy } of candidates) {
      const x = target.x + dx * stepX;
      const y = target.y + dy * stepY;
      if (isOpen(x, y)) return { x, y };
    }
  }
  return target;
}
