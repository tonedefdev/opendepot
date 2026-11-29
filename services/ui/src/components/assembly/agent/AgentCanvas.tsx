"use client";

import * as React from "react";
import Alert from "@mui/material/Alert";
import Box from "@mui/material/Box";
import Button from "@mui/material/Button";
import Chip from "@mui/material/Chip";
import IconButton from "@mui/material/IconButton";
import MenuItem from "@mui/material/MenuItem";
import Stack from "@mui/material/Stack";
import TextField from "@mui/material/TextField";
import Typography from "@mui/material/Typography";
import AutoAwesome from "@mui/icons-material/AutoAwesome";
import Build from "@mui/icons-material/Build";
import Delete from "@mui/icons-material/Delete";
import Download from "@mui/icons-material/Download";
import Extension from "@mui/icons-material/Extension";
import SmartToy from "@mui/icons-material/SmartToy";
import type { BrowseResource } from "@/lib/api";
import { adviseAgentAssembly } from "./api";
import { DiagnosticList, ExportAgentDialog, JevPanel } from "./AgentPanels";
import { layoutAgentTree, LAYOUT_NODE_HEIGHT, LAYOUT_NODE_WIDTH } from "./layout";
import { loadAgentDocument, saveAgentDocument } from "./storage";
import {
  AGENT_DELEGATE_CONTEXTS,
  AGENT_DELEGATE_MODES,
  EMPTY_AGENT_DOCUMENT,
  type AgentAdvisory,
  type AgentDelegateContext,
  type AgentDelegateMode,
  type AgentDocument,
  type AgentLink,
  type AgentLinkType,
  type AgentNode,
  type AgentNodeKind,
} from "./types";
import { validateAgentDocument } from "./validate";

const PALETTE_WIDTH = 240;
/** Dispatched by the guided tour after it writes an agent tutorial draft to storage. */
export const TOUR_RELOAD_AGENT_EVENT = "opendepot:assembly:tour-reload-agent";

const LINK_TARGET_KIND: Record<AgentLinkType, AgentNodeKind> = {
  uses: "skill",
  calls: "mcpServer",
  delegates: "agent",
  retry: "agent",
};

const NODE_PREFIX: Record<AgentNodeKind, string> = {
  agent: "agent",
  skill: "skill",
  mcpServer: "mcp",
};

export interface AgentCanvasProps {
  agents: BrowseResource[];
  skills: BrowseResource[];
  mcpServers: BrowseResource[];
}

function nextId(prefix: string, taken: Set<string>): string {
  let index = 1;
  while (taken.has(`${prefix}-${index}`)) {
    index += 1;
  }
  return `${prefix}-${index}`;
}

function linkDefaults(type: AgentLinkType): Partial<AgentLink> {
  switch (type) {
    case "calls":
      return { tools: [] };
    case "delegates":
      return { mode: "subagent", context: "task-only" };
    case "retry":
      return { maxIterations: 1, until: "" };
    default:
      return {};
  }
}

function resourceKind(resource: BrowseResource): AgentNodeKind {
  if (resource.kind === "skill") return "skill";
  if (resource.kind === "mcpserver") return "mcpServer";
  return "agent";
}

function nodeIcon(kind: AgentNodeKind) {
  if (kind === "agent") return <SmartToy fontSize="small" />;
  if (kind === "skill") return <Extension fontSize="small" />;
  return <Build fontSize="small" />;
}

