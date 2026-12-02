// Design: docs/architecture/api/process-protocol.md -- the export input a replay request carries
// RFC: standards/rfc/short/rfc2918.md -- Section 4, re-advertisement "based on its outbound route filtering policy"
// Related: update_text.go -- DispatchNLRIGroups, which puts the input on each announce batch
package update

import (
	"errors"
	"fmt"
	"net/netip"
	"strconv"

	"github.com/ze-software/ze/internal/component/bgp"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// prePolicyFromMeta decodes the export input a replay request carries in its
// pre-policy-* metadata, and the policy metadata beside it. A request with
// none of the members answers the zero input and no error.
//
// A request with any of them is refused unless it is a replay under a sent
// receipt (replay and sentOwnerMessage, as DispatchNLRIGroups decoded them) and
// carries the rail, the width and the attribute block: a replay always hands
// over the input bytes themselves, the empty string for an empty block. The
// members' own validation is the sent event's (bgp.DecodePrePolicyFields), so
// both readers refuse the same malformed set. The input chooses the bytes
// export policy reads and grants nothing: the receipt and the destination
// binding stay the write authority.
func prePolicyFromMeta(meta map[string]any, replay bool, sentOwnerMessage uint64, replayAction bgptypes.ReplayAction) (wireu.PrePolicyInput, map[string]any, error) {
	rail, err := prePolicyText(meta, bgptypes.PrePolicyRailMeta)
	if err != nil {
		return wireu.PrePolicyInput{}, nil, err
	}
	attributes, err := prePolicyText(meta, bgptypes.PrePolicyAttributesMeta)
	if err != nil {
		return wireu.PrePolicyInput{}, nil, err
	}
	mpNextHop, err := prePolicyText(meta, bgptypes.PrePolicyMPNextHopMeta)
	if err != nil {
		return wireu.PrePolicyInput{}, nil, err
	}
	asn4, err := prePolicyWidth(meta)
	if err != nil {
		return wireu.PrePolicyInput{}, nil, err
	}
	policyMeta, err := prePolicyMetadata(meta)
	if err != nil {
		return wireu.PrePolicyInput{}, nil, err
	}
	if rail == nil && asn4 == nil && attributes == nil && mpNextHop == nil && policyMeta == nil {
		return wireu.PrePolicyInput{}, nil, nil
	}
	if !replay && replayAction != bgptypes.ReplayActionOffer {
		return wireu.PrePolicyInput{}, nil, errors.New("an export input (pre-policy-*) is accepted only on a replay")
	}
	if sentOwnerMessage == 0 && replayAction != bgptypes.ReplayActionOffer {
		return wireu.PrePolicyInput{}, nil, errors.New("an export input (pre-policy-*) needs the sent receipt of the advertisement it restates")
	}
	if attributes == nil {
		return wireu.PrePolicyInput{}, nil, errors.New("a replay's export input must carry pre-policy-attributes, empty for an empty block")
	}
	input, err := bgp.DecodePrePolicyFields(rail, asn4, attributes, mpNextHop)
	if err != nil {
		return wireu.PrePolicyInput{}, nil, fmt.Errorf("replay export input: %w", err)
	}
	// The block excludes both MP attributes: the reach side travels as
	// pre-policy-mp-next-hop and the command's own NLRI, and a replay
	// announces, so it carries no unreach.
	if _, _, _, found := attribute.AttrFind(input.Attributes, attribute.AttrMPReachNLRI); found {
		return wireu.PrePolicyInput{}, nil, errors.New("pre-policy-attributes must not carry MP_REACH_NLRI")
	}
	if _, _, _, found := attribute.AttrFind(input.Attributes, attribute.AttrMPUnreachNLRI); found {
		return wireu.PrePolicyInput{}, nil, errors.New("pre-policy-attributes must not carry MP_UNREACH_NLRI")
	}
	return input, policyMeta, nil
}

// prePolicyText answers the string member key, nil when it is absent.
func prePolicyText(meta map[string]any, key string) (*string, error) {
	value, present := meta[key]
	// refuse-by-default: guards prePolicyFromMeta -- nil is the absent member DecodePrePolicyFields expects
	if !present {
		return nil, nil //nolint:nilnil // an absent member is not an error, and DecodePrePolicyFields takes nil for it
	}
	text, ok := value.(string)
	if !ok {
		return nil, errors.New(key + " must be a string")
	}
	return &text, nil
}

// prePolicyWidth answers the pre-policy-asn4 member, nil when it is absent.
func prePolicyWidth(meta map[string]any) (*bool, error) {
	value, present := meta[bgptypes.PrePolicyASN4Meta]
	// refuse-by-default: guards prePolicyFromMeta -- nil is the absent member DecodePrePolicyFields expects
	if !present {
		return nil, nil //nolint:nilnil // an absent member is not an error, and DecodePrePolicyFields takes nil for it
	}
	asn4, ok := value.(bool)
	if !ok {
		return nil, errors.New(bgptypes.PrePolicyASN4Meta + " must be a boolean")
	}
	return &asn4, nil
}

// prePolicyMetadata answers the pre-policy-meta object, nil when it is absent.
// A present member is a nonempty object: the sender omits it for a route that
// carried no policy metadata.
func prePolicyMetadata(meta map[string]any) (map[string]any, error) {
	value, present := meta[bgptypes.PrePolicyMetaMeta]
	// refuse-by-default: guards prePolicyFromMeta -- nil is the absent member DecodePrePolicyFields expects
	if !present {
		return nil, nil //nolint:nilnil // an absent member is not an error: the route carried no policy metadata
	}
	policyMeta, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New(bgptypes.PrePolicyMetaMeta + " must be an object")
	}
	if len(policyMeta) == 0 {
		return nil, errors.New(bgptypes.PrePolicyMetaMeta + " must not be empty; omit it for a route with no policy metadata")
	}
	return policyMeta, nil
}

