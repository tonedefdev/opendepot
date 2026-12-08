"use client";

import * as React from "react";
import Alert from "@mui/material/Alert";
import Box from "@mui/material/Box";
import Button from "@mui/material/Button";
import ButtonBase from "@mui/material/ButtonBase";
import Chip from "@mui/material/Chip";
import Dialog from "@mui/material/Dialog";
import DialogActions from "@mui/material/DialogActions";
import DialogContent from "@mui/material/DialogContent";
import DialogTitle from "@mui/material/DialogTitle";
import MenuItem from "@mui/material/MenuItem";
import Stack from "@mui/material/Stack";
import TextField from "@mui/material/TextField";
import Typography from "@mui/material/Typography";
import { exportAgentAssembly } from "./api";
import {
  AGENT_EXPORT_TARGETS,
  type AgentAdvisory,
  type AgentDiagnostic,
  type AgentDocument,
  type AgentExportTarget,
  type AgentLink,
  type AgentDelegateMode,
} from "./types";

/** Renders text as plain React children. Jev output must never reach dangerouslySetInnerHTML. */
function PlainText({ value }: { value: string }) {
  return <>{value}</>;
}

export interface DiagnosticListProps {
  items: AgentDiagnostic[];
  /** Makes each diagnostic that points at a node or link clickable. */
  onSelect?: (item: AgentDiagnostic) => void;
}

/** True when a diagnostic names a node or a `links/<id>` path that the canvas can jump to. */
export function diagnosticHasTarget(item: AgentDiagnostic): boolean {
  return Boolean(item.nodeId) || Boolean(item.path?.startsWith("links/"));
}

export function DiagnosticList({ items, onSelect }: DiagnosticListProps) {
  return (
    <Stack component="ul" spacing={0.75} sx={{ m: 0, pl: 0, listStyle: "none" }} data-testid="agent-diagnostics">
      {items.map((item, index) => {
        const content = (
          <>
            <Chip
              size="small"
              label={item.code}
              color={(item.severity ?? "error") === "error" ? "error" : "warning"}
              variant="outlined"
              sx={{ fontFamily: "var(--od-font-mono)", fontSize: "0.7rem", flexShrink: 0 }}
            />
            <Typography variant="body2" sx={{ textAlign: "left" }}>
              <PlainText value={item.message} />
            </Typography>
          </>
        );
        const clickable = onSelect && diagnosticHasTarget(item);
        return (
          <Box component="li" key={`${item.code}-${index}`}>
            {clickable ? (
              <ButtonBase
                onClick={() => onSelect(item)}
                sx={{
                  display: "flex",
                  gap: 1,
                  alignItems: "baseline",
                  justifyContent: "flex-start",
                  width: "100%",
                  p: 0.5,
                  mx: -0.5,
                  borderRadius: 1,
                  "&:hover": { bgcolor: "action.hover" },
                }}
              >
                {content}
              </ButtonBase>
            ) : (
              <Box sx={{ display: "flex", gap: 1, alignItems: "baseline" }}>{content}</Box>
            )}
          </Box>
        );
      })}
    </Stack>
  );
}

const MODES: AgentDelegateMode[] = ["subagent", "handoff", "parallel"];

function formatPercent(value: number): string {
  return `${Math.round(value * 100)}%`;
}

export interface JevAdvisoryCardProps {
  advisory: AgentAdvisory;
  link: AgentLink | undefined;
  /** Display name of each endpoint. Falls back to the node id. */
  fromName?: string;
  toName?: string;
  onAccept: (advisory: AgentAdvisory) => void;
  onOverride: (advisory: AgentAdvisory, mode: AgentDelegateMode) => void;
  /** Shows a Show link action that selects the link on the canvas. */
  onShowLink?: (linkId: string) => void;
}

