// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- Child SA and IKE SA rekeying
// Related: ts_narrow.go -- the narrowing floor of RFC 7296 Section 2.9.2
// RFC: standards/rfc/short/rfc7296.md -- Rekeying (Section 2.8), collision (Section 2.8.1)

package engine

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"slices"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/ike/crypto"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/wire"
)

// errTemporaryFailure reports a CREATE_CHILD_SA response whose only content is a
// TEMPORARY_FAILURE notify. RFC 7296 Section 2.25 gives its meaning. A temporary
// condition such as a rekey of the peer's own stopped the exchange. The recipient
// MUST wait before it retries. The caller arms the matching rekey hold.
var errTemporaryFailure = errors.New("ike: peer answered with TEMPORARY_FAILURE")

// hasTemporaryFailure reports whether a payload chain carries a TEMPORARY_FAILURE
// notify. RFC 7296 Section 2.25 keys its wait on this notification alone. Another
// error notify is a refusal (rekeyRefusal), held by its own timer. A response this node
// refuses without any error notify is held by that same timer.
func hasTemporaryFailure(inner []wire.PayloadEntry) bool {
	for i := range inner {
		if n, ok := inner[i].Payload.(*wire.PayloadNotify); ok &&
			n.NotifyMsgType == wire.NotifyTemporaryFailure {
			return true
		}
	}
	return false
}

// errNoAdditionalSAs reports a rekey the peer refused with NO_ADDITIONAL_SAS. RFC
// 7296 Section 4 makes the answer to that refusal mandatory and specific, so it is
// distinguished from every other rekey failure: "If the responder rejects the
// CREATE_CHILD_SA request with a NO_ADDITIONAL_SAS notification, the implementation
// MUST be capable of instead deleting the old SA and creating a new one".
var errNoAdditionalSAs = errors.New("ike: peer answered with NO_ADDITIONAL_SAS")

// errChildRekeyTransportDeclined reports the answer to a transport-mode Child SA rekey
// that left USE_TRANSPORT_MODE out. RFC 7296 Section 1.3.1: "If the responder declines
// the request, the Child SA will be established in tunnel mode. If this is unacceptable
// to the initiator, the initiator MUST delete the SA." The replacement inherits the
// retired SA's transport mode (newRekeyedChild), so a tunnel-mode answer is
// unacceptable, and the caller deletes the pair the peer installed.
var errChildRekeyTransportDeclined = errors.New("child rekey response: the peer answered a transport-mode rekey in tunnel mode")

// hasNoAdditionalSAs reports whether a payload chain carries a NO_ADDITIONAL_SAS
// notify. RFC 7296 Section 4 describes the peer that sends it as a minimal
// implementation, one that recognizes a CREATE_CHILD_SA request only to reject it.
// Retrying the same exchange against such a peer can never succeed, so this answer
// is separated from a transient failure.
func hasNoAdditionalSAs(inner []wire.PayloadEntry) bool {
	for i := range inner {
		if n, ok := inner[i].Payload.(*wire.PayloadNotify); ok &&
			n.NotifyMsgType == wire.NotifyNoAdditionalSAs {
			return true
		}
	}
	return false
}

// rekeyRefusedError reports a rekey the peer refused with an error notify that
// carries no instruction of its own, unlike TEMPORARY_FAILURE and NO_ADDITIONAL_SAS.
// NO_PROPOSAL_CHOSEN is the common one. The caller keeps the SA the rekey would have
// replaced and records the refusal (rekeyRefusalRecord) before it decides when to retry.
type rekeyRefusedError struct {
	notify uint16
	// named is the group an INVALID_KE_PAYLOAD answer names, and dhGroupNone for every
	// other answer or for a notify whose data is not the two octets Section 1.3 gives it.
	named crypto.DHGroupID
}

// rekeyRefusalRecord is what the peer has refused for the rekey of one SA, so that no
// refused proposal is ever offered again on it.
//
// Ze sends every configured proposal in one SA payload (wireESPOffer, wireIKEOffer), so
// a refusal that names nothing refuses all of them at once, and the only part of an
// offer ze can change and send again is the group of its KEi. The record therefore
// holds groups. The zero value is "nothing refused, start from the configured group".
type rekeyRefusalRecord struct {
	// next is the group the next attempt carries its KEi in, or dhGroupNone for the
	// group the configuration picks.
	next crypto.DHGroupID
	// refused lists the groups the peer refused for this SA, in the order it did.
	refused []crypto.DHGroupID
}

// refuse records that the peer refused the attempt whose KEi was in group sent, and
// picks the next attempt. It reports true when an unrefused configured proposal is
// left, which the caller sends at once. It reports false when every configured
// proposal has been refused, and the record is then cleared, so the cycle starts over
// from the configured group after the caller's wait.
//
// RFC 7296 Section 1.3: "In the case of such a rejection, the CREATE_CHILD_SA exchange
// fails, and the initiator will probably retry the exchange with a Diffie-Hellman
// proposal and KEi in the group that the responder gave in the INVALID_KE_PAYLOAD
// Notify payload." Ze retries in that group only when the operator configured it for
// this peer, and never in a group the peer already refused.
func (rec *rekeyRefusalRecord) refuse(sent, named crypto.DHGroupID, configured ipsec.IKEGroup) bool {
	if sent != dhGroupNone {
		rec.refused = append(rec.refused, sent)
	}
	retry := rec.retryGroup(sent, named, configured)
	if retry == dhGroupNone {
		*rec = rekeyRefusalRecord{}
		return false
	}
	rec.next = retry
	return true
}

// retryGroup is the group refuse retries in, or dhGroupNone when none is left.
func (rec *rekeyRefusalRecord) retryGroup(sent, named crypto.DHGroupID, configured ipsec.IKEGroup) crypto.DHGroupID {
	// No group named: the answer refused the whole offer, which held every configured
	// proposal.
	if named == dhGroupNone {
		return dhGroupNone
	}
	// The request carried no KEi, so the operator configured no Diffie-Hellman exchange
	// for it, and ze does not add one the configuration did not ask for.
	if sent == dhGroupNone {
		return dhGroupNone
	}
	if slices.Contains(rec.refused, named) {
		return dhGroupNone
	}
	for i := range configured.Proposals {
		if crypto.DHGroupID(configured.Proposals[i].DHGroup) == named {
			return named
		}
	}
	return dhGroupNone
}

func (e *rekeyRefusedError) Error() string {
	text := []byte("ike: peer refused the rekey with ")
	text = append(text, wire.NotifyTypeName(e.notify)...)
	text = append(text, " ("...)
	text = strconv.AppendUint(text, uint64(e.notify), 10)
	text = append(text, ')')
	return string(text)
}

// rekeyRefusal reads a CREATE_CHILD_SA response for an error notify, and returns the
// error that names it, or nil when the response carries none.
//
// RFC 7296 Section 3.10.1: "Types in the range 0 - 16383 are intended for reporting
// errors. An implementation receiving a Notify payload with one of these types that
// it does not recognize in a response MUST assume that the corresponding request has
// failed entirely." A recognized error type in a response fails the request just the
// same: such a response carries the notify alone, so the payload walk that follows
// would otherwise report a missing Nr, and the operator would read a refusal as a
// malformed response.
//
// It runs before that walk on both rekey paths. TEMPORARY_FAILURE and
// NO_ADDITIONAL_SAS are named first because Sections 2.25 and 4 each give the
// initiator a specific answer to them.
func rekeyRefusal(inner []wire.PayloadEntry) error {
	if hasTemporaryFailure(inner) {
		return errTemporaryFailure
	}
	if hasNoAdditionalSAs(inner) {
		return errNoAdditionalSAs
	}
	n := firstErrorNotify(inner)
	if n == nil {
		return nil
	}
	refused := &rekeyRefusedError{notify: n.NotifyMsgType}
	// RFC 7296 Section 1.3: "There are two octets of data associated with this
	// notification: the accepted Diffie-Hellman group number in big endian order."
	if n.NotifyMsgType == wire.NotifyInvalidKEPayload && len(n.NotificationData) == 2 {
		refused.named = crypto.DHGroupID(binary.BigEndian.Uint16(n.NotificationData))
	}
	return refused
}

// firstErrorNotify returns the first Notify payload of a response chain whose type is in
// the error range, or nil when the chain carries none.
//
// RFC 7296 Section 3.10.1: "Types in the range 0 - 16383 are intended for reporting
// errors." rekeyRefusal reads it for a CREATE_CHILD_SA response, and handleAuthResponse
// (fsm.go) for the Child SA half of an IKE_AUTH response.
func firstErrorNotify(inner []wire.PayloadEntry) *wire.PayloadNotify {
	for i := range inner {
		n, ok := inner[i].Payload.(*wire.PayloadNotify)
		if !ok {
			continue
		}
		if wire.NotifyIsError(n.NotifyMsgType) {
			return n
		}
	}
	return nil
}

// initiatorFlag returns the header Initiator flag for messages this side sends.
// RFC 7296 §3.1: the flag marks the original initiator of the IKE SA, regardless
// of who initiates a given exchange.
func initiatorFlag(sa *SA) uint8 {
	if sa.IsInitiator {
		return wire.FlagInitiator
	}
	return 0
}

// espSPIFromSA extracts the ESP SPI from the first ESP proposal in an SA payload.
func espSPIFromSA(p *wire.PayloadSA) (uint32, error) {
	for _, prop := range p.Proposals {
		if prop.ProtocolID == wire.ProtocolESP && len(prop.SPI) == 4 {
			return binary.BigEndian.Uint32(prop.SPI), nil
		}
	}
	return 0, fmt.Errorf("child rekey: no ESP SPI in SA payload")
}

