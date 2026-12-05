package main

// antigravityHookPath is the project hook file that the Antigravity CLI (agy) reads hooks from.
const antigravityHookPath = ".agents/hooks.json"

// antigravityHookMatcher matches the Antigravity subagent tool.
const antigravityHookMatcher = "invoke_subagent"

var antigravityHookWriter = hookWriter{
	path:   antigravityHookPath,
	format: routeFormatGrok,
	merge: func(existing []byte, commands []string) ([]byte, error) {
		return mergeMatcherHooks(antigravityHookPath, antigravityHookMatcher, existing, commands)
	},
}
