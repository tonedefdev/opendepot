import * as React from "react";
import Box from "@mui/material/Box";
import Tooltip from "@mui/material/Tooltip";
import Typography from "@mui/material/Typography";
import Chip from "@mui/material/Chip";
import ErrorIcon from "@mui/icons-material/Error";
import WarningAmberIcon from "@mui/icons-material/WarningAmber";
import ProviderLogo from "./ProviderLogo";
import { DepotKindIcon, isDepotKind } from "./DepotKindIcon";
import { metaChipSx, monoMetaChipSx, statusChipSx } from "./chipStyles";
import { kindColor } from "@/lib/kindColors";
import type { BrowseResource } from "@/lib/api";

export function displayVersion(v: string): string {
  if (!v) return "";
  return v.startsWith("v") ? v : `v${v}`;
}

export function isAgentKind(kind: string): boolean {
  return kind === "skill" || kind === "agent";
}

export function isOCIArtifactKind(kind: string): boolean {
  return kind === "ociartifact";
}

export function isMCPServerKind(kind: string): boolean {
  return kind === "mcpserver";
}

// Kind names that the registry spells with internal capitals. Other kinds render as their lowercase key.
const KIND_DISPLAY_NAMES: Record<string, string> = {
  ociartifact: "OCIArtifact",
  mcpserver: "MCPServer",
};

export function kindDisplayName(kind: string): string {
  return KIND_DISPLAY_NAMES[kind] ?? kind;
}

// runnableLabel returns the runnable indicator for an mcpserver. Only Source packages are shown as not runnable,
// because the other packaging types always ship a runnable entrypoint.
export function runnableLabel(resource: BrowseResource): string | null {
  if (resource.runnable) return "Runnable";
  return resource.sourceType === "Source" ? "Not runnable" : null;
}

export function ArtifactTypeChip({ artifactType }: { artifactType: string }) {
  return <Chip size="small" label={artifactType} variant="outlined" sx={metaChipSx} data-testid="artifact-type-chip" />;
}

export function MCPSourceChip({ sourceType }: { sourceType: string }) {
  return <Chip size="small" label={sourceType} variant="outlined" sx={metaChipSx} data-testid="mcp-source-chip" />;
}

export function MCPTransportChip({ transport }: { transport: string }) {
  return <Chip size="small" label={transport} variant="outlined" sx={monoMetaChipSx} data-testid="mcp-transport-chip" />;
}

export function MCPRunnableChip({ resource }: { resource: BrowseResource }) {
  const label = runnableLabel(resource);
  if (!label) return null;
  return (
    <Chip
      size="small"
      variant="outlined"
      label={label}
      sx={statusChipSx(resource.runnable ? "success" : "warning")}
      data-testid="mcp-runnable-chip"
    />
  );
}

// RegistryUsageChips shows the packaging facts for ociartifact and mcpserver rows. Other kinds render nothing.
export function RegistryUsageChips({ resource }: { resource: BrowseResource }) {
  if (isOCIArtifactKind(resource.kind)) {
    return resource.artifactType ? <ArtifactTypeChip artifactType={resource.artifactType} /> : null;
  }
  if (isMCPServerKind(resource.kind)) {
    return (
      <>
        {resource.sourceType && <MCPSourceChip sourceType={resource.sourceType} />}
        {resource.transport && <MCPTransportChip transport={resource.transport} />}
        <MCPRunnableChip resource={resource} />
      </>
    );
  }
  return null;
}

// LabelValue is the label and monospace value pair used across detail sections.
export function LabelValue({ label, value }: { label: string; value?: React.ReactNode }) {
  if (!value && value !== 0) return null;
  return (
    <Box display="flex" gap={1} mb={0.75} alignItems="baseline">
      <Typography variant="body2" sx={{ color: "text.secondary", minWidth: 170, flexShrink: 0, fontSize: "0.8125rem" }}>
        {label}
      </Typography>
      <Typography variant="body2" sx={{ fontFamily: "var(--od-font-mono)", fontSize: "0.8125rem", wordBreak: "break-all" }}>
        {value}
      </Typography>
    </Box>
  );
}

interface ResourceSync {
  tone: "success" | "warning" | "error";
  label: string;
  detail: string;
}

// A healthy sync collapses to "Synced"; failures keep the controller's message because it explains the problem.
export function describeSync(resource: BrowseResource): ResourceSync {
  const blocked = isAgentKind(resource.kind) && !!resource.blocked;
  const failed = /failed|error/i.test(resource.syncStatus);

  if (blocked) {
    return { tone: "error", label: "Blocked by Jev", detail: (resource.blockReasons ?? []).join("; ") || "Blocked by Jev" };
  }

  const label = resource.synced && !failed ? "Synced" : resource.syncStatus || "Not synced";
  const detail = resource.syncStatus && resource.syncStatus !== label ? resource.syncStatus : "";

  return { tone: failed ? "error" : resource.synced ? "success" : "warning", label, detail };
}

// Healthy rows get a small dot and grey text. Only a failure or a block takes an icon and color, so a
// column of statuses shows the exceptions first.
export function SyncStatus({ resource, testId }: { resource: BrowseResource; testId?: string }) {
  const sync = describeSync(resource);

  return (
    <Box display="flex" alignItems="center" gap={0.75} minWidth={0}>
      {sync.tone === "error" ? (
        <ErrorIcon sx={{ fontSize: 14, color: "error.main", flexShrink: 0 }} />
      ) : (
        <Box
          component="span"
          sx={{ width: 6, height: 6, mx: "4px", borderRadius: "50%", bgcolor: `${sync.tone}.main`, flexShrink: 0 }}
        />
      )}
      {resource.hasUnsyncedVersions && (
        <Tooltip title="Some versions are out of sync">
          <WarningAmberIcon sx={{ fontSize: 14, color: "warning.main", flexShrink: 0, position: "relative", zIndex: 1 }} />
        </Tooltip>
      )}
      <Tooltip title={sync.detail} placement="top" enterDelay={300} disableInteractive>
        <Typography
          variant="body2"
          noWrap
          color={sync.tone === "error" ? "error.main" : sync.tone === "warning" ? "text.primary" : "text.secondary"}
          sx={{ position: "relative", zIndex: 1 }}
          data-testid={testId}
        >
          {sync.label}
        </Typography>
      </Tooltip>
    </Box>
  );
}

// Kind is plain text with its icon. Modules and providers also show the cloud they target, unless the
// caller already shows that logo next to the name. Registry kinds add their packaging chips after the name
// unless the caller renders them elsewhere (showUsageChips={false}).
export function KindLabel({
  resource,
  showLogo = true,
  showUsageChips = true,
}: {
  resource: BrowseResource;
  showLogo?: boolean;
  showUsageChips?: boolean;
}) {
  const logo = showLogo ? (resource.kind === "provider" ? resource.name : resource.provider) : "";

  return (
    <Box display="flex" alignItems="center" gap={0.75} minWidth={0} sx={{ color: "text.secondary" }}>
      {isDepotKind(resource.kind) && (
        <DepotKindIcon kind={resource.kind} sx={{ fontSize: 16, color: kindColor(resource.kind), flexShrink: 0 }} />
      )}
      <Typography variant="body2" noWrap sx={{ textTransform: "capitalize" }}>
        {kindDisplayName(resource.kind)}
      </Typography>
      {logo && (
        <Box sx={{ position: "relative", zIndex: 1, display: "flex" }}>
          <ProviderLogo provider={logo} size={18} />
        </Box>
      )}
      {showUsageChips && <RegistryUsageChips resource={resource} />}
    </Box>
  );
}
