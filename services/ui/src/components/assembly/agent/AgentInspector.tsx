"use client";

import * as React from "react";
import Link from "next/link";
import Box from "@mui/material/Box";
import Button from "@mui/material/Button";
import ButtonBase from "@mui/material/ButtonBase";
import Chip from "@mui/material/Chip";
import Divider from "@mui/material/Divider";
import FormControlLabel from "@mui/material/FormControlLabel";
import IconButton from "@mui/material/IconButton";
import MenuItem from "@mui/material/MenuItem";
import Paper from "@mui/material/Paper";
import Stack from "@mui/material/Stack";
import Switch from "@mui/material/Switch";
import TextField from "@mui/material/TextField";
import ToggleButton from "@mui/material/ToggleButton";
import ToggleButtonGroup from "@mui/material/ToggleButtonGroup";
import Typography from "@mui/material/Typography";
import ArrowForwardIcon from "@mui/icons-material/ArrowForward";
import AutoAwesome from "@mui/icons-material/AutoAwesome";
import CloseIcon from "@mui/icons-material/Close";
import DeleteOutlineIcon from "@mui/icons-material/DeleteOutline";
import { DepotKindIcon, type DepotKind } from "@/components/DepotKindIcon";
import { DiagnosticList, JevAdvisoryCard, JevPanel } from "./AgentPanels";
import {
  DELEGATE_CONTEXT_HELP,
  DELEGATE_MODE_HELP,
  NODE_KIND_COLOR,
  NODE_KIND_LABEL,
  NODE_PREFIX_LABEL,
  NODE_ROUTE_KIND,
  linkSummary,
  nodeDisplayName,
  parseList,
} from "./links";
import {
  AGENT_DELEGATE_CONTEXTS,
  AGENT_DELEGATE_MODES,
  AGENT_MAX_ITERATIONS,
  AGENT_MAX_UNTIL_CHARS,
  type AgentAdvisory,
  type AgentDelegateContext,
  type AgentDelegateMode,
  type AgentDiagnostic,
  type AgentDocument,
  type AgentLink,
  type AgentLinkType,
  type AgentNode,
  type AgentNodeKind,
} from "./types";

export type AgentInspectorSelection = { type: "node"; id: string } | { type: "link"; id: string } | { type: "jev" };

export interface AgentInspectorProps {
  doc: AgentDocument;
  selection: AgentInspectorSelection;
  diagnostics: AgentDiagnostic[];
  advisories: AgentAdvisory[];
  jevNotice: string | null;
  jevError: string | null;
  onClose: () => void;
  onSelect: (selection: AgentInspectorSelection) => void;
  onUpdateLink: (linkId: string, patch: Partial<AgentLink>) => void;
  onRetypeLink: (linkId: string, type: AgentLinkType) => void;
  onRemoveLink: (linkId: string) => void;
  onRemoveNode: (nodeId: string) => void;
  onToggleEntry: (nodeId: string) => void;
  onAcceptAdvice: (advisory: AgentAdvisory) => void;
  onOverrideAdvice: (advisory: AgentAdvisory, mode: AgentDelegateMode) => void;
}

const ICON_KIND: Record<AgentNodeKind, DepotKind> = { agent: "agent", skill: "skill", mcpServer: "mcpserver" };

const LINK_TITLE: Record<AgentLinkType, string> = {
  uses: "Uses link",
  calls: "Calls link",
  delegates: "Delegates link",
  retry: "Retry link",
};

const LINK_HELP: Record<AgentLinkType, string> = {
  uses: "The agent loads this skill's instructions. Uses links have no settings.",
  calls: "The agent can call tools on this MCP server.",
  delegates: "The agent hands a task to the target agent.",
  retry: "Reruns an ancestor agent until the exit condition is met. The target must be an ancestor of the source.",
};

function SectionLabel({ children }: { children: React.ReactNode }) {
  return (
    <Typography variant="caption" fontWeight={600} color="text.secondary" sx={{ display: "block", textTransform: "uppercase", letterSpacing: "0.05em" }}>
      {children}
    </Typography>
  );
}

