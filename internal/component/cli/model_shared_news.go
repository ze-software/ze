// Design: docs/architecture/api/ipc_protocol.md -- ze-cli editor stream: what other sessions did.
// Related: model.go -- handleDraftPoll, the same look for a session the daemon draws.
// Related: model_commit_window.go -- WindowWatch and windowReverted.
// Related: remote_editor.go -- RemoteEditorBackend, whose shadow tree the news refreshes.

package cli

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ze-software/ze/internal/component/cli/protocol"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// SharedNews is what one look found that other sessions did to the
// configuration this session edits.
type SharedNews struct {
	// Notice is for the operator: a discard by a forced commit, a changed draft.
	Notice string
	// WindowEnd says how a confirmed-commit window this session saw open ended.
	WindowEnd string
	// Changed says that the session's view of the configuration moved.
	Changed bool
	// WindowOpen says that a confirmed-commit window is open now.
	WindowOpen bool
}

// PollShared is the look of handleDraftPoll for a session whose screen is drawn
// elsewhere: it re-reads the shared draft, rebuilds the view over a window that
// ended, and answers what the operator must be told instead of drawing it. The
// caller MUST hold the editor: no command may run at the same time.
func (m *Model) PollShared() SharedNews {
	if m.editor == nil {
		return SharedNews{}
	}
	if !m.editor.HasSession() {
		return SharedNews{}
	}
	var news SharedNews
	news.Changed, news.Notice = m.editor.checkDraftChanged()
	if window := m.editor.daemonWindow(); window != nil {
		look, ok := m.windowWatch.Poll(window, m.editor.session.User)
		// The confirm stream reports a failed revert. Kept here, Error would
		// answer it for every later command of this session.
		m.windowWatch.revertFailed = nil
		if ok {
			if look.Ended {
				news.WindowEnd = m.windowReverted(look.Line).statusMessage
				news.Changed = true
			} else {
				news.WindowOpen = true
			}
		}
	}
	if news.Changed {
		m.runValidation()
	}
	return news
}

// ExitSafe reports whether leaving the editor loses nothing the operator typed:
// this session has no pending change, or the draft holds every one of them.
func (m Model) ExitSafe() bool {
	return !m.hasPendingChanges()
}

// remoteEditorNews is one push of the editor stream.
type remoteEditorNews struct {
	Notice string `json:"notice"`
	// WindowEnd says how a commit window ended that the confirm stream did not see.
	WindowEnd      string `json:"window-end"`
	Changed        bool   `json:"changed"`
	ConfirmPending bool   `json:"confirm-pending"`
}

func (n *remoteEditorNews) add(next remoteEditorNews) {
	if next.WindowEnd != "" {
		n.WindowEnd = next.WindowEnd
	}
	if next.Changed {
		n.Changed = true
	}
	if next.ConfirmPending {
		n.ConfirmPending = true
	}
	if next.Notice == "" {
		return
	}
	if n.Notice == "" {
		n.Notice = next.Notice
		return
	}
	var tb textbuf.Buffer
	n.Notice = tb.Str(n.Notice).Byte('\n').Str(next.Notice).String()
}

// remoteEditorWatch receives the editor stream and keeps what it reported until
// the model takes it. The stream stays open from the first entry into
// configuration mode until the session ends. Safe for concurrent use. A nil
// watch has no news.
type remoteEditorWatch struct {
	ctx     context.Context
	sess    *protocol.ClientSession
	tracker *remoteStreamTracker

	mu   sync.Mutex
	open bool
	news remoteEditorNews
}

func newRemoteEditorWatch(ctx context.Context, sess *protocol.ClientSession, tracker *remoteStreamTracker) *remoteEditorWatch {
	return &remoteEditorWatch{ctx: ctx, sess: sess, tracker: tracker}
}

// Open opens the stream unless it is open. A daemon that refuses it is news for
// the operator: this session then misses what other sessions do.
func (w *remoteEditorWatch) Open(ctx context.Context) {
	if w == nil {
		return
	}
	w.mu.Lock()
	if w.open {
		w.mu.Unlock()
		return
	}
	w.open = true
	w.mu.Unlock()
	if ctx == nil {
		ctx = w.ctx
	}

	stream, resp, err := w.sess.StreamOpen(ctx, protocol.StreamOpenRequest{Kind: protocol.StreamKindEditor})
	if err != nil {
		w.fail(err)
		return
	}
	w.receive(resp.Snapshot)

	streamCtx, cancel := context.WithCancel(w.ctx)
	done := make(chan struct{})
	seq := w.tracker.register(protocol.StreamKindEditor, sync.OnceFunc(func() {
		cancel()
		closeRemoteStream(w.sess, stream.StreamID())
		<-done
	}))
	go w.run(streamCtx, stream, done, seq)
}

func (w *remoteEditorWatch) fail(err error) {
	var tb textbuf.Buffer
	tb.Str("This session does not show what other sessions change: ").Err(err)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.open = false
	w.news.add(remoteEditorNews{Notice: tb.String()})
}

