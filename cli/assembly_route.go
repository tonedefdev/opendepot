package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/spf13/cobra"
	"github.com/tonedefdev/opendepot/pkg/agentassembly"
)

const (
	routeExitAllow = 0
	routeExitDeny  = 2
	routeExitError = 1

	defaultRouteState      = ".opendepot/assembly-state.json"
	maxRouteSummary        = 4 << 10
	routeJevTimeout        = 3 * time.Second
	maxRouteStateBytes     = 1 << 20
	maxRouteHandoffBody    = 1 << 20
	maxRoutePayloadBytes   = 1 << 20
	maxAssemblyBytes       = 1 << 20
	routeFormatText        = "text"
	routeFormatCopilot     = "copilot-hook"
	routeFormatClaude      = "claude-hook"
	routeFormatGrok        = "grok-hook"
	routeFormatAntigravity = "antigravity-hook"
	routeJevStopCode       = "jev_stop"
	routeCodePayload       = "hook_payload"
	routeCodeError         = "route_error"
	routeSubagentDeny      = "caller is an Antigravity subagent; subagent identity is not available in this harness, so the call is denied"
)

type routeOptions struct {
	assembly    string
	from        string
	to          string
	link        string
	root        string
	state       string
	jev         bool
	registry    string
	summaryFile string
	format      string
	digest      string
}

// routeHarness names where one hook harness puts the tool name, the tool arguments, and the caller identity in its
// payload, and which tool names delegate to a subagent or load a skill. delegation maps each delegation tool name to
// the argument field that names its target. nestedCall reads the tool name and arguments from the toolCall object
// when the payload has one. An empty caller field means the harness payload carries no agent identity, so the caller
// is always the root. callerID names the field that carries the agent id of a subagent payload; an id with no usable
// caller field is denied. strictCaller judges identity by key presence, so a present null caller field denies instead
// of reading as the root. fileTool names the tool that reads a file, and fileArg the argument that holds its path; a
// read of a SKILL.md under .agents/skills/<name>/ or .grok/skills/<name>/ is a skill invocation of <name>. rootConv
// names the root conversation id, and convField the conversation id of a payload; a payload whose conversation id
// differs from the root is an unidentifiable subagent, and its delegations and file reads are denied. shellTool names
// the tool that runs a shell command, and shellArg the argument that holds it; a command that reads a skill's files is
// a skill read of each skill it names.
type routeHarness struct {
	tool         string
	args         string
	caller       string
	callerID     string
	strictCaller bool
	nestedCall   bool
	delegation   map[string]string
	skill        string
	skillArg     string
	fileTool     string
	fileArg      string
	shellTool    string
	shellArg     string
	rootConv     string
	convField    string
}

// routeHarnesses maps each hook format to its payload fields. Each format reads its own file argument: Grok's read_file
// carries the path in tool_input.target_file, and Antigravity's carries it in toolCall.args.Path.
var routeHarnesses = map[string]routeHarness{
	routeFormatCopilot: {
		tool: "toolName", args: "toolArgs", caller: "agentType", callerID: "agentId",
		delegation: map[string]string{"task": "agent_type"},
		skill:      "skill", skillArg: "skill",
	},
	routeFormatClaude: {
		tool: "tool_name", args: "tool_input", caller: "agent_type", callerID: "agent_id", strictCaller: true,
		delegation: map[string]string{"Task": "subagent_type", "Agent": "subagent_type", "collaborationspawn_agent": "agent_type"},
		skill:      "Skill", skillArg: "skill",
		shellTool: "Bash", shellArg: "command",
	},
	routeFormatGrok: {
		tool: "tool_name", args: "tool_input", caller: "subagentType", strictCaller: true,
		delegation: map[string]string{"spawn_subagent": "subagent_type"},
		fileTool:   "read_file", fileArg: "target_file",
	},
	routeFormatAntigravity: {
		tool: "tool_name", args: "tool_input", nestedCall: true,
		rootConv: "rootConversationId", convField: "conversationId",
		delegation: map[string]string{"invoke_subagent": "TypeName"},
		fileTool:   "read_file", fileArg: "Path",
	},
}

