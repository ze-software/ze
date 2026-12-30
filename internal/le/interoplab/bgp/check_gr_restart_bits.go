// Design: docs/architecture/testing/interop.md -- what FRR and BIRD keep of a restarted Ze, by the Forwarding State bit of its OPEN.
// Related: check_gr_restart_bits_predicate.go -- the predicates that judge the OPEN and the postponed refresh.
// Related: check_gr_restart_state.go -- grStateRun, whose frozen source and waits this checker uses.
// Related: check_gr_marker_order.go -- grMarkerRun, the restarts and the captures.
// Related: prepare_gr_restart_bits.go -- the second configuration of Ze.
// Related: register_gr_restart_bits.go -- registers both checkers.
// RFC: standards/rfc/short/rfc4724.md -- Section 4.2, what a neighbor does with the bit.
// RFC: standards/rfc/short/rfc9494.md -- Section 4.2, the same for long-lived routes.
package bgp

import (
	"context"
	"net/netip"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	scenarioGRRestartBitsFRR  = "bgp-gr-restart-bits-frr"
	scenarioGRRestartBitsBIRD = "bgp-gr-restart-bits-bird"

	// Each is a part of one statement, on one line, that the checker takes out of the
	// configuration of Ze. Everything else stays as it was.
	grBitsAlwaysLine = "forwarding-state-always"
	grBitsShortLine  = "short-lived { restart-time 0;"

	// The Restart Time of ze.conf toward the neighbor.
	grBitsSeconds = 300
)

// The captures of the starts after the first one, by phase.
const (
	grBitsKilledPhase    = "killed"
	grBitsPlannedPhase   = "planned"
	grBitsClearedPhase   = "cleared"
	grBitsKernelPhase    = "kernel"
	grBitsLongLivedPhase = "long-lived"
	grBitsAlonePhase     = "alone"
)

func checkGRRestartBitsFRR(ctx context.Context, check *interoplab.CheckContext) error {
	return checkGRRestartBits(ctx, check, grStateFRR(scenarioGRRestartBitsFRR), func(ze string) []string {
		return []string{cmdVtysh, "-c", "clear bgp ipv4 unicast " + ze + " soft in"}
	})
}

func checkGRRestartBitsBIRD(ctx context.Context, check *interoplab.CheckContext) error {
	return checkGRRestartBits(ctx, check, grStateBIRD(scenarioGRRestartBitsBIRD), func(string) []string {
		return []string{cmdBirdc, "reload bgp in " + birdZeProtocol}
	})
}

// checkGRRestartBits proves what a helper does with the routes of a Ze that is back, for
// each way in which Ze decides its Forwarding State bits (parts of AC-12, AC-14 and AC-33
// of spec-bgp-graceful-restart-rfc-defects). refresh is the command that makes the helper
// ask Ze for a refresh. grBitsRun.steps has the assertions.
func checkGRRestartBits(ctx context.Context, check *interoplab.CheckContext, neighbor *grStateNeighbor, refresh func(ze string) []string) error {
	return checkGRState(ctx, check, neighbor, func(run *grStateRun) []func(context.Context) error {
		return (&grBitsRun{grStateRun: run, refresh: refresh}).steps()
	})
}

// grBitsRun is one run of the scenario against one helper.
type grBitsRun struct {
	*grStateRun
	refresh func(ze string) []string
}

// grBitsStart is one start of Ze while the source is frozen, and what has to follow.
type grBitsStart struct {
	capture packetCapture
	// change runs while Ze is down and the source is not frozen yet.
	change func(context.Context) error
	open   grBitsOpen
	// held is what the helper has to hold of Ze while Ze holds everything back, and
	// after what it has to hold once Ze has sent its routes and its End-of-RIB.
	held, after []netip.Prefix
	// refreshed makes the helper ask for a refresh while Ze holds back.
	refreshed bool
}

// judge judges the whole session of the start.
func (start *grBitsStart) judge(session *grStateSession) error {
	if err := requireGRBitsOpen(session, start.open); err != nil {
		return err
	}
	if start.refreshed {
		return requireGRBitsRefresh(session, start.after)
	}
	return requireGRBitsRoutes(session, start.after)
}

