// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- link-hold marking gate and flush hooks
// Related: backend.go -- LinkHoldBackend optional interface
// Related: registry.go -- applyMerged, settleConfigRegistrationOnApply, FlushAllTables
// Related: reconcile_pass.go -- applyOnce, reportLinkHoldOutcome

package firewall

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

type linkHoldCompleteEvent struct {
	ticket        int
	mayMark       bool
	isConfigApply bool
}

type linkHoldOutcomeEvent struct {
	err                    error
	reachedApply           bool
	isConfigApply          bool
	hasPriorAcceptedConfig bool
}

// recordingLinkHoldBackend wraps scriptedBackend and implements LinkHoldBackend
// to record every marking-gate, flush, and outcome callback in order.
type recordingLinkHoldBackend struct {
	scriptedBackend
	hookMu        sync.Mutex
	nextTicket    int
	completeErr   error
	waitingLinks  []string
	releaseOnMark bool
	disconnected  func(error) bool
	completes     []linkHoldCompleteEvent
	flushes       int
	outcomes      []linkHoldOutcomeEvent
	allOutcomes   []LinkHoldPassOutcome
	prepareOrder  []string
}

var _ LinkHoldBackend = (*recordingLinkHoldBackend)(nil)

func (b *recordingLinkHoldBackend) PrepareLinkHoldApply() any {
	b.hookMu.Lock()
	defer b.hookMu.Unlock()
	b.nextTicket++
	b.prepareOrder = append(b.prepareOrder, "prepare")
	return b.nextTicket
}

func (b *recordingLinkHoldBackend) CompleteLinkHoldApply(ticket any, mayMark, isConfigApply bool) error {
	b.hookMu.Lock()
	defer b.hookMu.Unlock()
	id, _ := ticket.(int)
	b.completes = append(b.completes, linkHoldCompleteEvent{
		ticket:        id,
		mayMark:       mayMark,
		isConfigApply: isConfigApply,
	})
	b.prepareOrder = append(b.prepareOrder, "complete")
	if b.releaseOnMark && mayMark && b.completeErr == nil {
		b.waitingLinks = nil
	}
	return b.completeErr
}

func (b *recordingLinkHoldBackend) OnLinkHoldFlush() {
	b.hookMu.Lock()
	defer b.hookMu.Unlock()
	b.flushes++
	b.prepareOrder = append(b.prepareOrder, "flush")
}

func (b *recordingLinkHoldBackend) WaitingLinkNames() []string {
	b.hookMu.Lock()
	defer b.hookMu.Unlock()
	if len(b.waitingLinks) == 0 {
		return nil
	}
	out := make([]string, len(b.waitingLinks))
	copy(out, b.waitingLinks)
	return out
}

func (b *recordingLinkHoldBackend) IsLinkHoldDisconnected(err error) bool {
	b.hookMu.Lock()
	fn := b.disconnected
	b.hookMu.Unlock()
	if fn == nil {
		return false
	}
	return fn(err)
}

func (b *recordingLinkHoldBackend) OnLinkHoldApplyOutcome(outcome LinkHoldPassOutcome) {
	b.hookMu.Lock()
	defer b.hookMu.Unlock()
	b.allOutcomes = append(b.allOutcomes, outcome)
	cause := outcome.Err
	if cause == nil {
		cause = outcome.RaiseErr
	}
	if cause == nil {
		return
	}
	b.outcomes = append(b.outcomes, linkHoldOutcomeEvent{
		err:                    cause,
		reachedApply:           outcome.ReachedApply,
		isConfigApply:          outcome.IsConfigApply,
		hasPriorAcceptedConfig: outcome.HasPriorAcceptedConfig,
	})
}

func (b *recordingLinkHoldBackend) setWaitingLinks(names ...string) {
	b.hookMu.Lock()
	defer b.hookMu.Unlock()
	b.waitingLinks = append([]string(nil), names...)
}

func (b *recordingLinkHoldBackend) setDisconnected(fn func(error) bool) {
	b.hookMu.Lock()
	defer b.hookMu.Unlock()
	b.disconnected = fn
}

