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
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// maxAIPipeStages bounds pipe-stage inspection on ze_execute commands.
	maxAIPipeStages = 16
	pipeOpLog       = "log"
)

type aiSessionContext struct {
	Enabled         bool
	Provider        string
	Model           string
	DialAI          func(ctx context.Context, network, addr string) (net.Conn, error)
	Username        string
	RemoteAddr      string
	Authorizer      plugin.Authorizer
	Recorder        audit.Recorder
	RefusalReporter plugin.RefusedLineReporter
}

type hubAIToolBridge struct {
	executor  func(string) (*plugin.RenderedResponse, error)
	candidate cli.AICandidateOps
	aiSess    *aiSessionContext
}

func (b *hubAIToolBridge) Reference(_ context.Context, query string) (string, error) {
	ref, err := aihelp.Build()
	if err != nil {
		b.recordTool("ze_reference", query, audit.OutcomeError)
		return "", err
	}
	raw, err := json.Marshal(ref)
	if err != nil {
		b.recordTool("ze_reference", query, audit.OutcomeError)
		return "", err
	}
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		b.recordTool("ze_reference", query, audit.OutcomeSuccess)
		return string(raw), nil
	}
	var sections map[string]json.RawMessage
	if err := json.Unmarshal(raw, &sections); err != nil {
		b.recordTool("ze_reference", query, audit.OutcomeError)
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
		b.recordTool("ze_reference", query, audit.OutcomeError)
		return "", err
	}
	b.recordTool("ze_reference", query, audit.OutcomeSuccess)
	return string(filtered), nil
}

func (b *hubAIToolBridge) ShowSkill(_ context.Context, name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if strings.ContainsAny(trimmed, "\r\n\x00|") {
		b.recordTool("show_skill", trimmed, audit.OutcomeDenied)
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
	out, err := runAIExecutorCommand(b.executor, cmd)
	b.recordTool("show_skill", cmd, aiAuditOutcome(err))
	return out, err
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
		b.recordTool("ze_execute", trimmed, audit.OutcomeDenied)
		return "", opererr.New(
			"ze_execute rejected command",
			"command contains a control character",
			"pass one single-line operational command",
		)
	}
	class, kind, err := classifyAIExecuteCommand(trimmed)
	if err != nil {
		b.reportRefusal(ctx, trimmed, kind)
		b.recordTool("ze_execute", trimmed, audit.OutcomeDenied)
		return "", err
	}
	if class == aiExecuteConfirmAction {
		if b.candidate.ConfirmAction == nil {
			b.reportRefusal(ctx, trimmed, plugin.RefusalKindUnavailable)
			b.recordTool("ze_execute", trimmed, audit.OutcomeDenied)
			var problem textbuf.Buffer
			return "", opererr.New(
				problem.Str("ze_execute refused action command ").Quoted(trimmed).String(),
				"operational action commands require interactive operator confirmation",
				"run this command inside an interactive ze cli SSH session with confirmation enabled, or run it manually",
			)
		}
		approved, confirmErr := b.candidate.ConfirmAction(ctx, trimmed)
		if confirmErr != nil {
			b.recordTool("ze_execute", trimmed, audit.OutcomeError)
			return "", confirmErr
		}
		if !approved {
			b.recordTool("ze_execute", trimmed, audit.OutcomeDenied)
			var problem textbuf.Buffer
			return "", opererr.New(
				problem.Str("operator denied execution of ").Quoted(trimmed).String(),
				"the operator declined the interactive confirmation prompt",
				"propose an alternative or ask the operator before retrying",
			)
		}
	}
	if b.executor == nil {
		b.reportRefusal(ctx, trimmed, plugin.RefusalKindUnavailable)
	}
	out, err := runAIExecutorCommand(b.executor, trimmed)
	b.recordTool("ze_execute", trimmed, aiAuditOutcome(err))
	return out, err
}

func (b *hubAIToolBridge) CandidateSet(ctx context.Context, stmt string) (string, error) {
	if b.candidate.Set == nil {
		b.recordTool("candidate_set", "config set "+stmt, audit.OutcomeError)
		return "", unavailableCandidateOpError("candidate_set")
	}
	if err := b.authorizeCandidateMutation("config set", stmt); err != nil {
		b.recordTool("candidate_set", "config set "+stmt, audit.OutcomeDenied)
		return "", err
	}
	out, err := b.candidate.Set(ctx, stmt)
	b.recordTool("candidate_set", "config set "+stmt, aiAuditOutcome(err))
	return out, err
}

