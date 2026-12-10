package slogutil

import (
	"bytes"
	"context"
	"log/slog"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/opid"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock(start time.Time) *fakeClock {
	return &fakeClock{now: start}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type reentrantLogValuer struct {
	log *slog.Logger
}

func (v reentrantLogValuer) LogValue() slog.Value {
	v.log.Warn("nested warning during value formatting")
	return slog.StringValue("resolved")
}

// TestBackoffHandlerExponentialSchedule verifies repeated identical warnings
// emit on an exponential schedule, carry the suppressed count, and cap at max.
//
// VALIDATES: repeated identical WARN records back off exponentially with suppressed=N and cap at max.
// PREVENTS: a failing loop (such as unreachable NTP) flooding the console every second.
func TestBackoffHandlerExponentialSchedule(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	var buf bytes.Buffer
	inner := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})
	bh := newBackoffHandlerWithConfig(inner, backoffConfig{
		initial:    2 * time.Second,
		max:        16 * time.Second,
		quietReset: time.Minute,
		maxEntries: 64,
		now:        clk.Now,
	})
	log := slog.New(bh).With(subsystemAttrKey, "ntp")

	emit := func() {
		log.Warn("ntp: query failed", "server", "82.219.4.30", "err", "dial udp 82.219.4.30:123: connect: network is unreachable")
	}

	// Simulate 1-second retries over 45 seconds.
	for i := range 46 {
		if i > 0 {
			clk.Advance(time.Second)
		}
		emit()
	}

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	// Expected emission times:
	// t=0  (first, no suppressed, next=2s, interval=2s)
	// t=2  (suppressed=1, next=6s, interval=4s)
	// t=6  (suppressed=3, next=14s, interval=8s)
	// t=14 (suppressed=7, next=30s, interval=16s, capped)
	// t=30 (suppressed=15, next=46s, interval=16s, capped)
	if len(lines) != 5 {
		t.Fatalf("emitted %d lines, want 5:\n%s", len(lines), buf.String())
	}
	if strings.Contains(lines[0], "suppressed=") {
		t.Errorf("first emission should not carry suppressed attribute: %s", lines[0])
	}
	wantSuppressed := []string{"suppressed=1", "suppressed=3", "suppressed=7", "suppressed=15"}
	for idx, want := range wantSuppressed {
		if !strings.Contains(lines[idx+1], want) {
			t.Errorf("line %d = %q, want %q", idx+1, lines[idx+1], want)
		}
	}
}

// TestBackoffHandlerErrorLevel verifies repeated identical ERROR records also
// back off exponentially and report the suppressed count.
//
// VALIDATES: slog.LevelError participates in repeated-message backoff.
// PREVENTS: an ERROR-level loop flooding logs when only WARN was covered.
func TestBackoffHandlerErrorLevel(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	var buf bytes.Buffer
	inner := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelError})
	bh := newBackoffHandlerWithConfig(inner, backoffConfig{
		initial:    2 * time.Second,
		max:        time.Minute,
		quietReset: time.Minute,
		maxEntries: 64,
		now:        clk.Now,
	})
	log := slog.New(bh).With(subsystemAttrKey, "ntp")

	log.Error("dial failed", "target", "82.219.4.30:123")
	clk.Advance(time.Second)
	log.Error("dial failed", "target", "82.219.4.30:123")
	clk.Advance(time.Second)
	log.Error("dial failed", "target", "82.219.4.30:123")

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("emitted %d lines, want 2:\n%s", len(lines), buf.String())
	}
	if !strings.Contains(lines[1], "suppressed=1") {
		t.Errorf("second error emission = %q, want suppressed=1", lines[1])
	}
}

// TestBackoffHandlerInterleavedKeys verifies alternating repeated messages
// each track their own backoff independently.
//
// VALIDATES: interleaved messages (e.g. "ntp: query failed" and "ntp: no reachable servers") both back off.
// PREVENTS: naive consecutive-duplicate suppression failing whenever a loop logs two lines per iteration.
func TestBackoffHandlerInterleavedKeys(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	var buf bytes.Buffer
	inner := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})
	bh := newBackoffHandlerWithConfig(inner, backoffConfig{
		initial:    2 * time.Second,
		max:        time.Minute,
		quietReset: time.Minute,
		maxEntries: 64,
		now:        clk.Now,
	})
	log := slog.New(bh).With(subsystemAttrKey, "ntp")

	for i := range 10 {
		if i > 0 {
			clk.Advance(time.Second)
		}
		log.Warn("ntp: query failed", "server", "82.219.4.30", "err", "network is unreachable")
		log.Warn("ntp: no reachable servers")
	}

	// Each key emits at t=0, t=2, t=6 -> 3 times each = 6 lines total (not 20).
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 6 {
		t.Fatalf("emitted %d lines, want 6:\n%s", len(lines), buf.String())
	}
}

