// Design: docs/architecture/gtsm.md -- a test that starts a reactor writes no GTSM kernel state

package integration

import (
	"os"
	"testing"

	"github.com/ze-software/ze/internal/component/gtsm"
)

// TestMain keeps the GTSM publications of every reactor these tests start out of
// the kernel of this machine. It never restores: the process ends with the tests.
func TestMain(m *testing.M) {
	gtsm.KeepFromKernelForTest()
	os.Exit(m.Run())
}
