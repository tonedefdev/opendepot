// @vitest-environment jsdom

import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { ThemeProvider } from "@mui/material/styles";
import * as React from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { BrowseResource } from "@/lib/api";
import theme from "@/theme";
import AgentCanvas from "./AgentCanvas";
import { adviseAgentAssembly, exportAgentAssembly } from "./api";
import { AGENT_STORAGE_KEY } from "./storage";
import { EMPTY_AGENT_DOCUMENT, type AgentDocument } from "./types";

vi.mock("./api", () => ({
  adviseAgentAssembly: vi.fn(),
  exportAgentAssembly: vi.fn(),
}));

function resource(kind: string, name: string): BrowseResource {
  return {
    kind,
    namespace: "acme",
    name,
    latestVersion: "1.0.0",
    syncStatus: "synced",
    synced: true,
    public: true,
    provider: "",
    repoUrl: "",
    providerNamespace: "",
    upstreamRegistry: "",
    platforms: [],
    scanCounts: null,
  } as unknown as BrowseResource;
}

const agents = [resource("agent", "planner"), resource("agent", "worker")];
const skills = [resource("skill", "lint")];
const mcpServers = [resource("mcpserver", "github")];

const seeded: AgentDocument = {
  ...EMPTY_AGENT_DOCUMENT,
  nodes: [
    { id: "agent-1", kind: "agent", ref: { namespace: "acme", name: "planner", version: "1.0.0" }, label: "planner", entry: true },
    { id: "agent-2", kind: "agent", ref: { namespace: "acme", name: "worker", version: "1.0.0" }, label: "worker" },
    { id: "skill-1", kind: "skill", ref: { namespace: "acme", name: "lint", version: "1.0.0" }, label: "lint" },
    { id: "mcp-1", kind: "mcpServer", ref: { namespace: "acme", name: "github", version: "1.0.0" }, label: "github" },
  ],
  links: [
    { id: "link-1", from: "agent-1", to: "agent-2", type: "delegates", mode: "subagent", context: "task-only" },
    { id: "link-2", from: "agent-1", to: "mcp-1", type: "calls", tools: ["read"] },
    { id: "link-3", from: "agent-1", to: "skill-1", type: "uses" },
    { id: "link-4", from: "agent-2", to: "agent-1", type: "retry", maxIterations: 2, until: "done" },
  ],
};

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

function renderCanvas(props: { agents?: BrowseResource[]; skills?: BrowseResource[]; mcpServers?: BrowseResource[] } = {}) {
  return render(
    <ThemeProvider theme={theme}>
      <AgentCanvas agents={props.agents ?? agents} skills={props.skills ?? skills} mcpServers={props.mcpServers ?? mcpServers} />
    </ThemeProvider>,
  );
}

function seedDraft(doc: AgentDocument) {
  window.localStorage.setItem(AGENT_STORAGE_KEY, JSON.stringify(doc));
}

