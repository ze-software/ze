// Design: docs/architecture/plugin/rib-storage-design.md — BMP wire route injection
// RFC: standards/rfc/short/rfc7606.md — path attribute validation before storing
// Overview: rib.go — RIB plugin core types and event handlers
// Related: rib_structured.go — handleReceivedStructured (BGP UPDATE parsing precedent)

package rib

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bufpool"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

var (
	errWithdrawProtocolRequiresProtocolPeerKey    = errors.New("withdraw protocol requires <protocol> <peer-key>")
	errWithdrawRouterRequiresProtocolRouterPrefix = errors.New("withdraw router requires <protocol> <router-prefix>")
	errInjectWireRouteBGPProtocol                 = errors.New("inject-wire-route rejected: protocol \"bgp\" must use the BGP UPDATE path, not protocol injection")
	errInjectWireRouteCommandArgs                 = errors.New("inject-wire-route requires <table-id> <protocol> <peer-key> <base64-update-body>")
)

// injectWireRouteCommand decodes the cross-process wire-route injection command
// sent by the engine when bgp-rib runs forked (`opInjectWireRoute`).
func (r *RIBManager) injectWireRouteCommand(args []string) (string, any, error) {
	if len(args) != 4 {
		return statusError, "", errInjectWireRouteCommandArgs
	}
	tableVal, err := strconv.ParseUint(args[0], 10, 32)
	if err != nil {
		return statusError, "", fmt.Errorf("inject-wire-route: invalid table-id %q: %w", args[0], err)
	}
	body, err := base64.StdEncoding.DecodeString(args[3])
	if err != nil {
		return statusError, "", fmt.Errorf("inject-wire-route: invalid base64 body: %w", err)
	}
	if err := r.handleInjectWireRouteForTable(uint32(tableVal), args[1], args[2], body); err != nil {
		return statusError, "", err
	}
	return statusDone, map[string]any{"injected": true}, nil
}

// handleInjectWireRouteForTable validates tableID and dispatches wire-route
// injection to this RIBManager when tableID matches its routing table.
// Unconfigured or mismatched table IDs are refused fail-closed naming table-id.
func (r *RIBManager) handleInjectWireRouteForTable(tableID uint32, protocol, peerKey string, updateBody []byte) error {
	if err := rpc.ValidateRouteTableID(tableID); err != nil {
		return err
	}
	if tableID != r.tableNumber() {
		return errNoRIBForTable(tableID)
	}
	return r.handleInjectWireRoute(protocol, peerKey, updateBody)
}

