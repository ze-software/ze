// Design: docs/features/interfaces.md -- registration of the WireGuard allowed-ips readback
// Related: iface_wireguard_peer_ips_fixture.go -- the readback and its judge

package fixture

func init() {
	Register("iface/wireguard-peer-ips", wireguardPeerIPs)
}
