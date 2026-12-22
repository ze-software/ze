// Design: docs/architecture/core-design.md -- fib-kernel owns a route by prefix and table
// Related: routekey.go -- routeKey, the identity these tests observe from outside
// Related: srv6_pertable_integration_linux_test.go -- the same identity on a real kernel

package fibkernel

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/routewatch"
	"github.com/ze-software/ze/internal/core/rtproto"
	fibevents "github.com/ze-software/ze/internal/plugins/fib/kernel/events"
)

// These tests look at the writer from outside: what it asked the backend to do,
// what it reported, and what it answered. None of them reads an ownership map.
const (
	perTableMain   uint32 = 254
	perTableVRF    uint32 = 1001
	perTablePrefix        = "10.0.0.0/8"
	perTableHop           = "192.0.2.1"
	// perTableVRFName is how a report names the prefix in perTableVRF.
	perTableVRFName = perTablePrefix + " table 1001"
	// perTableDistance is the priority slot of every route these tests install.
	perTableDistance = 20
)

func perTableChange(action routeaction.Action, table uint32) incomingChange {
	return incomingChange{
		Action: action, Prefix: netip.MustParsePrefix(perTablePrefix), NextHop: netip.MustParseAddr(perTableHop),
		Protocol: "bgp", Distance: perTableDistance, TableID: table,
	}
}

func applyPerTable(fib *fibKernel, changes ...incomingChange) {
	fib.processEvent(makeSysribPayload(changes))
}

// perTableRoute is the listing entry of one healthy route of these tests.
func perTableRoute(table uint32) installedRoute {
	return installedRoute{prefix: perTablePrefix, nextHop: perTableHop, table: table, metric: perTableDistance}
}

func perTableOp(kind string, table uint32) tableMoveOp {
	return tableMoveOp{kind: kind, prefix: perTablePrefix, table: table}
}

// deletedTables answers the table of each delete the backend was asked for, in
// ascending order.
func deletedTables(backend *tableMoveBackend) []uint32 {
	var tables []uint32
	for _, op := range backend.ops {
		if op.kind == "del" {
			tables = append(tables, op.table)
		}
	}
	slices.Sort(tables)
	return tables
}

type perTableRow struct {
	Prefix  string `json:"prefix"`
	TableID uint32 `json:"table-id"`
	NextHop string `json:"next-hop"`
}

// installedRows answers what show fib kernel answers.
func installedRows(t *testing.T, fib *fibKernel) []perTableRow {
	t.Helper()
	raw, err := json.Marshal(fib.showInstalled())
	require.NoError(t, err)
	var rows []perTableRow
	require.NoError(t, json.Unmarshal(raw, &rows))
	return rows
}

func rowsFor(tables ...uint32) []perTableRow {
	rows := make([]perTableRow, 0, len(tables))
	for _, table := range tables {
		rows = append(rows, perTableRow{Prefix: perTablePrefix, TableID: table, NextHop: perTableHop})
	}
	return rows
}

// syncFailureWarningDetail answers the detail of the fib-sync-failure warning
// for subject, or nil when there is no such warning.
func syncFailureWarningDetail(subject string) map[string]any {
	warnings := report.Warnings()
	for i := range warnings {
		if warnings[i].Code == reportCodeFIBSyncFailure && warnings[i].Subject == subject {
			return warnings[i].Detail
		}
	}
	return nil
}

