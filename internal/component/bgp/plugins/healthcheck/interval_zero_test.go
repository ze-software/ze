// Design: docs/architecture/bgp/healthcheck-plugin.md -- a probe with interval 0 goes dormant once its state is decided
// Related: healthcheck.go -- runProbe, enterEnd and decidedState under test
// Related: doctor.go -- probeDownFinding under test
// Related: watchdog_dispatch_test.go -- refusingDispatch, the bgp-watchdog these tests answer with

package healthcheck

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// probeInState answers whether rp shows state.
func probeInState(rp *runningProbe, state State) func() bool {
	return func() bool { return State(rp.fsmState.Load()) == state }
}

// requireRollup checks the counts that both rollup views of
// show bgp healthcheck answer, and the health that | status derives from them.
func requireRollup(t *testing.T, mgr *probeManager, up, down, disabled int) {
	t.Helper()
	for _, view := range []string{pipeOpStatus, pipeOpSummary} {
		status, data, err := mgr.handleCommandWithPipes(cmdShowHealthcheck, nil, []sdk.PipeOperation{{Name: view}})
		require.NoError(t, err)
		require.Equal(t, statusDone, status)
		counts, isMap := data.(map[string]any)
		require.True(t, isMap, "| %s answers %T", view, data)
		assert.Equal(t, up, counts["probes-up"], "| %s probes-up", view)
		assert.Equal(t, down, counts["probes-down"], "| %s probes-down", view)
		assert.Equal(t, disabled, counts["probes-disabled"], "| %s probes-disabled", view)
		if view == pipeOpStatus {
			assert.Equal(t, down == 0, counts["healthy"], "| status healthy")
		}
	}
}

// TestIntervalZeroProbeStoppedWhileRising stops a probe after its first
// success of two, with its second check an hour away.
//
// VALIDATES: stopping the probe ends the wait for the next check, and the only
// command it sends is its exit withdraw.
// PREVENTS: a reload held for up to fast-interval, and an announce from a probe
// that never reached UP.
func TestIntervalZeroProbeStoppedWhileRising(t *testing.T) {
	d := newRefusingDispatch(0)
	mgr := newTestManager()
	mgr.dispatchFn = d.dispatch
	mgr.applyConfig([]ProbeConfig{{
		Name: testProbeDNS, Command: "true", Group: testGroupDNS,
		Interval: 0, FastInterval: 3600, Timeout: 5, Rise: 2, Fall: 2, UpMetric: 100,
	}})
	rp := runningProbeNamed(mgr, testProbeDNS)
	require.NotNil(t, rp)
	waitFor(t, "RISING", probeInState(rp, StateRising))

	mgr.applyConfig(nil)
	select {
	case <-rp.done:
	case <-time.After(10 * time.Second):
		t.Fatal("the stopped probe waited for its next check")
	}
	assert.Equal(t, cmdWithdraw+" if-exists name "+testGroupDNS, d.next(t, "its exit withdraw"))
	assert.Empty(t, d.sent, "more commands")
}

// TestIntervalZeroProbeThatFlapsBeforeItDecides fails the second check of a
// probe that needs two successes or two failures in a row.
//
// VALIDATES: the checks go on through RISING, FALLING and RISING until UP is
// reached, UP is announced, and only then the probe goes to END.
// PREVENTS: a probe that goes dormant undecided, whose route never moves.
func TestIntervalZeroProbeThatFlapsBeforeItDecides(t *testing.T) {
	runs := filepath.Join(t.TempDir(), "runs")
	d := newRefusingDispatch(0)
	mgr := newTestManager()
	mgr.dispatchFn = d.dispatch
	mgr.applyConfig([]ProbeConfig{{
		Name:    testProbeDNS,
		Command: "echo run >> '" + runs + "'; test \"$(grep -c run '" + runs + "')\" -ne 2",
		Group:   testGroupDNS, Interval: 0, FastInterval: 1, Timeout: 5, Rise: 2, Fall: 2, UpMetric: 100,
	}})
	rp := runningProbeNamed(mgr, testProbeDNS)
	require.NotNil(t, rp)

	assert.Equal(t, cmdAnnounce+" med 100 name "+testGroupDNS, d.next(t, "its first command"))
	waitFor(t, "END", probeInState(rp, StateEnd))
	content, err := os.ReadFile(runs)
	require.NoError(t, err)
	assert.Equal(t, "run\nrun\nrun\nrun\n", string(content), "success, failure, success, success")
	assert.Empty(t, d.sent, "more commands")

	mgr.applyConfig(nil)
	<-rp.done
}

