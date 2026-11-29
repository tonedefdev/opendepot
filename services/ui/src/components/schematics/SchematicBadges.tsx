import * as React from "react";
import Chip from "@mui/material/Chip";
import Stack from "@mui/material/Stack";
import type { Schematic, SchematicReferenceState } from "@/lib/schematicsApi";
import { isBuiltinSchematic } from "@/lib/schematicsApi";

type ChipColor = "default" | "primary" | "secondary" | "success" | "warning" | "error" | "info";

/** Chip colour per reference state. Brand accents are reserved for primary actions. */
export const REFERENCE_STATE_COLORS: Record<SchematicReferenceState, ChipColor> = {
  Available: "success",
  Missing: "error",
  Yanked: "warning",
  Blocked: "error",
  Hidden: "default",
  Placeholder: "info",
};

/** Built-in and Valid/Stale chips for a Schematic. */
export function SchematicStatusChips({ schematic }: { schematic: Schematic }) {
  const valid = schematic.status?.valid === true;
  return (
    <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: "wrap" }}>
      {isBuiltinSchematic(schematic) ? <Chip size="small" label="Builtin" variant="outlined" /> : null}
      <Chip
        size="small"
        label={valid ? "Valid" : "Stale"}
        color={valid ? "success" : "warning"}
        variant="outlined"
      />
    </Stack>
  );
}

export function ReferenceStateChip({ state }: { state: SchematicReferenceState }) {
  return <Chip size="small" label={state} color={REFERENCE_STATE_COLORS[state]} variant="outlined" />;
}