// TestBackoffHandlerDistinctAttributesNotCollapsed verifies different attribute
// values (such as two different peers or servers) do not suppress each other.
//
// VALIDATES: records with different attributes have independent backoff keys.
// PREVENTS: a failure on one server hiding a simultaneous failure on another server.
func TestBackoffHandlerDistinctAttributesNotCollapsed(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	var buf bytes.Buffer
	inner := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})
	bh := newBackoffHandlerWithConfig(inner, backoffConfig{
		initial:    2 * time.Second,
		max:        time.Minute,
		quietReset: time.Minute,
		maxEntries: 64,
		now:        clk.Now,
	})
	log := slog.New(bh).With(subsystemAttrKey, "ntp")

	log.Warn("ntp: query failed", "server", "192.0.2.1", "err", "network is unreachable")
	log.Warn("ntp: query failed", "server", "192.0.2.2", "err", "network is unreachable")
	log.With("peer", "198.51.100.1").Error("connect failed")
	log.With("peer", "198.51.100.2").Error("connect failed")

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("emitted %d lines, want 4:\n%s", len(lines), buf.String())
	}
}

// TestBackoffHandlerQuietReset verifies that after a quiet period, backoff
// resets so a new failure logs immediately without a stale suppressed count.
//
// VALIDATES: backoff interval and suppressed count reset after quiet period.
// PREVENTS: a resolved fault staying throttled to 15m when a new outage begins later.
func TestBackoffHandlerQuietReset(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	var buf bytes.Buffer
	inner := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})
	bh := newBackoffHandlerWithConfig(inner, backoffConfig{
		initial:    2 * time.Second,
		max:        15 * time.Minute,
		quietReset: time.Minute,
		maxEntries: 64,
		now:        clk.Now,
	})
	log := slog.New(bh).With(subsystemAttrKey, "ntp")

	// Drive interval up to 4s and leave a suppressed repeat.
	log.Warn("ntp: query failed", "server", "82.219.4.30")
	clk.Advance(time.Second)
	log.Warn("ntp: query failed", "server", "82.219.4.30")
	clk.Advance(time.Second)
	log.Warn("ntp: query failed", "server", "82.219.4.30")
	clk.Advance(time.Second)
	log.Warn("ntp: query failed", "server", "82.219.4.30")

	// Go quiet past quietReset (1m).
	clk.Advance(2 * time.Minute)
	buf.Reset()

	// Fresh failure emits immediately without stale suppressed count and restarts at 2s.
	log.Warn("ntp: query failed", "server", "82.219.4.30")
	clk.Advance(time.Second)
	log.Warn("ntp: query failed", "server", "82.219.4.30")
	clk.Advance(time.Second)
	log.Warn("ntp: query failed", "server", "82.219.4.30")

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("after quiet reset emitted %d lines, want 2:\n%s", len(lines), buf.String())
	}
	if strings.Contains(lines[0], "suppressed=") {
		t.Errorf("first line after quiet reset carried stale suppressed count: %s", lines[0])
	}
	if !strings.Contains(lines[1], "suppressed=1") {
		t.Errorf("second line after quiet reset = %q, want suppressed=1", lines[1])
	}
}