func (b *recordingLinkHoldBackend) allOutcomesSnapshot() []LinkHoldPassOutcome {
	b.hookMu.Lock()
	defer b.hookMu.Unlock()
	return append([]LinkHoldPassOutcome(nil), b.allOutcomes...)
}

func (b *recordingLinkHoldBackend) snapshot() ([]linkHoldCompleteEvent, int, []linkHoldOutcomeEvent) {
	b.hookMu.Lock()
	defer b.hookMu.Unlock()
	completes := append([]linkHoldCompleteEvent(nil), b.completes...)
	outcomes := append([]linkHoldOutcomeEvent(nil), b.outcomes...)
	return completes, b.flushes, outcomes
}

func (b *recordingLinkHoldBackend) setCompleteErr(err error) {
	b.hookMu.Lock()
	defer b.hookMu.Unlock()
	b.completeErr = err
}

func installLinkHoldBackend(t *testing.T, name string) *recordingLinkHoldBackend {
	t.Helper()
	b := &recordingLinkHoldBackend{}
	installBackend(t, name, b)
	return b
}

// VALIDATES: AC-10 -- passes before this engine start registered its
// configuration (and fallback passes where the configuration tables were
// refused with no earlier accepted configuration) receive mayMark=false;
// configuring the backend with zero operator tables counts as registered and
// sets mayMark=true; a fallback to an earlier accepted configuration sets
// mayMark=true.
// PREVENTS: another owner's apply releasing VPP links before the operator's
// firewall configuration has taken part in a successful apply.
func TestLinksWaitForTheConfiguredTables(t *testing.T) {
	const backendName = "link-hold-ac10"
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	b := installLinkHoldBackend(t, backendName)

	// 1. Before engine registers its configuration: other owner and ReapplyBackend get mayMark=false.
	_, err := ApplyTables("copp", []Table{inetTable("ze_copp")})
	require.NoError(t, err)
	require.NoError(t, ReapplyBackend(backendName))

	completes, _, outcomes := b.snapshot()
	require.Len(t, completes, 2)
	require.False(t, completes[0].mayMark, "other owner before engine config must not mark")
	require.False(t, completes[0].isConfigApply)
	require.False(t, completes[1].mayMark, "ReapplyBackend before engine config must not mark")
	require.Empty(t, outcomes)

	// 2. Engine starts with backend configured and ZERO operator tables -> mayMark=true.
	var activeCfg atomic.Pointer[firewallConfig]
	zeroTableSections := []sdk.ConfigSection{
		{Root: ConfigRoot, Data: fmt.Sprintf(`{"firewall":{"backend":%q}}`, backendName)},
	}
	require.NoError(t, configureAtStart(zeroTableSections, &activeCfg, nil, slogutil.DiscardLogger()))
	_, err = ApplyTables("copp", []Table{inetTable("ze_copp")})
	require.NoError(t, err)

	completes, _, _ = b.snapshot()
	require.Len(t, completes, 4)
	require.True(t, completes[2].mayMark, "zero-table engine start must mark")
	require.True(t, completes[2].isConfigApply)
	require.True(t, completes[3].mayMark, "pass after engine start must mark")
	require.False(t, completes[3].isConfigApply)

	// 3. Queued/unanswered first config (no prior accepted config) refused on next pass ->
	// fallback succeeds without config tables, must NOT mark, notifies refusal, and resets
	// configRegistered so a third pass also gets mayMark=false.
	resetTables()
	b.script(takesWithoutAnswer)
	_, err = applyPass(reconcilePass{
		candidate:     map[string][]Table{ConfigRoot: {inetTable("ze_badcfg")}},
		keep:          keepUnlessRefused,
		isConfigApply: true,
	})
	require.ErrorIs(t, err, ErrKernelTimeout)

	b.script(refuses("badcfg"))
	res, err := ApplyTables("flowspec", []Table{inetTable("ze_flowspec")})
	require.NoError(t, err)
	require.Equal(t, ReconcileApplied, res)

	// Another pass after that dropped config still must not mark.
	b.script(nil)
	_, err = ApplyTables("flowspec", []Table{inetTable("ze_flowspec")})
	require.NoError(t, err)

	completes, _, outcomes = b.snapshot()
	require.Len(t, completes, 6)
	require.False(t, completes[4].mayMark, "fallback with no prior accepted config must not mark")
	require.False(t, completes[5].mayMark, "pass after refused first config must not mark")
	require.Len(t, outcomes, 2)
	require.ErrorIs(t, outcomes[0].err, ErrKernelTimeout)
	require.False(t, outcomes[0].hasPriorAcceptedConfig)
	require.ErrorIs(t, outcomes[1].err, errTestRefusal)
	require.False(t, outcomes[1].hasPriorAcceptedConfig)

	// 4. Accepted config followed by an unanswered new config that VPP refuses ->
	// fallback restores the prior accepted config and MUST mark (mayMark=true).
	require.NoError(t, registerConfigTables(&firewallConfig{
		Configured: true,
		Backend:    backendName,
		Tables:     []Table{inetTable("ze_goodcfg")},
	}))
	b.script(takesWithoutAnswer)
	_, err = applyPass(reconcilePass{
		candidate:     map[string][]Table{ConfigRoot: {inetTable("ze_badnext")}},
		keep:          keepUnlessRefused,
		isConfigApply: true,
	})
	require.ErrorIs(t, err, ErrKernelTimeout)

	b.script(refuses("badnext"))
	res, err = ApplyTables("flowspec", []Table{inetTable("ze_flowspec")})
	require.NoError(t, err)
	require.Equal(t, ReconcileApplied, res)

	completes, _, _ = b.snapshot()
	require.Len(t, completes, 8)
	require.True(t, completes[6].mayMark, "initial accepted config must mark")
	require.True(t, completes[7].mayMark, "fallback to prior accepted config must mark")
}

