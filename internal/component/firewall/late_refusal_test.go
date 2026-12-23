// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- what an owner has after tables that got no verdict are refused
// Related: reconcile_pass.go -- applyOnce, fallBack, settle, putBackTables
// Related: registry.go -- ApplyTables, ReplaceTables
// Related: engine_refused_commit_test.go -- scriptedBackend

package firewall

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	lateOwner  = "late-refusal-first"
	laterOwner = "late-refusal-second"
)

// takesWithoutAnswer is a dataplane that takes the tables and whose answer is late.
func takesWithoutAnswer([]string) (bool, error) {
	return true, fmt.Errorf("late: %w", ErrKernelTimeout)
}

// registryRecords reports whether the registry holds an accepted set for owner, and
// whether its registered set still waits for a verdict.
func registryRecords(owner string) (accepted, unanswered bool) {
	tableRegistry.mu.Lock()
	defer tableRegistry.mu.Unlock()
	_, accepted = tableRegistry.accepted[owner]
	_, unanswered = tableRegistry.unanswered[owner]
	return accepted, unanswered
}

// lateRefusals answers the findings raised under doctor-firewall-late-refusal.
func lateRefusals() []report.Issue {
	var found []report.Issue
	issues := report.Errors(0)
	for i := range issues {
		if issues[i].Source != reportSourceFirewall {
			continue
		}
		if issues[i].Code == codeDoctorFirewallLateRefusal {
			found = append(found, issues[i])
		}
	}
	return found
}

// applyUnanswered gives owner ze_kept, which the dataplane accepts when accepted is true,
// and then ze_late, which gets no answer.
func applyUnanswered(t *testing.T, backend *scriptedBackend, owner string, accepted bool) {
	t.Helper()
	if accepted {
		_, err := ApplyTables(owner, []Table{inetTable("ze_kept")})
		require.NoError(t, err)
	}
	backend.script(takesWithoutAnswer)
	_, err := ApplyTables(owner, []Table{inetTable("ze_late")})
	require.ErrorIs(t, err, ErrKernelTimeout)
	require.Equal(t, []string{"ze_late"}, tableNames(registeredTables(owner)))
}

// VALIDATES: an owner whose set got no answer, and whose next set is refused, is back on
// its last accepted set in the registry and in the dataplane. It has none when no set was
// accepted. The next reconcile succeeds.
// PREVENTS: a set that nobody accepted which fails every later reconcile of every owner.
// MUTATION: settle that leaves the unanswered set registered turns the registry checks red.
// An applyPass without its second applyOnce turns the check of the dataplane red.
func TestApplyTablesRefusedAfterNoAnswer(t *testing.T) {
	for name, tt := range map[string]struct {
		accepted bool
		want     []string
	}{
		"an earlier set was accepted": {true, []string{"ze_kept"}},
		"no set was accepted":         {false, []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			backend := &scriptedBackend{}
			installBackend(t, "late-refusal-own", backend)
			applyUnanswered(t, backend, lateOwner, tt.accepted)

			backend.script(func(names []string) (bool, error) {
				if len(names) == len(tt.want) && (len(names) == 0 || names[0] == tt.want[0]) {
					return true, nil
				}
				return false, errTestRefusal
			})
			_, err := ApplyTables(lateOwner, []Table{inetTable("ze_refused")})
			require.ErrorIs(t, err, errTestRefusal)
			require.NotErrorIs(t, err, sdk.ErrRunningConfigLost)
			require.Equal(t, tt.want, tableNames(registeredTables(lateOwner)))
			holds, _ := backend.state()
			require.Equal(t, tt.want, holds, "the dataplane keeps the set whose answer was late")
			require.NoError(t, ApplyAll())
		})
	}
}

// VALIDATES: when the dataplane takes neither the new set nor the accepted one, the error
// says that the running firewall is lost, and the registry has the accepted set.
// PREVENTS: a plain refusal, which says that the dataplane did not change, while it can hold
// the set that the owner gave up.
// MUTATION: applyPass that answers the first error without a check of the second apply
// turns this red.
func TestApplyTablesThatCannotGoBackSaysSo(t *testing.T) {
	backend := &scriptedBackend{}
	installBackend(t, "late-refusal-lost", backend)
	applyUnanswered(t, backend, lateOwner, true)

	backend.script(func([]string) (bool, error) { return false, errTestRefusal })
	_, err := ApplyTables(lateOwner, []Table{inetTable("ze_refused")})
	require.ErrorIs(t, err, sdk.ErrRunningConfigLost)
	require.ErrorIs(t, err, errTestRefusal)
	require.Equal(t, []string{"ze_kept"}, tableNames(registeredTables(lateOwner)))
}