// VALIDATES: AC-2 -- a prefix in tables 254 and 1001 is two routes. Withdrawing
// one deletes it from its own table and leaves the other owned and installed.
// PREVENTS: the second table taking the first one's route away, and a withdrawal
// in one table losing ownership of the route in the other.
func TestKernelPerTableRouteIdentity(t *testing.T) {
	for _, tc := range []struct {
		name            string
		withdrawn, kept uint32
	}{
		{"withdraw table 1001", perTableVRF, perTableMain},
		{"withdraw main", perTableMain, perTableVRF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			backend := newTableMoveBackend()
			fib := newFIBKernel(backend)

			applyPerTable(fib, perTableChange(routeaction.Add, perTableMain))
			applyPerTable(fib, perTableChange(routeaction.Add, perTableVRF))
			require.Equal(t, []tableMoveOp{perTableOp("add", perTableMain), perTableOp("add", perTableVRF)}, backend.ops)
			require.Equal(t, rowsFor(perTableMain, perTableVRF), installedRows(t, fib))

			backend.ops = nil
			applyPerTable(fib, perTableChange(routeaction.Withdraw, tc.withdrawn))
			assert.Equal(t, []tableMoveOp{perTableOp("del", tc.withdrawn)}, backend.ops)
			assert.Equal(t, rowsFor(tc.kept), installedRows(t, fib))

			// A replace, not an exclusive add, shows the writer still owns it.
			backend.ops = nil
			applyPerTable(fib, perTableChange(routeaction.Update, tc.kept))
			assert.Equal(t, []tableMoveOp{perTableOp("replace", tc.kept)}, backend.ops)
			assert.Empty(t, report.Errors(0))
		})
	}
}

// VALIDATES: a change for a prefix in a second named table adds that route and
// deletes nothing in the first, for an add and for an update.
// PREVENTS: the writer taking a second table for a move and removing the route
// of the first.
func TestKernelSecondTableIsNotAMove(t *testing.T) {
	const first, second uint32 = 100, 200
	for _, action := range []routeaction.Action{routeaction.Add, routeaction.Update} {
		t.Run(action.String(), func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			backend := newTableMoveBackend()
			fib := newFIBKernel(backend)
			applyPerTable(fib, perTableChange(routeaction.Add, first))
			backend.ops = nil

			applyPerTable(fib, perTableChange(action, second))

			assert.Equal(t, []tableMoveOp{perTableOp("add", second)}, backend.ops,
				"the second table takes one exclusive add and the first is not touched")
			assert.Equal(t, rowsFor(first, second), installedRows(t, fib))
			assert.Empty(t, report.Errors(0))
			assert.Empty(t, report.Warnings())
		})
	}
}

// VALIDATES: AC-10 -- after a restart that announces a prefix in one table
// again, the sweep removes the stale route of the other table and that one only.
// PREVENTS: a refresh in one table keeping the stale route of another, and the
// sweep deleting the refreshed route.
func TestKernelSweepPerTableAndPrefix(t *testing.T) {
	for _, tc := range []struct {
		name             string
		refreshed, stale uint32
	}{
		{"main announced again", perTableMain, perTableVRF},
		{"table 1001 announced again", perTableVRF, perTableMain},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			backend := newTableMoveBackend()
			backend.zeRoutes = []installedRoute{perTableRoute(perTableMain), perTableRoute(perTableVRF)}
			fib := newFIBKernel(backend)
			stale := fib.startupSweep()

			applyPerTable(fib, perTableChange(routeaction.Add, tc.refreshed))
			require.Equal(t, []tableMoveOp{perTableOp("replace", tc.refreshed)}, backend.ops,
				"the announcement takes over the route startup retained in its own table")

			backend.ops = nil
			fib.sweepStale(stale)
			assert.Equal(t, []tableMoveOp{perTableOp("del", tc.stale)}, backend.ops)
			assert.Equal(t, rowsFor(tc.refreshed), installedRows(t, fib))

			backend.ops = nil
			fib.flushRoutes()
			assert.Equal(t, []uint32{tc.refreshed}, deletedTables(backend), "the swept route is no longer owned")
		})
	}
}

