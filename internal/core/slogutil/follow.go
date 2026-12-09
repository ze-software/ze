// Design: docs/guide/logging.md -- a logger that follows a package logger swapped at run time
// Overview: slogutil.go -- core logging infrastructure

package slogutil

import (
	"context"
	"log/slog"
)

// Follow returns a logger that writes each record through the logger current
// answers at that moment, never through the one it answered when Follow was
// called.
//
// A long-lived value built once per process, such as a taskguard panic
// boundary, holds its logger for the life of the process, while the plugin
// that owns it installs its logger later and installs a new one each time the
// engine starts it again. Each Logger call registers a fresh level for its
// subsystem, so a value that kept the logger of an earlier call kept a level
// `request log level <subsystem> <level>` no longer reaches, or kept the
// discard logger a package starts with. Following the package's logger keeps
// the value on the level the operator sets. current MUST NOT answer nil.
func Follow(current func() *slog.Logger) *slog.Logger {
	return slog.New(followHandler{current: current})
}

// followHandler forwards each record to the handler of the logger current
// answers when the record is written, with the attributes and groups added
// through WithAttrs and WithGroup applied in order. Safe for concurrent use:
// it holds no mutable state.
type followHandler struct {
	current func() *slog.Logger
	derive  func(slog.Handler) slog.Handler
}

// target is the handler a record goes to now.
func (h followHandler) target() slog.Handler {
	base := h.current().Handler()
	if h.derive == nil {
		return base
	}
	return h.derive(base)
}

// Enabled answers with the current logger's level, so a runtime level change reaches it.
func (h followHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.target().Enabled(ctx, level)
}

// Handle writes the record through the current logger.
func (h followHandler) Handle(ctx context.Context, record slog.Record) error { //nolint:gocritic // slog.Handler requires the Record by value
	return h.target().Handle(ctx, record)
}

// WithAttrs adds attrs to every record, after this handler's own derivation.
func (h followHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return h.then(func(base slog.Handler) slog.Handler { return base.WithAttrs(attrs) })
}

// WithGroup opens group name for every record, after this handler's own derivation.
func (h followHandler) WithGroup(name string) slog.Handler {
	return h.then(func(base slog.Handler) slog.Handler { return base.WithGroup(name) })
}

// then returns a handler that applies this handler's derivation, then next.
func (h followHandler) then(next func(slog.Handler) slog.Handler) slog.Handler {
	previous := h.derive
	return followHandler{current: h.current, derive: func(base slog.Handler) slog.Handler {
		if previous != nil {
			base = previous(base)
		}
		return next(base)
	}}
}
