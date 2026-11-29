import type { Node } from "reactflow";
import { getSchematic, SCHEMATICS_BROWSER_BASE, type Schematic } from "@/lib/schematicsApi";
import type { RawNodeData } from "../assembly/AssemblyCanvas";
import { parseAgentDocument } from "../assembly/agent/storage";
import type { AgentDocument, AgentNode } from "../assembly/agent/types";
import type { SampleJevAdvice, TourStep, TourTrackId } from "./types";

export const TOFU_TUTORIAL_NAME = "tutorial-tofu-basics";
export const AGENT_TUTORIAL_NAME = "tutorial-agent-basics";
/** Built-in schematics live in the platform namespace. */
const TUTORIAL_NAMESPACE = "platform";

export const TOUR_BROWSE_SCHEMATICS_HREF = "/assembly/schematics";

/** Step that renders the labeled sample Jev advice card. */
export const SAMPLE_JEV_ADVICE_STEP_ID = "agent-ask-jev";

export const SAMPLE_JEV_ADVICE: SampleJevAdvice = {
  badge: "Sample",
  modes: [
    { mode: "subagent", percent: 78 },
    { mode: "parallel", percent: 16 },
    { mode: "handoff", percent: 6 },
  ],
  note: "Live Jev runs when enabled. These percentages are fixed sample values for this tour.",
};

/**
 * Embedded Tofu tutorial canvas. Mirrors `tutorial-tofu-basics` so the tour works
 * offline. Placeholder modules are samples and cannot be exported until replaced.
 */
export const TOFU_TUTORIAL_NODES: Node<RawNodeData>[] = [
  {
    id: "bucket-names",
    type: "variable",
    position: { x: 80, y: 120 },
    data: {
      kind: "variable",
      name: "bucket_names",
      type: { kind: "set", element: { kind: "string" } },
      description: "Names of the buckets to create.",
      validations: [],
      hasDefault: false,
      default: { kind: "scalar", literal: "" },
    },
  },
  {
    id: "s3-bucket",
    type: "module",
    position: { x: 420, y: 90 },
    data: {
      kind: "module",
      namespace: "acme",
      name: "s3-bucket",
      version: "1.2.3",
      instanceName: "buckets",
      grade: "full",
      variables: [{ name: "bucket_name", type: "string", required: true, description: "Name of the bucket." }],
      outputs: [{ name: "bucket_arn", type: "string", confidence: "exact" }],
      requiredProviders: [{ localName: "aws", source: "hashicorp/aws", versionConstraint: ">= 6.0.0" }],
      providerBindings: { aws: { providerNodeId: "aws" } },
      values: {
        bucket_name: { kind: "scalar", value: { mode: "literal", literal: "each.value" } },
      },
      optionalFieldVisibility: {},
      multiplicity: { kind: "for_each", variableNodeId: "bucket-names" },
      loading: false,
      error: null,
    },
  },
  {
    id: "aws",
    type: "provider",
    position: { x: 420, y: 440 },
    data: {
      kind: "provider",
      namespace: "hashicorp",
      name: "aws",
      version: "6.60.0",
      providerNamespace: "hashicorp",
      providerName: "aws",
      localName: "aws",
      alias: "",
      schema: {},
      configuration: {
        arguments: { region: { mode: "literal", literal: "\"us-east-1\"" } },
        blocks: {},
      },
      loading: false,
      error: null,
    },
  },
];

/** Embedded Agent tutorial graph. Every node is a placeholder sample. */
export const AGENT_TUTORIAL_DOCUMENT: AgentDocument = {
  target: "copilot",
  tutorial: true,
  nodes: [
    { id: "release-captain", kind: "agent", ref: { namespace: "acme", name: "release-captain", version: "1.0.0" }, entry: true, label: "Plans the release", placeholder: true },
    { id: "security-reviewer", kind: "agent", ref: { namespace: "acme", name: "security-reviewer", version: "2.0.0" }, label: "Reviews the release for security issues", placeholder: true },
    { id: "changelog-writer", kind: "agent", ref: { namespace: "acme", name: "changelog-writer", version: "1.0.0" }, label: "Writes the changelog", placeholder: true },
    { id: "dependency-scanner", kind: "agent", ref: { namespace: "acme", name: "dependency-scanner", version: "0.4.0" }, label: "Scans dependencies", placeholder: true },
    { id: "changelog-skill", kind: "skill", ref: { namespace: "acme", name: "changelog", version: "0.3.2" }, label: "Changelog format", placeholder: true },
    { id: "github", kind: "mcpServer", ref: { namespace: "acme", name: "github", version: "1.0.0" }, label: "GitHub", placeholder: true },
  ],
  links: [
    { id: "calls-github", from: "release-captain", to: "github", type: "calls", tools: ["list_issues", "get_pull_request"] },
    { id: "delegate-review", from: "release-captain", to: "security-reviewer", type: "delegates", mode: "subagent", context: "summary" },
    { id: "delegate-scan", from: "release-captain", to: "dependency-scanner", type: "delegates", mode: "parallel", context: "outputs", outputs: ["findings"], group: "research" },
    { id: "delegate-write", from: "release-captain", to: "changelog-writer", type: "delegates", mode: "handoff", context: "task-only" },
    { id: "delegate-review-from-writer", from: "changelog-writer", to: "security-reviewer", type: "delegates", mode: "subagent", context: "summary" },
    { id: "retry-review", from: "security-reviewer", to: "changelog-writer", type: "retry", maxIterations: 3, until: "all review comments are resolved" },
    { id: "uses-changelog", from: "changelog-writer", to: "changelog-skill", type: "uses" },
  ],
};

