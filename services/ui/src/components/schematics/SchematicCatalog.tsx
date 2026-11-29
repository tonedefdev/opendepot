"use client";

import * as React from "react";
import NextLink from "next/link";
import Alert from "@mui/material/Alert";
import Box from "@mui/material/Box";
import Button from "@mui/material/Button";
import Chip from "@mui/material/Chip";
import MenuItem from "@mui/material/MenuItem";
import Link from "@mui/material/Link";
import Paper from "@mui/material/Paper";
import Stack from "@mui/material/Stack";
import Table from "@mui/material/Table";
import TableBody from "@mui/material/TableBody";
import TableCell from "@mui/material/TableCell";
import TableContainer from "@mui/material/TableContainer";
import TableHead from "@mui/material/TableHead";
import TableRow from "@mui/material/TableRow";
import TextField from "@mui/material/TextField";
import Typography from "@mui/material/Typography";
import type {
  Schematic,
  SchematicAssemblyKind,
  SchematicPermissions,
} from "@/lib/schematicsApi";
import { ImportSchematicDialog } from "./ImportSchematicDialog";
import { SchematicActionBar } from "./SchematicActionBar";
import { SchematicStatusChips } from "./SchematicBadges";

export interface SchematicCatalogProps {
  schematics: Schematic[];
  permissions: SchematicPermissions;
}

export interface SchematicFilters {
  kind: "" | SchematicAssemblyKind;
  tag: string;
  namespace: string;
}

/** Client-side filter over the server-loaded catalog. Empty filter values match everything. */
export function filterSchematics(schematics: Schematic[], filters: SchematicFilters): Schematic[] {
  return schematics.filter((schematic) => {
    if (filters.kind && schematic.spec.assemblyKind !== filters.kind) return false;
    if (filters.tag && !(schematic.spec.tags ?? []).includes(filters.tag)) return false;
    if (filters.namespace && schematic.metadata.namespace !== filters.namespace) return false;
    return true;
  });
}

function uniqueSorted(values: string[]): string[] {
  return Array.from(new Set(values)).sort((a, b) => a.localeCompare(b));
}

/** Schematic ledger with kind, tag, and namespace filters and per-row actions. */
export function SchematicCatalog({ schematics, permissions }: SchematicCatalogProps) {
  const [filters, setFilters] = React.useState<SchematicFilters>({ kind: "", tag: "", namespace: "" });
  const [importOpen, setImportOpen] = React.useState(false);

  const namespaces = uniqueSorted(schematics.map((schematic) => schematic.metadata.namespace));
  const tags = uniqueSorted(schematics.flatMap((schematic) => schematic.spec.tags ?? []));
  const visible = filterSchematics(schematics, filters);

  return (
    <Stack spacing={2} sx={{ p: { xs: 2, sm: 3 } }}>
      {!permissions.canWrite ? (
        <Alert severity="info">
          Read-only access: you can open, export, and import Schematics locally, but cannot save or change cluster Schematics.
        </Alert>
      ) : null}
      <Stack direction={{ xs: "column", md: "row" }} spacing={2} alignItems={{ md: "center" }} useFlexGap>
        <TextField
          select
          size="small"
          label="Kind"
          value={filters.kind}
          onChange={(event) => setFilters({ ...filters, kind: event.target.value as SchematicFilters["kind"] })}
          sx={{ minWidth: 160 }}
        >
          <MenuItem value="">All kinds</MenuItem>
          <MenuItem value="Tofu">Tofu</MenuItem>
          <MenuItem value="Agent">Agent</MenuItem>
        </TextField>
        <TextField
          select
          size="small"
          label="Tag"
          value={filters.tag}
          onChange={(event) => setFilters({ ...filters, tag: event.target.value })}
          sx={{ minWidth: 160 }}
        >
          <MenuItem value="">All tags</MenuItem>
          {tags.map((tag) => (
            <MenuItem key={tag} value={tag}>
              {tag}
            </MenuItem>
          ))}
        </TextField>
        <TextField
          select
          size="small"
          label="Namespace"
          value={filters.namespace}
          onChange={(event) => setFilters({ ...filters, namespace: event.target.value })}
          sx={{ minWidth: 160 }}
        >
          <MenuItem value="">All namespaces</MenuItem>
          {namespaces.map((ns) => (
            <MenuItem key={ns} value={ns}>
              {ns}
            </MenuItem>
          ))}
        </TextField>
        <Box sx={{ flexGrow: 1 }} />
        <Button variant="outlined" onClick={() => setImportOpen(true)}>
          Import bundle
        </Button>
      </Stack>

      <TableContainer component={Paper} variant="outlined">
        <Table size="small" aria-label="Schematic catalog">
          <TableHead>
            <TableRow>
              <TableCell>Schematic</TableCell>
              <TableCell>Kind</TableCell>
              <TableCell>Namespace</TableCell>
              <TableCell>Tags</TableCell>
              <TableCell>Status</TableCell>
              <TableCell align="right">Actions</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {visible.length === 0 ? (
              <TableRow>
                <TableCell colSpan={6}>
                  <Typography variant="body2" color="text.secondary">
                    No Schematics match these filters.
                  </Typography>
                </TableCell>
              </TableRow>
            ) : null}
            {visible.map((schematic) => (
              <TableRow key={`${schematic.metadata.namespace}/${schematic.metadata.name}`}>
                <TableCell>
                  <Link
                    component={NextLink}
                    href={`/assembly/schematics/${encodeURIComponent(schematic.metadata.namespace)}/${encodeURIComponent(schematic.metadata.name)}`}
                    underline="hover"
                  >
                    {schematic.spec.displayName || schematic.metadata.name}
                  </Link>
                  {schematic.spec.description ? (
                    <Typography variant="body2" color="text.secondary">
                      {schematic.spec.description}
                    </Typography>
                  ) : null}
                </TableCell>
                <TableCell>{schematic.spec.assemblyKind}</TableCell>
                <TableCell>{schematic.metadata.namespace}</TableCell>
                <TableCell>
                  <Stack direction="row" spacing={0.5} useFlexGap sx={{ flexWrap: "wrap" }}>
                    {(schematic.spec.tags ?? []).map((tag) => (
                      <Chip key={tag} size="small" label={tag} variant="outlined" />
                    ))}
                  </Stack>
                </TableCell>
                <TableCell>
                  <SchematicStatusChips schematic={schematic} />
                </TableCell>
                <TableCell align="right">
                  <SchematicActionBar schematic={schematic} permissions={permissions} size="small" />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </TableContainer>

      <ImportSchematicDialog
        open={importOpen}
        permissions={permissions}
        onClose={() => setImportOpen(false)}
      />
    </Stack>
  );
}