func (b *hubAIToolBridge) CandidateDelete(ctx context.Context, stmt string) (string, error) {
	if b.candidate.Delete == nil {
		b.recordTool("candidate_delete", "config delete "+stmt, audit.OutcomeError)
		return "", unavailableCandidateOpError("candidate_delete")
	}
	if err := b.authorizeCandidateMutation("config delete", stmt); err != nil {
		b.recordTool("candidate_delete", "config delete "+stmt, audit.OutcomeDenied)
		return "", err
	}
	out, err := b.candidate.Delete(ctx, stmt)
	b.recordTool("candidate_delete", "config delete "+stmt, aiAuditOutcome(err))
	return out, err
}

func (b *hubAIToolBridge) CandidateDiff(ctx context.Context) (string, error) {
	if b.candidate.Diff == nil {
		b.recordTool("candidate_diff", "", audit.OutcomeError)
		return "", unavailableCandidateOpError("candidate_diff")
	}
	out, err := b.candidate.Diff(ctx)
	b.recordTool("candidate_diff", "", aiAuditOutcome(err))
	return out, err
}

func (b *hubAIToolBridge) CandidateValidate(ctx context.Context) (string, error) {
	if b.candidate.Validate == nil {
		b.recordTool("candidate_validate", "", audit.OutcomeError)
		return "", unavailableCandidateOpError("candidate_validate")
	}
	out, err := b.candidate.Validate(ctx)
	b.recordTool("candidate_validate", "", aiAuditOutcome(err))
	return out, err
}

func (b *hubAIToolBridge) authorizeCandidateMutation(prefix, stmt string) error {
	trimmed := strings.TrimSpace(stmt)
	cmd := prefix
	if trimmed != "" {
		cmd = prefix + " " + trimmed
	}
	if allowed, denyingProfile := authorizeAIAction(b.aiSess, cmd, false); !allowed {
		return aiAuthorizationDeniedError(prefix, denyingProfile)
	}
	return nil
}

func (b *hubAIToolBridge) recordTool(tool, rawDetail, outcome string) {
	if b.aiSess == nil {
		return
	}
	if b.aiSess.Recorder == nil {
		return
	}
	// DisplayCommand masks a line that is a config statement, and masks it closed
	// when its path resolves to nothing. DisplayText then masks a statement inside
	// a line that starts with another command.
	detail := config.DisplayText(config.DisplayCommand(strings.TrimSpace(rawDetail)))
	_ = audit.RecordAIToolCall( //nolint:errcheck // best-effort audit recording never blocks tool response
		b.aiSess.Recorder,
		b.aiSess.Username,
		b.aiSess.RemoteAddr,
		audit.SSH,
		outcome,
		audit.FormatAIToolDetail(tool, detail),
	)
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
func (b *hubAIToolBridge) reportRefusal(ctx context.Context, line string, kind plugin.RefusalKind) {
	if b == nil {
		return
	}
	if b.aiSess == nil {
		return
	}
	if b.aiSess.RefusalReporter == nil {
		return
	}
	b.aiSess.RefusalReporter(ctx, plugin.CallerIdentity{
		Username:   b.aiSess.Username,
		RemoteAddr: b.aiSess.RemoteAddr,
		Surface:    audit.SSH,
	}, line, kind)
}

func classifyAIExecuteCommand(cmdline string) (aiExecuteClass, plugin.RefusalKind, error) {
	words, err := cli.ParseCommandWords(cmdline)
	if err != nil {
		return aiExecuteUnspecified, plugin.RefusalKindLine, err
	}
	base, rest := words.SplitPipe()
	// The class is the bare command's, so a command that is never executed is
	// refused in the instance form too.
	baseTokens, _ := command.SplitInstance(base.Tokens())
	if len(baseTokens) == 0 {
		return aiExecuteUnspecified, plugin.RefusalKindLine, opererr.New(
			"ze_execute command is empty",
			"a non-empty operational command is required",
			"pass a read-only query such as 'show bgp' or propose an action command for confirmation",
		)
	}
	if err := checkAIPipeStages(cmdline, words, rest); err != nil {
		return aiExecuteUnspecified, plugin.RefusalKindLine, err
	}
	verb := strings.ToLower(baseTokens[0])
	if isPermanentlyRefusedAIBase(baseTokens, verb) {
		var problem textbuf.Buffer
		return aiExecuteUnspecified, plugin.RefusalKindEndpoint, opererr.New(
			problem.Str("ze_execute refused command ").Quoted(cmdline).String(),
			"commit, recursive request ai, config mutations (set, delete), continuous monitor, and unknown verbs are never executed via ze_execute",
			"use candidate_set/candidate_delete to stage config edits; the human operator reviews show config diff and runs commit",
		)
	}
	if command.IsReadOnlyVerb(verb) {
		return aiExecuteReadOnly, plugin.RefusalKindUnspecified, nil
	}
	return aiExecuteConfirmAction, plugin.RefusalKindUnspecified, nil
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
		"enter configuration mode with 'configure' and retry 'request ai prompt <text>'",
	)
}

