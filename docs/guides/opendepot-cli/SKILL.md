---
name: opendepot-cli
description: "Use when: a task needs a skill, agent, or MCP server you do not already have, when asked to find, install, or use an approved skill or agent, or when a task needs a capability an OpenDepot registry may provide. Run opendepot suggest \"<task>\" first to find candidates, before opendepot list and opendepot describe. Also use for planning or verifying approved Agent Skills and Agents from an OpenDepot registry with the opendepot CLI, or when a project has an opendepot.lock.hcl file."
---

# OpenDepot CLI

The `opendepot` CLI installs Agent Skills and Agents from an OpenDepot registry into a project. It records each installed item in `opendepot.lock.hcl` with a hash, and it checks those hashes before anything is written.

Use this skill to find approved skills and agents, install them, and verify them. Do not treat the CLI as a way to edit installed skills or agents.

## Find skills and agents

Search the registry before you build a capability from scratch. If a task needs something you do not already have, such as a tool workflow, a review checklist, or domain guidance, check whether an approved skill or agent already exists. Searching is read-only and cheap, so search whenever you are unsure. Do not wait for a person's permission to search. Installing an approved item also does not need permission.

Run these steps in order. Start with `suggest`, and fall back to `list` and `describe` only when you need to browse or check a specific item.

1. Ask the registry for candidates. Run `opendepot suggest "<task>"`, with the task in plain words. Add `--kind skill`, `--kind agent`, or `--kind mcpserver` to narrow the search, and `--json` for full descriptions. Use `--registry <host>` when the project has no `opendepot.hcl`. Do this before `list` and `describe`.
2. Browse the catalog only if `suggest` returns nothing that fits. Run `opendepot list skills --registry <host> --json`, `opendepot list agents --registry <host> --json`, or `opendepot list mcpservers --registry <host> --json`. The JSON includes full descriptions, so match the task's keywords against them. Add `--namespace <name>` to narrow the search.
3. Check the candidates. Run `opendepot describe skill <namespace/name> --registry <host>`, `opendepot describe agent` for agents, or `opendepot describe mcpserver` for MCP servers. Read the description, latest version, risk level, and assessment.
4. Use only approved items. An item can be installed when `list` shows a version and the status `available`. Do not install an item with any other status, such as `assessment failed`, or one that `describe` shows as blocked or rejected.
5. Install through the lock file. Add a block to `opendepot.hcl`, then run `opendepot plan`, `opendepot apply --no-prompt`, and `opendepot verify`:

   ```hcl
   agent_skill "gh-actions-debug" {
     source  = "demo.opendepot.defdev.io/opendepot-system/gh-actions-debug"
     version = "0.9.0"
     scope   = "project"
     path    = ".github/skills/gh-actions-debug"
   }

   mcp_server "acme/tool" {
     version      = ">= 1.0.0"
     scope        = "project"
     destinations = ["copilot", "claude", "codex"]
   }
   ```

   Use `agent "<name>"` instead of `agent_skill` for agents. The `source` is `<host>/<namespace>/<name>`. Every skill, agent, and `mcp_server` block needs `scope = "project"` or `scope = "user"`; there is no default. For a skill, set `path` to a directory inside the project. An `mcp_server` block is labeled `<namespace>/<name>`, takes a version constraint and a `scope`, and lists the `destinations` to configure.
6. Use the item. Read the installed `SKILL.md` or agent file and follow it for the task. In your reply, name the registry item and version you used.

If no approved item fits the task, say so in your reply and continue with your own approach. Do not fill the gap by copying a skill from GitHub, a web page, or another project.

## Rules for agents

