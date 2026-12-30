// Design: docs/guide/graceful-restart.md -- forwarding-state-always, the Forwarding State bit an operator orders
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, the Forwarding State bit
// RFC: standards/rfc/short/rfc9494.md -- Sections 3.1 and 5, the F bit
// Related: gr_capability.go -- the code 64 value, and refuseUncarriedGRSections, which calls the refusal here
// Related: gr_llgr.go -- the code 71 value
// Related: doctor_forwarding_always.go -- the warning for a router that forwards

package gr

import (
	"cmp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// forwardingAlwaysLeaf is the leaf-list graceful-restart > forwarding-state-always
// (ze-graceful-restart.yang).
const forwardingAlwaysLeaf = "forwarding-state-always"

// forwardingAlwaysOf reads forwarding-state-always of one graceful-restart block.
func forwardingAlwaysOf(grData map[string]any) []string {
	return configvalue.LeafList(grData[forwardingAlwaysLeaf])
}

// forwardStateFlags answers the flags octet of the tuple of one family, in code 64
// and in code 71. always is forwardingAlwaysOf the block of the peer.
//
// RFC 4724 Section 4.1: "Unless allowed via configuration, the "Forwarding State"
// bit for an address family in the capability can be set only if the forwarding
// state has indeed been preserved for that address family during the restart."
//
// RFC 9494 Section 5: "for control-plane-only entities, such as dedicated route
// reflectors that do not participate in the forwarding plane, it makes sense to
// always set the F bit".
func forwardStateFlags(always []string, familyName string) byte {
	if slices.Contains(always, familyName) {
		return grForwardStateSet
	}
	return grForwardStateClear
}

// forwardingClaim is one peer, or one dynamic group's template, whose
// graceful-restart block has forwarding-state-always.
type forwardingClaim struct {
	instance string
	group    string // the enclosing group, empty for a standalone peer
	peer     string // empty for a template
	// inherited reports that the block stands on the group and not on the peer.
	inherited bool
	always    []string
	session   []string // the families the session carries
	offered   []string // the families code 64 or code 71 lists
	// narrowed reports that short-lived has a family list, which decides what code
	// 64 lists.
	narrowed bool
}

// forwardingClaims answers the claims of one bgp subtree, by group and peer.
func forwardingClaims(instance string, bgpSubtree map[string]any) []forwardingClaim {
	var claims []forwardingClaim
	configjson.ForEachPeer(bgpSubtree, func(name string, peerMap, groupMap map[string]any, origin configjson.PeerOrigin) {
		grData, isBlock := grCapabilityFor(peerMap, groupMap)[grConfigName].(map[string]any)
		if !isBlock {
			return // no graceful-restart, or a word that turns it off
		}
		always := forwardingAlwaysOf(grData)
		if len(always) == 0 {
			return
		}
		session := configjson.SessionFamilies(peerMap, groupMap)
		claim := forwardingClaim{
			instance: instance, group: origin.Group, peer: name,
			inherited: configjson.GetCapability(peerMap)[grConfigName] == nil,
			always:    always, session: session, offered: offeredFamilies(grData, session),
		}
		if shortData, hasShort := grData[grShortLivedNode].(map[string]any); hasShort {
			_, claim.narrowed = shortData[grFamilyNode]
		}
		if origin.Template {
			claim.peer = ""
		}
		claims = append(claims, claim)
	})
	slices.SortFunc(claims, func(a, b forwardingClaim) int {
		return cmp.Or(cmp.Compare(a.group, b.group), cmp.Compare(a.peer, b.peer))
	})
	return claims
}

// offeredFamilies answers the families that code 64 or code 71 lists for one
// graceful-restart block.
func offeredFamilies(grData map[string]any, session []string) []string {
	var offered []string
	if shortData, hasShort := grData[grShortLivedNode].(map[string]any); hasShort {
		offered = append(offered, grAdvertisedFamilies(shortData, session)...)
	}
	if longData, hasLong := grData[grLongLivedNode].(map[string]any); hasLong {
		for _, entry := range configvalue.ListEntries(longData[grFamilyNode]) {
			offered = append(offered, entry.Key)
		}
	}
	return offered
}

// refuseUnofferedForwardingAlways refuses a forwarding-state-always that names a
// family the session does not carry, or one that neither capability lists: the
// setting would do nothing for it.
func refuseUnofferedForwardingAlways(instance string, bgpSubtree map[string]any) error {
	claims := forwardingClaims(instance, bgpSubtree)
	for i := range claims {
		claim := &claims[i]
		for _, name := range claim.always {
			if !slices.Contains(claim.session, name) {
				return claim.refusal(name, "the session does not carry it",
					"Ze sets the Forwarding State bit only for a family of the session, and this session carries "+
						strings.Join(claim.session, ", "))
			}
			if !slices.Contains(claim.offered, name) {
				// An operator whose short-lived has a family list wrote short-lived already.
				offer := "To offer the family, write short-lived, or name it under long-lived"
				if claim.narrowed {
					offer = "To offer the family, add it to the family list of short-lived, or name it under long-lived"
				}
				return claim.refusal(name, "neither capability lists it",
					"The Forwarding State bit stands beside a family in code 64 or code 71, so the setting would do nothing. "+offer)
			}
		}
	}
	return nil
}

func (c *forwardingClaim) refusal(familyName, problem, why string) error {
	var tb textbuf.Buffer
	tb.Str("bgp-gr: ").Str(instanceErrorPrefix(c.instance)).Str(c.who()).
		Str(": graceful-restart ").Str(forwardingAlwaysLeaf).Str(" names ").Str(familyName).
		Str(", and ").Str(problem)
	return opererr.New(tb.String(), why, c.removal(familyName))
}

// who names the peer, or the group whose members connect to Ze, for the operator.
func (c *forwardingClaim) who() string {
	if c.peer == "" {
		return "group " + c.group
	}
	return "peer " + c.peer
}

// removal answers the command that takes one family off the setting, in the block
// that has it.
func (c *forwardingClaim) removal(familyName string) string {
	var tb textbuf.Buffer
	tb.Str("delete ")
	if c.instance != "" {
		tb.Str("network instance ").Str(c.instance).Str(" ")
	}
	tb.Str("bgp ")
	if c.group != "" {
		tb.Str("group ").Str(c.group).Str(" ")
	}
	if !c.inherited {
		tb.Str("peer ").Str(c.peer).Str(" ")
	}
	return tb.Str("session capability ").Str(grConfigName).Str(" ").
		Str(forwardingAlwaysLeaf).Str(" ").Str(familyName).String()
}
