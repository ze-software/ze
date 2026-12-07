package hub

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestPIDFileWriteRemove verifies writePIDFile + removePIDFile cooperate.
//
// VALIDATES: AC-10 (ZE_PID_FILE path causes write on start, remove on shutdown).
// PREVENTS: PID file leaking across daemon restarts.
func TestPIDFileWriteRemove(t *testing.T) {
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	dir := t.TempDir()
	path := filepath.Join(dir, "ze.pid")
	t.Setenv("ze.pid.file", path)
	env.ResetCache()

	wrote, err := writePIDFile()
	if err != nil {
		t.Fatalf("writePIDFile error: %v", err)
	}
	if wrote != path {
		t.Fatalf("writePIDFile returned %q, want %q", wrote, path)
	}

	data, err := os.ReadFile(path) //nolint:gosec // test path
	if err != nil {
		t.Fatalf("read pid file: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatalf("parse pid %q: %v", string(data), err)
	}
	if pid != os.Getpid() {
		t.Errorf("pid file has %d, want %d", pid, os.Getpid())
	}

	removePIDFile(path)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected pid file removed, stat err = %v", err)
	}
}

// TestPIDFileUnset verifies writePIDFile is a no-op when ze.pid.file is empty.
//
// VALIDATES: PID file is opt-in (no file when env unset).
func TestPIDFileUnset(t *testing.T) {
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	t.Setenv("ze.pid.file", "")
	env.ResetCache()

	wrote, err := writePIDFile()
	if err != nil {
		t.Fatalf("writePIDFile error: %v", err)
	}
	if wrote != "" {
		t.Errorf("writePIDFile returned %q, want empty", wrote)
	}
}

// TestPIDFileRefusesExisting verifies writePIDFile fails closed when the file
// already exists (symlink-attack defense).
//
// VALIDATES: Security review item -- symlink attack prevention.
func TestPIDFileRefusesExisting(t *testing.T) {
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	dir := t.TempDir()
	path := filepath.Join(dir, "ze.pid")
	if err := os.WriteFile(path, []byte("99999\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("ze.pid.file", path)
	env.ResetCache()

	if _, err := writePIDFile(); err == nil {
		t.Error("expected error on existing pid file, got nil")
	}
}

// TestWritePIDFilePermissionErrorGuidesOperator verifies writePIDFile returns
// an *opererr.Error naming the unwritable parent directory and advising a
// user-writable PID directory such as /run/ze/ze.pid when creation hits EACCES.
//
// VALIDATES: spec-ze-user-store-ownership-and-drop-order AC-4.
// PREVENTS: post-drop writePIDFile failing with a bare EACCES message instead
// of guiding the operator to a daemon-writable PID directory.
func TestWritePIDFilePermissionErrorGuidesOperator(t *testing.T) {
	assertPIDPermissionError := func(t *testing.T, wrote string, err error, wantDir string) {
		t.Helper()
		if wrote != "" {
			t.Fatalf("writePIDFile returned path %q on error, want empty", wrote)
		}
		if err == nil {
			t.Fatal("expected permission error creating pid file, got nil")
		}
		if !errors.Is(err, os.ErrPermission) {
			t.Fatalf("error %q does not wrap os.ErrPermission", err)
		}
		opErr, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("error %T is not *opererr.Error: %v", err, err)
		}
		rendered := opErr.Error()
		if !strings.Contains(rendered, wantDir) {
			t.Errorf("error %q does not name parent directory %q", rendered, wantDir)
		}
		if !strings.Contains(opErr.Fix(), "/run/ze/ze.pid") {
			t.Errorf("fix %q does not advise a writable directory such as /run/ze/ze.pid", opErr.Fix())
		}
	}

	t.Run("opener permission error returns operator guidance", func(t *testing.T) {
		pidDir := filepath.Join(t.TempDir(), "run")
		pidPath := filepath.Join(pidDir, "ze.pid")
		failingOpen := func(name string, _ int, _ os.FileMode) (*os.File, error) {
			return nil, &os.PathError{Op: "open", Path: name, Err: os.ErrPermission}
		}
		wrote, err := writePIDFileWithOpener(pidPath, failingOpen)
		assertPIDPermissionError(t, wrote, err, pidDir)
	})

	if os.Geteuid() != 0 {
		t.Run("real 0500 directory returns operator guidance", func(t *testing.T) {
			env.ResetCache()
			t.Cleanup(env.ResetCache)

			roDir := filepath.Join(t.TempDir(), "ro")
			if err := os.Mkdir(roDir, 0o500); err != nil {
				t.Fatalf("mkdir %q: %v", roDir, err)
			}
			t.Cleanup(func() {
				_ = os.Chmod(roDir, 0o700)
			})

			path := filepath.Join(roDir, "ze.pid")
			t.Setenv("ze.pid.file", path)
			env.ResetCache()

			wrote, err := writePIDFile()
			assertPIDPermissionError(t, wrote, err, roDir)
		})
	}
}