// routeCall is the caller and target that a hook payload names. Pass is set for a tool that the route does not gate.
type routeCall struct {
	caller  string
	target  string
	targets []string
	skill   bool
	pass    bool
}

type routeHandoffRequest struct {
	AssemblyDigest string                 `json:"assemblyDigest"`
	Graph          agentassembly.Document `json:"graph"`
	From           string                 `json:"from"`
	To             string                 `json:"to"`
	LinkID         string                 `json:"linkId"`
	Iteration      int                    `json:"iteration"`
	Summary        string                 `json:"summary,omitempty"`
}

type routeHandoffResponse struct {
	Proceed            bool    `json:"proceed"`
	Probability        float64 `json:"probability"`
	RecommendedContext string  `json:"recommendedContext"`
	Model              string  `json:"model"`
	Fallback           bool    `json:"fallback"`
	Code               string  `json:"code,omitempty"`
	Reason             string  `json:"reason,omitempty"`
}

// assemblyRouteCommand returns the `assembly route` hook. The text format exits with the code from runAssemblyRoute,
// so deny decisions reach the caller as exit status 2 while usage and operational errors stay at 1. A hook format
// always exits zero: the harness reads the deny from the JSON on stdout, and an operational error becomes a deny so
// that a hook that cannot decide never allows the call.
func assemblyRouteCommand(a *app) *cobra.Command {
	var opts routeOptions
	cmd := &cobra.Command{
		Use:   "route",
		Short: "Check a hand-off between assembly nodes; text exits 2 to deny, hook formats print JSON and exit 0; 1 is an error",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			hook := routeIsHook(opts.format)
			code, err := a.runAssemblyRoute(cmd.Context(), opts)
			if err != nil {
				if !hook {
					return err
				}

				var denyErr *routeDenyWriteError
				if errors.As(err, &denyErr) {
					fmt.Fprintf(a.errOut, "deny (%s): %s\n", denyErr.code, denyErr.reason)
					a.exit(routeExitDeny)
					return nil
				}

				reason := err.Error()
				code, err = a.routeDeny(opts.format, reason, routeCodeError)
				if err != nil {
					fmt.Fprintf(a.errOut, "deny (%s): %s\n", routeCodeError, reason)
					a.exit(routeExitDeny)
					return nil
				}
			}

			if code == routeExitAllow || hook {
				return nil
			}

			a.exit(code)
			return nil
		},
	}

	cmd.Flags().StringVar(&opts.assembly, "assembly", configFileName, "path to the opendepot.hcl file that holds the workflow; parsed in memory, no cache is written")
	cmd.Flags().StringVar(&opts.from, "from", "", "id of the node handing off work (text format only; hook formats ignore it)")
	cmd.Flags().StringVar(&opts.to, "to", "", "id of the node receiving work (text format only; hook formats ignore it)")
	cmd.Flags().StringVar(&opts.link, "link", "", "id of the link to route through (text format only; hook formats ignore it); defaults to any link from --from to --to")
	cmd.Flags().StringVar(&opts.root, "root", "", "entry agent id, the caller when a hook payload has no agent identity (hook formats only)")
	cmd.Flags().StringVar(&opts.state, "state", defaultRouteState, "path to the retry counter state file")
	cmd.Flags().BoolVar(&opts.jev, "jev", false, "ask the registry for a live stop-retrying decision; unreachable registries fall back to the saved decision")
	cmd.Flags().StringVar(&opts.registry, "registry", "", "registry host for --jev; defaults to the project registry")
	cmd.Flags().StringVar(&opts.summaryFile, "summary-file", "", "file with a hand-off summary sent with --jev (first 4 KiB only)")
	cmd.Flags().StringVar(&opts.format, "format", routeFormatText, "deny output: text (stderr, exit 2), or copilot-hook, claude-hook, grok-hook, antigravity-hook (JSON on stdout, exit 0); hook formats read the tool payload from stdin")
	cmd.Flags().StringVar(&opts.digest, "digest", "", "assembly digest recorded at apply; a different digest denies with reason digest_mismatch; empty skips the check for text and denies for hook formats")

	return cmd
}

