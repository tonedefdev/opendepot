// @vitest-environment jsdom

import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { ThemeProvider } from "@mui/material/styles";
import * as React from "react";
import type { Connection } from "reactflow";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { BrowseResource } from "@/lib/api";
import theme from "@/theme";
import AgentCanvas, { TOUR_RELOAD_AGENT_EVENT } from "./AgentCanvas";
import { adviseAgentAssembly, exportAgentAssembly } from "./api";
import { AGENT_STORAGE_KEY } from "./storage";
import { EMPTY_AGENT_DOCUMENT, type AgentDocument } from "./types";

interface FlowProps {
  onConnect?: (connection: Connection) => void;
  isValidConnection?: (connection: Connection) => boolean;
}

const flow = vi.hoisted(() => ({ props: {} as FlowProps }));

// Minimal stand-in for React Flow. It renders every node and edge through the nodeTypes and edgeTypes maps it
// receives, so the real AgentNode and AgentLinkEdge components run without a measured DOM.
vi.mock("reactflow", async (importOriginal) => {
  const actual = await importOriginal<typeof import("reactflow")>();
  const { createElement, Fragment } = await import("react");

  type StubItem = { id: string; type: string; data: unknown; selected?: boolean };
  type StubTypes = Record<string, (props: Record<string, unknown>) => React.ReactElement | null>;
  type StubProps = FlowProps & {
    nodes: StubItem[];
    edges: StubItem[];
    nodeTypes: StubTypes;
    edgeTypes: StubTypes;
    children?: React.ReactNode;
  };

  return {
    ...actual,
    default: (props: StubProps) => {
      flow.props = props;
      return createElement(
        "div",
        { "data-testid": "reactflow" },
        ...props.nodes.map((node) =>
          createElement(props.nodeTypes[node.type], { key: node.id, id: node.id, data: node.data, selected: node.selected }),
        ),
        ...props.edges.map((edge) =>
          createElement(props.edgeTypes[edge.type], {
            key: edge.id,
            id: edge.id,
            data: edge.data,
            selected: edge.selected,
            sourceX: 0,
            sourceY: 0,
            targetX: 100,
            targetY: 0,
            sourcePosition: "right",
            targetPosition: "left",
          }),
        ),
        props.children,
      );
    },
    ReactFlowProvider: ({ children }: { children: React.ReactNode }) => createElement(Fragment, null, children),
    Background: () => null,
    Controls: () => null,
    MiniMap: () => null,
    Handle: () => null,
    BaseEdge: () => null,
    Panel: ({ children }: { children: React.ReactNode }) => createElement(Fragment, null, children),
    EdgeLabelRenderer: ({ children }: { children: React.ReactNode }) => createElement(Fragment, null, children),
    useNodesInitialized: () => false,
    useReactFlow: () => ({
      screenToFlowPosition: ({ x, y }: { x: number; y: number }) => ({ x, y }),
      fitView: () => true,
      getNode: () => undefined,
      setCenter: () => undefined,
      getZoom: () => 1,
    }),
  };
});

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
    lastScanned: "",
  };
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

function saved() {
  return JSON.parse(window.localStorage.getItem(AGENT_STORAGE_KEY) ?? "{}");
}