// anyChildTSPayloads builds wildcard TSi/TSr payloads.
//
// It is the proposal an UNCONFIGURED peer makes: with no traffic-selector list the
// operator has stated no policy, so Ze asks for everything and lets the responder narrow.
// It is no longer used to build a RESPONSE, where answering with a wildcard widened the
// initiator's proposal (RFC 7296 Section 2.9).
func anyChildTSPayloads(sa *SA) (*wire.PayloadTS, *wire.PayloadTS) {
	remoteIP := cycleRemoteAddress(sa)
	isV6 := remoteIP != nil && remoteIP.To4() == nil
	tsAny := anyTrafficSelector(isV6)
	return &wire.PayloadTS{TSPayloadType: wire.PayloadTypeTSi, TrafficSelectors: []wire.TrafficSelector{tsAny}},
		&wire.PayloadTS{TSPayloadType: wire.PayloadTypeTSr, TrafficSelectors: []wire.TrafficSelector{tsAny}}
}

// proposeChildTSPayloads builds the TSi/TSr of a Child SA REQUEST.
//
// A peer with a configured traffic-selector list proposes exactly that list, so the
// operator's policy reaches the wire. A peer with no list proposes the wildcard, which
// is what every configuration written before the list existed did.
//
// RFC 7296 Section 2.9 puts the initiator's preference in the ORDER of the list, so the
// first configured selector is the first choice a conforming responder must honor.
// It also RECORDS what it proposed on the SA.
//
// RFC 7296 Section 2.9 lets the responder narrow the proposal, and never widen it.
// recordInitiatorSelectorsIn (ts_narrow.go) checks the answer against this record. A proposal
// that is not recorded here is a ceiling the initiator cannot enforce. The producer writes
// the record for that reason, rather than the consumer rebuilding it.
//
// A failed configured proposal returns nil, nil and NEVER falls through to the
// absent-policy wildcard branch; production callers call proposeChildTSPayloadsChecked
// to propagate the error directly.
func proposeChildTSPayloads(sa *SA) (*wire.PayloadTS, *wire.PayloadTS) {
	tsi, tsr, err := proposeChildTSPayloadsChecked(sa)
	// refuse-by-default: guards proposeChildTSPayloadsChecked -- production callers use the checked form to propagate serialization errors; returning nil here ensures no caller falls through to wildcard on failure.
	if err != nil {
		return nil, nil
	}
	return tsi, tsr
}

// proposeChildTSPayloadsChecked builds the TSi/TSr of a Child SA REQUEST and
// returns an explicit error whenever a configured or pinned proposal cannot be
// serialized conformantly (RFC 7296 Sections 3.13 and 3.13.1), never falling
// through to the absent-policy wildcard branch.
func proposeChildTSPayloadsChecked(sa *SA) (*wire.PayloadTS, *wire.PayloadTS, error) {
	pairs := policyPairs(sa.PeerCfg, true)

	// RFC 3948 Section 5.1: a pool-bound peer's side of every Child SA is its lease, so a
	// request this node sends proposes the lease and nothing wider (leasedProposalPairs,
	// cp.go). It is placed BEFORE the transport and wildcard branches below, because both
	// would put the configured remote prefix or the wildcard on the wire, and the
	// recorded proposal is the ceiling the answer is judged against.
	if sa.PeerCfg.VirtualIPPoolName() != "" {
		return proposeLeasedChildTSPayloadsChecked(sa, pairs)
	}

	// RFC 7296 Section 2.23.1 constrains a transport-mode proposal to the IKE SA's own
	// address pair, so the rewrite happens BEFORE the wildcard fallback below. A
	// transport-mode peer with configured selectors never falls back to the wildcard:
	// the wildcard carries a range, and the MUST asks for exactly one address.
	if wantsTransportMode(sa) {
		pinned := transportSelectorPairs(sa, pairs)
		if len(pinned) == 0 {
			if len(pairs) == 0 {
				sa.ProposedChildPairs = nil
				tsi, tsr := anyChildTSPayloads(sa)
				return tsi, tsr, nil
			}
			sa.ProposedChildPairs = nil
			return nil, nil, fmt.Errorf("ike: transport-mode proposal for peer %q has no observed endpoint addresses", sa.PeerName)
		}
		tsi, tsr := pairsToWire(pinned)
		if tsi == nil || tsr == nil {
			sa.ProposedChildPairs = nil
			return nil, nil, fmt.Errorf("ike: transport-mode traffic selectors for peer %q cannot be encoded on the wire", sa.PeerName)
		}
		sa.ProposedChildPairs = pinned
		return tsi, tsr, nil
	}

	if len(pairs) == 0 {
		sa.ProposedChildPairs = nil
		tsi, tsr := anyChildTSPayloads(sa)
		return tsi, tsr, nil
	}
	tsi, tsr := pairsToWire(pairs)
	if tsi == nil || tsr == nil {
		// Never fall through to the absent-policy wildcard branch when an explicit
		// policy fails serialization (incomplete combinations, invalid port/protocol,
		// or selector count outside 1..255).
		sa.ProposedChildPairs = nil
		return nil, nil, fmt.Errorf("ike: traffic selectors for peer %q cannot be encoded on the wire", sa.PeerName)
	}
	sa.ProposedChildPairs = pairs
	return tsi, tsr, nil
}

// childRekeyDHGroup answers which Diffie-Hellman group a Child SA rekey runs over, and
// dhGroupNone when it runs none.
//
// RFC 7296 Section 2.17 gives KEYMAT two forms and this value picks between them. Without
// a group it is "KEYMAT = prf+(SK_d, Ni | Nr)", which reuses the SK_d the IKE SA has held
// since it came up, so every replacement Child SA is readable by anyone who learns that
// one secret. With a group it is "KEYMAT = prf+(SK_d, g^ir (new) | Ni | Nr)", where
// "g^ir (new) is the shared secret from the ephemeral Diffie-Hellman exchange of this
// CREATE_CHILD_SA exchange". That fresh secret is what Perfect Forward Secrecy means, and
// the esp-group's pfs leaf is the operator asking for it.
//
// The group is the one the IKE SA negotiated. An ESP proposal carries no group of its own
// in Ze's data model, and the IKE SA's group is one both ends already agreed on and both
// can compute, so it needs no second negotiation. RFC 7296 Section 3.4 then holds,
// because buildChildSAPayloads offers that same group as a Transform Type 4.
func childRekeyDHGroup(sa *SA, espGroup ipsec.ESPGroup) (crypto.DHGroupID, error) {
	if espGroup.PFS != ipsec.PFSEnable {
		return dhGroupNone, nil
	}
	group := sa.Proposal.DHGroup.ID
	if group == dhGroupNone {
		// An IKE SA is established with a group, so this state is unreachable from a
		// negotiated proposal. Reporting it keeps the silent alternative out of reach: a
		// rekey that answered dhGroupNone here would key without the exchange the
		// operator asked for, and nothing on the wire would say so.
		return dhGroupNone, fmt.Errorf("child rekey: esp-group %q enables pfs and the IKE SA negotiated no Diffie-Hellman group",
			espGroup.Name)
	}
	return group, nil
}

// initiateChildRekey builds the SK-encrypted CREATE_CHILD_SA request to replace
// oldChild and the pendingRekey state to correlate the response.
// RFC 7296 Section 1.3.3: "HDR, SK {N(REKEY_SA), SA, Ni, [KEi,] TSi, TSr}".
//
// The bracketed KEi is Perfect Forward Secrecy. childRekeyDHGroup reads the esp-group's
// pfs leaf and decides whether it is sent, and applyChildRekeyResponse refuses a response
// that disagrees with what went out.
func initiateChildRekey(sa *SA, oldChild *ChildSA) ([]byte, *pendingRekey, error) {
	group, err := childRekeyDHGroup(sa, oldChild.ESPGroup)
	if err != nil {
		return nil, nil, err
	}
	// RFC 7296 Section 1.3: after INVALID_KE_PAYLOAD "the initiator will probably retry
	// the exchange with a Diffie-Hellman proposal and KEi in the group that the
	// responder gave". rekeyRefusalRecord.refuse set next only to a configured group the
	// peer has not refused, and only when this request carries a KEi at all.
	if group != dhGroupNone {
		if next := sa.childRekeyRefusal.next; next != dhGroupNone {
			group = next
		}
	}
	ni, err := GenerateNonce(nonceLen)
	if err != nil {
		return nil, nil, err
	}
	// RFC 7296 Section 3.3.6: "The initiator of an exchange MUST check that the
	// accepted offer is consistent with one of its proposals, and if not MUST
	// terminate the exchange." The child's group is also what the response
	// validator reads; the IKE SA's original group can name another cipher.
	espSPI, saPayload, tsi, tsr, err := buildChildSAPayloads(sa, oldChild.ESPGroup, group)
	if err != nil {
		return nil, nil, err
	}

	// The test infrastructure can narrow what THIS request proposes, which is the only way
	// a Ze peer proposes a scope narrower than the SA in use (narrowedRekeyPairs,
	// testport.go). The record of the proposal moves with the payloads:
	// recordInitiatorSelectorsIn (ts_narrow.go) checks the answer against
	// sa.ProposedChildPairs, and a record of pairs the peer was never sent would refuse a
	// legal answer.
	narrowed, err := narrowedRekeyPairs(sa.ProposedChildPairs)
	if err != nil {
		return nil, nil, err
	}
	if len(narrowed) > 0 {
		narrowedTSi, narrowedTSr := pairsToWire(narrowed)
		if narrowedTSi == nil || narrowedTSr == nil {
			return nil, nil, fmt.Errorf("%s: the narrowed traffic selectors cannot be encoded",
				envKeyIKERekeyTSLocal)
		}
		sa.ProposedChildPairs = narrowed
		tsi, tsr = narrowedTSi, narrowedTSr
	}

	// RFC 7296 §3.10: REKEY_SA notify carries the SPI of the SA being rekeyed.
	spiBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(spiBytes, oldChild.InboundSPI)
	rekeyNotify := &wire.PayloadNotify{
		ProtocolID:    wire.ProtocolESP,
		SPISize:       4,
		NotifyMsgType: wire.NotifyRekeySA,
		SPI:           spiBytes,
	}

	inner := make([]wire.PayloadEntry, 0, 6)
	inner = append(inner, wire.PayloadEntry{Payload: rekeyNotify})
	// RFC 7296 Section 1.3.3: "The notifications described in Section 1.3.1 may also be
	// sent in a rekeying exchange.  Usually, these will be the same notifications that
	// were used in the original exchange; for example, when rekeying a transport mode SA,
	// the USE_TRANSPORT_MODE notification will be used."
	//
	// Without it the request asks for tunnel mode (Section 1.3.1: "Except when using this
	// option to negotiate transport mode, all Child SAs will use tunnel mode."). A peer
	// behind a NAT then also skips the Section 2.23.1 transport-mode substitution of its
	// own TSr: strongSwan 5.9.14 defaults the request to MODE_TUNNEL (child_create.c
	// process_payloads) and substitutes only when `this->mode == MODE_TRANSPORT`
	// (narrow_ts), so the peer's public address ze names in TSr matched nothing and the
	// rekey drew TS_UNACCEPTABLE. The mode is the retired SA's, which the replacement
	// inherits (newRekeyedChild), not the peer config's.
	if oldChild.Mode == modeTransport {
		inner = append(inner, wire.PayloadEntry{Payload: transportModeNotify()})
	}
	inner = append(inner,
		wire.PayloadEntry{Payload: saPayload},
		wire.PayloadEntry{Payload: &wire.PayloadNonce{NonceData: ni}},
	)

	// RFC 7296 Section 1.3.3 puts KEi between the nonce and the traffic selectors. The
	// exchange is kept on the pendingRekey until the response supplies KEr, exactly as
	// initiateIKERekey keeps its own half.
	var dh *crypto.DHExchange
	if group != dhGroupNone {
		dh, err = crypto.NewDHExchange(group)
		if err != nil {
			return nil, nil, err
		}
		inner = append(inner, wire.PayloadEntry{
			Payload: &wire.PayloadKE{DHGroup: uint16(group), KeyExchangeData: dh.PublicKey},
		})
	}
	inner = append(inner, wire.PayloadEntry{Payload: tsi}, wire.PayloadEntry{Payload: tsr})

	msgID := sa.NextMsgID
	msg, err := buildEncryptedMessageEx(sa, inner, msgID, wire.ExchangeCreateChildSA, initiatorFlag(sa))
	if err != nil {
		if dh != nil {
			dh.Clear()
		}
		return nil, nil, err
	}
	sa.advanceMsgID()
	return msg, &pendingRekey{
		kind:          rekeyChild,
		messageID:     msgID,
		sentMsg:       msg,
		sentAt:        time.Now(),
		localNonce:    ni,
		newInboundSPI: espSPI,
		oldChild:      oldChild,
		dh:            dh,
	}, nil
}