// steps answers the assertions in their order. The first one has the number 1.
//
// Ze runs with no FIB writer, and with forwarding-state-always for IPv4 unicast (AC-33):
//
//   - 1 to 3: the helper holds the routes of Ze, and the kernel of Ze holds none.
//   - 4 to 6: Ze is killed, the helper retains the routes, and the first OPEN of Ze had the
//     Forwarding State bit of IPv4 unicast alone, with the Restart State bit clear.
//   - 7 to 12 (returned): after the kill the helper keeps the routes until the End-of-RIB.
//   - 13 and 14 (planned): `request restart` ends Ze, and the session of 7 to 12 agrees.
//   - 15 to 20, then 21 and 22: the same after the planned restart.
//   - 23 to 28: without the setting, the helper drops the routes when Ze is back. It asks
//     for a refresh while Ze holds back, and gets the answer after the End-of-RIB (AC-14).
//
// Ze runs with the kernel FIB, FlowSpec and EVPN beside IPv4 unicast (AC-12):
//
//   - 29 and 30: the end of the run before. 31: Ze and its kernel hold the table.
//   - 32 and 33: a planned restart. The source drops one prefix meanwhile.
//   - 34 to 39: with a Restart Time of zero beside `long-lived`, the helper keeps the
//     long-lived routes, the dropped one too, until the End-of-RIB.
//   - 40 and 41: the planned restart after that, as in 13 and 14.
//   - 42 to 48: with `long-lived` alone, the helper drops them when Ze is back. The last
//     one judges the whole last capture.
func (run *grBitsRun) steps() []func(context.Context) error {
	all, kept := grMarkerTable(false), grMarkerTable(true)
	host := run.helper.host
	claimed := map[grBitsFamily]bool{grBitsIPv4: true, grBitsIPv6: false}
	unclaimed := map[grBitsFamily]bool{grBitsIPv4: false, grBitsIPv6: false}
	preserved := map[grBitsFamily]bool{grBitsIPv4: true, grBitsFlowSpec: false, grBitsEVPN: false}
	first := grMarkerCapture(grMarkerFirstPhase, host)
	kernel := grMarkerCapture(grBitsKernelPhase, host)

	killed := &grBitsStart{
		capture: grMarkerCapture(grBitsKilledPhase, host), open: grBitsBoth(true, grBitsSeconds, claimed), held: all, after: all,
	}
	restarted := &grBitsStart{
		capture: grMarkerCapture(grBitsPlannedPhase, host), open: grBitsBoth(true, grBitsSeconds, claimed), held: all, after: all,
	}
	cleared := &grBitsStart{
		capture: grMarkerCapture(grBitsClearedPhase, host), open: grBitsBoth(true, grBitsSeconds, unclaimed), after: all, refreshed: true,
		change: func(ctx context.Context) error { return run.removeLine(ctx, grBitsAlwaysLine) },
	}
	// Ze sends its table twice here.
	cleared.capture.packets *= 2
	longLived := &grBitsStart{
		capture: grMarkerCapture(grBitsLongLivedPhase, host), open: grBitsBoth(true, 0, preserved), held: all, after: kept,
		// The source has no session now, so it applies the order before its next table.
		change: func(ctx context.Context) error { return run.lab.Signal(ctx, peerSpeaker, "USR2") },
	}
	alone := &grBitsStart{
		capture: grMarkerCapture(grBitsAlonePhase, host), after: kept,
		open:   grBitsOpen{restarted: true, short: map[grBitsFamily]bool{}, long: preserved},
		change: func(ctx context.Context) error { return run.removeLine(ctx, grBitsShortLine) },
	}

	steps := []func(context.Context) error{
		func(ctx context.Context) error { return waitZePeerState(ctx, run.lab, run.source, grMarkerTimeout) },
		func(ctx context.Context) error {
			if err := run.waitRead(ctx, grMarkerRestartFlags{forwarding: true}); err != nil {
				return err
			}
			return run.converged(ctx)
		},
		func(ctx context.Context) error {
			output, err := queryAnswered(ctx, run.lab, "ze", grMarkerKernelRoutes)
			if err != nil {
				return err
			}
			return requireGRBitsNoKernelRoute(output)
		},
		func(ctx context.Context) error { return run.signalZe(ctx, "KILL", grStateKilledStatus, "a kill") },
		func(ctx context.Context) error { return run.requireRetained(ctx, all) },
		func(ctx context.Context) error {
			return run.finishSession(ctx, first, func(session *grStateSession) error {
				if err := requireGRBitsOpen(session, grBitsBoth(false, grBitsSeconds, claimed)); err != nil {
					return err
				}
				return requireGRStateSilentEnd(session)
			})
		},
	}
	steps = append(steps, run.returned(killed)...)
	steps = append(steps, run.planned(killed)...)
	steps = append(steps, run.returned(restarted)...)
	steps = append(steps, run.planned(restarted)...)
	steps = append(steps, run.returned(cleared)...)
	steps = append(steps, run.planned(cleared)...)
	// The source runs during this start: the start only gives Ze a kernel table that the
	// next stop can record, and the helper an OPEN with the new families.
	steps = append(steps,
		func(ctx context.Context) error {
			if err := run.exec(ctx, "ze", []string{"cp", grBitsKernelMounted, grMarkerZeConfig}); err != nil {
				return err
			}
			if err := run.startZe(ctx, kernel); err != nil {
				return err
			}
			if err := run.waitState(ctx, true); err != nil {
				return err
			}
			if err := run.waitSession(ctx, kernel, func(session *grStateSession) error { return requireGRBitsRoutes(session, all) }); err != nil {
				return err
			}
			if err := run.converged(ctx); err != nil {
				return err
			}
			return run.waitKernel(ctx, all)
		},
		func(ctx context.Context) error { return run.stopHeld(ctx, all) },
		func(ctx context.Context) error {
			return run.finishSession(ctx, kernel, func(session *grStateSession) error {
				if err := requireGRStateSilentEnd(session); err != nil {
					return err
				}
				return requireGRBitsRoutes(session, all)
			})
		},
	)
	steps = append(steps, run.returned(longLived)...)
	steps = append(steps, run.planned(longLived)...)
	steps = append(steps, run.returned(alone)...)
	return append(steps, func(ctx context.Context) error { return run.finishSession(ctx, alone.capture, alone.judge) })
}

