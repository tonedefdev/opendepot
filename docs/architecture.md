---
tags:
  - architecture
  - internals
  - kubernetes
---

# Architecture

OpenDepot is a Kubernetes-native artifact registry. Kubernetes resources describe the
modules, providers, skills, agents, versions, and discovery jobs that OpenDepot should
manage. Controllers reconcile those resources, the server exposes them through the
OpenTofu and Terraform registry protocols and the agents.v1 API, and a storage backend
holds the artifacts.

## System Overview

```mermaid
%%{init: {'flowchart': {'defaultRenderer': 'elk'}} }%%
graph TD
    CLI["OpenTofu / Terraform CLI"]
    OpenDepotCLI["opendepot CLI\nSkills and Agents"]

    Server["Server\nRegistry Protocol and agents.v1 API"]
    UI["OpenDepot Workshop"]
    Dex["Dex\nOIDC Identity Broker"]
    IdP["Upstream IdP"]

    Depot["Depot\nController"]
    Module["Module\nController"]
    Provider["Provider\nController"]
    Agent["Agent\nController\nSkills and Agents"]
    Version["Version\nController"]

    Storage[("Storage Backend\nS3 · Azure · GCS · Filesystem")]
    GitHub["GitHub\nReleases API"]
    ProviderRegistry["Upstream Provider Registry\nOpenTofu · Terraform"]
    Jev["TypeSafe Jev\nOptional assessment"]

    CLI -->|registry requests| Server
    OpenDepotCLI -->|agents.v1 requests| Server
    CLI -->|tofu login| Dex
    Dex -->|federates auth| IdP
    Server -.->|validates OIDC keys| Dex
    UI -->|browse API| Server

    Depot -->|discovers releases| GitHub
    Depot -->|discovers versions| ProviderRegistry
    Depot -->|creates or updates| Module
    Depot -->|creates or updates| Provider
    Depot -->|creates or updates| Agent
    Module -->|creates| Version
    Provider -->|creates| Version
    Agent -->|creates| Version
    Version -->|fetches archives| GitHub
    Version -->|fetches binaries| ProviderRegistry
    Version -->|uploads artifacts| Storage
    Version -.->|optional content assessment| Jev
    Server -->|reads metadata and artifacts| Storage
```

The diagram shows two cooperating paths:

- **Consumption:** OpenTofu, Terraform, OpenDepot Workshop, and the `opendepot`
  CLI read metadata through the Server. The Server authenticates requests, reads
  Kubernetes resources, and serves or redirects artifacts from storage. The
  `opendepot` CLI uses the agents.v1 protocol to install Skills and Agents.
- **Reconciliation:** Depot discovers upstream releases and creates declarative
  `Module`, `Provider`, `Skill`, and `Agent` resources. The Module, Provider, and
  Agent controllers turn those resources into `Version` resources, and the
  Version controller fetches, scans, checksums, and stores the artifacts.

## Reconciliation Flow

1. A user creates a `Module`, `Provider`, `Skill`, `Agent`, `OCIArtifact`, `MCPServer`, or `Depot` resource.
2. The Depot controller polls GitHub and the configured provider registry when a
   `Depot` is present. It resolves version constraints and reconciles discovered
   modules, providers, skills, and agents.
3. The IaC controller creates one `Version` resource for each module version and
   each provider version and operating system/architecture combination. The Agent
   controller creates one Version for each Skill, Agent, and MCPServer version.
   The OCI controller reconciles OCIArtifact resources.
4. The Version controller downloads the upstream artifact, computes its
   checksum, runs configured scans, and uploads it to storage. For Skills and
   Agents, it packages the source repository into an archive, signs
   `SHA256SUMS`, and runs the optional Jev assessment.
5. The Server reads the Kubernetes resources and exposes synced versions through
   the registry protocols, the agents.v1 protocol, and the OCI and Helm
   repository endpoints.
6. Subsequent reconciliations repair drift, discover new releases, and preserve
   immutable artifact content according to the configured policy.

## Components

### Depot Controller

The Depot controller is the discovery layer. It polls:

- GitHub Releases API for module releases
- GitHub repositories for Skill and Agent tags, or branch heads when `ref` is set
- `registry.opentofu.org` or `registry.terraform.io` for provider releases

It applies version constraints, creates or updates the corresponding `Module`,
`Provider`, `Skill`, and `Agent` resources, and records the managed resource
names in Depot status. Configure the polling interval with `pollingIntervalMinutes`.

See [Depot Discovery](guides/depot.md) for configuration examples.

### IaC Controller

