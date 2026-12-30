// Design: docs/architecture/core-design.md -- hook policy executes in the native le process
// Detail: bash.go -- command guards
// Detail: writeedit.go -- edit guards
// Detail: postwrite.go -- post-edit guards
// Detail: postbash.go -- post-command guards
// Detail: antigravity.go -- Antigravity hook JSON protocol adapter
// Detail: docsread.go -- subsystem README and design-doc read gates
//
// Package hookruntime implements the Claude and Antigravity hook JSON
// protocols without an interpreter or a shell wrapper.
package hookruntime

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	goruntime "runtime"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// toolWrite is the Claude tool that replaces a whole file. Several checks judge
// it differently from an Edit, which changes one region.
const toolWrite = "Write"

// Shared hook payload field names and lifecycle hook names referenced across
// Claude and Antigravity protocol adapters.
const (
	toolInputFilePath      = "file_path"
	readResponseTypeText   = "text"
	hookSessionID          = "session-id"
	hookKindSessionStart   = "session-start"
	hookBlockPrematureStop = "block-premature-stop"
	hookPretoolWriteEdit   = "pretool-writeedit"
	hookPretoolAgent       = "pretool-agent"
	hookRuleCoverageReport = "rule-coverage-report"
	hookSessionEndSummary  = "session-end-summary"
	toolTask               = "Task"
	toolAgent              = "Agent"
)

// toolBash is the harness tool name of a shell call.
const toolBash = "Bash"

// toolRead is the harness tool name of a file read, the call the read-recording
// hooks follow.
const toolRead = "Read"

// specUnassigned is what a session marker holds when the session claims no spec.
const specUnassigned = "unassigned"

const (
	red    = "\033[31m"
	yellow = "\033[33m"
	bold   = "\033[1m"
	dim    = "\033[2m"
	reset  = "\033[0m"
)

// Payload is the stable subset of the Claude hook envelope used by repository
// hooks. ToolInput deliberately remains a map because each tool owns its schema.
type Payload struct {
	SessionID      any             `json:"session_id"`
	ToolName       string          `json:"tool_name"`
	ToolInput      map[string]any  `json:"tool_input"`
	ToolResponse   json.RawMessage `json:"tool_response"`
	ToolUseID      string          `json:"tool_use_id"`
	TranscriptPath string          `json:"transcript_path"`
	// Cwd is the directory the session runs the tool call in, where a Bash
	// command line starts.
	Cwd            string `json:"cwd"`
	AgentID        string `json:"agent_id"`
	AgentType      string `json:"agent_type"`
	StopHookActive bool   `json:"stop_hook_active"`
	Prompt         string `json:"prompt"`
	LastMessage    string `json:"last_assistant_message"`
	Reason         string `json:"reason"`
}

type verdict struct {
	code    int
	message string
}

type context struct {
	root    string
	tool    string
	input   map[string]any
	path    string
	content string
	payload Payload
	// call is the state the checks of one hook call share. Every check
	// receives a copy of the context, and the copies share this pointer.
	// It is one pointer rather than a field per fact, so the context stays
	// under gocritic's hugeParam size (288 bytes): each check takes it by
	// value. nil in a context built without newContext.
	call *callState
}

// callState is what the checks of one hook call share through the context.
// It is not safe for concurrent use: Run calls its checks one after another.
type callState struct {
	// refused reports that a check Run ran earlier for this call blocked it
	// (code 2). The budget reads it: a refused call costs the agent a turn,
	// so it does not cost a unit of the budget too (agentCallBudgetCheck).
	refused bool
	// parse holds the one bash parse of a Bash call's command, made by the
	// first check that asks (ctx.commandParse, shellparse.go) and read by
	// every later check of the same call.
	parse shellParse
	// handBack holds the one heavy-work judgment of a subagent's Bash call:
	// what the line starts and the command to hand back, or a zero what for
	// a line that starts nothing heavy. It is computed once per call, by the
	// first check that asks (ctx.heavyHandBack, subagent_heavy.go), and read
	// by every later check of the same call: the guards that refuse such a
	// line without text (withoutHandedBackAdvice). The main thread's call
	// never fills it.
	handBack handBackState
	// relocation holds the one judgment of whether a write call only re-files
	// specs, made by the first check that asks (ctx.relocated,
	// specrelocation.go) and read by every later check of the same call: the
	// gates that judge a design and stand aside for a relocation. nil until
	// the first check asks.
	relocation *relocationState
	// approvedReady holds the one judgment of whether a write call is the
	// main session's move to ready of a design Thomas approved, made by the
	// first read gate that asks (ctx.approvedReady, specapprovedready.go)
	// and read by every later one of the same call. nil until the first
	// gate asks.
	approvedReady *bool
	// designKept holds the one judgment of whether a write call edits a spec
	// around its approved design and leaves that design as it was
	// (ctx.designKept, specdesignkept.go), made by the first read gate that
	// asks and read by every later one of the same call. nil until the first
	// gate asks.
	designKept *bool
	// antigravity reports that this hook call arrived in Antigravity's
	// protojson hook envelope. bashAgentIdentity and commandIdentityPrefix read
	// it: Antigravity natively exports ANTIGRAVITY_CONVERSATION_ID and
	// ANTIGRAVITY_SOURCE_METADATA into every run_command environment.
	antigravity bool
}

