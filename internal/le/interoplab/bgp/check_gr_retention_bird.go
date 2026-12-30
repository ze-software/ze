// Design: docs/architecture/testing/interop.md -- BIRD 3 Graceful Restart route retention and purge checker.
// Related: check_gr_retention_bird_predicate.go -- the pure JSON and log predicates this checker calls.
// Related: prepare_gr_retention_bird.go -- mounts bird-after.conf and wraps BIRD -R recovery mode.
// Related: register_gr_retention_bird.go -- registers this checker and its peer preparation.
package bgp

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

// checkGRRetentionBIRD proves RFC 4724 Section 4.2 Receiving Speaker route
// retention, stale marking, refresh, and End-of-RIB stale purge against BIRD
// 3.4.0 (spec-single-owner-lifecycle-3-bgp-plugins AC-15).
//
// Assertions 1 to 3 establish the BGP session with BIRD (`graceful restart on`,
// `graceful restart time 120`), verify GR capability negotiation and zero
// NOTIFICATIONs, and confirm Ze holds all 3 initial routes (`10.47.1.0/24`,
// `10.47.2.0/24`, `10.47.3.0/24`) fresh (`stale-routes=0`).
//
// Assertion 4 stages `bird-after.conf` (announcing only `10.47.1.0/24` and
// `10.47.2.0/24`) and creates the recovery flag file, then kills BIRD with
// SIGKILL (no BGP NOTIFICATION).
//
// Assertions 5 to 7 verify that Ze leaves Established with zero NOTIFICATIONs
// (both in `show bgp peer | limit ip <bird>` and Ze logs, R-7), retains all 3
// routes marked stale in `show rib bgp | status` (`routes-in=3`,
// `stale-routes=3`, `gr-state` entry with `restart-time=120`), and marks every
// route `stale=true` at `stale-level=1` in `show rib bgp | received`.
//
// Assertions 8 to 11 restart the BIRD container (`bird -f -R -c
// /run/bird/bird.conf` setting BGP_GRF_RESTART and BGP_GRF_FORWARDING), wait
// for re-establishment and End-of-RIB (`eor-received` raised), and confirm Ze
// holds only the 2 re-announced routes fresh (`routes-in=2`, `stale-routes=0`,
// `gr-state` absent) with `10.47.3.0/24` deleted.
func checkGRRetentionBIRD(ctx context.Context, check *interoplab.CheckContext) error {
	fail := func(assertion int, cause error) error {
		return checkerFailure(ctx, check.Lab, scenarioGRRetentionBIRD, assertion, cause)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("bgp-gr-retention-bird has no selected IPv4 network"))
	}
	bird := labIPv4(check.Network, grRetentionBIRDHost)

	// Assertion 1: BIRD and Ze establish the initial session with GR negotiated.
	birdSession := operation{kind: opBIRDSession, argument: birdZeProtocol}
	if err := runOperation(ctx, check.Network, check.Lab, &birdSession); err != nil {
		return fail(1, err)
	}
	initialPeer, err := waitGRRetentionPeerDetail(ctx, check.Lab, bird, 60*time.Second, "initial established BIRD peer with GR and EOR", func(detail grRetentionPeerDetail) error {
		if detail.state != peerStateEstablished {
			return fmt.Errorf("peer state is %q, want %s", detail.state, peerStateEstablished)
		}
		if detail.established != 1 {
			return fmt.Errorf("connections-established = %d, want 1", detail.established)
		}
		if detail.dropped != 0 {
			return fmt.Errorf("connections-dropped = %d, want 0", detail.dropped)
		}
		if detail.eorReceived < 1 {
			return fmt.Errorf("eor-received = %d, want >= 1", detail.eorReceived)
		}
		if !detail.hasGR {
			return errors.New("graceful-restart capability not negotiated on BIRD session")
		}
		if detail.grRestartTime != grRetentionBIRDRestartTime {
			return fmt.Errorf("graceful-restart restart-time = %d, want %d", detail.grRestartTime, grRetentionBIRDRestartTime)
		}
		return requireGRRetentionNoNotification(detail)
	})
	if err != nil {
		return fail(1, err)
	}

	// Assertion 2: Ze RIB status reports all 3 initial routes fresh.
	if err := waitGRRetentionRIBStatus(ctx, check.Lab, bird, 60*time.Second, "3 initial fresh routes in rib status", func(status grRetentionRIBStatus) error {
		return requireGRRetentionRIBStatus(status, len(grRetentionInitialPrefixes), 0, false, 0)
	}); err != nil {
		return fail(2, err)
	}

	// Assertion 3: Ze received RIB holds all 3 prefixes fresh.
	if err := waitGRRetentionReceived(ctx, check.Lab, bird, 30*time.Second, "3 initial fresh received routes", grRetentionInitialPrefixes, false, nil); err != nil {
		return fail(3, err)
	}

	// Assertion 4: stage bird-after.conf and recovery flag, then SIGKILL BIRD
	// so TCP closes with no BGP NOTIFICATION.
	if err := stageBIRDRecovery(ctx, check.Lab); err != nil {
		return fail(4, err)
	}
	if err := check.Lab.Signal(ctx, peerBIRD, "KILL"); err != nil {
		return fail(4, fmt.Errorf("kill BIRD with SIGKILL: %w", err))
	}

	// Assertion 5: Ze leaves Established with zero NOTIFICATIONs (R-7).
	if _, err := waitGRRetentionPeerDetail(ctx, check.Lab, bird, 30*time.Second, "BIRD peer down without NOTIFICATION", func(detail grRetentionPeerDetail) error {
		if detail.state == peerStateEstablished {
			return errors.New("peer is still established after SIGKILL")
		}
		if detail.established != 1 {
			return fmt.Errorf("connections-established = %d, want 1", detail.established)
		}
		if detail.dropped != 1 {
			return fmt.Errorf("connections-dropped = %d, want 1", detail.dropped)
		}
		return requireGRRetentionNoNotification(detail)
	}); err != nil {
		return fail(5, err)
	}
	if err := waitGRRetentionCleanTCPDropLogs(ctx, check.Lab, bird, 15*time.Second); err != nil {
		return fail(5, err)
	}

	// Assertion 6: Ze retains all 3 routes marked stale in RIB status.
	if err := waitGRRetentionRIBStatus(ctx, check.Lab, bird, 30*time.Second, "3 retained stale routes in rib status", func(status grRetentionRIBStatus) error {
		return requireGRRetentionRIBStatus(status, len(grRetentionInitialPrefixes), len(grRetentionInitialPrefixes), true, grRetentionBIRDRestartTime)
	}); err != nil {
		return fail(6, err)
	}

	// Assertion 7: every received route is present and marked stale=true at stale-level=1.
	if err := waitGRRetentionReceived(ctx, check.Lab, bird, 15*time.Second, "3 stale received routes", grRetentionInitialPrefixes, true, nil); err != nil {
		return fail(7, err)
	}

	// Assertion 8: restart BIRD in graceful restart recovery mode (-R) with bird-after.conf.
	if err := check.Lab.Start(ctx, peerBIRD); err != nil {
		return fail(8, fmt.Errorf("restart BIRD container in recovery mode: %w", err))
	}

	// Assertion 9: session re-establishes and Ze processes BIRD's End-of-RIB with zero NOTIFICATIONs.
	if err := runOperation(ctx, check.Network, check.Lab, &birdSession); err != nil {
		return fail(9, err)
	}
	if _, err := waitGRRetentionPeerDetail(ctx, check.Lab, bird, 60*time.Second, "BIRD peer re-established with EOR", func(detail grRetentionPeerDetail) error {
		if detail.state != peerStateEstablished {
			return fmt.Errorf("peer state is %q, want %s", detail.state, peerStateEstablished)
		}
		if detail.established != 2 {
			return fmt.Errorf("connections-established = %d, want 2", detail.established)
		}
		if detail.dropped != 1 {
			return fmt.Errorf("connections-dropped = %d, want 1", detail.dropped)
		}
		if detail.eorReceived <= initialPeer.eorReceived {
			return fmt.Errorf("eor-received = %d, want > %d (post-restart EOR)", detail.eorReceived, initialPeer.eorReceived)
		}
		return requireGRRetentionNoNotification(detail)
	}); err != nil {
		return fail(9, err)
	}

	// Assertion 10: RIB status drops to 2 fresh routes with 0 stale and no gr-state row.
	if err := waitGRRetentionRIBStatus(ctx, check.Lab, bird, 30*time.Second, "2 fresh routes after post-restart EOR", func(status grRetentionRIBStatus) error {
		return requireGRRetentionRIBStatus(status, len(grRetentionAfterPrefixes), 0, false, 0)
	}); err != nil {
		return fail(10, err)
	}

	// Assertion 11: received RIB holds only the 2 re-announced routes fresh and deletes 10.47.3.0/24.
	if err := waitGRRetentionReceived(ctx, check.Lab, bird, 15*time.Second, "2 fresh received routes with 3rd purged", grRetentionAfterPrefixes, false, []string{grRetentionPrefix3}); err != nil {
		return fail(11, err)
	}
	return nil
}

