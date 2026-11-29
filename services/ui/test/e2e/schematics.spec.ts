import { test, expect, type Page } from "@playwright/test";

/**
 * Schematics catalog and detail pages under /assembly/schematics.
 *
 * The catalog and detail pages are server-rendered from the OpenDepot server, so they only render
 * when an upstream is reachable. Without one (for example the CI `yarn start` job) the catalog
 * shows an error alert and these tests skip with a clear reason. The browser-side BFF calls used
 * by export and import are mocked with page.route so the flows are deterministic when the catalog
 * is available.
 */

const CATALOG_TABLE = "Schematic catalog";

const bundleFixture = {
  apiVersion: "opendepot.defdev.io/v1alpha1",
  kind: "SchematicBundle",
  metadata: {
    name: "starter",
    displayName: "Starter",
    description: "Portable starter schematic",
    tags: ["starter"],
    exportedAt: "2026-01-01T00:00:00Z",
    exportedFrom: { host: "opendepot.example.test", namespace: "legacy", name: "starter" },
  },
  assemblyKind: "Tofu",
  schemaVersion: "opendepot.schematic.v1",
  document: { schemaVersion: "assembly.export.v1", nodes: [], links: [] },
  digest: "sha256:0000000000000000000000000000000000000000000000000000000000000000",
};

async function gotoCatalog(page: Page): Promise<boolean> {
  await page.goto("/assembly/schematics", { waitUntil: "domcontentloaded" });
  const table = page.getByRole("table", { name: CATALOG_TABLE });
  return table.isVisible({ timeout: 10_000 }).catch(() => false);
}

test.describe("schematics catalog", () => {
  test("filters the catalog by kind, tag, and namespace", async ({ page }) => {
    test.skip(!(await gotoCatalog(page)), "Schematics catalog needs a reachable OpenDepot upstream");

    const table = page.getByRole("table", { name: CATALOG_TABLE });
    const rows = table.locator("tbody tr");

    await page.getByRole("combobox", { name: "Kind" }).click();
    await page.getByRole("option", { name: "Agent", exact: true }).click();
    await expect(page.getByRole("combobox", { name: "Kind" })).toHaveText("Agent");

    // Every visible row must be an Agent, or the empty-state message must be shown.
    const agentRows = await rows.evaluateAll((trs) =>
      trs.map((tr) => tr.querySelectorAll("td")[1]?.textContent?.trim() ?? ""),
    );
    for (const kind of agentRows) {
      if (kind) expect(kind).toBe("Agent");
    }

    await page.getByRole("combobox", { name: "Kind" }).click();
    await page.getByRole("option", { name: "All kinds" }).click();

    await page.getByRole("combobox", { name: "Namespace" }).click();
    const nsOptions = page.getByRole("option");
    const nsCount = await nsOptions.count();
    test.skip(nsCount < 2, "Need at least one namespace besides 'All namespaces' to test namespace filtering");
    const targetNs = (await nsOptions.nth(1).textContent())?.trim() ?? "";
    await nsOptions.nth(1).click();

    const nsCells = await rows.evaluateAll((trs) =>
      trs.map((tr) => tr.querySelectorAll("td")[2]?.textContent?.trim() ?? ""),
    );
    for (const ns of nsCells) {
      if (ns) expect(ns).toBe(targetNs);
    }
  });

  test("shows the Builtin badge on built-in schematics", async ({ page }) => {
    test.skip(!(await gotoCatalog(page)), "Schematics catalog needs a reachable OpenDepot upstream");

    const builtinChips = page.getByRole("table", { name: CATALOG_TABLE }).getByText("Builtin", { exact: true });
    test.skip((await builtinChips.count()) === 0, "No built-in Schematics are installed in this cluster");
    await expect(builtinChips.first()).toBeVisible();
  });

  test("opens a Schematic detail page with reference state chips", async ({ page }) => {
    test.skip(!(await gotoCatalog(page)), "Schematics catalog needs a reachable OpenDepot upstream");

    const firstLink = page.getByRole("table", { name: CATALOG_TABLE }).locator("tbody a").first();
    test.skip((await firstLink.count()) === 0, "No Schematics exist in this cluster");
    await firstLink.click();

    await expect(page).toHaveURL(/\/assembly\/schematics\/[^/]+\/[^/]+$/);
    const references = page.getByRole("table", { name: "Schematic references" });
    await expect(references).toBeVisible();

    const stateChips = references.locator("tbody .MuiChip-root");
    test.skip((await stateChips.count()) === 0, "The Schematic has no references to show state chips for");
    const validStates = ["Available", "Missing", "Yanked", "Blocked", "Hidden", "Placeholder"];
    const labels = await stateChips.allTextContents();
    for (const label of labels) {
      expect(validStates).toContain(label.trim());
    }
  });
});

