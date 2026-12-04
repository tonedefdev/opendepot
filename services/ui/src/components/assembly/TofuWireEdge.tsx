"use client";

import { memo } from "react";
import { BaseEdge, EdgeLabelRenderer, getBezierPath, type EdgeProps } from "reactflow";
import { WIRE_COLOR, WIRE_DASH, WireArrowMarker, WireLabel, wireMarkerId, wireStrokeWidth } from "./connectors";

/**
 * What a Tofu wire carries. `reference` is a module output flowing into an input and `variable` is a root
 * variable flowing into one. `loop` and `variable-loop` drive count or for_each from a module output or a
 * variable. `provider` binds a provider configuration, and `error` is a reference whose types probably do not match.
 */
export type TofuWireTone = "reference" | "variable" | "loop" | "variable-loop" | "provider" | "error";

export interface TofuWireData {
  tone: TofuWireTone;
}

/**
 * Wires take the color of their source, so a wire matches the handle it leaves: module outputs use the accent
 * and variables use the variable blue. Loops are dashed and provider bindings stay neutral, as on the Agent canvas.
 */
export const TOFU_WIRE_STYLE: Record<TofuWireTone, { stroke: string; strokeDasharray?: string }> = {
  reference: { stroke: WIRE_COLOR.accent },
  variable: { stroke: WIRE_COLOR.variable },
  loop: { stroke: WIRE_COLOR.accent, strokeDasharray: WIRE_DASH.loop },
  "variable-loop": { stroke: WIRE_COLOR.variable, strokeDasharray: WIRE_DASH.loop },
  provider: { stroke: WIRE_COLOR.neutral },
  error: { stroke: WIRE_COLOR.error, strokeDasharray: WIRE_DASH.error },
};

function TofuWireEdge({
  id,
  sourceX,
  sourceY,
  targetX,
  targetY,
  sourcePosition,
  targetPosition,
  label,
  data,
  selected,
}: EdgeProps<TofuWireData>) {
  const tone = data?.tone ?? "reference";
  const { stroke, strokeDasharray } = TOFU_WIRE_STYLE[tone];
  const [path, labelX, labelY] = getBezierPath({ sourceX, sourceY, sourcePosition, targetX, targetY, targetPosition });
  const markerId = wireMarkerId(id);
  const text = typeof label === "string" || typeof label === "number" ? String(label) : "";

  return (
    <>
      <WireArrowMarker id={markerId} color={stroke} />
      <BaseEdge
        id={id}
        path={path}
        markerEnd={`url(#${markerId})`}
        interactionWidth={20}
        style={{ stroke, strokeDasharray, strokeWidth: wireStrokeWidth(selected) }}
      />
      {text && (
        <EdgeLabelRenderer>
          <WireLabel x={labelX} y={labelY} selected={selected} error={tone === "error"} title={text} data-testid="tofu-wire-label">
            {text}
          </WireLabel>
        </EdgeLabelRenderer>
      )}
    </>
  );
}

export default memo(TofuWireEdge);
