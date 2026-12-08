# MCP Servers

An `MCPServer` publishes a Model Context Protocol server to OpenDepot. Developers install it with the `opendepot` CLI, and the CLI writes the client configuration for their editor or agent tool.

## Source types

Each `MCPServer` has one source type in `spec.mcpServerSourceConfig.source.type`.

| Type | Source | Runs | Notes |
|------|--------|------|-------|
| `Image` | An `OCIArtifact` with `artifactType: Image` | Yes | Points to the image by `ociArtifactRef`. Build the image with [In-Cluster OCI Builds](oci-builds.md). |
| `Npm` | An npm package | Yes | Downloads the package from the npm registry. |
| `PyPI` | A PyPI package | Yes | Downloads a wheel for the configured platforms. |
| `Source` | A GitHub repository | No | Vendors the source only. `runnable` is `false`. No runtime is provided in 0.13.0. |

### Image

```yaml
apiVersion: opendepot.defdev.io/v1alpha1
kind: MCPServer
metadata:
  name: docs-search
  namespace: platform
spec:
  mcpServerSourceConfig:
    name: docs-search
    transport: stdio
    source:
      type: Image
      image:
        ociArtifactRef:
          name: docs-search-image
    versionConstraints: ">= 1.0.0"
```

The `ociArtifactRef` must name an `OCIArtifact` in the same namespace with `artifactType: Image`.

### Npm

```yaml
spec:
  mcpServerSourceConfig:
    source:
      type: Npm
      npm:
        package: "@example/mcp-docs"
        registry: https://registry.npmjs.org
```

The default npm registry is `https://registry.npmjs.org`. The registry must be on `mcp.allowedRegistries.npm`.

### PyPI

```yaml
spec:
  mcpServerSourceConfig:
    source:
      type: PyPI
      pypi:
        package: example-mcp
        index: https://pypi.org/simple
        platforms:
          - <platform-tag>
        pythonVersion: "3.12"
```

The default index is `https://pypi.org/simple`. `platforms` lists the wheel platform tags to vendor. Each tag must have a matching wheel, or the Version gets the `mcp-sdist-only` finding. The index host must be on `mcp.allowedRegistries.pypi`.

### Source

```yaml
spec:
  mcpServerSourceConfig:
    source:
      type: Source
      source:
        repoOwner: example-org
        path: servers/docs
        tagPrefix: docs-v
```

`Source` vendors the repository files. It does not run them, so `runnable` is `false` in the Version status.

## Transport and entrypoint

| Field | Values | Description |
|-------|--------|-------------|
| `transport` | `stdio`, `streamable-http` | How the client talks to the server. |
| `entrypoint.command` | Any command | Command the client runs. Used for `Npm`, `PyPI`, and `Image`. |
| `entrypoint.args` | List of strings | Arguments for the command. |

## Versions and immutability

`versionConstraints`, `versionHistoryLimit`, `immutable`, and `forceSync` work the same way as for `OCIArtifact`. See [OCI Artifacts](oci-artifacts.md#versions-and-selection).

## Jev policy

Jev assesses each MCP server Version. Set `jevPolicy` to block a Version whose assessment fails a threshold. Set `jevSecretRef` to the Secret key that holds the Jev credentials.

```yaml
spec:
  mcpServerSourceConfig:
    jevSecretRef:
      name: jev-credentials
      key: api-key
    jevPolicy:
      minSafeProbability: 0.9
      maxInjectionProbability: 0.1
```

A threshold that is not set is informational only. The Version is not blocked.

## Findings

The Version controller checks vendored packages for problems that stop them from running on a given platform. Each finding has a code.

| Code | Meaning |
|------|---------|
| `mcp-native-addon` | The package contains a native build, or an optional platform package that is constrained to certain platforms. An npm tarball with a native file also gets this code. |
| `mcp-sdist-only` | No wheel matches the configured `platforms`. OpenDepot does not fetch source distributions (sdists). |

## Install with the CLI

Add an `mcp_server` block to `opendepot.hcl`. The label is `namespace/name`. Each destination writes one client configuration file. `scope` is required: `project` writes the project files, and `user` writes the home-directory files.

```hcl
mcp_server "platform/docs-search" {
  version      = ">= 1.0.0"
  scope        = "project"
  destinations = ["copilot", "claude", "codex"]
}
```

| Destination | Project config file | User config file (`scope = "user"`) | Notes |
|-------------|---------------------|-------------------------------------|-------|
| `copilot` | `.vscode/mcp.json` | `~/.copilot/mcp-config.json` | VS Code and GitHub Copilot. |
| `claude` | `.mcp.json` | `~/.claude.json` | Claude Code. |
| `codex` | `.codex/config.toml` | Not supported | Codex. |
| `grok` | `.grok/config.toml` | `~/.grok/config.toml` | Grok Build. `GROK_HOME` is not read. |
| `antigravity` | `.agents/mcp_config.json` | Not supported | Antigravity CLI (`agy`). |

With `scope = "user"`, only `copilot`, `claude`, and `grok` are allowed.

> **Security note:** A user-level entry is written to your home directory, so the server runs in every project on the machine that uses that client. Install user-level servers only when you trust the publisher, and review the server's assessment and version first.

Each client entry is named `opendepot-<namespace>-<name>`. Vendored archives are stored under `.opendepot/mcp/<namespace>/<name>/<version>/`.


Run the install with the CLI:

```bash
opendepot apply
```

`opendepot apply` writes the MCP server files and records them in `opendepot.lock.hcl`. Each lock entry records the target, the file path, and a hash. See [CLI Reference](../reference/cli.md).

## Next steps

- [In-Cluster OCI Builds](oci-builds.md): build an image for `type: Image`.
- [OCI Artifacts](oci-artifacts.md): versions, immutability, and cosign verification.
- [CLI Reference](../reference/cli.md): `list mcpservers` and `describe mcpserver`.
