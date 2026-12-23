// Design: docs/architecture/gtsm.md -- a test that starts a reactor writes no GTSM kernel state
// Related: recovery_delivery_integration_test.go -- the tests that start a reactor
package process_test

import (
	"testing"

	"github.com/ze-software/ze/internal/component/gtsm"
)

// keepGTSMFromKernel keeps the GTSM publications of a reactor that t starts out of
// the kernel of this machine, until the cleanups registered after it have run.
func keepGTSMFromKernel(t *testing.T) {
	t.Helper()
	t.Cleanup(gtsm.KeepFromKernelForTest())
}
