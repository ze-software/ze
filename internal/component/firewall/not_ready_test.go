// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- missing-answer predicate, fallback wording, and reapply finding from applyPass
// Related: reapply.go -- IsMissingAnswer, raiseReapplyFailure, reapplyFix
// Related: reconcile_pass.go -- refusedTables, reportLateRefusal, recordReapplyReport

package firewall

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	testNoAnswerPhrase    = "no answer"
	testNotFilteredPhrase = "not filtered"
	testFlowspecOwner     = "flowspec"
	testWaitingLinksList  = "eth0, eth1"
)

// VALIDATES: AC-21 -- IsMissingAnswer is separate from refusedTables: for an
// error wrapping both sdk.ErrRunningConfigLost and ErrKernelTimeout or
// ErrApplyUnconfirmed, refusedTables still answers true so fallback runs, while
// IsMissingAnswer answers true so the retry worker and diagnostics treat it as
// a missing answer rather than a refusal; when fallback succeeds after such an
// error, doctor-firewall-late-refusal states "no answer" and not "refused".
// PREVENTS: conflating the fallback predicate with the missing-answer predicate
// (which would either skip fallback or misreport a lost answer as a refusal).
func TestMissingAnswerIsNotTheFallbackTest(t *testing.T) {
	lostTimeout := sdk.RunningConfigLost(
		fmt.Errorf("remove replaced ACL: %w", ErrKernelTimeout),
		"previous rules could not be removed",
		"fix",
	)
	lostUnconfirmed := sdk.RunningConfigLost(
		fmt.Errorf("undo apply: %w", ErrApplyUnconfirmed),
		"undo was not confirmed",
		"fix",
	)
	plainTimeout := fmt.Errorf("acl write: %w", ErrKernelTimeout)
	plainUnconfirmed := fmt.Errorf("acl write: %w", ErrApplyUnconfirmed)
	plainRefusal := errors.New("vpp rejected acl")
	lostRefusal := sdk.RunningConfigLost(plainRefusal, "undo failed", "fix")

	require.True(t, refusedTables(lostTimeout, true))
	require.True(t, IsMissingAnswer(lostTimeout))

	require.True(t, refusedTables(lostUnconfirmed, true))
	require.True(t, IsMissingAnswer(lostUnconfirmed))

	require.False(t, refusedTables(plainTimeout, true))
	require.True(t, IsMissingAnswer(plainTimeout))

	require.False(t, refusedTables(plainUnconfirmed, true))
	require.True(t, IsMissingAnswer(plainUnconfirmed))

	require.True(t, refusedTables(plainRefusal, true))
	require.False(t, IsMissingAnswer(plainRefusal))

	require.True(t, refusedTables(lostRefusal, true))
	require.False(t, IsMissingAnswer(lostRefusal))

	require.False(t, IsMissingAnswer(nil))

	// When fallback succeeds after a missing-answer ErrRunningConfigLost,
	// doctor-firewall-late-refusal reports "no answer" and never says "refused".
	for name, firstErr := range map[string]error{
		"running_config_lost_with_kernel_timeout":    lostTimeout,
		"running_config_lost_with_apply_unconfirmed": lostUnconfirmed,
	} {
		t.Run(name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)

			b := installLinkHoldBackend(t, "missing-answer-fallback-"+name)
			_, err := ApplyTables(lateOwner, []Table{inetTable("ze_kept")})
			require.NoError(t, err)

			b.script(takesWithoutAnswer)
			_, err = ApplyTables(lateOwner, []Table{inetTable("ze_late")})
			require.ErrorIs(t, err, ErrKernelTimeout)

			b.script(func(names []string) (bool, error) {
				for _, n := range names {
					if strings.Contains(n, "ze_late") {
						return false, firstErr
					}
				}
				return true, nil
			})

			res, err := ApplyTables(laterOwner, []Table{inetTable("ze_other")})
			require.NoError(t, err)
			require.Equal(t, ReconcileApplied, res)

			found := lateRefusals()
			require.Len(t, found, 1)
			require.Equal(t, lateOwner, found[0].Subject)
			require.Contains(t, found[0].Message, "ze_late")
			require.Contains(t, strings.ToLower(found[0].Message), testNoAnswerPhrase)
			require.NotContains(t, strings.ToLower(found[0].Message), "refused")

			outcomes := b.allOutcomesSnapshot()
			require.NotEmpty(t, outcomes)
			last := outcomes[len(outcomes)-1]
			require.True(t, last.FellBack)
			require.NoError(t, last.Err)
			require.NoError(t, last.RaiseErr)
		})
	}
}

