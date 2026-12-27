// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- the mode and encapsulation of an installed Child SA
// Related: rfc3948_encap_port_integration_linux_test.go -- the same read-back, for the encapsulation ports
//
// VALIDATES: the part of RFC 3948 Section 3.1.2 that Ze decides, which is the mode and
// the ESP-in-UDP template of the inbound state. These tests read those two values and
// nothing else: no packet is sent, and no checksum is read.
// PREVENTS: a Child SA installed in another mode than the one it negotiated, which
// the kernel accepts with no error and which changes what happens to the checksum.
//
// Why the two values matter: Linux chooses what to do with the checksum of a
// decapsulated TCP or UDP header from them. esp_input_done2 (net/ipv4/esp4.c, Linux
// 7.3) reads, inside "if (x->encap)":
//
//	if (x->props.mode == XFRM_MODE_TRANSPORT)
//		skb->ip_summed = CHECKSUM_UNNECESSARY;
//
// So a transport-mode state with the template skips the check of TCP and UDP alike and
// writes no checksum field, and a tunnel-mode state leaves the inner checksum to be
// verified. RFC 3948 allows the skip for TCP and not for UDP (Linux limitation
// LL-XFRM-ESPINUDP-UDP-CHECKSUM, docs/architecture/linux-limitations.md).
//
// The packets are measured elsewhere: by TestEncapTransportLeavesInnerUDPChecksum in
// the dataplane package, and by the interop scenarios natt-transport-inner-checksum and
// natt-tunnel-inner-checksum.

//go:build linux

package engine

import (
	"testing"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/test/userns"
)

// innerChecksumInboundState installs the first Child SA of an IKE SA that detected a
// NAT, between the two host addresses, and answers its inbound state as the kernel
// holds it. Only the negotiated mode differs between the two callers. The caller MUST
// have entered its own user namespace.
//
// It skips the test on a host that cannot install any Child SA: a kernel without Ze's
// scope capability, or a user that may not open the TUN device the dual-form receiver
// needs. Both answers come from the checks InstallSA itself makes, before the install,
// so an install that fails after them fails the test.
func innerChecksumInboundState(t *testing.T, transportMode bool) *netlink.XfrmState {
	t.Helper()
	delNetns(t)
	if err := dataplane.Load("kernel"); err != nil {
		t.Fatalf("load the xfrm backend: %v", err)
	}
	t.Cleanup(func() {
		if err := dataplane.CloseBackend(); err != nil {
			t.Errorf("close the xfrm backend: %v", err)
		}
	})
	dp := dataplane.Get()
	if dp == nil {
		t.Fatal("the xfrm backend loaded but Get returned nil")
	}
	checker, ok := dp.(dataplane.SAStateScopeChecker)
	if !ok {
		t.Fatalf("the xfrm backend %T has no scope capability check", dp)
	}
	if err := checker.CheckSAStateScope(); err != nil {
		t.Skipf("the running kernel cannot hold a Child SA's selector scope: %v", err)
	}
	if err := dataplane.ESPFormTUNAvailable(); err != nil {
		t.Skipf("this user cannot open the TUN device a Child SA behind a NAT needs: %v", err)
	}

	sa := testSA()
	sa.IsInitiator = true
	sa.UseTransportMode = transportMode
	pair := tsPair{I: sel(t, "10.0.0.1/32"), R: sel(t, "10.0.0.2/32")}
	sa.NegotiatedPairs = []tsPair{pair}
	sa.NegotiatedTSi, sa.NegotiatedTSr = pair.I.Net, pair.R.Net
	sa.NATDetected = true
	sa.floatToNATTPort()
	encapPath(t, sa, encapTestPeerPort)
	child, err := createFirstChildSA(sa, testESPGroup(), "10.0.0.1", "10.0.0.2", 1, dp, slogutil.DiscardLogger())
	if err != nil {
		t.Fatalf("createFirstChildSA: %v", err)
	}
	t.Cleanup(child.Clear)

	states, err := netlink.XfrmStateList(netlink.FAMILY_V4)
	if err != nil {
		t.Fatalf("xfrm state list: %v", err)
	}
	for i := range states {
		if uint32(states[i].Spi) == child.InboundSPI {
			return &states[i]
		}
	}
	t.Fatalf("the kernel holds no state for the inbound SPI %#x", child.InboundSPI)
	return nil
}

// wantUDPTemplate fails the test when state carries no ESP-in-UDP template, the
// value without which the kernel never reaches the mode test.
func wantUDPTemplate(t *testing.T, state *netlink.XfrmState) {
	t.Helper()
	if state.Encap == nil {
		t.Fatal("the inbound state carries no encapsulation template")
	}
	if state.Encap.Type != netlink.XFRM_ENCAP_ESPINUDP {
		t.Fatalf("the inbound state's encapsulation is %v, want espinudp", state.Encap.Type)
	}
}

// RFC requirement: RFC3948-3.1.2-1 positive -- the kernel holds the inbound state of
// the first Child SA of an IKE SA that detected a NAT and negotiated transport mode in
// transport mode with an ESP-in-UDP template.
//
// RFC requirement: RFC3948-3.1.2-2 negative -- the kernel does not hold the inbound
// state of the first Child SA of an IKE SA that detected a NAT and negotiated transport
// mode in tunnel mode.
func TestRFC3948TransportChildInstallsTransportStateOverUDP(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	state := innerChecksumInboundState(t, true)
	if state.Mode != netlink.XFRM_MODE_TRANSPORT {
		t.Fatalf("the inbound state of a transport-mode Child SA is in mode %v, want transport", state.Mode)
	}
	wantUDPTemplate(t, state)
}

// RFC requirement: RFC3948-3.1.2-2 positive -- the kernel holds the inbound state of
// the first Child SA of an IKE SA that detected a NAT and negotiated no transport mode
// in tunnel mode with an ESP-in-UDP template.
//
// RFC requirement: RFC3948-3.1.2-1 negative -- the kernel does not hold the inbound
// state of the first Child SA of an IKE SA that detected a NAT and negotiated no
// transport mode in transport mode.
func TestRFC3948TunnelChildInstallsTunnelStateOverUDP(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	state := innerChecksumInboundState(t, false)
	if state.Mode != netlink.XFRM_MODE_TUNNEL {
		t.Fatalf("the inbound state of a tunnel-mode Child SA is in mode %v, want tunnel", state.Mode)
	}
	wantUDPTemplate(t, state)
}
