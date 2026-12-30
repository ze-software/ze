// Design: docs/architecture/testing/interop.md -- the Restart State bit of Ze after a planned restart, a crash and a stop.
// Related: check_gr_restart_state_predicate.go -- the predicates that judge every observation of this file.
// Related: check_gr_marker_order.go -- grMarkerRun, the restarts, waits and captures this checker uses.
// Related: prepare_gr_restart_state.go -- the supervised Ze, its first capture, and the recovery start of BIRD.
// Related: register_gr_restart_state.go -- registers the four checkers.
// RFC: standards/rfc/short/rfc4724.md -- Sections 3 and 4.1, the Restart State bit after every restart.
package bgp

import (
	"context"
	"errors"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	scenarioGRStatePlannedFRR  = "bgp-gr-restart-state-planned-frr"
	scenarioGRStatePlannedBIRD = "bgp-gr-restart-state-planned-bird"
	scenarioGRStateCrashFRR    = "bgp-gr-restart-state-crash-frr"
	scenarioGRStateCrashBIRD   = "bgp-gr-restart-state-crash-bird"

	// grStateStoppedPhase names the capture of the start that follows SIGTERM.
	// grMarkerRestartPhase is the one of the start before it.
	grStateStoppedPhase = "stopped"

	// grStateNeighbors is how many neighbors Ze has in each scenario: the source and
	// the neighbor here, and FRR and BIRD in bgp-gr-default-deferral.
	grStateNeighbors = 2

	// The exit status the shell gives a process that SIGKILL ended, and the one of a
	// Ze that SIGTERM stopped.
	grStateKilledStatus  = 128 + 9
	grStateStoppedStatus = 0
)

// grStateNeighbor is what differs between FRR and BIRD as the neighbor of a restarting
// Ze.
type grStateNeighbor struct {
	// helper has the commands and readers of the marker scenarios, with tables that
	// know that the neighbor originates grStateOwn.
	helper grMarkerHelper
	// flags reads, from the answer of helper.show, the bits of the last OPEN of ze.
	flags func(output, ze string) (grMarkerRestartFlags, error)
	// recovery makes the next start of the container one after a restart. It is empty
	// for a neighbor whose every start is one.
	recovery []string
}

func grStateFRR(scenario string) *grStateNeighbor {
	helper := grMarkerFRR
	helper.scenario, helper.table, helper.retained = scenario, grStateFRRTable, requireGRStateFRRStale
	return &grStateNeighbor{helper: helper, flags: grStateFRRFlags}
}

func grStateBIRD(scenario string) *grStateNeighbor {
	helper := grMarkerBIRD
	helper.scenario, helper.table = scenario, grStateBIRDTable
	return &grStateNeighbor{
		helper: helper, flags: grStateBIRDFlags,
		recovery: []string{exabgpBridgeCmdTouch, grRetentionBIRDRecoveryFlag},
	}
}

func checkGRStatePlannedFRR(ctx context.Context, check *interoplab.CheckContext) error {
	return checkGRState(ctx, check, grStateFRR(scenarioGRStatePlannedFRR), (*grStateRun).plannedSteps)
}

func checkGRStatePlannedBIRD(ctx context.Context, check *interoplab.CheckContext) error {
	return checkGRState(ctx, check, grStateBIRD(scenarioGRStatePlannedBIRD), (*grStateRun).plannedSteps)
}

func checkGRStateCrashFRR(ctx context.Context, check *interoplab.CheckContext) error {
	return checkGRState(ctx, check, grStateFRR(scenarioGRStateCrashFRR), (*grStateRun).crashSteps)
}

func checkGRStateCrashBIRD(ctx context.Context, check *interoplab.CheckContext) error {
	return checkGRState(ctx, check, grStateBIRD(scenarioGRStateCrashBIRD), (*grStateRun).crashSteps)
}

// checkGRState proves what a neighbor reads in the first OPEN of a Ze that ran before,
// and what it then sends (AC-13 and AC-14 of
// spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding). plannedSteps and
// crashSteps have the assertions of the two scenarios.
//
// The source of the marker scenarios gives Ze its routes. It is frozen while Ze starts
// again, so Ze waits for its End-of-RIB and sends nothing. Everything the neighbor does
// until it is thawed is therefore an answer to the OPEN of Ze alone.
func checkGRState(ctx context.Context, check *interoplab.CheckContext, neighbor *grStateNeighbor, steps func(*grStateRun) []func(context.Context) error) error {
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, neighbor.helper.scenario, assertion, cause)
	}
	marker, err := newGRMarkerRun(check, &neighbor.helper)
	if err != nil {
		return fail(1, err)
	}
	run := &grStateRun{grMarkerRun: marker, neighbor: neighbor}
	for index, step := range steps(run) {
		if err := step(ctx); err != nil {
			// A frozen container answers no question about the failure.
			err = errors.Join(err, run.thawSource(context.WithoutCancel(ctx)))
			return fail(index+1, fmt.Errorf("%w (retained captures: %s)", err, run.directory))
		}
	}
	return nil
}

