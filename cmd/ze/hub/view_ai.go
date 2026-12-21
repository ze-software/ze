//go:build ze_ssh || ze_web

// Design: docs/architecture/ai-assistant.md -- hub AI session factory and compact tool bridge
// Related: view_factory.go -- shared registered live-view factory injection
// Related: session_factory.go -- passes validated SSH AIForwardMeta and DialAI

package hub

import (
	"context"
	"encoding/json"
	"net"
	"strings"

	"github.com/ze-software/ze/internal/component/ai"
	"github.com/ze-software/ze/internal/component/aihelp"
	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// maxAIPipeStages bounds pipe-stage inspection on ze_execute commands.
	maxAIPipeStages = 16
	pipeOpLog       = "log"
)

type aiSessionContext struct {
	Enabled  bool
	Provider string
	Model    string
	DialAI   func(ctx context.Context, network, addr string) (net.Conn, error)
}

type hubAIToolBridge struct {
	executor  func(string) (*plugin.RenderedResponse, error)
	candidate cli.AICandidateOps
}

func (b *hubAIToolBridge) Reference(_ context.Context, query string) (string, error) {
	ref, err := aihelp.Build()
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(ref)
	if err != nil {
		return "", err
	}
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return string(raw), nil
	}
	var sections map[string]json.RawMessage
	if err := json.Unmarshal(raw, &sections); err != nil {
		return "", err
	}
	matched := make(map[string]json.RawMessage, len(sections))
	for key, val := range sections {
		if strings.Contains(strings.ToLower(key), needle) || strings.Contains(strings.ToLower(string(val)), needle) {
			matched[key] = val
		}
	}
	filtered, err := json.Marshal(matched)
	if err != nil {
		return "", err
	}
	return string(filtered), nil
}

func (b *hubAIToolBridge) ShowSkill(_ context.Context, name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if strings.ContainsAny(trimmed, "\r\n\x00|") {
		return "", opererr.New(
			"show_skill rejected skill name",
			"skill name must not contain control characters or pipe operators",
			"pass one skill name such as 'ze', 'ze-config', 'ze-diagnostics', 'ze-commands', or 'ze-agent', or leave empty to list skills",
		)
	}
	cmd := "show skills"
	if trimmed != "" {
		var tb textbuf.Buffer
		cmd = tb.Str("show skill | limit name ").Str(trimmed).String()
	}
	return runAIExecutorCommand(b.executor, cmd)
}

func (b *hubAIToolBridge) Execute(ctx context.Context, cmdline string) (string, error) {
	trimmed := strings.TrimSpace(cmdline)
	if trimmed == "" {
		return "", opererr.New(
			"ze_execute command is empty",
			"a non-empty operational command is required",
			"pass an operational command such as 'show bgp'",
		)
	}
	if strings.ContainsAny(trimmed, "\r\n\x00") {
		return "", opererr.New(
			"ze_execute rejected command",
			"command contains a control character",
			"pass one single-line operational command",
		)
	}
	class, err := classifyAIExecuteCommand(trimmed)
	if err != nil {
		return "", err
	}
	if class == aiExecuteConfirmAction {
		if b.candidate.ConfirmAction == nil {
			var problem textbuf.Buffer
			return "", opererr.New(
				problem.Str("ze_execute refused action command ").Quoted(trimmed).String(),
				"operational action commands require interactive operator confirmation",
				"run this command inside an interactive ze cli SSH session with confirmation enabled, or run it manually",
			)
		}
		approved, confirmErr := b.candidate.ConfirmAction(ctx, trimmed)
		if confirmErr != nil {
			return "", confirmErr
		}
		if !approved {
			var problem textbuf.Buffer
			return "", opererr.New(
				problem.Str("operator denied execution of ").Quoted(trimmed).String(),
				"the operator declined the interactive confirmation prompt",
				"propose an alternative or ask the operator before retrying",
			)
		}
	}
	return runAIExecutorCommand(b.executor, trimmed)
}

func (b *hubAIToolBridge) CandidateSet(ctx context.Context, stmt string) (string, error) {
	if b.candidate.Set == nil {
		return "", unavailableCandidateOpError("candidate_set")
	}
	return b.candidate.Set(ctx, stmt)
}

