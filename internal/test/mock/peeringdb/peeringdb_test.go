// Design: docs/architecture/testing/ci-format.md -- peeringdb mock signature test

package peeringdb

import "testing"

// Compile-time signature check: Run must be func([]string) int.
var _ func([]string) int = Run //nolint:staticcheck // intentional type annotation for signature verification

func TestRunRegistered(t *testing.T) {
	t.Parallel()
	if code := Run([]string{"--no-such-flag"}); code == 0 {
		t.Fatal("Run with unknown flag returned 0, want non-zero")
	}
}