// replaySourceFromMeta decodes the received revision a forward-rail replay
// restates: the source peer, its owner, the physical connection, the received
// message and, for an ADD-PATH source, its Path Identifier.
//
// The members go with the rail. A forward-rail input MUST carry the peer, the
// owner, the connection and the message, each nonzero: the engine relays a
// received route only under the source session it can verify, so a replay
// that names less is refused here and nothing is written. Any other request
// MUST carry none of them: an originated route has no received revision, and
// a source beside it would be provenance nothing checks.
func replaySourceFromMeta(meta map[string]any, input wireu.PrePolicyInput) (bgptypes.ReplaySource, error) {
	if input.Rail != wireu.PrePolicyRailForward {
		for _, key := range [...]string{bgptypes.ReplaySourcePeerMeta, bgptypes.SourceOwnerMeta,
			bgptypes.SourceConnectionMeta, bgptypes.ReplaySourceMessageMeta, bgptypes.ReplaySourcePathMeta} {
			if _, present := meta[key]; present {
				return bgptypes.ReplaySource{}, errors.New(key + " names a received route and is accepted only beside a forward-rail export input")
			}
		}
		return bgptypes.ReplaySource{}, nil
	}
	peer, err := prePolicyText(meta, bgptypes.ReplaySourcePeerMeta)
	if err != nil {
		return bgptypes.ReplaySource{}, err
	}
	if peer == nil {
		return bgptypes.ReplaySource{}, errors.New("a forward-rail replay must name " + bgptypes.ReplaySourcePeerMeta)
	}
	if _, err := netip.ParseAddr(*peer); err != nil {
		return bgptypes.ReplaySource{}, fmt.Errorf("%s: %w", bgptypes.ReplaySourcePeerMeta, err)
	}
	source := bgptypes.ReplaySource{Peer: *peer}
	if source.Owner, err = replaySourceNumber(meta, bgptypes.SourceOwnerMeta); err != nil {
		return bgptypes.ReplaySource{}, err
	}
	if source.ConnectionID, err = replaySourceNumber(meta, bgptypes.SourceConnectionMeta); err != nil {
		return bgptypes.ReplaySource{}, err
	}
	if source.Message, err = replaySourceNumber(meta, bgptypes.ReplaySourceMessageMeta); err != nil {
		return bgptypes.ReplaySource{}, err
	}
	path, err := prePolicyText(meta, bgptypes.ReplaySourcePathMeta)
	if err != nil {
		return bgptypes.ReplaySource{}, err
	}
	// refuse-by-default: guards DispatchNLRIGroups -- an absent identifier is a source without ADD-PATH, which AddPath false states
	if path == nil {
		return source, nil
	}
	// RFC 7911 Section 3: the Path Identifier is a four-octet field.
	identifier, err := strconv.ParseUint(*path, 10, 32)
	if err != nil {
		return bgptypes.ReplaySource{}, fmt.Errorf("%s: %w", bgptypes.ReplaySourcePathMeta, err)
	}
	source.Path, source.AddPath = uint32(identifier), true
	return source, nil
}

// replaySourceNumber answers the required decimal member key, a string as
// every receipt on this request is, and refuses an absent or zero one: zero is
// the unrecorded value of each of these identities.
func replaySourceNumber(meta map[string]any, key string) (uint64, error) {
	text, err := prePolicyText(meta, key)
	if err != nil {
		return 0, err
	}
	if text == nil {
		return 0, errors.New("a forward-rail replay must name " + key)
	}
	number, err := strconv.ParseUint(*text, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	if number == 0 {
		return 0, errors.New(key + " must be nonzero")
	}
	return number, nil
}
