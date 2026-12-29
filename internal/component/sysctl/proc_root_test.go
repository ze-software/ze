//go:build linux && zetest

// Design: docs/architecture/core-design.md -- zetest sysctl root override tests
// Related: proc_root_zetest.go -- ZE_TEST_SYSCTL_ROOT registration

package sysctl

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
)

func TestProcSysRootOverrideInZetest(t *testing.T) {
	// VALIDATES: ZE_TEST_SYSCTL_ROOT redirects Linux sysctl Read and Write to a temp root.
	// PREVENTS: unprivileged VPP stub tests writing real /proc/sys/net/core/rmem_max.
	root := t.TempDir()
	keyDir := filepath.Join(root, "net", "core")
	if err := os.MkdirAll(keyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	rmemFile := filepath.Join(keyDir, "rmem_max")
	if err := os.WriteFile(rmemFile, []byte("212992\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(env.ResetCache)
	t.Setenv("ZE_TEST_SYSCTL_ROOT", root)
	env.ResetCache()

	got, err := Read("net.core.rmem_max")
	if err != nil {
		t.Fatalf("Read(net.core.rmem_max): %v", err)
	}
	if got != "212992" {
		t.Errorf("Read = %q, want %q", got, "212992")
	}

	b := newBackend()
	if err := b.write("net.core.rmem_max", "67108864"); err != nil {
		t.Fatalf("write(net.core.rmem_max): %v", err)
	}
	data, err := os.ReadFile(rmemFile) //nolint:gosec // test scratch file
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "67108864" {
		t.Errorf("file content = %q, want %q", string(data), "67108864")
	}
}