// TestBackoffHandlerQuietWindowUsesDoubleInterval verifies the quiet reset
// window uses 2*interval whenever that exceeds quietReset.
//
// VALIDATES: quietWindow = max(2*interval, quietReset) when 2*interval > quietReset.
// PREVENTS: a long backoff resetting too early when a slower fault recurs between interval and 2*interval.
func TestBackoffHandlerQuietWindowUsesDoubleInterval(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	var buf bytes.Buffer
	inner := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})
	bh := newBackoffHandlerWithConfig(inner, backoffConfig{
		initial:    2 * time.Second,
		max:        32 * time.Second,
		quietReset: 5 * time.Second,
		maxEntries: 64,
		now:        clk.Now,
	})
	log := slog.New(bh).With(subsystemAttrKey, "ntp")

	// Escalate interval: 2s -> 4s -> 8s (quietWindow becomes 16s > 5s quietReset).
	log.Warn("slow-fault")
	clk.Advance(2 * time.Second)
	log.Warn("slow-fault") // interval -> 4s
	clk.Advance(4 * time.Second)
	log.Warn("slow-fault") // interval -> 8s

	// Gap of 10s is > quietReset (5s) and >= interval (8s), but < 2*interval (16s):
	// must keep backing off (interval -> 16s), not reset to 2s.
	buf.Reset()
	clk.Advance(10 * time.Second)
	log.Warn("slow-fault")
	clk.Advance(4 * time.Second)
	log.Warn("slow-fault") // suppressed because interval is now 16s, not 2s
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("gap below 2*interval should stay escalated (1 line), got %d:\n%s", len(lines), buf.String())
	}

	// Gap of 32s >= 2*interval (32s): must reset back to 2s.
	buf.Reset()
	clk.Advance(32 * time.Second)
	log.Warn("slow-fault")
	clk.Advance(2 * time.Second)
	log.Warn("slow-fault")
	lines = strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("gap at 2*interval should reset to 2s (2 lines), got %d:\n%s", len(lines), buf.String())
	}
}

// TestSetLevelDebugClearsBackoffWithoutLogs verifies SetLevel(sub, "debug")
// clears backoff state even when no records are logged while debug is active.
//
// VALIDATES: runtime SetLevel warn -> debug (silent) -> warn resets backoff immediately.
// PREVENTS: stale pre-debug suppression persisting after a quiet debug toggle.
func TestSetLevelDebugClearsBackoffWithoutLogs(t *testing.T) {
	resetEnvCache(t, "ze.log.setlevelclear", "ze.log")
	t.Setenv("ze.log.setlevelclear", "warn")

	logger := Logger("setlevelclear")
	msg := "setlevel-debug-clear-probe"
	countInRing := func() int {
		snap, err := GlobalLogRing().Snapshot(0, "warn", "setlevelclear")
		if err != nil {
			t.Fatalf("Snapshot: %v", err)
		}
		n := 0
		for _, entry := range snap {
			if entry.Message == msg {
				n++
			}
		}
		return n
	}

	before := countInRing()
	logger.Warn(msg)
	logger.Warn(msg) // suppressed
	if got := countInRing() - before; got != 1 {
		t.Fatalf("before debug toggle delta = %d, want 1", got)
	}

	// Toggle debug on and back to warn with no logs in between.
	if err := SetLevel("setlevelclear", "debug"); err != nil {
		t.Fatalf("SetLevel debug: %v", err)
	}
	if err := SetLevel("setlevelclear", "warn"); err != nil {
		t.Fatalf("SetLevel warn: %v", err)
	}

	// Next warning must emit immediately rather than being suppressed by prior window.
	logger.Warn(msg)
	if got := countInRing() - before; got != 2 {
		t.Fatalf("after silent debug toggle delta = %d, want 2", got)
	}
}

// TestBackoffHandlerPassesInfoThrough verifies INFO logs are never suppressed.
//
// VALIDATES: repeated identical INFO records always emit.
// PREVENTS: reload or state-change INFO logs being dropped.
func TestBackoffHandlerPassesInfoThrough(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	var buf bytes.Buffer
	inner := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})
	bh := newBackoffHandlerWithConfig(inner, backoffConfig{
		initial:    2 * time.Second,
		max:        time.Minute,
		quietReset: time.Minute,
		maxEntries: 64,
		now:        clk.Now,
	})
	log := slog.New(bh).With(subsystemAttrKey, "hub.reload")
	log.Info("sighup reload complete")
	log.Info("sighup reload complete")
	log.Info("sighup reload complete")

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("INFO emitted %d lines, want 3:\n%s", len(lines), buf.String())
	}
}

