// Design: docs/architecture/testing/interop.md -- Ze as the helper of FRR or BIRD while that neighbor restarts.
// Related: check_gr_helper_timers_predicate.go -- the predicates that judge every observation of this file.
// Related: prepare_gr_helper_timers.go -- the second start of the neighbor, and the third speaker.
// Related: speaker_gr_helper.go -- the second source, which this checker orders.
// Related: speaker_gr_marker.go -- the sink, which both clients of Ze run.
// Related: check_gr_retention_bird.go -- the waits on Ze's peer row and received routes used here.
// Related: register_gr_helper_timers.go -- registers both checkers.
// RFC: standards/rfc/short/rfc4724.md -- Section 4.2, the helper.
// RFC: standards/rfc/short/rfc9494.md -- Section 4.2, the long-lived period.
package bgp

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	// grHelperClientRecord is the --result of speaker2-args and speaker3-args.
	grHelperClientRecord = "/tmp/gr-helper-client.log"

	grHelperTimeout = 90 * time.Second
	// grHelperFirstTimeout covers a first start in FRR's restart mode, which can hold its
	// routes for 120 seconds (interop.md, Facts).
	grHelperFirstTimeout = 4 * time.Minute
	// grHelperEndOfRIBTimeout is longer than the 180 seconds for which the second
	// configuration makes the neighbor wait for a peer that stays down.
	grHelperEndOfRIBTimeout = 5 * time.Minute
)

// grHelperNeighbor is what differs between FRR and BIRD as the restarting neighbor.
type grHelperNeighbor struct {
	scenario, container string
	host                uint8
	// stage makes the next start of the container a graceful restart with the second
	// configuration.
	stage func(context.Context, interoplab.CheckerLab) error
}

func checkGRHelperTimersFRR(ctx context.Context, check *interoplab.CheckContext) error {
	return checkGRHelperTimers(ctx, check, &grHelperNeighbor{
		scenario: scenarioGRHelperTimersFRR, container: peerFRR, host: frrHostNumber,
		stage: func(ctx context.Context, lab interoplab.CheckerLab) error {
			if _, err := lab.Exec(ctx, peerFRR, []string{exabgpBridgeCmdTouch, grMemberASChangeFlag}, nil); err != nil {
				return fmt.Errorf("select the second FRR configuration: %w", err)
			}
			return nil
		},
	})
}

func checkGRHelperTimersBIRD(ctx context.Context, check *interoplab.CheckContext) error {
	return checkGRHelperTimers(ctx, check, &grHelperNeighbor{
		scenario: scenarioGRHelperTimersBIRD, container: peerBIRD, host: grRetentionBIRDHost, stage: stageBIRDRecovery,
	})
}

// checkGRHelperTimers proves how long Ze keeps the routes of a neighbor that restarts
// (AC-13, AC-15, and AC-27 (a) and (b) of spec-bgp-graceful-restart-rfc-defects). A
// client of bgp-rs and one of bgp-rr record what Ze sends them.
//
//   - Assertions 1 to 4: Ze holds three routes of the neighbor, and both clients got
//     them. Then a second source offers one of the prefixes with a better route, and both
//     clients move to it.
//   - Assertions 5 to 7, the neighbor is killed: Ze keeps its routes stale. The second
//     source withdraws the shared prefix, and both clients get the retained route. No
//     client read a withdrawal (AC-27 (a) and (b)).
//   - Assertions 8 to 10, the neighbor is back within its Restart Time and waits for a
//     peer that stays down: after the Restart Time, with no End-of-RIB, Ze still holds
//     every stale route, and no client lost one (AC-15).
//   - Assertions 11 to 13: the End-of-RIB comes. Ze removes the one route that was not
//     sent again, and the clients lose that one alone.
//   - Assertions 14 to 18, the neighbor is killed again and stays down: its routes enter
//     the long-lived period, and Ze removes them at max-stale-time and not at the longer
//     time that the neighbor announced. The log names both at each loss (AC-13).
//
// The second source announces a fence after the End-of-RIB. A record that holds it is
// later than what the End-of-RIB made Ze send.
func checkGRHelperTimers(ctx context.Context, check *interoplab.CheckContext, neighbor *grHelperNeighbor) error {
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, neighbor.scenario, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New(neighbor.scenario+" has no selected IPv4 network"))
	}
	run := &grHelperRun{
		lab: check.Lab, neighbor: neighbor,
		address: networkHostAddress(check.Network, neighbor.host),
		source:  networkHostAddress(check.Network, grMarkerSourceHost),
	}
	for index, step := range run.steps() {
		if err := step(ctx); err != nil {
			return fail(index+1, err)
		}
	}
	return nil
}