/** One advisory. Reason, notice, and risk flags render as plain text only. */
export function JevAdvisoryCard({ advisory, link, fromName, toName, onAccept, onOverride, onShowLink }: JevAdvisoryCardProps) {
  const [override, setOverride] = React.useState<AgentDelegateMode | null>(null);
  const isDelegate = advisory.type === "delegates";
  const probabilities = advisory.probabilities;
  const chosen = override ?? link?.mode ?? advisory.mode ?? "subagent";
  const decided = link?.decision !== undefined;

  return (
    <Box sx={{ border: 1, borderColor: "divider", borderRadius: 1, p: 1.5 }} data-testid={`jev-advisory-${advisory.linkId}`}>
      <Stack direction="row" spacing={1} sx={{ alignItems: "flex-start" }}>
        <Box sx={{ flex: 1, minWidth: 0 }}>
          <Typography variant="subtitle2" sx={{ fontFamily: "var(--od-font-mono)", fontSize: "0.8125rem", overflowWrap: "anywhere" }}>
            <PlainText value={`${advisory.linkId}: ${fromName ?? advisory.from} → ${toName ?? advisory.to}`} />
          </Typography>
          <Typography variant="caption" color="text.secondary">
            {advisory.source === "jev" ? "Jev" : "Deterministic"} · {advisory.type}
            {advisory.mode ? ` · suggests ${advisory.mode}` : ""}
          </Typography>
        </Box>
        {onShowLink && (
          <Button size="small" color="inherit" onClick={() => onShowLink(advisory.linkId)} sx={{ flexShrink: 0, color: "text.secondary" }}>
            Show link
          </Button>
        )}
      </Stack>
      {probabilities && (
        <Stack direction="row" spacing={1} useFlexGap sx={{ mt: 1, flexWrap: "wrap" }} data-testid="jev-probabilities">
          {MODES.map((mode) => (
            <Chip key={mode} size="small" variant="outlined" label={`${mode} ${formatPercent(probabilities[mode])}`} />
          ))}
        </Stack>
      )}
      {advisory.riskFlags && advisory.riskFlags.length > 0 && (
        <Stack direction="row" spacing={1} useFlexGap sx={{ mt: 1, flexWrap: "wrap" }} data-testid="jev-risk-flags">
          {advisory.riskFlags.map((flag) => (
            <Chip key={flag} size="small" color="warning" variant="outlined" label={<PlainText value={flag} />} />
          ))}
        </Stack>
      )}
      {isDelegate && (
        <Stack direction="row" spacing={1} useFlexGap sx={{ mt: 1.5, alignItems: "center", flexWrap: "wrap" }}>
          <Button
            size="small"
            variant="outlined"
            disabled={!probabilities}
            onClick={() => onAccept(advisory)}
            data-testid={`jev-accept-${advisory.linkId}`}
          >
            Accept
          </Button>
          <TextField
            select
            size="small"
            label="Override mode"
            value={chosen}
            onChange={(event) => setOverride(event.target.value as AgentDelegateMode)}
            sx={{ minWidth: 140 }}
            slotProps={{ htmlInput: { "data-testid": `jev-override-select-${advisory.linkId}` } }}
          >
            {MODES.map((mode) => (
              <MenuItem key={mode} value={mode}>
                {mode}
              </MenuItem>
            ))}
          </TextField>
          <Button
            size="small"
            color="inherit"
            onClick={() => onOverride(advisory, chosen)}
            data-testid={`jev-override-${advisory.linkId}`}
          >
            Override
          </Button>
          {decided && <Chip size="small" variant="outlined" label={`decided by ${link?.decision?.decidedBy}`} />}
        </Stack>
      )}
      {!probabilities && isDelegate && (
        <Typography variant="caption" color="text.secondary" sx={{ display: "block", mt: 1 }}>
          Jev did not return mode probabilities, so accept is unavailable. Choose a mode yourself.
        </Typography>
      )}
    </Box>
  );
}

export interface JevPanelProps {
  advisories: AgentAdvisory[];
  notice: string | null;
  error: string | null;
  links: AgentLink[];
  onAccept: (advisory: AgentAdvisory) => void;
  onOverride: (advisory: AgentAdvisory, mode: AgentDelegateMode) => void;
  /** Resolves a node id to its display name. */
  nodeName?: (id: string) => string;
  onShowLink?: (linkId: string) => void;
}