// routeIsHook reports whether format is a harness hook format that reads the tool payload from stdin.
func routeIsHook(format string) bool {
	_, ok := routeHarnesses[format]
	return ok
}

// runAssemblyRoute evaluates one hand-off and returns the exit code. A non-nil error means the check could not run
// and the caller should exit 1.
func (a *app) runAssemblyRoute(ctx context.Context, opts routeOptions) (int, error) {
	switch opts.format {
	case routeFormatText, routeFormatCopilot, routeFormatClaude, routeFormatGrok, routeFormatAntigravity:
	default:
		return routeExitError, fmt.Errorf("assembly route: unknown --format %q", opts.format)
	}

	raw, err := readBoundedAssemblyFile(opts.assembly)
	if err != nil {
		return routeExitError, fmt.Errorf("assembly route: read assembly: %w", err)
	}

	doc, err := agentassembly.ParseHCL(raw)
	if err != nil {
		return routeExitError, fmt.Errorf("assembly route: parse assembly: %w", err)
	}

	digest, err := agentassembly.Digest(doc)
	if err != nil {
		return routeExitError, fmt.Errorf("assembly route: digest assembly: %w", err)
	}

	m := agentassembly.AssemblyManifest{Digest: digest, Graph: doc}

	if opts.format != routeFormatText && opts.digest == "" {
		return a.routeDeny(opts.format, "the digest is missing; pass --digest from apply", agentassembly.RouteCodeDigestMismatch)
	}

	if opts.digest != "" && opts.digest != m.Digest {
		return a.routeDeny(opts.format, "opendepot.hcl changed after apply; re-apply to refresh the hook", agentassembly.RouteCodeDigestMismatch)
	}

	if routeIsHook(opts.format) {
		call, reason := readRouteCall(a.in, opts.format, opts.root)
		if reason != "" {
			return a.routeDeny(opts.format, reason, routeCodePayload)
		}

		if call.pass {
			return routeExitAllow, nil
		}

		if call.skill {
			targets := call.targets
			if len(targets) == 0 {
				targets = []string{call.target}
			}

			for _, skill := range targets {
				code, reason := routeSkill(m, call.caller, skill)
				if reason != "" {
					return a.routeDeny(opts.format, reason, code)
				}
			}

			return routeExitAllow, nil
		}

		opts.from, opts.to, opts.link = call.caller, call.target, ""
	} else if opts.from == "" || opts.to == "" {
		return routeExitError, errors.New("assembly route: --from and --to are required for the text format")
	}

	state, err := loadRouteState(opts.state)
	if err != nil {
		return routeExitError, err
	}

	req := agentassembly.RouteRequest{From: opts.from, To: opts.to, LinkID: opts.link}
	decision := agentassembly.Route(m, req, state)
	if !decision.Allowed {
		return a.routeDeny(opts.format, decision.Reason, decision.Code)
	}

	if opts.jev {
		stop, reason, err := a.routeJev(ctx, opts, m, decision)
		if err != nil {
			return routeExitError, err
		}

		if stop {
			return a.routeDeny(opts.format, reason, routeJevStopCode)
		}
	}

	if decision.LinkType == agentassembly.LinkRetry {
		if err := saveRouteState(opts.state, state.Apply(decision)); err != nil {
			return routeExitError, err
		}
	}

	return routeExitAllow, nil
}

// routeDenyWriteError carries the deny decision when a hook format cannot write its JSON, so the caller can still
// report the original reason on stderr.
type routeDenyWriteError struct {
	code   string
	reason string
	err    error
}

func (e *routeDenyWriteError) Error() string {
	return e.err.Error()
}