// handleInjectWireRoute stores BGP UPDATE routes under a named protocol's
// namespace in the two-level ribInPool. Used by BMP Route Monitoring to
// inject monitored routes without entering best-path selection.
//
// updateBody is the BGP UPDATE payload (RFC 4271 Section 4.3, without
// the 19-byte BGP header). Parsing uses the same WireUpdate path as
// handleReceivedStructured. No encoding context is available (BMP does
// not negotiate capabilities), so add-path is always false. RFC 7606 applies
// as on a BGP session: an UPDATE treated as withdraw removes the routes it
// names, a discarded attribute is stored as an ATTR_TOMBSTONE marker, and a
// repeated attribute keeps its first occurrence. updateBody is never written.
func (r *RIBManager) handleInjectWireRoute(protocol, peerKey string, updateBody []byte) error {
	if len(updateBody) < 4 {
		msg := textbuf.New().Str("bgp-rib: monitored UPDATE for protocol ").Str(protocol).
			Str(" peer ").Str(peerKey).Str(" is too short (").Int(int64(len(updateBody))).Str(" bytes)").String()
		reportErr := raiseTransientIssue(r.issues, "doctor-bmp-malformed-message", peerKey, msg, fixShowErrors)
		logger().Warn("inject-wire-route: UPDATE body too short",
			"code", "doctor-bmp-malformed-message", "protocol", protocol, "peer", peerKey,
			"len", len(updateBody), issuequeue.Outcome(reportErr))
		return nil
	}

	protoID, ok := redistevents.ProtocolIDOf(protocol)
	if !ok {
		msg := textbuf.New().Str("bgp-rib: inject-wire-route received unknown protocol ").Quoted(protocol).String()
		reportErr := raiseTransientIssue(r.issues, diagnostic.CodeDoctorInternalDefect, protocol, msg, fixShowErrors)
		logger().Warn("inject-wire-route: unknown protocol",
			"code", diagnostic.CodeDoctorInternalDefect, "protocol", protocol, issuequeue.Outcome(reportErr))
		return nil
	}
	if protoID == bgpProtocolID {
		// Authenticated received BGP lives in the owner-keyed bgpPeers.
		// Its BGP protocol slot is reserved for explicit manual forwarding
		// input, never an alternate raw receive path.
		msg := textbuf.New().Str("bgp-rib: inject-wire-route rejected protocol bgp for peer ").Str(peerKey).String()
		reportErr := raiseTransientIssue(r.issues, diagnostic.CodeDoctorInternalDefect, peerKey, msg, fixShowErrors)
		logger().Warn("inject-wire-route rejected: protocol \"bgp\" must use the BGP UPDATE path, not protocol injection",
			"code", diagnostic.CodeDoctorInternalDefect, "peer", peerKey, issuequeue.Outcome(reportErr))
		return errInjectWireRouteBGPProtocol
	}

	wu := wireu.NewWireUpdate(updateBody, 0)

	var attrBytes []byte
	attrs, err := wu.Attrs()
	if err == nil && attrs != nil {
		attrBytes = attrs.Packed()
	}

	// RFC 7606: validate path attributes before storing, as for an eBGP session that
	// negotiated four-octet AS numbers. BMP negotiates no capabilities, so the message
	// does not say what the monitored session negotiated. The four-octet reading holds
	// for every body that reaches here: the BMP receiver widens an UPDATE whose per-peer
	// header sets the RFC 7854 Section 4.2 A flag (2-byte AS_PATH) to four-octet form
	// before injecting it (bmp.go, fourOctetUpdate).
	nlriData, nlriErr := wu.NLRI()
	hasNLRI := nlriErr == nil && len(nlriData) > 0
	treatAsWithdraw := false
	if len(attrBytes) > 0 || hasNLRI {
		result := message.ValidateUpdateRFC7606(attrBytes, hasNLRI, false, true)
		switch result.Action {
		case message.RFC7606ActionNone, message.RFC7606ActionAttributeDiscard:
			if result.Action == message.RFC7606ActionAttributeDiscard {
				r.reportInjectedUpdateMalformed(protocol, peerKey, result.Action, result.Description,
					"the UPDATE is stored without the attribute, and an ATTR_TOMBSTONE marker stands in its place")
			}
			var scratch []byte
			wu, attrBytes, scratch = repairInjectedAttrs(updateBody, wu, attrBytes, result)
			if scratch != nil {
				// The scratch buffer holds only the attribute section, and storage keeps none
				// of it past the insert (storage.ParseAttributes interns each value into its
				// pool), so the buffer is free again once this call returns.
				defer injectAttrScratch.Put(scratch)
			}
		case message.RFC7606ActionTreatAsWithdraw:
			r.reportInjectedUpdateMalformed(protocol, peerKey, result.Action, result.Description,
				"the routes the UPDATE names are withdrawn")
			treatAsWithdraw = true
		case message.RFC7606ActionSessionReset:
			// Nothing here can reset the monitored session. Its router does, and reports
			// it with a BMP Peer Down, which withdraws every route of that peer.
			r.reportInjectedUpdateMalformed(protocol, peerKey, result.Action, result.Description,
				"the UPDATE is not stored; only the monitored router can reset its session, and the peer's routes stay until it reports the peer down")
			return nil
		}
	}

	r.peerMu.Lock()
	protoPeers := r.ribInPool[protoID]
	if protoPeers == nil {
		protoPeers = make(map[string]*storage.PeerRIB)
		r.ribInPool[protoID] = protoPeers
	}
	peerRIB := protoPeers[peerKey]
	if peerRIB == nil {
		peerRIB = storage.NewPeerRIB(peerKey)
		protoPeers[peerKey] = peerRIB
	}
	r.peerMu.Unlock()

	if treatAsWithdraw {
		// RFC 7606 Section 2: "the UPDATE message containing the path attribute in
		// question MUST be treated as though all contained routes had been withdrawn
		// just as if they had been listed in the WITHDRAWN ROUTES field (or in the
		// MP_UNREACH_NLRI attribute if appropriate) of the UPDATE message, thus causing
		// them to be removed from the Adj-RIB-In according to the procedures of
		// [RFC4271]."
		//
		// Returning without storing is not that: a prefix stored by an earlier UPDATE
		// would keep its old route. The UPDATE is rewritten into withdraw-only bodies by
		// the synthesis the BGP session ingest uses for the same verdict (session_read.go),
		// and each body takes the path below. Every MP family is accepted (nothing was
		// negotiated to filter on), and no NLRI carries an ADD-PATH identifier, as for
		// every injected UPDATE.
		for _, withdrawal := range message.SynthesizeWithdrawFamilies(updateBody, nil, nil) {
			r.applyInjectedUpdate(peerRIB, wireu.NewWireUpdate(withdrawal, 0), nil)
		}
	} else {
		r.applyInjectedUpdate(peerRIB, wu, attrBytes)
	}

	return nil
}