// grStateRun is one run of either scenario against one neighbor.
type grStateRun struct {
	*grMarkerRun
	neighbor *grStateNeighbor
	frozen   bool
}

// plannedSteps answers the assertions of a planned restart with a Restart Time of zero.
// The neighbor restarts at the same time, because only a restarting router waits for the
// End-of-RIB of others.
//
//   - 1 to 4, the first session: each side holds the routes of the other, and both bits
//     are clear.
//   - 5 and 6: Ze ends with the status of a planned restart and without a NOTIFICATION.
//   - 7: the source is frozen, the neighbor starts as a restarting router, and Ze starts.
//   - 8: the neighbor reads the Restart State bit set and the Forwarding State bit clear.
//   - 9 and 10: its OPEN has both bits set, its routes and its End-of-RIB come promptly,
//     before any UPDATE of Ze, and Ze still holds back.
//   - 11 and 12: the source is thawed, both sides converge, Ze says that its neighbors
//     ended its wait, not the default bound, and the whole capture agrees.
func (run *grStateRun) plannedSteps() []func(context.Context) error {
	first := grMarkerCapture(grMarkerFirstPhase, run.helper.host)
	again := grMarkerCapture(grMarkerRestartPhase, run.helper.host)
	restarted := func(session *grStateSession) error {
		if err := requireGRStateNeighborRestarted(session); err != nil {
			return err
		}
		return requireGRStateReturn(session)
	}
	return append(run.firstSession(first),
		run.stop,
		func(ctx context.Context) error { return run.finishSession(ctx, first, requireGRStateFirst) },
		func(ctx context.Context) error {
			if err := run.freezeSource(ctx); err != nil {
				return err
			}
			if err := run.restartNeighbor(ctx); err != nil {
				return err
			}
			return run.startZe(ctx, again)
		},
		func(ctx context.Context) error { return run.waitRead(ctx, grMarkerRestartFlags{restarted: true}) },
		func(ctx context.Context) error { return run.waitSession(ctx, again, restarted) },
		run.requireHold,
		run.converge,
		func(ctx context.Context) error { return run.finishSession(ctx, again, restarted) },
	)
}

// crashSteps answers the assertions of a crash and of a stop.
//
//   - 1 to 4: as in plannedSteps.
//   - 5 to 7: Ze is killed. The neighbor retains every route of Ze, and neither side sent
//     a NOTIFICATION.
//   - 8 to 14, the start after the kill: afterStart.
//   - 15 and 16: SIGTERM stops Ze, which ends by itself, and the capture of that session
//     still agrees.
//   - 17 to 23, the start after the stop: afterStart again.
//   - 24: the whole last capture agrees.
func (run *grStateRun) crashSteps() []func(context.Context) error {
	first := grMarkerCapture(grMarkerFirstPhase, run.helper.host)
	killed := grMarkerCapture(grMarkerRestartPhase, run.helper.host)
	stopped := grMarkerCapture(grStateStoppedPhase, run.helper.host)

	steps := append(run.firstSession(first),
		func(ctx context.Context) error { return run.signalZe(ctx, "KILL", grStateKilledStatus, "a kill") },
		func(ctx context.Context) error { return run.requireRetained(ctx, grMarkerTable(false)) },
		func(ctx context.Context) error { return run.finishSession(ctx, first, requireGRStateFirst) },
	)
	steps = append(steps, run.afterStart(killed)...)
	steps = append(steps,
		func(ctx context.Context) error {
			return run.signalZe(ctx, signalTERM, grStateStoppedStatus, "a stop by SIGTERM")
		},
		func(ctx context.Context) error { return run.finishSession(ctx, killed, requireGRStateReturn) },
	)
	steps = append(steps, run.afterStart(stopped)...)
	return append(steps, func(ctx context.Context) error { return run.finishSession(ctx, stopped, requireGRStateReturn) })
}