export const TOFU_TUTORIAL_STEPS: TourStep[] = [
  {
    id: "tofu-palette",
    track: "tofu",
    anchor: "palette",
    title: "Pick modules from the palette",
    body: "Click a module in the palette to add it to the canvas, or drag it onto the canvas. Providers and variables are added the same way.",
  },
  {
    id: "tofu-variable",
    track: "tofu",
    anchor: "variable-node",
    title: "Declare a variable and its type",
    body: "bucket_names is a variable of type set(string). Rename it, change its type, or add a description and validations from the node.",
  },
  {
    id: "tofu-module",
    track: "tofu",
    anchor: "module-node",
    title: "A module node is a sample",
    body: "This acme/s3-bucket module is a placeholder. Swap it for a published module from the registry before you export.",
  },
  {
    id: "tofu-wiring",
    track: "tofu",
    anchor: "module-inputs",
    title: "Wire inputs to values",
    body: "Open Inputs to set each module input. Pick a literal, or reference a variable or another module's output.",
  },
  {
    id: "tofu-for-each",
    track: "tofu",
    anchor: "for-each",
    title: "Repeat a module with for_each",
    body: "The for_each chip repeats the module once per element of bucket_names. Inside the module, each.value holds the current element.",
  },
  {
    id: "tofu-provider",
    track: "tofu",
    anchor: "provider-binding",
    title: "Bind a provider",
    body: "The aws provider node supplies the region and credentials. Bind it from the module's Providers row so the generated HCL uses it.",
  },
  {
    id: "tofu-hcl",
    track: "tofu",
    anchor: "module-node",
    title: "Preview the generated HCL",
    body: "Every node maps to HCL. Changes you make in the node are reflected in the module block the export writes.",
  },
  {
    id: "tofu-export",
    track: "tofu",
    anchor: "save-export",
    title: "Validate and export",
    body: "Export validates the canvas and writes OpenTofu files. Placeholder modules block export until you replace them with real resources.",
  },
];

export const AGENT_TUTORIAL_STEPS: TourStep[] = [
  {
    id: "agent-entry",
    track: "agent",
    anchor: "agent-entry",
    title: "Start from the entry agent",
    body: "release-captain is the entry agent. Exactly one agent must be the entry, and every other node must be reachable from it.",
  },
  {
    id: "agent-skill",
    track: "agent",
    anchor: "agent-skill",
    title: "Attach a skill",
    body: "The changelog skill is a reusable instruction set. The writer uses it through a uses link.",
  },
  {
    id: "agent-mcp",
    track: "agent",
    anchor: "agent-mcp",
    title: "Expose an MCP server with a tool allow-list",
    body: "The GitHub MCP server is linked with a calls link. Only the listed tools, list_issues and get_pull_request, are allowed.",
  },
  {
    id: "agent-subagent",
    track: "agent",
    anchor: "agent-subagent",
    title: "Delegate to a subagent",
    body: "A subagent link hands a task to a reviewer and returns a summary. Pick a mode and context to control what it sees.",
  },
  {
    id: "agent-ask-jev",
    track: "agent",
    anchor: "agent-ask-jev",
    title: "Ask Jev for advice",
    body: "Ask Jev suggests a delegation mode and flags risks for each delegate link. Advice shown in this tutorial is labeled as sample output.",
  },
  {
    id: "agent-parallel",
    track: "agent",
    anchor: "agent-parallel",
    title: "Run work in a parallel group",
    body: "Delegate links that share a group name run in parallel. The scanner runs alongside the other research work.",
  },
  {
    id: "agent-retry",
    track: "agent",
    anchor: "agent-retry",
    title: "Bound a retry loop",
    body: "The retry link sends the writer back for another pass when review fails. maxIterations: 3 caps the loop so it always ends.",
  },
  {
    id: "agent-validation",
    track: "agent",
    anchor: "agent-validation",
    title: "Check validation",
    body: "The validation list shows problems such as missing entries, delegate cycles, and limits that are exceeded. Fix them before you export.",
  },
  {
    id: "agent-export",
    track: "agent",
    anchor: "agent-export",
    title: "Preview the export",
    body: "Export shows the agent files for your chosen target. Placeholder agents block export until you replace them with real resources.",
  },
];

export const TOUR_STEPS: TourStep[] = [...TOFU_TUTORIAL_STEPS, ...AGENT_TUTORIAL_STEPS];

export function stepsForTrack(track: TourTrackId): TourStep[] {
  return track === "tofu" ? TOFU_TUTORIAL_STEPS : AGENT_TUTORIAL_STEPS;
}

/** Shared final-step actions copy. */
export const TOUR_REPLACE_PLACEHOLDERS_LABEL = "Replace placeholders with real resources";
export const TOUR_BROWSE_SCHEMATICS_LABEL = "Browse Schematics";

/**
 * Tries the server copy of the Agent tutorial. Resolves null on any failure so
 * callers can keep the embedded draft. Callers apply the embedded draft first so
 * the tour starts instantly.
 */
export async function fetchAgentTutorialDocument(): Promise<AgentDocument | null> {
  try {
    const schematic: Schematic = await getSchematic(TUTORIAL_NAMESPACE, AGENT_TUTORIAL_NAME, {
      base: SCHEMATICS_BROWSER_BASE,
    });
    if (schematic.spec.assemblyKind !== "Agent") {
      return null;
    }
    const doc = parseAgentDocument(JSON.stringify(schematic.spec.document));
    if (doc.nodes.length === 0) {
      return null;
    }
    const nodes: AgentNode[] = doc.nodes.map((node) => ({ ...node, placeholder: Boolean(node.placeholder) }));
    return { ...doc, nodes, tutorial: true };
  } catch {
    return null;
  }
}
