// @vitest-environment jsdom

import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { getSchematic } from "@/lib/schematicsApi";
import { AGENT_STORAGE_KEY, ASSEMBLY_KIND_EVENT, ASSEMBLY_KIND_STORAGE_KEY } from "../assembly/agent/storage";
import { STORAGE_KEY, TOUR_RELOAD_TOFU_EVENT } from "../assembly/AssemblyCanvas";
import { TOUR_RELOAD_AGENT_EVENT } from "../assembly/agent/AgentCanvas";
import { TourProvider } from "./TourContext";
import { TourControls } from "./TourControls";
import { TourOverlay } from "./TourOverlay";
import { TOUR_STORAGE_KEY } from "./storage";
import {
  AGENT_TUTORIAL_STEPS,
  TOFU_TUTORIAL_STEPS,
  TOUR_BROWSE_SCHEMATICS_HREF,
  TOUR_BROWSE_SCHEMATICS_LABEL,
  TOUR_REPLACE_PLACEHOLDERS_LABEL,
} from "./tracks";

vi.mock("@/lib/schematicsApi", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/schematicsApi")>();
  return { ...actual, getSchematic: vi.fn() };
});

const TOFU_ANCHORS = ["palette", "variable-node", "module-node", "module-inputs", "for-each", "provider-binding", "save-export"];
const AGENT_ANCHORS = [
  "agent-entry",
  "agent-skill",
  "agent-mcp",
  "agent-subagent",
  "agent-ask-jev",
  "agent-parallel",
  "agent-retry",
  "agent-validation",
  "agent-export",
];

function Anchors({ names }: { names: string[] }) {
  return (
    <>
      {names.map((name) => (
        <div key={name} data-tour={name} tabIndex={-1}>
          {name} anchor
        </div>
      ))}
    </>
  );
}

function renderTour(anchors: string[] = [...TOFU_ANCHORS, ...AGENT_ANCHORS]) {
  return render(
    <TourProvider>
      <Anchors names={anchors} />
      <input aria-label="Filter" />
      <textarea aria-label="Notes area" />
      <select aria-label="Pick">
        <option>one</option>
      </select>
      <div aria-label="Notes">editable</div>
      <TourControls />
      <TourOverlay />
    </TourProvider>,
  );
}

async function chooseTrack(label: "Tofu basics" | "Agent basics") {
  fireEvent.click(screen.getByRole("button", { name: "Take the tour" }));
  fireEvent.click(await screen.findByRole("menuitem", { name: label }));
  return screen.findByRole("dialog");
}

function stepHeading(title: string) {
  return screen.findByRole("heading", { level: 2, name: title });
}

function savedProgress() {
  return JSON.parse(localStorage.getItem(TOUR_STORAGE_KEY) ?? "null") as Record<string, unknown>;
}

