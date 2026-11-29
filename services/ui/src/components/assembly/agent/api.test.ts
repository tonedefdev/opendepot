import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { adviseAgentAssembly, exportAgentAssembly } from "./api";
import { EMPTY_AGENT_DOCUMENT } from "./types";

const doc = { ...EMPTY_AGENT_DOCUMENT, target: "claude" as const };

afterEach(() => {
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

describe("adviseAgentAssembly", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("posts the graph to the BFF advise route and returns the advice", async () => {
    const payload = { fallback: false, advisories: [], diagnostics: [] };
    const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify(payload), { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);

    const result = await adviseAgentAssembly(doc);

    expect(fetchMock).toHaveBeenCalledWith(
      "/api/assembly/agent/advise",
      expect.objectContaining({ method: "POST", body: JSON.stringify({ graph: doc }) }),
    );
    expect(result).toEqual({ data: payload });
  });

  it("resolves a network failure to jev_unavailable", async () => {
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new TypeError("offline")));

    const result = await adviseAgentAssembly(doc);

    expect(result).toEqual({
      error: {
        error: "jev_unavailable",
        message: "Jev is unavailable right now. Choose the mode yourself.",
      },
    });
  });

  it("returns the structured error from a non-ok response", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(new Response(JSON.stringify({ error: "jev_unavailable", message: "down" }), { status: 503 })),
    );

    expect(await adviseAgentAssembly(doc)).toEqual({ error: { error: "jev_unavailable", message: "down" } });
  });
});

describe("exportAgentAssembly", () => {
  it("returns the ZIP blob and the filename from Content-Disposition", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        new Response("zip-bytes", {
          status: 200,
          headers: { "Content-Disposition": 'attachment; filename="custom.zip"' },
        }),
      ),
    );

    const result = await exportAgentAssembly(doc);

    expect("blob" in result).toBe(true);
    if ("blob" in result) {
      expect(result.filename).toBe("custom.zip");
      expect(await result.blob.text()).toBe("zip-bytes");
    }
  });

  it("falls back to agent-assembly.zip when no filename is provided", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("zip", { status: 200 })));

    const result = await exportAgentAssembly(doc);

    expect("blob" in result && result.filename).toBe("agent-assembly.zip");
  });

  it("returns a 422 diagnostics response as an error", async () => {
    const diagnostics = [{ code: "placeholder_not_exportable", severity: "error", message: "replace it" }];
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ error: "invalid_graph", message: "bad", diagnostics }), { status: 422 }),
      ),
    );

    const result = await exportAgentAssembly(doc);

    expect(result).toEqual({ error: { error: "invalid_graph", message: "bad", diagnostics } });
  });

  it("wraps a non-JSON error body as upstream_error with its text", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("server exploded", { status: 500 })));

    expect(await exportAgentAssembly(doc)).toEqual({
      error: { error: "upstream_error", message: "server exploded" },
    });
  });

  it("uses a status message when a non-JSON error body is blank", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("  ", { status: 502 })));

    expect(await exportAgentAssembly(doc)).toEqual({
      error: { error: "upstream_error", message: "Request failed with status 502." },
    });
  });

  it("uses a status message when a JSON error body lacks string fields", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(JSON.stringify({ diagnostics: "nope" }), { status: 400 })));

    expect(await exportAgentAssembly(doc)).toEqual({
      error: { error: "upstream_error", message: "Request failed with status 400." },
    });
  });

  it("reports a network failure as network_error", async () => {
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new TypeError("offline")));

    const result = await exportAgentAssembly(doc);

    expect("error" in result && result.error.error).toBe("network_error");
  });
});
