// Design: docs/architecture/plugin/rib-storage-design.md — Adj-RIB-In command handlers
// Design: docs/architecture/api/commands.md — unified show rib route row layout and nested BGP attributes
// Overview: rib.go — core types and event handlers
// Detail: attr_hex.go — the attr-hex of every answer
// Related: rib_validation.go — RPKI validation gate (pending routes, timeout, state constants)
package adj_rib_in

import (
	"cmp"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/ribinspect"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// Hidden internal plumbing commands served for unified `show rib bgp`.
const (
	cmdAdjRIBInQueryRoutes    = "request bgp adj-rib-in query-routes"
	cmdAdjRIBInQueryPrePolicy = "request bgp adj-rib-in query-pre-policy"
	cmdAdjRIBInQueryStatus    = "request bgp adj-rib-in query-status"
)

// Pipe operation and limit key names understood by bgp-adj-rib-in queries.
const (
	pipeOpLimit      = "limit"
	pipeOpAdjRIBIn   = "adj-rib-in"
	pipeOpPrePolicy  = "pre-policy"
	pipeOpDepth      = "depth"
	pipeOpRecursive  = "recursive"
	pipeOpCount      = "count"
	pipeOpFirst      = "first"
	pipeOpLast       = "last"
	pipeOpMatch      = "match"
	pipeOpStatus     = "status"
	pipeOpSummary    = "summary"
	limitKeyExact    = "exact"
	limitKeyCovering = "covering"
	// limitKeyLongestMatch selects the routes of the most specific prefix
	// containing an address, the answer `show rib bgp | limit longest-match <address>` gives.
	limitKeyLongestMatch = "longest-match"
	// limitKeyASN selects the routes received from the peers whose remote AS
	// is the value, read as the peer selector `as<value>`
	// (selector.OfLimitASN), as `show rib bgp | limit asn` does in the RIB.
	limitKeyASN = "asn"
)

// JSON keys of a route in the adj-rib-in command and validation answers. Each
// key is named once so the show, dump and validation payloads cannot drift.
const (
	routeKeyAddress         = "address"
	routeKeyPeer            = "peer"
	routeKeyPeerName        = "peer-name"
	routeKeyPeerOwner       = "peer-owner"
	routeKeyFamily          = "family"
	routeKeyPrefix          = "prefix"
	routeKeyPathID          = "path-id"
	routeKeyAttributes      = "attributes"
	routeKeyNextHop         = "next-hop"
	routeKeyRoutes          = "routes"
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
	errAdjRibInReplayRequiresTarget         = errors.New("request bgp adj-rib-in replay peer requires target peer address")
	errAdjRibInReplayRoutesArgs             = errors.New("request bgp adj-rib-in replay routes requires <target> <from-index> [<max-msg-id>]")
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
func (r *AdjRIBInManager) handleCommand(command string, args []string, peer string, pipes ...sdk.PipeOperation) (string, any, error) {
	switch command {
	case cmdAdjRIBInQueryStatus:
		return r.queryStatus(showSelector(args, peer), pipes)
	case cmdAdjRIBInQueryRoutes:
		return r.queryRoutes(showSelector(args, peer), pipes)
	case "request bgp adj-rib-in replay peer":
		return r.replayCommand(args)
	case ribevents.ReplayRoutesCommand:
		return r.replayRoutesCommand(args)
	case ribevents.ReplayPathCommand:
		return r.replayPathCommand(args)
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

// routeSource is what a `| limit peer` or `| limit asn` reads of the peer a
// route was received from: its address, its configured name (nameKnown false
// while none was captured, and name then holds nothing to read) and its
// observed remote AS (asKnown false until one is). Every reader of name
// branches on nameKnown first.
type routeSource struct {
	address   netip.Addr
	name      string
	nameKnown bool
	as        uint32
	asKnown   bool
}

// routeSourceLocked answers the routeSource of the received source peer for
// the route of connectionID (0 for the peer rather than one of its routes).
// Caller must hold r.mu.
func (r *AdjRIBInManager) routeSourceLocked(peer receivedPeer, connectionID uint64) routeSource {
	src := routeSource{address: peer.address}
	src.name, src.nameKnown = r.peerNameLocked(peer, connectionID)
	src.as, src.asKnown = r.peerASLocked(peer, connectionID)
	return src
}

// peerNameLocked returns the configured peer name recorded for the given
// received source and connection, by the lookup peerASLocked makes, and false
// when no recorded identity captured a configured name. Caller must hold r.mu.
func (r *AdjRIBInManager) peerNameLocked(peer receivedPeer, connectionID uint64) (string, bool) {
	identity, found := r.peerIdentityLocked(peer, connectionID, func(identity validationPeer) bool { return identity.Name != "" })
	if !found {
		return "", false
	}
	return identity.Name, true
}

// peerASLocked returns the observed remote AS recorded for the given received
// source and connection, by the lookup peerNameLocked makes, and false when no
// recorded identity knows the peer's AS. Caller must hold r.mu.
func (r *AdjRIBInManager) peerASLocked(peer receivedPeer, connectionID uint64) (uint32, bool) {
	identity, found := r.peerIdentityLocked(peer, connectionID, func(identity validationPeer) bool {
		_, known := identity.ASN.ASN()
		return known
	})
	if !found {
		return 0, false
	}
	return identity.ASN.ASN()
}

// peerIdentityLocked returns the recorded identity of the given received
// source that holds the fact holds asks for: the one of connectionID first,
// then one of another connection of the same source, then one of a source at
// the same address, and false when none holds it. Caller must hold r.mu.
func (r *AdjRIBInManager) peerIdentityLocked(peer receivedPeer, connectionID uint64, holds func(validationPeer) bool) (validationPeer, bool) {
	if identity, ok := r.validationPeers[validationPeerKey{source: peer, connection: connectionID}]; ok {
		if holds(identity) {
			return identity, true
		}
	}
	for key, identity := range r.validationPeers {
		if key.source != peer {
			continue
		}
		if holds(identity) {
			return identity, true
		}
	}
	for key, identity := range r.validationPeers {
		if key.source.address != peer.address {
			continue
		}
		if holds(identity) {
			return identity, true
		}
	}
	return validationPeer{}, false
}

// queryStatus answers `show rib bgp | adj-rib-in | status` and `| summary`:
// the status counts over the routes the line's `| limit` operations select,
// selectorStr being the peer the request carries, as for queryRoutes. The
// engine hands the declared operations here and applies none of them, so the
// default selector's value (`show rib bgp | limit prefix 10.0.0.0/24 | adj-rib-in | status`)
// narrows the counts or nothing does.
func (r *AdjRIBInManager) queryStatus(selectorStr string, pipes []sdk.PipeOperation) (string, any, error) {
	limits, err := adjRIBInStatusLimits(pipes)
	if err != nil {
		return statusError, nil, err
	}
	opts, err := parseAdjRIBInQueryPipes(selectorStr, limits, r.inspectionPolicy.Load())
	if err != nil {
		return statusError, nil, err
	}
	data, err := r.statusWithError(&opts)
	if err != nil {
		return statusError, nil, err
	}
	return statusDone, data, nil
}

// adjRIBInStatusLimits answers the operations of a status or summary line
// that parseAdjRIBInQueryPipes reads (the view word, the depth and every
// `| limit`), without the status and summary words themselves. A route
// operation (`| first`, `| last`, `| match`, `| count`) or an operation the
// Adj-RIB-In does not hold is refused: the answer is counts, so it would act
// on nothing and be dropped from the answer.
func adjRIBInStatusLimits(pipes []sdk.PipeOperation) ([]sdk.PipeOperation, error) {
	limits := make([]sdk.PipeOperation, 0, len(pipes))
	for _, op := range pipes {
		switch strings.ToLower(op.Name) {
		case pipeOpStatus, pipeOpSummary:
			continue
		case pipeOpAdjRIBIn, pipeOpDepth, pipeOpRecursive, pipeOpLimit:
			limits = append(limits, op)
			continue
		}
		var problem textbuf.Buffer
		problem.Str("| ").Str(op.Name).Str(" does not apply to the Adj-RIB-In | status")
		return nil, opererr.New(problem.String(),
			"| status and | summary answer counts, not routes; only | limit keys narrow them",
			"ze show rib bgp | adj-rib-in | status")
	}
	return limits, nil
}

// statusWithError returns Adj-RIB-In status with per-peer counts as a JSON row
// array, over the routes opts selects (adjRIBInQueryOptions.admits): every peer
// the peer limit admits keeps its row, counting only its selected routes, and
// the totals count the selected routes. Options with no limit count every route.
func (r *AdjRIBInManager) statusWithError(opts *adjRIBInQueryOptions) (any, error) {
	var peerSel *selector.Selector
	if opts.peerFilter != "" {
		peerSel = selector.ParseDefault(opts.peerFilter)
	}

	r.mu.RLock()
	defer r.mu.RUnlock()
	if opts.hasRPKI && !r.validationEnabled {
		return nil, rpkiDisabledRefusal()
	}
	if err := r.resolveLongestMatchLocked(opts, peerSel); err != nil {
		return nil, err
	}

	// peer is the first configured name a source of the address carries,
	// named false while none has: it is read only when named is true.
	type statusPeerEntry struct {
		addr   netip.Addr
		peer   string
		named  bool
		routes int
	}

	totalRoutes := 0
	filteredRoutes := 0
	byAddr := make(map[netip.Addr]*statusPeerEntry)
	entryOf := func(addr netip.Addr) *statusPeerEntry {
		entry := byAddr[addr]
		if entry == nil {
			entry = &statusPeerEntry{addr: addr}
			byAddr[addr] = entry
		}
		return entry
	}
	nameEntry := func(entry *statusPeerEntry, src routeSource) {
		if entry.named {
			return
		}
		if src.nameKnown {
			entry.peer, entry.named = src.name, true
		}
	}
	defer opts.endWalkLocked()
	var walkErr error
	for peer, table := range r.store.tables {
		if !table.named {
			continue
		}
		table.walkAfter(0, func(route storedRoute) bool {
			facts := route.facts()
			src := r.routeSourceLocked(peer, facts.connectionID)
			_, ok, err := opts.admits(peerSel, src, route, &facts)
			if err != nil {
				walkErr = err
				return false
			}
			if !ok {
				return true
			}
			entry := entryOf(peer.address)
			entry.routes++
			totalRoutes++
			if facts.importFiltered {
				filteredRoutes++
			}
			nameEntry(entry, src)
			return true
		})
		if walkErr != nil {
			return nil, walkErr
		}
		src := r.routeSourceLocked(peer, 0)
		if !admitsPeer(opts.peerFilter, peerSel, src) {
			continue
		}
		nameEntry(entryOf(peer.address), src)
	}

	sorted := make([]*statusPeerEntry, 0, len(byAddr))
	for _, entry := range byAddr {
		sorted = append(sorted, entry)
	}
	slices.SortFunc(sorted, func(a, b *statusPeerEntry) int {
		return a.addr.Compare(b.addr)
	})

	peers := make([]map[string]any, 0, len(sorted))
	for _, entry := range sorted {
		row := map[string]any{
			routeKeyAddress: entry.addr.String(),
			routeKeyRoutes:  entry.routes,
		}
		if entry.named {
			row[routeKeyPeer] = entry.peer
		}
		peers = append(peers, row)
	}

	return map[string]any{
		"running":                           true,
		"total-routes":                      totalRoutes,
		"filtered-routes":                   filteredRoutes,
		statusKeyValidationDecisionsDropped: r.droppedValidationDecisions,
		"peers":                             peers,
	}, nil
}

// rowPostOpKind identifies one ordered row post-processing stage shared by
// `| adj-rib-in` and `| pre-policy`.
type rowPostOpKind uint8

const (
	rowPostOpUnspecified rowPostOpKind = iota
	rowPostOpMatch
	rowPostOpFirst
	rowPostOpLast
)

type rowPostOp struct {
	kind    rowPostOpKind
	pattern string
	n       int
}

type adjRIBInQueryOptions struct {
	peerFilter   string
	hasFamily    bool
	fam          family.Family
	hasPrefix    bool
	prefixFilter netip.Prefix
	prefixRaw    string
	longerFilter netip.Prefix
	hasExact     bool
	exactFilter  netip.Prefix
	exactRaw     string
	coveringAddr netip.Addr
	// longestMatchAddr is the address of `| limit longest-match` (valid when
	// requested), and longestBits, per family, the length of the most specific
	// prefix containing it among the routes the other limits admit: resolved by
	// resolveLongestMatchLocked before admits reads it.
	longestMatchAddr netip.Addr
	longestBits      map[family.Family]int
	// emptyTable is true when `| limit table` or `| limit table-id` names a
	// routing table other than the main table, which holds every received route
	// (Spec 11 C-1, AC-5).
	emptyTable  bool
	hasRPKI     bool
	rpkiState   uint8
	attrFilters adjRIBInAttrFilters
	// attrVerdicts holds what attrFilters said of each attribute block, for one
	// walk under one hold of the store's lock (endWalkLocked).
	attrVerdicts map[attributesRef]bool
	postOps      []rowPostOp
	countOnly    bool
}

// admitsPeer reports whether the peer src passes the peer selection of a line,
// peerFilter (its `| limit peer` or `| limit asn` selector, "" for every peer)
// through peerSel (peerFilter parsed once, nil when it is ""): an `as<N>`
// selector by the peer's observed remote AS, as the RIB selects
// (selector.MatchesPeerAS), a name selector by the peer's configured name,
// exactly as the RIB and the reactor compare it (selector.MatchesPeerName),
// and any other (an address, a list, a glob) by address, each `!`
// form excluding what its positive form selects. Every Adj-RIB-In view
// selects its peers here: the received routes and their status
// (adjRIBInQueryOptions) and the pre-policy routes (prePolicySelection).
func admitsPeer(peerFilter string, peerSel *selector.Selector, src routeSource) bool {
	if peerFilter == "" {
		return true
	}
	if peerSel.SelectorKind() == selector.KindASN {
		return peerSel.MatchesPeerAS(src.as, src.asKnown)
	}
	// Matches answers false for every address under a name selector, and
	// true under `!<name>`, so a name and its exclusion are judged by the
	// peer's name here: `!edge-a` would otherwise admit edge-a itself.
	if peerSel.SelectorKind() == selector.KindName {
		return peerSel.MatchesPeerName(src.name, src.nameKnown)
	}
	return peerSel.Matches(src.address)
}

// readPeerLimit answers the peer selector the `| limit peer` (asn false) or
// `| limit asn` (asn true) value stands for in the Adj-RIB-In view named view,
// the word after `show rib bgp | ... |`: the value as typed for peer, where "*"
// selects every peer, and `as<value>` for asn (selector.OfLimitASN). held is
// the selector an earlier peer selection of the line answered, "" for none: a
// line selects its peers once, as in the RIB, so a second one is refused, as
// is an asn value that is not an AS number. Every Adj-RIB-In view reads its
// peer limits here.
func readPeerLimit(view string, asn bool, value, held string) (string, error) {
	if asn {
		peerSelector, problem := selector.OfLimitASN(value, held)
		if problem == "" {
			return peerSelector, nil
		}
		return "", opererr.New(problem,
			"| limit asn selects the peers whose remote AS is the number, and a line selects its peers once",
			showRIBLimitFix(limitKeyASN, "65001", view),
		)
	}
	if held == "" {
		return value, nil
	}
	return "", opererr.New(
		"duplicate peer filter: "+strconv.Quote(value)+" after "+strconv.Quote(held),
		"A line selects its peers once, with one | limit peer or one | limit asn",
		showRIBLimitFix(routeKeyPeer, "<peer>", view),
	)
}

// endWalkLocked forgets the verdicts a walk kept for its attribute blocks. An
// attributesRef names a block for as long as the store's lock is held: after it the
// same one can name another route's. So every walk ends with this, before its caller
// releases mu.
func (o *adjRIBInQueryOptions) endWalkLocked() { o.attrVerdicts = nil }

// admits reports whether the stored route, received from the peer src, passes
// every `| limit` of o, and returns the key it is stored under. The route rows
// (queryRoutes) and the status counts (statusWithError) select through it, so
// the two answers agree on a line. The caller holds mu, and calls endWalkLocked
// when its walk is over.
func (o *adjRIBInQueryOptions) admits(peerSel *selector.Selector, src routeSource, route storedRoute, facts *routeFacts) (compactRouteKey, bool, error) {
	if !o.admitsSource(peerSel, src, facts) {
		return compactRouteKey{}, false, nil
	}
	key := route.key()
	if o.longestMatchAddr.IsValid() && !o.admitsLongestMatch(key) {
		return key, false, nil
	}
	admitted, err := o.admitsSelection(key, route, facts)
	return key, admitted, err
}

// admitsLongestMatch reports whether key is the most specific prefix of its
// family containing the longest-match address, as resolveLongestMatchLocked
// recorded it.
func (o *adjRIBInQueryOptions) admitsLongestMatch(key compactRouteKey) bool {
	if !key.Prefix.IsValid() {
		return false
	}
	if !key.Prefix.Contains(o.longestMatchAddr) {
		return false
	}
	bits, held := o.longestBits[key.Fam]
	if !held {
		return false
	}
	return key.Prefix.Bits() == bits
}

// admitsSource reports whether a route passes the limits that need neither its
// key nor its attributes, which a walk asks first because they cost nothing.
func (o *adjRIBInQueryOptions) admitsSource(peerSel *selector.Selector, src routeSource, facts *routeFacts) bool {
	if o.emptyTable {
		return false
	}
	if o.hasFamily && facts.family != o.fam {
		return false
	}
	if o.hasRPKI && facts.validationState != o.rpkiState {
		return false
	}
	return admitsPeer(o.peerFilter, peerSel, src)
}

// admitsSelection reports whether a route that admitsSource let pass passes
// every other `| limit` of o but longest-match, which is judged against what
// this selection holds.
func (o *adjRIBInQueryOptions) admitsSelection(key compactRouteKey, route storedRoute, facts *routeFacts) (bool, error) {
	if o.hasPrefix {
		if o.prefixFilter.IsValid() {
			if !prefixContainedIn(key.Prefix, o.prefixFilter) {
				return false, nil
			}
		} else if !strings.HasPrefix(key.routeName(), o.prefixRaw) {
			return false, nil
		}
	}
	if o.longerFilter.IsValid() && !prefixContainedIn(key.Prefix, o.longerFilter) {
		return false, nil
	}
	if o.hasExact {
		if !o.admitsExact(key) {
			return false, nil
		}
	}
	if o.coveringAddr.IsValid() {
		if !key.Prefix.IsValid() {
			return false, nil
		}
		if !key.Prefix.Contains(o.coveringAddr) {
			return false, nil
		}
	}
	hasNextHop := o.attrFilters.nextHopAddr.IsValid()
	if !hasNextHop {
		if !o.attrFilters.needsAttrBytes() {
			return true, nil
		}
	}
	attributes, nextHop, err := route.octets()
	if err != nil {
		return false, err
	}
	if hasNextHop {
		nh, ok := decodeWireNextHop(facts.family, nextHop, attributes)
		if !ok {
			return false, nil
		}
		if nh != o.attrFilters.nextHopAddr {
			return false, nil
		}
	}
	if !o.attrFilters.needsAttrBytes() {
		return true, nil
	}
	return o.admitsAttributes(route.attributesID(), attributes)
}

// admitsAttributes reports whether an attribute block passes the attribute
// limits. Many routes share one block, so a walk judges each block once.
func (o *adjRIBInQueryOptions) admitsAttributes(id attributesRef, attributes []byte) (bool, error) {
	if verdict, judged := o.attrVerdicts[id]; judged {
		return verdict, nil
	}
	matched, err := o.attrFilters.matchesWireAttrs(attributes, false, false)
	if err != nil {
		return false, err
	}
	if o.attrVerdicts == nil {
		o.attrVerdicts = make(map[attributesRef]bool)
	}
	o.attrVerdicts[id] = matched
	return matched, nil
}

// admitsExact reports whether key is the route `| limit exact` names: the
// prefix when the value parsed as one, else the route's name as typed.
func (o *adjRIBInQueryOptions) admitsExact(key compactRouteKey) bool {
	if o.exactFilter.IsValid() {
		if !key.Prefix.IsValid() {
			return false
		}
		return key.Prefix == o.exactFilter
	}
	return key.routeName() == o.exactRaw
}

func parsePositiveCountArg(opName string, args []string, fix string) (int, error) {
	if len(args) != 1 {
		return 0, opererr.New(
			opName+" requires a positive integer count",
			"Supply a single integer count after | "+opName,
			fix,
		)
	}
	n, err := strconv.Atoi(args[0])
	if err != nil {
		return 0, opererr.New(
			"invalid "+opName+" count "+strconv.Quote(args[0]),
			opName+" expects a positive integer count",
			fix,
		)
	}
	if n < 1 {
		return 0, opererr.New(
			"invalid "+opName+" count "+strconv.Quote(args[0]),
			opName+" expects a positive integer count",
			fix,
		)
	}
	return n, nil
}

func parseAdjRIBInQueryPipes(selectorStr string, pipes []sdk.PipeOperation, definitions *policy.Registry) (adjRIBInQueryOptions, error) {
	opts := adjRIBInQueryOptions{peerFilter: selectorStr}
	if opts.peerFilter == "*" {
		opts.peerFilter = ""
	}
	// pipePeer is the peer selection a `| limit peer` or `| limit asn` of this
	// line already made: a line selects its peers once, as in the RIB.
	pipePeer := ""
	seenLimit := make(map[string]struct{}, len(pipes))
	for _, op := range pipes {
		name := strings.ToLower(op.Name)
		switch name {
		case pipeOpAdjRIBIn, pipeOpDepth, pipeOpRecursive:
			continue
		case pipeOpLimit:
			if len(op.Args) != 2 {
				return adjRIBInQueryOptions{}, opererr.New(
					"limit requires a key and a value",
					"Use | limit <key> <value> with a supported show rib bgp limit key",
					fixShowRIBAdjIn,
				)
			}
			key := strings.ToLower(op.Args[0])
			val := op.Args[1]
			if key != routeKeyPeer && key != limitKeyASN && !isRepeatableLimitKey(key) {
				if _, repeated := seenLimit[key]; repeated {
					return adjRIBInQueryOptions{}, opererr.New(
						"duplicate Adj-RIB-In limit key "+strconv.Quote(key),
						"Use each | limit key at most once on a query",
						fixShowRIBAdjIn,
					)
				}
				seenLimit[key] = struct{}{}
			}
			switch key {
			case routeKeyPeer, limitKeyASN:
				peerSelector, err := readPeerLimit(pipeOpAdjRIBIn, key == limitKeyASN, val, pipePeer)
				if err != nil {
					return adjRIBInQueryOptions{}, err
				}
				pipePeer = peerSelector
				opts.peerFilter = peerSelector
				if peerSelector == "*" {
					opts.peerFilter = ""
				}
			case routeKeyFamily:
				fam, ok := family.LookupFamily(val)
				if !ok {
					return adjRIBInQueryOptions{}, opererr.New(
						"unknown address family "+strconv.Quote(val),
						"Use a registered AFI/SAFI such as ipv4/unicast or ipv6/unicast",
						showRIBLimitFix(routeKeyFamily, "ipv4/unicast", pipeOpAdjRIBIn),
					)
				}
				opts.hasFamily = true
				opts.fam = fam
			case routeKeyPrefix:
				if val == "" {
					return adjRIBInQueryOptions{}, opererr.New(
						"invalid prefix \"\"",
						"limit prefix expects a CIDR prefix or leading prefix text such as 192.0.2.0/24 or 192.0.2.",
						showRIBLimitFix(routeKeyPrefix, "192.0.2.0/24", pipeOpAdjRIBIn),
					)
				}
				opts.hasPrefix = true
				opts.prefixRaw = val
				if pfx, err := netip.ParsePrefix(val); err == nil {
					opts.prefixFilter = pfx.Masked()
				}
			case limitKeyLonger:
				pfx, err := netip.ParsePrefix(val)
				if err != nil {
					return adjRIBInQueryOptions{}, opererr.Wrap(err,
						"invalid prefix "+strconv.Quote(val)+" for limit longer",
						"limit longer expects CIDR notation such as 10.0.0.0/8",
						showRIBLimitFix(limitKeyLonger, "10.0.0.0/8", pipeOpAdjRIBIn),
					)
				}
				opts.longerFilter = pfx.Masked()
			case limitKeyExact:
				opts.hasExact = true
				opts.exactRaw = val
				if pfx, err := netip.ParsePrefix(val); err == nil {
					opts.exactFilter = pfx.Masked()
				}
			case limitKeyCovering:
				addr, err := netip.ParseAddr(val)
				if err != nil {
					return adjRIBInQueryOptions{}, opererr.Wrap(err,
						"invalid IP address "+strconv.Quote(val)+" for limit covering",
						"limit covering expects an IPv4 or IPv6 host address",
						showRIBLimitFix(limitKeyCovering, "192.0.2.1", pipeOpAdjRIBIn),
					)
				}
				opts.coveringAddr = addr
			case limitKeyLongestMatch:
				addr, err := netip.ParseAddr(val)
				if err != nil {
					return adjRIBInQueryOptions{}, opererr.Wrap(err,
						"invalid IP address "+strconv.Quote(val)+" for limit longest-match",
						"limit longest-match expects an IPv4 or IPv6 host address",
						showRIBLimitFix(limitKeyLongestMatch, "192.0.2.1", pipeOpAdjRIBIn),
					)
				}
				opts.longestMatchAddr = addr
			case limitKeyTable:
				if val != rowTableDefault {
					opts.emptyTable = true
				}
			case limitKeyTableID:
				if !holdsTableID(val) {
					opts.emptyTable = true
				}
			case limitKeyRPKI:
				state, err := parseRPKILimit(val)
				if err != nil {
					return adjRIBInQueryOptions{}, err
				}
				opts.hasRPKI = true
				opts.rpkiState = state
			case limitKeyStale:
				return adjRIBInQueryOptions{}, missingFactLimitRefusal(pipeOpAdjRIBIn, limitKeyStale, pipes)
			default:
				if err := parseAttrLimit(pipeOpAdjRIBIn, key, val, definitions, &opts.attrFilters); err != nil {
					return adjRIBInQueryOptions{}, err
				}
			}
		case pipeOpCount:
			opts.countOnly = true
		case pipeOpFirst:
			n, err := parsePositiveCountArg(pipeOpFirst, op.Args, "ze show rib bgp | adj-rib-in | first 10")
			if err != nil {
				return adjRIBInQueryOptions{}, err
			}
			opts.postOps = append(opts.postOps, rowPostOp{kind: rowPostOpFirst, n: n})
		case pipeOpLast:
			n, err := parsePositiveCountArg(pipeOpLast, op.Args, "ze show rib bgp | adj-rib-in | last 10")
			if err != nil {
				return adjRIBInQueryOptions{}, err
			}
			opts.postOps = append(opts.postOps, rowPostOp{kind: rowPostOpLast, n: n})
		case pipeOpMatch:
			if len(op.Args) == 0 {
				return adjRIBInQueryOptions{}, opererr.New(
					"match requires a search pattern",
					"Supply text or a regular expression after | match",
					"ze show rib bgp | adj-rib-in | match 192.0.2",
				)
			}
			opts.postOps = append(opts.postOps, rowPostOp{
				kind:    rowPostOpMatch,
				pattern: strings.Join(op.Args, " "),
			})
		case ribrows.ViewBest, ribrows.ViewHidden, ribrows.ViewECMP, ribrows.ViewTotals, ribrows.ViewHistogram:
			return adjRIBInQueryOptions{}, unsupportedSharedViewRefusal(pipeOpAdjRIBIn, name, pipes)
		default:
			return adjRIBInQueryOptions{}, undeclaredShowRIBOperationRefusal(op.Name)
		}
	}
	return opts, nil
}

func applyRowPipePostProcess(rows []map[string]any, postOps []rowPostOp) ([]map[string]any, error) {
	for _, op := range postOps {
		switch op.kind {
		case rowPostOpMatch:
			matched := make([]map[string]any, 0, len(rows))
			for _, row := range rows {
				encoded, err := json.Marshal(row)
				if err != nil {
					return nil, err
				}
				ok, err := command.RowHoldsText(encoded, op.pattern)
				if err != nil {
					return nil, err
				}
				if ok {
					matched = append(matched, row)
				}
			}
			rows = matched
		case rowPostOpFirst:
			if op.n < len(rows) {
				rows = rows[:op.n]
			}
		case rowPostOpLast:
			if op.n < len(rows) {
				rows = rows[len(rows)-op.n:]
			}
		case rowPostOpUnspecified:
			panic("BUG: adj_rib_in: unspecified row post-processing operation")
		default:
			panic("BUG: adj_rib_in: unexpected row post-processing operation")
		}
	}
	return rows, nil
}

// decodeRouteAttributes decodes the next-hop field and the path attributes of a
// stored route of fam into the nested "attributes" object shared by route rows.
// The result keeps neither slice.
func decodeRouteAttributes(fam family.Family, nextHop, attrBytes []byte) map[string]any {
	attrs := make(map[string]any)
	if len(nextHop) > 0 {
		profile := attribute.MPNextHopProfile(attribute.AFI(fam.AFI), attribute.SAFI(fam.SAFI))
		if hops, err := profile.DecodeNextHops(attribute.AFI(fam.AFI), nextHop); err == nil && hops.Len() != 0 {
			addresses := hops.Slice()
			attrs[routeKeyNextHop] = addresses[0].String()
			if len(addresses) > 1 {
				attrs["link-local-next-hop"] = addresses[1].String()
			}
		}
	}
	if len(attrBytes) > 0 {
		var tb textbuf.Buffer
		iter := attribute.NewAttrIterator(attrBytes)
		for {
			code, flags, raw, more := iter.Next()
			if !more {
				break
			}
			if code == attribute.AttrMPReachNLRI {
				continue
			}
			if code == attribute.AttrMPUnreachNLRI {
				continue
			}
			if code == attribute.AttrNextHop {
				if _, exists := attrs[routeKeyNextHop]; !exists && len(raw) == 4 {
					if addr, ok := netip.AddrFromSlice(raw); ok {
						attrs[routeKeyNextHop] = addr.String()
					}
				}
				continue
			}
			name := tb.Reset().Str("attribute-").Uint(uint64(code)).String()
			var value any = hex.EncodeToString(raw)
			formatter := attribute.GetJSONFormatter(code)
			decoded, known, parseErr := attribute.ParseKnownAttribute(code, raw, true)
			if parseErr != nil {
				decoded, known, parseErr = attribute.ParseKnownAttribute(code, raw, false)
			}
			if formatter != nil && parseErr == nil && known {
				if encoded := formatter.AppendValue(nil, decoded); encoded != nil {
					name, value = formatter.Key, json.RawMessage(encoded)
				}
			}
			attrs[name] = map[string]any{
				"value":      value,
				"optional":   flags.IsOptional(),
				"transitive": flags.IsTransitive(),
				"partial":    flags.IsPartial(),
			}
		}
	}
	return attrs
}

// queryRoutes returns flat Adj-RIB-In route rows matching the optional peer
// selector and Stage 3 pipe operations (`show rib bgp | adj-rib-in`), carrying
// the fourteen core show rib keys at top level and store fields beside decoded
// path attributes under `attributes` (Spec 11 AC-12, C-3).
func (r *AdjRIBInManager) queryRoutes(selectorStr string, pipes []sdk.PipeOperation) (string, any, error) {
	opts, err := parseAdjRIBInQueryPipes(selectorStr, pipes, r.inspectionPolicy.Load())
	if err != nil {
		return statusError, nil, err
	}

	var peerSel *selector.Selector
	if opts.peerFilter != "" {
		peerSel = selector.ParseDefault(opts.peerFilter)
	}

	type sortableRoute struct {
		addr     netip.Addr
		owner    uint64
		fam      family.Family
		prefix   string
		pathID   uint32
		seq      uint64
		row      map[string]any
		selQuery ribinspect.SelectionQuery
	}

	r.mu.RLock()
	var walkErr error
	if opts.hasRPKI && !r.validationEnabled {
		walkErr = rpkiDisabledRefusal()
	} else {
		walkErr = r.resolveLongestMatchLocked(&opts, peerSel)
	}
	collected := make([]sortableRoute, 0)
	if walkErr == nil && !opts.emptyTable {
		var attrHex attrHexWriter
		for peer, table := range r.store.tables {
			table.walkAfter(0, func(route storedRoute) bool {
				facts := route.facts()
				src := r.routeSourceLocked(peer, facts.connectionID)
				key, ok, err := opts.admits(peerSel, src, route, &facts)
				if err != nil {
					walkErr = err
					return false
				}
				if !ok {
					return true
				}

				routeName := key.routeName()
				keyStr := key.Fam.String() + ":" + routeName
				// RFC 7911 Section 3 reserves no identifier value, so the key shows
				// the identifier whenever the route carries one, zero included.
				if facts.hasPathID {
					keyStr += ":" + textbuf.StringUint32(key.PathID)
				}
				attrBytes, nextHopField, err := route.octets()
				if err != nil {
					walkErr = opererr.Wrap(err,
						"the stored path attributes of "+routeName+" cannot be read",
						"Adj-RIB-In lost the attributes of this route, which is a defect of Ze",
						"ze doctor",
					)
					return false
				}
				nlriHex := hex.EncodeToString(route.appendNLRI(nil))
				attrs := decodeRouteAttributes(facts.family, nextHopField, attrBytes)
				var nextHopVal any
				if nextHop, ok := attrs[routeKeyNextHop]; ok {
					nextHopVal = nextHop
					delete(attrs, routeKeyNextHop)
				}
				var metricVal any
				if med, ok := wireAttrsMED(attrBytes); ok {
					metricVal = med
				}
				attrs[routeKeyAddress] = peer.address.String()
				attrs["key"] = keyStr
				attrs[routeKeyNHopHex] = hex.EncodeToString(nextHopField)
				attrs[routeKeyAttrHex] = attrHex.text(attrBytes, nextHopField, facts.nextHopLeftOut)
				attrs[routeKeyNLRIHex] = nlriHex
				attrs["seq-index"] = facts.sequence
				attrs[routeKeyPeerOwner] = textbuf.StringUint(facts.owner)
				attrs[routeKeyConnectionID] = textbuf.StringUint(facts.connectionID)
				attrs[routeKeyValidationState] = facts.validationState
				attrs[routeKeyIneligible] = facts.ineligible
				attrs[routeKeyFiltered] = facts.importFiltered
				if src.nameKnown {
					attrs[routeKeyPeer] = src.name
				}
				if facts.hasPathID {
					attrs[routeKeyPathID] = facts.pathID
				}
				if facts.filterStep != "" {
					attrs[routeKeyFilterStep] = facts.filterStep
				}

				hiddenVal := false
				var hiddenReasonVal any
				if facts.ineligible {
					hiddenVal = true
					hiddenReasonVal = hiddenReasonValidationIneligible
				} else if facts.importFiltered {
					hiddenVal = true
					hiddenReasonVal = hiddenReasonImportPolicyDenied
				}

				routeMap := map[string]any{
					routeKeyPrefix:     routeName,
					routeKeyFamily:     facts.family.String(),
					rowKeyProtocol:     protocolNameBGP,
					rowKeySelected:     false,
					routeKeyNextHop:    nextHopVal,
					rowKeyInterface:    nil,
					rowKeyDistance:     nil,
					rowKeyMetric:       metricVal,
					rowKeyAge:          nil,
					rowKeyTable:        rowTableDefault,
					rowKeyRouteType:    nil,
					rowKeyHidden:       hiddenVal,
					rowKeyHiddenReason: hiddenReasonVal,
					rowKeyECMPPaths:    nil,
					routeKeyAttributes: attrs,
				}
				owner := facts.owner
				if owner == 0 {
					owner = peer.owner
				}
				selQuery := ribinspect.SelectionQuery{
					Peer:         peer.address,
					PeerOwner:    owner,
					ConnectionID: facts.connectionID,
					Family:       facts.family,
					Prefix:       key.Prefix,
					PathID:       facts.pathID,
					AddPath:      facts.hasPathID,
				}
				if !key.Prefix.IsValid() {
					selQuery.NLRIHex = nlriHex
				}
				collected = append(collected, sortableRoute{
					addr:     peer.address,
					owner:    peer.owner,
					fam:      facts.family,
					prefix:   routeName,
					pathID:   key.PathID,
					seq:      facts.sequence,
					row:      routeMap,
					selQuery: selQuery,
				})
				return true
			})
			if walkErr != nil {
				break
			}
		}
	}
	opts.endWalkLocked()
	r.mu.RUnlock()
	if walkErr != nil {
		return statusError, nil, walkErr
	}

	slices.SortFunc(collected, func(a, b sortableRoute) int {
		return cmp.Or(
			a.addr.Compare(b.addr),
			cmp.Compare(a.owner, b.owner),
			cmp.Compare(a.fam.AFI, b.fam.AFI),
			cmp.Compare(a.fam.SAFI, b.fam.SAFI),
			cmp.Compare(a.prefix, b.prefix),
			cmp.Compare(a.pathID, b.pathID),
			cmp.Compare(a.seq, b.seq),
		)
	})

	needSelection := !opts.countOnly
	if !needSelection {
		for _, op := range opts.postOps {
			if op.kind == rowPostOpMatch {
				needSelection = true
				break
			}
		}
	}
	if needSelection && len(collected) > 0 {
		queries := make([]ribinspect.SelectionQuery, len(collected))
		for i := range collected {
			queries[i] = collected[i].selQuery
		}
		verdicts, selErr := ribinspect.QuerySelectedBatch(context.Background(), r.querySelectedDispatch, queries)
		if selErr != nil {
			return statusError, nil, selectionUnavailableRefusal(selErr, pipes)
		}
		for i, selected := range verdicts {
			collected[i].row[rowKeySelected] = selected
		}
	}

	rows := make([]map[string]any, len(collected))
	for i := range collected {
		rows[i] = collected[i].row
	}

	rows, err = applyRowPipePostProcess(rows, opts.postOps)
	if err != nil {
		return statusError, nil, err
	}
	if opts.countOnly {
		return statusDone, map[string]any{pipeOpCount: len(rows)}, nil
	}
	routesTotal, prefixesTotal, routesSelected := countEnvelopeRows(rows, true)
	return statusDone, map[string]any{
		ribrows.EnvelopeRoutes:         rows,
		ribrows.EnvelopeRoutesTotal:    routesTotal,
		ribrows.EnvelopePrefixesTotal:  prefixesTotal,
		ribrows.EnvelopeRoutesSelected: routesSelected,
	}, nil
}

// show returns flat Adj-RIB-In routes matching selectorStr.
func (r *AdjRIBInManager) show(selectorStr string) any {
	_, data, _ := r.queryRoutes(selectorStr, nil)
	return data
}

// fixReplayPeerUsage is the command form every replay peer refusal names as
// its fix: the target peer, then the optional index and highest message ID.
const fixReplayPeerUsage = "ze request bgp adj-rib-in replay peer <peer> [<from-index> [<max-msg-id>]]"

// replayPeerRefusal builds the operator error for one value of request bgp
// adj-rib-in replay peer: problem names what is wrong with it, value is the
// word typed for it, and cause is the parse error kept as evidence.
func replayPeerRefusal(cause error, problem, value, why string) *opererr.Error {
	var text textbuf.Buffer
	text.Str("request bgp adj-rib-in replay peer: ").Str(problem).Str(` "`).Str(value).Byte('"')
	return opererr.Wrap(cause, text.String(), why, fixReplayPeerUsage)
}

// replayCommand handles "request bgp adj-rib-in replay peer" via execute-command.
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
		return statusError, "", replayPeerRefusal(err, "invalid target peer address", args[0],
			"The target peer must be the IPv4 or IPv6 address of the peer the routes are replayed to.")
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
			return statusError, "", replayPeerRefusal(err, "invalid from-index", args[1],
				"The index to start from must be a non-negative integer, and 0 replays every stored route.")
		}
	}
	cut := unboundedReplay()
	if len(args) > 2 {
		maxMsgID, parseErr := strconv.ParseUint(args[2], 10, 64)
		if parseErr != nil {
			return statusError, "", replayPeerRefusal(parseErr, "invalid max-msg-id", args[2],
				"The highest message ID replayed must be a non-negative integer.")
		}
		cut = replayUpTo(maxMsgID)
	}

	// Read before the walk, for the reason pageAtPosition gives.
	pos, tracked := r.ingestPosition()
	routes, maxSeq, err := r.selfReplayRoutes(targetPeer, fromIndex, cut)
	if err != nil {
		return statusError, "", err
	}

	// The relay carries the whole replay (original arg as the destination), in
	// bounded chunks. A failure surfaces as statusError, so the caller can tell a
	// replay that happened from one that did not. bgp-rs and bgp-rr do not send
	// this command: they read pages with "replay routes" and relay them themselves.
	if err := r.relayRoutes(args[0], routes); err != nil {
		return statusError, "", fmt.Errorf("request bgp adj-rib-in replay peer %s: %w", args[0], err)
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
	if tracked {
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
// the diagnostic "request bgp adj-rib-in replay peer" once on a standalone deployment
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
		ribevents.RegisterValidationOwner(r.validationLookups())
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
	var readErr error
	var attrHex attrHexWriter
	for peer, table := range r.store.tables {
		table.walkAfter(0, func(route storedRoute) bool {
			if route.header().family() != fam {
				return true
			}
			name := route.key().routeName()
			if !allPrefixes && name != prefix {
				return true
			}
			facts := route.facts()
			attributes, nextHop, err := route.octets()
			if err != nil {
				readErr = err
				return false
			}
			routes = append(routes, map[string]any{
				routeKeyPeer:            peer.address.String(),
				routeKeyFamily:          famStr,
				routeKeyPrefix:          name,
				routeKeyAttrHex:         attrHex.text(attributes, nextHop, facts.nextHopLeftOut),
				routeKeyNHopHex:         hex.EncodeToString(nextHop),
				routeKeyNLRIHex:         hex.EncodeToString(route.appendNLRI(nil)),
				routeKeyValidationState: facts.validationState,
				routeKeyIneligible:      facts.ineligible,
				routeKeyPathID:          facts.pathID,
				"msg-id":                facts.messageID,
				routeKeyPeerOwner:       textbuf.StringUint(facts.owner), routeKeyConnectionID: textbuf.StringUint(facts.connectionID),
				"source-receipt": textbuf.StringUint(facts.receipt),
			})
			return true
		})
		if readErr != nil {
			return statusError, "", fmt.Errorf("request bgp adj-rib-in revalidate: %w", readErr)
		}
	}

	return statusDone, map[string]any{"routes": routes}, nil
}

// resolveLongestMatchLocked records in opts, per family, the length of the
// most specific prefix containing the `| limit longest-match` address among
// the routes the other limits admit, so admits keeps only that prefix's
// paths. The longest match is taken over the whole selection, never per peer:
// a peer holding only a shorter covering prefix contributes no row. It does
// nothing when the line names no longest-match. Caller holds r.mu, and keeps it
// for the walk that follows.
func (r *AdjRIBInManager) resolveLongestMatchLocked(opts *adjRIBInQueryOptions, peerSel *selector.Selector) error {
	if !opts.longestMatchAddr.IsValid() {
		return nil
	}
	opts.longestBits = make(map[family.Family]int)
	var walkErr error
	for peer, table := range r.store.tables {
		table.walkAfter(0, func(route storedRoute) bool {
			key := route.key()
			if !key.Prefix.IsValid() {
				return true
			}
			if !key.Prefix.Contains(opts.longestMatchAddr) {
				return true
			}
			facts := route.facts()
			if !opts.admitsSource(peerSel, r.routeSourceLocked(peer, facts.connectionID), &facts) {
				return true
			}
			ok, err := opts.admitsSelection(key, route, &facts)
			if err != nil {
				walkErr = err
				return false
			}
			if !ok {
				return true
			}
			bits, held := opts.longestBits[key.Fam]
			if held {
				if key.Prefix.Bits() <= bits {
					return true
				}
			}
			opts.longestBits[key.Fam] = key.Prefix.Bits()
			return true
		})
		if walkErr != nil {
			return walkErr
		}
	}
	return nil
}