// TestBackoffHandlerDebugToggleClearsState verifies enabling DEBUG bypasses
// backoff and clears prior suppression state so returning to WARN starts fresh.
//
// VALIDATES: warn -> debug -> warn runtime toggle emits immediately and carries no stale suppressed count.
// PREVENTS: pre-debug escalation or suppressed counts leaking across a debug session.
func TestBackoffHandlerDebugToggleClearsState(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	var buf bytes.Buffer
	lv := &slog.LevelVar{}
	lv.Set(slog.LevelWarn)
	inner := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: lv})
	bh := newBackoffHandlerWithConfig(inner, backoffConfig{
		initial:    2 * time.Second,
		max:        time.Minute,
		quietReset: time.Minute,
		maxEntries: 64,
		now:        clk.Now,
	})
	log := slog.New(bh).With(subsystemAttrKey, "ntp")

	// Escalate backoff and accumulate suppressed count at WARN.
	log.Warn("ntp: query failed", "server", "82.219.4.30")
	clk.Advance(time.Second)
	log.Warn("ntp: query failed", "server", "82.219.4.30")
	clk.Advance(time.Second)
	log.Warn("ntp: query failed", "server", "82.219.4.30")
	clk.Advance(time.Second)
	log.Warn("ntp: query failed", "server", "82.219.4.30")

	// Switch to DEBUG: every warning emits without suppression and state clears.
	buf.Reset()
	lv.Set(slog.LevelDebug)
	log.Warn("ntp: query failed", "server", "82.219.4.30")
	log.Warn("ntp: query failed", "server", "82.219.4.30")
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("WARN at debug level emitted %d lines, want 2:\n%s", len(lines), buf.String())
	}

	// Switch back to WARN immediately (same timestamp): first warning emits
	// with no stale suppressed count, and the immediate repeat suppresses.
	buf.Reset()
	lv.Set(slog.LevelWarn)
	log.Warn("ntp: query failed", "server", "82.219.4.30")
	log.Warn("ntp: query failed", "server", "82.219.4.30")
	lines = strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("WARN after returning from debug emitted %d lines, want 1:\n%s", len(lines), buf.String())
	}
	if strings.Contains(lines[0], "suppressed=") {
		t.Errorf("first warning after debug toggle carried stale suppressed count: %s", lines[0])
	}
}

// TestBackoffHandlerWithoutBackoffContext verifies WithoutBackoff(ctx) bypasses
// suppression for multi-line dumps such as panic stack traces.
//
// VALIDATES: records logged with WithoutBackoff(ctx) are never suppressed.
// PREVENTS: identical stack frames in a relayed panic dump being dropped.
func TestBackoffHandlerWithoutBackoffContext(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	var buf bytes.Buffer
	inner := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})
	bh := newBackoffHandlerWithConfig(inner, backoffConfig{
		initial:    2 * time.Second,
		max:        time.Minute,
		quietReset: time.Minute,
		maxEntries: 64,
		now:        clk.Now,
	})
	log := slog.New(bh).With(subsystemAttrKey, "plugin.relay")

	ctx := WithoutBackoff(context.Background())
	log.ErrorContext(ctx, "main.recurse(0x1)")
	log.ErrorContext(ctx, "main.recurse(0x1)")
	log.ErrorContext(ctx, "main.recurse(0x1)")

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("WithoutBackoff emitted %d lines, want 3:\n%s", len(lines), buf.String())
	}
}

// TestBackoffHandlerDistinctOpIDsNotCollapsed verifies two correlated
// operations with different operation IDs do not suppress each other.
//
// VALIDATES: opid.From(ctx) is included in the backoff key.
// PREVENTS: a second operator command losing its log entry under show log recent | limit operation <id>.
func TestBackoffHandlerDistinctOpIDsNotCollapsed(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	var buf bytes.Buffer
	inner := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})
	bh := newBackoffHandlerWithConfig(inner, backoffConfig{
		initial:    2 * time.Second,
		max:        time.Minute,
		quietReset: time.Minute,
		maxEntries: 64,
		now:        clk.Now,
	})
	log := slog.New(bh).With(subsystemAttrKey, "hub.reload")

	ctx1 := opid.With(context.Background(), "op-1")
	ctx2 := opid.With(context.Background(), "op-2")
	log.WarnContext(ctx1, "reload refused")
	log.WarnContext(ctx2, "reload refused")
	log.WarnContext(ctx1, "reload refused")

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("emitted %d lines, want 2 (one per op-id):\n%s", len(lines), buf.String())
	}
}