// TestDormantProbeKeepsTheStateItDecided lets a probe decide DOWN and go
// dormant, then repairs its service and resets it.
//
// VALIDATES: the row shows END, the probe counts as down, show doctor reports
// it with the reset that checks it again, and the reset forgets the old state.
// PREVENTS: a failed service that | status calls healthy once its probe is
// dormant, and a repaired one that stays reported.
func TestDormantProbeKeepsTheStateItDecided(t *testing.T) {
	service := filepath.Join(t.TempDir(), "service")
	d := newRefusingDispatch(0)
	mgr := newTestManager()
	mgr.dispatchFn = d.dispatch
	mgr.applyConfig([]ProbeConfig{{
		Name: testProbeDNS, Command: "test -f '" + service + "'", Group: testGroupDNS,
		Interval: 0, FastInterval: 1, Timeout: 5, Rise: 1, Fall: 3, UpMetric: 100, WithdrawOnDown: true,
	}})
	rp := runningProbeNamed(mgr, testProbeDNS)
	require.NotNil(t, rp)

	assert.Equal(t, cmdWithdraw+" name "+testGroupDNS, d.next(t, "the withdraw of DOWN"))
	waitFor(t, "END", probeInState(rp, StateEnd))
	assert.Equal(t, stateName(StateEnd), showRows(t, mgr)[0]["state"])
	requireRollup(t, mgr, 0, 1, 0)
	findings, err := mgr.doctorCheck(healthcheckRuntimeDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPHealthcheckDown, findings[0].Code)
	assert.Contains(t, findings[0].Message, "is in state END, reached from DOWN (last failure: ")
	assert.Contains(t, findings[0].Message, "routes in watchdog group hc-dns are withdrawn.")
	assert.Contains(t, findings[0].Message, "run ze clear bgp healthcheck dns to check it again")
	assert.Equal(t, "ze clear bgp healthcheck dns", findings[0].Fix)

	require.NoError(t, os.WriteFile(service, nil, 0o600))
	status, _, err := mgr.handleCommand(cmdClearHealthcheck, []string{testProbeDNS})
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	assert.Equal(t, cmdWithdraw+" if-exists name "+testGroupDNS, d.next(t, "the exit withdraw of the old probe"))
	assert.Equal(t, cmdAnnounce+" med 100 name "+testGroupDNS, d.next(t, "the announce of the new one"))
	restarted := runningProbeNamed(mgr, testProbeDNS)
	waitFor(t, "END again", probeInState(restarted, StateEnd))
	requireRollup(t, mgr, 1, 0, 0)
	findings, err = mgr.doctorCheck(healthcheckRuntimeDoctorName)
	require.NoError(t, err)
	assert.Empty(t, findings, "the service is repaired")

	mgr.applyConfig(nil)
	<-restarted.done
}

// TestDisabledIntervalZeroProbeRunsNoCheck disables a probe whose interval is 0
// and refuses its first command.
//
// VALIDATES: the refused command comes again after fast-interval, the probe
// goes to END counted as disabled, and its check never runs.
// PREVENTS: a disabled service that is checked, or that reads as down.
func TestDisabledIntervalZeroProbeRunsNoCheck(t *testing.T) {
	ran := filepath.Join(t.TempDir(), "ran")
	d := newRefusingDispatch(1)
	mgr := newTestManager()
	mgr.dispatchFn = d.dispatch
	mgr.applyConfig([]ProbeConfig{{
		Name: testProbeDNS, Command: "touch '" + ran + "'; false", Group: testGroupDNS, Disable: true,
		Interval: 0, FastInterval: 1, Timeout: 5, Rise: 1, Fall: 1, DisabledMetric: 500,
	}})
	rp := runningProbeNamed(mgr, testProbeDNS)
	require.NotNil(t, rp)

	owed := cmdAnnounce + " med 500 name " + testGroupDNS
	assert.Equal(t, owed, d.next(t, "its first command"))
	assert.Equal(t, owed, d.next(t, "the refused command again"))
	waitFor(t, "END", probeInState(rp, StateEnd))
	requireRollup(t, mgr, 0, 0, 1)
	findings, err := mgr.doctorCheck(healthcheckRuntimeDoctorName)
	require.NoError(t, err)
	assert.Empty(t, findings, "a disabled probe is no fault")
	assert.False(t, fileExists(ran), "the check ran")

	mgr.applyConfig(nil)
	<-rp.done
}

// TestRefusedDownProbeStaysDown keeps the command of a probe that decided DOWN
// refused.
//
// VALIDATES: the probe shows DOWN, not END, for as long as its route did not
// move, and the finding names DOWN as the state.
// PREVENTS: the text for a dormant probe on one that is still working.
func TestRefusedDownProbeStaysDown(t *testing.T) {
	d := newRefusingDispatch(math.MaxInt64)
	mgr := newTestManager()
	mgr.dispatchFn = d.dispatch
	mgr.applyConfig([]ProbeConfig{{
		Name: testProbeDNS, Command: "false", Group: testGroupDNS,
		Interval: 0, FastInterval: 3600, Timeout: 5, Rise: 1, Fall: 1, WithdrawOnDown: true,
	}})
	rp := runningProbeNamed(mgr, testProbeDNS)
	require.NotNil(t, rp)

	d.next(t, "the withdraw of DOWN")
	waitFor(t, "the refusal", func() bool { return rp.standingWatchdogFailure() != "" })
	assert.Equal(t, stateName(StateDown), showRows(t, mgr)[0]["state"])
	requireRollup(t, mgr, 0, 1, 0)
	findings, err := mgr.doctorCheck(healthcheckRuntimeDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 2, "the DOWN probe and its refused command")
	assert.Equal(t, codeDoctorBGPHealthcheckDown, findings[0].Code)
	assert.Contains(t, findings[0].Message, "is in state DOWN (last failure: ")
	assert.NotContains(t, findings[0].Message, "checks are over")

	mgr.applyConfig(nil)
	<-rp.done
}
