package main

// claudeHookPath is the project settings file that Claude Code reads hooks from.
const claudeHookPath = ".claude/settings.json"

// claudeHookMatcher matches the subagent tool and the skill tool. Agent is the current subagent tool name and Task is
// the older one. A live Claude run measured Agent for delegation (TestLiveClaudeDelegation) and Skill for skill loads
// (TestLiveClaudeSkill). Task is kept for older Claude Code versions and is not measured live.
const claudeHookMatcher = "Agent|Task|Skill"

var claudeHookWriter = hookWriter{
	path:   claudeHookPath,
	format: routeFormatClaude,
	merge: func(existing []byte, commands []string) ([]byte, error) {
		return mergeMatcherHooks(claudeHookPath, claudeHookMatcher, existing, commands)
	},
}