/**
 * A text field that keeps what the user types and commits a parsed value on every change. Parsing on each
 * keystroke without local state would eat the separator or space the user is in the middle of typing.
 */
function CommitField({
  initial,
  onCommit,
  ...props
}: { initial: string; onCommit: (value: string) => void } & Omit<React.ComponentProps<typeof TextField>, "value" | "onChange">) {
  const [value, setValue] = React.useState(initial);
  return (
    <TextField
      {...props}
      value={value}
      onChange={(event) => {
        setValue(event.target.value);
        onCommit(event.target.value);
      }}
    />
  );
}

function NodeHeading({ node }: { node: AgentNode }) {
  const href = `/${encodeURIComponent(node.ref.namespace)}/${NODE_ROUTE_KIND[node.kind]}/${encodeURIComponent(node.ref.name)}`;
  return (
    <Box sx={{ minWidth: 0 }}>
      <Box sx={{ display: "flex", alignItems: "center", gap: 0.5, minWidth: 0 }}>
        <DepotKindIcon kind={ICON_KIND[node.kind]} sx={{ fontSize: 18, color: NODE_KIND_COLOR[node.kind], flexShrink: 0 }} />
        <Typography variant="caption" color="text.secondary">
          {NODE_PREFIX_LABEL[node.kind]}
        </Typography>
        <Typography noWrap sx={{ fontWeight: 700, fontSize: "0.9375rem", minWidth: 0 }}>
          {nodeDisplayName(node)}
        </Typography>
      </Box>
      <Typography variant="caption" color="text.secondary" component="div" sx={{ mt: 0.25 }}>
        {NODE_KIND_LABEL[node.kind]} ·{" "}
        {node.placeholder ? (
          <Box component="span" sx={{ fontFamily: "var(--od-font-mono)" }}>
            {`${node.ref.namespace}/${node.ref.name} · ${node.ref.version}`}
          </Box>
        ) : (
          <Box
            component={Link}
            href={href}
            sx={{ color: "inherit", fontFamily: "var(--od-font-mono)", textDecoration: "none", "&:hover": { color: "text.primary", textDecoration: "underline" } }}
          >
            {`${node.ref.namespace}/${node.ref.name} · ${node.ref.version}`}
          </Box>
        )}
      </Typography>
    </Box>
  );
}

function LinkRow({ link, otherName, direction, onClick }: { link: AgentLink; otherName: string; direction: "out" | "in"; onClick: () => void }) {
  return (
    <ButtonBase
      onClick={onClick}
      sx={{ display: "flex", alignItems: "center", gap: 1, width: "100%", justifyContent: "flex-start", px: 1, py: 0.75, borderRadius: 1, border: "1px solid", borderColor: "divider", "&:hover": { bgcolor: "action.hover" } }}
    >
      <Typography variant="caption" sx={{ flexShrink: 0, fontWeight: 600 }}>
        {linkSummary(link)}
      </Typography>
      <ArrowForwardIcon sx={{ fontSize: 14, color: "text.secondary", transform: direction === "in" ? "rotate(180deg)" : "none" }} />
      <Typography variant="body2" noWrap sx={{ minWidth: 0, flex: 1, textAlign: "left" }}>
        {otherName}
      </Typography>
    </ButtonBase>
  );
}

