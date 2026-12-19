// Design: docs/architecture/plugin/rib-storage-design.md -- optional RS read failures.
// Related: replay_sources.go -- the wait that endReplaySourceWait ends.
package rs

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	departedSourceReplayRetries = 10
	inFlightSourceWaitBudget    = time.Second
	inFlightSourcePollInitial   = time.Millisecond
)

// optionalReceiveReadError marks a failed pre-output read against the optional
// receive store (such as checkColdRoutes before RelayStoredRoute is
// dispatched). Distinct from replayOutputError so finishOptionalReplayRead
// completes mandatory FlowSpec replay, EOR, and signalSessionReady instead of
// wedging FencesLiveForwards. The zero value is invalid.
type optionalReceiveReadError struct{ cause error }

func (e *optionalReceiveReadError) Error() string { return e.cause.Error() }
func (e *optionalReceiveReadError) Unwrap() error { return e.cause }

// replayOutputError marks a failed required relay, distinct from its caller's
// optional page read. The zero value is invalid; relayReplayRead produces it
// only for a non-nil output result. It carries no persistent history.
type replayOutputError struct{ cause error }

func (e *replayOutputError) Error() string { return e.cause.Error() }
func (e *replayOutputError) Unwrap() error { return e.cause }

// isDepartedSourceRelayError reports whether a joined relay failure came from
// an original source session going down mid-page rather than from the
// destination peer or transport. Only joined errors (every admitted write
// settled) are eligible for a bounded retry while the source's DOWN reaches
// this plugin.
func isDepartedSourceRelayError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "original cold relay source ended without retained membership") ||
		strings.Contains(msg, "source peer is not an established peer") ||
		strings.Contains(msg, "source peer is not established") ||
		strings.Contains(msg, "stored relay original source is missing or inconsistent")
}

func (rs *routeServer) relayReplayRead(ctx context.Context, destination string, routes []rpc.StoredRoute) error {
	var err error
	for attempt := range departedSourceReplayRetries + 1 {
		err = rs.relayReplayRoutes(ctx, destination, routes)
		if err == nil {
			return nil
		}
		if _, optional := errors.AsType[*optionalReceiveReadError](err); optional {
			return err
		}
		if attempt == departedSourceReplayRetries {
			break
		}
		if !definiteOutputError(err) {
			break
		}
		if !isDepartedSourceRelayError(err) {
			break
		}
		target, ok := ctx.Value(replayTargetKey{}).(rpc.ForwardTarget)
		if !ok {
			break
		}
		if !rs.targetLive(target) {
			break
		}
		timer := time.NewTimer(replayConvergenceDelay)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return &replayOutputError{cause: errors.Join(err, ctx.Err())}
		}
	}
	return &replayOutputError{cause: err}
}

// isReplayStoreAbsent reports whether err says that no running plugin serves the
// receive store's commands. ErrReplayStoreAbsent is that answer to a question
// about source progress, and its text does not carry the engine's marker.
func isReplayStoreAbsent(err error) bool {
	if errors.Is(err, ribevents.ErrReplayStoreAbsent) {
		return true
	}
	return isDispatchUnknownCommand(err)
}

// endReplaySourceWait ends a peer-up replay whose wait for its sources returned
// cause, before any page was read. An absent store or a refused question is an
// optional read that failed: the client still gets its FlowSpec rules, its
// End-of-RIB and its readiness (finishOptionalReplayRead). A store that stayed
// behind until the wait expired would leave the client without routes or with
// withdrawn ones, so that replay is reported as failed, with the sources still
// owed and, as the fix, the reset of the first one and then of the client
// (replayFailureFix). A wait that was canceled belongs to a plugin that is
// stopping.
func (rs *routeServer) endReplaySourceWait(wait, parent context.Context, key workerKey, generation, cut, initial uint64, cause error) {
	if wait.Err() == nil {
		rs.finishOptionalReplayRead(parent, key, generation, cut, initial, cause)
		return
	}
	if errors.Is(wait.Err(), context.Canceled) {
		logger().Debug("peer-up replay stopped while it waited for its sources", "peer", key.address, "error", cause)
		return
	}
	cause = fmt.Errorf("the stored routes were not up to date with what the other peers had sent before this peer came up: %w", cause)
	logger().Warn("peer-up replay gave up waiting for its sources; this peer was sent no stored route",
		"code", lifecycleDoctorCode,
		"peer", key.address, "cut", cut, "error", cause,
		"fix", replayFailureFix(key.address, cause))
	rs.failReplay(key, generation, cause)
}

// replayFailureFix is the command line that can end the cause of client's failed
// replay. A replay that gave up on its sources needs a new session of one of them,
// which starts the count of both plugins again, and then one of the client:
// nothing replays to the session that failed.
func replayFailureFix(client netip.Addr, cause error) string {
	if behind, ok := errors.AsType[*ribevents.ReplaySourcesBehindError](cause); ok {
		return resetPeerFix(behind.First().String()) + " && " + resetPeerFix(client.String())
	}
	return lifecycleDoctorFix
}

// replayFailureEffect says what a failed replay left the client without.
func replayFailureEffect(cause error) string {
	if _, ok := errors.AsType[*ribevents.ReplaySourcesBehindError](cause); ok {
		return "the peer was sent no stored route and no End-of-RIB, and receives nothing until its session restarts"
	}
	return "the peer may be missing routes learned before it came up"
}

func (rs *routeServer) finishOptionalReplayRead(parent context.Context, key workerKey, generation, cut, initial uint64, cause error) {
	if _, ok := errors.AsType[*replayOutputError](cause); ok {
		rs.failReplay(key, generation, cause)
		return
	}
	absent := isReplayStoreAbsent(cause)
	if absent {
		rs.noteReplayStore(true)
		rs.adjRibInMissingOnce.Do(func() {
			rs.warnLifecycle("bgp-adj-rib-in not loaded; peer-up replay limited to authorized FlowSpec routes", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix)
		})
	} else {
		rs.warnLifecycle("optional RS receive-store read remains owed; current reconciliation will retry it", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "source-owner", key.owner, "connection-id", key.connectionID, "error", cause)
	}
	if err := rs.replayFlowSpecs(parent, key, generation, cut); err != nil {
		rs.failReplay(key, generation, err)
		return
	}
	rs.finishReplayOutput(parent, key, generation, initial)
	if absent {
		return
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	actor := rs.peers[key]
	if actor == nil {
		return
	}
	if actor.ReplayGen != generation {
		return
	}
	if actor.replayFailure != nil {
		return
	}
	actor.replayFailure = cause
}
