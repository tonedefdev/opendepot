"use client";

import * as React from "react";
import { useRouter } from "next/navigation";
import Alert from "@mui/material/Alert";
import Button from "@mui/material/Button";
import Dialog from "@mui/material/Dialog";
import DialogActions from "@mui/material/DialogActions";
import DialogContent from "@mui/material/DialogContent";
import DialogTitle from "@mui/material/DialogTitle";
import MenuItem from "@mui/material/MenuItem";
import Stack from "@mui/material/Stack";
import TextField from "@mui/material/TextField";
import Typography from "@mui/material/Typography";
import {
  describeSchematicError,
  importSchematicBundle,
  SchematicsApiError,
  type SchematicBundle,
  type SchematicNamespaceCandidates,
  type SchematicPermissions,
  SCHEMATICS_BROWSER_BASE,
  type Schematic,
} from "@/lib/schematicsApi";
import { ASSEMBLY_CANVAS_HREF, openSchematicInCanvas, parseBundleText } from "./handoff";

export interface ImportSchematicDialogProps {
  open: boolean;
  permissions: SchematicPermissions;
  onClose: () => void;
  onImported?: (schematic: Schematic) => void;
}

/**
 * Imports a `.schematic.json` bundle. Cluster import requires write access and resubmits with a
 * namespace remap when the server returns 422 `remap_required`. Opening the bundle in the local
 * canvas works for every caller.
 */
export function ImportSchematicDialog(props: ImportSchematicDialogProps) {
  if (!props.open) {
    return null;
  }
  return <ImportSchematicForm {...props} />;
}

function ImportSchematicForm({ permissions, onClose, onImported }: ImportSchematicDialogProps) {
  const router = useRouter();
  const writable = permissions.writableNamespaces;
  const [bundle, setBundle] = React.useState<SchematicBundle | null>(null);
  const [fileName, setFileName] = React.useState("");
  const [namespace, setNamespace] = React.useState(writable[0] ?? "");
  const [candidates, setCandidates] = React.useState<SchematicNamespaceCandidates | null>(null);
  const [remap, setRemap] = React.useState<Record<string, string>>({});
  const [error, setError] = React.useState<string | null>(null);
  const [busy, setBusy] = React.useState(false);

  async function handleFile(event: React.ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0];
    setError(null);
    setCandidates(null);
    setRemap({});
    if (!file) {
      setBundle(null);
      return;
    }
    try {
      setBundle(parseBundleText(await file.text()));
      setFileName(file.name);
    } catch (err) {
      setBundle(null);
      setError(describeSchematicError(err));
    }
  }

  async function submit(namespaceRemap?: Record<string, string>) {
    if (!bundle) return;
    setBusy(true);
    setError(null);
    try {
      const imported = await importSchematicBundle(
        namespace,
        { bundle, namespaceRemap },
        { base: SCHEMATICS_BROWSER_BASE },
      );
      onImported?.(imported);
      onClose();
    } catch (err) {
      if (err instanceof SchematicsApiError && err.body.code === "remap_required" && err.body.candidates) {
        setCandidates(err.body.candidates);
        setRemap(
          Object.fromEntries(err.body.candidates.namespaces.map((ns) => [ns, writable[0] ?? ""])),
        );
        setError("This bundle references namespaces that are not in your binding. Map each one to a writable namespace.");
      } else {
        setError(describeSchematicError(err));
      }
    } finally {
      setBusy(false);
    }
  }

  function handleOpenLocally() {
    if (!bundle) return;
    openSchematicInCanvas(bundle.assemblyKind, bundle.document, bundle.tutorial === true);
    router.push(ASSEMBLY_CANVAS_HREF);
  }

  const remapComplete = candidates
    ? candidates.namespaces.every((ns) => (remap[ns] ?? "").trim() !== "")
    : true;

  return (
    <Dialog open fullWidth maxWidth="sm" onClose={onClose}>
      <DialogTitle>Import Schematic bundle</DialogTitle>
      <DialogContent>
        <Stack spacing={2} sx={{ pt: 1 }}>
          {error ? <Alert severity={candidates ? "warning" : "error"}>{error}</Alert> : null}
          <Button variant="outlined" component="label">
            Choose .schematic.json file
            <input hidden type="file" accept="application/json,.json" onChange={handleFile} />
          </Button>
          {bundle ? (
            <Typography variant="body2" color="text.secondary">
              {`${fileName}: ${bundle.metadata.displayName || bundle.metadata.name} (${bundle.assemblyKind})`}
            </Typography>
          ) : null}
          {bundle && permissions.canWrite ? (
            <TextField
              select
              label="Import into namespace"
              value={namespace}
              onChange={(event) => setNamespace(event.target.value)}
            >
              {writable.map((ns) => (
                <MenuItem key={ns} value={ns}>
                  {ns}
                </MenuItem>
              ))}
            </TextField>
          ) : null}
          {candidates
            ? candidates.namespaces.map((ns) => (
                <TextField
                  key={ns}
                  select
                  label={`Map “${ns}” to`}
                  value={remap[ns] ?? ""}
                  onChange={(event) => setRemap({ ...remap, [ns]: event.target.value })}
                >
                  {writable.map((target) => (
                    <MenuItem key={target} value={target}>
                      {target}
                    </MenuItem>
                  ))}
                </TextField>
              ))
            : null}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Cancel</Button>
        <Button onClick={handleOpenLocally} disabled={!bundle || busy}>
          Open in Assembly Line
        </Button>
        {permissions.canWrite ? (
          <Button
            variant="contained"
            disabled={!bundle || busy || namespace === "" || !remapComplete}
            onClick={() => submit(candidates ? remap : undefined)}
          >
            {candidates ? "Import with mapping" : "Import to cluster"}
          </Button>
        ) : null}
      </DialogActions>
    </Dialog>
  );
}
