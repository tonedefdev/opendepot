import { test, expect, type Page } from "@playwright/test";

/**
 * Guided tour on the Assembly Line. Both tracks are walked with the keyboard only:
 * Tab to move focus, Enter to activate, ArrowRight/ArrowLeft to step, and Escape to pause.
 *
 * The tour is client-side and reads/writes localStorage, so these tests do not need a live
 * OpenDepot server. The first-visit prompt is dismissed up front so it does not cover the trigger.
 */

const TOUR_STORAGE_KEY = "opendepot:assembly:tour:v1";
const TOFU_STEP_COUNT = 8;
const AGENT_STEP_COUNT = 9;
const AGENT_ASK_JEV_STEP_INDEX = 4;
const REPLACE_PLACEHOLDERS_LABEL = "Replace placeholders with real resources";

interface TourProgressSnapshot {
  activeTrack: "tofu" | "agent" | null;
  stepIndex: number;
  paused: boolean;
  completedTracks: Array<"tofu" | "agent">;
  promptDismissed: boolean;
}

test.beforeEach(async ({ page }) => {
  await page.addInitScript((storageKey: string) => {
    if (localStorage.getItem(storageKey) === null) {
      localStorage.setItem(
        storageKey,
        JSON.stringify({
          activeTrack: null,
          stepIndex: 0,
          paused: false,
          completedTracks: [],
          promptDismissed: true,
        }),
      );
    }
  }, TOUR_STORAGE_KEY);
});

/** Moves keyboard focus with Tab until the focused element's text matches `label`. */
async function tabTo(page: Page, label: string, maxPresses = 120) {
  for (let i = 0; i < maxPresses; i++) {
    const focused = await page.evaluate(() => (document.activeElement?.textContent ?? "").trim());
    if (focused === label) {
      return;
    }
    await page.keyboard.press("Tab");
  }
  throw new Error(`Keyboard focus never reached "${label}"`);
}

async function readProgress(page: Page): Promise<TourProgressSnapshot> {
  const raw = await page.evaluate((storageKey: string) => localStorage.getItem(storageKey), TOUR_STORAGE_KEY);
  return JSON.parse(raw ?? "{}") as TourProgressSnapshot;
}

function tourCard(page: Page) {
  return page.getByRole("dialog");
}

test.describe("guided tour (keyboard only)", () => {
  test("Tofu basics runs from start to completion without a mouse", async ({ page }) => {
    await page.goto("/assembly", { waitUntil: "domcontentloaded" });
    await page.waitForLoadState("networkidle");
    await expect(page.getByRole("button", { name: "Take the tour" })).toBeVisible();

    // Open the Take the tour menu and choose the first item (Tofu basics) with Enter.
    await tabTo(page, "Take the tour");
    await page.keyboard.press("Enter");
    await page.keyboard.press("Enter");

    const card = tourCard(page);
    await expect(card).toContainText(`Step 1 of ${TOFU_STEP_COUNT}`);

    // Step forward, then back, then forward again to the last step.
    await page.keyboard.press("ArrowRight");
    await expect(card).toContainText(`Step 2 of ${TOFU_STEP_COUNT}`);
    await page.keyboard.press("ArrowLeft");
    await expect(card).toContainText(`Step 1 of ${TOFU_STEP_COUNT}`);
    await page.keyboard.press("ArrowRight");
    await expect(card).toContainText(`Step 2 of ${TOFU_STEP_COUNT}`);

    for (let step = 2; step < TOFU_STEP_COUNT; step++) {
      await page.keyboard.press("ArrowRight");
      await expect(card).toContainText(`Step ${step + 1} of ${TOFU_STEP_COUNT}`);
    }

    // On the final step ArrowRight does nothing. Tab to the completion button and activate it.
    await tabTo(page, REPLACE_PLACEHOLDERS_LABEL);
    await page.keyboard.press("Enter");

    await expect(card).toHaveCount(0);
    await expect.poll(async () => (await readProgress(page)).completedTracks).toEqual(["tofu"]);
    await expect.poll(async () => (await readProgress(page)).activeTrack).toBeNull();
  });

  test("Agent basics shows the labelled Sample Jev advice card and completes by keyboard", async ({ page }) => {
    await page.goto("/assembly", { waitUntil: "domcontentloaded" });
    await page.waitForLoadState("networkidle");
    await expect(page.getByRole("button", { name: "Take the tour" })).toBeVisible();

    // Open the menu and move down to Agent basics with ArrowDown, then select with Enter.
    await tabTo(page, "Take the tour");
    await page.keyboard.press("Enter");
    await page.keyboard.press("ArrowDown");
    await page.keyboard.press("Enter");

    const card = tourCard(page);
    await expect(card).toContainText(`Step 1 of ${AGENT_STEP_COUNT}`);

    for (let step = 1; step <= AGENT_ASK_JEV_STEP_INDEX; step++) {
      await page.keyboard.press("ArrowRight");
      await expect(card).toContainText(`Step ${step + 1} of ${AGENT_STEP_COUNT}`);
    }

    // The agent-ask-jev step renders a Sample-badged advice card.
    const advice = page.getByTestId("tour-sample-jev-advice");
    await expect(advice).toBeVisible();
    await expect(advice.getByText("Sample", { exact: true })).toBeVisible();
    await expect(advice).toContainText("subagent");

    // Escape pauses the tour mid-track. The card closes and progress is kept.
    await page.keyboard.press("Escape");
    await expect(card).toHaveCount(0);
    await expect.poll(async () => (await readProgress(page)).paused).toBe(true);
    await expect.poll(async () => (await readProgress(page)).stepIndex).toBe(AGENT_ASK_JEV_STEP_INDEX);

    // Resume from the menu with the keyboard: the first item becomes Resume Agent basics tour.
    await tabTo(page, "Take the tour");
    await page.keyboard.press("Enter");
    await page.keyboard.press("Enter");
    await expect(card).toContainText(`Step ${AGENT_ASK_JEV_STEP_INDEX + 1} of ${AGENT_STEP_COUNT}`);

    for (let step = AGENT_ASK_JEV_STEP_INDEX + 1; step < AGENT_STEP_COUNT; step++) {
      await page.keyboard.press("ArrowRight");
      await expect(card).toContainText(`Step ${step + 1} of ${AGENT_STEP_COUNT}`);
    }

    await tabTo(page, REPLACE_PLACEHOLDERS_LABEL);
    await page.keyboard.press("Enter");

    await expect(card).toHaveCount(0);
    await expect.poll(async () => (await readProgress(page)).completedTracks).toEqual(["agent"]);
  });
});
