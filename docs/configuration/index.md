---
tags:
  - configuration
  - helm
  - tls
  - github
  - gpg
---

# Configuration

Configure OpenDepot for your environment. All configuration is done through Helm chart values — no config files to manage.

<div class="grid cards" markdown>

- :material-shield-account-outline: &nbsp;[__Authentication__](../authentication/index.md)

    ---

    Choose OIDC, managed cluster tokens, kubeconfig credentials, or Registry
    Explorer UI authentication for your deployment.

- :material-database-cog: &nbsp;[__Storage Backends__](../storage/index.md)

    ---

    Configure S3, Azure Blob, GCS, filesystem storage, and pre-signed provider
    downloads.

- :material-shield-account: &nbsp;[__OIDC Helm Configuration__](oidc/index.md)

    ---

    Deploy Dex as a bundled OIDC identity provider to enable `tofu login` and single sign-on via Entra ID, Okta, GitHub, LDAP, and other upstream IdPs.

- :material-shield-search: &nbsp;[__Vulnerability Scanning__](scanning.md)

    ---

    Enable Trivy-based vulnerability scanning for provider binaries and source dependencies, with optional policy enforcement to block critical or high findings.

- :material-key: &nbsp;[__GPG Signing__](gpg.md)

    ---

    Set up GPG signing for provider `SHA256SUMS` files so OpenTofu can cryptographically verify provider archives.

- :material-github: &nbsp;[__GitHub Authentication__](github-auth.md)

    ---

    Configure a GitHub App to authenticate API requests and increase rate limits when using the Depot controller with private repositories.

- :material-kubernetes: &nbsp;[__Namespace-Scoped Mode__](namespace.md)

    ---

    Restrict OpenDepot to a single namespace using `Role` and `RoleBinding` instead of cluster-wide `ClusterRole` resources.

- :material-lock-check-outline: &nbsp;[__Immutability__](immutability.md)

    ---

    Pin synced module, provider, skill, and agent archives with `immutable: true` so a changed upstream archive is rejected instead of overwriting the stored checksum.

- :material-lock: &nbsp;[__TLS__](tls.md)

    ---

    Terminate TLS on the OpenDepot server using a Kubernetes Secret, or delegate to an Ingress controller or service mesh.

- :material-view-dashboard-outline: &nbsp;[__Assembly Line__](assembly-line.md)

    ---

    Enable and configure browser-based OpenTofu root-module composition and server-side validation.

</div>
