"use client";

import * as React from "react";
import { useEffect, useState } from "react";
import Box from "@mui/material/Box";
import ToggleButton from "@mui/material/ToggleButton";
import ToggleButtonGroup from "@mui/material/ToggleButtonGroup";
import { DepotKindIcon } from "@/components/DepotKindIcon";
import { ASSEMBLY_KIND_EVENT, type AssemblyCanvasKind, loadAssemblyKind, saveAssemblyKind } from "./storage";

/** Switches between the IaC (Tofu) and Agent canvases. The choice is persisted and broadcast to AssemblyCanvas. */
export default function AssemblyKindToggle() {
  const [kind, setKind] = useState<AssemblyCanvasKind>("tofu");

  useEffect(() => {
    setKind(loadAssemblyKind());
  }, []);

  const changeKind = (_event: React.MouseEvent<HTMLElement>, next: AssemblyCanvasKind | null) => {
    if (next === null || next === kind) return;
    setKind(next);
    saveAssemblyKind(next);
    window.dispatchEvent(new CustomEvent<AssemblyCanvasKind>(ASSEMBLY_KIND_EVENT, { detail: next }));
  };

  return (
    <Box sx={{ display: "flex", alignItems: "center" }}>
      <ToggleButtonGroup
        exclusive
        size="small"
        value={kind}
        onChange={changeKind}
        aria-label="Canvas kind"
        sx={{
          // Matches the height of the small outlined Take the tour button beside it.
          "& .MuiToggleButton-root": {
            py: "3px",
            px: 1.25,
            gap: 0.75,
            fontSize: "0.8125rem",
            lineHeight: 1.75,
            color: "text.secondary",
          },
          // Same selected treatment as the active sidebar item.
          "& .MuiToggleButton-root.Mui-selected": {
            color: "primary.main",
            bgcolor: "rgba(var(--mui-palette-primary-mainChannel) / 0.12)",
          },
          "& .MuiToggleButton-root.Mui-selected:hover": {
            bgcolor: "rgba(var(--mui-palette-primary-mainChannel) / 0.18)",
          },
          "& .MuiSvgIcon-root": { fontSize: 16, display: { xs: "none", sm: "block" } },
        }}
      >
        <ToggleButton value="tofu">
          <DepotKindIcon kind="module" aria-hidden />
          IaC
        </ToggleButton>
        <ToggleButton value="agent">
          <DepotKindIcon kind="agent" aria-hidden />
          Agent
        </ToggleButton>
      </ToggleButtonGroup>
    </Box>
  );
}
