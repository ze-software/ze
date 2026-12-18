// Design: docs/architecture/core-design.md -- the cores a vet over many packages gets

package gotoolchain

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
)

// TestOnlyAVetOverManyPackagesGetsTheVetJobs reads the environments the two
// children get.
// VALIDATES: the count ZE_VET_JOBS names is the GOMAXPROCS of VetEnvironment, a
// test run of the same toolchain keeps Procs, and a value that is no count is
// refused.
// PREVENTS: `./le rfc check` compiling on one core of a runner it has to itself
// (verify run 50361754971 stopped it at 15 minutes), and the count widening
// every test run with it.
func TestOnlyAVetOverManyPackagesGetsTheVetJobs(t *testing.T) {
	t.Cleanup(env.ResetCache)
	t.Setenv(vetJobsVariable, "4")
	env.ResetCache()
	chain := Toolchain{Root: "/x", Procs: 1}
	vet, err := chain.VetEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	if got := lastGoMaxProcs(vet); got != "4" {
		t.Errorf("the vet gets GOMAXPROCS=%q, want 4", got)
	}
	if got := lastGoMaxProcs(chain.Environment(EnvOptions{Test: true, Procs: true})); got != "1" {
		t.Errorf("a test run gets GOMAXPROCS=%q, want 1", got)
	}

	t.Setenv(vetJobsVariable, "every")
	env.ResetCache()
	if _, err := chain.VetEnvironment(); err == nil {
		t.Error("VetEnvironment took \"every\" as a worker count")
	}
}

// lastGoMaxProcs answers the value a child sees: os/exec keeps the last of
// duplicate keys.
func lastGoMaxProcs(environ []string) string {
	last := ""
	for _, entry := range environ {
		if value, found := strings.CutPrefix(entry, "GOMAXPROCS="); found {
			last = value
		}
	}
	return last
}
