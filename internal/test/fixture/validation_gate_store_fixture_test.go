package fixture

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// gateEmitCall is one announcement a test's emitter received.
type gateEmitCall struct {
	namespace, eventType, direction, peerAddress, event string
	bounded                                             bool
}

// TestAnnounceValidationGate drives the store's order of signals with an
// emitter that stands for the daemon.
//
// VALIDATES: the ready file exists before the wait, nothing is announced before
// the go file, the announcement is the enabled gate with the eligibility
// command, and the done file exists only once the announcement was applied.
// PREVENTS: a .ci that queries a gate bgp-rib never recorded, which would pass
// on the refusal of a gate that does not exist.
func TestAnnounceValidationGate(t *testing.T) {
	files := func(t *testing.T) validationGateFiles {
		t.Helper()
		dir := t.TempDir()
		return validationGateFiles{
			proceed: filepath.Join(dir, "go"), ready: filepath.Join(dir, "ready"), done: filepath.Join(dir, "done"),
		}
	}

	t.Run("announced", func(t *testing.T) {
		signals := files(t)
		require.NoError(t, os.WriteFile(signals.proceed, nil, 0o600))
		var calls []gateEmitCall
		require.NoError(t, announceValidationGate(t.Context(),
			func(ctx context.Context, namespace, eventType, direction, peerAddress, event string) (int, error) {
				assert.FileExists(t, signals.ready)
				assert.NoFileExists(t, signals.done, "done before the announcement was applied")
				_, bounded := ctx.Deadline()
				calls = append(calls, gateEmitCall{namespace, eventType, direction, peerAddress, event, bounded})
				return 1, nil
			}, signals))
		assert.Equal(t, []gateEmitCall{{
			namespace: "bgp-rib", eventType: "validation-gate",
			event: `{"enabled":true,"command":"request bgp adj-rib-in eligibility"}`, bounded: true,
		}}, calls)
		assert.FileExists(t, signals.done)
	})

	t.Run("not applied", func(t *testing.T) {
		signals := files(t)
		require.NoError(t, os.WriteFile(signals.proceed, nil, 0o600))
		err := announceValidationGate(t.Context(), func(context.Context, string, string, string, string, string) (int, error) {
			return 0, errors.New("no receiver")
		}, signals)
		require.ErrorContains(t, err, "no receiver")
		assert.NoFileExists(t, signals.done)
	})

	t.Run("never told to go", func(t *testing.T) {
		signals := files(t)
		ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
		defer cancel()
		err := announceValidationGate(ctx, func(context.Context, string, string, string, string, string) (int, error) {
			t.Error("announced with no go file")
			return 0, nil
		}, signals)
		require.ErrorContains(t, err, "never appeared")
		assert.FileExists(t, signals.ready)
		assert.NoFileExists(t, signals.done)
	})

	t.Run("arguments", func(t *testing.T) {
		require.EqualError(t, validationGateStore(t.Context(), []string{"go", "ready"}), validationGateStoreUsage)
	})
}
