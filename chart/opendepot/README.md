# OpenDepot Helm Chart

A Helm chart for deploying OpenDepot, a self-hosted OpenTofu/Terraform Module and Provider Registry, on Kubernetes.

## Overview

This chart deploys five OpenDepot services:

| Service | Default | Description |
|---------|---------|-------------|
| **Version Controller** | Enabled | Fetches module source from GitHub and stores it in the configured backend |
| **Module Controller** | Enabled | Orchestrates `Version` resource creation and lifecycle |
| **Depot Controller** | Enabled | Pulls modules from external sources based on version constraints |
| **Provider Controller** | Disabled | Mirrors provider binaries from upstream provider registries (`registry.opentofu.org` or `registry.terraform.io`) |
| **Server** | Enabled | Implements the Terraform Module Registry Protocol API |

All images are pulled from `ghcr.io/tonedefdev/opendepot/` and default to the tag set in `global.image.tag`.

## Prerequisites

- Kubernetes 1.25+
- Helm 3.0+
- OpenDepot CRDs installed (see below)

## Installing CRDs

CRDs are bundled in the `crds/` directory of this chart and are applied automatically on `helm install`. To install them manually:

```bash
kubectl apply -f chart/opendepot/crds/
```

To remove CRDs (this deletes all OpenDepot custom resources):

```bash
kubectl delete -f chart/opendepot/crds/
```

## Quick Start

```bash
# Minimal install — uses opendepot-system namespace by default
helm install opendepot ./chart/opendepot \
  -n opendepot-system --create-namespace

# Override the global image tag
helm install opendepot ./chart/opendepot \
  -n opendepot-system --create-namespace \
  --set global.image.tag=1.0.0
```

## Configuration Reference

### Global

| Parameter | Default | Description |
|-----------|---------|-------------|
| `global.namespace` | `opendepot-system` | Kubernetes namespace for all resources |
| `global.imagePullPolicy` | `IfNotPresent` | Image pull policy applied to all containers |
| `global.developmentMode` | `false` | Disable read-only root filesystems for local live-update workflows such as Tilt. Do not enable in production |
| `global.image.tag` | `""` | Default image tag for all services. Defaults to `Chart.AppVersion` when empty; set to override |

### Version Controller

| Parameter | Default | Description |
|-----------|---------|-------------|
| `version.enabled` | `true` | Deploy the Version controller |
| `version.replicaCount` | `1` | Number of replicas |
| `version.zapLogLevel` | `""` | `--zap-log-level` passed to the controller. Leave empty for the default (`info`); set to `5` for verbose debug logging |
| `version.image.repository` | `ghcr.io/tonedefdev/opendepot/version-controller` | Image repository |
| `version.image.tag` | `""` | Per-service tag override (falls back to `global.image.tag`) |
| `version.resources` | `100m / 512Mi / 512Mi` req (cpu / memory / ephemeral-storage), `4Gi / 2Gi` limit (memory / ephemeral-storage) | Resource requests and limits |
| `version.nodeSelector` | `{}` | Node selector |
| `version.tolerations` | `[]` | Tolerations |
| `version.affinity` | `{}` | Affinity rules |

### IaC Controller

The IaC controller runs the Module and Provider reconcilers in one deployment (`iac-controller`). It is enabled by default. Provider reconciliation has no separate switch; use `iac.enabled` to turn it off.

Every `iac.*` key is optional. An unset key falls back to the deprecated `module.<key>` or `provider.<key>` value, then to the built-in default.

| Parameter | Default | Description |
|-----------|---------|-------------|
| `iac.enabled` | `true` | Deploy the IaC controller |
| `iac.replicaCount` | `1` | Number of replicas |
| `iac.zapLogLevel` | `""` | `--zap-log-level` passed to the controller. Leave empty for the default (`info`); set to `5` for verbose debug logging |
| `iac.image.repository` | `ghcr.io/tonedefdev/opendepot/iac-controller` | Image repository |
| `iac.image.tag` | `""` | Per-service tag override (falls back to `global.image.tag`) |
| `iac.resources` | `100m / 128Mi / 128Mi` req (cpu / memory / ephemeral-storage), `1000m / 512Mi` limit (cpu / memory) | Resource requests and limits |
| `iac.nodeSelector` | `{}` | Node selector |
| `iac.tolerations` | `[]` | Tolerations |
| `iac.affinity` | `{}` | Affinity rules |