// applyChildRekeyResponse processes the peer's CREATE_CHILD_SA response to our
// pending child rekey: derives keys from our Ni and the peer's Nr, and installs
// the new Child SA BEFORE the caller removes the old one (make-before-break).
// RFC 7296 Section 2.17: "KEYMAT = prf+(SK_d, Ni | Nr)" when this exchange ran no
// Diffie-Hellman exchange, and "KEYMAT = prf+(SK_d, g^ir (new) | Ni | Nr)" when it did.
// childRekeyKeys reads the request that went out and picks between them.
//
// The response states the scope of the SA the peer just built, so TSi and TSr are
// mandatory (RFC 7296 §1.3.3) and a response without them is refused. The replacement is
// then installed with the selectors the response announced, never with the retired pair's.
func applyChildRekeyResponse(sa *SA, pending *pendingRekey, inner []wire.PayloadEntry, dp dataplane.Dataplane, log *slog.Logger) (*ChildSA, error) {
	// RFC 7296 Section 3.10.1: an error notify in the response means the rekey failed,
	// not that the response is malformed. It is read before the payload walk, because
	// such a response carries the notify alone and the walk below would report a
	// missing Nr. TEMPORARY_FAILURE (Section 2.25), NO_ADDITIONAL_SAS (Section 4) and
	// CHILD_SA_NOT_FOUND (Section 2.25) come back distinct, so the caller can give
	// each the answer its section names.
	if err := rekeyRefusal(inner); err != nil {
		return nil, err
	}
	var nr []byte
	var outSPI uint32
	var accepted *wire.PayloadSA
	var acceptedKE *wire.PayloadKE
	var respTSi, respTSr *wire.PayloadTS
	var transportAccepted bool
	for _, pe := range inner {
		switch p := pe.Payload.(type) {
		case *wire.PayloadNonce:
			nr = p.NonceData
		case *wire.PayloadKE:
			acceptedKE = p
		case *wire.PayloadSA:
			accepted = p
			// RFC 7296 Section 3.3.6
			s, err := answeredESPSPI(p)
			if err != nil {
				return nil, err
			}
			outSPI = s
		case *wire.PayloadNotify:
			if p.NotifyMsgType == wire.NotifyUseTransportMode {
				transportAccepted = true
			}
		case *wire.PayloadTS:
			switch p.TSPayloadType {
			case wire.PayloadTypeTSi:
				respTSi = p
			case wire.PayloadTypeTSr:
				respTSr = p
			}
		}
	}
	if len(nr) == 0 || outSPI == 0 {
		return nil, fmt.Errorf("child rekey response: missing Nr(%d) or ESP SPI(%d)", len(nr), outSPI)
	}
	if respTSi == nil || respTSr == nil {
		// RFC 7296 Section 1.3.3 puts TSi and TSr in the rekey RESPONSE, and Section 2.9
		// says what they carry: "TS payloads specify the selection criteria for packets
		// that will be forwarded over the newly set up SA." A response that omits either
		// payload states no criteria for the SA it just created, so nothing describes what
		// the replacement should protect. Keeping the retired pair's selectors instead
		// programs a scope this exchange never agreed, which is the divergence this whole
		// path exists to remove.
		var absent string
		switch {
		case respTSi == nil && respTSr == nil:
			absent = "TSi and TSr"
		case respTSi == nil:
			absent = "TSi"
		default:
			absent = "TSr"
		}
		return nil, fmt.Errorf("child rekey response: missing %s", absent)
	}

	old := pending.oldChild
	// RFC 7296 Section 1.3.1: "If the request is accepted, the response MUST also include
	// a notification of type USE_TRANSPORT_MODE.  If the responder declines the request,
	// the Child SA will be established in tunnel mode.  If this is unacceptable to the
	// initiator, the initiator MUST delete the SA." initiateChildRekey asked for transport
	// mode exactly when the retired SA runs it, and the replacement inherits that mode, so
	// a tunnel-mode answer is unacceptable: it is refused before anything is keyed, and
	// the caller deletes the pair the peer installed.
	if old.Mode == modeTransport && !transportAccepted {
		return nil, errChildRekeyTransportDeclined
	}
	// RFC 7296 Section 2.9.2 MUST NOT: "The responder MUST NOT narrow down the Traffic
	// Selectors narrower than the scope currently in use." The SA being replaced is that
	// scope, so it is the narrowing FLOOR, exactly as it is for respondChildRekey below.
	//
	// The floor is compared against THIS response's payloads, so it has to be in THIS
	// exchange's orientation. Ze sent Ni here, so this node's side is TSi. The stored floor
	// is in the orientation of whatever exchange negotiated it, which is the opposite one
	// whenever the peer's side was TSi there.
	floor := old.Selectors
	if !old.SelectorsLocalIsTSi {
		floor = swapPairs(floor)
	}
	// RFC 7296 Section 2.9: "TS payloads specify the selection criteria for packets that
	// will be forwarded over the newly set up SA." The response therefore states the scope
	// of the SA the peer built, and this node installs that scope rather than the retired
	// pair's, or the two ends program different traffic.
	//
	// recordInitiatorSelectorsIn is the producer the IKE_AUTH initiator adopts an answer
	// through as well (recordInitiatorSelectors, its IKE_AUTH form, called from
	// adoptAuthResponseNegotiation in transport_mode.go). It refuses an answer wider than
	// what ze proposed and an answer below the floor, so what it records is always
	// installable unchanged. This path read no TS payload at all before, and inherited
	// old.Selectors.
	//
	// It runs BEFORE the key derivation below, so a refused answer costs no keying.
	//
	// The mode is the retired SA's: initiateChildRekey asked for transport exactly when it
	// runs transport, and the refusal above holds a transport rekey to a transport answer.
	// It is read from the Child SA, never from the IKE SA, which an IKE SA rekey rebuilt.
	// RFC 7296 Section 2.23.1
	if err := recordInitiatorSelectorsIn(sa, respTSi, respTSr, floor, old.Mode); err != nil {
		return nil, fmt.Errorf("child rekey response: %w", err)
	}
	// RFC 7296 Section 3.3.6: the initiator checks the accepted offer against the ESP
	// proposals it sent. It stops the exchange when the two disagree. The replacement
	// Child SA then takes the suite the peer selected. That suite is not always the
	// first proposal of the offer. The section lets the responder "select a single
	// complete set of parameters from the offers", and wireESPOffer sends them
	// all. Keying from Proposals[0] would install a Child SA under an algorithm the peer
	// never agreed to, and the peer would drop every packet it carries.
	offer, err := verifyAcceptedOffer(accepted, sa.IKEGroup, old.ESPGroup)
	if err != nil {
		return nil, fmt.Errorf("child rekey response: %w", err)
	}
	prop := offer.ESPConfig
	rekeyEnc, rekeyInteg, err := resolveESPTransforms(prop)
	if err != nil {
		// The suite is one this node offered, so its own esp-group is what fails here.
		return nil, fmt.Errorf("child rekey response: %w: %w", errChildProposal, err)
	}
	keys, err := childRekeyKeys(sa, pending.dh, accepted, acceptedKE, pending.localNonce, nr, rekeyEnc, rekeyInteg)
	if err != nil {
		return nil, fmt.Errorf("child rekey response: %w", err)
	}
	// RFC 7296 Section 3.3.6. It runs after the KE payload checks, whose refusals name the
	// missing or uninvited payload.
	if err := checkAnsweredDHGroup(accepted, offeredDHGroup(pending.dh)); err != nil {
		keys.Clear()
		return nil, fmt.Errorf("child rekey response: %w", err)
	}
	// We initiated this rekey (sent Ni), so our KEYMAT role is initiator, and this node's
	// side is TSi in the set recorded above.
	child := newRekeyedChild(old, pending.newInboundSPI, outSPI, keys, true, sa.NegotiatedPairs, old.Mode)
	// RFC 4555 Section 3.3, RFC 3948 Section 2.1
	child.takePeerTunnelAddress(sa)
	if err := child.takeEncapPorts(sa); err != nil {
		keys.Clear()
		return nil, fmt.Errorf("child rekey response: %w", err)
	}
	// The replacement records the suite it is keyed with, and nothing else. It inherits
	// the retired SA's group. respondChildRekey reads Proposals[0] of that group when
	// the peer rekeys this SA next. An unselected proposal left in front of the
	// accepted one would make ze answer that rekey for an algorithm this pair
	// never ran. Only the child's own copy changes. The retired SA keeps its group.
	child.ESPGroup.Proposals = []ipsec.ESPProposal{prop}
	// RFC 4303 Section 2.2.1: negotiated ESN derives from this rekey's verified SAr2.
	child.ESN = offer.ESPESN
	if err := installChildTolerant(child, prop, dp, log); err != nil {
		keys.Clear()
		// The peer's answer was good, and childRekeyRefusedFix tells this cause from a bad one.
		return nil, fmt.Errorf("%w: %w", errChildInstall, err)
	}
	return child, nil
}

