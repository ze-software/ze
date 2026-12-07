// Design: docs/guide/logging.md -- exponential backoff for repeated warning and error logs
// Overview: slogutil.go -- core logging infrastructure

package slogutil

import (
	"context"
	"log/slog"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/opid"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	defaultBackoffInitial    = 2 * time.Second
	defaultBackoffMax        = 15 * time.Minute
	defaultBackoffQuietReset = time.Minute
	defaultBackoffMaxEntries = 256
	maxBackoffGroupDepth     = 16
	attrSuppressed           = "suppressed"
)

type withoutBackoffKey struct{}

type backoffConfig struct {
	initial    time.Duration
	max        time.Duration
	quietReset time.Duration
	maxEntries int
	now        func() time.Time
}

type backoffEntry struct {
	interval    time.Duration
	nextAllowed time.Time
	lastSeen    time.Time
	suppressed  uint64
}

type backoffState struct {
	hasEntries atomic.Bool
	mu         sync.Mutex
	entries    map[string]*backoffEntry
	initial    time.Duration
	max        time.Duration
	quietReset time.Duration
	maxEntries int
	now        func() time.Time
}

// backoffHandler wraps a slog.Handler and applies per-message exponential
// backoff to repeated WARN and ERROR records while DEBUG is disabled.
// Safe for concurrent use.
type backoffHandler struct {
	inner  slog.Handler
	state  *backoffState
	preKey string
	groups []string
}

// WithoutBackoff returns a context that bypasses repeated-message backoff on
// handlers wrapped with backoffHandler. Use it for multi-line dumps such as Go
// runtime panic stack traces where identical lines must stay intact.
func WithoutBackoff(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, withoutBackoffKey{}, true)
}

func bypassBackoff(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, ok := ctx.Value(withoutBackoffKey{}).(bool)
	return ok && v
}

func newBackoffHandler(inner slog.Handler) *backoffHandler {
	return newBackoffHandlerWithConfig(inner, backoffConfig{
		initial:    defaultBackoffInitial,
		max:        defaultBackoffMax,
		quietReset: defaultBackoffQuietReset,
		maxEntries: defaultBackoffMaxEntries,
		now:        time.Now,
	})
}

func newBackoffHandlerWithConfig(inner slog.Handler, cfg backoffConfig) *backoffHandler {
	if cfg.initial <= 0 {
		cfg.initial = defaultBackoffInitial
	}
	if cfg.max < cfg.initial {
		cfg.max = cfg.initial
	}
	if cfg.quietReset <= 0 {
		cfg.quietReset = defaultBackoffQuietReset
	}
	if cfg.maxEntries <= 0 {
		cfg.maxEntries = defaultBackoffMaxEntries
	}
	if cfg.now == nil {
		cfg.now = time.Now
	}
	return &backoffHandler{
		inner: inner,
		state: &backoffState{
			entries:    make(map[string]*backoffEntry),
			initial:    cfg.initial,
			max:        cfg.max,
			quietReset: cfg.quietReset,
			maxEntries: cfg.maxEntries,
			now:        cfg.now,
		},
	}
}

func (h *backoffHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.inner.Enabled(ctx, level)
}

func (h *backoffHandler) Handle(ctx context.Context, r slog.Record) error { //nolint:gocritic // slog.Handler interface requires value receiver for Record.
	if h.inner.Enabled(ctx, slog.LevelDebug) {
		h.state.clear()
		return h.inner.Handle(ctx, r)
	}
	if r.Level < slog.LevelWarn {
		return h.inner.Handle(ctx, r)
	}
	if bypassBackoff(ctx) {
		return h.inner.Handle(ctx, r)
	}

	// Resolve LogValuer and TextMarshaler callbacks before state.mu locks so
	// caller formatting cannot deadlock on re-entrant logging and redaction holds.
	r = snapshotLogRecord(r)

	var tb textbuf.Buffer
	tb.Reset()
	appendBackoffKey(&tb, r, opid.From(ctx), h.preKey, h.groups)

	emit, suppressed := h.state.admit(tb.Bytes())
	if !emit {
		return nil
	}
	if suppressed > 0 {
		r = r.Clone()
		r.AddAttrs(slog.Uint64(attrSuppressed, suppressed))
	}
	return h.inner.Handle(ctx, r)
}

func (h *backoffHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	frozen := snapshotLogAttrs(attrs)
	var tb textbuf.Buffer
	tb.Reset()
	tb.Str(h.preKey)
	appendBackoffAttrs(&tb, h.groups, frozen, 0)
	return &backoffHandler{
		inner:  h.inner.WithAttrs(frozen),
		state:  h.state,
		preKey: tb.String(),
		groups: h.groups,
	}
}

func (h *backoffHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	nextGroups := make([]string, len(h.groups), len(h.groups)+1)
	copy(nextGroups, h.groups)
	nextGroups = append(nextGroups, name)
	return &backoffHandler{
		inner:  h.inner.WithGroup(name),
		state:  h.state,
		preKey: h.preKey,
		groups: nextGroups,
	}
}

// clear resets tracked backoff state when debug mode is enabled at runtime so
// returning to warn starts fresh instead of replaying pre-debug suppression.
func (s *backoffState) clear() {
	if !s.hasEntries.Load() {
		return
	}
	s.mu.Lock()
	clear(s.entries)
	s.hasEntries.Store(false)
	s.mu.Unlock()
}

