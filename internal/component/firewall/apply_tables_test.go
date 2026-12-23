// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- one call that changes an owner's tables and applies them
// Related: registry.go -- ApplyTables
// Related: reconcile_pass.go -- candidateRule
// Related: engine_refused_commit_test.go -- scriptedBackend

package firewall

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: after ApplyTables the registry holds the tables that the answer says it does.
// PREVENTS: a refused table that makes every later reconcile fail, and tables that are lost
// because the dataplane was only late.
// MUTATION: keeps that answers true for each error turns the "previous" cases red, and one
// that answers false for each turns the "new" cases red.
func TestApplyTablesKeepsWhatWasNotRefused(t *testing.T) {
	const owner, backendName = "apply-tables-owner", "apply-tables"
	previous, next := []Table{inetTable("ze_previous")}, []Table{inetTable("ze_next")}
	answers := func(err error) func(t *testing.T, b *scriptedBackend) {
		return func(_ *testing.T, b *scriptedBackend) {
			b.script(func([]string) (bool, error) { return false, err })
		}
	}
	for name, tt := range map[string]struct {
		arrange func(t *testing.T, b *scriptedBackend)
		tables  []Table
		want    []string
		wantErr error
	}{
		"accepted":            {tables: next, want: []string{"ze_next"}},
		"refused":             {arrange: answers(errTestRefusal), tables: next, want: []string{"ze_previous"}, wantErr: errTestRefusal},
		"dataplane lost":      {arrange: answers(sdk.RunningConfigLost(errTestRefusal, "", "")), tables: next, want: []string{"ze_previous"}, wantErr: sdk.ErrRunningConfigLost},
		"no answer":           {arrange: answers(fmt.Errorf("late: %w", ErrKernelTimeout)), tables: next, want: []string{"ze_next"}, wantErr: ErrKernelTimeout},
		"answer lost":         {arrange: answers(fmt.Errorf("lost: %w", ErrApplyUnconfirmed)), tables: next, want: []string{"ze_next"}, wantErr: ErrApplyUnconfirmed},
		"withdrawn":           {tables: nil, want: []string{}},
		"withdrawal refused":  {arrange: answers(errTestRefusal), tables: nil, want: []string{}, wantErr: errTestRefusal},
		"refused by verifier": {arrange: refuseInVerifier(backendName), tables: next, want: []string{"ze_previous"}, wantErr: errTestRefusal},
		"no backend loaded":   {arrange: unloadBackends, tables: next, want: []string{"ze_next"}, wantErr: errFirewallBackendNotLoaded},
	} {
		t.Run(name, func(t *testing.T) {
			backend := &scriptedBackend{}
			installBackend(t, backendName, backend)
			_, err := ApplyTables(owner, previous)
			require.NoError(t, err)
			if tt.arrange != nil {
				tt.arrange(t, backend)
			}

			result, err := ApplyTables(owner, tt.tables)
			require.Equal(t, tt.want, tableNames(registeredTables(owner)))
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				require.Equal(t, ReconcileUnspecified, result)
				return
			}
			require.NoError(t, err)
			require.Equal(t, ReconcileApplied, result)
		})
	}
}

func refuseInVerifier(backend string) func(t *testing.T, b *scriptedBackend) {
	return func(t *testing.T, _ *scriptedBackend) {
		t.Helper()
		require.NoError(t, RegisterVerifier(backend, func([]Table) error { return errTestRefusal }))
	}
}

func unloadBackends(t *testing.T, _ *scriptedBackend) {
	t.Helper()
	autoload := defaultBackendForAutoload
	defaultBackendForAutoload = ""
	t.Cleanup(func() { defaultBackendForAutoload = autoload })
	resetBackends()
}

// VALIDATES: a table name without the ownership prefix changes nothing and reaches no backend.
// PREVENTS: a table that Ze can never remove, because it does not know it as its own.
func TestApplyTablesRefusesAForeignName(t *testing.T) {
	const owner = "apply-tables-owner"
	backend := &scriptedBackend{}
	installBackend(t, "apply-tables-name", backend)
	_, err := ApplyTables(owner, []Table{inetTable("ze_previous")})
	require.NoError(t, err)

	_, err = ApplyTables(owner, []Table{inetTable("foreign")})
	require.ErrorContains(t, err, "ownership prefix")
	require.Equal(t, []string{"ze_previous"}, tableNames(registeredTables(owner)))
	_, attempts := backend.state()
	require.Equal(t, 1, attempts)
}

