// @vitest-environment jsdom

import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import * as React from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { exportAgentAssembly } from "./api";
import { DiagnosticList, ExportAgentDialog, JevPanel } from "./AgentPanels";
import type { AgentAdvisory, AgentDocument, AgentLink } from "./types";
import { EMPTY_AGENT_DOCUMENT } from "./types";

vi.mock("./api", () => ({
  exportAgentAssembly: vi.fn(),
  AGENT_EXPORT_FILENAME: "agent-assembly.zip",
}));

const probabilities = { subagent: 0.2, handoff: 0.7, parallel: 0.1 };

const advisory: AgentAdvisory = {
  linkId: "d1",
  type: "delegates",
  from: "root",
  to: "child",
  source: "jev",
  mode: "handoff",
  probabilities,
  riskFlags: ["<script>x</script>"],
};

const delegateLink: AgentLink = {
  id: "d1",
  from: "root",
  to: "child",
  type: "delegates",
  mode: "subagent",
  context: "task-only",
};

function renderJev(overrides: Partial<Parameters<typeof JevPanel>[0]> = {}) {
  const props = {
    advisories: [advisory],
    notice: null,
    error: null,
    links: [delegateLink],
    onAccept: vi.fn(),
    onOverride: vi.fn(),
    ...overrides,
  };
  render(<JevPanel {...props} />);
  return props;
}

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("DiagnosticList", () => {
  it("renders each code with its message and maps warnings to a warning chip", () => {
    render(
      <DiagnosticList
        items={[
          { code: "entry_count", severity: "error", message: "need one entry" },
          { code: "risk_full_transcript", severity: "warning", message: "careful" },
          { code: "fanout_limit", message: "too wide" },
        ]}
      />,
    );
    const list = screen.getByTestId("agent-diagnostics");
    expect(within(list).getByText("entry_count")).toBeTruthy();
    expect(within(list).getByText("need one entry")).toBeTruthy();
    expect(within(list).getByText("risk_full_transcript").closest(".MuiChip-root")?.className).toContain(
      "MuiChip-colorWarning",
    );
    expect(within(list).getByText("fanout_limit").closest(".MuiChip-root")?.className).toContain("MuiChip-colorError");
  });
});

