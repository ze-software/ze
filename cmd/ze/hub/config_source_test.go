// Design: docs/architecture/hub-architecture.md -- file authority and recovery
package hub

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/pkg/zefs"
)

// An offline edit wins on the next explicit start, even with an old active pointer.
func TestExplicitSourceRestartUsesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "router.conf")
	store := newTestFileStore(t, path)
	if err := os.WriteFile(path, []byte("first"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := initializeConfigSource(store, path, []byte("first")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("offline edit"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := storage.Open(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close() //nolint:errcheck // test cleanup
	bound := storage.BindConfigSource(reopened, path, storage.ConfigSourceFile)
	content, err := storage.ReadConfigSource(bound, path)
	if err != nil || string(content) != "offline edit" {
		t.Fatalf("startup = %q, %v", content, err)
	}
	if err := initializeConfigSource(bound, path, content); err != nil {
		t.Fatal(err)
	}
	active, err := storage.ReadActiveConfig(bound, path)
	if err != nil || !bytes.Equal(active, content) {
		t.Fatalf("active = %q, %v", active, err)
	}
}

// Every durable interruption point either completes the same publication or
// refuses a third file value. It never removes a candidate still needed by intent.
func TestExplicitCommitRecovery(t *testing.T) {
	for _, phase := range []string{"intent", "file", "promoted", "external"} {
		t.Run(phase, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "router.conf")
			store := newTestFileStore(t, path)
			old, next := []byte("accepted"), []byte("candidate")
			if err := os.WriteFile(path, old, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := initializeConfigSource(store, path, old); err != nil {
				t.Fatal(err)
			}
			stamp, err := storage.WriteCandidateVersion(store, path, next, time.Now().Add(time.Second))
			if err != nil {
				t.Fatal(err)
			}
			intent, err := json.Marshal(fileCommit{Path: path, Expected: old, Content: next, Stamp: stamp})
			if err != nil {
				t.Fatal(err)
			}
			key := zefs.KeyConfigFileCommit.Key(filepath.Base(path))
			if err := store.WriteKey(key, intent); err != nil {
				t.Fatal(err)
			}
			if phase != "intent" {
				value := next
				if phase == "external" {
					value = []byte("external edit")
				}
				if err := storage.WriteConfigFile(store, path, value); err != nil {
					t.Fatal(err)
				}
			}
			if phase == "promoted" {
				if err := storage.PromoteCandidate(store, path); err != nil {
					t.Fatal(err)
				}
			}
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}
			reopened, err := storage.Open(filepath.Dir(path))
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close() //nolint:errcheck // test cleanup
			bound := storage.BindConfigSource(reopened, path, storage.ConfigSourceFile)
			err = recoverFileCommit(bound, path)
			if phase == "external" {
				if err == nil || !strings.Contains(err.Error(), "changed externally") {
					t.Fatalf("recovery = %v", err)
				}
				disk, readErr := os.ReadFile(path)
				if readErr != nil || string(disk) != "external edit" {
					t.Fatalf("external bytes = %q, %v", disk, readErr)
				}
				if _, readErr := bound.ReadKey(key); readErr != nil {
					t.Fatalf("intent lost: %v", readErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			disk, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(disk, next) {
				t.Fatalf("file = %q, %v", disk, err)
			}
			active, err := storage.ReadActiveConfig(bound, path)
			if err != nil || !bytes.Equal(active, next) {
				t.Fatalf("active = %q, %v", active, err)
			}
			if _, err := bound.ReadKey(key); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("intent retained: %v", err)
			}
		})
	}
}

// An editor candidate cannot overwrite an external edit made since acceptance.
func TestExplicitCandidateRejectsExternalEdit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "router.conf")
	store := newTestFileStore(t, path)
	if err := os.WriteFile(path, []byte("accepted"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := initializeConfigSource(store, path, []byte("accepted")); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.WriteCandidateVersion(store, path, []byte("editor"), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("external"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := promoteConfigCandidate(store, path); err == nil || !strings.Contains(err.Error(), "changed externally") {
		t.Fatalf("commit = %v", err)
	}
	disk, err := os.ReadFile(path)
	if err != nil || string(disk) != "external" {
		t.Fatalf("file = %q, %v", disk, err)
	}
	active, err := storage.ReadActiveConfig(store, path)
	if err != nil || string(active) != "accepted" {
		t.Fatalf("active = %q, %v", active, err)
	}
}

func TestExplicitRuntimeCommitPublishesBothAuthorities(t *testing.T) {
	path := filepath.Join(t.TempDir(), "router.conf")
	store := newTestFileStore(t, path)
	before, after := []byte("accepted"), []byte("committed")
	if err := os.WriteFile(path, before, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := initializeConfigSource(store, path, before); err != nil {
		t.Fatal(err)
	}
	err := commitRuntimeConfig(store, confirm.WriteChange, path, path, before, after, func() error {
		return promoteConfigCandidate(store, path)
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(file, after) {
		t.Fatalf("explicit file = %q, %v", file, err)
	}
	active, err := storage.ReadActiveConfig(store, path)
	if err != nil || !bytes.Equal(active, after) {
		t.Fatalf("stored active = %q, %v", active, err)
	}
	versions, err := store.ListVersions(path)
	if err != nil {
		t.Fatal(err)
	}
	retained := false
	for _, version := range versions {
		content, err := store.ReadVersion(path, version.Stamp)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(content, before) {
			retained = true
		}
	}
	if !retained {
		t.Fatal("prior accepted config disappeared from history")
	}
}

// TestExplicitRuntimeCommitOnAMemoryStore is the functional-test DUT's commit
// path: a daemon started on a file with a memory store (no
// option=storage:value=disk) commits through commitRuntimeConfig, which
// publishes the file through WriteConfigFile. A refusal there rolls the reload
// back. Method: commit once over a memory store bound to the file, then read
// the file and the stored active version.
func TestExplicitRuntimeCommitOnAMemoryStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "router.conf")
	store := storage.BindConfigSource(storage.CreateMemory(), path, storage.ConfigSourceFile)
	before, after := []byte("accepted"), []byte("committed")
	if err := os.WriteFile(path, before, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := initializeConfigSource(store, path, before); err != nil {
		t.Fatal(err)
	}
	err := commitRuntimeConfig(store, confirm.WriteChange, path, path, before, after, func() error {
		return promoteConfigCandidate(store, path)
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(file, after) {
		t.Fatalf("explicit file = %q, %v", file, err)
	}
	active, err := storage.ReadActiveConfig(store, path)
	if err != nil || !bytes.Equal(active, after) {
		t.Fatalf("stored active = %q, %v", active, err)
	}
}

// confirmNopRecorder persists nothing: the test never restarts the daemon.
type confirmNopRecorder struct{}

func (confirmNopRecorder) Save(confirm.Pending) error { return nil }
func (confirmNopRecorder) Clear() error               { return nil }

// TestRuntimeCommitRefusedDuringConfirmWindow is owner decision (e) of
// spec-session-editor-file-mode-parity for commitRuntimeConfig, the commit
// behind `update bgp config` (SetRuntimeConfigCommit) and the web raw-source
// editor: while a confirmed-commit window is open it is refused with the
// window's refusal naming its owner, and nothing is written.
//
// PREVENTS: a raw-source commit landing inside a window and being wiped,
// silently, by the window's revert.
func TestRuntimeCommitRefusedDuringConfirmWindow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "router.conf")
	store := newTestFileStore(t, path)
	before, after := []byte("accepted"), []byte("committed")
	if err := os.WriteFile(path, before, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := initializeConfigSource(store, path, before); err != nil {
		t.Fatal(err)
	}
	window := confirm.NewWindow(func([]byte) error { return nil }, confirmNopRecorder{})
	t.Cleanup(window.Stop)
	opened := confirm.Commit{
		Snapshot: func() ([]byte, error) { return before, nil },
		Apply:    func() error { return nil },
	}
	if err := window.Confirmed("alice", time.Minute, false, opened); err != nil {
		t.Fatal(err)
	}

	reloaded := false
	err := commitRuntimeConfig(store, confirm.WriteChange, path, path, before, after, func() error {
		reloaded = true
		return promoteConfigCandidate(store, path)
	}, window)
	var other *confirm.OtherUserError
	if !errors.As(err, &other) || other.Owner != "alice" {
		t.Fatalf("commit during alice's window = %v, want the window's refusal naming alice", err)
	}
	if reloaded {
		t.Fatal("the refused commit reloaded the daemon")
	}
	file, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(file, before) {
		t.Fatalf("explicit file = %q, %v; the refused commit wrote it", file, err)
	}
}
