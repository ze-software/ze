// Design: docs/architecture/ai-assistant.md -- streaming request ai view and Bubble Tea candidate marshaling
// Related: register_view_ai.go -- CLI-local AI types and ViewKeyAI registration
// Related: model_commands.go -- dispatchQueue worker lifecycle joined by Model.Close

package cli

import (
	"context"
	"strings"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	aiPollInterval    = 25 * time.Millisecond
	aiEventBuffer     = 64
	aiCandidateBuffer = 1
	aiConfirmBuffer   = 1
	aiStatusThinking  = "AI thinking (Ctrl+C to cancel)"
	aiStatusConfirm   = "Confirm AI command: y to run, n/Esc/Enter to deny, Ctrl+C to cancel"
)

type aiPollMsg struct{}

func (aiPollMsg) isViewMsg() {}

type aiCandidateOp uint8

const (
	aiCandidateOpUnspecified aiCandidateOp = iota
	aiCandidateOpSet
	aiCandidateOpDelete
	aiCandidateOpDiff
	aiCandidateOpValidate
)

type aiCandidateReply struct {
	output string
	err    error
}

type aiCandidateReq struct {
	op    aiCandidateOp
	stmt  string
	reply chan aiCandidateReply
}

type aiConfirmReq struct {
	cmdline string
	reply   chan bool
}

// aiView owns one active request ai turn, its bounded transcript buffer, and
// the channels connecting the background AI worker to Bubble Tea's Update loop.
// NOT safe for concurrent use: only the Update loop reads or mutates fields
// other than canceled (atomic) and cancel (context.CancelFunc).
type aiView struct {
	viewAccounting
	cancel         context.CancelFunc
	eventCh        <-chan AIEvent
	candCh         <-chan aiCandidateReq
	confirmCh      <-chan aiConfirmReq
	pendingConfirm *aiConfirmReq
	doneCh         <-chan error
	transcript     outputBuffer
	canceled       atomic.Bool
	turnErr        error
}

func (m *Model) startAIView(input string) tea.Cmd {
	prompt := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(input), commandRequestAI))
	if prompt == "" {
		m.setError(opererr.New(
			"request ai prompt is empty",
			"a non-empty prompt is required to start an AI turn",
			"run 'request ai prompt <text>' with a question or configuration request",
		))
		return nil
	}

	factory, err := m.aiFactory()
	// refuse-by-default: guards openTypedView -- the refusal is shown by setError; a nil tea.Cmd asks Bubble Tea for no follow-up, it is not an answer.
	if err != nil {
		m.setError(err)
		return nil
	}

	turnCtx, cancel := context.WithCancel(m.dispatch.ctx)
	eventCh := make(chan AIEvent, aiEventBuffer)
	candCh := make(chan aiCandidateReq, aiCandidateBuffer)
	confirmCh := make(chan aiConfirmReq, aiConfirmBuffer)
	doneCh := make(chan error, 1)

	candOps := AICandidateOps{
		Set: func(ctx context.Context, stmt string) (string, error) {
			return sendAICandidateReq(ctx, turnCtx, candCh, aiCandidateOpSet, stmt)
		},
		Delete: func(ctx context.Context, stmt string) (string, error) {
			return sendAICandidateReq(ctx, turnCtx, candCh, aiCandidateOpDelete, stmt)
		},
		Diff: func(ctx context.Context) (string, error) {
			return sendAICandidateReq(ctx, turnCtx, candCh, aiCandidateOpDiff, "")
		},
		Validate: func(ctx context.Context) (string, error) {
			return sendAICandidateReq(ctx, turnCtx, candCh, aiCandidateOpValidate, "")
		},
		ConfirmAction: func(ctx context.Context, cmdline string) (bool, error) {
			return sendAIConfirmReq(ctx, turnCtx, confirmCh, cmdline)
		},
	}

	view := &aiView{
		cancel:    cancel,
		eventCh:   eventCh,
		candCh:    candCh,
		confirmCh: confirmCh,
		doneCh:    doneCh,
	}
	var hdr textbuf.Buffer
	view.transcript.WriteString(hdr.Str("AI: ").Str(prompt).Byte('\n').String())

	// Register worker before launching so dispatchQueue.end (called by
	// Model.Close) never races with WaitGroup.Add or drops the editor early.
	m.dispatch.addWorker()
	go runAIWorker(turnCtx, m.dispatch, factory, prompt, candOps, eventCh, doneCh)

	m.activeView = view
	m.setViewportText(view.transcript.String())
	m.statusMessage = aiStatusThinking
	return m.tick(aiPollInterval, aiPollMsg{})
}

