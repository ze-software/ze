// Design: docs/architecture/api/commands.md — per-command declarations: the retired spellings of `show bgp`
// Overview: peer.go — the `show bgp` registration that calls this

package peer

import (
	"github.com/ze-software/ze/internal/component/command"
)

// The why sentences of the `show bgp` retired spellings, one per retired
// subject, each the sentence the handler gave before the dispatcher took the
// judgment over.
const (
	whyRetiredPeer        = "peer inspection moved onto show bgp; narrow by peer with | limit peer <sel>"
	whyRetiredPeerHistory = "peer FSM history moved onto show bgp; narrow by peer with | limit peer <sel>"
	whyRetiredPeerRIB     = "per-peer RIB inspection moved onto show bgp rib narrowed by | limit peer <sel>"
	whyRetiredHealth      = "BGP speaker health moved onto show bgp as the | status pipe view"
	whyRetiredFamily      = "BGP address-family scoping moved onto show bgp with | limit family <afi/safi>"
	whyRetiredSummary     = "BGP summary moved onto show bgp as the | summary pipe view"
	whyRetiredAdjRIBIn    = "Adj-RIB-In inspection moved onto show bgp rib as the | adj-rib-in pipe view"
	whyRetiredAdjStatus   = "Adj-RIB-In status moved onto show bgp rib as | adj-rib-in | status"
	whyRetiredPrePolicy   = "Pre-policy Adj-RIB-In routes moved onto show bgp rib as | pre-policy"
)

// The fixes the retired `show bgp` spellings share. The short forms `ipv4`,
// `ipv6` and `l2vpn` live only here, as literal pattern words with a fixed
// replacement: a `| limit family` value takes registered names only.
const (
	fixShowBgpHistory     = "show bgp | history"
	fixShowBgpRIBPeer     = "show bgp rib | limit peer <sel>"
	fixShowBgpFamilyUsage = "show bgp | limit family <afi/safi>"
	fixShowBgpFamilyFam   = "show bgp | limit family <fam>"
	fixShowBgpFamilyPair  = "show bgp | limit family <afi>/<safi>"
	fixShowBgpSummary     = "show bgp | summary"
	fixShowBgpAdjRIBIn    = "show bgp rib | adj-rib-in"
	fixShowBgpIPv4        = "show bgp | limit family ipv4/unicast"
	fixShowBgpIPv6        = "show bgp | limit family ipv6/unicast"
	fixShowBgpL2VPN       = "show bgp | limit family l2vpn/evpn"
)

