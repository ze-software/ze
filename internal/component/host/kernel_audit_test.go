// Design: docs/architecture/host/inventory.md -- cross-platform unit and boundary tests for KernelAudit
// Related: kernel_audit.go -- KernelAudit schema, parsers, manifest reader, and verifier
// Related: show_system_kernel.go -- EvaluateShowSystemKernel view and get evaluator

package host

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
)

type stubKernelAuditDetector struct {
	audit  *KernelAudit
	err    error
	probed int
}

func (s *stubKernelAuditDetector) DetectKernelAudit() (*KernelAudit, error) {
	s.probed++
	return s.audit, s.err
}

func buildELFNote(name string, noteType uint32, desc []byte) []byte {
	var buf bytes.Buffer
	var hdr [elfNoteHeaderBytes]byte
	binary.LittleEndian.PutUint32(hdr[0:4], uint32(len(name)))
	binary.LittleEndian.PutUint32(hdr[4:8], uint32(len(desc)))
	binary.LittleEndian.PutUint32(hdr[8:12], noteType)
	buf.Write(hdr[:])
	buf.WriteString(name)
	for buf.Len()%4 != 0 {
		buf.WriteByte(0)
	}
	buf.Write(desc)
	for buf.Len()%4 != 0 {
		buf.WriteByte(0)
	}
	return buf.Bytes()
}

