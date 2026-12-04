"use client";

import { memo } from "react";
import { BaseEdge, EdgeLabelRenderer, getBezierPath, type EdgeProps } from "reactflow";
import AutoAwesome from "@mui/icons-material/AutoAwesome";
import { WIRE_COLOR, WIRE_DASH, WireArrowMarker, WireLabel, wireMarkerId, wireStrokeWidth } from "../connectors";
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
  if (hasError) return WIRE_COLOR.error;
  return link.type === "delegates" || link.type === "retry" ? WIRE_COLOR.accent : WIRE_COLOR.neutral;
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
  const markerId = wireMarkerId(id);

  return (
    <>
      <WireArrowMarker id={markerId} color={stroke} />
      <BaseEdge
        id={id}
        path={path}
        markerEnd={`url(#${markerId})`}
        interactionWidth={20}
        style={{
          stroke,
          strokeWidth: wireStrokeWidth(selected),
          strokeDasharray: link.type === "retry" ? WIRE_DASH.loop : undefined,
        }}
      />
      <EdgeLabelRenderer>
        <WireLabel
          x={labelX}
          y={labelY}
          selected={selected}
          error={hasError}
          onClick={onSelect}
          aria-pressed={selected ? "true" : "false"}
          aria-label={`${link.type} link from ${fromName} to ${toName}`}
          data-testid={`agent-link-${link.id}`}
          data-tour={tourAnchor(link)}
        >
          {advised && <AutoAwesome aria-hidden sx={{ fontSize: 12 }} />}
          {linkSummary(link)}
        </WireLabel>
      </EdgeLabelRenderer>
    </>
  );
}

export default memo(AgentLinkEdge);
