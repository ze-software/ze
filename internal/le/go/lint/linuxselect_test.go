// VALIDATES: the lint coverage claim owes exactly the files a Linux build of
// the matrix can select, judged from the file name and the //go:build line.
// PREVENTS: a Linux file left unlinted being read as a non-Linux one, and a
// file only another system selects turning the release lint red.
package golint

import (
	"runtime"
	"slices"
	"strings"
	"testing"
)

var zeArches = []string{"amd64", "arm64", "riscv64"}

// TestLinuxSelectableJudgesFileNameAndConstraint asks, for each shape of file
// the tree holds, whether a Linux build could select it. Method: the
// predicate alone, over names and constraint lines, with no file read.
func TestLinuxSelectableJudgesFileNameAndConstraint(t *testing.T) {
	cases := []struct {
		name       string
		file       string
		constraint string
		want       bool
	}{
		{name: "not-linux", file: "pkg/a/peer_other.go", constraint: "!linux", want: false},
		{name: "darwin-suffix", file: "pkg/a/peer_darwin.go", want: false},
		{name: "darwin-arch-suffix", file: "pkg/a/peer_darwin_arm64.go", want: false},
		{name: "bsd-only", file: "pkg/a/md5.go", constraint: "freebsd || openbsd", want: false},
		{name: "not-unix", file: "pkg/a/fallback.go", constraint: "!unix", want: false},
		{name: "arch-ze-does-not-build", file: "pkg/a/stub_wasm.go", want: false},
		{name: "linux-or-darwin", file: "pkg/a/peer.go", constraint: "linux || darwin", want: true},
		{name: "tag-gated-linux", file: "pkg/a/peer.go", constraint: "ze_bgp && linux", want: true},
		{name: "tag-no-pass-sets", file: "pkg/a/peer.go", constraint: "linux && ze_not_in_any_pass", want: true},
		{name: "negated-free-tag", file: "pkg/a/peer.go", constraint: "linux && !ze_core", want: true},
		{name: "cgo", file: "pkg/a/peer.go", constraint: "cgo && linux", want: true},
		{name: "linux-arch-suffix", file: "pkg/a/socket_linux_arm64.go", want: true},
		{name: "unconstrained", file: "pkg/a/peer.go", want: true},
		{name: "unconstrained-test", file: "pkg/a/peer_test.go", want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := linuxSelectable(tc.file, tc.constraint, zeArches)
			if err != nil {
				t.Fatalf("linuxSelectable(%q, %q) error: %v", tc.file, tc.constraint, err)
			}
			if got != tc.want {
				t.Fatalf("linuxSelectable(%q, %q) = %v, want %v", tc.file, tc.constraint, got, tc.want)
			}
		})
	}
}

// TestLinuxSelectableRefusesWhatItCannotJudge proves the predicate answers an
// error, never a guessed verdict, for a constraint it cannot parse, a matrix
// with no Linux architecture, and more free tags than it tries.
func TestLinuxSelectableRefusesWhatItCannotJudge(t *testing.T) {
	if _, err := linuxSelectable("pkg/a/peer.go", "linux &&", zeArches); err == nil {
		t.Errorf("an unparseable constraint was judged")
	}
	if _, err := linuxSelectable("pkg/a/peer.go", "linux", nil); err == nil {
		t.Errorf("a matrix with no Linux architecture was judged")
	}
	tags := make([]string, 0, freeTagsMax+1)
	for index := range freeTagsMax + 1 {
		tags = append(tags, "ze_t"+string(rune('a'+index)))
	}
	if _, err := linuxSelectable("pkg/a/peer.go", strings.Join(tags, " && "), zeArches); err == nil {
		t.Errorf("a constraint with %d free tags was judged", len(tags))
	}
}

// TestCoverageDropsOnlyFilesNoLinuxBuildSelects proves the coverage
// population loses an unwalked file only another system selects, keeps an
// unwalked file a Linux build could select so the claim names it, and keeps
// every walked file. Method: real files in a temporary root, read through
// buildConstraint as the planner reads them.
func TestCoverageDropsOnlyFilesNoLinuxBuildSelects(t *testing.T) {
	root := t.TempDir()
	writeLintFile(t, root, "pkg/a/peer_darwin.go", "package a\n")
	writeLintFile(t, root, "pkg/a/peer_other.go", "//go:build !linux\n\npackage a\n")
	writeLintFile(t, root, "pkg/a/peer_new.go", "//go:build linux && ze_not_in_any_pass\n\npackage a\n")
	writeLintFile(t, root, "pkg/a/peer.go", "package a\n")
	writeLintFile(t, root, "pkg/a/walked_other.go", "//go:build !linux\n\npackage a\n")
	tracked := map[string]bool{
		"pkg/a/peer_darwin.go": true, "pkg/a/peer_other.go": true, "pkg/a/peer_new.go": true,
		"pkg/a/peer.go": true, "pkg/a/walked_other.go": true,
	}
	seen := map[string]bool{"pkg/a/peer.go": true, "pkg/a/walked_other.go": true}
	runner := &Runner{root: root}
	if err := runner.dropNonLinux(tracked, seen, zeArches); err != nil {
		t.Fatalf("dropNonLinux: %v", err)
	}
	want := map[string]bool{"pkg/a/peer_new.go": true, "pkg/a/peer.go": true, "pkg/a/walked_other.go": true}
	if len(tracked) != len(want) {
		t.Fatalf("coverage population = %v, want %v", tracked, want)
	}
	for path := range want {
		if !tracked[path] {
			t.Errorf("coverage population lost %s: %v", path, tracked)
		}
	}
}

// TestLinuxArchesFollowTheMatrix proves the architectures tried are the ones
// the Linux passes build for, read from the matrix rather than listed again.
func TestLinuxArchesFollowTheMatrix(t *testing.T) {
	got := linuxArches(slices.Concat(basePasses(), flavorMatrix(nil)))
	for _, want := range append([]string{runtime.GOARCH}, zeArches...) {
		if !slices.Contains(got, want) {
			t.Errorf("linuxArches = %q, missing %q", got, want)
		}
	}
	if slices.Contains(got, "wasm") {
		t.Errorf("linuxArches = %q, holds an architecture only a non-Linux pass named", got)
	}
	nonLinux := []Flavor{{Name: "other", GOOS: "freebsd", GOARCH: "386"}}
	if arches := linuxArches(nonLinux); len(arches) != 0 {
		t.Errorf("linuxArches over a non-Linux pass = %q, want none", arches)
	}
	for _, flavor := range flavorMatrix(nil) {
		if flavor.GOOS != goosLinux {
			t.Errorf("flavor %s builds for %q; every lint flavor is a Linux build", flavor.Name, flavor.GOOS)
		}
	}
}