func aiFactoryForSession(executor func(string) (*plugin.RenderedResponse, error), aiSess *aiSessionContext) cli.AIFactory {
	return func(ctx context.Context, prompt string, candidate cli.AICandidateOps, emit func(cli.AIEvent)) error {
		return runAISessionTurn(ctx, executor, aiSess, "prompt", nil, prompt, candidate, emit)
	}
}

func aiChatFactoryForSession(executor func(string) (*plugin.RenderedResponse, error), aiSess *aiSessionContext) cli.AIChatFactory {
	return func(ctx context.Context, history []cli.AIMessage, prompt string, candidate cli.AICandidateOps, emit func(cli.AIEvent)) error {
		return runAISessionTurn(ctx, executor, aiSess, "chat", adaptAIMessages(history), prompt, candidate, emit)
	}
}

func runAISessionTurn(
	ctx context.Context,
	executor func(string) (*plugin.RenderedResponse, error),
	aiSess *aiSessionContext,
	mode string,
	history []ai.Message,
	prompt string,
	candidate cli.AICandidateOps,
	emit func(cli.AIEvent),
) error {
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

	authzCmd := "request ai prompt"
	if mode == "chat" {
		authzCmd = "request ai chat"
	}
	// Enforce RBAC edit permission BEFORE opening any reverse SSH channel.
	if allowed, denyingProfile := authorizeAIAction(aiSess, authzCmd, false); !allowed {
		recordAITurn(aiSess, mode, audit.OutcomeDenied, "denied "+authzCmd)
		return aiAuthorizationDeniedError(authzCmd, denyingProfile)
	}

	bridge := &hubAIToolBridge{
		executor:  executor,
		candidate: candidate,
		aiSess:    aiSess,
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
	runErr := runner.Run(ctx, ai.Request{
		Prompt:      prompt,
		History:     history,
		Provider:    aiSess.Provider,
		Model:       aiSess.Model,
		DialContext: aiSess.DialAI,
		Tools:       bridge,
	}, adaptEmit)
	recordAITurn(aiSess, mode, aiAuditOutcome(runErr), config.DisplayText(prompt))
	return runErr
}

func authorizeAIAction(aiSess *aiSessionContext, command string, isReadOnly bool) (bool, string) {
	if aiSess == nil {
		return false, ""
	}
	policy := sshSessionPolicy(aiSess.Authorizer)
	if detailed, ok := policy.(authz.DetailAuthorizer); ok {
		return detailed.AuthorizeDetail(aiSess.Username, aiSess.RemoteAddr, command, isReadOnly)
	}
	return policy.Authorize(aiSess.Username, aiSess.RemoteAddr, command, isReadOnly), ""
}

func aiAuthorizationDeniedError(command, denyingProfile string) *opererr.Error {
	var problem, why, fix textbuf.Buffer
	problem.Str("command restricted by access control: ").Str(command)
	if denyingProfile == "" {
		why.Str("no applicable authorization profile resolved for this session")
		fix.Str("ask an administrator to assign an authorization profile whose edit section allows ").Quoted(command)
	} else {
		why.Str("denied by authorization profile ").Quoted(denyingProfile)
		fix.Str("ask an administrator to allow ").Quoted(command).Str(" in the edit section of profile ").Quoted(denyingProfile)
	}
	return opererr.New(problem.String(), why.String(), fix.String())
}

func recordAITurn(aiSess *aiSessionContext, mode, outcome, detail string) {
	if aiSess == nil {
		return
	}
	if aiSess.Recorder == nil {
		return
	}
	_ = audit.RecordAITurn( //nolint:errcheck // best-effort audit recording never blocks turn result
		aiSess.Recorder,
		aiSess.Username,
		aiSess.RemoteAddr,
		audit.SSH,
		outcome,
		audit.FormatAITurnDetail(mode, aiSess.Provider, aiSess.Model, detail),
	)
}

func aiAuditOutcome(err error) string {
	if err != nil {
		return audit.OutcomeError
	}
	return audit.OutcomeSuccess
}

func adaptAIMessages(in []cli.AIMessage) []ai.Message {
	if len(in) == 0 {
		return nil
	}
	out := make([]ai.Message, len(in))
	for i, msg := range in {
		out[i] = ai.Message{
			Role:    ai.Role(msg.Role),
			Content: msg.Content,
		}
	}
	return out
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