// TestBackoffHandlerProtectsFaultRing verifies suppressed records never reach
// ringHandler, so a noisy fault cannot evict earlier entries from LogRing.
//
// VALIDATES: ringHandler behind backoffHandler stores only emitted records.
// PREVENTS: a 1-second failing loop wiping the 256-entry fault ring.
func TestBackoffHandlerProtectsFaultRing(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	ring := newLogRing(16)
	var buf bytes.Buffer
	inner := newRingHandler(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}), ring)
	bh := newBackoffHandlerWithConfig(inner, backoffConfig{
		initial:    2 * time.Second,
		max:        time.Minute,
		quietReset: time.Minute,
		maxEntries: 64,
		now:        clk.Now,
	})
	log := slog.New(bh).With(subsystemAttrKey, "ntp")

	log.Error("critical earlier fault")
	for range 20 {
		log.Warn("ntp: query failed", "server", "82.219.4.30")
	}

	snap := ring.Recent(0)
	if len(snap) != 2 {
		t.Fatalf("ring has %d entries, want 2 (earlier fault + 1 ntp warn)", len(snap))
	}
}

// TestBackoffHandlerEvictsExpiredBeforeActive verifies expired entries are
// reclaimed ahead of live entries when the backoff table reaches maxEntries.
//
// VALIDATES: stale entries evict first so active backoff state survives.
// PREVENTS: expired keys displacing an active failing loop's backoff entry.
func TestBackoffHandlerEvictsExpiredBeforeActive(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	var buf bytes.Buffer
	inner := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})
	bh := newBackoffHandlerWithConfig(inner, backoffConfig{
		initial:    2 * time.Second,
		max:        time.Minute,
		quietReset: time.Minute,
		maxEntries: 2,
		now:        clk.Now,
	})
	log := slog.New(bh)

	log.Warn("stale-key")
	clk.Advance(2 * time.Minute)
	log.Warn("active-key")
	// Table is full (2/2): inserting third key must evict stale-key and keep active-key.
	log.Warn("new-key")
	buf.Reset()
	log.Warn("active-key")

	if buf.Len() != 0 {
		t.Fatalf("active-key was evicted instead of stale-key; got output:\n%s", buf.String())
	}
}

// TestBackoffHandlerEvictsOldestWhenAllActive verifies LRU eviction drops the
// oldest live entry when the table is full and no entries are expired.
//
// VALIDATES: entry map stays capped at maxEntries and drops the oldest lastSeen key.
// PREVENTS: unbounded memory growth or evicting the newest active entry.
func TestBackoffHandlerEvictsOldestWhenAllActive(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	var buf bytes.Buffer
	inner := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})
	bh := newBackoffHandlerWithConfig(inner, backoffConfig{
		initial:    10 * time.Second,
		max:        time.Minute,
		quietReset: time.Minute,
		maxEntries: 2,
		now:        clk.Now,
	})
	log := slog.New(bh)

	log.Warn("oldest")
	clk.Advance(time.Second)
	log.Warn("newer")
	clk.Advance(time.Second)
	log.Warn("newest")

	bh.state.mu.Lock()
	entryCount := len(bh.state.entries)
	bh.state.mu.Unlock()
	if entryCount != 2 {
		t.Fatalf("entries = %d, want 2", entryCount)
	}

	// "newer" must still be suppressed while "oldest" was evicted and emits again.
	buf.Reset()
	log.Warn("newer")
	if buf.Len() != 0 {
		t.Fatalf("expected newer to stay suppressed, got:\n%s", buf.String())
	}
	log.Warn("oldest")
	if !strings.Contains(buf.String(), "oldest") {
		t.Fatalf("expected evicted oldest to emit again, got:\n%s", buf.String())
	}
}

// TestBackoffHandlerPreservesRedaction verifies TextMarshaler redaction holds
// during backoff key construction and output formatting.
//
// VALIDATES: TextMarshaler values stay redacted when passed through backoffHandler.
// PREVENTS: leaking unredacted fields during key construction.
func TestBackoffHandlerPreservesRedaction(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	var buf bytes.Buffer
	inner := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})
	bh := newBackoffHandlerWithConfig(inner, backoffConfig{
		initial:    2 * time.Second,
		max:        time.Minute,
		quietReset: time.Minute,
		maxEntries: 64,
		now:        clk.Now,
	})
	log := slog.New(bh).With(subsystemAttrKey, "auth")

	log.Warn("auth failed", "secret", redactedSecretValue{Secret: "top-secret"})
	log.Warn("auth failed", "secret", redactedSecretValue{Secret: "top-secret"})

	out := buf.String()
	if strings.Contains(out, "top-secret") {
		t.Fatalf("unredacted secret leaked into log output: %s", out)
	}
	if !strings.Contains(out, "[REDACTED]") {
		t.Fatalf("expected [REDACTED] in output: %s", out)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected 1 emitted line, got %d:\n%s", len(lines), out)
	}
}