// VALIDATES: the set of one owner got no answer, and is refused at the apply of another
// one. The other owner gets its table, and the first is back on its accepted set. One
// finding names the first owner, its table and the refusal.
// PREVENTS: a FlowSpec or DDoS rule that fails because of the table of another owner, and
// tables that Ze gives up without a word to the operator.
// MUTATION: applyOnce without fallBack turns the answer of the second owner red. A
// settleAccepted that keeps the dropped set turns the registry check red. A report without
// reportLateRefusal turns the finding red.
func TestUnansweredTablesDoNotBlockAnotherOwner(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	backend := &scriptedBackend{}
	installBackend(t, "late-refusal-other", backend)
	applyUnanswered(t, backend, lateOwner, true)

	backend.script(refuses("late"))
	result, err := ApplyTables(laterOwner, []Table{inetTable("ze_other")})
	require.NoError(t, err)
	require.Equal(t, ReconcileApplied, result)
	require.Equal(t, []string{"ze_kept"}, tableNames(registeredTables(lateOwner)))
	require.Equal(t, []string{"ze_other"}, tableNames(registeredTables(laterOwner)))
	holds, _ := backend.state()
	require.Equal(t, []string{"ze_kept", "ze_other"}, holds)

	found := lateRefusals()
	require.Len(t, found, 1)
	require.Equal(t, lateOwner, found[0].Subject)
	require.Contains(t, found[0].Message, "ze_late")
	require.Contains(t, found[0].Message, errTestRefusal.Error())
	require.NotEmpty(t, found[0].Fix)

	require.NoError(t, ApplyAll())
	require.Len(t, lateRefusals(), 1, "a reconcile with nothing to give up raises a finding")
}

// VALIDATES: a set that is refused for its own table leaves the unanswered set of another
// owner registered, and raises no finding about it.
// PREVENTS: an owner that loses its tables because another owner made a mistake.
// MUTATION: settle that calls settleAccepted after an error too turns this red.
func TestRefusedTablesLeaveTheUnansweredOnesOfAnotherOwner(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	backend := &scriptedBackend{}
	installBackend(t, "late-refusal-innocent", backend)
	applyUnanswered(t, backend, lateOwner, true)

	backend.script(refuses("bad"))
	_, err := ApplyTables(laterOwner, []Table{inetTable("ze_bad")})
	require.ErrorIs(t, err, errTestRefusal)
	require.Empty(t, registeredTables(laterOwner))
	require.Equal(t, []string{"ze_late"}, tableNames(registeredTables(lateOwner)))
	require.Empty(t, lateRefusals())

	require.NoError(t, ApplyAll())
	holds, _ := backend.state()
	require.Equal(t, []string{"ze_late"}, holds)
}

// lateRestoreBackend is a scripted backend that a filter restore can own.
type lateRestoreBackend struct {
	scriptedBackend
	plan restoreRecordingPlan
}

func (b *lateRestoreBackend) PrepareTableRestore(context.Context, []Table, []Table, string) (TableRestoreBackendPlan, error) {
	return &b.plan, nil
}

// VALIDATES: a set that waited for a filter restore, and that the reconcile after it
// refuses, is taken out, and that reconcile succeeds.
// PREVENTS: a queued set, which its owner was told is only waiting, that blocks every owner.
// MUTATION: queueCandidate without markUnanswered turns this red.
func TestQueuedTablesRefusedAfterTheRestore(t *testing.T) {
	const name = "late-refusal-queued"
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	backend := &lateRestoreBackend{}
	installBackend(t, name, backend)
	_, err := ApplyTables(lateOwner, []Table{inetTable("ze_kept")})
	require.NoError(t, err)

	restore, err := StageTableRestoreForBackend(t.Context(), []string{"late-refusal-target"}, name)
	require.NoError(t, err)
	result, err := ApplyTables(lateOwner, []Table{inetTable("ze_late")})
	require.NoError(t, err)
	require.Equal(t, ReconcileQueued, result)
	require.NoError(t, restore.Settle())

	backend.script(refuses("late"))
	require.NoError(t, ApplyAll())
	require.Equal(t, []string{"ze_kept"}, tableNames(registeredTables(lateOwner)))
	require.Len(t, lateRefusals(), 1)
}