// afterStart answers the seven assertions of a start that nobody planned.
//
//   - 1 and 2: the source is frozen, and Ze starts.
//   - 3: the neighbor reads the Restart State bit set and the Forwarding State bit clear.
//   - 4 and 5: it holds no route of Ze, while Ze still holds everything back. After the
//     kill (11 and 12 of crashSteps) that means that it did not wait for an End-of-RIB
//     before it dropped the routes it had kept. After SIGTERM (20 and 21) it had kept
//     none, because Ze ended that session with a NOTIFICATION.
//   - 6: its routes and its End-of-RIB came promptly, before any UPDATE of Ze.
//   - 7: the source is thawed, both sides converge, and Ze says that its neighbors ended
//     its wait, not the default bound.
func (run *grStateRun) afterStart(capture packetCapture) []func(context.Context) error {
	return []func(context.Context) error{
		run.freezeSource,
		func(ctx context.Context) error { return run.startZe(ctx, capture) },
		func(ctx context.Context) error { return run.waitRead(ctx, grMarkerRestartFlags{restarted: true}) },
		func(ctx context.Context) error { return run.waitTable(ctx, nil) },
		run.requireHold,
		func(ctx context.Context) error { return run.waitSession(ctx, capture, requireGRStateReturn) },
		run.converge,
	}
}

// firstSession answers the four assertions of the first start of Ze ever.
func (run *grStateRun) firstSession(capture packetCapture) []func(context.Context) error {
	return []func(context.Context) error{
		func(ctx context.Context) error { return waitZePeerState(ctx, run.lab, run.source, grMarkerTimeout) },
		run.converged,
		func(ctx context.Context) error { return run.waitRead(ctx, grMarkerRestartFlags{}) },
		func(ctx context.Context) error { return run.waitSession(ctx, capture, requireGRStateFirst) },
	}
}

// requireGRStateFirst judges the session of the first start ever: nothing restarted, and
// nobody ended the session with a message.
func requireGRStateFirst(session *grStateSession) error {
	if err := requireGRStateOpen(session, grMarkerRestartFlags{}); err != nil {
		return err
	}
	if _, _, err := session.neighborEOR(); err != nil {
		return err
	}
	return requireGRStateSilentEnd(session)
}

// requireGRStateReturn judges the first session after a restart that preserved nothing.
func requireGRStateReturn(session *grStateSession) error {
	if err := requireGRStateOpen(session, grMarkerRestartFlags{restarted: true}); err != nil {
		return err
	}
	return requireGRStateNeighborFirst(session, grStateOwn)
}

// waitRead waits until the neighbor has a session with Ze, and says that it read want in
// the OPEN of Ze.
func (run *grStateRun) waitRead(ctx context.Context, want grMarkerRestartFlags) error {
	helper := run.helper
	return run.wait(ctx, helper.container, helper.show(run.ze), grMarkerTimeout, "the bits the neighbor read in the OPEN of ze", func(output string) error {
		state, err := helper.state(output, run.ze)
		if err != nil {
			return err
		}
		if err := requireGRMarkerState(state, true); err != nil {
			return err
		}
		got, err := run.neighbor.flags(output, run.ze)
		if err != nil {
			return err
		}
		return requireGRStateRead(got, want)
	})
}

// waitTable waits until the neighbor holds the routes of table from Ze and no other one.
func (run *grStateRun) waitTable(ctx context.Context, table []netip.Prefix) error {
	helper := run.helper
	return run.wait(ctx, helper.container, helper.routes, grMarkerRestartTimeout, "the routes of ze at the neighbor", func(output string) error {
		held, err := helper.table(output, run.ze)
		if err != nil {
			return err
		}
		return requireGRMarkerPrefixes("the neighbor holds from ze", held, table)
	})
}

// converged waits until both sides hold the whole table of the source.
func (run *grStateRun) converged(ctx context.Context) error {
	return run.convergedOn(ctx, grMarkerTable(false))
}

// convergedOn waits until the neighbor holds table, and Ze that table and the prefixes of
// the neighbor.
func (run *grStateRun) convergedOn(ctx context.Context, table []netip.Prefix) error {
	if err := run.waitTable(ctx, table); err != nil {
		return err
	}
	return run.waitSelected(ctx, len(table)+len(grStateOwn))
}

// converge lets the source go on, and waits until both sides hold its whole table.
func (run *grStateRun) converge(ctx context.Context) error {
	return run.convergeOn(ctx, grMarkerTable(false))
}