// VALIDATES: AC-16 -- FlushAllTables notifies OnLinkHoldFlush, never calls
// CompleteLinkHoldApply, and resets configRegistered so readmitFlushedTables
// and passes of other owners cannot mark links until the restarted engine
// registers its configuration again.
// PREVENTS: a firewall plugin restart releasing links before the restarted
// engine has applied the operator's firewall rules.
func TestFlushDropsEveryMark(t *testing.T) {
	const backendName = "link-hold-ac16"
	b := installLinkHoldBackend(t, backendName)

	var activeCfg atomic.Pointer[firewallConfig]
	sections := []sdk.ConfigSection{
		{Root: ConfigRoot, Data: fmt.Sprintf(`{"firewall":{"backend":%q,"table":{"edge":{"family":"inet","chain":{"in":{"type":"filter","hook":"input","priority":"0","policy":"drop"}}}}}}`, backendName)},
	}
	require.NoError(t, configureAtStart(sections, &activeCfg, nil, slogutil.DiscardLogger()))
	_, err := ApplyTables("copp", []Table{inetTable("ze_copp")})
	require.NoError(t, err)

	completes, flushes, _ := b.snapshot()
	require.Len(t, completes, 2)
	require.True(t, completes[0].mayMark)
	require.True(t, completes[1].mayMark)
	require.Equal(t, 0, flushes)

	// Flush drops marks and clears configRegistered without invoking CompleteLinkHoldApply.
	require.NoError(t, FlushAllTables())
	completes, flushes, outcomes := b.snapshot()
	require.Len(t, completes, 2, "FlushAllTables must not call CompleteLinkHoldApply")
	require.Equal(t, 1, flushes)
	require.Empty(t, outcomes)

	// Readmitted other-owner tables and a direct pass by another owner must NOT mark
	// before the engine registers its configuration again.
	require.True(t, readmitFlushedTables())
	require.NoError(t, ApplyAll())
	_, err = ApplyTables("ddos", []Table{inetTable("ze_ddos")})
	require.NoError(t, err)

	completes, _, _ = b.snapshot()
	require.Len(t, completes, 4)
	require.False(t, completes[2].mayMark, "readmitted other-owner pass after flush must not mark")
	require.False(t, completes[3].mayMark, "other-owner pass before restarted engine config must not mark")

	// Restarted engine registers its configuration again -> mayMark=true resumes.
	require.NoError(t, configureAtStart(sections, &activeCfg, nil, slogutil.DiscardLogger()))
	completes, _, _ = b.snapshot()
	require.Len(t, completes, 5)
	require.True(t, completes[4].mayMark)
	require.True(t, completes[4].isConfigApply)
}

