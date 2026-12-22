// Design: docs/architecture/core-design.md -- FIB shutdown flush.
// Related: fibkernel.go -- flushRoutes, flushOneLocked, flushResidueLocked, reportFlushLocked.

package fibkernel

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"syscall"
	"testing"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/report"
)

// tableRecordingBackend records the table each rich delete names. Its
// constructor supplies the plain backend; its zero value is invalid.
type tableRecordingBackend struct {
	*mockBackend
	richDeleted map[string]uint32
}

func newTableRecordingBackend() *tableRecordingBackend {
	return &tableRecordingBackend{mockBackend: newMockBackend(), richDeleted: make(map[string]uint32)}
}

func (backend *tableRecordingBackend) addRichRoute(RichRoute) error     { return nil }
func (backend *tableRecordingBackend) replaceRichRoute(RichRoute) error { return nil }

func (backend *tableRecordingBackend) delRichRoute(prefix netip.Prefix, tableID uint32) (bool, error) { //nolint:unparam // richRouteBackend method: the interface returns (bool, error), this double never fails
	backend.richDeleted[prefix.String()] = tableID
	return true, nil
}

// failingDeleteBackend refuses every plain delete, as a kernel that answers
// an error other than ESRCH does.
type failingDeleteBackend struct {
	*mockBackend
	attempts int
}

func (backend *failingDeleteBackend) delRoute(string) (bool, error) {
	backend.attempts++
	return false, errors.New("operation not permitted")
}

func flushIssues() []report.Issue {
	var issues []report.Issue
	retained := report.Errors(0)
	for i := range retained {
		if retained[i].Code == reportCodeFIBFlushIncomplete && retained[i].Subject == "flush" {
			issues = append(issues, retained[i])
		}
	}
	return issues
}

func installFlushControls(t *testing.T, fib *fibKernel, prefixes ...string) {
	t.Helper()
	changes := make([]incomingChange, 0, len(prefixes))
	for _, prefix := range prefixes {
		changes = append(changes, incomingChange{
			Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix(prefix),
			NextHop: netip.MustParseAddr("192.0.2.1"), Protocol: "static",
		})
	}
	fib.processEvent(makeSysribPayload(changes))
	if len(fib.installed) != len(prefixes) {
		t.Fatalf("control installation retained %d routes, want %d", len(fib.installed), len(prefixes))
	}
}

// Goal: the stop flush removes a route from the table it was installed in.
// Method: install a route carrying table 100 through processEvent, flush, and
// read the table the rich delete named. A flush that deletes by prefix alone
// asks the main table and leaves the table-100 route forwarding.
func TestFIBKernelFlushDeletesInTheInstalledTable(t *testing.T) {
	backend := newTableRecordingBackend()
	fib := newFIBKernel(backend)
	prefix := "198.18.91.0/24"
	fib.processEvent(makeSysribPayload([]incomingChange{{
		Action: routeaction.Add, Prefix: netip.MustParsePrefix(prefix),
		NextHop: netip.MustParseAddr("192.0.2.1"), TableID: 100, Protocol: "static",
	}}))
	if _, installed := fib.installed[routeKey{prefix: prefix, table: 100}]; !installed {
		t.Fatalf("control route %s was not installed", prefix)
	}

	fib.flushRoutes()

	table, deleted := backend.richDeleted[prefix]
	if !deleted {
		t.Fatalf("flush did not remove %s through the rich delete; plain deletes: %v", prefix, backend.deleted)
	}
	if table != 100 {
		t.Errorf("flush removed %s from table %d, want the installed table 100", prefix, table)
	}
}

// Goal: a flush whose deletes the kernel acknowledged but whose routes the
// kernel still lists reaches the operator. Method: install two routes, make
// the backend's listing still hold one of them after the deletes, flush, and
// read the report bus: one doctor-fib-flush-incomplete for the flush, naming the residue,
// carrying the command that removes it. A clean flush is the positive control.
func TestFIBKernelFlushReportsRoutesTheKernelKept(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	clean := newFIBKernel(newMockBackend())
	installFlushControls(t, clean, "198.18.92.0/24")
	clean.flushRoutes()
	if issues := flushIssues(); len(issues) != 0 {
		t.Fatalf("a clean flush raised %d flush failures: %+v", len(issues), issues)
	}

	backend := newMockBackend()
	fib := newFIBKernel(backend)
	installFlushControls(t, fib, "198.18.93.0/24", "198.18.94.0/24")
	backend.zeRoutes = []installedRoute{{prefix: "198.18.94.0/24", table: mainTableID}, {prefix: "203.0.113.0/24", table: mainTableID}}

	fib.flushRoutes()

	issues := flushIssues()
	if len(issues) != 1 {
		t.Fatalf("flush raised %d flush failures, want one for the whole flush: %+v", len(issues), issues)
	}
	issue := issues[0]
	if issue.Detail["residue"] != 1 {
		t.Errorf("residue = %v, want 1 (203.0.113.0/24 was never Ze's to flush)", issue.Detail["residue"])
	}
	if issue.Detail["first-residue"] != "198.18.94.0/24" {
		t.Errorf("first residue = %v, want 198.18.94.0/24", issue.Detail["first-residue"])
	}
	if issue.Detail["failed"] != 0 {
		t.Errorf("failed = %v, want 0: every delete was acknowledged", issue.Detail["failed"])
	}
	if issue.Fix != flushFix {
		t.Errorf("fix = %q, want %q", issue.Fix, flushFix)
	}
	for _, other := range report.Errors(0) {
		if other.Code == reportCodeFIBSyncFailure {
			t.Errorf("the flush also raised %s, which names a per-prefix sync failure: %+v", reportCodeFIBSyncFailure, other)
		}
	}
}

