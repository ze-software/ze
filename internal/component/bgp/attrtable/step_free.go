//go:build !race && !debug

// Design: docs/architecture/pool-architecture.md -- Design decisions: a released value is not freed at once
// Related: step.go -- the steps
// Related: step_stop.go -- the same type in a race or a debug build

package attrtable

// stops is nothing outside a race or a debug build.
type stops struct{}

func (*stops) at(step) {}
