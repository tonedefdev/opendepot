"use client";

import { memo } from "react";
import Link from "next/link";
import { Handle, Position, type NodeProps } from "reactflow";
import Box from "@mui/material/Box";
import Chip from "@mui/material/Chip";
import IconButton from "@mui/material/IconButton";
import Typography from "@mui/material/Typography";
import ArrowForwardIcon from "@mui/icons-material/ArrowForward";
import CloseIcon from "@mui/icons-material/Close";
import FlagOutlinedIcon from "@mui/icons-material/FlagOutlined";
import InfoOutlinedIcon from "@mui/icons-material/InfoOutlined";
import { DepotKindIcon, type DepotKind } from "@/components/DepotKindIcon";
import { AGENT_NODE_WIDTH } from "./layout";
import { NODE_KIND_COLOR, NODE_PREFIX_LABEL, NODE_ROUTE_KIND, nodeDisplayName } from "./links";
import type { AgentNode, AgentNodeKind } from "./types";

export interface AgentNodeData {
  node: AgentNode;
  /** True when the entry agent cannot reach this node. */
  detached: boolean;
  diagnostics: string[];
  /** A count of what the node links to or is linked from, such as "1 skill · 2 delegates" or "Used by planner". */
  summary: string | null;
  onRemove: () => void;
  onToggleEntry: () => void;
}

const ICON_KIND: Record<AgentNodeKind, DepotKind> = {
  agent: "agent",
  skill: "skill",
  mcpServer: "mcpserver",
};

function tourAnchor(node: AgentNode): string | undefined {
  if (node.kind === "skill") return "agent-skill";
  if (node.kind === "mcpServer") return "agent-mcp";
  return node.entry ? "agent-entry" : undefined;
}

const handleBase = { width: 10, height: 10, borderWidth: 2, borderStyle: "solid" } as const;

