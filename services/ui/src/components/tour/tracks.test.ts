// @vitest-environment jsdom

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { getSchematic, type Schematic } from "@/lib/schematicsApi";
import {
  AGENT_TUTORIAL_DOCUMENT,
  AGENT_TUTORIAL_NAME,
  AGENT_TUTORIAL_STEPS,
  TOFU_TUTORIAL_NAME,
  TOFU_TUTORIAL_NODES,
  TOFU_TUTORIAL_STEPS,
  TOUR_BROWSE_SCHEMATICS_HREF,
  TOUR_BROWSE_SCHEMATICS_LABEL,
  TOUR_REPLACE_PLACEHOLDERS_LABEL,
  TOUR_STEPS,
  fetchAgentTutorialDocument,
  stepsForTrack,
} from "./tracks";

vi.mock("@/lib/schematicsApi", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/schematicsApi")>();
  return { ...actual, getSchematic: vi.fn() };
});

const getSchematicMock = vi.mocked(getSchematic);

function schematicFixture(overrides: Partial<Schematic["spec"]>): Schematic {
  return {
    metadata: { name: AGENT_TUTORIAL_NAME, namespace: "platform" },
    spec: {
      assemblyKind: "Agent",
      schemaVersion: "opendepot.schematic.v1",
      displayName: "Agent basics",
      tutorial: true,
      document: {
        target: "copilot",
        tutorial: true,
        nodes: [
          { id: "server-entry", kind: "agent", ref: { namespace: "acme", name: "server-entry", version: "1.0.0" }, entry: true, label: "Entry", placeholder: true },
          { id: "server-skill", kind: "skill", ref: { namespace: "acme", name: "skill", version: "0.1.0" }, label: "Skill" },
        ],
        links: [{ id: "server-uses", from: "server-entry", to: "server-skill", type: "uses" }],
      },
      ...overrides,
    },
  };
}

