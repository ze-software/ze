// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- what a refused WireGuard list change leaves active
// Related: apply.go -- accessEngine

package wireguard

import (
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// otherOwner is a firewall owner beside this plugin, with one table of its own.
const (
	otherOwner = "wireguard-test-other-owner"
	otherTable = "ze_wireguard_test_other"
)

var errDataplaneRefused = errors.New("the data plane refused the tables")

// applyAnswer is what the scripted backend answers to one Apply. taken says that
// the backend holds the new tables, whatever err says.
type applyAnswer struct {
	taken bool
	err   error
}

// scriptedBackend answers each Apply from script, and takes the tables once the
// script is empty. refuse names a table it always refuses. Safe for concurrent use.
type scriptedBackend struct {
	mu       sync.Mutex
	script   []applyAnswer
	refuse   string
	holds    []firewall.Table
	attempts int
}

func (b *scriptedBackend) Apply(desired []firewall.Table) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.attempts++
	for i := range desired {
		if desired[i].Name == b.refuse {
			return errDataplaneRefused
		}
	}
	answer := applyAnswer{taken: true}
	if len(b.script) > 0 {
		answer, b.script = b.script[0], b.script[1:]
	}
	if answer.taken {
		b.holds = desired
	}
	return answer.err
}

func (*scriptedBackend) ListTables() ([]firewall.Table, error) { return nil, nil }

func (*scriptedBackend) GetCounters(string) ([]firewall.ChainCounters, error) { return nil, nil }

func (*scriptedBackend) Close() error { return nil }

// next replaces the script and starts the attempt count again.
func (b *scriptedBackend) next(answers ...applyAnswer) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.script, b.attempts = answers, 0
}

func (b *scriptedBackend) refuseTable(name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.refuse = name
}

func (b *scriptedBackend) state() (holds []firewall.Table, attempts int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.holds, b.attempts
}

// startAccessEngine starts the engine on a config that allows one prefix, and
// answers the tables the backend holds for it.
func startAccessEngine(t *testing.T) (*accessEngine, *scriptedBackend, []firewall.Table) {
	t.Helper()
	backend := &scriptedBackend{}
	name := "wireguard-" + t.Name()
	if err := firewall.RegisterBackend(name, func() (firewall.Backend, error) { return backend, nil }); err != nil {
		t.Fatalf("RegisterBackend: %v", err)
	}
	t.Cleanup(func() {
		if err := firewall.UnregisterBackendForTest(name); err != nil {
			t.Errorf("UnregisterBackendForTest: %v", err)
		}
	})
	if err := firewall.LoadBackend(name); err != nil {
		t.Fatalf("LoadBackend: %v", err)
	}
	t.Cleanup(func() {
		_ = firewall.RegisterTables(tableOwner, nil)
		_ = firewall.RegisterTables(otherOwner, nil)
		if err := firewall.CloseBackend(); err != nil {
			t.Errorf("CloseBackend: %v", err)
		}
	})
	engine := &accessEngine{}
	if err := engine.configure(listSections(t, "192.0.2.0/24")); err != nil {
		t.Fatalf("configure: %v", err)
	}
	holds, _ := backend.state()
	if len(holds) != 1 || holds[0].Name != tableName {
		t.Fatalf("setup: the backend holds %+v, want the table %s", holds, tableName)
	}
	return engine, backend, holds
}

// listSections is a config whose one WireGuard interface allows prefix, or has no
// list when prefix is empty.
func listSections(t *testing.T, prefix string) []sdk.ConfigSection {
	t.Helper()
	entry := map[string]any{leafListenPort: "51820"}
	if prefix != "" {
		entry[leafAllowFrom] = []string{prefix}
	}
	return makeSections(t, map[string]any{"wg0": entry}, testPolicySection())
}

// commit runs verify and apply, as one config transaction does.
func commit(t *testing.T, engine *accessEngine, prefix string) error {
	t.Helper()
	if err := engine.verify(listSections(t, prefix)); err != nil {
		t.Fatalf("verify: %v", err)
	}
	return engine.apply()
}

