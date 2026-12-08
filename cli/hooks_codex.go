package main

// codexHookPath is the project hook file that Codex reads hooks from.
const codexHookPath = ".codex/hooks.json"

// codexHookMatcher matches the subagent tool, the skill tool, and the Bash tool. Live Codex 0.174.0 names the delegation
// tool collaborationspawn_agent, with the target at tool_input.agent_type. Bash is matched so that assembly route can
// gate a headless Codex read of a SKILL.md, which Codex performs with a shell command rather than a skill tool.
const codexHookMatcher = "Agent|Skill|Bash|collaborationspawn_agent"

// codexHookNotice is printed after the hook is written. Codex does not run a project hook until it is trusted, and
// OpenDepot never writes Codex's trust store.
const codexHookNotice = "codex: run /hooks in Codex to review and trust the new hook before it runs"

var codexHookWriter = hookWriter{
	path:   codexHookPath,
	format: routeFormatClaude,
	notice: codexHookNotice,
	merge: func(existing []byte, commands []string) ([]byte, error) {
		return mergeMatcherHooks(codexHookPath, codexHookMatcher, existing, commands)
	},
}