test.describe("schematic bundle export and import", () => {
  test("downloads a Schematic bundle from the catalog", async ({ page }) => {
    test.skip(!(await gotoCatalog(page)), "Schematics catalog needs a reachable OpenDepot upstream");

    const firstRowExport = page
      .getByRole("table", { name: CATALOG_TABLE })
      .locator("tbody tr")
      .first()
      .getByRole("button", { name: "Export" });
    test.skip((await firstRowExport.count()) === 0, "No Schematics exist in this cluster");

    let exportRequested = false;
    await page.route("**/api/schematics/*/*/export", async (route) => {
      exportRequested = true;
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        headers: { "Content-Disposition": 'attachment; filename="starter.schematic.json"' },
        body: JSON.stringify(bundleFixture),
      });
    });

    await firstRowExport.click();
    const downloadPromise = page.waitForEvent("download");
    await page.getByRole("button", { name: "Download bundle" }).click();
    const download = await downloadPromise;

    expect(exportRequested).toBe(true);
    expect(download.suggestedFilename()).toBe("starter.schematic.json");
  });

  test("imports a bundle and resubmits with a namespace remap after remap_required", async ({ page }) => {
    test.skip(!(await gotoCatalog(page)), "Schematics catalog needs a reachable OpenDepot upstream");

    await page.getByRole("button", { name: "Import bundle" }).click();
    const dialog = page.getByRole("dialog", { name: "Import Schematic bundle" });
    await expect(dialog).toBeVisible();

    await dialog.locator('input[type="file"]').setInputFiles({
      name: "starter.schematic.json",
      mimeType: "application/json",
      buffer: Buffer.from(JSON.stringify(bundleFixture)),
    });
    await expect(dialog).toContainText("starter.schematic.json");

    const importButton = dialog.getByRole("button", { name: "Import to cluster" });
    test.skip((await importButton.count()) === 0, "The current identity cannot write Schematics on this cluster");

    const importBodies: Array<{ namespaceRemap?: Record<string, string> }> = [];
    await page.route("**/api/schematics/*/import", async (route) => {
      const body = route.request().postDataJSON() as { namespaceRemap?: Record<string, string> };
      importBodies.push(body);
      if (!body.namespaceRemap) {
        await route.fulfill({
          status: 422,
          contentType: "application/json",
          body: JSON.stringify({
            code: "remap_required",
            message: "Bundle references namespaces that are not in your binding",
            candidates: { namespaces: ["legacy"], references: [] },
          }),
        });
        return;
      }
      await route.fulfill({
        status: 201,
        contentType: "application/json",
        body: JSON.stringify({
          apiVersion: "opendepot.defdev.io/v1alpha1",
          kind: "Schematic",
          metadata: { name: "starter", namespace: "imported" },
          spec: { ...bundleFixture, assemblyKind: "Tofu", displayName: "Starter", schemaVersion: "opendepot.schematic.v1" },
        }),
      });
    });

    await importButton.click();
    await expect(dialog).toContainText("namespaces that are not in your binding");

    const withMapping = dialog.getByRole("button", { name: "Import with mapping" });
    await expect(withMapping).toBeDisabled();

    await dialog.getByRole("combobox", { name: "Map “legacy” to" }).click();
    await page.getByRole("option").first().click();
    await expect(withMapping).toBeEnabled();
    await withMapping.click();

    await expect(dialog).toBeHidden();
    expect(importBodies).toHaveLength(2);
    expect(importBodies[0].namespaceRemap).toBeUndefined();
    expect(importBodies[1].namespaceRemap).toEqual({ legacy: expect.any(String) });
  });
});
