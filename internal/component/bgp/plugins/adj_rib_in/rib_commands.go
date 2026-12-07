// Design: docs/architecture/plugin/rib-storage-design.md — Adj-RIB-In command handlers
// Overview: rib.go — core types, event handlers, and raw hex storage
// Related: rib_validation.go — RPKI validation gate (pending routes, timeout, state constants)
package adj_rib_in

import (
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// JSON keys of a route in the adj-rib-in command and validation answers. Each
// key is named once so the show, dump and validation payloads cannot drift.
const (
	routeKeyPeer            = "peer"
	routeKeyPeerName        = "peer-name"
	routeKeyPeerOwner       = "peer-owner"
	routeKeyFamily          = "family"
	routeKeyPrefix          = "prefix"
	routeKeyPathID          = "path-id"
	routeKeyConnectionID    = "connection-id"
	routeKeyAttrHex         = "attr-hex"
	routeKeyNHopHex         = "nhop-hex"
	routeKeyNLRIHex         = "nlri-hex"
	routeKeyValidationState = "validation-state"
	routeKeyIneligible      = "ineligible"
	routeKeyFiltered        = "filtered"
	routeKeyFilterStep      = "filter-step"

	// replayKeyReplayed counts the routes a replay sent.
	replayKeyReplayed = "replayed"
)

const (
	acceptRoutesUsage = "ze request bgp adj-rib-in accept-routes <peer> <family> <prefix> <pathID> <state> [<msgID> [<peerOwner> <connectionID>]]"
	rejectRoutesUsage = "ze request bgp adj-rib-in reject-routes <peer> <family> <prefix> <pathID> [<msgID> [<peerOwner> <connectionID>]]"
)

var (
	errAdjRibInReplayRequiresTarget         = errors.New("request bgp adj-rib-in replay requires target peer address")
	errAdjRibInReplayRoutesArgs             = errors.New("request bgp adj-rib-in replay-routes requires <target> <from-index> [<max-msg-id>]")
	errAcceptRoutesRequiresPeerFamilyPrefix = opererr.New(
		"accept-routes requires: <peer> <family> <prefix> <pathID> <state> [<msgID> [<peerOwner> <connectionID>]]",
		"accept-routes needs the route target and validation state, with optional generation msgID and paired source provenance",
		acceptRoutesUsage,
	)
	errRejectRoutesRequiresPeerFamilyPrefix = opererr.New(
		"reject-routes requires: <peer> <family> <prefix> <pathID> [<msgID> [<peerOwner> <connectionID>]]",
		"reject-routes needs the route target, with optional generation msgID and paired source provenance",
		rejectRoutesUsage,
	)
	errRevalidateRequiresFamilyPrefix = errors.New("revalidate requires: <family> <prefix>")
	errBatchValidateStride            = errors.New("batch-validate requires args in groups of 9: action peer family prefix pathID state msgID peerOwner connectionID")
)

// handleCommand processes command requests via SDK execute-command callback.
// Returns (status, data, error) for the SDK to send back to the engine.
func (r *AdjRIBInManager) handleCommand(command string, args []string, peer string) (string, any, error) {
	switch command {
	case "show bgp adj-rib-in status":
		return statusDone, r.status(), nil
	case "show bgp adj-rib-in":
		return statusDone, r.show(showSelector(args, peer)), nil
	case "request bgp adj-rib-in replay":
		return r.replayCommand(args)
	case ribevents.ReplayRoutesCommand:
		return r.replayRoutesCommand(args)
	case ribevents.ReplayPathCommand:
		return r.replayPathCommand(args)
	case eligibilityCommand:
		return r.eligibilityAnswerCommand(args)
	case "request bgp adj-rib-in claim-replay":
		return r.claimReplayCommand()
	case "request bgp adj-rib-in enable-validation":
		return r.announcedGateCommand(r.enableValidationCommand(args))
	case "request bgp adj-rib-in disable-validation":
		return r.announcedGateCommand(r.disableValidationCommand())
	case "request bgp adj-rib-in accept-routes":
		return r.acceptRoutesCommand(args)
	case "request bgp adj-rib-in reject-routes":
		return r.rejectRoutesCommand(args)
	case rpc.BatchValidateCommand:
		return r.batchValidateCommand(args)
	case "request bgp adj-rib-in revalidate":
		return r.revalidateCommand(args)
	} // unknown commands return error below
	return statusError, "", fmt.Errorf("unknown command: %s", command)
}

// JSON keys of the adj-rib-in command responses.
const (
	jsonKeyEarly                        = "early"
	jsonKeyDropped                      = "dropped"
	jsonKeyStatus                       = "status"
	statusKeyValidationDecisionsDropped = "validation-decisions-dropped"
)

// parseDecisionMsgID parses a validation decision's decimal uint64 message ID.
// Zero means an unversioned decision; values outside 0..2^64-1 are refused.
func parseDecisionMsgID(raw string) (uint64, error) {
	return strconv.ParseUint(raw, 10, 64)
}

// validateDecisionProvenance enforces that peerOwner and connectionID are either
// both zero (observational) or both nonzero (owned physical source).
func validateDecisionProvenance(owner, connection uint64) error {
	if owner == 0 {
		if connection != 0 {
			return errors.New("source connection has no original owner; submit the received peer-owner")
		}
		return nil
	}
	if connection == 0 {
		return errors.New("source owner has no original connection; submit the received connection-id")
	}
	return nil
}

// parseDecisionProvenance parses and validates the paired decimal uint64
// (peerOwner, connectionID) tokens shared by batch-validate, accept-routes,
// and reject-routes.
func parseDecisionProvenance(ownerRaw, connectionRaw string) (uint64, uint64, error) {
	owner, err := strconv.ParseUint(ownerRaw, 10, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid peerOwner %q: %w", ownerRaw, err)
	}
	connection, err := strconv.ParseUint(connectionRaw, 10, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid connectionID %q: %w", connectionRaw, err)
	}
	if err := validateDecisionProvenance(owner, connection); err != nil {
		return 0, 0, err
	}
	return owner, connection, nil
}

// parseIndividualDecisionIdentity parses optional trailing
// [<msgID> [<peerOwner> <connectionID>]] arguments for accept-routes and
// reject-routes using the same uint64 and provenance-pairing rules as
// batchValidateCommand.
func parseIndividualDecisionIdentity(cmdName string, extra []string, usageErr error, fix string) (msgID, owner, connection uint64, err error) {
	switch len(extra) {
	case 0:
		return 0, 0, 0, nil
	case 1:
		msgID, err = parseDecisionMsgID(extra[0])
		if err != nil {
			return 0, 0, 0, opererr.Wrap(err,
				cmdName+": invalid msgID "+strconv.Quote(extra[0]),
				"msgID must be an unsigned 64-bit integer from the received UPDATE event (or 0 for an unversioned decision)",
				fix,
			)
		}
		return msgID, 0, 0, nil
	case 2:
		return 0, 0, 0, opererr.New(
			cmdName+": peerOwner requires connectionID",
			"peerOwner and connectionID must be supplied together as a pair",
			fix,
		)
	case 3:
		msgID, err = parseDecisionMsgID(extra[0])
		if err != nil {
			return 0, 0, 0, opererr.Wrap(err,
				cmdName+": invalid msgID "+strconv.Quote(extra[0]),
				"msgID must be an unsigned 64-bit integer from the received UPDATE event (or 0 for an unversioned decision)",
				fix,
			)
		}
		owner, connection, err = parseDecisionProvenance(extra[1], extra[2])
		if err != nil {
			return 0, 0, 0, opererr.Wrap(err,
				cmdName+": invalid source provenance",
				"peerOwner and connectionID must be unsigned 64-bit integers supplied together (both 0 or both nonzero)",
				fix,
			)
		}
		return msgID, owner, connection, nil
	default:
		return 0, 0, 0, usageErr
	}
}

// individualDecisionResponse builds the command payload for accept-routes and
// reject-routes from an explicit decisionOutcome.
func individualDecisionResponse(outcome decisionOutcome) map[string]any {
	resp := map[string]any{jsonKeyStatus: "ok"}
	switch outcome {
	case decisionEarly:
		resp[jsonKeyEarly] = true
	case decisionDropped:
		resp[jsonKeyDropped] = true
	case decisionApplied, decisionIgnored:
		// Applied to a present route or ignored as stale/unadmitted.
	case decisionOutcomeUnspecified:
		panic("BUG: adj-rib-in: unspecified validation decision outcome")
	default:
		panic("BUG: adj-rib-in: unexpected validation decision outcome")
	}
	return resp
}

// applyIndividualDecisionLocked dispatches an individual accept-routes or
// reject-routes decision. Paired nonzero provenance routes directly through
// applyDecision (subject to sourceDecisionAdmittedLocked). A nonzero MsgID
// without provenance stays strictly observational (owner 0, connectionID 0) and
// never matches an owned peer session. Unversioned decisions without provenance
// use applyOperatorDecisionLocked to act on present routes only.
// Caller MUST hold mu and finish with unlockValidationCommand.
func (r *AdjRIBInManager) applyIndividualDecisionLocked(peerAddr netip.Addr, rKey compactRouteKey, d *rpc.ValidationDecision) decisionOutcome {
	if d.PeerOwner != 0 {
		return r.applyDecision(receivedPeerOf(peerAddr, d.PeerOwner, d.ConnectionID), rKey, d)
	}
	if d.MsgID != 0 {
		return r.applyDecision(receivedPeer{address: peerAddr}, rKey, d)
	}
	return r.applyOperatorDecisionLocked(peerAddr, rKey, d)
}

const (
	batchValidateStride   = 9
	maxBatchValidateCount = 256 // higher than rpki sender's 128: external plugins may batch up to 256
)

// handleBatchValidateTyped processes typed validation decisions from the
// DirectBridge fast path, bypassing string serialization entirely.
// Pre-validates all decisions before mutating state (same as batchValidateCommand).
func (r *AdjRIBInManager) handleBatchValidateTyped(decisions []rpc.ValidationDecision) (result *rpc.BatchValidateResult, err error) {
	if err := r.admitMutation(true); err != nil {
		return nil, err
	}
	defer r.mutationMu.Unlock()
	if len(decisions) == 0 {
		return &rpc.BatchValidateResult{}, nil
	}
	if len(decisions) > maxBatchValidateCount {
		return nil, fmt.Errorf("batch-validate: %d decisions exceeds maximum %d", len(decisions), maxBatchValidateCount)
	}
	peerAddrs := make([]netip.Addr, len(decisions))
	for i := range decisions {
		if decisions[i].Accept && decisions[i].Ineligible {
			return nil, fmt.Errorf("batch-validate: accept and ineligible are mutually exclusive at index %d", i)
		}
		// RFC requirement: RFC6811-2-1 -- accepted routes retain any of the
		// three lookup results defined by RFC 6811 Section 2.
		if (decisions[i].Accept || decisions[i].Ineligible) &&
			decisions[i].ValState != ValidationValid &&
			decisions[i].ValState != ValidationNotFound &&
			decisions[i].ValState != ValidationInvalid {
			return nil, fmt.Errorf("batch-validate: invalid validation state %d at index %d (expected 1=Valid, 2=NotFound, or 3=Invalid)", decisions[i].ValState, i)
		}
		if err := validateDecisionProvenance(decisions[i].PeerOwner, decisions[i].ConnectionID); err != nil {
			return nil, fmt.Errorf("batch-validate: index %d: %w", i, err)
		}
		addr, err := netip.ParseAddr(decisions[i].PeerAddr)
		if err != nil {
			return nil, fmt.Errorf("batch-validate: invalid peer address %q at index %d: %w (expected an IP address)", decisions[i].PeerAddr, i, err)
		}
		peerAddrs[i] = addr
	}

	r.mu.Lock()
	defer r.unlockValidationResult(&err)

	var accepted, rejected, early, dropped int
	for i := range decisions {
		d := &decisions[i]
		peerAddr := peerAddrs[i]
		dFam, _ := family.LookupFamily(d.Family)
		rKey := routeKeyFromStrings(dFam, d.Prefix, d.PathID)
		switch r.applyDecision(receivedPeerOf(peerAddr, d.PeerOwner, d.ConnectionID), rKey, d) {
		case decisionEarly:
			early++
		case decisionDropped:
			dropped++
		case decisionApplied, decisionIgnored:
			// Applied to a present route or ignored as stale/unadmitted.
		case decisionOutcomeUnspecified:
			panic("BUG: adj-rib-in: unspecified validation decision outcome")
		default:
			panic("BUG: adj-rib-in: unexpected validation decision outcome")
		}
		if d.Accept {
			accepted++
		} else {
			rejected++
		}
	}

	return &rpc.BatchValidateResult{
		Accepted: accepted,
		Rejected: rejected,
		Early:    early,
		Dropped:  dropped,
	}, nil
}

// batchValidateCommand processes multiple accept/reject decisions under a single lock.
// Args are groups of 9: action("a"|"r"|"i"), peer, family, prefix, pathID, state, msgID, owner, connection.
// State is 1=Valid, 2=NotFound, 3=Invalid for accepted or retained routes.
//
// Pre-validates the entire args slice before mutating state so a parse error
// mid-batch does not leave the RIB partially applied.
func (r *AdjRIBInManager) batchValidateCommand(args []string) (string, any, error) {
	if len(args)%batchValidateStride != 0 {
		return statusError, "", errBatchValidateStride
	}

	n := len(args) / batchValidateStride
	if n > maxBatchValidateCount {
		return statusError, "", fmt.Errorf("batch-validate: %d decisions exceeds maximum %d", n, maxBatchValidateCount)
	}
	decisions := make([]rpc.ValidationDecision, n)
	for i := range n {
		off := i * batchValidateStride
		act := args[off]
		if act != "a" && act != "r" && act != "i" {
			return statusError, "", fmt.Errorf("batch-validate: unknown action %q at index %d (expected a, r, or i)", act, off)
		}
		pathID, err := strconv.ParseUint(args[off+4], 10, 32)
		if err != nil {
			return statusError, "", fmt.Errorf("batch-validate: invalid pathID %q at index %d: %w", args[off+4], off+4, err)
		}
		var valState uint8
		if act != "r" {
			valState, err = parseValidationState(args[off+5])
			if err != nil {
				return statusError, "", err
			}
		}
		msgID, err := parseDecisionMsgID(args[off+6])
		if err != nil {
			return statusError, "", fmt.Errorf("batch-validate: invalid msgID %q at index %d: %w", args[off+6], off+6, err)
		}
		owner, connection, err := parseDecisionProvenance(args[off+7], args[off+8])
		if err != nil {
			return statusError, "", fmt.Errorf("batch-validate: index %d: %w", i, err)
		}
		decisions[i] = rpc.ValidationDecision{
			Accept: act == "a", Ineligible: act == "i", PeerAddr: args[off+1], Family: args[off+2],
			Prefix: args[off+3], PathID: uint32(pathID), ValState: valState, MsgID: msgID, PeerOwner: owner, ConnectionID: connection,
		}
	}

	result, err := r.handleBatchValidateTyped(decisions)
	if err != nil {
		return statusError, "", err
	}
	return statusDone, map[string]any{
		"accepted":     result.Accepted,
		"rejected":     result.Rejected,
		jsonKeyEarly:   result.Early,
		jsonKeyDropped: result.Dropped,
	}, nil
}

func showSelector(args []string, peer string) string {
	if peer != "" && peer != "*" {
		return peer
	}
	if len(args) > 0 {
		return args[0]
	}
	return peer
}

// status returns adj-RIB-in status.
func (r *AdjRIBInManager) status() any {
	r.mu.RLock()
	defer r.mu.RUnlock()

	totalRoutes := 0
	filteredRoutes := 0
	peers := make(map[string]int)
	for peer, routes := range r.ribIn {
		peers[peer.address.String()] += routes.Len()
		totalRoutes += routes.Len()
		routes.Range(func(_ compactRouteKey, _ uint64, rt *RawRoute) bool {
			if rt.ImportFiltered {
				filteredRoutes++
			}
			return true
		})
	}

	return map[string]any{
		"running":                           true,
		"total-routes":                      totalRoutes,
		"filtered-routes":                   filteredRoutes,
		statusKeyValidationDecisionsDropped: r.droppedValidationDecisions,
		"peers":                             peers,
	}
}

// show returns routes for a peer as human-readable JSON.
func (r *AdjRIBInManager) show(selectorStr string) any {
	r.mu.RLock()
	defer r.mu.RUnlock()

	sel := selector.ParseDefault(selectorStr)
	result := make(map[string][]map[string]any)

	for peer, routes := range r.ribIn {
		if !sel.Matches(peer.address) {
			continue
		}
		routeList := make([]map[string]any, 0, routes.Len())
		routes.Range(func(key compactRouteKey, seq uint64, rt *RawRoute) bool {
			keyStr := key.Fam.String() + ":" + key.routeName()
			// RFC 7911 Section 3 reserves no identifier value, so the key shows
			// the identifier whenever the route carries one, zero included.
			if rt.HasPathID {
				keyStr += ":" + textbuf.StringUint32(key.PathID)
			}
			routeMap := map[string]any{
				routeKeyFamily:    rt.Family.String(),
				"key":             keyStr,
				routeKeyNHopHex:   rt.NHopHex,
				routeKeyAttrHex:   rt.AttrHex,
				routeKeyNLRIHex:   rt.NLRIHex,
				"seq-index":       seq,
				routeKeyPeerOwner: textbuf.StringUint(rt.SourceOwner), routeKeyConnectionID: textbuf.StringUint(rt.ConnectionID),
				routeKeyValidationState: rt.ValidationState,
				routeKeyIneligible:      rt.Ineligible,
				routeKeyFiltered:        rt.ImportFiltered,
			}
			if rt.FilterStep != "" {
				routeMap[routeKeyFilterStep] = rt.FilterStep
			}
			routeList = append(routeList, routeMap)
			return true
		})
		if len(routeList) > 0 {
			result[peer.address.String()] = append(result[peer.address.String()], routeList...)
		}
	}

	return map[string]any{"adj-rib-in": result}
}

// replayCommand handles "request bgp adj-rib-in replay" via execute-command.
// Args format: "<target-peer> [<from-index> [<max-msg-id>]]".
// Replays routes from ALL source peers except target, resuming strictly after
// from-index and stopping at the max-msg-id cut.
//
// max-msg-id is the peer-up cut: the reactor MessageID that was the newest the
// CALLER had seen when it made this peer a live forward target. Routes newer
// than that belong to the live rail, so replaying them too would deliver the
// same route twice, in an order decided by goroutine scheduling.
//
// PRESENCE, not value, decides whether the replay is bounded. Supplying the
// argument bounds the replay even at 0; OMITTING it means unbounded, which stays
// correct for a caller that does not track a cut. Treating the VALUE 0 as
// unbounded is what let a peer that established before bgp-rs had taken delivery
// of its first UPDATE (cut 0, the ordinary case) receive every route twice --
// once replayed here, once forwarded live. See replay_cut.go.
func (r *AdjRIBInManager) replayCommand(args []string) (string, any, error) {
	r.replayGuard.RLock()
	defer r.replayGuard.RUnlock()
	if len(args) == 0 {
		return statusError, "", errAdjRibInReplayRequiresTarget
	}

	targetPeer, err := netip.ParseAddr(args[0])
	if err != nil {
		return statusError, "", fmt.Errorf("adj-rib-in replay: invalid target peer address %q: %w (expected an IP address)", args[0], err)
	}
	if r.peerRIBFromDisabled(targetPeer) {
		var problem textbuf.Buffer
		problem.Str("cannot replay learned routes to peer ").Str(args[0])
		var fix textbuf.Buffer
		fix.Str("remove `rib { from disable; }` from the peer's `bus { participant <path> }` entry (peer ").Str(args[0]).Str(")")
		return statusError, "", opererr.New(
			problem.String(),
			"The peer's current session has `rib from disable`, so it does not receive routes from the RIB or learned-route store.",
			fix.String(),
		)
	}
	var fromIndex uint64
	if len(args) > 1 {
		fromIndex, err = strconv.ParseUint(args[1], 10, 64)
		if err != nil {
			return statusError, "", fmt.Errorf("invalid from-index: %s", args[1])
		}
	}
	cut := unboundedReplay()
	if len(args) > 2 {
		maxMsgID, parseErr := strconv.ParseUint(args[2], 10, 64)
		if parseErr != nil {
			return statusError, "", fmt.Errorf("invalid max-msg-id: %s", args[2])
		}
		cut = replayUpTo(maxMsgID)
	}

	routes, maxSeq := r.buildReplayRoutes(targetPeer, fromIndex, cut)

	// The relay carries the whole replay (original arg as the destination), in
	// bounded chunks. A failure surfaces as statusError so the caller can tell a
	// replay that happened from one that did not: bgp-rs logs it at ERROR and
	// skips its delta-convergence loop rather than converging against nothing.
	// It still sends End-of-RIB either way (rs/server_handlers.go, "Always send
	// EOR when replay terminates"), so this is visibility, not suppression.
	if err := r.relayRoutes(args[0], routes); err != nil {
		return statusError, "", fmt.Errorf("adj-rib-in replay to %s: %w", args[0], err)
	}

	// ingested-msg-id is the caller's convergence signal: it lets a cut-bounded
	// caller stop for a reason instead of inferring completion from an empty
	// answer, which an empty STORE also produces. Conflating those two is what
	// let a caller stop at once while the cut was still suppressing the same
	// routes on the live rail, so neither rail delivered them.
	//
	// Omitted rather than zeroed when untracked: 0 is the real "nothing ingested
	// yet" and is precisely the losing case (see replay_cut.go).
	result := map[string]any{"last-index": maxSeq, replayKeyReplayed: len(routes)}
	if pos, tracked := r.ingestPosition(); tracked {
		result["ingested-msg-id"] = pos
	}
	return statusDone, result, nil
}

// claimReplayCommand handles "request bgp adj-rib-in claim-replay".
//
// This is the LATE-JOIN corrective, not the startup path. The startup path is
// declarative: bgp-rs puts the peer-up-replay role in its registration, the
// engine unions the claims of the startup set and delivers them on this
// plugin's Stage-2 configure callback, and applyStartupClaims (rib.go) stands
// self-replay down there -- before the engine starts peers, with no timing
// window. This command exists for a bgp-rs that appears AFTER this plugin was
// configured (mid-life config-reload auto-load, or a respawn), where that
// declaration could not have reached it.
//
// Do not move the startup decision back onto this command. It is dispatched
// from the owner's OnAllPluginsReady, which the engine fans out on detached
// goroutines immediately before StartPeers
// (internal/component/plugin/server/startup.go, sendPostStartupToAll -- waiting
// there deadlocks, as its doc comment records). While that WAS the startup
// path, the first peer raced it by 1-2 ms on an idle host and was replayed
// twice under load.
//
// Standing down matters because the owner does NOT gate the concurrent forward
// while its replay runs: bgp-rs selects forward targets on peer.Up alone
// (rs/server_forward.go selectForwardTargets), deliberately, because excluding a
// replaying peer loses routes and a duplicate UPDATE does not. So ownership being
// settled before a peer establishes is the only thing preventing a doubled replay.
//
// It is deliberately NOT the plain "replay" verb doing the claiming. Latching on
// the first replay had two defects: the FIRST peer-up still raced (nothing had
// claimed yet, so both the self-replay and the owner's replay fired and the route
// went out twice -- the very duplicate this spec fixes), and an operator running
// the diagnostic "request bgp adj-rib-in replay" once on a standalone deployment
// silently disabled peer-up replay for the lifetime of the process.
//
// Hidden from the CLI: this is plumbing between two plugins, not an operator verb.
func (r *AdjRIBInManager) claimReplayCommand() (string, any, error) {
	already := r.replayOwned.Swap(true)
	if !already {
		logger().Info("peer-up replay ownership claimed by another plugin; self-replay disabled")
	}
	return statusDone, map[string]any{"claimed": true, "already-owned": already}, nil
}

// enableValidationCommand can also gate and snapshot retained routes for a
// config change. The snapshot and eligibility transition share the store lock.
func (r *AdjRIBInManager) enableValidationCommand(args []string) (status string, data any, err error) {
	if err := r.admitMutation(true); err != nil {
		return statusError, "", err
	}
	defer r.mutationMu.Unlock()
	refresh := false
	if len(args) > 0 {
		if args[0] == "refresh" {
			refresh = true
			args = args[1:]
		}
	}
	var timeout time.Duration
	if len(args) > 0 {
		if len(args) != 2 {
			return statusError, "", errors.New("enable-validation accepts [refresh] [timeout seconds]")
		}
		if args[0] != "timeout" {
			return statusError, "", errors.New("enable-validation accepts [refresh] [timeout seconds]")
		}
		seconds, err := strconv.ParseUint(args[1], 10, 16)
		if err != nil {
			return statusError, "", fmt.Errorf("validation timeout: %w", err)
		}
		if seconds == 0 {
			return statusError, "", errors.New("validation timeout must be between 1 and 65535 seconds")
		}
		timeout = time.Duration(seconds) * time.Second
	}
	r.mu.Lock()
	defer r.unlockValidationCommand(&status, &data, &err)
	if timeout != 0 {
		r.validationTimeout = timeout
	}
	r.validationEnabled = true
	// In the daemon the lookup is registered in memory. Forked, every other
	// process reaches it through eligibilityCommand, which the announcement
	// names, so its verdict changes are worth noting either way.
	if r.ingestTracked {
		ribevents.RegisterValidationLookup(r.routeEligible, r.routePresent, r.eligibilityProgress)
	}
	r.validationGate = true
	answer := map[string]any{"validation-enabled": true}
	if refresh {
		answer["routes"] = r.suspendForRevalidation()
	}
	return statusDone, answer, nil
}

// acceptRoutesCommand handles "request bgp adj-rib-in accept-routes <peer> <family> <prefix> <pathID> <state> [<msgID> [<peerOwner> <connectionID>]]".
// Promotes a pending route to installed with the given validation state.
func (r *AdjRIBInManager) acceptRoutesCommand(args []string) (status string, data any, err error) {
	if err := r.admitMutation(true); err != nil {
		return statusError, "", err
	}
	defer r.mutationMu.Unlock()
	if len(args) < 5 {
		return statusError, "", errAcceptRoutesRequiresPeerFamilyPrefix
	}

	peerAddr, err := netip.ParseAddr(args[0])
	if err != nil {
		return statusError, "", fmt.Errorf("accept-routes: invalid peer address %q: %w (expected an IP address)", args[0], err)
	}
	fam := args[1]
	prefix := args[2]
	pathID, err := strconv.ParseUint(args[3], 10, 32)
	if err != nil {
		return statusError, "", fmt.Errorf("accept-routes: invalid pathID %q: %w", args[3], err)
	}
	valState, err := parseValidationState(args[4])
	if err != nil {
		return statusError, "", err
	}
	msgID, peerOwner, connectionID, err := parseIndividualDecisionIdentity(
		"accept-routes", args[5:], errAcceptRoutesRequiresPeerFamilyPrefix, acceptRoutesUsage,
	)
	if err != nil {
		return statusError, "", err
	}

	r.mu.Lock()
	defer r.unlockValidationCommand(&status, &data, &err)

	lookupFam, _ := family.LookupFamily(fam)
	rKey := routeKeyFromStrings(lookupFam, prefix, uint32(pathID))
	d := rpc.ValidationDecision{
		Accept:       true,
		ValState:     valState,
		MsgID:        msgID,
		PeerOwner:    peerOwner,
		ConnectionID: connectionID,
	}
	outcome := r.applyIndividualDecisionLocked(peerAddr, rKey, &d)
	return statusDone, individualDecisionResponse(outcome), nil
}

// rejectRoutesCommand handles "request bgp adj-rib-in reject-routes <peer> <family> <prefix> <pathID> [<msgID> [<peerOwner> <connectionID>]]".
// Discards a pending route (does not install it).
func (r *AdjRIBInManager) rejectRoutesCommand(args []string) (status string, data any, err error) {
	if err := r.admitMutation(true); err != nil {
		return statusError, "", err
	}
	defer r.mutationMu.Unlock()
	if len(args) < 4 {
		return statusError, "", errRejectRoutesRequiresPeerFamilyPrefix
	}

	peerAddr, err := netip.ParseAddr(args[0])
	if err != nil {
		return statusError, "", fmt.Errorf("reject-routes: invalid peer address %q: %w (expected an IP address)", args[0], err)
	}
	fam := args[1]
	prefix := args[2]
	pathID, err := strconv.ParseUint(args[3], 10, 32)
	if err != nil {
		return statusError, "", fmt.Errorf("reject-routes: invalid pathID %q: %w", args[3], err)
	}
	msgID, peerOwner, connectionID, err := parseIndividualDecisionIdentity(
		"reject-routes", args[4:], errRejectRoutesRequiresPeerFamilyPrefix, rejectRoutesUsage,
	)
	if err != nil {
		return statusError, "", err
	}

	r.mu.Lock()
	defer r.unlockValidationCommand(&status, &data, &err)

	lookupFam, _ := family.LookupFamily(fam)
	rKey := routeKeyFromStrings(lookupFam, prefix, uint32(pathID))
	d := rpc.ValidationDecision{
		MsgID:        msgID,
		PeerOwner:    peerOwner,
		ConnectionID: connectionID,
	}
	outcome := r.applyIndividualDecisionLocked(peerAddr, rKey, &d)
	return statusDone, individualDecisionResponse(outcome), nil
}

// revalidateCommand handles "request bgp adj-rib-in revalidate <family> <prefix>".
// Returns installed route data for the given prefix so the validator can re-validate.
func (r *AdjRIBInManager) revalidateCommand(args []string) (string, any, error) {
	if len(args) < 2 {
		return statusError, "", errRevalidateRequiresFamilyPrefix
	}

	famStr := args[0]
	prefix := args[1]

	fam, ok := family.LookupFamily(famStr)
	if !ok {
		return statusError, "", fmt.Errorf("unknown family: %s", famStr)
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	var routes []map[string]any
	allPrefixes := prefix == "*"
	for peer, peerRoutes := range r.ribIn {
		peerRoutes.Range(func(key compactRouteKey, _ uint64, rt *RawRoute) bool {
			if rt.Family != fam {
				return true
			}
			if !allPrefixes && key.routeName() != prefix {
				return true
			}
			routes = append(routes, map[string]any{
				routeKeyPeer:            peer.address.String(),
				routeKeyFamily:          famStr,
				routeKeyPrefix:          key.routeName(),
				routeKeyAttrHex:         rt.AttrHex,
				routeKeyNHopHex:         rt.NHopHex,
				routeKeyNLRIHex:         rt.NLRIHex,
				routeKeyValidationState: rt.ValidationState,
				routeKeyIneligible:      rt.Ineligible,
				routeKeyPathID:          rt.PathID,
				"msg-id":                rt.MsgID,
				routeKeyPeerOwner:       textbuf.StringUint(rt.SourceOwner), routeKeyConnectionID: textbuf.StringUint(rt.ConnectionID),
				"source-receipt": textbuf.StringUint(rt.SourceReceipt),
			})
			return true
		})
	}

	return statusDone, map[string]any{"routes": routes}, nil
}