// grHelperRun is one run of the scenario against one neighbor. lost is the moment before
// the last kill, and down the moment after Ze was seen without the session.
type grHelperRun struct {
	lab             interoplab.CheckerLab
	neighbor        *grHelperNeighbor
	address, source string
	lost, down      time.Time
	// held is the start of the last query that showed the long-lived stale routes.
	held time.Time
}

// steps answers the assertions in their order. The first one has the number 1.
func (run *grHelperRun) steps() []func(context.Context) error {
	first := []netip.Prefix{grHelperKept, grHelperDropped, grHelperShared}
	after := []netip.Prefix{grHelperKept, grHelperShared}
	dropped := []netip.Prefix{grHelperDropped}
	own := func(prefixes ...netip.Prefix) []grHelperRoute {
		routes := make([]grHelperRoute, len(prefixes))
		for index, prefix := range prefixes {
			routes[index] = grHelperRoute{prefix: prefix, path: grHelperPath}
		}
		return routes
	}
	fence := grHelperRoute{prefix: grHelperFence, path: grHelperSourcePath}
	better := append(own(grHelperKept, grHelperDropped), grHelperRoute{prefix: grHelperShared, path: grHelperSourcePath})

	return []func(context.Context) error{
		// 1 to 4: the first session, then the better route of the second source.
		func(ctx context.Context) error {
			return run.waitUp(ctx, grHelperFirstTimeout, grHelperUp{established: 1, restartTime: grHelperRestartTime, endOfRIB: 1})
		},
		func(ctx context.Context) error { return run.waitReceived(ctx, first, false, nil) },
		func(ctx context.Context) error { return run.waitClients(ctx, own(first...), nil) },
		func(ctx context.Context) error {
			if err := run.lab.Signal(ctx, peerSpeaker, "USR1"); err != nil {
				return err
			}
			return run.waitClients(ctx, better, nil)
		},
		// 5 to 7: the neighbor is down until assertion 8 starts it.
		func(ctx context.Context) error {
			if err := run.neighbor.stage(ctx, run.lab); err != nil {
				return err
			}
			return run.lose(ctx, 1)
		},
		func(ctx context.Context) error { return run.waitReceived(ctx, first, true, nil) },
		func(ctx context.Context) error {
			if err := run.lab.Signal(ctx, peerSpeaker, "USR1"); err != nil {
				return err
			}
			return run.waitClients(ctx, own(first...), nil)
		},
		// 8 to 10: back in time, and silent past the Restart Time.
		func(ctx context.Context) error {
			if err := run.lab.Start(ctx, run.neighbor.container); err != nil {
				return err
			}
			if err := run.waitUp(ctx, grHelperTimeout, grHelperUp{established: 2, restartTime: grHelperAfterRestartTime, endOfRIB: 1}); err != nil {
				return err
			}
			return requireGRHelperReturned(time.Since(run.lost))
		},
		func(ctx context.Context) error { return run.requireStillStale(ctx, first) },
		func(ctx context.Context) error { return run.waitClients(ctx, own(first...), nil) },
		// 11 to 13: the End-of-RIB, and only then the end of the dropped prefix.
		func(ctx context.Context) error {
			return run.waitUp(ctx, grHelperEndOfRIBTimeout, grHelperUp{established: 2, restartTime: grHelperAfterRestartTime, endOfRIB: 2})
		},
		func(ctx context.Context) error { return run.waitReceived(ctx, after, false, dropped) },
		func(ctx context.Context) error {
			if err := run.waitClients(ctx, own(after...), dropped); err != nil {
				return err
			}
			if err := run.lab.Signal(ctx, peerSpeaker, "USR2"); err != nil {
				return err
			}
			return run.waitClients(ctx, append(own(after...), fence), dropped)
		},
		// 14 to 18: lost again, and never back.
		func(ctx context.Context) error { return run.lose(ctx, 2) },
		func(ctx context.Context) error { return run.waitLongLived(ctx, after) },
		run.waitLimit,
		run.requireLoweredLog,
		// The clients have no long-lived capability, so Ze withdraws the routes from them
		// when the long-lived period starts. This says nothing of the limit.
		func(ctx context.Context) error { return run.waitClients(ctx, []grHelperRoute{fence}, first) },
	}
}