// injectAttrScratch holds the copy of an injected attribute section that
// RFC 7606 attribute discard rewrites. The section's own two-octet length
// field bounds it at 65535 octets, which is message.ExtMsgLen, so every
// section fits one buffer. Not seeded: a discard is malformed input, and a
// clean UPDATE never takes a buffer.
var injectAttrScratch = bufpool.New(0, message.ExtMsgLen, "bgp-rib-inject-attr-discard")

// repairInjectedAttrs applies the attribute repairs RFC 7606 makes of an UPDATE
// whose verdict is none or attribute-discard, as the BGP session ingest does
// (reactor applyRFC7606), and answers the UPDATE to read routes from, the
// attribute section to store, and the pooled scratch buffer to return to
// injectAttrScratch once the routes are stored (nil when none was taken).
//
// body is the caller's buffer (the BMP receiver's message), so it is never
// written: each repair writes into a buffer this function owns.
func repairInjectedAttrs(body []byte, wu *wireu.WireUpdate, attrBytes []byte,
	result *message.RFC7606ValidationResult,
) (*wireu.WireUpdate, []byte, []byte) {
	var scratch []byte
	if len(result.DuplicateRanges) > 0 {
		// RFC 7606 Section 3.g: "If any other attribute (whether recognized or
		// unrecognized) appears more than once in an UPDATE message, then all the
		// occurrences of the attribute other than the first one SHALL be discarded and
		// the UPDATE message will continue to be processed."
		//
		// Left in place, the storage parser refuses the duplicate code and stores no
		// route, and the attribute index refuses it too, so the MP_REACH_NLRI routes
		// are lost with them. The section is stripped keep-first into a fresh buffer, as
		// the session ingest does, which is the section stored, and the routes are read
		// from an UPDATE rebuilt around it.
		stripped := message.StripAttrRanges(attrBytes, result.DuplicateRanges)
		wu = wireu.NewWireUpdate(message.RebuildUpdateBody(body, stripped), 0)
		attrBytes = stripped
	} else if result.Action == message.RFC7606ActionAttributeDiscard {
		// ApplyAttrDiscard may overwrite the attribute in place, and attrBytes is still
		// the caller's buffer here, so it works on a copy. The routes are read from the
		// caller's UPDATE unchanged: a discard never touches MP_REACH_NLRI or
		// MP_UNREACH_NLRI, whose errors are treat-as-withdraw or session reset.
		scratch = injectAttrScratch.Get()
		attrBytes = scratch[:copy(scratch, attrBytes)]
	}

	if result.Action == message.RFC7606ActionAttributeDiscard {
		// RFC 7606 Section 2: "Attribute discard: In this approach, the malformed
		// attribute MUST be discarded and the UPDATE message continues to be processed."
		//
		// draft-mangin-idr-attr-tombstone-00 Section 5.1: the attribute is replaced by
		// an ATTR_TOMBSTONE marker naming its code and the reason, as on a BGP session,
		// so a reader of the stored route tells a discarded attribute from an absent one.
		attrBytes, _ = message.ApplyAttrDiscard(attrBytes, result.DiscardEntries)
	}
	return wu, attrBytes, scratch
}