// VALIDATES: AC-27 -- a refused install raises fib-sync-failure under a subject
// that names the table, a success in the other table does not clear it, and its
// own success does; the main table keeps the prefix alone as subject.
// PREVENTS: a success in one table hiding a failure in another.
func TestKernelReportsNameTheTable(t *testing.T) {
	for _, tc := range []struct {
		name            string
		refused, other  uint32
		subject, absent string
	}{
		{"table 1001 refused", perTableVRF, perTableMain, perTableVRFName, perTablePrefix},
		{"main refused", perTableMain, perTableVRF, perTablePrefix, perTableVRFName},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			backend := newTableMoveBackend()
			backend.failAddTable[tc.refused] = errors.New("network is unreachable")
			fib := newFIBKernel(backend)

			applyPerTable(fib, perTableChange(routeaction.Add, tc.refused))
			detail := syncFailureWarningDetail(tc.subject)
			require.NotNil(t, detail, "no fib-sync-failure warning with subject %q", tc.subject)
			assert.Equal(t, perTablePrefix, detail["prefix"])
			assert.Equal(t, tc.refused, detail["table-id"])
			assert.Equal(t, 1, countSyncFailureErrors(tc.subject))

			applyPerTable(fib, perTableChange(routeaction.Add, tc.other))
			assert.True(t, hasSyncFailureWarning(tc.subject), "a success in table %d cleared the warning of table %d", tc.other, tc.refused)
			assert.False(t, hasSyncFailureWarning(tc.absent))

			delete(backend.failAddTable, tc.refused)
			fib.retryDuePending(time.Now().Add(time.Hour))
			assert.False(t, hasSyncFailureWarning(tc.subject), "the installed route kept its warning")
			assert.Equal(t, rowsFor(perTableMain, perTableVRF), installedRows(t, fib))
		})
	}

	t.Run("declared columns", func(t *testing.T) {
		decls := commandDecls()
		require.Len(t, decls, 1)
		assert.Equal(t, []string{"prefix", "table-id", "next-hop"}, decls[0].Columns)
	})

	t.Run("external change", func(t *testing.T) {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)
		bus := startFIBKernelOnTestBus(t)
		var payloads []string
		t.Cleanup(bus.Subscribe(fibevents.Namespace, fibevents.EventExternalChange, func(payload any) {
			text, ok := payload.(string)
			if !ok {
				t.Errorf("external-change payload is %T, want string", payload)
				return
			}
			payloads = append(payloads, text)
		}))
		backend := newTableMoveBackend()
		fib := newFIBKernel(backend)
		applyPerTable(fib, perTableChange(routeaction.Add, perTableVRF), perTableChange(routeaction.Add, perTableMain))
		backend.ops = nil

		fib.handleExternalChange(routewatch.RouteEvent{
			Action: routewatch.ActionRemove, Prefix: netip.MustParsePrefix(perTablePrefix),
			TableID: perTableVRF, Protocol: rtproto.FIBKernel, Metric: perTableDistance,
		})

		assert.Equal(t, []tableMoveOp{perTableOp("replace", perTableVRF)}, backend.ops, "the route goes back into its own table")
		require.Len(t, payloads, 1)
		var event struct {
			Prefix   string `json:"prefix"`
			TableID  uint32 `json:"table-id"`
			Resolved string `json:"resolved"`
		}
		require.NoError(t, json.Unmarshal([]byte(payloads[0]), &event))
		assert.Equal(t, perTablePrefix, event.Prefix)
		assert.Equal(t, perTableVRF, event.TableID)
		assert.Equal(t, "reasserted", event.Resolved)
	})
}

