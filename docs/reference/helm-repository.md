# Helm Repository API

The `server` serves a classic Helm chart repository for Helm OCIArtifacts. Helm clients that use `helm repo add` read the repository index and download charts from these endpoints. Each namespace is its own repository.

The routes are enabled by `oci.helmRepository.enabled`, which defaults to `true`. See [Helm Chart](../helm-chart.md).

For OCI registry access, see [OCI Distribution API](oci-distribution.md).

## Endpoints

| Method | Path | Purpose |
|--------|------|---------|
| GET, HEAD | `/opendepot/helm/v1/{namespace}/index.yaml` | Return the repository index. |
| GET, HEAD | `/opendepot/helm/v1/{namespace}/charts/{name}-{version}.tgz` | Download a chart archive. |
| GET, HEAD | `/opendepot/helm/v1/{namespace}/charts/{name}-{version}.tgz.prov` | Download the provenance file for a chart. |

`{namespace}` is the Kubernetes namespace that contains the `OCIArtifact`. `{name}` is the chart name from the chart's `Chart.yaml`, and `{version}` is the chart version.

Other methods return `405 Method Not Allowed`.

When enabled, the discovery document at `/opendepot/discovery` includes the base path under the `helm.v1` key.

## Index

`index.yaml` lists every visible chart version in the namespace. Each entry has the chart metadata from `Chart.yaml`, plus the `urls` and `digest` that Helm uses to download and verify the archive.

Add the repository and list its charts:

```bash
helm repo add opendepot https://opendepot.example.com/opendepot/helm/v1/platform
helm repo update
helm search repo opendepot
```

Helm fetches the index with the credentials of the repository configuration. Use `helm repo add --username` and `--password` when authentication is required. The password is a bearer token, or a client credential pair when OIDC is enabled. See [OCI Distribution API](oci-distribution.md#authentication).

## Visibility

The index and the chart downloads follow the same rules as the OCI endpoints:

- Only synced, unblocked Versions are listed and served.
- A chart is visible when its `OCIArtifact` is public or a GroupBinding grants it through `ociArtifactResources`.
- The index only lists the charts the caller can see. The same chart can appear for one caller and not for another.

When the caller is not authorized for the namespace, the server returns `403 Forbidden`. A missing namespace returns `404 Not Found`.

## Caching

The server caches rendered `index.yaml` documents for 30 seconds. The cache holds up to 64 entries. Each entry is keyed by namespace, the caller's GroupBinding, and the `resourceVersion` of each Version. A new Version or a changed visibility rule appears in the next index response without waiting for the TTL to expire.

## Errors

| HTTP status | When |
|-------------|------|
| `400 Bad Request` | The namespace is not a valid DNS label. |
| `401 Unauthorized` | Authentication is required. Includes the `WWW-Authenticate: Basic realm="opendepot"` challenge. |
| `403 Forbidden` | The caller cannot read the namespace. |
| `404 Not Found` | The namespace is missing, or the chart or provenance file is missing or not visible. |
| `409 Conflict` | A chart download matches more than one visible Version with the same name and version. Remove one of the duplicates. |
| `500 Internal Server Error` | The server could not read the Versions. |

## Provenance

A `.prov` request returns `404 Not Found` when the Version has no provenance file. It follows the same visibility rules as the chart archive. See [OCI Artifacts](../guides/oci-artifacts.md) for signing requirements.

## See also

- [Helm](../guides/helm.md): publish and install charts from OpenDepot.
- [OCI Artifacts](../guides/oci-artifacts.md): define the `OCIArtifact` that holds the chart.