// Goal: deletes the kernel refuses at stop are reported once, with their
// count, never one line per route and never not at all. Method: a backend
// that refuses every delete, three installed routes, one flush.
func TestFIBKernelFlushReportsFailedDeletes(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	backend := &failingDeleteBackend{mockBackend: newMockBackend()}
	fib := newFIBKernel(backend)
	installFlushControls(t, fib, "198.18.95.0/24", "198.18.96.0/24", "198.18.97.0/24")

	fib.flushRoutes()

	if backend.attempts != 3 {
		t.Fatalf("flush attempted %d deletes, want all three installed routes", backend.attempts)
	}
	issues := flushIssues()
	if len(issues) != 1 {
		t.Fatalf("flush raised %d flush failures, want exactly one: %+v", len(issues), issues)
	}
	if issues[0].Detail["failed"] != 3 {
		t.Errorf("failed = %v, want 3", issues[0].Detail["failed"])
	}
	if issues[0].Detail["first-error"] != "operation not permitted" {
		t.Errorf("first error = %v, want the backend's refusal", issues[0].Detail["first-error"])
	}
}

// Goal: flush-on-stop removes a route a previous run left that this run
// retained at startup and has not swept yet. Method: the backend lists one Ze
// route at startup, startupSweep retains it, sysrib never refreshes it, and the
// flush runs before the sweep would.
func TestFIBKernelFlushRemovesRetainedRoutes(t *testing.T) {
	backend := newMockBackend()
	backend.zeRoutes = []installedRoute{{prefix: "198.18.98.0/24", nextHop: "192.0.2.1", table: mainTableID}}
	fib := newFIBKernel(backend)
	if stale := fib.startupSweep(); len(stale) != 1 {
		t.Fatalf("startup retained %d routes, want the one listed", len(stale))
	}
	backend.zeRoutes = nil

	fib.flushRoutes()

	if !slices.Contains(backend.deleted, "198.18.98.0/24") {
		t.Errorf("flush deleted %v, want the retained route 198.18.98.0/24", backend.deleted)
	}
	if len(fib.retained) != 0 {
		t.Errorf("flush kept %d retained records", len(fib.retained))
	}
}