describe("AgentCanvas", () => {
  beforeEach(() => {
    stubStorage();
    vi.mocked(adviseAgentAssembly).mockReset();
    vi.mocked(exportAgentAssembly).mockReset();
  });

  afterEach(() => {
    cleanup();
    window.localStorage.clear();
  });

  it("shows an empty state and disables export until a node is added", () => {
    renderCanvas();
    expect(screen.getByText(/Add an agent from the palette/)).toBeTruthy();
    expect(screen.getByTestId("agent-export-open").hasAttribute("disabled")).toBe(true);
    expect(screen.getByTestId("agent-ask-jev").hasAttribute("disabled")).toBe(true);
  });

  it("shows a palette empty state when no resources are visible", () => {
    renderCanvas({ agents: [], skills: [], mcpServers: [] });
    expect(screen.getByText("No visible agents, skills, or MCP servers.")).toBeTruthy();
  });

  it("adds palette resources as nodes and makes the first agent the entry", () => {
    renderCanvas();
    fireEvent.click(screen.getByRole("button", { name: "acme/planner" }));
    fireEvent.click(screen.getByRole("button", { name: "acme/worker" }));
    fireEvent.click(screen.getByRole("button", { name: "acme/lint" }));
    fireEvent.click(screen.getByRole("button", { name: "acme/github" }));

    expect(screen.getByTestId("agent-node-agent-1")).toBeTruthy();
    expect(screen.getByTestId("agent-entry-agent-1").textContent).toBe("Entry");
    // Unlinked nodes are not placed in the tree until they are reachable from the entry.
    expect(screen.getByText("Not reachable from the entry agent: agent-2, skill-1, mcp-1")).toBeTruthy();
    expect(window.localStorage.getItem(AGENT_STORAGE_KEY)).not.toBeNull();
  });

  it("moves the entry badge to another agent that is linked to the tree", () => {
    seedDraft(seeded);
    renderCanvas();
    fireEvent.click(screen.getByTestId("agent-entry-agent-2"));
    expect(screen.getByTestId("agent-entry-agent-2").textContent).toBe("Entry");
    expect(screen.getByText(/Not reachable from the entry agent: agent-1/)).toBeTruthy();
  });

  it("clears the entry when the entry agent is toggled off", () => {
    seedDraft(seeded);
    renderCanvas();
    fireEvent.click(screen.getByTestId("agent-entry-agent-1"));
    expect(screen.queryByTestId("agent-entry-agent-1")).toBeNull();
    expect(screen.getByText(/Not reachable from the entry agent: agent-1, agent-2, skill-1, mcp-1/)).toBeTruthy();
  });

  it("renders the tree with primary, dashed, and retry edges", () => {
    seedDraft(seeded);
    renderCanvas();
    expect(screen.getByTestId("agent-tree")).toBeTruthy();
    expect(screen.getAllByTestId("agent-edge-primary").length).toBeGreaterThan(0);
    expect(screen.getByTestId("agent-edge-retry")).toBeTruthy();
  });

  it("selects a link and edits its tool allow-list", () => {
    seedDraft(seeded);
    renderCanvas();
    fireEvent.click(screen.getByTestId("agent-link-link-2"));
    const editor = screen.getByTestId("agent-link-editor");
    const tools = within(editor).getByTestId("agent-link-tools") as HTMLInputElement;
    expect(tools.value).toBe("read");
    fireEvent.change(tools, { target: { value: "read, write, ," } });
    expect(JSON.parse(window.localStorage.getItem(AGENT_STORAGE_KEY) ?? "{}").links[1].tools).toEqual(["read", "write"]);
  });

  it("edits delegate mode, context, outputs, and parallel group", () => {
    seedDraft(seeded);
    renderCanvas();
    fireEvent.click(screen.getByTestId("agent-link-link-1"));
    const editor = screen.getByTestId("agent-link-editor");

    fireEvent.mouseDown(within(editor).getByRole("combobox", { name: "Mode" }));
    fireEvent.click(screen.getByRole("option", { name: "parallel" }));

    fireEvent.mouseDown(within(editor).getByRole("combobox", { name: "Context" }));
    fireEvent.click(screen.getByRole("option", { name: "outputs" }));

    const outputs = within(editor).getByTestId("agent-link-outputs") as HTMLInputElement;
    fireEvent.change(outputs, { target: { value: "report, diff" } });

    fireEvent.change(within(editor).getByLabelText("Parallel group"), { target: { value: " review " } });

    const saved = JSON.parse(window.localStorage.getItem(AGENT_STORAGE_KEY) ?? "{}");
    expect(saved.links[0]).toMatchObject({ mode: "parallel", context: "outputs", outputs: ["report", "diff"], group: "review" });
  });

  it("clears the parallel group when it is emptied and drops outputs when context changes away", () => {
    seedDraft({
      ...seeded,
      links: [{ id: "link-1", from: "agent-1", to: "agent-2", type: "delegates", mode: "parallel", context: "outputs", outputs: ["x"], group: "g" }],
    });
    renderCanvas();
    fireEvent.click(screen.getByTestId("agent-link-link-1"));
    const editor = screen.getByTestId("agent-link-editor");
    fireEvent.change(within(editor).getByLabelText("Parallel group"), { target: { value: "  " } });
    fireEvent.mouseDown(within(editor).getByRole("combobox", { name: "Context" }));
    fireEvent.click(screen.getByRole("option", { name: "summary" }));
    const saved = JSON.parse(window.localStorage.getItem(AGENT_STORAGE_KEY) ?? "{}");
    expect(saved.links[0].group).toBeUndefined();
    expect(saved.links[0].context).toBe("summary");
    expect(saved.links[0].outputs).toBeUndefined();
  });

  it("edits retry iterations and until", () => {
    seedDraft(seeded);
    renderCanvas();
    fireEvent.click(screen.getByTestId("agent-link-link-4"));
    const editor = screen.getByTestId("agent-link-editor");
    fireEvent.change(within(editor).getByTestId("agent-link-iterations"), { target: { value: "5" } });
    fireEvent.change(within(editor).getByTestId("agent-link-until"), { target: { value: "tests pass" } });
    const saved = JSON.parse(window.localStorage.getItem(AGENT_STORAGE_KEY) ?? "{}");
    expect(saved.links[3]).toMatchObject({ maxIterations: 5, until: "tests pass" });
  });

  it("adds a link from the inspector form", async () => {
    seedDraft({ ...seeded, links: [] });
    renderCanvas();
    const inspector = screen.getByTestId("agent-inspector");

    fireEvent.mouseDown(within(inspector).getByRole("combobox", { name: "Type" }));
    fireEvent.click(screen.getByRole("option", { name: "uses" }));

    fireEvent.mouseDown(within(inspector).getByRole("combobox", { name: "From" }));
    fireEvent.click(screen.getByRole("option", { name: "agent-1" }));

    fireEvent.mouseDown(within(inspector).getByRole("combobox", { name: "To" }));
    fireEvent.click(screen.getByRole("option", { name: "skill-1" }));

    fireEvent.click(within(inspector).getByRole("button", { name: "Add link" }));
    await waitFor(() => expect(screen.getByTestId("agent-link-link-1")).toBeTruthy());
  });

  it("removes a link and a node", () => {
    seedDraft(seeded);
    renderCanvas();
    fireEvent.click(screen.getByRole("button", { name: "Remove link-3" }));
    expect(screen.queryByTestId("agent-link-link-3")).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Remove mcp-1" }));
    expect(screen.queryByTestId("agent-node-mcp-1")).toBeNull();
    expect(screen.queryByTestId("agent-link-link-2")).toBeNull();
  });

  it("removes a link via its chip delete control in the inspector", () => {
    seedDraft(seeded);
    renderCanvas();
    fireEvent.click(screen.getByRole("button", { name: "Remove link-4" }));
    expect(screen.queryByTestId("agent-link-link-4")).toBeNull();
  });

  it("surfaces Jev unavailable as an error and renders no advisories", async () => {
    seedDraft(seeded);
    vi.mocked(adviseAgentAssembly).mockResolvedValue({ error: { error: "jev_unavailable", message: "Jev is offline." } });
    renderCanvas();
    fireEvent.click(screen.getByTestId("agent-ask-jev"));
    await waitFor(() => expect(screen.getByText("Jev is offline.")).toBeTruthy());
    expect(adviseAgentAssembly).toHaveBeenCalledWith(expect.objectContaining({ links: expect.any(Array) }));
  });

  it("shows a fallback notice and accepts advice only when probabilities exist", async () => {
    seedDraft(seeded);
    vi.mocked(adviseAgentAssembly).mockResolvedValue({
      data: {
        fallback: true,
        advisories: [
          {
            linkId: "link-1",
            from: "agent-1",
            to: "agent-2",
            type: "delegates",
            source: "deterministic",
            mode: "handoff",
            context: "summary",
            riskFlags: ["exfiltration"],
            probabilities: { subagent: 0.2, handoff: 0.7, parallel: 0.1 },
          },
        ],
        diagnostics: [],
      },
    } as never);
    renderCanvas();
    fireEvent.click(screen.getByTestId("agent-ask-jev"));
    await waitFor(() => expect(screen.getByText("exfiltration", { exact: false })).toBeTruthy());

    const accept = screen.getByRole("button", { name: /accept/i });
    fireEvent.click(accept);
    const saved = JSON.parse(window.localStorage.getItem(AGENT_STORAGE_KEY) ?? "{}");
    expect(saved.links[0].mode).toBe("handoff");
    expect(saved.links[0].decision.decidedBy).toBe("jev");
  });

  it("overrides advice with a user decision", async () => {
    seedDraft(seeded);
    vi.mocked(adviseAgentAssembly).mockResolvedValue({
      data: {
        fallback: false,
        notice: "Advisory only.",
        advisories: [
          {
            linkId: "link-1",
            from: "agent-1",
            to: "agent-2",
            type: "delegates",
            source: "jev",
            mode: "subagent",
            context: "task-only",
            probabilities: { subagent: 0.8, handoff: 0.1, parallel: 0.1 },
          },
        ],
        diagnostics: [],
        model: "jev-1",
      },
    } as never);
    renderCanvas();
    fireEvent.click(screen.getByTestId("agent-ask-jev"));
    await waitFor(() => expect(screen.getByText("Advisory only.")).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: /override/i }));
    const saved = JSON.parse(window.localStorage.getItem(AGENT_STORAGE_KEY) ?? "{}");
    expect(saved.links[0].decision.decidedBy).toBe("user");
  });

  it("opens the export dialog when the canvas is exportable", () => {
    seedDraft(seeded);
    renderCanvas();
    const button = screen.getByTestId("agent-export-open");
    expect(button.hasAttribute("disabled")).toBe(false);
    fireEvent.click(button);
    expect(screen.getByRole("dialog")).toBeTruthy();
  });

  it("disables export when a placeholder node is present", () => {
    seedDraft({
      ...seeded,
      nodes: [...seeded.nodes, { id: "ph-1", kind: "agent", ref: { namespace: "tutorial", name: "x", version: "1.0.0" }, placeholder: true }],
      links: [...seeded.links, { id: "link-5", from: "agent-1", to: "ph-1", type: "delegates", mode: "subagent", context: "task-only" }],
    });
    renderCanvas();
    expect(screen.getByTestId("agent-export-open").hasAttribute("disabled")).toBe(true);
    expect(screen.getByText("Placeholder")).toBeTruthy();
  });

  it("warns about nodes not reachable from the entry", () => {
    seedDraft({
      ...seeded,
      nodes: [...seeded.nodes, { id: "orphan", kind: "skill", ref: { namespace: "acme", name: "orphan", version: "1.0.0" } }],
    });
    renderCanvas();
    expect(screen.getByText(/Not reachable from the entry agent: orphan/)).toBeTruthy();
  });
});
