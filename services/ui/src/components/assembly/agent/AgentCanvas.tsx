"use client";

import * as React from "react";
import ReactFlow, {
  Background,
  Controls,
  MiniMap,
  Panel,
  ReactFlowProvider,
  useNodesInitialized,
  useNodesState,
  useReactFlow,
  type Connection,
  type Edge,
  type EdgeChange,
  type EdgeTypes,
  type Node,
  type NodeChange,
  type NodeTypes,
} from "reactflow";
import "reactflow/dist/style.css";
import Box from "@mui/material/Box";
import Button from "@mui/material/Button";
import Dialog from "@mui/material/Dialog";
import DialogActions from "@mui/material/DialogActions";
import DialogContent from "@mui/material/DialogContent";
import DialogTitle from "@mui/material/DialogTitle";
import Divider from "@mui/material/Divider";
import IconButton from "@mui/material/IconButton";
import Popover from "@mui/material/Popover";
import Stack from "@mui/material/Stack";
import Tooltip from "@mui/material/Tooltip";
import Typography from "@mui/material/Typography";
import AccountTreeOutlined from "@mui/icons-material/AccountTreeOutlined";
import AutoAwesome from "@mui/icons-material/AutoAwesome";
import CheckCircleOutline from "@mui/icons-material/CheckCircleOutline";
import ChevronLeftIcon from "@mui/icons-material/ChevronLeft";
import ChevronRightIcon from "@mui/icons-material/ChevronRight";
import DeleteSweepIcon from "@mui/icons-material/DeleteSweep";
import DownloadIcon from "@mui/icons-material/Download";
import ErrorOutline from "@mui/icons-material/ErrorOutline";
import WarningAmberOutlined from "@mui/icons-material/WarningAmberOutlined";
import type { BrowseResource } from "@/lib/api";
import { TOGGLE_NODE_MAP_EVENT } from "@/components/MobileMapButton";
import { SaveSchematicButton } from "@/components/schematics/SaveSchematicButton";
import { READ_ONLY_PERMISSIONS, type SchematicPermissions } from "@/lib/schematicsApi";
import { adviseAgentAssembly } from "./api";
import AgentFlowNode, { type AgentNodeData } from "./AgentNode";
import AgentInspector, { type AgentInspectorSelection } from "./AgentInspector";
import AgentLinkEdge, { type AgentLinkEdgeData } from "./AgentLinkEdge";
import AgentPalette, { AGENT_PALETTE_DRAG_TYPE, type AgentPaletteDragPayload } from "./AgentPalette";
import { DiagnosticList, ExportAgentDialog } from "./AgentPanels";
import {
  AGENT_NODE_ESTIMATED_HEIGHT,
  AGENT_NODE_WIDTH,
  autoLayoutAgentGraph,
  findOpenPosition,
  reachableFromEntry,
} from "./layout";
import { DEFAULT_LINK_TYPE, NODE_ID_PREFIX, linkDefaults, nextId, nodeDisplayName, retypeLink } from "./links";
import { loadAgentDocument, loadAgentLayout, saveAgentDocument, type AgentCanvasLayout } from "./storage";
import {
  EMPTY_AGENT_DOCUMENT,
  type AgentAdvisory,
  type AgentDelegateMode,
  type AgentDiagnostic,
  type AgentDocument,
  type AgentLink,
  type AgentLinkType,
  type AgentNode,
  type AgentNodeKind,
} from "./types";
import { validateAgentDocument } from "./validate";

/** Dispatched by the guided tour after it writes an agent tutorial draft to storage. */
export const TOUR_RELOAD_AGENT_EVENT = "opendepot:assembly:tour-reload-agent";

const FLOW_NODE_TYPE = "agentNode";
const FLOW_EDGE_TYPE = "agentLink";
const nodeTypes: NodeTypes = { [FLOW_NODE_TYPE]: AgentFlowNode };
const edgeTypes: EdgeTypes = { [FLOW_EDGE_TYPE]: AgentLinkEdge };
const FIT_VIEW_OPTIONS = { padding: 0.2, maxZoom: 1 };

export interface AgentCanvasProps {
  agents: BrowseResource[];
  skills: BrowseResource[];
  mcpServers: BrowseResource[];
  /** Server-resolved Schematic permissions. Defaults to read-only, which hides Save as Schematic. */
  schematicPermissions?: SchematicPermissions;
}

type FlowNode = Node<Record<string, never>>;