// VALIDATES: AC-27 -- a table 1001 change that waits for its retry is still
// installed by that retry after main installed the prefix, and after main
// withdrew it.
// PREVENTS: a change in one table canceling the retry of another.
func TestKernelRetryPerTable(t *testing.T) {
	for _, tc := range []struct {
		name    string
		actions []routeaction.Action
		want    []perTableRow
	}{
		{"main installs", []routeaction.Action{routeaction.Add}, rowsFor(perTableMain, perTableVRF)},
		{"main withdraws", []routeaction.Action{routeaction.Add, routeaction.Withdraw}, rowsFor(perTableVRF)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			backend := newTableMoveBackend()
			backend.failAddTable[perTableVRF] = errors.New("network is unreachable")
			fib := newFIBKernel(backend)
			applyPerTable(fib, perTableChange(routeaction.Add, perTableVRF))
			for _, action := range tc.actions {
				applyPerTable(fib, perTableChange(action, perTableMain))
			}

			delete(backend.failAddTable, perTableVRF)
			backend.ops = nil
			fib.retryDuePending(time.Now().Add(time.Hour))

			assert.Equal(t, []tableMoveOp{perTableOp("add", perTableVRF)}, backend.ops)
			assert.Equal(t, tc.want, installedRows(t, fib))
			assert.False(t, hasSyncFailureWarning(perTableVRFName))
		})
	}
}

// VALIDATES: AC-28 -- the sweep, the stop flush and the recovery each count one
// route when one table refuses, and name it with its table, or by its prefix
// alone in main; the flush counts the route still listed and names its table.
// PREVENTS: a report that leaves the operator to guess the table, and a residue
// that counts the same prefix in a table the flush never touched.
func TestKernelFirstFailureNamesTheTable(t *testing.T) {
	refusal := errors.New("operation not permitted")
	for _, tc := range []struct {
		name          string
		refused, kept uint32
		first         string
	}{
		{"table 1001 refused", perTableVRF, perTableMain, perTableVRFName},
		{"main refused", perTableMain, perTableVRF, perTablePrefix},
	} {
		t.Run(tc.name+"/sweep", func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			backend := newTableMoveBackend()
			backend.failDelTable[tc.refused] = refusal
			backend.zeRoutes = []installedRoute{perTableRoute(perTableMain), perTableRoute(perTableVRF)}
			fib := newFIBKernel(backend)

			fib.sweepStale(fib.startupSweep())

			issues := sweepIssues()
			require.Len(t, issues, 1)
			assert.Equal(t, 1, issues[0].Detail["failed"])
			assert.Equal(t, 2, issues[0].Detail["stale"])
			assert.Equal(t, tc.first, issues[0].Detail["first-failure"])
			assert.Contains(t, issues[0].Message, "first "+tc.first+": ")
		})

		t.Run(tc.name+"/flush", func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			backend := newTableMoveBackend()
			fib := newFIBKernel(backend)
			applyPerTable(fib, perTableChange(routeaction.Add, perTableMain))
			applyPerTable(fib, perTableChange(routeaction.Add, perTableVRF))
			backend.failDelTable[tc.refused] = refusal
			// Table 1002 holds a Ze route this writer never owned, so the
			// flush removed nothing there and does not count it.
			backend.zeRoutes = []installedRoute{perTableRoute(1002), perTableRoute(tc.refused)}

			fib.flushRoutes()

			issues := flushIssues()
			require.Len(t, issues, 1)
			detail := issues[0].Detail
			assert.Equal(t, 2, detail["owned"])
			assert.Equal(t, 1, detail["failed"])
			assert.Equal(t, tc.first, detail["first-failure"])
			assert.Equal(t, 1, detail["residue"])
			assert.Equal(t, perTablePrefix, detail["first-residue"])
			assert.Equal(t, tc.refused, detail["first-residue-table"])
		})

		t.Run(tc.name+"/recovery", func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			backend := newTableMoveBackend()
			fib := newFIBKernel(backend)
			applyPerTable(fib, perTableChange(routeaction.Add, perTableMain))
			applyPerTable(fib, perTableChange(routeaction.Add, perTableVRF))
			backend.failAddTable[tc.refused] = errors.New("network is unreachable")
			backend.zeRoutes = []installedRoute{perTableRoute(tc.kept)}
			backend.ops = nil

			fib.recoverMissingRoutes(t.Context())

			assert.Equal(t, []tableMoveOp{perTableOp("add", tc.refused)}, backend.ops, "only the missing route is restored")
			detail := syncFailureWarningDetail(routeRecoverySubject)
			require.NotNil(t, detail)
			assert.Equal(t, 1, detail["routes-not-restored"])
			assert.Equal(t, tc.first, detail["first-prefix"])
		})
	}
}