// stageBIRDRecovery makes the next start of the BIRD container run bird-after.conf with
// -R (prepareGRRetentionBIRD).
func stageBIRDRecovery(ctx context.Context, lab interoplab.CheckerLab) error {
	var stage textbuf.Buffer
	command := stage.Str("cp ").Str(grRetentionBIRDMountedAfter).Byte(' ').Str(grRetentionBIRDRunningConfig).
		Str(" && touch ").Str(grRetentionBIRDRecoveryFlag).String()
	if _, err := lab.Exec(ctx, peerBIRD, []string{grRetentionShell, "-c", command}, nil); err != nil {
		return fmt.Errorf("stage bird-after.conf and recovery flag: %w", err)
	}
	return nil
}

func waitGRRetentionPeerDetail(ctx context.Context, lab interoplab.CheckerLab, bird string, timeout time.Duration, description string, ready func(grRetentionPeerDetail) error) (grRetentionPeerDetail, error) {
	var cmdBuf textbuf.Buffer
	command := zeCommand(cmdBuf.Str("show bgp peer | limit ip ").Str(bird).String())
	env := queryEnvironment("ze", command)
	var matched grRetentionPeerDetail
	var lastErr error
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     timeout,
		Interval:    500 * time.Millisecond,
		Description: description,
	}, func(probeCtx context.Context) (string, error) {
		return lab.Query(probeCtx, "ze", command, env)
	}, func(output string) bool {
		decoded, decodeErr := decodeGRRetentionPeerDetail(output, bird)
		if decodeErr != nil {
			lastErr = decodeErr
			return false
		}
		if checkErr := ready(decoded); checkErr != nil {
			lastErr = checkErr
			return false
		}
		matched = decoded
		return true
	})
	if err != nil {
		if lastErr != nil {
			return grRetentionPeerDetail{}, fmt.Errorf("%w (last verdict: %w)", err, lastErr)
		}
		return grRetentionPeerDetail{}, err
	}
	return matched, nil
}

