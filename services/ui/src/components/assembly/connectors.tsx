"use client";

import * as React from "react";
import Box from "@mui/material/Box";

/**
 * Connector styling shared by the Tofu and Agent canvases: wire colors, the arrowhead, the boxed edge label,
 * and node handles. Everything uses CSS variables so both color modes work in ReactFlow's inline SVG.
 */
export const WIRE_COLOR = {
  /** Data and control flow: references, delegation, and meta-arguments. */
  accent: "var(--od-accent)",
  /** Values that come from a root variable on the Tofu canvas. Matches the variable node's handle and icon. */
  variable: "var(--od-assembly-variable)",
  /** Attachments such as provider bindings, skills, and MCP servers. */
  neutral: "var(--od-kind-version)",
  error: "var(--mui-palette-error-main)",
} as const;

export const WIRE_DASH = {
  /** Loops and meta-arguments (retry, count, for_each). */
  loop: "6 4",
  /** A wire that is probably wrong, such as a type mismatch. */
  error: "4 3",
} as const;

export function wireStrokeWidth(selected: boolean | undefined): number {
  return selected ? 2.5 : 1.5;
}

export function wireMarkerId(edgeId: string): string {
  return `od-wire-arrow-${edgeId.replace(/[^\w-]/g, "_")}`;
}

/**
 * Arrowhead for one wire. ReactFlow's built-in markers take a fill attribute, which cannot resolve CSS
 * variables, so each wire draws its own marker and colors it through style.
 */
export function WireArrowMarker({ id, color }: { id: string; color: string }) {
  return (
    <defs>
      <marker
        id={id}
        viewBox="0 0 10 10"
        refX="9"
        refY="5"
        markerWidth="9"
        markerHeight="9"
        markerUnits="userSpaceOnUse"
        orient="auto-start-reverse"
      >
        <path d="M 0 0 L 10 5 L 0 10 z" style={{ fill: color }} />
      </marker>
    </defs>
  );
}

type WireLabelProps = {
  x: number;
  y: number;
  selected?: boolean;
  error?: boolean;
  /** Clickable labels render as buttons. Others are plain text with a title for the full label. */
  onClick?: () => void;
  children: React.ReactNode;
} & Omit<React.HTMLAttributes<HTMLElement>, "onClick" | "children">;

/** The boxed label at the middle of a wire. Render it inside ReactFlow's EdgeLabelRenderer. */
export function WireLabel({ x, y, selected, error, onClick, children, ...rest }: WireLabelProps) {
  const interactive = onClick !== undefined;
  return (
    <Box
      component={interactive ? "button" : "div"}
      {...(interactive ? { type: "button", onClick } : {})}
      {...rest}
      className="nodrag nopan"
      style={{ transform: `translate(-50%, -50%) translate(${x}px, ${y}px)` }}
      sx={{
        position: "absolute",
        pointerEvents: "all",
        display: "inline-flex",
        alignItems: "center",
        gap: 0.5,
        maxWidth: 240,
        px: 0.75,
        py: 0.25,
        borderRadius: 1,
        border: "1px solid",
        borderColor: error ? "error.main" : selected ? "var(--od-accent)" : "divider",
        bgcolor: "background.paper",
        color: error ? "error.main" : selected ? "text.primary" : "text.secondary",
        font: "inherit",
        fontSize: "0.6875rem",
        fontWeight: 600,
        lineHeight: 1.5,
        whiteSpace: "nowrap",
        overflow: "hidden",
        textOverflow: "ellipsis",
        cursor: interactive ? "pointer" : "default",
        "&:hover": interactive ? { color: "text.primary", borderColor: error ? "error.main" : "text.secondary" } : undefined,
        "&:focus-visible": { outline: "2px solid var(--od-accent)", outlineOffset: 2 },
      }}
    >
      {children}
    </Box>
  );
}

const HANDLE_SIZE = 10;
/** Offset that centers a handle on the node border. */
export const HANDLE_OFFSET = -HANDLE_SIZE / 2 - 1;

/** A filled dot on the right edge where a wire starts. The color is the source node's kind accent. */
export function sourceHandleStyle(color: string): React.CSSProperties {
  return {
    width: HANDLE_SIZE,
    height: HANDLE_SIZE,
    borderWidth: 2,
    borderStyle: "solid",
    borderColor: "var(--mui-palette-background-paper)",
    background: color,
    right: HANDLE_OFFSET,
  };
}

/** A hollow ring on the left edge where wires arrive. */
export const targetHandleStyle: React.CSSProperties = {
  width: HANDLE_SIZE,
  height: HANDLE_SIZE,
  borderWidth: 2,
  borderStyle: "solid",
  borderColor: "var(--mui-palette-text-secondary)",
  background: "var(--mui-palette-background-paper)",
  left: HANDLE_OFFSET,
};

/**
 * Node container styles that let border handles show. Nodes stay unclipped so a handle can sit half outside,
 * and the first and last sections take the corner radius themselves.
 */
export const nodeShellCornersSx = {
  overflow: "visible",
  "& > :first-child": { borderTopLeftRadius: 8, borderTopRightRadius: 8 },
  "& > :last-child": { borderBottomLeftRadius: 8, borderBottomRightRadius: 8 },
} as const;
