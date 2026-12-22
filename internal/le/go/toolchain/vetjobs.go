// Design: docs/architecture/core-design.md -- the cores a vet over many packages gets
// Overview: gotoolchain.go -- the toolchain environment this one derives from

package gotoolchain

import "github.com/ze-software/ze/internal/core/env"

// VetJobsKey is the GOMAXPROCS of a `go vet` over many packages.
const VetJobsKey = "ze.vet.jobs"

// The spellings the verify workflow sets the two worker counts under.
const (
	lintJobsVariable = "ZE_LINT_JOBS"
	vetJobsVariable  = "ZE_VET_JOBS"
)

// vetJobsEntry overrides the one-job core share for a vet over many packages,
// the one `./le rfc check` runs. Vet compiles what its packages import before it
// type-checks them, so from an empty build cache it is a compile of much of the
// module: one core of a 4-core GitHub runner did not finish it in 15 minutes
// (verify run 50361754971). The workflow names the runner's cores here, for the
// reason lintJobsEntry gives; a shared development machine leaves it unset.
var vetJobsEntry = env.MustRegister(env.EnvEntry{
	Key:         VetJobsKey,
	Type:        typeString,
	Default:     "",
	Description: "the GOMAXPROCS a vet over many packages gets; one job's core share when unset",
	Aliases:     []string{vetJobsVariable},
	Private:     true,
})

// VetEnvironment answers the environment of a `go vet` over many packages: a
// test run's, with the count ZE_VET_JOBS names as its GOMAXPROCS. It refuses a
// value that is not a worker count.
func (t Toolchain) VetEnvironment() ([]string, error) {
	jobs, err := jobsFrom(vetJobsVariable, env.Get(vetJobsEntry.Aliases[0]))
	if err != nil {
		return nil, err
	}
	t.Procs = jobs
	return t.Environment(EnvOptions{Test: true, Procs: true, Packages: jobs}), nil
}
