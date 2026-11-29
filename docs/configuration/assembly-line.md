---
tags:
  - configuration
  - helm
  - assembly-line
  - opentofu
---

# Assembly Line Configuration

Assembly Line lets users compose onboarded modules and providers into a
validated OpenTofu root module. It is disabled by default and requires the UI
to be enabled.

## Enable Assembly Line

Set the following Helm values:

```yaml
ui:
  enabled: true

assembly:
  enabled: true
```

Assembly Line requires OpenTofu, which is not bundled in the default `server`
and `version` images. Point both images at the `-assembly` tag variant of your
release, which includes the OpenTofu binary:

```yaml
server:
  image:
    tag: "<release>-assembly"

version:
  image:
    tag: "<release>-assembly"
```

The server refuses to start with Assembly Line enabled if the OpenTofu binary is
missing from its image.

See the [Helm Chart Reference](../helm-chart.md#assembly-line) for the complete
`assembly.*` value table, including request, node, timeout, output, and
workspace limits.

`ui.baseUrl` must be a valid external HTTP(S) URL. OpenDepot uses its host for
generated module source addresses and the Provider Network Mirror URL. The
server must also be able to reach that origin during export, unless you set a
separate `assembly.validationRegistryUrl`.

## Validation Connectivity

Assembly Line validates exports by running OpenTofu initialization in a
temporary server-side workspace. If the public UI origin is not reachable from
the server pod, configure an internal HTTPS origin and its CA bundle:

```yaml
assembly:
  validationRegistryUrl: https://registry.internal.example.com
  validationCACertPath: /etc/opendepot/ca/registry.pem
```

These values affect only server-side initialization transport. They do not
change generated module sources, provider identities, or the files returned to
the user.

The validation workspace is isolated per export. OpenTofu runs with bounded
output and a configured timeout. The workspace is removed after the request,
including failed requests. The chart mounts only `assembly.workDir` as a
writable, size-limited volume; consider setting ephemeral-storage requests and
limits for production workloads.

## Provider and Module Requirements

Before a resource appears in the Assembly Line palette:

- A module version must have a synced, derived contract.
- A provider version must have a synced, extracted configuration schema.
- The provider must use the `registry.opentofu.org` upstream registry.

Provider schema extraction runs OpenTofu in a temporary scrubbed workspace.
The controller validates provider-controlled source, version, and workspace
components before starting extraction.

Assembly Line does not support Terraform-origin providers, even though the
general provider registry can mirror both OpenTofu and Terraform origins.

## Authentication

Anonymous export does not write credentials. Authenticated export forwards the
caller’s bearer token through a temporary mode-`0600` OpenTofu credentials file.
The token is not included in command arguments, logs, generated HCL,
diagnostics, or the ZIP archive.

Legacy kubeconfig authentication cannot be forwarded through the registry
protocol. Authenticated exports therefore require a bearer token.

## Export Behavior

The server re-authorizes every resource and reloads the selected versions,
module contracts, and provider schemas from Kubernetes. It does not trust
metadata supplied by the browser. The server rejects stale, unavailable,
unauthorized, or unsupported provider resources before returning a ZIP.

Successful exports contain only:

```text
main.tf
variables.tf
```

## Agent assemblies

Agent assemblies are the Assembly Line graphs for agent workflows. They use the same canvas, but their nodes are agents and their links are `uses`, `calls`, `delegates`, and `retry`. They are validated by the server, and the browser exports them as a ZIP with agent hook configuration. For the graph rules and hook setup, see [Agent Assemblies](../guides/assembly-line-agents.md).

Jev advice for agent assemblies uses a token from the following sources, in order:

1. The `jevSecretRef` on the caller's GroupBinding. The Secret must be in the server namespace.
2. `server.jev.defaultSecretRef`, the fallback Secret for callers without a binding.

The key defaults to `jevToken`. If no token is available, advice is unavailable, and the Assembly Line uses its deterministic fallback.

```yaml
server:
  jev:
    suggest:
      enabled: true
      secretNames:
        - opendepot-jev-token
    defaultSecretRef: opendepot-jev-token
```

`server.jev.suggest.secretNames` lists the Secrets that GroupBindings may reference. The chart grants them to the server ServiceAccount as RBAC `resourceNames`.

## Schematic management

Schematics are saved Assembly Line starting points. The server controls writes with `server.schematicManagement.enabled`, which defaults to `true`. Set it to `false` for a read-only catalog. Writes also require a GroupBinding with `schematicManagement: true` for the target namespace. See [Schematics](../guides/schematics.md#access-and-write-rules).

```yaml
server:
  schematicManagement:
    enabled: false
```

## Built-in Schematics

The chart installs the built-in Schematics into the release namespace when `schematics.builtin.enabled` is `true`. When the value is empty, which is the default, the built-ins follow `assembly.enabled`. Built-in Schematics are read-only. To change one, duplicate it and edit the copy. See [Built-in Schematics](../guides/schematics.md#built-in-schematics).

```yaml
schematics:
  builtin:
    enabled: true
```


The archive excludes `.terraform`, lock files, state, CLI configuration,
temporary files, and command output.

For the browser workflow, see [Using Assembly Line](../guides/assembly-line.md).