// requireHeldAfterReconcile applies the registry once more, as any other firewall
// owner does, and compares what the backend holds then.
func requireHeldAfterReconcile(t *testing.T, backend *scriptedBackend, want []firewall.Table) {
	t.Helper()
	backend.next()
	if err := firewall.ApplyAll(); err != nil {
		t.Fatalf("the next reconcile of another owner failed: %v", err)
	}
	if holds, _ := backend.state(); !reflect.DeepEqual(holds, want) {
		t.Fatalf("after the next reconcile the backend holds %+v, want %+v", holds, want)
	}
}

// VALIDATES: a commit that the data plane did not take leaves the lists of the
// running config registered, and touches the kernel no more often than it must.
// PREVENTS: a second apply after a plain refusal, which resets every counter of
// every firewall owner, and one after a timeout, which waits out another deadline.
func TestFailedCommitKeepsTheRunningLists(t *testing.T) {
	refused := applyAnswer{err: errDataplaneRefused}
	timeout := applyAnswer{err: firewall.ErrKernelTimeout}
	unconfirmed := applyAnswer{taken: true, err: firewall.ErrApplyUnconfirmed}
	for _, tt := range []struct {
		name     string
		prefix   string // The new list. Empty withdraws it.
		answer   applyAnswer
		attempts int
	}{
		{"refused change", "198.51.100.0/24", refused, 1},
		{"refused withdrawal", "", refused, 1},
		{"change timed out", "198.51.100.0/24", timeout, 1},
		{"withdrawal timed out", "", timeout, 1},
		{"unconfirmed change", "198.51.100.0/24", unconfirmed, 2},
		{"unconfirmed withdrawal", "", unconfirmed, 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			engine, backend, before := startAccessEngine(t)

			backend.next(tt.answer)
			err := commit(t, engine, tt.prefix)
			if !errors.Is(err, tt.answer.err) {
				t.Fatalf("commit error = %v, want it to wrap %v", err, tt.answer.err)
			}
			holds, attempts := backend.state()
			if attempts != tt.attempts {
				t.Errorf("the commit applied %d times, want %d", attempts, tt.attempts)
			}
			if !reflect.DeepEqual(holds, before) {
				t.Errorf("after the failed commit the backend holds %+v, want the running lists %+v", holds, before)
			}
			requireHeldAfterReconcile(t, backend, before)

			// The engine still knows which lists run, so the same commit is not a no-op.
			if err := commit(t, engine, tt.prefix); err != nil {
				t.Fatalf("the same commit, now accepted: %v", err)
			}
			if holds, _ := backend.state(); reflect.DeepEqual(holds, before) {
				t.Error("the second commit changed nothing in the backend")
			}
		})
	}
}

// VALIDATES: a commit refused because of another owner's table does not register
// its lists, so they do not appear once that other table is gone.
func TestOtherOwnersRefusalKeepsTheRunningLists(t *testing.T) {
	engine, backend, before := startAccessEngine(t)
	if err := firewall.RegisterTables(otherOwner, []firewall.Table{{Name: otherTable, Family: firewall.FamilyInet}}); err != nil {
		t.Fatalf("RegisterTables: %v", err)
	}
	backend.refuseTable(otherTable)

	backend.next()
	if err := commit(t, engine, "198.51.100.0/24"); !errors.Is(err, errDataplaneRefused) {
		t.Fatalf("commit error = %v, want the refusal", err)
	}
	if _, attempts := backend.state(); attempts != 1 {
		t.Errorf("the commit applied %d times, want 1", attempts)
	}

	if err := firewall.RegisterTables(otherOwner, nil); err != nil {
		t.Fatalf("RegisterTables(nil): %v", err)
	}
	requireHeldAfterReconcile(t, backend, before)
}