// childRekeyKeys derives the replacement Child SA's ESP keys for the node that sent Ni,
// under whichever KEYMAT form of RFC 7296 Section 2.17 this exchange agreed.
//
// dh is the exchange the request carried, and nil when the request carried no KEi. The
// two disagreements below are refused rather than keyed, because each of them is one end
// deriving with a shared secret the other end did not use, which installs a Child SA that
// carries no traffic and says nothing on the wire about why.
//
//   - A request that carried KEi and a response that carries no KEr. Accepting it would
//     give an operator who configured pfs enable a replacement keyed from SK_d alone,
//     which is the non-PFS form of Section 2.17 under a PFS configuration.
//   - A request that carried no KEi and a response that carries KEr. Section 3.3.6 has
//     the RESPONDER "ignore the initiator's KE payload" when the selected group is NONE,
//     and states no such rule for an initiator reading a KE payload it never invited.
func childRekeyKeys(sa *SA, dh *crypto.DHExchange, accepted *wire.PayloadSA, acceptedKE *wire.PayloadKE,
	ni, nr []byte, enc crypto.EncryptionTransform, integ crypto.IntegrityTransform) (*crypto.ChildSAKeys, error) {
	if dh == nil {
		if acceptedKE != nil {
			return nil, fmt.Errorf("a rekey that proposed no Diffie-Hellman group was answered with a KE payload for group %d",
				acceptedKE.DHGroup)
		}
		keys, err := crypto.DeriveChildSAKeys(sa.Proposal.PRF.ID, sa.SKKeys.SK_d, ni, nr, enc, integ)
		if err != nil {
			// This node failed, not the peer's answer, and the fix the operator reads says so.
			return nil, fmt.Errorf("%w: %w", errChildKeying, err)
		}
		return keys, nil
	}
	if acceptedKE == nil || len(acceptedKE.KeyExchangeData) == 0 {
		return nil, fmt.Errorf("a rekey that proposed Diffie-Hellman group %d was answered with no KE payload",
			uint16(dh.GroupID))
	}
	// RFC 7296 Section 3.4: the KE payload's Diffie-Hellman Group Num "MUST match a
	// Diffie-Hellman group specified in a proposal in the SA payload that is sent in the
	// same message", which is the accepted proposal this response carries. The second
	// check is this node's own: the response can only be completed with the half that
	// went out, so a KEr in any other group has no private value to meet it.
	if err := accepted.ValidateKEGroup(acceptedKE); err != nil {
		return nil, err
	}
	if acceptedKE.DHGroup != uint16(dh.GroupID) {
		return nil, fmt.Errorf("the response answered Diffie-Hellman group %d for a request that proposed group %d",
			acceptedKE.DHGroup, uint16(dh.GroupID))
	}
	sharedSecret, err := dh.SharedSecret(acceptedKE.KeyExchangeData)
	if err != nil {
		return nil, err
	}
	keys, err := crypto.DeriveChildSAKeysPFS(sa.Proposal.PRF.ID, sa.SKKeys.SK_d, sharedSecret, ni, nr, enc, integ)
	clear(sharedSecret)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errChildKeying, err)
	}
	return keys, nil
}

