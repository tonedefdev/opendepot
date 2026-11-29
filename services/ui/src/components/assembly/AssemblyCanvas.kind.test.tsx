// @vitest-environment jsdom

import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { ThemeProvider } from "@mui/material/styles";
import * as React from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import theme from "@/theme";
import AssemblyCanvas from "./AssemblyCanvas";
import AssemblyKindToggle from "./agent/AssemblyKindToggle";
import { ASSEMBLY_KIND_STORAGE_KEY } from "./agent/storage";

const TOFU_STORAGE_KEY = "opendepot:assembly:v3";
const AGENT_KEY = "opendepot:assembly:agent:v1";

vi.mock("reactflow", async (importOriginal) => {
  const actual = await importOriginal<typeof import("reactflow")>();
  const { createElement, Fragment } = await import("react");
  return {
    ...actual,
    default: () => createElement("div", { "data-testid": "reactflow" }),
    ReactFlowProvider: ({ children }: { children: React.ReactNode }) => createElement(Fragment, null, children),
    Background: () => null,
    Controls: () => null,
    MiniMap: () => null,
    useReactFlow: () => ({ screenToFlowPosition: ({ x, y }: { x: number; y: number }) => ({ x, y }) }),
  };
});

vi.mock("./agent/AgentCanvas", () => ({
  default: () => <div data-testid="agent-canvas-stub" />,
}));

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

function renderCanvas() {
  return render(
    <ThemeProvider theme={theme}>
      <AssemblyKindToggle />
      <AssemblyCanvas modules={[]} providers={[]} />
    </ThemeProvider>,
  );
}

describe("AssemblyCanvas kind switch", () => {
  beforeEach(() => {
    stubStorage();
  });

  afterEach(() => {
    cleanup();
    window.localStorage.clear();
  });

  it("defaults to the Tofu canvas and renders the agent canvas on switch", async () => {
    renderCanvas();
    expect(screen.queryByTestId("agent-canvas-stub")).toBeNull();
    expect(screen.getByTestId("reactflow")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Agent" }));
    await waitFor(() => expect(screen.getByTestId("agent-canvas-stub")).toBeTruthy());
    expect(screen.queryByTestId("reactflow")).toBeNull();
    expect(window.localStorage.getItem(ASSEMBLY_KIND_STORAGE_KEY)).toBe("agent");
  });

  it("restores the persisted kind on mount without touching the other canvas draft", async () => {
    window.localStorage.setItem(ASSEMBLY_KIND_STORAGE_KEY, "agent");
    window.localStorage.setItem(TOFU_STORAGE_KEY, "[]");
    renderCanvas();
    await waitFor(() => expect(screen.getByTestId("agent-canvas-stub")).toBeTruthy());
    expect(window.localStorage.getItem(TOFU_STORAGE_KEY)).toBe("[]");
    expect(window.localStorage.getItem(AGENT_KEY)).toBeNull();
  });

  it("switches back to Tofu and keeps each canvas draft under its own key", async () => {
    window.localStorage.setItem(TOFU_STORAGE_KEY, "[]");
    renderCanvas();
    fireEvent.click(screen.getByRole("button", { name: "Agent" }));
    await waitFor(() => expect(screen.getByTestId("agent-canvas-stub")).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: "Tofu" }));
    await waitFor(() => expect(screen.getByTestId("reactflow")).toBeTruthy());
    expect(window.localStorage.getItem(ASSEMBLY_KIND_STORAGE_KEY)).toBe("tofu");
    expect(window.localStorage.getItem(TOFU_STORAGE_KEY)).toBe("[]");
  });

  it("ignores a re-click on the active kind so one canvas stays active", async () => {
    renderCanvas();
    fireEvent.click(screen.getByRole("button", { name: "Tofu" }));
    expect(screen.getByTestId("reactflow")).toBeTruthy();
    expect(screen.queryByTestId("agent-canvas-stub")).toBeNull();
    expect(window.localStorage.getItem(ASSEMBLY_KIND_STORAGE_KEY)).toBeNull();
  });
});
