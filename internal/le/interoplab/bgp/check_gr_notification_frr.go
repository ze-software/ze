// Design: docs/architecture/testing/interop.md -- FRR's hard clear ends a session with a NOTIFICATION, and Ze retains nothing.
// Overview: check_llgr.go -- checkLLGRIndependentFRR, which runs this phase last.
// Related: check_gr_retention_bird.go -- the waits on Ze's peer row, RIB status and received routes used here.
// Related: prepare_gr_helper_timers.go -- addThirdSpeaker, the observer.
// Related: speaker_gr_marker.go -- the sink, which records what Ze sends onward.
// RFC: standards/rfc/short/rfc4724.md -- Section 4, a session that a NOTIFICATION ended.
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
	// grNotificationRecord is the --result of speaker3-args of bgp-graceful-restart-frr.
	grNotificationRecord = "/tmp/gr-notification-observer.log"
	// grNotificationPath is the AS_PATH of FRR's route at the observer, an ordinary
	// external peer of Ze.
	grNotificationPath = "65001 65002"

	// grNotificationBound is how long Ze may take to drop the routes. The Restart Time
	// that FRR announced must be at least grNotificationMargin times as long, so the end
	// of a retention cannot pass for a route that was never retained.
	grNotificationBound  = 20 * time.Second
	grNotificationMargin = 4
)

// grNotificationRoute is the route that frr.conf announces.
var grNotificationRoute = netip.MustParsePrefix(peerPrefixFence)

// checkGRNotificationFRR proves AC-8 (a) of spec-bgp-graceful-restart-rfc-defects: FRR
// runs a hard clear of its session with Ze, and Ze retains none of its routes although
// both negotiated graceful restart.
//
//   - Step 1: Ze holds the route of FRR, FRR announced a Restart Time far above the
//     bound, and the observer got the route from Ze.
//   - Step 2: FRR clears the session, and shuts the neighbor down so that it does not
//     come back with the same route.
//   - Step 3: Ze says that it received Cease/Administrative Reset.
//   - Steps 4 and 5: within the bound Ze holds no route of FRR and no retention of it,
//     and the observer read the withdrawal.
//
// RFC 4724 Section 4: "the normal BGP procedures MUST be followed when the TCP session terminates due to the sending or receiving of a BGP NOTIFICATION message"
func checkGRNotificationFRR(ctx context.Context, check *interoplab.CheckContext) error {
	fail := func(step int, cause error) error {
		return fmt.Errorf("NOTIFICATION phase, step %d: %w", step, cause)
	}
	frr := networkHostAddress(check.Network, frrHostNumber)
	ze := networkHostAddress(check.Network, zeHostNumber)

	if err := llgrReceivedFence(ctx, check, frrHostNumber); err != nil {
		return fail(1, err)
	}
	before, err := waitGRRetentionPeerDetail(ctx, check.Lab, frr, 10*time.Second, "FRR up with graceful restart", func(detail grRetentionPeerDetail) error {
		return requireGRNotificationReady(&detail)
	})
	if err != nil {
		return fail(1, err)
	}
	if err := waitGRNotificationObserver(ctx, check.Lab, 30*time.Second, false); err != nil {
		return fail(1, err)
	}

	clearing := []string{
		cmdVtysh, "-c", "clear bgp " + ze,
		"-c", frrConfigureTerminal, "-c", frrRouterBGP65002, "-c", "neighbor " + ze + " shutdown",
	}
	if _, err := check.Lab.Exec(ctx, peerFRR, clearing, nil); err != nil {
		return fail(2, err)
	}
	deadline := time.Now().Add(grNotificationBound)

	if _, err := waitGRRetentionPeerDetail(ctx, check.Lab, frr, time.Until(deadline), "the session that FRR cleared", func(detail grRetentionPeerDetail) error {
		return requireGRNotificationReceived(&detail, before.dropped+1)
	}); err != nil {
		return fail(3, err)
	}
	// No prefix is wanted, so any route of FRR is one too many. The decoder refuses an
	// answer that is no list of received routes, so an empty list was read.
	if err := waitGRRetentionReceived(ctx, check.Lab, frr, time.Until(deadline), "ze without the routes of FRR", nil, false, nil); err != nil {
		return fail(4, err)
	}
	if err := waitGRRetentionRIBStatus(ctx, check.Lab, frr, time.Until(deadline), "ze without a retention of FRR", requireGRNotificationNoRetention); err != nil {
		return fail(4, err)
	}
	if err := waitGRNotificationObserver(ctx, check.Lab, time.Until(deadline), true); err != nil {
		return fail(5, err)
	}
	return nil
}

