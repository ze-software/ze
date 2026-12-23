// Design: docs/architecture/firewall/README.md -- what a commit that failed or was rolled back tells and leaves
// Related: engine.go -- answerRefusedApply, closeUnusedBackend, the undo of OnConfigApply
// Related: answer.go -- CauseOf, JoinPutBackFailure, AnswerPutBack
// Related: engine_refused_commit_test.go -- installScripted, refusedCommitConfig

package firewall

import (
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: the rollback of an accepted commit puts back the tables of the registry and the
// options also when the previous backend does not load, and its error names that backend.
// PREVENTS: a config rolled back that the next reconcile of any owner applies again.
// MUTATION: an undo that returns the error of loadPreviousBackend before
// rollbackAndRestoreSnapshot turns this red.
func TestRollbackRestoresTablesWhenPreviousBackendDoesNotLoad(t *testing.T) {
	const oldName, newName = "rollback-load-old", "rollback-load-new"
	next := installScripted(t, newName)[0]
	var broken atomic.Bool
	require.NoError(t, RegisterBackend(oldName, func() (Backend, error) {
		if broken.Load() {
			return nil, errTestRefusal
		}
		return &scriptedBackend{}, nil
	}))
	t.Cleanup(func() { require.NoError(t, UnregisterBackendForTest(oldName)) })
	call := startConfigEngine(t, refusedCommitConfig(oldName, "kept", false, ""))
	require.NoError(t, commitConfig(t, call, refusedCommitConfig(newName, "new", true, "")))
	kept := []string{tableNamePrefix + "kept"}

	broken.Store(true)
	err := rollBack(call)
	require.ErrorContains(t, err, oldName)
	require.ErrorContains(t, err, errTestRefusal.Error())
	require.Equal(t, kept, tableNames(registeredTables(ConfigRoot)))
	require.False(t, FlushOnShutdownEnabled(), "the rollback left the flush option of the commit")

	require.NoError(t, ApplyAll())
	require.Equal(t, newName, ActiveBackendName())
	holds, _ := next.state()
	require.Equal(t, kept, holds)
}

// lateAnswer is the operator error of a backend whose answer was lost: it tells the state
// of that moment, and ends with a fix.
func lateAnswer() error {
	return opererr.Wrap(fmt.Errorf("%w: %w", ErrApplyUnconfirmed, ErrKernelTimeout),
		"Ze could not confirm the firewall update",
		"The kernel did not answer in time. The new rules may already be active", "nft list ruleset")
}

// VALIDATES: the error of a commit whose answer was lost tells what is active after the
// put-back: the previous rules, the previous rules once the restore ends, or neither. It
// has one fix line, and errors.Is still finds the lost answer.
// PREVENTS: an error that says that the new rules may be active after Ze took them out, and
// two fixes that contradict each other.
// MUTATION: AnswerPutBack or JoinPutBackFailure without CauseOf turns this red.
func TestAnswerAfterAPutBackTellsWhatIsActive(t *testing.T) {
	for name, tt := range map[string]struct {
		result  ReconcileResult
		putBack error
		want    string
		not     string
	}{
		"applied":     {result: ReconcileApplied, want: "applied the previous firewall rules again and they are active", not: "filter restore"},
		"queued":      {result: ReconcileQueued, want: "applies the previous firewall rules when it ends", not: "they are active"},
		"not applied": {putBack: lateAnswer(), want: "applying the previous tables again failed", not: "they are active"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			err := answerRefusedApply(fmt.Errorf("firewall reload: %w", lateAnswer()), false, func() (ReconcileResult, error) {
				calls++
				return tt.result, tt.putBack
			})
			require.Equal(t, 1, calls)
			require.ErrorContains(t, err, tt.want)
			require.NotContains(t, err.Error(), tt.not)
			require.NotContains(t, err.Error(), "may already be active")
			require.Equal(t, 1, strings.Count(err.Error(), "fix: "), "%v", err)
			require.ErrorIs(t, err, ErrApplyUnconfirmed)
			require.Equal(t, tt.putBack != nil, errors.Is(err, sdk.ErrRunningConfigLost))
		})
	}
}

// VALIDATES: a commit that a new backend refuses tells applied from queued, and the fix of
// the refusal stays the last line.
// PREVENTS: "they are active" about rules that wait for a filter restore.
// MUTATION: answerRefusedApply that does not read the result turns "queued" red.
func TestAnswerOfARefusedSwitchTellsQueuedFromApplied(t *testing.T) {
	const fix = "remove the term"
	refusal := opererr.Wrap(errTestRefusal, "The backend cannot do this", "VPP has no such match", fix)
	for name, tt := range map[string]struct {
		result ReconcileResult
		want   string
		not    string
	}{
		"applied": {ReconcileApplied, "applied the previous firewall rules again and they are active", "filter restore"},
		"queued":  {ReconcileQueued, "when the filter restore in progress ends", "they are active"},
	} {
		t.Run(name, func(t *testing.T) {
			err := answerRefusedApply(refusal, true, func() (ReconcileResult, error) { return tt.result, nil })
			require.ErrorIs(t, err, errTestRefusal)
			require.ErrorContains(t, err, tt.want)
			require.NotContains(t, err.Error(), tt.not)
			require.True(t, strings.HasSuffix(err.Error(), "fix: "+fix), "%v", err)
		})
	}
}

// stuckBackend is a backend that does not close.
type stuckBackend struct{ scriptedBackend }

func (*stuckBackend) Close() error { return errTestRefusal }

// VALIDATES: closeUnusedBackend answers false for a backend whose Close fails, and for one
// that holds a table, which stays loaded.
// PREVENTS: a log line and an answer that say "closed" for a backend that did not close.
// MUTATION: closeUnusedBackend that answers true after the error of Close turns this red.
func TestCloseUnusedBackendAnswersFalseWhenItDoesNotClose(t *testing.T) {
	t.Run("close fails", func(t *testing.T) {
		installBackend(t, "stuck-close", &stuckBackend{})
		StoreLastApplied(nil)
		require.False(t, closeUnusedBackend(Logger()))
	})
	t.Run("holds a table", func(t *testing.T) {
		installBackend(t, "stuck-holds", &scriptedBackend{})
		t.Cleanup(func() { StoreLastApplied(nil) })
		_, err := ApplyTables(lateOwner, []Table{inetTable("ze_kept")})
		require.NoError(t, err)
		require.False(t, closeUnusedBackend(Logger()))
		require.NotNil(t, GetBackend())
	})
}
