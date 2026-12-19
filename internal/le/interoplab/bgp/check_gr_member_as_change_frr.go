// Design: docs/architecture/testing/interop.md -- another AS takes the address of a member whose routes Ze retains.
// Related: check_gr_member_as_change_frr_predicate.go -- the pure predicates this checker calls.
// Related: prepare_gr_member_as_change_frr.go -- gives the FRR container its second configuration.
// Related: register_gr_member_as_change_frr.go -- registers this checker and its peer preparation.
// Related: check_gr_retention_bird.go -- the waits on Ze's peer row, RIB status and received routes used here.
// RFC: standards/rfc/short/rfc4724.md -- Section 4.2, the stale routes of a peer.
package bgp

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	// grMemberASChangeSecondLog is the `log file` of frr-after.conf.
	grMemberASChangeSecondLog = "/tmp/frr-second.log"

	grMemberASChangeTimeout = 90 * time.Second
	// grMemberASChangeStartTimeout covers a container start and FRR's own.
	grMemberASChangeStartTimeout = 3 * time.Minute
)

// checkGRMemberASChangeFRR proves that Ze ends the retention of a departed peer
// when a router of another AS connects from its address (commit e8e85f18ff,
// spec-irr-policy-per-session AC-41). One FRR container in a listen range is two
// routers in turn, and BIRD is the observer.
//
//   - Assertions 1 to 4: BIRD holds the route of the first router, AS 65002, and
//     Ze negotiated its Restart Time.
//   - Assertions 5 to 8: FRR is killed. Ze retains the route stale, and BIRD still
//     holds it. Without this half the last one would say nothing about retention.
//   - Assertions 9 and 10: the second router, AS 65004, is Established in its own
//     view. Its OPEN carried the Forwarding State bit.
//   - Assertions 11 to 14: BIRD holds the route of the second router and not that
//     of the first, and so does Ze. No End-of-RIB, idle time or Restart Time ended
//     the retention.
//
// The Forwarding State bit and the missing End-of-RIB leave the purge to the
// engine: bgp-gr would keep the stale route for the whole session.
func checkGRMemberASChangeFRR(ctx context.Context, check *interoplab.CheckContext) error {
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, scenarioGRMemberASChangeFRR, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New(scenarioGRMemberASChangeFRR+" has no selected IPv4 network"))
	}
	ze := networkHostAddress(check.Network, zeHostNumber)
	member := networkHostAddress(check.Network, frrHostNumber)

	// Assertions 1 and 2: both sessions are up, and FRR is the first router.
	birdSession := operation{kind: opBIRDSession, argument: birdZeProtocol}
	if err := runOperation(ctx, check.Network, check.Lab, &birdSession); err != nil {
		return fail(1, err)
	}
	if err := waitGRMemberASChangeSession(ctx, check.Lab, ze, grMemberASChangeFirstAS); err != nil {
		return fail(2, err)
	}

	// Assertion 3: the observer holds the first router's route.
	if err := waitGRMemberASChangeTable(ctx, check.Lab, grMemberASChangeFirstPrefix, grMemberASChangeFirstPath, grMemberASChangeSecondPrefix); err != nil {
		return fail(3, err)
	}

	// Assertion 4: Ze negotiated the Restart Time that assertion 14 relies on.
	if _, err := waitGRRetentionPeerDetail(ctx, check.Lab, member, grMemberASChangeTimeout, "the first router up with Graceful Restart", func(detail grRetentionPeerDetail) error {
		return requireGRMemberASChangeFirstUp(&detail)
	}); err != nil {
		return fail(4, err)
	}

	// Assertion 5: select the second configuration, then kill FRR. SIGKILL of
	// PID 1 ends the container's processes, so bgpd sends no NOTIFICATION.
	if _, err := check.Lab.Exec(ctx, peerFRR, []string{"touch", grMemberASChangeFlag}, nil); err != nil {
		return fail(5, fmt.Errorf("select the second FRR configuration: %w", err))
	}
	lost := time.Now()
	if err := check.Lab.Signal(ctx, peerFRR, "KILL"); err != nil {
		return fail(5, fmt.Errorf("kill FRR with SIGKILL: %w", err))
	}
	if _, err := waitGRRetentionPeerDetail(ctx, check.Lab, member, grMemberASChangeTimeout, "the first router down without NOTIFICATION", func(detail grRetentionPeerDetail) error {
		return requireGRMemberASChangeLost(&detail)
	}); err != nil {
		return fail(5, err)
	}

	// Assertions 6 and 7: Ze retains the route, stale.
	if err := waitGRRetentionRIBStatus(ctx, check.Lab, member, grMemberASChangeTimeout, "the retention of the first router", requireGRMemberASChangeRetained); err != nil {
		return fail(6, err)
	}
	if err := waitGRRetentionReceived(ctx, check.Lab, member, grMemberASChangeTimeout, "the first router's route, stale", []string{grMemberASChangeFirstPrefix}, true, nil); err != nil {
		return fail(7, err)
	}

	// Assertion 8: the observer still holds it. Quiesce returns once Ze sent
	// what the loss made it owe, so a withdrawal would have left before this
	// one reading.
	quiesce := operation{kind: opExec, peer: "ze", command: zeCommand("request quiesce")}
	if err := runOperation(ctx, check.Network, check.Lab, &quiesce); err != nil {
		return fail(8, err)
	}
	table, err := check.Lab.Query(ctx, peerBIRD, []string{cmdBirdc, birdShowRouteAll}, nil)
	if err != nil {
		return fail(8, err)
	}
	if err := requireGRMemberASChangeTable(table, grMemberASChangeFirstPrefix, grMemberASChangeFirstPath, grMemberASChangeSecondPrefix); err != nil {
		return fail(8, interoplab.WithSearchedOutput(fmt.Errorf("after the loss of the first router: %w", err), table))
	}

	// Assertions 9 and 10: the second router takes the address.
	if err := check.Lab.Start(ctx, peerFRR); err != nil {
		return fail(9, fmt.Errorf("start FRR as the second router: %w", err))
	}
	if err := waitGRMemberASChangeSession(ctx, check.Lab, ze, grMemberASChangeSecondAS); err != nil {
		return fail(9, err)
	}
	log, err := check.Lab.Query(ctx, peerFRR, []string{cmdCat, grMemberASChangeSecondLog}, nil)
	if err != nil {
		return fail(10, err)
	}
	if err := requireGRMemberASChangeForwarding(log); err != nil {
		return fail(10, interoplab.WithSearchedOutput(err, log))
	}

	// Assertion 11: the observer holds the second router's route, and the first
	// one's is gone.
	if err := waitGRMemberASChangeTable(ctx, check.Lab, grMemberASChangeSecondPrefix, grMemberASChangeSecondPath, grMemberASChangeFirstPrefix); err != nil {
		return fail(11, err)
	}

	// Assertion 12: Ze holds the second router's route alone, fresh.
	if err := waitGRRetentionReceived(ctx, check.Lab, member, grMemberASChangeTimeout, "the second router's route alone", []string{grMemberASChangeSecondPrefix}, false, []string{grMemberASChangeFirstPrefix}); err != nil {
		return fail(12, err)
	}

	// Assertions 13 and 14: nothing else ended the retention.
	if _, err := waitGRRetentionPeerDetail(ctx, check.Lab, member, grMemberASChangeTimeout, "the second router up on the same member", func(detail grRetentionPeerDetail) error {
		return requireGRMemberASChangeSecondUp(&detail)
	}); err != nil {
		return fail(13, err)
	}
	if err := requireGRMemberASChangeMargin(time.Since(lost)); err != nil {
		return fail(14, err)
	}
	return nil
}