// routeDeny writes the reason in the requested format and returns the exit code. The JSON hook formats return
// routeExitAllow because the harness reads the deny from stdout and only acts on the JSON when the hook exits zero.
// The text format returns routeExitDeny with the reason on stderr.
func (a *app) routeDeny(format, reason, code string) (int, error) {
	switch format {
	case routeFormatCopilot:
		enc := json.NewEncoder(a.out)
		if err := enc.Encode(map[string]string{
			"permissionDecision":       "deny",
			"permissionDecisionReason": reason,
		}); err != nil {
			return routeExitError, &routeDenyWriteError{code: code, reason: reason, err: err}
		}
	case routeFormatClaude:
		enc := json.NewEncoder(a.out)
		if err := enc.Encode(map[string]any{
			"hookSpecificOutput": map[string]string{
				"hookEventName":            "PreToolUse",
				"permissionDecision":       "deny",
				"permissionDecisionReason": reason,
			},
		}); err != nil {
			return routeExitError, &routeDenyWriteError{code: code, reason: reason, err: err}
		}
	case routeFormatGrok, routeFormatAntigravity:
		enc := json.NewEncoder(a.out)
		if err := enc.Encode(map[string]string{"decision": "deny", "reason": reason}); err != nil {
			return routeExitError, &routeDenyWriteError{code: code, reason: reason, err: err}
		}
	default:
		fmt.Fprintf(a.errOut, "deny (%s): %s\n", code, reason)
		return routeExitDeny, nil
	}

	return routeExitAllow, nil
}

// readRouteCall decides which caller and target a hook payload names. It returns a reason instead of a call when the
// payload cannot be decided, and the route denies on that reason. The caller is the payload's agent identity when the
// harness sends one, and otherwise the root.
func readRouteCall(in *bufio.Reader, format, root string) (routeCall, string) {
	if in == nil {
		return routeCall{}, "hook payload is unreadable: no stdin"
	}

	raw, err := io.ReadAll(io.LimitReader(in, maxRoutePayloadBytes+1))
	if err != nil {
		return routeCall{}, fmt.Sprintf("hook payload is unreadable: %v", err)
	}

	if len(raw) > maxRoutePayloadBytes {
		return routeCall{}, "hook payload is too large"
	}

	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil || payload == nil {
		return routeCall{}, "hook payload is not a JSON object"
	}

	h := routeHarnesses[format]
	name, args := routeToolCall(payload, h)
	if name == "" {
		return routeCall{}, "hook payload names no tool"
	}

	caller, reason := routeCaller(payload, h, root)
	if reason != "" {
		return routeCall{}, reason
	}

	subagent := routeSubagent(payload, h)
	targetArg, delegates := h.delegation[name]
	switch {
	case delegates:
		if subagent {
			return routeCall{}, routeSubagentDeny
		}

		target, _ := args[targetArg].(string)
		if target == "" {
			return routeCall{}, fmt.Sprintf("hook payload for %q names no delegation target; the route fails closed", name)
		}

		return routeCall{caller: caller, target: target}, ""
	case h.skill != "" && name == h.skill:
		target, _ := args[h.skillArg].(string)
		if target == "" {
			return routeCall{}, fmt.Sprintf("hook payload for %q names no skill; the route fails closed", name)
		}

		return routeCall{caller: caller, target: target, skill: true}, ""
	case h.fileTool != "" && name == h.fileTool:
		if subagent {
			return routeCall{}, routeSubagentDeny
		}

		path, ok := args[h.fileArg].(string)
		if !ok || path == "" {
			return routeCall{}, fmt.Sprintf("hook payload for %q names no file path; the route fails closed", name)
		}

		skill, ok := skillFromPath(path)
		if !ok {
			return routeCall{pass: true}, ""
		}

		return routeCall{caller: caller, target: skill, skill: true}, ""
	case h.shellTool != "" && name == h.shellTool:
		if subagent {
			return routeCall{}, routeSubagentDeny
		}

		cmd, ok := args[h.shellArg].(string)
		if !ok || strings.TrimSpace(cmd) == "" {
			return routeCall{}, fmt.Sprintf("hook payload for %q names no command; the route fails closed", name)
		}

		skills, reason := skillsFromCommand(cmd)
		if reason != "" {
			return routeCall{}, reason
		}

		if len(skills) == 0 {
			return routeCall{pass: true}, ""
		}

		return routeCall{caller: caller, targets: skills, skill: true}, ""
	case looksLikeDelegation(name):
		return routeCall{}, fmt.Sprintf("tool %q looks like a delegation or skill call but is not a known one; the route fails closed", name)
	default:
		return routeCall{pass: true}, ""
	}
}

