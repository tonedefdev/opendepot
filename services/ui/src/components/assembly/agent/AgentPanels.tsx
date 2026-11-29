"use client";

import * as React from "react";
import Alert from "@mui/material/Alert";
import Box from "@mui/material/Box";
import Button from "@mui/material/Button";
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

export function DiagnosticList({ items }: { items: AgentDiagnostic[] }) {
  return (
    <Stack component="ul" spacing={0.75} sx={{ m: 0, pl: 0, listStyle: "none" }} data-testid="agent-diagnostics">
      {items.map((item, index) => (
        <Box component="li" key={`${item.code}-${index}`} sx={{ display: "flex", gap: 1, alignItems: "baseline" }}>
          <Chip
            size="small"
            label={item.code}
            color={(item.severity ?? "error") === "error" ? "error" : "warning"}
            variant="outlined"
            sx={{ fontFamily: "var(--od-font-mono)", fontSize: "0.7rem" }}
          />
          <Typography variant="body2">
            <PlainText value={item.message} />
          </Typography>
        </Box>
      ))}
    </Stack>
  );
}

export interface JevPanelProps {
  advisories: AgentAdvisory[];
  notice: string | null;
  error: string | null;
  links: AgentLink[];
  onAccept: (advisory: AgentAdvisory) => void;
  onOverride: (advisory: AgentAdvisory, mode: AgentDelegateMode) => void;
}

const MODES: AgentDelegateMode[] = ["subagent", "handoff", "parallel"];

function formatPercent(value: number): string {
  return `${Math.round(value * 100)}%`;
}

/** Shows Jev's per-link advice. Reason, notice, and risk flags render as plain text only. */
export function JevPanel({ advisories, notice, error, links, onAccept, onOverride }: JevPanelProps) {
  const [overrides, setOverrides] = React.useState<Record<string, AgentDelegateMode>>({});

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
      {advisories.map((advisory) => {
        const link = links.find((item) => item.id === advisory.linkId);
        const isDelegate = advisory.type === "delegates";
        const probabilities = advisory.probabilities;
        const chosen = overrides[advisory.linkId] ?? link?.mode ?? advisory.mode ?? "subagent";
        const decided = link?.decision !== undefined;
        return (
          <Box key={advisory.linkId} sx={{ border: 1, borderColor: "divider", borderRadius: 1, p: 1.5 }}>
            <Typography variant="subtitle2" sx={{ fontFamily: "var(--od-font-mono)" }}>
              <PlainText value={`${advisory.linkId}: ${advisory.from} → ${advisory.to}`} />
            </Typography>
            <Typography variant="caption" color="text.secondary">
              {advisory.source === "jev" ? "Jev" : "Deterministic"} · {advisory.type}
              {advisory.mode ? ` · suggests ${advisory.mode}` : ""}
            </Typography>
            {probabilities && (
              <Stack direction="row" spacing={1} sx={{ mt: 1 }} data-testid="jev-probabilities">
                {MODES.map((mode) => (
                  <Chip key={mode} size="small" label={`${mode} ${formatPercent(probabilities[mode])}`} />
                ))}
              </Stack>
            )}
            {advisory.riskFlags && advisory.riskFlags.length > 0 && (
              <Stack direction="row" spacing={1} sx={{ mt: 1 }} data-testid="jev-risk-flags">
                {advisory.riskFlags.map((flag) => (
                  <Chip key={flag} size="small" color="warning" variant="outlined" label={<PlainText value={flag} />} />
                ))}
              </Stack>
            )}
            {isDelegate && (
              <Stack direction="row" spacing={1} sx={{ mt: 1.5, alignItems: "center" }}>
                <Button
                  size="small"
                  variant="contained"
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
                  onChange={(event) =>
                    setOverrides((current) => ({
                      ...current,
                      [advisory.linkId]: event.target.value as AgentDelegateMode,
                    }))
                  }
                  sx={{ minWidth: 160 }}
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
                  onClick={() => onOverride(advisory, chosen)}
                  data-testid={`jev-override-${advisory.linkId}`}
                >
                  Override
                </Button>
                {decided && <Chip size="small" label={`decided by ${link?.decision?.decidedBy}`} />}
              </Stack>
            )}
            {!probabilities && isDelegate && (
              <Typography variant="caption" color="text.secondary" sx={{ display: "block", mt: 1 }}>
                Jev did not return mode probabilities, so accept is unavailable. Choose a mode yourself.
              </Typography>
            )}
          </Box>
        );
      })}
    </Stack>
  );
}

export interface ExportAgentDialogProps {
  open: boolean;
  doc: AgentDocument;
  onClose: () => void;
}

/** Export target picker. A 200 response downloads `agent-assembly.zip`; a 422 shows the structured diagnostics. */
export function ExportAgentDialog({ open, doc, onClose }: ExportAgentDialogProps) {
  const [target, setTarget] = React.useState<AgentExportTarget>(doc.target);
  const [running, setRunning] = React.useState(false);
  const [diagnostics, setDiagnostics] = React.useState<AgentDiagnostic[]>([]);
  const [message, setMessage] = React.useState<string | null>(null);

  const hasPlaceholder = doc.nodes.some((node) => node.placeholder);

  const runExport = async () => {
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
            label="Target"
            value={target}
            onChange={(event) => setTarget(event.target.value as AgentExportTarget)}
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
        <Button variant="contained" onClick={runExport} disabled={running || hasPlaceholder} data-testid="agent-export-run">
          {running ? "Exporting…" : "Export ZIP"}
        </Button>
      </DialogActions>
    </Dialog>
  );
}
