// Design: docs/architecture/bgp/healthcheck-plugin.md -- the watchdog commands a probe sends
// Related: healthcheck.go -- dispatchStateAction and dispatchCommand under test
// Related: doctor.go -- reportWatchdogDispatchFailed and the runtime finding under test

package healthcheck

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"

	_ "github.com/ze-software/ze/internal/component/bgp/plugins/watchdog/yang" // init() registers ze-watchdog-cmd
)

// errNoGroup is the refusal bgp-watchdog answers for a group no peer carries.
var errNoGroup = opererr.New("no watchdog group is named hc-dns",
	"no peer configures a group and no process gave one a route, so no route moved",
	"bgp { peer <peer> { update { watchdog { name hc-dns; } } } }")

// TestGroupNamedLikeAKeywordReachesTheWatchdog sends the command of every
// state for groups named like the keywords of the watchdog commands.
//
// VALIDATES: bgp-watchdog reads the group and the MED the probe has, whatever
// the group is called, and only the exit withdraw accepts a missing group.
// PREVENTS: a group called peer, name or if-exists being read as that keyword,
// so the probe's route never moves.
// METHOD: record what dispatchStateAction sends, and bind it with the model
// bgp-watchdog binds it with (command.ValidateModelArgs over its YANG).
func TestGroupNamedLikeAKeywordReachesTheWatchdog(t *testing.T) {
	cases := []struct {
		state          State
		withdrawOnDown bool
		command        string
		med            string
		ifExists       bool
	}{
		{state: StateUp, command: cmdAnnounce, med: "100"},
		{state: StateDown, command: cmdAnnounce, med: "1000"},
		{state: StateDown, withdrawOnDown: true, command: cmdWithdraw},
		{state: StateDisabled, command: cmdAnnounce, med: "500"},
		{state: StateDisabled, withdrawOnDown: true, command: cmdWithdraw},
		{state: StateExit, command: cmdWithdraw, ifExists: true},
	}
	for _, group := range []string{"peer", "name", "if-exists", "med", "hc-dns"} {
		t.Run(group, func(t *testing.T) {
			var sent dispatchCall
			mgr := newTestManager()
			mgr.dispatchFn = func(_ context.Context, line string, args []string, peer string) (string, json.RawMessage, error) {
				sent = dispatchCall{command: line, args: args, peer: peer}
				return statusDone, nil, nil
			}
			for _, tc := range cases {
				rp := &runningProbe{config: ProbeConfig{
					Name: "dns", Group: group, WithdrawOnDown: tc.withdrawOnDown,
					UpMetric: 100, DownMetric: 1000, DisabledMetric: 500,
				}}
				mgr.dispatchStateAction(t.Context(), rp, tc.state)
				require.Equal(t, tc.command, sent.command, "state %s", stateName(tc.state))

				words, err := command.ValidateModelArgs(sent.command, sent.args, nil)
				require.NoError(t, err, "%s %q", sent.command, sent.args)
				name, _ := words.Keyed("name")
				assert.Equal(t, group, name, "%s %q", sent.command, sent.args)
				med, _ := words.Keyed("med")
				assert.Equal(t, tc.med, med, "%s %q", sent.command, sent.args)
				assert.Equal(t, tc.ifExists, words.Flag("if-exists"), "%s %q", sent.command, sent.args)
				assert.Empty(t, words.PositionalTokens(), "%s %q", sent.command, sent.args)
			}
		})
	}
}

