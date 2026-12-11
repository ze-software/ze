// Design: docs/exabgp/exabgp-migration.md -- ExaBGP 6.0 receive policy
// Related: migrate.go -- migrateSingleNeighbor calls applyReceivePolicy
// RFC: standards/rfc/short/rfc9774.md
// RFC: standards/rfc/short/rfc9012.md
// RFC: standards/rfc/short/rfc4271.md
// RFC: standards/rfc/short/rfc7947.md

package migration

import (
	"fmt"

	"github.com/ze-software/ze/internal/component/config"
)

// The ExaBGP receive-policy values, each spelled once. exabgp.yang declares the
// same words as the enumerations of the neighbor leaves `as-set` and
// `tunnel-encapsulation`, and TestReceivePolicyValuesMatchTheExaBGPModel holds
// the two in agreement: the parser refuses a word the model does not declare,
// so a constant spelled differently would never match.
const (
	exabgpASSetWithdraw     = "withdraw"
	exabgpASSetAccept       = "accept"
	exabgpTunnelEncapAuto   = "auto"
	exabgpTunnelEncapFilter = "filter"
	exabgpTunnelEncapAccept = "accept"
)

// zeASSetAccept is the ze peer leaf value `session { as-set accept; }` the
// migration writes. ze-bgp-conf.yang declares it, and
// TestMigrateASSetAcceptKeepsTheSet parses the migrated config against that
// model.
const zeASSetAccept = "accept"

// enforceFirstASLeaf is the neighbor leaf of ExaBGP 6.0 and the session leaf of
// ze that carry the same per-peer first-AS switch, spelled alike in both.
const enforceFirstASLeaf = "enforce-first-as"

// applyReceivePolicy judges the three receive-policy leaves ExaBGP 6.0 added to
// a neighbor (f9bfb853b, configuration/grammar/tree/neighbor.py) and writes
// what each needs on the migrated ze peer:
//
//	as-set               withdraw | accept         (RFC 9774)
//	tunnel-encapsulation auto | filter | accept    (RFC 9012 Section 11)
//	enforce-first-as     true | false              (RFC 4271 Section 6.3)
//
// A value is accepted where ze gives the received routes the same treatment,
// with ze's own leaf when one is needed. Any other value stops the migration:
// a peer that withdraws routes ExaBGP kept, or passes on an attribute ExaBGP
// dropped, is not a migration.
func applyReceivePolicy(neighbor, peer *config.Tree, ledger *consumptionLedger) error {
	if err := applyASSetPolicy(neighbor, peer, ledger); err != nil {
		return err
	}
	if err := applyFirstASPolicy(neighbor, peer, ledger); err != nil {
		return err
	}
	return checkTunnelEncapsulationPolicy(neighbor, ledger)
}

// applyFirstASPolicy writes nothing for `enforce-first-as true`, ExaBGP 6.0's
// default, because ze runs the same check by default: on an EBGP session a
// route whose AS_PATH does not start with an AS_SEQUENCE naming the peer AS is
// treat-as-withdraw in both (ExaBGP bgp/message/update/collection.py,
// UpdateCollection._not_first_as_of_peer; ze session { enforce-first-as }).
//
// `enforce-first-as false` turns ExaBGP's check off for that neighbor and
// becomes the ze peer leaf `session { enforce-first-as false; }`. RFC 4271
// Section 6.3 makes the check a MAY ("If the UPDATE message is received from
// an external peer, the local system MAY check whether the leftmost (with
// respect to the position of octets in the protocol message) AS in the AS_PATH
// attribute is equal to the autonomous system number of the peer that sent
// the message."), and RFC 7947 Section 2.2.2.2: "the BGP implementation MUST
// allow this check to be disabled and SHOULD allow the check to be disabled on
// a per-peer basis." The migrated peer then keeps the routes its ExaBGP
// neighbor kept.
//
// exabgp.yang types the leaf boolean, and the parser stores only "true" or
// "false"; any other value is refused rather than read as either.
func applyFirstASPolicy(neighbor, peer *config.Tree, ledger *consumptionLedger) error {
	value, ok := neighbor.Get(enforceFirstASLeaf)
	// refuse-by-default: guards applyReceivePolicy -- no line is ExaBGP's true, ze's default, so no leaf is written
	if !ok {
		return nil
	}
	if value == configTrue {
		ledger.markValue(neighbor, enforceFirstASLeaf)
		return nil
	}
	if value == configFalse {
		ledger.markValue(neighbor, enforceFirstASLeaf)
		peerSession(peer).Set(enforceFirstASLeaf, configFalse)
		return nil
	}
	return fmt.Errorf("enforce-first-as %s: this neighbor cannot be migrated\n"+
		"why: ExaBGP knows true and false\n"+
		"fix: use enforce-first-as true or enforce-first-as false", value)
}

