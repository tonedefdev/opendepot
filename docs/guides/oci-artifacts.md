# OCI Artifacts

An `OCIArtifact` publishes an OCI artifact to OpenDepot. The artifact can be a Helm chart, a container image, or a generic file set. The controller gets the artifact from one of three sources:

| Source | Field | Use for |
|--------|-------|---------|
| Mirror | `mirror` | Copy an artifact from an upstream OCI registry. |
| GitHub release assets | `github` | Publish files attached to GitHub releases. |
| Build | `build` | Build a container image from a GitHub repository inside the cluster. See [In-Cluster OCI Builds](oci-builds.md). |

Exactly one of `mirror`, `github`, or `build` is required.

## Artifact types

| `artifactType` | Served as | Sources |
|----------------|-----------|---------|
| `Helm` | Helm OCI chart, and the classic repository. See [Helm](helm.md). | `mirror`, `github` |
| `Image` | Container image. | `mirror`, `build` |
| `Generic` | Generic OCI artifact. | `mirror`, `github` |

`github` is not valid for `Image`. `build` is valid only for `Image`. `platforms` is valid only for `Image`.

## Mirror an artifact

Mirror copies versions from an upstream registry. The registry must be on the server's allow-list. See [Allow-list](#allow-list).

```yaml
apiVersion: opendepot.defdev.io/v1alpha1
kind: OCIArtifact
metadata:
  name: vpc
  namespace: platform
spec:
  ociArtifactConfig:
    artifactType: Helm
    mirror:
      registry: registry.example.com
      repository: charts/vpc
      credentialsSecretRef:
        name: upstream-registry-credentials
    versionConstraints: ">= 1.0.0, < 2.0.0"
    versionHistoryLimit: 5
```

`mirror` fields:

