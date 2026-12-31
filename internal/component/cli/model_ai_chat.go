// Design: docs/architecture/ai-assistant.md -- multi-turn request ai chat overlay
// Related: register_view_ai.go -- CLI-local AI chat types and ViewKeyAIChat registration
// Related: model_ai.go -- shared candidate marshaling, action confirmation, and poll constants
// Related: model_commands.go -- dispatchQueue worker lifecycle joined by Model.Close

package cli

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	aiChatHeader          = "AI chat — Enter send, Ctrl+C cancel turn, Esc or empty Ctrl+D exit"
	aiChatStatusReady     = "Ready"
	aiChatStatusCleared   = "Input cleared (Esc or empty Ctrl+D to exit)"
	aiChatStatusCanceled  = "AI turn canceled"
	aiChatStatusClosed    = "AI chat closed"
	aiChatEvictionNotice  = "[notice: oldest chat turn(s) evicted to stay within history limit]\n"
	aiChatDefaultHeight   = 24
	aiChatChromeRows      = 4
	aiChatTopMarginRows   = 1
	aiChatInputPrefix     = "> "
	aiChatCursorIndicator = "_"

	keyBackspace = "backspace"
	keyDelete    = "delete"
	keyLeft      = "left"
	keyRight     = "right"
	keyUp        = "up"
	keyDown      = "down"
	keyHome      = "home"
	keyEnd       = "end"
	keyPgUp      = "pgup"
	keyPgDown    = "pgdown"
	keyCtrlA     = "ctrl+a"
	keyCtrlE     = "ctrl+e"
	keySpace     = "space"
)

type aiChatPollMsg struct{}

func (aiChatPollMsg) isViewMsg() {}

// aiChatHistory stores bounded in-memory multi-turn conversation messages as
// alternating user and assistant pairs. When appending a turn exceeds either
// maxMessages or maxBytes, oldest pairs are evicted until both limits hold or
// only the newly appended pair remains.
// NOT safe for concurrent use: only Bubble Tea's Update loop mutates it.
type aiChatHistory struct {
	maxMessages int
	maxBytes    int
	msgs        []AIMessage
	totalBytes  int
}

func newAIChatHistory(maxMessages, maxBytes int) (*aiChatHistory, error) {
	if maxMessages < MinAIChatMaxMessages {
		return nil, chatHistoryLimitError("chat max messages", maxMessages, MinAIChatMaxMessages, MaxAIChatMaxMessages, "messages")
	}
	if maxMessages > MaxAIChatMaxMessages {
		return nil, chatHistoryLimitError("chat max messages", maxMessages, MinAIChatMaxMessages, MaxAIChatMaxMessages, "messages")
	}
	if maxBytes < MinAIChatMaxBytes {
		return nil, chatHistoryLimitError("chat max bytes", maxBytes, MinAIChatMaxBytes, MaxAIChatMaxBytes, "bytes")
	}
	if maxBytes > MaxAIChatMaxBytes {
		return nil, chatHistoryLimitError("chat max bytes", maxBytes, MinAIChatMaxBytes, MaxAIChatMaxBytes, "bytes")
	}
	return &aiChatHistory{
		maxMessages: maxMessages,
		maxBytes:    maxBytes,
	}, nil
}

func chatHistoryLimitError(field string, value, minVal, maxVal int, unit string) *opererr.Error {
	var what textbuf.Buffer
	what.Str(field).Str(" ").Int(int64(value)).Str(" is out of range")
	var why textbuf.Buffer
	why.Str(field).Str(" must be between ").Int(int64(minVal)).Str(" and ").Int(int64(maxVal)).Str(" ").Str(unit)
	var fix textbuf.Buffer
	fix.Str("choose a value between ").Int(int64(minVal)).Str(" and ").Int(int64(maxVal))
	return opererr.New(what.String(), why.String(), fix.String())
}

