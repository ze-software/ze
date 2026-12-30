// Design: docs/architecture/hub-architecture.md -- reload host mutation deferral and SIGHUP worker shutdown
// Related: main_reload.go -- runReloadContext, handleSIGHUPReload

package hub

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	zeconfig "github.com/ze-software/ze/internal/component/config"
)

// TestHandleSIGHUPReloadExitsOnContextCancelAndChannelClose proves that
// handleSIGHUPReload terminates cleanly and closes done when either its context
// is canceled or reloadCh is closed, preventing goroutine leaks on early
// startup failure or normal shutdown.
//
// VALIDATES: handleSIGHUPReload selects on ctx.Done() as well as reloadCh.
// PREVENTS: an idle SIGHUP worker leaking when startup fails before waitLoop
// closes reloadCh.
func TestHandleSIGHUPReloadExitsOnContextCancelAndChannelClose(t *testing.T) {
	t.Run("context cancel while idle", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		reloadCh := make(chan os.Signal, 1)
		done := make(chan struct{})
		var loads atomic.Int32
		load := func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
			loads.Add(1)
			return nil, nil, nil, nil
		}

		go handleSIGHUPReload(ctx, reloadCh, done, &sync.Mutex{}, nil, nil, nil, nil, "", load, nil, nil)
		cancel()

		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("handleSIGHUPReload did not exit after context cancellation")
		}
		assert.Equal(t, int32(0), loads.Load())
	})

	t.Run("channel close while context live", func(t *testing.T) {
		reloadCh := make(chan os.Signal, 1)
		done := make(chan struct{})
		var loads atomic.Int32
		load := func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
			loads.Add(1)
			return nil, nil, nil, nil
		}

		go handleSIGHUPReload(t.Context(), reloadCh, done, &sync.Mutex{}, nil, nil, nil, nil, "", load, nil, nil)
		close(reloadCh)

		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("handleSIGHUPReload did not exit after reloadCh close")
		}
		assert.Equal(t, int32(0), loads.Load())
	})

	t.Run("canceled context ignores queued signal", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		reloadCh := make(chan os.Signal, 1)
		reloadCh <- syscall.SIGHUP
		done := make(chan struct{})
		var loads atomic.Int32
		load := func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
			loads.Add(1)
			return nil, nil, nil, nil
		}

		go handleSIGHUPReload(ctx, reloadCh, done, &sync.Mutex{}, nil, nil, nil, nil, "", load, nil, nil)

		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("handleSIGHUPReload did not exit with canceled context")
		}
		assert.Equal(t, int32(0), loads.Load())
	})
}
