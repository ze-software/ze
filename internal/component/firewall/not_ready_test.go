// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- missing-answer predicate, fallback wording, and reapply finding from applyPass
// Related: reapply.go -- IsMissingAnswer, raiseReapplyFailure, reapplyFix
// Related: reconcile_pass.go -- refusedTables, reportLateRefusal, recordReapplyReport

package firewall

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	testNoAnswerPhrase    = "no answer"
	testNotFilteredPhrase = "not filtered"
	testFlowspecOwner     = "flowspec"
	testWaitingLinksList  = "eth0, eth1"
)

func warningsBySourceAndCode(source, code string) []report.Issue {
	warnings := report.Warnings()
	var out []report.Issue
	for i := range warnings {
		if warnings[i].Source == source && warnings[i].Code == code {
			out = append(out, warnings[i])
		}
	}
	return out
}

func takesNotReady([]string) (bool, error) {
	return false, fmt.Errorf("vpp: %w", ErrBackendNotReady)
}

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

// VALIDATES: AC-6, AC-7 -- when Backend.Apply returns ErrBackendNotReady, the
// registry keeps the new tables and marks them unanswered, LastApplied stays
// unchanged, Reconcile returns ReconcileQueued with QueuedNotConnected,
// doctor-firewall-pending names the waiting links (or omits the links sentence
// when none wait) with fix "ze show diagnostic doctor-firewall-pending",
// applyResultOf(ErrBackendNotReady) == "queued" and is observed under
// ze_firewall_apply_duration_seconds{result="queued"} with 0 timeouts,
// FlushAllTables succeeds without error and drops marks, verifier refusals
// still reject invalid tables while VPP is not connected, rolling back a queued
// commit restores the previous tables, and a subsequent successful apply clears
// the pending finding without clobbering a live link-raise refusal finding.
// PREVENTS: a firewall commit failing or hanging while VPP is disconnected, or
// show firewall ruleset claiming VPP holds rules that were only queued.
func TestNotReadyBackendQueuesTheTables(t *testing.T) {
	const backendName = "vpp-not-ready-test"
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	// 1. Metric classification and histogram observation.
	require.Equal(t, applyResultQueued, applyResultOf(ErrBackendNotReady))
	require.Equal(t, applyResultQueued, applyResultOf(fmt.Errorf("firewall-vpp: %w", ErrBackendNotReady)))

	reg := bindCountingMetrics(t)
	b := installLinkHoldBackend(t, backendName)
	b.releaseOnMark = true

	// Apply an initial accepted config so LastApplied holds ze_prev.
	require.NoError(t, registerConfigTables(&firewallConfig{
		Configured: true,
		Backend:    backendName,
		Tables:     []Table{inetTable("ze_prev")},
	}))
	require.Equal(t, []string{"ze_prev"}, tableNames(LastApplied()))
	require.Equal(t, QueuedNone, LastQueuedReason())

	// 2. Disconnect backend with waiting links -> commit queues, LastApplied unchanged,
	// doctor-firewall-pending raised with waiting links, metric observes "queued" (0 timeouts).
	b.setWaitingLinks("lan", "wan")
	b.script(takesNotReady)

	res, err := ApplyTables(testFlowspecOwner, []Table{inetTable("ze_flowspec")})
	require.NoError(t, err)
	require.Equal(t, ReconcileQueued, res)
	require.Equal(t, QueuedNotConnected, LastQueuedReason())
	require.Equal(t, []string{"ze_flowspec"}, tableNames(registeredTables(testFlowspecOwner)))
	require.Equal(t, []string{"ze_prev"}, tableNames(LastApplied()), "LastApplied must not include queued tables")

	pending := warningsBySourceAndCode(reportSourceFirewall, CodeDoctorFirewallPending)
	require.Len(t, pending, 1)
	require.Equal(t,
		"the committed firewall is not in VPP, because VPP is not connected. Ze applies it when VPP connects. These links stay down until then: lan, wan. If VPP still runs, it filters with the previous rules.",
		pending[0].Message)
	require.Equal(t, "ze show diagnostic doctor-firewall-pending", pending[0].Fix)

	require.Equal(t, 0, reg.counters["ze_firewall_apply_timeout_total"].n)
	require.Equal(t, 1, reg.histogramVecs["ze_firewall_apply_duration_seconds"].observations(applyResultQueued))

	// 3. Without waiting links, the waiting-links sentence is omitted.
	b.setWaitingLinks()
	res, err = ApplyTables(testFlowspecOwner, []Table{inetTable("ze_flowspec")})
	require.NoError(t, err)
	require.Equal(t, ReconcileQueued, res)
	pending = warningsBySourceAndCode(reportSourceFirewall, CodeDoctorFirewallPending)
	require.Len(t, pending, 1)
	require.Equal(t,
		"the committed firewall is not in VPP, because VPP is not connected. Ze applies it when VPP connects. If VPP still runs, it filters with the previous rules.",
		pending[0].Message)

	// 4. A separate link-raise refusal warning from firewall-vpp is NOT clobbered
	// when a subsequent apply succeeds and clears firewall's pending finding.
	report.RaiseWarningFix("firewall-vpp", CodeDoctorFirewallPending, "vpp-link-raise",
		"VPP holds the firewall rules, but refused to set filtered link(s) admin up: wan: refused",
		"ze show diagnostic doctor-firewall-pending")

	b.script(nil)
	res, err = Reconcile()
	require.NoError(t, err)
	require.Equal(t, ReconcileApplied, res)
	require.Equal(t, QueuedNone, LastQueuedReason())
	require.ElementsMatch(t, []string{"ze_flowspec", "ze_prev"}, tableNames(LastApplied()))
	require.Empty(t, warningsBySourceAndCode(reportSourceFirewall, CodeDoctorFirewallPending))
	require.Len(t, warningsBySourceAndCode("firewall-vpp", CodeDoctorFirewallPending), 1,
		"successful apply must not clobber a live link-raise refusal finding")

	// 5. Verifier still refuses an unsupported table even when backend is not ready.
	errVerify := errors.New("vpp verifier rejects unsupported match")
	require.NoError(t, RegisterVerifier(backendName, func(desired []Table) error {
		for _, tbl := range desired {
			if tbl.Name == "ze_bad_verify" {
				return errVerify
			}
		}
		return nil
	}))
	t.Cleanup(func() {
		backendsMu.Lock()
		delete(verifiers, backendName)
		backendsMu.Unlock()
	})
	b.script(takesNotReady)
	_, err = ApplyTables("ddos-local", []Table{inetTable("ze_bad_verify")})
	require.ErrorIs(t, err, errVerify)

	// 6. FlushAllTables when backend returns ErrBackendNotReady does not error and drops marks.
	report.ResetForTest()
	_, flushesBefore, _ := b.snapshot()
	require.NoError(t, FlushAllTables())
	_, flushesAfter, _ := b.snapshot()
	require.Equal(t, flushesBefore+1, flushesAfter)
	require.Empty(t, warningsBySourceAndCode(reportSourceFirewall, CodeDoctorFirewallPending))

	// 7. Undo of a queued commit restores the previous config cleanly.
	t.Run("undo_of_queued_commit", func(t *testing.T) {
		const engBackend = "vpp-not-ready-engine-undo"
		resetTables()
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)
		scripted := installScripted(t, engBackend)[0]

		call := startConfigEngine(t, refusedCommitConfig(engBackend, "kept", true, ""))
		require.Equal(t, []string{"ze_kept"}, tableNames(LastApplied()))

		// Disconnect VPP, commit "queued_new", then roll back the transaction.
		scripted.script(takesNotReady)
		require.NoError(t, commitConfig(t, call, refusedCommitConfig(engBackend, "queued_new", true, "")))
		require.Equal(t, []string{"ze_queued_new"}, tableNames(registeredTables(ConfigRoot)))
		require.Equal(t, []string{"ze_kept"}, tableNames(LastApplied()))
		require.Len(t, warningsBySourceAndCode(reportSourceFirewall, CodeDoctorFirewallPending), 1)

		require.NoError(t, rollBack(call))
		require.Equal(t, []string{"ze_kept"}, tableNames(registeredTables(ConfigRoot)))

		// When VPP connects and reconciles, it receives ze_kept (not ze_queued_new).
		scripted.script(nil)
		require.NoError(t, ApplyAll())
		holds, _ := scripted.state()
		require.Equal(t, []string{"ze_kept"}, holds)
		require.Empty(t, warningsBySourceAndCode(reportSourceFirewall, CodeDoctorFirewallPending))
	})
}

