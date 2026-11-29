---
tags:
  - guides
  - oidc
  - access-control
  - groupbinding
---

# Fine-Grained Access Control with GroupBinding

`GroupBinding` is a namespaced CRD that restricts which modules and providers an OIDC-authenticated user may access, based on the groups present in their JWT. It requires [OIDC authentication](../configuration/oidc/index.md) to be enabled.

`GroupBinding` controls Registry and browse authorization only. ScanPolicy administration uses the separate [`SecurityGroupBinding`](security-groupbinding.md) resource; changing a GroupBinding does not grant policy access.

## How It Works

When a user authenticates via OIDC, the server extracts the configured groups claim from their JWT and evaluates all `GroupBinding` resources in the server namespace in alphabetical order by name. The first `GroupBinding` whose `expression` evaluates to `true` for the user's groups is applied. If an expression fails to compile or evaluate, the request is denied with `403 Forbidden` rather than skipping to the next binding. The user may then access only the modules whose names match the `moduleResources` glob patterns and the providers whose type names are listed in `providerResources` on that `GroupBinding`.

```mermaid
flowchart TD
    A[OIDC JWT received] --> B{Groups claim present?}
    B -- No --> C[403 Forbidden]
    B -- Yes --> D[Evaluate GroupBindings in alphabetical order]
    D --> E{Expression matches?}
    E -- No more bindings --> F[403 Forbidden]
    E -- Yes --> G[Check resource name against allowed list]
    G --> H{Name matches?}
    H -- Yes --> I[200 OK]
    H -- No --> J[403 Forbidden]
```

### First-Match Semantics

Only the first binding (alphabetically by name) whose expression is `true` is applied — later bindings are not evaluated. Use ordered name prefixes (e.g., `01-platform-team`, `02-app-teams`) when evaluation order matters.

### Required Groups Claim

The groups claim is **required** for interactive OIDC users. A valid JWT that does not carry the configured claim is denied with **403 Forbidden**. Every OIDC user must have a groups claim in their JWT and match a `GroupBinding` to access any resource.

