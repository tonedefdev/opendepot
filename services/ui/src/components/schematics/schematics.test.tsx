// @vitest-environment jsdom

import { ThemeProvider } from "@mui/material/styles";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import * as React from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import theme from "@/theme";
import type { Schematic, SchematicPermissions } from "@/lib/schematicsApi";
import { SCHEMATIC_BUILTIN_LABEL } from "@/lib/schematicsApi";
import { SchematicCatalog, filterSchematics } from "./SchematicCatalog";
import { ReferenceStateChip, SchematicStatusChips } from "./SchematicBadges";
import { SchematicDetail, summarizeDocument } from "./SchematicDetail";
import { SaveSchematicDialog, parseTagInput } from "./SaveSchematicDialog";
import { SaveSchematicButton } from "./SaveSchematicButton";
import { ImportSchematicDialog } from "./ImportSchematicDialog";
import { DeleteSchematicDialog, DuplicateSchematicDialog, ExportSchematicDialog } from "./SchematicDialogs";
import { OpenSchematicDialog } from "./OpenSchematicDialog";
import { SchematicActionBar } from "./SchematicActionBar";
import {
  agentDocumentFromSchematic,
  downloadBlob,
  openSchematicInCanvas,
  parseBundleText,
  schematicDisplayName,
  TOFU_HANDOFF_STORAGE_KEY,
} from "./handoff";

const push = vi.fn();
const refresh = vi.fn();
vi.mock("next/navigation", () => ({
  useRouter: () => ({ push, refresh }),
}));

const writable: SchematicPermissions = { canWrite: true, writableNamespaces: ["acme", "team"] };
const readOnly: SchematicPermissions = { canWrite: false, writableNamespaces: [], reason: "binding_readonly" };

function makeSchematic(overrides: Partial<Schematic> & { labels?: Record<string, string> } = {}): Schematic {
  const { labels, ...rest } = overrides;
  return {
    apiVersion: "opendepot.defdev.io/v1alpha1",
    kind: "Schematic",
    metadata: { name: "starter", namespace: "acme", resourceVersion: "5", labels },
    spec: {
      assemblyKind: "Tofu",
      schemaVersion: "opendepot.schematic.v1",
      displayName: "Starter Stack",
      description: "<b>not html</b>",
      tags: ["network", "starter"],
      document: { schemaVersion: "assembly.export.v1", modules: [{ name: "vpc" }], providers: [{ name: "aws" }] },
    },
    status: {
      valid: true,
      references: [
        { kind: "Module", namespace: "acme", name: "vpc", version: "1.0.0", state: "Available" },
        { kind: "Provider", namespace: "acme", name: "aws", version: "2.0.0", state: "Yanked" },
      ],
      diagnostics: [],
    },
    ...rest,
  } as Schematic;
}

const builtin = makeSchematic({
  metadata: { name: "builtin-starter", namespace: "opendepot-system", labels: { [SCHEMATIC_BUILTIN_LABEL]: "true" } },
});
const agentStale = makeSchematic({
  metadata: { name: "agent-flow", namespace: "team" },
  spec: {
    assemblyKind: "Agent",
    schemaVersion: "opendepot.schematic.v1",
    displayName: "Agent Flow",
    tags: ["ops"],
    document: { nodes: [{ id: "a", type: "agent", data: { name: "triage" } }], links: [], target: "tofu" },
  },
  status: { valid: false, references: [{ kind: "Agent", namespace: "team", name: "triage", state: "Missing" }] },
} as Partial<Schematic>);

function renderWithTheme(ui: React.ReactElement) {
  return render(<ThemeProvider theme={theme}>{ui}</ThemeProvider>);
}

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function createMemoryStorage(): Storage {
  const store = new Map<string, string>();
  return {
    get length() {
      return store.size;
    },
    clear: () => store.clear(),
    getItem: (key: string) => store.get(key) ?? null,
    key: (index: number) => Array.from(store.keys())[index] ?? null,
    removeItem: (key: string) => {
      store.delete(key);
    },
    setItem: (key: string, value: string) => {
      store.set(key, String(value));
    },
  };
}

beforeEach(() => {
  push.mockClear();
  refresh.mockClear();
  vi.stubGlobal("localStorage", createMemoryStorage());
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  vi.clearAllMocks();
});

