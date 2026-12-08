// Design: docs/architecture/doctor-and-health-checks.md -- Ze kernel identity from release suffix

package kernelrelease

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// VALIDATES: AC-23 and spec-ze-loads-kernel-modules-on-vendor-kernels kernel
// identity classification. Releases ending in "-ze" classify as IdentityZe;
// supported vendor release forms classify as IdentityVendor; empty or
// whitespace-only inputs classify as IdentityUnknown and never as
// IdentityVendor or IdentityUnspecified.
// PREVENTS: an unreadable or empty /proc/sys/kernel/osrelease being mistaken
// for a vendor kernel and triggering modprobe.
func TestKernelIdentityFromRelease(t *testing.T) {
	var zero Identity
	if zero != IdentityUnspecified {
		t.Fatalf("zero value of Identity = %v, want IdentityUnspecified", zero)
	}

	cases := []struct {
		name    string
		release string
		want    Identity
		wantZe  bool
	}{
		{name: "ze 7.3", release: "7.3-ze", want: IdentityZe, wantZe: true},
		{name: "ze 7.2.9", release: "7.2.9-ze", want: IdentityZe, wantZe: true},
		{name: "ze with whitespace", release: "  7.3.0-ze\n", want: IdentityZe, wantZe: true},
		{name: "debian", release: "6.12.48+deb13-amd64", want: IdentityVendor, wantZe: false},
		{name: "ubuntu", release: "6.8.0-45-generic", want: IdentityVendor, wantZe: false},
		{name: "fedora", release: "6.11.4-301.fc41.x86_64", want: IdentityVendor, wantZe: false},
		{name: "rhel", release: "5.14.0-427.el9.x86_64", want: IdentityVendor, wantZe: false},
		{name: "arch", release: "6.11.5-arch1-1", want: IdentityVendor, wantZe: false},
		{name: "alpine", release: "6.6.58-0-lts", want: IdentityVendor, wantZe: false},
		{name: "ze with git suffix", release: "7.3-ze-g1234567", want: IdentityVendor, wantZe: false},
		{name: "empty", release: "", want: IdentityUnknown, wantZe: false},
		{name: "spaces only", release: "   ", want: IdentityUnknown, wantZe: false},
		{name: "tabs and newline", release: "\t\n ", want: IdentityUnknown, wantZe: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Classify(tc.release); got != tc.want {
				t.Errorf("Classify(%q) = %v, want %v", tc.release, got, tc.want)
			}
			if got := IsZe(tc.release); got != tc.wantZe {
				t.Errorf("IsZe(%q) = %v, want %v", tc.release, got, tc.wantZe)
			}
		})
	}

	for id, want := range map[Identity]string{
		IdentityUnspecified: "unspecified",
		IdentityZe:          "ze",
		IdentityVendor:      "vendor",
		IdentityUnknown:     "unknown",
	} {
		if got := id.String(); got != want {
			t.Errorf("Identity(%d).String() = %q, want %q", id, got, want)
		}
	}
}

// VALIDATES: AC-23. Suffix is the release suffix the runtime kernel config
// declares, so Ze and le recognize the kernel Ze builds today.
// METHOD: read CONFIG_LOCALVERSION from deploy/kernel/runtime/runtime.config, from the
// package directory the test runs in.
// PREVENTS: a renamed localversion that causes Ze on its own kernel to mistake
// itself for a vendor kernel or tells Docker lab users to install Ze's kernel
// again.
func TestZeKernelReleaseSuffixIsTheRuntimeConfigs(t *testing.T) {
	config, err := os.ReadFile(filepath.Join("..", "..", "..", "deploy", "kernel", "runtime", "runtime.config"))
	if err != nil {
		t.Fatalf("read the runtime kernel config: %v", err)
	}
	want := `CONFIG_LOCALVERSION="` + Suffix + `"`
	if !slices.Contains(strings.Split(string(config), "\n"), want) {
		t.Errorf("deploy/kernel/runtime/runtime.config holds no line %s", want)
	}
}