The IaC controller (`iac-controller`) runs the Module and Provider reconcilers in
one deployment. It replaces the separate module and provider controllers used
before 0.13.0. Its values live under `iac.*`. See
[IaC Controller](helm-chart.md#iac-controller).

These reconcilers translate high-level registry resources into individual
version work items:

- The Module reconciler creates a Version for each entry in
  `Module.spec.versions`.
- The Provider reconciler creates a Version for each version and each requested
  operating system and architecture.
- Both reconcilers track the latest version and garbage-collect Versions removed
  from `spec.versions`. When `versionHistoryLimit` is set, they trim `spec.versions` to the newest N versions, and the removed Versions are garbage-collected.

A provider with two versions, two operating systems, and two architectures
produces eight Version resources.

### Agent Controller

The Agent controller reconciles `Skill` and `Agent` resources. It runs in the
`agent` deployment and is disabled by default. Set `agent.enabled: true` in the
chart values to deploy it.

Like the Module and Provider controllers, it creates a Version for each entry in
`spec.versions`, trims the list when `versionHistoryLimit` is set, and removes
Versions that are no longer declared. Branch-sourced Skills and Agents create a
Version for each new commit. See [Branch sourcing](#branch-sourcing).

### Version Controller

The Version controller performs the artifact work:

- Downloads module archives from GitHub or provider binaries from the configured
  upstream registry.
- Packages Skill and Agent source repositories into archives, signs their
  `SHA256SUMS` file, and runs deterministic checks before a Version is synced.
- Assigns stable UUID7 storage filenames and computes SHA256 checksums.
- Runs module IaC scans when `scanning.enabled` is true, and provider binary and
  source scans when `scanning.providerScanning` is also true.
- Generates provider `SHA256SUMS` signatures when provider GPG signing is
  configured.
- Runs the optional [Jev assessment](guides/agents-jev.md) on Skill
  and Agent Versions. When Jev is enabled, the content of a Version is sent to
  the TypeSafe Jev endpoint. See [Data handling](guides/agents-jev.md#data-handling).
- Uploads artifacts to the configured storage backend and updates Version
  status.

UUID7 filenames prevent clients from guessing storage object names. When module
immutability is enabled, reconciliation verifies that the stored checksum still
matches the published version.

### OCI Controller and Build Broker

The OCI controller (`oci-controller`) reconciles `OCIArtifact` resources. It is disabled by default. Set `oci.enabled: true` to deploy it. An OCIArtifact mirrors an upstream OCI image, downloads a GitHub release asset, or builds an image from a GitHub source. The server serves the results through the read-only `/v2/` endpoints. See [OCI Artifacts](guides/oci-artifacts.md) and [OCI Distribution API](reference/oci-distribution.md).

Builds run in the `opendepot-builds` namespace when `oci.builds.enabled` is `true`. The Version controller hosts the build broker. The build pod has no credentials. It fetches the source archive and uploads the OCI layout through the broker, using a one-time token for each request. The broker holds the GitHub token and storage credentials, and it checks each request against the Job that made it. See [In-Cluster OCI Builds](guides/oci-builds.md).

### Branch sourcing

When branch sourcing is enabled, the Depot follows the branch head of a Skill or Agent source. Each new commit becomes a Version named for its commit and labeled with `opendepot.defdev.io/commit`. The version controller packages and signs it, then assigns a semver. The parent Skill or Agent records the commit, the discovery time, the state, and the Version name in `versionRefs`. The Server resolves a branch Version through the parent's `versionRefs` entry, and only when the Version's label matches the parent and its `spec.version` is set. Branch sources poll only when `pollingIntervalMinutes` is set on the Depot. For the full behavior, see [Branch sourcing](guides/agents-publishing.md#branch-sourcing).

### Server

The Server is the registry API. It:

- Implements the Module Registry and Provider Registry protocols.
- Implements the agents.v1 protocol for Skills and Agents.
- Serves service discovery from `/.well-known/terraform.json`.
- Reads `Module`, `Provider`, `Skill`, `Agent`, `Version`, and access-control
  resources from the Kubernetes API.
- Serves artifacts directly or returns storage-native pre-signed redirects.
- Writes `ScanPolicy` objects for the Workshop when `server.policyManagement.enabled`
  is `true`. Writes are off by default.
- Records download events as Prometheus metrics for OpenDepot Workshop statistics.

Authentication can use OIDC, Kubernetes bearer tokens, or anonymous access for
local evaluation. OIDC enables `tofu login` and applies `GroupBinding` rules to
JWT group claims. See [Authentication](authentication/index.md).

### Prometheus Monitoring

The chart can deploy a [kube-prometheus-stack](https://github.com/prometheus-community/helm-charts/tree/main/charts/kube-prometheus-stack) installation, or use an existing Prometheus deployment through `server.stats.prometheusURL`. The server exposes `/metrics` on the `metrics` port of its Service, and the chart's `ServiceMonitor` discovers that endpoint for Prometheus Operator installations. Registry gauges expose resource counts, archive sizes, synchronization state, and security findings.

### OpenDepot Workshop

The optional UI is a Next.js application fronted by NGINX. NGINX routes browser
pages to the UI and registry paths such as `/opendepot/*` and
`/.well-known/terraform.json` to the Server, keeping browser requests
same-origin.

The UI reads the Server's browse API to display modules, providers, versions,
scan findings, Depot relationships, and download statistics.

### Storage

The chart supports S3, Azure Blob, Google Cloud Storage, and a shared
filesystem. The Version controller writes artifacts and the Server reads or
redirects downloads from the same backend.

Prometheus stores download counters and registry gauges used by the Registry
Explorer. It is separate from registry state: Kubernetes stores the declarative
resources and status used by the controllers and Server.

## Design Principles

- **Kubernetes is the control plane.** Registry state, desired configuration,
  and reconciliation status are Kubernetes resources.
- **Kubernetes RBAC governs changes.** Controllers reconcile artifact state, and
  clients consume the registry through standard protocols. The Server's only
  Kubernetes write path is ScanPolicy, which is off by default.
- **Discovery is declarative.** A Depot expresses what upstream sources and
  version constraints to follow; reconciliation handles the resulting updates.
- **Artifacts are immutable by policy.** Checksums, stable storage names, and
  optional immutability enforcement protect published versions.
- **Authentication is layered.** OIDC, Kubernetes bearer tokens, and anonymous
  access support different deployment stages without changing the registry
  model.