function AgentFlowNode({ data, selected }: NodeProps<AgentNodeData>) {
  const { node, detached, diagnostics, summary, onRemove, onToggleEntry } = data;
  const color = NODE_KIND_COLOR[node.kind];
  const name = nodeDisplayName(node);
  const identity = `${node.ref.namespace}/${node.ref.name} · ${node.ref.version.replace(/^v/, "")}`;
  const description = node.label && node.label !== node.ref.name ? node.label : null;
  const href = `/${encodeURIComponent(node.ref.namespace)}/${NODE_ROUTE_KIND[node.kind]}/${encodeURIComponent(node.ref.name)}`;
  const hasError = diagnostics.length > 0;

  return (
    <Box
      data-testid={`agent-node-${node.id}`}
      data-tour={tourAnchor(node)}
      sx={{
        width: AGENT_NODE_WIDTH,
        borderRadius: 2,
        border: "1px solid",
        borderStyle: node.placeholder ? "dashed" : "solid",
        borderColor: hasError ? "error.main" : node.placeholder ? "text.disabled" : "transparent",
        bgcolor: "background.paper",
        boxShadow: 3,
        outline: selected ? "2px solid var(--od-accent)" : "none",
        outlineOffset: 2,
        position: "relative",
      }}
    >
      <Handle
        type="target"
        position={Position.Left}
        id="in"
        style={{
          ...handleBase,
          left: -6,
          background: "var(--mui-palette-background-paper)",
          borderColor: "var(--mui-palette-text-secondary)",
        }}
      />
      {node.kind === "agent" && (
        <>
          <Handle
            type="source"
            position={Position.Right}
            id="out"
            title="Drag to a skill, MCP server, or agent to link it"
            style={{ ...handleBase, right: -6, background: color, borderColor: "var(--mui-palette-background-paper)" }}
          />
          {/* Retry links loop under the nodes, so they attach to hidden handles on the bottom edge. */}
          <Handle type="source" position={Position.Bottom} id="retry-out" isConnectable={false} style={{ opacity: 0, left: "62%" }} />
          <Handle type="target" position={Position.Bottom} id="retry-in" isConnectable={false} style={{ opacity: 0, left: "38%" }} />
        </>
      )}

      <Box sx={{ px: 1, py: 0.75, bgcolor: "action.hover", borderTopLeftRadius: 8, borderTopRightRadius: 8 }}>
        <Box sx={{ display: "flex", alignItems: "center", gap: 0.5, minWidth: 0 }}>
          <DepotKindIcon kind={ICON_KIND[node.kind]} sx={{ fontSize: 16, color, flexShrink: 0 }} />
          <Typography variant="caption" color="text.secondary" sx={{ whiteSpace: "nowrap" }}>
            {NODE_PREFIX_LABEL[node.kind]}
          </Typography>
          <Typography noWrap title={name} sx={{ flex: 1, minWidth: 0, fontWeight: 700, fontSize: "0.8125rem" }}>
            {name}
          </Typography>
          <IconButton size="small" className="nodrag" onClick={onRemove} aria-label={`Remove ${node.id}`}>
            <CloseIcon sx={{ fontSize: 14 }} />
          </IconButton>
        </Box>
        {node.placeholder ? (
          <Typography variant="caption" noWrap sx={{ display: "block" }}>
            {identity}
          </Typography>
        ) : (
          <Box
            component={Link}
            href={href}
            className="nodrag nopan"
            aria-label={`Open ${node.ref.namespace}/${node.ref.name} details`}
            sx={{
              display: "inline-flex",
              maxWidth: "100%",
              alignItems: "center",
              gap: 0.5,
              minWidth: 0,
              color: "text.secondary",
              textDecoration: "none",
              "& .agent-details-arrow": { display: "none" },
              "&:hover, &:focus-visible": { color: "text.primary" },
              "&:hover .agent-details-info, &:focus-visible .agent-details-info": { display: "none" },
              "&:hover .agent-details-arrow, &:focus-visible .agent-details-arrow": { display: "block" },
            }}
          >
            <Typography variant="caption" noWrap sx={{ minWidth: 0, color: "inherit" }}>
              {identity}
            </Typography>
            <InfoOutlinedIcon className="agent-details-info" sx={{ fontSize: 14, flexShrink: 0 }} />
            <ArrowForwardIcon className="agent-details-arrow" sx={{ fontSize: 14, flexShrink: 0 }} />
          </Box>
        )}
      </Box>

      {(description || node.kind === "agent" || node.placeholder || summary || detached || hasError) && (
        <Box sx={{ px: 1, py: 0.75, display: "flex", flexDirection: "column", gap: 0.5 }}>
          {description && (
            <Typography
              variant="caption"
              sx={{ display: "-webkit-box", WebkitLineClamp: 2, WebkitBoxOrient: "vertical", overflow: "hidden" }}
            >
              {description}
            </Typography>
          )}
          {(node.kind === "agent" || node.placeholder || summary) && (
            <Box sx={{ display: "flex", alignItems: "center", gap: 0.75, flexWrap: "wrap" }}>
              {node.kind === "agent" && (
                <Chip
                  size="small"
                  className="nodrag"
                  icon={node.entry ? <FlagOutlinedIcon sx={{ fontSize: "13px !important" }} /> : undefined}
                  label={node.entry ? "Entry" : "Set as entry"}
                  color={node.entry ? "primary" : "default"}
                  variant="outlined"
                  onClick={onToggleEntry}
                  data-testid={`agent-entry-${node.id}`}
                  data-tour={node.entry ? "agent-entry-chip" : undefined}
                  sx={{ height: 20, fontSize: "0.6875rem" }}
                />
              )}
              {node.placeholder && (
                <Chip size="small" label="Placeholder" color="warning" variant="outlined" sx={{ height: 20, fontSize: "0.6875rem" }} />
              )}
              {summary && (
                <Typography variant="caption" noWrap sx={{ minWidth: 0 }}>
                  {summary}
                </Typography>
              )}
            </Box>
          )}
          {detached && (
            <Typography variant="caption" sx={{ color: "warning.main" }}>
              Not linked to the entry agent.
            </Typography>
          )}
          {diagnostics.map((message, index) => (
            <Typography key={`${index}-${message}`} variant="caption" sx={{ color: "error.main" }}>
              {message}
            </Typography>
          ))}
        </Box>
      )}
    </Box>
  );
}

export default memo(AgentFlowNode);
