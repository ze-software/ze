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
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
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
	t.Run("tiny stage clamped to 1ms", func(t *testing.T) { checkBlockedRead(t, "1ns", time.Millisecond) })
	t.Run("large stage clamped to 30s", func(t *testing.T) { checkBlockedRead(t, "10m", 30*time.Second) })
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

// recordingIssuePublisher captures RaiseIssue and ClearIssue calls for
// startup timeout visibility assertions.
type recordingIssuePublisher struct {
	mu      sync.Mutex
	raised  []sdk.Issue
	cleared []string
}

func (p *recordingIssuePublisher) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	p.mu.Lock()
	p.raised = append(p.raised, issue)
	p.mu.Unlock()
	return nil
}

func (p *recordingIssuePublisher) ClearIssue(_ context.Context, code, subject string) error {
	p.mu.Lock()
	p.cleared = append(p.cleared, code+"/"+subject)
	p.mu.Unlock()
	return nil
}

func (p *recordingIssuePublisher) snapshot() ([]sdk.Issue, []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	raised := make([]sdk.Issue, len(p.raised))
	copy(raised, p.raised)
	cleared := make([]string, len(p.cleared))
	copy(cleared, p.cleared)
	return raised, cleared
}

// VALIDATES: when the initial stored-list read exceeds its startup wait budget,
// listMissingFindings reports doctor-bgp-irr-list-missing even with attempts==0
// and raises the warning on plug.issues; once the read finishes and publishes,
// both the doctor finding and the report-bus warning clear.
// PREVENTS: a wedged initial store read failing closed silently in ze doctor
// and show warnings.
func TestIRRStartupTimeoutReportsDoctorAndIssueUntilPublished(t *testing.T) {
	t.Cleanup(env.ResetCache)
	t.Setenv("ZE_PLUGIN_STAGE_TIMEOUT", "400ms")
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
		pub := &recordingIssuePublisher{}
		q := issuequeue.Start(pub)
		defer q.Stop()
		plug.issues = q

		plug.reader.start(ctx, &workers)
		assert.True(t, plug.startupTimedOut.Load(), "startupTimedOut must be set after timer expiry")

		// While the first read is still wedged (attempts == 0), doctor MUST report
		// codeIRRListMissing rather than skipping it.
		findings := plug.listMissingFindings()
		require.Len(t, findings, 1)
		assert.Equal(t, codeIRRListMissing, findings[0].Code)
		assert.Contains(t, findings[0].Message, "timed out")

		q.Flush()
		raised, cleared := pub.snapshot()
		require.Len(t, raised, 1)
		assert.Equal(t, codeIRRListMissing, raised[0].Code)
		assert.Equal(t, startupListMissingSubject, raised[0].Subject)
		assert.Empty(t, cleared)

		// Unblocking storage publishes the list, clears startupTimedOut, clears
		// the doctor finding, and clears the report-bus warning.
		close(state.busy)
		synctest.Wait()
		assert.False(t, plug.startupTimedOut.Load(), "startupTimedOut must clear once first read publishes")
		assert.Empty(t, plug.listMissingFindings())
		q.Flush()
		_, cleared = pub.snapshot()
		assert.Equal(t, []string{codeIRRListMissing + "/" + startupListMissingSubject}, cleared)
	})
}

// VALIDATES: a live restore taking ownership during storeReader.start unblocks
// start immediately without waiting out the startup timer, setting
// startupTimedOut, or raising a false doctor-bgp-irr-list-missing warning.
// PREVENTS: live restore racing startup causing a false timeout stall and
// spurious warning.
func TestIRRStartupUnblocksImmediatelyOnLiveRestore(t *testing.T) {
	t.Cleanup(env.ResetCache)
	t.Setenv("ZE_PLUGIN_STAGE_TIMEOUT", "10s")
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
		pub := &recordingIssuePublisher{}
		q := issuequeue.Start(pub)
		defer q.Stop()
		plug.issues = q

		staged := newFakeConsumerState()
		staged.storeList(t, "AS-RESTORE", prefixOne)
		require.NoError(t, plug.prepareRestore(ctx, "restore-1", parseIRRConfig(irrConfigFor("AS-RESTORE")), staged))

		began := time.Now()
		ready := make(chan struct{})
		go func() {
			plug.reader.start(ctx, &workers)
			close(ready)
		}()
		synctest.Wait()

		// Live restore takes ownership while storeReader.start is waiting on
		// the blocked initial read.
		require.NoError(t, plug.applyRestore(ctx, "restore-1"))
		require.NoError(t, plug.commitRestore(ctx, "restore-1"))
		synctest.Wait()

		select {
		case <-ready:
			assert.Zero(t, time.Since(began), "start must unblock immediately when live restore takes over")
		default:
			close(state.busy)
			t.Fatal("storeReader.start stayed blocked after live restore took ownership")
		}
		assert.False(t, plug.startupTimedOut.Load())
		q.Flush()
		raised, _ := pub.snapshot()
		assert.Empty(t, raised, "live restore takeover must not raise a false startup timeout warning")
		close(state.busy)
	})
}
