# Agent Hooks by Harness

OpenDepot writes a project hook for each harness that has a `hook` block in `opendepot.hcl`. The hook runs `opendepot assembly route` before a gated tool call, and the route denies calls that the assembly does not allow. The route hook gates only the delegation and skill-read tools that each section lists. Bash and Shell tool calls are not gated by the route hook, except the Codex `Bash` matcher, which checks skill reads (see [Skill reads through Bash](#skill-reads-through-bash)). `opendepot verify` does not check hook registrations, so it does not report a hook that a harness failed to load or did not trust. This page lists, for each harness, the hook file, its format, its event, its matcher, the handler command, and the trust step that the harness requires before the hook runs.

The handler command has this shape. The `--assembly` path is relative to the directory the harness runs the hook from. `apply` fills in `--digest` and `--root`:

```text
opendepot assembly route --assembly <path> --digest <sha> --root <root> --format <format>
```

These facts come from the hook writers in `cli/hooks_*.go` and the Release 0.13.0 spike results. Several trust and runtime steps are still unverified, and the sections below mark each one. Agents-md has no hook block, so it has no hook section.

## Copilot

- **Hook file:** `.github/hooks/opendepot.json`
- **Format:** `copilot-hook`. The route writes JSON on standard output.
- **Event:** `preToolUse`, in camelCase, as the file stores it.
- **Matcher:** one `preToolUse` entry for each matcher, `task` for a subagent call and `skill` for a skill invocation. Copilot has no matcher groups, so each entry carries its own matcher. Live verification confirmed the `task` matcher. The `skill` matcher is NOT VERIFIED live.
- **Handler command:** the route command above, with `--format copilot-hook`, run from the project root.
- **Trust:** Copilot loads project hooks only when the folder is trusted. For headless `copilot -p` runs, pass `--trust-folder` on the prompt session. Interactive Copilot also works after you trust the folder. The headless run log showed `Loading repo hooks in prompt mode (folder is trusted or opt-in set)`. `--trust-folder` is not persisted, and OpenDepot never writes the Copilot trust store.
- **Delegation scope:** the planner agent's `--agent` frontmatter already restricts delegation to the agents it declares. Live verification confirmed declared delegation. The deny for an undeclared agent was verified by replaying the payload through `assembly route` (Step 16a), not live, because the model declined to call the undeclared agent.

## Claude Code

- **Hook file:** `.claude/settings.json`
- **Format:** `claude-hook`. A deny is written as JSON on standard output with `"permissionDecision":"deny"`.
- **Event:** `PreToolUse`.
- **Matcher:** `Agent|Task|Skill`. Live verification confirmed the `Agent` matcher for delegation (`tool_input.subagent_type`). It also confirmed the `Skill` matcher for skill loads, where the skill name is at `tool_input.skill`.
- **Handler command:** the route command above, with `--format claude-hook`, run from the project root.
- **Trust:** headless `claude -p` shows no trust dialog, and repository hooks run without approval unless `--bare` is set.
- **Caller identity:** the caller is the `agent_type` on the hook payload. A payload with neither `agent_id` nor `agent_type` is the root call. A payload with an `agent_id` and no usable `agent_type` denies, so a subagent call with no identity never passes as the root. A nested call is judged from the subagent that makes it, so a hand-off from `worker` to `helper` needs a `delegates` link from `worker`. The live nested run (Amendment 5) confirms the allow and the deny for Claude.

## Codex

- **Hook file:** `.codex/hooks.json`
- **Format:** `claude-hook`. Codex accepting this JSON shape unchanged is unverified.
- **Event:** `PreToolUse`.
- **Matcher:** `Agent|Skill|Bash|collaborationspawn_agent`. The `collaborationspawn_agent` tool is the delegation tool that Codex calls, and the target is at `tool_input.agent_type`. Live verification confirmed the gate for `collaborationspawn_agent`. In headless `codex exec`, the declared worker spawn was not observed. This is a limitation, not a gate failure, and the gate decision was verified. The `Skill` entry is kept for interactive Codex. It is not measured in headless mode, because headless Codex has no Skill tool. Skill reads in headless mode go through `Bash`, which is covered in [Skill reads through Bash](#skill-reads-through-bash).
- **Handler command:** the route command above, with `--format claude-hook`, run from the project root.
- **Trust:** Codex does not run a project hook until you trust it. After `opendepot apply`, run `/hooks` in Codex to review and trust the new hook. OpenDepot never writes Codex's trust store. Whether `codex exec` runs project hooks without `--dangerously-bypass-hook-trust` is unverified. The `--dangerously-bypass-hook-trust` flag is for local testing only. Do not use it in CI or in shipped examples.
- **Caller identity:** the caller is the `agent_type` on the hook payload. A payload with neither `agent_id` nor `agent_type` is the root call. A payload with an `agent_id` and no usable `agent_type` denies. A nested spawn is judged from the subagent that makes it, so the link must start from that subagent. The nested Codex spawn is not proven by a live run: headless `codex exec` did not produce an allowed nested spawn, and the nested case is covered by the unit tests.

### Skill reads through Bash

Headless `codex exec` has no Skill tool. The agent reads `SKILL.md` with `Bash` instead. The hook receives the command at `tool_input.command`, and `opendepot assembly route` checks it against the skills that the root agent declares. Live verification confirmed a declared read (allowed) and an undeclared read (denied), both through `Bash`.

This check is a best-effort guardrail, not an OS sandbox. It covers:

- Quoted skill paths.
- `bash -c` and `sh -c` subshells.
- `cd`, `pushd`, and `popd` before a skill path.
- `-C` and `--chdir` near a skill path.
- `..` and shell expansions that mention a skill path.

A glob or expansion that does not name one skill fails closed.

The guardrail does not block these cases:

- Obfuscated globs or expansions that hide both `skills` and `SKILL.md`.
- Indirect reads through `find`, `grep -r`, or `python3`.
- Bare relative `skills/` reads when the working directory is already inside a harness directory, such as `.agents`.
- Symlink redirection of an allowed skill name.

## Grok

- **Hook file:** `.grok/hooks/opendepot.json`
- **Format:** `grok-hook`. A deny is written as JSON on standard output with `{"decision":"deny","reason":...}`.
- **Event:** `PreToolUse`.
- **Matcher:** `spawn_subagent|read_file`.
- **Handler command:** the route command above, with `--format grok-hook`, run from the project root.
- **Trust:** Grok does not load project hooks until the project is trusted. Run `/hooks-trust` in Grok. Trust is stored in `~/.grok/trusted_folders.toml`, which OpenDepot never writes. Whether headless `-p` runs project hooks without trust is unverified.
- **Caller identity:** a Grok subagent call is identified by the top-level `subagentType` on the hook payload, which holds the subagent's name. A root call has no `subagentType`. A `subagentType` that is present but is not a non-empty string denies. A subagent's `spawn_subagent` and `read_file` calls are judged from that subagent's links. A Grok subagent payload that omits `subagentType` is judged root. Root payloads also lack it, so this is a residual limit of the design. Nested spawns require `GROK_SUBAGENTS_MAX_DEPTH` above its default of 1. A live run dated 2026-12-06 measured this; see `.github/plans/0.13.0-live-verification.md`.

## Antigravity CLI (agy)

- **Hook file:** `.agents/hooks.json`
- **Format:** `antigravity-hook`. A deny is written as JSON on standard output with `{"decision":"deny","reason":...}`.
- **Event:** `PreToolUse`. The subagent tool `invoke_subagent` is matchable.
- **Matcher:** `invoke_subagent|read_file`.
- **Handler command:** the route command above, with `--format antigravity-hook`. The hook runs from `.agents/`, so the assembly path in the command is `../opendepot.hcl`.
- **Trust:** the trust model is unverified. Headless `agy -p` soft-denies and exits 0 with a stderr notice. Exit-2 behavior is unverified.
- **Caller identity:** a payload whose `conversationId` differs from its `rootConversationId` comes from a subagent. This harness does not send a reliable subagent identity, so OpenDepot denies `invoke_subagent` and `read_file` calls made from a subagent. Declared delegation from the root still works. A subagent's own skill reads are blocked. This is a known limit of the current harness, not a permanent one.

## Known limits

- The install check and the `RemoveAll` in `cli/install.go` are not atomic against a same-user local attacker. This is a known limit.
- Copilot caller identity: a null `agentType` on a root call falls through to root. This is a known gap.