func gzipBytes(t *testing.T, plain []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write(plain); err != nil {
		t.Fatalf("gzip write: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return buf.Bytes()
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func mustWriteFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func findKernelCheck(t *testing.T, checks []KernelCheck, name string) KernelCheck {
	t.Helper()
	for _, c := range checks {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("check %q not found in %+v", name, checks)
	return KernelCheck{}
}

func hasUnavailableItem(items []KernelUnavailable, item string) bool {
	for _, u := range items {
		if u.Item == item {
			return true
		}
	}
	return false
}

// VALIDATES: spec-show-system-kernel AC-3, AC-15, and numeric boundary tests
// for `/sys/kernel/notes` (0, 65536 valid, 65537 invalid) across amd64 and
// arm64 little-endian ELF note layouts.
// PREVENTS: panics on truncated/overflowed ELF notes, dropped 4-byte padding,
// or unbounded memory reads on oversized `/sys/kernel/notes`.
func TestParseELFBuildID_AMD64AndARM64(t *testing.T) {
	amd64ID := []byte{
		0xde, 0xad, 0xbe, 0xef, 0x01, 0x23, 0x45, 0x67, 0x89, 0xab,
		0xcd, 0xef, 0x10, 0x20, 0x30, 0x40, 0x50, 0x60, 0x70, 0x80,
	}
	arm64ID := []byte{
		0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff, 0x11, 0x22, 0x33, 0x44,
		0x55, 0x66, 0x77, 0x88, 0x99, 0x00, 0xab, 0xcd, 0xef, 0x01,
	}

	t.Run("amd64 note preceded by Linux vendor note", func(t *testing.T) {
		var notes []byte
		notes = append(notes, buildELFNote("Linux\x00", 0, []byte{0x00, 0x04, 0x07, 0x00})...)
		notes = append(notes, buildELFNote("GNU\x00", elfNoteTypeGNUBuildID, amd64ID)...)
		got, err := parseELFBuildID(notes)
		if err != nil {
			t.Fatalf("parseELFBuildID(amd64): %v", err)
		}
		want := hex.EncodeToString(amd64ID)
		if got != want {
			t.Errorf("build-id = %q, want %q", got, want)
		}
	})

	t.Run("arm64 note with unaligned preceding note name", func(t *testing.T) {
		var notes []byte
		// 7-byte name requires 1 byte of 4-byte alignment padding before desc.
		notes = append(notes, buildELFNote("XenArm\x00", 1, []byte{0x01, 0x02, 0x03})...)
		notes = append(notes, buildELFNote("GNU\x00", elfNoteTypeGNUBuildID, arm64ID)...)
		got, err := parseELFBuildID(notes)
		if err != nil {
			t.Fatalf("parseELFBuildID(arm64): %v", err)
		}
		want := hex.EncodeToString(arm64ID)
		if got != want {
			t.Errorf("build-id = %q, want %q", got, want)
		}
	})

	t.Run("boundary 0 bytes invalid", func(t *testing.T) {
		if _, err := parseELFBuildID(nil); err == nil {
			t.Fatal("parseELFBuildID(nil) = nil error, want error")
		}
		if _, err := parseELFBuildID([]byte{}); err == nil {
			t.Fatal("parseELFBuildID(empty) = nil error, want error")
		}
	})

	t.Run("boundary 65536 bytes valid and 65537 bytes invalid", func(t *testing.T) {
		gnuNote := buildELFNote("GNU\x00", elfNoteTypeGNUBuildID, amd64ID)
		// Construct a preceding Linux note whose total length fills exact 65536 - len(gnuNote).
		// Header (12) + padded "Linux\x00" (8) = 20 bytes overhead.
		padDescLen := maxKernelNotesBytes - len(gnuNote) - 20
		padNote := buildELFNote("Linux\x00", 0, make([]byte, padDescLen))
		exactMax := make([]byte, 0, len(padNote)+len(gnuNote))
		exactMax = append(exactMax, padNote...)
		exactMax = append(exactMax, gnuNote...)
		if len(exactMax) != maxKernelNotesBytes {
			t.Fatalf("test fixture size = %d, want %d", len(exactMax), maxKernelNotesBytes)
		}

		got, err := parseELFBuildID(exactMax)
		if err != nil {
			t.Fatalf("parseELFBuildID(65536 bytes): %v", err)
		}
		if got != hex.EncodeToString(amd64ID) {
			t.Errorf("build-id = %q, want %q", got, hex.EncodeToString(amd64ID))
		}

		oversized := append(slices.Clone(exactMax), 0x00)
		if len(oversized) != maxKernelNotesBytes+1 {
			t.Fatalf("oversized size = %d, want %d", len(oversized), maxKernelNotesBytes+1)
		}
		if _, err := parseELFBuildID(oversized); err == nil {
			t.Fatal("parseELFBuildID(65537 bytes) = nil error, want error")
		}
	})

	t.Run("truncated and missing GNU build-id rejected cleanly", func(t *testing.T) {
		badInputs := []struct {
			name string
			raw  []byte
		}{
			{"short header", []byte{0x04, 0x00, 0x00, 0x00, 0x14}},
			{"overflow namesz", []byte{0xff, 0xff, 0xff, 0xff, 0x04, 0x00, 0x00, 0x00, 0x03, 0x00, 0x00, 0x00}},
			{"truncated desc", buildELFNote("GNU\x00", elfNoteTypeGNUBuildID, amd64ID)[:20]},
			{"missing GNU note", buildELFNote("Linux\x00", 0, []byte{0x01, 0x02, 0x03, 0x04})},
			{"empty GNU desc", buildELFNote("GNU\x00", elfNoteTypeGNUBuildID, nil)},
		}
		for _, tc := range badInputs {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := parseELFBuildID(tc.raw); err == nil {
					t.Errorf("parseELFBuildID(%s) = nil error, want error", tc.name)
				}
			})
		}
	})
}

// VALIDATES: spec-show-system-kernel AC-1 and AC-15 -- parseProcVersion
// extracts compiler (including nested GCC and Clang parentheses) and build-date
// from real amd64 and arm64 `/proc/version` banners.
// PREVENTS: broken compiler truncation on nested parens or silent timezone
// corruption on unparseable/non-UTC dates.
func TestParseProcVersion_AMD64AndARM64(t *testing.T) {
	cases := []struct {
		name         string
		banner       string
		wantCompiler string
		wantDate     string
	}{
		{
			name:         "amd64 Ze GCC nested parens",
			banner:       "Linux version 7.4.0-ze (root@builder) (gcc (Debian 14.2.0-19) 14.2.0, GNU ld (GNU Binutils for Debian) 2.44) #1 SMP PREEMPT_DYNAMIC Wed Dec 24 08:15:30 UTC 2026",
			wantCompiler: "gcc (Debian 14.2.0-19) 14.2.0, GNU ld (GNU Binutils for Debian) 2.44",
			wantDate:     "2026-12-24T08:15:30Z",
		},
		{
			name:         "arm64 Ze aarch64 GCC nested parens",
			banner:       "Linux version 7.4.0-ze (root@builder) (aarch64-linux-gnu-gcc (Debian 14.2.0-19) 14.2.0, GNU ld (GNU Binutils for Debian) 2.44) #1 SMP PREEMPT Thu Dec 25 10:20:00 UTC 2026",
			wantCompiler: "aarch64-linux-gnu-gcc (Debian 14.2.0-19) 14.2.0, GNU ld (GNU Binutils for Debian) 2.44",
			wantDate:     "2026-12-25T10:20:00Z",
		},
		{
			name:         "arm64 Clang nested parens single-digit day",
			banner:       "Linux version 6.12.0-arm64 (builder@arm64-host) (Debian clang version 19.1.7 (3), Debian LLD 19.1.7) #1 SMP PREEMPT Mon Jan  5 09:05:00 UTC 2026",
			wantCompiler: "Debian clang version 19.1.7 (3), Debian LLD 19.1.7",
			wantDate:     "2026-01-05T09:05:00Z",
		},
		{
			name:         "amd64 Ubuntu GCC numeric offset",
			banner:       "Linux version 6.8.0-110-generic (buildd@lcy02-amd64-045) (x86_64-linux-gnu-gcc-13 (Ubuntu 13.3.0-6ubuntu2~24.04) 13.3.0, GNU ld (GNU Binutils for Ubuntu) 2.42) #110-Ubuntu SMP PREEMPT_DYNAMIC Thu, 10 Apr 2026 14:30:00 +0200",
			wantCompiler: "x86_64-linux-gnu-gcc-13 (Ubuntu 13.3.0-6ubuntu2~24.04) 13.3.0, GNU ld (GNU Binutils for Ubuntu) 2.42",
			wantDate:     "2026-04-10T12:30:00Z",
		},
		{
			name:         "unparseable build date kept verbatim",
			banner:       "Linux version 7.4.0-custom (dev@box) (gcc 14.2.0) #1 SMP Wed Custom 99 00:00:00 FOO 2026",
			wantCompiler: "gcc 14.2.0",
			wantDate:     "Wed Custom 99 00:00:00 FOO 2026",
		},
		{
			name:         "empty banner",
			banner:       "",
			wantCompiler: "",
			wantDate:     "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotCompiler, gotDate := parseProcVersion(tc.banner)
			if gotCompiler != tc.wantCompiler {
				t.Errorf("compiler = %q, want %q", gotCompiler, tc.wantCompiler)
			}
			if gotDate != tc.wantDate {
				t.Errorf("buildDate = %q, want %q", gotDate, tc.wantDate)
			}
		})
	}
}

// VALIDATES: spec-show-system-kernel AC-4 -- vulnerability mitigations are
// enumerated dynamically from `/sys/devices/system/cpu/vulnerabilities/*`
// (including arbitrary newly added vulnerability filenames), statuses normalize
// cleanly, and verbatim kernel detail strings are preserved.
// PREVENTS: hardcoded vulnerability allowlists dropping future kernel entries
// or losing verbatim sysfs mitigation text.
func TestDetectKernelAuditMitigationsDynamic(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "proc", "sys", "kernel", "osrelease"), []byte("7.4.0-ze\n"))
	mustWriteFile(t, filepath.Join(root, "proc", "version"), []byte("Linux version 7.4.0-ze (root@b) (gcc 14.2.0) #1 SMP Wed Dec 24 08:15:30 UTC 2026\n"))
	mustWriteFile(t, filepath.Join(root, "proc", "cmdline"), []byte("console=ttyS0\n"))
	mustWriteFile(t, filepath.Join(root, "proc", "sys", "kernel", "tainted"), []byte("0\n"))

	vulnDir := filepath.Join(root, "sys", "devices", "system", "cpu", "vulnerabilities")
	entries := map[string]struct {
		raw        string
		wantStatus string
	}{
		"meltdown":              {"Not affected", KernelMitigationNotAffected},
		"spectre_v2":            {"Mitigation: Enhanced / Automatic IBRS; IBPB: conditional; RSB filling", KernelMitigationMitigated}, //nolint:misspell // Linux sysfs vulnerability filename
		"itlb_multihit":         {"KVM: Mitigation: VMX disabled", KernelMitigationMitigated},
		"mds":                   {"Vulnerable: Clear CPU buffers attempted, no microcode; SMT vulnerable", KernelMitigationVulnerable},
		"new_future_vuln_2099":  {"Vulnerable: Synthetic future speculation issue", KernelMitigationVulnerable},
		"novel_kernel_text_ext": {"Unrecognized future kernel phrasing", KernelMitigationUnknown},
	}
	for name, e := range entries {
		mustWriteFile(t, filepath.Join(vulnDir, name), []byte(e.raw+"\n"))
	}

	audit, err := detectKernelAuditFromRoot(root, kernelArchAMD64, kernelMachineX8664, PlatformPlainLinux)
	if err != nil {
		t.Fatalf("DetectKernelAuditFromRoot: %v", err)
	}
	if len(audit.Runtime.Mitigations) != len(entries) {
		t.Fatalf("len(Mitigations) = %d, want %d (%+v)", len(audit.Runtime.Mitigations), len(entries), audit.Runtime.Mitigations)
	}

	byName := make(map[string]KernelMitigation, len(audit.Runtime.Mitigations))
	var names []string
	for _, m := range audit.Runtime.Mitigations {
		byName[m.Name] = m
		names = append(names, m.Name)
	}
	if !slices.IsSorted(names) {
		t.Errorf("Mitigations not sorted by filename: %v", names)
	}

	for name, want := range entries {
		got, ok := byName[name]
		if !ok {
			t.Errorf("missing mitigation %q", name)
			continue
		}
		if got.Status != want.wantStatus {
			t.Errorf("mitigation %q status = %q, want %q", name, got.Status, want.wantStatus)
		}
		if got.Detail != want.raw {
			t.Errorf("mitigation %q detail = %q, want verbatim %q", name, got.Detail, want.raw)
		}
	}
}

