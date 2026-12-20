// Design: docs/architecture/container/runtime.md -- persistent container runtime state

package container

import (
	"context"
	"maps"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/slogutil"
)

// fakeStateStore is an in-memory stateStore keyed by ZeFS key path.
// Safe for concurrent use.
type fakeStateStore struct {
	mu     sync.Mutex
	values map[string][]byte
}

func newFakeStateStore() *fakeStateStore {
	return &fakeStateStore{values: map[string][]byte{}}
}

func (f *fakeStateStore) StateGet(_ context.Context, key string) ([]byte, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, ok := f.values[key]
	if !ok {
		return nil, false, nil
	}
	return append([]byte(nil), data...), true, nil
}

func (f *fakeStateStore) StatePut(_ context.Context, key string, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.values[key] = append([]byte(nil), data...)
	return nil
}

func (f *fakeStateStore) snapshot() map[string][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return maps.Clone(f.values)
}

// TestStateRecordRoundTrips proves the persistent container state record
// encodes to meta/container/state/{name} and decodes back identically,
// preserving the distinction between a clean exit (0) and no exit recorded
// (nil), and that a clean daemon restart keeps a stopped container's exit
// status and time while never re-adopting a running container (AC-20).
func TestStateRecordRoundTrips(t *testing.T) {
	ctx := context.Background()
	store := newFakeStateStore()

	// Missing key returns found=false and nil error.
	if _, found, err := loadStateRecord(ctx, store, "web"); err != nil || found {
		t.Fatalf("missing key returned found=%v err=%v, want false, nil", found, err)
	}

	exitZero := 0
	exitTime := time.Date(2026, 12, 20, 3, 15, 0, 0, time.UTC)
	want := containerStateRecord{
		State:          StateStopped.String(),
		LastExitStatus: &exitZero,
		LastExitTime:   exitTime,
		RestartCount:   4,
		LastCause:      "it exited with status 0 and wrote no output",
	}
	if err := saveStateRecord(ctx, store, "web", &want); err != nil {
		t.Fatalf("saveStateRecord failed: %v", err)
	}
	if _, ok := store.snapshot()["meta/container/state/web"]; !ok {
		t.Fatalf("expected key meta/container/state/web in store, got %v", store.snapshot())
	}

	got, found, err := loadStateRecord(ctx, store, "web")
	if err != nil {
		t.Fatalf("loadStateRecord failed: %v", err)
	}
	if !found {
		t.Fatal("loadStateRecord returned found=false after save")
	}
	if got.State != want.State {
		t.Errorf("State = %q, want %q", got.State, want.State)
	}
	if got.LastExitStatus == nil || *got.LastExitStatus != 0 {
		t.Errorf("LastExitStatus = %v, want pointer to 0", got.LastExitStatus)
	}
	if !got.LastExitTime.Equal(want.LastExitTime) {
		t.Errorf("LastExitTime = %v, want %v", got.LastExitTime, want.LastExitTime)
	}
	if got.RestartCount != want.RestartCount {
		t.Errorf("RestartCount = %d, want %d", got.RestartCount, want.RestartCount)
	}
	if got.LastCause != want.LastCause {
		t.Errorf("LastCause = %q, want %q", got.LastCause, want.LastCause)
	}

	// Verify nil exit status stays nil (never confused with 0).
	noExit := containerStateRecord{State: StateRunning.String()}
	if err := saveStateRecord(ctx, store, "runner", &noExit); err != nil {
		t.Fatalf("saveStateRecord runner failed: %v", err)
	}
	gotRunner, found, err := loadStateRecord(ctx, store, "runner")
	if err != nil || !found {
		t.Fatalf("loadStateRecord runner failed: found=%v err=%v", found, err)
	}
	if gotRunner.LastExitStatus != nil {
		t.Errorf("runner LastExitStatus = %v, want nil", *gotRunner.LastExitStatus)
	}

	// AC-20: on fresh supervisor boot, "web" keeps stopped + exit status/time,
	// while "runner" is NOT re-adopted as running.
	imgStore := &fakeStore{}
	imgStore.setAnswer(readyImage())
	lib := &fakeLibrary{events: &eventLog{}, initProcess: 99}
	sup := newSupervisor(slogutil.DiscardLogger(), lib, storeFactoryOf(imgStore), nil)
	sup.stateEngine = store
	if err := sup.install(configOf(
		instanceConfig{name: "web", enabled: true, restart: restartPolicyNever},
		instanceConfig{name: "runner", enabled: true, restart: restartPolicyOnFailure},
	)); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	sup.loadSavedStates()

	webFacts, ok := sup.containerFacts("web")
	if !ok {
		t.Fatal("containerFacts(web) returned false")
	}
	if webFacts.State != StateStopped {
		t.Errorf("web state = %s, want stopped", webFacts.State)
	}
	if webFacts.LastExitStatus == nil || *webFacts.LastExitStatus != 0 {
		t.Errorf("web LastExitStatus = %v, want 0", webFacts.LastExitStatus)
	}
	if !webFacts.LastExitTime.Equal(exitTime) {
		t.Errorf("web LastExitTime = %v, want %v", webFacts.LastExitTime, exitTime)
	}
	if !sup.isHaltedByPolicy("web") {
		t.Error("web should be halted by policy after restoring stopped state")
	}

	runnerFacts, ok := sup.containerFacts("runner")
	if !ok {
		t.Fatal("containerFacts(runner) returned false")
	}
	if runnerFacts.State == StateRunning {
		t.Error("runner must not be re-adopted as running on daemon start")
	}
	if sup.isHaltedByPolicy("runner") {
		t.Error("runner must not be halted by policy when saved state was running")
	}
}
