---
tags:
  - configuration
  - immutability
  - modules
  - providers
  - skills
  - agents
  - security
---

# Immutability

The `immutable` flag tells OpenDepot to treat a synced archive as fixed. Once a `Version` has a recorded checksum, a re-sync that downloads different bytes is rejected instead of overwriting the stored archive. Use it to protect modules, providers, skills, and agents from upstream tags or release assets that change after publication.

## Supported resources

| Resource | Field | Scope of enforcement |
|---|---|---|
| Module | `spec.moduleConfig.immutable` | Each `Version` created for the module. |
| Provider | `spec.providerConfig.immutable` | Each `Version` for one `(provider, version, os, arch)` tuple. Every platform binary is checked on its own. |
| Skill | `spec.agentSourceConfig.immutable` on a `Skill` (or `spec.skillConfigs[].immutable` on a Depot) | Each `Version` created for the skill. |
| Agent | `spec.agentSourceConfig.immutable` on an `Agent` (or `spec.agentConfigs[].immutable` on a Depot) | Each `Version` created for the agent. |

Unset (`nil`) and `false` both mean mutable. OpenDepot does not enforce checksums for those resources, and a re-sync replaces the stored archive when the upstream bytes change.

## How enforcement works

When `immutable: true` is set, OpenDepot enforces the following rules for each `Version`:

1. **First sync.** `status.checksum` is not set yet. OpenDepot downloads the archive, stores it, and records the base64-encoded SHA-256 digest in `status.checksum`.
2. **Re-sync.** OpenDepot downloads the archive again and compares its SHA-256 digest with `status.checksum` before it extracts schemas or uploads to storage.
3. **Match.** The sync completes. The stored archive and `status.checksum` stay the same.
4. **Mismatch.** The sync is rejected. OpenDepot sets `status.synced: false` and writes this message to `status.syncStatus`:

    ```text
    version is marked immutable: archive checksum doesn't match existing checksum: got '<checksum>'
    ```

    The stored archive and `status.checksum` are not changed. The `<checksum>` value is the digest of the new upstream archive.

Immutability applies only after `status.checksum` is recorded. A `Version` that has never synced is not checked.

### Fast path

For a `Version` that is already synced with a matching stored checksum, OpenDepot skips the download and keeps the existing artifact. A re-download happens only when:

- `spec.forceSync` is `true`.
- The stored archive is missing or its checksum no longer matches `status.checksum`.
- A provider schema, module contract, or agent definition needs to be backfilled.

## Depot defaults

A Depot can set `immutable` once for every entry of a kind. Use `spec.global.moduleConfig.immutable` for `moduleConfigs` and `spec.global.providerConfig.immutable` for `providerConfigs`.

An entry resolves `immutable` in this order:

1. The entry's own `immutable` field.
2. `spec.global.moduleConfig.immutable` or `spec.global.providerConfig.immutable`.
3. Unset, which means `false`.

An explicit `immutable: false` on an entry overrides a `true` default. Skills and agents have no Depot-level default. Set `immutable` on each entry in `skillConfigs` or `agentConfigs`.

!!! note
    `global.moduleConfig` and `global.providerConfig` are the only kind-level defaults for `immutable`. `global` itself does not accept an `immutable` field.

```yaml
apiVersion: opendepot.defdev.io/v1alpha1
kind: Depot
metadata:
  name: pinned-providers
  namespace: opendepot-system
spec:
  global:
    providerConfig:
      immutable: true
    storageConfig:
      s3:
        bucket: opendepot-providers
        region: us-east-1
  providerConfigs:
    - name: aws
      namespace: hashicorp
      versionConstraints: "~> 5.80"
    - name: random
      namespace: hashicorp
      versionConstraints: "~> 3.6"
      immutable: false # (1)!
  pollingIntervalMinutes: 360
```

1. This entry overrides the `true` default from `spec.global.providerConfig`, so its archives can be replaced on re-sync.

## Force re-sync

Setting `spec.forceSync: true` on a `Version` (or on the parent resource) re-downloads the archive. The result depends on the `immutable` setting.

| `immutable` | `forceSync: true` behavior |
|---|---|
| `true` | OpenDepot downloads the archive and checks its digest against `status.checksum`. If the digest matches, the sync succeeds and `forceSync` is cleared. If it differs, the sync is rejected, and the existing storage object and `status.checksum` stay in place. |
| `false` or unset | OpenDepot downloads the archive and overwrites the stored bytes and `status.checksum` with the new values when the upstream archive changed. This applies to providers as well as modules, skills, and agents. |

Use `forceSync` on an immutable resource to confirm that the upstream archive has not changed. Do not use it to accept a changed upstream archive. See [Recovering from an upstream change](#recovering-from-an-upstream-change).

## Recovering from an upstream change

A rejected sync means the upstream archive for an existing version no longer matches the checksum OpenDepot recorded. Treat it as a security event until you confirm the cause.

1. **Verify the upstream change.** Compare the release asset with the publisher's checksums or signatures. Check whether the tag was moved or the asset was replaced. Do not accept a change you cannot explain.
2. **Publish a new version when the change is legitimate.** Ask the publisher to release a new version number, then add that version to the `Module`, `Provider`, `Skill`, or `Agent` resource. The existing `Version` keeps its recorded checksum.
3. **Replace the archive only when you must keep the same version number.** Set `immutable: false` on the resource or Depot entry. Wait until the `Version` shows `immutable: false` in its `spec.providerConfigRef`, `spec.moduleConfigRef`, or `spec.agentSourceRef`. Then trigger a re-sync. Once `status.synced` is `true` and `status.checksum` reflects the new archive, set `immutable: true` again.

    ```bash
    kubectl patch version aws-5-80-0-linux-amd64 -n opendepot-system \
      --type merge -p '{"spec":{"forceSync":true}}'
    ```

4. **Or delete the `Version` resource.** A `Version` with no `status.checksum` syncs as new. Its archive and checksum are written from scratch. Delete only the affected `Version`, not the parent resource. Restore `immutable: true` on the parent once the new archive is in place.

!!! warning
    Steps 3 and 4 replace the bytes that consumers already download for that version. Any lockfile or cache that pins the old checksum will fail until it is updated. Record the change and the reason before you replace an archive.

For the `Version` name pattern, see [Force re-sync a specific provider version](../guides/operations.md#force-re-sync-a-specific-provider-version).
