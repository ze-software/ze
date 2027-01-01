//go:build integration && linux

// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- The holds: the traffic of a tunnel that is down
// Related: tunnel_hold.go -- installHolds and pruneHolds, the producers of the holds
// Related: tunnel_hold_carry_integration_linux_test.go -- the packets that another tunnel or a bypass takes past a hold
// Related: unmatched_xfrm_interface.go -- xfrmInterfaceExemptions, the producer of the exemption
// Related: rfc4301_transit_delivery_integration_linux_test.go -- transitDeliveryPacket and transitDeliveryArrived, the packet and its arrival
// Related: rfc4301_forward_icmp_integration_linux_test.go -- icmpForwardHostCapture and icmpForwardChild, the lab and the tunnel that brings the packet

package engine

import (
	"testing"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// holdStatOutBlock is the kernel counter a hold raises for the packet it drops.
const holdStatOutBlock = "XfrmOutPolBlock"

// holdLabConfig is a configuration with one tunnel that is not up, from local to remote.
func holdLabConfig(t *testing.T, local, remote string, priority uint32) *ipsec.IPsecConfig {
	t.Helper()
	return &ipsec.IPsecConfig{Peers: map[string]ipsec.SiteToSitePeer{"down": holdPeer(t, "down", "127.0.0.9", local, remote, priority)}}
}

// TestHoldStopsWhatAnotherTunnelDelivers proves, with packets on a real kernel, that what one
// tunnel brings for the network of another tunnel that is down is dropped, and that the
// same packet passes when no tunnel names it.
//
// The tunnel that is up brings 10.1.0.5 to 10.2.0.2, and its delivery entry is 10.1.0.0/24 to
// 10.2.0.0/24, port 5000. The tunnel that is down names the packet with a wider selector,
// with a narrower one, and with a policy-priority before and behind the other.
//
// Method: the netns lab with the protected host 10.2.0.2 behind Ze and a Child SA of the
// production creator. The peer sends the packet inside ESP. The host's ingress is read, and
// for a drop the kernel's own counter of OUT discards has to rise. It can rise by more,
// because the catch-all of the lab drops the neighbor discovery of the links too.
//
// MUTATION: dataplane.PriorityTunnelHold at PriorityUnmatched - 1 puts the holds behind the
// delivery entry, and each "names the packet" row sees the packet arrive.
//
//ze:guest-root
func TestHoldStopsWhatAnotherTunnelDelivers(t *testing.T) {
	lab := newEspPolLab(t)
	capture := icmpForwardHostCapture(t, lab)
	espPolSPD(t)
	sender := newEspPolSender(t, lab, icmpForwardChild(t, 0, true))
	lab.enter(t, lab.ze)
	state := &ikeEngineState{log: slogutil.DiscardLogger()}
	id := uint16(0x7c00)
	for _, tc := range []struct {
		name          string
		local, remote string
		priority      uint32
		dropped       bool
	}{
		{"a tunnel that names another network", "10.0.0.0/8", "10.3.0.0/16", 2000, false},
		{"a wider tunnel names the packet", "0.0.0.0/0", "10.0.0.0/8", 2000, true},
		{"a narrower tunnel names the packet", "10.1.0.0/28", "10.2.0.0/30", 2000, true},
		{"a tunnel of a later priority names the packet", "10.1.0.0/16", "10.2.0.0/16", 3000, true},
		{"a tunnel of an earlier priority names the packet", "10.1.0.0/16", "10.2.0.0/16", 1000, true},
		{"no tunnel names the packet", "", "", 2000, false},
	} {
		cfg := holdLabConfig(t, tc.local, tc.remote, tc.priority)
		if _, refused := state.installHolds(dataplane.Get(), cfg); len(refused) > 0 {
			t.Fatalf("%s: the kernel refuses a hold: %v", tc.name, refused)
		}
		id++
		before := sadSelStat(t, holdStatOutBlock)
		sender.sendEncap(t, transitDeliveryPacket(id))
		arrived := transitDeliveryArrived(t, capture, id)
		blocked := sadSelStat(t, holdStatOutBlock) - before
		if arrived == tc.dropped {
			t.Errorf("%s: the packet arrived: %v, want %v (%s rose by %d)", tc.name, arrived, !tc.dropped, holdStatOutBlock, blocked)
		}
		if tc.dropped && blocked < 1 {
			t.Errorf("%s: %s did not rise: something else dropped the packet", tc.name, holdStatOutBlock)
		}
		state.pruneHolds(dataplane.Get(), nil)
	}
}

// TestHoldLetsARoutedTunnelTakeOver proves, with packets on a real kernel, that the exemption
// of an XFRM interface passes a packet that a hold names when the packet leaves by that
// device, and only then.
//
// Method: the lab of TestHoldStopsWhatAnotherTunnelDelivers with a hold that names the
// packet. The exemption is built by its producer for the loopback, where the packet does not
// go, and then for the device it does leave by. That device stands for the XFRM interface:
// the kernel compares the index and not the kind. What the interface does with a packet is
// proved by the scenario vti-unmatched-discard-interface-spd.
//
// MUTATION: dataplane.PriorityUnmatchedXFRMInterface at PriorityUnmatched - 1, its earlier
// rank, puts the exemption behind the hold, and the last packet does not arrive.
//
//ze:guest-root
func TestHoldLetsARoutedTunnelTakeOver(t *testing.T) {
	lab := newEspPolLab(t)
	capture := icmpForwardHostCapture(t, lab)
	espPolSPD(t)
	sender := newEspPolSender(t, lab, icmpForwardChild(t, 0, true))
	lab.enter(t, lab.ze)
	state := &ikeEngineState{log: slogutil.DiscardLogger()}
	if _, refused := state.installHolds(dataplane.Get(), holdLabConfig(t, "10.1.0.0/16", "10.2.0.0/16", 2000)); len(refused) > 0 {
		t.Fatalf("the kernel refuses a hold: %v", refused)
	}
	t.Cleanup(func() { state.pruneHolds(dataplane.Get(), nil) })
	id := uint16(0x7d00)
	for _, tc := range []struct {
		link    string
		arrives bool
	}{{"lo", false}, {icmpForwardRouterLink, true}} {
		exemptions := xfrmInterfaceExemptions(xfrmInterfaceFacts{ifIndex: espPolLink(t, tc.link).Attrs().Index}, false)
		for i := range exemptions {
			if err := dataplane.Get().InstallPolicy(exemptions[i]); err != nil {
				t.Fatalf("install the exemption of %s: %v", tc.link, err)
			}
			t.Cleanup(func() {
				if err := dataplane.Get().RemovePolicyParams(exemptions[i]); err != nil {
					t.Errorf("remove the exemption of %s: %v", tc.link, err)
				}
			})
		}
		id++
		sender.sendEncap(t, transitDeliveryPacket(id))
		if arrived := transitDeliveryArrived(t, capture, id); arrived != tc.arrives {
			t.Errorf("with the exemption of %s the packet arrived: %v, want %v", tc.link, arrived, tc.arrives)
		}
	}
}