// VALIDATES: spec-show-system-kernel AC-3, AC-12, Risks R-4/R-5, and numeric
// boundary tests for `/proc/config.gz` (0, 4194304 valid, 4194305 invalid),
// `/sys/kernel/notes`, and `/proc/sys/kernel/tainted` (0 valid, max uint64
// valid, negative/non-numeric/overflow invalid).
// PREVENTS: silent zero defaults when backing kernel files are missing,
// corrupt, or oversized.
func TestDetectKernelAuditMissingConfigAndNotes(t *testing.T) {
	t.Run("missing config.gz and notes populate unavailable", func(t *testing.T) {
		root := t.TempDir()
		mustWriteFile(t, filepath.Join(root, "proc", "sys", "kernel", "osrelease"), []byte("6.8.0-110-generic\n"))
		mustWriteFile(t, filepath.Join(root, "proc", "version"), []byte("Linux version 6.8.0-110-generic (a@b) (gcc 13) #1 SMP Thu Apr 10 12:00:00 UTC 2026\n"))
		mustWriteFile(t, filepath.Join(root, "proc", "cmdline"), []byte("root=/dev/sda1\n"))
		mustWriteFile(t, filepath.Join(root, "proc", "sys", "kernel", "tainted"), []byte("0\n"))

		audit, err := detectKernelAuditFromRoot(root, kernelArchAMD64, kernelMachineX8664, PlatformSystemd)
		if err != nil {
			t.Fatalf("DetectKernelAuditFromRoot: %v", err)
		}
		if audit.Runtime.BuildID != "" {
			t.Errorf("BuildID = %q, want empty", audit.Runtime.BuildID)
		}
		if audit.Runtime.ConfigSHA256 != "" {
			t.Errorf("ConfigSHA256 = %q, want empty", audit.Runtime.ConfigSHA256)
		}
		if !hasUnavailableItem(audit.Unavailable, itemRuntimeBuildID) {
			t.Errorf("Unavailable missing %q: %+v", itemRuntimeBuildID, audit.Unavailable)
		}
		if !hasUnavailableItem(audit.Unavailable, itemRuntimeConfigSHA256) {
			t.Errorf("Unavailable missing %q: %+v", itemRuntimeConfigSHA256, audit.Unavailable)
		}
		if audit.Runtime.Tainted == nil || *audit.Runtime.Tainted != 0 {
			t.Errorf("Tainted = %v, want pointer to 0", audit.Runtime.Tainted)
		}
	})

	t.Run("config.gz boundaries: corrupt, 0 bytes, 4194304 valid, 4194305 invalid", func(t *testing.T) {
		cases := []struct {
			name      string
			gzContent []byte
			wantValid bool
			wantSHA   string
		}{
			{"corrupt gzip", []byte("not-gzip-data"), false, ""},
			{"empty 0 bytes decompressed", gzipBytes(t, nil), false, ""},
			{
				name:      "exact 4 MiB valid",
				gzContent: gzipBytes(t, bytes.Repeat([]byte("A"), maxKernelConfigBytes)),
				wantValid: true,
				wantSHA:   sha256Hex(bytes.Repeat([]byte("A"), maxKernelConfigBytes)),
			},
			{
				name:      "oversized 4 MiB + 1 invalid",
				gzContent: gzipBytes(t, bytes.Repeat([]byte("A"), maxKernelConfigBytes+1)),
				wantValid: false,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				root := t.TempDir()
				mustWriteFile(t, filepath.Join(root, "proc", "sys", "kernel", "osrelease"), []byte("7.4.0-ze\n"))
				mustWriteFile(t, filepath.Join(root, "proc", "version"), []byte("Linux version 7.4.0-ze (a@b) (gcc 14) #1 SMP Wed Dec 24 08:15:30 UTC 2026\n"))
				mustWriteFile(t, filepath.Join(root, "proc", "cmdline"), []byte("quiet\n"))
				mustWriteFile(t, filepath.Join(root, "proc", "sys", "kernel", "tainted"), []byte("0\n"))
				mustWriteFile(t, filepath.Join(root, "proc", "config.gz"), tc.gzContent)

				audit, err := detectKernelAuditFromRoot(root, kernelArchAMD64, kernelMachineX8664, PlatformPlainLinux)
				if err != nil {
					t.Fatalf("DetectKernelAuditFromRoot: %v", err)
				}
				if tc.wantValid {
					if audit.Runtime.ConfigSHA256 != tc.wantSHA {
						t.Errorf("ConfigSHA256 = %q, want %q", audit.Runtime.ConfigSHA256, tc.wantSHA)
					}
					if hasUnavailableItem(audit.Unavailable, itemRuntimeConfigSHA256) {
						t.Errorf("unexpected unavailable entry for %q", itemRuntimeConfigSHA256)
					}
				} else {
					if audit.Runtime.ConfigSHA256 != "" {
						t.Errorf("ConfigSHA256 = %q, want empty on invalid input", audit.Runtime.ConfigSHA256)
					}
					if !hasUnavailableItem(audit.Unavailable, itemRuntimeConfigSHA256) {
						t.Errorf("missing unavailable entry for %q", itemRuntimeConfigSHA256)
					}
				}
			})
		}
	})

	t.Run("tainted boundaries: 0 and MaxUint64 valid; negative, non-numeric, overflow unavailable", func(t *testing.T) {
		cases := []struct {
			name      string
			raw       string
			wantValid bool
			wantVal   uint64
		}{
			{"zero valid", "0\n", true, 0},
			{"max uint64 valid", strconv.FormatUint(math.MaxUint64, 10) + "\n", true, math.MaxUint64},
			{"negative invalid", "-1\n", false, 0},
			{"non-numeric invalid", "abc\n", false, 0},
			{"overflow invalid", "18446744073709551616\n", false, 0},
			{"empty invalid", "\n", false, 0},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				root := t.TempDir()
				mustWriteFile(t, filepath.Join(root, "proc", "sys", "kernel", "osrelease"), []byte("7.4.0-ze\n"))
				mustWriteFile(t, filepath.Join(root, "proc", "version"), []byte("Linux version 7.4.0-ze (a@b) (gcc 14) #1 SMP Wed Dec 24 08:15:30 UTC 2026\n"))
				mustWriteFile(t, filepath.Join(root, "proc", "cmdline"), []byte("quiet\n"))
				mustWriteFile(t, filepath.Join(root, "proc", "sys", "kernel", "tainted"), []byte(tc.raw))

				audit, err := detectKernelAuditFromRoot(root, kernelArchAMD64, kernelMachineX8664, PlatformPlainLinux)
				if err != nil {
					t.Fatalf("DetectKernelAuditFromRoot: %v", err)
				}
				if tc.wantValid {
					if audit.Runtime.Tainted == nil || *audit.Runtime.Tainted != tc.wantVal {
						t.Errorf("Tainted = %v, want %d", audit.Runtime.Tainted, tc.wantVal)
					}
					if hasUnavailableItem(audit.Unavailable, itemRuntimeTainted) {
						t.Errorf("unexpected unavailable entry for %q", itemRuntimeTainted)
					}
				} else {
					if audit.Runtime.Tainted != nil {
						t.Errorf("Tainted = %d, want nil on invalid mask", *audit.Runtime.Tainted)
					}
					if !hasUnavailableItem(audit.Unavailable, itemRuntimeTainted) {
						t.Errorf("missing unavailable entry for %q", itemRuntimeTainted)
					}
				}
			})
		}
	})
}

