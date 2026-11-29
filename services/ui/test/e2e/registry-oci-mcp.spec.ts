import { test, expect, type Page } from "@playwright/test";

/**
 * Registry navigation and OCI artifact / MCP server detail pages.
 *
 * Sidebar links are rendered by the root layout, so they run everywhere. The OCI and MCP detail
 * checks read resources from the OpenDepot registry list and detail pages, which are server-rendered
 * from the OpenDepot server. Without an upstream (for example the CI `yarn start` job) those checks
 * skip with a reason rather than failing.
 */

const OCI_ARTIFACT_TYPE_SNIPPETS: Record<string, string> = {
  Helm: "helm pull oci://",
  Image: "docker pull",
  Generic: "oras pull",
};

async function collectDetailLinks(page: Page, kind: "ociartifact" | "mcpserver"): Promise<string[]> {
  await page.goto(`/?kind=${kind}`, { waitUntil: "domcontentloaded" });
  const pattern = new RegExp(`^/[^/]+/${kind}/[^/]+$`);
  const hrefs = await page.locator("a[href]").evaluateAll((anchors) =>
    anchors.map((anchor) => anchor.getAttribute("href") ?? ""),
  );
  return [...new Set(hrefs.filter((href) => pattern.test(href)))].slice(0, 10);
}

test.describe("registry sidebar navigation", () => {
  test("links to OCI artifacts, MCP servers, and Schematics", async ({ page }) => {
    await page.goto("/", { waitUntil: "domcontentloaded" });

    const ociLink = page.getByRole("link", { name: "OCI artifacts" }).first();
    const mcpLink = page.getByRole("link", { name: "MCP servers" }).first();
    const schematicsLink = page.getByRole("link", { name: "Schematics" }).first();

    await expect(ociLink).toHaveAttribute("href", "/?kind=ociartifact");
    await expect(mcpLink).toHaveAttribute("href", "/?kind=mcpserver");
    await expect(schematicsLink).toHaveAttribute("href", "/assembly/schematics");

    await ociLink.click();
    await expect(page).toHaveURL(/\/\?kind=ociartifact$/);

    await page.getByRole("link", { name: "MCP servers" }).first().click();
    await expect(page).toHaveURL(/\/\?kind=mcpserver$/);

    await page.getByRole("link", { name: "Schematics" }).first().click();
    await expect(page).toHaveURL(/\/assembly\/schematics$/);
  });
});

test.describe("OCI artifact detail pages", () => {
  test("renders artifact type chips and usage snippets for each artifact type present", async ({ page }) => {
    const hrefs = await collectDetailLinks(page, "ociartifact");
    test.skip(hrefs.length === 0, "No OCI artifacts are registered, or the OpenDepot upstream is unreachable");

    const seenTypes = new Set<string>();
    for (const href of hrefs) {
      await page.goto(href, { waitUntil: "domcontentloaded" });
      const chip = page.getByTestId("artifact-type-chip");
      await expect(chip).toBeVisible();
      const artifactType = (await chip.textContent())?.trim() ?? "";
      expect(Object.keys(OCI_ARTIFACT_TYPE_SNIPPETS)).toContain(artifactType);
      seenTypes.add(artifactType);

      await expect(page.locator("body")).toContainText(OCI_ARTIFACT_TYPE_SNIPPETS[artifactType]);
      await expect(page.getByTestId("signature-chip")).toBeVisible();
    }

    test.skip(seenTypes.size === 0, "No OCI artifact types were rendered");
  });
});

test.describe("MCP server detail pages", () => {
  test("renders source type, transport, runnable chips and the mcp_server HCL block", async ({ page }) => {
    const hrefs = await collectDetailLinks(page, "mcpserver");
    test.skip(hrefs.length === 0, "No MCP servers are registered, or the OpenDepot upstream is unreachable");

    await page.goto(hrefs[0], { waitUntil: "domcontentloaded" });

    await expect(page.getByText("Source type", { exact: true })).toBeVisible();
    await expect(page.getByText("Transport", { exact: true })).toBeVisible();
    await expect(page.getByText("Runnable", { exact: true })).toBeVisible();
    await expect(page.getByText("Jev risk", { exact: true })).toBeVisible();

    await expect(page.locator("body")).toContainText(/Runnable|Not runnable/);
    await expect(page.locator("body")).toContainText('mcp_server "');
  });
});
