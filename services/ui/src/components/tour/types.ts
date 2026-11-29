/** Guided tour tracks. Each track has its own tutorial draft and step list. */
export type TourTrackId = "tofu" | "agent";

export interface TourStep {
  /** Unique across all tracks. */
  id: string;
  track: TourTrackId;
  title: string;
  body: string;
  /** Matches a `data-tour` attribute on the page. Missing anchors fall back to a centered card. */
  anchor: string;
}

export interface TourProgress {
  /** Track currently being walked through, or null when no tour is in progress. */
  activeTrack: TourTrackId | null;
  /** Zero-based index into the active track's steps. */
  stepIndex: number;
  /** True when the overlay was closed mid-track; the track can be resumed at `stepIndex`. */
  paused: boolean;
  completedTracks: TourTrackId[];
  /** Set once the first-visit prompt has been dismissed. */
  promptDismissed: boolean;
}
