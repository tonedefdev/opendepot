"use client";

import { useEffect, useState } from "react";
import Backdrop from "@mui/material/Backdrop";
import Box from "@mui/material/Box";
import Button from "@mui/material/Button";
import Chip from "@mui/material/Chip";
import Paper from "@mui/material/Paper";
import Popper from "@mui/material/Popper";
import Stack from "@mui/material/Stack";
import Typography from "@mui/material/Typography";
import Link from "next/link";
import { useTheme } from "@mui/material/styles";

import { useTour } from "./TourContext";
import {
  SAMPLE_JEV_ADVICE,
  SAMPLE_JEV_ADVICE_STEP_ID,
  TOUR_BROWSE_SCHEMATICS_HREF,
  TOUR_BROWSE_SCHEMATICS_LABEL,
  TOUR_REPLACE_PLACEHOLDERS_LABEL,
} from "./tracks";

const TOUR_TITLE_ID = "opendepot-tour-title";
const TOUR_BODY_ID = "opendepot-tour-body";

function findAnchor(anchor: string): HTMLElement | null {
  return document.querySelector<HTMLElement>(`[data-tour="${anchor}"]`);
}

/** Non-modal guided tour card. Anchors to a `data-tour` element and falls back to centered when it is missing. */
export function TourOverlay() {
  const theme = useTheme();
  const { currentStep, steps, progress, next, prev, pause, completeActiveTrack } = useTour();
  const [anchorEl, setAnchorEl] = useState<HTMLElement | null>(null);
  const [cardNode, setCardNode] = useState<HTMLDivElement | null>(null);

  const stepId = currentStep?.id ?? null;
  const anchor = currentStep?.anchor ?? null;
  const stepIndex = progress.stepIndex;
  const isLast = steps.length > 0 && stepIndex === steps.length - 1;
  const showSampleAdvice = stepId === SAMPLE_JEV_ADVICE_STEP_ID;
  const sampleModeSummary = SAMPLE_JEV_ADVICE.modes.map((advice) => `${advice.mode} ${advice.percent}%`).join(" · ");

  // Anchors mount after a track switches the canvas kind, so retry briefly before falling back.
  useEffect(() => {
    if (!anchor) {
      setAnchorEl(null);
      return;
    }
    const resolve = () => setAnchorEl(findAnchor(anchor));
    resolve();
    const retry = window.setTimeout(resolve, 250);
    return () => window.clearTimeout(retry);
  }, [anchor, stepId]);

  // Keyboard navigation. Ignored while the user is typing in a field.
  useEffect(() => {
    if (!currentStep) {
      return;
    }
    const onKeyDown = (event: KeyboardEvent) => {
      const target = event.target as HTMLElement | null;
      if (target && (target.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName))) {
        return;
      }
      if (event.key === "ArrowRight" && !isLast) {
        event.preventDefault();
        next();
      } else if (event.key === "ArrowLeft") {
        event.preventDefault();
        prev();
      } else if (event.key === "Escape") {
        event.preventDefault();
        pause();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [currentStep, isLast, next, prev, pause]);

  // Move focus into the card whenever the step changes (start, Next, Back, Resume) so keyboard and screen reader users land on the new step.
  useEffect(() => {
    cardNode?.focus();
  }, [cardNode, stepId]);

  if (!currentStep) {
    return null;
  }

  const card = (
    <Paper
      ref={setCardNode}
      role="dialog"
      aria-modal="false"
      tabIndex={-1}
      aria-labelledby={TOUR_TITLE_ID}
      aria-describedby={TOUR_BODY_ID}
      elevation={8}
      sx={{ p: 2.5, maxWidth: 360, width: "calc(100vw - 32px)", border: 1, borderColor: "divider" }}
    >
      <Stack spacing={1.5}>
        <Typography variant="overline" color="text.secondary">
          Step {stepIndex + 1} of {steps.length}
        </Typography>
        <Typography id={TOUR_TITLE_ID} variant="h6" component="h2">
          {currentStep.title}
        </Typography>
        <Typography id={TOUR_BODY_ID} variant="body2" color="text.secondary">
          {currentStep.body}
        </Typography>
        {showSampleAdvice && (
          <Box data-testid="tour-sample-jev-advice" sx={{ p: 1.5, border: 1, borderColor: "divider", borderRadius: 1 }}>
            <Stack spacing={1}>
              <Stack direction="row" spacing={1} alignItems="center">
                <Chip label={SAMPLE_JEV_ADVICE.badge} size="small" variant="outlined" />
                <Typography variant="body2" sx={{ fontWeight: 600 }}>
                  Jev advice
                </Typography>
              </Stack>
              <Typography variant="body2">{sampleModeSummary}</Typography>
              <Typography variant="caption" color="text.secondary">
                {SAMPLE_JEV_ADVICE.note}
              </Typography>
            </Stack>
          </Box>
        )}
        {isLast && (
          <Stack spacing={1}>
            <Button
              variant="contained"
              size="small"
              onClick={() => {
                completeActiveTrack();
                document.querySelector<HTMLElement>('[data-tour="palette"]')?.focus();
              }}
            >
              {TOUR_REPLACE_PLACEHOLDERS_LABEL}
            </Button>
            <Button component={Link} href={TOUR_BROWSE_SCHEMATICS_HREF} variant="outlined" size="small">
              {TOUR_BROWSE_SCHEMATICS_LABEL}
            </Button>
          </Stack>
        )}
        <Box sx={{ display: "flex", justifyContent: "space-between", gap: 1 }}>
          <Button size="small" onClick={pause}>
            Close
          </Button>
          <Stack direction="row" spacing={1}>
            <Button size="small" onClick={prev} disabled={stepIndex === 0}>
              Back
            </Button>
            {!isLast && (
              <Button size="small" variant="contained" onClick={next}>
                Next
              </Button>
            )}
          </Stack>
        </Box>
      </Stack>
    </Paper>
  );

  const overlayZIndex = theme.zIndex.modal + 1;

  return (
    <>
      <Backdrop open invisible sx={{ zIndex: theme.zIndex.modal, pointerEvents: "none" }} aria-hidden="true" />
      {anchorEl ? (
        <Popper
          open
          anchorEl={anchorEl}
          placement="bottom"
          modifiers={[
            { name: "offset", options: { offset: [0, 12] } },
            { name: "preventOverflow", options: { padding: 16, boundary: "viewport" } },
            { name: "flip", options: { fallbackPlacements: ["top", "right", "left"] } },
          ]}
          sx={{ zIndex: overlayZIndex }}
        >
          {card}
        </Popper>
      ) : (
        <Box sx={{ position: "fixed", inset: 0, display: "flex", alignItems: "center", justifyContent: "center", zIndex: overlayZIndex, pointerEvents: "none" }}>
          <Box sx={{ pointerEvents: "auto" }}>{card}</Box>
        </Box>
      )}
    </>
  );
}