// waitGRMemberASChangeSession waits until FRR runs as AS want and reports its
// session with Ze Established. A query fails while the container starts, and the
// wait reads that as no answer yet.
func waitGRMemberASChangeSession(ctx context.Context, lab interoplab.CheckerLab, zeAddress string, want uint32) error {
	command := []string{cmdVtysh, "-c", "show bgp neighbor " + zeAddress + frrJSONSuffix}
	return waitGRMemberASChange(ctx, lab, peerFRR, command, grMemberASChangeStartTimeout, "FRR's own view of its session with ze", func(output string) error {
		return requireGRMemberASChangeSession(output, zeAddress, want)
	})
}

// waitGRMemberASChangeTable waits until BIRD's whole table holds held with the
// AS_PATH path and does not hold absent.
func waitGRMemberASChangeTable(ctx context.Context, lab interoplab.CheckerLab, held, path, absent string) error {
	command := []string{cmdBirdc, birdShowRouteAll}
	return waitGRMemberASChange(ctx, lab, peerBIRD, command, grMemberASChangeTimeout, "BIRD's table with "+held+" and without "+absent, func(output string) error {
		return requireGRMemberASChangeTable(output, held, path, absent)
	})
}

// waitGRMemberASChange queries peer until judge accepts the answer. A timeout
// carries judge's last verdict, so the red names the state the peer was in.
func waitGRMemberASChange(ctx context.Context, lab interoplab.CheckerLab, peer string, command []string, timeout time.Duration, description string, judge func(string) error) error {
	var verdict error
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     timeout,
		Interval:    time.Second,
		Description: description,
	}, func(probe context.Context) (string, error) {
		return lab.Query(probe, peer, command, nil)
	}, func(output string) bool {
		verdict = judge(output)
		return verdict == nil
	})
	if err == nil {
		return nil
	}
	if verdict != nil {
		return fmt.Errorf("%w (last verdict: %w)", err, verdict)
	}
	return err
}
