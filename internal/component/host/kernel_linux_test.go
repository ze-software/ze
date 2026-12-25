//go:build linux

package host

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/redact"
)

// VALIDATES: AC-9 — `show host | kernel` returns release, version,
// cmdline, microcode-revision, boot-time.
func TestDetectKernel_Basics(t *testing.T) {
	d := &Detector{Root: "testdata/n100-4x-igc"}
	k, err := d.DetectKernel()
	if err != nil {
		t.Fatalf("DetectKernel: %v", err)
	}
	if k.Release != "6.8.0-110-generic" {
		t.Errorf("Release = %q, want 6.8.0-110-generic", k.Release)
	}
	if k.Cmdline == "" {
		t.Error("Cmdline empty")
	}
	if k.MicrocodeRevision != "0x1c" {
		t.Errorf("MicrocodeRevision = %q, want 0x1c", k.MicrocodeRevision)
	}
	if k.BootTimeUnix != 1744300000 {
		t.Errorf("BootTimeUnix = %d, want 1744300000", k.BootTimeUnix)
	}
	if k.BootTime == "" {
		t.Error("BootTime empty (should be RFC3339)")
	}
}

// VALIDATES: AC-9 arch-flags — security-relevant flags are extracted
// from /proc/cpuinfo's flags list and sorted.
func TestDetectKernel_ArchFlags(t *testing.T) {
	d := &Detector{Root: "testdata/n100-4x-igc"}
	k, err := d.DetectKernel()
	if err != nil {
		t.Fatalf("DetectKernel: %v", err)
	}
	// Fixture cpuinfo flags include: smep smap ibt user_shstk ibrs
	for _, want := range []string{"smep", "smap", "ibt", "user_shstk", "ibrs"} {
		if !slices.Contains(k.ArchFlags, want) {
			t.Errorf("ArchFlags missing %q; got %v", want, k.ArchFlags)
		}
	}
	// Non-security flags (e.g. fpu, sse) must NOT leak through the filter.
	for _, banned := range []string{"fpu", "sse", "sse2", "aes", "avx"} {
		if slices.Contains(k.ArchFlags, banned) {
			t.Errorf("ArchFlags leaked %q (should be filtered)", banned)
		}
	}
}

// VALIDATES: host section — hostname (OS), uptime (/proc/uptime first field).
func TestDetectHost_Uptime(t *testing.T) {
	d := &Detector{Root: "testdata/n100-4x-igc"}
	h, err := d.DetectHost()
	if err != nil {
		t.Fatalf("DetectHost: %v", err)
	}
	// /proc/uptime fixture: "3600.42 14400.18" → 3600 seconds.
	if got, want := h.UptimeSeconds, uint64(3600); got != want {
		t.Errorf("UptimeSeconds = %d, want %d", got, want)
	}
	if h.Hostname == "" {
		t.Error("Hostname empty (os.Hostname should succeed)")
	}
}

// VALIDATES: parseInt64 accepts plain digits and rejects anything else.
func TestParseInt64(t *testing.T) {
	cases := []struct {
		in   string
		want int64
		bad  bool
	}{
		{"123", 123, false},
		{"0", 0, false},
		{"1744300000", 1744300000, false},
		{"abc", 0, true},
		{"12a", 0, true},
		{"", 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			v, bad := parseInt64(tc.in)
			if bad != tc.bad {
				t.Fatalf("bad = %v, want %v", bad, tc.bad)
			}
			if !bad && v != tc.want {
				t.Errorf("v = %d, want %d", v, tc.want)
			}
		})
	}
}

// VALIDATES: AC-5 of spec-show-system-kernel — DetectKernel (backing
// `show host | kernel`) passes /proc/cmdline through redact.KernelCmdline so
// sensitive boot parameters never leak while normal boot parameters survive.
// PREVENTS: credentials in /proc/cmdline reaching `show host | kernel`.
func TestDetectKernelRedactsCmdlineSecrets(t *testing.T) {
	root := t.TempDir()
	procDir := filepath.Join(root, "proc")
	if err := os.MkdirAll(filepath.Join(procDir, "sys", "kernel"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(procDir, "sys", "kernel", "osrelease"), []byte("7.4.0-ze\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rawCmdline := "BOOT_IMAGE=/boot/vmlinuz-7.4.0-ze root=PARTUUID=12345678-02 console=ttyS0,115200n8 " +
		"password=hunter2 systemd.credential=root.pw:s3cr3t " +
		"inst.ks=https://admin:topsecret@10.0.0.5/ks.cfg panic=10 oops=panic ro quiet\n"
	if err := os.WriteFile(filepath.Join(procDir, "cmdline"), []byte(rawCmdline), 0o644); err != nil {
		t.Fatal(err)
	}

	d := &Detector{Root: root}
	k, err := d.DetectKernel()
	if err != nil {
		t.Fatalf("DetectKernel: %v", err)
	}

	for _, secret := range []string{"hunter2", "s3cr3t", "admin", "topsecret"} {
		if strings.Contains(k.Cmdline, secret) {
			t.Errorf("Cmdline leaked secret %q: %q", secret, k.Cmdline)
		}
	}
	for _, want := range []string{
		"BOOT_IMAGE=/boot/vmlinuz-7.4.0-ze",
		"root=PARTUUID=12345678-02",
		"console=ttyS0,115200n8",
		"password=" + redact.Placeholder,
		"systemd.credential=" + redact.Placeholder,
		"inst.ks=https://" + redact.Placeholder + "@10.0.0.5/ks.cfg",
		"panic=10",
		"oops=panic",
	} {
		if !strings.Contains(k.Cmdline, want) {
			t.Errorf("Cmdline missing %q; got %q", want, k.Cmdline)
		}
	}
}
