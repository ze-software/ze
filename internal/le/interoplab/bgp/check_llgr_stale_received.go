// Design: docs/architecture/testing/interop.md -- a route received with LLGR_STALE, between FRR peers with and without LLGR.
// Related: check_llgr_stale_received_predicate.go -- the pure predicates this checker calls.
// Related: register_llgr.go -- registers this checker and the frr-backup peer.
// Related: check_rpki_reload.go -- applyZeReload, the reload barrier this checker drives.
// Related: check_export_policy_reload_predicate.go -- the FRR session snapshot compared across the reload.
// RFC: standards/rfc/short/rfc9494.md -- Sections 4.3 and 4.6.
package bgp

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	llgrStaleReceivedScenario = "bgp-llgr-stale-received-frr"

	// llgrStaleSubject is announced by the source with LLGR_STALE and by the
	// backup without it. llgrStaleControl comes from the source alone, without
	// LLGR_STALE. llgrStaleFence is announced and withdrawn by the checker.
	llgrStaleSubject = "198.51.100.0/24"
	llgrStaleControl = "203.0.113.0/24"
	llgrStaleFence   = "192.0.2.0/24"

	llgrStaleZeAS     = "65000"
	llgrStaleSourceAS = "65001"
	llgrStaleBackupAS = "65002"

	// llgrStaleBackupHost is the address prepareBestRouteTransitFRR gives the
	// frr-backup container.
	llgrStaleBackupHost uint8 = 14

	// AS_PATHs as FRR prints them: a source's and a backup's route at the sink,
	// which shares Ze's AS, and a source's route at the external backup.
	llgrStaleSourcePath   = llgrStaleSourceAS
	llgrStaleBackupPath   = llgrStaleBackupAS + " " + llgrStaleBackupAS + " " + llgrStaleBackupAS
	llgrStaleExternalPath = llgrStaleZeAS + " " + llgrStaleSourceAS

	// llgrStaleOrdinaryCommunity is what frr.conf sets on the control.
	llgrStaleOrdinaryCommunity = "65001:100"
	frrCommunityLLGRStale      = "llgrStale"
	frrCommunityNoExport       = "noExport"

	zeShowLLGRStaleSubject = "show rib bgp | limit prefix " + llgrStaleSubject + " | "

	llgrStaleWait = 90 * time.Second
)

// llgrStaleRun is one run of the scenario: the lab, the addresses that name its
// daemons in each other's answers, and the number of the assertion in progress,
// which a failure reports.
type llgrStaleRun struct {
	check              *interoplab.CheckContext
	ze, source, backup string
	assertion          int
}

// llgrStaleSessions holds the sessions of the two peers without LLGR as phase 1
// left them.
type llgrStaleSessions struct {
	backup, sink exportPolicyReloadNeighbor
}

// checkLLGRStaleReceivedFRR proves what Ze does with a route that a neighbor sent
// with LLGR_STALE, against three FRR 10.7.1: the source, with LLGR; a competitor
// for the same prefix in another AS, without it; and an internal receiver without
// it (spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-8 (b)).
//
//   - Assertions 1 to 4, the preconditions: the sessions are up, LLGR was
//     exchanged with the source, and the two others sent no GR and no LLGR. A run
//     that fails here proves nothing about the routes.
//   - Assertions 5 to 8, phase 1: Ze holds both paths and prefers the longer one,
//     and the sink has it.
//   - Assertions 9 to 13, phase 2: the competitor withdraws, and the stale path is
//     all Ze has. Neither neighbor without LLGR gets it, and both hold the control.
//   - Assertions 14 to 17, phase 3: a reload turns `advertise-llgr-stale` on for the
//     sink. It gets the stale path with NO_EXPORT and LOCAL_PREF 0 on the session of
//     phase 1, and the external competitor still does not.
func checkLLGRStaleReceivedFRR(ctx context.Context, check *interoplab.CheckContext) error {
	run := &llgrStaleRun{check: check, assertion: 1}
	fail := func(phase string, cause error) error {
		return checkerFailure(ctx, check.Lab, llgrStaleReceivedScenario, run.assertion, fmt.Errorf("%s: %w", phase, cause))
	}
	if !check.Network.IPv4.IsValid() {
		return fail("preconditions", errors.New("the lab has no selected IPv4 network"))
	}
	run.ze = networkHostAddress(check.Network, zeHostNumber)
	run.source = networkHostAddress(check.Network, frrHostNumber)
	run.backup = networkHostAddress(check.Network, llgrStaleBackupHost)

	if err := run.preconditions(ctx); err != nil {
		return fail("unproven, a precondition does not hold", err)
	}
	sessions, err := run.depreferred(ctx)
	if err != nil {
		return fail("phase 1", err)
	}
	if err := run.withheld(ctx); err != nil {
		return fail("phase 2", err)
	}
	if err := run.delivered(ctx, sessions); err != nil {
		return fail("phase 3", err)
	}
	return nil
}

