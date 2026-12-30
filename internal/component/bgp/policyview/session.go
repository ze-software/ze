// Design: docs/architecture/core-design.md -- Policy Filter Chain, "The BGP route view"
// Related: register.go -- the session fact registrations
// Related: fields_json.go -- the writers the facts share with the route fields
//
// The session facts a filter reads beside the route (spec-filter-wire-6-stage-filters
// D-7): which peer the route came from or goes to, its AS numbers and its
// session classification, and on export the route's source peer. They are
// fields of the same view as the route fields, so an in-process member reads
// them through a Reader and a forked filter receives the ones it declared in
// the filter-update fields object, with no new member of the message header.

package policyview

import (
	"errors"
	"net/netip"
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/format"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ImportSession answers the session of a route received from peer: the
// sender's facts, its AS as the known sender, and its classification. The
// reactor builds peer on the received path, so every fact of it is filled
// there, llgr-advertised included (filterapi.PeerFilterInfo.LLGRAdvertised).
func ImportSession(peer filterapi.PeerFilterInfo) Session {
	return Session{
		EBGP:        !peer.IsIBGP,
		Sender:      peer.PeerAS,
		SenderKnown: true,
		Peer:        peer,
		PeerKnown:   true,
		receiving:   true,
	}
}

// ExportSession answers the session of a route sent to dest. source holds the
// facts of the peer the route came from, valid only when sourceKnown: a route
// Ze originated, or one whose rail does not carry its source, has none. The
// caller MUST derive kind from the authenticated output owner, independently
// of source facts. Unknown kind remains unknown and MUST fail export closed.
func ExportSession(dest, source filterapi.PeerFilterInfo, sourceKnown bool, kind filterapi.ExportKind) Session {
	return Session{
		EBGP:        !dest.IsIBGP,
		Peer:        dest,
		PeerKnown:   true,
		Source:      source,
		SourceKnown: sourceKnown,
		exporting:   true,
		exportKind:  kind,
	}
}

// IsExport identifies an engine-created export context. It says nothing about
// whether the supplied kind is known; callers MUST judge that independently.
//
//nolint:gocritic // hugeParam: Session value semantics preserve immutable per-chain state.
func (s Session) IsExport() bool { return s.exporting }

// ExportKind answers the authority supplied for this export run, or unknown
// when none was supplied. It is operational context, never a filter field or
// metadata a plugin can set.
//
//nolint:gocritic // hugeParam: Session value semantics preserve immutable per-chain state.
func (s Session) ExportKind() filterapi.ExportKind { return s.exportKind }

// UnconfiguredAccepts answers the absent policy default for this route's
// direction. Import retains its session-only rule; export additionally reads
// authenticated per-route authority. Compiled chains MUST read this each run.
//
//nolint:gocritic // hugeParam: Session value semantics preserve immutable per-chain state.
func (s Session) UnconfiguredAccepts() bool {
	if s.exporting {
		return filterapi.UnconfiguredExportAccepts(s.EBGP, s.exportKind)
	}
	return filterapi.UnconfiguredAccepts(s.EBGP)
}

// sessionFact is one session fact field: how the view answers it from the
// Session, how the filter-update message writes it, and whether it is a fact
// of the peer itself, answered from the peer's config (or its OPEN for a
// dynamic peer) with no route. A peer fact is what a filter insertion's
// session condition may name; llgr-advertised (negotiated per session) and
// the source facts (per exported route) are not.
type sessionFact struct {
	field  policy.Field
	answer func(s *Session) Value
	write  writeFunc
	peer   bool
}

// SessionConditionHolds reports whether every fact of condition holds for
// peer, the facts of a peer as its config states them (and its OPEN, for a
// dynamic peer): the session condition of a filter insertion
// (rpc.FilterInsertion.Session). A fact holds when the peer has it and, when
// values are given, its text form (a flag "true" or "false", an AS number in
// decimal, an address in its canonical form) equals one of them. A fact that
// is not a registered peer fact answers an error, never false: the
// declaration judge (registry.CheckFilterInsertions) refuses it first, so an
// error here is a declaration that bypassed the judge.
func SessionConditionHolds(condition []rpc.FilterSessionFact, peer filterapi.PeerFilterInfo) (bool, error) {
	session := Session{EBGP: !peer.IsIBGP, Peer: peer, PeerKnown: true}
	for i := range condition {
		answer, found := peerFactAnswer(condition[i].Fact)
		if !found {
			return false, errors.New("session condition names " + strconv.Quote(condition[i].Fact) +
				", which is not a registered peer fact")
		}
		value := answer(&session)
		if !value.present {
			return false, nil
		}
		if len(condition[i].Values) == 0 {
			continue
		}
		if !slices.Contains(condition[i].Values, value.conditionText()) {
			return false, nil
		}
	}
	return true, nil
}

// peerFactAnswer answers how the view answers the peer fact named name.
func peerFactAnswer(name string) (func(s *Session) Value, bool) {
	for i := range sessionFacts {
		if sessionFacts[i].peer && sessionFacts[i].field.String() == name {
			return sessionFacts[i].answer, true
		}
	}
	return nil, false
}

// conditionText answers a present session fact's text form for a session
// condition. A present fact is numbered (an AS), an address, a non-empty
// name, or else a flag: the fact answers of this file build no other shape.
func (x Value) conditionText() string {
	if x.numbered {
		return strconv.FormatUint(x.number, 10)
	}
	if x.addr.IsValid() {
		return x.addr.String()
	}
	if x.text != "" {
		return x.text
	}
	return strconv.FormatBool(x.flag)
}

// readSessionFact adapts a fact's answer to the reader signature. A fact
// decodes nothing, so it never errors.
func readSessionFact(answer func(s *Session) Value) readFunc {
	return func(v *View) (Value, error) { return answer(&v.session), nil }
}

// peerFacts answers the facts of the session's peer, and false when the
// session holds none (a dry run with no peer, a test view).
func (s *Session) peerFacts() (*filterapi.PeerFilterInfo, bool) {
	return &s.Peer, s.PeerKnown
}

// sourceFacts answers the facts of the route's source on export, and false
// when the session holds none.
func (s *Session) sourceFacts() (*filterapi.PeerFilterInfo, bool) {
	return &s.Source, s.SourceKnown
}

// The fact answers. Each answers absent, never a zero, when the session does
// not hold the fact: an unknown peer, a standalone peer's group, the
// route-server-as of a session that is not a route-server client.

func textFact(facts func(s *Session) (*filterapi.PeerFilterInfo, bool), text func(p *filterapi.PeerFilterInfo) string) func(s *Session) Value {
	return func(s *Session) Value {
		p, ok := facts(s)
		if !ok {
			return Value{}
		}
		name := text(p)
		return Value{present: name != "", text: name}
	}
}

func addressFact(facts func(s *Session) (*filterapi.PeerFilterInfo, bool)) func(s *Session) Value {
	return func(s *Session) Value {
		p, ok := facts(s)
		if !ok {
			return Value{}
		}
		return Value{present: p.Address.IsValid(), addr: p.Address}
	}
}

// answerPeerOwner reports only the runtime identity the reactor supplied.
// Configuration-only facts have no owner, and MUST remain absent on the wire.
func answerPeerOwner(s *Session) Value {
	p, known := s.peerFacts()
	if !known {
		return Value{}
	}
	if p.PeerOwner == 0 {
		return Value{}
	}
	return Value{present: true, number: p.PeerOwner, numbered: true}
}

// answerConnectionID reads the captured runtime Session, never an AS/address
// inference or a configuration insertion fact.
func answerConnectionID(s *Session) Value {
	p, known := s.peerFacts()
	if !known {
		return Value{}
	}
	if p.ConnectionID == 0 {
		return Value{}
	}
	return Value{present: true, number: p.ConnectionID, numbered: true}
}

// sourceIdentityFact answers a runtime identity of an exported route's source,
// exactly as the reactor captured it from the session the route was received
// on. Zero is no identity: a route Ze originated has none, and a source the
// rail does not know has none, so both answer absent.
func sourceIdentityFact(identity func(p *filterapi.PeerFilterInfo) uint64) func(s *Session) Value {
	return func(s *Session) Value {
		p, known := s.sourceFacts()
		// refuse-by-default: guards AppendFields -- it leaves an absent fact out, so no filter reads an unknown source as an identity
		if !known {
			return Value{}
		}
		number := identity(p)
		if number == 0 {
			return Value{}
		}
		return Value{present: true, number: number, numbered: true}
	}
}

// asFact answers an AS number fact. Zero is not an AS a session runs with
// (RFC 7607 Section 2: "A router MUST NOT initiate a connection claiming to be
// AS 0."), so a zero answers absent: the reactor fills no AS for that session.
func asFact(facts func(s *Session) (*filterapi.PeerFilterInfo, bool), asn func(p *filterapi.PeerFilterInfo) uint32) func(s *Session) Value {
	return func(s *Session) Value {
		p, ok := facts(s)
		if !ok {
			return Value{}
		}
		number := asn(p)
		return Value{present: number != 0, number: uint64(number), numbered: number != 0}
	}
}

func flagFact(facts func(s *Session) (*filterapi.PeerFilterInfo, bool), flag func(p *filterapi.PeerFilterInfo) bool) func(s *Session) Value {
	return func(s *Session) Value {
		p, ok := facts(s)
		if !ok {
			return Value{}
		}
		return Value{present: true, flag: flag(p)}
	}
}

// answerRouteServerAS answers route-server-as, present only on a session
// that is a route-server client: PeerFilterInfo.RouteServerAS is zero
// otherwise, and that zero means "not a client", never an AS.
func answerRouteServerAS(s *Session) Value {
	p, ok := s.peerFacts()
	if !ok {
		return Value{}
	}
	if !p.RSClient {
		return Value{}
	}
	return asFact((*Session).peerFacts, func(p *filterapi.PeerFilterInfo) uint32 { return p.RouteServerAS })(s)
}

// answerLLGRAdvertised answers llgr-advertised, present only on a received
// route: the reactor fills PeerFilterInfo.LLGRAdvertised on the received path
// from the session's own OPEN, and on no export rail, where false would be a
// zero standing in for an unknown.
func answerLLGRAdvertised(s *Session) Value {
	if !s.receiving {
		return Value{}
	}
	return flagFact((*Session).peerFacts, func(p *filterapi.PeerFilterInfo) bool { return p.LLGRAdvertised })(s)
}

// answerSourceLLGRAdvertised answers source-llgr-advertised: whether the OPEN
// Ze sent on the session the exported route came from carried the LLGR
// capability (RFC 9494 Section 3). It is present only on a route rebuilt from
// storage (filterapi.MetaKeyRebuilt in the route's metadata): the relay rail
// that rebuilds it fills the source's LLGRAdvertised from that session's own
// OPEN, so the egress step can recover the stale level no ingress step wrote
// on the copy. Every other export rail leaves the field unfilled and carries
// the level in the "stale" metadata instead, so there an answer would be a
// zero standing in for an unknown. A received route answers absent too: its
// session's own fact is llgr-advertised.
func answerSourceLLGRAdvertised(s *Session) Value {
	if s.receiving {
		return Value{}
	}
	rebuilt, ok := s.meta[filterapi.MetaKeyRebuilt].(bool)
	// refuse-by-default: guards AppendFields -- it leaves an absent fact out, and a route without the mark was not rebuilt, so it has no such fact
	if !ok {
		return Value{}
	}
	if !rebuilt {
		return Value{}
	}
	return flagFact((*Session).sourceFacts, func(p *filterapi.PeerFilterInfo) bool { return p.LLGRAdvertised })(s)
}

func writeText(buf []byte, _ *View, value Value) ([]byte, bool, error) {
	return format.AppendJSONQuoted(buf, value.text), true, nil
}

func writeAddress(buf []byte, _ *View, value Value) ([]byte, bool, error) {
	buf = append(buf, '"')
	buf = value.addr.AppendTo(buf)
	return append(buf, '"'), true, nil
}

func writeNumber(buf []byte, _ *View, value Value) ([]byte, bool, error) {
	return strconv.AppendUint(buf, value.number, 10), true, nil
}

func writeFlag(buf []byte, _ *View, value Value) ([]byte, bool, error) {
	return strconv.AppendBool(buf, value.flag), true, nil
}

// Text answers a text fact: peer-name, peer-group and their source forms.
func (x Value) Text() string { return x.text }

// Address answers an address fact: peer-address and source-peer-address.
func (x Value) Address() netip.Addr { return x.addr }

// Flag answers a boolean fact: ibgp, rs-client, llgr-advertised and their
// source forms. A present flag is an answer; read Present first.
func (x Value) Flag() bool { return x.flag }