// respondChildRekey processes a peer-initiated CREATE_CHILD_SA rekey request,
// installs the replacement Child SA (make-before-break; the old one is removed
// when the peer's INFORMATIONAL Delete arrives), and returns the SK-encrypted
// response echoing the request message ID. RFC 7296 Section 1.3.3.
//
// The esp-group's pfs leaf decides what this node accepts. With pfs enabled the request
// must offer the IKE SA's Diffie-Hellman group and carry KEi for it, and the response
// carries KEr; with pfs disabled the request must offer no group, and RFC 7296
// Section 3.3.6 has a stray KE payload ignored rather than refused.
//
// The request states the scope of the SA it asks for, so TSi and TSr are mandatory
// (RFC 7296 §1.3.3) and a request without them is refused. The answer is then built
// from the narrowing THIS request produced, never from a previous exchange's.
func respondChildRekey(sa *SA, inner []wire.PayloadEntry, old *ChildSA, msgID uint32, dp dataplane.Dataplane, log *slog.Logger) ([]byte, *ChildSA, error) {
	group, err := childRekeyDHGroup(sa, old.ESPGroup)
	if err != nil {
		return nil, nil, err
	}
	var ni []byte
	var offer *wire.PayloadSA
	var reqKE *wire.PayloadKE
	var reqTSi, reqTSr *wire.PayloadTS
	var transportRequested bool
	for _, pe := range inner {
		switch p := pe.Payload.(type) {
		case *wire.PayloadNonce:
			ni = p.NonceData
		case *wire.PayloadKE:
			reqKE = p
		case *wire.PayloadSA:
			offer = p
		case *wire.PayloadNotify:
			// RFC 7296 Section 1.3.3: "when rekeying a transport mode SA, the
			// USE_TRANSPORT_MODE notification will be used."
			if p.NotifyMsgType == wire.NotifyUseTransportMode {
				transportRequested = true
			}
		case *wire.PayloadTS:
			switch p.TSPayloadType {
			case wire.PayloadTypeTSi:
				reqTSi = p
			case wire.PayloadTypeTSr:
				reqTSr = p
			}
		}
	}
	// A request missing a mandatory payload is malformed, not unsatisfiable, so it draws
	// INVALID_SYNTAX rather than NO_PROPOSAL_CHOSEN (notify_error.go).
	if len(ni) == 0 {
		return nil, nil, fmt.Errorf("%w: child rekey request missing Ni", errMalformedRequest)
	}
	if !offersESPSPI(offer) {
		return nil, nil, fmt.Errorf("%w: child rekey request carries no usable ESP SPI", errMalformedRequest)
	}
	if reqTSi == nil || reqTSr == nil {
		// TSi and TSr are part of the Child SA rekey request (RFC 7296 Section 1.3.3), and
		// Section 2.9 states what they carry: "TS payloads specify the selection criteria
		// for packets that will be forwarded over the newly set up SA." A request that omits
		// either payload states no complete criteria, so there is nothing to narrow and
		// nothing the answer could describe. This path used to skip the narrowing and answer
		// from sa.NegotiatedPairs, which announced the PREVIOUS exchange's scope for an SA
		// this request never proposed. The payload is missing rather than unsatisfiable, so the
		// refusal joins the case above and draws INVALID_SYNTAX.
		var absent string
		switch {
		case reqTSi == nil && reqTSr == nil:
			absent = "TSi and TSr"
		case reqTSi == nil:
			absent = "TSi"
		default:
			absent = "TSr"
		}
		return nil, nil, fmt.Errorf("%w: child rekey request missing %s", errMalformedRequest, absent)
	}

	// The suite that keys this replacement must be one the peer offered. The response
	// must name it by the peer's own Proposal Num (RFC 7296 Sections 3.3, 3.3.6). A
	// request that offers no such proposal is refused. Ze does not answer it with
	// keys for an algorithm the peer never asked for.
	// espDHMatch carries the pfs decision into the comparison. With a group required, an
	// offer that names none is refused with NO_PROPOSAL_CHOSEN rather than keyed without
	// the exchange the operator asked for. With no group required, an offer that names
	// one is refused for the mirror reason: RFC 7296 Section 2.7 would make the answer
	// carry a Type 4 transform this node is not running.
	// A proposal whose SPI ESP cannot be sent on is passed over (withUsableESPSPI).
	m, ok, err := matchOfferedESPWithESN(withUsableESPSPI(offer), old.ESPGroup.Proposals[0], espDHMatch{Want: group})
	if err != nil {
		return nil, nil, fmt.Errorf("child rekey request: %w", err)
	}
	if !ok {
		return nil, nil, fmt.Errorf("child rekey request: %w", crypto.ErrNoProposalChosen)
	}
	accepted := m.proposal
	// Each proposal carries its own SPI (RFC 7296 Section 3.3.1), and the replacement is
	// sent on the SPI of the one accepted here. withUsableESPSPI left only usable ones.
	peerSPI, _ := espProposalSPI(accepted)

	// The initiator guesses the group before it learns which proposal this node
	// selects, so a KEi in another group is answered with the group it must use and the
	// exchange is not keyed (invalidKEAnswer, create_child.go). respondIKERekey answers
	// an IKE SA rekey the same way.
	if resp, mismatched, err := invalidKEAnswer(sa, group, reqKE, msgID, log); mismatched {
		return resp, nil, err
	}

	// RFC 7296 Section 2.9.2 MUST NOT: "The responder MUST NOT narrow down the Traffic
	// Selectors narrower than the scope currently in use." The SA being replaced is the
	// scope in use, so it is passed as the narrowing FLOOR. Without it, a policy that
	// narrowed since the original SA came up would silently shrink a working tunnel at
	// its next rekey.
	//
	// The floor is compared against THIS request's payloads, so it has to be in THIS
	// exchange's orientation. The peer sent Ni here, so the peer's side is TSi. The stored
	// floor is in the orientation of whatever exchange negotiated it, which is the opposite
	// one whenever this node's side was TSi there.
	floor := old.Selectors
	if old.SelectorsLocalIsTSi {
		floor = swapPairs(floor)
	}
	// RFC 7296 Section 1.3.3: "The notifications described in Section 1.3.1 may also be
	// sent in a rekeying exchange." A rekey creates a Child SA, so its request decides
	// the replacement's mode as a creation does. RFC 7296 Section 1.3.1: "Except when
	// using this option to negotiate transport mode, all Child SAs will use tunnel mode."
	// A request without the notify is answered in tunnel mode whatever the retired SA
	// ran, and a transport request on a tunnel SA is declined, so transport is granted
	// only when both the request and the retired SA name it.
	//
	// The mode is computed here, once, from the request and the Child SA being replaced,
	// never from the IKE SA: an IKE SA rekey builds the successor with no record of any
	// Child SA's mode (RFC 7296 Section 2.8). The narrowing below, the replacement and
	// the answer's notify all read this one value.
	mode := modeTunnel
	if transportRequested {
		if old.Mode == modeTransport {
			mode = modeTransport
		}
	}
	// RFC 7296 Section 2.23.1, RFC 3948 Section 5.1
	if err := narrowChildSelectorsIn(sa, reqTSi, reqTSr, floor, mode); err != nil {
		return nil, nil, err
	}

	nr, err := GenerateNonce(nonceLen)
	if err != nil {
		return nil, nil, err
	}
	inSPI, err := generateESPSPI()
	if err != nil {
		return nil, nil, err
	}
	prop := old.ESPGroup.Proposals[0]
	respEnc, respInteg, err := resolveESPTransforms(prop)
	if err != nil {
		return nil, nil, fmt.Errorf("child rekey request: %w", err)
	}
	// The answer is encoded before anything is keyed or installed, so a proposal that
	// cannot be encoded leaves no Child SA behind. It carries every type the peer's
	// proposal included, NONE for a type offered as NONE, and the single negotiated
	// ESN transform (RFC 7296 Section 2.7).
	answer, err := espAnswerWire(prop, inSPI, accepted.Number, group, noneOffered(accepted), m.useESN)
	if err != nil {
		return nil, nil, fmt.Errorf("child rekey request: %w", err)
	}

	// The peer initiated this rekey, so this node keys it as the responder of the
	// exchange (RFC 7296 Section 2.17, responderChildKeys in create_child.go).
	keys, ourPub, err := responderChildKeys(sa, group, reqKE, ni, nr, respEnc, respInteg)
	if err != nil {
		return nil, nil, err
	}
	// RFC 7296 Section 2.9: "TS payloads specify the selection criteria for packets that
	// will be forwarded over the newly set up SA." The answer is therefore a statement
	// about the Child SA installed below, and it carries that SA's scope in this exchange's
	// TSi/TSr orientation.
	//
	// The answer and the install are one set on every path that reaches here.
	// narrowChildSelectorsIn ran for THIS request and wrote sa.NegotiatedPairs, and that is
	// the value both the payloads below and newRekeyedChild are built from.
	//
	// A scope no TS payload can carry is refused rather than answered, as the IKE_AUTH
	// responder refuses it (initiator.go). A wildcard here would widen the peer's proposal,
	// and a response without the payloads would drop the criteria Section 2.9 requires.
	tsi, tsr := pairsToWire(sa.NegotiatedPairs)
	if tsi == nil {
		keys.Clear()
		return nil, nil, fmt.Errorf("%w: the negotiated scope %s cannot be put on the wire",
			errTSUnacceptable, pairsText(sa.NegotiatedPairs))
	}
	if tsr == nil {
		keys.Clear()
		return nil, nil, fmt.Errorf("%w: the negotiated scope %s cannot be put on the wire",
			errTSUnacceptable, pairsText(sa.NegotiatedPairs))
	}

	// The peer initiated this rekey (sent Ni); our KEYMAT role is responder, and the peer's
	// side is TSi in the set narrowChildSelectorsIn recorded.
	child := newRekeyedChild(old, inSPI, peerSPI, keys, false, sa.NegotiatedPairs, mode)
	// RFC 4303 Section 2.2.1: negotiated ESN derives from this rekey's matched offer.
	child.ESN = m.useESN
	// RFC 4555 Section 3.3, RFC 3948 Section 2.1
	child.takePeerTunnelAddress(sa)
	if err := child.takeEncapPorts(sa); err != nil {
		keys.Clear()
		return nil, nil, fmt.Errorf("child rekey request: %w", err)
	}
	if err := installChildTolerant(child, prop, dp, log); err != nil {
		keys.Clear()
		return nil, nil, err
	}
	// RFC 7296 Section 1.3.3: "HDR, SK {SA, Nr, [KEr,] TSi, TSr}". The accepted proposal
	// carries the same Transform Type 4 the KE payload names, which is what Section 3.4
	// requires of every message that carries a KE payload.
	inner2 := []wire.PayloadEntry{
		{Payload: &wire.PayloadSA{Proposals: []wire.Proposal{answer}}},
		{Payload: &wire.PayloadNonce{NonceData: nr}},
	}
	if group != dhGroupNone {
		inner2 = append(inner2, wire.PayloadEntry{
			Payload: &wire.PayloadKE{DHGroup: uint16(group), KeyExchangeData: ourPub},
		})
	}
	// RFC 7296 Section 1.3.1: "If the request is accepted, the response MUST also include
	// a notification of type USE_TRANSPORT_MODE." The replacement installed above runs
	// mode, so the notify is sent exactly when mode is transport. An answer without the
	// notify tells the peer the replacement runs tunnel mode: strongSwan 5.9.14 then
	// installs tunnel mode (child_create.c process_payloads defaults to MODE_TUNNEL), so
	// the notify and the installed mode must be the one value.
	if mode == modeTransport {
		inner2 = append(inner2, wire.PayloadEntry{Payload: transportModeNotify()})
	}
	inner2 = append(inner2, wire.PayloadEntry{Payload: tsi}, wire.PayloadEntry{Payload: tsr})
	resp, err := buildEncryptedMessageEx(sa, inner2, msgID, wire.ExchangeCreateChildSA, initiatorFlag(sa)|wire.FlagResponse)
	if err != nil {
		if dp != nil {
			// Rolling the replacement back. `old` is still live and shares these
			// policies, so removing them here would break the tunnel this rekey was
			// meant to preserve.
			removeChildSAExcept(child, old, dp, log)
		}
		return nil, nil, err
	}
	return resp, child, nil
}

// newRekeyedChild builds a replacement Child SA inheriting addresses and ifID from the
// old one, with fresh SPIs, fresh keys, and the scope THIS exchange negotiated. It sets
// no UDP encapsulation port: both callers take those from the IKE SA next
// (takeEncapPorts), never from the retired pair, and a tunnel-mode child's peer address
// with them (takePeerTunnelAddress), so a rekey after a rebind lands on the new address.
// localIsInitiator records whether we sent Ni for this rekey exchange (true when we
// initiated it), which selects the ESP send/receive key halves in installChildSA
// (RFC 7296 Section 2.17).
//
// negotiated is that exchange's answer in its own TSi/TSr orientation, and both callers
// pass sa.NegotiatedPairs: the value the wire answer is built from. The scope ze programs
// and the scope the peer was told are then one value rather than two that agree by
// accident. RFC 7296 Section 2.9 makes TSi the side of the end that sent Ni, so
// localIsInitiator is also the orientation of that answer.
//
// mode is the mode the rekey exchange negotiated (respondChildRekey computes it from the
// request; applyChildRekeyResponse passes the retired SA's, which its refusal holds).
func newRekeyedChild(old *ChildSA, inSPI, outSPI uint32, keys *crypto.ChildSAKeys, localIsInitiator bool, negotiated []tsPair, mode uint8) *ChildSA {
	// An exchange that negotiated no selector leaves the retired pair's scope in place. A
	// Child SA whose peer answered no TS payload carries none, and dropping the retired
	// pair's set would give the next rekey no RFC 7296 Section 2.9.2 floor.
	selectors, selectorsLocalIsTSi := old.Selectors, old.SelectorsLocalIsTSi
	tsLocal, tsRemote := old.TSLocal, old.TSRemote
	if len(negotiated) > 0 {
		selectors, selectorsLocalIsTSi = negotiated, localIsInitiator
		// childPolicies (child.go) builds the kernel policies from the selector set above.
		// TSLocal and TSRemote name the first pair for the event, inventory and show
		// surfaces, so they move with it. The first pair is oriented local-first here,
		// which is the order those two fields carry, exactly as createFirstChildSA
		// orients sa.NegotiatedTSi and NegotiatedTSr.
		first := negotiated[0]
		if !localIsInitiator {
			first = tsPair{I: first.R, R: first.I}
		}
		tsLocal, tsRemote = first.I.Net, first.R.Net
	}

	child := &ChildSA{
		InboundSPI:  inSPI,
		OutboundSPI: outSPI,
		LocalAddr:   old.LocalAddr,
		RemoteAddr:  old.RemoteAddr,
		IfID:        old.IfID,
		TSLocal:     tsLocal,
		TSRemote:    tsRemote,
		Keys:        keys,
		ESPGroup:    old.ESPGroup,
		ReqID:       old.ReqID,
		NATDetected: old.NATDetected,
		// The SPD entry survives the rekey, so its rank in the operator's ordering does
		// too (RFC 4301 Section 4.4.1). A replacement that dropped it would move the
		// entry to the default rank at the first rekey, silently reordering the SPD.
		PolicyPriority: old.PolicyPriority,
		// The replacement SA carries the same RFC 4301 Section 6.2 processing as the
		// retired one: a rekey that dropped it would change what ICMP errors pass.
		SkipICMPErrorCheck: old.SkipICMPErrorCheck,
		// RFC 4301 Section 8.1: the replacement keeps the peer's DF treatment.
		DFBit: old.DFBit,
		// RFC 4301 Section 5.1.2.1: and its outer DSCP treatment.
		OuterDSCP: old.OuterDSCP,
		// The replacement installs the SAME policy selector as the retired pair, so it
		// must claim it under the SAME owner. A replacement that dropped this would be
		// refused by the dataplane as a foreign peer taking the selector over
		// (dataplane.SPParams.Owner), and the rekey would fail at its policy install.
		Owner: old.Owner,
		// The replacement is the same peer's, under the same configuration, so it is
		// recorded in the same cross-peer registry (RFC 3948 Section 5.1).
		innerGuard: old.innerGuard,
		// RFC 7296 Section 2.8: retain the old policy templates until installation
		// succeeds; installChildSA consumes this short-lived rollback input.
		installPrevious: old,
		// UDPEncap decides whether installChildSA gives the XFRM state an ESP-in-UDP
		// template (child.go). createFirstChildSA is its only other writer, so a rekeyed
		// child that does not inherit it installs a state with no template. The kernel
		// then refuses the encapsulated ESP the peer keeps sending, and a NAT-traversing
		// tunnel carries nothing from its first Child SA rekey onward.
		//
		// The encapsulation PORTS are not inherited: they are the IKE SA's, which the
		// callers read again (takeEncapPorts), so a rekey after a MOBIKE move or a rebind lands on the ports IKE uses
		// now rather than the ones the retired pair was keyed on.
		UDPEncap: old.UDPEncap,
		// Selectors is the scope this rekey agreed, and it becomes the SCOPE CURRENTLY IN
		// USE that RFC 7296 Section 2.9.2 forbids the NEXT rekey from narrowing below. A
		// replacement that carried no set would give that rekey no floor, so the second
		// rekey of a tunnel could shrink it.
		//
		// Mode is the mode the rekey exchange negotiated, never a default: it decides the
		// encapsulation of every state and policy the replacement installs, and a
		// replacement left at the zero value would run tunnel opposite a peer that agreed
		// transport -- the wrong-mode-without-an-error failure this package removes.
		Selectors: selectors,
		// The orientation travels with the selectors it describes, so it names the exchange
		// that produced THEM. It is NOT LocalIsInitiator below, which is the KEYMAT role of
		// the exchange that keyed this pair: the two agree for a renegotiated set and part
		// company for an inherited one, and reading the KEYMAT role for an inherited set
		// swaps the policy's ports at the first rekey the other end initiates.
		SelectorsLocalIsTSi: selectorsLocalIsTSi,
		Mode:                mode,
		LocalIsInitiator:    localIsInitiator,
		ESN:                 old.ESN,
	}
	return child
}