// preconditions covers assertions 1 to 4.
func (r *llgrStaleRun) preconditions(ctx context.Context) error {
	for _, peer := range []string{peerFRR, bestRouteTransitFRRBackup, peerFRRSink} {
		if err := (bestRouteTransitFRRNative{}).version(ctx, r.check.Lab, peer); err != nil {
			return err
		}
		if err := waitFRRNeighborEstablished(ctx, r.check.Lab, peer, r.ze); err != nil {
			return err
		}
	}
	r.assertion = 2
	if err := r.waitNeighbor(ctx, peerFRR, func(output string) error {
		_, err := llgrParseFRRSession(output, r.ze)
		return err
	}); err != nil {
		return err
	}
	for _, peer := range []string{bestRouteTransitFRRBackup, peerFRRSink} {
		r.assertion++
		if err := r.waitNeighbor(ctx, peer, func(output string) error {
			return requireFRRWithoutGracefulRestart(output, r.ze)
		}); err != nil {
			return err
		}
	}
	return nil
}

// depreferred covers assertions 5 to 8. RFC 9494 Section 4.3.
//
// Ze's own inventory is read before the sink. The sink holds the longer path also
// when the stale one never arrived, and for a moment when it arrived last.
func (r *llgrStaleRun) depreferred(ctx context.Context) (llgrStaleSessions, error) {
	var sessions llgrStaleSessions
	r.assertion = 5
	if err := r.waitSources(ctx, "", r.source, r.backup); err != nil {
		return sessions, err
	}
	if err := r.waitSources(ctx, "limit community 65535:6 | ", r.source); err != nil {
		return sessions, fmt.Errorf("LLGR_STALE on the source's path alone: %w", err)
	}
	r.assertion = 6
	if err := r.waitWinner(ctx, r.backup); err != nil {
		return sessions, err
	}
	r.assertion = 7
	if err := r.quiesce(ctx); err != nil {
		return sessions, err
	}
	if err := r.waitRoute(ctx, peerFRRSink, &llgrStaleRouteWant{prefix: llgrStaleSubject, asPath: llgrStaleBackupPath}); err != nil {
		return sessions, err
	}
	r.assertion = 8
	var err error
	if sessions.backup, err = r.waitSession(ctx, bestRouteTransitFRRBackup, nil); err != nil {
		return sessions, err
	}
	sessions.sink, err = r.waitSession(ctx, peerFRRSink, nil)
	return sessions, err
}

// withheld covers assertions 9 to 13. RFC 9494 Section 4.3.
//
// The competitor's own table loses the subject the moment its network line goes,
// so its absence there says nothing until Ze has acted. The fence orders the two:
// the source announces it only after Ze selected the stale path and sent what that
// made it owe, so a table that holds the fence is later than any UPDATE Ze sent
// for the subject.
func (r *llgrStaleRun) withheld(ctx context.Context) error {
	r.assertion = 9
	if err := r.network(ctx, bestRouteTransitFRRBackup, llgrStaleBackupAS, "no network "+llgrStaleSubject); err != nil {
		return err
	}
	if err := r.waitSources(ctx, "", r.source); err != nil {
		return err
	}
	if err := r.waitWinner(ctx, r.source); err != nil {
		return err
	}
	r.assertion = 10
	if err := r.quiesce(ctx); err != nil {
		return err
	}
	if err := r.network(ctx, peerFRR, llgrStaleSourceAS, "network "+llgrStaleFence); err != nil {
		return err
	}
	for _, peer := range []string{peerFRRSink, bestRouteTransitFRRBackup} {
		r.assertion++
		if err := r.waitTable(ctx, peer, []string{llgrStaleControl, llgrStaleFence}, []string{llgrStaleSubject}); err != nil {
			return err
		}
	}
	// The community the competitor prints proves that Ze received one, so its
	// absence at the sink is the work of `send none`.
	r.assertion = 13
	if err := r.waitRoute(ctx, bestRouteTransitFRRBackup, &llgrStaleRouteWant{
		prefix: llgrStaleControl, asPath: llgrStaleExternalPath, communities: []string{llgrStaleOrdinaryCommunity},
	}); err != nil {
		return err
	}
	return r.waitRoute(ctx, peerFRRSink, &llgrStaleRouteWant{prefix: llgrStaleControl, asPath: llgrStaleSourcePath})
}

