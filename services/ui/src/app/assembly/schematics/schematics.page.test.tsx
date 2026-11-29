// @vitest-environment jsdom

import * as React from "react";
import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import {
  READ_ONLY_PERMISSIONS,
  SchematicsApiError,
  type Schematic,
  type SchematicPermissions,
} from "@/lib/schematicsApi";

const notFoundMock = vi.hoisted(() =>
  vi.fn(() => {
    throw new Error("NEXT_NOT_FOUND");
  }),
);

vi.mock("next/navigation", () => ({
  notFound: notFoundMock,
  useRouter: () => ({ push: vi.fn(), refresh: vi.fn() }),
}));

vi.mock("@/components/PageHeader", () => ({
  default: ({ title }: { title: string }) => <h1>{title}</h1>,
}));

vi.mock("@/lib/session", () => ({
  getServerSessionToken: vi.fn(async () => "test-token"),
}));

const apiMocks = vi.hoisted(() => ({
  listSchematics: vi.fn(),
  getSchematic: vi.fn(),
  getSchematicPermissions: vi.fn(),
}));

vi.mock("@/lib/schematicsApi", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/schematicsApi")>();
  return { ...actual, ...apiMocks };
});

import SchematicsCatalogPage from "./page";
import SchematicDetailPage from "./[namespace]/[name]/page";

const WRITABLE: SchematicPermissions = {
  canWrite: true,
  writableNamespaces: ["acme"],
  reason: "disabled",
};

const SAMPLE: Schematic = {
  apiVersion: "opendepot.defdev.io/v1alpha1",
  kind: "Schematic",
  metadata: { name: "starter", namespace: "acme", resourceVersion: "1" },
  spec: {
    assemblyKind: "Agent",
    displayName: "Starter stack",
    description: "A starter",
    tags: ["starter"],
    document: { schemaVersion: "assembly.export.v1" },
  },
  status: { valid: true, references: [] },
} as unknown as Schematic;

describe("SchematicsCatalogPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("renders the catalog with listed schematics and permissions", async () => {
    apiMocks.listSchematics.mockResolvedValue([SAMPLE]);
    apiMocks.getSchematicPermissions.mockResolvedValue(WRITABLE);

    const ui = await SchematicsCatalogPage();
    render(ui);

    expect(apiMocks.listSchematics).toHaveBeenCalledWith(
      {},
      expect.objectContaining({ token: "test-token" }),
    );
    expect(screen.getByText("Starter stack")).toBeTruthy();
  });

  it("falls back to read-only permissions when the permissions call fails", async () => {
    apiMocks.listSchematics.mockResolvedValue([SAMPLE]);
    apiMocks.getSchematicPermissions.mockRejectedValue(new Error("boom"));

    const ui = await SchematicsCatalogPage();
    render(ui);

    expect(screen.getByText("Starter stack")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /^Delete$/ })).toBeNull();
    expect(READ_ONLY_PERMISSIONS.canWrite).toBe(false);
  });

  it("shows an error alert when the list call fails", async () => {
    apiMocks.listSchematics.mockRejectedValue(
      new SchematicsApiError(500, { code: "server_error", message: "nope" }),
    );
    apiMocks.getSchematicPermissions.mockResolvedValue(WRITABLE);

    const ui = await SchematicsCatalogPage();
    render(ui);

    expect(screen.getByText(/Unable to load Schematics/)).toBeTruthy();
  });
});

describe("SchematicDetailPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("renders the detail view for a schematic", async () => {
    apiMocks.getSchematic.mockResolvedValue(SAMPLE);
    apiMocks.getSchematicPermissions.mockResolvedValue(WRITABLE);

    const ui = await SchematicDetailPage({
      params: Promise.resolve({ namespace: "acme", name: "starter" }),
    });
    render(ui);

    expect(apiMocks.getSchematic).toHaveBeenCalledWith(
      "acme",
      "starter",
      expect.objectContaining({ token: "test-token" }),
    );
    expect(screen.getByText("Schematic")).toBeTruthy();
  });

  it("calls notFound when the schematic does not exist", async () => {
    apiMocks.getSchematic.mockRejectedValue(
      new SchematicsApiError(404, { code: "not_found", message: "missing" }),
    );
    apiMocks.getSchematicPermissions.mockResolvedValue(WRITABLE);

    await expect(
      SchematicDetailPage({ params: Promise.resolve({ namespace: "acme", name: "gone" }) }),
    ).rejects.toThrow("NEXT_NOT_FOUND");
    expect(notFoundMock).toHaveBeenCalled();
  });

  it("shows an error alert for other failures", async () => {
    apiMocks.getSchematic.mockRejectedValue(
      new SchematicsApiError(500, { code: "server_error", message: "boom" }),
    );
    apiMocks.getSchematicPermissions.mockResolvedValue(WRITABLE);

    const ui = await SchematicDetailPage({
      params: Promise.resolve({ namespace: "acme", name: "starter" }),
    });
    render(ui);

    expect(screen.getByText(/Unable to load Schematic/)).toBeTruthy();
  });
});
