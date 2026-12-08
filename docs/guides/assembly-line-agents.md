# Agent Assemblies

An agent assembly is a graph of agents and the links between them. It describes how a lead agent hands work to subagents, what each subagent receives, and when a step retries. The Assembly Line validates the graph, exports it to agent tools, and can enforce the graph at runtime with a hook.

For the Tofu Assembly Line, see [Assembly Line](assembly-line.md). For saving and sharing graphs, see [Schematics](schematics.md).

## Link types

Each link starts at an agent. The link type sets what the target is and how the work moves.

| Link | Target | Meaning |
|------|--------|---------|
| `uses` | Skill | The source agent loads the skill's instructions. |
| `calls` | MCP server | The source agent can call tools on the MCP server. An optional tool allow-list limits which tools. |
| `delegates` | Agent | The source agent hands a task to the target agent. |
| `retry` | Agent | The source agent reruns a target ancestor until an exit condition is met. |

A `delegates` link has a mode and a context.

| Field | Values | Description |
|-------|--------|-------------|
| `mode` | `subagent`, `handoff`, `parallel` | `subagent` returns control to the source. `handoff` transfers control. `parallel` runs the target with other parallel delegates. |
| `context` | `task-only`, `summary`, `full-transcript`, `outputs` | What the target receives from the source. `full-transcript` sends the whole conversation. |

A `retry` link has `maxIterations` from 1 to 10 and an `until` exit condition of up to 512 characters. The target must be an ancestor of the source.

In `opendepot.hcl`, declare the same links inside the `agent` block. See [Agent workflows](../reference/cli.md#agent-workflows).

## Build a graph in the UI

Open **Assembly Line** and select **Agent** in the header. The Agent canvas works like the IaC canvas.

1. Find a resource in the palette on the left. The palette has an **Agents**, a **Skills**, and an **MCP servers** section, and the search box filters all three.
2. Drag the resource onto the canvas, or click it to place it in the next open spot. The first agent you add becomes the entry agent. To change the entry, select **Set as entry** on another agent.
3. To link two nodes, drag from the handle on the right edge of an agent onto another node. The target sets the link type: a skill gets a `uses` link, an MCP server gets a `calls` link, and an agent gets a `delegates` link.
4. Select a link label to edit the link in the inspector. A link between two agents can switch between **Delegates** and **Retry**. A retry link loops under the graph and shows its `maxIterations`, for example `retry ×3`.

Pan by dragging the canvas, and zoom with the scroll wheel or the controls in the lower left. The minimap in the lower right shows the whole graph. **Tidy layout** arranges the graph from left to right, starting at the entry agent. Press Backspace or Delete to remove the selected node or link.

The button at the top of the canvas shows the validation result. Select it to list each problem, and select a problem to jump to the node or link it names. **Ask Jev** asks for advice on every `delegates` and `retry` link. It is available after you add one of those links.

The canvas is saved in your browser. Use **Save as Schematic** to share it, and **Export** to download it.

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

Export an agent assembly as a ZIP file. The archive contains the platform agent files for the harness you choose, `opendepot.hcl`, and `README.md`. The workflow is held only in `opendepot.hcl`, so the archive has no `assembly.json`.

| Target | Output |
|--------|--------|
| `copilot` | Agent files for GitHub Copilot. |
| `claude` | Agent files for Claude Code. |
| `codex` | Agent files for Codex. |
| `grok` | Agent files for Grok. |
| `antigravity` | Agent files for Antigravity. |
| `agents-md` | An `AGENTS.md` file that describes the graph. |

Copy `opendepot.hcl` into the directory where you run `opendepot apply`. The `README.md` in the archive shows the hook command for the harness. Export is blocked when a validation error is present.

## Enforce the graph with a hook

The `opendepot assembly route` command checks each subagent call against the graph. Wire it into the agent tool's pre-tool hook. The hook denies calls that the graph does not allow.

The hook does not fix a target. The harness sends the tool call as JSON on stdin, and the route reads the caller and the target from that payload. A hook with a fixed target would let an undeclared subagent run, so the hook command takes no `--from` or `--to`.

```bash
opendepot assembly route \
  --assembly opendepot.hcl \
  --digest <sha> \
  --root <root> \
  --format copilot-hook
```

`--assembly` defaults to `opendepot.hcl`, so the hook can omit it when the harness runs it from the project root. The route parses `opendepot.hcl` in memory and writes no cache. Antigravity runs the hook from `.agents/`, so its command passes `--assembly ../opendepot.hcl`.

| Flag | Required | Description |
|------|----------|-------------|
| `--assembly` | No | Path to the `opendepot.hcl` that holds the workflow. Defaults to `opendepot.hcl`. |
| `--digest` | No | Assembly digest recorded at apply. A different digest denies the call with reason `digest_mismatch`. An empty value skips the check for `text`. A hook format requires a non-empty digest and denies when it is empty. |
| `--root` | No | Entry agent ID. The caller when the hook payload has no agent identity. |
| `--state` | No | Path to the retry counter state file. |
| `--jev` | No | Asks the registry for a live stop-retrying decision. An unreachable registry falls back to the saved decision. |
| `--registry` | No | Registry host for `--jev`. Defaults to the project registry. |
| `--summary-file` | No | File whose first 4 KiB are sent as the summary context. |
| `--format` | No | `text` (default, deny message to stderr), `copilot-hook`, `claude-hook`, `grok-hook`, or `antigravity-hook` (JSON on stdout). `grok-hook` and `antigravity-hook` write `{"decision":"deny","reason":...}` on deny, as the cli reference describes. Hook formats read the tool payload from stdin. |

The `text` format exits with `0` to allow a call, `2` to deny it, and `1` on an error. Hook formats exit with `0` for both allow and deny, and write the decision as JSON on standard output.

### Hook matchers

Match the subagent tool name in the hook configuration.

=== "Copilot"

    ```json
    {
      "matcher": "task|skill",
      "command": "opendepot assembly route --assembly opendepot.hcl --digest <sha> --root <root> --format copilot-hook"
    }
    ```

    Copilot reads a deny decision from `permissionDecision: deny` in the hook's JSON output.

=== "Claude"

    ```json
    {
      "matcher": "Agent|Task|Skill",
      "command": "opendepot assembly route --assembly opendepot.hcl --digest <sha> --root <root> --format claude-hook"
    }
    ```

    Claude reads the decision from the `hookSpecificOutput` object of the `PreToolUse` event.

## Next steps

- [Assembly Line Guided Tour](assembly-line-tutorial.md): a walkthrough of the agent basics.
- [Schematics](schematics.md): save and share agent graphs.
- [Agents reference](../reference/agents-v1.md): the agent API.
- [CLI Reference](../reference/cli.md): `assembly route` and `suggest`.
