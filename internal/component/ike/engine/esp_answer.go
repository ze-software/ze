// Design: docs/architecture/ike/ipsec-14-responder.md -- the ESP proposal a responder answers with
// RFC: standards/rfc/short/rfc7296.md -- the accepted suite (Section 2.7)
// Related: responder.go -- matchOfferedESP, which accepts the offer this file answers
// Related: initiator.go -- espProposalWire, the encoding an offer and an answer share

package engine

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/ike/crypto"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/wire"
)

// espNoneOffer records which optional Transform Types an accepted ESP proposal offered
// with the value NONE. The answer has to name such a type (espAnswerWire), and the
// proposal ze configured does not say that the peer did.
type espNoneOffer struct {
	// integ is true when the proposal offered INTEG NONE (Transform Type 3, value 0).
	integ bool
	// dh is true when the proposal offered Diffie-Hellman group NONE (Transform Type 4,
	// value 0).
	dh bool
}

// noneOffered reads the NONE transforms of the peer's accepted ESP proposal. A transform
// carrying an attribute ze does not understand is unacceptable (RFC 7296 Section 3.3.6)
// and is not one the answer can select, so it is skipped as espProposalMatches skips it.
func noneOffered(accepted wire.Proposal) espNoneOffer {
	var none espNoneOffer
	for _, t := range accepted.Transforms {
		if !t.AttrsUnderstood() {
			continue
		}
		switch {
		case t.Type == wire.TransformTypeINTG && t.ID == uint16(crypto.AUTH_NONE):
			none.integ = true
		case t.Type == wire.TransformTypeDH && t.ID == wire.DHGroupNone:
			none.dh = true
		}
	}
	return none
}

// espAnswerWire encodes the ESP proposal of a RESPONSE: the suite p under the peer's own
// Proposal Num, with exactly one Transform Type 5 reflecting the negotiated useESN choice,
// plus a NONE transform for each optional type the peer offered as NONE and the suite
// leaves out.
//
// RFC 7296 Section 2.7: "The accepted cryptographic suite MUST contain exactly one
// transform of each type included in the proposal." A peer may offer an AEAD cipher with
// one INTEG transform of value NONE (RFC 7634 Section 4), or name the Diffie-Hellman
// group NONE, or offer both ESN values [0, 1]. espProposalWire emits both ESN values for
// ESNOptional offers, so this function pins the proposal's ESN mode to the single
// negotiated value before encoding.
//
// A type the suite does fill keeps its one transform: a cipher with a separate integrity
// algorithm answers that algorithm, and an exchange that runs a group answers the group,
// whether or not NONE was an alternative beside it.
//
// An offer never comes through here. RFC 7296 Section 1.2 has implementations "omit the
// whole transform substructure instead of sending value NONE", which is what
// espProposalWire does for the proposals ze sends as an initiator.
func espAnswerWire(p ipsec.ESPProposal, spi uint32, number uint8, dh crypto.DHGroupID, none espNoneOffer, useESN bool) (wire.Proposal, error) {
	// RFC 7296 Section 2.7: "The accepted cryptographic suite MUST contain exactly one
	// transform of each type included in the proposal."
	// RFC 7296 Section 3.3.2: Transform Type 5 (ESN); value 0 = No ESN, value 1 = ESN.
	if useESN {
		p.ESN = ipsec.ESNRequired
	} else {
		p.ESN = ipsec.ESNDisabled
	}
	answer, err := espProposalWire(p, spi, number, dh)
	if err != nil {
		return wire.Proposal{}, err
	}
	if none.integ && p.Encryption.IsAEAD() {
		answer.Transforms = insertTransform(answer.Transforms, wire.Transform{
			Type: wire.TransformTypeINTG, ID: uint16(crypto.AUTH_NONE),
		})
	}
	if none.dh && dh == dhGroupNone {
		answer.Transforms = insertTransform(answer.Transforms, wire.Transform{
			Type: wire.TransformTypeDH, ID: wire.DHGroupNone,
		})
	}
	return answer, nil
}

// espProposalSPI returns the SPI one ESP proposal names, and false when the proposal names
// none ESP can be sent on.
//
// RFC 4303 Section 2.1: "The SPI value of zero (0) is reserved for local,
// implementation-specific use and MUST NOT be sent on the wire."
func espProposalSPI(p wire.Proposal) (uint32, bool) {
	if p.ProtocolID != wire.ProtocolESP {
		return 0, false
	}
	if len(p.SPI) != 4 {
		return 0, false
	}
	spi := binary.BigEndian.Uint32(p.SPI)
	return spi, spi != 0
}

// offersESPSPI reports whether at least one ESP proposal of a peer's offer names an SPI ESP
// can be sent on. A request with none is malformed. It says nothing about which SPI ze
// sends on: that is the SPI of the proposal ze accepts, read once one is accepted.
func offersESPSPI(offer *wire.PayloadSA) bool {
	if offer == nil {
		return false
	}
	return slices.ContainsFunc(offer.Proposals, func(p wire.Proposal) bool {
		_, usable := espProposalSPI(p)
		return usable
	})
}