// VALIDATES: AC-19, AC-20 -- flush-on-stop true removes live mplsSwaps and
// attributed stale AF_MPLS in-labels, forgets removed entries in the store in
// Pass 3, leaves unattributed stale in-labels untouched, and counts both
// unattributed leftovers and failed deletes in doctor-fib-flush-incomplete
// with an ip -f mpls route del <label> fix; flush-on-stop false removes no IP
// route and no AF_MPLS entry while flushing dirty store buckets once.
// PREVENTS: D-6 -- AF_MPLS swap/pop entries leaking across flush-on-stop true,
// or dirty label-owner buckets lost across flush-on-stop false.
func TestFlushRemovesAFMPSEntries(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	t.Run("flush-on-stop true removes owned and attributed stale labels and reports unattributed and failed", func(t *testing.T) {
		report.ResetForTest()
		backend := newFakeMPLSListBackend()
		// 100: attributed stale (deleted cleanly)
		// 101: attributed stale (delete fails with EPERM -> kept in store, reported)
		// 102: unattributed stale (untouched, reported)
		backend.listed = []uint32{100, 101, 102}
		store := newFakeLabelOwnerStore()
		store.seedBucket(t, 0, map[uint32]uint16{100: 2, 101: 2})

		fib := newFIBKernel(backend)
		fib.setLabelOwnerStore(store)
		fib.startupSweep()

		// Add live label 103 (bucket 0, source 1).
		var ackErr error
		fib.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{{
				Action:    mplsfibevents.ActionAdd,
				Op:        mplsfibevents.OpSwap,
				InLabel:   103,
				OutLabels: []uint32{300},
				NextHop:   netip.MustParseAddr("192.0.2.1"),
				Source:    1,
			}},
			Acknowledge: func(err error) { ackErr = err },
		})
		if ackErr != nil {
			t.Fatalf("install live label 103: %v", ackErr)
		}

		backend.delErr = func(inLabel uint32) error {
			if inLabel == 101 {
				return syscall.EPERM
			}
			return nil
		}

		fib.flushRoutes()

		// 100, 101, 103 attempted; unattributed 102 NEVER passed to delMPLSSwap.
		if !slices.Equal(backend.delCalls, []uint32{100, 101, 103}) {
			t.Fatalf("flush delMPLSSwap calls = %v, want [100 101 103]", backend.delCalls)
		}
		if len(fib.mplsSwaps) != 0 {
			t.Errorf("flush left %d live mplsSwaps", len(fib.mplsSwaps))
		}
		if _, kept := fib.staleMPLS[102]; !kept {
			t.Errorf("flush dropped unattributed stale label 102")
		}
		// Store forgot removed 100 and 103, retained failed-delete 101.
		gotBucket := store.bucketMap(t, 0)
		if len(gotBucket) != 1 || gotBucket[101] != 2 {
			t.Errorf("bucket 0 after flush = %v, want only failed-delete {101: 2}", gotBucket)
		}

		issues := flushIssues()
		if len(issues) != 1 {
			t.Fatalf("flush raised %d doctor-fib-flush-incomplete issues, want 1: %+v", len(issues), issues)
		}
		issue := issues[0]
		if issue.Fix != "ip -f mpls route del 101" {
			t.Errorf("fix = %q, want %q", issue.Fix, "ip -f mpls route del 101")
		}
		if issue.Detail["mpls-failed"] != 1 {
			t.Errorf("mpls-failed = %v, want 1", issue.Detail["mpls-failed"])
		}
		if issue.Detail["mpls-unattributed"] != 1 {
			t.Errorf("mpls-unattributed = %v, want 1", issue.Detail["mpls-unattributed"])
		}
	})

	t.Run("flush-on-stop true clean AF_MPLS flush removes store keys and raises no error", func(t *testing.T) {
		report.ResetForTest()
		backend := newFakeMPLSListBackend()
		backend.listed = []uint32{200}
		store := newFakeLabelOwnerStore()
		store.seedBucket(t, 0, map[uint32]uint16{200: 2})

		fib := newFIBKernel(backend)
		fib.setLabelOwnerStore(store)
		fib.startupSweep()

		fib.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{{
				Action:  mplsfibevents.ActionAdd,
				Op:      mplsfibevents.OpPop,
				InLabel: 201,
				Source:  1,
			}},
		})

		fib.flushRoutes()

		if !slices.Equal(backend.delCalls, []uint32{200, 201}) {
			t.Fatalf("clean flush delMPLSSwap calls = %v, want [200 201]", backend.delCalls)
		}
		if got := store.bucketMap(t, 0); got != nil {
			t.Errorf("bucket 0 after clean flush = %v, want removed (nil)", got)
		}
		if issues := flushIssues(); len(issues) != 0 {
			t.Errorf("clean AF_MPLS flush raised unexpected issues: %+v", issues)
		}
	})

	t.Run("flush-on-stop false removes nothing and flushes dirty label-owner buckets once", func(t *testing.T) {
		report.ResetForTest()
		bus := newRFC4724FIBTestBus()
		prevBus := getEventBus()
		setEventBus(bus)
		t.Cleanup(func() {
			if prevBus != nil {
				setEventBus(prevBus)
			}
		})

		backend := newFakeMPLSListBackend()
		store := newFakeLabelOwnerStore()
		store.failOnWrite = func(string, int) error { return context.DeadlineExceeded }

		fib := newFIBKernel(backend)
		fib.setLabelOwnerStore(store)
		installFlushControls(t, fib, "198.18.110.0/24")

		fib.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{{
				Action:  mplsfibevents.ActionAdd,
				Op:      mplsfibevents.OpPop,
				InLabel: 500,
				Source:  2,
			}},
		})
		if !hasUnsavedLabelOwnerWarning() {
			t.Fatal("expected fib-label-owner-unsaved warning after store timeout")
		}

		// Store recovers before stop; run with flushOnStop=false.
		store.failOnWrite = nil
		store.writeCalls = 0
		ctx, cancel := context.WithCancel(context.Background())
		ready := make(chan error, 1)
		done := make(chan struct{})
		go func() {
			defer close(done)
			fib.run(ctx, false, ready)
		}()
		if err := <-ready; err != nil {
			t.Fatalf("fib.run ready: %v", err)
		}
		cancel()
		<-done

		if len(backend.deleted) != 0 {
			t.Errorf("flush-on-stop false deleted IP routes %v, want none", backend.deleted)
		}
		if len(backend.delCalls) != 0 {
			t.Errorf("flush-on-stop false deleted AF_MPLS labels %v, want none", backend.delCalls)
		}
		if store.writeCalls != 1 {
			t.Errorf("flush-on-stop false wrote dirty bucket %d time(s), want 1", store.writeCalls)
		}
		if hasUnsavedLabelOwnerWarning() {
			t.Errorf("fib-label-owner-unsaved warning still active after stop flush succeeded")
		}
		got := store.bucketMap(t, labelOwnerBucket(500))
		if got[500] != 2 {
			t.Errorf("persisted bucket after stop flush = %v, want {500: 2}", got)
		}
	})
}
