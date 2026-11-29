# Helm

OpenDepot serves Helm charts in two ways. Both come from the same `OCIArtifact` with `artifactType: Helm`.

- **OCI:** pull charts with `helm pull oci://`. This requires Helm 3.8.0 or later.
- **Classic repository:** add an `index.yaml` repository with `helm repo add`. This works with any Helm 3 version.

For the HTTP endpoints, see [Helm Repository API](../reference/helm-repository.md) and [OCI Distribution API](../reference/oci-distribution.md).

## Pull from the OCI endpoint

Helm pulls OCI charts through the `/v2/` endpoints. Use the namespace and the `OCIArtifact` name as the repository path.

```bash
helm registry login opendepot.example.com --username <user> --password <token>
helm pull oci://opendepot.example.com/<namespace>/<name> --version 1.2.3
```

Public artifacts do not need a login.

## Add the classic repository

The classic repository serves `index.yaml` for one namespace.

```bash
helm repo add platform https://opendepot.example.com/opendepot/helm/v1/platform/
helm repo update
helm search repo platform
helm install vpc platform/vpc --version 1.2.3
```

The repository lists every visible chart version in the namespace. Each chart entry points to a `.tgz` file under `charts/`. If a `.prov` file exists, Helm can verify the chart signature.

## Visibility

Charts follow the same visibility rules as other OpenDepot artifacts:

- Public `OCIArtifact` resources are visible to anyone.
- Other resources are visible when a GroupBinding grants them through `ociArtifactResources`. See [GroupBinding Access Control](groupbinding.md#ociartifactresources).

An anonymous request for a private chart returns `401` with a Basic challenge. An authenticated request for a chart that the caller cannot see returns `404`.

## Disable the classic repository

The classic repository is on by default. Turn it off with the Helm value below. The OCI endpoint is not affected.

```yaml
oci:
  enabled: true
  helmRepository:
    enabled: false
```

The `oci.helmRepository.enabled` value takes effect only when `oci.enabled` is `true`.

## Next steps

- [OCI Artifacts](oci-artifacts.md): mirror or build the charts.
- [Helm Repository API](../reference/helm-repository.md): endpoints and caching.
