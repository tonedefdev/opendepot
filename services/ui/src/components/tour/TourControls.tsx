"use client";

import { useState, type MouseEvent } from "react";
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
        aria-label="Tour"
        aria-haspopup="menu"
        aria-expanded={menuAnchor ? "true" : "false"}
        variant="outlined"
        size="small"
        startIcon={<SchoolIcon fontSize="small" />}
        onClick={openMenu}
      >
        Take the tour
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
            position: "fixed",
            left: 16,
            bottom: 16,
            zIndex: (theme) => theme.zIndex.snackbar,
            p: 1.5,
            maxWidth: 320,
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
