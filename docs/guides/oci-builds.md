# In-Cluster OCI Builds

OpenDepot can build a container image from a GitHub repository inside the cluster. An `OCIArtifact` with a `build` source runs a rootless BuildKit job in the `opendepot-builds` namespace. The job pushes an OCI layout to OpenDepot. The build pod has no registry or GitHub credentials.

Builds are disabled by default. Enable them with `oci.builds.enabled` in the Helm chart. See [OCI Artifacts](oci-artifacts.md) for the `build` source fields.

## How a build runs

```mermaid
sequenceDiagram
    participant U as User
    participant K as Kubernetes API
    participant V as Version controller
    participant B as Build pod (opendepot-builds)
    participant H as Build broker (in Version controller)
    U->>K: Apply OCIArtifact with build source
    K->>V: Version reconciled
    V->>B: Create Job (BuildKit rootless, no credentials)
    B->>H: Fetch source archive (HTTP, one-time token)
    B->>B: Build OCI layout
    B->>H: Upload OCI layout (HTTP, one-time token)
    H->>K: Store result in OpenDepot storage
```

The build pod talks only to the broker. The broker holds the GitHub token and the storage credentials. It checks each request against the Job that made it.

## Enable builds

Builds require scanning. The chart refuses to run builds when `scanning.enabled` is `false`.

```yaml
oci:
  enabled: true
  builds:
    enabled: true
    allowedRepoOwners:
      - example-org
    maxConcurrentJobs: 2
    timeoutSeconds:
      default: 1800
      max: 7200
    requireScanning: true

scanning:
  enabled: true
```