// TestBackoffHandlerConcurrentLogging verifies concurrent derived loggers
// sharing one backoffState are race-free and isolate per-worker keys.
//
// VALIDATES: thread-safety under -race across derived WithGroup/WithAttrs loggers.
// PREVENTS: data races on backoffState or cross-worker key corruption.
func TestBackoffHandlerConcurrentLogging(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	var buf bytes.Buffer
	inner := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})
	bh := newBackoffHandlerWithConfig(inner, backoffConfig{
		initial:    2 * time.Second,
		max:        time.Minute,
		quietReset: time.Minute,
		maxEntries: 64,
		now:        clk.Now,
	})
	base := slog.New(bh).With(subsystemAttrKey, "auth")

	var wg sync.WaitGroup
	for i := range 8 {
		workerID := i
		wg.Go(func() {
			sub := base.WithGroup("req").With("worker", workerID)
			for range 10 {
				sub.Warn("auth failed")
			}
		})
	}
	wg.Wait()

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 8 {
		t.Fatalf("expected 1 emitted line per worker (8), got %d:\n%s", len(lines), buf.String())
	}
}

// TestBackoffHandlerReentrantLogValuerNoDeadlock verifies a LogValuer that
// logs on the same logger during value resolution does not deadlock.
//
// VALIDATES: snapshotLogRecord resolves LogValuer before state.mu is acquired.
// PREVENTS: self-deadlock if a custom value type logs while being formatted.
func TestBackoffHandlerReentrantLogValuerNoDeadlock(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	var buf bytes.Buffer
	inner := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})
	bh := newBackoffHandlerWithConfig(inner, backoffConfig{
		initial:    2 * time.Second,
		max:        time.Minute,
		quietReset: time.Minute,
		maxEntries: 64,
		now:        clk.Now,
	})
	log := slog.New(bh)

	log.Warn("outer warning", "val", reentrantLogValuer{log: log})

	out := buf.String()
	if !strings.Contains(out, "nested warning during value formatting") {
		t.Fatalf("missing nested warning:\n%s", out)
	}
	if !strings.Contains(out, "outer warning") {
		t.Fatalf("missing outer warning:\n%s", out)
	}
}

// TestBackoffHandlerEveryScalarKindDistinguishesKeys verifies each slog scalar
// kind independently produces a distinct dedup key when its value changes.
//
// VALIDATES: bool, int64, uint64, float64, duration, time, and group attrs each affect the key.
// PREVENTS: any scalar kind case collapsing distinct values into one backoff bucket.
func TestBackoffHandlerEveryScalarKindDistinguishesKeys(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		a    slog.Attr
		b    slog.Attr
	}{
		{name: "bool", a: slog.Bool("k", false), b: slog.Bool("k", true)},
		{name: "int64", a: slog.Int64("k", -7), b: slog.Int64("k", 7)},
		{name: "uint64", a: slog.Uint64("k", 1), b: slog.Uint64("k", 2)},
		{name: "float64", a: slog.Float64("k", 1.5), b: slog.Float64("k", 2.5)},
		{name: "duration", a: slog.Duration("k", time.Second), b: slog.Duration("k", 2*time.Second)},
		{name: "time", a: slog.Time("k", t0), b: slog.Time("k", t0.Add(time.Nanosecond))},
		{name: "zero_time", a: slog.Time("k", time.Time{}), b: slog.Time("k", t0)},
		{name: "group", a: slog.Group("g", slog.String("k", "v1")), b: slog.Group("g", slog.String("k", "v2"))},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clk := newFakeClock(t0)
			var buf bytes.Buffer
			inner := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})
			bh := newBackoffHandlerWithConfig(inner, backoffConfig{now: clk.Now})
			log := slog.New(bh)

			log.Warn("msg", tc.a)
			log.Warn("msg", tc.a) // duplicate of a: suppressed
			log.Warn("msg", tc.b) // distinct b: must emit

			lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
			if len(lines) != 2 {
				t.Fatalf("kind %s emitted %d lines, want 2:\n%s", tc.name, len(lines), buf.String())
			}
		})
	}
}