// routeCaller returns the caller that a hook payload names, or a reason to deny. A payload that names an agent type
// is judged as that node. A payload with an agent id but no usable agent type is denied, so it is never judged as the
// root. A payload with neither is a root call. A strict harness judges by key presence, so a present null is denied.
func routeCaller(payload map[string]any, h routeHarness, root string) (string, string) {
	if h.caller == "" {
		return root, ""
	}

	if h.strictCaller {
		v, present := payload[h.caller]
		if present {
			id, ok := v.(string)
			if !ok || id == "" {
				return "", "hook payload agent identity is not a name"
			}

			return id, ""
		}

		if _, present := payload[h.callerID]; h.callerID != "" && present {
			return "", "hook payload has an agent id but no agent type; the route fails closed"
		}

		return root, ""
	}

	if v := payload[h.caller]; v != nil {
		id, ok := v.(string)
		if !ok || id == "" {
			return "", "hook payload agent identity is not a name"
		}

		return id, ""
	}

	if h.callerID != "" && payload[h.callerID] != nil {
		return "", "hook payload has an agent id but no agent type; the route fails closed"
	}

	return root, ""
}

// routeToolCall returns the tool name and arguments that a hook payload carries. A harness that nests them under
// toolCall is read from there, and every other payload carries them at the top level.
func routeToolCall(payload map[string]any, h routeHarness) (string, map[string]any) {
	if call, ok := payload["toolCall"].(map[string]any); ok && h.nestedCall {
		name, _ := call["name"].(string)
		args, _ := call["args"].(map[string]any)
		return name, args
	}

	name, _ := payload[h.tool].(string)
	args, _ := payload[h.args].(map[string]any)
	return name, args
}

// routeSubagent reports whether a payload comes from a subagent whose identity the harness does not send. A harness with
// a root conversation id treats a payload as a subagent when that root is missing, empty, or not a string, or when the
// payload's conversation id differs from it. A missing root fails closed.
func routeSubagent(payload map[string]any, h routeHarness) bool {
	if h.rootConv == "" {
		return false
	}

	root, _ := payload[h.rootConv].(string)
	if root == "" {
		return true
	}

	conv, _ := payload[h.convField].(string)
	return conv != root
}

// skillFromPath returns the skill name when p is a SKILL.md file whose parent directory sits under an .agents/skills
// or .grok/skills directory, for example <any dirs>/.agents/skills/<name>/SKILL.md. It compares whole path segments
// without regard to case, so a folder such as skills-old, a file such as SKILL.md.txt, or a prefix such as x.agents
// does not match.
func skillFromPath(p string) (string, bool) {
	segs := strings.Split(filepath.ToSlash(filepath.Clean(p)), "/")
	n := len(segs)
	if n < 4 || !strings.EqualFold(segs[n-1], "SKILL.md") || !strings.EqualFold(segs[n-3], "skills") ||
		(!strings.EqualFold(segs[n-4], ".agents") && !strings.EqualFold(segs[n-4], ".grok")) {
		return "", false
	}

	return segs[n-2], true
}

// shellSkillDirs names the folders whose skills directory a shell command can read. Codex reads an installed skill's
// SKILL.md with a shell command, and the others are the project folders of the other harnesses.
var shellSkillDirs = []string{".agents", ".codex", ".grok", ".claude"}

// shellSkillMentions are the lowercase fragments that tie a shell command or word to a skill read.
var shellSkillMentions = []string{".agents", ".codex", ".grok", ".claude", "skills", "skill.md"}