// VALIDATES: AC-29 -- the drift check counts and compares the routes of every
// table, names a finding of table 1001 with its table, and says nothing about
// the main route; doctor-dataplane-drift is raised for each finding and not for
// a clean check.
// PREVENTS: drift in a network instance table going unseen.
func TestKernelDriftPerTable(t *testing.T) {
	inMain, inVRF := perTableRoute(perTableMain), perTableRoute(perTableVRF)
	otherHop := inVRF
	otherHop.nextHop = "192.0.2.9"
	extra := installedRoute{prefix: "10.7.0.0/16", nextHop: perTableHop, table: perTableVRF, metric: perTableDistance}
	for _, tc := range []struct {
		name    string
		listing []installedRoute
		kind    drift.Kind // empty when the check is clean
		subject string
	}{
		{"clean", []installedRoute{inMain, inVRF}, "", ""},
		{"missing", []installedRoute{inMain}, drift.KindMissing, perTableVRFName},
		{"mismatch", []installedRoute{inMain, otherHop}, drift.KindMismatch, perTableVRFName},
		{"extra", []installedRoute{inMain, inVRF, extra}, drift.KindExtra, "10.7.0.0/16 table 1001"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			backend := newTableMoveBackend()
			fib := newFIBKernel(backend)
			applyPerTable(fib, perTableChange(routeaction.Add, perTableMain))
			applyPerTable(fib, perTableChange(routeaction.Add, perTableVRF))
			backend.zeRoutes = tc.listing

			out := fib.checkDrift()

			assert.Equal(t, 2, out.Checked, "the routes of both tables are checked")
			if tc.kind == "" {
				assert.Equal(t, string(drift.StatusClean), out.Status)
				assert.Empty(t, out.Findings)
				assert.Empty(t, driftDiagnostics(t, fib))
				return
			}
			assert.Equal(t, string(drift.StatusDrifted), out.Status)
			require.Len(t, out.Findings, 1)
			assert.Equal(t, string(tc.kind), out.Findings[0].Kind)
			assert.Equal(t, tc.subject, out.Findings[0].Subject)
			assert.Len(t, driftDiagnostics(t, fib), 1)
		})
	}
}

// driftDiagnostics runs the registered doctor check over fib's drift check and
// answers the diagnostics it raised for this plugin.
func driftDiagnostics(t *testing.T, fib *fibKernel) []diagnostic.Diagnostic {
	t.Helper()
	unregister := drift.Register(pluginName, func(context.Context) drift.Report {
		out := fib.checkDrift()
		return drift.Report{
			Subsystem: out.Subsystem, Status: drift.Status(out.Status),
			Checked: out.Checked, Drifted: out.Drifted, Findings: []drift.Finding{},
		}
	})
	defer unregister()
	checks := diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhaseRuntime)
	index := slices.IndexFunc(checks, func(check diagnostic.DoctorCheck) bool { return check.Name == "dataplane-drift" })
	require.GreaterOrEqual(t, index, 0, "the dataplane-drift doctor check is not registered")
	var raised []diagnostic.Diagnostic
	found := checks[index].Check(diagnostic.DoctorCheckContext{})
	for i := range found {
		if found[i].Code == drift.CodeDoctorDataplaneDrift && strings.Contains(found[i].Message, pluginName) {
			raised = append(raised, found[i])
		}
	}
	return raised
}

// partialReplaceBackend answers the next replace as the kernel backend does when
// the new priority went in and left superseded entries it could not delete. Its
// constructor supplies the recorder; its zero value is invalid.
type partialReplaceBackend struct {
	*tableMoveBackend
	left int
}