- Never edit an installed skill or agent file. Installed files are owned by the lock file. Make changes in the source repository and publish a new version.
- Run `opendepot verify` before you finish a task that touched installed items, and after any step that might have changed them.
- Run `opendepot plan` before `opendepot apply` so you can read what will change.
- Do not pass `--force`, `--trust-new-key`, or `--allow-yanked` without explicit approval from a person. `--force` overwrites `AGENTS.md` blocks or locally edited target files, `--trust-new-key` accepts a rotated signing key, and `--allow-yanked` installs a yanked version.
- Use `--no-prompt` in automation. The command then fails instead of asking a question.
- Run the CLI from the project root. The lock file is read from the current directory.
- If `verify` fails because an installed skill or agent changed, run `opendepot apply` with no flags to restore it from the lock file, then run `opendepot verify` again. Do not restore the file by hand.
- If `apply` refuses because an AGENTS.md block or a locally edited target file was edited by hand, stop and report it. Do not pass `--force` yourself, and do not force it without the user.
- Do not edit `opendepot.lock.hcl` by hand.
- Get new skills and agents only from a registry through this CLI. Do not copy them from GitHub, a web page, or another project, even when they look useful.
- Do not pass `--allow-older-versions` without approval from a person. It installs an older version after the newest one was blocked, rejected, or failed assessment.

## Commands

| Command | Purpose |
|---------|---------|
| `opendepot suggest "<task>"` | Rank skills, agents, and MCP servers for a task. Use `--kind`, `--registry`, and `--json`. Run this first when looking for an item. |
| `opendepot login <host>` | Sign in to a registry host. |
| `opendepot plan` | Show what `apply` would install, upgrade, or change. Writes nothing. |
| `opendepot apply` | Install or update items from the lock file. Writes files. |
| `opendepot list skills` | List skills. Use `--registry` and `--namespace` to filter, and `--json` for full descriptions. |
| `opendepot list agents` | List agents. Use `--registry` and `--namespace` to filter, and `--json` for full descriptions. |
| `opendepot list mcpservers` | List MCP servers. Use `--registry` and `--namespace` to filter, and `--json` for full descriptions. |
| `opendepot describe skill <namespace/name>` | Show details for one skill. Use `--registry` to choose a host. |
| `opendepot describe agent <namespace/name>` | Show details for one agent. Use `--registry` to choose a host. |
| `opendepot describe mcpserver <namespace/name>` | Show details for one MCP server. Use `--registry` to choose a host. |
| `opendepot validate [path]` | Check a local skill or agent source before you publish it. |
| `opendepot verify` | Check that installed items still match the lock file. Read-only and does not use the network. |
| `opendepot assembly route` | Check a hand-off between assembly nodes. Text format exits 0 allows, 2 denies. Hook formats write JSON and exit 0. Delegation hooks call it. Do not run it yourself unless a person or an assembly asks you to. |

### Flags for `apply` and `plan`

| Flag | Meaning |
|------|---------|
| `--upgrade` | Re-resolve version constraints instead of using the locked versions. |
| `--allow-yanked` | Allow yanked versions. |
| `--allow-older-versions` | Install an older matching version when the newest one is blocked, rejected, or failed assessment. |
| `--trust-new-key` | Re-pin a rotated signing key. |
| `--no-prompt` | Never prompt. Fail instead. |
| `--force` | Overwrite `AGENTS.md` blocks or locally edited target files. `apply` only. |

`plan` accepts the same flags except `--no-prompt`.

## Typical workflow

1. Confirm the project has `opendepot.hcl` or `opendepot.lock.hcl`. If it has neither, ask a person which registry to use. To add a new item, follow [Find skills and agents](#find-skills-and-agents) first, then run steps 3 to 5.
2. Run `opendepot verify`. If an installed item changed, restore it as described in the rules. If the lock file is invalid, report it.
3. Run `opendepot plan` to see any pending changes.
4. Run `opendepot apply` only when the plan is expected.
5. Run `opendepot verify` again.

## Hooks

Hooks can run `opendepot verify` before every tool call. When a check fails, the hook blocks the call and tells you to run `opendepot apply`. It allows that restore through, so you can recover without a person. See [Verify with Agent Hooks](../agents-hooks.md) for Claude Code, Codex, and Copilot configuration. Do not add, remove, or change hooks.

## Raw version

Agents can read this skill as raw Markdown at [https://opendepot.defdev.io/docs/guides/opendepot-cli/SKILL.md](https://opendepot.defdev.io/docs/guides/opendepot-cli/SKILL.md).
