import type { TourProgress, TourTrackId } from "./types";

/** Tour progress is per browser, like the canvas drafts it guides. */
export const TOUR_STORAGE_KEY = "opendepot:assembly:tour:v1";

export const EMPTY_TOUR_PROGRESS: TourProgress = {
  activeTrack: null,
  stepIndex: 0,
  paused: false,
  completedTracks: [],
  promptDismissed: false,
};

function isTrackId(value: unknown): value is TourTrackId {
  return value === "tofu" || value === "agent";
}

/** Restores saved progress. Anything malformed falls back to a fresh start. */
export function parseTourProgress(raw: string | null): TourProgress {
  if (!raw) {
    return EMPTY_TOUR_PROGRESS;
  }
  try {
    const parsed: unknown = JSON.parse(raw);
    if (typeof parsed !== "object" || parsed === null) {
      return EMPTY_TOUR_PROGRESS;
    }
    const record = parsed as Record<string, unknown>;
    const completedTracks = Array.isArray(record.completedTracks)
      ? record.completedTracks.filter(isTrackId)
      : [];
    return {
      activeTrack: isTrackId(record.activeTrack) ? record.activeTrack : null,
      stepIndex: typeof record.stepIndex === "number" && record.stepIndex >= 0 ? Math.floor(record.stepIndex) : 0,
      paused: record.paused === true,
      completedTracks,
      promptDismissed: record.promptDismissed === true,
    };
  } catch {
    return EMPTY_TOUR_PROGRESS;
  }
}

export function loadTourProgress(): TourProgress {
  try {
    return parseTourProgress(localStorage.getItem(TOUR_STORAGE_KEY));
  } catch {
    return EMPTY_TOUR_PROGRESS;
  }
}

export function saveTourProgress(progress: TourProgress) {
  try {
    localStorage.setItem(TOUR_STORAGE_KEY, JSON.stringify(progress));
  } catch {
    // Storage unavailable or full — progress is best-effort only.
  }
}