func (b *partialReplaceBackend) replaceRichRoute(r RichRoute) error {
	if err := b.tableMoveBackend.replaceRichRoute(r); err != nil {
		return err
	}
	if b.left == 0 {
		return nil
	}
	left := b.left
	b.left = 0
	return &supersededDeleteError{table: r.TableID, count: left, err: errors.New("operation not permitted")}
}

// VALIDATES: a priority the kernel refused to delete, and two stale priorities,
// are each deleted once in their own table: by the withdrawal, by the sweep, and
// by the stop flush, which tries again what the sweep was refused.
// PREVENTS: a leftover forwarding after Ze gave the route up, and a second delete
// in a table that holds one route, which would take another Ze route with it.
func TestKernelLeftoverCountPerTable(t *testing.T) {
	// superseded leaves one refused priority in table 1001 beside the two
	// installed routes.
	superseded := func(t *testing.T) (*fibKernel, *tableMoveBackend) {
		t.Helper()
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)
		backend := &partialReplaceBackend{tableMoveBackend: newTableMoveBackend()}
		fib := newFIBKernel(backend)
		applyPerTable(fib, perTableChange(routeaction.Add, perTableMain))
		applyPerTable(fib, perTableChange(routeaction.Add, perTableVRF))
		backend.left = 1
		update := perTableChange(routeaction.Update, perTableVRF)
		update.Distance = 200
		applyPerTable(fib, update)
		require.True(t, hasSyncFailureWarning(perTableVRFName), "control: the refused priority raised no warning")
		require.Empty(t, deletedTables(backend.tableMoveBackend), "control: nothing is deleted yet")
		return fib, backend.tableMoveBackend
	}
	// stale is a restart that finds two priorities in table 1001 and one route
	// in main.
	stale := func(t *testing.T) (*fibKernel, *tableMoveBackend) {
		t.Helper()
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)
		second := perTableRoute(perTableVRF)
		second.metric = 200
		backend := newTableMoveBackend()
		backend.zeRoutes = []installedRoute{perTableRoute(perTableMain), perTableRoute(perTableVRF), second}
		return newFIBKernel(backend), backend
	}

	t.Run("superseded, withdrawal", func(t *testing.T) {
		fib, backend := superseded(t)
		applyPerTable(fib, perTableChange(routeaction.Withdraw, perTableVRF))
		assert.Equal(t, []uint32{perTableVRF, perTableVRF}, deletedTables(backend))
		assert.False(t, hasSyncFailureWarning(perTableVRFName))
		assert.Equal(t, rowsFor(perTableMain), installedRows(t, fib))
	})

	t.Run("superseded, flush", func(t *testing.T) {
		fib, backend := superseded(t)
		fib.flushRoutes()
		assert.Equal(t, []uint32{perTableMain, perTableVRF, perTableVRF}, deletedTables(backend))
		assert.Empty(t, flushIssues())
	})

	t.Run("stale, sweep", func(t *testing.T) {
		fib, backend := stale(t)
		listed := fib.startupSweep()
		applyPerTable(fib, perTableChange(routeaction.Add, perTableMain))
		fib.sweepStale(listed)
		assert.Equal(t, []uint32{perTableVRF, perTableVRF}, deletedTables(backend))
		assert.Equal(t, rowsFor(perTableMain), installedRows(t, fib))
	})

	t.Run("stale, withdrawal then sweep", func(t *testing.T) {
		fib, backend := stale(t)
		listed := fib.startupSweep()
		applyPerTable(fib, perTableChange(routeaction.Add, perTableMain), perTableChange(routeaction.Withdraw, perTableVRF))
		assert.Equal(t, []uint32{perTableVRF}, deletedTables(backend), "one delete removes one priority")
		backend.ops = nil
		fib.sweepStale(listed)
		assert.Equal(t, []uint32{perTableVRF}, deletedTables(backend), "the sweep removes the other")
	})

	t.Run("stale, flush before the sweep", func(t *testing.T) {
		fib, backend := stale(t)
		fib.startupSweep()
		backend.zeRoutes = nil
		fib.flushRoutes()
		assert.Equal(t, []uint32{perTableMain, perTableVRF, perTableVRF}, deletedTables(backend))
		assert.Empty(t, flushIssues())
	})

	t.Run("stale, flush after a refused sweep", func(t *testing.T) {
		fib, backend := stale(t)
		listed := fib.startupSweep()
		applyPerTable(fib, perTableChange(routeaction.Add, perTableMain))
		backend.failDelTable[perTableVRF] = errors.New("operation not permitted")
		fib.sweepStale(listed)
		delete(backend.failDelTable, perTableVRF)
		backend.zeRoutes = nil
		backend.ops = nil
		fib.flushRoutes()
		assert.Equal(t, []uint32{perTableMain, perTableVRF, perTableVRF}, deletedTables(backend))
		assert.Empty(t, flushIssues())
	})
}

