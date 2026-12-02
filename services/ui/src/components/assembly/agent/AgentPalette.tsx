"use client";

import * as React from "react";
import Box from "@mui/material/Box";
import ButtonBase from "@mui/material/ButtonBase";
import Collapse from "@mui/material/Collapse";
import TextField from "@mui/material/TextField";
import Typography from "@mui/material/Typography";
import ExpandMoreIcon from "@mui/icons-material/ExpandMore";
import type { BrowseResource } from "@/lib/api";
import { NODE_KIND_COLOR } from "./links";
import type { AgentNodeKind } from "./types";

/** dataTransfer type for a palette item dragged onto the canvas. */
export const AGENT_PALETTE_DRAG_TYPE = "application/opendepot-agent-resource";

export interface AgentPaletteDragPayload {
  kind: AgentNodeKind;
  resource: BrowseResource;
}

export interface AgentPaletteProps {
  agents: BrowseResource[];
  skills: BrowseResource[];
  mcpServers: BrowseResource[];
  onAdd: (resource: BrowseResource, kind: AgentNodeKind) => void;
}

function displayVersion(version: string): string {
  if (!version) return "";
  return version.startsWith("v") ? version : `v${version}`;
}

function matches(resource: BrowseResource, query: string): boolean {
  const q = query.trim().toLowerCase();
  if (!q) return true;
  return resource.name.toLowerCase().includes(q) || resource.namespace.toLowerCase().includes(q);
}

interface SectionProps {
  title: string;
  kind: AgentNodeKind;
  items: BrowseResource[];
  emptyText: string;
  onAdd: (resource: BrowseResource, kind: AgentNodeKind) => void;
}

function PaletteSection({ title, kind, items, emptyText, onAdd }: SectionProps) {
  const [open, setOpen] = React.useState(true);
  const regionId = React.useId();

  return (
    <Box component="section" aria-label={title} sx={{ mb: 1 }}>
      <ButtonBase
        onClick={() => setOpen((value) => !value)}
        aria-expanded={open}
        aria-controls={regionId}
        sx={{ width: "100%", justifyContent: "space-between", py: 0.5, mb: 0.5, borderRadius: 1 }}
      >
        <Typography variant="caption" fontWeight={600} color="text.secondary">
          {title}
        </Typography>
        <Box sx={{ display: "flex", alignItems: "center", gap: 0.5 }}>
          <Typography variant="caption" color="text.secondary" sx={{ fontVariantNumeric: "tabular-nums" }}>
            {items.length}
          </Typography>
          <ExpandMoreIcon
            sx={{ fontSize: 16, color: "text.secondary", transform: open ? "none" : "rotate(-90deg)", transition: "transform 150ms" }}
          />
        </Box>
      </ButtonBase>
      <Collapse in={open} id={regionId}>
        {items.map((resource) => (
          <Box
            key={`${resource.namespace}/${resource.name}`}
            role="button"
            tabIndex={0}
            draggable
            aria-label={`Add ${resource.namespace}/${resource.name}`}
            onDragStart={(event) => {
              const payload: AgentPaletteDragPayload = { kind, resource };
              event.dataTransfer.setData(AGENT_PALETTE_DRAG_TYPE, JSON.stringify(payload));
              event.dataTransfer.effectAllowed = "move";
            }}
            onClick={() => onAdd(resource, kind)}
            onKeyDown={(event) => {
              if (event.key === "Enter" || event.key === " ") {
                event.preventDefault();
                onAdd(resource, kind);
              }
            }}
            sx={{
              p: 1,
              mb: 0.75,
              borderRadius: 1,
              border: "1px solid",
              borderColor: "divider",
              cursor: "grab",
              "&:hover": { borderColor: NODE_KIND_COLOR[kind], bgcolor: "action.hover" },
              "&:focus-visible": { outline: "2px solid var(--od-accent)", outlineOffset: 1 },
            }}
          >
            <Typography variant="body2" fontWeight={600} noWrap>
              {resource.name}
            </Typography>
            <Typography variant="caption" color="text.secondary" noWrap sx={{ display: "block" }}>
              {resource.latestVersion ? `${resource.namespace} · ${displayVersion(resource.latestVersion)}` : resource.namespace}
            </Typography>
          </Box>
        ))}
        {items.length === 0 && (
          <Typography variant="caption" color="text.secondary" sx={{ display: "block", mb: 1 }}>
            {emptyText}
          </Typography>
        )}
      </Collapse>
    </Box>
  );
}

/** Searchable resource palette for the Agent canvas, split by kind like Modules and Providers on the Tofu canvas. */
export default function AgentPalette({ agents, skills, mcpServers, onAdd }: AgentPaletteProps) {
  const [query, setQuery] = React.useState("");
  const filteredAgents = React.useMemo(() => agents.filter((item) => matches(item, query)), [agents, query]);
  const filteredSkills = React.useMemo(() => skills.filter((item) => matches(item, query)), [skills, query]);
  const filteredMcp = React.useMemo(() => mcpServers.filter((item) => matches(item, query)), [mcpServers, query]);
  const searching = query.trim().length > 0;

  return (
    <>
      <TextField
        id="agent-resource-search"
        size="small"
        placeholder="Search agents, skills, MCP servers…"
        value={query}
        onChange={(event) => setQuery(event.target.value)}
        slotProps={{ htmlInput: { "aria-label": "Search agents, skills, and MCP servers" } }}
      />
      <Box sx={{ overflowY: "auto", flex: 1, minHeight: 0 }} data-testid="agent-palette" data-tour="agent-palette">
        <PaletteSection
          title="Agents"
          kind="agent"
          items={filteredAgents}
          emptyText={searching ? "No agents match." : "No agents found."}
          onAdd={onAdd}
        />
        <PaletteSection
          title="Skills"
          kind="skill"
          items={filteredSkills}
          emptyText={searching ? "No skills match." : "No skills found."}
          onAdd={onAdd}
        />
        <PaletteSection
          title="MCP servers"
          kind="mcpServer"
          items={filteredMcp}
          emptyText={searching ? "No MCP servers match." : "No MCP servers found."}
          onAdd={onAdd}
        />
      </Box>
    </>
  );
}
