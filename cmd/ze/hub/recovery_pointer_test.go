package hub

import (
	"bytes"
	"path/filepath"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// VALIDATES: the recovery pointer moves only at the three settled daemon
// moments (boot record landed, reload/commit promoted outside a window,
// confirmed-commit window ended), never offline, never during an open window,
// and never during rescue.
func TestRecoveryPointerNamesWhatRan(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "router.conf")
	store, err := storage.Create(dir)
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	t.Cleanup(func() { store.Close() }) //nolint:errcheck // test cleanup
	bound := storage.BindConfigSource(store, path, storage.ConfigSourceStored)

	origRescue := ActiveRescue()
	origWindow := daemonConfirmWindow.Load()
	t.Cleanup(func() {
		SetActiveRescue(origRescue)
		daemonConfirmWindow.Store(origWindow)
	})
	SetActiveRescue(nil)
	daemonConfirmWindow.Store(nil)

	v1 := []byte("v1-boot")
	v2 := []byte("v2-reload-signal")
	v3 := []byte("v3-offline")
	v4 := []byte("v4-trial")
	v5 := []byte("v5-settled-after-window")
	v6 := []byte("v6-rescue-must-not-move")

	// Moment 1: boot record landed.
	if err := recordBootConfig(bound, path, v1); err != nil {
		t.Fatalf("recordBootConfig: %v", err)
	}
	assertRecoveryBytes(t, bound, path, v1)

	// Offline promotion must NOT move recovery pointer.
	if _, err := storage.WriteCandidateVersion(bound, path, v3, time.Now()); err != nil {
		t.Fatalf("WriteCandidateVersion offline: %v", err)
	}
	if err := storage.PromoteCandidate(bound, path); err != nil {
		t.Fatalf("PromoteCandidate offline: %v", err)
	}
	assertRecoveryBytes(t, bound, path, v1)

	// Moment 2: reload promotion outside a confirmed-commit window moves recovery pointer.
	if _, err := storage.WriteCandidateVersion(bound, path, v2, time.Now()); err != nil {
		t.Fatalf("WriteCandidateVersion v2: %v", err)
	}
	if err := promoteReloadCandidate(reloadSourceSignal, bound, path); err != nil {
		t.Fatalf("promoteReloadCandidate v2: %v", err)
	}
	assertRecoveryBytes(t, bound, path, v2)

	// Open confirmed-commit window: promotion inside the window must NOT move recovery pointer.
	recorder := &announcingRecorder{
		Recorder:   confirmNopRecorder{},
		store:      bound,
		configPath: path,
	}
	window := confirm.NewWindow(func([]byte) error { return nil }, recorder)
	recorder.trial = window.Trial
	daemonConfirmWindow.Store(window)
	t.Cleanup(window.Stop)

	opened := confirm.Commit{
		Snapshot: func() ([]byte, error) { return v2, nil },
		Apply: func() error {
			if _, err := storage.WriteCandidateVersion(bound, path, v4, time.Now()); err != nil {
				return err
			}
			return promoteReloadCandidate(reloadSourceSignal, bound, path)
		},
	}
	if err := window.Confirmed("alice", time.Minute, false, opened); err != nil {
		t.Fatalf("window.Confirmed: %v", err)
	}
	assertRecoveryBytes(t, bound, path, v2)

	// Moment 3: window ends (accept) -> recovery pointer moves to settled active version.
	if _, err := storage.WriteCandidateVersion(bound, path, v5, time.Now()); err != nil {
		t.Fatalf("WriteCandidateVersion v5: %v", err)
	}
	if err := storage.PromoteCandidate(bound, path); err != nil {
		t.Fatalf("PromoteCandidate v5: %v", err)
	}
	if err := window.Accept("alice"); err != nil {
		t.Fatalf("window.Accept: %v", err)
	}
	assertRecoveryBytes(t, bound, path, v5)

	// Rescue mode must NEVER move recovery pointer before an accepted reload ends it.
	SetActiveRescue(&RescueState{Mark: RescueMark{ConfigPath: path, Reason: RescueReasonLoadConfig}})
	if _, err := storage.WriteCandidateVersion(bound, path, v6, time.Now()); err != nil {
		t.Fatalf("WriteCandidateVersion v6: %v", err)
	}
	if err := storage.PromoteCandidate(bound, path); err != nil {
		t.Fatalf("PromoteCandidate v6: %v", err)
	}
	if err := recordRecoveryIfSettled(bound, path, nil); err != nil {
		t.Fatalf("recordRecoveryIfSettled during rescue: %v", err)
	}
	assertRecoveryBytes(t, bound, path, v5)

	// An accepted reload promotion ends rescue and moves recovery to the accepted version.
	v7 := []byte("v7-accepted-exits-rescue")
	if _, err := storage.WriteCandidateVersion(bound, path, v7, time.Now()); err != nil {
		t.Fatalf("WriteCandidateVersion v7: %v", err)
	}
	if err := promoteReloadCandidate(reloadSourceSignal, bound, path); err != nil {
		t.Fatalf("promoteReloadCandidate v7: %v", err)
	}
	if ActiveRescue() != nil {
		t.Fatal("expected promoteReloadCandidate to clear active rescue")
	}
	assertRecoveryBytes(t, bound, path, v7)
}

func assertRecoveryBytes(t *testing.T, store storage.Storage, configPath string, want []byte) {
	t.Helper()
	got, _, ok, err := storage.ReadRecoveryConfig(store, configPath)
	if err != nil {
		t.Fatalf("ReadRecoveryConfig: %v", err)
	}
	if !ok {
		t.Fatalf("expected recovery pointer to be set to %q, got absent", want)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("recovery pointer bytes = %q, want %q", got, want)
	}
}
