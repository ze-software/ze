// Design: docs/architecture/doctor-and-health-checks.md -- a check whose fix depends on the data plane
// Related: dataplane_verdict.go -- ResolvePrimaryDataPlane, the one reader of the selector

package config

// PrimaryDataPlaneIs reports whether tree puts the interfaces on plane, one of
// the values of `interface backend`. A doctor check asks it before it names a
// fix that only one data plane has.
//
// It answers false when the plane cannot be read, because a check that cannot
// tell keeps its usual words. ErrNoPrimaryDataPlane means the build offers no
// data plane to choose, and every other error is reported by the data-plane
// verdict (dataplane_verdict.go) at commit and by `ze doctor`.
//
// tree MUST NOT change during the call. Safe for concurrent use otherwise.
func PrimaryDataPlaneIs(tree *Tree, plane string) bool {
	schema, err := YANGSchema()
	// refuse-by-default: guards dataPlaneDoctorCheck -- it reports a schema that does not load as an error, and here false only keeps a check's usual fix
	if err != nil {
		return false
	}
	configured, err := ResolvePrimaryDataPlane(tree, schema)
	return err == nil && configured == plane
}