// VALIDATES: a withdrawal, by each call that can make one, forgets the accepted set and the
// missing verdict of the owner. Tables it registers later are not replaced by the old ones.
// PREVENTS: a set from before the withdrawal that comes back into the dataplane.
// MUTATION: storeTables that keeps accepted for a nil set turns this red.
func TestWithdrawalForgetsTheRecords(t *testing.T) {
	for name, withdraw := range map[string]func() error{
		"RegisterTables": func() error { return RegisterTables(lateOwner, nil) },
		"ApplyTables": func() error {
			_, err := ApplyTables(lateOwner, nil)
			return err
		},
		"ReplaceTables": func() error {
			_, err := ReplaceTables(lateOwner, nil)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			backend := &scriptedBackend{}
			installBackend(t, "late-refusal-withdrawn", backend)
			applyUnanswered(t, backend, lateOwner, true)
			accepted, unanswered := registryRecords(lateOwner)
			require.True(t, accepted)
			require.True(t, unanswered)

			backend.script(nil)
			require.NoError(t, withdraw())
			require.Empty(t, registeredTables(lateOwner))
			accepted, unanswered = registryRecords(lateOwner)
			require.False(t, accepted)
			require.False(t, unanswered)

			require.NoError(t, RegisterTables(lateOwner, []Table{inetTable("ze_again")}))
			backend.script(refuses("bad"))
			_, err := ApplyTables(lateOwner, []Table{inetTable("ze_bad")})
			require.ErrorIs(t, err, errTestRefusal)
			require.Equal(t, []string{"ze_again"}, tableNames(registeredTables(lateOwner)))
		})
	}
}

// VALIDATES: a pass of another owner that the dataplane accepts confirms a set that got no
// answer, so a later refusal goes back to that set and not to the one before it.
// PREVENTS: tables that are active and that a later refusal of their owner takes out.
// MUTATION: settleAccepted without confirmTables turns this red.
func TestAnotherOwnersPassConfirmsAnUnansweredSet(t *testing.T) {
	backend := &scriptedBackend{}
	installBackend(t, "late-refusal-confirmed", backend)
	applyUnanswered(t, backend, lateOwner, true)

	backend.script(refuses("bad"))
	_, err := ApplyTables(laterOwner, []Table{inetTable("ze_other")})
	require.NoError(t, err)
	_, unanswered := registryRecords(lateOwner)
	require.False(t, unanswered)

	_, err = ApplyTables(lateOwner, []Table{inetTable("ze_bad")})
	require.ErrorIs(t, err, errTestRefusal)
	require.Equal(t, []string{"ze_late"}, tableNames(registeredTables(lateOwner)))
}

// VALIDATES: after any error ReplaceTables leaves the registry of its owner as it was, with
// its records, also for a withdrawal and for a registered set that got no verdict.
// PREVENTS: a commit that the plugin refused and that the next reconcile brings in, and a
// refused withdrawal that takes the running tables out.
// MUTATION: ReplaceTables with keepUnlessRefused turns the "no answer" cases red, and one
// that treats nil as ApplyTables does turns the withdrawals red.
func TestReplaceTablesChangesNothingAfterAnError(t *testing.T) {
	next := []Table{inetTable("ze_next")}
	for name, tt := range map[string]struct {
		tables     []Table
		answer     error
		unanswered bool
	}{
		"refused":                             {tables: next, answer: errTestRefusal},
		"no answer":                           {tables: next, answer: fmt.Errorf("late: %w", ErrKernelTimeout)},
		"answer lost":                         {tables: next, answer: fmt.Errorf("lost: %w", ErrApplyUnconfirmed)},
		"dataplane lost":                      {tables: next, answer: sdk.RunningConfigLost(errTestRefusal, "", "")},
		"withdrawal refused":                  {answer: errTestRefusal},
		"withdrawal with no answer":           {answer: fmt.Errorf("late: %w", ErrKernelTimeout)},
		"refused, unanswered set registered":  {tables: next, answer: errTestRefusal, unanswered: true},
		"no answer to either set of an owner": {tables: next, answer: fmt.Errorf("late: %w", ErrKernelTimeout), unanswered: true},
	} {
		t.Run(name, func(t *testing.T) {
			backend := &scriptedBackend{}
			installBackend(t, "late-refusal-replace", backend)
			want := []string{"ze_kept"}
			if tt.unanswered {
				want = []string{"ze_late"}
				applyUnanswered(t, backend, lateOwner, true)
			} else {
				_, err := ApplyTables(lateOwner, []Table{inetTable("ze_kept")})
				require.NoError(t, err)
			}

			backend.script(func([]string) (bool, error) { return false, tt.answer })
			result, err := ReplaceTables(lateOwner, tt.tables)
			require.ErrorIs(t, err, tt.answer)
			require.Equal(t, ReconcileUnspecified, result)
			require.Equal(t, want, tableNames(registeredTables(lateOwner)))
			accepted, unanswered := registryRecords(lateOwner)
			require.True(t, accepted)
			require.Equal(t, tt.unanswered, unanswered)
		})
	}
}