// registerShowBgpRetiredSpellings declares the spellings `show bgp` no longer
// accepts, each with the why and the fix the dispatcher answers. A typed
// placeholder (`<fam>`, `<afi> <safi>`) matches a word only when the
// `| limit family` key's address-family kind accepts the value its fix gives
// the key, so a short form or a typo never fills a fix; `*` matches any one
// word and is never copied. A lone `summary`, `history` or `peers` is a view of
// `show bgp` and runs, so none is declared.
func registerShowBgpRetiredSpellings() {
	command.RegisterRetiredSpellings([]string{cmdBgp},
		command.RetiredSpelling{Pattern: "peer", Why: whyRetiredPeer, Replacement: cmdBgp},
		command.RetiredSpelling{Pattern: "peer *", Why: whyRetiredPeer, Replacement: cmdBgp},
		command.RetiredSpelling{Pattern: "peer * *", Why: whyRetiredPeer, Replacement: cmdBgp},
		command.RetiredSpelling{Pattern: "peer history", Why: whyRetiredPeerHistory, Replacement: fixShowBgpHistory},
		command.RetiredSpelling{Pattern: "peer * history", Why: whyRetiredPeerHistory, Replacement: fixShowBgpHistory},
		command.RetiredSpelling{Pattern: "peer rib", Why: whyRetiredPeerRIB, Replacement: fixShowBgpRIBPeer},
		command.RetiredSpelling{Pattern: "peer * rib", Why: whyRetiredPeerRIB, Replacement: fixShowBgpRIBPeer},
		command.RetiredSpelling{Pattern: "health", Why: whyRetiredHealth, Replacement: "show bgp | status"},
		command.RetiredSpelling{Pattern: "family", Why: whyRetiredFamily, Replacement: fixShowBgpFamilyUsage},
		command.RetiredSpelling{Pattern: "family *", Why: whyRetiredFamily, Replacement: fixShowBgpFamilyUsage},
		command.RetiredSpelling{Pattern: "family * *", Why: whyRetiredFamily, Replacement: fixShowBgpFamilyUsage},
		command.RetiredSpelling{Pattern: "family ipv4", Why: whyRetiredFamily, Replacement: fixShowBgpIPv4},
		command.RetiredSpelling{Pattern: "family ipv6", Why: whyRetiredFamily, Replacement: fixShowBgpIPv6},
		command.RetiredSpelling{Pattern: "family l2vpn", Why: whyRetiredFamily, Replacement: fixShowBgpL2VPN},
		command.RetiredSpelling{Pattern: "family <fam>", Why: whyRetiredFamily, Replacement: fixShowBgpFamilyFam},
		command.RetiredSpelling{Pattern: "family <afi> <safi>", Why: whyRetiredFamily, Replacement: fixShowBgpFamilyPair},
		command.RetiredSpelling{Pattern: "summary ipv4", Why: whyRetiredSummary, Replacement: fixShowBgpIPv4 + " | summary"},
		command.RetiredSpelling{Pattern: "summary ipv6", Why: whyRetiredSummary, Replacement: fixShowBgpIPv6 + " | summary"},
		command.RetiredSpelling{Pattern: "summary l2vpn", Why: whyRetiredSummary, Replacement: fixShowBgpL2VPN + " | summary"},
		command.RetiredSpelling{Pattern: "summary <fam>", Why: whyRetiredSummary, Replacement: fixShowBgpFamilyFam + " | summary"},
		command.RetiredSpelling{Pattern: "summary <afi> <safi>", Why: whyRetiredSummary, Replacement: fixShowBgpFamilyPair + " | summary"},
		command.RetiredSpelling{Pattern: "summary *", Why: whyRetiredSummary, Replacement: fixShowBgpSummary},
		command.RetiredSpelling{Pattern: "summary * *", Why: whyRetiredSummary, Replacement: fixShowBgpSummary},
		command.RetiredSpelling{Pattern: "adj-rib-in", Why: whyRetiredAdjRIBIn, Replacement: fixShowBgpAdjRIBIn},
		command.RetiredSpelling{Pattern: "adj-rib-in *", Why: whyRetiredAdjRIBIn, Replacement: fixShowBgpAdjRIBIn},
		command.RetiredSpelling{Pattern: "adj-rib-in status", Why: whyRetiredAdjStatus, Replacement: fixShowBgpAdjRIBIn + " | status"},
		command.RetiredSpelling{Pattern: "adj-rib-in pre-policy", Why: whyRetiredPrePolicy, Replacement: "show bgp rib | pre-policy"},
		command.RetiredSpelling{Pattern: "ipv4", Why: whyRetiredFamily, Replacement: fixShowBgpIPv4},
		command.RetiredSpelling{Pattern: "ipv6", Why: whyRetiredFamily, Replacement: fixShowBgpIPv6},
		command.RetiredSpelling{Pattern: "l2vpn", Why: whyRetiredFamily, Replacement: fixShowBgpL2VPN},
		command.RetiredSpelling{Pattern: "<fam>", Why: whyRetiredFamily, Replacement: fixShowBgpFamilyFam},
		command.RetiredSpelling{Pattern: "<afi> <safi>", Why: whyRetiredFamily, Replacement: fixShowBgpFamilyPair},
	)
}
