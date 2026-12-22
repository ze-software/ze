// Design: docs/contributing/running-commands.md -- "One verify at a time", the core share of a job
// Related: process.go -- shareEnvironment

package job

import (
	"slices"
	"strconv"
	"testing"

	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
)

// TestATypedGoCommandGetsOneCoreShare covers a Go command typed after
// `./le job run`.
//
// VALIDATES: a go test gets the GOMAXPROCS and -p a native action's test run
// gets, a GOMAXPROCS the caller exported stands, and a command that compiles
// nothing keeps its environment whole.
// PREVENTS: a job that holds one slot of four using every core.
func TestATypedGoCommandGetsOneCoreShare(t *testing.T) {
	procs := gotoolchain.CoresPerJob()
	inherited := []string{"PATH=/keep", "GOFLAGS=-mod=vendor"}
	want := []string{
		"PATH=/keep", "GOFLAGS=-mod=vendor", "GOMAXPROCS=" + strconv.Itoa(procs),
		"GOFLAGS=-mod=vendor -trimpath -p=" + strconv.Itoa(gotoolchain.PackagesPerJob(procs)),
	}
	if got := shareEnvironment([]string{"go", "test", "./x"}, inherited); !slices.Equal(got, want) {
		t.Errorf("go test: %q, want %q", got, want)
	}
	sized := []string{"GOFLAGS=-mod=vendor", "GOMAXPROCS=3"}
	if got := shareEnvironment([]string{"go", "test", "./x"}, sized); !slices.Equal(got, sized) {
		t.Errorf("a caller's own GOMAXPROCS was changed: %q", got)
	}
	for _, argv := range [][]string{{"sh", "-c", "go test ./x"}, {"go", "env"}} {
		if got := shareEnvironment(argv, inherited); !slices.Equal(got, inherited) {
			t.Errorf("%q: %q, want the environment unchanged", argv, got)
		}
	}
}
