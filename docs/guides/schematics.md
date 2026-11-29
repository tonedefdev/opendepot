# Schematics

A `Schematic` is a saved, reusable starting point for an Assembly Line. It holds an assembly document, such as a Tofu module graph or an agent graph, together with its display metadata. Schematics can be created in the UI, exported as a portable bundle, and imported into another cluster.

For the Assembly Line itself, see [Assembly Line](assembly-line.md).

## The Schematic resource

```yaml
apiVersion: opendepot.defdev.io/v1alpha1
kind: Schematic
metadata:
  name: lambda-for-each
  namespace: platform
spec:
  assemblyKind: Tofu
  schemaVersion: opendepot.schematic.v1
  displayName: Lambda for each
  description: Deploys a Lambda function for each entry in a map.
  tags:
    - lambda
    - tofu
  document: {}
  tutorial: false
```

| Field | Description |
|-------|-------------|
| `assemblyKind` | `Tofu` or `Agent`. |
| `schemaVersion` | Must be `opendepot.schematic.v1`. |
| `displayName` | Name shown in the UI. |
| `description` | Short description shown in the UI. |
| `tags` | Labels used to filter schematics. |
| `document` | The assembly document. Its shape depends on `assemblyKind`. |
| `tutorial` | Marks the Schematic as a guided tour. See [Assembly Line Guided Tour](assembly-line-tutorial.md). |
| `origin` | Where the Schematic came from. Set on imports. |

The status reports the content digest, whether the document is valid, any diagnostics, and the references the document uses.

| Status field | Description |
|--------------|-------------|
| `digest` | Digest of the sanitized document. |
| `valid` | `true` when the document passes validation. |
| `diagnostics` | Validation messages. |
| `references` | Modules, providers, skills, agents, or MCP servers the document uses. |

## Portable bundle

Export a Schematic to share it. The bundle uses the `opendepot.schematic.v1` format. It contains the Schematic metadata and the sanitized document.

```bash
curl -H "Authorization: Bearer $TOKEN" \
  https://opendepot.example.com/opendepot/ui/v1/schematics/platform/lambda-for-each/export \
  -o lambda-for-each.json
```

### Sensitive values are removed on export

Export strips values that can hold secrets:

- Variable defaults that are marked sensitive
- Module input literals that are marked sensitive

The digest covers the sanitized document. Export never includes those values.

## Import

Importing a bundle creates a new Schematic in a namespace. Treat every imported bundle as untrusted.

- The bundle is validated before it is saved. Invalid bundles are rejected with diagnostics.
- Namespace references in the document are remapped to the target namespace, so an import cannot point at resources in another namespace.
- The `origin` field records the source and the digest of the imported bundle.

## Built-in Schematics

OpenDepot ships built-in Schematics. They are read-only and are installed by the chart.

| Name | Kind | Purpose |
|------|------|---------|
| `Tutorial: Tofu basics` | Tofu | Guided tour of the Tofu Assembly Line. |
| `Tutorial: Agent basics` | Agent | Guided tour of the Agent Assembly Line. |
| `Lambda functions with for_each` | Tofu | Example Lambda module graph with `for_each`. |
| `Code review loop` | Agent | Example code review agent loop. |

The chart controls the built-in Schematics with `schematics.builtin.*` values. See [Assembly Line configuration](../configuration/assembly-line.md).

## Access and write rules

Reading a Schematic requires a GroupBinding with `schematicResources`. Writing requires `schematicManagement` and a namespace that the binding lists in `schematicNamespaces`. See [GroupBinding Access Control](groupbinding.md#schematicresources).

Writes that the server rejects return one of these error codes.

| Code | Cause |
|------|-------|
| `disabled` | Schematic management is off. Set `server.schematicManagement.enabled`. |
| `binding_readonly` | The caller's GroupBinding grants read access only. |
| `namespace_not_allowed` | The target namespace is not in `schematicNamespaces`. |
| `anonymous` | The request has no identity. |
| `builtin_readonly` | The Schematic is built in and cannot be changed or deleted. |
| `conflict` | The update was based on an older version of the Schematic. Reload and try again. Returns `409`. |

## Endpoints

| Method | Path | Purpose |
|--------|------|---------|
| `GET` | `/opendepot/ui/v1/schematics` | List Schematics the caller can read. |
| `GET` | `/opendepot/ui/v1/schematics/permissions` | Report what the caller can do. |
| `GET` | `/opendepot/ui/v1/schematics/{namespace}/{name}` | Read one Schematic. |
| `GET` | `/opendepot/ui/v1/schematics/{namespace}/{name}/export` | Export a portable bundle. |
| `POST` | `/opendepot/ui/v1/schematics/{namespace}` | Create a Schematic. |
| `POST` | `/opendepot/ui/v1/schematics/{namespace}/import` | Import a bundle. |
| `POST` | `/opendepot/ui/v1/schematics/{namespace}/{name}/duplicate` | Copy a Schematic into a namespace. |
| `PUT` | `/opendepot/ui/v1/schematics/{namespace}/{name}` | Update a Schematic. |
| `DELETE` | `/opendepot/ui/v1/schematics/{namespace}/{name}` | Delete a Schematic. |

These endpoints are served by the server's UI API. They use the caller's session or bearer token.

## Next steps

- [Agent Assemblies](assembly-line-agents.md): build an agent graph to save as a Schematic.
- [GroupBinding Access Control](groupbinding.md): grant Schematic access.
- [Assembly Line configuration](../configuration/assembly-line.md): enable Schematic management.
