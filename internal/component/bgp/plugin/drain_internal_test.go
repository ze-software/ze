// Design: docs/architecture/update-building.md — BGP plugin OnDrain handler and budget bound
// Related: drain.go — handleBGPDrain, verifyBGPDrainOnShutdown

package plugin

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type stubDrainReactorHandle struct {
	registry.BGPReactorHandle
	wait      time.Duration
	calls     int
	lastWait  time.Duration
	lastGen   uint64
	lastDead  time.Time
	returnErr error
}

func (s *stubDrainReactorHandle) DrainOnShutdown() time.Duration {
	return s.wait
}

func (s *stubDrainReactorHandle) RunStopDrain(_ context.Context, generation uint64, waitDuration time.Duration, deadline time.Time) error {
	s.calls++
	s.lastGen = generation
	s.lastWait = waitDuration
	s.lastDead = deadline
	return s.returnErr
}

// TestHandleBGPDrainKinds verifies handleBGPDrain dispatches stop-kind with
// positive wait to RunStopDrain, returns immediately on restart-kind (RFC 4724)
// and zero wait, and refuses unspecified or unknown drain kinds.
//
// VALIDATES: AC-7, AC-13: restart replies immediately without stop-drain; zero
// wait replies immediately; stop-kind runs RunStopDrain; invalid kinds fail.
// PREVENTS: running RFC 8326 stop-drain on a Graceful Restart or silently
// guessing an unknown DrainKind.
func TestHandleBGPDrainKinds(t *testing.T) {
	deadline := time.Now().Add(10 * time.Second)

	t.Run("restart replies immediately without invoking RunStopDrain", func(t *testing.T) {
		h := &stubDrainReactorHandle{wait: 5 * time.Second}
		err := handleBGPDrain(t.Context(), rpc.DrainInput{Kind: rpc.DrainKindRestart, Deadline: deadline}, h)
		require.NoError(t, err)
		assert.Zero(t, h.calls, "restart must not invoke RunStopDrain")
	})

	t.Run("stop with zero wait replies immediately", func(t *testing.T) {
		h := &stubDrainReactorHandle{wait: 0}
		err := handleBGPDrain(t.Context(), rpc.DrainInput{Kind: rpc.DrainKindStop, Deadline: deadline}, h)
		require.NoError(t, err)
		assert.Zero(t, h.calls, "zero drain-on-shutdown must not invoke RunStopDrain")
	})

	t.Run("stop with positive wait invokes RunStopDrain", func(t *testing.T) {
		h := &stubDrainReactorHandle{wait: 15 * time.Second}
		err := handleBGPDrain(t.Context(), rpc.DrainInput{Kind: rpc.DrainKindStop, Deadline: deadline}, h)
		require.NoError(t, err)
		assert.Equal(t, 1, h.calls)
		assert.Equal(t, 15*time.Second, h.lastWait)
		assert.Equal(t, deadline, h.lastDead)
	})

	t.Run("unspecified and unknown kinds refused", func(t *testing.T) {
		h := &stubDrainReactorHandle{wait: 5 * time.Second}
		require.Error(t, handleBGPDrain(t.Context(), rpc.DrainInput{Kind: rpc.DrainKindUnspecified}, h))
		require.Error(t, handleBGPDrain(t.Context(), rpc.DrainInput{Kind: rpc.DrainKind(99)}, h))
		assert.Zero(t, h.calls)
	})
}

// TestVerifyBGPDrainOnShutdown verifies the plugin's OnConfigVerify budget
// check refuses values above bgpDrainBudgetSeconds and non-numeric values with
// an opererr naming the leaf, value, budget, and fix.
//
// VALIDATES: AC-5 at the BGP plugin's OnConfigVerify boundary.
// PREVENTS: accepting an over-budget drain-on-shutdown before a reactor exists.
func TestVerifyBGPDrainOnShutdown(t *testing.T) {
	over := bgpDrainBudgetSeconds + 1
	err := verifyBGPDrainOnShutdown(map[string]any{"drain-on-shutdown": float64(over)})
	require.Error(t, err)
	var opErr *opererr.Error
	require.True(t, errors.As(err, &opErr))
	assert.Contains(t, err.Error(), "bgp drain-on-shutdown")
	assert.Contains(t, err.Error(), strconv.Itoa(over))
	assert.Contains(t, err.Error(), strconv.Itoa(bgpDrainBudgetSeconds))
	assert.Contains(t, opErr.Fix(), "set bgp drain-on-shutdown "+strconv.Itoa(bgpDrainBudgetSeconds))

	require.Error(t, verifyBGPDrainOnShutdown(map[string]any{"drain-on-shutdown": -1}))
	require.Error(t, verifyBGPDrainOnShutdown(map[string]any{"drain-on-shutdown": "not-a-number"}))
	require.NoError(t, verifyBGPDrainOnShutdown(map[string]any{"drain-on-shutdown": "0"}))
	require.NoError(t, verifyBGPDrainOnShutdown(map[string]any{"drain-on-shutdown": strconv.Itoa(bgpDrainBudgetSeconds)}))
	require.NoError(t, verifyBGPDrainOnShutdown(map[string]any{}))
}
