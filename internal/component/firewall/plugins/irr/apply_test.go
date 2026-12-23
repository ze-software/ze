// Design: docs/architecture/firewall/firewall-irr.md -- what a refused IRR change leaves active
// Related: irr.go -- commit, rollback, putBack, applyTables
// Related: stored.go -- retryLater

package irr

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

var errDataplaneRefused = errors.New("the data plane refused the tables")

// applyAnswer is what the scripted backend answers to one Apply. taken says that
// the backend holds the new tables, whatever err says.
type applyAnswer struct {
	taken bool
	err   error
}

// scriptedBackend answers each Apply from script, and takes the tables once the
// script is empty. Safe for concurrent use.
type scriptedBackend struct {
	mu       sync.Mutex
	script   []applyAnswer
	holds    []firewall.Table
	attempts int
}

func (b *scriptedBackend) Apply(desired []firewall.Table) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.attempts++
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

func (b *scriptedBackend) state() (holds []firewall.Table, attempts int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.holds, b.attempts
}

// committedPlugin is a started plugin over the scripted backend, with a committed
// configuration that names AS-ONE. AS-TWO is stored too, and no rule names it.
func committedPlugin(t *testing.T) (*irrPlugin, *scriptedBackend, []firewall.Table) {
	t.Helper()
	backend := &scriptedBackend{}
	name := "scripted-" + t.Name()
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
		_ = firewall.RegisterTables(pluginName, nil)
		if err := firewall.CloseBackend(); err != nil {
			t.Errorf("CloseBackend: %v", err)
		}
	})
	state := newFakeConsumerState()
	state.storeList(t, "AS-ONE", prefixV4)
	state.storeList(t, "AS-TWO", prefixV4, prefixV6)
	plug := &irrPlugin{refs: make(map[string]*refState)}
	plug.reader = newStoreReader(plug, state)
	plug.started = true
	if err := plug.commit(context.Background(), termConfig("AS-ONE")); err != nil {
		t.Fatalf("first commit: %v", err)
	}
	holds, _ := backend.state()
	if len(holds) == 0 {
		t.Fatal("setup: the first commit programmed no table")
	}
	return plug, backend, holds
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

// VALIDATES: a commit that takes the last IRR reference away removes the plugin's
// tables from the kernel in that commit, and a later one applies nothing.
// PREVENTS: the old sets staying in the kernel until another owner reconciles.
func TestLastReferenceRemovedLeavesTheKernel(t *testing.T) {
	plug, backend, _ := committedPlugin(t)

	backend.next()
	if err := plug.commit(context.Background(), termConfig()); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if holds, attempts := backend.state(); len(holds) != 0 || attempts != 1 {
		t.Fatalf("after the commit the backend holds %+v (%d applies), want nothing after 1", holds, attempts)
	}

	if err := plug.commit(context.Background(), termConfig()); err != nil {
		t.Fatalf("second commit: %v", err)
	}
	if _, attempts := backend.state(); attempts != 1 {
		t.Errorf("a commit with no reference applied again: %d applies, want 1", attempts)
	}
}

// VALIDATES: a commit that the data plane did not take leaves the running
// references configured, registered and in the kernel, reports the failure to the
// doctor, and asks the worker for a retry.
// PREVENTS: the plugin enforcing the refused configuration on its next pass.
func TestFailedCommitKeepsTheRunningReferences(t *testing.T) {
	refused := applyAnswer{err: errDataplaneRefused}
	timeout := applyAnswer{err: firewall.ErrKernelTimeout}
	unconfirmed := applyAnswer{taken: true, err: firewall.ErrApplyUnconfirmed}
	for _, tt := range []struct {
		name     string
		refs     []string
		answer   applyAnswer
		attempts int
	}{
		{"refused change", []string{"AS-TWO"}, refused, 1},
		{"refused withdrawal", nil, refused, 1},
		{"change timed out", []string{"AS-TWO"}, timeout, 1},
		{"withdrawal timed out", nil, timeout, 1},
		{"unconfirmed change", []string{"AS-TWO"}, unconfirmed, 2},
		{"unconfirmed withdrawal", nil, unconfirmed, 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			plug, backend, before := committedPlugin(t)

			backend.next(tt.answer)
			if err := plug.commit(context.Background(), termConfig(tt.refs...)); !errors.Is(err, tt.answer.err) {
				t.Fatalf("commit error = %v, want it to wrap %v", err, tt.answer.err)
			}
			holds, attempts := backend.state()
			if attempts != tt.attempts {
				t.Errorf("the commit applied %d times, want %d", attempts, tt.attempts)
			}
			if !reflect.DeepEqual(holds, before) {
				t.Errorf("after the failed commit the backend holds %+v, want %+v", holds, before)
			}
			if _, configured := plug.refs["AS-ONE"]; !configured || len(plug.refs) != 1 {
				t.Errorf("the plugin references %+v after the failed commit, want AS-ONE alone", plug.refs)
			}
			if plug.applyErr.Load() == nil {
				t.Error("the failed apply left nothing for the doctor")
			}
			if len(plug.reader.retry) != 1 {
				t.Error("the failed commit asked for no retry, so the log line that promises one is wrong")
			}
			requireHeldAfterReconcile(t, backend, before)

			// The pass the retry makes.
			if err := plug.reader.pass(context.Background()); err != nil {
				t.Fatalf("retry pass: %v", err)
			}
			if plug.applyErr.Load() != nil {
				t.Error("the doctor still reports the failure after the retry succeeded")
			}
			if holds, _ := backend.state(); !reflect.DeepEqual(holds, before) {
				t.Errorf("after the retry the backend holds %+v, want %+v", holds, before)
			}
		})
	}
}

// VALIDATES: a commit that another plugin fails after this one applied is undone
// here too, and one that lost the running tables is repaired by the rollback.
func TestRollbackRestoresTheRunningReferences(t *testing.T) {
	t.Run("accepted apply", func(t *testing.T) {
		plug, backend, before := committedPlugin(t)
		if err := plug.commit(context.Background(), termConfig("AS-TWO")); err != nil {
			t.Fatalf("commit: %v", err)
		}
		if err := plug.rollback(context.Background()); err != nil {
			t.Fatalf("rollback: %v", err)
		}
		if holds, _ := backend.state(); !reflect.DeepEqual(holds, before) {
			t.Errorf("after the rollback the backend holds %+v, want %+v", holds, before)
		}
	})
	t.Run("lost running tables", func(t *testing.T) {
		plug, backend, before := committedPlugin(t)
		backend.next(
			applyAnswer{taken: true, err: firewall.ErrApplyUnconfirmed},
			applyAnswer{err: errDataplaneRefused},
		)
		if err := plug.commit(context.Background(), termConfig()); !errors.Is(err, sdk.ErrRunningConfigLost) {
			t.Fatalf("commit error = %v, want it to wrap ErrRunningConfigLost", err)
		}
		if err := plug.rollback(context.Background()); err != nil {
			t.Fatalf("rollback: %v", err)
		}
		if holds, _ := backend.state(); !reflect.DeepEqual(holds, before) {
			t.Errorf("after the rollback the backend holds %+v, want %+v", holds, before)
		}
	})
}
