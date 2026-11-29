"use client";

import * as React from "react";
import { useRouter } from "next/navigation";
import Button from "@mui/material/Button";
import Stack from "@mui/material/Stack";
import {
  isBuiltinSchematic,
  type Schematic,
  type SchematicPermissions,
} from "@/lib/schematicsApi";
import { OpenSchematicDialog } from "./OpenSchematicDialog";
import { DeleteSchematicDialog, DuplicateSchematicDialog, ExportSchematicDialog } from "./SchematicDialogs";

export interface SchematicActionBarProps {
  schematic: Schematic;
  permissions: SchematicPermissions;
  size?: "small" | "medium";
  /** Called after the Schematic is deleted. Defaults to a router refresh. */
  onDeleted?: () => void;
}

type OpenDialog = "open" | "duplicate" | "export" | "delete" | null;

/**
 * Open / Duplicate / Export / Delete actions for one Schematic. Write actions are hidden unless the
 * caller can write, and Delete is also hidden for built-in Schematics.
 */
export function SchematicActionBar({ schematic, permissions, size = "medium", onDeleted }: SchematicActionBarProps) {
  const router = useRouter();
  const [dialog, setDialog] = React.useState<OpenDialog>(null);
  const close = () => setDialog(null);

  return (
    <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: "wrap" }}>
      <Button size={size} variant="contained" onClick={() => setDialog("open")}>
        Open in Assembly Line
      </Button>
      {permissions.canWrite ? (
        <Button size={size} variant="outlined" onClick={() => setDialog("duplicate")}>
          Duplicate
        </Button>
      ) : null}
      <Button size={size} variant="outlined" onClick={() => setDialog("export")}>
        Export
      </Button>
      {permissions.canWrite && !isBuiltinSchematic(schematic) ? (
        <Button size={size} variant="outlined" color="error" onClick={() => setDialog("delete")}>
          Delete
        </Button>
      ) : null}

      <OpenSchematicDialog open={dialog === "open"} schematic={schematic} onClose={close} />
      <DuplicateSchematicDialog
        open={dialog === "duplicate"}
        schematic={schematic}
        permissions={permissions}
        onClose={close}
        onDuplicated={() => router.refresh()}
      />
      <ExportSchematicDialog open={dialog === "export"} schematic={schematic} onClose={close} />
      <DeleteSchematicDialog
        open={dialog === "delete"}
        schematic={schematic}
        onClose={close}
        onDeleted={onDeleted ?? (() => router.refresh())}
      />
    </Stack>
  );
}
