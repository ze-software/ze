//go:build integration && linux

// Design: docs/features/interfaces.md -- WireGuard reconciliation.

package iface_test

import (
	"net/netip"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/test/userns"
)

// VALIDATES: the running interface plugin restores the configured /127 after
// Linux removes it during a WireGuard administrative down/up cycle. An address
// installed with a finite lifetime and absent from config stays gone.
// PREVENTS: issue #51, where a bounced link stays unnumbered until Ze restarts.
func TestIntegrationWireguardStaticIPv6AfterAdminBounce(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	startInterfaceConfig(t, `
interface {
    backend kernel;
    wireguard wgissue51 {
        private-key "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE=";
        unit 0 { ipv6 { address [ 2001:db8:253:3::/127 ]; } }
    }
}
`)
	link, err := netlink.LinkByName("wgissue51")
	if err != nil {
		t.Fatalf("find the configured WireGuard device: %v", err)
	}
	prefix := netip.MustParsePrefix("2001:db8:253:3::/127")
	awaitWireguardAddress(t, link, prefix)
	learned := netip.MustParsePrefix("2001:db8:253:4::1/64")
	addr, err := netlink.ParseAddr(learned.String())
	if err != nil {
		t.Fatalf("parse the address with a finite lifetime: %v", err)
	}
	addr.ValidLft, addr.PreferedLft = 600, 300
	if err := netlink.AddrAdd(link, addr); err != nil {
		t.Fatalf("add the address with a finite lifetime: %v", err)
	}
	awaitWireguardAddress(t, link, learned)
	if err := netlink.LinkSetDown(link); err != nil {
		t.Fatalf("take WireGuard down: %v", err)
	}
	if _, present := wireguardAddressFlags(t, link, prefix); present {
		t.Fatalf("Linux retained %s while WireGuard was down, so the test did not exercise restoration", prefix)
	}
	if err := netlink.LinkSetUp(link); err != nil {
		t.Fatalf("bring WireGuard up again: %v", err)
	}
	awaitWireguardAddress(t, link, prefix)
	if _, present := wireguardAddressFlags(t, link, learned); present {
		t.Fatalf("Ze restored %s, which the configuration does not own", learned)
	}
}

func awaitWireguardAddress(t *testing.T, link netlink.Link, prefix netip.Prefix) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		flags, present := wireguardAddressFlags(t, link, prefix)
		if present {
			if flags&unix.IFA_F_DADFAILED != 0 {
				t.Fatalf("duplicate address detection failed for %s", prefix)
			}
			if flags&unix.IFA_F_TENTATIVE == 0 {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("WireGuard did not hold usable address %s within 5 seconds", prefix)
}

func wireguardAddressFlags(t *testing.T, link netlink.Link, prefix netip.Prefix) (flags int, present bool) {
	t.Helper()
	addrs, err := netlink.AddrList(link, netlink.FAMILY_V6)
	if err != nil {
		t.Fatalf("list WireGuard IPv6 addresses: %v", err)
	}
	for _, addr := range addrs {
		if addr.IPNet.String() == prefix.String() {
			return addr.Flags, true
		}
	}
	return 0, false
}
