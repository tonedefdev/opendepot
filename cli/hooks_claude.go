package main

// claudeHookPath is the project settings file that Claude Code reads hooks from.
const claudeHookPath = ".claude/settings.json"

// claudeHookMatcher matches the Claude Code subagent tool. Agent is the current name and Task is the older one.
const claudeHookMatcher = "Agent|Task"

var claudeHookWriter = hookWriter{
	path:   claudeHookPath,
	format: routeFormatClaude,
	merge: func(existing []byte, commands []string) ([]byte, error) {
		return mergeMatcherHooks(claudeHookPath, claudeHookMatcher, existing, commands)
	},
}