func (s *backoffState) admit(key []byte) (emit bool, suppressed uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	entry, ok := s.entries[string(key)]
	if !ok {
		if len(s.entries) >= s.maxEntries {
			s.evictLocked(now)
		}
		s.entries[string(key)] = &backoffEntry{
			interval:    s.initial,
			nextAllowed: now.Add(s.initial),
			lastSeen:    now,
		}
		s.hasEntries.Store(true)
		return true, 0
	}

	if now.Before(entry.nextAllowed) {
		entry.suppressed++
		entry.lastSeen = now
		return false, 0
	}

	if now.Sub(entry.lastSeen) >= s.quietWindow(entry.interval) {
		entry.interval = s.initial
		entry.suppressed = 0
		entry.nextAllowed = now.Add(s.initial)
		entry.lastSeen = now
		return true, 0
	}

	suppressed = entry.suppressed
	entry.suppressed = 0
	entry.interval = doubleIntervalClamped(entry.interval, s.max)
	entry.nextAllowed = now.Add(entry.interval)
	entry.lastSeen = now
	return true, suppressed
}

func doubleIntervalClamped(interval, capDuration time.Duration) time.Duration {
	if interval > capDuration/2 {
		return capDuration
	}
	return interval * 2
}

func (s *backoffState) quietWindow(interval time.Duration) time.Duration {
	const maxDuration = time.Duration(math.MaxInt64)
	doubled := doubleIntervalClamped(interval, maxDuration)
	return max(doubled, s.quietReset)
}

// evictLocked frees at least one slot from s.entries when it is at capacity.
// Caller MUST hold s.mu.
func (s *backoffState) evictLocked(now time.Time) {
	for k, e := range s.entries {
		if now.Sub(e.lastSeen) >= s.quietWindow(e.interval) {
			delete(s.entries, k)
		}
	}
	if len(s.entries) < s.maxEntries {
		return
	}
	var oldestKey string
	var oldestTime time.Time
	first := true
	for k, e := range s.entries {
		if first {
			oldestKey = k
			oldestTime = e.lastSeen
			first = false
			continue
		}
		if e.lastSeen.Before(oldestTime) {
			oldestKey = k
			oldestTime = e.lastSeen
		}
	}
	if !first {
		delete(s.entries, oldestKey)
	}
}

func appendBackoffKey(tb *textbuf.Buffer, r slog.Record, opID, preKey string, groups []string) { //nolint:gocritic // slog records are passed by value.
	tb.Int(int64(r.Level)).Byte('|')
	appendBackoffPart(tb, opID)
	tb.Byte('|')
	appendBackoffPart(tb, r.Message)
	tb.Str(preKey)
	r.Attrs(func(a slog.Attr) bool {
		appendBackoffAttr(tb, groups, a, 0)
		return true
	})
}

func appendBackoffAttrs(tb *textbuf.Buffer, groups []string, attrs []slog.Attr, depth int) {
	for _, a := range attrs {
		appendBackoffAttr(tb, groups, a, depth)
	}
}

// appendBackoffAttr encodes one attribute into tb. Group nesting recursion is
// bounded by maxBackoffGroupDepth.
func appendBackoffAttr(tb *textbuf.Buffer, groups []string, attr slog.Attr, depth int) {
	if attr.Equal(slog.Attr{}) {
		return
	}
	if attr.Value.Kind() == slog.KindGroup {
		if depth >= maxBackoffGroupDepth {
			return
		}
		childGroups := groups
		if attr.Key != "" {
			childGroups = append(slices.Clip(groups), attr.Key)
		}
		appendBackoffAttrs(tb, childGroups, attr.Value.Group(), depth+1)
		return
	}
	for _, g := range groups {
		appendBackoffPart(tb, g)
		tb.Byte('.')
	}
	appendBackoffPart(tb, attr.Key)
	tb.Byte('=')
	appendBackoffValue(tb, attr.Value)
	tb.Byte(';')
}

func appendBackoffValue(tb *textbuf.Buffer, v slog.Value) {
	tb.Int(int64(v.Kind())).Byte(':')
	switch v.Kind() {
	case slog.KindString:
		appendBackoffPart(tb, v.String())
	case slog.KindInt64:
		tb.Int(v.Int64())
	case slog.KindUint64:
		tb.Uint(v.Uint64())
	case slog.KindFloat64:
		tb.Uint(math.Float64bits(v.Float64()))
	case slog.KindBool:
		tb.Bool(v.Bool())
	case slog.KindDuration:
		tb.Int(int64(v.Duration()))
	case slog.KindTime:
		ts := v.Time()
		tb.Int(ts.Unix()).Byte('.').Int(int64(ts.Nanosecond()))
	case slog.KindAny, slog.KindGroup, slog.KindLogValuer:
		// snapshotLogAttr already resolved LogValuer and converted KindAny to
		// KindString, and appendBackoffAttr handles KindGroup above.
		appendBackoffPart(tb, v.String())
	default:
		// slog.Kind is an open external stdlib enum.
		appendBackoffPart(tb, v.String())
	}
}

func appendBackoffPart(tb *textbuf.Buffer, s string) {
	tb.Int(int64(len(s))).Byte(':').Str(s)
}

func setSubsystemLevel(subsystem string, lv *slog.LevelVar, lvl slog.Level) {
	lv.Set(lvl)
	if lvl <= slog.LevelDebug {
		clearSubsystemBackoff(subsystem)
	}
}

func clearSubsystemBackoff(subsystem string) {
	val, ok := filterRegistry.Load(subsystem)
	if !ok {
		return
	}
	fh, ok := val.(*filterHandler)
	if !ok {
		return
	}
	bh, ok := fh.base.(*backoffHandler)
	if !ok {
		return
	}
	bh.state.clear()
}