// skillsFromCommand returns the skill names that a shell command reads from a skills directory under one of
// shellSkillDirs. A command with no such path returns no names. A path that does not resolve to one concrete skill name,
// such as a glob, a shell expansion, a parent reference, a directory change, or a listing of the skills directory,
// returns a reason to deny.
//
// This is a best-effort guardrail against the normal ways a Codex agent reads an installed skill, not an OS sandbox.
// A literal mention of a skill term (skills, SKILL.md, or a skill folder) only triggers the expansion and directory
// checks, so an ordinary command such as ls src/*.go or cat $HOME/.gitconfig passes through. Documented limitations:
// an expansion or glob that hides both the skill terms and the skill folder is not seen, an indirect read through a
// script or interpreter that the command does not name is not seen, and a symlink that points into a skills directory
// is not followed.
func skillsFromCommand(cmd string) ([]string, string) {
	if containsFold(cmd, "skills", "skill.md") && strings.ContainsAny(cmd, "$`{}*?[") {
		return nil, "hook payload command reads a skills path that does not name one skill through a shell expansion or glob; the route fails closed"
	}

	words := shellCommandWords(cmd)
	mentions := containsFold(cmd, shellSkillMentions...)
	changesDir := slices.ContainsFunc(words, func(w string) bool { return w == "cd" || w == "pushd" || w == "popd" })
	if changesDir && slices.ContainsFunc(words, func(w string) bool { return containsFold(w, shellSkillMentions...) }) {
		return nil, "hook payload command changes directory into a skills path that does not name one skill; the route fails closed"
	}

	chdirFlag := slices.ContainsFunc(words, func(w string) bool { return w == "-C" || strings.HasPrefix(w, "--chdir") })
	if chdirFlag && mentions {
		return nil, "hook payload command changes directory with -C or --chdir near a skills path that does not name one skill; the route fails closed"
	}

	var names []string
	for _, w := range words {
		if mentions && slices.Contains(strings.Split(w, "/"), "..") {
			return nil, "hook payload command uses a parent reference near a skills path that does not name one skill; the route fails closed"
		}

		segs := strings.Split(path.Clean(w), "/")
		for i := 1; i < len(segs); i++ {
			if !strings.EqualFold(segs[i], "skills") || !slices.ContainsFunc(shellSkillDirs, func(d string) bool {
				return strings.EqualFold(segs[i-1], d)
			}) {
				continue
			}

			if i+1 >= len(segs) {
				return nil, "hook payload command reads a skills path that does not name one skill; the route fails closed"
			}

			names = append(names, segs[i+1])
		}
	}

	return names, ""
}

// shellCommandWords returns the words of cmd, and the words of every quoted command string inside it. A command run
// through bash -c, sh -c, or env, such as bash -c "cd .agents && cat skills/notes/SKILL.md", passes its text to a second
// shell as one word, so that text is split again and each word is checked. Each split yields strictly shorter text, so
// the recursion ends.
func shellCommandWords(cmd string) []string {
	var words []string
	for _, w := range shellWords(cmd) {
		words = append(words, w)

		if inner := shellWords(w); len(inner) != 1 || inner[0] != w {
			words = append(words, shellCommandWords(w)...)
		}
	}

	return words
}

// shellWords splits a command into the words a shell passes to a program. Unquoted whitespace and the operators
// | ; & ( ) < > = end a word. Single quotes, double quotes, and backslashes are removed as the shell removes them, so a
// word holds the text the program receives. An unquoted $ or backtick is kept as written and is denied by the caller.
// This is not a full POSIX parser: a quoted word is not re-expanded, and the caller treats the result as a guardrail.
func shellWords(cmd string) []string {
	var words []string
	var word strings.Builder
	inWord := false
	var quote rune
	rs := []rune(cmd)

	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case quote == '\'':
			if r == '\'' {
				quote = 0
			} else {
				word.WriteRune(r)
			}
		case quote == '"':
			switch {
			case r == '"':
				quote = 0
			case r == '\\' && i+1 < len(rs) && strings.ContainsRune("\"\\$`", rs[i+1]):
				i++
				word.WriteRune(rs[i])
			default:
				word.WriteRune(r)
			}
		case r == '\\':
			inWord = true
			if i+1 < len(rs) {
				i++
				word.WriteRune(rs[i])
			}
		case r == '\'' || r == '"':
			quote = r
			inWord = true
		case unicode.IsSpace(r) || strings.ContainsRune("|;&()<>=", r):
			if inWord {
				words = append(words, word.String())
				word.Reset()
				inWord = false
			}
		default:
			inWord = true
			word.WriteRune(r)
		}
	}

	if inWord {
		words = append(words, word.String())
	}

	return words
}