The one exception is [client credentials](../configuration/oidc/ci-cd.md#client-credentials) tokens. When `server.oidc.allowClientCredentials` is enabled, the server synthesizes a virtual group from the token's `sub` claim (`"client:<sub>"`), so a groups claim is not required in the JWT itself.

Confirm that your Dex connector emits the groups claim. Connector configuration varies; see the Dex connector documentation for your IdP.

## GroupBinding Resource

### Example

```yaml
apiVersion: opendepot.defdev.io/v1alpha1
kind: GroupBinding
metadata:
  name: platform-team-binding
  namespace: opendepot-system
spec:
  expression: '"platform-team" in groups'
  moduleResources:
    - "aws-*"
    - "gcp-networking"
  providerResources:
    - "aws"
    - "google"
```

### Spec Fields

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `expression` | `string` | Yes | An [expr-lang](https://expr-lang.org/) boolean expression evaluated against the user's groups. Must return `true` or `false`. |
| `moduleResources` | `[]string` | No | Glob patterns for module names the group may access. Empty list denies access to all modules. |
| `providerResources` | `[]string` | No | Exact provider type names the group may access, or `["*"]` to allow all providers. Empty list denies access to all providers. |
| `ociArtifactResources` | `[]string` | No | Glob patterns for OCIArtifact names the group may read through the `/v2/` registry and the UI. Empty list denies access. See [OCI Artifacts](oci-artifacts.md). |
| `mcpServerResources` | `[]string` | No | Glob patterns for MCPServer names the group may access. Empty list denies access. See [MCP Servers](mcp-servers.md). |
| `schematicResources` | `[]string` | No | Glob patterns for Schematic names the group may read. Empty list denies access. See [Schematics](schematics.md#access-and-write-rules). |
| `schematicManagement` | `bool` | No | Allow the group to create, update, import, and delete Schematics in the namespaces listed in `schematicNamespaces`. Requires `server.schematicManagement.enabled`. |
| `schematicNamespaces` | `[]string` | No | Namespaces where `schematicManagement` applies. |
| `jevSecretRef` | `SecretKeySelector` | No | Secret in the server namespace that holds the Jev token for this group. The key defaults to `jevToken`. When unset, the server uses `server.jev.defaultSecretRef`. See [Assembly Line](../configuration/assembly-line.md#agent-assemblies). |

### ociArtifactResources

`ociArtifactResources` takes glob patterns for OCIArtifact names. A group with `ociArtifactResources: ["*"]` can read every OCIArtifact in the cluster. A caller with a GroupBinding that matches no pattern gets `404 NAME_UNKNOWN` for the repository, so the artifact stays hidden. Callers without a GroupBinding are governed by RBAC alone. See [OCI Artifacts](oci-artifacts.md#access).

### schematicResources

`schematicResources` takes glob patterns for Schematic names. It controls reads only. Writes also need `schematicManagement` and a namespace in `schematicNamespaces`. See [Schematics](schematics.md#access-and-write-rules).

### Expression Syntax

The `expression` field uses [expr-lang](https://expr-lang.org/) syntax. The evaluation environment exposes one variable:

| Variable | Type | Description |
|----------|------|-------------|
| `groups` | `[]string` | Groups extracted from the user's JWT groups claim. |

**Examples:**

```
"platform-team" in groups
"platform-team" in groups || "platform-readonly" in groups
len(groups) > 0
```

!!! tip "Client credentials identities"
    When `server.oidc.allowClientCredentials` is enabled, the token's `sub` claim is mapped to the virtual group `"client:<sub>"`. For Dex client credentials tokens the `sub` equals the Dex client `id` (e.g. `ci-pipeline` → `"client:ci-pipeline"`). Use this in expressions to grant machine clients scoped access:
    ```
    "client:ci-pipeline" in groups
    ```
    Inspect the JWT to confirm the `sub` value before writing the expression.

    See [Client Credentials (Machine-to-Machine)](../configuration/oidc/ci-cd.md#client-credentials) for full setup details.

!!! warning
    A `GroupBinding` with an invalid or failing expression fails closed. The server logs an `ERROR` entry and denies the request with `403 Forbidden` instead of skipping to the next binding. Check server logs to diagnose expression errors.

### Module Resource Glob Patterns

`moduleResources` uses [`path.Match`](https://pkg.go.dev/path#Match) semantics, supporting the `*` wildcard:

| Pattern | Matches | Does not match |
|---------|---------|----------------|
| `aws-*` | `aws-vpc`, `aws-eks`, `aws-s3-bucket` | `gcp-gke` |
| `terraform-aws-*` | `terraform-aws-eks`, `terraform-aws-vpc` | `terraform-google-gke` |
| `*` | every module name | — |
| `my-module` | exactly `my-module` | `my-module-v2` |

`providerResources` takes exact provider type names (e.g., `aws`, `google`, `azurerm`) or the literal `"*"` to allow all providers. No partial wildcard matching is applied to provider names.

An empty `moduleResources` or `providerResources` list denies access to all resources of that type. To allow access to all modules, use `["*"]`; to allow access to all providers, use `["*"]`.

## Configuring the Groups Claim Name

The server reads the `groups` JWT claim by default. If your IdP uses a different claim name, set `server.oidc.groupsClaim` in your Helm values:

```yaml
server:
  oidc:
    groupsClaim: "cognito:groups"
```

This sets the `--oidc-groups-claim` server flag.

## Example: Team-Based Access

Two GroupBindings restricting access by team:

**Platform team** — full access to AWS and Google resources:

```yaml
apiVersion: opendepot.defdev.io/v1alpha1
kind: GroupBinding
metadata:
  name: 01-platform-team
  namespace: opendepot-system
spec:
  expression: '"platform" in groups || "platform-readonly" in groups'
  moduleResources:
    - "terraform-aws-*"
    - "terraform-google-gke"
  providerResources:
    - "aws"
    - "google"
```

**App teams** — access to shared modules only:

```yaml
apiVersion: opendepot.defdev.io/v1alpha1
kind: GroupBinding
metadata:
  name: 02-app-teams
  namespace: opendepot-system
spec:
  expression: '"developers" in groups'
  moduleResources:
    - "shared-*"
  providerResources:
    - "aws"
```

Apply both:

```bash
kubectl apply -f groupbindings.yaml
```

!!! note
    GroupBindings must be created in the same namespace as the OpenDepot server (default: `opendepot-system`). The server `ServiceAccount` is granted `get`, `list`, and `watch` on `groupbindings` in that namespace by the Helm chart.

## Access Logging

The server emits structured JSON log entries for every authorization decision. These provide a full audit trail for OIDC access:

| Event | Level | Key Fields |
|-------|-------|-----------|
| JWT verified | `DEBUG` | `subject`, `groups_claim`, `groups` |
| Missing groups claim | `WARN` | `subject`, `groups_claim` |
| GroupBinding matched | `INFO` | `subject`, `groups`, `binding_name`, `expression` |
| Expression invalid or failed | `ERROR` | `binding_name`, `expression`, `error` |
| Resource access allowed | `INFO` | `subject`, `binding_name`, `resource_type`, `resource_name`, `namespace` |
| Resource access denied | `WARN` | `subject`, `binding_name`, `resource_type`, `resource_name`, `namespace` |

View server logs:

```bash
kubectl logs -n opendepot-system -l app=server --follow
```

ScanPolicy writes add structured `ScanPolicy created`, `ScanPolicy updated`, and
`ScanPolicy deleted` events with the subject, namespace, and policy name. These
events complement Kubernetes API-server audit records; they do not replace them.
Use [SecurityGroupBinding](security-groupbinding.md) to grant policy administration
without changing Registry access.

## See Also

- [OIDC Helm Configuration](../configuration/oidc/index.md) — enable OIDC before deploying GroupBindings
- [API Reference — GroupBinding](../reference/api.md#groupbinding) — full field reference
- [Kubernetes RBAC](../reference/rbac/index.md) — cluster-level access control
