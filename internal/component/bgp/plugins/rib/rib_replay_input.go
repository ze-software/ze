// Design: docs/architecture/bgp/replay-cursor.md -- the export input a replay request hands the engine
// RFC: standards/rfc/short/rfc2918.md -- Section 4, re-advertisement "based on its outbound route filtering policy"
// Related: rib_sent_input.go -- the stored input (ribOutEntry.prePolicyAttributes)
// Related: rib_replay.go -- grouped replay, keyed by the input as well as the sent view
package rib

import (
	"encoding/hex"
	"reflect"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// replayInputKey is what an entry's export input adds to the identity of its
// replay group. One replay request carries one input, so two entries that
// share a sent block and differ in what export policy read are two groups.
// The zero key is an entry that recorded no input. It names a block and does not
// hold it, so it is good only under the peerMu hold it was made in.
type replayInputKey struct {
	kind      ribOutInputKind
	handle    pool.SentRef
	rail      wireu.PrePolicyRail
	asn4      bool
	mpNextHop string
	// meta is the identity of the entry's metadata snapshot, zero for none.
	// Entries of one sent event share one immutable map, so the identity
	// groups them; two events with equal values are two groups, which costs a
	// request and never a wrong input.
	meta uintptr
}

// replayInputKey answers the entry's contribution to its replay group key.
// Only a distinct input names a block: every other kind reads its bytes
// through the sent view, which the group key already holds.
func (e ribOutEntry) replayInputKey() replayInputKey {
	if e.InputKind == ribOutInputUnrecorded {
		return replayInputKey{}
	}
	key := replayInputKey{kind: e.InputKind, rail: e.InputRail, asn4: e.InputASN4, mpNextHop: e.InputMPNextHop}
	if e.InputKind == ribOutInputDistinct {
		key.handle = e.InputHandle
	}
	if e.InputMeta != nil {
		key.meta = reflect.ValueOf(e.InputMeta).Pointer()
	}
	return key
}

// replayInput answers the entry's export input with its bytes materialized
// (AttributesDistinct true, Attributes non-nil), and its policy metadata, for
// the replay request that hands both to the engine. readable is false for an
// unrecorded entry or for a recorded input whose pooled bytes cannot be read:
// the caller MUST NOT replay that route, because its sent view is not its
// export input.
func (e ribOutEntry) replayInput() (input wireu.PrePolicyInput, meta map[string]any, readable bool) {
	if e.InputKind == ribOutInputUnrecorded {
		return wireu.PrePolicyInput{}, nil, false
	}
	attributes, ok := e.prePolicyAttributes()
	if !ok {
		return wireu.PrePolicyInput{}, nil, false
	}
	input = wireu.PrePolicyInput{Rail: e.InputRail, ASN4: e.InputASN4, AttributesDistinct: true, Attributes: attributes}
	if e.InputMPNextHop != "" {
		input.MPNextHop = []byte(e.InputMPNextHop)
	}
	return input, e.InputMeta, true
}

// stampReplayInput sets the entry's export input on route, which the caller is
// about to replay. It answers false, having logged under
// codeDoctorBGPSelectedOutput, when no export input was recorded
// (ribOutInputUnrecorded) or when a recorded input cannot be read back from
// the attribute tables: the caller MUST leave that route out of the replay
// rather than send its sent view through export policy a second time.
//
// An input the forward rail recorded restates a received route, so the entry
// MUST also name the received revision it holds (replaySource). An entry that
// does not is left out the same way: the engine relays a received route only
// under the source session it can verify, and a replay with no source would
// have to pass the originate gate, which never judged this route.
func (e ribOutEntry) stampReplayInput(route *Route) bool {
	input, meta, readable := e.replayInput()
	return e.stampReadInput(route, input, meta, readable)
}

// stampReadInput is stampReplayInput for an input that replayInput already read.
// It can write a log line, so a marked read MUST end before it.
//
// It writes no line for a route whose attributes the tables refused
// (blocksRefused): noteSentRefused reported that when the route was sent, and a
// full table can refuse a line for each route of a refresh.
func (e ribOutEntry) stampReadInput(route *Route, input wireu.PrePolicyInput, meta map[string]any, readable bool) bool {
	if e.blocksRefused() {
		return false
	}
	if e.InputKind == ribOutInputUnrecorded {
		logger().Warn("route left out of the replay: its sent record has no recorded export input, and replaying the sent attributes would apply export policy to them a second time",
			"family", route.Family.String(), "prefix", route.Prefix, "sent-message", route.MsgID,
			"code", codeDoctorBGPSelectedOutput, "fix", fixShowRIBStatus)
		return false
	}
	if !readable {
		logger().Warn("route left out of the replay: its recorded export input cannot be read back from the attribute tables, and replaying the sent attributes would apply export policy to them a second time",
			"family", route.Family.String(), "prefix", route.Prefix, "sent-message", route.MsgID,
			"code", codeDoctorBGPSelectedOutput, "fix", fixShowRIBStatus)
		return false
	}
	route.PrePolicy = input
	route.PrePolicyMeta = meta
	if input.Rail != wireu.PrePolicyRailForward {
		return true
	}
	source := e.replaySource()
	if !source.Named() {
		logger().Warn("route left out of the replay: it was forwarded from a received route, and its sent record does not name the peer, connection and message it was received on, so the route cannot be sent again under the policy of its source",
			"family", route.Family.String(), "prefix", route.Prefix, "sent-message", route.MsgID,
			"source-peer", source.Peer, "code", codeDoctorBGPSelectedOutput, "fix", fixShowRIBStatus)
		return false
	}
	route.ReplaySource = source
	return true
}

// replaySource answers the received revision the entry holds, as the sent
// event recorded it: the source peer and owner, the physical connection, the
// received message and the source's own Path Identifier. An entry of a
// locally originated route answers the zero value.
func (e ribOutEntry) replaySource() bgptypes.ReplaySource {
	return bgptypes.ReplaySource{Peer: e.SourcePeer, Owner: e.SourceOwner, ConnectionID: e.SourceConnectionID,
		Message: e.SourceMessageID, Path: e.SourcePath, AddPath: e.SourceAddPath}
}

// replayRequestMeta builds the metadata of an update-route request that
// replays route under the sent receipt sentMessage: the replay marker, the
// receipt, the LLGR stale level when there is one, the route's export input
// and, for an input the forward rail recorded, the received revision the
// route restates. Every producer of a replay request MUST build its metadata
// here, so no rail restates a held route without the input its policy first
// read, and no received route reaches the engine without its source.
//
// The caller MUST have stamped route with stampReplayInput, which leaves out
// a forward-rail route that names no source: the members below are then all
// nonzero, as the engine requires.
//
// The input members are the ones the sent event carries (raw.pre-policy-*),
// except that the attribute block is always present: a replay hands the engine
// the bytes themselves, the empty string for an empty block, because the sent
// block beside it in the command may have been reduced to cursor text.
func replayRequestMeta(route *Route, sentMessage uint64, staleLevel uint8) map[string]any {
	var receipt textbuf.Buffer
	meta := map[string]any{metaKeyReplay: true,
		bgptypes.SentOwnerMessageMeta: receipt.Uint(sentMessage).String()}
	if staleLevel > 0 {
		meta[metaKeyStale] = staleLevel
	}
	input := route.PrePolicy
	if !input.Recorded() {
		return meta
	}
	meta[bgptypes.PrePolicyRailMeta] = input.Rail.String()
	meta[bgptypes.PrePolicyASN4Meta] = input.ASN4
	meta[bgptypes.PrePolicyAttributesMeta] = hex.EncodeToString(input.Attributes)
	if len(input.MPNextHop) != 0 {
		meta[bgptypes.PrePolicyMPNextHopMeta] = hex.EncodeToString(input.MPNextHop)
	}
	if len(route.PrePolicyMeta) != 0 {
		meta[bgptypes.PrePolicyMetaMeta] = route.PrePolicyMeta
	}
	if input.Rail != wireu.PrePolicyRailForward {
		return meta
	}
	// A received route is restated by the forwarding transformation of its
	// source, so the request names the received revision. The engine verifies
	// each member against the source session it issued; none grants a write.
	source := route.ReplaySource
	var number textbuf.Buffer
	meta[bgptypes.ReplaySourcePeerMeta] = source.Peer
	meta[bgptypes.SourceOwnerMeta] = number.Uint(source.Owner).String()
	number.Reset()
	meta[bgptypes.SourceConnectionMeta] = number.Uint(source.ConnectionID).String()
	number.Reset()
	meta[bgptypes.ReplaySourceMessageMeta] = number.Uint(source.Message).String()
	if source.AddPath {
		number.Reset()
		meta[bgptypes.ReplaySourcePathMeta] = number.Uint(uint64(source.Path)).String()
	}
	return meta
}