export default function AgentCanvas({ agents, skills, mcpServers }: AgentCanvasProps) {
  const [doc, setDoc] = React.useState<AgentDocument>(EMPTY_AGENT_DOCUMENT);
  const [loaded, setLoaded] = React.useState(false);
  const [selectedLinkId, setSelectedLinkId] = React.useState<string | null>(null);
  const [draft, setDraft] = React.useState<{ type: AgentLinkType; from: string; to: string }>({
    type: "uses",
    from: "",
    to: "",
  });
  const [advisories, setAdvisories] = React.useState<AgentAdvisory[]>([]);
  const [jevModel, setJevModel] = React.useState<string>("jev");
  const [jevError, setJevError] = React.useState<string | null>(null);
  const [jevNotice, setJevNotice] = React.useState<string | null>(null);
  const [jevBusy, setJevBusy] = React.useState(false);
  const [exportOpen, setExportOpen] = React.useState(false);

  React.useEffect(() => {
    setDoc(loadAgentDocument());
    setLoaded(true);
  }, []);

  // The guided tour writes an agent tutorial draft to storage and asks the
  // canvas to reload it. Re-reading here keeps the autosave effect from
  // writing stale in-memory state back over the tour draft.
  React.useEffect(() => {
    const reloadFromStorage = () => setDoc(loadAgentDocument());
    window.addEventListener(TOUR_RELOAD_AGENT_EVENT, reloadFromStorage);
    return () => window.removeEventListener(TOUR_RELOAD_AGENT_EVENT, reloadFromStorage);
  }, []);

  React.useEffect(() => {
    if (loaded) {
      saveAgentDocument(doc);
    }
  }, [doc, loaded]);

  const diagnostics = React.useMemo(() => validateAgentDocument(doc), [doc]);
  const layout = React.useMemo(() => layoutAgentTree(doc), [doc]);
  const selectedLink = doc.links.find((link) => link.id === selectedLinkId) ?? null;
  const palette: Array<{ resource: BrowseResource; kind: AgentNodeKind }> = [
    ...agents.map((resource) => ({ resource, kind: "agent" as const })),
    ...skills.map((resource) => ({ resource, kind: "skill" as const })),
    ...mcpServers.map((resource) => ({ resource, kind: "mcpServer" as const })),
  ];
  const hasPlaceholder = doc.nodes.some((node) => node.placeholder);

  const updateDoc = (update: (current: AgentDocument) => AgentDocument) => setDoc((current) => update(current));

  const addNode = (resource: BrowseResource, kind: AgentNodeKind) => {
    updateDoc((current) => {
      const id = nextId(NODE_PREFIX[kind], new Set(current.nodes.map((node) => node.id)));
      const node: AgentNode = {
        id,
        kind,
        ref: { namespace: resource.namespace, name: resource.name, version: resource.latestVersion },
        label: resource.name,
        ...(kind === "agent" && current.nodes.every((item) => !item.entry) ? { entry: true } : {}),
      };
      return { ...current, nodes: [...current.nodes, node] };
    });
  };

  const toggleEntry = (nodeId: string) => {
    updateDoc((current) => ({
      ...current,
      nodes: current.nodes.map((node) =>
        node.kind !== "agent" ? node : { ...node, entry: node.id === nodeId ? !node.entry : false },
      ),
    }));
  };

  const removeNode = (nodeId: string) => {
    updateDoc((current) => ({
      ...current,
      nodes: current.nodes.filter((node) => node.id !== nodeId),
      links: current.links.filter((link) => link.from !== nodeId && link.to !== nodeId),
    }));
    setSelectedLinkId(null);
  };

  const addLink = () => {
    if (!draft.from || !draft.to) return;
    updateDoc((current) => {
      const id = nextId("link", new Set(current.links.map((link) => link.id)));
      const link: AgentLink = { id, from: draft.from, to: draft.to, type: draft.type, ...linkDefaults(draft.type) };
      return { ...current, links: [...current.links, link] };
    });
    setSelectedLinkId(null);
  };

  const updateLink = (linkId: string, patch: Partial<AgentLink>) => {
    updateDoc((current) => ({
      ...current,
      links: current.links.map((link) => (link.id === linkId ? { ...link, ...patch } : link)),
    }));
  };

  const removeLink = (linkId: string) => {
    updateDoc((current) => ({ ...current, links: current.links.filter((link) => link.id !== linkId) }));
    setSelectedLinkId(null);
  };

  const askJev = async () => {
    setJevBusy(true);
    const result = await adviseAgentAssembly(doc);
    setJevBusy(false);
    if ("error" in result) {
      setAdvisories([]);
      setJevNotice(null);
      setJevError(result.error.message);
      return;
    }
    setJevError(null);
    setJevModel(result.data.model ?? "jev");
    setAdvisories(result.data.advisories);
    setJevNotice(result.data.fallback ? (result.data.notice ?? "Jev is unavailable. Deterministic advice is shown.") : (result.data.notice ?? null));
  };

  const acceptAdvice = (advisory: AgentAdvisory) => {
    if (!advisory.probabilities || !advisory.mode) return;
    const mode = advisory.mode;
    updateLink(advisory.linkId, {
      mode,
      decision: {
        decidedBy: "jev",
        model: jevModel,
        probabilities: advisory.probabilities,
        confidence: advisory.probabilities[mode],
        riskFlags: advisory.riskFlags,
        decidedAt: new Date().toISOString(),
      },
    });
  };

  const overrideAdvice = (advisory: AgentAdvisory, mode: AgentDelegateMode) => {
    const probabilities = advisory.probabilities;
    updateLink(advisory.linkId, {
      mode,
      decision: probabilities
        ? {
            decidedBy: "user",
            model: "user",
            probabilities,
            confidence: probabilities[mode],
            riskFlags: advisory.riskFlags,
            decidedAt: new Date().toISOString(),
          }
        : undefined,
    });
  };

  const targetNodes = doc.nodes.filter((node) => node.kind === LINK_TARGET_KIND[draft.type]);
  const sourceAgents = doc.nodes.filter((node) => node.kind === "agent");

  return (
    <Stack direction={{ xs: "column", md: "row" }} spacing={2} sx={{ p: 2, height: "100%", minHeight: 0, width: "100%" }} data-testid="agent-canvas">
      <Stack spacing={1} sx={{ width: { xs: "100%", md: PALETTE_WIDTH }, flexShrink: 0, overflow: "auto" }} data-testid="agent-palette" data-tour="agent-palette">
        <Typography variant="overline" color="text.secondary">
          Palette
        </Typography>
        {palette.length === 0 && (
          <Typography variant="body2" color="text.secondary">
            No visible agents, skills, or MCP servers.
          </Typography>
        )}
        {palette.map(({ resource, kind }) => (
          <Button
            key={`${kind}-${resource.namespace}-${resource.name}`}
            variant="outlined"
            size="small"
            startIcon={nodeIcon(kind)}
            onClick={() => addNode(resource, resourceKind(resource))}
            sx={{ justifyContent: "flex-start", textTransform: "none" }}
          >
            {`${resource.namespace}/${resource.name}`}
          </Button>
        ))}
      </Stack>

      <Box sx={{ flex: 1, minWidth: 0, minHeight: 0, overflow: "auto", border: 1, borderColor: "divider", borderRadius: 1 }}>
        {doc.nodes.length === 0 ? (
          <Typography variant="body2" color="text.secondary" sx={{ p: 3 }}>
            Add an agent from the palette. Mark exactly one agent as the entry.
          </Typography>
        ) : (
          <Box sx={{ position: "relative", width: layout.width, height: layout.height, minWidth: "100%" }} data-testid="agent-tree">
            <svg width={layout.width} height={layout.height} style={{ position: "absolute", inset: 0, pointerEvents: "none" }} aria-hidden>
              {layout.edges.map((edge) => (
                <path
                  key={`${edge.linkId}-${edge.kind}`}
                  d={edge.path}
                  fill="none"
                  stroke={edge.kind === "retry" ? "#03DEB8" : "#8b949e"}
                  strokeWidth={1.5}
                  strokeDasharray={edge.kind === "extra" || edge.kind === "retry" ? "6 4" : undefined}
                  data-testid={`agent-edge-${edge.kind}`}
                />
              ))}
            </svg>
            {layout.edges.map(
              (edge) =>
                edge.label && (
                  <Typography
                    key={`${edge.linkId}-label`}
                    variant="caption"
                    sx={{ position: "absolute", left: edge.label.x, top: edge.label.y, color: "#03DEB8", fontFamily: "var(--od-font-mono)" }}
                  >
                    {edge.label.text}
                  </Typography>
                ),
            )}
            {layout.nodes.map((item) => (
              <Box
                key={item.id}
                data-testid={`agent-node-${item.id}`}
                data-tour={item.node.kind === "skill" ? "agent-skill" : item.node.kind === "mcpServer" ? "agent-mcp" : item.node.entry ? "agent-entry" : undefined}
                sx={{
                  position: "absolute",
                  left: item.x,
                  top: item.y,
                  width: LAYOUT_NODE_WIDTH,
                  height: LAYOUT_NODE_HEIGHT,
                  border: 1,
                  borderColor: item.node.placeholder ? "text.secondary" : "divider",
                  borderStyle: item.node.placeholder ? "dashed" : "solid",
                  borderRadius: 1,
                  p: 1,
                  bgcolor: "background.paper",
                  overflow: "hidden",
                }}
              >
                <Stack direction="row" spacing={0.5} sx={{ alignItems: "center" }}>
                  {nodeIcon(item.node.kind)}
                  <Typography variant="body2" noWrap sx={{ flex: 1 }}>
                    {item.node.label ?? item.node.ref.name}
                  </Typography>
                </Stack>
                <Stack direction="row" spacing={0.5} sx={{ mt: 0.5 }}>
                  {item.node.kind === "agent" && (
                    <Chip
                      size="small"
                      label={item.node.entry ? "Entry" : "Make entry"}
                      color={item.node.entry ? "primary" : "default"}
                      variant={item.node.entry ? "filled" : "outlined"}
                      onClick={() => toggleEntry(item.node.id)}
                      data-testid={`agent-entry-${item.node.id}`}
                      data-tour={item.node.entry ? "agent-entry-chip" : undefined}
                    />
                  )}
                  {item.node.placeholder && <Chip size="small" color="warning" label="Placeholder" />}
                  <IconButton size="small" aria-label={`Remove ${item.id}`} onClick={() => removeNode(item.node.id)}>
                    <Delete fontSize="inherit" />
                  </IconButton>
                </Stack>
              </Box>
            ))}
          </Box>
        )}
        {layout.detached.length > 0 && (
          <Alert severity="warning" sx={{ m: 1 }}>
            Not reachable from the entry agent: {layout.detached.join(", ")}
          </Alert>
        )}
      </Box>

      <Stack spacing={2} sx={{ width: { xs: "100%", md: 360 }, flexShrink: 0, overflow: "auto" }} data-testid="agent-inspector">
        <Stack spacing={1}>
          <Typography variant="overline" color="text.secondary">
            Links
          </Typography>
          <Stack direction="row" spacing={1}>
            <TextField select size="small" label="Type" value={draft.type} onChange={(event) => setDraft({ ...draft, type: event.target.value as AgentLinkType, to: "" })} sx={{ flex: 1 }}>
              {(["uses", "calls", "delegates", "retry"] as AgentLinkType[]).map((type) => (
                <MenuItem key={type} value={type}>
                  {type}
                </MenuItem>
              ))}
            </TextField>
            <TextField select size="small" label="From" value={draft.from} onChange={(event) => setDraft({ ...draft, from: event.target.value })} sx={{ flex: 1 }}>
              {sourceAgents.map((node) => (
                <MenuItem key={node.id} value={node.id}>
                  {node.id}
                </MenuItem>
              ))}
            </TextField>
          </Stack>
          <Stack direction="row" spacing={1}>
            <TextField select size="small" label="To" value={draft.to} onChange={(event) => setDraft({ ...draft, to: event.target.value })} sx={{ flex: 1 }}>
              {targetNodes.map((node) => (
                <MenuItem key={node.id} value={node.id}>
                  {node.id}
                </MenuItem>
              ))}
            </TextField>
            <Button variant="outlined" onClick={addLink} disabled={!draft.from || !draft.to}>
              Add link
            </Button>
          </Stack>
          {doc.links.map((link) => (
            <Stack key={link.id} direction="row" spacing={1} sx={{ alignItems: "center" }}>
              <Chip
                size="small"
                label={`${link.type}: ${link.from} → ${link.to}`}
                variant={selectedLinkId === link.id ? "filled" : "outlined"}
                onClick={() => setSelectedLinkId(link.id)}
                data-testid={`agent-link-${link.id}`}
                data-tour={
                  link.type === "retry"
                    ? "agent-retry"
                    : link.type === "delegates" && link.group
                      ? "agent-parallel"
                      : link.type === "delegates"
                        ? "agent-subagent"
                        : undefined
                }
                sx={{ flex: 1, justifyContent: "flex-start" }}
              />
              {link.decision && <Chip size="small" label={link.decision.decidedBy} />}
              <IconButton size="small" aria-label={`Remove ${link.id}`} onClick={() => removeLink(link.id)}>
                <Delete fontSize="inherit" />
              </IconButton>
            </Stack>
          ))}
        </Stack>

        {selectedLink && (
          <Stack spacing={1.5} sx={{ border: 1, borderColor: "divider", borderRadius: 1, p: 1.5 }} data-testid="agent-link-editor">
            <Typography variant="subtitle2">Edit {selectedLink.id}</Typography>
            {selectedLink.type === "calls" && (
              <TextField
                size="small"
                label="Tool allow-list (comma separated, empty means all tools)"
                value={(selectedLink.tools ?? []).join(", ")}
                onChange={(event) =>
                  updateLink(selectedLink.id, {
                    tools: event.target.value.split(",").map((item) => item.trim()).filter((item) => item.length > 0),
                  })
                }
                slotProps={{ htmlInput: { "data-testid": "agent-link-tools" } }}
              />
            )}
            {selectedLink.type === "delegates" && (
              <>
                <TextField select size="small" label="Mode" value={selectedLink.mode ?? "subagent"} onChange={(event) => updateLink(selectedLink.id, { mode: event.target.value as AgentDelegateMode })}>
                  {AGENT_DELEGATE_MODES.map((mode) => (
                    <MenuItem key={mode} value={mode}>
                      {mode}
                    </MenuItem>
                  ))}
                </TextField>
                <TextField select size="small" label="Context" value={selectedLink.context ?? "task-only"} onChange={(event) => updateLink(selectedLink.id, { context: event.target.value as AgentDelegateContext, outputs: event.target.value === "outputs" ? (selectedLink.outputs ?? []) : undefined })}>
                  {AGENT_DELEGATE_CONTEXTS.map((context) => (
                    <MenuItem key={context} value={context}>
                      {context}
                    </MenuItem>
                  ))}
                </TextField>
                {selectedLink.context === "outputs" && (
                  <TextField
                    size="small"
                    label="Outputs (comma separated)"
                    value={(selectedLink.outputs ?? []).join(", ")}
                    onChange={(event) => updateLink(selectedLink.id, { outputs: event.target.value.split(",").map((item) => item.trim()).filter((item) => item.length > 0) })}
                    slotProps={{ htmlInput: { "data-testid": "agent-link-outputs" } }}
                  />
                )}
                <TextField size="small" label="Parallel group" value={selectedLink.group ?? ""} onChange={(event) => updateLink(selectedLink.id, { group: event.target.value.trim() || undefined })} />
              </>
            )}
            {selectedLink.type === "retry" && (
              <>
                <TextField
                  size="small"
                  type="number"
                  label="Max iterations (1 to 10)"
                  value={selectedLink.maxIterations ?? 1}
                  onChange={(event) => updateLink(selectedLink.id, { maxIterations: Number(event.target.value) })}
                  slotProps={{ htmlInput: { min: 1, max: 10, "data-testid": "agent-link-iterations" } }}
                />
                <TextField
                  size="small"
                  multiline
                  label="Until (exit condition, 512 characters max)"
                  value={selectedLink.until ?? ""}
                  onChange={(event) => updateLink(selectedLink.id, { until: event.target.value })}
                  slotProps={{ htmlInput: { maxLength: 512, "data-testid": "agent-link-until" } }}
                />
              </>
            )}
          </Stack>
        )}

        <Stack spacing={1}>
          <Stack direction="row" spacing={1}>
            <Button variant="outlined" startIcon={<AutoAwesome />} onClick={askJev} disabled={jevBusy || doc.links.length === 0} data-testid="agent-ask-jev" data-tour="agent-ask-jev">
              {jevBusy ? "Asking Jev…" : "Ask Jev"}
            </Button>
            <Button variant="contained" startIcon={<Download />} onClick={() => setExportOpen(true)} disabled={hasPlaceholder || doc.nodes.length === 0} data-testid="agent-export-open" data-tour="agent-export">
              Export
            </Button>
          </Stack>
          <JevPanel
            advisories={advisories}
            notice={jevNotice}
            error={jevError}
            links={doc.links}
            onAccept={acceptAdvice}
            onOverride={overrideAdvice}
          />
        </Stack>

        <Stack spacing={1} data-tour="agent-validation">
          <Typography variant="overline" color="text.secondary">
            Validation
          </Typography>
          {diagnostics.length === 0 ? (
            <Typography variant="body2" color="text.secondary">
              No problems found.
            </Typography>
          ) : (
            <DiagnosticList items={diagnostics} />
          )}
        </Stack>
      </Stack>

      <ExportAgentDialog open={exportOpen} doc={doc} onClose={() => setExportOpen(false)} />
    </Stack>
  );
}
