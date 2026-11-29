// @vitest-environment jsdom

import * as React from "react";
import { render } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import UsageSnippet from "@/components/UsageSnippet";

vi.mock("@/components/CopyButton", () => ({
  default: () => null,
}));

const base = {
  namespace: "acme",
  name: "chart",
  registryHost: "opendepot.localtest.me:8080",
  registryBaseUrl: "http://opendepot.localtest.me:8080",
};

function textOf(node: React.ReactNode): string {
  const { container } = render(<>{node}</>);
  return container.textContent ?? "";
}

describe("UsageSnippet for OCI artifacts", () => {
  it("renders Helm pull and repository install commands with the version", () => {
    const text = textOf(
      <UsageSnippet {...base} kind="ociartifact" artifactType="Helm" latestVersion="v1.2.3" />,
    );

    expect(text).toContain("Pull chart");
    expect(text).toContain("helm pull oci://opendepot.localtest.me:8080/acme/chart --version 1.2.3");
    expect(text).toContain("Install from Helm repository");
    expect(text).toContain("helm repo add acme http://opendepot.localtest.me:8080/opendepot/helm/v1/acme");
    expect(text).toContain("helm install chart acme/chart --version 1.2.3");
  });

  it("omits the --version flag for Helm when no version is known", () => {
    const text = textOf(<UsageSnippet {...base} kind="ociartifact" artifactType="Helm" />);

    expect(text).toContain("helm pull oci://opendepot.localtest.me:8080/acme/chart");
    expect(text).toContain("helm install chart acme/chart");
    expect(text).not.toContain("--version");
  });

  it("pins Image pulls by digest", () => {
    const text = textOf(
      <UsageSnippet {...base} kind="ociartifact" artifactType="Image" latestVersion="1.0.0" digest="sha256:abc" />,
    );

    expect(text).toContain("Pull image");
    expect(text).toContain("docker pull opendepot.localtest.me:8080/acme/chart@sha256:abc");
  });

  it("falls back to the version tag for Image pulls without a digest", () => {
    const text = textOf(<UsageSnippet {...base} kind="ociartifact" artifactType="Image" latestVersion="v2.0.0" />);

    expect(text).toContain("docker pull opendepot.localtest.me:8080/acme/chart:2.0.0");
  });

  it("uses a bare reference for Image pulls with neither digest nor version", () => {
    const text = textOf(<UsageSnippet {...base} registryHost="opendepot.localtest.me" kind="ociartifact" artifactType="Image" />);

    expect(text).toContain("docker pull opendepot.localtest.me/acme/chart");
    expect(text).not.toContain("@");
    expect(text).not.toContain(":acme");
  });

  it("pulls Generic artifacts by tag and digest when both are known", () => {
    const text = textOf(
      <UsageSnippet {...base} kind="ociartifact" artifactType="Generic" latestVersion="1.0.0" digest="sha256:def" />,
    );

    expect(text).toContain("Pull artifact");
    expect(text).toContain("oras pull opendepot.localtest.me:8080/acme/chart:1.0.0");
    expect(text).toContain("oras pull opendepot.localtest.me:8080/acme/chart@sha256:def");
  });

  it("pulls Generic artifacts by tag alone when no digest is known", () => {
    const text = textOf(<UsageSnippet {...base} kind="ociartifact" artifactType="Generic" latestVersion="1.0.0" />);

    expect(text).toContain("oras pull opendepot.localtest.me:8080/acme/chart:1.0.0");
    expect(text).not.toContain("@");
  });

  it("pulls Generic artifacts by digest alone when no version is known", () => {
    const text = textOf(<UsageSnippet {...base} kind="ociartifact" digest="sha256:def" />);

    expect(text).toContain("oras pull opendepot.localtest.me:8080/acme/chart@sha256:def");
    expect(text).not.toContain("1.0.0");
  });

  it("uses a bare oras reference when neither version nor digest is known", () => {
    const text = textOf(<UsageSnippet {...base} kind="ociartifact" />);

    expect(text).toContain("oras pull opendepot.localtest.me:8080/acme/chart");
  });
});

describe("UsageSnippet for modules and providers", () => {
  it("renders the module requirement with the provider and version", () => {
    const text = textOf(
      <UsageSnippet {...base} kind="module" provider="azurerm" latestVersion="v1.2.0" />,
    );

    expect(text).toContain("Module requirement");
    expect(text).toContain('module "chart"');
    expect(text).toContain("opendepot.localtest.me:8080/acme/chart/azurerm");
    expect(text).toContain('version = "1.2.0"');
  });

  it("prefers version constraints over the latest version for modules", () => {
    const text = textOf(
      <UsageSnippet {...base} kind="module" provider="aws" latestVersion="1.2.0" versionConstraints="~> 1.2.0" />,
    );

    expect(text).toContain('version = "~> 1.2.0"');
  });

  it("renders the provider CLI configuration and requirement", () => {
    const text = textOf(
      <UsageSnippet
        {...base}
        kind="provider"
        name="azurerm"
        latestVersion="v3.0.0"
        registryBaseUrl="https://opendepot.example.com"
        providerNamespace="hashicorp"
        upstreamRegistry="registry.terraform.io"
      />,
    );

    expect(text).toContain("CLI configuration");
    expect(text).toContain("provider_installation");
    expect(text).toContain("https://opendepot.example.com");
    expect(text).toContain("Provider requirement");
    expect(text).toContain('source  = "registry.terraform.io/hashicorp/azurerm"');
    expect(text).toContain('version = "3.0.0"');
  });

  it("omits the provider version line when no version is known", () => {
    const text = textOf(<UsageSnippet {...base} kind="provider" name="azurerm" registryBaseUrl="https://x.example" />);

    expect(text).not.toContain("version =");
  });
});

describe("UsageSnippet for MCP servers", () => {
  it("renders the pinned mcp_server HCL block", () => {
    const text = textOf(<UsageSnippet {...base} kind="mcpserver" latestVersion="v0.4.1" />);

    expect(text).toContain("MCP server");
    expect(text).toContain('mcp_server "acme/chart" {');
    expect(text).toContain('version = "0.4.1"');
  });

  it("omits the version line when no version is known", () => {
    const text = textOf(<UsageSnippet {...base} kind="mcpserver" />);

    expect(text).toContain('mcp_server "acme/chart" {');
    expect(text).not.toContain("version =");
  });
});
