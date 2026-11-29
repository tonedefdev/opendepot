"use client";

import * as React from "react";
import Alert from "@mui/material/Alert";
import Button from "@mui/material/Button";
import Dialog from "@mui/material/Dialog";
import DialogActions from "@mui/material/DialogActions";
import DialogContent from "@mui/material/DialogContent";
import DialogContentText from "@mui/material/DialogContentText";
import DialogTitle from "@mui/material/DialogTitle";
import MenuItem from "@mui/material/MenuItem";
import Stack from "@mui/material/Stack";
import TextField from "@mui/material/TextField";
import {
  deleteSchematic,
  describeSchematicError,
  duplicateSchematic,
  exportSchematicBundle,
  type Schematic,
  type SchematicPermissions,
  SCHEMATICS_BROWSER_BASE,
} from "@/lib/schematicsApi";
import { downloadBlob, EXPORT_SENSITIVE_NOTE, schematicDisplayName } from "./handoff";

export interface DuplicateSchematicDialogProps {
  open: boolean;
  schematic: Schematic;
  permissions: SchematicPermissions;
  onClose: () => void;
  onDuplicated: (copy: Schematic) => void;
}

/** Copies a Schematic into a writable namespace. The copy is never built-in. */
export function DuplicateSchematicDialog(props: DuplicateSchematicDialogProps) {
  if (!props.open) {
    return null;
  }
  return <DuplicateSchematicForm {...props} />;
}

function DuplicateSchematicForm({ schematic, permissions, onClose, onDuplicated }: DuplicateSchematicDialogProps) {
  const [targetNamespace, setTargetNamespace] = React.useState(permissions.writableNamespaces[0] ?? "");
  const [name, setName] = React.useState("");
  const [error, setError] = React.useState<string | null>(null);
  const [busy, setBusy] = React.useState(false);

  async function handleDuplicate() {
    setBusy(true);
    setError(null);
    try {
      const copy = await duplicateSchematic(
        schematic.metadata.namespace,
        schematic.metadata.name,
        { targetNamespace, name: name.trim() || undefined },
        { base: SCHEMATICS_BROWSER_BASE },
      );
      onDuplicated(copy);
      onClose();
    } catch (err) {
      setError(describeSchematicError(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog open fullWidth maxWidth="sm" onClose={onClose}>
      <DialogTitle>Duplicate {schematicDisplayName(schematic)}</DialogTitle>
      <DialogContent>
        <Stack spacing={2} sx={{ pt: 1 }}>
          {error ? <Alert severity="error">{error}</Alert> : null}
          <TextField
            select
            label="Target namespace"
            value={targetNamespace}
            onChange={(event) => setTargetNamespace(event.target.value)}
          >
            {permissions.writableNamespaces.map((ns) => (
              <MenuItem key={ns} value={ns}>
                {ns}
              </MenuItem>
            ))}
          </TextField>
          <TextField
            label="New name (optional)"
            value={name}
            onChange={(event) => setName(event.target.value)}
            helperText="Leave blank to let the server derive a name."
          />
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" onClick={handleDuplicate} disabled={busy || targetNamespace === ""}>
          Duplicate
        </Button>
      </DialogActions>
    </Dialog>
  );
}

export interface DeleteSchematicDialogProps {
  open: boolean;
  schematic: Schematic;
  onClose: () => void;
  onDeleted: () => void;
}

/** Confirms and deletes a user-owned Schematic. Built-ins never reach this dialog. */
export function DeleteSchematicDialog(props: DeleteSchematicDialogProps) {
  if (!props.open) {
    return null;
  }
  return <DeleteSchematicForm {...props} />;
}

function DeleteSchematicForm({ schematic, onClose, onDeleted }: DeleteSchematicDialogProps) {
  const [error, setError] = React.useState<string | null>(null);
  const [busy, setBusy] = React.useState(false);

  async function handleDelete() {
    setBusy(true);
    setError(null);
    try {
      await deleteSchematic(schematic.metadata.namespace, schematic.metadata.name, {
        base: SCHEMATICS_BROWSER_BASE,
      });
      onDeleted();
      onClose();
    } catch (err) {
      setError(describeSchematicError(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog open maxWidth="xs" fullWidth onClose={onClose}>
      <DialogTitle>Delete Schematic?</DialogTitle>
      <DialogContent>
        {error ? <Alert severity="error">{error}</Alert> : null}
        <DialogContentText>
          {`${schematicDisplayName(schematic)} (${schematic.metadata.namespace}/${schematic.metadata.name}) will be removed. This cannot be undone.`}
        </DialogContentText>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Cancel</Button>
        <Button color="error" variant="contained" onClick={handleDelete} disabled={busy}>
          Delete
        </Button>
      </DialogActions>
    </Dialog>
  );
}

export interface ExportSchematicDialogProps {
  open: boolean;
  schematic: Schematic;
  onClose: () => void;
}

/** Downloads the portable `.schematic.json` bundle, with a reminder that sensitive values are stripped. */
export function ExportSchematicDialog(props: ExportSchematicDialogProps) {
  if (!props.open) {
    return null;
  }
  return <ExportSchematicForm {...props} />;
}

function ExportSchematicForm({ schematic, onClose }: ExportSchematicDialogProps) {
  const [error, setError] = React.useState<string | null>(null);
  const [busy, setBusy] = React.useState(false);

  async function handleExport() {
    setBusy(true);
    setError(null);
    try {
      const { blob, filename } = await exportSchematicBundle(
        schematic.metadata.namespace,
        schematic.metadata.name,
        { base: SCHEMATICS_BROWSER_BASE },
      );
      downloadBlob(blob, filename);
      onClose();
    } catch (err) {
      setError(describeSchematicError(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog open maxWidth="xs" fullWidth onClose={onClose}>
      <DialogTitle>Export {schematicDisplayName(schematic)}</DialogTitle>
      <DialogContent>
        <Stack spacing={2}>
          {error ? <Alert severity="error">{error}</Alert> : null}
          <Alert severity="info">{EXPORT_SENSITIVE_NOTE}</Alert>
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" onClick={handleExport} disabled={busy}>
          Download bundle
        </Button>
      </DialogActions>
    </Dialog>
  );
}