// appendTurn records one completed user+assistant pair and evicts oldest pairs
// as needed to stay within maxMessages and maxBytes. It returns true when at
// least one prior pair was evicted. If the new pair alone exceeds maxBytes, all
// prior pairs are evicted and the new pair is retained cleanly.
func (h *aiChatHistory) appendTurn(user, assistant string) bool {
	h.msgs = append(h.msgs,
		AIMessage{Role: AIMessageRoleUser, Content: user},
		AIMessage{Role: AIMessageRoleAssistant, Content: assistant},
	)
	h.totalBytes += len(user) + len(assistant)

	evicted := false
	for len(h.msgs) > 2 {
		if !h.overLimit() {
			break
		}
		h.totalBytes -= len(h.msgs[0].Content) + len(h.msgs[1].Content)
		h.msgs = h.msgs[2:]
		evicted = true
	}
	if evicted {
		// Copy into a tight slice so evicted strings become eligible for GC.
		h.msgs = slices.Clone(h.msgs)
	}
	return evicted
}

func (h *aiChatHistory) overLimit() bool {
	if len(h.msgs) > h.maxMessages {
		return true
	}
	if h.totalBytes > h.maxBytes {
		return true
	}
	return false
}

// messages returns a detached copy of the retained conversation messages.
func (h *aiChatHistory) messages() []AIMessage {
	return slices.Clone(h.msgs)
}

// len returns the number of retained messages.
func (h *aiChatHistory) len() int {
	return len(h.msgs)
}

// bytes returns the total content byte length of the retained messages.
func (h *aiChatHistory) bytes() int {
	return h.totalBytes
}

// aiChatView owns one interactive multi-turn request ai chat overlay, its
// bounded per-session conversation history, scrollable transcript, prompt input
// buffer, and the channels connecting the active turn worker to Bubble Tea's
// Update loop.
// NOT safe for concurrent use: only the Update loop reads or mutates fields
// other than canceled (atomic) and turnCancel (context.CancelFunc).
type aiChatView struct {
	viewAccounting
	factory         AIChatFactory
	history         *aiChatHistory
	transcript      outputBuffer
	endsWithNewline bool
	input           []rune
	cursor          int
	scrollOffset    int
	status          string
	closing         bool

	turnRunning    bool
	turnCancel     context.CancelFunc
	eventCh        <-chan AIEvent
	candCh         <-chan aiCandidateReq
	confirmCh      <-chan aiConfirmReq
	pendingConfirm *aiConfirmReq
	doneCh         <-chan error
	canceled       atomic.Bool
	turnErr        error
	currentPrompt  string
	currentReply   strings.Builder
	replyStarted   bool
}

func (m *Model) startAIChatView(_ string) tea.Cmd {
	factory, err := m.aiChatFactory()
	// refuse-by-default: guards openTypedView -- the refusal is shown by setError; a nil tea.Cmd asks Bubble Tea for no follow-up, it is not an answer.
	if err != nil {
		m.setError(err)
		return nil
	}
	history, err := newAIChatHistory(DefaultAIChatMaxMessages, DefaultAIChatMaxBytes)
	// refuse-by-default: guards openTypedView -- invalid default bounds are shown by setError; a nil tea.Cmd asks Bubble Tea for no follow-up.
	if err != nil {
		m.setError(err)
		return nil
	}

	view := &aiChatView{
		factory: factory,
		history: history,
		status:  aiChatStatusReady,
	}
	view.writeTranscript(aiChatHeader)
	view.writeTranscript("\n\n")

	m.activeView = view
	m.setViewportText(view.transcript.String())
	m.statusMessage = aiChatStatusReady
	return m.tick(aiPollInterval, aiChatPollMsg{})
}

func runAIChatWorker(
	ctx context.Context,
	dispatch *dispatchQueue,
	factory AIChatFactory,
	history []AIMessage,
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
	if err := factory(ctx, history, prompt, candidate, emit); err != nil {
		doneCh <- err
	}
}

func (v *aiChatView) startTurn(m *Model, prompt string) {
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

	v.input = v.input[:0]
	v.cursor = 0
	v.scrollOffset = 0
	v.canceled.Store(false)
	v.turnErr = nil
	v.currentPrompt = prompt
	v.currentReply.Reset()
	v.replyStarted = false
	v.pendingConfirm = nil

	v.turnRunning = true
	v.turnCancel = cancel
	v.eventCh = eventCh
	v.candCh = candCh
	v.confirmCh = confirmCh
	v.doneCh = doneCh
	v.status = aiStatusThinking

	v.ensureNewline()
	var userBuf textbuf.Buffer
	v.writeTranscript(userBuf.Str("You: ").Str(prompt).Byte('\n').String())
	m.setViewportText(v.transcript.String())
	m.statusMessage = aiStatusThinking

	historySnapshot := v.history.messages()

	// Register worker before launching so dispatchQueue.end (called by
	// Model.Close) never races with WaitGroup.Add or drops the editor early.
	m.dispatch.addWorker()
	go runAIChatWorker(turnCtx, m.dispatch, v.factory, historySnapshot, prompt, candOps, eventCh, doneCh)
}