describe("tour tracks", () => {
  describe("Tofu basics track", () => {
    it("has eight steps in order", () => {
      expect(TOFU_TUTORIAL_STEPS).toHaveLength(8);
      expect(TOFU_TUTORIAL_STEPS.map((step) => step.id)).toEqual([
        "tofu-palette",
        "tofu-variable",
        "tofu-module",
        "tofu-wiring",
        "tofu-for-each",
        "tofu-provider",
        "tofu-hcl",
        "tofu-export",
      ]);
    });

    it("tags every step with the tofu track and a data-tour anchor", () => {
      for (const step of TOFU_TUTORIAL_STEPS) {
        expect(step.track).toBe("tofu");
        expect(step.anchor.length).toBeGreaterThan(0);
        expect(step.title.length).toBeGreaterThan(0);
        expect(step.body.length).toBeGreaterThan(0);
      }
    });

    it("embeds a placeholder variable, module, and provider node", () => {
      const byKind = Object.fromEntries(TOFU_TUTORIAL_NODES.map((node) => [node.data.kind, node]));
      expect(TOFU_TUTORIAL_NODES).toHaveLength(3);
      expect(byKind.variable.type).toBe("variable");
      expect(byKind.variable.data).toMatchObject({ name: "bucket_names", type: { kind: "set", element: { kind: "string" } } });
      expect(byKind.module.type).toBe("module");
      expect(byKind.module.data).toMatchObject({
        namespace: "acme",
        name: "s3-bucket",
        multiplicity: { kind: "for_each", variableNodeId: "bucket-names" },
        providerBindings: { aws: { providerNodeId: "aws" } },
      });
      expect(byKind.provider.type).toBe("provider");
      expect(byKind.provider.data).toMatchObject({ namespace: "hashicorp", name: "aws", localName: "aws" });
    });

    it("wires the module to the variable and provider node ids that exist in the draft", () => {
      const ids = new Set(TOFU_TUTORIAL_NODES.map((node) => node.id));
      const moduleData = TOFU_TUTORIAL_NODES.find((node) => node.data.kind === "module")?.data;
      if (moduleData?.kind !== "module") {
        throw new Error("Tofu tutorial draft is missing its module node");
      }
      if (moduleData.multiplicity.kind !== "for_each") {
        throw new Error("Tofu tutorial module should iterate with for_each");
      }
      const variableNodeId = moduleData.multiplicity.variableNodeId;
      expect(variableNodeId !== null && ids.has(variableNodeId)).toBe(true);
      const providerNodeId = moduleData.providerBindings.aws?.providerNodeId;
      expect(providerNodeId !== null && providerNodeId !== undefined && ids.has(providerNodeId)).toBe(true);
    });

    it("names the tutorial schematic", () => {
      expect(TOFU_TUTORIAL_NAME).toBe("tutorial-tofu-basics");
    });
  });

  describe("Agent basics track", () => {
    it("has nine steps in order", () => {
      expect(AGENT_TUTORIAL_STEPS).toHaveLength(9);
      expect(AGENT_TUTORIAL_STEPS.map((step) => step.id)).toEqual([
        "agent-entry",
        "agent-skill",
        "agent-mcp",
        "agent-subagent",
        "agent-ask-jev",
        "agent-parallel",
        "agent-retry",
        "agent-validation",
        "agent-export",
      ]);
    });

    it("tags every step with the agent track and a data-tour anchor", () => {
      for (const step of AGENT_TUTORIAL_STEPS) {
        expect(step.track).toBe("agent");
        expect(step.anchor.length).toBeGreaterThan(0);
      }
    });

    it("labels the Ask Jev step's advice as sample output", () => {
      const askJev = AGENT_TUTORIAL_STEPS.find((step) => step.id === "agent-ask-jev");
      expect(askJev?.body).toContain("labeled as sample output");
    });

    it("embeds a tutorial document where every node is a placeholder", () => {
      expect(AGENT_TUTORIAL_DOCUMENT.tutorial).toBe(true);
      expect(AGENT_TUTORIAL_DOCUMENT.target).toBe("copilot");
      expect(AGENT_TUTORIAL_DOCUMENT.nodes).toHaveLength(6);
      expect(AGENT_TUTORIAL_DOCUMENT.nodes.every((node) => node.placeholder === true)).toBe(true);
      expect(AGENT_TUTORIAL_DOCUMENT.nodes.filter((node) => node.entry)).toHaveLength(1);
    });

    it("embeds a link for each relationship kind the steps describe", () => {
      const types = new Set(AGENT_TUTORIAL_DOCUMENT.links.map((link) => link.type));
      expect(types).toEqual(new Set(["calls", "delegates", "retry", "uses"]));
      expect(AGENT_TUTORIAL_DOCUMENT.links.find((link) => link.type === "retry")).toMatchObject({ maxIterations: 3 });
    });

    it("names the tutorial schematic", () => {
      expect(AGENT_TUTORIAL_NAME).toBe("tutorial-agent-basics");
    });
  });

  describe("shared step helpers", () => {
    it("combines both tracks into TOUR_STEPS", () => {
      expect(TOUR_STEPS).toHaveLength(17);
      expect(new Set(TOUR_STEPS.map((step) => step.id)).size).toBe(17);
    });

    it("selects the step list for each track", () => {
      expect(stepsForTrack("tofu")).toBe(TOFU_TUTORIAL_STEPS);
      expect(stepsForTrack("agent")).toBe(AGENT_TUTORIAL_STEPS);
    });

    it("exposes the final-step action copy", () => {
      expect(TOUR_REPLACE_PLACEHOLDERS_LABEL).toBe("Replace placeholders with real resources");
      expect(TOUR_BROWSE_SCHEMATICS_LABEL).toBe("Browse Schematics");
      expect(TOUR_BROWSE_SCHEMATICS_HREF).toBe("/assembly/schematics");
    });
  });

  describe("fetchAgentTutorialDocument", () => {
    beforeEach(() => {
      getSchematicMock.mockReset();
    });

    afterEach(() => {
      vi.restoreAllMocks();
    });

    it("loads the platform tutorial schematic from the browser base", async () => {
      getSchematicMock.mockResolvedValue(schematicFixture({}));

      await fetchAgentTutorialDocument();

      expect(getSchematicMock).toHaveBeenCalledWith("platform", AGENT_TUTORIAL_NAME, { base: "/api/schematics" });
    });

    it("returns the server copy as a tutorial document with placeholder flags normalized", async () => {
      getSchematicMock.mockResolvedValue(schematicFixture({}));

      const doc = await fetchAgentTutorialDocument();

      expect(doc).not.toBeNull();
      expect(doc?.tutorial).toBe(true);
      expect(doc?.nodes.map((node) => node.id)).toEqual(["server-entry", "server-skill"]);
      expect(doc?.nodes[0].placeholder).toBe(true);
      expect(doc?.nodes[1].placeholder).toBe(false);
      expect(doc?.links.map((link) => link.id)).toEqual(["server-uses"]);
    });

    it("returns null when the schematic is a Tofu document", async () => {
      getSchematicMock.mockResolvedValue(schematicFixture({ assemblyKind: "Tofu" }));
      await expect(fetchAgentTutorialDocument()).resolves.toBeNull();
    });

    it("returns null when the server document has no nodes", async () => {
      getSchematicMock.mockResolvedValue(
        schematicFixture({ document: { target: "copilot", nodes: [], links: [] } }),
      );
      await expect(fetchAgentTutorialDocument()).resolves.toBeNull();
    });

    it("returns null when the server request fails", async () => {
      getSchematicMock.mockRejectedValue(new Error("upstream unavailable"));
      await expect(fetchAgentTutorialDocument()).resolves.toBeNull();
    });
  });
});