// returned answers the six assertions of a start of Ze.
//
//   - 1: Ze starts, and the source is frozen, so Ze waits for its End-of-RIB.
//   - 2: the session is up, and the helper read the bits of the OPEN. With `long-lived`
//     alone, only that the session is up.
//   - 3: the helper sent its own routes and its End-of-RIB, and Ze sent no route. So the
//     helper has acted on the OPEN before the next assertion looks.
//   - 4: the helper holds what it has to, and Ze still holds back.
//   - 5: the source runs again, and both sides converge.
//   - 6: the capture has the bits of each family, the routes and then the End-of-RIB.
func (run *grBitsRun) returned(start *grBitsStart) []func(context.Context) error {
	return []func(context.Context) error{
		func(ctx context.Context) error {
			if start.change != nil {
				if err := start.change(ctx); err != nil {
					return err
				}
			}
			if err := run.freezeSource(ctx); err != nil {
				return err
			}
			return run.startZe(ctx, start.capture)
		},
		func(ctx context.Context) error {
			forwarding, listed := start.open.short[grBitsIPv4]
			if !listed {
				// The answers of the helpers prove nothing here. BIRD prints no bit when code 64
				// lists no family, and FRR prints an unlisted family as it prints a clear bit
				// (interop.md, Facts). Assertion 6 reads the OPEN itself.
				return run.waitState(ctx, true)
			}
			return run.waitRead(ctx, grMarkerRestartFlags{restarted: true, forwarding: forwarding})
		},
		func(ctx context.Context) error {
			return run.waitSession(ctx, start.capture, func(session *grStateSession) error {
				return requireGRStateNeighborFirst(session, grStateOwn)
			})
		},
		func(ctx context.Context) error { return run.requireHeld(ctx, start) },
		func(ctx context.Context) error { return run.convergeOn(ctx, start.after) },
		func(ctx context.Context) error {
			if err := run.waitSession(ctx, start.capture, start.judge); err != nil {
				return err
			}
			if err := run.quiesce(ctx); err != nil {
				return err
			}
			return run.waitTable(ctx, start.after)
		},
	}
}

// planned answers the two assertions of the planned stop after start: Ze ended as it was
// asked to and the helper kept the routes, and the whole capture of start agrees.
func (run *grBitsRun) planned(start *grBitsStart) []func(context.Context) error {
	return []func(context.Context) error{
		func(ctx context.Context) error { return run.stopHeld(ctx, start.after) },
		func(ctx context.Context) error { return run.finishSession(ctx, start.capture, start.judge) },
	}
}

// stopHeld ends Ze by `request restart`, and requires that the helper has no session and
// still holds table. It does not ask for the mark of a stale route, because BIRD prints
// another one in the long-lived period than before it.
func (run *grBitsRun) stopHeld(ctx context.Context, table []netip.Prefix) error {
	if err := run.stop(ctx); err != nil {
		return err
	}
	if err := run.waitState(ctx, false); err != nil {
		return err
	}
	return run.requireTable(ctx, table)
}

// requireHeld requires that the helper holds start.held from Ze while Ze holds back, and
// lets it ask for a refresh when start says so. Ze has to hold back at the end too, or the
// answers could be later than its End-of-RIB.
//
// Each read of the routes that the helper has to keep is final: one that is missing was
// dropped. They are read twice, because a helper that drops them can take a moment, and the
// first read can come before that. For the same reason the checker waits for the routes to
// go where the helper has to drop them.
func (run *grBitsRun) requireHeld(ctx context.Context, start *grBitsStart) error {
	if len(start.held) != 0 {
		if err := run.requireTable(ctx, start.held); err != nil {
			return err
		}
	} else if err := run.waitTable(ctx, nil); err != nil {
		return err
	}
	if start.refreshed {
		if err := run.exec(ctx, run.helper.container, run.refresh(run.ze)); err != nil {
			return err
		}
		if err := run.waitSession(ctx, start.capture, requireGRBitsAsked); err != nil {
			return err
		}
	}
	if len(start.held) != 0 {
		if err := run.requireTable(ctx, start.held); err != nil {
			return err
		}
	}
	return run.requireHold(ctx)
}

// removeLine takes the lines that hold text out of the configuration of Ze, which has to
// be down. The bits of the next OPEN say whether the line was there.
func (run *grBitsRun) removeLine(ctx context.Context, text string) error {
	return run.exec(ctx, "ze", []string{"sed", "-i", "/" + text + "/d", grMarkerZeConfig})
}
