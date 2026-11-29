// @vitest-environment jsdom

import { act, render, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { getSchematic } from "@/lib/schematicsApi";
import { AGENT_STORAGE_KEY, ASSEMBLY_KIND_EVENT, ASSEMBLY_KIND_STORAGE_KEY } from "../assembly/agent/storage";
import { STORAGE_KEY, TOUR_RELOAD_TOFU_EVENT } from "../assembly/AssemblyCanvas";
import { TOUR_RELOAD_AGENT_EVENT } from "../assembly/agent/AgentCanvas";
import { TourProvider, useTour } from "./TourContext";
import { EMPTY_TOUR_PROGRESS, TOUR_STORAGE_KEY } from "./storage";
import { AGENT_TUTORIAL_STEPS, TOFU_TUTORIAL_STEPS } from "./tracks";
import type { TourProgress } from "./types";

vi.mock("@/lib/schematicsApi", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/schematicsApi")>();
  return { ...actual, getSchematic: vi.fn() };
});

type TourApi = ReturnType<typeof useTour>;

/** Captures the latest context value so tests can call actions directly. */
let api: TourApi | null = null;

function Probe() {
  api = useTour();
  return null;
}

function tour(): TourApi {
  if (!api) {
    throw new Error("TourProvider has not rendered yet");
  }
  return api;
}

function renderProvider() {
  return render(
    <TourProvider>
      <div data-tour="palette" tabIndex={-1} />
      <Probe />
    </TourProvider>,
  );
}

function seedProgress(progress: Partial<TourProgress>) {
  localStorage.setItem(TOUR_STORAGE_KEY, JSON.stringify({ ...EMPTY_TOUR_PROGRESS, ...progress }));
}

function savedProgress() {
  return JSON.parse(localStorage.getItem(TOUR_STORAGE_KEY) ?? "null") as TourProgress;
}

function dispatchedTypes(spy: { mock: { calls: unknown[][] } }) {
  return spy.mock.calls.map(([event]) => (event as Event).type);
}