// containsFold reports whether s contains any of subs, compared without regard to case. The subs must be lowercase.
func containsFold(s string, subs ...string) bool {
	lower := strings.ToLower(s)
	return slices.ContainsFunc(subs, func(sub string) bool { return strings.Contains(lower, sub) })
}

// looksLikeDelegation reports whether a tool name reads like a subagent or skill call. Such a name that the route does
// not know is denied, so a renamed delegation tool cannot pass through.
func looksLikeDelegation(name string) bool {
	lower := strings.ToLower(name)
	for _, word := range []string{"agent", "task", "delegat", "skill"} {
		if strings.Contains(lower, word) {
			return true
		}
	}

	return false
}

// routeSkill decides a skill call. It allows the call only when the graph is intact and the caller has a uses link to
// the skill. It returns a deny code and reason, or an empty reason to allow.
func routeSkill(m agentassembly.AssemblyManifest, caller, skill string) (string, string) {
	digest, err := agentassembly.Digest(m.Graph)
	if err != nil || digest != m.Digest {
		return agentassembly.RouteCodeDigestMismatch, "assembly digest does not match its graph"
	}

	diags, err := agentassembly.ValidateExport(m.Graph, agentassembly.Options{})
	if err != nil {
		return agentassembly.RouteCodeGraphInvalid, err.Error()
	}

	if agentassembly.HasErrors(diags) {
		return agentassembly.RouteCodeGraphInvalid, "graph has validation errors"
	}

	for _, l := range m.Graph.Links {
		if l.Type == agentassembly.LinkUses && l.From == caller && l.To == skill {
			return "", ""
		}
	}

	return agentassembly.RouteCodeLinkUndeclared, fmt.Sprintf("no uses link is declared from %q to skill %q", caller, skill)
}

// routeJev asks the registry for a live decision with a short timeout. It returns stop=true only when the registry
// says to stop retrying. Any failure to reach the registry leaves the saved decision in place, so the deterministic
// allow stands.
func (a *app) routeJev(ctx context.Context, opts routeOptions, m agentassembly.AssemblyManifest, d agentassembly.RouteDecision) (bool, string, error) {
	summary, err := readRouteSummary(opts.summaryFile)
	if err != nil {
		return false, "", err
	}

	proj, err := loadOptionalProject(a.path(configFileName))
	if err != nil {
		return false, "", err
	}

	host, err := resolveListRegistry(opts.registry, proj)
	if err != nil {
		return false, "", nil
	}

	jctx, cancel := context.WithTimeout(ctx, routeJevTimeout)
	defer cancel()

	resp, err := a.postHandoff(jctx, host, routeHandoffRequest{
		AssemblyDigest: m.Digest,
		Graph:          m.Graph,
		From:           opts.from,
		To:             opts.to,
		LinkID:         d.LinkID,
		Iteration:      d.Iteration,
		Summary:        summary,
	})
	if err != nil {
		return false, "", nil
	}

	if resp.Proceed {
		return false, "", nil
	}

	reason := resp.Reason
	if reason == "" {
		reason = "Jev recommends stopping retries on this link"
	}

	return true, reason, nil
}

