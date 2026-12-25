// Design: docs/architecture/diagnostics/production-diagnostics.md -- bounded LogRing memory and pending-syslog rotation
// Related: ring.go -- LogRing, newBoundedLogRing, PendingFor, AdvanceCursor, targetStats, PendingSnapshot

package slogutil

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: AC-11 -- LogRing enforces max-entries and max-memory bounds,
// evicts oldest debug/info entries before warn/error faults, tracks per-target
// pending and dropped counts, and returns pending entries chronologically.
// PREVENTS: offline syslog collector causing unbounded memory growth or info
// bursts evicting warn/error faults prematurely.
func TestLogRingMemoryBoundsAndPendingCursors(t *testing.T) {
	t.Run("max-entries evicts non-fault before fault and tracks dropped-count", func(t *testing.T) {
		r := newBoundedLogRing(8, DefaultBufferMaxMemory)
		r.registerSyslogTarget("192.0.2.100:514")
		r.registerSyslogTarget("192.0.2.101:514")

		// Record 3 faults followed by 10 info messages (total 13 > maxEntries 8).
		for i := range 3 {
			seq := r.append(LogEntry{
				Level:     levelError,
				Component: "bgp",
				Message:   "fault-" + strconv.Itoa(i),
			})
			// Online collector 1 flushes immediately.
			r.AdvanceCursor("192.0.2.100:514", seq)
		}
		for i := range 10 {
			seq := r.append(LogEntry{
				Level:     levelInfo,
				Component: "bgp",
				Message:   "info-" + strconv.Itoa(i),
			})
			r.AdvanceCursor("192.0.2.100:514", seq)
		}

		assert.Equal(t, 8, r.Len(), "ring must not exceed max-entries")

		// All 3 faults must survive because oldest non-faults evicted first.
		errs, err := r.Snapshot(0, "err", "")
		require.NoError(t, err)
		require.Len(t, errs, 3, "faults must not be evicted before info entries")
		assert.Equal(t, "fault-2", errs[0].Message)
		assert.Equal(t, "fault-0", errs[2].Message)

		// Online target has 0 pending and 0 dropped.
		pending1, dropped1, ok1 := r.targetStats("192.0.2.100:514")
		require.True(t, ok1)
		assert.Equal(t, 0, pending1)
		assert.Equal(t, uint64(0), dropped1)

		// Offline target has 8 pending and 5 dropped (13 logged - 8 retained).
		pending2, dropped2, ok2 := r.targetStats("192.0.2.101:514")
		require.True(t, ok2)
		assert.Equal(t, 8, pending2)
		assert.Equal(t, uint64(5), dropped2)

		// PendingFor returns retained entries in chronological (oldest-first) order.
		chronological, found := r.PendingFor("192.0.2.101:514", 0)
		require.True(t, found)
		require.Len(t, chronological, 8)
		for i := 1; i < len(chronological); i++ {
			assert.Greater(t, chronological[i].Seq, chronological[i-1].Seq, "PendingFor must be chronological")
		}
		assert.Equal(t, "fault-0", chronological[0].Message)
		assert.Equal(t, "info-9", chronological[len(chronological)-1].Message)
	})

	t.Run("max-memory enforces byte budget while preserving faults", func(t *testing.T) {
		const budget uint64 = 2048
		r := newBoundedLogRing(100, budget)
		r.registerSyslogTarget("collector.offline:514")

		r.append(LogEntry{
			Level:     levelWarn,
			Component: "bgp.peer",
			Message:   "kept-warning",
		})
		r.append(LogEntry{
			Level:     levelError,
			Component: "bgp.peer",
			Message:   "kept-error",
		})

		payload := strings.Repeat("x", 300)
		for i := range 20 {
			r.append(LogEntry{
				Level:     levelInfo,
				Component: "bgp.peer",
				Message:   "burst-" + strconv.Itoa(i) + "-" + payload,
			})
		}

		assert.LessOrEqual(t, r.approxBytes(), budget, "retained bytes must stay within max-memory budget")

		warns, err := r.Snapshot(0, "warn", "")
		require.NoError(t, err)
		require.Len(t, warns, 1)
		assert.Equal(t, "kept-warning", warns[0].Message)

		errs, err := r.Snapshot(0, "err", "")
		require.NoError(t, err)
		require.Len(t, errs, 1)
		assert.Equal(t, "kept-error", errs[0].Message)

		pending, dropped, ok := r.targetStats("collector.offline:514")
		require.True(t, ok)
		assert.Equal(t, r.Len(), pending)
		assert.Positive(t, dropped, "evicted info entries must increment dropped-count")
	})

	t.Run("PendingSnapshot filters by host without port and rejects unknown host", func(t *testing.T) {
		r := newBoundedLogRing(64, DefaultBufferMaxMemory)
		r.registerSyslogTarget("192.0.2.100:514")
		r.registerSyslogTarget("192.0.2.101:514")

		seq1 := r.append(LogEntry{Level: levelInfo, Component: "bgp", Message: "first"})
		r.AdvanceCursor("192.0.2.100:514", seq1)
		r.append(LogEntry{Level: levelWarn, Component: "bgp", Message: "second"})

		entries, pending, dropped, err := r.PendingSnapshot(0, "", "", "", "192.0.2.100")
		require.NoError(t, err)
		assert.Equal(t, 1, pending)
		assert.Equal(t, uint64(0), dropped)
		require.Len(t, entries, 1)
		assert.Equal(t, "second", entries[0].Message)

		entries2, pending2, _, err := r.PendingSnapshot(0, "", "", "", "192.0.2.101")
		require.NoError(t, err)
		assert.Equal(t, 2, pending2)
		require.Len(t, entries2, 2)
		assert.Equal(t, "second", entries2[0].Message)
		assert.Equal(t, "first", entries2[1].Message)

		_, _, _, err = r.PendingSnapshot(0, "", "", "", "192.0.2.250")
		require.ErrorIs(t, err, ErrUnknownSyslogTarget)
	})
}