// convergeOn lets the source go on, and waits until both sides hold table. The End-of-RIB
// of the source has to be what ended the wait of Ze: the default bound would let both
// sides converge too.
func (run *grStateRun) convergeOn(ctx context.Context, table []netip.Prefix) error {
	if err := run.thawSource(ctx); err != nil {
		return err
	}
	if err := run.convergedOn(ctx, table); err != nil {
		return err
	}
	return requireZeReleased(ctx, run.lab)
}

// requireHold asks Ze once whether it still holds back. It must: an answer after the end
// of the hold would leave open what the neighbor answered to.
func (run *grStateRun) requireHold(ctx context.Context) error {
	return requireZeHold(ctx, run.lab)
}

// requireZeHold asks Ze once whether it holds back for the grStateNeighbors neighbors of
// the scenario.
func requireZeHold(ctx context.Context, lab interoplab.CheckerLab) error {
	output, err := queryZeUpdateDelay(ctx, lab)
	if err != nil {
		return err
	}
	return requireGRStateHold(output, grStateNeighbors)
}

// requireZeReleased asks Ze once whether its neighbors ended its wait, and not a bound.
// MUST be called after a neighbor got a route of Ze, which Ze sends only after the wait.
func requireZeReleased(ctx context.Context, lab interoplab.CheckerLab) error {
	output, err := queryZeUpdateDelay(ctx, lab)
	if err != nil {
		return err
	}
	return requireGRStateReleased(output)
}

func queryZeUpdateDelay(ctx context.Context, lab interoplab.CheckerLab) (string, error) {
	command := zeCommand("show bgp update-delay")
	return lab.Query(ctx, "ze", command, queryEnvironment("ze", command))
}

// signalZe sends Ze alone a signal, not its supervisor, and waits until it ended with
// status. end names that end.
func (run *grStateRun) signalZe(ctx context.Context, signal string, status int, end string) error {
	if err := run.exec(ctx, "ze", []string{"pkill", "-" + signal, "-x", "ze"}); err != nil {
		return err
	}
	return run.waitStopped(ctx, func(output string) error { return requireZeExitStatus(output, status, end) })
}

// freezeSource stops the source from connecting. MUST be called while Ze is down: the
// source then has no session, and Ze sees a neighbor that does not come up.
func (run *grStateRun) freezeSource(ctx context.Context) error {
	if err := run.lab.Pause(ctx, peerSpeaker); err != nil {
		return err
	}
	run.frozen = true
	return nil
}

// thawSource undoes freezeSource, and does nothing when the source runs.
func (run *grStateRun) thawSource(ctx context.Context) error {
	if !run.frozen {
		return nil
	}
	if err := run.lab.Unpause(ctx, peerSpeaker); err != nil {
		return err
	}
	run.frozen = false
	return nil
}

// restartNeighbor starts the container of the neighbor again, as a router that restarts,
// and waits until its daemon answers. MUST be called while Ze is down.
func (run *grStateRun) restartNeighbor(ctx context.Context) error {
	container := run.helper.container
	if len(run.neighbor.recovery) != 0 {
		if err := run.exec(ctx, container, run.neighbor.recovery); err != nil {
			return err
		}
	}
	if err := run.lab.Stop(ctx, container, 5); err != nil {
		return err
	}
	if err := run.lab.Start(ctx, container); err != nil {
		return err
	}
	return run.waitState(ctx, false)
}

// waitSession waits until judge accepts the session in the running capture.
func (run *grStateRun) waitSession(ctx context.Context, capture packetCapture, judge func(*grStateSession) error) error {
	return run.waitCapture(ctx, capture, grMarkerRestartTimeout, "the session of ze with the neighbor on the wire",
		func(encoded string) error { return run.judgeSession(encoded, judge) })
}

// finishSession ends the capture, retains it, and judges its session whole.
func (run *grStateRun) finishSession(ctx context.Context, capture packetCapture, judge func(*grStateSession) error) error {
	return run.finishCapture(ctx, capture, "the whole session of ze with the neighbor on the wire",
		func(encoded string) error { return run.judgeSession(encoded, judge) })
}

func (run *grStateRun) judgeSession(encoded string, judge func(*grStateSession) error) error {
	ze, err := netip.ParseAddr(run.ze)
	if err != nil {
		return err
	}
	neighbor, err := netip.ParseAddr(run.helperAddr)
	if err != nil {
		return err
	}
	streams, err := decodeGRStateCapture(encoded)
	if err != nil {
		return err
	}
	session, err := grStateSessionOf(streams, ze, neighbor)
	if err != nil {
		return err
	}
	return judge(&session)
}
