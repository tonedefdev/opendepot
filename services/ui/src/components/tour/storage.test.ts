// @vitest-environment jsdom

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  EMPTY_TOUR_PROGRESS,
  TOUR_STORAGE_KEY,
  loadTourProgress,
  parseTourProgress,
  saveTourProgress,
} from "./storage";
import type { TourProgress } from "./types";

const STARTED_PROGRESS: TourProgress = {
  activeTrack: "tofu",
  stepIndex: 3,
  paused: false,
  completedTracks: [],
  promptDismissed: true,
};

describe("tour storage", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  describe("parseTourProgress", () => {
    it("returns fresh defaults when nothing is stored", () => {
      expect(parseTourProgress(null)).toEqual(EMPTY_TOUR_PROGRESS);
      expect(parseTourProgress("")).toEqual(EMPTY_TOUR_PROGRESS);
    });

    it("restores a saved progress record unchanged", () => {
      const restored = parseTourProgress(JSON.stringify(STARTED_PROGRESS));
      expect(restored).toEqual(STARTED_PROGRESS);
    });

    it("restores the paused state so the track can be resumed", () => {
      const paused: TourProgress = { ...STARTED_PROGRESS, paused: true, stepIndex: 5 };
      const restored = parseTourProgress(JSON.stringify(paused));
      expect(restored.paused).toBe(true);
      expect(restored.activeTrack).toBe("tofu");
      expect(restored.stepIndex).toBe(5);
    });

    it("restores completed tracks and drops unknown track ids", () => {
      const raw = JSON.stringify({ completedTracks: ["tofu", "bogus", 7, "agent"] });
      expect(parseTourProgress(raw).completedTracks).toEqual(["tofu", "agent"]);
    });

    it("treats a non-array completedTracks as empty", () => {
      expect(parseTourProgress(JSON.stringify({ completedTracks: "tofu" })).completedTracks).toEqual([]);
    });

    it("rejects an unknown activeTrack", () => {
      const restored = parseTourProgress(JSON.stringify({ activeTrack: "networking", stepIndex: 2 }));
      expect(restored.activeTrack).toBeNull();
    });

    it("clamps a negative or non-numeric step index to the first step", () => {
      expect(parseTourProgress(JSON.stringify({ activeTrack: "agent", stepIndex: -4 })).stepIndex).toBe(0);
      expect(parseTourProgress(JSON.stringify({ activeTrack: "agent", stepIndex: "2" })).stepIndex).toBe(0);
    });

    it("floors a fractional step index", () => {
      expect(parseTourProgress(JSON.stringify({ activeTrack: "agent", stepIndex: 2.9 })).stepIndex).toBe(2);
    });

    it("only treats a literal true as paused or dismissed", () => {
      const restored = parseTourProgress(JSON.stringify({ paused: "yes", promptDismissed: 1 }));
      expect(restored.paused).toBe(false);
      expect(restored.promptDismissed).toBe(false);
    });

    it("falls back to fresh defaults for malformed JSON", () => {
      expect(parseTourProgress("{not json")).toEqual(EMPTY_TOUR_PROGRESS);
    });

    it("falls back to fresh defaults for non-object JSON", () => {
      expect(parseTourProgress("42")).toEqual(EMPTY_TOUR_PROGRESS);
      expect(parseTourProgress("\"tofu\"")).toEqual(EMPTY_TOUR_PROGRESS);
      expect(parseTourProgress("null")).toEqual(EMPTY_TOUR_PROGRESS);
    });
  });

  describe("loadTourProgress / saveTourProgress", () => {
    it("returns fresh defaults on first visit", () => {
      expect(loadTourProgress()).toEqual(EMPTY_TOUR_PROGRESS);
    });

    it("saves progress under the versioned storage key and loads it back", () => {
      saveTourProgress(STARTED_PROGRESS);
      expect(JSON.parse(localStorage.getItem(TOUR_STORAGE_KEY) ?? "null")).toEqual(STARTED_PROGRESS);
      expect(loadTourProgress()).toEqual(STARTED_PROGRESS);
    });

    it("persists the dismissed prompt flag", () => {
      saveTourProgress({ ...EMPTY_TOUR_PROGRESS, promptDismissed: true });
      expect(loadTourProgress().promptDismissed).toBe(true);
    });

    it("falls back to fresh defaults when stored JSON is malformed", () => {
      localStorage.setItem(TOUR_STORAGE_KEY, "{broken");
      expect(loadTourProgress()).toEqual(EMPTY_TOUR_PROGRESS);
    });

    it("falls back to fresh defaults when storage cannot be read", () => {
      vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
        throw new Error("storage disabled");
      });
      expect(loadTourProgress()).toEqual(EMPTY_TOUR_PROGRESS);
    });

    it("ignores write failures so the tour keeps working in memory", () => {
      vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
        throw new DOMException("quota exceeded", "QuotaExceededError");
      });
      expect(() => saveTourProgress(STARTED_PROGRESS)).not.toThrow();
    });
  });
});
