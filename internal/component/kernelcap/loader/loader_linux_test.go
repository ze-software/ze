//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- vendor-kernel module loader

package loader

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/kernelrelease"
)

// VALIDATES: Phase 1 Linux kernel identity classification through
// kernelcap.ProcPath: "-ze" yields PreconditionZeKernel, vendor release yields
// IdentityVendor, and empty or missing osrelease yields
// PreconditionIdentityUnknown (never IdentityVendor).
// PREVENTS: an unreadable or empty /proc/sys/kernel/osrelease being mistaken
// for a vendor kernel.
func TestLoadForStartClassifiesProcOSRelease(t *testing.T) {
	t.Cleanup(kernelcap.ResetStartLoadRecordForTest)
	t.Cleanup(env.ResetCache)

	writeOSRelease := func(t *testing.T, content string) string {
		t.Helper()
		root := t.TempDir()
		dir := filepath.Join(root, "sys", "kernel")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "osrelease"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return root
	}

	cases := []struct {
		name         string
		root         func(t *testing.T) string
		wantIdentity kernelrelease.Identity
		wantPrecond  kernelcap.LoadPrecondition
	}{
		{
			name:         "ze kernel",
			root:         func(t *testing.T) string { return writeOSRelease(t, "7.3.0-ze\n") },
			wantIdentity: kernelrelease.IdentityZe,
			wantPrecond:  kernelcap.PreconditionZeKernel,
		},
		{
			name:         "vendor kernel",
			root:         func(t *testing.T) string { return writeOSRelease(t, "6.12.48+deb13-amd64\n") },
			wantIdentity: kernelrelease.IdentityVendor,
			wantPrecond:  kernelcap.PreconditionOK,
		},
		{
			name:         "empty osrelease",
			root:         func(t *testing.T) string { return writeOSRelease(t, "  \n") },
			wantIdentity: kernelrelease.IdentityUnknown,
			wantPrecond:  kernelcap.PreconditionIdentityUnknown,
		},
		{
			name:         "missing osrelease",
			root:         func(t *testing.T) string { return t.TempDir() },
			wantIdentity: kernelrelease.IdentityUnknown,
			wantPrecond:  kernelcap.PreconditionIdentityUnknown,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ZE_TEST_DOCTOR_PROCFS_ROOT", tc.root(t))
			env.ResetCache()
			rec := LoadForStart(config.NewTree())
			if rec.KernelIdentity != tc.wantIdentity {
				t.Errorf("KernelIdentity = %v, want %v", rec.KernelIdentity, tc.wantIdentity)
			}
			if rec.Precondition != tc.wantPrecond {
				t.Errorf("Precondition = %v, want %v", rec.Precondition, tc.wantPrecond)
			}
		})
	}
}