func (a *app) postHandoff(ctx context.Context, host string, body routeHandoffRequest) (routeHandoffResponse, error) {
	var out routeHandoffResponse
	reg, err := a.newRegistries().get(ctx, host)
	if err != nil {
		return out, err
	}

	u, err := reg.resolve("handoff")
	if err != nil {
		return out, err
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return out, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(payload))
	if err != nil {
		return out, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if token := a.token(host); token != "" && req.URL.Host == host {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	res, err := a.httpClient.Do(req)
	if err != nil {
		return out, fmt.Errorf("handoff %s: %w", host, err)
	}

	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return out, fmt.Errorf("handoff %s: %w", host, &httpStatusError{url: u, status: res.Status, code: res.StatusCode})
	}

	raw, err := io.ReadAll(io.LimitReader(res.Body, maxRouteHandoffBody))
	if err != nil {
		return out, fmt.Errorf("handoff %s: read response: %w", host, err)
	}

	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("handoff %s: decode response: %w", host, err)
	}

	return out, nil
}

// readRouteSummary returns the first 4 KiB of the summary file. An empty path means no summary.
func readRouteSummary(path string) (string, error) {
	if path == "" {
		return "", nil
	}

	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("assembly route: open summary: %w", err)
	}

	defer f.Close()
	buf, err := io.ReadAll(io.LimitReader(f, maxRouteSummary))
	if err != nil {
		return "", fmt.Errorf("assembly route: read summary: %w", err)
	}

	return string(buf), nil
}

// loadRouteState reads the retry counters. A missing file means no retries have been recorded. The path must not be a
// symlink, and the read stops one byte past the limit so an oversized file is refused without being read whole.
func loadRouteState(path string) (agentassembly.RouteState, error) {
	state := agentassembly.RouteState{}
	if err := refuseSymlinkedPath(path); err != nil {
		return nil, fmt.Errorf("assembly route: state path: %w", err)
	}

	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}

	if err != nil {
		return nil, fmt.Errorf("assembly route: read state: %w", err)
	}

	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxRouteStateBytes+1))
	if err != nil {
		return nil, fmt.Errorf("assembly route: read state: %w", err)
	}

	if len(raw) > maxRouteStateBytes {
		return nil, fmt.Errorf("assembly route: state file %s is too large", path)
	}

	if err := json.Unmarshal(raw, &state); err != nil {
		return nil, fmt.Errorf("assembly route: parse state %s: %w", path, err)
	}

	if state == nil {
		state = agentassembly.RouteState{}
	}

	return state, nil
}

// readBoundedAssemblyFile reads an opendepot.hcl file. The path must not be a symlink, and the read stops one byte past
// the limit so an oversized file is refused without being read whole.
func readBoundedAssemblyFile(path string) ([]byte, error) {
	if err := refuseSymlinkedPath(path); err != nil {
		return nil, err
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}

	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxAssemblyBytes+1))
	if err != nil {
		return nil, err
	}

	if len(raw) > maxAssemblyBytes {
		return nil, fmt.Errorf("assembly %s is too large; the limit is %d bytes", path, maxAssemblyBytes)
	}

	return raw, nil
}

// refuseSymlinkedPath refuses path when an existing component of it, or of its parent, is a symlink.
// The entry directly under the root is exempt because system aliases such as macOS /var and /tmp are
// symlinks that only root can create.
func refuseSymlinkedPath(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}

	for cur := abs; filepath.Dir(cur) != cur && filepath.Dir(cur) != string(filepath.Separator); cur = filepath.Dir(cur) {
		info, err := os.Lstat(cur)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}

		if err != nil {
			return err
		}

		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to follow symlink %s", cur)
		}
	}

	return nil
}

// saveRouteState writes the retry counters, creating the parent directory when needed.
func saveRouteState(path string, state agentassembly.RouteState) error {
	raw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("assembly route: encode state: %w", err)
	}

	if err := refuseSymlinkedPath(path); err != nil {
		return fmt.Errorf("assembly route: state path: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("assembly route: create state directory: %w", err)
	}

	if err := writeFileNoFollow(path, append(raw, '\n'), 0o600); err != nil {
		return fmt.Errorf("assembly route: write state: %w", err)
	}

	return nil
}