// lifetimeState tracks SA lifetime for time-based, byte-based, and packet-based expiry.
// NOT safe for concurrent use; owned solely by the maintainSA goroutine.
type lifetimeState struct {
	softTime              time.Time
	hardTime              time.Time
	softBytes             uint64
	hardBytes             uint64
	byteCount             uint64
	softPackets           uint64
	hardPackets           uint64
	packetCount           uint64
	counterReadWarned     bool
	counterReadFailWarned bool
}

func newLifetimeState(lifetimeSec uint32) *lifetimeState {
	if lifetimeSec == 0 {
		return nil
	}
	lifetime := time.Duration(lifetimeSec) * time.Second
	now := time.Now()
	hard := now.Add(lifetime)
	soft := now.Add(lifetime - rekeyLead(lifetime))
	return &lifetimeState{
		softTime: soft,
		hardTime: hard,
	}
}

// newChildLifetimeState builds a Child SA lifetimeState from an ESP group's time, byte,
// and packet limits. It returns nil only when all three limits are 0 (disabled).
//
// RFC 4301 Section 4.4.2.1: "This may be expressed as a time or byte count, or a
// simultaneous use of both with the first lifetime to expire taking precedence.  A
// compliant implementation MUST support both types of lifetimes, and MUST support a
// simultaneous use of both."
func newChildLifetimeState(g ipsec.ESPGroup) *lifetimeState {
	if g.Lifetime == 0 {
		if g.LifeBytes == 0 {
			if g.LifePackets == 0 {
				return nil
			}
		}
	}
	ls := &lifetimeState{}
	if g.Lifetime > 0 {
		lifetime := time.Duration(g.Lifetime) * time.Second
		now := time.Now()
		ls.hardTime = now.Add(lifetime)
		ls.softTime = now.Add(lifetime - rekeyLead(lifetime))
	}
	if g.LifeBytes > 0 {
		ls.hardBytes = g.LifeBytes
		ls.softBytes = volumeSoftThreshold(g.LifeBytes)
	}
	if g.LifePackets > 0 {
		ls.hardPackets = g.LifePackets
		ls.softPackets = volumeSoftThreshold(g.LifePackets)
	}
	return ls
}

// volumeSoftThreshold places a soft byte or packet rekey trigger 5% to 10% below hard,
// randomized via crypto/rand to desynchronize peers and leave headroom for a
// make-before-break CREATE_CHILD_SA exchange before hard expiry. Uses big.Int.SetUint64
// so ceilings above math.MaxInt64 (up to math.MaxUint64) never wrap negative.
//
// RFC 7296 Section 2.8: "Enough time should elapse between the time the new SA is
// established and the old one becomes unusable so that traffic can be switched over to
// the new SA."
func volumeSoftThreshold(hard uint64) uint64 {
	if hard <= 1 {
		return 0
	}
	minLead := hard / 20
	maxLead := hard / 10
	if minLead == 0 {
		minLead = 1
	}
	maxLead = max(maxLead, minLead)
	span := maxLead - minLead
	limit := new(big.Int).SetUint64(span + 1)
	n, err := rand.Int(rand.Reader, limit)
	lead := minLead + span/2
	if err == nil {
		lead = minLead + n.Uint64()
	}
	return hard - lead
}

// hasVolumeLimits reports whether this lifetime enforces a byte or packet ceiling.
// maintainSA checks this before polling dp.ListSAs so time-only tunnels execute zero
// netlink dumps per tick.
func (ls *lifetimeState) hasVolumeLimits() bool {
	if ls == nil {
		return false
	}
	if ls.softBytes > 0 {
		return true
	}
	if ls.hardBytes > 0 {
		return true
	}
	if ls.softPackets > 0 {
		return true
	}
	return ls.hardPackets > 0
}

// recordVolume updates the observed maximum byte and packet counts for the Child SA.
// Monotonic max prevents a transient missing lookup from moving counts backward.
func (ls *lifetimeState) recordVolume(bytes, packets uint64) {
	if ls == nil {
		return
	}
	ls.byteCount = max(ls.byteCount, bytes)
	ls.packetCount = max(ls.packetCount, packets)
}

// rekeyLead is how far before the hard time the soft (rekey) trigger sits.
//
// Two things set it. RFC 7296 Section 2.8 asks for headroom -- "Enough time should
// elapse between the time the new SA is established and the old one becomes unusable
// so that traffic can be switched over to the new SA" -- and the same section's "MUST
// NOT be used" makes the hard time a wall the owner loop will not move. A rekey that
// begins too late is therefore cut off rather than tolerated, so the trigger must
// leave a whole retransmit budget in front of that wall.
//
// lifetimeJitter alone cannot supply it: it returns a value in [0, 10%), so it can
// return zero and put the trigger exactly ON the hard time. Taking the larger of the
// jitter and the budget keeps the desynchronization Section 2.8 asks for (checklist
// row RFC7296-2.8-3) while giving the exchange room to finish.
//
// A short configured lifetime cannot fund the full budget, so the lead is capped at
// half the lifetime; the SA then rekeys at its midpoint.
func rekeyLead(lifetime time.Duration) time.Duration {
	budget := time.Duration(maxRetransmissions) * rekeyRetransmitTimeout
	budget = min(budget, lifetime/2)
	return max(lifetimeJitter(lifetime), budget)
}

// lifetimeJitter returns a random duration between 0 and 10% of the lifetime.
func lifetimeJitter(lifetime time.Duration) time.Duration {
	tenPercent := lifetime / 10
	if tenPercent <= 0 {
		return 0
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(tenPercent)))
	if err != nil {
		return tenPercent / 2
	}
	return time.Duration(n.Int64())
}

// softExpired reports whether any configured soft (rekey trigger) lifetime has passed.
//
// RFC 4301 Section 4.4.2.1: "This may be expressed as a time or byte count, or a
// simultaneous use of both with the first lifetime to expire taking precedence."
func (ls *lifetimeState) softExpired(now time.Time) bool {
	if ls == nil {
		return false
	}
	if !ls.softTime.IsZero() {
		if !now.Before(ls.softTime) {
			return true
		}
	}
	if ls.softBytes > 0 {
		if ls.byteCount >= ls.softBytes {
			return true
		}
	}
	if ls.softPackets > 0 {
		if ls.packetCount >= ls.softPackets {
			return true
		}
	}
	return false
}

// hardExpiryReason reports which hard lifetime ceiling ("time", "bytes", or "packets")
// has been reached, or "" when no hard limit has expired.
//
// RFC 7296 Section 2.8: "When the lifetime of a Security Association expires, the
// Security Association MUST NOT be used."
// RFC 4301 Section 4.4.2.1: "This may be expressed as a time or byte count, or a
// simultaneous use of both with the first lifetime to expire taking precedence."
func (ls *lifetimeState) hardExpiryReason(now time.Time) string {
	if ls == nil {
		return ""
	}
	if !ls.hardTime.IsZero() {
		if !now.Before(ls.hardTime) {
			return "time"
		}
	}
	if ls.hardBytes > 0 {
		if ls.byteCount >= ls.hardBytes {
			return "bytes"
		}
	}
	if ls.hardPackets > 0 {
		if ls.packetCount >= ls.hardPackets {
			return "packets"
		}
	}
	return ""
}

// hardExpired reports whether any configured hard (delete) lifetime has passed.
func (ls *lifetimeState) hardExpired(now time.Time) bool {
	return ls.hardExpiryReason(now) != ""
}