// VALIDATES: during a filter restore ApplyTables stores the tables of an owner that the
// restore does not replace, for the reconcile that follows it, and nothing for one that it
// replaces. Both answers are "queued".
// PREVENTS: tables that no reconcile applies after the restore, and tables of the running
// config that overwrite the restored ones.
func TestApplyTablesDuringARestore(t *testing.T) {
	const name = "apply-tables-restore"
	b := &restoreRecordingBackend{}
	installBackend(t, name, b)
	_, err := ApplyTables("target", []Table{inetTable("ze_previous")})
	require.NoError(t, err)

	restore, err := StageTableRestoreForBackend(t.Context(), []string{"target"}, name)
	require.NoError(t, err)
	for _, owner := range []string{"target", "unrelated"} {
		result, err := ApplyTables(owner, []Table{inetTable("ze_" + owner)})
		require.NoError(t, err)
		require.Equal(t, ReconcileQueued, result, owner)
	}
	require.Equal(t, []string{"ze_previous"}, tableNames(registeredTables("target")))
	require.Equal(t, []string{"ze_unrelated"}, tableNames(registeredTables("unrelated")))
	require.Len(t, b.completed, 1, "a reconcile reached the backend that the restore owns")

	require.NoError(t, restore.Settle())
	require.True(t, restore.NeedsReconcile())
	require.NoError(t, ApplyAll())
	require.Equal(t, []string{"ze_previous", "ze_unrelated"}, b.last())
}

// VALIDATES: when a filter restore with a backend of its own is reserved after a pass took the
// writer, the pass keeps no table of an owner that the restore replaces.
// PREVENTS: tables of the running config that overwrite the restored ones.
// MUTATION: keeps without its test for errTableRestoreOwnsBackend turns this red.
func TestApplyTablesOvertakenByARestore(t *testing.T) {
	const name = "apply-tables-overtaken"
	resetBackends()
	resetTables()
	setActiveBackendName("") // resetBackends leaves the name of an earlier test.
	t.Cleanup(func() {
		resetBackends()
		resetTables()
	})
	require.NoError(t, RegisterBackend(name, func() (Backend, error) { return &restoreRecordingBackend{}, nil }))

	require.True(t, lockOrdinaryTableWriter())
	defer unlockTableWriter()
	restore, err := reserveTableRestore([]string{"target"}, name)
	require.NoError(t, err)
	defer func() { require.NoError(t, restore.Settle()) }()

	pass := reconcilePass{candidate: map[string][]Table{"target": {inetTable("ze_target")}}, keep: keepUnlessRefused}
	var seen applyObservation
	result, err := applyMerged(&pass, &seen)
	require.ErrorIs(t, err, errTableRestoreOwnsBackend)
	require.False(t, pass.keeps(result, err, seen.result != ""))
	require.Empty(t, registeredTables("target"))
}

// VALIDATES: a notice pass that meets a filter restore of the firewall says that it must run
// again, and records nothing as applied. The pass after a restore that changed nothing
// applies the newer dataset.
// PREVENTS: an address-group update that is lost for good, because the pass that did not
// apply it recorded it as applied, and each later one finds it unchanged.
// MUTATION: applyEngineTables that answers nil for errTableRestoreOwnsBackend turns this red.
func TestNoticePassDuringARestoreIsNotLost(t *testing.T) {
	const name = "notice-during-restore"
	registerTestSourcedSources(t)
	installBackend(t, name, &restoreRecordingBackend{})

	mem := newMemStateStore()
	reader := newSourcedReader(slogutil.DiscardLogger())
	reader.bind(mem, newFakeIssueReporter())
	id := policygroup.SourceIdentity{Kind: "url", URL: "https://lists.example.net/restore.txt"}
	mem.putDataset(t, "listed", id, 1, []netip.Prefix{mustTestPrefix("198.51.100.0/24")}, nil)
	cfg, err := parseAndVerifyFirewallSections([]sdk.ConfigSection{
		{Root: ConfigRoot, Data: fmt.Sprintf(`{"firewall":{"backend":%q,"table":{"edge":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":[{"name":"drop-listed","when":{"source-address":"@listed"},"then":{"drop":{}}}]}}}}}}`, name)},
		{Root: configRootPolicy, Data: `{"policy":{"address-group":{"listed":{"url":"https://lists.example.net/restore.txt"}}}}`},
	}, nil)
	require.NoError(t, err)
	reader.setInitialConfig(cfg)
	require.False(t, reader.reconcileInitial(t.Context()))
	before := registeredTables(ConfigRoot)

	restore, err := StageTableRestoreForBackend(t.Context(), []string{ConfigRoot, conntrackHelperOwner}, name)
	require.NoError(t, err)
	mem.putDataset(t, "listed", id, 2, []netip.Prefix{mustTestPrefix("203.0.113.0/24")}, nil)
	again := reader.executePass(t.Context(), sourcedPassReq{
		groups: map[string]struct{}{"listed": {}}, generations: []uint32{2},
	})
	require.NoError(t, restore.Settle())
	require.True(t, again, "the pass does not ask to run again")
	require.Equal(t, before, registeredTables(ConfigRoot))
	require.Equal(t, uint32(1), reader.appliedGeneration())
	require.Empty(t, reader.captureSnapshot().applyErrors, "a pass that waits is reported as a failure")

	require.False(t, reader.executePass(t.Context(), sourcedPassReq{readAll: true}))
	require.Equal(t, uint32(2), reader.appliedGeneration())
	require.NotEqual(t, before, registeredTables(ConfigRoot))
}