func writeApplianceFixture(t *testing.T, root string, manifest *kernelManifestFile, configPlain, buildIDBytes []byte) {
	t.Helper()
	mustWriteFile(t, filepath.Join(root, "proc", "sys", "kernel", "osrelease"), []byte("7.4.0-ze\n"))
	mustWriteFile(t, filepath.Join(root, "proc", "version"), []byte("Linux version 7.4.0-ze (root@builder) (gcc (Debian 14.2.0-19) 14.2.0, GNU ld (GNU Binutils for Debian) 2.44) #1 SMP PREEMPT_DYNAMIC Wed Dec 24 08:15:30 UTC 2026\n"))
	mustWriteFile(t, filepath.Join(root, "proc", "cmdline"), []byte("console=ttyS0,115200n8 root=PARTUUID=12345678-02 ro panic=10\n"))
	mustWriteFile(t, filepath.Join(root, "proc", "sys", "kernel", "tainted"), []byte("0\n"))
	mustWriteFile(t, filepath.Join(root, "proc", "cpuinfo"), []byte("processor\t: 0\nmicrocode\t: 0x1c\nflags\t\t: fpu smep smap ibt\n"))
	mustWriteFile(t, filepath.Join(root, "proc", "config.gz"), gzipBytes(t, configPlain))
	mustWriteFile(t, filepath.Join(root, "sys", "kernel", "notes"), buildELFNote("GNU\x00", elfNoteTypeGNUBuildID, buildIDBytes))
	mustWriteFile(t, filepath.Join(root, "sys", "devices", "system", "cpu", "vulnerabilities", "meltdown"), []byte("Not affected\n"))
	if err := os.MkdirAll(filepath.Join(root, "lib", "modules", "7.4.0-ze"), 0o755); err != nil {
		t.Fatalf("mkdir /lib/modules/7.4.0-ze: %v", err)
	}
	if manifest != nil {
		raw, err := json.Marshal(manifest)
		if err != nil {
			t.Fatalf("marshal manifest: %v", err)
		}
		mustWriteFile(t, filepath.Join(root, "etc", "ze", "kernel-manifest.json"), raw)
	}
}

func defaultValidManifest(configSHA, buildIDHex, vmlinuzSHA string) *kernelManifestFile {
	return &kernelManifestFile{
		SchemaVersion:   KernelManifestSchemaVersion,
		KernelRelease:   "7.4.0-ze",
		Architecture:    kernelArchAMD64,
		BuildID:         buildIDHex,
		BuildDate:       "2026-12-24T08:15:30Z",
		Compiler:        "gcc (Debian 14.2.0-19) 14.2.0",
		ConfigSHA256:    configSHA,
		VmlinuzSHA256:   vmlinuzSHA,
		UpstreamVersion: "7.4",
		SourceURL:       "https://cdn.kernel.org/pub/linux/kernel/v7.x/linux-7.4.tar.xz",
		SourceSHA256:    strings.Repeat("a", 64),
		SourceRevision:  "v7.4+sha256:" + strings.Repeat("b", 64),
		Builder:         "docker",
		Profile:         "runtime",
		Patches: []KernelPatch{
			{
				Name:              "0001-net-fix.patch",
				SHA256:            strings.Repeat("c", 64),
				Subject:           "net: fix synthetic backport",
				SecurityBackports: []string{"CVE-2026-0001"},
			},
		},
		SecurityBackports: []KernelSecurityBackport{
			{
				ID:             "CVE-2026-0001",
				Patch:          "0001-net-fix.patch",
				UpstreamCommit: "0123456789abcdef",
				Description:    "synthetic test backport",
			},
		},
	}
}

