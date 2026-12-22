// Design: docs/contributing/running-commands.md -- "One verify at a time", the core share of a job
// Related: gotoolchain.go -- PackageShare, PackagesPerJob

package gotoolchain

import (
	"strings"
	"testing"
)

// TestCappedCommandsBoundTheirPackages covers the -p a capped Go command gets.
//
// VALIDATES: a command with the GOMAXPROCS cap runs half that many packages at
// once and never fewer than one, a -p the caller set stands, a named count is
// used as it is, and an uncapped command gets no -p.
// PREVENTS: one job of eight cores starting eight processes of eight threads.
func TestCappedCommandsBoundTheirPackages(t *testing.T) {
	for _, test := range []struct {
		name      string
		procs     int
		inherited string
		opts      EnvOptions
		want      string
	}{
		{"eight cores", 8, "-mod=mod", EnvOptions{Procs: true}, "-mod=mod -trimpath -p=4"},
		{"one core", 1, "-mod=mod", EnvOptions{Procs: true}, "-mod=mod -trimpath -p=1"},
		{"the caller's own", 8, "-p=2", EnvOptions{Procs: true}, "-p=2 -trimpath"},
		{"a named count", 8, "-mod=mod", EnvOptions{Procs: true, Packages: 8}, "-mod=mod -trimpath -p=8"},
		{"uncapped", 8, "-mod=mod", EnvOptions{}, "-mod=mod -trimpath"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("GOFLAGS", test.inherited)
			got := ""
			for _, entry := range (Toolchain{Root: t.TempDir(), Procs: test.procs}).Environment(test.opts) {
				if value, found := strings.CutPrefix(entry, "GOFLAGS="); found {
					got = value
				}
			}
			if got != test.want {
				t.Errorf("GOFLAGS = %q, want %q", got, test.want)
			}
		})
	}
}