// applyInjectedUpdate applies one injected UPDATE body to peerRIB: its withdrawals
// remove routes, then its announcements store routes carrying attrBytes.
func (r *RIBManager) applyInjectedUpdate(peerRIB *storage.PeerRIB, wu *wireu.WireUpdate, attrBytes []byte) {
	ipv4Family := family.Family{AFI: 1, SAFI: 1}

	// Withdrawals first, for the reason handleReceivedStructured spells out: RFC 4271
	// Section 4.3 says an UPDATE naming the same prefix in WITHDRAWN ROUTES and NLRI is
	// treated as though WITHDRAWN did not name it, so the announce has to land last
	// (RFC4271-4.3-5, RFC4271-4.3-7). This is the injection sibling of that path and had
	// the same ordering.
	wdData, wdErr := wu.Withdrawn()
	if wdErr == nil && len(wdData) > 0 && nlrisplit.Supported(ipv4Family) {
		withdrawns, _ := nlrisplit.Split(ipv4Family, wdData, false)
		for _, wd := range withdrawns {
			peerRIB.Remove(ipv4Family, wd)
		}
	}

	mpUnreach, unreachErr := wu.MPUnreach()
	if unreachErr == nil && mpUnreach != nil {
		fam := mpUnreach.Family()
		if nlrisplit.Supported(fam) {
			wdBytes := mpUnreach.WithdrawnBytes()
			if len(wdBytes) > 0 {
				withdrawns, _ := nlrisplit.SplitWithdrawn(fam, wdBytes, false)
				for _, wd := range withdrawns {
					peerRIB.Withdraw(fam, wd)
				}
			}
		}
	}

	// One route clock reading for every route this injected UPDATE announces,
	// as handleReceivedStructured takes one per received UPDATE.
	changedAt := r.routeClock.now()

	nlriData, nlriErr := wu.NLRI()
	if nlriErr == nil && len(nlriData) > 0 && nlrisplit.Supported(ipv4Family) {
		prefixes, _ := nlrisplit.Split(ipv4Family, nlriData, false)
		for _, wirePrefix := range prefixes {
			r.refusedForRoom(peerRIB, ipv4Family, peerRIB.InsertAt(ipv4Family, attrBytes, wirePrefix, changedAt))
		}
	}

	mpReach, reachErr := wu.MPReach()
	if reachErr == nil && mpReach != nil {
		fam := mpReach.Family()
		if nlrisplit.Supported(fam) {
			nlriBytes := mpReach.NLRIBytes()
			if len(nlriBytes) > 0 {
				prefixes, _ := nlrisplit.Split(fam, nlriBytes, false)
				for _, wirePrefix := range prefixes {
					r.refusedForRoom(peerRIB, fam, peerRIB.InsertAt(fam, attrBytes, wirePrefix, changedAt))
				}
			}
		}
	}
}

// registerInjectCommands registers commands for protocol-scoped route management.
// Called from doRegisterBuiltinCommands.
func registerInjectCommands() {
	cmds := []struct {
		name    string
		handler CommandHandler
	}{
		{"request bgp rib withdraw protocol",
			func(r *RIBManager, _ string, args []string) (string, any, error) {
				if len(args) < 2 {
					return statusError, "", errWithdrawProtocolRequiresProtocolPeerKey
				}
				r.withdrawAllForPeer(args[0], args[1])
				return statusDone, map[string]any{jsonKeyWithdrawn: true}, nil
			}},
		{"request bgp rib withdraw router",
			func(r *RIBManager, _ string, args []string) (string, any, error) {
				if len(args) < 2 {
					return statusError, "", errWithdrawRouterRequiresProtocolRouterPrefix
				}
				r.withdrawAllForRouter(args[0], args[1])
				return statusDone, map[string]any{jsonKeyWithdrawn: true}, nil
			}},
	}
	for _, c := range cmds {
		if err := registerCommand(c.name, c.handler); err != nil {
			panic("BUG: rib command " + c.name + " registered twice: " + err.Error())
		}
	}
}

