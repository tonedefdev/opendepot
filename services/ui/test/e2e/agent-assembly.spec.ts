import { test, expect } from "@playwright/test";

/**
 * Agent assembly on /assembly: switch the canvas to Agent mode, load a draft with delegates and a
 * bounded retry loop, ask Jev for advice, and export the ZIP. The Jev advise and export endpoints
 * are mocked at the Next.js route-handler boundary, so no OpenDepot server or Jev model is needed.
 */

const AGENT_STORAGE_KEY = "opendepot:assembly:agent:v1";
const ASSEMBLY_KIND_STORAGE_KEY = "opendepot:assembly:kind";
const TOUR_STORAGE_KEY = "opendepot:assembly:tour:v1";

const agentDraft = {
  nodes: [
    {
      id: "release-captain",
      kind: "agent",
      ref: { namespace: "acme", name: "release-captain", version: "1.0.0" },
      entry: true,
      label: "Plans the release",
    },
    {
      id: "security-reviewer",
      kind: "agent",
      ref: { namespace: "acme", name: "security-reviewer", version: "2.0.0" },
      label: "Reviews the release for security issues",
    },
    {
      id: "changelog-writer",
      kind: "agent",
      ref: { namespace: "acme", name: "changelog-writer", version: "1.0.0" },
      label: "Writes the changelog",
    },
  ],
  links: [
    {
      id: "delegate-review",
      from: "release-captain",
      to: "security-reviewer",
      type: "delegates",
      mode: "subagent",
      context: "summary",
    },
    {
      id: "retry-review",
      from: "security-reviewer",
      to: "changelog-writer",
      type: "retry",
      maxIterations: 3,
      until: "all review comments are resolved",
    },
  ],
  target: "copilot",
};

const adviseResponse = {
  model: "jev-test",
  fallback: false,
  advisories: [
    {
      linkId: "delegate-review",
      from: "release-captain",
      to: "security-reviewer",
      type: "delegates",
      source: "jev",
      mode: "subagent",
      context: "summary",
    },
    {
      linkId: "retry-review",
      from: "security-reviewer",
      to: "changelog-writer",
      type: "retry",
      source: "deterministic",
    },
  ],
  diagnostics: [],
};

test.beforeEach(async ({ page }) => {
  await page.addInitScript(
    ({ draftKey, draft, kindKey, tourKey }) => {
      localStorage.setItem(draftKey, JSON.stringify(draft));
      localStorage.setItem(kindKey, "agent");
      // Keep the first-visit tour prompt out of the way of the canvas.
      localStorage.setItem(
        tourKey,
        JSON.stringify({
          activeTrack: null,
          stepIndex: 0,
          paused: false,
          completedTracks: [],
          promptDismissed: true,
        }),
      );
    },
    {
      draftKey: AGENT_STORAGE_KEY,
      draft: agentDraft,
      kindKey: ASSEMBLY_KIND_STORAGE_KEY,
      tourKey: TOUR_STORAGE_KEY,
    },
  );
});