// waitUp waits until Ze's row of the neighbor says what want says.
func (run *grHelperRun) waitUp(ctx context.Context, timeout time.Duration, want grHelperUp) error {
	_, err := waitGRRetentionPeerDetail(ctx, run.lab, run.address, timeout, "ze's session with the restarting neighbor",
		func(detail grRetentionPeerDetail) error { return requireGRHelperUp(&detail, want) })
	return err
}

// waitReceived waits until Ze holds prefixes from the neighbor, all of them stale at the
// level of a Restart Time or all of them fresh, and none of absent.
func (run *grHelperRun) waitReceived(ctx context.Context, prefixes []netip.Prefix, stale bool, absent []netip.Prefix) error {
	return waitGRRetentionReceived(ctx, run.lab, run.address, grHelperTimeout, "the routes ze received from the neighbor",
		grHelperTexts(prefixes), stale, grHelperTexts(absent))
}

// waitClients waits until the client of bgp-rs and the one of bgp-rr are both left with
// held, having read the withdrawals of withdrawn alone.
func (run *grHelperRun) waitClients(ctx context.Context, held []grHelperRoute, withdrawn []netip.Prefix) error {
	for _, client := range []struct{ speaker, relay string }{{peerSpeaker2, "bgp-rs"}, {peerSpeaker3, "bgp-rr"}} {
		err := waitGRMemberASChange(ctx, run.lab, client.speaker, []string{cmdCat, grHelperClientRecord}, grHelperTimeout,
			"what the client of "+client.relay+" holds",
			func(record string) error { return requireGRHelperClient(record, held, withdrawn) })
		if err != nil {
			return err
		}
	}
	return nil
}

// lose kills the neighbor and waits until Ze lost its session for the time losses.
// SIGKILL of PID 1 ends every process of the container, so no NOTIFICATION leaves.
func (run *grHelperRun) lose(ctx context.Context, losses uint64) error {
	run.lost = time.Now()
	if err := run.lab.Signal(ctx, run.neighbor.container, "KILL"); err != nil {
		return fmt.Errorf("kill the neighbor: %w", err)
	}
	_, err := waitGRRetentionPeerDetail(ctx, run.lab, run.address, grHelperTimeout, "the neighbor lost without a NOTIFICATION",
		func(detail grRetentionPeerDetail) error { return requireGRHelperLost(&detail, losses) })
	run.down = time.Now()
	return err
}

