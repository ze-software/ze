// Design: docs/architecture/address-group-owner.md -- registration of country (GeoIP) address-group functional fixtures.
// Related: netfilter_fixture_address_group_geoip.go -- the source/destination, interval-invert, and RIR refresh/restart/clear drivers.

package fixture

func init() {
	Register("firewall/geoip-source-destination", geoipSourceDestination)
	Register("firewall/geoip-invert", geoipInvert)
	Register("plugin/geoip-refresh", geoipRefresh)
}