func runAIWorker(
	ctx context.Context,
	dispatch *dispatchQueue,
	factory AIFactory,
	prompt string,
	candidate AICandidateOps,
	eventCh chan<- AIEvent,
	doneCh chan<- error,
) {
	// Deferred LIFO order ensures doneCh is closed before eventCh, so an
	// observer seeing eventCh closed always reads the final error from doneCh.
	defer dispatch.doneWorker()
	defer close(eventCh)
	defer close(doneCh)

	emit := func(ev AIEvent) {
		select {
		case eventCh <- ev:
		case <-ctx.Done():
		}
	}
	if err := factory(ctx, prompt, candidate, emit); err != nil {
		doneCh <- err
	}
}

func sendAICandidateReq(
	callCtx context.Context,
	turnCtx context.Context,
	candCh chan<- aiCandidateReq,
	op aiCandidateOp,
	stmt string,
) (string, error) {
	req := aiCandidateReq{
		op:    op,
		stmt:  stmt,
		reply: make(chan aiCandidateReply, 1),
	}
	select {
	case candCh <- req:
	case <-turnCtx.Done():
		return "", turnCtx.Err()
	case <-callCtx.Done():
		return "", callCtx.Err()
	}
	select {
	case reply := <-req.reply:
		return reply.output, reply.err
	case <-turnCtx.Done():
		return "", turnCtx.Err()
	case <-callCtx.Done():
		return "", callCtx.Err()
	}
}

func sendAIConfirmReq(
	callCtx context.Context,
	turnCtx context.Context,
	confirmCh chan<- aiConfirmReq,
	cmdline string,
) (bool, error) {
	req := aiConfirmReq{
		cmdline: cmdline,
		reply:   make(chan bool, 1),
	}
	select {
	case confirmCh <- req:
	case <-turnCtx.Done():
		return false, turnCtx.Err()
	case <-callCtx.Done():
		return false, callCtx.Err()
	}
	select {
	case approved := <-req.reply:
		return approved, nil
	case <-turnCtx.Done():
		return false, turnCtx.Err()
	case <-callCtx.Done():
		return false, callCtx.Err()
	}
}

func (v *aiView) update(m *Model, msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(aiPollMsg); !ok {
		return *m, nil
	}

	dirty := false
	// Drain candidate operations first so editor mutations never wait behind
	// streaming text bursts.
	for range liveViewDrainBatchMax {
		select {
		case req := <-v.candCh:
			out, err := m.handleAICandidateReq(req)
			req.reply <- aiCandidateReply{output: out, err: err}
			dirty = true
		default:
			goto drainEvents
		}
	}

drainEvents:
	closed := false
	for range liveViewDrainBatchMax {
		select {
		case ev, ok := <-v.eventCh:
			if !ok {
				closed = true
				goto drained
			}
			if v.applyEvent(ev) {
				dirty = true
			}
		default:
			goto drained
		}
	}

drained:
	if v.pendingConfirm == nil {
		select {
		case req := <-v.confirmCh:
			reqCopy := req
			v.pendingConfirm = &reqCopy
			var confirmBuf textbuf.Buffer
			v.transcript.WriteString(confirmBuf.Str("\n[confirm] Allow AI to run: ").Str(redact.Command(reqCopy.cmdline)).Str(" [y/N]? ").String())
			m.statusMessage = aiStatusConfirm
			dirty = true
		default:
		}
	}

	if !closed {
		if dirty {
			m.setViewportText(v.transcript.String())
		}
		return *m, m.tick(aiPollInterval, aiPollMsg{})
	}

	runErr := v.turnErr
	select {
	case err, ok := <-v.doneCh:
		if ok && err != nil {
			runErr = err
		}
	default:
	}

	canceled := v.canceled.Load()
	if canceled {
		v.transcript.WriteString("\n[canceled]\n")
	}

	if m.editor != nil {
		diff := m.editor.Diff()
		if strings.TrimSpace(diff) != "" {
			var diffBlock textbuf.Buffer
			diffBlock.Str("\n--- show config diff (uncommitted) ---\n").
				Str(strings.TrimRight(diff, "\n")).
				Str("\nReview the diff above and run 'commit' or 'commit confirmed' to apply.\n")
			v.transcript.WriteString(diffBlock.String())
		}
	}

	m.setViewportText(v.transcript.String())
	switch {
	case canceled:
		m.statusMessage = "AI turn canceled"
	case runErr != nil:
		m.setError(runErr)
	default:
		m.statusMessage = "AI turn finished"
	}

	if v.cancel != nil {
		v.cancel()
	}
	v.pendingConfirm = nil
	v.closeAccounting()
	m.activeView = nil
	return *m, nil
}

