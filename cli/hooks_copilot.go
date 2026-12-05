package main

// copilotHookPath is the project hook file that Copilot reads from .github/hooks.
const copilotHookPath = ".github/hooks/opendepot.json"

// copilotHookMatcher is the Copilot tool name for a subagent call.
const copilotHookMatcher = "task"

var copilotHookWriter = hookWriter{
	path:   copilotHookPath,
	format: routeFormatCopilot,
	merge:  mergeCopilotHooks,
}

// mergeCopilotHooks replaces the owned preToolUse entries in the Copilot hook file. Copilot has no matcher groups, so
// each handler is one entry that carries its own matcher.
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

	for _, c := range commands {
		kept = append(kept, map[string]any{"type": "command", "matcher": copilotHookMatcher, "bash": c})
	}

	if len(kept) == 0 {
		delete(hooks, "preToolUse")
	} else {
		hooks["preToolUse"] = kept
	}

	if len(hooks) == 0 {
		delete(root, "hooks")
	} else {
		root["hooks"] = hooks
	}

	if _, ok := root["version"]; !ok && len(commands) > 0 {
		root["version"] = 1
	}

	return renderHookJSON(root, existing)
}