// VALIDATES: spec-show-system-kernel AC-9 -- a matching Ze appliance manifest,
// `/lib/modules/<release>`, and unmounted `/boot` report `appliance`,
// `present`, `verified`, empty `discrepancies[]`, and `installed-boot-image`
// as `unavailable` (never `match`).
// PREVENTS: false `mismatch` or false `match` on unmounted `/boot` on gokrazy,
// or JSON `null` slices.
func TestDetectKernelAuditApplianceVerified(t *testing.T) {
	root := t.TempDir()
	configPlain := []byte("CONFIG_IKCONFIG=y\nCONFIG_IKCONFIG_PROC=y\nCONFIG_LOCALVERSION=\"-ze\"\n")
	buildIDBytes := []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10}
	buildIDHex := hex.EncodeToString(buildIDBytes)
	manifest := defaultValidManifest(sha256Hex(configPlain), buildIDHex, strings.Repeat("f", 64))
	writeApplianceFixture(t, root, manifest, configPlain, buildIDBytes)

	audit, err := detectKernelAuditFromRoot(root, kernelArchAMD64, kernelMachineX8664, PlatformGokrazy)
	if err != nil {
		t.Fatalf("DetectKernelAuditFromRoot: %v", err)
	}

	if audit.InstallationMode != KernelInstallModeAppliance {
		t.Errorf("InstallationMode = %q, want %q", audit.InstallationMode, KernelInstallModeAppliance)
	}
	if audit.Provenance.Status != KernelProvenancePresent {
		t.Errorf("Provenance.Status = %q, want %q", audit.Provenance.Status, KernelProvenancePresent)
	}
	if audit.Provenance.ManifestPath != KernelManifestPath {
		t.Errorf("Provenance.ManifestPath = %q, want %q", audit.Provenance.ManifestPath, KernelManifestPath)
	}
	if audit.Verification.Status != KernelVerifyVerified {
		t.Errorf("Verification.Status = %q, want %q (checks=%+v, discrepancies=%+v)",
			audit.Verification.Status, KernelVerifyVerified, audit.Verification.Checks, audit.Verification.Discrepancies)
	}
	if len(audit.Verification.Discrepancies) != 0 {
		t.Errorf("Discrepancies = %+v, want empty", audit.Verification.Discrepancies)
	}
	if got := findKernelCheck(t, audit.Verification.Checks, checkInstalledBootImage); got.Status != KernelCheckUnavailable {
		t.Errorf("installed-boot-image check = %q, want %q", got.Status, KernelCheckUnavailable)
	}
	if !hasUnavailableItem(audit.Unavailable, itemVerifyBootImage) {
		t.Errorf("Unavailable missing %q: %+v", itemVerifyBootImage, audit.Unavailable)
	}
	if got := findKernelCheck(t, audit.Verification.Checks, checkInstalledModules); got.Status != KernelCheckMatch {
		t.Errorf("installed-modules check = %q, want %q", got.Status, KernelCheckMatch)
	}
	if len(audit.Provenance.Patches) != 1 || len(audit.Provenance.SecurityBackports) != 1 {
		t.Errorf("expected 1 patch and 1 security-backport, got %d / %d",
			len(audit.Provenance.Patches), len(audit.Provenance.SecurityBackports))
	}

	// Ensure JSON serializes empty slices as [] rather than null.
	raw, err := json.Marshal(audit)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if strings.Contains(string(raw), `:null`) {
		t.Errorf("JSON output must not contain null slices: %s", raw)
	}
}

// VALIDATES: spec-show-system-kernel AC-10 -- mismatches in release,
// architecture, build-id, config-sha256, `/lib/modules`, and mounted `/boot`
// produce `verification.status = "mismatch"` and exact `discrepancies[]` while
// matching checks still report `match`.
// PREVENTS: missed rollback/upgrade discrepancies or swallowing matching checks.
func TestDetectKernelAuditReportsDiscrepancy(t *testing.T) {
	configPlain := []byte("CONFIG_IKCONFIG=y\n")
	buildIDBytes := []byte{0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88}
	buildIDHex := hex.EncodeToString(buildIDBytes)

	t.Run("manifest field mismatches keep matching checks as match", func(t *testing.T) {
		root := t.TempDir()
		manifest := defaultValidManifest(
			strings.Repeat("9", 64), // mismatched config-sha256
			"deadbeefdeadbeef",      // mismatched build-id
			strings.Repeat("f", 64),
		)
		manifest.KernelRelease = "7.5.0-ze"     // mismatched release
		manifest.Architecture = kernelArchARM64 // mismatched architecture
		writeApplianceFixture(t, root, manifest, configPlain, buildIDBytes)

		// Replace /lib/modules/7.4.0-ze with only 7.5.0-ze so installed-modules mismatches too.
		if err := os.RemoveAll(filepath.Join(root, "lib", "modules")); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, "lib", "modules", "7.5.0-ze"), 0o755); err != nil {
			t.Fatal(err)
		}

		audit, err := detectKernelAuditFromRoot(root, kernelArchAMD64, kernelMachineX8664, PlatformGokrazy)
		if err != nil {
			t.Fatalf("DetectKernelAuditFromRoot: %v", err)
		}
		if audit.Verification.Status != KernelVerifyMismatch {
			t.Fatalf("Verification.Status = %q, want %q", audit.Verification.Status, KernelVerifyMismatch)
		}

		gotFields := make(map[string]KernelDiscrepancy, len(audit.Verification.Discrepancies))
		for _, d := range audit.Verification.Discrepancies {
			gotFields[d.Field] = d
		}
		for _, wantField := range []string{"release", "architecture", "build-id", "config-sha256", checkInstalledModules} {
			if _, ok := gotFields[wantField]; !ok {
				t.Errorf("missing discrepancy for %q in %+v", wantField, audit.Verification.Discrepancies)
			}
		}
	})

	t.Run("partial mismatch keeps matching checks as match", func(t *testing.T) {
		root := t.TempDir()
		manifest := defaultValidManifest(sha256Hex(configPlain), "0000000000000000", strings.Repeat("f", 64))
		writeApplianceFixture(t, root, manifest, configPlain, buildIDBytes)

		audit, err := detectKernelAuditFromRoot(root, kernelArchAMD64, kernelMachineX8664, PlatformGokrazy)
		if err != nil {
			t.Fatalf("DetectKernelAuditFromRoot: %v", err)
		}
		if audit.Verification.Status != KernelVerifyMismatch {
			t.Fatalf("Verification.Status = %q, want %q", audit.Verification.Status, KernelVerifyMismatch)
		}
		if got := findKernelCheck(t, audit.Verification.Checks, checkManifestRelease); got.Status != KernelCheckMatch {
			t.Errorf("manifest-release = %q, want %q", got.Status, KernelCheckMatch)
		}
		if got := findKernelCheck(t, audit.Verification.Checks, checkManifestConfigSHA256); got.Status != KernelCheckMatch {
			t.Errorf("manifest-config-sha256 = %q, want %q", got.Status, KernelCheckMatch)
		}
		if got := findKernelCheck(t, audit.Verification.Checks, checkManifestBuildID); got.Status != KernelCheckMismatch {
			t.Errorf("manifest-build-id = %q, want %q", got.Status, KernelCheckMismatch)
		}
		if len(audit.Verification.Discrepancies) != 1 || audit.Verification.Discrepancies[0].Field != "build-id" {
			t.Errorf("Discrepancies = %+v, want single build-id discrepancy", audit.Verification.Discrepancies)
		}
	})

	t.Run("mounted /boot image SHA-256 match and mismatch", func(t *testing.T) {
		vmlinuzBytes := []byte("synthetic-vmlinuz-image-bytes")
		vmlinuzSHA := sha256Hex(vmlinuzBytes)

		rootMatch := t.TempDir()
		manifest := defaultValidManifest(sha256Hex(configPlain), buildIDHex, vmlinuzSHA)
		writeApplianceFixture(t, rootMatch, manifest, configPlain, buildIDBytes)
		mustWriteFile(t, filepath.Join(rootMatch, "boot", "vmlinuz"), vmlinuzBytes)

		auditMatch, err := detectKernelAuditFromRoot(rootMatch, kernelArchAMD64, kernelMachineX8664, PlatformGokrazy)
		if err != nil {
			t.Fatalf("detectKernelAuditFromRoot(boot match): %v", err)
		}
		if auditMatch.Verification.Status != KernelVerifyVerified {
			t.Errorf("boot match Verification.Status = %q, want %q", auditMatch.Verification.Status, KernelVerifyVerified)
		}
		if got := findKernelCheck(t, auditMatch.Verification.Checks, checkInstalledBootImage); got.Status != KernelCheckMatch {
			t.Errorf("installed-boot-image = %q, want %q", got.Status, KernelCheckMatch)
		}

		rootMismatch := t.TempDir()
		writeApplianceFixture(t, rootMismatch, manifest, configPlain, buildIDBytes)
		mustWriteFile(t, filepath.Join(rootMismatch, "boot", "vmlinuz"), []byte("different-staged-vmlinuz"))

		auditMismatch, err := detectKernelAuditFromRoot(rootMismatch, kernelArchAMD64, kernelMachineX8664, PlatformGokrazy)
		if err != nil {
			t.Fatalf("detectKernelAuditFromRoot(boot mismatch): %v", err)
		}
		if auditMismatch.Verification.Status != KernelVerifyMismatch {
			t.Errorf("boot mismatch Verification.Status = %q, want %q", auditMismatch.Verification.Status, KernelVerifyMismatch)
		}
		if got := findKernelCheck(t, auditMismatch.Verification.Checks, checkInstalledBootImage); got.Status != KernelCheckMismatch {
			t.Errorf("installed-boot-image = %q, want %q", got.Status, KernelCheckMismatch)
		}
	})

	t.Run("mounted /boot release-versioned image mismatch on host-managed system", func(t *testing.T) {
		root := t.TempDir()
		writeApplianceFixture(t, root, nil, configPlain, buildIDBytes)
		mustWriteFile(t, filepath.Join(root, "boot", "vmlinuz-7.5.0-ze"), []byte("staged-kernel"))

		audit, err := detectKernelAuditFromRoot(root, kernelArchAMD64, kernelMachineX8664, PlatformSystemd)
		if err != nil {
			t.Fatalf("DetectKernelAuditFromRoot: %v", err)
		}
		if audit.Verification.Status != KernelVerifyMismatch {
			t.Errorf("Verification.Status = %q, want %q", audit.Verification.Status, KernelVerifyMismatch)
		}
		if got := findKernelCheck(t, audit.Verification.Checks, checkInstalledBootImage); got.Status != KernelCheckMismatch {
			t.Errorf("installed-boot-image = %q, want %q", got.Status, KernelCheckMismatch)
		}
	})
}

