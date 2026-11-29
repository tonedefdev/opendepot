"use client";

import * as React from "react";
import Alert from "@mui/material/Alert";
import Button from "@mui/material/Button";
import Dialog from "@mui/material/Dialog";
import DialogActions from "@mui/material/DialogActions";
import DialogContent from "@mui/material/DialogContent";
import DialogTitle from "@mui/material/DialogTitle";
import MenuItem from "@mui/material/MenuItem";
import Stack from "@mui/material/Stack";
import TextField from "@mui/material/TextField";
import {
  createSchematic,
  describeSchematicError,
  type SchematicAssemblyKind,
  type SchematicPermissions,
  SCHEMATIC_SCHEMA_VERSION,
  type Schematic,
  SCHEMATICS_BROWSER_BASE,
} from "@/lib/schematicsApi";

export interface SaveSchematicDialogProps {
  open: boolean;
  permissions: SchematicPermissions;
  assemblyKind: SchematicAssemblyKind;
  /** Assembly document captured from the canvas at click time. */
  document: unknown;
  tutorial?: boolean;
  onClose: () => void;
  onSaved?: (schematic: Schematic) => void;
}

/** Splits a comma-separated tag field into a trimmed, de-duplicated list. */
export function parseTagInput(value: string): string[] {
  const tags = value
    .split(",")
    .map((tag) => tag.trim())
    .filter((tag) => tag.length > 0);
  return Array.from(new Set(tags));
}

/** Save-as-Schematic dialog. Only namespaces the caller may write to are offered. */
export function SaveSchematicDialog(props: SaveSchematicDialogProps) {
  if (!props.open) {
    return null;
  }
  return <SaveSchematicForm {...props} />;
}

function SaveSchematicForm({
  permissions,
  assemblyKind,
  document,
  tutorial = false,
  onClose,
  onSaved,
}: SaveSchematicDialogProps) {
  const writable = permissions.writableNamespaces;
  const [namespace, setNamespace] = React.useState(writable[0] ?? "");
  const [name, setName] = React.useState("");
  const [displayName, setDisplayName] = React.useState("");
  const [description, setDescription] = React.useState("");
  const [tagInput, setTagInput] = React.useState("");
  const [error, setError] = React.useState<string | null>(null);
  const [saving, setSaving] = React.useState(false);

  const canSubmit = permissions.canWrite && namespace !== "" && name.trim() !== "" && displayName.trim() !== "";

  async function handleSave() {
    setSaving(true);
    setError(null);
    try {
      const schematic = await createSchematic(
        namespace,
        {
          metadata: { name: name.trim(), namespace },
          spec: {
            assemblyKind,
            schemaVersion: SCHEMATIC_SCHEMA_VERSION,
            displayName: displayName.trim(),
            description: description.trim() || undefined,
            tags: parseTagInput(tagInput),
            document,
            tutorial,
            origin: { source: "Canvas" },
          },
        },
        { base: SCHEMATICS_BROWSER_BASE },
      );
      onSaved?.(schematic);
      onClose();
    } catch (err) {
      setError(describeSchematicError(err));
    } finally {
      setSaving(false);
    }
  }

  return (
    <Dialog open fullWidth maxWidth="sm" onClose={onClose}>
      <DialogTitle>Save as Schematic</DialogTitle>
      <DialogContent>
        <Stack spacing={2} sx={{ pt: 1 }}>
          {!permissions.canWrite ? (
            <Alert severity="info">You do not have write access to Schematics in this cluster.</Alert>
          ) : null}
          {error ? <Alert severity="error">{error}</Alert> : null}
          <TextField
            select
            label="Namespace"
            value={namespace}
            onChange={(event) => setNamespace(event.target.value)}
            disabled={!permissions.canWrite}
            helperText="Only namespaces your binding can write to are listed."
          >
            {writable.map((ns) => (
              <MenuItem key={ns} value={ns}>
                {ns}
              </MenuItem>
            ))}
          </TextField>
          <TextField
            label="Name"
            value={name}
            onChange={(event) => setName(event.target.value)}
            required
            helperText="Lowercase DNS-style name, unique within the namespace."
          />
          <TextField
            label="Display name"
            value={displayName}
            onChange={(event) => setDisplayName(event.target.value)}
            required
          />
          <TextField
            label="Description"
            value={description}
            onChange={(event) => setDescription(event.target.value)}
            multiline
            minRows={2}
          />
          <TextField
            label="Tags"
            value={tagInput}
            onChange={(event) => setTagInput(event.target.value)}
            helperText="Comma-separated, for example: networking, starter"
          />
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" onClick={handleSave} disabled={!canSubmit || saving}>
          Save
        </Button>
      </DialogActions>
    </Dialog>
  );
}