// ikeSPIFromSA returns the SPI of the first IKE proposal that names one a new IKE SA can
// run on. An SPI of zero is not one, in either role: a packet with initiator SPI 0 is
// dropped on receipt, and responder SPI 0 reads as "not known yet" in the SA table.
//
// RFC 7296 Section 3.1, of the Initiator's SPI: "This value MUST NOT be zero." The
// Responder's SPI is zero only "in the first message of an IKE initial exchange", which a
// rekey is not.
func ikeSPIFromSA(p *wire.PayloadSA) ([8]byte, error) {
	for _, prop := range p.Proposals {
		if prop.ProtocolID != wire.ProtocolIKE {
			continue
		}
		if len(prop.SPI) != 8 {
			continue
		}
		if spi := [8]byte(prop.SPI); spi != ([8]byte{}) {
			return spi, nil
		}
	}
	return [8]byte{}, errors.New("ike rekey: no usable IKE SPI in SA payload")
}

// initiateIKERekey builds the SK-encrypted CREATE_CHILD_SA request that rekeys the
// IKE SA and the pendingRekey holding our DH half until the response arrives.
// RFC 7296 §1.3.3: SA + Ni + KEi (KE mandatory). The DH exchange is real (the peer
// supplies KEr in its response), replacing the former self-DH local roll.
func initiateIKERekey(oldSA *SA, ikeGroup ipsec.IKEGroup) ([]byte, *pendingRekey, error) {
	if len(ikeGroup.Proposals) == 0 {
		return nil, nil, fmt.Errorf("ike rekey: no IKE proposals configured")
	}
	ni, err := GenerateNonce(nonceLen)
	if err != nil {
		return nil, nil, err
	}
	dhGroupID := crypto.DHGroupID(ikeGroup.Proposals[0].DHGroup)
	// RFC 7296 Section 1.3, as in initiateChildRekey: the group an INVALID_KE_PAYLOAD
	// answer named, when the operator configured it and the peer has not refused it.
	if next := oldSA.ikeRekeyRefusal.next; next != dhGroupNone {
		dhGroupID = next
	}
	dh, err := crypto.NewDHExchange(dhGroupID)
	if err != nil {
		return nil, nil, err
	}
	newSPI, err := GenerateSPI()
	if err != nil {
		dh.Clear()
		return nil, nil, err
	}

	props, err := wireIKEOffer(ikeGroup)
	if err != nil {
		dh.Clear()
		return nil, nil, fmt.Errorf("ike rekey: %w", err)
	}
	spiBytes := make([]byte, 8)
	copy(spiBytes, newSPI[:])
	for i := range props {
		props[i].SPISize = 8
		props[i].SPI = spiBytes
	}
	// RFC 7296 Section 3.4: "The Diffie-Hellman Group Num identifies the Diffie-Hellman
	// group in which the Key Exchange Data was computed". The KE payload therefore names
	// dhGroupID, the group dh was built in, which is the group an INVALID_KE_PAYLOAD answer
	// named after a refusal. Naming the first configured group there sent a value computed
	// in one group under the number of another, and the peer refused the retry again.
	inner := []wire.PayloadEntry{
		{Payload: &wire.PayloadSA{Proposals: props}},
		{Payload: &wire.PayloadNonce{NonceData: ni}},
		{Payload: &wire.PayloadKE{DHGroup: uint16(dhGroupID), KeyExchangeData: dh.PublicKey}},
	}
	msgID := oldSA.NextMsgID
	msg, err := buildEncryptedMessageEx(oldSA, inner, msgID, wire.ExchangeCreateChildSA, initiatorFlag(oldSA))
	if err != nil {
		dh.Clear()
		return nil, nil, err
	}
	oldSA.advanceMsgID()
	return msg, &pendingRekey{
		kind:            rekeyIKE,
		messageID:       msgID,
		sentMsg:         msg,
		sentAt:          time.Now(),
		localNonce:      ni,
		newInitiatorSPI: newSPI,
		dh:              dh,
	}, nil
}

// applyIKERekeyResponse processes the peer's CREATE_CHILD_SA response to our IKE
// SA rekey: completes DH from the peer's KEr, derives the new key hierarchy, and
// returns the replacement IKE SA (message-ID counters reset to 0, §2.8). The old
// SA's Child SAs continue to apply to the new IKE SA unchanged.
func applyIKERekeyResponse(oldSA *SA, pending *pendingRekey, inner []wire.PayloadEntry, log *slog.Logger) (*SA, error) {
	// RFC 7296 Section 3.10.1, as in applyChildRekeyResponse: an error notify fails the
	// rekey, and is reported as itself rather than as a missing payload.
	if err := rekeyRefusal(inner); err != nil {
		return nil, err
	}
	var nr, ker []byte
	var newResponderSPI [8]byte
	haveSPI := false
	var accepted *wire.PayloadSA
	var acceptedKE *wire.PayloadKE
	for _, pe := range inner {
		switch p := pe.Payload.(type) {
		case *wire.PayloadNonce:
			nr = p.NonceData
		case *wire.PayloadKE:
			ker = p.KeyExchangeData
			acceptedKE = p
		case *wire.PayloadSA:
			accepted = p
			// RFC 7296 Section 3.3.6
			s, err := answeredIKESPI(p)
			if err != nil {
				return nil, err
			}
			newResponderSPI = s
			haveSPI = true
		}
	}
	if len(nr) == 0 || len(ker) == 0 || !haveSPI {
		return nil, fmt.Errorf("ike rekey response: missing Nr(%d)/KEr(%d)/SPI(%v)", len(nr), len(ker), haveSPI)
	}

	// RFC 7296 Section 3.4: the KE payload's Diffie-Hellman Group Num "MUST match a
	// Diffie-Hellman group specified in a proposal in the SA payload that is sent in
	// the same message". The rekey response carries the accepted proposal, so a KEr in
	// another group would key the replacement IKE SA under a group this node never
	// agreed to.
	if err := accepted.ValidateKEGroup(acceptedKE); err != nil {
		return nil, fmt.Errorf("ike rekey response: %w", err)
	}

	// RFC 7296 Section 3.3.6: the initiator checks the accepted offer against the IKE
	// proposals it sent. It stops the exchange when the two disagree. The new IKE SA
	// then takes the suite both sides agreed on. respondIKERekey negotiates for real,
	// so the offer it accepts is not always the first proposal of the old SA.
	offer, err := verifyAcceptedOffer(accepted, oldSA.IKEGroup, oldSA.ESPGroup)
	if err != nil {
		return nil, fmt.Errorf("ike rekey response: %w", err)
	}
	chosen := offer.IKE

	sharedSecret, err := pending.dh.SharedSecret(ker)
	if err != nil {
		return nil, err
	}
	skeyseed, err := crypto.DeriveRekeyedSKEYSEED(
		oldSA.Proposal.PRF.ID, oldSA.SKKeys.SK_d, sharedSecret, pending.localNonce, nr)
	if err != nil {
		clear(sharedSecret)
		return nil, fmt.Errorf("ike rekey response: %w: %w", errIKEKeying, err)
	}
	// RFC 7296 Section 2.18: SKEYSEED comes from the PRF of the OLD SA. The new key
	// hierarchy comes from the suite the two sides agreed on for the new SA.
	skKeys, err := crypto.DeriveSKKeys(
		chosen.PRF.ID, skeyseed, pending.localNonce, nr,
		pending.newInitiatorSPI[:], newResponderSPI[:],
		chosen.Encryption, chosen.Integrity)
	clear(sharedSecret)
	clear(skeyseed)
	if err != nil {
		return nil, fmt.Errorf("ike rekey response: %w: %w", errIKEKeying, err)
	}

	newSA := &SA{
		PeerName:     oldSA.PeerName,
		PeerCfg:      oldSA.PeerCfg,
		IKEGroup:     oldSA.IKEGroup,
		ESPGroup:     oldSA.ESPGroup,
		InitiatorSPI: pending.newInitiatorSPI,
		ResponderSPI: newResponderSPI,
		// We sent the CREATE_CHILD_SA request that rekeyed the IKE SA, so we are the
		// new SA's initiator regardless of our role on the old SA: we sent Ni, so the
		// new SK_ei is our send key. RFC 7296 Section 2.18.
		IsInitiator:    true,
		State:          StateEstablished,
		LocalNonce:     pending.localNonce,
		RemoteNonce:    nr,
		Proposal:       chosen,
		SKKeys:         skKeys,
		NextMsgID:      0,
		ExpectedMsgID:  0,
		Resumption:     oldSA.Resumption,
		innerSelectors: oldSA.innerSelectors,
		certRecheck:    oldSA.certRecheck,
	}
	newSA.stampRekeyed(oldSA, time.Now())
	// RFC 7296 Section 2.18: the replacement SA carries the same peer over the same
	// path. It therefore inherits the float, the sockets, and the endpoint the old SA
	// authenticated. A replacement that started at port 500 would break every
	// NAT-traversing tunnel on its first rekey.
	newSA.inheritSendPath(oldSA)
	log.Info("ike-sa: rekeyed via CREATE_CHILD_SA",
		"old-ispi", SPIHex(oldSA.InitiatorSPI), "new-ispi", SPIHex(pending.newInitiatorSPI))
	return newSA, nil
}

// stampRekeyed sets the two timestamps of an IKE SA that replaces oldSA by a
// CREATE_CHILD_SA rekey, at rekeyedAt. Both rekey directions, applyIKERekeyResponse
// and respondIKERekey, MUST stamp through it, so the two roles cannot disagree about
// what `show vpn ipsec` reports for the same rekey.
//
// RFC 7296 Section 2.18 makes the result "the new IKE SA", with new SPIs and new
// keys, so CreatedAt is the time of the rekey. RFC 7296 Section 2.8.3: "Rekeying
// the IKE SA establishes new keys for the IKE SA and resets the Message ID counters,
// but it does not authenticate the parties again (no AUTH or EAP payloads are
// involved)." EstablishedAt is the time of that authentication, so it carries
// forward, and the SA's uptime counts across the rekey. Only a reauthentication, a
// new IKE SA from IKE_SA_INIT and IKE_AUTH, stamps a new EstablishedAt.
func (sa *SA) stampRekeyed(oldSA *SA, rekeyedAt time.Time) {
	sa.CreatedAt = rekeyedAt
	sa.EstablishedAt = oldSA.EstablishedAt
}

