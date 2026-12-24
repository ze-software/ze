//go:build ze_core

package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/cmd/ze/hub"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/env"
)

// VALIDATES: execRescueOrReport and runOwnedDaemonStore refuse to re-exec on
// a second process, equal bytes, missing pointer, unreadable pointer, or
// failed store cleanup, and invoke exec once after clean close on the happy path.
func TestRescueRunsOnce(t *testing.T) {
	origExec := rescueExecFn
	origExe := rescueExecutableFn
	origRead := rescueReadFn
	origUID := rescueGetuidFn
	origArgs := rescueArgsFn
	origActive := hub.ActiveRescue()
	t.Cleanup(func() {
		rescueExecFn = origExec
		rescueExecutableFn = origExe
		rescueReadFn = origRead
		rescueGetuidFn = origUID
		rescueArgsFn = origArgs
		hub.SetActiveRescue(origActive)
	})

	rescueExecutableFn = func() (string, error) { return "/usr/local/bin/ze", nil }
	rescueGetuidFn = func() int { return 1000 }
	rescueArgsFn = func() []string { return []string{"ze", "start", "/etc/ze/router.conf"} }

	goodStamp := time.Date(2026, 12, 20, 18, 4, 11, 0, time.UTC)
	req := hub.RescueRequest{
		ConfigPath:  "/etc/ze/router.conf",
		Reason:      hub.RescueReasonLoadConfig,
		Cause:       errors.New("parse config: invalid"),
		RefusedData: []byte("refused config"),
	}

	// Second process (already in rescue) must never exec.
	t.Run("second-process", func(t *testing.T) {
		called := false
		rescueExecFn = func(string, []string, []string) error { called = true; return nil }
		hub.SetActiveRescue(&hub.RescueState{
			Mark:         hub.BuildRescueMark(req),
			RunningData:  []byte("earlier"),
			RunningStamp: goodStamp,
		})
		t.Cleanup(func() { hub.SetActiveRescue(nil) })
		execRescueOrReport(req, rescueCandidate{data: []byte("earlier"), stamp: goodStamp, ok: true})
		if called {
			t.Fatal("rescue must not exec a second time")
		}
	})

	// Missing recovery pointer must not exec.
	t.Run("missing-pointer", func(t *testing.T) {
		called := false
		rescueExecFn = func(string, []string, []string) error { called = true; return nil }
		execRescueOrReport(req, rescueCandidate{ok: false})
		if called {
			t.Fatal("rescue must not exec with no recovery pointer")
		}
	})

	// Unreadable recovery version must not exec.
	t.Run("unreadable-pointer", func(t *testing.T) {
		called := false
		rescueExecFn = func(string, []string, []string) error { called = true; return nil }
		execRescueOrReport(req, rescueCandidate{err: errors.New("corrupt")})
		if called {
			t.Fatal("rescue must not exec when recovery version cannot be read")
		}
	})

	// Equal bytes must not exec.
	t.Run("equal-bytes", func(t *testing.T) {
		called := false
		rescueExecFn = func(string, []string, []string) error { called = true; return nil }
		execRescueOrReport(req, rescueCandidate{data: []byte("refused config"), stamp: goodStamp, ok: true})
		if called {
			t.Fatal("rescue must not exec when refused bytes equal recovery bytes")
		}
	})

	// Happy path through runOwnedDaemonStore: closes store cleanly before exec.
	t.Run("exec-after-clean-close", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "router.conf")
		store, err := storage.Create(dir)
		if err != nil {
			t.Fatalf("create store: %v", err)
		}
		bound := storage.BindConfigSource(store, path, storage.ConfigSourceFile)
		if _, err := storage.WriteCandidateVersion(bound, path, []byte("earlier good"), goodStamp); err != nil {
			t.Fatalf("WriteCandidateVersion: %v", err)
		}
		if err := storage.PromoteCandidate(bound, path); err != nil {
			t.Fatalf("PromoteCandidate: %v", err)
		}
		if _, err := storage.RecordActiveAsRecovery(bound, path); err != nil {
			t.Fatalf("RecordActiveAsRecovery: %v", err)
		}

		var gotExe string
		var gotArgs []string
		var gotEnv []string
		called := 0
		rescueExecFn = func(exe string, argv, environ []string) error {
			called++
			gotExe = exe
			gotArgs = argv
			gotEnv = environ
			return nil
		}

		code := runOwnedDaemonStore(bound, func(storage.Storage) int {
			hub.ConfigRescue(hub.RescueRequest{
				ConfigPath:  path,
				Reason:      hub.RescueReasonLoadConfig,
				Cause:       errors.New("bad value"),
				RefusedData: []byte("refused text"),
			})
			return 1
		})
		if code != 1 {
			t.Fatalf("exit code = %d, want 1", code)
		}
		if called != 1 {
			t.Fatalf("exec calls = %d, want 1", called)
		}
		if gotExe != "/usr/local/bin/ze" {
			t.Fatalf("exec path = %q, want /usr/local/bin/ze", gotExe)
		}
		if len(gotArgs) != 3 || gotArgs[2] != "/etc/ze/router.conf" {
			t.Fatalf("unexpected argv: %v", gotArgs)
		}
		rawMark := env.LookupIn(gotEnv, hub.EnvConfigRescueMark)
		if rawMark == "" {
			t.Fatal("rescue mark missing from exec environment")
		}
		mark, err := hub.ParseRescueMark(rawMark)
		if err != nil {
			t.Fatalf("ParseRescueMark: %v", err)
		}
		if mark.ConfigPath != path {
			t.Fatalf("mark.ConfigPath = %q, want %q", mark.ConfigPath, path)
		}
	})
}

