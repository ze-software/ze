// Design: docs/architecture/provisioning/pxe-staging.md -- iPXE source and TFTP validation

package provision

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: both iPXE files pass the same checks before copying and before serving.
// PREVENTS: copying one file before discovering that the other cannot boot.
func TestProvisionIPXERefusals(t *testing.T) {
	t.Parallel()

	bios := testIPXEPlaceholder(t, "ipxe.pxe")
	efi := testIPXEPlaceholder(t, "ipxe.efi")
	padded := make([]byte, 4096)
	copy(padded, bios)
	for _, tc := range []struct {
		name        string
		file        string
		data        []byte
		placeholder bool
	}{
		{"bios-placeholder", "ipxe.pxe", bios, true},
		{"efi-placeholder", "ipxe.efi", efi, true},
		{"bios-short", "ipxe.pxe", testIPXEImage("ipxe.pxe")[:4095], false},
		{"efi-short", "ipxe.efi", testIPXEImage("ipxe.efi")[:4095], false},
		{"efi-wrong-magic", "ipxe.efi", testIPXEImage("ipxe.pxe"), false},
		{"bios-text", "ipxe.pxe", bytes.Repeat([]byte("plain text\n"), 500), false},
		{"bios-padded", "ipxe.pxe", padded, true},
	} {
		t.Run("source/"+tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := testIPXEStaging(t)
			writeTestIPXEPair(t, cfg.IPXEDir, tc.file, tc.data)
			err := stageArtifacts(cfg)
			for _, name := range []string{"ipxe.pxe", "ipxe.efi"} {
				if _, statErr := os.Lstat(filepath.Join(cfg.TFTPDir, name)); !errors.Is(statErr, os.ErrNotExist) {
					t.Errorf("want no staged %s after refusal, got Lstat error %v", name, statErr)
				}
			}
			checkIPXERefusal(t, err, filepath.Join(cfg.IPXEDir, tc.file), tc.placeholder)
		})
		t.Run("staged/"+tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := testIPXEStaging(t)
			writeTestIPXEPair(t, cfg.TFTPDir, tc.file, tc.data)
			path := filepath.Join(cfg.TFTPDir, tc.file)
			checkIPXERefusal(t, validateStaging(cfg), path, tc.placeholder)
			checkTestIPXEFile(t, path, tc.data)
		})
	}
}

// VALIDATES: a 4096-byte image passes at the lower bound for each firmware type.
// PREVENTS: rejecting a valid pair or replacing a local override with a placeholder.
func TestProvisionIPXEStaging(t *testing.T) {
	t.Parallel()

	for _, existing := range []string{"", "ipxe.pxe", "ipxe.efi"} {
		t.Run("existing="+existing, func(t *testing.T) {
			t.Parallel()
			cfg := testIPXEStaging(t)
			var unusedSource []byte
			if existing != "" {
				writeTestIPXEFile(t, cfg.TFTPDir, existing, testIPXEImage(existing))
				unusedSource = testIPXEPlaceholder(t, existing)
			}
			writeTestIPXEPair(t, cfg.IPXEDir, existing, unusedSource)
			if err := stageArtifacts(cfg); err != nil {
				t.Fatal(err)
			}
			if err := validateStaging(cfg); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"ipxe.pxe", "ipxe.efi"} {
				checkTestIPXEFile(t, filepath.Join(cfg.TFTPDir, name), testIPXEImage(name))
			}
		})
	}
}

// VALIDATES: staged aliases must resolve inside the TFTP root, while source
// aliases may point to a build outside the source directory.
// PREVENTS: accepting a boot file that the TFTP server refuses to send.
func TestProvisionIPXEStagedLinks(t *testing.T) {
	t.Parallel()
	for _, scope := range []string{"outside", "inside"} {
		t.Run(scope, func(t *testing.T) {
			t.Parallel()
			cfg := testIPXEStaging(t)
			build := t.TempDir()
			writeTestIPXEFile(t, build, "bios", testIPXEImage("ipxe.pxe"))
			if err := os.Symlink(filepath.Join(build, "bios"), filepath.Join(cfg.IPXEDir, "ipxe.pxe")); err != nil {
				t.Fatal(err)
			}
			location := cfg.TFTPDir
			if scope == "outside" {
				location = build
			}
			writeTestIPXEFile(t, location, "uefi", testIPXEImage("ipxe.efi"))
			target := filepath.Join(location, "uefi")
			link := filepath.Join(cfg.TFTPDir, "ipxe.efi")
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}
			stageErr := stageArtifacts(cfg)
			if scope == "outside" {
				bios := filepath.Join(cfg.TFTPDir, "ipxe.pxe")
				if _, err := os.Lstat(bios); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("expected no partial pair, got Lstat error %v", err)
				}
				writeTestIPXEFile(t, cfg.TFTPDir, "ipxe.pxe", testIPXEImage("ipxe.pxe"))
				for _, err := range []error{stageErr, validateStaging(cfg)} {
					refusal, ok := errors.AsType[*opererr.Error](err)
					if !ok {
						t.Fatalf("expected refusal of outside link, got %v", err)
					}
					if !strings.Contains(refusal.Problem(), link) {
						t.Errorf("missing link path in %q", refusal)
					}
					if !strings.Contains(refusal.Why(), "TFTP") {
						t.Errorf("missing TFTP restriction in %q", refusal)
					}
				}
			} else {
				if stageErr != nil {
					t.Fatal(stageErr)
				}
				if err := validateStaging(cfg); err != nil {
					t.Fatal(err)
				}
			}
			got, err := os.Readlink(link)
			if err != nil {
				t.Fatal(err)
			}
			if got != target {
				t.Errorf("link target = %q, want %q", got, target)
			}
			checkTestIPXEFile(t, target, testIPXEImage("ipxe.efi"))
		})
	}
}