function connect(source: string, target: string) {
  const connection: Connection = { source, target, sourceHandle: "out", targetHandle: "in" };
  act(() => flow.props.onConnect?.(connection));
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

  it("shows an empty state and disables export and Ask Jev until the graph has something to act on", () => {
    renderCanvas();
    expect(screen.getByText(/Drag an agent from the left/)).toBeTruthy();
    expect(screen.getByTestId("agent-export-open").hasAttribute("disabled")).toBe(true);
    expect(screen.getByTestId("agent-ask-jev").hasAttribute("disabled")).toBe(true);
  });

  it("splits the palette into agents, skills, and MCP servers and filters it by search", () => {
    renderCanvas();
    expect(within(screen.getByRole("region", { name: "Agents" })).getAllByRole("button", { name: /^Add / })).toHaveLength(2);
    expect(within(screen.getByRole("region", { name: "Skills" })).getByRole("button", { name: "Add acme/lint" })).toBeTruthy();
    expect(within(screen.getByRole("region", { name: "MCP servers" })).getByRole("button", { name: "Add acme/github" })).toBeTruthy();

    fireEvent.change(screen.getByLabelText("Search agents, skills, and MCP servers"), { target: { value: "work" } });
    expect(screen.getByRole("button", { name: "Add acme/worker" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Add acme/planner" })).toBeNull();
    expect(screen.getByText("No skills match.")).toBeTruthy();
  });

  it("shows palette empty states when no resources are visible", () => {
    renderCanvas({ agents: [], skills: [], mcpServers: [] });
    expect(screen.getByText("No agents found.")).toBeTruthy();
    expect(screen.getByText("No skills found.")).toBeTruthy();
    expect(screen.getByText("No MCP servers found.")).toBeTruthy();
  });

  it("adds palette resources as nodes, makes the first agent the entry, and saves positions beside the draft", () => {
    renderCanvas();
    fireEvent.click(screen.getByRole("button", { name: "Add acme/planner" }));
    fireEvent.click(screen.getByRole("button", { name: "Add acme/lint" }));

    expect(screen.getByTestId("agent-entry-agent-1").textContent).toBe("Entry");
    expect(within(screen.getByTestId("agent-node-skill-1")).getByText("Not linked to the entry agent.")).toBeTruthy();
    const draft = saved();
    expect(draft.nodes.map((node: { id: string }) => node.id)).toEqual(["agent-1", "skill-1"]);
    expect(Object.keys(draft.layout)).toEqual(["agent-1", "skill-1"]);
    expect(draft.nodes[0]).not.toHaveProperty("position");
  });

  it("creates a link from a canvas connection, typed by the target kind", () => {
    seedDraft({ ...seeded, links: [] });
    renderCanvas();

    connect("agent-1", "skill-1");
    expect(saved().links[0]).toMatchObject({ from: "agent-1", to: "skill-1", type: "uses" });
    // Uses links have nothing to configure, so the inspector stays closed.
    expect(screen.queryByTestId("agent-inspector")).toBeNull();

    connect("agent-1", "agent-2");
    expect(saved().links[1]).toMatchObject({ type: "delegates", mode: "subagent", context: "task-only" });
    expect(screen.getByTestId("agent-link-editor")).toBeTruthy();
  });

  it("rejects connections from leaf nodes, to the same node, and duplicates", () => {
    seedDraft(seeded);
    renderCanvas();
    const valid = (source: string, target: string) =>
      flow.props.isValidConnection?.({ source, target, sourceHandle: "out", targetHandle: "in" });
    expect(valid("skill-1", "agent-1")).toBe(false);
    expect(valid("agent-1", "agent-1")).toBe(false);
    expect(valid("agent-1", "skill-1")).toBe(false);
    expect(valid("agent-2", "skill-1")).toBe(true);
  });

  it("opens a link from its edge label and keeps separators while the tool allow-list is typed", () => {
    seedDraft(seeded);
    renderCanvas();
    expect(screen.getByTestId("agent-link-link-2").textContent).toBe("calls · 1 tool");
    fireEvent.click(screen.getByTestId("agent-link-link-2"));
    const tools = within(screen.getByTestId("agent-link-editor")).getByTestId("agent-link-tools") as HTMLInputElement;
    expect(tools.value).toBe("read");
    fireEvent.change(tools, { target: { value: "read, write, " } });
    expect(tools.value).toBe("read, write, ");
    expect(saved().links[1].tools).toEqual(["read", "write"]);
  });

  it("edits delegate mode, context, outputs, and parallel group", () => {
    seedDraft(seeded);
    renderCanvas();
    fireEvent.click(screen.getByTestId("agent-link-link-1"));
    const editor = screen.getByTestId("agent-link-editor");

    fireEvent.click(within(editor).getByRole("button", { name: "parallel" }));
    fireEvent.mouseDown(within(editor).getByRole("combobox", { name: "Context" }));
    fireEvent.click(screen.getByRole("option", { name: "outputs" }));
    fireEvent.change(within(editor).getByTestId("agent-link-outputs"), { target: { value: "report, diff" } });
    fireEvent.change(within(editor).getByTestId("agent-link-group"), { target: { value: " review " } });

    expect(saved().links[0]).toMatchObject({ mode: "parallel", context: "outputs", outputs: ["report", "diff"], group: "review" });
    expect(screen.getByTestId("agent-link-link-1").textContent).toBe("parallel · outputs · review");
  });

  it("drops outputs when the context changes away from outputs", () => {
    seedDraft({
      ...seeded,
      links: [{ id: "link-1", from: "agent-1", to: "agent-2", type: "delegates", mode: "parallel", context: "outputs", outputs: ["x"], group: "g" }],
    });
    renderCanvas();
    fireEvent.click(screen.getByTestId("agent-link-link-1"));
    const editor = screen.getByTestId("agent-link-editor");
    fireEvent.change(within(editor).getByTestId("agent-link-group"), { target: { value: "  " } });
    fireEvent.mouseDown(within(editor).getByRole("combobox", { name: "Context" }));
    fireEvent.click(screen.getByRole("option", { name: "summary" }));
    expect(saved().links[0].group).toBeUndefined();
    expect(saved().links[0].context).toBe("summary");
    expect(saved().links[0].outputs).toBeUndefined();
  });

  it("switches an agent link between delegates and retry and edits the retry bounds", () => {
    seedDraft(seeded);
    renderCanvas();
    fireEvent.click(screen.getByTestId("agent-link-link-1"));
    fireEvent.click(within(screen.getByTestId("agent-link-type")).getByRole("button", { name: "Retry" }));
    expect(saved().links[0]).toEqual({ id: "link-1", from: "agent-1", to: "agent-2", type: "retry", maxIterations: 1, until: "" });

    const editor = screen.getByTestId("agent-link-editor");
    fireEvent.change(within(editor).getByTestId("agent-link-iterations"), { target: { value: "5" } });
    fireEvent.change(within(editor).getByTestId("agent-link-until"), { target: { value: "tests pass" } });
    expect(saved().links[0]).toMatchObject({ maxIterations: 5, until: "tests pass" });
    expect(screen.getByTestId("agent-link-link-1").textContent).toBe("retry ×5");
  });

  it("removes a link from the inspector and a node with its links from the node", () => {
    seedDraft(seeded);
    renderCanvas();
    fireEvent.click(screen.getByTestId("agent-link-link-3"));
    fireEvent.click(screen.getByRole("button", { name: "Remove link" }));
    expect(screen.queryByTestId("agent-link-link-3")).toBeNull();
    expect(screen.queryByTestId("agent-inspector")).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Remove mcp-1" }));
    expect(screen.queryByTestId("agent-node-mcp-1")).toBeNull();
    expect(screen.queryByTestId("agent-link-link-2")).toBeNull();
    expect(Object.keys(saved().layout)).not.toContain("mcp-1");
  });

  it("moves the entry to another agent and flags the old entry as unlinked", () => {
    seedDraft({ ...seeded, links: seeded.links.filter((link) => link.type !== "retry") });
    renderCanvas();
    fireEvent.click(screen.getByTestId("agent-entry-agent-2"));
    expect(screen.getByTestId("agent-entry-agent-2").textContent).toBe("Entry");
    expect(within(screen.getByTestId("agent-node-agent-1")).getByText("Not linked to the entry agent.")).toBeTruthy();
  });

  it("summarizes validation and selects the link a diagnostic points at", () => {
    seedDraft({ ...seeded, links: [...seeded.links, { id: "link-5", from: "agent-1", to: "agent-2", type: "retry", maxIterations: 20 }] });
    renderCanvas();
    const toggle = screen.getByTestId("agent-validation-toggle");
    expect(toggle.textContent).toMatch(/error/);
    fireEvent.click(toggle);
    const list = screen.getByTestId("agent-diagnostics");
    fireEvent.click(within(list).getByText(/needs maxIterations from 1 to 10/));
    expect(within(screen.getByTestId("agent-link-editor")).getByTestId("agent-link-iterations")).toHaveProperty("value", "20");
  });

  it("reports no problems for a valid graph", () => {
    seedDraft({ ...seeded, links: seeded.links.filter((link) => link.type !== "retry") });
    renderCanvas();
    expect(screen.getByTestId("agent-validation-toggle").textContent).toBe("No problems");
  });

  it("surfaces Jev unavailable in the inspector", async () => {
    seedDraft(seeded);
    vi.mocked(adviseAgentAssembly).mockResolvedValue({ error: { error: "jev_unavailable", message: "Jev is offline." } });
    renderCanvas();
    fireEvent.click(screen.getByTestId("agent-ask-jev"));
    await waitFor(() => expect(within(screen.getByTestId("agent-inspector")).getByText("Jev is offline.")).toBeTruthy());
    expect(adviseAgentAssembly).toHaveBeenCalledWith(expect.objectContaining({ links: expect.any(Array) }));
  });

  it("lists advice, marks advised links, and accepts a suggestion", async () => {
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
    });
    renderCanvas();
    fireEvent.click(screen.getByTestId("agent-ask-jev"));
    const inspector = await screen.findByTestId("agent-inspector");
    await waitFor(() => expect(within(inspector).getByText("exfiltration")).toBeTruthy());
    expect(within(inspector).getByText("link-1: planner → worker")).toBeTruthy();
    expect(within(inspector).getByText(/Deterministic advice is shown/)).toBeTruthy();

    fireEvent.click(within(inspector).getByTestId("jev-accept-link-1"));
    expect(saved().links[0].mode).toBe("handoff");
    expect(saved().links[0].decision.decidedBy).toBe("jev");

    fireEvent.click(within(inspector).getByRole("button", { name: "Show link" }));
    expect(within(screen.getByTestId("agent-link-editor")).getByTestId("jev-advisory-link-1")).toBeTruthy();
  });

  it("overrides advice with a user decision", async () => {
    seedDraft(seeded);
    vi.mocked(adviseAgentAssembly).mockResolvedValue({
      data: {
        fallback: false,
        notice: "Advisory only.",
        model: "jev-1",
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
      },
    });
    renderCanvas();
    fireEvent.click(screen.getByTestId("agent-ask-jev"));
    await screen.findByText("Advisory only.");
    fireEvent.click(screen.getByTestId("jev-override-link-1"));
    expect(saved().links[0].decision.decidedBy).toBe("user");
  });

  it("opens the export dialog when the canvas is exportable", () => {
    seedDraft(seeded);
    renderCanvas();
    fireEvent.click(screen.getByTestId("agent-export-open"));
    expect(screen.getByTestId("agent-export-dialog")).toBeTruthy();
  });

  it("disables export when a placeholder node is present", () => {
    seedDraft({
      ...seeded,
      nodes: [...seeded.nodes, { id: "ph-1", kind: "agent", ref: { namespace: "tutorial", name: "x", version: "1.0.0" }, placeholder: true }],
    });
    renderCanvas();
    expect(screen.getByTestId("agent-export-open").hasAttribute("disabled")).toBe(true);
    expect(within(screen.getByTestId("agent-node-ph-1")).getByText("Placeholder")).toBeTruthy();
  });

  it("clears the canvas after confirmation", () => {
    seedDraft(seeded);
    renderCanvas();
    fireEvent.click(screen.getByRole("button", { name: "Clear" }));
    fireEvent.click(screen.getByRole("button", { name: "Clear canvas" }));
    expect(screen.queryByTestId("agent-node-agent-1")).toBeNull();
    expect(saved().nodes).toEqual([]);
  });

  it("reloads the draft when the guided tour asks for it", () => {
    renderCanvas();
    expect(screen.queryByTestId("agent-node-agent-1")).toBeNull();
    seedDraft(seeded);
    act(() => {
      window.dispatchEvent(new Event(TOUR_RELOAD_AGENT_EVENT));
    });
    expect(screen.getByTestId("agent-node-agent-1")).toBeTruthy();
    expect(Object.keys(saved().layout).sort()).toEqual(["agent-1", "agent-2", "mcp-1", "skill-1"]);
  });
});