func waitGRRetentionRIBStatus(ctx context.Context, lab interoplab.CheckerLab, bird string, timeout time.Duration, description string, ready func(grRetentionRIBStatus) error) error {
	command := zeCommand(zeShowBGPRIBStatus)
	env := queryEnvironment("ze", command)
	var lastErr error
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     timeout,
		Interval:    500 * time.Millisecond,
		Description: description,
	}, func(probeCtx context.Context) (string, error) {
		return lab.Query(probeCtx, "ze", command, env)
	}, func(output string) bool {
		decoded, decodeErr := decodeGRRetentionRIBStatus(output, bird)
		if decodeErr != nil {
			lastErr = decodeErr
			return false
		}
		if checkErr := ready(decoded); checkErr != nil {
			lastErr = checkErr
			return false
		}
		return true
	})
	if err != nil {
		if lastErr != nil {
			return fmt.Errorf("%w (last verdict: %w)", err, lastErr)
		}
		return err
	}
	return nil
}

func waitGRRetentionReceived(ctx context.Context, lab interoplab.CheckerLab, bird string, timeout time.Duration, description string, wantPrefixes []string, wantStale bool, wantAbsent []string) error {
	command := zeCommand(grRetentionShowReceived)
	env := queryEnvironment("ze", command)
	var lastErr error
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     timeout,
		Interval:    500 * time.Millisecond,
		Description: description,
	}, func(probeCtx context.Context) (string, error) {
		return lab.Query(probeCtx, "ze", command, env)
	}, func(output string) bool {
		if checkErr := requireGRRetentionReceivedRoutes(output, bird, wantPrefixes, wantStale, wantAbsent); checkErr != nil {
			lastErr = checkErr
			return false
		}
		return true
	})
	if err != nil {
		if lastErr != nil {
			return fmt.Errorf("%w (last verdict: %w)", err, lastErr)
		}
		return err
	}
	return nil
}

func waitGRRetentionCleanTCPDropLogs(ctx context.Context, lab interoplab.CheckerLab, bird string, timeout time.Duration) error {
	var lastErr error
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     timeout,
		Interval:    500 * time.Millisecond,
		Description: "ze tcp-failure session closed log without NOTIFICATION",
	}, func(probeCtx context.Context) (string, error) {
		logs, logErr := lab.Logs(probeCtx, "ze", grRetentionLogLinesMax)
		if logErr != nil {
			return "", logErr
		}
		if !logs.Available {
			return "", errors.New("ze logs were not read")
		}
		return logs.Text, nil
	}, func(logs string) bool {
		if checkErr := requireGRRetentionCleanTCPDropLogs(logs, bird); checkErr != nil {
			lastErr = checkErr
			return false
		}
		return true
	})
	if err != nil {
		if lastErr != nil {
			return fmt.Errorf("%w (last verdict: %w)", err, lastErr)
		}
		return err
	}
	return nil
}
