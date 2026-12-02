"use client";

import { memo } from "react";
import { BaseEdge, EdgeLabelRenderer, getBezierPath, type EdgeProps } from "reactflow";
import Box from "@mui/material/Box";
import AutoAwesome from "@mui/icons-material/AutoAwesome";
import { linkSummary } from "./links";
import type { AgentLink } from "./types";

export interface AgentLinkEdgeData {
  link: AgentLink;
  fromName: string;
  toName: string;
  hasError: boolean;
  /** True when the last Ask Jev response included advice for this link. */
  advised: boolean;
  /** Retry links only: the lowest node edge between the two endpoints, so the loop can pass under it. */
  loopFloor?: number;
  onSelect: () => void;
}

function tourAnchor(link: AgentLink): string | undefined {
  if (link.type === "retry") return "agent-retry";
  if (link.type === "delegates") return link.group ? "agent-parallel" : "agent-subagent";
  return undefined;
}

/**
 * Delegation is the control flow of the graph, so delegates and retry links take the accent. Uses and calls
 * links only attach capabilities, so they stay neutral and the node icons say what is attached.
 */
function strokeFor(link: AgentLink, hasError: boolean): string {
  if (hasError) return "var(--mui-palette-error-main)";
  return link.type === "delegates" || link.type === "retry" ? "var(--od-accent)" : "var(--od-kind-version)";
}

function AgentLinkEdge({
  id,
  sourceX,
  sourceY,
  targetX,
  targetY,
  sourcePosition,
  targetPosition,
  data,
  selected,
}: EdgeProps<AgentLinkEdgeData>) {
  if (!data) return null;
  const { link, fromName, toName, hasError, advised, loopFloor, onSelect } = data;

  let path: string;
  let labelX: number;
  let labelY: number;
  if (link.type === "retry") {
    // A retry runs from a descendant back to an ancestor. Loop it under every node between them so it never
    // crosses the tree.
    const bottom = Math.max(Math.max(sourceY, targetY) + 80 + Math.abs(sourceX - targetX) * 0.1, (loopFloor ?? -Infinity) + 56);
    path = `M ${sourceX} ${sourceY} C ${sourceX} ${bottom}, ${targetX} ${bottom}, ${targetX} ${targetY}`;
    labelX = (sourceX + targetX) / 2;
    labelY = (sourceY + targetY) / 8 + bottom * 0.75;
  } else {
    [path, labelX, labelY] = getBezierPath({ sourceX, sourceY, sourcePosition, targetX, targetY, targetPosition });
  }

  const stroke = strokeFor(link, hasError);
  const markerId = `agent-arrow-${id.replace(/[^\w-]/g, "_")}`;

  return (
    <>
      <defs>
        <marker
          id={markerId}
          viewBox="0 0 10 10"
          refX="9"
          refY="5"
          markerWidth="9"
          markerHeight="9"
          markerUnits="userSpaceOnUse"
          orient="auto-start-reverse"
        >
          <path d="M 0 0 L 10 5 L 0 10 z" style={{ fill: stroke }} />
        </marker>
      </defs>
      <BaseEdge
        id={id}
        path={path}
        markerEnd={`url(#${markerId})`}
        interactionWidth={20}
        style={{
          stroke,
          strokeWidth: selected ? 2.5 : 1.5,
          strokeDasharray: link.type === "retry" ? "6 4" : undefined,
        }}
      />
      <EdgeLabelRenderer>
        <Box
          component="button"
          type="button"
          className="nodrag nopan"
          onClick={onSelect}
          aria-pressed={selected ? "true" : "false"}
          aria-label={`${link.type} link from ${fromName} to ${toName}`}
          data-testid={`agent-link-${link.id}`}
          data-tour={tourAnchor(link)}
          style={{ transform: `translate(-50%, -50%) translate(${labelX}px, ${labelY}px)` }}
          sx={{
            position: "absolute",
            pointerEvents: "all",
            display: "inline-flex",
            alignItems: "center",
            gap: 0.5,
            px: 0.75,
            py: 0.25,
            borderRadius: 1,
            border: "1px solid",
            borderColor: hasError ? "error.main" : selected ? "var(--od-accent)" : "divider",
            bgcolor: "background.paper",
            color: hasError ? "error.main" : selected ? "text.primary" : "text.secondary",
            font: "inherit",
            fontSize: "0.6875rem",
            fontWeight: 600,
            lineHeight: 1.5,
            whiteSpace: "nowrap",
            cursor: "pointer",
            "&:hover": { color: "text.primary", borderColor: hasError ? "error.main" : "text.secondary" },
            "&:focus-visible": { outline: "2px solid var(--od-accent)", outlineOffset: 2 },
          }}
        >
          {advised && <AutoAwesome aria-hidden sx={{ fontSize: 12 }} />}
          {linkSummary(link)}
        </Box>
      </EdgeLabelRenderer>
    </>
  );
}

export default memo(AgentLinkEdge);