// VALIDATES: AC-8 and AC-21 (fifth run) -- applyPass raises
// doctor-firewall-reapply after releasing reconcileMu for ANY failed pass or
// failed link raise while non-open-commit links wait, whoever started the pass
// (including FlowSpec/other owners); the message distinguishes "no answer"
// (naming the waiting links and 30-second retry) from a refusal, never says
// "not filtered" while links wait, never advises restarting the firewall
// plugin, stays silent on disconnected errors, and clears only when a pass
// succeeds with raiseErr == nil.
// PREVENTS: an unanswered pass by another owner leaving no doctor finding while
// VPP links stay down, or a succeeding Apply with a failed link raise clearing
// the finding prematurely.
func TestReapplyFindingFromAnyPassWhileLinksWait(t *testing.T) {
	const backendName = "link-hold-reapply-report"
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	b := installLinkHoldBackend(t, backendName)
	require.NoError(t, registerConfigTables(&firewallConfig{
		Configured: true,
		Backend:    backendName,
		Tables:     []Table{inetTable("ze_edge")},
	}))

	b.setWaitingLinks("eth0", "eth1")

	// 1. Another owner's pass (FlowSpec) gets no answer -> raises doctor-firewall-reapply
	// saying "no answer", naming waiting links, saying 30 seconds, no "not filtered", no plugin restart.
	b.script(takesWithoutAnswer)
	_, err := ApplyTables(testFlowspecOwner, []Table{inetTable("ze_flowspec")})
	require.ErrorIs(t, err, ErrKernelTimeout)

	warns := warningsByCode(codeDoctorFirewallReapply)
	require.Len(t, warns, 1)
	require.Contains(t, strings.ToLower(warns[0].Message), testNoAnswerPhrase)
	require.Contains(t, warns[0].Message, testWaitingLinksList)
	require.Contains(t, warns[0].Message, "30 seconds")
	require.NotContains(t, strings.ToLower(warns[0].Message), testNotFilteredPhrase)
	require.NotContains(t, strings.ToLower(warns[0].Message), "refused")
	require.Equal(t, reapplyFix, warns[0].Fix)
	require.NotContains(t, warns[0].Fix, "restart firewall")

	// 2. Backend.Apply succeeds, but CompleteLinkHoldApply returns an unanswered raise error ->
	// finding MUST NOT be cleared and MUST keep reporting "no answer" with waiting links.
	b.script(nil)
	b.setCompleteErr(fmt.Errorf("raise eth0: %w", ErrKernelTimeout))
	res, err := ApplyTables(testFlowspecOwner, []Table{inetTable("ze_flowspec")})
	require.NoError(t, err)
	require.Equal(t, ReconcileApplied, res)

	warns = warningsByCode(codeDoctorFirewallReapply)
	require.Len(t, warns, 1)
	require.Contains(t, strings.ToLower(warns[0].Message), testNoAnswerPhrase)
	require.Contains(t, warns[0].Message, testWaitingLinksList)
	require.Contains(t, warns[0].Message, "30 seconds")
	require.NotContains(t, strings.ToLower(warns[0].Message), testNotFilteredPhrase)

	// 3. Clean apply with raiseErr == nil clears doctor-firewall-reapply.
	b.setCompleteErr(nil)
	res, err = ApplyTables(testFlowspecOwner, []Table{inetTable("ze_flowspec")})
	require.NoError(t, err)
	require.Equal(t, ReconcileApplied, res)
	require.Empty(t, warningsByCode(codeDoctorFirewallReapply))

	// 4. Answered refusal while links wait -> names waiting links and refusal,
	// no "no answer", no "not filtered", fix is reapplyFix.
	b.script(func([]string) (bool, error) { return false, errors.New("acl table full") })
	_, err = ApplyTables("ddos-local", []Table{inetTable("ze_ddos")})
	require.Error(t, err)

	warns = warningsByCode(codeDoctorFirewallReapply)
	require.Len(t, warns, 1)
	require.Contains(t, warns[0].Message, testWaitingLinksList)
	require.Contains(t, warns[0].Message, "acl table full")
	require.NotContains(t, strings.ToLower(warns[0].Message), testNoAnswerPhrase)
	require.NotContains(t, strings.ToLower(warns[0].Message), testNotFilteredPhrase)
	require.Equal(t, reapplyFix, warns[0].Fix)

	// Clear before next check.
	b.script(nil)
	require.NoError(t, ApplyAll())
	require.Empty(t, warningsByCode(codeDoctorFirewallReapply))

	// 5. Disconnected / broken socket error while links wait does NOT raise doctor-firewall-reapply.
	errBroken := errors.New("socket broken")
	b.setDisconnected(func(e error) bool { return errors.Is(e, errBroken) })
	b.script(func([]string) (bool, error) { return false, errBroken })
	_, err = ApplyTables(testFlowspecOwner, []Table{inetTable("ze_flowspec")})
	require.ErrorIs(t, err, errBroken)
	require.Empty(t, warningsByCode(codeDoctorFirewallReapply))

	// 6. ReapplyBackend with NO waiting links raises doctor-firewall-reapply with reapplyFix.
	b.setWaitingLinks()
	b.setDisconnected(nil)
	b.script(func([]string) (bool, error) { return false, errors.New("vpp refused") })
	err = ReapplyBackend(backendName)
	require.Error(t, err)
	warns = warningsByCode(codeDoctorFirewallReapply)
	require.Len(t, warns, 1)
	require.Equal(t, reapplyFix, warns[0].Fix)
	require.NotContains(t, warns[0].Fix, "restart firewall")
}
