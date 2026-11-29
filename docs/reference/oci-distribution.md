# OCI Distribution API

The `server` serves a read-only subset of the [OCI Distribution Specification](https://github.com/opencontainers/distribution-spec) under `/v2/`. Clients pull OCI Helm charts, images, and generic artifacts that an `OCIArtifact` publishes. Only synced, unblocked Versions are served.

Enable the endpoint with `oci.enabled` in the Helm chart. See [Helm Chart](../helm-chart.md).

## Endpoints

| Method | Path | Purpose |
|--------|------|---------|
| GET, HEAD | `/v2/` | API version check. Returns `Docker-Distribution-Api-Version: registry/2.0`. |
| GET, HEAD | `/v2/{namespace}/{name}/manifests/{reference}` | Return a manifest by tag or digest. |
| GET, HEAD | `/v2/{namespace}/{name}/blobs/{digest}` | Return a blob by digest. |
| GET | `/v2/{namespace}/{name}/tags/list` | List the tags for a repository. |
| GET | `/v2/{namespace}/{name}/referrers/{digest}` | List referrers for a digest. |

Every other method returns `405 Method Not Allowed` with the `UNSUPPORTED` error code and `Allow: GET, HEAD`. Pushes are not supported. Publish artifacts through an `OCIArtifact` resource.

## Authentication

Anonymous requests work when `server.anonymousAuth` is enabled, and for public repositories.

Otherwise, the server answers an unauthenticated request with `401 Unauthorized` and this challenge:

```http
WWW-Authenticate: Basic realm="opendepot"
```

Clients can send either of these:

| Method | Header | Behavior |
|--------|--------|----------|
| Bearer token | `Authorization: Bearer <token>` | The token is validated the same way as the UI and API tokens. |
| Basic, token as password | `Authorization: Basic base64(<username>:<token>)` | The password is tried first as a bearer token. |
| Basic, client credentials | `Authorization: Basic base64(<client_id>:<client_secret>)` | Used when OIDC is enabled and the password is not a valid token. The server exchanges the pair with the identity provider using the client credentials grant. |

Client credentials are cached for up to 5 minutes. The cache lifetime is capped at 5 minutes, even when the token lasts longer.

## Visibility

The server applies the same GroupBinding rules as the rest of the API. A repository is visible when:

- The `OCIArtifact` is public, or
- A GroupBinding for the caller grants it through `ociArtifactResources`.

A repository the caller cannot see returns `404 Not Found` with `NAME_UNKNOWN`. A caller who is authenticated but not authorized for a storage location gets `403 Forbidden` with `DENIED`.

## Error responses

Every error uses the OCI error envelope:

```json
{
  "errors": [
    {
      "code": "MANIFEST_UNKNOWN",
      "message": "manifest unknown"
    }
  ]
}
```

| HTTP status | Code | When |
|-------------|------|------|
| `400 Bad Request` | `TAG_INVALID`, and other route errors | The name, tag, or digest is malformed. |
| `401 Unauthorized` | `UNAUTHORIZED` | Authentication is required or the credentials are invalid. Includes the `WWW-Authenticate` challenge. |
| `403 Forbidden` | `DENIED` | The caller is authenticated but not allowed to read the storage location. |
| `404 Not Found` | `NAME_UNKNOWN`, `MANIFEST_UNKNOWN`, `BLOB_UNKNOWN` | The repository is missing or not visible, or the manifest or blob is unknown. |
| `405 Method Not Allowed` | `UNSUPPORTED` | The method is not `GET` or `HEAD`. |
| `409 Conflict` | `UNKNOWN` | The repository name is claimed by more than one `OCIArtifact`. Rename one of them. |
| `500 Internal Server Error` | `UNKNOWN` | The server could not read the artifact. |

## Repository names

A repository name is `{namespace}/{name}`, where `namespace` is the Kubernetes namespace and `name` is the `OCIArtifact` name. Both must be valid DNS labels.

## Referrers

The referrers endpoint returns an empty OCI image index for any digest that exists in a visible repository. It does not list signatures or attestations yet. Verify signatures with the cosign public key in [OCI Artifacts](../guides/oci-artifacts.md#verify-signatures-with-cosign) instead of relying on referrers.

## Example

Pull a Helm chart by tag with `oras`:

```bash
oras pull --username token --password "$OPENDEPOT_TOKEN" \
  opendepot.example.com/platform/vpc:1.2.0
```

## See also

- [OCI Artifacts](../guides/oci-artifacts.md): define the artifacts that this API serves.
- [Helm Repository API](helm-repository.md): the classic Helm repository index.
- [Helm](../guides/helm.md): install charts with `helm pull oci://`.
