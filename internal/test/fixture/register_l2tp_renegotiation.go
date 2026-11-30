// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- the RADIUS
// session an LCP renegotiation of an established session must keep.
// Related: tunnel_fixture_l2tp_renegotiation.go -- the two LAC peers this registers.
// Related: tunnel_fixture_l2tp_radius.go -- tunnelRadiusAccounting, the
// RADIUS mock registered here under each test's name.

package fixture

func init() {
	// The mock is the radius-acct-wire one. It accepts the CHAP credential
	// the proxy call carries, puts the Session-Timeout its optional third
	// argument names in the Access-Accept, and writes radius-rx.log, which
	// both peers count.
	Register("l2tp/renegotiation-preserves-session/radius", tunnelRadiusAccounting)
	Register("l2tp/renegotiation-preserves-session", tunnelL2TPRenegotiationPreservesSession)
	Register("l2tp/renegotiation-reauth/radius", tunnelRadiusAccounting)
	Register("l2tp/renegotiation-reauth", tunnelL2TPRenegotiationReauth)
}