func (w *remoteEditorWatch) receive(raw json.RawMessage) {
	if len(raw) == 0 {
		return
	}
	var news remoteEditorNews
	err := json.Unmarshal(raw, &news)
	w.mu.Lock()
	defer w.mu.Unlock()
	if err != nil {
		// What it said is lost, so the candidate is fetched again.
		w.news.add(remoteEditorNews{Changed: true})
		return
	}
	w.news.add(news)
}

// run receives until the stream or the session ends.
func (w *remoteEditorWatch) run(ctx context.Context, stream *protocol.ClientStream, done chan struct{}, seq uint64) {
	defer close(done)
	defer w.tracker.unregister(seq)
	for {
		data, ok, err := stream.Recv(ctx)
		if err != nil {
			break
		}
		if !ok {
			break
		}
		w.receive(data.Payload)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.open = false
}

// noteChanged asks the model to fetch the candidate again.
func (w *remoteEditorWatch) noteChanged() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.news.Changed = true
}

func (w *remoteEditorWatch) take() remoteEditorNews {
	if w == nil {
		return remoteEditorNews{}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	news := w.news
	w.news = remoteEditorNews{}
	return news
}

// remoteNewsInterval is how often the model takes the news its watch received.
// It reads memory alone: no request reaches the daemon.
const remoteNewsInterval = time.Second

// remoteNewsMsg carries news whose requests to the daemon have run.
type remoteNewsMsg struct {
	news     remoteEditorNews
	err      error
	turnDone func()
}

// startRemoteNews starts the one tick that takes the news, once configuration
// mode was entered. It answers nil when the tick runs already.
func (m Model) startRemoteNews() tea.Cmd {
	backend, ok := m.editorBackend.(*RemoteEditorBackend)
	// refuse-by-default: guards Init -- only a remote session editor has news
	if !ok {
		return nil
	}
	if !backend.startWatching() {
		return nil
	}
	return m.tick(remoteNewsInterval, draftPollMsg{})
}

// startWatching answers true once, to the caller that MUST start the tick.
func (b *RemoteEditorBackend) startWatching() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.entered {
		return false
	}
	if b.watch == nil {
		return false
	}
	if b.watchTicking {
		return false
	}
	b.watchTicking = true
	return true
}

// handleRemoteNews takes the news and applies it on a dispatch turn of its own,
// so the requests it makes never overlap a command's.
func (m Model) handleRemoteNews() (tea.Model, tea.Cmd) {
	backend, ok := m.editorBackend.(*RemoteEditorBackend)
	if !ok {
		return m, nil
	}
	next := m.tick(remoteNewsInterval, draftPollMsg{})
	// The screen shows operational output, or a command owns the editor: the
	// news waits for a later tick.
	if m.mode != ModeConfig {
		return m, next
	}
	if m.dispatch.busy() {
		return m, next
	}
	news := backend.watch.take()
	if news == (remoteEditorNews{}) {
		return m, next
	}
	wait, done := m.dispatch.reserve()
	apply := func() tea.Msg {
		if !m.dispatch.await(wait) {
			done()
			return nil
		}
		return remoteNewsMsg{news: news, err: backend.applyNews(news), turnDone: done}
	}
	return m, tea.Batch(next, apply)
}

// applyNews makes the requests news asks for: the candidate again when the
// daemon's view moved, and the confirm stream when a window opened.
func (b *RemoteEditorBackend) applyNews(news remoteEditorNews) error {
	if news.Changed {
		if err := b.syncIfEntered(); err != nil {
			return err
		}
	}
	if !news.ConfirmPending {
		return nil
	}
	b.mu.Lock()
	tracker := b.confirmTracker
	b.mu.Unlock()
	// refuse-by-default: guards handleRemoteNews -- with no tracker there is no countdown to open, and the notice is shown all the same
	if tracker == nil {
		return nil
	}
	if err := tracker.Open(b.ctx, 0, 0); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.confirmPending = true
	b.confirmTracked = true
	return nil
}

func (b *RemoteEditorBackend) syncIfEntered() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.entered {
		return nil
	}
	return b.syncTreeLocked(b.ctx)
}

func (m Model) handleRemoteNewsResult(msg remoteNewsMsg) (tea.Model, tea.Cmd) {
	defer msg.turnDone()
	if msg.news.WindowEnd != "" {
		m.showWindowOutcome(StatusLine(msg.news.WindowEnd))
	}
	if msg.news.Notice != "" {
		m.statusMessage = StatusLine(msg.news.Notice)
	}
	if msg.err != nil {
		m.setError(msg.err)
		return m, nil
	}
	if msg.news.Changed {
		m.searchCache = ""
		m.syncRemoteValidation()
		if m.showingConfig {
			commandErr := m.err
			// The turn of this news is still held, so showConfigContent would skip.
			m.drawConfigContent()
			m.keepErrorUnderOutcome(commandErr)
		}
	}
	if !msg.news.ConfirmPending {
		return m, nil
	}
	if m.confirmTimerActive {
		return m, nil
	}
	m.confirmTimerActive = true
	return m, m.tick(time.Second, confirmCountdownMsg{})
}
