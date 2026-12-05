package main

// codexHookPath is the project hook file that Codex reads hooks from.
const codexHookPath = ".codex/hooks.json"

// codexHookMatcher matches the subagent tool and the skill tool. UNVERIFIED LIVE: the tool names are not confirmed by
// a live Codex run.
const codexHookMatcher = "Agent|Skill"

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