// VALIDATES: AC-2 -- an SRv6 route in tables 254 and 1001 is two routes that
// differ in the table alone, so both carry the same Service SID, and the
// withdrawal of one leaves the other.
// PREVENTS: the second table losing the encapsulation, or taking the first
// table's route away.
func TestKernelSRv6RoutePerTable(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	backend := newRichMockBackend()
	fib := newFIBKernel(backend)
	sid := netip.MustParseAddr("2001:db8:5::1")
	entry := perTableChange(routeaction.Add, perTableMain)
	entry.SRv6SID = sid
	applyPerTable(fib, entry)
	entry.TableID = perTableVRF
	applyPerTable(fib, entry)

	require.Len(t, backend.richAdded, 2)
	assert.Equal(t, sid, backend.richAdded[0].SRv6SID)
	assert.Equal(t, perTableMain, backend.richAdded[0].TableID)
	second := backend.richAdded[0]
	second.TableID = perTableVRF
	assert.Equal(t, second, backend.richAdded[1], "the two routes differ in the table alone")
	assert.Empty(t, backend.richDeleted)

	entry.Action = routeaction.Withdraw
	applyPerTable(fib, entry)
	assert.Equal(t, []uint32{perTableVRF}, backend.richDelTables)
	assert.Equal(t, rowsFor(perTableMain), installedRows(t, fib))
}

// VALIDATES: a change that names the main table as 254 and carries only a prefix
// and a next hop takes the plain path, on a backend that serves main alone and on
// one that serves every table.
// PREVENTS: a producer that names 254 being refused by a main-table backend, or
// losing the plain install path every main route took while the table read 0.
func TestKernelMainTableTakesThePlainPath(t *testing.T) {
	change := perTableChange(routeaction.Add, perTableMain)
	change.Distance = 0
	updated := change
	updated.Action = routeaction.Update
	updated.NextHop = netip.MustParseAddr("192.0.2.2")
	withdrawn := change
	withdrawn.Action = routeaction.Withdraw

	t.Run("main-table backend", func(t *testing.T) {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)
		backend := newMockBackend()
		fib := newFIBKernel(backend)
		applyPerTable(fib, change)
		assert.Equal(t, perTableHop, backend.added[perTablePrefix])
		applyPerTable(fib, updated)
		assert.Equal(t, "192.0.2.2", backend.replaced[perTablePrefix])
		applyPerTable(fib, withdrawn)
		assert.Equal(t, []string{perTablePrefix}, backend.deleted)
		assert.Empty(t, report.Errors(0))
	})

	t.Run("every-table backend", func(t *testing.T) {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)
		backend := newRichMockBackend()
		fib := newFIBKernel(backend)
		applyPerTable(fib, change)
		applyPerTable(fib, updated)
		assert.Empty(t, backend.richAdded, "the table alone made the route rich")
		assert.Empty(t, backend.richReplaced, "the table alone made the route rich")
		assert.Equal(t, perTableHop, backend.added[perTablePrefix])
		assert.Equal(t, "192.0.2.2", backend.replaced[perTablePrefix])
	})
}

