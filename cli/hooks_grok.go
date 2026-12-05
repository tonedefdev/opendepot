package main

// grokHookPath is the project hook file that Grok Build reads hooks from.
const grokHookPath = ".grok/hooks/opendepot.json"

// grokHookMatcher matches the subagent tool and the file read used to load a skill.
const grokHookMatcher = "spawn_subagent|read_file"

// grokHookNotice is printed after the hook is written. Grok does not load project hooks until the project is trusted,
// and OpenDepot never writes Grok's trust store.
const grokHookNotice = "grok: run /hooks-trust in Grok, or start it with --trust, to trust the new hook before it runs"

var grokHookWriter = hookWriter{
	path:   grokHookPath,
	format: routeFormatGrok,
	notice: grokHookNotice,
	merge: func(existing []byte, commands []string) ([]byte, error) {
		return mergeMatcherHooks(grokHookPath, grokHookMatcher, existing, commands)
	},
}