function NodeView({ node, props }: { node: AgentNode; props: AgentInspectorProps }) {
  const { doc, diagnostics, onSelect, onToggleEntry, onRemoveNode } = props;
  const names = new Map(doc.nodes.map((item) => [item.id, nodeDisplayName(item)]));
  const outgoing = doc.links.filter((link) => link.from === node.id);
  const incoming = doc.links.filter((link) => link.to === node.id);
  const nodeDiagnostics = diagnostics.filter((item) => item.nodeId === node.id);
  const description = node.label && node.label !== node.ref.name ? node.label : null;

  return (
    <Stack spacing={2}>
      <NodeHeading node={node} />
      {description && <Typography variant="body2">{description}</Typography>}
      {node.kind === "agent" && (
        <FormControlLabel
          control={<Switch size="small" checked={Boolean(node.entry)} onChange={() => onToggleEntry(node.id)} />}
          label={<Typography variant="body2">Entry agent</Typography>}
          slotProps={{ typography: { component: "span" } }}
          data-testid="agent-inspector-entry"
          sx={{ ml: 0, gap: 1 }}
        />
      )}
      {node.placeholder && (
        <Typography variant="body2" color="warning.main">
          This is a placeholder. Replace it with a real resource before you export.
        </Typography>
      )}
      {nodeDiagnostics.length > 0 && <DiagnosticList items={nodeDiagnostics} />}
      {node.kind === "agent" && (
        <Stack spacing={0.75}>
          <SectionLabel>Links from this agent</SectionLabel>
          {outgoing.length === 0 ? (
            <Typography variant="body2" color="text.secondary">
              None yet. Drag from the handle on the right edge of the node to a skill, MCP server, or agent.
            </Typography>
          ) : (
            outgoing.map((link) => (
              <LinkRow key={link.id} link={link} direction="out" otherName={names.get(link.to) ?? link.to} onClick={() => onSelect({ type: "link", id: link.id })} />
            ))
          )}
        </Stack>
      )}
      <Stack spacing={0.75}>
        <SectionLabel>Links to this {NODE_KIND_LABEL[node.kind].toLowerCase()}</SectionLabel>
        {incoming.length === 0 ? (
          <Typography variant="body2" color="text.secondary">
            None yet. Drag from an agent&apos;s right handle onto this node.
          </Typography>
        ) : (
          incoming.map((link) => (
            <LinkRow key={link.id} link={link} direction="in" otherName={names.get(link.from) ?? link.from} onClick={() => onSelect({ type: "link", id: link.id })} />
          ))
        )}
      </Stack>
      <Divider />
      <Button color="error" size="small" startIcon={<DeleteOutlineIcon />} onClick={() => onRemoveNode(node.id)} sx={{ alignSelf: "flex-start" }}>
        Remove from canvas
      </Button>
    </Stack>
  );
}