describe("JevPanel", () => {
  it("shows the unavailable fallback when Jev errors", () => {
    renderJev({ error: "Jev is unavailable right now.", advisories: [] });
    expect(screen.getByTestId("jev-unavailable").textContent).toContain("Jev is unavailable right now.");
  });

  it("shows a prompt before any advice is requested", () => {
    renderJev({ advisories: [] });
    expect(screen.getByText(/Ask Jev to suggest a mode/)).toBeTruthy();
  });

  it("renders probabilities, notices, and risk flags as plain text", () => {
    const { container } = render(
      <JevPanel
        advisories={[advisory]}
        notice="<b>notice</b>"
        error={null}
        links={[delegateLink]}
        onAccept={vi.fn()}
        onOverride={vi.fn()}
      />,
    );
    expect(screen.getByTestId("jev-notice").textContent).toContain("<b>notice</b>");
    expect(screen.getByTestId("jev-risk-flags").textContent).toContain("<script>x</script>");
    expect(screen.getByText("handoff 70%")).toBeTruthy();
    expect(container.querySelector("b")).toBeNull();
    expect(container.querySelector("script")).toBeNull();
  });

  it("accepts Jev's suggestion through onAccept", () => {
    const props = renderJev();
    fireEvent.click(screen.getByTestId("jev-accept-d1"));
    expect(props.onAccept).toHaveBeenCalledWith(advisory);
  });

  it("disables accept and explains the gap when probabilities are missing", () => {
    renderJev({ advisories: [{ ...advisory, probabilities: undefined }] });
    expect((screen.getByTestId("jev-accept-d1") as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByText(/did not return mode probabilities/)).toBeTruthy();
  });

  it("overrides with the mode chosen in the picker", async () => {
    const props = renderJev();
    const select = screen.getByTestId("jev-override-select-d1");
    fireEvent.mouseDown(select.parentElement?.querySelector('[role="combobox"]') ?? select);
    const option = await screen.findByRole("option", { name: "parallel" });
    fireEvent.click(option);
    fireEvent.click(screen.getByTestId("jev-override-d1"));
    expect(props.onOverride).toHaveBeenCalledWith(advisory, "parallel");
  });

  it("overrides with the current link mode when the picker is untouched", () => {
    const props = renderJev();
    fireEvent.click(screen.getByTestId("jev-override-d1"));
    expect(props.onOverride).toHaveBeenCalledWith(advisory, "subagent");
  });

  it("shows who decided the link", () => {
    renderJev({
      links: [
        {
          ...delegateLink,
          decision: {
            decidedBy: "user",
            model: "jev-1",
            probabilities,
            confidence: 0.7,
            decidedAt: "2026-01-01T00:00:00Z",
          },
        },
      ],
    });
    expect(screen.getByText("decided by user")).toBeTruthy();
  });

  it("omits accept and override for non-delegate advisories", () => {
    renderJev({ advisories: [{ ...advisory, type: "retry", linkId: "r1", source: "deterministic" }] });
    expect(screen.queryByTestId("jev-accept-r1")).toBeNull();
    expect(screen.getByText(/Deterministic · retry/)).toBeTruthy();
  });
});

describe("ExportAgentDialog", () => {
  const doc: AgentDocument = { ...EMPTY_AGENT_DOCUMENT, target: "copilot" };
  let createObjectURL: ReturnType<typeof vi.fn>;
  let revokeObjectURL: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    createObjectURL = vi.fn().mockReturnValue("blob:agent");
    revokeObjectURL = vi.fn();
    Object.defineProperty(URL, "createObjectURL", { configurable: true, value: createObjectURL });
    Object.defineProperty(URL, "revokeObjectURL", { configurable: true, value: revokeObjectURL });
  });

  async function chooseHarness(name: string) {
    const select = screen.getByTestId("agent-export-target-input");
    fireEvent.mouseDown(select.parentElement?.querySelector('[role="combobox"]') ?? select);
    fireEvent.click(await screen.findByRole("option", { name }));
  }

  it("does not preselect a harness and blocks export until one is chosen", () => {
    render(<ExportAgentDialog open doc={doc} onClose={vi.fn()} />);

    expect((screen.getByTestId("agent-export-target-input") as HTMLInputElement).value).toBe("");
    expect(screen.getByText("Choose a harness to export.")).toBeTruthy();
    expect((screen.getByTestId("agent-export-run") as HTMLButtonElement).disabled).toBe(true);
    expect(exportAgentAssembly).not.toHaveBeenCalled();
  });

  it("downloads the ZIP on success", async () => {
    const blob = new Blob(["zip"], { type: "application/zip" });
    vi.mocked(exportAgentAssembly).mockResolvedValue({ blob, filename: "agent-assembly.zip" });
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined);
    const onClose = vi.fn();

    render(<ExportAgentDialog open doc={doc} onClose={onClose} />);
    await chooseHarness("copilot");
    fireEvent.click(screen.getByTestId("agent-export-run"));

    await waitFor(() => expect(clickSpy).toHaveBeenCalled());
    expect(exportAgentAssembly).toHaveBeenCalledWith({ ...doc, target: "copilot" });
    expect(createObjectURL).toHaveBeenCalledWith(blob);
    expect(revokeObjectURL).toHaveBeenCalledWith("blob:agent");
    clickSpy.mockRestore();
  });

  it("uses the target picked by the user for the export", async () => {
    vi.mocked(exportAgentAssembly).mockResolvedValue({
      blob: new Blob(["zip"]),
      filename: "agent-assembly.zip",
    });
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined);

    render(<ExportAgentDialog open doc={doc} onClose={vi.fn()} />);
    await chooseHarness("agents-md");
    fireEvent.click(screen.getByTestId("agent-export-run"));

    await waitFor(() => expect(exportAgentAssembly).toHaveBeenCalledWith({ ...doc, target: "agents-md" }));
    clickSpy.mockRestore();
  });

  it("shows structured diagnostics for a 422 response and does not download", async () => {
    vi.mocked(exportAgentAssembly).mockResolvedValue({
      error: {
        error: "invalid_graph",
        message: "The graph has 1 error.",
        diagnostics: [{ code: "entry_count", severity: "error", message: "need one entry" }],
      },
    });
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined);

    render(<ExportAgentDialog open doc={doc} onClose={vi.fn()} />);
    await chooseHarness("copilot");
    fireEvent.click(screen.getByTestId("agent-export-run"));

    expect((await screen.findByTestId("agent-export-error")).textContent).toContain("The graph has 1 error.");
    expect(screen.getByTestId("agent-diagnostics").textContent).toContain("need one entry");
    expect(clickSpy).not.toHaveBeenCalled();
    clickSpy.mockRestore();
  });

  it("clears a previous error when the export is retried", async () => {
    vi.mocked(exportAgentAssembly)
      .mockResolvedValueOnce({ error: { error: "upstream_error", message: "first" } })
      .mockResolvedValueOnce({ blob: new Blob(["zip"]), filename: "agent-assembly.zip" });
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined);

    render(<ExportAgentDialog open doc={doc} onClose={vi.fn()} />);
    await chooseHarness("copilot");
    fireEvent.click(screen.getByTestId("agent-export-run"));
    await screen.findByTestId("agent-export-error");
    fireEvent.click(screen.getByTestId("agent-export-run"));

    await waitFor(() => expect(screen.queryByTestId("agent-export-error")).toBeNull());
    clickSpy.mockRestore();
  });

  it("disables export and warns when the assembly has placeholders", () => {
    const placeholderDoc: AgentDocument = {
      ...doc,
      nodes: [{ id: "p", kind: "agent", ref: { namespace: "a", name: "b", version: "1.0.0" }, placeholder: true }],
    };
    render(<ExportAgentDialog open doc={placeholderDoc} onClose={vi.fn()} />);
    expect((screen.getByTestId("agent-export-run") as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByTestId("agent-export-placeholder")).toBeTruthy();
  });

  it("calls onClose from the close button", () => {
    const onClose = vi.fn();
    render(<ExportAgentDialog open doc={doc} onClose={onClose} />);
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    expect(onClose).toHaveBeenCalled();
  });
});
