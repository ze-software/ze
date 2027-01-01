// Design: docs/architecture/doctor-and-health-checks.md -- show doctor runs the drift sweep inside its own limit
// Related: show.go -- perCheckTimeout and doctorQueueWait, the waits before the sweep

package cmd

import (
	"testing"

	"github.com/stretchr/testify/require"

	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/drift"
)

// TestDoctorHasTimeForTheDriftSweep adds up what show doctor can wait for.
//
// VALIDATES: the checks of the plugins and then a whole drift sweep fit in the limit
// of an operator command, which show system drift and show system diagnostics have too.
// PREVENTS: a command that is cut off and reported as hung while the sweep still
// stops VPP.
// Red when: drift.SweepTimeout grows to 50 seconds or more.
func TestDoctorHasTimeForTheDriftSweep(t *testing.T) {
	require.Less(t, doctorQueueWait+perCheckTimeout+drift.SweepTimeout, plugindispatch.DefaultHandlerTimeout)
}