/** Positions come from the stored layout first, then from the automatic layout for any node without one. */
function toFlowNodes(doc: AgentDocument, stored: AgentCanvasLayout): FlowNode[] {
  const auto = autoLayoutAgentGraph(doc).positions;
  return doc.nodes.map((node) => ({
    id: node.id,
    type: FLOW_NODE_TYPE,
    position: stored[node.id] ?? auto[node.id] ?? { x: 0, y: 0 },
    data: {},
  }));
}

function layoutOf(nodes: FlowNode[]): AgentCanvasLayout {
  return Object.fromEntries(nodes.map((node) => [node.id, { x: node.position.x, y: node.position.y }]));
}

function plural(count: number, one: string, many: string): string {
  return `${count} ${count === 1 ? one : many}`;
}

/** One line on each node that says what it is wired to, so the graph reads without opening the inspector. */
function nodeSummary(node: AgentNode, links: AgentLink[], names: Map<string, string>): string | null {
  if (node.kind === "agent") {
    const outgoing = links.filter((link) => link.from === node.id);
    const count = (type: AgentLinkType) => outgoing.filter((link) => link.type === type).length;
    const parts = [
      count("uses") > 0 ? plural(count("uses"), "skill", "skills") : null,
      count("calls") > 0 ? `${count("calls")} MCP` : null,
      count("delegates") > 0 ? plural(count("delegates"), "delegate", "delegates") : null,
    ].filter((part): part is string => part !== null);
    return parts.length > 0 ? parts.join(" · ") : null;
  }
  const sources = links.filter((link) => link.to === node.id).map((link) => names.get(link.from) ?? link.from);
  if (sources.length === 0) return null;
  const verb = node.kind === "skill" ? "Used by" : "Called by";
  return sources.length <= 2 ? `${verb} ${sources.join(", ")}` : `${verb} ${sources.length} agents`;
}

function diagnosticSelection(item: AgentDiagnostic): AgentInspectorSelection | null {
  if (item.path?.startsWith("links/")) return { type: "link", id: item.path.slice("links/".length) };
  if (item.nodeId) return { type: "node", id: item.nodeId };
  return null;
}

function isBlocking(item: AgentDiagnostic): boolean {
  return (item.severity ?? "error") === "error";
}