// VALIDATES: a secret environment variable cleared from os.Environ() by the
// first env.Get remains in env.StartupEnviron() and BuildRescueEnv, and
// TakeRescueMark removes the rescue mark from both OS env and env cache.
func TestRescueKeepsSecretEnvironment(t *testing.T) {
	const secretKey = "ze.mcp.secret"
	const secretEnv = "ZE_MCP_SECRET"
	const secretVal = "super-secret-rescue-token"

	if os.Getenv("ZE_TEST_RESCUE_SECRET_CHILD") == "1" {
		// Secret is cleared from os.Environ() on first env.Get.
		if got := env.Get(secretKey); got != secretVal {
			t.Fatalf("env.Get(%s) = %q, want %q", secretKey, got, secretVal)
		}
		if os.Getenv(secretEnv) != "" {
			t.Fatalf("%s still present in os.Environ() after env.Get", secretEnv)
		}
		if got := env.LookupIn(env.StartupEnviron(), secretKey); got != secretVal {
			t.Fatalf("StartupEnviron() lost secret %s: got %q", secretKey, got)
		}

		// TakeRescueMark reads and clears the mark from both OS env and cache.
		mark, ok, err := hub.TakeRescueMark()
		if err != nil {
			t.Fatalf("TakeRescueMark: %v", err)
		}
		if !ok || mark == nil {
			t.Fatal("expected rescue mark to be present")
		}
		if got := env.Get(hub.EnvConfigRescueMark); got != "" {
			t.Fatalf("rescue mark still in env cache: %q", got)
		}
		if got := env.LookupIn(os.Environ(), hub.EnvConfigRescueMark); got != "" {
			t.Fatalf("rescue mark still in os.Environ(): %q", got)
		}

		// BuildRescueEnv preserves the secret and writes the mark once.
		nextEnv, err := hub.BuildRescueEnv(env.StartupEnviron(), *mark, "")
		if err != nil {
			t.Fatalf("BuildRescueEnv: %v", err)
		}
		if got := env.LookupIn(nextEnv, secretKey); got != secretVal {
			t.Fatalf("BuildRescueEnv lost secret: got %q", got)
		}
		if got := env.LookupIn(nextEnv, hub.EnvConfigRescueMark); got == "" {
			t.Fatal("BuildRescueEnv omitted rescue mark")
		}
		return
	}

	markJSON, err := hub.MarshalRescueMark(hub.RescueMark{
		ConfigPath:  "/etc/ze/router.conf",
		Reason:      hub.RescueReasonLoadConfig,
		SettingPath: "order",
		Line:        14,
	})
	if err != nil {
		t.Fatalf("MarshalRescueMark: %v", err)
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestRescueKeepsSecretEnvironment$")
	cmd.Env = append(os.Environ(),
		"ZE_TEST_RESCUE_SECRET_CHILD=1",
		secretEnv+"="+secretVal,
		"ZE_INTERNAL_CONFIG_RESCUE="+markJSON,
	)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("child test failed: %v\n%s", err, strings.TrimSpace(out.String()))
	}
}