describe("filterSchematics", () => {
  it("filters by kind, tag, and namespace together", () => {
    const all = [builtin, agentStale, makeSchematic()];

    expect(filterSchematics(all, { kind: "", tag: "", namespace: "" })).toHaveLength(3);
    expect(filterSchematics(all, { kind: "Agent", tag: "", namespace: "" })).toEqual([agentStale]);
    expect(filterSchematics(all, { kind: "", tag: "network", namespace: "" })).toHaveLength(2);
    expect(filterSchematics(all, { kind: "", tag: "", namespace: "team" })).toEqual([agentStale]);
    expect(filterSchematics(all, { kind: "Tofu", tag: "starter", namespace: "acme" })).toHaveLength(1);
  });
});

describe("SchematicCatalog", () => {
  it("renders built-in and stale badges with plain-text descriptions", () => {
    renderWithTheme(<SchematicCatalog schematics={[builtin, agentStale]} permissions={writable} />);

    const table = screen.getByRole("table", { name: "Schematic catalog" });
    expect(within(table).getByText("Builtin")).toBeTruthy();
    expect(within(table).getByText("Stale")).toBeTruthy();
    expect(within(table).getByText("<b>not html</b>")).toBeTruthy();
    expect(table.querySelector("b")).toBeNull();
  });

  it("filters the ledger by assembly kind", () => {
    renderWithTheme(<SchematicCatalog schematics={[builtin, agentStale]} permissions={writable} />);

    fireEvent.mouseDown(screen.getByLabelText("Kind"));
    fireEvent.click(screen.getByRole("option", { name: "Agent" }));

    expect(screen.queryByText("Starter Stack")).toBeNull();
    expect(screen.getByText("Agent Flow")).toBeTruthy();
  });

  it("shows the read-only notice and hides Delete and Duplicate when the caller cannot write", () => {
    renderWithTheme(<SchematicCatalog schematics={[makeSchematic()]} permissions={readOnly} />);

    expect(screen.getByText(/read-only/i)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Delete" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Duplicate" })).toBeNull();
    expect(screen.getByRole("button", { name: "Export" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Open in Assembly Line" })).toBeTruthy();
  });

  it("hides Delete for built-in schematics even when the caller can write", () => {
    renderWithTheme(<SchematicCatalog schematics={[builtin]} permissions={writable} />);

    expect(screen.queryByRole("button", { name: "Delete" })).toBeNull();
    expect(screen.getByRole("button", { name: "Duplicate" })).toBeTruthy();
  });

  it("opens the import dialog from the catalog toolbar", () => {
    renderWithTheme(<SchematicCatalog schematics={[]} permissions={writable} />);

    fireEvent.click(screen.getByRole("button", { name: "Import bundle" }));

    expect(screen.getByText("Import Schematic bundle")).toBeTruthy();
  });
});

describe("SchematicStatusChips and ReferenceStateChip", () => {
  it("shows Valid for healthy schematics without a Builtin chip", () => {
    renderWithTheme(<SchematicStatusChips schematic={makeSchematic()} />);

    expect(screen.getByText("Valid")).toBeTruthy();
    expect(screen.queryByText("Builtin")).toBeNull();
  });

  it("maps every reference state to a chip", () => {
    renderWithTheme(
      <>
        {(["Available", "Missing", "Yanked", "Blocked", "Hidden", "Placeholder"] as const).map((state) => (
          <ReferenceStateChip key={state} state={state} />
        ))}
      </>,
    );

    for (const state of ["Available", "Missing", "Yanked", "Blocked", "Hidden", "Placeholder"]) {
      expect(screen.getByText(state)).toBeTruthy();
    }
  });
});

describe("summarizeDocument", () => {
  it("summarises Tofu and Agent documents as plain text", () => {
    const tofu = summarizeDocument("Tofu", { modules: [{ name: "vpc" }], providers: [{ name: "aws" }], variables: [{ name: "region" }] });
    expect(tofu.nodeCount).toBe(3);
    expect(tofu.lines).toContain("Variable: region");
    const agent = summarizeDocument("Agent", { nodes: [{ id: "a" }], links: [], target: "copilot" });
    expect(agent.nodeCount).toBe(1);
    expect(agent.lines).toContain("0 links");
    expect(agent.lines).toContain("Target: copilot");
    expect(summarizeDocument("Tofu", null)).toEqual({ lines: [], nodeCount: 0 });
    expect(summarizeDocument("Tofu", "text")).toEqual({ lines: [], nodeCount: 0 });
  });
});

describe("SchematicDetail", () => {
  it("lists references with their state chips and offers the action bar", () => {
    renderWithTheme(
      <SchematicDetail schematic={makeSchematic()} permissions={writable} catalogHref="/assembly/schematics" />,
    );

    const refs = screen.getByRole("table", { name: "Schematic references" });
    expect(within(refs).getByText("acme/vpc")).toBeTruthy();
    expect(within(refs).getByText("Available")).toBeTruthy();
    expect(within(refs).getByText("Yanked")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Open in Assembly Line" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Delete" })).toBeTruthy();
  });

  it("shows diagnostics and an empty references message", () => {
    const schematic = makeSchematic({
      status: { valid: false, references: [], diagnostics: [{ code: "Warning", message: "module moved" }] },
    });
    renderWithTheme(<SchematicDetail schematic={schematic} permissions={readOnly} />);

    expect(screen.getByText(/module moved/)).toBeTruthy();
    expect(screen.getByText(/No references/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Delete" })).toBeNull();
  });

  it("navigates back to the catalog after a successful delete", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(null, { status: 204 })));
    renderWithTheme(<SchematicDetail schematic={makeSchematic()} permissions={writable} />);

    fireEvent.click(screen.getByRole("button", { name: "Delete" }));
    fireEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Delete" }));

    await waitFor(() => expect(push).toHaveBeenCalledWith("/assembly/schematics"));
    expect(screen.getByText(/Schematic deleted/)).toBeTruthy();
  });
});

