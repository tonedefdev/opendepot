"use client";

import * as React from "react";
import { useEffect, useState } from "react";
import Box from "@mui/material/Box";
import ToggleButton from "@mui/material/ToggleButton";
import ToggleButtonGroup from "@mui/material/ToggleButtonGroup";
import { ASSEMBLY_KIND_EVENT, type AssemblyCanvasKind, loadAssemblyKind, saveAssemblyKind } from "./storage";

/** Switches between the Tofu and Agent canvases. The choice is persisted and broadcast to AssemblyCanvas. */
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
      <ToggleButtonGroup exclusive size="small" value={kind} onChange={changeKind} aria-label="Canvas kind">
        <ToggleButton value="tofu">Tofu</ToggleButton>
        <ToggleButton value="agent">Agent</ToggleButton>
      </ToggleButtonGroup>
    </Box>
  );
}
