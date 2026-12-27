// Design: docs/architecture/testing/ci-format.md -- compiled fixtures a .ci drives through `le test fixture`.
// Related: tunnel_fixture_ipsec_ike_esn_offer.go -- the relay implementation
package fixture

func init() {
	Register("ipsec/ike-esn-offer", tunnelIPsecIKEESNOffer)
}