// earlierRefused reports that a check Run ran earlier for this call refused
// it. A context built without newContext holds no call state, and no check
// ran before the one it is handed to.
func (ctx context) earlierRefused() bool {
	if ctx.call == nil {
		return false
	}
	return ctx.call.refused
}

// isAntigravity reports whether this hook call arrived in Antigravity's
// protojson hook envelope.
func (ctx context) isAntigravity() bool {
	if ctx.call == nil {
		return false
	}
	return ctx.call.antigravity
}

type hookCheck func(context) *verdict

type hookAction struct {
	tools  []string
	checks []hookCheck
}

// nativeHookActions is the runtime authority for native checks. The rule
// coverage gate reads this Go declaration, then requires every named function
// to carry a `// ze point:` binding and refuses bindings on functions absent
// from this registry. The call budget (bashCallBudget, writeCallBudget) MUST
// stay the last check of its action: Run tells it whether an earlier check
// refused the call, and it counts only a call none refused.
var nativeHookActions = map[string]hookAction{
	probeBashAction: {
		tools: []string{toolBash},
		checks: []hookCheck{
			bashWorktreeCopy, bashDestructiveGit, bashBranchMove, bashSubagentHeavy, bashRootBuild, bashLossyPipe,
			bashRawHeavy, bashCacheEmpty, bashPollLoop, bashSystemTmp, bashScratch,
			bashTestDeletion, bashGovernedWrite, preMaterializeDerived,
			bashDocumentRead, bashAgentIdentity, bashOwnerRecord, bashDocRead, bashCallBudget,
		},
	},
	hookPretoolWriteEdit: {
		tools: []string{toolWrite, toolEdit, toolMultiEdit, "NotebookEdit"},
		checks: []hookCheck{
			writeLineCitation, writeGenerated, writeRenderedRule, writePointOverwrite,
			writePointLanguage, writeDesignEvidence, writeSpecStatus, writeStyleGuideRead, writeDesignDoorsRead, writeSpecDoorsRead, writeSpecMechanisms, writeSpecWIP,
			writeGoPatterns,
			writeFilePatterns, writeWeakening, writeCISleep, writeYangDescription,
			writeSpecReady, writeOwnerRecord, writeDocsCovered, writeDocsRead,
			writeCallBudget,
		},
	},
	"pretool-agent": {
		tools:  []string{toolTask, toolAgent},
		checks: []hookCheck{agentDocsRead},
	},
	"posttool-bash": {
		tools:  []string{toolBash},
		checks: []hookCheck{postBashGofmt},
	},
	"posttool-writeedit": {
		tools: []string{toolWrite, toolEdit, toolMultiEdit},
		checks: []hookCheck{
			postFormatGo, postFileSize, postDeferral, postJournal, postRFCHeader,
			postTestDocs, postFuzz, postVague, postBoundary, postInvalidateDerived,
		},
	},
}

// newContext resolves the checkout root and turns one payload into the context
// every check reads. A non-empty root argument REPLACES that resolution, which
// is how a probe puts a check over a throwaway tree it built rather than over
// the checkout the session is working in. It reports false when the root cannot
// be resolved, which is the fail-open case: no check can judge a path it cannot
// locate.
func newContext(payload Payload, root string) (context, bool) {
	if payload.ToolInput == nil {
		payload.ToolInput = map[string]any{}
	}
	if root == "" {
		root = os.Getenv("CLAUDE_PROJECT_DIR")
	}
	if root == "" {
		resolved, err := lepath.Root()
		if err != nil {
			return context{}, false
		}
		root = resolved
	}
	return context{
		root:    root,
		tool:    payload.ToolName,
		input:   payload.ToolInput,
		path:    stringInput(payload.ToolInput, toolInputFilePath),
		content: standardContent(payload.ToolInput),
		payload: payload,
		call:    &callState{},
	}, true
}

