// Design: docs/architecture/api/process-protocol.md -- captured event settlement.
// Related: emit_event_applied.go -- EmitEngineEventApplied, applicationRefusal
// Related: emit_event_applied_test.go -- newAppliedEmitter, the processes used here

package server

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/opererr"
)

const engineUnheardEventType = "unheard"

var _ = events.RegisterSignal(appliedEventNamespace, engineUnheardEventType)

// TestEngineEventAppliedJoinsSubscribers emits from the engine to a plugin that
// defers its work.
//
// VALIDATES: the call returns after the handler and the settlement ran, and at
// once for an event nobody subscribes to.
// PREVENTS: the engine purging routes while a plugin still drops its own copy,
// and a purge refused because no plugin retains anything.
func TestEngineEventAppliedJoinsSubscribers(t *testing.T) {
	for _, typed := range []bool{true, false} {
		t.Run(map[bool]string{true: "typed", false: "framed"}[typed], func(t *testing.T) {
			var handled, settled atomic.Int64
			host, _ := newAppliedEmitter(t, typed, false,
				func(string) error { handled.Add(1); return nil },
				func(context.Context) error { settled.Store(handled.Load()); return nil })
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			require.NoError(t, host.EmitEngineEventApplied(ctx, appliedEventNamespace, appliedEventType, nil))
			require.Equal(t, int64(1), settled.Load(), "the settlement follows the handler")
			require.NoError(t, host.EmitEngineEventApplied(ctx, appliedEventNamespace, engineUnheardEventType, nil))
			require.Equal(t, int64(1), handled.Load())
			require.Error(t, host.EmitEngineEventApplied(ctx, appliedEventNamespace, "never-registered", nil))
		})
	}
}

// TestEngineEventAppliedRetriesARefusedSettlement has the plugin refuse its
// deferred work once.
//
// VALIDATES: the refusal reaches the engine, and the next event succeeds.
// PREVENTS: a transient refusal that lasts for the life of the plugin.
func TestEngineEventAppliedRetriesARefusedSettlement(t *testing.T) {
	for _, typed := range []bool{true, false} {
		t.Run(map[bool]string{true: "typed", false: "framed"}[typed], func(t *testing.T) {
			var attempts atomic.Int64
			host, _ := newAppliedEmitter(t, typed, false, func(string) error { return nil }, func(context.Context) error {
				if attempts.Add(1) == 1 {
					return errors.New("a store kept its rows")
				}
				return nil
			})
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			err := host.EmitEngineEventApplied(ctx, appliedEventNamespace, appliedEventType, nil)
			require.ErrorContains(t, err, "a store kept its rows")
			refusal, operator := errors.AsType[*opererr.Error](err)
			require.True(t, operator)
			require.Equal(t, "ze request quiesce", refusal.Fix())
			require.NoError(t, host.EmitEngineEventApplied(ctx, appliedEventNamespace, appliedEventType, nil))
		})
	}
}

// TestEngineEventAppliedNamesTheRestart has the plugin fail to apply one event,
// which its process keeps until it is replaced.
//
// VALIDATES: the engine's refusal of that event, and of the next one the plugin
// does apply, names the restart of that plugin. A plugin that emits gets the
// text it had.
// PREVENTS: `ze request quiesce` printed for a failure it cannot clear.
func TestEngineEventAppliedNamesTheRestart(t *testing.T) {
	for _, typed := range []bool{true, false} {
		t.Run(map[bool]string{true: "typed", false: "framed"}[typed], func(t *testing.T) {
			var calls atomic.Int64
			host, emitter := newAppliedEmitter(t, typed, false, func(string) error {
				if calls.Add(1) == 1 {
					return errors.New("the event was not applied")
				}
				return nil
			}, nil)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			for _, attempt := range []string{"the failed event", "the next event"} {
				err := host.EmitEngineEventApplied(ctx, appliedEventNamespace, appliedEventType, nil)
				refusal, operator := errors.AsType[*opererr.Error](err)
				require.True(t, operator, "%s: %v", attempt, err)
				require.Equal(t, "ze request plugin restart applied-consumer", refusal.Fix(), attempt)
			}
			require.Equal(t, int64(2), calls.Load())
			_, err := emitter.EmitEventApplied(ctx, appliedEventNamespace, appliedEventType, "", "", "null")
			require.ErrorContains(t, err, "ze request quiesce")
			require.NotContains(t, err.Error(), "plugin restart")
		})
	}
}