// VALIDATES: spec-vrf-2 AC-17: a change that names no table, an announcement, an
// update or a withdrawal, reaches the kernel in no table, and the main table's
// route stays. Each is an error under fib-sync-failure, none is retried, and the
// warning of the announcement clears with its withdrawal. The batch is left as
// published, and its entry that names a table is installed.
// PREVENTS: a route with no table written to, or removed from, the main table.
// Red before: the announcement replaced the main route, the withdrawal removed it.
func TestFIBWritersRefuseTablelessEntry(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	backend := newTableMoveBackend()
	fib := newFIBKernel(backend)
	applyPerTable(fib, perTableChange(routeaction.Add, perTableMain))
	backend.ops = nil

	batch := makeSysribPayload([]incomingChange{perTableChange(routeaction.Add, 0), perTableChange(routeaction.Update, 0),
		perTableChange(routeaction.Add, perTableVRF)})
	fib.processEvent(batch)
	assert.Equal(t, uint32(0), batch.Changes[0].TableID, "the published batch was edited")
	assert.Equal(t, []tableMoveOp{perTableOp("add", perTableVRF)}, backend.ops)
	assert.Len(t, report.Errors(0), 2)
	warnings := report.Warnings()
	require.Len(t, warnings, 1)
	assert.Equal(t, reportCodeFIBSyncFailure, warnings[0].Code)
	assert.Equal(t, perTablePrefix+" table 0", warnings[0].Subject)
	assert.Contains(t, warnings[0].Message, "names no route table")
	assert.Contains(t, warnings[0].Message, "ze show plugin list")

	// A batch that makes progress retries every parked change.
	backend.ops = nil
	applyPerTable(fib, perTableChange(routeaction.Update, perTableVRF))
	assert.Equal(t, []tableMoveOp{perTableOp("replace", perTableVRF)}, backend.ops, "a refused change was retried")

	backend.ops = nil
	applyPerTable(fib, perTableChange(routeaction.Withdraw, 0))
	assert.Empty(t, backend.ops, "a withdrawal without a table removes nothing")
	assert.Equal(t, rowsFor(perTableMain, perTableVRF), installedRows(t, fib))
	assert.Len(t, report.Errors(0), 3)
	assert.Empty(t, report.Warnings())
}

// VALIDATES: a change that names the main table takes over the route startup
// retained in 254, and a change that names no table does not. The batch each
// came in is left as published.
// PREVENTS: one main-table route owned twice, and the writer editing an event
// its other subscribers read.
func TestKernelMainTableChangeTakesOverRetainedRoute(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	backend := newTableMoveBackend()
	backend.zeRoutes = []installedRoute{perTableRoute(perTableMain)}
	fib := newFIBKernel(backend)
	fib.startupSweep()

	batch := makeSysribPayload([]incomingChange{perTableChange(routeaction.Add, 0), perTableChange(routeaction.Add, perTableMain)})
	fib.processEvent(batch)

	assert.Equal(t, uint32(0), batch.Changes[0].TableID, "the published batch was edited")
	assert.Equal(t, perTableMain, batch.Changes[1].TableID, "the published batch was edited")
	assert.Equal(t, []tableMoveOp{perTableOp("replace", perTableMain)}, backend.ops)
	assert.Equal(t, rowsFor(perTableMain), installedRows(t, fib))

	backend.ops = nil
	applyPerTable(fib, perTableChange(routeaction.Withdraw, perTableMain))
	assert.Equal(t, []tableMoveOp{perTableOp("del", perTableMain)}, backend.ops)
	assert.Empty(t, installedRows(t, fib))
}
