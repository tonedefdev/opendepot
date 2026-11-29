// @vitest-environment jsdom

import * as React from "react";
import { ThemeProvider } from "@mui/material/styles";
import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { MCPServerSections, OCIArtifactSections } from "./RegistryArtifactSections";
import theme from "@/theme";
import type { BrowseResource } from "@/lib/api";

const sectionProps = {
  registryHost: "opendepot.localtest.me:8080",
  registryBaseUrl: "http://opendepot.localtest.me:8080",
};

function detail(overrides: Partial<BrowseResource> = {}): BrowseResource {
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

function renderSection(node: React.ReactNode) {
  return render(<ThemeProvider theme={theme}>{node}</ThemeProvider>);
}

describe("OCIArtifactSections", () => {
  it("shows the artifact type, digest, platforms, and a verified signature", () => {
    renderSection(
      <OCIArtifactSections
        {...sectionProps}
        detail={detail({
          artifactType: "Image",
          digest: "sha256:abc",
          artifactPlatforms: ["linux/amd64", "linux/arm64"],
          signatureVerified: true,
        })}
      />,
    );

    expect(screen.getByText("Artifact")).toBeTruthy();
    expect(screen.getByTestId("artifact-type-chip").textContent).toContain("Image");
    expect(screen.getByText("sha256:abc")).toBeTruthy();
    expect(screen.getByText("linux/amd64, linux/arm64")).toBeTruthy();
    expect(screen.getByTestId("signature-chip").textContent).toContain("Verified");
    expect(screen.queryByTestId("tag-drift-chip")).toBeNull();
  });

  it("shows a failed signature verification as Not verified", () => {
    renderSection(<OCIArtifactSections {...sectionProps} detail={detail({ signatureVerified: false })} />);

    expect(screen.getByTestId("signature-chip").textContent).toContain("Not verified");
  });

  it("shows Not checked when the signature was never verified", () => {
    renderSection(<OCIArtifactSections {...sectionProps} detail={detail()} />);

    expect(screen.getByTestId("signature-chip").textContent).toContain("Not checked");
  });

  it("shows the tag drift warning when the tag has drifted", () => {
    renderSection(<OCIArtifactSections {...sectionProps} detail={detail({ tagDrift: true })} />);

    expect(screen.getByTestId("tag-drift-chip").textContent).toContain("Tag drift");
  });

  it("omits the artifact type and platforms when they are not set", () => {
    renderSection(<OCIArtifactSections {...sectionProps} detail={detail({ artifactPlatforms: [] })} />);

    expect(screen.queryByTestId("artifact-type-chip")).toBeNull();
    expect(screen.queryByText("Platforms")).toBeNull();
  });

  it("renders Helm chart metadata with dependencies and deprecation", () => {
    renderSection(
      <OCIArtifactSections
        {...sectionProps}
        detail={detail({
          artifactType: "Helm",
          helmChart: {
            name: "chart",
            version: "1.0.0",
            appVersion: "2.1.0",
            kubeVersion: ">=1.27",
            description: "A useful chart",
            keywords: ["web", "api"],
            deprecated: true,
            dependencies: [{ name: "redis", version: "17.0.0", repository: "oci://registry" }],
          },
        })}
      />,
    );

    expect(screen.getByText("Helm Chart")).toBeTruthy();
    expect(screen.getByText("2.1.0")).toBeTruthy();
    expect(screen.getByText(">=1.27")).toBeTruthy();
    expect(screen.getByText("web, api")).toBeTruthy();
    expect(screen.getAllByText("Deprecated").length).toBeGreaterThan(0);
    expect(screen.getByText("A useful chart")).toBeTruthy();
    expect(screen.getByText("redis")).toBeTruthy();
    expect(screen.getByText("17.0.0 oci://registry")).toBeTruthy();
  });

  it("renders a minimal Helm chart without optional fields", () => {
    renderSection(
      <OCIArtifactSections {...sectionProps} detail={detail({ helmChart: { name: "chart", version: "1.0.0" } })} />,
    );

    expect(screen.getByText("Helm Chart")).toBeTruthy();
    expect(screen.queryByText("Deprecated")).toBeNull();
    expect(screen.queryByText("Dependencies")).toBeNull();
  });

  it("renders scan findings as text, falling back to the id when there is no title", () => {
    renderSection(
      <OCIArtifactSections
        {...sectionProps}
        detail={detail({
          ociScan: {
            scannedAt: "2026-01-01T00:00:00Z",
            findings: [
              { id: "CVE-1", severity: "HIGH", title: "Bad thing", pkgName: "openssl", installedVersion: "1.1" },
              { id: "CVE-2", severity: "LOW", title: "", pkgName: "" },
            ],
          } as BrowseResource["ociScan"],
        })}
      />,
    );

    expect(screen.getByText("Scan Results")).toBeTruthy();
    expect(screen.getByText("Bad thing")).toBeTruthy();
    expect(screen.getByText("openssl 1.1")).toBeTruthy();
    expect(screen.getByText("CVE-2")).toBeTruthy();
    expect(screen.getByText("HIGH")).toBeTruthy();
    expect(screen.getByText("LOW")).toBeTruthy();
  });

  it("renders server-returned text as text rather than markup", () => {
    renderSection(
      <OCIArtifactSections
        {...sectionProps}
        detail={detail({
          ociScan: {
            scannedAt: "",
            findings: [{ id: "x", severity: "LOW", title: "<img src=x onerror=alert(1)>" }],
          } as BrowseResource["ociScan"],
        })}
      />,
    );

    expect(screen.getByText("<img src=x onerror=alert(1)>")).toBeTruthy();
    expect(document.querySelector("img[src='x']")).toBeNull();
  });
});

describe("MCPServerSections", () => {
  it("shows the source, transport, and runnable state", () => {
    renderSection(
      <MCPServerSections
        {...sectionProps}
        detail={detail({
          kind: "mcpserver",
          sourceType: "Npm",
          transport: "stdio",
          runnable: true,
          packageDigest: "sha256:pkg",
          jevRiskLevel: "Low",
        })}
      />,
    );

    expect(screen.getByText("MCP Server")).toBeTruthy();
    expect(screen.getByText("Npm")).toBeTruthy();
    expect(screen.getByText("stdio")).toBeTruthy();
    expect(screen.getAllByText("Runnable").length).toBeGreaterThan(0);
    expect(screen.getByText("sha256:pkg")).toBeTruthy();
    expect(screen.getByText("Low")).toBeTruthy();
  });

  it("shows a Source server as not runnable", () => {
    renderSection(
      <MCPServerSections
        {...sectionProps}
        detail={detail({ kind: "mcpserver", sourceType: "Source", transport: "streamable-http", runnable: false })}
      />,
    );

    expect(screen.getByText("Not runnable")).toBeTruthy();
    expect(screen.getByText("streamable-http")).toBeTruthy();
  });

  it("shows platforms only for PyPI packages", () => {
    renderSection(
      <MCPServerSections
        {...sectionProps}
        detail={detail({ kind: "mcpserver", sourceType: "PyPI", artifactPlatforms: ["manylinux_x86_64"] })}
      />,
    );

    expect(screen.getByText("Platforms")).toBeTruthy();
    expect(screen.getByText("manylinux_x86_64")).toBeTruthy();
  });

  it("hides platforms for non-PyPI packages", () => {
    renderSection(
      <MCPServerSections
        {...sectionProps}
        detail={detail({ kind: "mcpserver", sourceType: "Image", artifactPlatforms: ["linux/amd64"] })}
      />,
    );

    expect(screen.queryByText("Platforms")).toBeNull();
  });

  it("renders MCP scan results when present", () => {
    renderSection(
      <MCPServerSections
        {...sectionProps}
        detail={detail({
          kind: "mcpserver",
          ociScan: { scannedAt: "2026-01-01", findings: [{ id: "A", severity: "MEDIUM", title: "Finding A" }] } as BrowseResource["ociScan"],
        })}
      />,
    );

    expect(screen.getByText("Scan Results")).toBeTruthy();
    expect(screen.getByText("Finding A")).toBeTruthy();
  });
});