// TestBackoffHandlerNoOpWrappers verifies empty WithGroup and WithAttrs return
// the same handler and allocate no wrapper.
//
// VALIDATES: slog.Handler no-op identity for empty group name and empty attrs.
// PREVENTS: unnecessary handler cloning on empty WithGroup/WithAttrs calls.
func TestBackoffHandlerNoOpWrappers(t *testing.T) {
	var buf bytes.Buffer
	inner := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})
	bh := newBackoffHandler(inner)
	if bh.WithGroup("") != bh {
		t.Fatal("WithGroup(\"\") should return the same handler")
	}
	if bh.WithAttrs(nil) != bh {
		t.Fatal("WithAttrs(nil) should return the same handler")
	}
}

// TestBackoffHandlerOverflowClamp verifies extreme backoff durations clamp
// cleanly and do not overflow int64 to a negative duration.
//
// VALIDATES: overflow-safe interval doubling and quietWindow calculation near MaxInt64.
// PREVENTS: negative backoff durations from int64 overflow.
func TestBackoffHandlerOverflowClamp(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	var buf bytes.Buffer
	inner := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})
	bh := newBackoffHandlerWithConfig(inner, backoffConfig{
		initial: time.Duration(math.MaxInt64 / 2),
		max:     time.Duration(math.MaxInt64),
		now:     clk.Now,
	})

	got := doubleIntervalClamped(time.Duration(math.MaxInt64/2+1), time.Duration(math.MaxInt64))
	if got != time.Duration(math.MaxInt64) {
		t.Fatalf("doubleIntervalClamped = %v, want MaxInt64", got)
	}
	qw := bh.state.quietWindow(time.Duration(math.MaxInt64/2 + 1))
	if qw <= 0 {
		t.Fatalf("quietWindow overflowed to %v", qw)
	}
}

// TestLoggerUsesBackoffHandler verifies Logger() wires backoffHandler into its
// production handler chain so repeated warnings are suppressed in GlobalLogRing.
//
// VALIDATES: production Logger() entry point wires backoffHandler before ringHandler.
// PREVENTS: backoffHandler existing in isolation without being connected to Logger().
func TestLoggerUsesBackoffHandler(t *testing.T) {
	resetEnvCache(t, "ze.log.backoffwire", "ze.log")
	t.Setenv("ze.log.backoffwire", "warn")

	logger := Logger("backoffwire")
	if !logger.Enabled(context.Background(), slog.LevelWarn) {
		t.Fatal("expected WARN enabled")
	}

	msg := "backoff-wiring-probe-unique"
	countInRing := func() int {
		snap, err := GlobalLogRing().Snapshot(0, "warn", "backoffwire")
		if err != nil {
			t.Fatalf("Snapshot: %v", err)
		}
		n := 0
		for _, entry := range snap {
			if entry.Message == msg {
				n++
			}
		}
		return n
	}

	before := countInRing()
	for range 5 {
		logger.Warn(msg, "target", "82.219.4.30:123")
	}
	if got := countInRing() - before; got != 1 {
		t.Fatalf("GlobalLogRing delta = %d copies of %q, want 1", got, msg)
	}
}

// TestPluginLoggerUsesBackoffHandler verifies PluginLogger wraps its handler in
// backoffHandler across CLI-level, default-level, and env-level paths.
//
// VALIDATES: all three enabled PluginLogger construction paths wire backoffHandler.
// PREVENTS: external plugin processes flooding stderr when only Logger() had backoff.
func TestPluginLoggerUsesBackoffHandler(t *testing.T) {
	t.Run("cli_level", func(t *testing.T) {
		resetEnvCache(t, "ze.log.plugbackoff", "ze.log")
		l := PluginLogger("plugbackoff", "warn")
		if _, ok := l.Handler().(*backoffHandler); !ok {
			t.Fatalf("handler type = %T, want *backoffHandler", l.Handler())
		}
	})

	t.Run("default_level", func(t *testing.T) {
		resetEnvCache(t, "ze.log.plugbackoff", "ze.log")
		l := PluginLogger("plugbackoff", "")
		if _, ok := l.Handler().(*backoffHandler); !ok {
			t.Fatalf("handler type = %T, want *backoffHandler", l.Handler())
		}
	})

	t.Run("env_level", func(t *testing.T) {
		resetEnvCache(t, "ze.log.plugbackoff", "ze.log")
		t.Setenv("ze.log.plugbackoff", "err")
		l := PluginLogger("plugbackoff", "")
		if _, ok := l.Handler().(*backoffHandler); !ok {
			t.Fatalf("handler type = %T, want *backoffHandler", l.Handler())
		}
	})
}