func waitGRNotificationObserver(ctx context.Context, lab interoplab.CheckerLab, timeout time.Duration, withdrawn bool) error {
	return waitGRMemberASChange(ctx, lab, peerSpeaker3, []string{cmdCat, grNotificationRecord}, timeout, "what ze sent the observer of FRR's route",
		func(record string) error { return requireGRNotificationObserver(record, withdrawn) })
}

// requireGRNotificationReady requires a session on which a retention would last much
// longer than the bound.
func requireGRNotificationReady(detail *grRetentionPeerDetail) error {
	if detail.state != peerStateEstablished {
		return fmt.Errorf("ze's session with FRR is %q, want %s", detail.state, peerStateEstablished)
	}
	if !detail.hasGR {
		return errors.New("ze negotiated no graceful restart with FRR, so there is nothing to retain")
	}
	restart := time.Duration(detail.grRestartTime) * time.Second
	if restart < grNotificationMargin*grNotificationBound {
		return fmt.Errorf("FRR announced a restart time of %s, want at least %s", restart, grNotificationMargin*grNotificationBound)
	}
	return nil
}

// requireGRNotificationReceived requires that the session ended for the time dropped, by
// a Cease/Administrative Reset that Ze received (RFC 4486 Section 3, subcode 4).
func requireGRNotificationReceived(detail *grRetentionPeerDetail, dropped uint64) error {
	if detail.state == peerStateEstablished {
		return errors.New("ze's session with FRR is still established after the clear")
	}
	if detail.dropped != dropped {
		return fmt.Errorf("connections-dropped = %d, want %d", detail.dropped, dropped)
	}
	if !detail.hasLastNotification {
		return errors.New("ze recorded no NOTIFICATION of FRR")
	}
	if detail.lastNotifDirection != zePipeReceived {
		return fmt.Errorf("the last NOTIFICATION was %s, want received", detail.lastNotifDirection)
	}
	if got := [2]uint8{detail.lastNotifCode, detail.lastNotifSubcode}; got != [2]uint8{6, 4} {
		return fmt.Errorf("the last NOTIFICATION was %d/%d, want 6/4", got[0], got[1])
	}
	return nil
}

func requireGRNotificationNoRetention(status grRetentionRIBStatus) error {
	if status.grRestartTime != nil {
		return fmt.Errorf("ze retains FRR for a restart time of %d seconds after its NOTIFICATION, want no gr-state", *status.grRestartTime)
	}
	return nil
}

// requireGRNotificationObserver judges the last event of FRR's route at the observer. A
// withdrawal counts only after the announcement. The record holds other routes too.
func requireGRNotificationObserver(record string, withdrawn bool) error {
	events, err := decodeGRMarkerSink(record)
	if err != nil {
		return err
	}
	announced, held := false, false
	for _, event := range events {
		if event.prefix != grNotificationRoute {
			continue
		}
		if event.withdrawn {
			held = false
			continue
		}
		if event.path != grNotificationPath {
			return fmt.Errorf("the observer got %s with AS_PATH %q, want %q", event.prefix, event.path, grNotificationPath)
		}
		announced, held = true, true
	}
	if !announced {
		return fmt.Errorf("the observer never got %s from ze", grNotificationRoute)
	}
	if held && withdrawn {
		return fmt.Errorf("the observer still holds %s, want its withdrawal", grNotificationRoute)
	}
	if !held && !withdrawn {
		return fmt.Errorf("the observer lost %s before FRR cleared the session", grNotificationRoute)
	}
	return nil
}