// VALIDATES: spec-show-system-kernel AC-11, Risk R-1, and manifest size
// boundary tests (0 invalid, 1048576 valid, 1048577 invalid).
// PREVENTS: panics, false `absent`, or loss of runtime facts when
// `/etc/ze/kernel-manifest.json` is empty, corrupt, wrong schema version, or
// exceeds 1 MiB.
func TestDetectKernelAuditMalformedAndOversizedManifest(t *testing.T) {
	configPlain := []byte("CONFIG_IKCONFIG=y\n")
	buildIDBytes := []byte{0x01, 0x02, 0x03, 0x04}
	validRaw, err := json.Marshal(defaultValidManifest(sha256Hex(configPlain), hex.EncodeToString(buildIDBytes), strings.Repeat("f", 64)))
	if err != nil {
		t.Fatalf("marshal valid manifest: %v", err)
	}

	// Pad valid JSON with trailing spaces to exact 1 MiB (1048576 bytes) and 1 MiB + 1 (1048577 bytes).
	exactMaxManifest := append(slices.Clone(validRaw), bytes.Repeat([]byte(" "), maxKernelManifestBytes-len(validRaw))...)
	if len(exactMaxManifest) != maxKernelManifestBytes {
		t.Fatalf("exactMaxManifest len = %d, want %d", len(exactMaxManifest), maxKernelManifestBytes)
	}
	oversizedManifest := append(slices.Clone(exactMaxManifest), ' ')

	t.Run("boundary 1048576 bytes valid", func(t *testing.T) {
		root := t.TempDir()
		writeApplianceFixture(t, root, nil, configPlain, buildIDBytes)
		mustWriteFile(t, filepath.Join(root, "etc", "ze", "kernel-manifest.json"), exactMaxManifest)

		audit, err := detectKernelAuditFromRoot(root, kernelArchAMD64, kernelMachineX8664, PlatformGokrazy)
		if err != nil {
			t.Fatalf("DetectKernelAuditFromRoot: %v", err)
		}
		if audit.Provenance.Status != KernelProvenancePresent {
			t.Fatalf("Provenance.Status = %q, want %q (reason=%q)", audit.Provenance.Status, KernelProvenancePresent, audit.Provenance.Reason)
		}
		if audit.Verification.Status != KernelVerifyVerified {
			t.Errorf("Verification.Status = %q, want %q", audit.Verification.Status, KernelVerifyVerified)
		}
	})

	malformedCases := []struct {
		name string
		raw  []byte
	}{
		{"empty 0 bytes", []byte{}},
		{"corrupt JSON", []byte("{not-json")},
		{"wrong schema version", []byte(`{"schema-version":2,"kernel-release":"7.4.0-ze","architecture":"amd64","config-sha256":"a","vmlinuz-sha256":"b","upstream-version":"7.4","source-url":"u","source-sha256":"s","source-revision":"r"}`)},
		{"missing required field", []byte(`{"schema-version":1,"kernel-release":"7.4.0-ze","architecture":"amd64"}`)},
		{"oversized 1048577 bytes", oversizedManifest},
	}

	for _, tc := range malformedCases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeApplianceFixture(t, root, nil, configPlain, buildIDBytes)
			mustWriteFile(t, filepath.Join(root, "etc", "ze", "kernel-manifest.json"), tc.raw)

			audit, err := detectKernelAuditFromRoot(root, kernelArchAMD64, kernelMachineX8664, PlatformGokrazy)
			if err != nil {
				t.Fatalf("detectKernelAuditFromRoot(%s): %v", tc.name, err)
			}
			if audit.Provenance.Status != KernelProvenanceMalformed {
				t.Errorf("Provenance.Status = %q, want %q", audit.Provenance.Status, KernelProvenanceMalformed)
			}
			if audit.Provenance.Reason == "" {
				t.Error("Provenance.Reason must explain why manifest is malformed")
			}
			if audit.Verification.Status != KernelVerifyMismatch {
				t.Errorf("Verification.Status = %q, want %q", audit.Verification.Status, KernelVerifyMismatch)
			}
			// Runtime fields MUST still be populated despite malformed manifest.
			if audit.Runtime.Release != "7.4.0-ze" {
				t.Errorf("Runtime.Release = %q, want 7.4.0-ze", audit.Runtime.Release)
			}
			if len(audit.Runtime.Mitigations) != 1 {
				t.Errorf("Runtime.Mitigations len = %d, want 1", len(audit.Runtime.Mitigations))
			}
		})
	}
}