describe("SchematicActionBar", () => {
  it("opens the Open dialog and the Export dialog", () => {
    renderWithTheme(<SchematicActionBar schematic={makeSchematic()} permissions={readOnly} />);

    fireEvent.click(screen.getByRole("button", { name: "Open in Assembly Line" }));
    expect(screen.getByText("Open Starter Stack?")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));

    fireEvent.click(screen.getByRole("button", { name: "Export" }));
    expect(screen.getByText(/sensitive/i)).toBeTruthy();
  });
});

describe("SaveSchematicDialog", () => {
  it("lists only writable namespaces and defaults to the first", () => {
    renderWithTheme(
      <SaveSchematicDialog
        open
        permissions={writable}
        assemblyKind="Tofu"
        document={{ modules: [] }}
        onClose={() => undefined}
      />,
    );

    fireEvent.mouseDown(screen.getByRole("combobox", { name: /Namespace/ }));
    const options = screen.getAllByRole("option").map((option) => option.textContent);
    expect(options).toEqual(["acme", "team"]);
    fireEvent.click(screen.getByRole("option", { name: "team" }));
  });

  it("posts the document with the chosen namespace and reports success", async () => {
    const saved = makeSchematic();
    const fetchMock = vi.fn().mockResolvedValue(jsonResponse(saved, 201));
    vi.stubGlobal("fetch", fetchMock);
    const onSaved = vi.fn();
    const onClose = vi.fn();
    renderWithTheme(
      <SaveSchematicDialog
        open
        permissions={writable}
        assemblyKind="Tofu"
        document={{ modules: [] }}
        onSaved={onSaved}
        onClose={onClose}
      />,
    );

    fireEvent.change(screen.getByLabelText(/^Name\s*\*?$/), { target: { value: "starter" } });
    fireEvent.change(screen.getByLabelText(/^Display name/), { target: { value: "Starter Stack" } });
    fireEvent.change(screen.getByLabelText("Tags"), { target: { value: "network, starter" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => expect(onSaved).toHaveBeenCalledWith(saved));
    expect(onClose).toHaveBeenCalled();
    const body = JSON.parse(String((fetchMock.mock.calls[0][1] as RequestInit).body)) as {
      metadata: { name: string; namespace: string };
      spec: { tags: string[]; origin: { source: string } };
    };
    expect(body.metadata).toEqual({ name: "starter", namespace: "acme" });
    expect(body.spec.tags).toEqual(["network", "starter"]);
    expect(body.spec.origin.source).toBe("Canvas");
  });

  it("shows the server error and stays open on failure", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(jsonResponse({ code: "schematic_write_denied", message: "not allowed" }, 403)),
    );
    renderWithTheme(
      <SaveSchematicDialog open permissions={writable} assemblyKind="Tofu" document={{}} onClose={() => undefined} />,
    );

    fireEvent.change(screen.getByLabelText(/^Name\s*\*?$/), { target: { value: "starter" } });
    fireEvent.change(screen.getByLabelText(/^Display name/), { target: { value: "Starter" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    expect(await screen.findByText("not allowed")).toBeTruthy();
  });

  it("renders nothing when closed and parses tag input", () => {
    const { container } = renderWithTheme(
      <SaveSchematicDialog open={false} permissions={writable} assemblyKind="Tofu" document={{}} onClose={() => undefined} />,
    );

    expect(container.textContent).toBe("");
    expect(parseTagInput(" a, ,b ,, c ")).toEqual(["a", "b", "c"]);
  });
});

describe("SaveSchematicButton", () => {
  it("is hidden when the caller cannot write", () => {
    renderWithTheme(<SaveSchematicButton assemblyKind="Tofu" permissions={readOnly} getDocument={() => ({})} />);

    expect(screen.queryByRole("button", { name: "Save as Schematic" })).toBeNull();
  });

  it("shows the button for writers and opens the dialog with the live document", () => {
    const getDocument = vi.fn(() => ({ modules: [{ name: "vpc" }] }));
    renderWithTheme(
      <SaveSchematicButton
        assemblyKind="Agent"
        permissions={writable}
        getDocument={getDocument}
        getTutorial={() => true}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: "Save as Schematic" }));

    expect(getDocument).toHaveBeenCalled();
    expect(within(screen.getByRole("dialog")).getByText("Save as Schematic")).toBeTruthy();
  });
});

describe("ImportSchematicDialog", () => {
  const bundle = {
    apiVersion: "opendepot.defdev.io/v1alpha1",
    kind: "SchematicBundle",
    metadata: {
      name: "starter",
      displayName: "Starter",
      exportedAt: "2026-01-01T00:00:00Z",
      exportedFrom: { host: "h", namespace: "old", name: "starter" },
    },
    assemblyKind: "Tofu",
    schemaVersion: "opendepot.schematic.v1",
    document: { modules: [] },
    digest: "sha256:x",
  };

  function bundleFile(content: string): File {
    const file = new File([content], "starter.schematic.json", { type: "application/json" });
    Object.defineProperty(file, "text", { value: () => Promise.resolve(content) });
    return file;
  }

  it("resubmits with a namespace remap after a remap_required response", async () => {
    const candidates = { namespaces: ["old"], references: [] };
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(jsonResponse({ code: "remap_required", message: "map namespaces", candidates }, 422))
      .mockResolvedValueOnce(jsonResponse(makeSchematic(), 201));
    vi.stubGlobal("fetch", fetchMock);
    const onImported = vi.fn();
    renderWithTheme(<ImportSchematicDialog open permissions={writable} onClose={() => undefined} onImported={onImported} />);

    const fileInput = document.querySelector('input[type="file"]') as HTMLInputElement;
    fireEvent.change(fileInput, { target: { files: [bundleFile(JSON.stringify(bundle))] } });
    expect(await screen.findByLabelText("Import into namespace")).toBeTruthy();
    fireEvent.click(await screen.findByRole("button", { name: "Import to cluster" }));

    const mapping = await screen.findByLabelText("Map “old” to");
    fireEvent.mouseDown(mapping);
    fireEvent.click(screen.getByRole("option", { name: "team" }));
    fireEvent.click(screen.getByRole("button", { name: "Import with mapping" }));

    await waitFor(() => expect(onImported).toHaveBeenCalled());
    const resubmitted = JSON.parse(String((fetchMock.mock.calls[1][1] as RequestInit).body)) as {
      namespaceRemap: Record<string, string>;
    };
    expect(resubmitted.namespaceRemap).toEqual({ old: "team" });
  });

  it("opens a bundle into the local canvas without cluster write access", async () => {
    renderWithTheme(<ImportSchematicDialog open permissions={readOnly} onClose={() => undefined} />);

    const fileInput = document.querySelector('input[type="file"]') as HTMLInputElement;
    fireEvent.change(fileInput, { target: { files: [bundleFile(JSON.stringify(bundle))] } });

    expect(await screen.findByRole("button", { name: "Open in Assembly Line" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Import to cluster" })).toBeNull();
  });

  it("reports an invalid bundle file", async () => {
    renderWithTheme(<ImportSchematicDialog open permissions={writable} onClose={() => undefined} />);

    const fileInput = document.querySelector('input[type="file"]') as HTMLInputElement;
    fireEvent.change(fileInput, { target: { files: [bundleFile("{not json")] } });

    expect(await screen.findByText(/valid JSON|not a valid|Invalid/i)).toBeTruthy();
  });
});

describe("DuplicateSchematicDialog", () => {
  it("posts the duplicate to the chosen namespace", async () => {
    const fetchMock = vi.fn().mockResolvedValue(jsonResponse(makeSchematic(), 201));
    vi.stubGlobal("fetch", fetchMock);
    const onClose = vi.fn();
    renderWithTheme(
      <DuplicateSchematicDialog
        open
        schematic={makeSchematic()}
        permissions={writable}
        onClose={onClose}
        onDuplicated={() => undefined}
      />,
    );

    fireEvent.change(screen.getByLabelText("New name (optional)"), { target: { value: "starter-copy" } });
    fireEvent.click(screen.getByRole("button", { name: "Duplicate" }));

    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(String(fetchMock.mock.calls[0][0])).toMatch(/\/api\/schematics\/acme\/starter\/duplicate$/);
    expect(JSON.parse(String((fetchMock.mock.calls[0][1] as RequestInit).body))).toEqual({
      targetNamespace: "acme",
      name: "starter-copy",
    });
  });
});

describe("DeleteSchematicDialog", () => {
  it("calls onDeleted after a successful delete", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(null, { status: 204 })));
    const onDeleted = vi.fn();
    renderWithTheme(
      <DeleteSchematicDialog open schematic={makeSchematic()} onClose={() => undefined} onDeleted={onDeleted} />,
    );

    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Delete" }));

    await waitFor(() => expect(onDeleted).toHaveBeenCalled());
  });
});

describe("ExportSchematicDialog", () => {
  it("downloads the bundle with the server filename", async () => {
    const response = new Response('{"kind":"SchematicBundle"}', {
      status: 200,
      headers: { "Content-Disposition": 'attachment; filename="starter.schematic.json"' },
    });
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(response));
    const click = vi.fn();
    const createObjectURL = vi.fn(() => "blob:mock");
    const revokeObjectURL = vi.fn();
    Object.assign(URL, { createObjectURL, revokeObjectURL });
    const anchor = document.createElement("a");
    anchor.click = click;
    const originalCreateElement = document.createElement.bind(document);
    vi.spyOn(document, "createElement").mockImplementation((tag: string, options?: ElementCreationOptions) =>
      tag === "a" ? anchor : originalCreateElement(tag, options),
    );

    renderWithTheme(<ExportSchematicDialog open schematic={makeSchematic()} onClose={() => undefined} />);
    fireEvent.click(screen.getByRole("button", { name: "Download bundle" }));

    await waitFor(() => expect(click).toHaveBeenCalled());
    expect(anchor.download).toBe("starter.schematic.json");
    expect(revokeObjectURL).toHaveBeenCalledWith("blob:mock");
  });
});

