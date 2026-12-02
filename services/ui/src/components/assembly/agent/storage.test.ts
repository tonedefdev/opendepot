// @vitest-environment jsdom

import { afterEach, beforeEach, describe, expect, it } from "vitest";
import {
  AGENT_STORAGE_KEY,
  ASSEMBLY_KIND_STORAGE_KEY,
  isAssemblyCanvasKind,
  loadAgentDocument,
  loadAgentLayout,
  loadAssemblyKind,
  parseAgentDocument,
  parseAgentLayout,
  saveAgentDocument,
  saveAssemblyKind,
} from "./storage";
import { EMPTY_AGENT_DOCUMENT, type AgentDocument } from "./types";

describe("parseAgentDocument", () => {
  it("returns the empty document when nothing is stored", () => {
    expect(parseAgentDocument(null)).toEqual(EMPTY_AGENT_DOCUMENT);
  });

  it("returns the empty document for invalid JSON", () => {
    expect(parseAgentDocument("{not json")).toEqual(EMPTY_AGENT_DOCUMENT);
  });

  it("returns the empty document when nodes or links are not arrays", () => {
    expect(parseAgentDocument("null")).toEqual(EMPTY_AGENT_DOCUMENT);
    expect(parseAgentDocument("[]")).toEqual(EMPTY_AGENT_DOCUMENT);
    expect(parseAgentDocument(JSON.stringify({ nodes: {}, links: [] }))).toEqual(EMPTY_AGENT_DOCUMENT);
  });

  it("restores nodes, links, and a valid export target", () => {
    const stored = {
      nodes: [{ id: "agent-1", kind: "agent", ref: { namespace: "a", name: "b", version: "1.0.0" }, entry: true }],
      links: [],
      target: "claude",
      tutorial: true,
    };
    const doc = parseAgentDocument(JSON.stringify(stored));
    expect(doc.nodes).toEqual(stored.nodes);
    expect(doc.links).toEqual([]);
    expect(doc.target).toBe("claude");
    expect(doc.tutorial).toBe(true);
  });

  it("falls back to copilot for an unknown target and false for a missing tutorial flag", () => {
    const doc = parseAgentDocument(JSON.stringify({ nodes: [], links: [], target: "nope" }));
    expect(doc.target).toBe("copilot");
    expect(doc.tutorial).toBe(false);
  });
});

// Node ships an experimental localStorage that shadows jsdom's, so the test supplies its own.
function stubStorage() {
  const store = new Map<string, string>();
  Object.defineProperty(window, "localStorage", {
    configurable: true,
    value: {
      getItem: (key: string) => store.get(key) ?? null,
      setItem: (key: string, value: string) => void store.set(key, value),
      removeItem: (key: string) => void store.delete(key),
      clear: () => store.clear(),
    },
  });
}

describe("agent canvas persistence", () => {
  beforeEach(() => {
    stubStorage();
  });

  afterEach(() => {
    window.localStorage.clear();
  });

  it("round-trips an agent document through its own storage key", () => {
    const doc: AgentDocument = { ...EMPTY_AGENT_DOCUMENT, target: "agents-md" };
    saveAgentDocument(doc);
    expect(localStorage.getItem(AGENT_STORAGE_KEY)).not.toBeNull();
    expect(loadAgentDocument()).toEqual({ ...doc, tutorial: false });
  });

  it("returns the empty document when no draft exists", () => {
    expect(loadAgentDocument()).toEqual(EMPTY_AGENT_DOCUMENT);
  });

  it("defaults the canvas kind to tofu and persists the chosen kind", () => {
    expect(loadAssemblyKind()).toBe("tofu");
    saveAssemblyKind("agent");
    expect(localStorage.getItem(ASSEMBLY_KIND_STORAGE_KEY)).toBe("agent");
    expect(loadAssemblyKind()).toBe("agent");
  });

  it("ignores an unknown stored kind", () => {
    localStorage.setItem(ASSEMBLY_KIND_STORAGE_KEY, "schematic");
    expect(loadAssemblyKind()).toBe("tofu");
  });

  it("keeps the agent draft separate from the Tofu draft", () => {
    localStorage.setItem("opendepot:assembly:v3", JSON.stringify({ tofu: true }));
    saveAgentDocument({ ...EMPTY_AGENT_DOCUMENT, target: "claude" });
    expect(localStorage.getItem("opendepot:assembly:v3")).toBe(JSON.stringify({ tofu: true }));
  });

  it("stores canvas positions beside the draft without adding them to the document", () => {
    const doc: AgentDocument = {
      ...EMPTY_AGENT_DOCUMENT,
      nodes: [{ id: "agent-1", kind: "agent", ref: { namespace: "a", name: "b", version: "1.0.0" }, entry: true }],
    };
    saveAgentDocument(doc, { "agent-1": { x: 10, y: 20 } });
    expect(loadAgentLayout()).toEqual({ "agent-1": { x: 10, y: 20 } });
    expect(loadAgentDocument()).not.toHaveProperty("layout");
    expect(loadAgentDocument().nodes[0]).not.toHaveProperty("position");
  });

  it("drops stored positions when a document is saved without a layout", () => {
    saveAgentDocument(EMPTY_AGENT_DOCUMENT, { "agent-1": { x: 10, y: 20 } });
    saveAgentDocument(EMPTY_AGENT_DOCUMENT);
    expect(loadAgentLayout()).toEqual({});
  });
});

describe("parseAgentLayout", () => {
  it("keeps only entries with finite coordinates", () => {
    const raw = JSON.stringify({ nodes: [], links: [], layout: { ok: { x: 1, y: 2 }, bad: { x: "1", y: 2 }, gone: null } });
    expect(parseAgentLayout(raw)).toEqual({ ok: { x: 1, y: 2 } });
  });

  it("returns an empty layout for missing or invalid input", () => {
    expect(parseAgentLayout(null)).toEqual({});
    expect(parseAgentLayout("{not json")).toEqual({});
    expect(parseAgentLayout(JSON.stringify({ layout: [] }))).toEqual({});
  });
});

describe("isAssemblyCanvasKind", () => {
  it("accepts only tofu and agent", () => {
    expect(isAssemblyCanvasKind("tofu")).toBe(true);
    expect(isAssemblyCanvasKind("agent")).toBe(true);
    expect(isAssemblyCanvasKind("other")).toBe(false);
    expect(isAssemblyCanvasKind(null)).toBe(false);
  });
});