// showProtocolPipeline runs the show pipeline filtered to a single protocol's
// peers, reached through `show rib <proto>` (`| limit protocol <proto>`). The
// dispatcher judged protocol by the key's `route-protocol` value kind, which
// reads the same registry (bgp/plugins/cmd/rib), so a protocol this process
// does not hold is an internal fault naming it, never an operator refusal.
func (r *RIBManager) showProtocolPipeline(protocol string, operations []sdk.PipeOperation) (string, any, error) {
	protoID, selectors, walk, stages, err := parseProtocolOperations(protocol, operations)
	if err != nil {
		return statusError, "", err
	}
	cmdOps := toCommandPipeOps(operations)
	depthVal, recursive := command.PipeDepth(cmdOps)
	expandProvenance := recursive || depthVal >= 2

	source, release := r.newProtocolShowSource(protoID, selectors, walk)
	defer release()

	var inspection inspectionRun
	defer inspection.release()
	return r.runProtocolPipelineStages(source, &inspection, walk, stages, expandProvenance)
}

// runProtocolPipelineStages wires stages onto source under inspection and
// drains the protocol pipeline, surfacing both inspection errors and terminal
// or document refusals on every branch.
func (r *RIBManager) runProtocolPipelineStages(
	source pipelineIterator,
	inspection *inspectionRun,
	walk receivedWalk,
	stages []pipelineStage,
	expandProvenance bool,
) (string, any, error) {
	current := source
	for i := range stages {
		current = inspection.apply(stages[i], current)
	}

	if !hasTerminal(stages) && expandProvenance && isLookupWalk(walk) {
		answer := r.enrichRouteProvenance(current)
		if inspection.err != nil {
			return statusError, "", inspection.err
		}
		return statusDone, answer, nil
	}

	if !hasTerminal(stages) {
		jt := newRoutesDocument(current)
		meta := jt.Meta()
		if inspection.err != nil {
			return statusError, "", inspection.err
		}
		if meta.Refusal != nil {
			return statusError, "", meta.Refusal
		}
		return statusDone, json.RawMessage(meta.JSON), nil
	}

	meta := current.Meta()
	if inspection.err != nil {
		return statusError, "", inspection.err
	}
	if meta.Refusal != nil {
		return statusError, "", meta.Refusal
	}
	if meta.JSON != "" {
		return statusDone, json.RawMessage(meta.JSON), nil
	}
	return statusDone, map[string]any{jsonKeyCount: meta.Count}, nil
}

// parseProtocolOperations reads the operations of a `| limit protocol` line,
// its protocol key already taken out: the protocol RIB, then the peer
// selectors, received walk and stages the rest select. The operations are read
// before the RIB is, so a refused line is refused on an empty RIB too. A
// protocol RIB takes every shared `| limit` key and shared view of show rib
// (C-8, AC-17), and supports multiple `| limit peer <key>` ops (union when a
// provider resolves an AS to several monitored peer keys/feeds); it holds
// received routes only, so a scope and an inspection policy are refused.
func parseProtocolOperations(protocol string, operations []sdk.PipeOperation) (redistevents.ProtocolID, []string, receivedWalk, []pipelineStage, error) {
	protoID, ok := redistevents.ProtocolIDOf(protocol)
	if !ok {
		if len(protocol) > limitEchoMax {
			protocol = protocol[:limitEchoMax]
		}
		var problem textbuf.Buffer
		problem.Str("internal fault: the RIB process holds no protocol ").Quoted(protocol)
		return 0, nil, nil, nil, opererr.New(problem.String(),
			"The dispatcher accepted it as a protocol the daemon registers, so the RIB process runs with another protocol registry.",
			"ze show plugin list",
		)
	}
	var peerSelectors []string
	var rest []sdk.PipeOperation
	if len(operations) > 0 {
		rest = make([]sdk.PipeOperation, 0, len(operations))
	}
	for _, operation := range operations {
		if _, isScope := scopeKeywords[operation.Name]; isScope {
			return 0, nil, nil, nil, refuseProtocolScope(protocol, operation.Name)
		}
		if strings.EqualFold(operation.Name, filterLimit) && len(operation.Args) >= 1 {
			key := strings.ToLower(operation.Args[0])
			if isInspectionPolicy(key) {
				return 0, nil, nil, nil, fmt.Errorf("limit %s is not available with | limit protocol", key)
			}
			if key == filterRPKI {
				return 0, nil, nil, nil, opererr.New(
					"| limit rpki is not available with | limit protocol",
					"The RFC 6811 validation state belongs to BGP received paths, not to an injected protocol RIB.",
					rpkiFixLine(operations, false),
				)
			}
			if protoID != bgpProtocolID && key == rowKeyPeer {
				_, value, problem := parseLimitOperation(operation)
				if problem != "" {
					return 0, nil, nil, nil, errors.New(problem)
				}
				peerSelectors = append(peerSelectors, value)
				continue
			}
		}
		rest = append(rest, operation)
	}
	_, singleSelector, walk, stages, errMsg := parsePipelineOperations(rest)
	if errMsg != "" {
		return 0, nil, nil, nil, errors.New(errMsg)
	}
	if singleSelector != "" {
		if len(peerSelectors) > 0 {
			return 0, nil, nil, nil, errors.New("duplicate peer filter: | limit asn and | limit peer both select peers, so a line takes one of them")
		}
		peerSelectors = []string{singleSelector}
	}
	return protoID, peerSelectors, walk, stages, nil
}