// VALIDATES: when the running lists could not be put back, the commit says that
// the running config is lost, and the rollback installs those lists.
// PREVENTS: the rollback replaying the undo of the earlier, committed transaction,
// which would take the running lists away.
func TestRollbackRestoresLostLists(t *testing.T) {
	engine, backend, _ := startAccessEngine(t)
	if err := commit(t, engine, "203.0.113.0/24"); err != nil {
		t.Fatalf("first commit: %v", err)
	}
	running, _ := backend.state()

	backend.next(
		applyAnswer{taken: true, err: firewall.ErrApplyUnconfirmed},
		applyAnswer{err: errDataplaneRefused},
	)
	if err := commit(t, engine, ""); !errors.Is(err, sdk.ErrRunningConfigLost) {
		t.Fatalf("commit error = %v, want it to wrap ErrRunningConfigLost", err)
	}
	if err := engine.rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if holds, _ := backend.state(); !reflect.DeepEqual(holds, running) {
		t.Fatalf("after the rollback the backend holds %+v, want %+v", holds, running)
	}
}

// VALIDATES: the plugin starts when the data plane did not confirm its lists, and
// the next reconcile applies them. A refusal still fails the start.
func TestStartWithoutAnAnswerKeepsTheListsRegistered(t *testing.T) {
	engine, backend, before := startAccessEngine(t)
	if err := commit(t, engine, ""); err != nil {
		t.Fatalf("withdraw: %v", err)
	}

	backend.next(applyAnswer{err: errDataplaneRefused})
	if err := (&accessEngine{}).configure(listSections(t, "192.0.2.0/24")); !errors.Is(err, errDataplaneRefused) {
		t.Fatalf("start error = %v, want the refusal", err)
	}
	backend.next(applyAnswer{err: firewall.ErrKernelTimeout})
	if err := (&accessEngine{}).configure(listSections(t, "192.0.2.0/24")); err != nil {
		t.Fatalf("start with no answer: %v", err)
	}
	requireHeldAfterReconcile(t, backend, before)
}

// VALIDATES: AC-19 -- wireguard queued log text names the actual queued reason:
// "VPP is not connected" when ErrBackendNotReady queued the tables, and
// "a filter restore is in progress" otherwise.
// PREVENTS: an operator seeing a filter-restore message when VPP is disconnected.
func TestQueuedTextsNameTheReason(t *testing.T) {
	engine, backend, _ := startAccessEngine(t)

	// 1. Not-connected backend returns ErrBackendNotReady -> LastQueuedReason is QueuedNotConnected.
	backend.next(applyAnswer{err: firewall.ErrBackendNotReady})
	if err := commit(t, engine, "198.51.100.0/24"); err != nil {
		t.Fatalf("commit while backend not ready: %v", err)
	}
	if got := firewall.LastQueuedReason(); got != firewall.QueuedNotConnected {
		t.Fatalf("LastQueuedReason = %v, want QueuedNotConnected", got)
	}
	notConnMsg := queuedLogMessage()
	if !strings.Contains(notConnMsg, "VPP is not connected") {
		t.Errorf("queuedLogMessage() = %q, want it to name VPP not connected", notConnMsg)
	}
	if strings.Contains(notConnMsg, "filter restore") {
		t.Errorf("queuedLogMessage() = %q, must not mention filter restore when VPP is not connected", notConnMsg)
	}

	// 2. Subsequent successful reconcile clears LastQueuedReason -> restore text applies for restore.
	backend.next()
	if err := firewall.ApplyAll(); err != nil {
		t.Fatalf("reconcile after reconnect: %v", err)
	}
	if got := firewall.LastQueuedReason(); got != firewall.QueuedNone {
		t.Fatalf("LastQueuedReason after apply = %v, want QueuedNone", got)
	}
	restoreMsg := queuedLogMessage()
	if !strings.Contains(restoreMsg, "filter restore") {
		t.Errorf("queuedLogMessage() = %q, want it to name filter restore", restoreMsg)
	}
	if strings.Contains(restoreMsg, "VPP is not connected") {
		t.Errorf("queuedLogMessage() = %q, must not mention VPP not connected for restore", restoreMsg)
	}
}