// requireStillStale reads Ze once, after the Restart Time of the first loss is over. It
// reads the routes first: a session that has no second End-of-RIB after that had none
// when the routes were read.
//
// A neighbor that did not wait has sent its End-of-RIB by then, and the count refuses
// the run.
func (run *grHelperRun) requireStillStale(ctx context.Context, prefixes []netip.Prefix) error {
	past := run.down.Add(time.Duration(grHelperRestartTime)*time.Second + grHelperPastRestartTime)
	if err := sleepContext(ctx, time.Until(past)); err != nil {
		return err
	}
	received := zeCommand(grRetentionShowReceived)
	routes, err := run.lab.Query(ctx, "ze", received, queryEnvironment("ze", received))
	if err != nil {
		return err
	}
	row := zeCommand("show bgp peer | limit ip " + run.address)
	peer, err := run.lab.Query(ctx, "ze", row, queryEnvironment("ze", row))
	if err != nil {
		return err
	}
	detail, err := decodeGRRetentionPeerDetail(peer, run.address)
	if err != nil {
		return err
	}
	if err := requireGRHelperUp(&detail, grHelperUp{established: 2, restartTime: grHelperAfterRestartTime, endOfRIB: 1}); err != nil {
		return fmt.Errorf("the neighbor did not stay silent past its restart time, so nothing is proven: %w", err)
	}
	if err := requireGRRetentionReceivedRoutes(routes, run.address, grHelperTexts(prefixes), true, nil); err != nil {
		return fmt.Errorf("after the restart time, with the session up and no End-of-RIB: %w", err)
	}
	return nil
}

// waitLongLived waits until Ze holds prefixes in their long-lived period.
func (run *grHelperRun) waitLongLived(ctx context.Context, prefixes []netip.Prefix) error {
	return run.waitZeRoutes(ctx, "the long-lived stale routes of the neighbor", func(output string, asked time.Time) error {
		if err := requireGRHelperLongLived(output, run.address, grHelperTexts(prefixes)); err != nil {
			return err
		}
		run.held = asked
		return nil
	})
}

// waitLimit waits until Ze holds no route of the neighbor, and judges when that was.
func (run *grHelperRun) waitLimit(ctx context.Context) error {
	witness := grHelperTexts([]netip.Prefix{grHelperFence})[0]
	err := run.waitZeRoutes(ctx, "the end of the long-lived routes", func(output string, asked time.Time) error {
		err := requireGRHelperGone(output, run.address, run.source, witness)
		if err != nil {
			run.held = asked
		}
		return err
	})
	if err != nil {
		return err
	}
	return requireGRHelperLimit(&grHelperExpiry{lost: run.lost, down: run.down, held: run.held, gone: time.Now()})
}

// waitZeRoutes asks Ze for its received routes until judge accepts the answer. judge is
// told when the question was asked. A timeout carries its last verdict.
func (run *grHelperRun) waitZeRoutes(ctx context.Context, description string, judge func(output string, asked time.Time) error) error {
	command := zeCommand(grRetentionShowReceived)
	var verdict error
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{Timeout: grHelperTimeout, Interval: 500 * time.Millisecond, Description: description},
		func(probe context.Context) (bool, error) {
			asked := time.Now()
			output, err := queryAnswered(probe, run.lab, "ze", command)
			if err != nil {
				return false, err
			}
			verdict = judge(output, asked)
			return verdict == nil, nil
		}, func(passed bool) bool { return passed })
	if err == nil {
		return nil
	}
	if verdict == nil {
		return err
	}
	return fmt.Errorf("%w (last verdict: %w)", err, verdict)
}

func (run *grHelperRun) requireLoweredLog(ctx context.Context) error {
	logs, err := run.lab.Logs(ctx, "ze", grRetentionLogLinesMax)
	if err != nil {
		return err
	}
	if !logs.Available {
		return errors.New("the log of ze was not read")
	}
	return requireGRHelperLoweredLog(logs.Text, run.address)
}

// grHelperTexts answers prefixes as the predicates of the received routes want them.
func grHelperTexts(prefixes []netip.Prefix) []string {
	texts := make([]string, 0, len(prefixes))
	for _, prefix := range prefixes {
		texts = append(texts, prefix.String())
	}
	return texts
}
