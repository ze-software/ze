//go:build ze_core

package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
)

const (
	testDropUserSSHD   = "sshd"
	testDropConfigPath = "/etc/ze/running.conf"
	testDropStoreDir   = "/etc/ze"
)

func clearDropEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"ze.user", "ZE_USER", "ze_user", "ze.group", "ZE_GROUP", "ze_group"} {
		t.Setenv(key, "")
	}
	env.ResetCache()
	t.Cleanup(env.ResetCache)
}

// TestEarlyDropUserFromConfig verifies earlyDropConfigFromBytes reads
// environment { daemon { user ...; } } via FirstPass without calling env.Set,
// lets OS ze.user override config, pairs OS ze.group, returns empty when
// omitted, and falls through cleanly on malformed config.
//
// VALIDATES: spec-ze-user-store-ownership-and-drop-order AC-1, AC-4, hub-architecture step-5 invariant.
// PREVENTS: opening database/ as root before dropping to daemon.user or leaking
// unvalidated config environment values into env before PublishEnvironment.
func TestEarlyDropUserFromConfig(t *testing.T) {
	const cfgWithUser = "environment {\n\tdaemon {\n\t\tuser \"" + testDropUserSSHD + "\";\n\t}\n}\n"

	t.Run("config daemon user with OS env unset does not mutate env", func(t *testing.T) {
		clearDropEnv(t)

		got := earlyDropConfigFromBytes([]byte(cfgWithUser), testDropConfigPath)
		want := privilege.DropConfig{User: testDropUserSSHD}
		if got != want {
			t.Fatalf("earlyDropConfigFromBytes = %+v, want %+v", got, want)
		}
		if envUser := env.Get("ze.user"); envUser != "" {
			t.Fatalf("env.Get(ze.user) = %q, want empty (must not call env.Set before PublishEnvironment)", envUser)
		}
	})

	t.Run("config daemon user carries OS ze.group without mutating env", func(t *testing.T) {
		clearDropEnv(t)
		t.Setenv("ze.group", "staff")
		env.ResetCache()

		got := earlyDropConfigFromBytes([]byte(cfgWithUser), testDropConfigPath)
		want := privilege.DropConfig{User: testDropUserSSHD, Group: "staff"}
		if got != want {
			t.Fatalf("earlyDropConfigFromBytes = %+v, want %+v", got, want)
		}
		if envUser := env.Get("ze.user"); envUser != "" {
			t.Fatalf("env.Get(ze.user) = %q, want empty", envUser)
		}
	})

	t.Run("OS ze.user overrides config daemon user and carries ze.group", func(t *testing.T) {
		clearDropEnv(t)
		t.Setenv("ze.user", "ze")
		t.Setenv("ze.group", "zegrp")
		env.ResetCache()

		got := earlyDropConfigFromBytes([]byte(cfgWithUser), testDropConfigPath)
		want := privilege.DropConfig{User: "ze", Group: "zegrp"}
		if got != want {
			t.Fatalf("earlyDropConfigFromBytes = %+v, want %+v", got, want)
		}
	})

	t.Run("omitted daemon user returns empty User", func(t *testing.T) {
		clearDropEnv(t)

		cfgNoUser := "environment {\n\tdaemon {\n\t\tpid \"/run/ze/ze.pid\";\n\t}\n}\n"
		got := earlyDropConfigFromBytes([]byte(cfgNoUser), testDropConfigPath)
		if got.User != "" {
			t.Fatalf("earlyDropConfigFromBytes.User = %q, want empty", got.User)
		}
	})

	t.Run("malformed config falls through cleanly with empty User", func(t *testing.T) {
		clearDropEnv(t)

		malformed := "environment { daemon { user \"" + testDropUserSSHD + "\""
		got := earlyDropConfigFromBytes([]byte(malformed), testDropConfigPath)
		if got.User != "" {
			t.Fatalf("earlyDropConfigFromBytes.User = %q, want empty", got.User)
		}
		if envUser := env.Get("ze.user"); envUser != "" {
			t.Fatalf("env.Get(ze.user) = %q, want empty", envUser)
		}
	})
}