// VALIDATES: spec-show-system-kernel AC-12 -- an externally managed Linux host
// without `/etc/ze/kernel-manifest.json` reports `host-managed`,
// `provenance.status = "absent"`, `verification.status = "unverifiable"`, live
// runtime facts, and `/lib/modules` check with zero inferred backports.
// PREVENTS: treating host-managed Linux systems as broken appliances or
// inferring CVE fixes from kernel release numbers.
func TestDetectKernelAuditHostManaged(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "proc", "sys", "kernel", "osrelease"), []byte("6.8.0-110-generic\n"))
	mustWriteFile(t, filepath.Join(root, "proc", "version"), []byte("Linux version 6.8.0-110-generic (buildd@ubuntu) (x86_64-linux-gnu-gcc-13 (Ubuntu 13.3.0) 13.3.0) #110-Ubuntu SMP Thu Apr 10 12:00:00 UTC 2026\n"))
	mustWriteFile(t, filepath.Join(root, "proc", "cmdline"), []byte("BOOT_IMAGE=/boot/vmlinuz-6.8.0-110-generic root=UUID=abcd ro quiet\n"))
	mustWriteFile(t, filepath.Join(root, "proc", "sys", "kernel", "tainted"), []byte("0\n"))
	mustWriteFile(t, filepath.Join(root, "sys", "devices", "system", "cpu", "vulnerabilities", "spectre_v1"), []byte("Mitigation: usercopy/swapgs barriers\n")) //nolint:misspell // Linux sysfs vulnerability filename
	if err := os.MkdirAll(filepath.Join(root, "lib", "modules", "6.8.0-110-generic"), 0o755); err != nil {
		t.Fatal(err)
	}

	audit, err := detectKernelAuditFromRoot(root, kernelArchAMD64, kernelMachineX8664, PlatformSystemd)
	if err != nil {
		t.Fatalf("DetectKernelAuditFromRoot: %v", err)
	}
	if audit.InstallationMode != KernelInstallModeHostManaged {
		t.Errorf("InstallationMode = %q, want %q", audit.InstallationMode, KernelInstallModeHostManaged)
	}
	if audit.Provenance.Status != KernelProvenanceAbsent {
		t.Errorf("Provenance.Status = %q, want %q", audit.Provenance.Status, KernelProvenanceAbsent)
	}
	if audit.Provenance.Reason == "" {
		t.Error("Provenance.Reason must be populated when absent")
	}
	if audit.Verification.Status != KernelVerifyUnverifiable {
		t.Errorf("Verification.Status = %q, want %q", audit.Verification.Status, KernelVerifyUnverifiable)
	}
	if len(audit.Provenance.SecurityBackports) != 0 {
		t.Errorf("SecurityBackports = %+v, want empty (never infer from kernel version)", audit.Provenance.SecurityBackports)
	}
	if got := findKernelCheck(t, audit.Verification.Checks, checkInstalledModules); got.Status != KernelCheckMatch {
		t.Errorf("installed-modules check = %q, want %q", got.Status, KernelCheckMatch)
	}
	if audit.Runtime.CommandLineRedacted {
		t.Error("CommandLineRedacted = true, want false for non-sensitive cmdline")
	}
}

