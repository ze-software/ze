// VALIDATES: spec-release-build AC-11 — ReleasePlan produces deterministic
// compiler invocations with -trimpath, -buildvcs=false, -mod=vendor (when
// vendor/ is present), daemon feature tags, stamped version/commit/date
// ldflags, CGO_ENABLED=0, microarchitecture pins, and isolated build
// environments free of ambient host Go settings.
// PREVENTS: non-reproducible release binaries leaking host paths, host VCS
// metadata, ambient GOAMD64/GOEXPERIMENT/GOWORK settings, or cold caches.
package buildcompile

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
)

func TestReleasePlanFlagsAndPinnedEnv(t *testing.T) {
	srcDir := t.TempDir()
	cacheRoot := filepath.Join(t.TempDir(), "checkout")
	if err := os.Mkdir(filepath.Join(srcDir, "vendor"), 0o755); err != nil {
		t.Fatalf("mkdir vendor: %v", err)
	}

	tc := gotoolchain.Toolchain{
		Root:      srcDir,
		Version:   "26.49.41",
		Commit:    "0123456789ab",
		BuildDate: "2026-12-03T10:00:00Z",
	}
	target := ReleaseTarget{
		GOOS:      "linux",
		GOARCH:    "amd64",
		GOAMD64:   "v1",
		CacheRoot: cacheRoot,
	}
	outPath := filepath.Join(t.TempDir(), "ze")
	tags := "ze_core ze_distro ze_bgp"

	plan, err := ReleasePlan(tc, srcDir, target, outPath, tags)
	if err != nil {
		t.Fatalf("ReleasePlan(vendored): %v", err)
	}
	if plan.Action != "release-linux-amd64" {
		t.Errorf("Action = %q, want release-linux-amd64", plan.Action)
	}
	if plan.Output != outPath {
		t.Errorf("Output = %q, want %q", plan.Output, outPath)
	}
	wantCmd := []string{
		"go", "build",
		"-mod=vendor",
		"-tags", tags,
		"-trimpath",
		"-buildvcs=false",
		"-ldflags", tc.LDFlags(),
		"-o", outPath,
		"./cmd/ze",
	}
	if !slices.Equal(plan.Command, wantCmd) {
		t.Errorf("Command = %v\nwant      %v", plan.Command, wantCmd)
	}

	over := tc.Overrides(plan.Environ)
	for _, want := range []string{
		"GOCACHE=" + gotoolchain.GoCache(cacheRoot),
		"CGO_ENABLED=0",
		"GOOS=linux",
		"GOARCH=amd64",
		"GOAMD64=v1",
	} {
		if !slices.Contains(over, want) {
			t.Errorf("Overrides missing %q: %v", want, over)
		}
	}

	// Without vendor/, -mod=vendor is omitted.
	noVendorDir := t.TempDir()
	noVendorPlan, err := ReleasePlan(tc, noVendorDir, target, outPath, tags)
	if err != nil {
		t.Fatalf("ReleasePlan(no vendor): %v", err)
	}
	if slices.Contains(noVendorPlan.Command, "-mod=vendor") {
		t.Errorf("Command unexpectedly carried -mod=vendor without vendor dir: %v", noVendorPlan.Command)
	}
}

// VALIDATES: the tag that embeds VPP reaches the compiler as a tag of its own.
// PREVENTS: a comma inside the space-separated daemon list, which go refuses,
// so no Linux release target with VPP could compile.
func TestReleaseTagsAddsTheVPPTagAsItsOwnTag(t *testing.T) {
	got := releaseTags("ze_core ze_distro ze_bgp", []string{"ze_vpp_runtime"})
	if want := "ze_core ze_distro ze_bgp ze_vpp_runtime"; got != want {
		t.Errorf("releaseTags = %q, want %q", got, want)
	}
	if got := releaseTags("ze_core ze_bgp", nil); got != "ze_core ze_bgp" {
		t.Errorf("releaseTags without extra tags = %q, want the daemon tags unchanged", got)
	}
}

func TestReleaseEnvironmentIsolatesAmbientSettings(t *testing.T) {
	ambient := []string{
		"PATH=/usr/bin",
		"CGO_ENABLED=0",
		"GOOS=darwin",
		"GOARCH=arm64",
		"GOFLAGS=-overlay=host.json",
		"GOWORK=/tmp/go.work",
		"GOENV=/tmp/go.env",
		"GOEXPERIMENT=rangefunc",
		"GOAMD64=v4",
		"GOARM64=v9.0",
	}
	got := releaseEnvironment(ambient, ReleaseTarget{
		GOOS:    "darwin",
		GOARCH:  "arm64",
		GOARM64: "v8.0",
	})
	for _, want := range []string{
		"PATH=/usr/bin",
		"CGO_ENABLED=0",
		"GOOS=darwin",
		"GOARCH=arm64",
		"GOFLAGS=-trimpath",
		"GOWORK=off",
		"GOENV=off",
		"GOEXPERIMENT=",
		"GOARM64=v8.0",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("releaseEnvironment missing %q: %v", want, got)
		}
	}
	for _, entry := range got {
		if strings.Contains(entry, "host.json") || entry == "GOAMD64=v4" || entry == "GOARM64=v9.0" {
			t.Errorf("ambient setting leaked into releaseEnvironment: %q", entry)
		}
	}
}