// VALIDATES: a contributed set that the backend refuses costs one apply and leaves the
// previous set registered. When the answer was lost, Ze applies the previous set again and
// the error says so.
// PREVENTS: a second apply after a plain refusal, which resets the counters of every rule,
// and a refused contribution that stays in the kernel.
// MUTATION: replaceContributedTables that calls ApplyAll after each error turns "refused" red.
func TestRefusedContributionKeepsThePreviousSet(t *testing.T) {
	for name, tt := range map[string]struct {
		taken    bool
		failure  error
		attempts int
		why      string
	}{
		"refused":     {false, errTestRefusal, 1, "keeps the tables it held"},
		"answer lost": {true, fmt.Errorf("lost: %w", ErrApplyUnconfirmed), 2, "applied the owner's previous set again"},
	} {
		t.Run(name, func(t *testing.T) {
			openContributionLab(t)
			backend := &scriptedBackend{}
			require.NoError(t, RegisterBackend("contribution-scripted", func() (Backend, error) { return backend, nil }))
			require.NoError(t, LoadBackend("contribution-scripted"))
			proc := contributionProcess()
			_, err := replaceContributedTables(proc, []Table{inetTable(replaceTestTable)})
			require.NoError(t, err)
			_, before := backend.state()

			backend.script(func(names []string) (bool, error) {
				if len(names) > 1 {
					return tt.taken, tt.failure
				}
				return true, nil
			})
			_, err = replaceContributedTables(proc, []Table{inetTable(replaceTestTable), inetTable(replaceTestRefused)})
			failure, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "got %T", err)
			require.Contains(t, failure.Why(), tt.why)

			holds, attempts := backend.state()
			require.Equal(t, []string{replaceTestTable}, holds)
			require.Equal(t, before+tt.attempts, attempts)
			require.Equal(t, []string{replaceTestTable}, tableNames(registeredTables(replaceTestOwner)))
		})
	}
}

// VALIDATES: the engine's rollback registers the config it goes back to, also when the
// dataplane does not take it, so the next reconcile applies that config.
// PREVENTS: a rollback that fails and leaves the config rolled back in the registry.
// MUTATION: rollbackAndRestoreSnapshot with keepAccepted turns this red.
func TestRollbackRegistersThePreviousTablesWhenItFails(t *testing.T) {
	backend := &scriptedBackend{}
	installBackend(t, "rollback-registers", backend)
	reader := newSourcedReader(slogutil.DiscardLogger())
	reader.bind(newMemStateStore(), newFakeIssueReporter())
	previous := &firewallConfig{StaticTables: []Table{inetTable("ze_previous")}}
	require.NoError(t, registerConfigTables(&firewallConfig{Tables: []Table{inetTable("ze_new")}}))

	backend.script(refuses("previous"))
	require.ErrorIs(t, reader.rollbackAndRestoreSnapshot(context.Background(), previous, sourcedSnapshot{}), errTestRefusal)
	require.Equal(t, []string{"ze_previous"}, tableNames(registeredTables(ConfigRoot)))
}
