//go:build linux

// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- the source guard of a tunnel address
// Related: source_guard_integration_linux_test.go -- the guard itself, guardTestTopology, wanSend

package engine

import (
	"log/slog"
	"net"
	"net/netip"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/test/userns"
)

// VALIDATES: spec-vrf-3-linux-instances AC-3 -- the rule of the IPsec source guard stays at
// 30000 when the first network instance comes and when the last one goes. All the time no
// packet from the tunnel address leaves by the WAN, and the guard takes its rule out
// afterwards.
// Method: the test writes the IPv6 rules of an instance in the order of the interface
// component, and sends after each write. The guard publishes no nft table here, so the rule
// alone answers. The send before the guard, which does leave, is the control.
// PREVENTS: tunnel traffic that leaves in the clear while an instance comes or goes.
//
// MUTATION: leave the Add of the rule out of the guard's install, and the first send leaves
// by the WAN. Leave the delete out of prune, and the rule is there at the end.
func TestTunnelSourceGuardStaysWithoutTheLastInstance(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	xfrmiIndex := guardTestTopology(t)
	tunnel, log := net.ParseIP(guardTestTunnel), slog.Default()
	if sent, err := wanSend(t, tunnel, guardTestUncovered); sent == 0 {
		t.Fatalf("a packet from the tunnel address did not leave the WAN with no guard (err %v); the test cannot see the guard", err)
	}
	guard := newSourceGuards(guardOnly{})
	if guarded := guard.install(map[string]sourceGuardSpec{guardTestXFRMI: {
		iface: guardTestXFRMI, device: guardTestXFRMI, ifIndex: xfrmiIndex, ifID: guardTestIfID,
		sources: []netip.Addr{netip.MustParseAddr(guardTestTunnel)},
	}}, log); !guarded[netip.MustParseAddr(guardTestTunnel)] {
		t.Fatalf("the guard did not take %s", guardTestTunnel)
	}
	t.Cleanup(func() { guard.prune(nil, log) })

	rulesOfGuard := func() int {
		t.Helper()
		rules, err := netlink.RuleList(netlink.FAMILY_V6)
		if err != nil {
			t.Fatal(err)
		}
		held := 0
		for i := range rules {
			if rules[i].Priority == 30000 && rules[i].Src != nil && rules[i].Src.IP.Equal(tunnel) {
				held++
			}
		}
		return held
	}
	l3mdev := iprule.L3mdev{Family: unix.AF_INET6}
	atStart, behind := iprule.Local{Family: unix.AF_INET6}, iprule.Local{Family: unix.AF_INET6, WithInstance: true}
	for _, step := range []struct {
		when string
		do   func() error
	}{
		{"with no instance", func() error { return nil }},
		{"the first instance: the l3mdev rule comes", l3mdev.Add},
		{"the first instance: the local rule comes at 1001", behind.Add},
		{"the first instance: the local rule at 0 goes", atStart.Delete},
		{"the last instance: the local rule comes at 0", atStart.Add},
		{"the last instance: the local rule at 1001 goes", behind.Delete},
		{"the last instance: the l3mdev rule goes", l3mdev.Delete},
	} {
		if err := step.do(); err != nil {
			t.Fatalf("%s: %v", step.when, err)
		}
		if held := rulesOfGuard(); held != 1 {
			t.Errorf("%s: the guard has %d rules at 30000, want 1", step.when, held)
		}
		if sent, err := wanSend(t, tunnel, guardTestUncovered); sent != 0 {
			t.Errorf("%s: %d packets from the tunnel address left by the WAN (err %v)", step.when, sent, err)
		}
	}
	guard.prune(nil, log)
	if held := rulesOfGuard(); held != 0 {
		t.Errorf("the guard went, and %d of its rules are at 30000", held)
	}
}