test.describe("agent assembly", () => {
  test("pans and zooms the Agent canvas", async ({ page }) => {
    await page.goto("/assembly", { waitUntil: "domcontentloaded" });
    const viewport = page.locator(".react-flow__viewport");
    await expect(page.getByTestId("agent-node-release-captain")).toBeVisible();

    const before = await viewport.getAttribute("style");
    await page.getByRole("button", { name: "zoom in" }).click();
    await expect.poll(() => viewport.getAttribute("style")).not.toBe(before);

    const zoomed = await viewport.getAttribute("style");
    const pane = await page.locator(".react-flow__pane").boundingBox();
    if (!pane) throw new Error("canvas pane is not rendered");
    await page.mouse.move(pane.x + pane.width - 40, pane.y + pane.height / 2);
    await page.mouse.down();
    await page.mouse.move(pane.x + pane.width - 240, pane.y + pane.height / 2 + 60, { steps: 10 });
    await page.mouse.up();
    await expect.poll(() => viewport.getAttribute("style")).not.toBe(zoomed);
  });

  test("links agents by dragging from a handle and edits the new link", async ({ page }) => {
    await page.addInitScript(
      ({ draftKey, draft }) => localStorage.setItem(draftKey, JSON.stringify({ ...draft, links: [] })),
      { draftKey: AGENT_STORAGE_KEY, draft: agentDraft },
    );
    await page.goto("/assembly", { waitUntil: "domcontentloaded" });

    const source = page.getByTestId("agent-node-release-captain").locator(".react-flow__handle-right");
    const target = page.getByTestId("agent-node-security-reviewer").locator(".react-flow__handle-left");
    await expect(source).toBeVisible();
    await source.dragTo(target);

    const editor = page.getByTestId("agent-link-editor");
    await expect(editor).toBeVisible();
    await expect(editor).toContainText("Delegates link");
    await editor.getByRole("button", { name: "handoff" }).click();
    await expect(page.getByTestId("agent-link-link-1")).toHaveText("handoff · task-only");
  });

  test("loads the Agent canvas with delegates and a bounded retry loop", async ({ page }) => {
    await page.goto("/assembly", { waitUntil: "domcontentloaded" });

    const agentToggle = page.getByRole("group", { name: "Canvas kind" }).getByRole("button", { name: "Agent" });
    await expect(agentToggle).toHaveAttribute("aria-pressed", "true");

    await expect(page.getByTestId("agent-link-delegate-review")).toBeVisible();
    await expect(page.getByTestId("agent-link-retry-review")).toBeVisible();

    await page.getByTestId("agent-link-retry-review").click();
    await expect(page.getByTestId("agent-link-iterations")).toHaveValue("3");
    await expect(page.getByTestId("agent-link-until")).toHaveValue("all review comments are resolved");
  });

  test("asks Jev for advice and exports the agent ZIP", async ({ page }) => {
    const advisePayloads: unknown[] = [];
    const exportPayloads: unknown[] = [];

    await page.route("**/api/assembly/agent/advise", async (route) => {
      advisePayloads.push(route.request().postDataJSON());
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(adviseResponse),
      });
    });

    await page.route("**/api/assembly/agent/export", async (route) => {
      exportPayloads.push(route.request().postDataJSON());
      await route.fulfill({
        status: 200,
        contentType: "application/zip",
        headers: { "Content-Disposition": 'attachment; filename="agent-assembly.zip"' },
        body: Buffer.from("PK\u0003\u0004mock-agent-assembly"),
      });
    });

    await page.goto("/assembly", { waitUntil: "domcontentloaded" });

    const askJev = page.getByTestId("agent-ask-jev");
    await expect(askJev).toBeEnabled();
    await askJev.click();

    const advisories = page.getByTestId("jev-advisories");
    await expect(advisories).toBeVisible();
    await expect(advisories).toContainText("subagent");
    await expect(advisories).toContainText("retry");

    expect(advisePayloads).toHaveLength(1);
    expect(advisePayloads[0]).toMatchObject({ graph: { nodes: expect.any(Array), links: expect.any(Array) } });

    await page.getByTestId("agent-export-open").click();
    const dialog = page.getByTestId("agent-export-dialog");
    await expect(dialog).toBeVisible();

    await dialog.getByRole("combobox", { name: "Harness" }).click();
    await page.getByRole("option", { name: "copilot", exact: true }).click();
    await expect(dialog.getByRole("combobox", { name: "Harness" })).toHaveText("copilot");

    const downloadPromise = page.waitForEvent("download");
    await dialog.getByTestId("agent-export-run").click();
    const download = await downloadPromise;

    expect(download.suggestedFilename()).toBe("agent-assembly.zip");
    expect(exportPayloads).toHaveLength(1);
    expect(exportPayloads[0]).toMatchObject({ graph: { nodes: expect.any(Array), links: expect.any(Array) } });
  });
});
