// Design: docs/architecture/hub-architecture.md -- two answers during rescue.

package hub

import (
	"bytes"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/managed"
	"github.com/ze-software/ze/internal/core/resolve"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/zefs"
)

// VALIDATES: during a rescue, active readers return the running (earlier)
// version and its stamp, while authority readers, signal reload staging,
// pre-replace checks, managed.ActiveVersion, and raw store reads return the
// real stored active (text on trial).
// PREVENTS: a reload judging the rescue instead of the refused text, or a
// managed device mistaking the rescue for a local edit.
func TestRescueTwoAnswers(t *testing.T) {
	dir := t.TempDir()
	store, err := storage.Create(dir)
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	t.Cleanup(func() { store.Close() }) //nolint:errcheck // test cleanup

	configName, err := resolve.DefaultConfig(store)
	if err != nil {
		t.Fatalf("resolve.DefaultConfig: %v", err)
	}
	configPath := filepath.Join(dir, configName)
	bound := storage.BindConfigSource(store, configPath, storage.ConfigSourceStored)

	runningBytes := []byte("system { host-name earlier; }\n")
	trialBytes := []byte("system { host-name trial-refused; }\n")
	runningStamp := time.Date(2026, 12, 20, 18, 4, 11, 0, time.UTC)
	trialStamp := time.Date(2026, 12, 23, 9, 15, 0, 0, time.UTC)

	if _, err := storage.WriteCandidateVersion(bound, configPath, runningBytes, runningStamp); err != nil {
		t.Fatalf("stage running version: %v", err)
	}
	if err := storage.PromoteCandidate(bound, configPath); err != nil {
		t.Fatalf("promote running version: %v", err)
	}
	if _, err := storage.RecordActiveAsRecovery(bound, configPath); err != nil {
		t.Fatalf("record recovery: %v", err)
	}
	if _, err := storage.WriteCandidateVersion(bound, configPath, trialBytes, trialStamp); err != nil {
		t.Fatalf("stage trial version: %v", err)
	}
	if err := storage.PromoteCandidate(bound, configPath); err != nil {
		t.Fatalf("promote trial version: %v", err)
	}

	if err := storage.SetRescueRunning(bound, configPath, runningBytes, runningStamp); err != nil {
		t.Fatalf("SetRescueRunning: %v", err)
	}
	t.Cleanup(func() { storage.ClearRescueRunning(bound) })

	t.Run("ReadActiveConfig", func(t *testing.T) {
		got, err := storage.ReadActiveConfig(bound, configPath)
		if err != nil {
			t.Fatalf("ReadActiveConfig: %v", err)
		}
		if !bytes.Equal(got, runningBytes) {
			t.Fatalf("ReadActiveConfig = %q, want running %q", got, runningBytes)
		}
	})

	t.Run("ReadActiveConfigStamped", func(t *testing.T) {
		got, stamp, stamped, err := storage.ReadActiveConfigStamped(bound, configPath)
		if err != nil {
			t.Fatalf("ReadActiveConfigStamped: %v", err)
		}
		if !bytes.Equal(got, runningBytes) {
			t.Fatalf("bytes = %q, want running %q", got, runningBytes)
		}
		if !stamped || !stamp.Equal(runningStamp) {
			t.Fatalf("stamp = (%v, %v), want (%v, true)", stamp, stamped, runningStamp)
		}
	})

	t.Run("ReadActiveConfigWithGuard", func(t *testing.T) {
		guard, err := bound.AcquireLock(configPath)
		if err != nil {
			t.Fatalf("AcquireLock: %v", err)
		}
		defer guard.Release() //nolint:errcheck // test cleanup
		got, err := storage.ReadActiveConfigWithGuard(bound, guard, configPath)
		if err != nil {
			t.Fatalf("ReadActiveConfigWithGuard: %v", err)
		}
		if !bytes.Equal(got, runningBytes) {
			t.Fatalf("bytes = %q, want running %q", got, runningBytes)
		}
	})

	t.Run("ReadConfigSource", func(t *testing.T) {
		got, err := storage.ReadConfigSource(bound, configPath)
		if err != nil {
			t.Fatalf("ReadConfigSource: %v", err)
		}
		if !bytes.Equal(got, trialBytes) {
			t.Fatalf("bytes = %q, want trial %q", got, trialBytes)
		}
	})

	t.Run("StageSourceCandidate", func(t *testing.T) {
		if _, err := storage.StageSourceCandidate(bound, configPath, trialStamp.Add(time.Second)); err != nil {
			t.Fatalf("StageSourceCandidate: %v", err)
		}
		t.Cleanup(func() { _ = storage.ClearCandidate(bound, configPath) })
		got, _, present, err := storage.ReadCandidateConfig(bound, configPath)
		if err != nil || !present {
			t.Fatalf("ReadCandidateConfig = (%v, %v)", present, err)
		}
		if !bytes.Equal(got, trialBytes) {
			t.Fatalf("staged candidate = %q, want trial %q", got, trialBytes)
		}
	})

	t.Run("ReadAuthorityConfig", func(t *testing.T) {
		got, err := storage.ReadAuthorityConfig(bound, configPath)
		if err != nil {
			t.Fatalf("ReadAuthorityConfig: %v", err)
		}
		if !bytes.Equal(got, trialBytes) {
			t.Fatalf("bytes = %q, want trial %q", got, trialBytes)
		}
		gotStamped, stamp, stamped, err := storage.ReadAuthorityConfigStamped(bound, configPath)
		if err != nil {
			t.Fatalf("ReadAuthorityConfigStamped: %v", err)
		}
		if !bytes.Equal(gotStamped, trialBytes) || !stamped || !stamp.Equal(trialStamp) {
			t.Fatalf("stamped authority = (%q, %v, %v), want (%q, %v, true)", gotStamped, stamp, stamped, trialBytes, trialStamp)
		}
	})

	t.Run("StageMachineCandidateOver", func(t *testing.T) {
		sentinel := errors.New("stop after inspection")
		var seen []byte
		_, err := storage.StageMachineCandidateOver(bound, configPath, []byte("pushed"), trialStamp.Add(time.Minute), func(active []byte) error {
			seen = append([]byte(nil), active...)
			return sentinel
		})
		if !errors.Is(err, sentinel) {
			t.Fatalf("StageMachineCandidateOver err = %v, want %v", err, sentinel)
		}
		if !bytes.Equal(seen, trialBytes) {
			t.Fatalf("check saw %q, want trial %q", seen, trialBytes)
		}
	})

	t.Run("managed.ActiveVersion", func(t *testing.T) {
		got, err := managed.ActiveVersion(bound)
		if err != nil {
			t.Fatalf("managed.ActiveVersion: %v", err)
		}
		want := fleet.VersionHash(trialBytes)
		if !got.Recorded() || got.Hash() != want {
			t.Fatalf("ActiveVersion = %q, want trial hash %q", got.Hash(), want)
		}
	})

	t.Run("raw ReadFile", func(t *testing.T) {
		got, err := bound.ReadFile(configPath)
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		if !bytes.Equal(got, trialBytes) {
			t.Fatalf("raw ReadFile = %q, want trial %q", got, trialBytes)
		}
		ptr, err := bound.ReadFile(zefs.KeyConfigActive.Key(configName))
		if err != nil {
			t.Fatalf("read active pointer: %v", err)
		}
		if !bytes.Contains(ptr, []byte(storage.FormatVersionStamp(trialStamp))) {
			t.Fatalf("active pointer = %q, want trial stamp %s", ptr, storage.FormatVersionStamp(trialStamp))
		}
	})

	t.Run("ClearRescueRunning restores active reads", func(t *testing.T) {
		storage.ClearRescueRunning(bound)
		got, err := storage.ReadActiveConfig(bound, configPath)
		if err != nil {
			t.Fatalf("ReadActiveConfig after clear: %v", err)
		}
		if !bytes.Equal(got, trialBytes) {
			t.Fatalf("after clear = %q, want trial %q", got, trialBytes)
		}
	})
}