// VALIDATES: AC-8 -- every row of "When VPP refuses a queued commit later":
// (1) VPP refuses queued config tables and takes previous ones: fallback pass
// marks and releases waiting links, clears pending, raises clearable
// doctor-firewall-late-refusal naming the table, reason, released links, and
// "commit before Ze restarts" fix, which stays across other owners' passes and
// clears on the next accepted config commit;
// (2) VPP refuses queued tables of another owner and takes the rest: releases
// links and reports that owner as today;
// (3) VPP refuses previous config tables too: links stay down, outcome notifies
// refusal, doctor-firewall-reapply names waiting links and reason with
// reapplyFix (no plugin restart);
// (4) VPP refuses queued config tables with NO earlier accepted config: fallback
// pass gets mayMark=false (links stay down), outcome sets
// ConfigRefusedWithoutPrior=true, doctor-firewall-late-refusal names refused
// table, waiting links, reason, and "commit before Ze restarts" fix;
// (5) VPP gives no answer (ErrRunningConfigLost wrapping ErrKernelTimeout):
// fallback success reports "no answer" (not "refused") with released links;
// fallback failure with missing answer keeps links waiting with
// doctor-firewall-reapply saying "no answer" and "30 seconds".
// PREVENTS: a queued commit refusal locking the operator out, misreporting a
// missing answer as a refusal, or advising a firewall plugin restart.
func TestLateRefusalReleasesWithThePreviousFirewall(t *testing.T) {
	t.Run("row1_refuses_new_config_takes_previous_and_releases_links", func(t *testing.T) {
		const backendName = "ac8-row1"
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		b := installLinkHoldBackend(t, backendName)
		b.releaseOnMark = true

		// Initial accepted config.
		require.NoError(t, registerConfigTables(&firewallConfig{
			Configured: true,
			Backend:    backendName,
			Tables:     []Table{inetTable("ze_prev")},
		}))

		// Queue new config while VPP is not connected.
		b.script(takesNotReady)
		require.NoError(t, registerConfigTables(&firewallConfig{
			Configured: true,
			Backend:    backendName,
			Tables:     []Table{inetTable("ze_edge")},
		}))
		require.Len(t, warningsBySourceAndCode(reportSourceFirewall, CodeDoctorFirewallPending), 1)

		// VPP reconnects as a new process with links waiting and refuses ze_edge.
		b.setWaitingLinks("lan", "wan")
		vppReason := errors.New("acl rule rejected")
		b.script(func(names []string) (bool, error) {
			if slices.Contains(names, "ze_edge") {
				return false, vppReason
			}
			return true, nil
		})
		require.NoError(t, ReapplyBackend(backendName))

		// Links were released with the previous firewall, and pending cleared.
		require.Empty(t, b.WaitingLinkNames())
		require.Equal(t, []string{"ze_prev"}, tableNames(LastApplied()))
		require.Equal(t, []string{"ze_prev"}, tableNames(registeredTables(ConfigRoot)))
		require.Empty(t, warningsBySourceAndCode(reportSourceFirewall, CodeDoctorFirewallPending))
		require.Empty(t, warningsByCode(codeDoctorFirewallReapply))

		completes, _, _ := b.snapshot()
		require.True(t, completes[len(completes)-1].mayMark, "fallback with prior accepted config must mark and release links")

		warns := warningsBySourceAndCode(reportSourceFirewall, codeDoctorFirewallLateRefusal)
		require.Len(t, warns, 1)
		require.Equal(t, ConfigRoot, warns[0].Subject)
		require.Equal(t,
			"VPP refused the firewall that was committed while it was not connected: table edge: acl rule rejected. The previous firewall is in VPP, and these links are up with it: lan, wan.",
			warns[0].Message)
		require.Equal(t,
			"correct table edge in the configuration and commit before Ze restarts. The saved configuration still holds the refused rules, and Ze does not start with them",
			warns[0].Fix)
		require.NotContains(t, warns[0].Fix, "restart firewall")

		// Another owner's apply does NOT clear ConfigRoot's late-refusal finding.
		b.script(nil)
		_, err := ApplyTables(testFlowspecOwner, []Table{inetTable("ze_flowspec")})
		require.NoError(t, err)
		require.Len(t, warningsBySourceAndCode(reportSourceFirewall, codeDoctorFirewallLateRefusal), 1)

		// Next accepted config commit clears it.
		require.NoError(t, registerConfigTables(&firewallConfig{
			Configured: true,
			Backend:    backendName,
			Tables:     []Table{inetTable("ze_fixed")},
		}))
		require.Empty(t, warningsBySourceAndCode(reportSourceFirewall, codeDoctorFirewallLateRefusal))
	})

	t.Run("row2_refuses_other_owner_releases_links", func(t *testing.T) {
		const backendName = "ac8-row2"
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		b := installLinkHoldBackend(t, backendName)
		b.releaseOnMark = true

		require.NoError(t, registerConfigTables(&firewallConfig{
			Configured: true,
			Backend:    backendName,
			Tables:     []Table{inetTable("ze_prev")},
		}))
		_, err := ApplyTables(lateOwner, []Table{inetTable("ze_kept")})
		require.NoError(t, err)

		// Queue lateOwner's new table while VPP is not connected.
		b.script(takesNotReady)
		res, err := ApplyTables(lateOwner, []Table{inetTable("ze_bad_other")})
		require.NoError(t, err)
		require.Equal(t, ReconcileQueued, res)

		// VPP connects, refuses ze_bad_other, takes the rest -> links released, owner reported.
		b.setWaitingLinks("lan", "wan")
		b.script(refuses("bad_other"))
		require.NoError(t, ReapplyBackend(backendName))

		require.Empty(t, b.WaitingLinkNames())
		found := lateRefusals()
		require.Len(t, found, 1)
		require.Equal(t, lateOwner, found[0].Subject)
		require.Contains(t, found[0].Message, "ze_bad_other")
	})

	t.Run("row3_refuses_previous_tables_too_keeps_links_down", func(t *testing.T) {
		const backendName = "ac8-row3"
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		b := installLinkHoldBackend(t, backendName)
		b.releaseOnMark = true

		require.NoError(t, registerConfigTables(&firewallConfig{
			Configured: true,
			Backend:    backendName,
			Tables:     []Table{inetTable("ze_prev")},
		}))
		b.script(takesNotReady)
		require.NoError(t, registerConfigTables(&firewallConfig{
			Configured: true,
			Backend:    backendName,
			Tables:     []Table{inetTable("ze_edge")},
		}))

		b.setWaitingLinks("lan", "wan")
		refuseAll := errors.New("vpp acl table full")
		b.script(func([]string) (bool, error) { return false, refuseAll })
		err := ReapplyBackend(backendName)
		require.ErrorIs(t, err, refuseAll)

		// Links stay down, outcome reports refusal, doctor-firewall-reapply names waiting links.
		require.Equal(t, []string{"lan", "wan"}, b.WaitingLinkNames())
		outcomes := b.allOutcomesSnapshot()
		require.ErrorIs(t, outcomes[len(outcomes)-1].Err, refuseAll)
		require.Empty(t, warningsBySourceAndCode(reportSourceFirewall, codeDoctorFirewallLateRefusal))
		require.Empty(t, warningsBySourceAndCode(reportSourceFirewall, CodeDoctorFirewallPending))

		warns := warningsByCode(codeDoctorFirewallReapply)
		require.Len(t, warns, 1)
		require.Contains(t, warns[0].Message, "lan, wan")
		require.Contains(t, warns[0].Message, "vpp acl table full")
		require.Equal(t, reapplyFix, warns[0].Fix)
		require.NotContains(t, warns[0].Fix, "restart firewall")
	})

	t.Run("row4_refuses_new_config_without_prior_keeps_links_down", func(t *testing.T) {
		const backendName = "ac8-row4"
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		b := installLinkHoldBackend(t, backendName)
		b.releaseOnMark = true

		// No earlier accepted config; first config queues on not-ready backend.
		b.script(takesNotReady)
		require.NoError(t, registerConfigTables(&firewallConfig{
			Configured: true,
			Backend:    backendName,
			Tables:     []Table{inetTable("ze_first")},
		}))

		b.setWaitingLinks("lan", "wan")
		refuseFirst := errors.New("vpp refused first table")
		b.script(func(names []string) (bool, error) {
			if slices.Contains(names, "ze_first") {
				return false, refuseFirst
			}
			return true, nil
		})
		require.NoError(t, ReapplyBackend(backendName))

		// Fallback ran with empty ConfigRoot -> must NOT mark, links stay down,
		// outcome notifies ConfigRefusedWithoutPrior=true, and late-refusal names links down.
		require.Equal(t, []string{"lan", "wan"}, b.WaitingLinkNames())
		completes, _, _ := b.snapshot()
		require.Len(t, completes, 1)
		require.False(t, completes[0].mayMark)

		outcomes := b.allOutcomesSnapshot()
		lastOutcome := outcomes[len(outcomes)-1]
		require.True(t, lastOutcome.ConfigRefusedWithoutPrior)
		require.ErrorIs(t, lastOutcome.Err, refuseFirst)

		warns := warningsBySourceAndCode(reportSourceFirewall, codeDoctorFirewallLateRefusal)
		require.Len(t, warns, 1)
		require.Equal(t, ConfigRoot, warns[0].Subject)
		require.Equal(t,
			"VPP refused the firewall that was committed while it was not connected: table first: vpp refused first table. No previous firewall was accepted, so these links stay down: lan, wan.",
			warns[0].Message)
		require.Equal(t,
			"correct table first in the configuration and commit before Ze restarts. The saved configuration still holds the refused rules, and Ze does not start with them",
			warns[0].Fix)
	})

	t.Run("row5_no_answer_fallback_and_retry", func(t *testing.T) {
		const backendName = "ac8-row5"
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		b := installLinkHoldBackend(t, backendName)
		b.releaseOnMark = true

		require.NoError(t, registerConfigTables(&firewallConfig{
			Configured: true,
			Backend:    backendName,
			Tables:     []Table{inetTable("ze_prev")},
		}))
		b.script(takesNotReady)
		require.NoError(t, registerConfigTables(&firewallConfig{
			Configured: true,
			Backend:    backendName,
			Tables:     []Table{inetTable("ze_edge")},
		}))

		// 5a: ErrRunningConfigLost wrapping ErrKernelTimeout triggers fallback; fallback succeeds ->
		// links released and doctor-firewall-late-refusal says "no answer", NOT "refused".
		b.setWaitingLinks("lan", "wan")
		lostTimeout := sdk.RunningConfigLost(
			fmt.Errorf("remove replaced ACL: %w", ErrKernelTimeout),
			"previous rules could not be removed",
			"fix",
		)
		b.script(func(names []string) (bool, error) {
			if slices.Contains(names, "ze_edge") {
				return false, lostTimeout
			}
			return true, nil
		})
		require.NoError(t, ReapplyBackend(backendName))

		require.Empty(t, b.WaitingLinkNames())
		warns := warningsBySourceAndCode(reportSourceFirewall, codeDoctorFirewallLateRefusal)
		require.Len(t, warns, 1)
		require.Contains(t, strings.ToLower(warns[0].Message), testNoAnswerPhrase)
		require.NotContains(t, strings.ToLower(warns[0].Message), "refused")
		require.Contains(t, warns[0].Message, "The previous firewall is in VPP, and these links are up with it: lan, wan.")

		// 5b: Fallback also gets a missing answer -> links wait, doctor-firewall-reapply says "no answer" + "30 seconds".
		report.ResetForTest()
		b.script(takesNotReady)
		require.NoError(t, registerConfigTables(&firewallConfig{
			Configured: true,
			Backend:    backendName,
			Tables:     []Table{inetTable("ze_edge2")},
		}))
		b.setWaitingLinks("lan", "wan")
		b.script(func([]string) (bool, error) { return false, lostTimeout })
		err := ReapplyBackend(backendName)
		require.ErrorIs(t, err, ErrKernelTimeout)

		require.Equal(t, []string{"lan", "wan"}, b.WaitingLinkNames())
		reapplyWarns := warningsByCode(codeDoctorFirewallReapply)
		require.Len(t, reapplyWarns, 1)
		require.Contains(t, strings.ToLower(reapplyWarns[0].Message), testNoAnswerPhrase)
		require.Contains(t, reapplyWarns[0].Message, "lan, wan")
		require.Contains(t, reapplyWarns[0].Message, "30 seconds")
	})
}