function LinkView({ link, props }: { link: AgentLink; props: AgentInspectorProps }) {
  const { doc, diagnostics, advisories, onSelect, onUpdateLink, onRetypeLink, onRemoveLink, onAcceptAdvice, onOverrideAdvice } = props;
  const from = doc.nodes.find((node) => node.id === link.from);
  const to = doc.nodes.find((node) => node.id === link.to);
  const fromName = from ? nodeDisplayName(from) : link.from;
  const toName = to ? nodeDisplayName(to) : link.to;
  const agentToAgent = from?.kind === "agent" && to?.kind === "agent";
  const linkDiagnostics = diagnostics.filter((item) => item.path === `links/${link.id}`);
  const advisory = advisories.find((item) => item.linkId === link.id);
  const mode = link.mode ?? "subagent";
  const context = link.context ?? "task-only";
  const untilLength = [...(link.until ?? "")].length;

  return (
    <Stack spacing={2} data-testid="agent-link-editor">
      <Box>
        <Typography sx={{ fontWeight: 700, fontSize: "0.9375rem" }}>{LINK_TITLE[link.type]}</Typography>
        <Box sx={{ display: "flex", alignItems: "center", gap: 0.5, mt: 0.25, minWidth: 0 }}>
          <ButtonBase onClick={() => onSelect({ type: "node", id: link.from })} sx={{ borderRadius: 0.5, minWidth: 0 }}>
            <Typography variant="body2" noWrap sx={{ fontFamily: "var(--od-font-mono)", fontSize: "0.8125rem" }}>
              {fromName}
            </Typography>
          </ButtonBase>
          <ArrowForwardIcon sx={{ fontSize: 14, color: "text.secondary", flexShrink: 0 }} />
          <ButtonBase onClick={() => onSelect({ type: "node", id: link.to })} sx={{ borderRadius: 0.5, minWidth: 0 }}>
            <Typography variant="body2" noWrap sx={{ fontFamily: "var(--od-font-mono)", fontSize: "0.8125rem" }}>
              {toName}
            </Typography>
          </ButtonBase>
        </Box>
      </Box>

      {agentToAgent && (
        <ToggleButtonGroup
          exclusive
          fullWidth
          size="small"
          value={link.type}
          onChange={(_event, next: AgentLinkType | null) => next && onRetypeLink(link.id, next)}
          aria-label="Link type"
          data-testid="agent-link-type"
        >
          <ToggleButton value="delegates">Delegates</ToggleButton>
          <ToggleButton value="retry">Retry</ToggleButton>
        </ToggleButtonGroup>
      )}
      <Typography variant="body2" color="text.secondary">
        {LINK_HELP[link.type]}
      </Typography>

      {link.type === "calls" && (
        <CommitField
          size="small"
          label="Tool allow-list"
          helperText="Comma separated. Leave empty to allow every tool."
          initial={(link.tools ?? []).join(", ")}
          onCommit={(value) => onUpdateLink(link.id, { tools: parseList(value) })}
          slotProps={{ htmlInput: { "data-testid": "agent-link-tools" } }}
        />
      )}

      {link.type === "delegates" && (
        <>
          <Stack spacing={0.75}>
            <SectionLabel>Mode</SectionLabel>
            <ToggleButtonGroup
              exclusive
              fullWidth
              size="small"
              value={mode}
              onChange={(_event, next: AgentDelegateMode | null) => next && onUpdateLink(link.id, { mode: next })}
              aria-label="Mode"
              data-testid="agent-link-mode"
            >
              {AGENT_DELEGATE_MODES.map((item) => (
                <ToggleButton key={item} value={item}>
                  {item}
                </ToggleButton>
              ))}
            </ToggleButtonGroup>
            <Typography variant="caption">{DELEGATE_MODE_HELP[mode]}</Typography>
          </Stack>
          <TextField
            select
            size="small"
            label="Context"
            value={context}
            helperText={DELEGATE_CONTEXT_HELP[context]}
            onChange={(event) => {
              const next = event.target.value as AgentDelegateContext;
              onUpdateLink(link.id, { context: next, outputs: next === "outputs" ? (link.outputs ?? []) : undefined });
            }}
          >
            {AGENT_DELEGATE_CONTEXTS.map((item) => (
              <MenuItem key={item} value={item}>
                {item}
              </MenuItem>
            ))}
          </TextField>
          {context === "outputs" && (
            <CommitField
              size="small"
              label="Outputs"
              helperText="Comma separated output names the target receives."
              initial={(link.outputs ?? []).join(", ")}
              onCommit={(value) => onUpdateLink(link.id, { outputs: parseList(value) })}
              slotProps={{ htmlInput: { "data-testid": "agent-link-outputs" } }}
            />
          )}
          {(mode === "parallel" || link.group) && (
            <CommitField
              size="small"
              label="Parallel group"
              helperText="Parallel delegates with the same group name run together."
              initial={link.group ?? ""}
              onCommit={(value) => onUpdateLink(link.id, { group: value.trim() || undefined })}
              slotProps={{ htmlInput: { "data-testid": "agent-link-group" } }}
            />
          )}
        </>
      )}

      {link.type === "retry" && (
        <>
          <TextField
            size="small"
            type="number"
            label="Max iterations"
            helperText={`From 1 to ${AGENT_MAX_ITERATIONS}. The loop always stops after this many passes.`}
            value={link.maxIterations ?? 1}
            onChange={(event) => onUpdateLink(link.id, { maxIterations: Number(event.target.value) })}
            slotProps={{ htmlInput: { min: 1, max: AGENT_MAX_ITERATIONS, "data-testid": "agent-link-iterations" } }}
          />
          <TextField
            size="small"
            multiline
            minRows={2}
            label="Until"
            placeholder="all review comments are resolved"
            helperText={`Exit condition in plain language. ${untilLength}/${AGENT_MAX_UNTIL_CHARS}`}
            value={link.until ?? ""}
            onChange={(event) => onUpdateLink(link.id, { until: event.target.value })}
            slotProps={{ htmlInput: { maxLength: AGENT_MAX_UNTIL_CHARS, "data-testid": "agent-link-until" } }}
          />
        </>
      )}

      {link.decision && (
        <Box sx={{ display: "flex", alignItems: "center", gap: 1 }}>
          <Chip size="small" variant="outlined" icon={link.decision.decidedBy === "jev" ? <AutoAwesome sx={{ fontSize: "13px !important" }} /> : undefined} label={`Mode decided by ${link.decision.decidedBy}`} />
          <Typography variant="caption">{Math.round(link.decision.confidence * 100)}% confidence</Typography>
        </Box>
      )}

      {linkDiagnostics.length > 0 && <DiagnosticList items={linkDiagnostics} />}

      {advisory && (
        <Stack spacing={0.75}>
          <SectionLabel>Jev advice</SectionLabel>
          <JevAdvisoryCard advisory={advisory} link={link} fromName={fromName} toName={toName} onAccept={onAcceptAdvice} onOverride={onOverrideAdvice} />
        </Stack>
      )}

      <Divider />
      <Button color="error" size="small" startIcon={<DeleteOutlineIcon />} onClick={() => onRemoveLink(link.id)} sx={{ alignSelf: "flex-start" }}>
        Remove link
      </Button>
    </Stack>
  );
}

