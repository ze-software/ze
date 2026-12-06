// Design: docs/architecture/doctor-and-health-checks.md -- vendor-kernel module loader

package loader

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// VALIDATES: spec-ze-loads-kernel-modules-on-vendor-kernels A-4 and AC-11.
// DetectVendor classifies Debian 13, Ubuntu 24.04, Fedora 44, UBI 9.8,
// Rocky 9.3, Arch, and Alpine 3.24.3 os-release fixtures (quoted and unquoted
// values, comments, blank lines), honors the /usr/lib/os-release fallback, and
// classifies unknown IDs with unknown ID_LIKE as FamilyUnrecognised while
// returning the raw ID.
// PREVENTS: a supported rebuild (Ubuntu, Rocky) falling into the unrecognized
// branch, or an unknown distribution being misclassified into a wrong package
// manager family.
func TestVendorFamilyFromOSRelease(t *testing.T) {
	cases := []struct {
		name       string
		content    string
		wantFamily VendorFamily
		wantID     string
	}{
		{
			name: "debian 13",
			content: `# Debian 13 (trixie)
PRETTY_NAME="Debian GNU/Linux 13 (trixie)"
NAME="Debian GNU/Linux"
ID=debian
HOME_URL="https://www.debian.org/"
`,
			wantFamily: FamilyDebian,
			wantID:     "debian",
		},
		{
			name: "ubuntu 24.04",
			content: `PRETTY_NAME="Ubuntu 24.04.1 LTS"
NAME="Ubuntu"
ID=ubuntu
ID_LIKE=debian
`,
			wantFamily: FamilyDebian,
			wantID:     "ubuntu",
		},
		{
			name: "fedora 44",
			content: `NAME="Fedora Linux"
ID=fedora
VERSION_ID=44
`,
			wantFamily: FamilyRHEL,
			wantID:     "fedora",
		},
		{
			name: "ubi 9.8",
			content: `NAME="Red Hat Enterprise Linux"
ID="rhel"
ID_LIKE="fedora"
VERSION_ID="9.8"
`,
			wantFamily: FamilyRHEL,
			wantID:     "rhel",
		},
		{
			name: "rocky 9.3",
			content: `NAME="Rocky Linux"
ID="rocky"
ID_LIKE="rhel centos fedora"
VERSION_ID="9.3"
`,
			wantFamily: FamilyRHEL,
			wantID:     "rocky",
		},
		{
			name: "arch linux",
			content: `NAME="Arch Linux"
PRETTY_NAME="Arch Linux"
ID=arch
BUILD_ID=rolling
`,
			wantFamily: FamilyArch,
			wantID:     "arch",
		},
		{
			name: "alpine 3.24.3",
			content: `NAME="Alpine Linux"
ID=alpine
VERSION_ID=3.24.3
`,
			wantFamily: FamilyAlpine,
			wantID:     "alpine",
		},
		{
			name: "single quoted values",
			content: `ID='almalinux'
ID_LIKE='rhel centos fedora'
`,
			wantFamily: FamilyRHEL,
			wantID:     "almalinux",
		},
		{
			name: "unrecognized id and id_like",
			content: `NAME="openSUSE Tumbleweed"
ID="opensuse-tumbleweed"
ID_LIKE="opensuse suse"
`,
			wantFamily: FamilyUnrecognised,
			wantID:     "opensuse-tumbleweed",
		},
		{
			name: "unrecognized id without id_like",
			content: `NAME="Gentoo"
ID=gentoo
`,
			wantFamily: FamilyUnrecognised,
			wantID:     "gentoo",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "os-release")
			if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}
			gotFamily, gotID := DetectVendor(path)
			if gotFamily != tc.wantFamily {
				t.Errorf("family = %q, want %q", gotFamily, tc.wantFamily)
			}
			if gotID != tc.wantID {
				t.Errorf("id = %q, want %q", gotID, tc.wantID)
			}
		})
	}

	t.Run("fallback to second os-release path", func(t *testing.T) {
		dir := t.TempDir()
		missing := filepath.Join(dir, "etc-os-release")
		fallback := filepath.Join(dir, "usr-lib-os-release")
		if err := os.WriteFile(fallback, []byte("ID=debian\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		gotFamily, gotID := DetectVendor(missing, fallback)
		if gotFamily != FamilyDebian || gotID != "debian" {
			t.Errorf("DetectVendor fallback = (%q, %q), want (%q, %q)", gotFamily, gotID, FamilyDebian, "debian")
		}
	})

	t.Run("all paths missing returns unrecognized empty id", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "does-not-exist")
		gotFamily, gotID := DetectVendor(missing)
		if gotFamily != FamilyUnrecognised || gotID != "" {
			t.Errorf("DetectVendor missing = (%q, %q), want (%q, %q)", gotFamily, gotID, FamilyUnrecognised, "")
		}
	})
}

// VALIDATES: VendorFamily.KmodInstallCommand and ExtraModulesInstallCommand
// return exact static commands per family and never interpolate unsafe release
// strings into shell commands.
// PREVENTS: shell injection or malformed package names from untrusted inputs.
func TestVendorFamilyInstallCommands(t *testing.T) {
	kmodCases := map[VendorFamily]string{
		FamilyDebian:       "sudo apt install kmod",
		FamilyRHEL:         "sudo dnf install kmod",
		FamilyArch:         "sudo pacman -S kmod",
		FamilyAlpine:       "sudo apk add kmod",
		FamilyUnrecognised: "install kmod (modprobe)",
	}
	for fam, want := range kmodCases {
		if got := fam.KmodInstallCommand(); got != want {
			t.Errorf("%q.KmodInstallCommand() = %q, want %q", fam, got, want)
		}
	}

	extraCases := []struct {
		family  VendorFamily
		release string
		want    string
	}{
		{FamilyRHEL, "5.14.0-427.el9.x86_64", "sudo dnf install kernel-modules-extra-5.14.0-427.el9.x86_64"},
		{FamilyDebian, "6.12.48+deb13-amd64", "sudo apt install linux-image-6.12.48+deb13-amd64"},
		{FamilyArch, "6.11.5-arch1-1", "sudo pacman -S linux"},
		{FamilyAlpine, "6.6.58-0-lts", "sudo apk add linux-lts"},
		{FamilyUnrecognised, "6.12.0-custom", "sudo modprobe -- <module>"},
		{FamilyRHEL, "5.14; rm -rf /", "sudo dnf install kernel-modules-extra"},
		{FamilyDebian, "", "sudo apt install linux-image"},
	}
	for _, tc := range extraCases {
		got := tc.family.ExtraModulesInstallCommand(tc.release)
		if got != tc.want {
			t.Errorf("%q.ExtraModulesInstallCommand(%q) = %q, want %q", tc.family, tc.release, got, tc.want)
		}
		if strings.Contains(got, ";") {
			t.Errorf("command contains shell separator: %q", got)
		}
	}
}
