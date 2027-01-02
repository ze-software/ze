//go:build ze_ssh

// Design: docs/architecture/api/ipc_protocol.md -- ze-cli editor stream: what other sessions did.
// Related: cli_subsystem_streams.go -- opens every ze-cli stream, and the confirm stream's window view.
// Related: cli_subsystem_editor.go -- the daemon-side session editor this stream watches.

package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/ze-software/ze/internal/component/cli/protocol"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// editorStreamPayload is what other sessions did to the configuration this
// session edits: a notice for the operator, how a commit window ended, whether the
// session's view moved so the client must fetch it, and whether a confirmed-commit
// window is open. The end is apart from the notice, because the client draws it over
// the error of an earlier command.
type editorStreamPayload struct {
	Notice         string `json:"notice,omitempty"`
	WindowEnd      string `json:"window-end,omitempty"`
	Changed        bool   `json:"changed,omitempty"`
	ConfirmPending bool   `json:"confirm-pending,omitempty"`
}

// lookShared looks once at what other sessions did and keeps it for the editor
// stream. tellWindowEnd false leaves out how a window ended, for the confirm
// stream, which reports that itself.
func (e *cliSubsystemEditor) lookShared(tellWindowEnd bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.modelOpen {
		return
	}
	shared := e.model.PollShared()
	e.news.ConfirmPending = shared.WindowOpen
	if shared.Changed {
		e.news.Changed = true
	}
	e.news.Notice = joinNotice(e.news.Notice, shared.Notice)
	if !tellWindowEnd {
		return
	}
	if shared.WindowEnd != "" {
		e.news.WindowEnd = shared.WindowEnd
	}
}

// takeShared looks once more, and answers and forgets everything kept.
func (e *cliSubsystemEditor) takeShared() editorStreamPayload {
	e.lookShared(true)
	e.mu.Lock()
	defer e.mu.Unlock()
	news := e.news
	e.news = editorStreamPayload{}
	return news
}

func joinNotice(first, second string) string {
	if first == "" {
		return second
	}
	if second == "" {
		return first
	}
	var tb textbuf.Buffer
	return tb.Str(first).Byte('\n').Str(second).String()
}

func (s *cliSubsystemStreams) openEditorStream(
	ctx context.Context,
	sid uint64,
	emit func(protocol.PushData),
	end func(protocol.PushEnd),
) (protocol.StreamHandle, []byte, error) {
	s.backend.stateMu.Lock()
	namedConfig := s.backend.namedConfig
	s.backend.stateMu.Unlock()

	if authErr := s.backend.authorize.AuthorizeEntry(namedConfig); authErr != nil {
		return nil, nil, authErr
	}
	// The first look runs now, so a notice that waited for this user is on the
	// screen when the editor opens.
	first := s.backend.editor.takeShared()
	snapshot, err := json.Marshal(first)
	if err != nil {
		return nil, nil, fmt.Errorf("encode editor news: %w", err)
	}

	workerCtx, cancel := context.WithCancel(ctx)
	w := &editorStreamWorker{
		sid:        sid,
		ctx:        workerCtx,
		cancel:     cancel,
		editor:     s.backend.editor,
		windowOpen: first.ConfirmPending,
		emit:       emit,
		end:        end,
		done:       make(chan struct{}),
	}
	go w.run()
	return w, snapshot, nil
}

// editorStreamWorker looks at the session editor every cliEditorPollInterval
// and pushes only what is new. One worker runs for each open editor stream.
// Close stops it and waits for it.
type editorStreamWorker struct {
	sid        uint64
	ctx        context.Context
	cancel     context.CancelFunc
	editor     *cliSubsystemEditor
	windowOpen bool
	emit       func(protocol.PushData)
	end        func(protocol.PushEnd)
	done       chan struct{}
}

func (w *editorStreamWorker) run() {
	defer close(w.done)

	ticker := time.NewTicker(cliEditorPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-w.ctx.Done():
			w.end(protocol.PushEnd{StreamID: w.sid, Reason: cliSubsystemStreamClosedReason})
			return
		case <-ticker.C:
			w.look()
		}
	}
}

// look pushes the news of one interval. An open window is news once, when it
// opens: the confirm stream the client then opens counts it down.
func (w *editorStreamWorker) look() {
	news := w.editor.takeShared()
	opened := news.ConfirmPending && !w.windowOpen
	w.windowOpen = news.ConfirmPending
	news.ConfirmPending = opened
	if news == (editorStreamPayload{}) {
		return
	}
	raw, err := json.Marshal(news)
	if err != nil {
		// Strings and booleans always encode, whatever the strings hold.
		panic("BUG: hub: encode editor news: " + err.Error())
	}
	w.emit(protocol.PushData{StreamID: w.sid, Payload: json.RawMessage(raw)})
}

func (w *editorStreamWorker) Close() error {
	w.cancel()
	<-w.done
	return nil
}
