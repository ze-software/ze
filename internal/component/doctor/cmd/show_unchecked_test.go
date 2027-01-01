// Design: docs/architecture/doctor-and-health-checks.md -- show doctor reports a check that has no answer
// Related: show.go -- collectDoctorChecksWithTimeouts and failedCheckDiagnostic, the code under test

package cmd

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// runtimeCheck declares one runtime check, with a code named after it.
func runtimeCheck(name string, order int) rpc.DoctorCheckDecl {
	return rpc.DoctorCheckDecl{
		Name: name, Phase: rpc.DoctorPhaseRuntime, Platforms: []string{"any"},
		Order: order, Codes: []string{"doctor-" + name},
	}
}

// TestShowDoctorNamesEachUncheckedCheck asks a real plugin for three checks while its
// handler never returns.
//
// VALIDATES: show doctor has one warning for each check, which says that it was not
// checked and why, with the restart as the fix, and no unchecked check owns its code.
// PREVENTS: a check that did not run being read as one that passed.
// Red when: the worker asks the hung plugin again, or show doctor drops the outcomes.
func TestShowDoctorNamesEachUncheckedCheck(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	srv := startDoctorTestServer(t, []doctorTestPlugin{{
		name:   "hung-three",
		checks: []rpc.DoctorCheckDecl{runtimeCheck("one", 1), runtimeCheck("two", 2), runtimeCheck("three", 3)},
		handle: func(string) ([]rpc.DoctorCheckDiagnostic, error) {
			<-release
			return nil, nil
		},
	}})

	answer := collectDoctorChecksWithTimeouts(srv, "", 100*time.Millisecond, 2*time.Second)

	require.Len(t, answer.diagnostics, 3)
	messages := make([]string, 0, len(answer.diagnostics))
	for _, row := range answer.diagnostics {
		assert.Equal(t, "doctor-plugin-unreachable", row.Code)
		assert.Equal(t, diagnostic.SeverityWarning, row.Severity)
		assert.Equal(t, "ze request plugin restart hung-three", row.Fix)
		messages = append(messages, row.Message)
	}
	assert.Equal(t, []string{
		"plugin hung-three doctor check one: not checked, because the plugin did not answer within 100ms",
		`plugin hung-three doctor check two: not checked, because the plugin did not answer its check "one" in time`,
		`plugin hung-three doctor check three: not checked, because the plugin did not answer its check "one" in time`,
	}, messages)
	assert.Empty(t, answer.codes, "a check with no answer owns its code")
}

// TestShowDoctorDoesNotRestartASlowPlugin asks a real plugin for six checks that each
// answer inside their own limit.
//
// VALIDATES: a check left over when the time of the plugin ran out names the command
// that shows what the plugin waits for.
// PREVENTS: show doctor telling an operator to restart a plugin that answers, which
// for a FIB plugin can interrupt the traffic.
// Red when: the batch has no limit, or its fix is the restart.
func TestShowDoctorDoesNotRestartASlowPlugin(t *testing.T) {
	checks := make([]rpc.DoctorCheckDecl, 0, 6)
	for i, name := range []string{"s-one", "s-two", "s-three", "s-four", "s-five", "s-six"} {
		checks = append(checks, runtimeCheck(name, i+1))
	}
	srv := startDoctorTestServer(t, []doctorTestPlugin{{
		name:   "slow-six",
		checks: checks,
		handle: func(string) ([]rpc.DoctorCheckDiagnostic, error) {
			<-time.After(300 * time.Millisecond)
			return nil, nil
		},
	}})

	answer := collectDoctorChecksWithTimeouts(srv, "", 500*time.Millisecond, 2*time.Second)

	require.NotEmpty(t, answer.diagnostics)
	assert.True(t, answer.codes["doctor-s-one"], "a check that answered owns its code")
	last := answer.diagnostics[len(answer.diagnostics)-1]
	assert.Equal(t, "doctor-plugin-unreachable", last.Code)
	assert.Equal(t, "plugin slow-six doctor check s-six: not checked, because the 1s for all the checks of the plugin ran out", last.Message)
	assert.Equal(t, "ze show system goroutines | limit plugin slow-six", last.Fix)
}

// TestDoctorLimitsCountEveryCheckOfAPlugin adds up the longest show doctor.
//
// VALIDATES: the wait for the worker, all the checks of a plugin and a whole drift
// sweep leave the other checks of show doctor ten seconds of an operator command.
// PREVENTS: a sum that counts one check for a plugin that declares nine.
// Red when: plugin.DoctorBatchChecks is 4 or more, or drift.SweepTimeout is over 35 seconds.
func TestDoctorLimitsCountEveryCheckOfAPlugin(t *testing.T) {
	require.Equal(t, plugin.DoctorPluginsTimeout, doctorQueueWait+plugin.DoctorBatchChecks*perCheckTimeout)
	require.LessOrEqual(t, plugin.DoctorPluginsTimeout+drift.SweepTimeout+10*time.Second, plugindispatch.DefaultHandlerTimeout)
}
