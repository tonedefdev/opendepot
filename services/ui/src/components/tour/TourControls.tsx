"use client";

import { useState, type MouseEvent } from "react";
import Box from "@mui/material/Box";
import Button from "@mui/material/Button";
import Menu from "@mui/material/Menu";
import MenuItem from "@mui/material/MenuItem";
import Paper from "@mui/material/Paper";
import Stack from "@mui/material/Stack";
import Typography from "@mui/material/Typography";
import SchoolIcon from "@mui/icons-material/School";

import { useTour } from "./TourContext";
import type { TourTrackId } from "./types";

const TRACK_LABELS: Record<TourTrackId, string> = {
  tofu: "Tofu basics",
  agent: "Agent basics",
};

/** Header trigger for the Assembly Line tour, plus a compact non-blocking first-visit prompt. */
export function TourControls() {
  const { progress, showPrompt, startTrack, resume, restart, dismissPrompt } = useTour();
  const [menuAnchor, setMenuAnchor] = useState<HTMLElement | null>(null);

  const openMenu = (event: MouseEvent<HTMLElement>) => setMenuAnchor(event.currentTarget);
  const closeMenu = () => setMenuAnchor(null);

  const choose = (track: TourTrackId) => {
    closeMenu();
    startTrack(track);
  };

  const hasPausedTrack = progress.activeTrack !== null && progress.paused;

  return (
    <>
      <Button
        aria-haspopup="menu"
        aria-expanded={menuAnchor ? "true" : "false"}
        aria-label="Take the tour"
        variant="outlined"
        size="small"
        startIcon={<SchoolIcon fontSize="small" />}
        onClick={openMenu}
        // Phones show only the icon so the header keeps the canvas toggle on one line.
        sx={{
          whiteSpace: "nowrap",
          minWidth: { xs: 0, sm: 64 },
          "& .MuiButton-startIcon": { mr: { xs: 0, sm: 1 }, ml: { xs: 0, sm: -0.5 } },
        }}
      >
        <Box component="span" sx={{ display: { xs: "none", sm: "inline" } }}>
          Take the tour
        </Box>
      </Button>
      <Menu anchorEl={menuAnchor} open={menuAnchor !== null} onClose={closeMenu}>
        {hasPausedTrack && (
          <MenuItem
            onClick={() => {
              closeMenu();
              resume();
            }}
          >
            Resume {TRACK_LABELS[progress.activeTrack as TourTrackId]} tour
          </MenuItem>
        )}
        {progress.activeTrack !== null && (
          <MenuItem
            onClick={() => {
              closeMenu();
              restart();
            }}
          >
            Restart tour from the beginning
          </MenuItem>
        )}
        <MenuItem onClick={() => choose("tofu")}>{TRACK_LABELS.tofu}</MenuItem>
        <MenuItem onClick={() => choose("agent")}>{TRACK_LABELS.agent}</MenuItem>
      </Menu>

      {showPrompt && (
        <Paper
          elevation={6}
          sx={{
            // Sits under the header's Take the tour button, clear of the app sidebar and the canvas controls.
            position: "fixed",
            top: 72,
            right: 16,
            zIndex: (theme) => theme.zIndex.snackbar,
            p: 1.5,
            maxWidth: "min(360px, calc(100vw - 32px))",
            border: 1,
            borderColor: "divider",
          }}
        >
          <Stack spacing={1}>
            <Typography variant="body2">New to Assembly Line? Take a guided tour.</Typography>
            <Stack direction="row" spacing={1} sx={{ flexWrap: "wrap" }}>
              <Button size="small" variant="contained" onClick={() => choose("tofu")}>
                {TRACK_LABELS.tofu}
              </Button>
              <Button size="small" variant="outlined" onClick={() => choose("agent")}>
                {TRACK_LABELS.agent}
              </Button>
              <Button size="small" onClick={dismissPrompt}>
                Dismiss tour prompt
              </Button>
            </Stack>
          </Stack>
        </Paper>
      )}
    </>
  );
}