// checkName is the Go function name of one registered check, without its
// package path. It is DERIVED from nativeHookActions rather than listed beside
// it, so a renamed check renames its probe and no second list can disagree.
func checkName(check hookCheck) string {
	full := goruntime.FuncForPC(reflect.ValueOf(check).Pointer()).Name()
	if _, name, found := strings.CutLast(full, "."); found {
		return name
	}
	return full
}

// Probe runs ONE named check over a synthetic payload and reports its verdict
// code, its message, and whether a check of that name is registered.
//
// It exists so the fixture population in internal/le/ai/hooks can ask the
// producer for a verdict instead of restating the producer's rule beside it. A
// restatement stays green when the producer's rule moves, which is how a
// fixture category came to claim that writeDesignEvidence matches the kind of
// source read against the kind of file being written. It never has.
//
// Probe runs the named check ALONE. Running the whole chain would let a
// different check's refusal answer for the one under test, and the probe would
// then pass while the check it names does nothing.
func Probe(check string, payload Payload, root string) (code int, message string, found bool) {
	ctx, ok := newContext(payload, root)
	if !ok {
		return 0, "", false
	}
	for _, action := range nativeHookActions {
		for _, candidate := range action.checks {
			if checkName(candidate) != check {
				continue
			}
			result := candidate(ctx)
			if result == nil {
				return 0, "", true
			}
			return result.code, result.message, true
		}
	}
	return 0, "", false
}

// ProbeLifecycle runs ONE lifecycle hook over a synthetic payload and reports
// its exit code, everything it wrote, and whether a hook of that name is
// served. It is the sibling of Probe for the hooks that are not checks in
// nativeHookActions: session-start, the stop gate, the end-of-session
// summaries, the marker writers and validate-spec.
//
// Those hooks answer with TEXT rather than a verdict, so a probe judges what
// they wrote as well as what they returned. Both streams come back joined,
// because a hook is free to choose either one and a probe that read only stderr
// would score a hook that reported on stdout as silent.
//
// found is what keeps a RENAMED hook from reading as a refusal: an unserved
// kind exits 2, which is the same answer a hook gives when it blocks.
func ProbeLifecycle(kind string, payload Payload, root string) (code int, output string, found bool) {
	ctx, ok := newContext(payload, root)
	if !ok {
		return 0, "", false
	}
	var out, errOut bytes.Buffer
	code, found = runLifecycleHook(kind, ctx, &out, &errOut)
	return code, out.String() + errOut.String(), found
}

// Run reads one hook payload and writes the hook protocol response. Hooks fail
// open on malformed input and unexpected internal errors, preserving the hook
// protocol contract.
func Run(kind string, in io.Reader, out, errOut io.Writer) (code int) {
	var ag *antigravityPayload
	var cx *codexPayload
	defer func() {
		if recovered := recover(); recovered != nil {
			fmt.Fprintf(errOut, "[%s] internal error (failing open): %v\n", kind, recovered) //nolint:errcheck // hook protocol
			if ag != nil {
				if kind != hookSessionID {
					writeAntigravityFailOpen(kind, ag, out)
				}
			} else if cx != nil && kind != hookSessionID {
				writeCodexEmpty(out)
			}
			code = 0
		}
	}()

	raw, err := io.ReadAll(in)
	// refuse-by-default: guards runSessionID -- hook protocol fails open on unread stdin except session-id
	if err != nil {
		if kind == hookSessionID {
			return 2
		}
		return 0
	}
	var payload Payload
	// refuse-by-default: guards runSessionID -- hook protocol fails open on malformed JSON except session-id
	if err := json.Unmarshal(raw, &payload); err != nil {
		if kind == hookSessionID {
			return 2
		}
		return 0
	}
	if parsed, isAG := parseAntigravityPayload(raw, payload); isAG {
		ag = parsed
		return runAntigravityEnvelope(kind, ag, out, errOut)
	}
	if parsed, isCodex := parseCodexPayload(raw); isCodex {
		cx = parsed
		return runCodexEnvelope(kind, cx, out, errOut)
	}
	ctx, ok := newContext(payload, "")
	if !ok {
		return 0
	}
	recordCoordActivity("claude", kind, "", payload)

	var results []verdict
	action, ok := nativeHookActions[kind]
	if !ok {
		code, known := runLifecycleHook(kind, ctx, out, errOut)
		if !known {
			fmt.Fprintf(errOut, "unknown hook runtime %q\n", kind) //nolint:errcheck // hook protocol
			return 2
		}
		return code
	}
	if !oneOf(ctx.tool, action.tools...) {
		return 0
	}
	results = make([]verdict, 0, len(action.checks))
	for _, check := range action.checks {
		if result := check(ctx); result != nil {
			results = append(results, *result)
			ctx.call.refused = ctx.call.refused || result.code >= 2
		}
	}

	worst, messages := shownVerdicts(results)
	if len(messages) != 0 {
		fmt.Fprintln(errOut, strings.Join(messages, "\n")) //nolint:errcheck // hook protocol
	}
	return worst
}

