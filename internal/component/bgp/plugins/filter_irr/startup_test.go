// Design: docs/architecture/bgp/filter-irr.md -- the first full read at startup
// Related: stored_test.go -- the store the reader sees

package filter_irr

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/core/env"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// stalledInterest holds the write after the lists have been published.
type stalledInterest struct {
	*fakeConsumerState
	resume chan struct{}
}

func (s stalledInterest) StatePut(ctx context.Context, key string, data []byte) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.resume:
		return s.fakeConsumerState.StatePut(ctx, key, data)
	}
}

// VALIDATES: AC-20. Startup waits for the full read, even with a notice queued
// before startup, and can return while the interest write is still blocked.
// PREVENTS: the first UPDATE being rejected before the stored list arrives.
func TestIRRStartupWaitsForStoredLists(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		var workers sync.WaitGroup
		defer workers.Wait()
		defer cancel()
		state := newFakeConsumerState()
		notice := state.storeList(t, "AS-OTHER", "192.0.2.0/24")
		state.storeList(t, "AS-TEST", prefixOne)
		state.busy = make(chan struct{})
		plug := storedPlugin(state, map[uint32]string{boundASN: "AS-TEST"})
		plug.reader.state = stalledInterest{state, make(chan struct{})}
		plug.reader.notice(notice)
		ready := make(chan struct{})
		go func() {
			plug.reader.start(ctx, &workers)
			close(ready)
		}()
		synctest.Wait()
		select {
		case <-ready:
			t.Error("startup returned while the store was still blocked")
		default:
		}
		close(state.busy)
		synctest.Wait()
		select {
		case <-ready:
			assert.Equal(t, sdk.FilterAccept, announceFor(plug, "65001", prefixOne))
			assert.Equal(t, sdk.FilterReject, announceFor(plug, "65001", "192.0.2.0/24"))
		default:
			t.Error("startup still waiting after publication")
		}
	})
}

// VALIDATES: AC-20. A stalled read leaves half the startup stage for the
// readiness reply. Missing lists reject until the same worker catches up.
func TestIRRStartupBoundsBlockedRead(t *testing.T) {
	t.Run("short stage", func(t *testing.T) { checkBlockedRead(t, "800ms", 400*time.Millisecond) })
	t.Run("no deadline", func(t *testing.T) { checkBlockedRead(t, "0s", 2500*time.Millisecond) })
	t.Run("negative", func(t *testing.T) { checkBlockedRead(t, "-1s", 2500*time.Millisecond) })
}

func checkBlockedRead(t *testing.T, stage string, wait time.Duration) {
	t.Helper()
	t.Cleanup(env.ResetCache)
	t.Setenv("ZE_PLUGIN_STAGE_TIMEOUT", stage)
	env.ResetCache()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		var workers sync.WaitGroup
		defer workers.Wait()
		defer cancel()
		state := newFakeConsumerState()
		state.storeList(t, "AS-TEST", prefixOne)
		state.busy = make(chan struct{})
		plug := storedPlugin(state, map[uint32]string{boundASN: "AS-TEST"})
		began := time.Now()
		plug.reader.start(ctx, &workers)
		assert.Equal(t, wait, time.Since(began))
		assert.Equal(t, sdk.FilterReject, announceFor(plug, "65001", prefixOne))
		close(state.busy)
		synctest.Wait()
		assert.Equal(t, sdk.FilterAccept, announceFor(plug, "65001", prefixOne))
	})
}

// VALIDATES: a private restore starts the reader without publishing ordinary
// data or waiting for a read the restore forbids.
func TestIRRStartupSkipsPrivateRestore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		var workers sync.WaitGroup
		defer workers.Wait()
		defer cancel()
		state := newFakeConsumerState()
		plug := storedPlugin(state, map[uint32]string{boundASN: "AS-TEST"})
		plug.restore.PrivateStart()
		began := time.Now()
		plug.reader.start(ctx, &workers)
		synctest.Wait()
		assert.Zero(t, time.Since(began))
		assert.Zero(t, state.readCount())
	})
}