func (b *hubAIToolBridge) CandidateDelete(ctx context.Context, stmt string) (string, error) {
	if b.candidate.Delete == nil {
		return "", unavailableCandidateOpError("candidate_delete")
	}
	return b.candidate.Delete(ctx, stmt)
}

func (b *hubAIToolBridge) CandidateDiff(ctx context.Context) (string, error) {
	if b.candidate.Diff == nil {
		return "", unavailableCandidateOpError("candidate_diff")
	}
	return b.candidate.Diff(ctx)
}

func (b *hubAIToolBridge) CandidateValidate(ctx context.Context) (string, error) {
	if b.candidate.Validate == nil {
		return "", unavailableCandidateOpError("candidate_validate")
	}
	return b.candidate.Validate(ctx)
}

type aiExecuteClass uint8

const (
	aiExecuteUnspecified aiExecuteClass = iota
	aiExecuteReadOnly
	aiExecuteConfirmAction
)

// classifyAIExecuteCommand classifies a ze_execute command using Ze's
// canonical verb and pipe registries:
//   - finite read verbs (show, resolve) run directly;
//   - eligible RoleAction verbs (clear, request, create, send, update, cache,
//     debug) require interactive [y/N] operator confirmation;
//   - commit, request commit, request data config commit, request ai, config
//     mutations (set, delete), continuous monitor, unknown verbs, LocalOnly
//     pipes (such as | save), and | log are unconditionally refused.
func classifyAIExecuteCommand(cmdline string) (aiExecuteClass, error) {
	words, err := cli.ParseCommandWords(cmdline)
	if err != nil {
		return aiExecuteUnspecified, err
	}
	base, rest := words.SplitPipe()
	baseTokens := base.Tokens()
	if len(baseTokens) == 0 {
		return aiExecuteUnspecified, opererr.New(
			"ze_execute command is empty",
			"a non-empty operational command is required",
			"pass a read-only query such as 'show bgp' or propose an action command for confirmation",
		)
	}
	if err := checkAIPipeStages(cmdline, words, rest); err != nil {
		return aiExecuteUnspecified, err
	}
	verb := strings.ToLower(baseTokens[0])
	if isPermanentlyRefusedAIBase(baseTokens, verb) {
		var problem textbuf.Buffer
		return aiExecuteUnspecified, opererr.New(
			problem.Str("ze_execute refused command ").Quoted(cmdline).String(),
			"commit, recursive request ai, config mutations (set, delete), continuous monitor, and unknown verbs are never executed via ze_execute",
			"use candidate_set/candidate_delete to stage config edits; the human operator reviews show config diff and runs commit",
		)
	}
	if command.IsReadOnlyVerb(verb) {
		return aiExecuteReadOnly, nil
	}
	return aiExecuteConfirmAction, nil
}

func isPermanentlyRefusedAIBase(baseTokens []string, verb string) bool {
	if !command.IsVerb(verb) {
		return true
	}
	if verb == command.VerbMonitor {
		return true
	}
	if verb == command.VerbCommit {
		return true
	}
	if command.Verbs[verb] == command.RoleMutation {
		return true
	}
	normalized := strings.ToLower(strings.Join(baseTokens, " "))
	if hasCommandPrefix(normalized, "request ai") {
		return true
	}
	if hasCommandPrefix(normalized, "request commit") {
		return true
	}
	return hasCommandPrefix(normalized, "request data config commit")
}

func hasCommandPrefix(normalized, prefix string) bool {
	return normalized == prefix || strings.HasPrefix(normalized, prefix+" ")
}

