// @vitest-environment jsdom

import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { getSchematic } from "@/lib/schematicsApi";
import { TourProvider } from "./TourContext";
import { TourControls } from "./TourControls";
import { TourOverlay } from "./TourOverlay";
import { EMPTY_TOUR_PROGRESS, TOUR_STORAGE_KEY } from "./storage";
import { AGENT_TUTORIAL_STEPS, TOFU_TUTORIAL_STEPS } from "./tracks";
import type { TourProgress } from "./types";

vi.mock("@/lib/schematicsApi", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/schematicsApi")>();
  return { ...actual, getSchematic: vi.fn() };
});

const PROMPT_TEXT = "New to Assembly Line? Take a guided tour.";

function renderControls() {
  return render(
    <TourProvider>
      <div data-tour="palette" tabIndex={-1} />
      <TourControls />
      <TourOverlay />
    </TourProvider>,
  );
}

function seedProgress(progress: Partial<TourProgress>) {
  localStorage.setItem(TOUR_STORAGE_KEY, JSON.stringify({ ...EMPTY_TOUR_PROGRESS, ...progress }));
}

function savedProgress() {
  return JSON.parse(localStorage.getItem(TOUR_STORAGE_KEY) ?? "null") as TourProgress;
}

function openMenu() {
  fireEvent.click(screen.getByRole("button", { name: "Take the tour" }));
}

describe("TourControls", () => {
  const getSchematicMock = vi.mocked(getSchematic);

  beforeEach(() => {
    localStorage.clear();
    getSchematicMock.mockReset();
    getSchematicMock.mockRejectedValue(new Error("offline"));
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  describe("take the tour menu", () => {
    it("renders the trigger as a menu button labelled Take the tour", () => {
      renderControls();
      const trigger = screen.getByRole("button", { name: "Take the tour" });

      expect(trigger.textContent).toContain("Take the tour");
      expect(trigger.getAttribute("aria-haspopup")).toBe("menu");
      expect(trigger.getAttribute("aria-expanded")).toBe("false");
    });

    it("opens with both tracks and no resume or restart items on a first visit", async () => {
      renderControls();
      openMenu();

      expect(screen.getByRole("button", { name: "Take the tour", hidden: true }).getAttribute("aria-expanded")).toBe("true");
      expect(await screen.findByRole("menuitem", { name: "Tofu basics" })).toBeTruthy();
      expect(screen.getByRole("menuitem", { name: "Agent basics" })).toBeTruthy();
      expect(screen.queryByRole("menuitem", { name: /Resume/ })).toBeNull();
      expect(screen.queryByRole("menuitem", { name: "Restart tour from the beginning" })).toBeNull();
    });

    it("starts Tofu basics from step one and dismisses the prompt", async () => {
      renderControls();
      openMenu();
      fireEvent.click(await screen.findByRole("menuitem", { name: "Tofu basics" }));

      expect(await screen.findByRole("heading", { level: 2, name: TOFU_TUTORIAL_STEPS[0].title })).toBeTruthy();
      expect(savedProgress()).toMatchObject({ activeTrack: "tofu", stepIndex: 0, paused: false, promptDismissed: true });
    });

    it("starts Agent basics from step one", async () => {
      renderControls();
      openMenu();
      fireEvent.click(await screen.findByRole("menuitem", { name: "Agent basics" }));

      expect(await screen.findByRole("heading", { level: 2, name: AGENT_TUTORIAL_STEPS[0].title })).toBeTruthy();
      expect(savedProgress()).toMatchObject({ activeTrack: "agent", stepIndex: 0 });
    });

    it("offers resume and restart for a paused track and resumes at the saved step", async () => {
      seedProgress({ activeTrack: "tofu", stepIndex: 2, paused: true });
      renderControls();
      openMenu();

      expect(await screen.findByRole("menuitem", { name: "Resume Tofu basics tour" })).toBeTruthy();
      expect(screen.getByRole("menuitem", { name: "Restart tour from the beginning" })).toBeTruthy();
      fireEvent.click(screen.getByRole("menuitem", { name: "Resume Tofu basics tour" }));

      expect(await screen.findByRole("heading", { level: 2, name: TOFU_TUTORIAL_STEPS[2].title })).toBeTruthy();
      expect(savedProgress()).toMatchObject({ activeTrack: "tofu", stepIndex: 2, paused: false });
    });

    it("restarts from the beginning of the active track", async () => {
      seedProgress({ activeTrack: "agent", stepIndex: 4, paused: true });
      renderControls();
      openMenu();
      fireEvent.click(await screen.findByRole("menuitem", { name: "Restart tour from the beginning" }));

      expect(await screen.findByRole("heading", { level: 2, name: AGENT_TUTORIAL_STEPS[0].title })).toBeTruthy();
      expect(savedProgress()).toMatchObject({ activeTrack: "agent", stepIndex: 0, paused: false });
    });

    it("closes the menu without starting a track when dismissed", async () => {
      renderControls();
      openMenu();
      fireEvent.keyDown(await screen.findByRole("menu"), { key: "Escape" });

      await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
      expect(screen.queryByRole("dialog")).toBeNull();
    });
  });

  describe("first-visit prompt", () => {
    it("renders as a non-modal card with no dialog role", () => {
      renderControls();

      expect(screen.getByText(PROMPT_TEXT)).toBeTruthy();
      expect(screen.queryByRole("dialog")).toBeNull();
      expect(screen.queryByRole("alertdialog")).toBeNull();
    });

    it("dismisses cleanly and remembers the choice in localStorage", () => {
      const first = renderControls();
      fireEvent.click(screen.getByRole("button", { name: "Dismiss tour prompt" }));

      expect(screen.queryByText(PROMPT_TEXT)).toBeNull();
      expect(savedProgress()).toMatchObject({ promptDismissed: true, activeTrack: null });
      first.unmount();

      renderControls();
      expect(screen.queryByText(PROMPT_TEXT)).toBeNull();
    });

    it("starts a track from the prompt buttons", async () => {
      renderControls();
      fireEvent.click(screen.getByRole("button", { name: "Agent basics" }));

      expect(screen.queryByText(PROMPT_TEXT)).toBeNull();
      expect(await screen.findByRole("heading", { level: 2, name: AGENT_TUTORIAL_STEPS[0].title })).toBeTruthy();
    });

    it("starts Tofu basics from the prompt", async () => {
      renderControls();
      fireEvent.click(screen.getByRole("button", { name: "Tofu basics" }));

      expect(await screen.findByRole("heading", { level: 2, name: TOFU_TUTORIAL_STEPS[0].title })).toBeTruthy();
      expect(savedProgress()).toMatchObject({ activeTrack: "tofu" });
    });

    it("stays hidden once a track has been completed", () => {
      seedProgress({ completedTracks: ["tofu"] });
      renderControls();

      expect(screen.queryByText(PROMPT_TEXT)).toBeNull();
    });

    it("stays hidden while a track is paused", () => {
      seedProgress({ activeTrack: "agent", stepIndex: 1, paused: true });
      renderControls();

      expect(screen.queryByText(PROMPT_TEXT)).toBeNull();
    });
  });

  it("throws when rendered outside a TourProvider", () => {
    const consoleError = vi.spyOn(console, "error").mockImplementation(() => undefined);
    expect(() => render(<TourControls />)).toThrow("useTour must be used within a TourProvider");
    consoleError.mockRestore();
  });
});