// VALIDATES: the private copy still contains a boot image before publication.
// PREVENTS: a source change after preflight leaving a placeholder in TFTP.
func TestProvisionIPXESourceChanged(t *testing.T) {
	t.Parallel()
	cfg := testIPXEStaging(t)
	const name = "ipxe.efi"
	src := filepath.Join(cfg.IPXEDir, name)
	writeTestIPXEFile(t, cfg.IPXEDir, name, testIPXEImage(name))
	if err := validateIPXEBinary(src, src); err != nil {
		t.Fatal(err)
	}
	writeTestIPXEFile(t, cfg.IPXEDir, name, testIPXEPlaceholder(t, name))
	stageErr := stageIPXE(src, filepath.Join(cfg.TFTPDir, name))
	files, err := os.ReadDir(cfg.TFTPDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 0 {
		t.Errorf("expected no published or temporary files, found %v", files)
	}
	checkIPXERefusal(t, stageErr, src, true)
}

// VALIDATES: staged iPXE boot files are published with mode 0644.
// PREVENTS: leaking os.CreateTemp's 0600 mode onto published TFTP files.
func TestProvisionIPXEStagedPermissions(t *testing.T) {
	t.Parallel()
	cfg := testIPXEStaging(t)
	writeTestIPXEPair(t, cfg.IPXEDir, "", nil)
	if err := stageArtifacts(cfg); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ipxe.pxe", "ipxe.efi"} {
		info, err := os.Stat(filepath.Join(cfg.TFTPDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != 0o644 {
			t.Errorf("%s mode = %04o, want 0644", name, got)
		}
	}
}

func testIPXEStaging(t *testing.T) stagingConfig {
	t.Helper()
	cfg := stagingConfig{IPXEDir: t.TempDir(), TFTPDir: t.TempDir(), BootDir: t.TempDir()}
	for _, name := range []string{"vmlinuz", "initrd.img.gz"} {
		writeTestIPXEFile(t, cfg.BootDir, name, []byte("boot"))
	}
	return cfg
}

func testIPXEImage(name string) []byte {
	data := bytes.Repeat([]byte{0xeb, 0x00, 0x90, 0xff}, 1024)
	if name == "ipxe.efi" {
		copy(data, "MZ")
	}
	return data
}

// Operators may have replaced the original placeholders with local builds.
func testIPXEPlaceholder(t *testing.T, name string) []byte {
	t.Helper()
	var data []byte
	switch name {
	case "ipxe.pxe":
		data = []byte("iPXE BIOS binary placeholder")
	case "ipxe.efi":
		data = []byte("iPXE UEFI binary placeholder")
	default:
		t.Fatalf("unexpected iPXE file %q", name)
	}
	if len(data) != 28 {
		t.Fatalf("%s has %d bytes, want the 28-byte repository placeholder", name, len(data))
	}
	return data
}

func writeTestIPXEPair(t *testing.T, dir, invalid string, data []byte) {
	t.Helper()
	for _, name := range []string{"ipxe.pxe", "ipxe.efi"} {
		image := testIPXEImage(name)
		if name == invalid {
			image = data
		}
		writeTestIPXEFile(t, dir, name, image)
	}
}

func writeTestIPXEFile(t *testing.T, dir, name string, data []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func checkTestIPXEFile(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("unexpected contents of %s", path)
	}
}

func checkIPXERefusal(t *testing.T, err error, path string, placeholder bool) {
	t.Helper()
	refusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("want operator error for %s, got %v", path, err)
	}
	if !strings.Contains(refusal.Problem(), path) {
		t.Errorf("missing path %q in %q", path, refusal.Problem())
	}
	if !strings.Contains(strings.ToLower(refusal.Why()), "boot") {
		t.Errorf("missing boot failure explanation in %q", refusal.Why())
	}
	if placeholder {
		if !strings.Contains(strings.ToLower(refusal.Error()), "placeholder") {
			t.Errorf("missing placeholder diagnosis in %q", refusal)
		}
	}
	for _, command := range []string{
		"git clone https://github.com/ipxe/ipxe.git", "cd ipxe/src",
		"make bin/ipxe.pxe", "make bin-x86_64-efi/ipxe.efi",
	} {
		if !strings.Contains(refusal.Fix(), command) {
			t.Errorf("missing %q in %q", command, refusal.Fix())
		}
	}
}
