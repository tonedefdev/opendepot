---
tags:
  - upgrading
  - releases
  - breaking-changes
---

# Upgrading

Breaking changes and upgrade steps for each OpenDepot release. Check this page before running `helm upgrade` on an existing installation.

!!! tip
    Helm does not update CRDs during `helm upgrade`. Always apply the latest CRDs before upgrading:
    ```bash
    helm show crds opendepot/opendepot | kubectl apply --server-side -f -
    ```

## v0.13.0

v0.13.0 updates the chart and application version to `0.13.0`. This release adds OCI artifact mirroring and builds, MCP servers, Schematics, and the agent assemblies. It merges the Module and Provider controllers into one IaC controller.

### Breaking Changes

- **Module and Provider controllers merged into `iac-controller`.** The `module-controller` and `provider-controller` deployments no longer exist. The single `iac-controller` deployment runs both reconcilers. Move the `module.*` and `provider.*` values to `iac.*` (see [IaC values](#iac-values)).

### New CRDs and RBAC

The chart adds these CRDs: `OCIArtifact`, `MCPServer`, and `Schematic`. The `GroupBinding` CRD gains the `ociArtifactResources`, `mcpServerResources`, `schematicResources`, `schematicManagement`, `schematicNamespaces`, and `jevSecretRef` fields. Helm does not update CRDs during `helm upgrade`, so apply the chart CRDs before you upgrade.

```bash
kubectl apply --server-side -f chart/opendepot/crds/
```

Or, for a published chart:

```bash
helm show crds opendepot/opendepot | kubectl apply --server-side -f -
```

### IaC values

The IaC controller reads `iac.*` values. Each `iac.<key>` falls back to `module.<key>`, then `provider.<key>`, then the built-in default. An unset `iac` key therefore keeps the value you set under the old names. The chart prints a deprecation warning when `module` or `provider` values are set.

| Deprecated value | Replacement |
|------------------|-------------|
| `module.enabled`, `provider.enabled` | `iac.enabled` |
| `module.replicaCount`, `provider.replicaCount` | `iac.replicaCount` |
| `module.image.*`, `provider.image.*` | `iac.image.*` |
| `module.resources`, `provider.resources` | `iac.resources` |
| `module.nodeSelector`, `provider.nodeSelector` | `iac.nodeSelector` |
| `module.tolerations`, `provider.tolerations` | `iac.tolerations` |
| `module.affinity`, `provider.affinity` | `iac.affinity` |
| `module.zapLogLevel`, `provider.zapLogLevel` | `iac.zapLogLevel` |

The `module.*` and `provider.*` values are removed in 0.14.0.

!!! note
    `provider.enabled` defaulted to `false` in 0.12.0. The IaC controller is enabled by default, so provider mirroring runs after the upgrade unless you set `iac.enabled: false`.

### Upgrade Steps

1. Apply the CRDs from the 0.13.0 chart.
2. Move `module.*` and `provider.*` values to `iac.*`.
3. Run `helm upgrade`. Confirm the `iac-controller` deployment is running and that the old `module-controller` and `provider-controller` deployments are removed.

## v0.12.0

v0.12.0 updates the chart and application version to `0.12.0`. This release adds the agents.v1 registry for Skills and Agents. The agent deployment sets a `RuntimeDefault` seccomp profile as part of this release.

### Breaking Changes

- **Client credentials require an audience list.** When `server.oidc.allowClientCredentials` is `true`, the server accepts only Dex client credentials tokens whose `aud` is listed in `server.oidc.clientCredentialsAudiences`. The chart fails to render when that list is empty. See [Client credentials audiences](#client-credentials-audiences).

### New CRDs and RBAC

The `ScanPolicy` CRD gains `spec.jevExemptions` and the `activeJevExemptions` and `expiredJevExemptions` status counts. The `Version` CRD gains the `contentDigest` and exemption fields on `status.jevAssessment`. Helm does not update CRDs during `helm upgrade`, so apply the chart CRDs before you upgrade.

The Version controller also needs a new RBAC rule that lets it create and patch Events in the `events.k8s.io` API group. The chart adds the rule. It records `JevExemptionApplied` and `JevExemptionRevoked` events.

### Critical Jev assessments set needsReview

A Jev assessment with a `Critical` risk level now sets `status.jevAssessment.needsReview` to `true`, in addition to blocking the Version. Before this change, `Critical` blocked the Version without setting the field. A completed assessment from before this change is reused unchanged, so its `needsReview` value does not change until the Version is assessed again. See [Thresholds](guides/agents-jev.md#thresholds).

### Client credentials audiences

Before this release, the server accepted a Dex client credentials token from any client ID. It now accepts only tokens whose `aud` is listed in `clientCredentialsAudiences`. Existing deployments that set `server.oidc.allowClientCredentials: true` must add the list before they upgrade. The chart fails to render, and the server refuses to start, when the list is empty.

```yaml
server:
  oidc:
    allowClientCredentials: true
    clientCredentialsAudiences:
      - ci-pipeline
```

List every Dex client ID that uses the `client_credentials` grant. Tokens from other clients receive `401 Unauthorized` after the upgrade.

### Upgrade Steps

1. If `server.oidc.allowClientCredentials` is `true`, set `server.oidc.clientCredentialsAudiences` to the Dex client IDs that use the `client_credentials` grant. The chart fails to render without this list. For installs that do not use Helm, pass `--oidc-client-credentials-audiences` with a comma-separated list instead:
    ```yaml
    server:
      oidc:
        allowClientCredentials: true
        clientCredentialsAudiences:
          - ci-pipeline
    ```
2. Apply the updated CRDs from the chart:
    ```bash
    kubectl apply -f chart/opendepot/crds/
    ```
3. Upgrade the chart:
    ```bash
    helm upgrade opendepot chart/opendepot \
       -n opendepot-system \
       -f my-values.yaml
    ```

### New CRDs

The release adds the `Skill` and `Agent` CRDs. Helm does not update CRDs during `helm upgrade`, so apply them before you upgrade:

```bash
helm show crds opendepot/opendepot | kubectl apply --server-side -f -
```

The agent service is disabled by default. The `GroupBinding` CRD gains the `skillResources` and `agentResources` fields. An empty list denies access to skills and agents, so add these fields to grant access. See [agents](guides/agents-publishing.md) for setup.

### Depot version history

The Depot CRD adds `spec.global.providerConfig` and `spec.global.versionHistoryLimit`.
Depots trim `spec.versions` to the newest N matching versions, so trimmed versions no longer return on later polls.

Helm does not update CRDs in the `crds/` directory on `helm upgrade`. Apply the new Depot CRD before you upgrade:

```bash
kubectl apply -f chart/opendepot/crds/opendepot.defdev.io_depots.yaml
```

The Depot `GlobalConfig` printer column now reads `.spec.global`, the JSON key.
Before this release, the column was always blank in `kubectl get depots`.

### Depot global defaults

The `global.moduleConfig` and `global.providerConfig` blocks accept only default fields. Identity fields belong on each entry.

- `global.moduleConfig` accepts `fileFormat`, `immutable`, `githubClientConfig`, `storageConfig`, and `versionHistoryLimit`.
- `global.providerConfig` accepts `operatingSystems`, `architectures`, `githubClientConfig`, `storageConfig`, and `versionHistoryLimit`.
- Neither block accepts `name`, `namespace`, `sourceRepository`, `versionConstraints`, `provider`, `repoOwner`, or `repoUrl`. Set these on each entry.
- `global.providerConfig.upstreamRegistry` is removed. Set `upstreamRegistry` on each `providerConfigs` entry. Each entry already defaults to `registry.opentofu.org`, so the removed global field never applied to entries.

The API server removes fields that the restricted schema does not define when it decodes a Depot. It returns no error or warning. Existing Depots that set `global.providerConfig.upstreamRegistry` or an identity field in a global block have those fields pruned silently. The controller already ignored these fields, so pruning does not change what the Depot manages. Remove them from your manifests so that your source matches the stored object.

`versionHistoryLimit` in `global`, `global.moduleConfig`, and `global.providerConfig` now has `minimum: 0`. The API server rejects a negative value. Use `0` or remove the field to keep all versions.

Provider entries now inherit `spec.global.githubClientConfig`. Before this change, they did not. When the top-level block sets `useAuthenticatedClient: true`, source scans for provider Versions use the GitHub App token by default. This can read `go.mod` data from private repositories, and the Trivy findings are stored in Version status. This is intentional. To keep a provider unauthenticated, set `githubClientConfig.useAuthenticatedClient: false` on that provider entry. See [Options](guides/depot.md#options) for the precedence order.

Helm does not upgrade CRDs in the `crds/` directory. If you use `global` defaults, apply the updated Depot CRD before you upgrade to 0.12.0. Run this from the root of the OpenDepot repository:

```bash
kubectl apply -f chart/opendepot/crds/opendepot.defdev.io_depots.yaml
```

Without the updated CRD, the API server keeps the old schema. The restrictions and `minimum: 0` are not enforced until you apply it.

### Dex and OIDC client secret

When Dex and OIDC are enabled, the chart fails to render unless
`server.oidc.clientSecretName` is set and matches a `secretRef` name in
`dex.envFrom`. Before this release, a mismatch rendered successfully, and Dex
started without the client secret.

Use any Secret name, but set the same name in both `server.oidc.clientSecretName`
and `dex.envFrom`. The Secret must contain the `OPENDEPOT_DEX_CLIENT_SECRET` key.

## v0.11.0

v0.11.0 updates the chart and application version to `0.11.0`. Download
statistics now use Prometheus instead of Valkey, and the Stats page queries
Prometheus over a 90-day lookback by default.

### Vulnerability Blocking Thresholds

`scanning.blockOnHigh` now blocks HIGH **and** CRITICAL findings. In `0.10.x`,
it blocked only HIGH, so CRITICAL findings did not block reconciliation. Before
upgrading, review any `Version` that has CRITICAL findings. This release may
block reconciliation for those versions. Add a `ScanPolicy` `exemptions`
entry to allow a specific finding.

### Prometheus Statistics

Prometheus replaces Valkey as the statistics backend. The chart can optionally
install a minimal kube-prometheus-stack. It is disabled by default. Enable it
explicitly:

```yaml
monitoring:
   bundled:
      enabled: true
```

The server exposes download counters and registry state gauges at `/metrics` on
the `metrics` port of the `server` Service. The chart creates a `ServiceMonitor`
for Prometheus Operator discovery. Existing Prometheus users should leave the
bundled stack disabled, set `server.stats.prometheusURL` to the existing
Prometheus HTTP API base URL, and ensure that Prometheus scrapes the OpenDepot
Service. Set `server.metrics.serviceMonitor.additionalLabels` if the existing
operator requires matching labels, or disable the ServiceMonitor when another
scrape configuration is already in place. The URL must be absolute.

When `server.stats.prometheusURL` is empty and `monitoring.enabled` is `true`,
the server uses the bundled Prometheus service address. That service exists only
when `monitoring.bundled.enabled` is `true`. To keep time series beyond the local
90-day window, configure `monitoring.prometheus.prometheusSpec.remoteWrite` for
Mimir or another Prometheus-compatible system.

### Security and Configuration Changes

- Assembly Line validation runs OpenTofu `init` only. Retained and streamed
   OpenTofu output is bounded by `assembly.maxOutputBytes`.
- Provider schema extraction validates provider source, version, and path
   inputs, bounds subprocess output, and applies the configured extraction
   timeout.
- The Version controller no longer exposes a directly mounted ServiceAccount
   token. It stages credentials in the pod through an init container and uses a
   `token-refresh-helper` sidecar to refresh the projected token. The chart grants
   only namespace-scoped Pod-delete and Secret-read permissions for this flow.
- Init containers use bounded CPU and memory resources.
- UI dependencies include security patches. No application configuration change
   is required for this update.
- Production UI OIDC base URLs and discovered endpoints require HTTPS. HTTP is
   available only with `global.developmentMode: true`; UI state and session
   cookies use secure cookie settings in normal deployments.
- The `-assembly` Server and Version controller images source-build pinned OpenTofu; the
   default images do not include it. The Trivy-enabled Version controller image source-builds pinned Trivy.

### Upgrade Steps

1. Apply the updated CRDs:
    ```bash
    helm show crds opendepot/opendepot | kubectl apply --server-side -f -
    ```
2. Remove Valkey values, ACL Secrets, and
   `server.stats.valkeyPasswordSecretName` overrides from custom values files.
   Choose one Prometheus setup. For the bundled stack, enable it:
    ```yaml
    monitoring:
       bundled:
          enabled: true
    ```
   For an existing Prometheus deployment, keep the bundled stack disabled and
   set its HTTP API URL instead:
    ```yaml
    server:
       stats:
          prometheusURL: https://prometheus.example.com
    ```
3. Upgrade the chart:
    ```bash
    helm upgrade opendepot opendepot/opendepot \
       -n opendepot-system \
       -f my-values.yaml
    ```

Keep production UI OIDC URLs on HTTPS. Do not enable `global.developmentMode`
to bypass that requirement outside local development.

## v0.10.0

v0.10.0 enables Valkey ACL authentication and the bundled Dex reverse proxy by default. All existing installations must create a Valkey password Secret. Existing OIDC installations must also review their Dex configuration.

### Breaking Changes

- **Valkey authentication is required outside development mode.** The chart rejects `valkey.auth.enabled: false` unless `global.developmentMode: true`.
- **A pre-existing Secret is required.** The default configuration expects an `opendepot-valkey-auth` Secret with a `default` key in the OpenDepot namespace. The chart does not create this Secret.
- **The Valkey and server Secret names must match.** If you use a custom Secret name, set both `valkey.auth.usersExistingSecret` and `server.stats.valkeyPasswordSecretName` to that name.

### OIDC Default Change

`server.oidc.dexProxy.enabled` now defaults to `true`. This hardens bundled Dex deployments by proxying `/dex/*` through the existing server or UI ingress, so Dex no longer requires a separate public ingress or hostname.

This change does not affect installations with OIDC disabled. Existing OIDC installations require action in either of these cases:

- **Bundled Dex with an internal or auto-derived issuer:** Set `server.oidc.issuerUrl` and `dex.config.issuer` to the same external, path-based URL served by the existing ingress, such as `https://opendepot.example.com/dex`.
- **External or separately exposed Dex:** Set `server.oidc.dexProxy.enabled: false`. The bundled proxy cannot target an externally managed issuer.

### Provider Upstream Registry Selection

v0.10.0 adds `spec.providerConfig.upstreamRegistry` to `Provider` resources and `spec.providerConfigs[].upstreamRegistry` to `Depot` resources. The field selects the canonical registry used for provider discovery, downloads, Network Mirror identity, and OpenDepot Workshop snippets.

Supported values are:

- `registry.opentofu.org` (default)
- `registry.terraform.io`

Existing resources require no changes. When the field is omitted, OpenDepot continues to use `registry.opentofu.org`, matching the behavior of earlier releases.

Set the field explicitly to mirror a provider from the Terraform Registry:

=== "Provider"

      ```yaml
      apiVersion: opendepot.defdev.io/v1alpha1
      kind: Provider
      metadata:
         name: aws
         namespace: opendepot-system
      spec:
         providerConfig:
            name: aws
            namespace: hashicorp
            upstreamRegistry: registry.terraform.io
      ```

=== "Depot"

      ```yaml
      apiVersion: opendepot.defdev.io/v1alpha1
      kind: Depot
      metadata:
         name: upstream-providers
         namespace: opendepot-system
      spec:
         providerConfigs:
            - name: aws
               namespace: hashicorp
               upstreamRegistry: registry.terraform.io
      ```

The provider retains its canonical source address, such as `registry.terraform.io/hashicorp/aws`. Configure the same hostname in the `network_mirror.include` and `direct.exclude` patterns in `.tofurc` or `.terraformrc`. See [Consuming Providers](guides/providers.md#default-workflow-network-mirror) for complete examples.

### Upgrade Steps

1. Apply the updated CRDs:
   ```bash
   helm show crds opendepot/opendepot | kubectl apply --server-side -f -
   ```
2. Create the Valkey ACL Secret before running `helm upgrade`:
   ```bash
   kubectl create secret generic opendepot-valkey-auth \
     --namespace opendepot-system \
     --from-literal=default='<strong-random-password>'
   ```
3. If you use a custom Secret name, add matching references to your values file:
   ```yaml
   valkey:
     auth:
       usersExistingSecret: my-valkey-auth

   server:
     stats:
       valkeyPasswordSecretName: my-valkey-auth
   ```
4. If OIDC is enabled, choose the appropriate Dex configuration:

=== "Bundled Dex"

       Set the same external, path-based issuer URL for the server and Dex:

       ```yaml
       dex:
         enabled: true
         config:
           issuer: https://opendepot.example.com/dex

       server:
         oidc:
           enabled: true
           issuerUrl: https://opendepot.example.com/dex
       ```

       Expose `/dex` through the existing server or UI ingress. A separate Dex ingress is no longer required.

=== "External or separately exposed Dex"

      Disable the bundled proxy explicitly:

      ```yaml
      server:
      oidc:
         dexProxy:
            enabled: false
      ```

5. Upgrade the chart:
   ```bash
   helm upgrade opendepot opendepot/opendepot -n opendepot-system -f my-values.yaml
   ```
6. Confirm that Valkey and the server are ready:
   ```bash
   kubectl rollout status deployment/valkey -n opendepot-system
   kubectl rollout status deployment/server -n opendepot-system
   ```

!!! warning
    Do not disable Valkey authentication in production. `global.developmentMode: true` permits unauthenticated Valkey only for local development environments.

## v0.9.0

v0.9.0 adds an opt-in reverse proxy so Dex never needs its own public ingress or hostname. See [Proxying Dex Through the Server](configuration/oidc/proxy.md#proxy-dex-through-the-server).

Set `server.oidc.dexProxy.enabled: true` to have the server reverse-proxy `/dex/*` requests to the bundled Dex service. This is fully backward compatible — the flag defaults to `false`, and existing `dex.enabled: true` deployments with a separately exposed Dex continue to work unchanged.

### Upgrade Steps

1. Apply the updated CRDs:
   ```bash
   helm show crds opendepot/opendepot | kubectl apply --server-side -f -
   ```
2. Upgrade the chart:
   ```bash
   helm upgrade opendepot opendepot/opendepot -n opendepot-system -f my-values.yaml
   ```
3. (Optional) To adopt the recommended proxy mode, set `dex.config.issuer` and `server.oidc.issuerUrl` to the same external, path-based URL and enable `server.oidc.dexProxy.enabled: true`. See [Proxying Dex Through the Server](configuration/oidc/proxy.md#proxy-dex-through-the-server) for the full walkthrough.

No action is required to keep existing behavior — `dexProxy.enabled` defaults to `false`.

## v0.8.0

v0.8.0 adds automatic README resolution for modules. See [Module READMEs](guides/operations.md#module-readmes) and the [OpenDepot Workshop README rendering](guides/registry-explorer/module-details.md#usage-and-readme).

### New RBAC Permissions

The version-controller ServiceAccount now requires `configmaps` (`create`, `get`, `list`, `patch`, `update`, `watch`) to store resolved READMEs, and the server ServiceAccount now requires `configmaps` (`get`, `list`, `watch`) to serve them through the browse API. Both rules are added automatically by the Helm chart — no values changes are required. See [Controller Permissions](reference/rbac/controller-permissions.md).

### Upgrade Steps

1. Apply the updated CRDs:
   ```bash
   helm show crds opendepot/opendepot | kubectl apply --server-side -f -
   ```
2. Upgrade the chart:
   ```bash
   helm upgrade opendepot opendepot/opendepot -n opendepot-system -f my-values.yaml
   ```

No manual action is required for existing `Module` and `Version` resources — the version controller resolves and stores READMEs automatically on each Version's next reconcile, or immediately when `forceSync: true` is set.

## v0.6.0

v0.6.0 replaces the SQLite download-stats backend with a bundled Valkey instance.

### Breaking Changes

- **`--stats-db-path` is removed.** The server flag no longer exists.
- **`server.stats` values block is removed.** Remove `server.stats.emptyDir`, `server.stats.persistence.*`, or any other old `server.stats` key from your `values.yaml`. The chart does not validate values against a schema, so these keys are ignored rather than rejected.
- **Stats history is not migrated.** Valkey starts with a clean slate — download counts accumulated in the previous SQLite database are not carried over. Historic data can be discarded or archived manually before upgrading.

### Upgrade Steps

1. Apply the updated CRDs:
   ```bash
   helm show crds opendepot/opendepot | kubectl apply --server-side -f -
   ```
2. Remove any `server.stats` keys from your `values.yaml`.
3. Upgrade the chart:
   ```bash
   helm upgrade opendepot opendepot/opendepot -n opendepot-system -f my-values.yaml
   ```

Valkey is deployed automatically as part of the chart. Download tracking resumes immediately after the server pod becomes ready. For production clusters, `valkey.dataStorage.enabled: true` (the default) ensures stats survive pod restarts — no additional configuration is required.

## v0.5.0

### Breaking Changes

| Change | Affected field | Action required |
|--------|---------------|----------------|
| `Provider.status.sourceScans` removed; per-version provider source scans moved to `Version.status.sourceScan` | `ProviderStatus`, `VersionStatus` | Update any automation or scripts that read `.status.sourceScans` on a `Provider` resource. Provider source scan results are now stored on each `Version` resource in `status.sourceScan`, alongside module IaC scan results. |
| `Provider.status.resolvedSourceRepository` added (read-only, string) | `ProviderStatus` | No action required. The field is populated automatically by the Version controller after the first scan. |

### Upgrade Steps

1. Apply the updated CRDs:
   ```bash
   helm show crds opendepot/opendepot | kubectl apply --server-side -f -
   ```
2. Update any scripts or automation reading `Provider.status.sourceScans` to read `Version.status.sourceScan` instead.
3. Upgrade the chart:
   ```bash
   helm upgrade opendepot opendepot/opendepot -n opendepot-system -f my-values.yaml
   ```
