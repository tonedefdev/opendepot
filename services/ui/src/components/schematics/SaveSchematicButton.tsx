"use client";

import * as React from "react";
import Button from "@mui/material/Button";
import SaveIcon from "@mui/icons-material/Save";
import { type SchematicAssemblyKind, type SchematicPermissions } from "@/lib/schematicsApi";
import { SaveSchematicDialog } from "./SaveSchematicDialog";

export interface SaveSchematicButtonProps {
  assemblyKind: SchematicAssemblyKind;
  /** Caller permissions resolved on the server. Anything other than canWrite hides the button. */
  permissions: SchematicPermissions;
  /** Reads the current canvas document at click time. */
  getDocument: () => unknown;
  /** Reads the current tutorial flag at click time (Agent canvas only). */
  getTutorial?: () => boolean;
  /** Stretches the button to fill its container, for canvas footers that lay actions out on a grid. */
  fullWidth?: boolean;
}

/**
 * Toolbar action that saves the current canvas as a Schematic.
 * Renders nothing unless the caller can write. Permissions are resolved on the server
 * and passed down, so the canvas never exposes write actions it cannot honour.
 */
export function SaveSchematicButton({ assemblyKind, permissions, getDocument, getTutorial, fullWidth }: SaveSchematicButtonProps) {
  const [dialogOpen, setDialogOpen] = React.useState(false);
  const [document, setDocument] = React.useState<unknown>(null);
  const [tutorial, setTutorial] = React.useState(false);

  if (!permissions.canWrite) {
    return null;
  }

  return (
    <>
      <Button
        color="primary"
        size="small"
        fullWidth={fullWidth}
        startIcon={<SaveIcon />}
        data-tour="save-schematic"
        onClick={() => {
          setDocument(getDocument());
          setTutorial(getTutorial ? getTutorial() : false);
          setDialogOpen(true);
        }}
      >
        Save as Schematic
      </Button>
      <SaveSchematicDialog
        open={dialogOpen}
        permissions={permissions}
        assemblyKind={assemblyKind}
        document={document}
        tutorial={tutorial}
        onClose={() => setDialogOpen(false)}
      />
    </>
  );
}