// shownVerdicts answers the hook's exit code, the worst verdict, and the
// messages it prints. A blocking verdict's text enters the agent's context,
// where every later turn re-reads it. A code-0 hint carries nothing to act on,
// so it is printed only on a run that does not block, where the person sees it
// and the agent does not.
//
// A verdict with no text counts in the exit code and prints nothing, not even
// an empty line. A guard relies on that to refuse a line whose next step
// another check's refusal already carries (withoutHandedBackAdvice,
// subagent_heavy.go).
func shownVerdicts(results []verdict) (worst int, messages []string) {
	for _, result := range results {
		worst = max(worst, result.code)
	}
	messages = make([]string, 0, len(results))
	for _, result := range results {
		if result.message == "" {
			continue
		}
		if worst >= 2 && result.code == 0 {
			continue
		}
		messages = append(messages, result.message)
	}
	return worst, messages
}

func stringInput(input map[string]any, key string) string {
	value, _ := input[key].(string)
	return value
}

func standardContent(input map[string]any) string {
	if value, ok := input["content"].(string); ok {
		return value
	}
	if value, ok := input["new_string"].(string); ok {
		return value
	}
	edits, _ := input["edits"].([]any)
	var joined textbuf.Buffer
	joined.Reset()
	for _, raw := range edits {
		edit, _ := raw.(map[string]any)
		value, _ := edit["new_string"].(string)
		if joined.Len() != 0 {
			joined.Byte('\n')
		}
		joined.Str(value)
	}
	return joined.String()
}

func oneOf(value string, choices ...string) bool {
	return slices.Contains(choices, value)
}

// anyPrefix reports whether value starts with one of the prefixes. It names
// the membership test so a caller states the invariant positively instead of
// negating a chain of HasPrefix calls.
func anyPrefix(value string, prefixes ...string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(value, prefix) {
			return true
		}
	}
	return false
}

// anyContains reports whether value holds one of the parts. It names the
// membership test for the same reason anyPrefix does.
func anyContains(value string, parts ...string) bool {
	for _, part := range parts {
		if strings.Contains(value, part) {
			return true
		}
	}
	return false
}

// isAdHocScratch reports whether path is an unowned file directly under the
// checkout tmp directory. Both Bash and edit hooks call this one definition.
func isAdHocScratch(path, root string) bool {
	given := path
	if !filepath.IsAbs(given) {
		given = filepath.Join(root, given)
	}
	tmpRoot, err := filepath.EvalSymlinks(filepath.Join(root, "tmp"))
	if err != nil {
		tmpRoot = filepath.Clean(filepath.Join(root, "tmp"))
	}
	resolved, err := filepath.EvalSymlinks(given)
	if err != nil {
		parent, parentErr := filepath.EvalSymlinks(filepath.Dir(given))
		if parentErr == nil {
			resolved = filepath.Join(parent, filepath.Base(given))
		} else {
			resolved = filepath.Clean(given)
		}
	}
	if filepath.Dir(resolved) != tmpRoot {
		return false
	}
	name := strings.TrimPrefix(filepath.Base(given), ".")
	for _, prefix := range []string{"ze-verify", "commit-", "delete-", "mutation", "test-timings"} {
		if strings.HasPrefix(name, prefix) {
			return false
		}
	}
	return true
}
