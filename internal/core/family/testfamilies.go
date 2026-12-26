// Design: docs/architecture/wire/nlri.md -- test helper for family registration

package family

import "log/slog"

// RegisterTestFamilies registers all standard families for use in tests.
// Call from TestMain in packages that need Family.String() or LookupFamily().
// Safe to call multiple times (re-registration with same values is a no-op).
func RegisterTestFamilies() {
	families := []FamilyRegistration{
		{AFI: AFIIPv4, SAFI: SAFIUnicast, AFIName: afiNameIPv4, SAFIName: "unicast", SupportsNetworkInstance: true},
		{AFI: AFIIPv6, SAFI: SAFIUnicast, AFIName: afiNameIPv6, SAFIName: "unicast", SupportsNetworkInstance: true},
		{AFI: AFIIPv4, SAFI: SAFIMulticast, AFIName: afiNameIPv4, SAFIName: "multicast"},
		{AFI: AFIIPv6, SAFI: SAFIMulticast, AFIName: afiNameIPv6, SAFIName: "multicast"},
		{AFI: AFIIPv4, SAFI: SAFIMPLSLabel, AFIName: afiNameIPv4, SAFIName: "mpls-label"},
		{AFI: AFIIPv6, SAFI: SAFIMPLSLabel, AFIName: afiNameIPv6, SAFIName: "mpls-label"},
		{AFI: AFIIPv4, SAFI: SAFIVPN, AFIName: afiNameIPv4, SAFIName: "mpls-vpn"},
		{AFI: AFIIPv6, SAFI: SAFIVPN, AFIName: afiNameIPv6, SAFIName: "mpls-vpn"},
		{AFI: AFIL2VPN, SAFI: SAFIEVPN, AFIName: afiNameL2VPN, SAFIName: "evpn"},
		{AFI: AFIIPv4, SAFI: SAFIFlowSpec, AFIName: afiNameIPv4, SAFIName: "flow"},
		{AFI: AFIIPv6, SAFI: SAFIFlowSpec, AFIName: afiNameIPv6, SAFIName: "flow"},
		{AFI: AFIIPv4, SAFI: SAFIFlowSpecVPN, AFIName: afiNameIPv4, SAFIName: "flow-vpn"},
		{AFI: AFIIPv6, SAFI: SAFIFlowSpecVPN, AFIName: afiNameIPv6, SAFIName: "flow-vpn"},
		{AFI: AFIIPv4, SAFI: SAFIMVPN, AFIName: afiNameIPv4, SAFIName: "mvpn"},
		{AFI: AFIIPv6, SAFI: SAFIMVPN, AFIName: afiNameIPv6, SAFIName: "mvpn"},
		{AFI: AFIL2VPN, SAFI: SAFIVPLS, AFIName: afiNameL2VPN, SAFIName: "vpls"},
		{AFI: AFIIPv4, SAFI: SAFIRTC, AFIName: afiNameIPv4, SAFIName: "rtc"},
		{AFI: AFIIPv4, SAFI: SAFIMUP, AFIName: afiNameIPv4, SAFIName: "mup"},
		{AFI: AFIIPv6, SAFI: SAFIMUP, AFIName: afiNameIPv6, SAFIName: "mup"},
		{AFI: AFIBGPLS, SAFI: SAFIBGPLinkState, AFIName: afiNameBGPLS, SAFIName: "bgp-ls"},
		{AFI: AFIBGPLS, SAFI: SAFIBGPLinkStateVPN, AFIName: afiNameBGPLS, SAFIName: "bgp-ls-vpn"},
	}
	if _, err := RegisterFamilyBatch(families); err != nil {
		slog.Error("RegisterTestFamilies failed", "error", err)
	}
}
