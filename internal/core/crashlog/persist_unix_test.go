// Design: docs/architecture/diagnostics/crash-capture.md -- ownership guard tests for crash directory selection

//go:build unix

package crashlog

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
)

func TestResolveCrashDirSkipsConfigDirOwnedByOtherUser(t *testing.T) {
	t.Cleanup(env.ResetCache)

	configDir := filepath.Join(t.TempDir(), "etc-ze")
	if err := os.MkdirAll(configDir, 0o750); err != nil {
		t.Fatal(err)
	}
	fallbackDir := filepath.Join(t.TempDir(), "fallback-crash")

	t.Setenv("ZE_CRASH_DIR", "")
	t.Setenv("ZE_CONFIG_DIR", configDir)
	env.ResetCache()

	prevOwnerFn := dirOwnedByOtherUserFn
	dirOwnedByOtherUserFn = func(dir string) (bool, error) {
		return dir == configDir, nil
	}
	t.Cleanup(func() { dirOwnedByOtherUserFn = prevOwnerFn })

	prevCandidates := crashDirCandidates
	crashDirCandidates = []string{fallbackDir}
	t.Cleanup(func() { crashDirCandidates = prevCandidates })

	got := resolveCrashDir()
	if got != fallbackDir {
		t.Fatalf("resolveCrashDir() = %q, want fallback %q", got, fallbackDir)
	}
	if _, err := os.Stat(filepath.Join(configDir, "crash")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected crash dir under foreign-owned config store %s (stat err=%v)", configDir, err)
	}
}
