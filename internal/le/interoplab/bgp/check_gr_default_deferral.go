// Design: docs/architecture/testing/interop.md -- a restarted Ze that waits for FRR and BIRD with no update-delay written.
// Related: check_gr_default_deferral_predicate.go -- the predicates that judge every observation of this file.
// Related: check_gr_marker_order.go -- grMarkerRun, the restart, the waits and the capture this checker uses.
// Related: check_gr_restart_state.go -- requireZeHold, requireZeReleased.
// Related: register_gr_restart_state.go -- registers this checker.
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, the deferred route selection.
package bgp

import (
	"context"
	"fmt"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const scenarioGRDefaultDeferral = "bgp-gr-default-deferral"

// grDeferralCapture records the BGP traffic of Ze with both neighbors after the restart.
var grDeferralCapture = packetCapture{
	base: "/tmp/gr-default-deferral", filter: bgpIPv4CaptureFilter, seconds: grMarkerCaptureSeconds, packets: 4096,
}

// checkGRDefaultDeferral proves that a restarted Ze waits by default for the End-of-RIB
// of every neighbor before it sends a route (AC-11 of
// spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding).
//
//   - Assertions 1 and 2: at the first start both neighbors get the final choice of Ze.
//   - Assertion 3: Ze ends with the status of a planned restart.
//   - Assertion 4: the session of BIRD is held down, and Ze starts again.
//   - Assertion 5: FRR sent its End-of-RIB, and Ze has sent FRR nothing.
//   - Assertion 6: Ze says that it holds back for the default time, for two neighbors.
//   - Assertion 7: BIRD may connect.
//   - Assertion 8: Ze sent neither neighbor an UPDATE before both had sent their
//     End-of-RIB, and then each its final choice alone. Ze says that its neighbors ended
//     its wait, not the default bound.
//   - Assertions 9 and 10: both neighbors hold that choice.
//   - Assertion 11: the whole capture agrees.
//
// BIRD is the last one on purpose. FRR sets the Restart State bit for 120 seconds after
// any start of its own, and Ze does not wait for a neighbor that says it restarted (RFC
// 4724 Section 4.1). BIRD sets the bit only when it was started with -R.
func checkGRDefaultDeferral(ctx context.Context, check *interoplab.CheckContext) error {
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, scenarioGRDefaultDeferral, assertion, cause)
	}
	helper := grMarkerFRR
	helper.scenario = scenarioGRDefaultDeferral
	marker, err := newGRMarkerRun(check, &helper)
	if err != nil {
		return fail(1, err)
	}
	run := &grDeferralRun{
		grMarkerRun: marker,
		bird:        networkHostAddress(check.Network, grDeferralBIRD.host),
	}
	for index, step := range run.steps() {
		if err := step(ctx); err != nil {
			return fail(index+1, fmt.Errorf("%w (retained captures: %s)", err, run.directory))
		}
	}
	return nil
}

// grDeferralRun is one run of the scenario. The helper of its grMarkerRun is FRR.
type grDeferralRun struct {
	*grMarkerRun
	bird string
}

// steps answers the assertions in their order. The first one has the number 1.
func (run *grDeferralRun) steps() []func(context.Context) error {
	return []func(context.Context) error{
		run.waitFRR,
		run.waitBIRD,
		run.stop,
		func(ctx context.Context) error {
			if err := run.exec(ctx, peerBIRD, []string{cmdBirdc, "disable " + birdZeProtocol}); err != nil {
				return err
			}
			return run.startZe(ctx, grDeferralCapture)
		},
		func(ctx context.Context) error {
			return run.waitCapture(ctx, grDeferralCapture, grMarkerTimeout, "the End-of-RIB of FRR on the wire", run.judgeFRRAlone)
		},
		func(ctx context.Context) error { return requireZeHold(ctx, run.lab) },
		func(ctx context.Context) error { return run.exec(ctx, peerBIRD, grMarkerBIRD.enable(run.ze)) },
		func(ctx context.Context) error {
			if err := run.waitCapture(ctx, grDeferralCapture, grMarkerRestartTimeout, "the choice of ze on the wire", run.judgeBoth); err != nil {
				return err
			}
			return requireZeReleased(ctx, run.lab)
		},
		run.waitFRR,
		run.waitBIRD,
		func(ctx context.Context) error {
			if err := run.quiesce(ctx); err != nil {
				return err
			}
			return run.finishCapture(ctx, grDeferralCapture, "the whole capture", run.judgeBoth)
		},
	}
}

// waitFRR waits until FRR holds the final choice of Ze.
func (run *grDeferralRun) waitFRR(ctx context.Context) error {
	return run.waitChoice(ctx, peerFRR, grMarkerFRR.routes, &grDeferralFRR, grDeferralFRRTable)
}

// waitBIRD waits until BIRD holds the final choice of Ze.
func (run *grDeferralRun) waitBIRD(ctx context.Context) error {
	return run.waitChoice(ctx, peerBIRD, []string{cmdBirdc, birdShowRouteAll}, &grDeferralBIRD, grDeferralBIRDTable)
}

func (run *grDeferralRun) waitChoice(ctx context.Context, container string, command []string, neighbor *grDeferralNeighbor, table func(output, ze string) (map[netip.Prefix]string, error)) error {
	return run.wait(ctx, container, command, grMarkerTimeout, "the choice of ze at "+neighbor.name, func(output string) error {
		held, err := table(output, run.ze)
		if err != nil {
			return err
		}
		return requireGRDeferralTable(neighbor, held)
	})
}

// judgeFRRAlone judges the running capture while BIRD is held down.
func (run *grDeferralRun) judgeFRRAlone(encoded string) error {
	sessions, err := run.sessions(encoded, run.helperAddr)
	if err != nil {
		return err
	}
	return requireGRDeferralFirst(&grDeferralFRR, &sessions[0])
}

func (run *grDeferralRun) judgeBoth(encoded string) error {
	sessions, err := run.sessions(encoded, run.helperAddr, run.bird)
	if err != nil {
		return err
	}
	return requireGRDeferral([]*grDeferralNeighbor{&grDeferralFRR, &grDeferralBIRD}, sessions)
}

// sessions answers the session of Ze with each neighbor in the base64 text of a capture,
// in the order of neighbors.
func (run *grDeferralRun) sessions(encoded string, neighbors ...string) ([]grStateSession, error) {
	streams, err := decodeGRStateCapture(encoded)
	if err != nil {
		return nil, err
	}
	addresses := make([]netip.Addr, 0, len(neighbors)+1)
	for _, text := range slices.Concat([]string{run.ze}, neighbors) {
		address, err := netip.ParseAddr(text)
		if err != nil {
			return nil, err
		}
		addresses = append(addresses, address)
	}
	sessions := make([]grStateSession, 0, len(neighbors))
	for _, neighbor := range addresses[1:] {
		session, err := grStateSessionOf(streams, addresses[0], neighbor)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, session)
	}
	return sessions, nil
}
