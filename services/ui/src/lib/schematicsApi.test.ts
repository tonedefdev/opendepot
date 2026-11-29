import { afterEach, describe, expect, it, vi } from "vitest";
import {
  buildListQuery,
  createSchematic,
  deleteSchematic,
  describeSchematicError,
  duplicateSchematic,
  exportSchematicBundle,
  getSchematic,
  getSchematicPermissions,
  importSchematicBundle,
  isBuiltinSchematic,
  listSchematics,
  READ_ONLY_PERMISSIONS,
  SCHEMATIC_BUILTIN_LABEL,
  SchematicsApiError,
  SCHEMATICS_BROWSER_BASE,
  type Schematic,
  type SchematicBundle,
  updateSchematic,
} from "./schematicsApi";

const schematic: Schematic = {
  apiVersion: "opendepot.defdev.io/v1alpha1",
  kind: "Schematic",
  metadata: { name: "starter", namespace: "acme", resourceVersion: "7" },
  spec: {
    assemblyKind: "Tofu",
    schemaVersion: "opendepot.schematic.v1",
    displayName: "Starter",
    document: { schemaVersion: "assembly.export.v1" },
  },
  status: { valid: true, references: [], diagnostics: [] },
};

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function fetchMock(response: Response) {
  const mock = vi.fn().mockImplementation(() => Promise.resolve(response.clone()));
  vi.stubGlobal("fetch", mock);
  return mock;
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

describe("buildListQuery", () => {
  it("returns an empty string when no filters are set", () => {
    expect(buildListQuery({})).toBe("");
  });

  it("encodes every provided filter", () => {
    expect(buildListQuery({ kind: "Agent", tag: "net work", namespace: "acme" })).toBe(
      "?kind=Agent&tag=net+work&namespace=acme",
    );
  });
});

describe("schematicsApi", () => {
  it("lists schematics against the browser base by default", async () => {
    const mock = fetchMock(jsonResponse({ items: [schematic] }));

    const items = await listSchematics({ kind: "Tofu" });

    expect(items).toEqual([schematic]);
    expect(mock).toHaveBeenCalledWith(
      `${SCHEMATICS_BROWSER_BASE}?kind=Tofu`,
      expect.objectContaining({ method: "GET", cache: "no-store" }),
    );
  });

  it("sends the bearer token only through the explicit options", async () => {
    const mock = fetchMock(jsonResponse({ canWrite: true, writableNamespaces: ["acme"] }));

    const permissions = await getSchematicPermissions({ token: "tok", base: "http://server/v1/schematics/" });

    expect(permissions.canWrite).toBe(true);
    const [url, init] = mock.mock.calls[0];
    expect(url).toBe("http://server/v1/schematics/permissions");
    expect((init as RequestInit).headers).toEqual({ Accept: "application/json", Authorization: "Bearer tok" });
  });

  it("encodes namespace and name path segments when fetching one schematic", async () => {
    const mock = fetchMock(jsonResponse(schematic));

    await getSchematic("acme team", "a/b", { base: "/api/schematics" });

    expect(mock.mock.calls[0][0]).toBe("/api/schematics/acme%20team/a%2Fb");
  });

  it("exports the raw bundle as a blob with the server-suggested filename", async () => {
    const bundle: SchematicBundle = {
      apiVersion: "opendepot.defdev.io/v1alpha1",
      kind: "SchematicBundle",
      metadata: {
        name: "starter",
        displayName: "Starter",
        exportedAt: "2026-01-01T00:00:00Z",
        exportedFrom: { host: "h", namespace: "acme", name: "starter" },
      },
      assemblyKind: "Tofu",
      schemaVersion: "opendepot.schematic.v1",
      document: {},
      digest: "sha256:abc",
    };
    fetchMock(
      new Response(JSON.stringify(bundle), {
        status: 200,
        headers: { "Content-Disposition": 'attachment; filename="starter.schematic.json"' },
      }),
    );

    const result = await exportSchematicBundle("acme", "starter", { token: "t" });

    expect(result.filename).toBe("starter.schematic.json");
    expect(await result.blob.text()).toBe(JSON.stringify(bundle));
  });

  it("falls back to a derived filename when the server omits Content-Disposition", async () => {
    fetchMock(new Response("{}", { status: 200 }));

    const result = await exportSchematicBundle("acme", "starter");

    expect(result.filename).toBe("starter.schematic.json");
  });

  it("posts create, update, and duplicate payloads as JSON", async () => {
    const mock = fetchMock(jsonResponse(schematic, 201));

    await createSchematic("acme", { metadata: { name: "starter", namespace: "acme" }, spec: schematic.spec });
    await updateSchematic("acme", "starter", { ...schematic, metadata: { ...schematic.metadata } });
    await duplicateSchematic("acme", "starter", { targetNamespace: "other", name: "copy" });

    const calls = mock.mock.calls;
    expect(calls[0][0]).toBe(`${SCHEMATICS_BROWSER_BASE}/acme`);
    expect((calls[0][1] as RequestInit).method).toBe("POST");
    expect((calls[1][1] as RequestInit).method).toBe("PUT");
    expect(calls[1][0]).toBe(`${SCHEMATICS_BROWSER_BASE}/acme/starter`);
    expect(calls[2][0]).toBe(`${SCHEMATICS_BROWSER_BASE}/acme/starter/duplicate`);
    expect((calls[2][1] as RequestInit).body).toBe(JSON.stringify({ targetNamespace: "other", name: "copy" }));
    expect((calls[2][1] as RequestInit).headers).toMatchObject({ "Content-Type": "application/json" });
  });

  it("imports a bundle with an optional namespace remap", async () => {
    const mock = fetchMock(jsonResponse(schematic, 201));
    const bundle = { metadata: { name: "starter" } } as unknown as SchematicBundle;

    await importSchematicBundle("acme", { bundle, namespaceRemap: { old: "acme" } }, { token: "t" });

    expect(mock.mock.calls[0][0]).toBe(`${SCHEMATICS_BROWSER_BASE}/acme/import`);
    expect((mock.mock.calls[0][1] as RequestInit).body).toBe(
      JSON.stringify({ bundle, namespaceRemap: { old: "acme" } }),
    );
  });

  it("deletes a schematic and resolves on 204", async () => {
    const mock = fetchMock(new Response(null, { status: 204 }));

    await expect(deleteSchematic("acme", "starter", { token: "t" })).resolves.toBeUndefined();
    expect((mock.mock.calls[0][1] as RequestInit).method).toBe("DELETE");
  });

  it("throws a SchematicsApiError carrying the structured server body", async () => {
    fetchMock(jsonResponse({ code: "builtin_readonly", message: "built-in" }, 403));

    const error = await deleteSchematic("acme", "starter").catch((err: unknown) => err);

    expect(error).toBeInstanceOf(SchematicsApiError);
    expect((error as SchematicsApiError).status).toBe(403);
    expect((error as SchematicsApiError).body.code).toBe("builtin_readonly");
  });

  it("falls back to a generic error body for non-JSON failures", async () => {
    fetchMock(new Response("boom", { status: 500, statusText: "Server Error" }));

    const error = (await getSchematic("acme", "x").catch((err: unknown) => err)) as SchematicsApiError;

    expect(error.body).toEqual({ code: "unknown_error", message: "Server Error" });
  });

  it("uses a default message when the failure has no status text or JSON body", async () => {
    fetchMock(new Response("boom", { status: 500 }));

    const error = (await getSchematic("acme", "x").catch((err: unknown) => err)) as SchematicsApiError;

    expect(error.body.message).toBe("Request failed");
  });

  it("ignores JSON error bodies without a code field", async () => {
    fetchMock(jsonResponse({ detail: "nope" }, 400));

    const error = (await getSchematic("acme", "x").catch((err: unknown) => err)) as SchematicsApiError;

    expect(error.body.code).toBe("unknown_error");
  });
});

describe("isBuiltinSchematic", () => {
  it("detects the built-in label", () => {
    const builtin: Schematic = {
      ...schematic,
      metadata: { ...schematic.metadata, labels: { [SCHEMATIC_BUILTIN_LABEL]: "true" } },
    };

    expect(isBuiltinSchematic(builtin)).toBe(true);
    expect(isBuiltinSchematic(schematic)).toBe(false);
  });
});

describe("describeSchematicError", () => {
  it("prefers the server message, then the code, then a generic fallback", () => {
    expect(describeSchematicError(new SchematicsApiError(403, { code: "x", message: "denied" }))).toBe("denied");
    expect(describeSchematicError(new SchematicsApiError(403, { code: "x" }))).toBe("x");
    expect(describeSchematicError(new Error("network"))).toBe("network");
    expect(describeSchematicError("oops")).toBe("Request failed");
  });
});

describe("READ_ONLY_PERMISSIONS", () => {
  it("fails closed", () => {
    expect(READ_ONLY_PERMISSIONS.canWrite).toBe(false);
    expect(READ_ONLY_PERMISSIONS.writableNamespaces).toEqual([]);
  });
});
