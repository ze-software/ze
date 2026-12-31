// VALIDATES: preview compilation selects the full distro and an explicit target.
// PREVENTS: shipping a host driver, a reduced feature set or an unstamped binary.
package buildcompile

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDaemonPlanCarriesPreviewIdentityAndStaticTarget(t *testing.T) {
	root := t.TempDir()
	tc := parityToolchain(root)
	tc.Version = "nightly-26.51.40-dirty"
	tc.Commit = "cc0347c5011aa9253dd53c85257cad0dbc7a0671"
	for _, arch := range []string{"amd64", "arm64"} {
		output := filepath.Join(root, "artifacts", "ze-"+arch)
		plan := daemonPlan(tc, arch, output, "ze_core ze_distro ze_bgp ze_ssh")
		if plan.output != output || plan.environ.GOOS != "linux" || plan.environ.GOARCH != arch || plan.environ.CGO {
			t.Fatalf("wrong daemon target: %#v", plan)
		}
		for _, required := range []string{"-trimpath", "-buildvcs=false", "ze_core ze_distro ze_bgp ze_ssh", tc.LDFlags(), output, "./cmd/ze"} {
			if !slices.Contains(plan.command, required) {
				t.Fatalf("daemon command omits %q: %v", required, plan.command)
			}
		}
		if !strings.HasPrefix(tc.LDFlags(), "-X main.version=nightly-26.51.40-dirty") {
			t.Fatal("preview identity must reach the linker")
		}
		if !strings.Contains(tc.LDFlags(), "-X main.commit="+tc.Commit) {
			t.Fatal("the preview commit must reach the linker")
		}
	}
}

// VALIDATES: a daemon with VPP is compiled with the tag that embeds the bundle
// and the overlay that provides it, before the package argument.
// PREVENTS: the tag without the bundle, which does not compile, and an overlay
// without the tag, which builds a daemon without VPP.
func TestDaemonWithVPPNamesItsOverlayAndTag(t *testing.T) {
	if got, want := vppTags("ze_core ze_distro"), "ze_core ze_distro ze_vpp_runtime"; got != want {
		t.Errorf("tags = %q, want %q", got, want)
	}
	plain := daemonPlan(parityToolchain(t.TempDir()), "arm64", "ze", vppTags("ze_core")).command
	command := withOverlay(plain, "/work/overlay.json")
	if got, want := command[2:4], []string{"-overlay", "/work/overlay.json"}; !slices.Equal(got, want) {
		t.Errorf("the option after the verb is %v, want %v", got, want)
	}
	if !slices.Equal(slices.Delete(slices.Clone(command), 2, 4), plain) {
		t.Errorf("the overlay changed the rest of the command: %v, want %v", command, plain)
	}
}

func TestPreviewEnvironmentRefusesAmbientOverlaysAndISATuning(t *testing.T) {
	got := previewEnvironment([]string{"PATH=/compiler", "GOFLAGS=-overlay=private.json", "GOAMD64=v4", "GOWORK=/private/go.work", "GOEXPERIMENT=rangefunc", "CGO_ENABLED=0"})
	for _, setting := range []string{"PATH=/compiler", "CGO_ENABLED=0", "GOFLAGS=-trimpath", "GOAMD64=v1", "GOWORK=off", "GOENV=off", "GOEXPERIMENT="} {
		if !slices.Contains(got, setting) {
			t.Fatalf("preview environment omits %s: %v", setting, got)
		}
	}
	for _, setting := range got {
		if strings.Contains(setting, "private") || setting == "GOAMD64=v4" {
			t.Fatalf("ambient input survived: %s", setting)
		}
	}
}