// VALIDATES: spec-show-system-kernel AC-2 and AC-5 -- EvaluateShowSystemKernel
// answers default, recursive, status, summary, and `| get` branch views
// (`runtime`, `provenance`, `runtime.mitigations`, `provenance.patches`,
// `verification`, `unavailable`, and nested paths), refuses unknown branches
// before probing, wraps ErrUnsupported as an operator error, and exposes only
// redacted `/proc/cmdline` in `KernelAudit`.
// PREVENTS: view/alias projection mismatches, probing on invalid `| get` paths,
// or raw cmdline secret leakage.
func TestEvaluateShowSystemKernelViews(t *testing.T) {
	root := t.TempDir()
	configPlain := []byte("CONFIG_IKCONFIG=y\n")
	buildIDBytes := []byte{0xde, 0xad, 0xbe, 0xef}
	manifest := defaultValidManifest(sha256Hex(configPlain), hex.EncodeToString(buildIDBytes), strings.Repeat("f", 64))
	writeApplianceFixture(t, root, manifest, configPlain, buildIDBytes)
	mustWriteFile(t, filepath.Join(root, "proc", "cmdline"),
		[]byte("console=ttyS0 password=supersecret luks.key=mykey panic=10\n"))

	audit, err := detectKernelAuditFromRoot(root, kernelArchAMD64, kernelMachineX8664, PlatformGokrazy)
	if err != nil {
		t.Fatalf("DetectKernelAuditFromRoot: %v", err)
	}
	if !audit.Runtime.CommandLineRedacted {
		t.Fatal("CommandLineRedacted = false, want true")
	}
	for _, secret := range []string{"supersecret", "mykey"} {
		if strings.Contains(audit.Runtime.CommandLine, secret) {
			t.Errorf("CommandLine leaked %q: %q", secret, audit.Runtime.CommandLine)
		}
	}
	if !strings.Contains(audit.Runtime.CommandLine, "password="+redact.Placeholder) {
		t.Errorf("CommandLine missing redacted placeholder: %q", audit.Runtime.CommandLine)
	}

	det := &stubKernelAuditDetector{audit: audit}

	t.Run("default and recursive views return full KernelAudit", func(t *testing.T) {
		for _, view := range []ShowSystemKernelView{ShowSystemKernelViewDefault, ShowSystemKernelViewRecursive} {
			val, err := EvaluateShowSystemKernel(det, ShowSystemKernelRequest{View: view})
			if err != nil {
				t.Fatalf("EvaluateShowSystemKernel(view=%d): %v", view, err)
			}
			got, ok := val.(*KernelAudit)
			if !ok {
				t.Fatalf("got %T, want *KernelAudit", val)
			}
			if got.Runtime.Release != "7.4.0-ze" {
				t.Errorf("Release = %q, want 7.4.0-ze", got.Runtime.Release)
			}
		}
	})

	t.Run("status and summary views emit registered kebab-case keys", func(t *testing.T) {
		statusVal, err := EvaluateShowSystemKernel(det, ShowSystemKernelRequest{View: ShowSystemKernelViewStatus})
		if err != nil {
			t.Fatalf("status view: %v", err)
		}
		statusMap, ok := statusVal.(map[string]any)
		if !ok {
			t.Fatalf("status view type = %T, want map[string]any", statusVal)
		}
		if statusMap["installation-mode"] != KernelInstallModeAppliance || statusMap["status"] != KernelVerifyVerified {
			t.Errorf("unexpected status map: %+v", statusMap)
		}
		if _, hasChecks := statusMap["checks"]; !hasChecks {
			t.Errorf("status map missing checks: %+v", statusMap)
		}

		summaryVal, err := EvaluateShowSystemKernel(det, ShowSystemKernelRequest{View: ShowSystemKernelViewSummary})
		if err != nil {
			t.Fatalf("summary view: %v", err)
		}
		summaryMap, ok := summaryVal.(map[string]any)
		if !ok {
			t.Fatalf("summary view type = %T, want map[string]any", summaryVal)
		}
		for _, key := range []string{"installation-mode", "release", "architecture", "machine", "build-id", "upstream-version", "source-revision", "status"} {
			if _, exists := summaryMap[key]; !exists {
				t.Errorf("summary map missing %q: %+v", key, summaryMap)
			}
		}
	})

	t.Run("branch aliases and nested get paths", func(t *testing.T) {
		rtVal, err := EvaluateShowSystemKernel(det, ShowSystemKernelRequest{GetPaths: []string{"runtime"}})
		if err != nil {
			t.Fatalf("get runtime: %v", err)
		}
		if _, ok := rtVal.(KernelRuntime); !ok {
			t.Errorf("get runtime type = %T, want KernelRuntime", rtVal)
		}

		provVal, err := EvaluateShowSystemKernel(det, ShowSystemKernelRequest{GetPaths: []string{"provenance"}})
		if err != nil {
			t.Fatalf("get provenance: %v", err)
		}
		if _, ok := provVal.(KernelProvenance); !ok {
			t.Errorf("get provenance type = %T, want KernelProvenance", provVal)
		}

		verVal, err := EvaluateShowSystemKernel(det, ShowSystemKernelRequest{GetPaths: []string{"verification"}})
		if err != nil {
			t.Fatalf("get verification: %v", err)
		}
		if _, ok := verVal.(KernelVerification); !ok {
			t.Errorf("get verification type = %T, want KernelVerification", verVal)
		}

		mitVal, err := EvaluateShowSystemKernel(det, ShowSystemKernelRequest{GetPaths: []string{"runtime.mitigations"}})
		if err != nil {
			t.Fatalf("get runtime.mitigations: %v", err)
		}
		mitMap, ok := mitVal.(map[string]any)
		if !ok {
			t.Fatalf("get runtime.mitigations type = %T, want map[string]any", mitVal)
		}
		if _, ok := mitMap["mitigations"].([]KernelMitigation); !ok {
			t.Errorf("mitigations envelope value type = %T, want []KernelMitigation", mitMap["mitigations"])
		}

		patchVal, err := EvaluateShowSystemKernel(det, ShowSystemKernelRequest{GetPaths: []string{"provenance.patches"}})
		if err != nil {
			t.Fatalf("get provenance.patches: %v", err)
		}
		patchMap, ok := patchVal.(map[string]any)
		if !ok {
			t.Fatalf("get provenance.patches type = %T, want map[string]any", patchVal)
		}
		if _, ok := patchMap["patches"].([]KernelPatch); !ok {
			t.Errorf("patches envelope value type = %T, want []KernelPatch", patchMap["patches"])
		}

		relVal, err := EvaluateShowSystemKernel(det, ShowSystemKernelRequest{GetPaths: []string{"runtime.release"}})
		if err != nil {
			t.Fatalf("get runtime.release: %v", err)
		}
		if relVal != "7.4.0-ze" {
			t.Errorf("get runtime.release = %v, want 7.4.0-ze", relVal)
		}

		mit0Val, err := EvaluateShowSystemKernel(det, ShowSystemKernelRequest{GetPaths: []string{"runtime.mitigations.0"}})
		if err != nil {
			t.Fatalf("get runtime.mitigations.0: %v", err)
		}
		mit0Map, ok := mit0Val.(map[string]any)
		if !ok || mit0Map["name"] != "meltdown" {
			t.Errorf("get runtime.mitigations.0 = %#v, want meltdown row", mit0Val)
		}
	})

	t.Run("unknown branch refused before probing detector", func(t *testing.T) {
		noProbe := &stubKernelAuditDetector{audit: audit}
		_, err := EvaluateShowSystemKernel(noProbe, ShowSystemKernelRequest{GetPaths: []string{"nonexistent"}})
		if err == nil {
			t.Fatal("expected refusal for unknown branch")
		}
		if noProbe.probed != 0 {
			t.Errorf("detector probed %d times on unknown branch, want 0", noProbe.probed)
		}
		if _, isOpErr := errors.AsType[*opererr.Error](err); !isOpErr {
			t.Errorf("expected *opererr.Error, got %T", err)
		}
	})

	t.Run("ErrUnsupported wrapped as operator error", func(t *testing.T) {
		unsup := &stubKernelAuditDetector{err: ErrUnsupported}
		_, err := EvaluateShowSystemKernel(unsup, ShowSystemKernelRequest{})
		if err == nil {
			t.Fatal("expected error on ErrUnsupported")
		}
		opErr, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("expected *opererr.Error, got %T", err)
		}
		if !strings.Contains(opErr.Error(), "only supported on Linux") {
			t.Errorf("unexpected error message: %q", opErr.Error())
		}
	})
}
