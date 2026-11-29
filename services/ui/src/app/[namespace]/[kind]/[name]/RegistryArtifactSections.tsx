import * as React from "react";
import Box from "@mui/material/Box";
import Chip from "@mui/material/Chip";
import Typography from "@mui/material/Typography";
import CodeIcon from "@mui/icons-material/Code";
import Inventory2OutlinedIcon from "@mui/icons-material/Inventory2Outlined";
import HubOutlinedIcon from "@mui/icons-material/HubOutlined";
import LayersOutlinedIcon from "@mui/icons-material/LayersOutlined";
import SecurityIcon from "@mui/icons-material/Security";
import { SectionCard } from "@/components/SectionCard";
import UsageSnippet from "@/components/UsageSnippet";
import { ArtifactTypeChip, LabelValue } from "@/components/resourceDisplay";
import { metaChipSx, statusChipSx } from "@/components/chipStyles";
import type { BrowseResource, HelmChartMetadata, SourceScan } from "@/lib/api";

interface RegistrySectionsProps {
  detail: BrowseResource;
  registryHost: string;
  registryBaseUrl: string;
}

// SignatureChip distinguishes a failed verification from one that never ran, because the server omits the field
// in the second case.
function SignatureChip({ verified }: { verified?: boolean }) {
  if (verified === undefined) {
    return <Chip size="small" variant="outlined" label="Not checked" sx={metaChipSx} data-testid="signature-chip" />;
  }
  return (
    <Chip
      size="small"
      variant="outlined"
      label={verified ? "Verified" : "Not verified"}
      sx={statusChipSx(verified ? "success" : "error")}
      data-testid="signature-chip"
    />
  );
}

function ScanResults({ scan }: { scan: SourceScan }) {
  return (
    <SectionCard icon={<SecurityIcon fontSize="small" />} title="Scan Results">
      <LabelValue label="Scanned at" value={scan.scannedAt} />
      <LabelValue label="Findings" value={String(scan.findings.length)} />
      {scan.findings.map((finding, index) => (
        <Box key={index} display="flex" flexWrap="wrap" gap={1} mb={0.5} alignItems="baseline">
          <Chip size="small" variant="outlined" label={finding.severity} sx={metaChipSx} />
          <Typography variant="body2" sx={{ fontSize: "0.8125rem", wordBreak: "break-word" }}>
            {finding.title || finding.id}
          </Typography>
          {finding.pkgName && (
            <Typography variant="body2" sx={{ fontFamily: "var(--od-font-mono)", fontSize: "0.75rem", color: "text.secondary" }}>
              {finding.pkgName}
              {finding.installedVersion ? ` ${finding.installedVersion}` : ""}
            </Typography>
          )}
        </Box>
      ))}
    </SectionCard>
  );
}

function HelmChartCard({ chart }: { chart: HelmChartMetadata }) {
  const keywords = chart.keywords?.length ? chart.keywords.join(", ") : undefined;
  return (
    <SectionCard icon={<LayersOutlinedIcon fontSize="small" />} title="Helm Chart">
      <Box sx={{ display: "grid", gridTemplateColumns: { xs: "1fr", md: "1fr 1fr" }, gap: 1 }}>
        <LabelValue label="Chart name" value={chart.name} />
        <LabelValue label="Chart version" value={chart.version} />
        <LabelValue label="App version" value={chart.appVersion} />
        <LabelValue label="Kube version" value={chart.kubeVersion} />
        <LabelValue label="Keywords" value={keywords} />
        {chart.deprecated && <LabelValue label="Deprecated" value={<Chip size="small" label="Deprecated" sx={statusChipSx("warning")} />} />}
      </Box>
      {chart.description && <Typography variant="body2" sx={{ mt: 1, mb: 1.5, color: "text.secondary" }}>{chart.description}</Typography>}
      {chart.dependencies && chart.dependencies.length > 0 && (
        <Box>
          <Typography variant="body2" sx={{ color: "text.secondary", fontSize: "0.8125rem", mb: 0.75 }}>Dependencies</Typography>
          {chart.dependencies.map((dependency, index) => (
            <LabelValue
              key={index}
              label={dependency.name}
              value={[dependency.version, dependency.repository].filter(Boolean).join(" ")}
            />
          ))}
        </Box>
      )}
    </SectionCard>
  );
}

// OCIArtifactSections renders the artifact facts, Helm chart metadata, scan results, and usage for an ociartifact.
export function OCIArtifactSections({ detail, registryHost, registryBaseUrl }: RegistrySectionsProps) {
  const platforms = detail.artifactPlatforms?.length ? detail.artifactPlatforms.join(", ") : undefined;
  return (
    <>
      <SectionCard icon={<Inventory2OutlinedIcon fontSize="small" />} title="Artifact">
        <Box sx={{ display: "grid", gridTemplateColumns: { xs: "1fr", md: "1fr 1fr" }, gap: 1 }}>
          <LabelValue
            label="Artifact type"
            value={detail.artifactType ? <ArtifactTypeChip artifactType={detail.artifactType} /> : undefined}
          />
          <LabelValue label="Digest" value={detail.digest} />
          <LabelValue label="Platforms" value={platforms} />
          <LabelValue label="Signature" value={<SignatureChip verified={detail.signatureVerified} />} />
          {detail.tagDrift && (
            <LabelValue label="Tag drift" value={<Chip size="small" label="Tag drift" sx={statusChipSx("warning")} data-testid="tag-drift-chip" />} />
          )}
        </Box>
      </SectionCard>

      {detail.helmChart && <HelmChartCard chart={detail.helmChart} />}

      {detail.ociScan && <ScanResults scan={detail.ociScan} />}

      <SectionCard icon={<CodeIcon fontSize="small" />} title="Usage">
        <UsageSnippet
          kind="ociartifact"
          namespace={detail.namespace}
          name={detail.name}
          latestVersion={detail.latestVersion}
          registryHost={registryHost}
          registryBaseUrl={registryBaseUrl}
          artifactType={detail.artifactType}
          digest={detail.digest}
        />
      </SectionCard>
    </>
  );
}

// MCPServerSections renders the package facts, Jev risk, scan results, and the pinned mcp_server block for an mcpserver.
export function MCPServerSections({ detail, registryHost, registryBaseUrl }: RegistrySectionsProps) {
  const showPlatforms = detail.sourceType === "PyPI" && !!detail.artifactPlatforms?.length;
  const runnable = detail.runnable ? "Runnable" : "Not runnable";
  return (
    <>
      <SectionCard icon={<HubOutlinedIcon fontSize="small" />} title="MCP Server">
        <Box sx={{ display: "grid", gridTemplateColumns: { xs: "1fr", md: "1fr 1fr" }, gap: 1 }}>
          <LabelValue label="Source type" value={detail.sourceType} />
          <LabelValue label="Transport" value={detail.transport} />
          <LabelValue label="Runnable" value={runnable} />
          {showPlatforms && <LabelValue label="Platforms" value={detail.artifactPlatforms?.join(", ")} />}
          <LabelValue label="Package digest" value={detail.packageDigest} />
          <LabelValue label="Jev risk" value={detail.jevRiskLevel} />
        </Box>
      </SectionCard>

      {detail.ociScan && <ScanResults scan={detail.ociScan} />}

      <SectionCard icon={<CodeIcon fontSize="small" />} title="Usage">
        <UsageSnippet
          kind="mcpserver"
          namespace={detail.namespace}
          name={detail.name}
          latestVersion={detail.latestVersion}
          registryHost={registryHost}
          registryBaseUrl={registryBaseUrl}
        />
      </SectionCard>
    </>
  );
}