function AgentCanvasInner({ agents, skills, mcpServers, schematicPermissions }: AgentCanvasProps) {
  const [doc, setDoc] = React.useState<AgentDocument>(EMPTY_AGENT_DOCUMENT);
  const [flowNodes, setFlowNodes, onFlowNodesChange] = useNodesState<Record<string, never>>([]);
  const [loaded, setLoaded] = React.useState(false);
  const [selection, setSelection] = React.useState<AgentInspectorSelection | null>(null);
  const [resourceMenuOpen, setResourceMenuOpen] = React.useState(false);
  const [desktopMenuOpen, setDesktopMenuOpen] = React.useState(true);
  const [mobileMapOpen, setMobileMapOpen] = React.useState(false);
  const [validationAnchor, setValidationAnchor] = React.useState<HTMLElement | null>(null);
  const [clearConfirmationOpen, setClearConfirmationOpen] = React.useState(false);
  const [exportOpen, setExportOpen] = React.useState(false);
  const [advisories, setAdvisories] = React.useState<AgentAdvisory[]>([]);
  const [jevModel, setJevModel] = React.useState<string>("jev");
  const [jevError, setJevError] = React.useState<string | null>(null);
  const [jevNotice, setJevNotice] = React.useState<string | null>(null);
  const [jevBusy, setJevBusy] = React.useState(false);
  const wrapperRef = React.useRef<HTMLDivElement>(null);
  const pendingFitRef = React.useRef(false);
  const nodesInitialized = useNodesInitialized();
  const { screenToFlowPosition, fitView, getNode, setCenter, getZoom } = useReactFlow();

  const hydrate = React.useCallback(() => {
    const next = loadAgentDocument();
    setDoc(next);
    setFlowNodes(toFlowNodes(next, loadAgentLayout()));
    setSelection(null);
    setAdvisories([]);
    setJevError(null);
    setJevNotice(null);
    pendingFitRef.current = true;
  }, [setFlowNodes]);

  React.useEffect(() => {
    hydrate();
    setLoaded(true);
  }, [hydrate]);

  // The guided tour writes an agent tutorial draft to storage and asks the canvas to reload it.
  React.useEffect(() => {
    window.addEventListener(TOUR_RELOAD_AGENT_EVENT, hydrate);
    return () => window.removeEventListener(TOUR_RELOAD_AGENT_EVENT, hydrate);
  }, [hydrate]);

  React.useEffect(() => {
    const toggleNodeMap = () => setMobileMapOpen((open) => !open);
    window.addEventListener(TOGGLE_NODE_MAP_EVENT, toggleNodeMap);
    return () => window.removeEventListener(TOGGLE_NODE_MAP_EVENT, toggleNodeMap);
  }, []);

  React.useEffect(() => {
    if (loaded) {
      saveAgentDocument(doc, layoutOf(flowNodes));
    }
  }, [doc, flowNodes, loaded]);

  // Fit the view once the nodes of a freshly loaded or re-laid-out graph have been measured. fitView returns
  // false while no node has dimensions yet, so the request stays pending until measurement finishes.
  React.useEffect(() => {
    if (pendingFitRef.current && nodesInitialized && flowNodes.length > 0 && fitView(FIT_VIEW_OPTIONS)) {
      pendingFitRef.current = false;
    }
  }, [nodesInitialized, flowNodes, fitView]);

  const diagnostics = React.useMemo(() => validateAgentDocument(doc), [doc]);
  const reachable = React.useMemo(() => reachableFromEntry(doc), [doc]);
  const names = React.useMemo(() => new Map(doc.nodes.map((node) => [node.id, nodeDisplayName(node)])), [doc.nodes]);
  const hasEntry = doc.nodes.some((node) => node.kind === "agent" && node.entry);
  const hasPlaceholder = doc.nodes.some((node) => node.placeholder);
  const linkIds = React.useMemo(() => new Set(doc.links.map((link) => link.id)), [doc.links]);
  const visibleAdvisories = React.useMemo(() => advisories.filter((item) => linkIds.has(item.linkId)), [advisories, linkIds]);
  const canAskJev = doc.links.some((link) => link.type === "delegates" || link.type === "retry");
  const errorCount = diagnostics.filter(isBlocking).length;
  const warningCount = diagnostics.length - errorCount;

  const removeNodes = React.useCallback(
    (ids: string[]) => {
      const removed = new Set(ids);
      setDoc((current) => ({
        ...current,
        nodes: current.nodes.filter((node) => !removed.has(node.id)),
        links: current.links.filter((link) => !removed.has(link.from) && !removed.has(link.to)),
      }));
      setFlowNodes((nodes) => nodes.filter((node) => !removed.has(node.id)));
      setSelection((current) => (current?.type === "node" && removed.has(current.id) ? null : current));
    },
    [setFlowNodes],
  );

  const removeLinks = React.useCallback((ids: string[]) => {
    const removed = new Set(ids);
    setDoc((current) => ({ ...current, links: current.links.filter((link) => !removed.has(link.id)) }));
    setSelection((current) => (current?.type === "link" && removed.has(current.id) ? null : current));
  }, []);

  const toggleEntry = React.useCallback((nodeId: string) => {
    setDoc((current) => ({
      ...current,
      nodes: current.nodes.map((node) =>
        node.kind !== "agent" ? node : { ...node, entry: node.id === nodeId ? !node.entry : false },
      ),
    }));
  }, []);

  const updateLink = (linkId: string, patch: Partial<AgentLink>) => {
    setDoc((current) => ({
      ...current,
      links: current.links.map((link) => (link.id === linkId ? { ...link, ...patch } : link)),
    }));
  };

  const changeLinkType = (linkId: string, type: AgentLinkType) => {
    setDoc((current) => ({
      ...current,
      links: current.links.map((link) => (link.id === linkId ? retypeLink(link, type) : link)),
    }));
  };

  /** The open slot nearest the middle of the visible canvas, so clicked palette items never stack. */
  const openPositionInView = (nodes: FlowNode[]) => {
    const rect = wrapperRef.current?.getBoundingClientRect();
    const center = rect
      ? screenToFlowPosition({ x: rect.left + rect.width / 2, y: rect.top + rect.height / 2 })
      : { x: 0, y: 0 };
    const occupied = nodes.map((node) => ({
      x: node.position.x,
      y: node.position.y,
      width: node.width ?? AGENT_NODE_WIDTH,
      height: node.height ?? AGENT_NODE_ESTIMATED_HEIGHT,
    }));
    return findOpenPosition({ x: center.x - AGENT_NODE_WIDTH / 2, y: center.y - AGENT_NODE_ESTIMATED_HEIGHT / 2 }, occupied);
  };

  const addNode = (resource: BrowseResource, kind: AgentNodeKind, position?: { x: number; y: number }) => {
    const id = nextId(NODE_ID_PREFIX[kind], new Set(doc.nodes.map((node) => node.id)));
    const makeEntry = kind === "agent" && !doc.nodes.some((node) => node.kind === "agent" && node.entry);
    const node: AgentNode = {
      id,
      kind,
      ref: { namespace: resource.namespace, name: resource.name, version: resource.latestVersion },
      label: resource.name,
      ...(makeEntry ? { entry: true } : {}),
    };
    setDoc((current) => ({ ...current, nodes: [...current.nodes, node] }));
    setFlowNodes((nodes) => [
      ...nodes,
      { id, type: FLOW_NODE_TYPE, position: position ?? openPositionInView(nodes), data: {} },
    ]);
    if (doc.nodes.length === 0) pendingFitRef.current = true;
    setResourceMenuOpen(false);
  };

  const existingLink = (from: string, to: string, type: AgentLinkType) =>
    doc.links.find(
      (link) =>
        link.from === from &&
        link.to === to &&
        (link.type === type || (type === "delegates" && link.type === "retry")),
    );

  const isValidConnection = (connection: Connection) => {
    if (!connection.source || !connection.target || connection.source === connection.target) return false;
    if (connection.targetHandle !== "in") return false;
    const source = doc.nodes.find((node) => node.id === connection.source);
    const target = doc.nodes.find((node) => node.id === connection.target);
    if (source?.kind !== "agent" || !target) return false;
    return !existingLink(source.id, target.id, DEFAULT_LINK_TYPE[target.kind]);
  };

  const onConnect = (connection: Connection) => {
    if (!isValidConnection(connection)) return;
    const target = doc.nodes.find((node) => node.id === connection.target) as AgentNode;
    const type = DEFAULT_LINK_TYPE[target.kind];
    const id = nextId("link", new Set(doc.links.map((link) => link.id)));
    const link: AgentLink = { id, from: connection.source as string, to: target.id, type, ...linkDefaults(type) };
    setDoc((current) => ({ ...current, links: [...current.links, link] }));
    // Uses links have no settings, so only links with something to configure open the inspector.
    if (type !== "uses") setSelection({ type: "link", id });
  };

  const handleNodesChange = (changes: NodeChange[]) => {
    const removed = changes.flatMap((change) => (change.type === "remove" ? [change.id] : []));
    if (removed.length > 0) removeNodes(removed);
    // Selection is owned here so the inspector, the canvas, and keyboard deletion agree on one selected item.
    onFlowNodesChange(changes.filter((change) => change.type !== "remove" && change.type !== "select"));
  };

  const handleEdgesChange = (changes: EdgeChange[]) => {
    const removed = changes.flatMap((change) => (change.type === "remove" ? [change.id] : []));
    if (removed.length > 0) removeLinks(removed);
  };

  const onDragOver = (event: React.DragEvent<HTMLDivElement>) => {
    if (!event.dataTransfer.types.includes(AGENT_PALETTE_DRAG_TYPE)) return;
    event.preventDefault();
    event.dataTransfer.dropEffect = "move";
  };

  const onDrop = (event: React.DragEvent<HTMLDivElement>) => {
    const raw = event.dataTransfer.getData(AGENT_PALETTE_DRAG_TYPE);
    if (!raw) return;
    event.preventDefault();
    try {
      const payload = JSON.parse(raw) as AgentPaletteDragPayload;
      const point = screenToFlowPosition({ x: event.clientX, y: event.clientY });
      addNode(payload.resource, payload.kind, { x: point.x - AGENT_NODE_WIDTH / 2, y: point.y - 24 });
    } catch {
      // A drop that did not come from the palette carries nothing to add.
    }
  };

  /** Selects a node or link and pans to it, for selections made outside the canvas. */
  const focusSelection = (next: AgentInspectorSelection) => {
    setSelection(next);
    if (next.type === "jev") return;
    const link = next.type === "link" ? doc.links.find((item) => item.id === next.id) : undefined;
    const ids = link ? [link.from, link.to] : [next.id];
    const points = ids.flatMap((id) => {
      const node = getNode(id);
      if (!node) return [];
      return [{ x: node.position.x + (node.width ?? AGENT_NODE_WIDTH) / 2, y: node.position.y + (node.height ?? 100) / 2 }];
    });
    if (points.length === 0) return;
    const x = points.reduce((sum, point) => sum + point.x, 0) / points.length;
    const y = points.reduce((sum, point) => sum + point.y, 0) / points.length;
    setCenter(x, y, { zoom: Math.max(getZoom(), 0.8), duration: 300 });
  };

  const tidyLayout = () => {
    const { positions } = autoLayoutAgentGraph(doc);
    setFlowNodes((nodes) => nodes.map((node) => ({ ...node, position: positions[node.id] ?? node.position })));
    pendingFitRef.current = true;
  };

  const clearCanvas = () => {
    setDoc({ ...EMPTY_AGENT_DOCUMENT, target: doc.target });
    setFlowNodes([]);
    setSelection(null);
    setAdvisories([]);
    setJevError(null);
    setJevNotice(null);
    setClearConfirmationOpen(false);
  };

  const askJev = async () => {
    setJevBusy(true);
    const result = await adviseAgentAssembly(doc);
    setJevBusy(false);
    if ("error" in result) {
      setAdvisories([]);
      setJevNotice(null);
      setJevError(result.error.message);
    } else {
      setJevError(null);
      setJevModel(result.data.model ?? "jev");
      setAdvisories(result.data.advisories);
      setJevNotice(
        result.data.fallback
          ? (result.data.notice ?? "Jev is unavailable. Deterministic advice is shown.")
          : (result.data.notice ?? null),
      );
    }
    setSelection({ type: "jev" });
  };

  const acceptAdvice = (advisory: AgentAdvisory) => {
    if (!advisory.probabilities || !advisory.mode) return;
    const mode = advisory.mode;
    updateLink(advisory.linkId, {
      mode,
      decision: {
        decidedBy: "jev",
        model: jevModel,
        probabilities: advisory.probabilities,
        confidence: advisory.probabilities[mode],
        riskFlags: advisory.riskFlags,
        decidedAt: new Date().toISOString(),
      },
    });
  };

  const overrideAdvice = (advisory: AgentAdvisory, mode: AgentDelegateMode) => {
    const probabilities = advisory.probabilities;
    updateLink(advisory.linkId, {
      mode,
      decision: probabilities
        ? {
            decidedBy: "user",
            model: "user",
            probabilities,
            confidence: probabilities[mode],
            riskFlags: advisory.riskFlags,
            decidedAt: new Date().toISOString(),
          }
        : undefined,
    });
  };

  const nodeMessages = React.useMemo(() => {
    const messages = new Map<string, string[]>();
    for (const item of diagnostics) {
      // Diagnostics about a link are shown on the link label, not repeated on its source node.
      if (!item.nodeId || item.path?.startsWith("links/") || !isBlocking(item)) continue;
      messages.set(item.nodeId, [...(messages.get(item.nodeId) ?? []), item.message]);
    }
    return messages;
  }, [diagnostics]);

  const linkErrors = React.useMemo(
    () => new Set(diagnostics.flatMap((item) => (isBlocking(item) && item.path?.startsWith("links/") ? [item.path.slice(6)] : []))),
    [diagnostics],
  );

  const docNodes = React.useMemo(() => new Map(doc.nodes.map((node) => [node.id, node])), [doc.nodes]);

  const renderNodes: Node<AgentNodeData>[] = flowNodes.flatMap((flowNode) => {
    const node = docNodes.get(flowNode.id);
    if (!node) return [];
    return [
      {
        ...flowNode,
        selected: selection?.type === "node" && selection.id === node.id,
        data: {
          node,
          detached: hasEntry && !reachable.has(node.id),
          diagnostics: nodeMessages.get(node.id) ?? [],
          summary: nodeSummary(node, doc.links, names),
          onRemove: () => removeNodes([node.id]),
          onToggleEntry: () => toggleEntry(node.id),
        },
      },
    ];
  });

  const advisedLinks = new Set(visibleAdvisories.map((item) => item.linkId));
  const flowNodeById = new Map(flowNodes.map((node) => [node.id, node]));
  const loopFloor = (link: AgentLink): number | undefined => {
    const ends = [flowNodeById.get(link.from), flowNodeById.get(link.to)];
    if (!ends[0] || !ends[1]) return undefined;
    const width = (node: FlowNode) => node.width ?? AGENT_NODE_WIDTH;
    const left = Math.min(...ends.map((node) => (node as FlowNode).position.x));
    const right = Math.max(...ends.map((node) => (node as FlowNode).position.x + width(node as FlowNode)));
    const between = flowNodes.filter((node) => node.position.x < right && node.position.x + width(node) > left);
    return Math.max(...between.map((node) => node.position.y + (node.height ?? AGENT_NODE_ESTIMATED_HEIGHT)));
  };
  const edges: Edge<AgentLinkEdgeData>[] = doc.links
    .filter((link) => docNodes.has(link.from) && docNodes.has(link.to))
    .map((link) => ({
      id: link.id,
      source: link.from,
      target: link.to,
      sourceHandle: link.type === "retry" ? "retry-out" : "out",
      targetHandle: link.type === "retry" ? "retry-in" : "in",
      type: FLOW_EDGE_TYPE,
      selected: selection?.type === "link" && selection.id === link.id,
      data: {
        link,
        fromName: names.get(link.from) ?? link.from,
        toName: names.get(link.to) ?? link.to,
        hasError: linkErrors.has(link.id),
        advised: advisedLinks.has(link.id),
        loopFloor: link.type === "retry" ? loopFloor(link) : undefined,
        onSelect: () => setSelection({ type: "link", id: link.id }),
      },
    }));

  const validationLabel =
    diagnostics.length === 0
      ? "No problems"
      : [errorCount > 0 ? plural(errorCount, "error", "errors") : null, warningCount > 0 ? plural(warningCount, "warning", "warnings") : null]
          .filter(Boolean)
          .join(" · ");
  const validationIcon =
    errorCount > 0 ? (
      <ErrorOutline sx={{ color: "error.main" }} />
    ) : warningCount > 0 ? (
      <WarningAmberOutlined sx={{ color: "warning.main" }} />
    ) : (
      <CheckCircleOutline sx={{ color: "success.main" }} />
    );

  const askJevButton = (
    <Button
      size="small"
      variant="outlined"
      color="inherit"
      startIcon={<AutoAwesome />}
      onClick={askJev}
      disabled={jevBusy || !canAskJev}
      data-testid="agent-ask-jev"
      data-tour="agent-ask-jev"
      sx={{ bgcolor: "background.paper", borderColor: "divider" }}
    >
      {jevBusy ? "Asking Jev…" : "Ask Jev"}
    </Button>
  );

  return (
    <Box sx={{ display: "flex", height: "100%", position: "relative" }} data-testid="agent-canvas">
      <Box
        sx={{
          width: { xs: "min(280px, calc(100vw - 16px))", sm: 280 },
          flexShrink: 0,
          borderRight: "1px solid",
          borderColor: "divider",
          display: { xs: resourceMenuOpen ? "flex" : "none", sm: desktopMenuOpen ? "flex" : "none" },
          flexDirection: "column",
          position: { xs: "absolute", sm: "static" },
          inset: { xs: "0 auto 0 0", sm: "auto" },
          zIndex: { xs: 10, sm: "auto" },
          height: { xs: "100%", sm: "auto" },
          bgcolor: "background.paper",
          boxShadow: { xs: 8, sm: "none" },
        }}
      >
        <Box sx={{ flex: 1, minHeight: 0, display: "flex", flexDirection: "column", p: 1.5, gap: 1 }}>
          <AgentPalette agents={agents} skills={skills} mcpServers={mcpServers} onAdd={(resource, kind) => addNode(resource, kind)} />
        </Box>
        <Divider />
        <Box sx={{ display: "grid", gridTemplateColumns: "minmax(0, 1fr) minmax(0, 1fr)", gap: 1, p: 1.5 }}>
          <Button
            color="error"
            size="small"
            startIcon={<DeleteSweepIcon />}
            onClick={() => setClearConfirmationOpen(true)}
            disabled={doc.nodes.length === 0}
          >
            Clear
          </Button>
          <Button
            color="primary"
            size="small"
            startIcon={<DownloadIcon />}
            onClick={() => setExportOpen(true)}
            disabled={hasPlaceholder || doc.nodes.length === 0}
            data-testid="agent-export-open"
            data-tour="agent-export"
          >
            Export
          </Button>
          {/* SaveSchematicButton renders nothing for read-only callers, so the empty row collapses. */}
          <Box sx={{ gridColumn: "1 / -1", display: "flex", "&:empty": { display: "none" } }}>
            <SaveSchematicButton
              fullWidth
              assemblyKind="Agent"
              permissions={schematicPermissions ?? READ_ONLY_PERMISSIONS}
              getDocument={() => doc}
              getTutorial={() => Boolean(doc.tutorial)}
            />
          </Box>
        </Box>
      </Box>

      <Box ref={wrapperRef} sx={{ flex: 1, minWidth: 0, position: "relative" }} onDrop={onDrop} onDragOver={onDragOver}>
        <IconButton
          aria-label={resourceMenuOpen ? "Hide Assembly Line menu" : "Show Assembly Line menu"}
          onClick={(event) => {
            event.stopPropagation();
            setResourceMenuOpen((open) => !open);
          }}
          sx={{
            display: { xs: "flex", sm: "none" },
            position: "absolute",
            top: "50%",
            left: resourceMenuOpen ? "calc(min(280px, calc(100vw - 16px)) - 21px)" : 0,
            transform: "translateY(-50%)",
            zIndex: 11,
            borderRadius: "50%",
            "&:hover": { bgcolor: "action.hover" },
          }}
        >
          {resourceMenuOpen ? <ChevronLeftIcon /> : <ChevronRightIcon />}
        </IconButton>
        <IconButton
          aria-label={desktopMenuOpen ? "Collapse Assembly Line menu" : "Expand Assembly Line menu"}
          onClick={(event) => {
            event.stopPropagation();
            setDesktopMenuOpen((open) => !open);
          }}
          sx={{
            display: { xs: "none", sm: "flex" },
            position: "absolute",
            top: "50%",
            left: desktopMenuOpen ? -21 : 0,
            transform: "translateY(-50%)",
            zIndex: 11,
            borderRadius: "50%",
            "&:hover": { bgcolor: "action.hover" },
          }}
        >
          {desktopMenuOpen ? <ChevronLeftIcon /> : <ChevronRightIcon />}
        </IconButton>

        <ReactFlow
          nodes={renderNodes}
          edges={edges}
          nodeTypes={nodeTypes}
          edgeTypes={edgeTypes}
          onNodesChange={handleNodesChange}
          onEdgesChange={handleEdgesChange}
          onConnect={onConnect}
          isValidConnection={isValidConnection}
          onNodeClick={(_event, node) => {
            setSelection({ type: "node", id: node.id });
            setResourceMenuOpen(false);
          }}
          onEdgeClick={(_event, edge) => setSelection({ type: "link", id: edge.id })}
          onPaneClick={() => {
            setSelection(null);
            setResourceMenuOpen(false);
          }}
          deleteKeyCode={["Backspace", "Delete"]}
          connectionRadius={36}
          connectionLineStyle={{ stroke: "var(--od-accent)", strokeWidth: 1.5 }}
          fitView
          fitViewOptions={FIT_VIEW_OPTIONS}
          minZoom={0.2}
          maxZoom={2}
          proOptions={{ hideAttribution: true }}
          style={{ background: "var(--mui-palette-background-default)" }}
        >
          <Background color="var(--mui-palette-divider)" gap={20} />
          <Controls
            style={{
              background: "var(--mui-palette-background-paper)",
              border: "1px solid var(--mui-palette-divider)",
              borderRadius: 6,
            }}
          />
          <Box
            sx={{
              display: { xs: mobileMapOpen ? "block" : "none", sm: "block" },
              // MiniMap paints nodes with SVG fill attributes, which cannot resolve theme CSS variables, so the
              // colors are applied through per-kind classes instead.
              "& .od-minimap-agent": { fill: "var(--od-accent)" },
              "& .od-minimap-skill": { fill: "var(--od-assembly-variable)" },
              "& .od-minimap-mcpServer": { fill: "var(--mui-palette-warning-main)" },
            }}
          >
            <MiniMap
              pannable
              zoomable
              style={{
                background: "var(--mui-palette-background-paper)",
                border: "1px solid var(--mui-palette-divider)",
                borderRadius: 6,
              }}
              nodeClassName={(node) => `od-minimap-${(node.data as AgentNodeData | undefined)?.node.kind ?? "agent"}`}
            />
          </Box>
          <Panel position="top-left">
            <Stack direction="row" spacing={1} sx={{ alignItems: "center" }}>
              <Button
                size="small"
                variant="outlined"
                color="inherit"
                startIcon={validationIcon}
                onClick={(event) => setValidationAnchor(event.currentTarget)}
                aria-haspopup="dialog"
                data-testid="agent-validation-toggle"
                data-tour="agent-validation"
                sx={{ bgcolor: "background.paper", borderColor: "divider" }}
              >
                {validationLabel}
              </Button>
              {canAskJev ? (
                askJevButton
              ) : (
                <Tooltip title="Add a delegates or retry link to ask Jev for advice.">
                  <span>{askJevButton}</span>
                </Tooltip>
              )}
              <Tooltip title="Tidy layout">
                <span>
                  <IconButton
                    size="small"
                    aria-label="Tidy layout"
                    onClick={tidyLayout}
                    disabled={doc.nodes.length === 0}
                    sx={{ bgcolor: "background.paper", border: "1px solid", borderColor: "divider", borderRadius: "6px" }}
                  >
                    <AccountTreeOutlined fontSize="small" />
                  </IconButton>
                </span>
              </Tooltip>
            </Stack>
          </Panel>
        </ReactFlow>

        {doc.nodes.length === 0 && (
          <Box
            sx={{
              position: "absolute",
              inset: 0,
              display: "flex",
              alignItems: "center",
              justifyContent: "center",
              px: { xs: 6, sm: 3 },
              pointerEvents: "none",
            }}
          >
            <Typography color="text.secondary" sx={{ maxWidth: 480, textAlign: "center" }}>
              Drag an agent from the left, or click one to add it here. Then drag from an agent&apos;s right handle to
              a skill, an MCP server, or another agent to link them.
            </Typography>
          </Box>
        )}

        {selection && (
          <AgentInspector
            doc={doc}
            selection={selection}
            diagnostics={diagnostics}
            advisories={visibleAdvisories}
            jevNotice={jevNotice}
            jevError={jevError}
            onClose={() => setSelection(null)}
            onSelect={focusSelection}
            onUpdateLink={updateLink}
            onRetypeLink={changeLinkType}
            onRemoveLink={(id) => removeLinks([id])}
            onRemoveNode={(id) => removeNodes([id])}
            onToggleEntry={toggleEntry}
            onAcceptAdvice={acceptAdvice}
            onOverrideAdvice={overrideAdvice}
          />
        )}
      </Box>

      <Popover
        open={validationAnchor !== null}
        anchorEl={validationAnchor}
        onClose={() => setValidationAnchor(null)}
        anchorOrigin={{ vertical: "bottom", horizontal: "left" }}
        transformOrigin={{ vertical: "top", horizontal: "left" }}
        slotProps={{ paper: { sx: { mt: 1, p: 1.5, width: 380, maxWidth: "calc(100vw - 32px)", maxHeight: 420 } } }}
      >
        <Typography
          variant="caption"
          fontWeight={600}
          color="text.secondary"
          sx={{ display: "block", mb: 1, textTransform: "uppercase", letterSpacing: "0.05em" }}
        >
          Validation
        </Typography>
        {diagnostics.length === 0 ? (
          <Typography variant="body2" color="text.secondary">
            No problems found.
          </Typography>
        ) : (
          <DiagnosticList
            items={diagnostics}
            onSelect={(item) => {
              const next = diagnosticSelection(item);
              setValidationAnchor(null);
              if (next) focusSelection(next);
            }}
          />
        )}
      </Popover>

      <Dialog open={clearConfirmationOpen} onClose={() => setClearConfirmationOpen(false)} fullWidth maxWidth="xs">
        <DialogTitle>Clear the entire canvas?</DialogTitle>
        <DialogContent dividers>
          <Typography variant="body2">
            This permanently removes every agent, skill, MCP server, and link from this browser-local Assembly. This
            action cannot be undone.
          </Typography>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setClearConfirmationOpen(false)} autoFocus>
            Cancel
          </Button>
          <Button color="error" variant="contained" startIcon={<DeleteSweepIcon />} onClick={clearCanvas}>
            Clear canvas
          </Button>
        </DialogActions>
      </Dialog>

      <ExportAgentDialog open={exportOpen} doc={doc} onClose={() => setExportOpen(false)} />
    </Box>
  );
}

export default function AgentCanvas(props: AgentCanvasProps) {
  return (
    <ReactFlowProvider>
      <AgentCanvasInner {...props} />
    </ReactFlowProvider>
  );
}