func checkAIPipeStages(cmdline string, fullWords, rest cli.CommandWords) error {
	if fullWords.FirstPipe() < 0 {
		return nil
	}
	localOnlyOps := localOnlyPipeOperators()
	stageCount := 0
	current := rest
	for {
		stageCount++
		if stageCount > maxAIPipeStages {
			var problem textbuf.Buffer
			return opererr.New(
				problem.Str("ze_execute refused command ").Quoted(cmdline).String(),
				"the command exceeds the maximum allowed pipe stages",
				"simplify the read-only query to at most 16 pipe stages",
			)
		}
		stage, next := current.SplitPipe()
		stageTokens := stage.Tokens()
		if len(stageTokens) == 0 {
			var problem textbuf.Buffer
			return opererr.New(
				problem.Str("ze_execute refused command ").Quoted(cmdline).String(),
				"the command contains an empty pipe stage",
				"remove the empty pipe stage and pass a valid read-only query",
			)
		}
		opName := strings.ToLower(stageTokens[0])
		if localOnlyOps[opName] {
			var problem, why textbuf.Buffer
			return opererr.New(
				problem.Str("ze_execute refused pipe operator ").Quoted(opName).String(),
				why.Str("pipe operator ").Quoted(opName).Str(" has local side effects and is not permitted in ze_execute").String(),
				"remove '| "+opName+"' and run a pure read-only query",
			)
		}
		if opName == pipeOpLog {
			var problem textbuf.Buffer
			return opererr.New(
				problem.Str("ze_execute refused pipe operator ").Quoted(opName).String(),
				"continuous streaming pipe operator 'log' is not permitted in ze_execute",
				"remove '| log' and run a finite read-only query",
			)
		}
		if current.FirstPipe() < 0 {
			return nil
		}
		current = next
	}
}

func localOnlyPipeOperators() map[string]bool {
	catalog := command.PipeOperatorCatalog()
	out := make(map[string]bool, len(catalog))
	for _, op := range catalog {
		if op.LocalOnly {
			out[strings.ToLower(op.Name)] = true
		}
	}
	return out
}

func runAIExecutorCommand(executor func(string) (*plugin.RenderedResponse, error), cmdline string) (string, error) {
	if executor == nil {
		return "", opererr.New(
			"AI command execution is unavailable in this session",
			"no authenticated command executor is attached to this session",
			"reconnect interactively with 'ze cli --remote <host:port>' and retry",
		)
	}
	rendered, err := executor(cmdline)
	if rendered != nil {
		defer rendered.TransportComplete()
	}
	if err == nil {
		err = flattenRecordRows(rendered)
	}
	if rendered != nil {
		return rendered.Output, err
	}
	return "", err
}

func unavailableCandidateOpError(name string) *opererr.Error {
	return opererr.New(
		name+" is unavailable in this session",
		"the CLI model did not attach a candidate editor callback",
		"enter configuration mode with 'configure' and retry 'request ai <prompt>'",
	)
}

func aiFactoryForSession(executor func(string) (*plugin.RenderedResponse, error), aiSess *aiSessionContext) cli.AIFactory {
	return func(ctx context.Context, prompt string, candidate cli.AICandidateOps, emit func(cli.AIEvent)) error {
		runner := ai.RegisteredRunner()
		if runner == nil {
			return ai.AbsentFeatureError()
		}
		if aiSess == nil {
			return ai.InteractiveRequiredError()
		}
		if !aiSess.Enabled {
			return ai.InteractiveRequiredError()
		}
		if aiSess.DialAI == nil {
			return ai.InteractiveRequiredError()
		}
		bridge := &hubAIToolBridge{
			executor:  executor,
			candidate: candidate,
		}
		adaptEmit := func(ev ai.Event) {
			if emit == nil {
				return
			}
			emit(cli.AIEvent{
				Kind:     adaptAIEventKind(ev.Kind),
				Text:     ev.Text,
				ToolName: ev.ToolName,
				Err:      ev.Err,
			})
		}
		return runner.Run(ctx, ai.Request{
			Prompt:      prompt,
			Provider:    aiSess.Provider,
			Model:       aiSess.Model,
			DialContext: aiSess.DialAI,
			Tools:       bridge,
		}, adaptEmit)
	}
}

func adaptAIEventKind(kind ai.EventKind) cli.AIEventKind {
	switch kind {
	case ai.EventUnspecified:
		return cli.AIEventUnspecified
	case ai.EventTextDelta:
		return cli.AIEventTextDelta
	case ai.EventToolStart:
		return cli.AIEventToolStart
	case ai.EventToolResult:
		return cli.AIEventToolResult
	case ai.EventError:
		return cli.AIEventError
	case ai.EventDone:
		return cli.AIEventDone
	default:
		// Open event set from a runner; map unknown values to Unspecified.
		return cli.AIEventUnspecified
	}
}