// localNonceIsLower reports whether our nonce sorts below the peer nonce, octet by octet.
// RFC 7296 Section 2.8.1 closes the SA that carries the lowest of the four nonces. The
// endpoint that created that SA is the one that closes it. A caller that reads true
// therefore abandons its own exchange.
func localNonceIsLower(localNonce, remoteNonce []byte) bool {
	return bytes.Compare(localNonce, remoteNonce) < 0
}

// acceptIKERekeyOffer selects the first proposal of a peer's IKE SA rekey that local
// policy accepts, and returns it with the SPI that same proposal carries. The proposals are
// tried one at a time because crypto.NegotiateIKE reads no SPI, and the SPI of a proposal
// that was not accepted keys a different IKE SA than the one the peer builds.
//
// RFC 7296 Section 1.3.2: "A new initiator SPI is supplied in the SPI field of the SA
// payload." RFC 7296 Section 3.3.1 puts that field in each proposal: "The sending entity's
// SPI."
//
// RFC 7296 Section 3.3.6: "If there are multiple proposals, the responder MUST choose a
// single proposal." With none acceptable the reason is the first proposal's, as
// crypto.NegotiateIKE reports it. A proposal for another protocol and one without a usable
// SPI are passed over, as the ESP selections pass over a proposal without one
// (withUsableESPSPI). An offer that holds a proposal numbered zero is refused whole.
func acceptIKERekeyOffer(offer *wire.PayloadSA, local []crypto.IKEProposal) (crypto.IKEProposal, [8]byte, error) {
	// RFC 7296 Section 3.3.1
	if offerHoldsNumberZero(offer) {
		return crypto.IKEProposal{}, [8]byte{}, crypto.ErrNoProposalChosen
	}
	var refusal error
	for i := range offer.Proposals {
		if offer.Proposals[i].ProtocolID != wire.ProtocolIKE {
			continue
		}
		one := offer.Proposals[i : i+1]
		spi, err := ikeSPIFromSA(&wire.PayloadSA{Proposals: one})
		if err != nil {
			continue
		}
		chosen, err := crypto.NegotiateIKE(wireProposalsToIKE(one), local)
		if err != nil {
			if refusal == nil {
				refusal = err
			}
			continue
		}
		return chosen, spi, nil
	}
	if refusal == nil {
		refusal = crypto.ErrNoProposalChosen
	}
	return crypto.IKEProposal{}, [8]byte{}, refusal
}

// respondIKERekey processes a peer-initiated CREATE_CHILD_SA that rekeys the IKE SA
// (SA + Ni + KEi, no TS / no REKEY_SA). It completes a fresh DH exchange, derives the
// new IKE SA key hierarchy (RFC 7296 Section 2.18: SKEYSEED = prf(SK_d_old, g^ir_new
// | Ni | Nr)), and builds the CREATE_CHILD_SA response (SA + Nr + KEr) encrypted
// under the OLD SA keys, echoing the request message ID. The peer is the rekey
// initiator, so the new SA has IsInitiator=false (we send with SK_er). The old SA is
// removed once the peer's INFORMATIONAL Delete confirms the rekey (make-before-break).
// This closes spec-ipsec-13's deferred IKE-rekey responder. RFC 7296 Section 1.3.3.
//
// It returns a response and a nil SA when the KEi payload names a group other than the
// group of the proposal we selected. That answer is an INVALID_KE_PAYLOAD Notify, and the
// caller MUST send it without a swap to a new SA. RFC 7296 Section 1.3.
func respondIKERekey(oldSA *SA, inner []wire.PayloadEntry, msgID uint32, log *slog.Logger) ([]byte, *SA, error) {
	if len(oldSA.IKEGroup.Proposals) == 0 {
		return nil, nil, fmt.Errorf("ike rekey: no IKE proposals configured")
	}
	var ni, kei []byte
	var keiGroup uint16
	haveSPI := false
	var remoteSA *wire.PayloadSA
	for _, pe := range inner {
		switch p := pe.Payload.(type) {
		case *wire.PayloadNonce:
			ni = p.NonceData
		case *wire.PayloadKE:
			kei = p.KeyExchangeData
			keiGroup = p.DHGroup
		case *wire.PayloadSA:
			remoteSA = p
			// An offer in which no proposal names a usable SPI is malformed, as on the
			// Child SA paths. The SPI the new IKE SA uses is the accepted proposal's
			// (acceptIKERekeyOffer).
			if _, err := ikeSPIFromSA(p); err != nil {
				return nil, nil, fmt.Errorf("%w: %w", errMalformedRequest, err)
			}
			haveSPI = true
		}
	}
	if len(ni) == 0 || len(kei) == 0 || !haveSPI {
		// Malformed, as on the Child SA path above.
		return nil, nil, fmt.Errorf("%w: ike rekey request missing Ni(%d)/KEi(%d)/SPI(%v)",
			errMalformedRequest, len(ni), len(kei), haveSPI)
	}

	// Select a proposal we accept for the new IKE SA. RFC 7296 Section 3.3.6
	local, err := localIKEProposals(oldSA.IKEGroup)
	if err != nil {
		return nil, nil, fmt.Errorf("ike rekey: %w", err)
	}
	chosen, peerNewSPI, err := acceptIKERekeyOffer(remoteSA, local)
	if err != nil {
		return nil, nil, fmt.Errorf("ike rekey: %w", err)
	}
	logKeyLengthUpgrade(log, oldSA.PeerName, chosen)

	// RFC 7296 Section 1.3: the initiator guesses the group before it knows our choice.
	// When the KEi group differs from the group of the proposal we selected, we reject
	// the request and name our group in an INVALID_KE_PAYLOAD Notify. No key is derived
	// from a value computed over another group. The caller sends this answer and builds
	// no new SA. RFC 7296 Section 3.10.1 gives the payload two octets of data.
	if keiGroup != uint16(chosen.DHGroup.ID) {
		log.Info("ike: peer IKE rekey KE group mismatch", "peer", oldSA.PeerName,
			"want", uint16(chosen.DHGroup.ID), "got", keiGroup)
		grp := []byte{byte(uint16(chosen.DHGroup.ID) >> 8), byte(chosen.DHGroup.ID)}
		notify := &wire.PayloadNotify{
			NotifyMsgType:    wire.NotifyInvalidKEPayload,
			NotificationData: grp,
		}
		resp, err := buildEncryptedMessageEx(oldSA, []wire.PayloadEntry{{Payload: notify}},
			msgID, wire.ExchangeCreateChildSA, initiatorFlag(oldSA)|wire.FlagResponse)
		if err != nil {
			return nil, nil, err
		}
		return resp, nil, nil
	}

	dh, err := crypto.NewDHExchange(chosen.DHGroup.ID)
	if err != nil {
		return nil, nil, err
	}
	ourPub := append([]byte(nil), dh.PublicKey...)
	nr, err := GenerateNonce(nonceLen)
	if err != nil {
		dh.Clear()
		return nil, nil, err
	}
	ourNewSPI, err := GenerateSPI()
	if err != nil {
		dh.Clear()
		return nil, nil, err
	}

	sharedSecret, err := dh.SharedSecret(kei)
	dh.Clear()
	if err != nil {
		return nil, nil, err
	}
	skeyseed, err := crypto.DeriveRekeyedSKEYSEED(oldSA.Proposal.PRF.ID, oldSA.SKKeys.SK_d, sharedSecret, ni, nr)
	clear(sharedSecret)
	if err != nil {
		return nil, nil, err
	}
	// New SA: the peer (rekey initiator) is SPIi, we are SPIr; Ni is the peer's.
	newKeys, err := crypto.DeriveSKKeys(chosen.PRF.ID, skeyseed, ni, nr,
		peerNewSPI[:], ourNewSPI[:], chosen.Encryption, chosen.Integrity)
	clear(skeyseed)
	if err != nil {
		return nil, nil, err
	}

	newSA := &SA{
		PeerName:       oldSA.PeerName,
		PeerCfg:        oldSA.PeerCfg,
		IKEGroup:       oldSA.IKEGroup,
		ESPGroup:       oldSA.ESPGroup,
		InitiatorSPI:   peerNewSPI,
		ResponderSPI:   ourNewSPI,
		IsInitiator:    false, // peer initiated this rekey; we send with SK_er
		State:          StateEstablished,
		LocalNonce:     nr,
		RemoteNonce:    ni,
		Proposal:       chosen,
		SKKeys:         newKeys,
		NextMsgID:      0,
		ExpectedMsgID:  0,
		Resumption:     oldSA.Resumption,
		innerSelectors: oldSA.innerSelectors,
		certRecheck:    oldSA.certRecheck,
	}
	newSA.stampRekeyed(oldSA, time.Now())
	// RFC 7296 Section 2.18, as on the initiator path above.
	newSA.inheritSendPath(oldSA)

	// Response SA carries our new IKE SPI on the chosen proposal.
	props := chosenIKEProposalToWire(chosen)
	spiBytes := make([]byte, 8)
	copy(spiBytes, ourNewSPI[:])
	for i := range props {
		props[i].SPISize = 8
		props[i].SPI = spiBytes
	}
	inner2 := []wire.PayloadEntry{
		{Payload: &wire.PayloadSA{Proposals: props}},
		{Payload: &wire.PayloadNonce{NonceData: nr}},
		{Payload: &wire.PayloadKE{DHGroup: uint16(chosen.DHGroup.ID), KeyExchangeData: ourPub}},
	}
	resp, err := buildEncryptedMessageEx(oldSA, inner2, msgID, wire.ExchangeCreateChildSA, initiatorFlag(oldSA)|wire.FlagResponse)
	if err != nil {
		newKeys.Clear()
		return nil, nil, err
	}
	log.Info("ike-sa: responding to peer IKE rekey", "peer", oldSA.PeerName,
		"old-rspi", SPIHex(oldSA.ResponderSPI), "new-rspi", SPIHex(ourNewSPI))
	return resp, newSA, nil
}