describe("TourOverlay", () => {
  const getSchematicMock = vi.mocked(getSchematic);

  beforeEach(() => {
    localStorage.clear();
    getSchematicMock.mockReset();
    getSchematicMock.mockRejectedValue(new Error("offline"));
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  describe("Tofu basics walkthrough", () => {
    it("shows all eight steps in order with Next", async () => {
      renderTour();
      await chooseTrack("Tofu basics");

      for (const [index, step] of TOFU_TUTORIAL_STEPS.entries()) {
        expect(screen.getByText(`Step ${index + 1} of ${TOFU_TUTORIAL_STEPS.length}`)).toBeTruthy();
        expect(await stepHeading(step.title)).toBeTruthy();
        expect(screen.getByText(step.body)).toBeTruthy();
        if (index < TOFU_TUTORIAL_STEPS.length - 1) {
          fireEvent.click(screen.getByRole("button", { name: "Next" }));
        }
      }

      expect(TOFU_TUTORIAL_STEPS).toHaveLength(8);
      expect(screen.queryByRole("button", { name: "Next" })).toBeNull();
    });

    it("shows the final-step actions and a disabled Back only on the first step", async () => {
      renderTour();
      await chooseTrack("Tofu basics");

      expect((screen.getByRole("button", { name: "Back" }) as HTMLButtonElement).disabled).toBe(true);

      for (let index = 0; index < TOFU_TUTORIAL_STEPS.length - 1; index += 1) {
        fireEvent.keyDown(window, { key: "ArrowRight" });
      }

      expect(await stepHeading(TOFU_TUTORIAL_STEPS[7].title)).toBeTruthy();
      expect((screen.getByRole("button", { name: "Back" }) as HTMLButtonElement).disabled).toBe(false);
      expect(screen.getByRole("button", { name: TOUR_REPLACE_PLACEHOLDERS_LABEL })).toBeTruthy();
      const browse = screen.getByRole("link", { name: TOUR_BROWSE_SCHEMATICS_LABEL });
      expect(browse.getAttribute("href")).toBe(TOUR_BROWSE_SCHEMATICS_HREF);
    });

    it("completes the track from the final step and focuses the palette", async () => {
      renderTour();
      await chooseTrack("Tofu basics");
      for (let index = 0; index < TOFU_TUTORIAL_STEPS.length - 1; index += 1) {
        fireEvent.keyDown(window, { key: "ArrowRight" });
      }

      fireEvent.click(await screen.findByRole("button", { name: TOUR_REPLACE_PLACEHOLDERS_LABEL }));

      await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
      expect(savedProgress()).toMatchObject({ activeTrack: null, completedTracks: ["tofu"] });
      expect(document.activeElement).toBe(document.querySelector('[data-tour="palette"]'));
    });

    it("navigates with ArrowRight and ArrowLeft and stops at both ends", async () => {
      renderTour();
      await chooseTrack("Tofu basics");

      fireEvent.keyDown(window, { key: "ArrowLeft" });
      expect(await stepHeading(TOFU_TUTORIAL_STEPS[0].title)).toBeTruthy();

      fireEvent.keyDown(window, { key: "ArrowRight" });
      expect(await stepHeading(TOFU_TUTORIAL_STEPS[1].title)).toBeTruthy();

      fireEvent.keyDown(window, { key: "ArrowLeft" });
      expect(await stepHeading(TOFU_TUTORIAL_STEPS[0].title)).toBeTruthy();

      for (let index = 0; index < TOFU_TUTORIAL_STEPS.length + 2; index += 1) {
        fireEvent.keyDown(window, { key: "ArrowRight" });
      }
      expect(await stepHeading(TOFU_TUTORIAL_STEPS[7].title)).toBeTruthy();
    });

    it("ignores arrow keys while focus is in a text field, select, or editable region", async () => {
      renderTour();
      await chooseTrack("Tofu basics");
      const editable = screen.getByLabelText("Notes");
      Object.defineProperty(editable, "isContentEditable", { value: true });

      for (const element of [
        screen.getByLabelText("Filter"),
        screen.getByLabelText("Notes area"),
        screen.getByLabelText("Pick"),
        editable,
      ]) {
        fireEvent.keyDown(element, { key: "ArrowRight" });
        fireEvent.keyDown(element, { key: "ArrowLeft" });
        fireEvent.keyDown(element, { key: "Escape" });
      }

      expect(await stepHeading(TOFU_TUTORIAL_STEPS[0].title)).toBeTruthy();
      expect(screen.queryByRole("dialog")).not.toBeNull();
    });

    it("pauses on Escape and reopens at the same step from the menu", async () => {
      renderTour();
      await chooseTrack("Tofu basics");
      fireEvent.keyDown(window, { key: "ArrowRight" });
      expect(await stepHeading(TOFU_TUTORIAL_STEPS[1].title)).toBeTruthy();

      fireEvent.keyDown(window, { key: "Escape" });

      await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
      expect(savedProgress()).toMatchObject({ activeTrack: "tofu", stepIndex: 1, paused: true });

      fireEvent.click(screen.getByRole("button", { name: "Take the tour" }));
      fireEvent.click(await screen.findByRole("menuitem", { name: "Resume Tofu basics tour" }));
      expect(await stepHeading(TOFU_TUTORIAL_STEPS[1].title)).toBeTruthy();
    });

    it("pauses from the Close button", async () => {
      renderTour();
      await chooseTrack("Tofu basics");

      fireEvent.click(screen.getByRole("button", { name: "Close" }));

      await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
      expect(savedProgress()).toMatchObject({ activeTrack: "tofu", paused: true });
    });

    it("ignores keys when no tour is running", () => {
      renderTour();
      expect(() => {
        fireEvent.keyDown(window, { key: "ArrowRight" });
        fireEvent.keyDown(window, { key: "Escape" });
      }).not.toThrow();
      expect(screen.queryByRole("dialog")).toBeNull();
    });
  });

  describe("accessibility", () => {
    it("labels the card as a non-modal dialog tied to its heading and body", async () => {
      renderTour();
      const dialog = await chooseTrack("Tofu basics");
      const step = TOFU_TUTORIAL_STEPS[0];

      expect(dialog.getAttribute("role")).toBe("dialog");
      expect(dialog.getAttribute("aria-modal")).toBe("false");

      const labelledBy = dialog.getAttribute("aria-labelledby");
      const describedBy = dialog.getAttribute("aria-describedby");
      expect(labelledBy).toBeTruthy();
      expect(describedBy).toBeTruthy();
      expect(document.getElementById(labelledBy ?? "")?.textContent).toBe(step.title);
      expect(document.getElementById(describedBy ?? "")?.textContent).toBe(step.body);
      expect(within(dialog).getByRole("heading", { level: 2, name: step.title })).toBeTruthy();
    });

    it("moves focus into the card after starting a track", async () => {
      renderTour();
      await chooseTrack("Tofu basics");
      await stepHeading(TOFU_TUTORIAL_STEPS[0].title);

      const card = screen.getByRole("dialog");
      expect(card.getAttribute("tabindex")).toBe("-1");
      expect(card.contains(document.activeElement)).toBe(true);
    });

    it("moves focus into the card after clicking Next", async () => {
      renderTour();
      await chooseTrack("Tofu basics");
      await stepHeading(TOFU_TUTORIAL_STEPS[0].title);

      fireEvent.click(screen.getByRole("button", { name: "Next" }));

      expect(await stepHeading(TOFU_TUTORIAL_STEPS[1].title)).toBeTruthy();
      expect(screen.getByRole("dialog").contains(document.activeElement)).toBe(true);
    });

    it("keeps the anchored step backdrop from blocking pointer events", async () => {
      renderTour();
      await chooseTrack("Tofu basics");
      await stepHeading(TOFU_TUTORIAL_STEPS[0].title);

      const backdrop = document.querySelector<HTMLElement>(".MuiBackdrop-root");
      expect(backdrop).not.toBeNull();
      expect(window.getComputedStyle(backdrop as HTMLElement).pointerEvents).toBe("none");
    });
  });

  describe("Agent basics walkthrough", () => {
    it("shows all nine steps in order", async () => {
      renderTour();
      await chooseTrack("Agent basics");

      for (const [index, step] of AGENT_TUTORIAL_STEPS.entries()) {
        expect(screen.getByText(`Step ${index + 1} of ${AGENT_TUTORIAL_STEPS.length}`)).toBeTruthy();
        expect(await stepHeading(step.title)).toBeTruthy();
        if (index < AGENT_TUTORIAL_STEPS.length - 1) {
          fireEvent.click(screen.getByRole("button", { name: "Next" }));
        }
      }
      expect(AGENT_TUTORIAL_STEPS).toHaveLength(9);
    });

    it("labels the Ask Jev advice as sample output", async () => {
      renderTour();
      await chooseTrack("Agent basics");
      for (let index = 0; index < 4; index += 1) {
        fireEvent.keyDown(window, { key: "ArrowRight" });
      }

      expect(await stepHeading("Ask Jev for advice")).toBeTruthy();
      expect(screen.getByText(/labeled as sample output/)).toBeTruthy();
    });

    it("renders a Sample-badged Jev advice card with mode probabilities on the Ask Jev step", async () => {
      renderTour();
      await chooseTrack("Agent basics");
      for (let index = 0; index < 4; index += 1) {
        fireEvent.keyDown(window, { key: "ArrowRight" });
      }

      expect(await stepHeading("Ask Jev for advice")).toBeTruthy();
      const advice = screen.getByTestId("tour-sample-jev-advice");
      expect(within(advice).getByText("Sample")).toBeTruthy();
      expect(within(advice).getByText("subagent 78% · parallel 16% · handoff 6%")).toBeTruthy();
      expect(within(advice).getByText(/Live Jev runs when enabled/)).toBeTruthy();
    });

    it("omits the sample Jev advice card on other Agent steps", async () => {
      renderTour();
      await chooseTrack("Agent basics");

      expect(await stepHeading(AGENT_TUTORIAL_STEPS[0].title)).toBeTruthy();
      expect(screen.queryByTestId("tour-sample-jev-advice")).toBeNull();
    });

    it("loads the agent tutorial draft and asks the canvas to reload", async () => {
      const dispatchSpy = vi.spyOn(window, "dispatchEvent");
      renderTour();
      await chooseTrack("Agent basics");

      expect(localStorage.getItem(ASSEMBLY_KIND_STORAGE_KEY)).toBe("agent");
      expect(JSON.parse(localStorage.getItem(AGENT_STORAGE_KEY) ?? "null")).toMatchObject({ tutorial: true, target: "copilot" });
      const types = dispatchSpy.mock.calls.map(([event]) => event.type);
      expect(types).toContain(ASSEMBLY_KIND_EVENT);
      expect(types).toContain(TOUR_RELOAD_AGENT_EVENT);
    });

    it("keeps the user's draft when paused and resumed", async () => {
      renderTour();
      await chooseTrack("Agent basics");
      fireEvent.keyDown(window, { key: "ArrowRight" });
      const userDraft = { target: "claude", tutorial: false, nodes: [], links: [] };
      localStorage.setItem(AGENT_STORAGE_KEY, JSON.stringify(userDraft));

      fireEvent.click(screen.getByRole("button", { name: "Close" }));
      await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
      expect(JSON.parse(localStorage.getItem(AGENT_STORAGE_KEY) ?? "null")).toEqual(userDraft);

      fireEvent.click(screen.getByRole("button", { name: "Take the tour" }));
      fireEvent.click(await screen.findByRole("menuitem", { name: "Resume Agent basics tour" }));

      expect(await stepHeading(AGENT_TUTORIAL_STEPS[1].title)).toBeTruthy();
      expect(JSON.parse(localStorage.getItem(AGENT_STORAGE_KEY) ?? "null")).toEqual(userDraft);
    });

    it("restarts from step one and reloads the tutorial draft", async () => {
      renderTour();
      await chooseTrack("Agent basics");
      fireEvent.keyDown(window, { key: "ArrowRight" });
      fireEvent.keyDown(window, { key: "ArrowRight" });
      localStorage.setItem(AGENT_STORAGE_KEY, JSON.stringify({ target: "claude", tutorial: false, nodes: [], links: [] }));
      const dispatchSpy = vi.spyOn(window, "dispatchEvent");

      fireEvent.click(screen.getByRole("button", { name: "Take the tour" }));
      fireEvent.click(await screen.findByRole("menuitem", { name: "Restart tour from the beginning" }));

      expect(await stepHeading(AGENT_TUTORIAL_STEPS[0].title)).toBeTruthy();
      expect(JSON.parse(localStorage.getItem(AGENT_STORAGE_KEY) ?? "null")).toMatchObject({ tutorial: true });
      expect(dispatchSpy.mock.calls.map(([event]) => event.type)).toContain(TOUR_RELOAD_AGENT_EVENT);
    });

    it("replaces the draft with the published tutorial when the server copy loads", async () => {
      getSchematicMock.mockResolvedValue({
        metadata: { name: "tutorial-agent-basics", namespace: "platform" },
        spec: {
          assemblyKind: "Agent",
          schemaVersion: "opendepot.schematic.v1",
          displayName: "Agent basics",
          document: {
            target: "copilot",
            nodes: [{ id: "published-entry", kind: "agent", ref: { namespace: "acme", name: "entry", version: "1.0.0" }, entry: true, label: "Published" }],
            links: [],
          },
        },
      });
      const dispatchSpy = vi.spyOn(window, "dispatchEvent");
      renderTour();
      await chooseTrack("Agent basics");

      await waitFor(() => {
        const reloads = dispatchSpy.mock.calls.filter(([event]) => event.type === TOUR_RELOAD_AGENT_EVENT);
        expect(reloads).toHaveLength(2);
      });
      expect(JSON.parse(localStorage.getItem(AGENT_STORAGE_KEY) ?? "null")).toMatchObject({
        nodes: [{ id: "published-entry" }],
      });
    });
  });

  describe("Tofu draft reload", () => {
    it("writes the tutorial draft and dispatches the Tofu reload event", async () => {
      const dispatchSpy = vi.spyOn(window, "dispatchEvent");
      renderTour();
      await chooseTrack("Tofu basics");

      expect(localStorage.getItem(ASSEMBLY_KIND_STORAGE_KEY)).toBe("tofu");
      expect(JSON.parse(localStorage.getItem(STORAGE_KEY) ?? "[]")).toHaveLength(3);
      expect(dispatchSpy.mock.calls.map(([event]) => event.type)).toContain(TOUR_RELOAD_TOFU_EVENT);
    });

    it("still starts the track when the draft cannot be written", async () => {
      vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
        throw new DOMException("quota exceeded", "QuotaExceededError");
      });
      renderTour();
      await chooseTrack("Tofu basics");

      expect(await stepHeading(TOFU_TUTORIAL_STEPS[0].title)).toBeTruthy();
    });
  });

  describe("anchored Popper and centered fallback", () => {
    it("anchors the card to its data-tour element when present", async () => {
      renderTour(["palette"]);
      const dialog = await chooseTrack("Tofu basics");

      const tooltip = dialog.closest('[role="tooltip"]');
      expect(tooltip).not.toBeNull();
    });

    it("falls back to a centered card when the anchor is missing", async () => {
      renderTour([]);
      const dialog = await chooseTrack("Tofu basics");

      expect(dialog.closest('[role="tooltip"]')).toBeNull();
      expect(dialog.closest("[aria-hidden]")).toBeNull();
    });

    it("moves the card into a Popper once a late-mounting anchor appears", async () => {
      renderTour([]);
      const dialog = await chooseTrack("Tofu basics");
      expect(dialog.closest('[role="tooltip"]')).toBeNull();

      const late = document.createElement("div");
      late.setAttribute("data-tour", "palette");
      document.body.appendChild(late);
      try {
        await waitFor(() => expect(screen.getByRole("dialog").closest('[role="tooltip"]')).not.toBeNull(), { timeout: 2000 });
      } finally {
        late.remove();
      }
    });

    it("falls back to centered when the next step's anchor is missing", async () => {
      renderTour(["palette"]);
      await chooseTrack("Tofu basics");
      fireEvent.keyDown(window, { key: "ArrowRight" });

      expect(await stepHeading(TOFU_TUTORIAL_STEPS[1].title)).toBeTruthy();
      expect(screen.getByRole("dialog").closest('[role="tooltip"]')).toBeNull();
    });

    it("cleans up its anchor retry timer on unmount", async () => {
      const clearSpy = vi.spyOn(window, "clearTimeout");
      const view = renderTour([]);
      await chooseTrack("Tofu basics");
      view.unmount();
      expect(clearSpy).toHaveBeenCalled();
    });
  });

  it("renders nothing when no tour is running", () => {
    render(
      <TourProvider>
        <TourOverlay />
      </TourProvider>,
    );
    expect(screen.queryByRole("dialog")).toBeNull();
  });
});
