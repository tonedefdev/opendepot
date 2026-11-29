// @vitest-environment jsdom

import * as React from "react";
import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { DepotKindIcon, isDepotKind } from "@/components/DepotKindIcon";

describe("DepotKindIcon", () => {
  it("recognizes the registry kinds", () => {
    expect(isDepotKind("ociartifact")).toBe(true);
    expect(isDepotKind("mcpserver")).toBe(true);
    expect(isDepotKind("widget")).toBe(false);
  });

  it("renders an svg icon for the OCI artifact and MCP server kinds", () => {
    const { container: oci } = render(<DepotKindIcon kind="ociartifact" data-testid="icon" />);
    const { container: mcp } = render(<DepotKindIcon kind="mcpserver" data-testid="icon" />);

    expect(oci.querySelector("svg")).not.toBeNull();
    expect(mcp.querySelector("svg")).not.toBeNull();
    expect(oci.innerHTML).not.toBe(mcp.innerHTML);
  });
});