describe("TourContext", () => {
  const getSchematicMock = vi.mocked(getSchematic);

  beforeEach(() => {
    localStorage.clear();
    api = null;
    getSchematicMock.mockReset();
    getSchematicMock.mockRejectedValue(new Error("offline"));
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  describe("hydration", () => {
    it("starts with fresh defaults and shows the prompt on a first visit", async () => {
      renderProvider();

      await waitFor(() => expect(tour().showPrompt).toBe(true));
      expect(tour().progress).toEqual(EMPTY_TOUR_PROGRESS);
      expect(tour().steps).toEqual([]);
      expect(tour().currentStep).toBeNull();
    });

    it("restores saved progress from localStorage", async () => {
      seedProgress({ activeTrack: "tofu", stepIndex: 3, paused: false, promptDismissed: true });
      renderProvider();

      await waitFor(() => expect(tour().progress.activeTrack).toBe("tofu"));
      expect(tour().progress.stepIndex).toBe(3);
      expect(tour().currentStep?.id).toBe(TOFU_TUTORIAL_STEPS[3].id);
      expect(tour().steps).toHaveLength(TOFU_TUTORIAL_STEPS.length);
      expect(tour().showPrompt).toBe(false);
    });

    it("hides the current step while paused but keeps the track", async () => {
      seedProgress({ activeTrack: "agent", stepIndex: 2, paused: true, promptDismissed: true });
      renderProvider();

      await waitFor(() => expect(tour().progress.activeTrack).toBe("agent"));
      expect(tour().currentStep).toBeNull();
      expect(tour().steps).toHaveLength(AGENT_TUTORIAL_STEPS.length);
    });

    it("persists progress changes after hydration", async () => {
      renderProvider();
      await waitFor(() => expect(tour().showPrompt).toBe(true));

      act(() => tour().dismissPrompt());

      expect(savedProgress()).toMatchObject({ promptDismissed: true });
    });
  });

  describe("navigation", () => {
    it("moves forward, backward, and stops at the ends of the track", async () => {
      renderProvider();
      await waitFor(() => expect(tour().showPrompt).toBe(true));
      act(() => tour().startTrack("tofu"));

      act(() => tour().prev());
      expect(tour().progress.stepIndex).toBe(0);

      act(() => tour().next());
      expect(tour().progress.stepIndex).toBe(1);

      act(() => {
        for (let index = 0; index < TOFU_TUTORIAL_STEPS.length; index += 1) {
          tour().next();
        }
      });
      expect(tour().progress.stepIndex).toBe(TOFU_TUTORIAL_STEPS.length - 1);
      expect(tour().currentStep?.id).toBe(TOFU_TUTORIAL_STEPS[TOFU_TUTORIAL_STEPS.length - 1].id);
    });

    it("uses the track's own step list", async () => {
      renderProvider();
      await waitFor(() => expect(tour().showPrompt).toBe(true));
      act(() => tour().startTrack("agent"));

      expect(tour().steps).toEqual(AGENT_TUTORIAL_STEPS);
      expect(tour().currentStep?.id).toBe(AGENT_TUTORIAL_STEPS[0].id);
    });

    it("treats navigation and lifecycle actions as no-ops when no track is running", async () => {
      renderProvider();
      await waitFor(() => expect(tour().showPrompt).toBe(true));
      const before = tour().progress;

      act(() => {
        tour().next();
        tour().prev();
        tour().pause();
        tour().resume();
        tour().restart();
        tour().completeActiveTrack();
      });

      expect(tour().progress).toEqual(before);
      expect(tour().progress.completedTracks).toEqual([]);
    });
  });

  describe("pause, resume, and restart", () => {
    it("pauses the track and resumes it at the same step", async () => {
      renderProvider();
      await waitFor(() => expect(tour().showPrompt).toBe(true));
      act(() => tour().startTrack("tofu"));
      act(() => tour().next());

      act(() => tour().pause());
      expect(tour().progress).toMatchObject({ activeTrack: "tofu", stepIndex: 1, paused: true });
      expect(tour().currentStep).toBeNull();

      act(() => tour().resume());
      expect(tour().progress).toMatchObject({ activeTrack: "tofu", stepIndex: 1, paused: false });
      expect(tour().currentStep?.id).toBe(TOFU_TUTORIAL_STEPS[1].id);
    });

    it("restart returns to step one and reloads the Tofu draft", async () => {
      renderProvider();
      await waitFor(() => expect(tour().showPrompt).toBe(true));
      act(() => tour().startTrack("tofu"));
      act(() => tour().next());
      const dispatchSpy = vi.spyOn(window, "dispatchEvent");

      act(() => tour().restart());

      expect(tour().progress).toMatchObject({ stepIndex: 0, paused: false });
      expect(dispatchedTypes(dispatchSpy)).toContain(TOUR_RELOAD_TOFU_EVENT);
    });
  });

  describe("completion", () => {
    it("marks the track completed once, even if it is finished twice", async () => {
      renderProvider();
      await waitFor(() => expect(tour().showPrompt).toBe(true));

      act(() => tour().startTrack("tofu"));
      act(() => tour().completeActiveTrack());
      act(() => tour().startTrack("tofu"));
      act(() => tour().completeActiveTrack());

      expect(tour().progress).toMatchObject({ activeTrack: null, completedTracks: ["tofu"] });
      expect(tour().showPrompt).toBe(false);
    });

    it("records each finished track in order", async () => {
      renderProvider();
      await waitFor(() => expect(tour().showPrompt).toBe(true));

      act(() => tour().startTrack("tofu"));
      act(() => tour().completeActiveTrack());
      act(() => tour().startTrack("agent"));
      act(() => tour().completeActiveTrack());

      expect(savedProgress().completedTracks).toEqual(["tofu", "agent"]);
    });
  });

  describe("draft loading", () => {
    it("writes the Tofu tutorial draft, switches the kind, and asks the canvas to reload", async () => {
      const dispatchSpy = vi.spyOn(window, "dispatchEvent");
      renderProvider();
      await waitFor(() => expect(tour().showPrompt).toBe(true));

      act(() => tour().startTrack("tofu"));

      expect(localStorage.getItem(ASSEMBLY_KIND_STORAGE_KEY)).toBe("tofu");
      expect(JSON.parse(localStorage.getItem(STORAGE_KEY) ?? "[]")).toHaveLength(3);
      const kindEvent = dispatchSpy.mock.calls.map(([event]) => event).find((event) => event.type === ASSEMBLY_KIND_EVENT);
      expect((kindEvent as CustomEvent<string>).detail).toBe("tofu");
      expect(dispatchedTypes(dispatchSpy)).toContain(TOUR_RELOAD_TOFU_EVENT);
      expect(tour().progress.promptDismissed).toBe(true);
    });

    it("keeps the track running when the Tofu draft cannot be stored", async () => {
      renderProvider();
      await waitFor(() => expect(tour().showPrompt).toBe(true));
      const setItem = vi.spyOn(localStorage, "setItem").mockImplementation(() => {
        throw new DOMException("quota exceeded", "QuotaExceededError");
      });

      act(() => tour().startTrack("tofu"));

      expect(setItem).toHaveBeenCalled();
      expect(tour().progress.activeTrack).toBe("tofu");
    });

    it("writes the Agent tutorial draft and reloads the agent canvas", async () => {
      const dispatchSpy = vi.spyOn(window, "dispatchEvent");
      renderProvider();
      await waitFor(() => expect(tour().showPrompt).toBe(true));

      act(() => tour().startTrack("agent"));

      expect(localStorage.getItem(ASSEMBLY_KIND_STORAGE_KEY)).toBe("agent");
      expect(JSON.parse(localStorage.getItem(AGENT_STORAGE_KEY) ?? "null")).toMatchObject({ tutorial: true });
      expect(dispatchedTypes(dispatchSpy)).toContain(TOUR_RELOAD_AGENT_EVENT);
    });

    it("keeps the embedded Agent draft when the server copy is unavailable", async () => {
      renderProvider();
      await waitFor(() => expect(tour().showPrompt).toBe(true));
      const dispatchSpy = vi.spyOn(window, "dispatchEvent");

      act(() => tour().startTrack("agent"));

      await waitFor(() => expect(getSchematicMock).toHaveBeenCalled());
      await act(async () => {
        await Promise.resolve();
      });
      const reloads = dispatchedTypes(dispatchSpy).filter((type) => type === TOUR_RELOAD_AGENT_EVENT);
      expect(reloads).toHaveLength(1);
      expect(JSON.parse(localStorage.getItem(AGENT_STORAGE_KEY) ?? "null")).toMatchObject({ tutorial: true, target: "copilot" });
    });

    it("keeps the embedded Agent draft when the server returns a non-Agent schematic", async () => {
      getSchematicMock.mockResolvedValue({
        metadata: { name: "tutorial-agent-basics", namespace: "platform" },
        spec: { assemblyKind: "Tofu", schemaVersion: "opendepot.schematic.v1", displayName: "x", document: {} },
      });
      renderProvider();
      await waitFor(() => expect(tour().showPrompt).toBe(true));
      const dispatchSpy = vi.spyOn(window, "dispatchEvent");

      act(() => tour().startTrack("agent"));

      await waitFor(() => expect(getSchematicMock).toHaveBeenCalled());
      await act(async () => {
        await Promise.resolve();
      });
      expect(dispatchedTypes(dispatchSpy).filter((type) => type === TOUR_RELOAD_AGENT_EVENT)).toHaveLength(1);
    });

    it("replaces the embedded Agent draft with the published tutorial when it loads", async () => {
      getSchematicMock.mockResolvedValue({
        metadata: { name: "tutorial-agent-basics", namespace: "platform" },
        spec: {
          assemblyKind: "Agent",
          schemaVersion: "opendepot.schematic.v1",
          displayName: "Agent basics",
          document: {
            target: "claude",
            nodes: [{ id: "published-entry", kind: "agent", ref: { namespace: "acme", name: "entry", version: "1.0.0" }, entry: true, label: "Published" }],
            links: [],
          },
        },
      });
      renderProvider();
      await waitFor(() => expect(tour().showPrompt).toBe(true));
      const dispatchSpy = vi.spyOn(window, "dispatchEvent");

      act(() => tour().startTrack("agent"));

      await waitFor(() => expect(dispatchedTypes(dispatchSpy).filter((type) => type === TOUR_RELOAD_AGENT_EVENT)).toHaveLength(2));
      expect(JSON.parse(localStorage.getItem(AGENT_STORAGE_KEY) ?? "null")).toMatchObject({
        target: "claude",
        nodes: [{ id: "published-entry" }],
      });
    });
  });
});
