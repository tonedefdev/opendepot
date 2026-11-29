import { NextRequest } from "next/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { getServerSessionToken } from "@/lib/session";
import { GET as listGET } from "./route";
import { GET as permissionsGET } from "./permissions/route";
import { POST as createPOST } from "./[namespace]/route";
import { POST as importPOST } from "./[namespace]/import/route";
import { GET as detailGET, PUT as detailPUT, DELETE as detailDELETE } from "./[namespace]/[name]/route";
import { GET as exportGET } from "./[namespace]/[name]/export/route";
import { POST as duplicatePOST } from "./[namespace]/[name]/duplicate/route";

vi.mock("@/lib/session", () => ({
  getServerSessionToken: vi.fn(),
}));

const params = (namespace: string, name?: string) =>
  ({ params: Promise.resolve(name === undefined ? { namespace } : { namespace, name }) }) as {
    params: Promise<{ namespace: string; name: string }>;
  };

function request(url: string, init?: { method?: string; body?: string }) {
  return new NextRequest(`http://localhost${url}`, {
    method: init?.method ?? "GET",
    headers: init?.body ? { "Content-Type": "application/json" } : undefined,
    body: init?.body,
  });
}

function upstream(body: BodyInit | null, status = 200, headers: Record<string, string> = {}) {
  const mock = vi.fn().mockImplementation(() => Promise.resolve(new Response(body, { status, headers })));
  vi.stubGlobal("fetch", mock);
  return mock;
}

beforeEach(() => {
  vi.mocked(getServerSessionToken).mockResolvedValue("session-token");
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

describe("schematics BFF proxy routes", () => {
  it("forwards the list query string and session token upstream", async () => {
    const mock = upstream(JSON.stringify({ items: [] }), 200, { "Content-Type": "application/json" });

    const response = await listGET(request("/api/schematics?kind=Tofu&tag=net"));

    expect(response.status).toBe(200);
    expect(await response.json()).toEqual({ items: [] });
    const [url, init] = mock.mock.calls[0];
    expect(String(url)).toMatch(/\/opendepot\/ui\/v1\/schematics\?kind=Tofu&tag=net$/);
    expect((init as RequestInit).method).toBe("GET");
    expect((init as RequestInit).headers).toMatchObject({ Authorization: "Bearer session-token" });
  });

  it("omits the Authorization header when there is no session token", async () => {
    vi.mocked(getServerSessionToken).mockResolvedValue(undefined);
    const mock = upstream("{}", 200, { "Content-Type": "application/json" });

    await permissionsGET();

    const headers = (mock.mock.calls[0][1] as RequestInit).headers as Record<string, string>;
    expect(headers.Authorization).toBeUndefined();
  });

  it("proxies permissions", async () => {
    const mock = upstream(JSON.stringify({ canWrite: true }), 200, { "Content-Type": "application/json" });

    const response = await permissionsGET();

    expect(await response.json()).toEqual({ canWrite: true });
    expect(String(mock.mock.calls[0][0])).toMatch(/\/schematics\/permissions$/);
  });

  it("forwards create bodies as POST", async () => {
    const body = JSON.stringify({ metadata: { name: "starter" } });
    const mock = upstream(JSON.stringify({ metadata: { name: "starter" } }), 201, {
      "Content-Type": "application/json",
    });

    const response = await createPOST(request("/api/schematics/acme", { method: "POST", body }), params("acme"));

    expect(response.status).toBe(201);
    const [url, init] = mock.mock.calls[0];
    expect(String(url)).toMatch(/\/schematics\/acme$/);
    expect((init as RequestInit).method).toBe("POST");
    expect((init as RequestInit).body).toBe(body);
  });

  it("forwards import bodies with the remap payload", async () => {
    const body = JSON.stringify({ bundle: {}, namespaceRemap: { old: "acme" } });
    const mock = upstream(
      JSON.stringify({ code: "remap_required", candidates: { namespaces: ["old"], references: [] } }),
      422,
      { "Content-Type": "application/json" },
    );

    const response = await importPOST(request("/api/schematics/acme/import", { method: "POST", body }), params("acme"));

    expect(response.status).toBe(422);
    expect(await response.json()).toMatchObject({ code: "remap_required" });
    expect(String(mock.mock.calls[0][0])).toMatch(/\/schematics\/acme\/import$/);
    expect((mock.mock.calls[0][1] as RequestInit).body).toBe(body);
  });

  it("proxies detail GET, PUT, and DELETE with encoded names", async () => {
    const mock = upstream(JSON.stringify({ metadata: { name: "starter" } }), 200, {
      "Content-Type": "application/json",
    });
    await detailGET(request("/api/schematics/acme/starter"), params("acme", "starter"));
    expect(String(mock.mock.calls[0][0])).toMatch(/\/schematics\/acme\/starter$/);

    const putBody = JSON.stringify({ metadata: { name: "starter", resourceVersion: "3" } });
    await detailPUT(request("/api/schematics/acme/starter", { method: "PUT", body: putBody }), params("acme", "starter"));
    expect((mock.mock.calls[1][1] as RequestInit).method).toBe("PUT");
    expect((mock.mock.calls[1][1] as RequestInit).body).toBe(putBody);

    mock.mockResolvedValueOnce(new Response(null, { status: 204 }));
    const deleted = await detailDELETE(request("/api/schematics/acme/starter"), params("acme", "starter"));
    expect(deleted.status).toBe(204);
    expect(await deleted.text()).toBe("");
    expect((mock.mock.calls[2][1] as RequestInit).method).toBe("DELETE");
  });

  it("passes the raw bundle and Content-Disposition through the export route", async () => {
    upstream('{"kind":"SchematicBundle"}', 200, {
      "Content-Type": "application/vnd.opendepot.schematic.v1+json",
      "Content-Disposition": 'attachment; filename="starter.schematic.json"',
    });

    const response = await exportGET(request("/api/schematics/acme/starter/export"), params("acme", "starter"));

    expect(response.headers.get("Content-Type")).toBe("application/vnd.opendepot.schematic.v1+json");
    expect(response.headers.get("Content-Disposition")).toBe('attachment; filename="starter.schematic.json"');
    expect(await response.text()).toBe('{"kind":"SchematicBundle"}');
  });

  it("forwards duplicate payloads to the duplicate endpoint", async () => {
    const body = JSON.stringify({ targetNamespace: "other" });
    const mock = upstream("{}", 201, { "Content-Type": "application/json" });

    const response = await duplicatePOST(
      request("/api/schematics/acme/starter/duplicate", { method: "POST", body }),
      params("acme", "starter"),
    );

    expect(response.status).toBe(201);
    expect(String(mock.mock.calls[0][0])).toMatch(/\/schematics\/acme\/starter\/duplicate$/);
    expect((mock.mock.calls[0][1] as RequestInit).body).toBe(body);
  });

  it("defaults the content type and returns a 502 JSON body when upstream is unreachable", async () => {
    upstream(null, 200);
    const okResponse = await permissionsGET();
    expect(okResponse.headers.get("Content-Type")).toBe("application/json");

    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new Error("connect ECONNREFUSED")));
    const failed = await listGET(request("/api/schematics"));

    expect(failed.status).toBe(502);
    expect(await failed.json()).toEqual({ code: "upstream_unavailable", message: "Schematic server is unavailable" });
  });

  it("uses a generic message when the network failure is not an Error", async () => {
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue("offline"));

    const failed = await permissionsGET();

    expect(failed.status).toBe(502);
    expect(await failed.json()).toEqual({ code: "upstream_unavailable", message: "Schematic server is unavailable" });
  });
});
