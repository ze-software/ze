// Design: docs/architecture/iface/management.md -- which network instance a packet reaches, seen from the hosts
// Related: iface_packets_fixture.go -- the fixtures registered here

package fixture

func init() {
	Register("iface/packet-serve", packetServe)
	Register("iface/packet-send", packetSend)
	Register("iface/packet-stream", packetStream)
}
