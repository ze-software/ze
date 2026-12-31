// Design: docs/architecture/storage-backends.md -- rescue leaves store and file unchanged.

package hub

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/pkg/zefs"
)

// VALIDATES: starting in rescue mode, refusing writes, and stopping leaves
// the explicit file, every stored version, and every pointer unchanged,
// including when the hash of a validated configuration is present.
// PREVENTS: a rescue start or refused commit modifying the operator's refused
// configuration text or any version pointer.
func TestRescueLeavesStoreUnchanged(t *testing.T) {
	origRescue := ActiveRescue()
	t.Cleanup(func() { SetActiveRescue(origRescue) })

	dir := t.TempDir()
	path := filepath.Join(dir, "router.conf")
	raw, err := storage.Create(dir)
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	t.Cleanup(func() { raw.Close() }) //nolint:errcheck // test cleanup
	bound := storage.BindConfigSource(raw, path, storage.ConfigSourceFile)

	running := []byte("system { host-name earlier; }\n")
	refused := []byte("policy { route bad { rule first { then { table ten; accept; } } } }\n")
	knownGood := []byte("sha256:0000000000000000000000000000000000000000000000000000000000000000")

	if _, err := storage.WriteCandidateVersion(bound, path, running, time.Now().Add(-time.Hour)); err != nil {
		t.Fatalf("stage running: %v", err)
	}
	if err := storage.PromoteCandidate(bound, path); err != nil {
		t.Fatalf("promote running: %v", err)
	}
	if _, err := storage.RecordActiveAsRecovery(bound, path); err != nil {
		t.Fatalf("record recovery: %v", err)
	}
	if err := os.WriteFile(path, refused, 0o600); err != nil {
		t.Fatalf("write explicit file: %v", err)
	}
	if err := bound.WriteKey(zefs.KeyConfigLastKnownGood.Pattern, knownGood); err != nil {
		t.Fatalf("write known-good key: %v", err)
	}

	beforeKeys := snapshotStoreKeys(t, bound)
	beforeFile, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read file before: %v", err)
	}

	if err := storage.SetRescueRunning(bound, path, running, time.Now().Add(-time.Hour)); err != nil {
		t.Fatalf("SetRescueRunning: %v", err)
	}
	SetActiveRescue(&RescueState{
		Mark:         RescueMark{ConfigPath: path, Reason: RescueReasonLoadConfig, SettingPath: "table", Line: 1},
		RunningData:  running,
		RunningStamp: time.Now().Add(-time.Hour),
	})
	window := confirm.NewWindow(func([]byte) error { return nil }, confirmNopRecorder{})
	t.Cleanup(window.Stop)
	window.SetRescueGate(newRescueGate(bound))

	if err := window.Now("alice", confirm.Commit{Apply: func() error { return nil }}); err == nil {
		t.Fatal("Now succeeded during rescue")
	}
	if err := window.Confirmed("alice", time.Minute, false, confirm.Commit{
		Snapshot: func() ([]byte, error) { return running, nil },
		Apply:    func() error { return nil },
	}); err == nil {
		t.Fatal("Confirmed succeeded during rescue")
	}
	if err := confirm.WriteOutside(window, confirm.WriteChange, func() error { return nil }); err == nil {
		t.Fatal("WriteChange succeeded during rescue")
	}
	if err := confirm.WriteOutside(window, confirm.WriteReplacement, func() error { return nil }); err == nil {
		t.Fatal("WriteReplacement on explicit file succeeded during rescue")
	}

	// Simulate stop clearing rescue overlay.
	storage.ClearRescueRunning(bound)
	SetActiveRescue(nil)

	afterFile, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read file after: %v", err)
	}
	if !bytes.Equal(beforeFile, afterFile) {
		t.Fatalf("explicit file changed: before=%q after=%q", beforeFile, afterFile)
	}
	afterKeys := snapshotStoreKeys(t, bound)
	if !maps.EqualFunc(beforeKeys, afterKeys, bytes.Equal) {
		t.Fatalf("store keys/values changed during rescue")
	}
}

func snapshotStoreKeys(t *testing.T, store storage.Storage) map[string][]byte {
	t.Helper()
	keys, err := store.ListKeys("")
	if err != nil {
		t.Fatalf("ListKeys: %v", err)
	}
	snap := make(map[string][]byte, len(keys))
	for _, key := range keys {
		val, err := store.ReadKey(key)
		if err != nil {
			t.Fatalf("ReadKey(%s): %v", key, err)
		}
		snap[key] = bytes.Clone(val)
	}
	return snap
}