/** Shows Jev's per-link advice. */
export function JevPanel({ advisories, notice, error, links, onAccept, onOverride, nodeName, onShowLink }: JevPanelProps) {
  if (error) {
    return (
      <Alert severity="warning" data-testid="jev-unavailable">
        <PlainText value={error} />
      </Alert>
    );
  }

  if (advisories.length === 0) {
    return (
      <Typography variant="body2" color="text.secondary">
        Ask Jev to suggest a mode for each delegates and retry link.
      </Typography>
    );
  }

  return (
    <Stack spacing={1.5} data-testid="jev-advisories" data-tour="jev-panel">
      {notice && (
        <Alert severity="info" data-testid="jev-notice">
          <PlainText value={notice} />
        </Alert>
      )}
      {advisories.map((advisory) => (
        <JevAdvisoryCard
          key={advisory.linkId}
          advisory={advisory}
          link={links.find((item) => item.id === advisory.linkId)}
          fromName={nodeName?.(advisory.from)}
          toName={nodeName?.(advisory.to)}
          onAccept={onAccept}
          onOverride={onOverride}
          onShowLink={onShowLink}
        />
      ))}
    </Stack>
  );
}

export interface ExportAgentDialogProps {
  open: boolean;
  doc: AgentDocument;
  onClose: () => void;
}

/** Export target picker. The harness is required and has no default. A 200 response downloads `agent-assembly.zip`; a 422 shows the structured diagnostics. */
export function ExportAgentDialog({ open, doc, onClose }: ExportAgentDialogProps) {
  const [target, setTarget] = React.useState<AgentExportTarget | "">("");
  const [running, setRunning] = React.useState(false);
  const [diagnostics, setDiagnostics] = React.useState<AgentDiagnostic[]>([]);
  const [message, setMessage] = React.useState<string | null>(null);

  const hasPlaceholder = doc.nodes.some((node) => node.placeholder);

  const runExport = async () => {
    if (!target) {
      return;
    }

    setRunning(true);
    setMessage(null);
    setDiagnostics([]);
    const result = await exportAgentAssembly({ ...doc, target });
    setRunning(false);
    if ("error" in result) {
      setMessage(result.error.message);
      setDiagnostics(result.error.diagnostics ?? []);
      return;
    }
    const url = URL.createObjectURL(result.blob);
    const anchor = document.createElement("a");
    anchor.href = url;
    anchor.download = result.filename;
    anchor.click();
    URL.revokeObjectURL(url);
  };

  return (
    <Dialog open={open} onClose={onClose} fullWidth maxWidth="sm" data-testid="agent-export-dialog" data-tour="export-preview">
      <DialogTitle>Export agent assembly</DialogTitle>
      <DialogContent>
        <Stack spacing={2} sx={{ pt: 1 }}>
          <TextField
            select
            required
            label="Harness"
            value={target}
            onChange={(event) => setTarget(event.target.value as AgentExportTarget)}
            helperText={target ? undefined : "Choose a harness to export."}
            slotProps={{ htmlInput: { "data-testid": "agent-export-target-input" } }}
          >
            {AGENT_EXPORT_TARGETS.map((item) => (
              <MenuItem key={item} value={item}>
                {item}
              </MenuItem>
            ))}
          </TextField>
          {hasPlaceholder && (
            <Alert severity="warning" data-testid="agent-export-placeholder">
              This assembly has placeholder nodes. Replace them before export.
            </Alert>
          )}
          {message && (
            <Alert severity="error" data-testid="agent-export-error">
              <PlainText value={message} />
            </Alert>
          )}
          {diagnostics.length > 0 && <DiagnosticList items={diagnostics} />}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Close</Button>
        <Button variant="contained" onClick={runExport} disabled={!target || running || hasPlaceholder} data-testid="agent-export-run">
          {running ? "Exporting…" : "Export ZIP"}
        </Button>
      </DialogActions>
    </Dialog>
  );
}