// applyASSetPolicy writes nothing for `as-set withdraw`, ExaBGP's default,
// because it is ze's default too (message/rfc7606.go validateASPathAttr,
// message/rfc7607.go validateAS4PathAttr).
//
// `as-set accept` keeps such a route in ExaBGP (bgp/message/update/
// collection.py, UpdateCollection._withdrawn_in_context), and becomes the ze
// peer leaf `session { as-set accept; }`, the same operator leaf any ze
// config may set. RFC 9774 Section 3: "Unless explicitly configured by a
// network operator to do otherwise (e.g., during a transition phase), BGP
// speakers:" ... "MUST use the "treat-as-withdraw" error handling behavior per
// [RFC7606] upon reception of BGP UPDATE messages containing AS_SETs or
// AS_CONFED_SETs in the AS_PATH or AS4_PATH [RFC6793]." The ExaBGP line is that
// operator configuration.
func applyASSetPolicy(neighbor, peer *config.Tree, ledger *consumptionLedger) error {
	value, ok := neighbor.Get("as-set")
	// refuse-by-default: guards applyReceivePolicy -- no line is ExaBGP's withdraw, ze's default, so no leaf is written
	if !ok {
		return nil
	}
	if value == exabgpASSetWithdraw {
		ledger.markValue(neighbor, "as-set")
		return nil
	}
	if value == exabgpASSetAccept {
		ledger.markValue(neighbor, "as-set")
		peerSession(peer).Set("as-set", zeASSetAccept)
		return nil
	}
	return fmt.Errorf("as-set %s: this neighbor cannot be migrated\n"+
		"why: ExaBGP knows withdraw and accept\n"+
		"fix: use as-set withdraw or as-set accept", value)
}

// peerSession answers the peer's session container, creating it when the
// migration wrote none.
func peerSession(peer *config.Tree) *config.Tree {
	session := peer.GetContainer("session")
	if session == nil {
		session = config.NewTree()
		peer.SetContainer("session", session)
	}
	return session
}

// checkTunnelEncapsulationPolicy accepts `accept` and `auto`. Ze keeps a
// received Tunnel Encapsulation attribute on every session, which is what
// `accept` asks for, and what `auto` asks for inside the AS. On an external
// neighbor ExaBGP's `auto` drops it; ze does not yet, with the leaf or
// without it, which is ze's RFC 9012 Section 11 gap (standards/rfc/short/rfc9012.md,
// RFC9012-11-5), not a property of the migrated line.
//
// `filter` drops the attribute from that neighbor on every session type, and
// ze has no attribute 23 filter to write, so it is refused.
func checkTunnelEncapsulationPolicy(neighbor *config.Tree, ledger *consumptionLedger) error {
	value, ok := neighbor.Get("tunnel-encapsulation")
	// refuse-by-default: guards applyReceivePolicy -- no line is ExaBGP's auto, which needs no ze leaf (see above)
	if !ok {
		return nil
	}
	if value == exabgpTunnelEncapAccept {
		ledger.markValue(neighbor, "tunnel-encapsulation")
		return nil
	}
	if value == exabgpTunnelEncapAuto {
		ledger.markValue(neighbor, "tunnel-encapsulation")
		return nil
	}
	if value == exabgpTunnelEncapFilter {
		return fmt.Errorf("tunnel-encapsulation filter: this neighbor cannot be migrated\n" +
			"why: ze cannot yet drop a received Tunnel Encapsulation attribute " +
			"(RFC 9012 Section 11) from one peer\n" +
			"fix: remove the tunnel-encapsulation line to migrate a peer that keeps the " +
			"attribute, as tunnel-encapsulation accept does")
	}
	return fmt.Errorf("tunnel-encapsulation %s: this neighbor cannot be migrated\n"+
		"why: ExaBGP knows auto, filter and accept\n"+
		"fix: use tunnel-encapsulation auto", value)
}
