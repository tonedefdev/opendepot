"use client";

import * as React from "react";
import { useRouter } from "next/navigation";
import Alert from "@mui/material/Alert";
import Button from "@mui/material/Button";
import Dialog from "@mui/material/Dialog";
import DialogActions from "@mui/material/DialogActions";
import DialogContent from "@mui/material/DialogContent";
import DialogContentText from "@mui/material/DialogContentText";
import DialogTitle from "@mui/material/DialogTitle";
import Stack from "@mui/material/Stack";
import {
  ASSEMBLY_CANVAS_HREF,
  CANVAS_REPLACE_WARNING,
  openSchematicInCanvas,
  schematicDisplayName,
} from "./handoff";
import type { Schematic } from "@/lib/schematicsApi";

export interface OpenSchematicDialogProps {
  open: boolean;
  schematic: Schematic;
  onClose: () => void;
}

/** Warns before a Schematic replaces the local canvas draft, then opens it in the Assembly Line. */
export function OpenSchematicDialog(props: OpenSchematicDialogProps) {
  if (!props.open) {
    return null;
  }
  return <OpenSchematicForm {...props} />;
}

function OpenSchematicForm({ schematic, onClose }: OpenSchematicDialogProps) {
  const router = useRouter();

  function handleOpen() {
    openSchematicInCanvas(schematic.spec.assemblyKind, schematic.spec.document, schematic.spec.tutorial === true);
    router.push(ASSEMBLY_CANVAS_HREF);
  }

  return (
    <Dialog open maxWidth="xs" fullWidth onClose={onClose}>
      <DialogTitle>Open {schematicDisplayName(schematic)}?</DialogTitle>
      <DialogContent>
        <Stack spacing={2}>
          <Alert severity="warning">{CANVAS_REPLACE_WARNING}</Alert>
          <DialogContentText>Changes stay in this browser until you save them as a Schematic.</DialogContentText>
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" onClick={handleOpen}>
          Open in Assembly Line
        </Button>
      </DialogActions>
    </Dialog>
  );
}
