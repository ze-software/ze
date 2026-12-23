// Design: docs/architecture/appliance/remote-operations.md -- the daemon owns upload and confirmation lifetimes.
// Related: confirm_window.go -- stopped windows retain their rollback record.

package hub

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/config/transaction"
	txevents "github.com/ze-software/ze/internal/component/config/transaction/events"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

const uploadWindowBefore = "set environment log level info\nset system dns resolv-conf-path \"\"\n"
const uploadWindowConfirmed = "set environment log level warn\nset system dns resolv-conf-path \"\"\n"
const uploadWindowAfter = "set environment log level error\nset system dns resolv-conf-path \"\"\n"

// uploadWindowFixture uses the actual mutation owner, window worker and
// canonical source publication. Its reload seam promotes the admitted candidate;
// the SSH receiver tests separately prove live daemon application.
type uploadWindowFixture struct {
	owner   *configMutationOwner
	window  *confirm.Window
	store   storage.Storage
	path    string
	reloads int
	// origins has why each reload runs, as runReloadContext tells it to the plugins.
	origins []transaction.ReloadOrigin
	// onReload runs at the start of each reload, on the goroutine that reloads.
	onReload func()
}

func newUploadWindowFixture(t *testing.T) *uploadWindowFixture {
	t.Helper()
	previous := daemonConfirmWindow.Swap(nil)
	t.Cleanup(func() { daemonConfirmWindow.Store(previous) })
	f := &uploadWindowFixture{owner: &configMutationOwner{}, path: "router.conf"}
	f.store = storage.BindConfigSource(storage.CreateMemory(), f.path, storage.ConfigSourceStored)
	if err := initializeConfigSource(f.store, f.path, []byte(uploadWindowBefore)); err != nil {
		t.Fatal(err)
	}
	f.window = startConfirmWindow(f.store, f.path, f.owner.revertConfirmed)
	t.Cleanup(func() {
		stopConfirmWindow(f.window)
		f.owner.close()
		if err := f.store.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := f.owner.bind(f.store, f.path, f.window, func(ctx context.Context) error {
		f.reloads++
		if f.onReload != nil {
			f.onReload()
		}
		f.origins = append(f.origins, transaction.ReloadOriginFrom(withOpenWindow(ctx)))
		return promoteConfigCandidate(f.store, f.path)
	}); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *uploadWindowFixture) open(t *testing.T) {
	t.Helper()
	if err := f.window.Confirmed("alice", time.Hour, false, confirm.Commit{
		Snapshot: func() ([]byte, error) {
			return storage.ReadConfigSource(f.store, f.path)
		},
		Apply: func() error {
			return writeRuntimeConfig(f.store, f.path, f.path, []byte(uploadWindowBefore), []byte(uploadWindowConfirmed), func() error {
				return f.owner.Reload(context.Background())
			})
		},
	}); err != nil {
		t.Fatal(err)
	}
	if f.reloads != 1 {
		t.Fatalf("confirmed commit reloads = %d, want 1", f.reloads)
	}
	f.requireSource(t, uploadWindowConfirmed)
}

func (f *uploadWindowFixture) requireSource(t *testing.T, want string) {
	t.Helper()
	for name, read := range map[string]func(storage.Storage, string) ([]byte, error){
		"selected": storage.ReadConfigSource,
		"active":   storage.ReadActiveConfig,
	} {
		content, err := read(f.store, f.path)
		if err != nil {
			t.Fatal(err)
		}
		if string(content) != want {
			t.Errorf("%s source = %q, want %q", name, content, want)
		}
	}
}

// TestConfigUploadRetainsStoppedConfirmWindow exercises the actual interval
// after stopConfirmWindow returns and before the mutation owner's gate closes.
// Stop is the worker-join barrier; there is no scheduler delay or sleep. A
// pending rollback remains durable, so neither upload nor source commit may
// publish a change that boot recovery would silently discard.
func TestConfigUploadRetainsStoppedConfirmWindow(t *testing.T) {
	for _, operation := range []string{"upload", "source-commit"} {
		t.Run(operation, func(t *testing.T) {
			f := newUploadWindowFixture(t)
			f.open(t)
			stopConfirmWindow(f.window)
			if daemonConfirmWindow.Load() != nil {
				t.Fatal("stop did not withdraw the public window")
			}
			if _, err := f.window.Timeouts(); !errors.Is(err, confirm.ErrStopped) {
				t.Fatalf("window worker was not joined: %v", err)
			}
			var err error
			if operation == "upload" {
				err = f.owner.Upload(context.Background(), []byte(uploadWindowAfter))
			} else {
				err = f.owner.Commit(context.Background(), []byte(uploadWindowConfirmed), []byte(uploadWindowAfter))
			}
			if err == nil {
				t.Error("configuration write bypassed the stopped confirmed-commit window")
			}
			if f.reloads != 1 {
				t.Errorf("refused write reloaded %d times, want only the original confirmed commit", f.reloads)
			}
			f.requireSource(t, uploadWindowConfirmed)
			if _, _, present, err := storage.ReadCandidateConfig(f.store, f.path); err != nil {
				t.Fatal(err)
			} else if present {
				t.Error("refused write left a candidate")
			}
			record, err := confirm.NewStoreRecorder(f.store, f.path).Load()
			if err != nil {
				t.Fatal(err)
			}
			if record == nil {
				t.Fatal("shutdown lost the pending rollback record")
			}
			if record.User != "alice" {
				t.Errorf("pending record owner = %q, want alice", record.User)
			}
			if !bytes.Equal(record.Rollback, []byte(uploadWindowBefore)) {
				t.Error("refused write changed the original rollback")
			}
		})
	}
}

// TestConfigUploadWithoutPendingWindowApplies prevents blanket refusal from
// satisfying the stopped-window regression.
func TestConfigUploadWithoutPendingWindowApplies(t *testing.T) {
	f := newUploadWindowFixture(t)
	if err := f.owner.Upload(context.Background(), []byte(uploadWindowAfter)); err != nil {
		t.Fatal(err)
	}
	if f.reloads != 1 {
		t.Fatalf("accepted upload reloads = %d, want 1", f.reloads)
	}
	f.requireSource(t, uploadWindowAfter)
	record, err := confirm.NewStoreRecorder(f.store, f.path).Load()
	if err != nil {
		t.Fatal(err)
	}
	if record != nil {
		t.Fatal("ordinary upload opened a confirmed-commit window")
	}
}

// TestConfigUploadWindowRevertCanReload proves that retaining write exclusion
// does not close the reload gate needed by a confirmed-commit revert.
func TestConfigUploadWindowRevertCanReload(t *testing.T) {
	f := newUploadWindowFixture(t)
	f.open(t)
	if err := f.window.Abort("alice"); err != nil {
		t.Fatal(err)
	}
	if f.reloads != 2 {
		t.Fatalf("confirmed commit and revert reloads = %d, want 2", f.reloads)
	}
	f.requireSource(t, uploadWindowBefore)
	record, err := confirm.NewStoreRecorder(f.store, f.path).Load()
	if err != nil {
		t.Fatal(err)
	}
	if record != nil {
		t.Fatal("successful revert retained the pending rollback record")
	}
}

// VALIDATES: the reload of a confirmed commit and the one that ends its window have the number
// of the same window, and only the second says that it brings an earlier config back.
// PREVENTS: an abort that removes the management address the commit took over.
//
// MUTATION: drop the cause from confirmRevertContext, or the number from withOpenWindow.
func TestConfirmWindowReloadsSayWhyTheyRun(t *testing.T) {
	f := newUploadWindowFixture(t)
	f.open(t)
	if err := f.window.Abort("alice"); err != nil {
		t.Fatal(err)
	}
	if len(f.origins) != 2 {
		t.Fatalf("reloads = %d, want 2", len(f.origins))
	}
	trial := f.origins[0].Trial
	if trial == 0 {
		t.Error("the confirmed commit has no window number")
	}
	if want := (transaction.ReloadOrigin{Trial: trial}); f.origins[0] != want {
		t.Errorf("confirmed commit origin = %+v, want %+v", f.origins[0], want)
	}
	if want := (transaction.ReloadOrigin{Cause: transaction.ReloadReverts, Trial: trial}); f.origins[1] != want {
		t.Errorf("abort origin = %+v, want %+v", f.origins[1], want)
	}
}

// VALIDATES: a revert that runs while the daemon stops still has the number of its window.
// PREVENTS: a revert that no component knows as one of the window, so that it removes the
// management address the commit took over.
//
// MUTATION: withdraw the pointer before window.Stop in stopConfirmWindow.
func TestARevertDuringTheStopKeepsItsNumber(t *testing.T) {
	f := newUploadWindowFixture(t)
	f.open(t)
	stopped := make(chan struct{})
	f.onReload = func() {
		go func() {
			defer close(stopped)
			stopConfirmWindow(f.window)
		}()
		// The stop waits for this reload, so the window has to stay published. A stop that
		// withdraws it first does so within this time.
		for range 100 {
			if daemonConfirmWindow.Load() == nil {
				return
			}
			time.Sleep(time.Millisecond)
		}
	}
	if err := f.window.Abort("alice"); err != nil && !errors.Is(err, confirm.ErrStopped) {
		t.Fatal(err)
	}
	<-stopped
	if len(f.origins) != 2 {
		t.Fatalf("reloads = %d, want 2", len(f.origins))
	}
	want := transaction.ReloadOrigin{Cause: transaction.ReloadReverts, Trial: f.origins[0].Trial}
	if want.Trial == 0 {
		t.Fatal("the confirmed commit has no window number")
	}
	if f.origins[1] != want {
		t.Errorf("revert origin = %+v, want %+v", f.origins[1], want)
	}
	if daemonConfirmWindow.Load() != nil {
		t.Error("the stop did not withdraw the window")
	}
}

// trialBus keeps the end of each window that the daemon publishes.
type trialBus struct{ ended []string }

func (b *trialBus) Emit(namespace, eventType string, payload any) (int, error) {
	if namespace == txevents.Namespace && eventType == txevents.EventTrialEnded {
		text, _ := payload.(string)
		b.ended = append(b.ended, text)
	}
	return 0, nil
}

func (b *trialBus) Subscribe(string, string, func(any)) func() { return func() {} }

// VALIDATES: the daemon publishes the end of a window with its number, when the commit is accepted
// and when it is aborted. A stop of the daemon in the window publishes nothing.
// PREVENTS: a component that keeps the state of a window for ever, or that drops it at a stop.
//
// MUTATION: drop the Emit from announcingRecorder.Clear, or give the window the bare recorder.
func TestTheEndOfAWindowIsPublished(t *testing.T) {
	for name, end := range map[string]func(*confirm.Window) error{
		"accept": func(w *confirm.Window) error { return w.Accept("alice") },
		"abort":  func(w *confirm.Window) error { return w.Abort("alice") },
	} {
		t.Run(name, func(t *testing.T) {
			bus, previous := &trialBus{}, registry.GetEventBus()
			registry.SetEventBus(bus)
			t.Cleanup(func() { registry.SetEventBus(previous) })
			f := newUploadWindowFixture(t)
			f.open(t)
			if len(bus.ended) != 0 {
				t.Fatalf("an open window published %v", bus.ended)
			}
			if err := end(f.window); err != nil {
				t.Fatal(err)
			}
			want := `{"trial":` + strconv.FormatUint(f.origins[0].Trial, 10) + `}`
			if !slices.Equal(bus.ended, []string{want}) {
				t.Errorf("published %v, want %s", bus.ended, want)
			}
		})
	}
	t.Run("stop", func(t *testing.T) {
		bus, previous := &trialBus{}, registry.GetEventBus()
		registry.SetEventBus(bus)
		t.Cleanup(func() { registry.SetEventBus(previous) })
		f := newUploadWindowFixture(t)
		f.open(t)
		stopConfirmWindow(f.window)
		if len(bus.ended) != 0 {
			t.Errorf("a stop published %v", bus.ended)
		}
	})
}