describe("OpenSchematicDialog and handoff", () => {
  it("opens a Tofu schematic in the canvas, writing the handoff key and navigating", () => {
    renderWithTheme(<OpenSchematicDialog open schematic={makeSchematic()} onClose={() => undefined} />);

    fireEvent.click(screen.getByRole("button", { name: "Open in Assembly Line" }));

    expect(window.localStorage.getItem(TOFU_HANDOFF_STORAGE_KEY)).toContain("assembly.export.v1");
    expect(window.localStorage.getItem("opendepot:assembly:kind")).toBe("tofu");
    expect(push).toHaveBeenCalledWith("/assembly");
  });

  it("opens an Agent schematic by storing its agent document", () => {
    openSchematicInCanvas("Agent", { nodes: [], links: [], target: "copilot" }, false);

    expect(window.localStorage.getItem("opendepot:assembly:kind")).toBe("agent");
    expect(window.localStorage.getItem("opendepot:assembly:agent:v1")).toContain("\"target\":\"copilot\"");
  });

  it("parses bundle text and rejects malformed bundles", () => {
    expect(
      parseBundleText(
        JSON.stringify({
          kind: "SchematicBundle",
          schemaVersion: "opendepot.schematic.v1",
          assemblyKind: "Tofu",
          metadata: { name: "starter" },
          document: {},
        }),
      ).kind,
    ).toBe("SchematicBundle");
    expect(() => parseBundleText("{}")).toThrow();
    expect(() => parseBundleText("nope")).toThrow();
  });

  it("derives agent documents only for Agent schematics", () => {
    expect(agentDocumentFromSchematic(makeSchematic())).toBeNull();
    expect(agentDocumentFromSchematic(agentStale)).not.toBeNull();
  });

  it("builds display names and triggers downloads through an object URL", () => {
    expect(schematicDisplayName(makeSchematic())).toBe("Starter Stack");
    expect(schematicDisplayName(makeSchematic({ spec: { ...makeSchematic().spec, displayName: "" } } as Partial<Schematic>))).toBe("starter");
    const createObjectURL = vi.fn(() => "blob:x");
    const revokeObjectURL = vi.fn();
    Object.assign(URL, { createObjectURL, revokeObjectURL });
    const click = vi.fn();
    const anchor = document.createElement("a");
    anchor.click = click;
    vi.spyOn(document, "createElement").mockReturnValueOnce(anchor);

    downloadBlob(new Blob(["x"]), "x.json");

    expect(click).toHaveBeenCalled();
    expect(revokeObjectURL).toHaveBeenCalledWith("blob:x");
  });
});
