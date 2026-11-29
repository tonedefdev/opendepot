"use client";

import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";

import { ASSEMBLY_KIND_EVENT, saveAgentDocument, saveAssemblyKind, type AssemblyCanvasKind } from "../assembly/agent/storage";
import { STORAGE_KEY, TOUR_RELOAD_TOFU_EVENT, assemblyNodesForStorage } from "../assembly/AssemblyCanvas";
import { TOUR_RELOAD_AGENT_EVENT } from "../assembly/agent/AgentCanvas";
import { EMPTY_TOUR_PROGRESS, loadTourProgress, saveTourProgress } from "./storage";
import { AGENT_TUTORIAL_DOCUMENT, TOFU_TUTORIAL_NODES, fetchAgentTutorialDocument, stepsForTrack } from "./tracks";
import type { TourProgress, TourStep, TourTrackId } from "./types";

interface TourContextValue {
  progress: TourProgress;
  /** Steps for the active track, or an empty list when no tour is running. */
  steps: TourStep[];
  /** The step currently shown, or null when no tour is running or the tour is paused. */
  currentStep: TourStep | null;
  /** Whether the non-blocking first-visit prompt should be shown. */
  showPrompt: boolean;
  /** Starts a track from step 1 and replaces the tutorial draft on the canvas. */
  startTrack: (track: TourTrackId) => void;
  /** Reopens a paused track at its saved step without touching the user's draft. */
  resume: () => void;
  /** Restarts the active track from step 1 and reloads its tutorial draft. */
  restart: () => void;
  next: () => void;
  prev: () => void;
  /** Hides the overlay and keeps the track paused so it can be resumed. */
  pause: () => void;
  /** Ends the active track and marks it completed. */
  completeActiveTrack: () => void;
  dismissPrompt: () => void;
}

const TourContext = createContext<TourContextValue | null>(null);

const TRACK_KIND: Record<TourTrackId, AssemblyCanvasKind> = {
  tofu: "tofu",
  agent: "agent",
};

/** Writes the embedded tutorial draft for a track and asks the canvas to reload it. */
function writeTourStorage(write: () => void) {
  try {
    write();
  } catch {
    // Storage unavailable or full: the canvas keeps its current draft.
  }
}

function loadTutorialDraft(track: TourTrackId) {
  writeTourStorage(() => saveAssemblyKind(TRACK_KIND[track]));
  window.dispatchEvent(new CustomEvent<AssemblyCanvasKind>(ASSEMBLY_KIND_EVENT, { detail: TRACK_KIND[track] }));

  if (track === "tofu") {
    writeTourStorage(() => {
      localStorage.setItem(STORAGE_KEY, JSON.stringify(assemblyNodesForStorage(TOFU_TUTORIAL_NODES)));
    });
    window.dispatchEvent(new Event(TOUR_RELOAD_TOFU_EVENT));
    return;
  }

  writeTourStorage(() => saveAgentDocument(AGENT_TUTORIAL_DOCUMENT));
  window.dispatchEvent(new Event(TOUR_RELOAD_AGENT_EVENT));
  // Prefer the published tutorial schematic when reachable; the embedded draft is already loaded.
  void fetchAgentTutorialDocument().then((doc) => {
    if (doc) {
      writeTourStorage(() => saveAgentDocument(doc));
      window.dispatchEvent(new Event(TOUR_RELOAD_AGENT_EVENT));
    }
  });
}

export function TourProvider({ children }: { children: ReactNode }) {
  const [progress, setProgress] = useState<TourProgress>(EMPTY_TOUR_PROGRESS);
  const [hydrated, setHydrated] = useState(false);

  useEffect(() => {
    setProgress(loadTourProgress());
    setHydrated(true);
  }, []);

  useEffect(() => {
    if (hydrated) {
      saveTourProgress(progress);
    }
  }, [hydrated, progress]);

  const steps = useMemo(() => (progress.activeTrack ? stepsForTrack(progress.activeTrack) : []), [progress.activeTrack]);
  const currentStep = progress.activeTrack && !progress.paused ? (steps[progress.stepIndex] ?? null) : null;

  const startTrack = useCallback((track: TourTrackId) => {
    loadTutorialDraft(track);
    setProgress((prev) => ({ ...prev, activeTrack: track, stepIndex: 0, paused: false, promptDismissed: true }));
  }, []);

  const resume = useCallback(() => {
    setProgress((prev) => (prev.activeTrack ? { ...prev, paused: false } : prev));
  }, []);

  const restart = useCallback(() => {
    if (!progress.activeTrack) {
      return;
    }
    loadTutorialDraft(progress.activeTrack);
    setProgress((prev) => ({ ...prev, stepIndex: 0, paused: false }));
  }, [progress.activeTrack]);

  const next = useCallback(() => {
    setProgress((prev) => {
      if (!prev.activeTrack) {
        return prev;
      }
      const total = stepsForTrack(prev.activeTrack).length;
      return prev.stepIndex >= total - 1 ? prev : { ...prev, stepIndex: prev.stepIndex + 1 };
    });
  }, []);

  const prev = useCallback(() => {
    setProgress((state) => (state.activeTrack && state.stepIndex > 0 ? { ...state, stepIndex: state.stepIndex - 1 } : state));
  }, []);

  const pause = useCallback(() => {
    setProgress((state) => (state.activeTrack ? { ...state, paused: true } : state));
  }, []);

  const completeActiveTrack = useCallback(() => {
    setProgress((prev) => {
      if (!prev.activeTrack) {
        return prev;
      }
      const completedTracks = prev.completedTracks.includes(prev.activeTrack)
        ? prev.completedTracks
        : [...prev.completedTracks, prev.activeTrack];
      return { ...prev, activeTrack: null, stepIndex: 0, paused: false, completedTracks };
    });
  }, []);

  const dismissPrompt = useCallback(() => {
    setProgress((state) => ({ ...state, promptDismissed: true }));
  }, []);

  const value = useMemo<TourContextValue>(() => ({
    progress,
    steps,
    currentStep,
    showPrompt: hydrated && !progress.promptDismissed && progress.activeTrack === null && progress.completedTracks.length === 0,
    startTrack,
    resume,
    restart,
    next,
    prev,
    pause,
    completeActiveTrack,
    dismissPrompt,
  }), [progress, steps, currentStep, hydrated, startTrack, resume, restart, next, prev, pause, completeActiveTrack, dismissPrompt]);

  return <TourContext.Provider value={value}>{children}</TourContext.Provider>;
}

export function useTour(): TourContextValue {
  const context = useContext(TourContext);
  if (!context) {
    throw new Error("useTour must be used within a TourProvider");
  }
  return context;
}