// VALIDATES: AC-4 & AC-17 (firewall half) -- PrepareLinkHoldApply hands its
// ticket to CompleteLinkHoldApply, engine config applies set isConfigApply=true
// while other owners and ReapplyBackend set isConfigApply=false, and a raise
// error from CompleteLinkHoldApply reports through OnLinkHoldApplyOutcome while
// the pass still returns ReconcileApplied because VPP holds the rules.
// PREVENTS: non-commit passes promoting open-commit links or a link-raise error
// falsely reporting that firewall rules failed to apply.
func TestLinksOfAnOpenCommitWait(t *testing.T) {
	const backendName = "link-hold-ac4"
	b := installLinkHoldBackend(t, backendName)

	// 1. Engine start sets isConfigApply=true and threads ticket 1.
	var activeCfg atomic.Pointer[firewallConfig]
	sections := []sdk.ConfigSection{
		{Root: ConfigRoot, Data: fmt.Sprintf(`{"firewall":{"backend":%q}}`, backendName)},
	}
	require.NoError(t, configureAtStart(sections, &activeCfg, nil, slogutil.DiscardLogger()))

	// 2. Other owner and ReapplyBackend set isConfigApply=false (tickets 2 and 3).
	_, err := ApplyTables("flowspec", []Table{inetTable("ze_flowspec")})
	require.NoError(t, err)
	require.NoError(t, ReapplyBackend(backendName))

	// 3. Engine commit apply (registerConfigTables) sets isConfigApply=true (ticket 4).
	require.NoError(t, registerConfigTables(&firewallConfig{
		Configured: true,
		Backend:    backendName,
		Tables:     []Table{inetTable("ze_commit")},
	}))

	completes, _, outcomes := b.snapshot()
	require.Len(t, completes, 4)
	require.Equal(t, linkHoldCompleteEvent{ticket: 1, mayMark: true, isConfigApply: true}, completes[0])
	require.Equal(t, linkHoldCompleteEvent{ticket: 2, mayMark: true, isConfigApply: false}, completes[1])
	require.Equal(t, linkHoldCompleteEvent{ticket: 3, mayMark: true, isConfigApply: false}, completes[2])
	require.Equal(t, linkHoldCompleteEvent{ticket: 4, mayMark: true, isConfigApply: true}, completes[3])
	require.Empty(t, outcomes)

	// 4. Raise error in CompleteLinkHoldApply still returns ReconcileApplied, nil
	// and reports the raise error via OnLinkHoldApplyOutcome.
	raiseErr := fmt.Errorf("raise wan0: %w", ErrKernelTimeout)
	b.setCompleteErr(raiseErr)
	res, err := ApplyTables("flowspec", []Table{inetTable("ze_flowspec")})
	require.NoError(t, err)
	require.Equal(t, ReconcileApplied, res)

	// 5. Failed Backend.Apply skips CompleteLinkHoldApply and reports outcome.
	b.setCompleteErr(nil)
	applyFail := errors.New("vpp acl refused")
	b.script(func([]string) (bool, error) { return false, applyFail })
	_, err = ApplyTables("flowspec", []Table{inetTable("ze_flowspec")})
	require.ErrorIs(t, err, applyFail)

	completes, _, outcomes = b.snapshot()
	require.Len(t, completes, 5)
	require.Len(t, outcomes, 2)
	require.ErrorIs(t, outcomes[0].err, ErrKernelTimeout)
	require.True(t, outcomes[0].reachedApply)
	require.True(t, outcomes[0].hasPriorAcceptedConfig)
	require.ErrorIs(t, outcomes[1].err, applyFail)
	require.True(t, outcomes[1].reachedApply)
	require.False(t, outcomes[1].isConfigApply)
	require.True(t, outcomes[1].hasPriorAcceptedConfig)
}
