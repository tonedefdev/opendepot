// @vitest-environment jsdom

import * as React from "react";
import { ThemeProvider } from "@mui/material/styles";
import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import {
  ArtifactTypeChip,
  KindLabel,
  LabelValue,
  MCPRunnableChip,
  MCPSourceChip,
  MCPTransportChip,
  RegistryUsageChips,
  isMCPServerKind,
  isOCIArtifactKind,
  kindDisplayName,
  runnableLabel,
} from "@/components/resourceDisplay";
import theme from "@/theme";
import type { BrowseResource } from "@/lib/api";

function resource(overrides: Partial<BrowseResource> = {}): BrowseResource {
  return {
    kind: "ociartifact",
    namespace: "acme",
    name: "chart",
    latestVersion: "1.0.0",
    syncStatus: "Synced",
    synced: true,
    public: true,
    lastScanned: "",
    ...overrides,
  } as BrowseResource;
}

function wrap(node: React.ReactNode) {
  return <ThemeProvider theme={theme}>{node}</ThemeProvider>;
}

describe("kind helpers", () => {
  it("identifies the registry kinds", () => {
    expect(isOCIArtifactKind("ociartifact")).toBe(true);
    expect(isOCIArtifactKind("mcpserver")).toBe(false);
    expect(isMCPServerKind("mcpserver")).toBe(true);
    expect(isMCPServerKind("module")).toBe(false);
  });

  it("uses the registry casing for display names and lowercase keys otherwise", () => {
    expect(kindDisplayName("ociartifact")).toBe("OCIArtifact");
    expect(kindDisplayName("mcpserver")).toBe("MCPServer");
    expect(kindDisplayName("module")).toBe("module");
  });
});

describe("runnableLabel", () => {
  it("reports Runnable for any runnable server", () => {
    expect(runnableLabel(resource({ kind: "mcpserver", sourceType: "Npm", runnable: true }))).toBe("Runnable");
    expect(runnableLabel(resource({ kind: "mcpserver", sourceType: "Source", runnable: true }))).toBe("Runnable");
  });

  it("reports Not runnable only for Source packages", () => {
    expect(runnableLabel(resource({ kind: "mcpserver", sourceType: "Source", runnable: false }))).toBe("Not runnable");
  });

  it("reports nothing for non-source packages that are not runnable", () => {
    expect(runnableLabel(resource({ kind: "mcpserver", sourceType: "Image" }))).toBeNull();
  });
});

describe("chips", () => {
  it("renders the artifact type chip", () => {
    render(wrap(<ArtifactTypeChip artifactType="Helm" />));
    expect(screen.getByTestId("artifact-type-chip").textContent).toContain("Helm");
  });

  it("renders the MCP source, transport, and runnable chips", () => {
    render(
      wrap(
        <>
          <MCPSourceChip sourceType="PyPI" />
          <MCPTransportChip transport="streamable-http" />
          <MCPRunnableChip resource={resource({ kind: "mcpserver", sourceType: "Source", runnable: false })} />
        </>,
      ),
    );

    expect(screen.getByTestId("mcp-source-chip").textContent).toContain("PyPI");
    expect(screen.getByTestId("mcp-transport-chip").textContent).toContain("streamable-http");
    expect(screen.getByTestId("mcp-runnable-chip").textContent).toContain("Not runnable");
  });

  it("renders the runnable chip as success when runnable", () => {
    render(wrap(<MCPRunnableChip resource={resource({ kind: "mcpserver", sourceType: "Npm", runnable: true })} />));
    expect(screen.getByTestId("mcp-runnable-chip").textContent).toContain("Runnable");
  });

  it("renders no runnable chip when there is no label", () => {
    render(wrap(<MCPRunnableChip resource={resource({ kind: "mcpserver", sourceType: "Image" })} />));
    expect(screen.queryByTestId("mcp-runnable-chip")).toBeNull();
  });
});

describe("RegistryUsageChips", () => {
  it("shows the artifact type for an OCI artifact", () => {
    render(wrap(<RegistryUsageChips resource={resource({ artifactType: "Image" })} />));
    expect(screen.getByTestId("artifact-type-chip").textContent).toContain("Image");
  });

  it("renders nothing for an OCI artifact without an artifact type", () => {
    render(wrap(<RegistryUsageChips resource={resource()} />));
    expect(screen.queryByTestId("artifact-type-chip")).toBeNull();
  });

  it("shows source, transport, and runnable chips for an MCP server", () => {
    render(
      wrap(
        <RegistryUsageChips
          resource={resource({ kind: "mcpserver", sourceType: "Npm", transport: "stdio", runnable: true })}
        />,
      ),
    );

    expect(screen.getByTestId("mcp-source-chip").textContent).toContain("Npm");
    expect(screen.getByTestId("mcp-transport-chip").textContent).toContain("stdio");
    expect(screen.getByTestId("mcp-runnable-chip").textContent).toContain("Runnable");
  });

  it("omits MCP chips that have no value", () => {
    render(wrap(<RegistryUsageChips resource={resource({ kind: "mcpserver" })} />));
    expect(screen.queryByTestId("mcp-source-chip")).toBeNull();
    expect(screen.queryByTestId("mcp-transport-chip")).toBeNull();
  });

  it("renders nothing for other kinds", () => {
    const { container } = render(wrap(<RegistryUsageChips resource={resource({ kind: "module" })} />));
    expect(container.textContent).toBe("");
  });
});

describe("KindLabel", () => {
  it("renders the registry display name with usage chips by default", () => {
    render(wrap(<KindLabel resource={resource({ kind: "mcpserver", sourceType: "PyPI" })} showLogo={false} />));
    expect(screen.getByText("MCPServer")).toBeTruthy();
    expect(screen.getByTestId("mcp-source-chip").textContent).toContain("PyPI");
  });

  it("hides usage chips when disabled", () => {
    render(wrap(<KindLabel resource={resource({ artifactType: "Helm" })} showLogo={false} showUsageChips={false} />));
    expect(screen.getByText("OCIArtifact")).toBeTruthy();
    expect(screen.queryByTestId("artifact-type-chip")).toBeNull();
  });
});

describe("LabelValue", () => {
  it("renders the label and value", () => {
    render(wrap(<LabelValue label="Digest" value="sha256:abc" />));
    expect(screen.getByText("Digest")).toBeTruthy();
    expect(screen.getByText("sha256:abc")).toBeTruthy();
  });

  it("renders zero values", () => {
    render(wrap(<LabelValue label="Count" value={0} />));
    expect(screen.getByText("0")).toBeTruthy();
  });

  it("renders nothing when the value is empty", () => {
    const { container } = render(wrap(<LabelValue label="Digest" value="" />));
    expect(container.textContent).toBe("");
  });
});