// offerHoldsNumberZero reports whether an offer holds a proposal numbered zero. No offer
// numbered as the section below asks has one, so the whole offer is refused with
// NO_PROPOSAL_CHOSEN and the IKE SA stays, on IKE_AUTH and CREATE_CHILD_SA alike
// (withUsableESPSPI, acceptIKERekeyOffer). IKE_SA_INIT refuses the whole offer too
// (wire.PayloadSA.ValidateOfferNumbering in handleSAInitRequest), with no answer, because
// there is no IKE SA yet.
//
// RFC 7296 Section 3.3.1: "When a proposal is made, the first proposal in an SA payload
// MUST be 1, and subsequent proposals MUST be one more than the previous proposal".
func offerHoldsNumberZero(offer *wire.PayloadSA) bool {
	if offer == nil {
		return false
	}
	return slices.ContainsFunc(offer.Proposals, func(p wire.Proposal) bool { return p.Number == 0 })
}

// withUsableESPSPI returns the part of a peer's offer ze can accept a proposal from: the
// ESP proposals that name an SPI ESP can be sent on. A proposal without one is
// unacceptable like one with an unknown cipher, and the proposals after it are still
// tried. Nothing of an offer that holds a proposal numbered zero is left
// (offerHoldsNumberZero). Every selection in a request goes through it before
// matchOfferedESP, so the accepted proposal always has a usable SPI (espProposalSPI) and a
// number the peer can match.
//
// RFC 7296 Section 2.7: "The responder MUST accept a single proposal or reject them all
// and return an error." With no proposal left that error is NO_PROPOSAL_CHOSEN.
func withUsableESPSPI(offer *wire.PayloadSA) *wire.PayloadSA {
	if offer == nil {
		return nil
	}
	// RFC 7296 Section 3.3.1
	if offerHoldsNumberZero(offer) {
		return &wire.PayloadSA{}
	}
	usable := make([]wire.Proposal, 0, len(offer.Proposals))
	for _, p := range offer.Proposals {
		if _, ok := espProposalSPI(p); ok {
			usable = append(usable, p)
		}
	}
	return &wire.PayloadSA{Proposals: usable}
}

var (
	// errAnswerProposalCount reports a response whose SA payload does not name one proposal.
	errAnswerProposalCount = errors.New("ike: the response does not carry exactly one proposal")
	// errAnswerDHGroup reports a Child SA response whose Diffie-Hellman selection is not
	// the one the request offered.
	errAnswerDHGroup = errors.New("ike: the accepted ESP offer names a Diffie-Hellman group we did not offer, or omits the one we did")
)

// answeredESPSPI returns the ESP SPI of a response to a request ze sent. Each proposal
// carries its own SPI, so a response with several leaves the SPI of the accepted one
// unnamed, and it is refused.
//
// RFC 7296 Section 3.3.6: "If there are multiple proposals, the responder MUST choose a
// single proposal."
func answeredESPSPI(answer *wire.PayloadSA) (uint32, error) {
	if len(answer.Proposals) != 1 {
		return 0, fmt.Errorf("%w: it carries %d", errAnswerProposalCount, len(answer.Proposals))
	}
	return espSPIFromSA(answer)
}

// answeredIKESPI is answeredESPSPI for the response to an IKE SA rekey.
// RFC 7296 Section 3.3.6.
func answeredIKESPI(answer *wire.PayloadSA) ([8]byte, error) {
	if len(answer.Proposals) != 1 {
		return [8]byte{}, fmt.Errorf("%w: it carries %d", errAnswerProposalCount, len(answer.Proposals))
	}
	return ikeSPIFromSA(answer)
}

// checkAnsweredDHGroup refuses a Child SA response whose Transform Type 4 is not the one
// the request offered. sent is that group, and dhGroupNone when the request offered none.
//
// RFC 7296 Section 3.3.6: "The initiator of an exchange MUST check that the accepted offer
// is consistent with one of its proposals, and if not MUST terminate the exchange."
//
// verifyAcceptedOffer does not reach this: crypto.ESPProposal has no field for the group.
// The KE payload checks (childRekeyKeys) do not reach it either. They read the KE payload,
// so a response that names a group and carries no KE payload passes them when the request
// offered no group. IKE_AUTH never carries a KE payload.
//
// ze omits the type when it offers no group (RFC 7296 Section 1.2), and NONE says the same
// thing as an omission, so either is accepted there.
func checkAnsweredDHGroup(answer *wire.PayloadSA, sent crypto.DHGroupID) error {
	for _, p := range answer.Proposals {
		var groups []uint16
		for _, t := range p.Transforms {
			if t.Type == wire.TransformTypeDH {
				groups = append(groups, t.ID)
			}
		}
		if sent == dhGroupNone && len(groups) == 0 {
			continue
		}
		if !slices.Equal(groups, []uint16{uint16(sent)}) {
			return fmt.Errorf("%w: offered %d, answered %v", errAnswerDHGroup, uint16(sent), groups)
		}
	}
	return nil
}

// offeredDHGroup names the group of the Diffie-Hellman half a request carried, and
// dhGroupNone for a request that carried none.
func offeredDHGroup(sent *crypto.DHExchange) crypto.DHGroupID {
	if sent == nil {
		return dhGroupNone
	}
	return sent.GroupID
}

// insertTransform puts t before the first transform of a higher type, so the proposal
// stays in the ascending type order espProposalWire writes.
func insertTransform(transforms []wire.Transform, t wire.Transform) []wire.Transform {
	at := slices.IndexFunc(transforms, func(have wire.Transform) bool { return have.Type > t.Type })
	if at < 0 {
		return append(transforms, t)
	}
	return slices.Insert(transforms, at, t)
}