func (v *aiView) applyEvent(ev AIEvent) bool {
	switch ev.Kind {
	case AIEventUnspecified, AIEventToolResult, AIEventDone:
		return false
	case AIEventTextDelta:
		if ev.Text == "" {
			return false
		}
		v.transcript.WriteString(ev.Text)
		return true
	case AIEventToolStart:
		var tb textbuf.Buffer
		v.transcript.WriteString(tb.Str("\n[tool: ").Str(ev.ToolName).Str("]\n").String())
		return true
	case AIEventError:
		if ev.Err != nil && v.turnErr == nil {
			v.turnErr = ev.Err
		}
		return false
	default:
		// Open event set; ignore unknown future kinds without panicking.
		return false
	}
}

func (v *aiView) render(_ *Model) string {
	return ""
}

func (v *aiView) key(m *Model, keyStr string) bool {
	if keyStr == keyCtrlC {
		v.canceled.Store(true)
		v.pendingConfirm = nil
		if v.cancel != nil {
			v.cancel()
		}
		return true
	}
	if v.pendingConfirm == nil {
		return false
	}
	switch keyStr {
	case "y", "Y":
		v.pendingConfirm.reply <- true
		v.pendingConfirm = nil
		v.transcript.WriteString("yes\n")
		m.setViewportText(v.transcript.String())
		m.statusMessage = aiStatusThinking
		return true
	case "n", "N", keyEsc, keyEnter:
		v.pendingConfirm.reply <- false
		v.pendingConfirm = nil
		v.transcript.WriteString("no (denied)\n")
		m.setViewportText(v.transcript.String())
		m.statusMessage = aiStatusThinking
		return true
	default:
		// Absorb unrelated keys while an action confirmation is pending.
		return true
	}
}

func (v *aiView) problem(_ *Model) string {
	return ""
}

func (v *aiView) release() {
	if v.cancel != nil {
		v.cancel()
	}
}

func (m *Model) handleAICandidateReq(req aiCandidateReq) (string, error) {
	switch req.op {
	case aiCandidateOpSet:
		return m.applyAICandidateMutation(cmdSet, req.stmt)
	case aiCandidateOpDelete:
		return m.applyAICandidateMutation(cmdDelete, req.stmt)
	case aiCandidateOpDiff:
		if m.editor == nil {
			return "", noCandidateEditorError()
		}
		diff := m.editor.Diff()
		if strings.TrimSpace(diff) == "" {
			return "(no pending changes)", nil
		}
		return diff, nil
	case aiCandidateOpValidate:
		if m.editor == nil {
			return "", noCandidateEditorError()
		}
		m.runValidation()
		if len(m.validationErrors) == 0 {
			return "configuration valid", nil
		}
		return formatValidationErrors(m.validationErrors), nil
	case aiCandidateOpUnspecified:
		return "", opererr.New(
			"invalid AI candidate operation",
			"the AI worker submitted an unspecified candidate editor request",
			"reconnect with 'ze cli --remote <host:port>' and retry 'request ai prompt <text>'",
		)
	default:
		panic("BUG: cli: unknown aiCandidateOp")
	}
}