// VALIDATES: ReplaceTables registers the set that the dataplane accepts, and a nil set that
// it accepts withdraws the owner.
// PREVENTS: a ReplaceTables that never changes the registry, which the test above accepts.
func TestReplaceTablesRegistersWhatIsAccepted(t *testing.T) {
	backend := &scriptedBackend{}
	installBackend(t, "late-refusal-accepted", backend)
	for _, tables := range [][]Table{{inetTable("ze_kept")}, {inetTable("ze_next")}, nil} {
		result, err := ReplaceTables(lateOwner, tables)
		require.NoError(t, err)
		require.Equal(t, ReconcileApplied, result)
		require.Equal(t, tableNames(tables), tableNames(registeredTables(lateOwner)))
		holds, _ := backend.state()
		require.Equal(t, tableNames(tables), holds)
	}
}

// VALIDATES: putBackTables answers the refusal of the tables it puts back, also when they
// got no verdict before, and leaves them registered.
// PREVENTS: a commit that answers "the previous rules are active" while Ze took them out.
// MUTATION: putBackTables that calls Reconcile turns this red.
func TestPutBackAnswersTheRefusalOfItsTables(t *testing.T) {
	backend := &scriptedBackend{}
	installBackend(t, "late-refusal-put-back", backend)
	applyUnanswered(t, backend, lateOwner, true)

	backend.script(refuses("late"))
	_, err := putBackTables(lateOwner)
	require.ErrorIs(t, err, errTestRefusal)
	require.Equal(t, []string{"ze_late"}, tableNames(registeredTables(lateOwner)))
}

// VALIDATES: a put-back that a filter restore holds up answers queued and marks its tables
// as waiting for a verdict. The restore then says that a reconcile is owed, and that
// reconcile applies them.
// PREVENTS: the tables of a failed commit that stay active after the restore.
// MUTATION: queueCandidate without readAgain turns the check of the mark red.
func TestPutBackDuringARestoreOwesAReconcile(t *testing.T) {
	const name = "late-refusal-put-back-queued"
	backend := &lateRestoreBackend{}
	installBackend(t, name, backend)
	_, err := ApplyTables(lateOwner, []Table{inetTable("ze_kept")})
	require.NoError(t, err)
	backend.script(func([]string) (bool, error) {
		return true, fmt.Errorf("late: %w: %w", ErrApplyUnconfirmed, ErrKernelTimeout)
	})
	_, err = ReplaceTables(lateOwner, []Table{inetTable("ze_new")})
	require.ErrorIs(t, err, ErrApplyUnconfirmed)

	restore, err := StageTableRestoreForBackend(t.Context(), []string{"late-refusal-target"}, name)
	require.NoError(t, err)
	result, err := putBackTables(lateOwner)
	require.NoError(t, err)
	require.Equal(t, ReconcileQueued, result)
	_, unanswered := registryRecords(lateOwner)
	require.True(t, unanswered)
	require.NoError(t, restore.Settle())
	require.True(t, restore.NeedsReconcile())

	backend.script(nil)
	require.NoError(t, ApplyAll())
	holds, _ := backend.state()
	require.Equal(t, []string{"ze_kept"}, holds)
}

// VALIDATES: a put-back applies what the registry holds when it has the writer, not when it
// was asked for.
// PREVENTS: an address-group update that a notice pass applies between a failed commit and
// its put-back, and that the put-back undoes in the dataplane and in the registry.
// MUTATION: a pass that reads the registered tables before applyPass turns this red.
func TestPutBackAppliesTheNewestTables(t *testing.T) {
	backend := &scriptedBackend{}
	installBackend(t, "late-refusal-newest", backend)
	_, err := ApplyTables(lateOwner, []Table{inetTable("ze_kept")})
	require.NoError(t, err)

	putBack := reconcilePass{again: []string{lateOwner}, keep: keepAccepted}
	_, err = ApplyTables(lateOwner, []Table{inetTable("ze_newer")})
	require.NoError(t, err)
	result, err := applyPass(putBack)
	require.NoError(t, err)
	require.Equal(t, ReconcileApplied, result)
	require.Equal(t, []string{"ze_newer"}, tableNames(registeredTables(lateOwner)))
	holds, _ := backend.state()
	require.Equal(t, []string{"ze_newer"}, holds)
}
