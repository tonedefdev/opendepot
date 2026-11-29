import { NextRequest } from "next/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { getServerSessionToken } from "@/lib/session";
import { POST as advisePost } from "./advise/route";
import { POST as exportPost } from "./export/route";

vi.mock("@/lib/session", () => ({
  getServerSessionToken: vi.fn(),
}));

const body = JSON.stringify({ graph: { nodes: [], links: [], target: "copilot" } });

function request(path: string, headers: Record<string, string> = {}) {
  return new NextRequest(`http://localhost/api/assembly/agent/${path}`, {
    method: "POST",
    headers: { "Content-Type": "application/json", ...headers },
    body,
  });
}

beforeEach(() => {
  vi.mocked(getServerSessionToken).mockResolvedValue(undefined);
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

describe("agent advise proxy", () => {
  it("forwards the body to the server without a token when no session exists", async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ fallback: false, advisories: [], diagnostics: [] }), { status: 200 }),
    );
    vi.stubGlobal("fetch", fetchMock);

    const response = await advisePost(request("advise"));

    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringMatching(/\/opendepot\/ui\/v1\/assembly\/agent\/advise$/),
      expect.objectContaining({ method: "POST", body, cache: "no-store" }),
    );
    const init = fetchMock.mock.calls[0][1] as RequestInit;
    expect((init.headers as Record<string, string>).Authorization).toBeUndefined();
    expect(response.status).toBe(200);
    expect(response.headers.get("Cache-Control")).toBe("no-store");
    expect(await response.json()).toEqual({ fallback: false, advisories: [], diagnostics: [] });
  });

  it("adds a bearer token when the session has one", async () => {
    vi.mocked(getServerSessionToken).mockResolvedValue("tok-123");
    const fetchMock = vi.fn().mockResolvedValue(new Response("{}", { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);

    await advisePost(request("advise"));

    const init = fetchMock.mock.calls[0][1] as RequestInit;
    expect((init.headers as Record<string, string>).Authorization).toBe("Bearer tok-123");
  });

  it("passes through structured upstream errors", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ error: "invalid_graph", message: "bad" }), { status: 400 }),
      ),
    );

    const response = await advisePost(request("advise"));

    expect(response.status).toBe(400);
    expect(await response.json()).toEqual({ error: "invalid_graph", message: "bad" });
  });

  it("wraps a non-JSON upstream error body as upstream_error", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("gateway down", { status: 502 })));

    const response = await advisePost(request("advise"));

    expect(response.status).toBe(502);
    expect(await response.json()).toEqual({ error: "upstream_error", message: "gateway down" });
  });

  it("uses a default message when a non-JSON error body is empty", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("   ", { status: 503 })));

    const response = await advisePost(request("advise"));

    expect(await response.json()).toEqual({
      error: "upstream_error",
      message: "Agent advise failed with status 503.",
    });
  });
});

describe("agent export proxy", () => {
  it("streams the ZIP and its Content-Disposition header through", async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response("zip-bytes", {
        status: 200,
        headers: {
          "Content-Type": "application/zip",
          "Content-Disposition": 'attachment; filename="agent-assembly.zip"',
        },
      }),
    );
    vi.stubGlobal("fetch", fetchMock);

    const response = await exportPost(request("export", { Accept: "application/zip" }));

    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringMatching(/\/opendepot\/ui\/v1\/assembly\/agent\/export$/),
      expect.objectContaining({ method: "POST", body }),
    );
    expect(response.status).toBe(200);
    expect(response.headers.get("Content-Type")).toBe("application/zip");
    expect(response.headers.get("Content-Disposition")).toBe('attachment; filename="agent-assembly.zip"');
    expect(await response.text()).toBe("zip-bytes");
  });

  it("defaults the content type to application/zip when upstream omits it", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(new ArrayBuffer(3), { status: 200 })));

    const response = await exportPost(request("export"));

    expect(response.headers.get("Content-Type")).toBe("application/zip");
    expect(response.headers.get("Content-Disposition")).toBeNull();
  });

  it("returns 422 diagnostics as JSON", async () => {
    const diagnostics = [{ code: "entry_count", severity: "error", message: "need one entry" }];
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ error: "invalid_graph", message: "bad", diagnostics }), { status: 422 }),
      ),
    );

    const response = await exportPost(request("export"));

    expect(response.status).toBe(422);
    expect(await response.json()).toEqual({ error: "invalid_graph", message: "bad", diagnostics });
  });

  it("wraps a non-JSON export error as upstream_error", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("boom", { status: 500 })));

    const response = await exportPost(request("export"));

    expect(response.status).toBe(500);
    expect(await response.json()).toEqual({ error: "upstream_error", message: "boom" });
  });

  it("adds the session token to export requests", async () => {
    vi.mocked(getServerSessionToken).mockResolvedValue("tok-export");
    const fetchMock = vi.fn().mockResolvedValue(new Response("zip", { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);

    await exportPost(request("export"));

    const init = fetchMock.mock.calls[0][1] as RequestInit;
    expect((init.headers as Record<string, string>).Authorization).toBe("Bearer tok-export");
  });
});