func (m *Model) applyAICandidateMutation(verb, stmt string) (string, error) {
	if m.editor == nil {
		return "", noCandidateEditorError()
	}
	trimmed := strings.TrimSpace(stmt)
	if trimmed == "" {
		return "", candidateStmtError(verb, "statement is empty")
	}
	if strings.ContainsAny(trimmed, "\r\n\x00") {
		return "", candidateStmtError(verb, "statement contains a control character")
	}

	rawWords, err := ParseCommandWords(trimmed)
	if err != nil {
		return "", err
	}
	if rawWords.FirstPipe() >= 0 {
		return "", candidateStmtError(verb, "pipe operators are not allowed in candidate mutations")
	}
	rawTokens := rawWords.Tokens()
	if len(rawTokens) == 0 {
		return "", candidateStmtError(verb, "statement is empty")
	}
	if rawTokens[0] != verb && isDisallowedCandidateVerb(rawTokens[0]) {
		var why textbuf.Buffer
		return "", candidateStmtError(verb, why.Str("refused non-").Str(verb).Str(" command ").Quoted(rawTokens[0]).String())
	}

	line := trimmed
	if rawTokens[0] != verb {
		var lineBuf textbuf.Buffer
		line = lineBuf.Str(verb).Byte(' ').Str(trimmed).String()
	}
	words, err := ParseCommandWords(line)
	if err != nil {
		return "", err
	}
	tokens := words.Tokens()
	if words.FirstPipe() >= 0 {
		return "", candidateStmtError(verb, "pipe operators are not allowed in candidate mutations")
	}
	if len(tokens) < 2 {
		return "", candidateStmtError(verb, "expected a "+verb+" statement with a path")
	}
	if tokens[0] != verb {
		return "", candidateStmtError(verb, "expected a "+verb+" statement with a path")
	}

	res, err := m.dispatchCommandWords(words)
	if err != nil {
		return "", err
	}
	m.applyResult(res)

	masked := m.editor.DisplayCommandAtPath(line, m.contextPath)
	if len(m.validationErrors) == 0 {
		return masked, nil
	}
	var out textbuf.Buffer
	return out.Str(masked).Str("\nvalidation errors:\n").Str(formatValidationErrors(m.validationErrors)).String(), nil
}

func isDisallowedCandidateVerb(word string) bool {
	switch word {
	case cmdCommit, cmdDelete, cmdSet, cmdRollback, cmdDiscard, cmdSave, cmdLoad,
		cmdExit, cmdQuit, cmdHelp, "?", cmdTop, cmdUp, cmdEdit, cmdShow, cmdOption,
		cmdResume, cmdRename, cmdCopy, cmdInsert, cmdActivate, cmdDeactivate,
		cmdRun, "request":
		return true
	default:
		return false
	}
}

func noCandidateEditorError() *opererr.Error {
	return opererr.New(
		"no candidate editor is active in this session",
		"candidate configuration tools require an interactive configuration editor session",
		"enter configuration mode with 'configure' or reconnect with an account permitted to edit configuration",
	)
}

func candidateStmtError(verb, why string) *opererr.Error {
	var problem textbuf.Buffer
	return opererr.New(
		problem.Str("candidate_").Str(verb).Str(" rejected statement").String(),
		why,
		"pass one configuration "+verb+" statement without leading '"+verb+"' (never commit)",
	)
}

func formatValidationErrors(errs []ConfigValidationError) string {
	var out textbuf.Buffer
	for i, issue := range errs {
		if i > 0 {
			out.Byte('\n')
		}
		if issue.Line > 0 {
			out.Str("line ").Int(int64(issue.Line)).Str(": ")
		}
		out.Str(issue.Message)
	}
	return out.String()
}