/** Floating panel over the canvas that edits the selected node or link, or lists Jev's advice. */
export default function AgentInspector(props: AgentInspectorProps) {
  const { doc, selection, onClose, onSelect, advisories, jevNotice, jevError, onAcceptAdvice, onOverrideAdvice } = props;
  const node = selection.type === "node" ? doc.nodes.find((item) => item.id === selection.id) : undefined;
  const link = selection.type === "link" ? doc.links.find((item) => item.id === selection.id) : undefined;
  const names = React.useMemo(() => new Map(doc.nodes.map((item) => [item.id, nodeDisplayName(item)])), [doc.nodes]);

  if (selection.type !== "jev" && !node && !link) return null;

  const title = selection.type === "jev" ? "Jev advice" : node ? "Node" : "Link";

  return (
    <Paper
      data-testid="agent-inspector"
      aria-label="Inspector"
      role="region"
      sx={{
        position: "absolute",
        top: 12,
        right: 12,
        left: { xs: 12, sm: "auto" },
        width: { sm: 340 },
        maxHeight: "calc(100% - 24px)",
        display: "flex",
        flexDirection: "column",
        // On phones the inspector spans the canvas, so it sits above the drawer toggle as well.
        zIndex: { xs: 12, sm: 6 },
        border: "1px solid",
        borderColor: "divider",
        boxShadow: 8,
        overflow: "hidden",
      }}
    >
      <Box sx={{ display: "flex", alignItems: "center", gap: 1, px: 1.5, py: 1, borderBottom: "1px solid", borderColor: "divider" }}>
        {selection.type === "jev" && <AutoAwesome sx={{ fontSize: 16, color: "text.secondary" }} />}
        <Typography variant="caption" fontWeight={600} color="text.secondary" sx={{ flex: 1, textTransform: "uppercase", letterSpacing: "0.05em" }}>
          {title}
        </Typography>
        <IconButton size="small" onClick={onClose} aria-label="Close inspector">
          <CloseIcon sx={{ fontSize: 16 }} />
        </IconButton>
      </Box>
      <Box sx={{ p: 1.5, overflowY: "auto" }}>
        {node && <NodeView key={node.id} node={node} props={props} />}
        {link && <LinkView key={link.id} link={link} props={props} />}
        {selection.type === "jev" && (
          <JevPanel
            advisories={advisories}
            notice={jevNotice}
            error={jevError}
            links={doc.links}
            onAccept={onAcceptAdvice}
            onOverride={onOverrideAdvice}
            nodeName={(id) => names.get(id) ?? id}
            onShowLink={(id) => onSelect({ type: "link", id })}
          />
        )}
      </Box>
    </Paper>
  );
}