// VALIDATES: AC-19 -- AnswerPutBack (answer.go), answerRefusedApply (engine.go),
// and replaceContributedTables (contribution.go) query LastQueuedReason() and
// name "VPP is not connected" / "when VPP connects" when QueuedNotConnected
// holds, and "filter restore" when QueuedRestore holds.
// PREVENTS: an operator seeing "a filter restore is in progress" when tables
// actually queued because VPP is not connected.
func TestQueuedTextsNameTheReason(t *testing.T) {
	t.Cleanup(func() { setLastQueuedReason(QueuedNone) })

	// 1. answer.go: AnswerPutBack
	setLastQueuedReason(QueuedNotConnected)
	err := AnswerPutBack("firewall rules", ErrApplyUnconfirmed, ReconcileQueued)
	require.Contains(t, err.Error(), "VPP is not connected")
	require.Contains(t, err.Error(), "when VPP connects")
	require.NotContains(t, err.Error(), "filter restore")

	setLastQueuedReason(QueuedRestore)
	err = AnswerPutBack("firewall rules", ErrApplyUnconfirmed, ReconcileQueued)
	require.Contains(t, err.Error(), "filter restore")
	require.NotContains(t, err.Error(), "VPP is not connected")

	// 2. engine.go: answerRefusedApply
	setLastQueuedReason(QueuedNotConnected)
	err = answerRefusedApply(errors.New("refused"), true, func() (ReconcileResult, error) {
		return ReconcileQueued, nil
	})
	require.Contains(t, err.Error(), "when VPP connects")
	require.NotContains(t, err.Error(), "filter restore")

	setLastQueuedReason(QueuedRestore)
	err = answerRefusedApply(errors.New("refused"), true, func() (ReconcileResult, error) {
		return ReconcileQueued, nil
	})
	require.Contains(t, err.Error(), "filter restore")
	require.NotContains(t, err.Error(), "VPP connects")

	// 3. contribution.go: replaceContributedTables
	t.Run("contribution_put_back_names_reason", func(t *testing.T) {
		const contribOwner = "test-queued-reason-contrib"
		const contribTable = "ze_test_queued_reason_contrib"
		const contribBackend = "test-queued-reason-backend"

		resetBackends()
		resetTables()
		b := &scriptedBackend{}
		require.NoError(t, RegisterBackend(contribBackend, func() (Backend, error) { return b, nil }))
		require.NoError(t, LoadBackend(contribBackend))
		control := TableControl{Plugin: "test", Decides: "test", Command: "ze show firewall ruleset"}
		MustReserveTableNames(contribOwner, control, contribTable)
		t.Cleanup(func() {
			resetBackends()
			resetTables()
			tableReservations.mu.Lock()
			delete(tableReservations.owners, contribTable)
			tableReservations.mu.Unlock()
			contributions.mu.Lock()
			delete(contributions.callers, contribOwner)
			contributions.mu.Unlock()
		})

		proc := process.NewProcess(plugin.PluginConfig{
			Name:           contribOwner,
			CompiledPlugin: contribOwner,
			Internal:       true,
		})
		_, err := replaceContributedTables(proc, []Table{inetTable(contribTable)})
		require.NoError(t, err)

		// First Apply returns ErrApplyUnconfirmed; second Apply (putBackTables) returns ErrBackendNotReady.
		step := 0
		b.script(func([]string) (bool, error) {
			step++
			if step == 1 {
				return true, ErrApplyUnconfirmed
			}
			return false, ErrBackendNotReady
		})
		_, err = replaceContributedTables(proc, []Table{inetTable(contribTable)})
		require.Error(t, err)
		require.Contains(t, err.Error(), "VPP is not connected")
		require.Contains(t, err.Error(), "when VPP connects")
		require.NotContains(t, err.Error(), "filter restore")
	})

	// Also verify LastQueuedReason returns QueuedRestore while a TableRestore is active,
	// even if lastQueuedReason was previously QueuedNotConnected.
	t.Run("restore_active_overrides_lastQueuedReason", func(t *testing.T) {
		setLastQueuedReason(QueuedNotConnected)
		const restoreBackendName = "test-queued-reason-restore"
		rb := &lateRestoreBackend{}
		installBackend(t, restoreBackendName, rb)
		restore, err := StageTableRestoreForBackend(context.Background(), []string{"target"}, restoreBackendName)
		require.NoError(t, err)
		require.Equal(t, QueuedRestore, LastQueuedReason())
		require.NoError(t, restore.Settle())
	})
}

// VALIDATES: AC-9 -- removing `firewall { backend vpp; }` on reload keeps the
// previously loaded backend ("vpp") so empty tables flush VPP instead of
// switching to the default "kernel" backend.
// PREVENTS: deleting `firewall { backend vpp; }` on a VPP router attempting to
// load nftables and failing the commit.
func TestRemovingFirewallBlockKeepsPreviousBackend(t *testing.T) {
	prev := &firewallConfig{Configured: true, Backend: "vpp"}
	removed := &firewallConfig{Configured: false, Backend: defaultBackendName}
	require.Equal(t, "vpp", resolveReloadBackend(removed, prev, "vpp"))

	explicitKernel := &firewallConfig{Configured: true, Backend: "kernel"}
	require.Equal(t, "kernel", resolveReloadBackend(explicitKernel, prev, "vpp"))

	noPrev := &firewallConfig{Configured: false, Backend: defaultBackendName}
	require.Equal(t, defaultBackendName, resolveReloadBackend(noPrev, nil, ""))
}
