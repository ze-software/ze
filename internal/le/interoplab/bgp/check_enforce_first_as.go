// Design: docs/architecture/testing/interop.md -- the leftmost-AS check behind a transparent route server.
// Related: checkers.go -- scenarioOperations carries both scenarios.
package bgp

import "time"

// The two scenarios share one topology: BIRD (AS 65003) originates both
// prefixes to FRR (AS 65002), a transparent route server with Ze (AS 65001)
// as its other client. They differ only in Ze's session enforce-first-as leaf.
const (
	scenarioEnforceFirstASFRR         = "bgp-enforce-first-as-frr"
	scenarioEnforceFirstASDisabledFRR = "bgp-enforce-first-as-disabled-frr"

	// enforceFirstASRelayedPrefix reaches Ze with AS_PATH [65003]: its
	// leftmost AS is the originating client, not the route server Ze peers with.
	enforceFirstASRelayedPrefix = "10.57.0.0/24"
	// enforceFirstASControlPrefix reaches Ze with AS_PATH [65002 65003]: FRR's
	// outbound route-map writes the route server's AS in front, so the route
	// passes the check on every setting.
	enforceFirstASControlPrefix = "10.57.1.0/24"
	// enforceFirstASBIRDProtocol is BIRD's session to the route server.
	enforceFirstASBIRDProtocol = "frr_rs"
	// enforceFirstASVerdict is the description Ze's receive validator logs
	// for a route the check withdrew (session_validation_receive.go).
	enforceFirstASVerdict = "AS_PATH first AS does not match the neighbor AS"
	// enforceFirstASRelayedPath is the received route's AS_PATH as Ze's RIB
	// renders it: exactly [65003], so a route server that prepended its own
	// AS cannot satisfy it.
	enforceFirstASRelayedPath = `"as-path":{"optional":false,"partial":false,"transitive":true,"value":[65003]}`
	// enforceFirstASControlPath is the control's AS_PATH, [65002 65003].
	enforceFirstASControlPath = `"as-path":{"optional":false,"partial":false,"transitive":true,"value":[65002,65003]}`
)

// enforceFirstASReceivedCommand asks Ze's RIB for one received prefix.
func enforceFirstASReceivedCommand(prefix string) []string {
	return zeCommand("show bgp rib | received | limit exact " + prefix + " | json compact")
}

// enforceFirstASRelayOperations returns the steps both scenarios share: the
// route server holds both of BIRD's prefixes and has sent both to Ze, and Ze's
// OPEN carried no Role capability. FRR 10.7.1 records a received Role in
// bgp_capability_role (bgpd/bgp_open.c) and starts every peer at
// ROLE_UNDEFINED (peer_new, bgpd/bgpd.c), which bgp_get_name_by_role prints as
// "undefined". A Role rs-client from Ze would turn the check off whatever the
// leaf says (Session.firstASPeer), and the default polarity would prove nothing.
//
// The advertised-routes read is what makes an absence at Ze mean something:
// FRR sent the relayed prefix to Ze, so Ze not holding it is Ze's verdict.
func enforceFirstASRelayOperations() []operation {
	return []operation{
		{kind: opBIRDSession, argument: enforceFirstASBIRDProtocol, timeout: 60 * time.Second},
		{kind: opFRRSession, argument: zeLabAddress},
		{kind: opWaitJSONFields, peer: peerFRR, command: []string{cmdVtysh, "-c", frrShowZeNeighborJSON}, fields: map[string]string{frrSessionStateKey: stateEstablished, frrRemoteRoleKey: frrRoleUndefined}, timeout: 60 * time.Second},
		{kind: opFRRRoute, argument: enforceFirstASRelayedPrefix, timeout: 60 * time.Second},
		{kind: opFRRRoute, argument: enforceFirstASControlPrefix, timeout: 60 * time.Second},
		{kind: opWaitContains, peer: peerFRR, command: []string{cmdVtysh, "-c", rfc8212FRRAdvertised}, contains: []string{enforceFirstASRelayedPrefix, enforceFirstASControlPrefix}, timeout: 60 * time.Second},
	}
}

// enforceFirstASDefaultOperations judges the default (enforce-first-as
// true). RFC 4271 Section 6.3 lets an eBGP speaker check that the leftmost AS
// is the peer's, and RFC 7606 Section 7.2 makes a failing route
// treat-as-withdraw. The verdict log proves Ze judged the relayed UPDATE, the
// control proves the session delivers BIRD's routes, and only then is the
// relayed prefix's absence read, with the control as its proof. The session
// stays up, because treat-as-withdraw resets nothing.
func enforceFirstASDefaultOperations() []operation {
	return append(enforceFirstASRelayOperations(),
		operation{kind: opWaitLogContains, peer: "ze", contains: []string{enforceFirstASVerdict}, timeout: 60 * time.Second},
		operation{kind: opWaitContains, peer: "ze", command: enforceFirstASReceivedCommand(enforceFirstASControlPrefix), contains: []string{`"prefix":"` + enforceFirstASControlPrefix + `"`, enforceFirstASControlPath}, timeout: 60 * time.Second},
		operation{kind: opRequireAbsent, peer: "ze", command: zeCommand("show bgp rib | received"), absent: []string{enforceFirstASRelayedPrefix}, proof: []string{enforceFirstASControlPrefix}},
		operation{kind: opFRRSession, argument: zeLabAddress},
	)
}

// enforceFirstASDisabledOperations judges enforce-first-as false. RFC 7947
// Section 2.2.2.2: "the BGP implementation MUST allow this check to be
// disabled and SHOULD allow the check to be disabled on a per-peer basis."
// Ze must hold the relayed prefix with AS_PATH exactly [65003], the path a
// non-prepending route server delivers.
func enforceFirstASDisabledOperations() []operation {
	return append(enforceFirstASRelayOperations(),
		operation{kind: opWaitContains, peer: "ze", command: enforceFirstASReceivedCommand(enforceFirstASRelayedPrefix), contains: []string{`"prefix":"` + enforceFirstASRelayedPrefix + `"`, enforceFirstASRelayedPath}, timeout: 60 * time.Second},
		operation{kind: opWaitContains, peer: "ze", command: enforceFirstASReceivedCommand(enforceFirstASControlPrefix), contains: []string{`"prefix":"` + enforceFirstASControlPrefix + `"`, enforceFirstASControlPath}, timeout: 60 * time.Second},
		operation{kind: opFRRSession, argument: zeLabAddress},
	)
}