| Field | Required | Description |
|-------|----------|-------------|
| `registry` | Yes | Upstream registry host, with an optional port. |
| `repository` | Yes | Repository path in the upstream registry. |
| `credentialsSecretRef` | No | Secret that holds credentials for the upstream registry. |
| `verify` | No | Cosign verification settings. See [Verify signatures with cosign](#verify-signatures-with-cosign). |

## Publish from GitHub release assets

`github` downloads files that are attached to GitHub releases. Each matching release becomes a Version.

```yaml
apiVersion: opendepot.defdev.io/v1alpha1
kind: OCIArtifact
metadata:
  name: policy-bundle
  namespace: platform
spec:
  ociArtifactConfig:
    artifactType: Generic
    github:
      repoOwner: example-org
      repoUrl: https://github.com
      tagPrefix: policy-
      assetPattern: "*.tar.gz"
    tagPattern: "v*"
```

| Field | Required | Description |
|-------|----------|-------------|
| `repoOwner` | Yes | GitHub owner of the repository. |
| `repoUrl` | No | GitHub base URL for GitHub Enterprise Server. |
| `tagPrefix` | No | Only releases whose tags start with this prefix are synced. |
| `assetPattern` | Yes | Glob that selects the release assets to publish. |
| `mediaType` | No | Media type for the asset layer. |
| `artifactMediaType` | No | Media type for the OCI artifact. |

## Build an image

Use `build` to build an `Image` from a GitHub repository inside the cluster. Builds run in the `opendepot-builds` namespace, and they are disabled until `oci.builds.enabled` is `true`. See [In-Cluster OCI Builds](oci-builds.md) for the full setup.

```yaml
apiVersion: opendepot.defdev.io/v1alpha1
kind: OCIArtifact
metadata:
  name: api-image
  namespace: platform
spec:
  ociArtifactConfig:
    artifactType: Image
    platforms:
      - linux/amd64
    build:
      repoOwner: example-org
      tagPrefix: api-
      contextPath: .
      dockerfilePath: deploy/Dockerfile
      target: release
      buildArgs:
        - name: GO_VERSION
          value: "1.25"
      timeoutSeconds: 1800
      resources:
        cpu: "2"
        memory: 4Gi
        ephemeralStorage: 10Gi
    tagPattern: "v*"
```

`build` fields:

| Field | Default | Description |
|-------|---------|-------------|
| `repoOwner` | None | GitHub owner. Must be listed in `oci.builds.allowedRepoOwners`. |
| `repoUrl` | `https://github.com` | GitHub base URL. |
| `tagPrefix` | None | Only tags that start with this prefix are built. |
| `contextPath` | `.` | Build context, relative to the repository root. |
| `dockerfilePath` | `Dockerfile` | Dockerfile path, relative to the repository root. |
| `target` | None | Multi-stage build target. |
| `buildArgs` | None | Up to 32 non-secret build arguments. Names that start with `BUILDKIT_` and `SOURCE_DATE_EPOCH` are reserved. |
| `timeoutSeconds` | `oci.builds.timeoutSeconds.default` | From `60` to `7200`, and clamped to `oci.builds.timeoutSeconds.max`. |
| `resources` | Chart defaults | `cpu`, `memory`, and `ephemeralStorage` for the build pod. |

Build arguments are visible in the `OCIArtifact` spec. Do not put secrets in `buildArgs`.

## Versions and selection

Each synced release, tag, or build becomes an OCI Version. Choose which tags become Versions with one of these fields. They are mutually exclusive.

| Field | Description |
|-------|-------------|
| `versionConstraints` | Semantic version constraint, such as `">= 1.0.0, < 2.0.0"`. |
| `tagPattern` | Glob pattern for tag names, such as `"v*"`. |

`versionHistoryLimit` caps how many Versions are kept.

`platforms` selects the platforms to mirror or build for an `Image`. Each value is `os/arch`, such as `linux/amd64`, and the list holds up to 16 values.

## Immutable artifacts

`immutable` defaults to `true`. An immutable Version is never re-synced after it is served. The served digest never changes.

When an upstream tag moves to a different digest, the Version sets `status.ociManifest.tagDrift: true`. The served digest does not change, so the drift is shown for review and is not applied automatically.

Set `immutable: false` only when the upstream tag must be re-synced in place.

## Verify signatures with cosign

Verification uses a cosign public key that is stored in a Secret. The controller checks the cosign signature for each synced image digest. Verification is offline, and no transparency log is contacted.

```yaml
apiVersion: opendepot.defdev.io/v1alpha1
kind: OCIArtifact
metadata:
  name: api-image
  namespace: platform
spec:
  ociArtifactConfig:
    artifactType: Image
    mirror:
      registry: registry.example.com
      repository: platform/api
      verify:
        cosignPublicKeySecretRef:
          name: cosign-public-key
          key: cosign.pub
        required: true
```

| Field | Default | Description |
|-------|---------|-------------|
| `cosignPublicKeySecretRef` | None | Secret key that holds the PEM public key from `cosign generate-key-pair`. |
| `required` | `false` | When `true`, a Version without a valid signature is not synced. When `false`, the signature status is recorded and the Version still syncs. |

The cluster default is `oci.verify.defaultRequired`. Set it to `true` to require verification for every artifact that does not set `required`.

## Allow-list

Every outbound request is checked against `oci.allowedRegistries`. That includes redirects and token service requests. If a registry returns its token from another host, that host must also be on the list.

```yaml
oci:
  enabled: true
  allowedRegistries:
    - registry.example.com
    - "*.azurecr.io"
    - registry.example.com:5000
    - auth.example.com
```

Entries are a host, a `host:port`, or a `*.host` wildcard. An entry without a port matches any port. An empty list denies all mirrors.

## Access

Repositories are visible through the [OCI Distribution API](../reference/oci-distribution.md) and the [Helm Repository API](../reference/helm-repository.md) when one of these is true:

- The `OCIArtifact` is public.
- A GroupBinding grants it through `ociArtifactResources`. The field takes glob patterns, such as `platform/*`. See [GroupBinding Access Control](groupbinding.md#ociartifactresources).

## Status

The `OCIArtifact` status reports the latest Version and whether each Version is synced.

```bash
kubectl get ociartifacts -n platform
kubectl describe ociartifact vpc -n platform
```

## Next steps

- [Helm](helm.md): install charts from the Helm repository.
- [In-Cluster OCI Builds](oci-builds.md): build images from GitHub.
- [OCI Distribution API](../reference/oci-distribution.md): the `/v2/` read endpoints.
