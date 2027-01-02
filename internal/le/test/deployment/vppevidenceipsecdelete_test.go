package testdeployment

import (
	"strings"
	"testing"
)

const (
	deleteTestWireGuardOut = "IP 192.0.2.1.51820 > 192.0.2.2.51820: UDP, length 128"
	deleteTestWireGuardIn  = "IP 192.0.2.2.51820 > 192.0.2.1.51820: UDP, length 128"
)

// deleteTestCapture is what the cable carries after a good deletion, memoryBurst packets of each
// kind, with the lines of other behind them.
func deleteTestCapture(other ...string) string {
	kinds := []string{guestTestControlOut, guestTestControlIn, guestTestLeak, deleteTestWireGuardOut, deleteTestWireGuardIn}
	return strings.Repeat(strings.Join(kinds, "\n")+"\n", memoryBurst) + strings.Join(other, "\n")
}

// VALIDATES: after the deletion the traffic of the tunnel is in the clear, no ESP leaves, and the
// control and WireGuard go on.
// PREVENTS: a pass for a VPP that sends nothing any more, and for the control ping counted as the
// traffic of the deleted tunnel.
func TestDeletedTunnelFault(t *testing.T) {
	for _, test := range []struct{ name, packets, want string }{
		{"good", deleteTestCapture(), ""},
		// The peer does not know of the deletion, and its packets prove nothing about VPP.
		{"the peer still sends ESP", deleteTestCapture(guestTestESPIn), ""},
		{"nothing", "", "0 packets outside the tunnel from VPP and 0 to VPP"},
		{"no control from VPP", strings.ReplaceAll(deleteTestCapture(), guestTestControlOut, "ARP, Request"), "0 packets outside the tunnel from VPP"},
		{"no control to VPP", strings.ReplaceAll(deleteTestCapture(), guestTestControlIn, "ARP, Reply"), "and 0 to VPP"},
		{"VPP still encrypts", deleteTestCapture(guestTestESPOut), "VPP sent 1 ESP packets"},
		{"the tunnel's traffic is dropped", strings.ReplaceAll(deleteTestCapture(), guestTestLeak, "ARP, Request"), "VPP sent 0 packets of the deleted tunnel"},
		{"no WireGuard", strings.ReplaceAll(deleteTestCapture(), deleteTestWireGuardOut, "ARP, Request"), "0 WireGuard packets from VPP"},
	} {
		t.Run(test.name, func(t *testing.T) {
			wire := parseDeletedTunnelWire(test.packets)
			wantFault(t, deletedTunnelFault(&wire), test.want)
		})
	}
}

// VALIDATES: the evidence counts the control apart from the packets of the protected networks.
// PREVENTS: a report in which a stop of all traffic looks like one of the tunnel alone.
func TestDeletedTunnelEvidence(t *testing.T) {
	wire := parseDeletedTunnelWire(deleteTestCapture(guestTestESPIn))
	for _, want := range []string{"control: 5 from VPP, 5 to VPP", "ESP: 0 from VPP, 1 to VPP", "cleartext: 5 from VPP, 0 to VPP"} {
		if got := wire.evidence(); !strings.Contains(got, want) {
			t.Errorf("the evidence has no %q:\n%s", want, got)
		}
	}
}

// VALIDATES: up to a second of lost control packets passes, and one packet more fails.
// PREVENTS: a stop of all traffic that hides in a long ping, and a ping that was too short to see it.
func TestControlPingFault(t *testing.T) {
	for _, test := range []struct{ name, output, want string }{
		{"none lost", "900 packets transmitted, 900 received, 0% packet loss", ""},
		{"a second lost", "900 packets transmitted, 890 received, 1.1% packet loss", ""},
		{"more than a second lost", "900 packets transmitted, 889 received, 1.2% packet loss", "11 of 900 packets got no answer"},
		{"no answer at all", "900 packets transmitted, 0 received, 100% packet loss", "stops traffic outside the tunnel"},
		{"ended early", "300 packets transmitted, 300 received, 0% packet loss", "sent 300 packets, want 900"},
		{"no summary", "", "summary line"},
	} {
		t.Run(test.name, func(t *testing.T) { wantFault(t, controlPingFault(test.output), test.want) })
	}
}

// VALIDATES: the commit deletes `vpn ipsec` and nothing else.
// PREVENTS: a stop of traffic that comes from a missing route or interface.
func TestConfigWithoutIPsecKeepsTheRest(t *testing.T) {
	m := &memoryTunnels{VPP: newVPP(t.TempDir())}
	vpn := vppIPsecTunnelGWVPNWith(vppIPsecTunnelGWPeer())
	with, without := m.gatewayConfig("LOGIN"), m.gatewayConfigBesideVPN("", "LOGIN")
	if strings.Count(with, vpn) != 1 {
		t.Fatalf("the usual configuration does not hold the block of IPsec once:\n%s", with)
	}
	if want := strings.Replace(with, vpn, "", 1); without != want {
		t.Errorf("the configuration without IPsec is\n%s\nwant\n%s", without, want)
	}
}