// TestWatchdogFailureReportedOncePerStateChange repeats a refused command in
// two states, then lets one through.
//
// VALIDATES: each state raises one event however often its command is refused,
// the runtime doctor check reports the refusal until a command is carried out,
// and a refusal after that is a new event.
// PREVENTS: a probe whose group has no pool reporting its refusal at every
// interval, and the fault leaving show doctor while it stands.
func TestWatchdogFailureReportedOncePerStateChange(t *testing.T) {
	pub, q := startTestIssueQueue(t)
	mgr := newTestManager()
	mgr.issues = q
	refuse := true
	mgr.dispatchFn = func(_ context.Context, _ string, _ []string, _ string) (string, json.RawMessage, error) {
		if refuse {
			return "", nil, errNoGroup
		}
		return statusDone, nil, nil
	}
	rp := &runningProbe{config: ProbeConfig{Name: testProbeDNS, Group: testGroupDNS, UpMetric: 100, WithdrawOnDown: true}}
	mgr.probes[testProbeDNS] = rp
	repeat := func(state State) {
		for range 3 {
			mgr.dispatchStateAction(t.Context(), rp, state)
		}
		q.Flush()
	}

	rp.enterState(StateUp)
	repeat(StateUp)
	issues := pub.issues()
	require.Len(t, issues, 1, "one event for the UP state")
	assert.Equal(t, codeDoctorBGPHealthcheckWatchdogFailed, issues[0].Code)
	assert.Contains(t, issues[0].Message, "no watchdog group is named hc-dns")
	assert.NotContains(t, issues[0].Message, "\n", "the report has a fix of its own")

	rp.enterState(StateFalling)
	rp.enterState(StateUp)
	repeat(StateUp)
	require.Len(t, pub.issues(), 2, "one more event after a state change")

	findings, err := mgr.doctorCheck(healthcheckRuntimeDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPHealthcheckWatchdogFailed, findings[0].Code)
	assert.Contains(t, findings[0].Message, "no watchdog group is named hc-dns")
	assert.Equal(t, fixShowHealthcheckPrefix+testProbeDNS, findings[0].Fix)

	refuse = false
	repeat(StateUp)
	require.Len(t, pub.issues(), 2, "a command carried out raises nothing")
	findings, err = mgr.doctorCheck(healthcheckRuntimeDoctorName)
	require.NoError(t, err)
	assert.Empty(t, findings, "a command carried out clears the finding")

	refuse = true
	repeat(StateUp)
	assert.Len(t, pub.issues(), 3, "a refusal after a success is a new event")
}

// TestProbeLoopReportsARefusedCommandOnce runs a probe that stays UP and
// repeats its announce at every interval, with every command refused.
//
// VALIDATES: the probe loop keeps sending, so a pool added later is announced,
// and reports the refusal once while the state does not change.
// PREVENTS: the loop starting a new report at each interval.
func TestProbeLoopReportsARefusedCommandOnce(t *testing.T) {
	pub, q := startTestIssueQueue(t)
	sent := make(chan string, 64)
	mgr := newTestManager()
	mgr.issues = q
	mgr.dispatchFn = func(_ context.Context, line string, _ []string, _ string) (string, json.RawMessage, error) {
		sent <- line
		return "", nil, errNoGroup
	}
	mgr.applyConfig([]ProbeConfig{{
		Name: testProbeDNS, Command: "true", Group: testGroupDNS,
		Interval: 1, FastInterval: 1, Timeout: 5, Rise: 1, Fall: 1, UpMetric: 100,
	}})
	rp := runningProbeNamed(mgr, testProbeDNS)
	require.NotNil(t, rp)

	for range 3 {
		select {
		case line := <-sent:
			assert.Equal(t, cmdAnnounce, line)
		case <-time.After(10 * time.Second):
			t.Fatal("the probe stopped sending its announce")
		}
	}
	// The third command was sent, so the first two were reported or dropped.
	q.Flush()
	issues := pub.issues()
	require.Len(t, issues, 1)
	assert.Equal(t, rpc.ReportError, issues[0].Severity)

	mgr.applyConfig(nil)
	<-rp.done
}

// refusingDispatch stands in for a bgp-watchdog whose group has no pool for
// the first refusals commands, and has one after them.
type refusingDispatch struct {
	refusals int64
	received atomic.Int64
	sent     chan string // every command received, as "command args..."
}

func newRefusingDispatch(refusals int64) *refusingDispatch {
	return &refusingDispatch{refusals: refusals, sent: make(chan string, 64)}
}

func (d *refusingDispatch) dispatch(_ context.Context, line string, args []string, _ string) (string, json.RawMessage, error) {
	d.sent <- strings.Join(append([]string{line}, args...), " ")
	if d.received.Add(1) <= d.refusals {
		return "", nil, errNoGroup
	}
	return statusDone, nil, nil
}

