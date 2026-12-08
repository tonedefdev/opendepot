package main

// copilotHookPath is the project hook file that Copilot reads from .github/hooks.
const copilotHookPath = ".github/hooks/opendepot.json"

// copilotHookMatchers are the Copilot tool names that the route gates: "task" for a subagent call and "skill" for a
// skill invocation. The payload names the target, so one command serves both.
var copilotHookMatchers = []string{"task", "skill"}

var copilotHookWriter = hookWriter{
	path:   copilotHookPath,
	format: routeFormatCopilot,
	merge:  mergeCopilotHooks,
}

// mergeCopilotHooks replaces the owned preToolUse entries in the Copilot hook file. Copilot has no matcher groups, so
// each gated tool gets one entry that carries its own matcher.
func mergeCopilotHooks(existing []byte, commands []string) ([]byte, error) {
	root, err := parseHookJSON(copilotHookPath, existing)
	if err != nil {
		return nil, err
	}

	hooks, err := hookObject(root, copilotHookPath)
	if err != nil {
		return nil, err
	}

	entries, err := hookArray(hooks, "preToolUse", copilotHookPath)
	if err != nil {
		return nil, err
	}

	var kept []any
	for _, e := range entries {
		if !isOwnedHook(e) {
			kept = append(kept, e)
		}
	}

	for _, m := range copilotHookMatchers {
		for _, c := range commands {
			kept = append(kept, map[string]any{"type": "command", "matcher": m, "bash": c})
		}
	}

	hooks["preToolUse"] = kept

	root["hooks"] = hooks

	if _, ok := root["version"]; !ok {
		root["version"] = 1
	}

	return renderHookJSON(root, existing)
}
