package main

import "path/filepath"

// antigravityHookPath is the project hook file that the Antigravity CLI (agy) reads hooks from.
const antigravityHookPath = ".agents/hooks.json"

// antigravityHookMatcher matches the subagent tool and the file read used to load skills.
const antigravityHookMatcher = "invoke_subagent|read_file"

var antigravityHookWriter = hookWriter{
	path:   antigravityHookPath,
	format: routeFormatAntigravity,
	runDir: filepath.Dir(antigravityHookPath),
	merge: func(existing []byte, commands []string) ([]byte, error) {
		return mergeMatcherHooks(antigravityHookPath, antigravityHookMatcher, existing, commands)
	},
}