// next answers the next command received, and fails the test when none comes.
func (d *refusingDispatch) next(t *testing.T, what string) string {
	t.Helper()
	select {
	case line := <-d.sent:
		return line
	case <-time.After(10 * time.Second):
		t.Fatalf("the probe did not send %s", what)
		return ""
	}
}

// quietProbe is a probe that repeats no command while its state stands.
type quietProbe struct {
	name   string
	config ProbeConfig
	owed   string // the command the state it reaches owes
}

// quietProbes lists the modes that send a command once per state: debounce, an
// administrative disable, and the checks of interval 0.
func quietProbes() []quietProbe {
	base := ProbeConfig{
		Name: testProbeDNS, Command: "true", Group: testGroupDNS,
		Interval: 1, FastInterval: 1, Timeout: 5, Rise: 1, Fall: 1,
		UpMetric: 100, DownMetric: 1000, DisabledMetric: 500, WithdrawOnDown: true,
	}
	debounceUp := base
	debounceUp.Debounce = true
	debounceDown := debounceUp
	debounceDown.Command = "false"
	disabled := base
	disabled.Disable = true
	disabledMetric := disabled
	disabledMetric.WithdrawOnDown = false
	singleUp := base
	singleUp.Interval = 0
	singleUp.Rise, singleUp.Fall = 2, 2 // a second check is needed to decide
	singleDown := singleUp
	singleDown.Command = "false"

	announceUp := cmdAnnounce + " med 100 name " + testGroupDNS
	withdraw := cmdWithdraw + " name " + testGroupDNS
	return []quietProbe{
		{name: "debounce up", config: debounceUp, owed: announceUp},
		{name: "debounce down", config: debounceDown, owed: withdraw},
		{name: "disabled", config: disabled, owed: withdraw},
		{name: "disabled metric", config: disabledMetric, owed: cmdAnnounce + " med 500 name " + testGroupDNS},
		{name: "single check up", config: singleUp, owed: announceUp},
		{name: "single check down", config: singleDown, owed: withdraw},
	}
}

// TestRefusedCommandIsSentAgainUntilCarriedOut refuses the first two commands
// of a probe whose state does not change, then lets the third one through, as
// a reload that adds the pool does.
//
// VALIDATES: the command the state owes is sent again until it is carried out,
// then no more; the refusals raise one event, and the doctor finding clears.
// PREVENTS: a healthy service staying unannounced, and a failed or disabled
// one staying announced, when its pool arrives after the state was reached.
// MUTATION: in runProbe, drop the standingWatchdogFailure test of the dispatch
// condition (debounce cases), the resend of the DISABLED branch (disabled
// cases) or the resendRefusedCommand call (single check cases): the second
// command of those cases never comes.
func TestRefusedCommandIsSentAgainUntilCarriedOut(t *testing.T) {
	t.Parallel()
	for _, tc := range quietProbes() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pub, q := startTestIssueQueue(t)
			d := newRefusingDispatch(2)
			mgr := newTestManager()
			mgr.issues = q
			mgr.dispatchFn = d.dispatch
			mgr.applyConfig([]ProbeConfig{tc.config})
			rp := runningProbeNamed(mgr, testProbeDNS)
			require.NotNil(t, rp)

			assert.Equal(t, tc.owed, d.next(t, "its first command"))
			assert.Equal(t, tc.owed, d.next(t, "the refused command again"))
			assert.Equal(t, tc.owed, d.next(t, "the command refused twice again"))
			waitFor(t, "the finding to clear", func() bool { return rp.standingWatchdogFailure() == "" })
			q.Flush()
			assert.Len(t, pub.issues(), 1, "one event for the state")

			// Longer than the interval and the fast-interval of every case.
			select {
			case line := <-d.sent:
				t.Errorf("the probe sent %q after its command was carried out", line)
			case <-time.After(1500 * time.Millisecond):
			}

			mgr.applyConfig(nil)
			<-rp.done
		})
	}
}

