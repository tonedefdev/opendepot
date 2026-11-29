"use client";

import * as React from "react";
import { useRouter } from "next/navigation";
import Alert from "@mui/material/Alert";
import Box from "@mui/material/Box";
import Chip from "@mui/material/Chip";
import Divider from "@mui/material/Divider";
import Paper from "@mui/material/Paper";
import Stack from "@mui/material/Stack";
import Table from "@mui/material/Table";
import TableBody from "@mui/material/TableBody";
import TableCell from "@mui/material/TableCell";
import TableContainer from "@mui/material/TableContainer";
import TableHead from "@mui/material/TableHead";
import TableRow from "@mui/material/TableRow";
import Typography from "@mui/material/Typography";
import type { Schematic, SchematicPermissions } from "@/lib/schematicsApi";
import { ReferenceStateChip, SchematicStatusChips } from "./SchematicBadges";
import { SchematicActionBar } from "./SchematicActionBar";

export interface SchematicDetailProps {
  schematic: Schematic;
  permissions: SchematicPermissions;
  /** Where to navigate after the Schematic is deleted. */
  catalogHref?: string;
}

export interface DocumentSummary {
  lines: string[];
  nodeCount: number;
}

function record(value: unknown): Record<string, unknown> | null {
  return value && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : null;
}

function items(value: unknown): Record<string, unknown>[] {
  return Array.isArray(value) ? value.map(record).filter((item): item is Record<string, unknown> => item !== null) : [];
}

function text(value: unknown, fallback = ""): string {
  return typeof value === "string" && value !== "" ? value : fallback;
}

/**
 * Read-only summary of an assembly document. Values are rendered as plain text only, and
 * default values or literals are never shown.
 */
export function summarizeDocument(kind: Schematic["spec"]["assemblyKind"], document: unknown): DocumentSummary {
  const doc = record(document) ?? {};
  if (kind === "Agent") {
    const nodes = items(doc.nodes);
    const links = items(doc.links);
    const lines = nodes.map((node) => {
      const ref = record(node.ref);
      const target = text(ref?.name, text(node.label, text(node.id, "node")));
      return `${text(node.kind, "node")}: ${text(node.label, target)} (${target})`;
    });
    lines.push(`${links.length} link${links.length === 1 ? "" : "s"}`);
    lines.push(`Target: ${text(doc.target, "copilot")}`);
    return { lines, nodeCount: nodes.length };
  }
  const modules = items(doc.modules);
  const providers = items(doc.providers);
  const variables = items(doc.variables);
  const lines = [
    ...modules.map((module) => `Module: ${text(module.localName, text(module.name, "module"))} (${text(module.namespace)}/${text(module.name)} ${text(module.version)})`),
    ...providers.map((provider) => `Provider: ${text(provider.localName, text(provider.providerName, "provider"))} (${text(provider.providerNamespace)}/${text(provider.providerName)})`),
    ...variables.map((variable) => `Variable: ${text(variable.name, "variable")}`),
  ];
  return { lines, nodeCount: modules.length + providers.length + variables.length };
}

/** Read-only detail for one Schematic with its preview, references, and actions. */
export function SchematicDetail({ schematic, permissions, catalogHref }: SchematicDetailProps) {
  const router = useRouter();
  const summary = summarizeDocument(schematic.spec.assemblyKind, schematic.spec.document);
  const references = schematic.status?.references ?? [];
  const diagnostics = schematic.status?.diagnostics ?? [];
  const [deleted, setDeleted] = React.useState(false);

  if (deleted) {
    return <Alert severity="success">Schematic deleted. Return to the catalog to continue.</Alert>;
  }

  return (
    <Stack spacing={3} sx={{ p: { xs: 2, sm: 3 } }}>
      <Stack spacing={1}>
        <Typography variant="h5" component="h2">
          {schematic.spec.displayName || schematic.metadata.name}
        </Typography>
        <Typography variant="body2" color="text.secondary">
          {`${schematic.metadata.namespace}/${schematic.metadata.name} · ${schematic.spec.assemblyKind}`}
        </Typography>
        {schematic.spec.description ? (
          <Typography variant="body1">{schematic.spec.description}</Typography>
        ) : null}
        <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: "wrap" }}>
          <SchematicStatusChips schematic={schematic} />
          {(schematic.spec.tags ?? []).map((tag) => (
            <Chip key={tag} size="small" label={tag} variant="outlined" />
          ))}
        </Stack>
      </Stack>

      <SchematicActionBar
        schematic={schematic}
        permissions={permissions}
        onDeleted={() => {
          setDeleted(true);
          router.push(catalogHref ?? "/assembly/schematics");
        }}
      />

      {diagnostics.length > 0 ? (
        <Alert severity="warning">
          <Stack spacing={0.5}>
            {diagnostics.map((diagnostic, index) => (
              <Typography key={`${diagnostic.code}-${index}`} variant="body2">
                {diagnostic.message || diagnostic.code}
              </Typography>
            ))}
          </Stack>
        </Alert>
      ) : null}

      <Box>
        <Typography variant="h6" component="h3" gutterBottom>
          Preview ({schematic.spec.assemblyKind === "Agent" ? "agent graph" : "Tofu assembly"}, read-only)
        </Typography>
        <Paper variant="outlined" sx={{ p: 2 }}>
          {summary.lines.length === 0 ? (
            <Typography variant="body2" color="text.secondary">
              This Schematic has no nodes.
            </Typography>
          ) : (
            <Stack spacing={0.5} component="ul" sx={{ m: 0, pl: 2 }}>
              {summary.lines.map((line, index) => (
                <Typography key={`${index}-${line}`} component="li" variant="body2">
                  {line}
                </Typography>
              ))}
            </Stack>
          )}
        </Paper>
      </Box>

      <Divider />

      <Box>
        <Typography variant="h6" component="h3" gutterBottom>
          References
        </Typography>
        <TableContainer component={Paper} variant="outlined">
          <Table size="small" aria-label="Schematic references">
            <TableHead>
              <TableRow>
                <TableCell>Kind</TableCell>
                <TableCell>Resource</TableCell>
                <TableCell>Version</TableCell>
                <TableCell>State</TableCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {references.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={4}>
                    <Typography variant="body2" color="text.secondary">
                      No references.
                    </Typography>
                  </TableCell>
                </TableRow>
              ) : null}
              {references.map((reference, index) => (
                <TableRow key={`${reference.kind}-${reference.namespace ?? ""}-${reference.name ?? index}`}>
                  <TableCell>{reference.kind}</TableCell>
                  <TableCell>
                    {reference.namespace && reference.name ? `${reference.namespace}/${reference.name}` : "Hidden"}
                  </TableCell>
                  <TableCell>{reference.version ?? "—"}</TableCell>
                  <TableCell>
                    <ReferenceStateChip state={reference.state} />
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </TableContainer>
      </Box>
    </Stack>
  );
}