// newProtocolShowSource builds the source of a protocol RIB's received routes
// and reports the release it owes. peerMu is held for construction alone, for
// the reason newShowSource states.
func (r *RIBManager) newProtocolShowSource(protoID redistevents.ProtocolID, selectors []string, walk receivedWalk) (pipelineIterator, func()) {
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	if protoID == bgpProtocolID {
		sel := ""
		if len(selectors) > 0 {
			sel = selectors[0]
		}
		src := newInboundSource(r, sel, walk)
		return src, src.release
	}
	src := newProtocolInboundSource(r, protoID, selectors, walk)
	return src, src.release
}

// refuseProtocolScope refuses a scope operation combined with `| limit protocol`.
// A protocol RIB holds received routes only, so a scope would be ignored.
func refuseProtocolScope(protocol, scope string) error {
	var problem, fix textbuf.Buffer
	problem.Str("show rib ").Str(protocol).Str(" takes no scope, and was given ").Str(scope)
	fix.Str("show rib ").Str(protocol)
	return opererr.New(problem.String(), "A protocol RIB holds received routes only, so a scope selects nothing.", fix.String())
}

// withdrawAllForPeer removes all routes for a peer under a given protocol.
// Used by BMP Peer Down to clean up monitored routes.
func (r *RIBManager) withdrawAllForPeer(protocol, peerKey string) {
	protoID, ok := redistevents.ProtocolIDOf(protocol)
	if !ok {
		return
	}

	r.peerMu.Lock()
	defer r.peerMu.Unlock()

	protoPeers := r.ribInPool[protoID]
	if protoPeers == nil {
		return
	}
	if peerRIB := protoPeers[peerKey]; peerRIB != nil {
		r.refusedInjected.clearPeer(peerKey)
		peerRIB.Release()
		delete(protoPeers, peerKey)
		if protoID == bgpProtocolID {
			r.purgeUnresolvedByOwner(bestPeer{owner: 0, address: peerKey})
		}
	}
}

// withdrawAllForRouter removes all routes for all peers of a given router
// under a protocol. The router prefix is matched against composite keys
// that start with "<router>:".
func (r *RIBManager) withdrawAllForRouter(protocol, routerPrefix string) {
	protoID, ok := redistevents.ProtocolIDOf(protocol)
	if !ok {
		return
	}

	r.peerMu.Lock()
	defer r.peerMu.Unlock()

	protoPeers := r.ribInPool[protoID]
	if protoPeers == nil {
		return
	}

	prefix := routerPrefix + ":"
	for key, peerRIB := range protoPeers {
		if len(key) > len(prefix) && key[:len(prefix)] == prefix {
			r.refusedInjected.clearPeer(key)
			peerRIB.Release()
			delete(protoPeers, key)
			if protoID == bgpProtocolID {
				r.purgeUnresolvedByOwner(bestPeer{owner: 0, address: key})
			}
		}
	}
}
