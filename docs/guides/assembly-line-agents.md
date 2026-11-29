# Agent Assemblies

An agent assembly is a graph of agents and the links between them. It describes how a lead agent hands work to subagents, what each subagent receives, and when a step retries. The Assembly Line validates the graph, exports it to agent tools, and can enforce the graph at runtime with a hook.

For the Tofu Assembly Line, see [Assembly Line](assembly-line.md). For saving and sharing graphs, see [Schematics](schematics.md).

## Link types

Each link connects two agents. The link type sets how the work moves.

| Link | Meaning |
|------|---------|
| `uses` | The source agent uses a skill, MCP server, or other resource. |
| `calls` | The source agent calls the target agent and waits for its result. |
| `delegates` | The source agent hands a task to the target agent. |
| `retry` | The source agent reruns a target ancestor until an exit condition is met. |

A `delegates` link has a mode and a context.

| Field | Values | Description |
|-------|--------|-------------|
| `mode` | `subagent`, `handoff`, `parallel` | `subagent` returns control to the source. `handoff` transfers control. `parallel` runs the target with other parallel delegates. |
| `context` | `task-only`, `summary`, `full-transcript`, `outputs` | What the target receives from the source. `full-transcript` sends the whole conversation. |

A `retry` link has `maxIterations` from 1 to 10 and an `until` exit condition of up to 512 characters. The target must be an ancestor of the source.

## Graph limits

| Limit | Value |
|-------|-------|
| Delegation depth from the entry agent | 5 |
| Delegates links from one agent | 8 |
| Retry `maxIterations` | 1 to 10 |
| Retry `until` length | 512 characters |

## Validation codes

The validator returns one diagnostic per problem. Each code has a severity. Only `risk_full_transcript` is a warning. The rest are errors that block export.

| Code | Checks |
|------|--------|
| `entry_count` | The graph has exactly one entry agent. |
| `delegate_cycle` | Delegation links do not form a cycle. |
| `retry_not_ancestor` | A retry target is an ancestor of the source. |
| `retry_iterations` | `maxIterations` is within 1 to 10. |
| `handoff_return` | A `handoff` target does not return control to its source. |
| `leaf_outgoing` | A leaf agent has no outgoing links. |
| `link_kind` | The link type is one of the four supported types. |
| `depth_limit` | The delegation depth is at most 5. |
| `fanout_limit` | An agent has at most 8 delegates links. |
| `parallel_group` | Parallel delegates are grouped correctly. |
| `context_outputs` | A link with `context: outputs` names outputs that the source produces. |
| `ref_unresolved` | A skill, agent, or MCP server reference does not resolve. |
| `placeholder_not_exportable` | The graph still has a placeholder that cannot be exported. |
| `risk_full_transcript` | Warning. A `full-transcript` context sends the entire conversation to the target. |

## Jev advice and the fallback

Jev recommends a mode and context for each `delegates` and `retry` link. The Assembly Line saves each decision with the graph. A decision records whether Jev or a user made it.

When Jev cannot be reached, the saved decision is used. The handoff response sets `fallback: true` so the caller can tell that the decision was not live. Jev credentials are resolved from the `server.jev` configuration. See [Assembly Line configuration](../configuration/assembly-line.md#agent-assemblies).

## Export

Export an agent assembly as a ZIP file. The archive contains the agent files for each target.

| Target | Output |
|--------|--------|
| `copilot` | Agent files for GitHub Copilot. |
| `claude` | Agent files for Claude Code. |
| `agents-md` | An `AGENTS.md` file that describes the graph. |

Export is blocked when a validation error is present.

## Enforce the graph with a hook

The `opendepot assembly route` command checks each subagent call against the graph. Wire it into the agent tool's pre-tool hook. The hook denies calls that the graph does not allow.

```bash
opendepot assembly route \
  --assembly ./assembly.json \
  --from lead \
  --to reviewer \
  --link delegates \
  --state ./state.json \
  --format copilot-hook
```

| Flag | Required | Description |
|------|----------|-------------|
| `--assembly` | Yes | Path to the exported assembly. |
| `--from` | Yes | Name of the calling agent. |
| `--to` | Yes | Name of the target agent. |
| `--link` | No | ID of the link to route through. Defaults to any link from `--from` to `--to`. |
| `--state` | No | Path to the retry counter state file. |
| `--jev` | No | Asks the registry for a live stop-retrying decision. An unreachable registry falls back to the saved decision. |
| `--registry` | No | Registry host for `--jev`. Defaults to the project registry. |
| `--summary-file` | No | File whose first 4 KiB are sent as the summary context. |
| `--format` | No | `text` (default, deny message to stderr), `copilot-hook`, or `claude-hook` (JSON on stdout). |

The command exits with `0` to allow a call, `2` to deny it, and `1` on an error.

### Hook matchers

Match the subagent tool name in the hook configuration.

=== "Copilot"

    ```json
    {
      "matcher": "^(task|runSubagent|Agent|Task)$",
      "command": "opendepot assembly route --assembly ./assembly.json --from lead --to reviewer --format copilot-hook"
    }
    ```

    Copilot reads a deny decision from `permissionDecision: deny` in the hook's JSON output.

=== "Claude"

    ```json
    {
      "matcher": "Agent|Task",
      "command": "opendepot assembly route --assembly ./assembly.json --from lead --to reviewer --format claude-hook"
    }
    ```

    Claude reads the decision from the `hookSpecificOutput` object of the `PreToolUse` event.

## Next steps

- [Assembly Line Guided Tour](assembly-line-tutorial.md): a walkthrough of the agent basics.
- [Schematics](schematics.md): save and share agent graphs.
- [Agents reference](../reference/agents-v1.md): the agent API.
- [CLI Reference](../reference/cli.md): `assembly route` and `suggest`.