// TestSkipCrashlogInitForRootStart verifies crashlog.Init deferral applies only
// to root `ze start` invocations and leaves non-root and non-start commands
// untouched.
//
// VALIDATES: spec-ze-user-store-ownership-and-drop-order AC-1, AC-4.
// PREVENTS: dispatchMain creating <crashDir>/.pending as 0700 root:root before
// cmdStart drops privileges, or disabling crashlog for non-start commands.
func TestSkipCrashlogInitForRootStart(t *testing.T) {
	tests := []struct {
		name   string
		binary string
		args   []string
		uid    int
		want   bool
	}{
		{
			name:   "root ze start bare",
			binary: "ze",
			args:   []string{"start"},
			uid:    0,
			want:   true,
		},
		{
			name:   "root ze start explicit file",
			binary: "ze",
			args:   []string{"start", "foo.conf"},
			uid:    0,
			want:   true,
		},
		{
			name:   "root ze global web flag before start",
			binary: "ze",
			args:   []string{"--web", "3443", "start"},
			uid:    0,
			want:   true,
		},
		{
			name:   "root ze start web-only",
			binary: "ze",
			args:   []string{"start", "--web-only"},
			uid:    0,
			want:   true,
		},
		{
			name:   "non-root ze start",
			binary: "ze",
			args:   []string{"start"},
			uid:    1000,
			want:   false,
		},
		{
			name:   "non-root ze start explicit file",
			binary: "ze",
			args:   []string{"start", "foo.conf"},
			uid:    1000,
			want:   false,
		},
		{
			name:   "root ze cli",
			binary: "ze",
			args:   []string{"cli"},
			uid:    0,
			want:   false,
		},
		{
			name:   "root ze config validate",
			binary: "ze",
			args:   []string{"config", "validate"},
			uid:    0,
			want:   false,
		},
		{
			name:   "root le spec status",
			binary: "le",
			args:   []string{"spec", "status"},
			uid:    0,
			want:   false,
		},
		{
			name:   "root le start",
			binary: "le",
			args:   []string{"start"},
			uid:    0,
			want:   false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := shouldDeferCrashlogForRootStart(tc.binary, tc.args, tc.uid)
			if got != tc.want {
				t.Fatalf("shouldDeferCrashlogForRootStart(%q, %v, %d) = %v, want %v",
					tc.binary, tc.args, tc.uid, got, tc.want)
			}
		})
	}
}

// TestBareStartRootPermissionHint verifies root bare `ze start` wraps
// storage.ErrPermissions into an *opererr.Error guiding the operator to set
// ZE_USER or run as the store owner, while leaving non-root and other errors
// untouched.
//
// VALIDATES: spec-ze-user-store-ownership-and-drop-order AC-3.
// PREVENTS: opaque root bare-start permission failures against a ze.user-owned
// store without telling the operator how to start under that user.
func TestBareStartRootPermissionHint(t *testing.T) {
	permErr := fmt.Errorf("%w: %s/database owner 999, caller 0", storage.ErrPermissions, testDropStoreDir)

	t.Run("root with ErrPermissions returns opererr naming ZE_USER and owner", func(t *testing.T) {
		got := bareStartStorePermissionError(0, testDropStoreDir, permErr)
		if got == nil {
			t.Fatal("bareStartStorePermissionError returned nil, want error")
		}
		if !errors.Is(got, storage.ErrPermissions) {
			t.Fatalf("returned error %q does not wrap storage.ErrPermissions", got)
		}
		opErr, ok := errors.AsType[*opererr.Error](got)
		if !ok {
			t.Fatalf("returned error %T is not *opererr.Error: %v", got, got)
		}
		rendered := opErr.Error()
		if !strings.Contains(rendered, "ZE_USER") {
			t.Errorf("error %q does not mention ZE_USER", rendered)
		}
		if !strings.Contains(strings.ToLower(rendered), "owner") {
			t.Errorf("error %q does not mention running as the store owner", rendered)
		}
		if !strings.Contains(rendered, testDropStoreDir) {
			t.Errorf("error %q does not name store directory %q", rendered, testDropStoreDir)
		}
	})

	t.Run("non-root returns error unchanged", func(t *testing.T) {
		got := bareStartStorePermissionError(1000, testDropStoreDir, permErr)
		if !errors.Is(got, permErr) {
			t.Fatalf("got %v, want original error %v", got, permErr)
		}
		if _, ok := errors.AsType[*opererr.Error](got); ok {
			t.Fatalf("non-root unexpectedly wrapped error in *opererr.Error: %v", got)
		}
	})

	t.Run("root with non-permission error returns error unchanged", func(t *testing.T) {
		otherErr := storage.ErrNoStore
		got := bareStartStorePermissionError(0, testDropStoreDir, otherErr)
		if !errors.Is(got, otherErr) {
			t.Fatalf("got %v, want %v", got, otherErr)
		}
		if _, ok := errors.AsType[*opererr.Error](got); ok {
			t.Fatalf("non-permission error unexpectedly wrapped in *opererr.Error: %v", got)
		}
	})

	t.Run("nil error returns nil", func(t *testing.T) {
		if got := bareStartStorePermissionError(0, testDropStoreDir, nil); got != nil {
			t.Fatalf("got %v, want nil", got)
		}
	})
}