func (v *aiChatView) update(m *Model, msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(aiChatPollMsg); !ok {
		return *m, nil
	}
	if v.closing {
		v.closeAIChatView(m)
		return *m, nil
	}

	if v.turnRunning {
		dirty, finished := v.drainTurn(m)
		if finished {
			v.finishTurn(m)
		} else if dirty {
			m.setViewportText(v.transcript.String())
		}
	}

	return *m, m.tick(aiPollInterval, aiChatPollMsg{})
}

func (v *aiChatView) drainTurn(m *Model) (dirty, finished bool) {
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
	for range liveViewDrainBatchMax {
		select {
		case ev, ok := <-v.eventCh:
			if !ok {
				finished = true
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
			v.ensureNewline()
			var confirmBuf textbuf.Buffer
			v.writeTranscript(confirmBuf.Str("[confirm] Allow AI to run: ").Str(redact.Command(reqCopy.cmdline)).Str(" [y/N]? ").String())
			v.status = aiStatusConfirm
			m.statusMessage = aiStatusConfirm
			dirty = true
		default:
		}
	}
	return dirty, finished
}

func (v *aiChatView) finishTurn(m *Model) {
	runErr := v.turnErr
	select {
	case err, ok := <-v.doneCh:
		if ok {
			if err != nil {
				runErr = err
			}
		}
	default:
	}

	canceled := v.canceled.Load()
	if v.turnCancel != nil {
		v.turnCancel()
		v.turnCancel = nil
	}
	v.turnRunning = false
	v.eventCh = nil
	v.candCh = nil
	v.confirmCh = nil
	v.doneCh = nil
	v.pendingConfirm = nil

	switch {
	case canceled:
		v.ensureNewline()
		v.writeTranscript("[canceled]\n")
		v.status = aiChatStatusCanceled
		m.statusMessage = aiChatStatusCanceled
	case runErr != nil:
		v.ensureNewline()
		v.turnErr = runErr
		v.status = aiChatStatusReady
		m.setError(runErr)
	default:
		v.ensureNewline()
		if v.history.appendTurn(v.currentPrompt, v.currentReply.String()) {
			v.writeTranscript(aiChatEvictionNotice)
		}
		v.status = aiChatStatusReady
		m.statusMessage = aiChatStatusReady
	}

	v.currentPrompt = ""
	v.currentReply.Reset()
	v.replyStarted = false
	m.setViewportText(v.transcript.String())
}

func (v *aiChatView) applyEvent(ev AIEvent) bool {
	switch ev.Kind {
	case AIEventUnspecified, AIEventToolResult, AIEventDone:
		return false
	case AIEventTextDelta:
		if ev.Text == "" {
			return false
		}
		if !v.replyStarted {
			v.ensureNewline()
			v.writeTranscript("AI: ")
			v.replyStarted = true
		}
		v.writeTranscript(ev.Text)
		v.currentReply.WriteString(ev.Text)
		return true
	case AIEventToolStart:
		v.ensureNewline()
		var tb textbuf.Buffer
		v.writeTranscript(tb.Str("[tool: ").Str(ev.ToolName).Str("]\n").String())
		return true
	case AIEventError:
		if ev.Err != nil {
			if v.turnErr == nil {
				v.turnErr = ev.Err
			}
		}
		return false
	default:
		// Open event set; ignore unknown future kinds without panicking.
		return false
	}
}

func (v *aiChatView) render(m *Model) string {
	width := max(m.altContentWidth(), 1)
	bodyH := v.bodyHeight(m)

	wrapped := wrapChatLines(v.transcript.String(), width)
	maxOffset := max(len(wrapped)-bodyH, 0)
	if v.scrollOffset > maxOffset {
		v.scrollOffset = maxOffset
	}
	if v.scrollOffset < 0 {
		v.scrollOffset = 0
	}

	end := len(wrapped) - v.scrollOffset
	start := max(end-bodyH, 0)
	visible := wrapped[start:end]

	var out textbuf.Buffer
	out.Str(fitChatLine(aiChatHeader, width)).Byte('\n')
	for i := range bodyH {
		if i < len(visible) {
			out.Str(visible[i])
		}
		out.Byte('\n')
	}
	out.Repeat("─", width).Byte('\n')
	status := v.status
	if status == "" {
		status = aiChatStatusReady
	}
	out.Str(fitChatLine(status, width)).Byte('\n')
	out.Str(v.renderInputLine(width))
	return out.String()
}

func (v *aiChatView) renderInputLine(width int) string {
	if width <= len(aiChatInputPrefix) {
		return fitChatLine(aiChatInputPrefix, width)
	}
	beforeRunes := v.input[:v.cursor]
	after := string(v.input[v.cursor:])
	cursorText := aiChatCursorIndicator + after
	full := aiChatInputPrefix + string(beforeRunes) + cursorText
	if lipgloss.Width(full) <= width {
		return full
	}
	avail := width - len(aiChatInputPrefix)
	cursorWidth := lipgloss.Width(cursorText)
	if cursorWidth >= avail {
		return aiChatInputPrefix + fitChatLine(cursorText, avail)
	}
	keepWidth := avail - cursorWidth
	startIdx := len(beforeRunes)
	used := 0
	for startIdx > 0 {
		w := lipgloss.Width(string(beforeRunes[startIdx-1]))
		if used+w > keepWidth {
			break
		}
		used += w
		startIdx--
	}
	return aiChatInputPrefix + string(beforeRunes[startIdx:]) + cursorText
}

func (v *aiChatView) key(m *Model, keyStr string) bool {
	if keyStr == keyCtrlC {
		if v.turnRunning {
			v.cancelTurn()
			v.status = aiChatStatusCanceled
			m.statusMessage = aiChatStatusCanceled
			return true
		}
		v.input = v.input[:0]
		v.cursor = 0
		v.status = aiChatStatusCleared
		m.statusMessage = aiChatStatusCleared
		return true
	}

	if v.pendingConfirm != nil {
		return v.handleConfirmKey(m, keyStr)
	}

	switch keyStr {
	case keyEsc:
		v.closeAIChatView(m)
		return true
	case keyCtrlD:
		if len(v.input) == 0 {
			v.closeAIChatView(m)
			return true
		}
		if v.cursor < len(v.input) {
			v.input = append(v.input[:v.cursor], v.input[v.cursor+1:]...)
		}
		return true
	case keyPgUp:
		v.scrollOffset += v.bodyHeight(m)
		return true
	case keyPgDown:
		v.scrollOffset = max(v.scrollOffset-v.bodyHeight(m), 0)
		return true
	case keyUp:
		v.scrollOffset++
		return true
	case keyDown:
		v.scrollOffset = max(v.scrollOffset-1, 0)
		return true
	case keyEnter:
		if v.turnRunning {
			return true
		}
		prompt := strings.TrimSpace(string(v.input))
		if prompt == "" {
			return true
		}
		v.startTurn(m, prompt)
		return true
	default:
		v.handleInputKey(keyStr)
		return true
	}
}

func (v *aiChatView) handleConfirmKey(m *Model, keyStr string) bool {
	switch keyStr {
	case "y", "Y":
		select {
		case v.pendingConfirm.reply <- true:
		default:
		}
		v.pendingConfirm = nil
		v.writeTranscript("yes\n")
		v.status = aiStatusThinking
		m.statusMessage = aiStatusThinking
		m.setViewportText(v.transcript.String())
		return true
	case "n", "N", keyEsc, keyEnter:
		select {
		case v.pendingConfirm.reply <- false:
		default:
		}
		v.pendingConfirm = nil
		v.writeTranscript("no (denied)\n")
		v.status = aiStatusThinking
		m.statusMessage = aiStatusThinking
		m.setViewportText(v.transcript.String())
		return true
	default:
		// Absorb unrelated keys while an action confirmation is pending.
		return true
	}
}

func (v *aiChatView) handleInputKey(keyStr string) {
	switch keyStr {
	case keyBackspace:
		if v.cursor > 0 {
			v.input = append(v.input[:v.cursor-1], v.input[v.cursor:]...)
			v.cursor--
		}
	case keyDelete:
		if v.cursor < len(v.input) {
			v.input = append(v.input[:v.cursor], v.input[v.cursor+1:]...)
		}
	case keyLeft:
		if v.cursor > 0 {
			v.cursor--
		}
	case keyRight:
		if v.cursor < len(v.input) {
			v.cursor++
		}
	case keyHome, keyCtrlA:
		v.cursor = 0
	case keyEnd, keyCtrlE:
		v.cursor = len(v.input)
	case keySpace:
		v.insertRune(' ')
	default:
		if utf8.RuneCountInString(keyStr) == 1 {
			r, _ := utf8.DecodeRuneInString(keyStr)
			if unicode.IsPrint(r) {
				v.insertRune(r)
			}
		}
	}
}

func (v *aiChatView) insertRune(r rune) {
	v.input = append(v.input, 0)
	copy(v.input[v.cursor+1:], v.input[v.cursor:])
	v.input[v.cursor] = r
	v.cursor++
}

func (v *aiChatView) cancelTurn() {
	v.canceled.Store(true)
	if v.pendingConfirm != nil {
		select {
		case v.pendingConfirm.reply <- false:
		default:
		}
		v.pendingConfirm = nil
	}
	if v.turnCancel != nil {
		v.turnCancel()
	}
}

func (v *aiChatView) closeAIChatView(m *Model) {
	if v.turnRunning {
		v.cancelTurn()
	}
	v.closing = true
	appendUncommittedDiff(&v.transcript, m)
	m.setViewportText(v.transcript.String())
	m.statusMessage = aiChatStatusClosed
	v.closeAccounting()
	if m.activeView == v {
		m.activeView = nil
	}
}

func (v *aiChatView) problem(_ *Model) string {
	if v.turnErr == nil {
		return ""
	}
	return v.turnErr.Error()
}

func (v *aiChatView) release() {
	v.closing = true
	if v.turnRunning {
		v.cancelTurn()
	}
}

func (v *aiChatView) writeTranscript(s string) {
	if s == "" {
		return
	}
	v.transcript.WriteString(s)
	v.endsWithNewline = s[len(s)-1] == '\n'
}

func (v *aiChatView) ensureNewline() {
	if !v.endsWithNewline {
		v.writeTranscript("\n")
	}
}

func (v *aiChatView) bodyHeight(m *Model) int {
	h := m.height
	if h <= 0 {
		h = aiChatDefaultHeight
	}
	return max(h-aiChatChromeRows-aiChatTopMarginRows, 1)
}

func appendUncommittedDiff(transcript *outputBuffer, m *Model) {
	if m.editor == nil {
		return
	}
	diff := m.editor.Diff()
	if strings.TrimSpace(diff) == "" {
		return
	}
	var diffBlock textbuf.Buffer
	diffBlock.Str("\n--- show config diff (uncommitted) ---\n").
		Str(strings.TrimRight(diff, "\n")).
		Str("\nReview the diff above and run 'commit' or 'commit confirmed' to apply.\n")
	transcript.WriteString(diffBlock.String())
}

func wrapChatLines(text string, width int) []string {
	rawLines := strings.Split(text, "\n")
	out := make([]string, 0, len(rawLines))
	for _, raw := range rawLines {
		if raw == "" {
			out = append(out, "")
			continue
		}
		if lipgloss.Width(raw) <= width {
			out = append(out, raw)
			continue
		}
		var cur strings.Builder
		curW := 0
		for _, r := range raw {
			rw := lipgloss.Width(string(r))
			if curW > 0 {
				if curW+rw > width {
					out = append(out, cur.String())
					cur.Reset()
					curW = 0
				}
			}
			cur.WriteRune(r)
			curW += rw
		}
		if cur.Len() > 0 {
			out = append(out, cur.String())
		}
	}
	return out
}

func fitChatLine(text string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(text) <= width {
		return text
	}
	var out strings.Builder
	w := 0
	for _, r := range text {
		rw := lipgloss.Width(string(r))
		if w+rw > width {
			break
		}
		out.WriteRune(r)
		w += rw
	}
	return out.String()
}