// TestSingleCheckProbeEndsOnceItsCommandIsCarriedOut refuses the first command
// of an interval 0 probe.
//
// VALIDATES: the probe stays in the state its check reached while its command
// is refused, goes to END once it is carried out, and runs its check once.
// PREVENTS: a refusal turning the single check into a repeated one, or END
// showing for a probe whose route did not move.
func TestSingleCheckProbeEndsOnceItsCommandIsCarriedOut(t *testing.T) {
	runs := filepath.Join(t.TempDir(), "runs")
	d := newRefusingDispatch(1)
	mgr := newTestManager()
	states := make(chan string, 8) // the state of the probe at each command
	mgr.dispatchFn = func(ctx context.Context, line string, args []string, peer string) (string, json.RawMessage, error) {
		if rp := runningProbeNamed(mgr, testProbeDNS); rp != nil {
			states <- stateName(State(rp.fsmState.Load()))
		}
		return d.dispatch(ctx, line, args, peer)
	}
	mgr.applyConfig([]ProbeConfig{{
		Name: testProbeDNS, Command: "echo run >> '" + runs + "'", Group: testGroupDNS,
		Interval: 0, FastInterval: 1, Timeout: 5, Rise: 1, Fall: 1, UpMetric: 100,
	}})
	rp := runningProbeNamed(mgr, testProbeDNS)
	require.NotNil(t, rp)

	d.next(t, "its first command")
	assert.Equal(t, stateName(StateUp), <-states)
	d.next(t, "the refused command again")
	assert.Equal(t, stateName(StateUp), <-states, "the state while the command stands refused")
	waitFor(t, "END", func() bool { return State(rp.fsmState.Load()) == StateEnd })
	content, err := os.ReadFile(runs)
	require.NoError(t, err)
	assert.Equal(t, "run\n", string(content), "the check runs once")

	mgr.applyConfig(nil)
	<-rp.done
}

// TestStoppedProbeLeavesAnHourLongWait stops a single-check probe whose next
// resend is an hour away.
//
// VALIDATES: stopping the probe ends the wait itself, not the next resend.
// PREVENTS: a reload held for up to fast-interval by a refused command.
func TestStoppedProbeLeavesAnHourLongWait(t *testing.T) {
	d := newRefusingDispatch(math.MaxInt64)
	mgr := newTestManager()
	mgr.dispatchFn = d.dispatch
	mgr.applyConfig([]ProbeConfig{{
		Name: testProbeWeb, Command: "true", Group: testGroupDNS,
		Interval: 0, FastInterval: 3600, Timeout: 5, Rise: 1, Fall: 1, UpMetric: 100,
	}})
	rp := runningProbeNamed(mgr, testProbeWeb)
	require.NotNil(t, rp)

	d.next(t, "its first command")
	mgr.applyConfig(nil)
	select {
	case <-rp.done:
	case <-time.After(10 * time.Second):
		t.Fatal("the stopped probe waited for its next resend")
	}
}

// TestStoppedProbeEndsItsResend stops a probe whose command is always refused.
//
// VALIDATES: a stopped probe exits while it is still sending its command
// again, and its last command is the exit withdraw.
// PREVENTS: a resend that outlives its probe and undoes the exit withdraw.
func TestStoppedProbeEndsItsResend(t *testing.T) {
	t.Parallel()
	for _, tc := range quietProbes() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := newRefusingDispatch(math.MaxInt64)
			mgr := newTestManager()
			mgr.dispatchFn = d.dispatch
			mgr.applyConfig([]ProbeConfig{tc.config})
			rp := runningProbeNamed(mgr, testProbeDNS)
			require.NotNil(t, rp)

			d.next(t, "its first command")
			d.next(t, "the refused command again")
			mgr.applyConfig(nil)
			select {
			case <-rp.done:
			case <-time.After(10 * time.Second):
				t.Fatal("the stopped probe did not exit")
			}

			last := ""
			for len(d.sent) > 0 {
				last = <-d.sent
			}
			assert.Equal(t, cmdWithdraw+" if-exists name "+testGroupDNS, last)
		})
	}
}