!!! warning
    The `module` and `provider` values are deprecated. They still work in 0.13.0, and the chart prints a warning when they are set. They are removed in 0.14.0. The `module-controller` and `provider-controller` deployments no longer exist. Move these values to `iac.*`. See [Upgrading](../../docs/upgrading.md#v0130).

### OCI Artifacts

| Parameter | Default | Description |
|-----------|---------|-------------|
| `oci.enabled` | `false` | Deploy the OCI controller and enable the `/v2/` read endpoints |
| `oci.allowedRegistries` | `[]` | Upstream registry hosts that OCIArtifact mirrors may use. An empty list denies every mirror. Passed to depot, oci, version, and server |
| `oci.helmRepository.enabled` | `true` | Serve the Helm chart repository index. Only takes effect when `oci.enabled=true` |
| `oci.verify.defaultRequired` | `false` | Cluster-wide default for cosign verification when an artifact does not set `required` |
| `oci.builds.enabled` | `false` | Enable in-cluster rootless BuildKit builds for OCIArtifact `build` sources. See [In-Cluster OCI Builds](../../docs/guides/oci-builds.md) |

### MCP Servers

| Parameter | Default | Description |
|-----------|---------|-------------|
| `mcp.enabled` | `false` | Enable MCPServer reconciliation. Also set `version.image.mcpVariant=true` |
| `mcp.allowedRegistries.npm` | `["registry.npmjs.org"]` | npm registry hosts that MCPServer `Npm` sources may use |
| `mcp.allowedRegistries.pypi` | `["pypi.org", "files.pythonhosted.org"]` | PyPI hosts that MCPServer `PyPI` sources may use |
| `mcp.pypi.defaultPlatforms` | `["manylinux_2_28_x86_64", "manylinux_2_28_aarch64", "macosx_11_0_arm64"]` | Wheel platforms used when a PyPI package does not specify `platforms` |

### Schematics

| Parameter | Default | Description |
|-----------|---------|-------------|
| `server.schematicManagement.enabled` | `true` | Allow Schematic writes under the Schematic write rule. Set `false` for a read-only catalog |
| `schematics.builtin.enabled` | `""` | Install the built-in Schematics into the release namespace. Empty follows `assembly.enabled` |

### Depot Controller

| Parameter | Default | Description |
|-----------|---------|-------------|
| `depot.enabled` | `true` | Deploy the Depot controller |
| `depot.replicaCount` | `1` | Number of replicas |
| `depot.zapLogLevel` | `""` | `--zap-log-level` passed to the controller. Leave empty for the default (`info`); set to `5` for verbose debug logging |
| `depot.image.repository` | `ghcr.io/tonedefdev/opendepot/depot-controller` | Image repository |
| `depot.image.tag` | `""` | Per-service tag override |
| `depot.resources` | `100m / 128Mi / 128Mi` req (cpu / memory / ephemeral-storage), `512Mi` limit (memory) | Resource requests and limits |
| `depot.nodeSelector` | `{}` | Node selector |
| `depot.tolerations` | `[]` | Tolerations |
| `depot.affinity` | `{}` | Affinity rules |

### Provider Mirroring

Provider mirroring runs in the IaC controller (see [IaC Controller](#iac-controller)). It mirrors provider binaries from upstream provider registries (`registry.opentofu.org` or `registry.terraform.io`) into your registry. Provider archives can be several hundred megabytes each, so size the `iac.resources` and storage for your provider set.

### Server

| Parameter | Default | Description |
|-----------|---------|-------------|
| `server.enabled` | `true` | Deploy the Server |
| `server.replicaCount` | `1` | Number of replicas |
| `server.anonymousAuth` | `false` | Allow unauthenticated requests (`--anonymous-auth` flag) |
| `server.useBearerToken` | `true` | Require bearer token authentication (`--use-bearer-token` flag) |
| `server.image.repository` | `ghcr.io/tonedefdev/opendepot/server` | Image repository |
| `server.image.tag` | `""` | Per-service tag override |
| `server.service.type` | `LoadBalancer` | Kubernetes service type |
| `server.service.port` | `80` | Exposed service port |
| `server.service.targetPort` | `8080` | Container port |
| `server.resources` | `100m / 128Mi / 128Mi` req (cpu / memory / ephemeral-storage), `512Mi` limit (memory) | Resource requests and limits |
| `server.nodeSelector` | `{}` | Node selector |
| `server.tolerations` | `[]` | Tolerations |
| `server.affinity` | `{}` | Affinity rules |

#### Server — TLS

| Parameter | Default | Description |
|-----------|---------|-------------|
| `server.tls.enabled` | `false` | Mount TLS certificate and pass paths to the server binary |
| `server.tls.certPath` | `/etc/tls/tls.crt` | Path inside the container for the TLS certificate |
| `server.tls.keyPath` | `/etc/tls/tls.key` | Path inside the container for the TLS private key |

When TLS is enabled the chart mounts a `Secret` named `opendepot-tls` as a volume at the directory containing `certPath`. Create the secret before installing:

```bash
kubectl create secret tls opendepot-tls \
  --cert=path/to/cert.crt \
  --key=path/to/key.key \
  -n opendepot-system
```

When the UI is enabled, NGINX verifies the server certificate for its API, registry discovery, and Dex proxy requests. Publicly trusted certificates use the UI image's system CA bundle. For a private CA, include its PEM certificate as the `ca.crt` key in `opendepot-tls` and set `ui.serverCACertPath: /etc/tls/ca.crt`. The default certificate name is `server.<global.namespace>.svc.cluster.local`; set `ui.serverTLSName` when the server certificate uses a different DNS name.

#### UI — Upstream TLS

When `server.tls.enabled=true`, NGINX verifies the server certificate and hostname for all HTTPS upstream requests by default. It trusts the UI image's system CA bundle unless `ui.serverCACertPath` is set. For a private CA, the path must point to the `ca.crt` key mounted from the `opendepot-tls` Secret.

| Parameter | Default | Description |
|-----------|---------|-------------|
| `ui.serverTLSName` | `server.<global.namespace>.svc.cluster.local` | DNS name expected in the server certificate. Override for a custom certificate name |
| `ui.serverCACertPath` | `""` | Path to the private CA certificate file from the `ca.crt` key in `opendepot-tls`. When empty, NGINX uses the system CA bundle |

#### Server — Ingress

| Parameter | Default | Description |
|-----------|---------|-------------|
| `server.ingress.enabled` | `false` | Create a standard Kubernetes `Ingress` resource |
| `server.ingress.className` | `""` | `ingressClassName` field |
| `server.ingress.annotations` | `{}` | Annotations added to the Ingress |
| `server.ingress.hosts` | `[{host: opendepot.defdev.io, paths: [{path: /, pathType: Prefix}]}]` | Host/path routing rules |
| `server.ingress.tls` | `[]` | TLS blocks for the Ingress |

#### Server — Istio

| Parameter | Default | Description |
|-----------|---------|-------------|
| `server.ingress.istio.enabled` | `false` | Create an Istio `VirtualService` instead of (or alongside) an Ingress |
| `server.ingress.istio.hosts` | `[opendepot.defdev.io]` | Hosts for the VirtualService |
| `server.ingress.istio.gateway` | `istio-ingress/istio-ingress-gateway` | Gateway reference (`namespace/name`) |

#### Server — GPG (Provider Signing)

To enable GPG signing of provider binaries served by the registry, create a `Secret` containing the required environment variables and reference it here:

| Parameter | Default | Description |
|-----------|---------|-------------|
| `server.gpg.secretName` | `""` | Name of a `Secret` whose keys are injected as environment variables |

The secret must contain the following keys:

| Key | Description |
|-----|-------------|
| `OPENDEPOT_PROVIDER_GPG_KEY_ID` | GPG key ID |
| `OPENDEPOT_PROVIDER_GPG_ASCII_ARMOR` | ASCII-armored public key |
| `OPENDEPOT_PROVIDER_GPG_PRIVATE_KEY_BASE64` | Base64-encoded private key |
| `OPENDEPOT_PROVIDER_GPG_SOURCE_URL` | (Optional) Key source URL |

#### Server — Pod Disruption Budget

| Parameter | Default | Description |
|-----------|---------|-------------|
| `server.podDisruptionBudget.enabled` | `false` | Create a `PodDisruptionBudget` for the Server |
| `server.podDisruptionBudget.minAvailable` | `2` | Minimum number of available pods |

#### Server — OIDC

OIDC authentication lets users run `tofu login` instead of distributing kubeconfigs or ServiceAccount tokens. Requires `dex.enabled: true` (or an external OIDC provider). See [OIDC Authentication](https://opendepot.defdev.io/configuration/oidc/) for a full setup guide.

| Parameter | Default | Description |
|-----------|---------|-------------|
| `server.oidc.enabled` | `false` | Enable OIDC JWT validation |
| `server.oidc.issuerUrl` | `""` | OIDC issuer URL. When blank and `dex.enabled=true`, the chart auto-derives the in-cluster Dex URL |
| `server.oidc.clientId` | `opendepot` | Dex client ID. Must match the `id` of the Dex `staticClient` |
| `server.oidc.clientSecretName` | `""` | Name of an existing `Secret` containing the `OPENDEPOT_DEX_CLIENT_SECRET` key. The chart does not create it. When Dex and OIDC are enabled, required and must match a `dex.envFrom` `secretRef` name |
| `server.oidc.groupsClaim` | `""` | JWT claim name for groups. Defaults to `groups`; set to `cognito:groups`, `roles`, etc. for non-standard IdPs |
| `server.oidc.allowServiceAccountFallback` | `false` | When `true`, Kubernetes ServiceAccount tokens are accepted alongside OIDC JWTs. SA tokens bypass GroupBinding and rely on K8s RBAC directly |
| `server.oidc.allowClientCredentials` | `false` | When `true`, Dex client credentials tokens are accepted. The token's `sub` claim is mapped to a virtual group `"client:<sub>"` and evaluated against GroupBinding resources |
| `server.oidc.clientCredentialsAudiences` | `[]` | Dex client IDs whose client credentials tokens are accepted. Required and non-empty when `server.oidc.allowClientCredentials` is `true` |
| `server.oidc.authzUrl` | `""` | Override the authorization URL advertised in `login.v1`. Optional manual escape hatch; not needed when `server.oidc.dexProxy.enabled=true` |
| `server.oidc.tokenUrl` | `""` | Override the token URL advertised in `login.v1`. Optional manual escape hatch; not needed when `server.oidc.dexProxy.enabled=true` |
| `server.oidc.dexProxy.enabled` | `true` | When OIDC is enabled, reverse-proxies `/dex/*` to the bundled Dex service so Dex does not need its own public ingress or hostname. Requires `dex.enabled=true` and `server.oidc.issuerUrl` set to the external, path-based URL matching `dex.config.issuer`. Set to `false` for external OIDC providers; ignored when OIDC is disabled |

### RBAC

| Parameter | Default | Description |
|-----------|---------|-------------|
| `rbac.create` | `true` | Create `ClusterRole`/`ClusterRoleBinding` (or `Role`/`RoleBinding`) for each service |
| `rbac.scopeToNamespace` | `false` | **Recommended for production: `true`**. Use namespace-scoped `Role`/`RoleBinding` instead of cluster-scoped for controller resources and set `WATCH_NAMESPACE` on controller deployments. Secret reads for GitHub App authentication are always granted separately in the install namespace. |

### Service Accounts

| Parameter | Default | Description |
|-----------|---------|-------------|
| `serviceAccount.create` | `true` | Create a dedicated `ServiceAccount` for each service |
| `serviceAccount.annotations` | `{}` | Annotations added to every created service account |

### Storage (Filesystem Backend)

The filesystem storage backend uses a shared `PersistentVolumeClaim` (or a `hostPath` volume for local development) mounted by both the Version controller and the Server.

| Parameter | Default | Description |
|-----------|---------|-------------|
| `storage.filesystem.enabled` | `false` | Enable the shared filesystem volume |
| `storage.filesystem.mountPath` | `/data/modules` | Mount path inside containers |
| `storage.filesystem.hostPath` | `""` | Use a `hostPath` volume at this path (useful with kind). When set, the PVC is not created |
| `storage.filesystem.storageClassName` | `""` | `StorageClass` for the PVC. Must support `ReadWriteMany` |
| `storage.filesystem.size` | `10Gi` | PVC storage request |

When `hostPath` is set, an `initContainer` (`busybox:1.38.0`) runs as root to `chown` the mount point to UID `65532` before the main containers start.

### Prometheus monitoring

The chart can optionally bundle a minimal `kube-prometheus-stack` installation (pinned to `89.2.*`) by setting `monitoring.bundled.enabled=true`. It is disabled by default because the Prometheus Operator requires cluster-wide RBAC. Grafana, Alertmanager, and node exporters remain disabled unless enabled explicitly.

OpenDepot exposes download counters and registry state gauges from the `server` Service on the `metrics` port (`9090`) at `/metrics`. The chart creates a `ServiceMonitor` that selects that Service in `global.namespace`, scrapes it every 15 seconds, and uses a 10-second scrape timeout. The ServiceMonitor is enabled by default, but requires a Prometheus Operator; set `server.metrics.serviceMonitor.additionalLabels` when the external operator selects ServiceMonitors by label. Set `server.metrics.serviceMonitor.enabled=false` to disable it.

The Stats page queries Prometheus using a 90-day lookback by default. To use an existing Prometheus deployment, set its HTTP API base URL explicitly:

```yaml
server:
  stats:
    prometheusURL: http://prometheus-operated.monitoring.svc.cluster.local:9090
```

When `server.stats.prometheusURL` is set, it takes precedence over the chart's in-cluster fallback. When it is empty and `monitoring.enabled=true`, the server uses the bundled-service address `http://<release>-monitoring-prometheus.<release-namespace>.svc.cluster.local:9090`; that address is usable only when the bundled stack is installed. Set `monitoring.bundled.enabled=true` to install that stack. If an external Prometheus scrapes OpenDepot but the Stats page also needs to query it, configure the same external URL above.

For time series longer than the local Prometheus retention window, configure Prometheus `remoteWrite` to Mimir or another Prometheus-compatible long-term storage system and use Grafana to query that retained data.

### Scanning

Trivy-based vulnerability and IaC scanning is built into the version controller image. The default values enable module IaC scanning (HCL misconfiguration detection via `trivy fs`) without requiring additional infrastructure at this level.

Provider binary and source scanning (`scanning.providerScanning`) requires an additional PVC and a CronJob to keep the offline Trivy vulnerability database current.

| Parameter | Default | Description |
|-----------|---------|-------------|
| `scanning.enabled` | `true` | Enable Trivy-based scanning. The version-controller image bundles the Trivy binary |
| `scanning.providerScanning` | `true` | Enable provider binary and source scanning. Creates the Trivy DB PVC and `trivy-db-updater` CronJob |
| `scanning.cacheMountPath` | `/var/cache/trivy` | Mount path for the Trivy DB cache inside the version controller. Only used when `providerScanning=true` |
| `scanning.offline` | `true` | Pass `--offline-scan` to Trivy, preventing network calls during scans |
| `scanning.blockOnCritical` | `false` | Block reconciliation when CRITICAL vulnerabilities are found |
| `scanning.blockOnHigh` | `false` | Block reconciliation when HIGH vulnerabilities are found |
| `scanning.cache.storageClassName` | `""` | `StorageClass` for the Trivy DB PVC. Must support `ReadWriteMany` for multi-node clusters |
| `scanning.cache.accessMode` | `ReadWriteMany` | Access mode for the Trivy DB PVC. Use `ReadWriteOnce` for single-node environments |
| `scanning.cache.size` | `5Gi` | Size of the Trivy DB cache PVC. The vulnerability DB and its extracted copy need more than 1Gi |
| `scanning.dbUpdater.schedule` | `0 2 * * *` | Cron schedule for the Trivy DB update job |
| `scanning.dbUpdater.image.repository` | `aquasec/trivy` | Image for the DB updater CronJob |
| `scanning.dbUpdater.image.tag` | `0.70.0` | Tag for the DB updater image |

### Branch Sourcing

Skill and Agent sources can follow a Git branch by setting `ref` on the source. Branch sourcing is off by default. This value sets `--branch-sourcing-enabled` on both the depot and the version controllers. Enable it on both at once, since the flag gates the depot and the version controller together.

| Parameter | Default | Description |
|-----------|---------|-------------|
| `branchSourcing.enabled` | `false` | Pass `--branch-sourcing-enabled` to the depot and version controllers. While `false`, the depot skips branch sources and the version controller rejects branch Versions |

### Assembly Line

Assembly Line derives a machine-readable input/output contract for every module version and a reduced provider schema for every provider version. Contracts are stored in a ConfigMap owned by the Version and surfaced by the server on `/opendepot/ui/v1/resources/{namespace}/module/{name}/contract`. Provider schemas are stored in the configured object storage backend — never in a ConfigMap, since a full provider schema routinely exceeds the etcd object size limit.

Provider schema extraction runs `tofu providers schema -json` against an offline filesystem mirror of the downloaded provider archive. The `tofu` binary (~83 MB) is bundled only in the `-assembly` version controller and server image variants. Default images omit it, so Assembly Line requires setting `version.image.tag` and `server.image.tag` to `<release>-assembly`.

Extraction unpacks the provider archive into the container's ephemeral storage. Provider archives can be several hundred megabytes, so the chart defaults `ephemeral-storage` on `version.resources` to a `512Mi` request and `2Gi` limit. Override these values when enabling Assembly Line alongside provider onboarding.

A schema is extracted only for provider versions whose `operatingSystem` and `architecture` match the version controller's own platform; a schema is platform independent, so one extraction serves every platform of that provider version.

| Parameter | Default | Description |
|-----------|---------|-------------|
| `assembly.enabled` | `false` | Enable module contract derivation, provider schema extraction, and initialized root-module export |
| `assembly.validationRegistryUrl` | `""` | HTTPS registry and Provider Network Mirror origin used only by server-side OpenTofu initialization; defaults to `ui.baseUrl` |
| `assembly.validationCACertPath` | `""` | Optional PEM CA bundle trusted only by the temporary OpenTofu initialization process |
| `assembly.tofuBinPath` | `/usr/local/bin/tofu` | Path to the `tofu` binary, present only in the `-assembly` version controller and server images |
| `assembly.extractionTimeout` | `5m` | Maximum duration a single provider schema extraction may run for |
| `assembly.initTimeout` | `2m` | Maximum duration for export `tofu init` |
| `assembly.maxRequestBytes` | `2097152` | Maximum export request body size |
| `assembly.maxNodes` | `100` | Maximum total canvas node count |
| `assembly.maxOutputBytes` | `65536` | Maximum captured output for each OpenTofu command |
| `assembly.workDir` | `/var/lib/opendepot/assembly` | Writable server validation workspace |
| `assembly.workspaceSizeLimit` | `1Gi` | Size limit for the server validation `emptyDir` |

When `server.tls.enabled=true` uses a privately signed in-cluster certificate, set `ui.serverCACertPath` to the CA file in the `opendepot-tls` Secret. This CA is trusted by both NGINX upstream verification and Next.js server-side API requests. Tilt mounts the shared development CA at `/etc/tls/ca.crt` for this purpose.

### Dex (OIDC Identity Broker)

Dex is bundled as a Helm subchart pinned to `0.24.*`. When `dex.enabled=true`, Dex is deployed as an OIDC identity broker that federates upstream IdPs (Entra ID, Okta, GitHub, LDAP, and more) and issues standard OIDC JWTs that the OpenDepot server validates locally via JWKS.

| Parameter | Default | Description |
|-----------|---------|-------------|
| `dex.enabled` | `false` | Deploy Dex as an in-cluster OIDC provider |
| `dex.config.issuer` | `""` | Public URL of the Dex service. Must be reachable by clients and the OpenDepot server |
| `dex.config.connectors` | `[]` | Upstream IdP connector configuration. See [Dex Connector Documentation](https://dexidp.io/docs/connectors/) |
| `dex.config.staticClients` | `[opendepot client]` | Static OAuth2 clients. The chart pre-configures the `opendepot` client; add machine clients here for the client credentials flow |
| `dex.config.enablePasswordDB` | `false` | Enable static password authentication. For e2e testing only — never enable in production |
| `dex.config.staticPasswords` | `[]` | Static user accounts. For e2e testing only — never use in production |

See [Connector Examples](https://opendepot.defdev.io/configuration/oidc/#connector-examples) in the OIDC configuration guide for sample connector values.

### Pin All Services to a Specific Release

```bash
helm install opendepot ./chart/opendepot \
  -n opendepot-system --create-namespace \
  --set global.image.tag=1.0.0
```

### Enable Provider Mirroring

Provider mirroring runs in the IaC controller, which is enabled by default. Set the GPG Secret for `SHA256SUMS` signing:

```bash
helm install opendepot ./chart/opendepot \
  -n opendepot-system --create-namespace \
  --set server.gpg.secretName=opendepot-gpg
```

### Ingress with TLS

```bash
helm install opendepot ./chart/opendepot \
  -n opendepot-system --create-namespace \
  --set server.ingress.enabled=true \
  --set server.ingress.className=nginx \
  --set "server.ingress.hosts[0].host=opendepot.example.com" \
  --set "server.ingress.hosts[0].paths[0].path=/" \
  --set "server.ingress.hosts[0].paths[0].pathType=Prefix" \
  --set "server.ingress.tls[0].secretName=opendepot-tls" \
  --set "server.ingress.tls[0].hosts[0]=opendepot.example.com"
```

### Istio VirtualService

```bash
helm install opendepot ./chart/opendepot \
  -n opendepot-system --create-namespace \
  --set server.ingress.istio.enabled=true \
  --set "server.ingress.istio.hosts[0]=opendepot.example.com" \
  --set server.ingress.istio.gateway="istio-system/my-gateway"
```

### Filesystem Storage with kind (Local Development)

```bash
helm install opendepot ./chart/opendepot \
  -n opendepot-system --create-namespace \
  --set storage.filesystem.enabled=true \
  --set storage.filesystem.hostPath=/mnt/opendepot-modules
```

### Filesystem Storage with a PVC (Production)

```bash
helm install opendepot ./chart/opendepot \
  -n opendepot-system --create-namespace \
  --set storage.filesystem.enabled=true \
  --set storage.filesystem.storageClassName=efs-sc \
  --set storage.filesystem.size=50Gi
```

### Namespace-Scoped RBAC

```bash
helm install opendepot ./chart/opendepot \
  -n opendepot-system --create-namespace \
  --set rbac.scopeToNamespace=true
```

### Full Custom Values File

```yaml
global:
  namespace: opendepot-system
  image:
    tag: 1.0.0

provider:
  enabled: true

server:
  replicaCount: 3
  anonymousAuth: false
  useBearerToken: true
  service:
    type: ClusterIP
  ingress:
    enabled: true
    className: nginx
    hosts:
      - host: opendepot.example.com
        paths:
          - path: /
            pathType: Prefix
    tls:
      - secretName: opendepot-tls
        hosts:
          - opendepot.example.com
  gpg:
    secretName: opendepot-gpg
  podDisruptionBudget:
    enabled: true
    minAvailable: 2

storage:
  filesystem:
    enabled: true
    storageClassName: efs-sc
    size: 50Gi

rbac:
  scopeToNamespace: false
```

## Upgrading

```bash
helm upgrade opendepot ./chart/opendepot \
  -n opendepot-system \
  -f custom-values.yaml
```

## Uninstalling

```bash
helm uninstall opendepot -n opendepot-system
```

CRDs and PersistentVolumeClaims are not removed automatically. To clean up CRDs:

```bash
kubectl delete -f chart/opendepot/crds/
```

## Security Notes

- All controller containers run as UID `65532` with `runAsNonRoot: true` and `allowPrivilegeEscalation: false`.
- Application containers set `readOnlyRootFilesystem: true` unless their runtime requires writable storage. Setting `global.developmentMode: true` disables this protection for local live-update workflows and must not be used in production.
- When `server.anonymousAuth` is `false` and `server.useBearerToken` is `true` (the defaults), the server requires a valid bearer token on every request.
- When `server.oidc.enabled` is `true`, the server validates OIDC JWTs locally via JWKS — no Dex round-trip per request.
- Do not commit `server.oidc.clientSecret` or Dex connector secrets in plain text. Use an external secret operator (Sealed Secrets, External Secrets Operator) or pre-create the Secret and reference it via `server.oidc.clientSecretName`.
- `dex.config.enablePasswordDB` and `dex.config.staticPasswords` exist for automated e2e testing only. Never enable them in production.
- GPG private key material should always be stored in a Kubernetes `Secret`, never in `values.yaml`.

## Upgrade Notes

### Breaking Changes

#### `ProviderStatus.sourceScan` renamed to `ProviderStatus.sourceScans` (field type changed)

The `Provider` CRD field `status.sourceScan` (a single `*ProviderSourceScan` pointer) has been renamed to `status.sourceScans` (a `[]ProviderSourceScan` slice) to support accumulating scan results across multiple provider versions.

**Migration**: Before upgrading, existing `status.sourceScan` values on `Provider` resources will be silently dropped. No data migration path is provided. The version controller will re-populate `status.sourceScans` on the next reconcile for each provider that has scanning enabled.