// delivered covers assertions 14 to 17. RFC 9494 Section 4.6.
func (r *llgrStaleRun) delivered(ctx context.Context, before llgrStaleSessions) error {
	r.assertion = 14
	if err := applyZeReload(ctx, r.check.Lab, zeMountedReloadConfig); err != nil {
		return fmt.Errorf("apply ze-reload.conf: %w", err)
	}
	r.assertion = 15
	lastResort := uint32(0)
	if err := r.waitRoute(ctx, peerFRRSink, &llgrStaleRouteWant{
		prefix: llgrStaleSubject, asPath: llgrStaleSourcePath, localPref: &lastResort,
		communities: []string{frrCommunityLLGRStale, frrCommunityNoExport},
	}); err != nil {
		return err
	}
	r.assertion = 16
	if _, err := r.waitSession(ctx, peerFRRSink, &before.sink); err != nil {
		return err
	}
	// The fence again, withdrawn this time: a table without it is later than
	// anything the reload made Ze send the competitor.
	r.assertion = 17
	if err := r.quiesce(ctx); err != nil {
		return err
	}
	if err := r.network(ctx, peerFRR, llgrStaleSourceAS, "no network "+llgrStaleFence); err != nil {
		return err
	}
	if err := r.waitTable(ctx, bestRouteTransitFRRBackup, []string{llgrStaleControl}, []string{llgrStaleFence, llgrStaleSubject}); err != nil {
		return err
	}
	_, err := r.waitSession(ctx, bestRouteTransitFRRBackup, &before.backup)
	return err
}

// waitFRR waits until peer's answer to one vtysh command passes verdict.
func (r *llgrStaleRun) waitFRR(ctx context.Context, peer, command string, verdict func(string) error) error {
	return waitPeerVerdict(ctx, r.check.Lab, peer, []string{cmdVtysh, "-c", command}, llgrStaleWait, time.Second,
		"`"+command+"` at "+peer, verdict)
}

func (r *llgrStaleRun) waitNeighbor(ctx context.Context, peer string, verdict func(string) error) error {
	return r.waitFRR(ctx, peer, "show bgp neighbor "+r.ze+frrJSONSuffix, verdict)
}

func (r *llgrStaleRun) waitRoute(ctx context.Context, peer string, want *llgrStaleRouteWant) error {
	return r.waitFRR(ctx, peer, aggregateShowRoute(want.prefix), func(output string) error {
		return requireLLGRStaleRoute(output, r.ze, want)
	})
}

func (r *llgrStaleRun) waitTable(ctx context.Context, peer string, present, absent []string) error {
	return r.waitFRR(ctx, peer, showTableJSON, func(output string) error {
		return requireFRRTablePrefixes(output, present, absent)
	})
}

// waitSession answers peer's Established session with Ze. With before set, it
// refuses a session other than before, and one that received no UPDATE since.
func (r *llgrStaleRun) waitSession(ctx context.Context, peer string, before *exportPolicyReloadNeighbor) (exportPolicyReloadNeighbor, error) {
	var session exportPolicyReloadNeighbor
	err := r.waitNeighbor(ctx, peer, func(output string) error {
		now, err := decodeExportPolicyReloadNeighbor(output, r.ze)
		if err != nil {
			return err
		}
		session = now
		if before == nil {
			return nil
		}
		return exportPolicyReloadSessionKept(*before, now)
	})
	return session, err
}

// waitSubject waits on Ze's rows of the subject. operation is what follows the
// prefix on the pipe.
func (r *llgrStaleRun) waitSubject(ctx context.Context, operation string, verdict func(string) error) error {
	command := zeShowLLGRStaleSubject + operation
	return waitPeerVerdict(ctx, r.check.Lab, "ze", zeCommand(command), llgrStaleWait, time.Second, "`"+command+"` at ze", verdict)
}

// waitSources waits until Ze holds the subject from exactly sources. narrow is
// empty, or one more pipe operation with its trailing separator.
func (r *llgrStaleRun) waitSources(ctx context.Context, narrow string, sources ...string) error {
	return r.waitSubject(ctx, narrow+zePipeReceived, func(output string) error {
		return requireLLGRStaleSources(output, llgrStaleSubject, sources...)
	})
}

func (r *llgrStaleRun) waitWinner(ctx context.Context, source string) error {
	return r.waitSubject(ctx, zePipeBest, func(output string) error {
		return requireLLGRStaleWinner(output, llgrStaleSubject, source)
	})
}

// network runs one `network` statement, or its `no` form, in peer's BGP instance.
func (r *llgrStaleRun) network(ctx context.Context, peer, asn, statement string) error {
	if _, err := r.check.Lab.Exec(ctx, peer, aggregateNetworkCommand(asn, statement), nil); err != nil {
		return fmt.Errorf("%s at %s: %w", statement, peer, err)
	}
	return nil
}

// quiesce returns once Ze sent every UPDATE that its present state makes it owe.
func (r *llgrStaleRun) quiesce(ctx context.Context) error {
	quiesce := operation{kind: opExec, peer: "ze", command: zeCommand("request quiesce")}
	return runOperation(ctx, r.check.Network, r.check.Lab, &quiesce)
}
