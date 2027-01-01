// Design: docs/architecture/exabgp-bridge.md -- a refresh is answered before the routes it asked for
// Related: bridge_lines.go -- ScriptLines.answer, which holds and releases
// Related: bridge.go -- Bridge.translateAndForward, which writes the standalone runner's events

package bridge

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
)

// EventHolder holds back the event lines a runner writes to its script while a
// route refresh is unanswered. Each Hold MUST be followed by one Release.
type EventHolder interface {
	// Hold keeps every event that reaches the runner from now on. It MUST NOT
	// wait for the script to read.
	Hold()
	// Release writes the held events, in the order they arrived, after every
	// answer already written to w.
	Release(ctx context.Context, w io.Writer)
}

// HeldEventsMax bounds the event lines one script's hold keeps in memory. At
// the bound they are written ahead of the answer: an event out of turn is
// better than an event lost.
const HeldEventsMax = 8192

// eventHold writes the standalone runner's events to its script and is that
// runner's EventHolder. The zero value holds nothing. Safe for concurrent use.
type eventHold struct {
	// holding is set without mu, because an event write blocked on a script
	// that does not read keeps mu.
	holding atomic.Bool
	// mu orders the events: one writer at a time, held ones first.
	mu   sync.Mutex
	held [][]byte
}

var _ EventHolder = (*eventHold)(nil)

// write writes one event line to w, or keeps it while a refresh is unanswered.
// The caller MUST NOT change line after the call.
func (h *eventHold) write(w io.Writer, line []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.holding.Load() {
		writeEventLine(w, line)
		return
	}
	h.held = append(h.held, line)
	if len(h.held) < HeldEventsMax {
		return
	}
	slog.Warn("zebgp->plugin: a route refresh is still unanswered and its held events reached the limit, so they are written before its answer",
		"events", len(h.held))
	h.writeHeld(w)
}

// Hold implements EventHolder.
func (h *eventHold) Hold() { h.holding.Store(true) }

// Release implements EventHolder.
func (h *eventHold) Release(_ context.Context, w io.Writer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.writeHeld(w)
	h.holding.Store(false)
}

// writeHeld writes every held event. The caller MUST hold mu.
func (h *eventHold) writeHeld(w io.Writer) {
	for _, line := range h.held {
		writeEventLine(w, line)
	}
	h.held = nil
}

// writeEventLine writes one event line to the script.
func writeEventLine(w io.Writer, line []byte) {
	if _, err := w.Write(line); err != nil {
		slog.Warn("zebgp->plugin: write to plugin failed", "error", err)
	}
}