| Value | Default | Description |
|-------|---------|-------------|
| `oci.builds.enabled` | `false` | Turns on in-cluster builds. |
| `oci.builds.namespace` | `opendepot-builds` | Namespace for build Jobs. |
| `oci.builds.allowedRepoOwners` | `[]` | GitHub owners that can be built. An empty list denies all. |
| `oci.builds.maxConcurrentJobs` | `2` | Maximum builds that run at once. |
| `oci.builds.timeoutSeconds.default` | `1800` | Timeout for a build that does not set `timeoutSeconds`. |
| `oci.builds.timeoutSeconds.max` | `7200` | Upper limit for `timeoutSeconds`. |
| `oci.builds.requireScanning` | `true` | Requires scanning for built images. |
| `oci.builds.buildkitImage` | `moby/buildkit:v0.35.1-rootless@sha256:...` | BuildKit image, pinned by digest. Mirror it for air-gapped clusters. |
| `oci.builds.helperImage` | `""` | Helper image for fetch and upload. Empty uses the version-controller image. |
| `oci.builds.createNamespace` | `true` | Creates the build namespace with the required Pod Security labels. |
| `oci.builds.userNamespaces` | `false` | Sets `hostUsers: false` on build pods. Requires Kubernetes 1.33 or later. See [Hardening](#hardening). |
| `oci.builds.runtimeClassName` | `""` | Runs build pods under a RuntimeClass, such as Kata. Empty uses the default runtime. |
| `oci.builds.resources.default` | `1` CPU, `2Gi`, `10Gi` | Limits for a build that does not set `resources`. |
| `oci.builds.resources.max` | `4` CPU, `8Gi`, `20Gi` | Upper limits for build resources. |
| `oci.builds.maxContextBytes` | `256Mi` | Maximum size of the source archive. |
| `oci.builds.maxImageBytes` | `8Gi` | Maximum size of the uploaded OCI layout. |

## Source limits

The CRD validates these fields. The controller enforces the rest.

| Field | Rule |
|-------|------|
| `buildArgs` | Up to 32 entries. Names that start with `BUILDKIT_` and `SOURCE_DATE_EPOCH` are rejected. |
| `contextPath` | Relative path with no dot segments. Default `.`. |
| `dockerfilePath` | Relative path with no dot segments. Default `Dockerfile`. |
| `timeoutSeconds` | From `60` to `7200`. Values above `oci.builds.timeoutSeconds.max` are clamped. |
| `platforms` | Must start with `linux/`. |
| `repoOwner` | Must be in `oci.builds.allowedRepoOwners`. |

Build arguments are stored in the `OCIArtifact` spec. Do not pass secrets as build arguments.

## Namespace and Pod Security

The `opendepot-builds` namespace uses the `privileged` Pod Security Standard for `enforce`. It uses `baseline` for `warn` and `audit`. BuildKit rootless still needs these settings on the build container:

- `seccompProfile: Unconfined`
- `appArmorProfile: Unconfined`
- `allowPrivilegeEscalation: true`
- The `SETUID` and `SETGID` capabilities

Because the namespace is `privileged`, the ValidatingAdmissionPolicy is the main control. It limits what can run in the namespace. Do not grant other workloads access to `opendepot-builds`.

### Admission policy

A ValidatingAdmissionPolicy limits what runs in `opendepot-builds`. It rejects build pods that:

- Use ephemeral containers
- Set `hostNetwork`, `hostPID`, or `hostIPC`
- Mount `hostPath` volumes

Every build container must also set `cpu`, `memory`, and `ephemeral-storage` limits.

### Ephemeral containers and debugging are denied

Because ephemeral containers are rejected, `kubectl debug` cannot attach to build pods. To inspect a failed build, read the Job logs and the `OCIArtifact` status.

```bash
kubectl get jobs -n opendepot-builds
kubectl logs job/<job-name> -n opendepot-builds
```

## Network policy

The build pods use a NetworkPolicy with these rules:

- DNS (port 53) is allowed.
- Egress to the build broker port is allowed.
- Egress to the public internet is allowed. The default ranges are `0.0.0.0/0` and `::/0`.
- RFC1918, CGNAT (`100.64.0.0/10`), link-local, and ULA ranges are excepted from that egress, so build pods cannot reach private cluster or network addresses.

The ranges are set with `oci.builds.networkPolicy.egressCIDRs` and `exceptCIDRs`. The NetworkPolicy takes effect only when the cluster CNI enforces NetworkPolicy. Kind clusters use kindnet, which does.

## Resource quota

The namespace has a ResourceQuota. It caps the total CPU, memory, and ephemeral storage across all build pods. Together with `maxConcurrentJobs`, it limits the load that builds can place on the cluster.

## Zero-credential broker

Build pods never receive:

- The GitHub token
- Registry credentials
- The OpenDepot storage credentials

The build broker in the Version controller handles these actions:

1. Fetches the GitHub source archive for the Job's repository and ref.
2. Accepts the uploaded OCI layout from the build pod.

Each helper uses a one-time token that is mounted from a file. The broker accepts a token once and only for its own Job.

## Output

BuildKit writes an OCI layout directory. It contains `index.json` with one manifest. The `ingest/` directory is ignored. The layout is stored as the Version artifact, and it is served through the [OCI Distribution API](../reference/oci-distribution.md).

## Hardening

Build pods are hardened with these controls:

| Control | Setting | Notes |
|---------|---------|-------|
| User namespaces | `oci.builds.userNamespaces: true` | Sets `hostUsers: false`. Requires Kubernetes 1.33 or later. Opt-in. |
| Runtime class | `oci.builds.runtimeClassName` | Runs builds under a sandboxed runtime, such as Kata. |
| Image pinning | `buildkitImage` pinned by digest | Mirror the image for air-gapped clusters. |

Node prerequisites for rootless BuildKit:

- User namespaces are enabled in the kubelet and kernel.
- On Ubuntu 24.04 and later, set `apparmor_restrict_unprivileged_userns=0`.
- Kernel 5.11 or later for overlayfs. Otherwise set the snapshotter to `native`.

!!! warning "Upstream image findings"
    The pinned `moby/buildkit:v0.35.1-rootless` image has HIGH findings in its Trivy scan. These are residual risks that the Security Review accepted for this release. Review them before you enable builds in production.

## Image-based MCP servers

An `MCPServer` with `type: Image` runs a container image. You can point it at an image that an `OCIArtifact` build publishes. See [MCP Servers](mcp-servers.md).

## Next steps

- [OCI Artifacts](oci-artifacts.md): the `build` source fields and the allow-list.
- [MCP Servers](mcp-servers.md): run a built image as an MCP server.
- [Helm Chart Values](../helm-chart.md): the full `oci.builds` values.
