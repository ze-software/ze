// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- WireGuard source-access kernel proof
// Related: table.go -- buildTables builds ze_wireguard_source_access

//go:build linux && integration

package wireguard

import (
	"bytes"
	"net"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.zx2c4.com/wireguard/wgctrl"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/ze-software/ze/internal/component/firewall"
	_ "github.com/ze-software/ze/internal/plugins/firewall/nft" // Registers the real kernel nftables backend.
	"github.com/ze-software/ze/internal/test/userns"
)

func wireguardModuleAvailable() bool {
	_, err := os.Stat("/sys/module/wireguard")
	return err == nil
}

// VALIDATES: AC-27 -- in a real Linux network namespace with a WireGuard device
// and the kernel nftables backend:
//   - a peer at 192.0.2.10 completes a WireGuard handshake and passes tunnel
//     traffic through the allow-from rule;
//   - a peer at 192.0.2.66 that was ALREADY exchanging packets before the list
//     was applied (tracked flow) is dropped immediately and increments the
//     deny term counter;
//   - an unallowed host at 203.0.113.5 is dropped and increments the default
//     drop term counter;
//   - withdrawing the WireGuard lists removes ze_wireguard_source_access from
//     the kernel.
//
// PREVENTS: broken nftables lowering, missing counters, or connection-state
// rules allowing a denied WireGuard peer to keep sending over a tracked flow.
func TestWireguardSourceAccessDropsInKernel(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	if !wireguardModuleAvailable() {
		t.Skip("requires wireguard kernel module")
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	serverNS, err := netns.Get()
	if err != nil {
		t.Fatalf("get server netns: %v", err)
	}
	defer func() { _ = serverNS.Close() }()

	bringUpLoopback(t)

	const wgListenPort = 51820

	serverKey, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("generate server key: %v", err)
	}
	allowKey, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("generate allow peer key: %v", err)
	}
	denyKey, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("generate deny peer key: %v", err)
	}

	// Create three peer namespaces linked to serverNS via point-to-point veth pairs.
	allowNS := createPeerNetNS(t, serverNS, "va-srv", "va-cli", "192.0.2.1/32", "192.0.2.10/32")
	denyNS := createPeerNetNS(t, serverNS, "vd-srv", "vd-cli", "192.0.2.1/32", "192.0.2.66/32")
	otherNS := createPeerNetNS(t, serverNS, "vo-srv", "vo-cli", "192.0.2.1/32", "203.0.113.5/32")

	// Set up wg0 in serverNS with both allow and deny peers configured.
	createWireguardLink(t, "wg0", "10.99.0.1/24")
	configureWireguard(t, "wg0", wgtypes.Config{
		PrivateKey:   &serverKey,
		ListenPort:   new(wgListenPort),
		ReplacePeers: true,
		Peers: []wgtypes.PeerConfig{
			{
				PublicKey:         allowKey.PublicKey(),
				ReplaceAllowedIPs: true,
				AllowedIPs:        []net.IPNet{mustCIDR(t, "10.99.0.2/32")},
			},
			{
				PublicKey:         denyKey.PublicKey(),
				ReplaceAllowedIPs: true,
				AllowedIPs:        []net.IPNet{mustCIDR(t, "10.99.0.3/32")},
			},
		},
	})

	// Set up wg-deny in denyNS BEFORE installing the firewall table so the
	// denied peer completes a real handshake and establishes a tracked flow.
	inNetNS(t, denyNS, serverNS, func() {
		createWireguardLink(t, "wg-deny", "10.99.0.3/24")
		configureWireguard(t, "wg-deny", wgtypes.Config{
			PrivateKey:   &denyKey,
			ReplacePeers: true,
			Peers: []wgtypes.PeerConfig{{
				PublicKey:         serverKey.PublicKey(),
				Endpoint:          &net.UDPAddr{IP: net.ParseIP("192.0.2.1"), Port: wgListenPort},
				ReplaceAllowedIPs: true,
				AllowedIPs:        []net.IPNet{mustCIDR(t, "10.99.0.1/32")},
			}},
		})
	})

	// Set up wg-allow in allowNS.
	inNetNS(t, allowNS, serverNS, func() {
		createWireguardLink(t, "wg-allow", "10.99.0.2/24")
		configureWireguard(t, "wg-allow", wgtypes.Config{
			PrivateKey:   &allowKey,
			ReplacePeers: true,
			Peers: []wgtypes.PeerConfig{{
				PublicKey:         serverKey.PublicKey(),
				Endpoint:          &net.UDPAddr{IP: net.ParseIP("192.0.2.1"), Port: wgListenPort},
				ReplaceAllowedIPs: true,
				AllowedIPs:        []net.IPNet{mustCIDR(t, "10.99.0.1/32")},
			}},
		})
	})

	// Open a UDP echo listener inside the WireGuard tunnel on serverNS (10.99.0.1:9999).
	tunnelSrv, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("10.99.0.1"), Port: 9999})
	if err != nil {
		t.Fatalf("listen on wg0 tunnel: %v", err)
	}
	defer func() { _ = tunnelSrv.Close() }()

	// Baseline: BEFORE installing the firewall table, denyNS completes a
	// WireGuard handshake and passes tunnel packets (establishing tracked state).
	inNetNS(t, denyNS, serverNS, func() {
		sendTunnelProbe(t, "10.99.0.3", "10.99.0.1:9999", "before-deny")
	})
	expectTunnelPacket(t, tunnelSrv, "before-deny", 3*time.Second)

	// Now build and install ze_wireguard_source_access via the real kernel backend.
	tree := testTreeWithWireguard(
		map[string]map[string]any{
			"wg0": {
				leafListenPort: "51820",
				leafAllowFrom:  []string{"192.0.2.0/24"},
				leafDenyFrom:   []string{"192.0.2.66"},
			},
		},
		nil,
	)
	tables, err := buildTablesFromTree(tree)
	if err != nil {
		t.Fatalf("buildTablesFromTree: %v", err)
	}
	if err := firewall.LoadBackend("kernel"); err != nil {
		t.Fatalf("LoadBackend(kernel): %v", err)
	}
	t.Cleanup(func() {
		_ = firewall.RegisterTables(tableOwner, nil)
		_ = firewall.ApplyAll()
		_ = firewall.CloseBackend()
	})
	if err := firewall.RegisterTables(tableOwner, tables); err != nil {
		t.Fatalf("RegisterTables: %v", err)
	}
	if err := firewall.ApplyAll(); err != nil {
		t.Fatalf("ApplyAll: %v", err)
	}

	// 1. Admitted peer (192.0.2.10) completes handshake and delivers tunnel payload.
	inNetNS(t, allowNS, serverNS, func() {
		sendTunnelProbe(t, "10.99.0.2", "10.99.0.1:9999", "from-allowed")
	})
	expectTunnelPacket(t, tunnelSrv, "from-allowed", 3*time.Second)

	// 2. Denied peer (192.0.2.66) with previously established flow MUST be dropped.
	inNetNS(t, denyNS, serverNS, func() {
		sendTunnelProbe(t, "10.99.0.3", "10.99.0.1:9999", "from-denied")
	})
	expectNoTunnelPacket(t, tunnelSrv, 300*time.Millisecond)

	// 3. Non-allowed host (203.0.113.5) sends UDP datagram to wg0:51820 -> dropped.
	inNetNS(t, otherNS, serverNS, func() {
		sendUDPDatagram(t, "203.0.113.5", "192.0.2.1:51820", []byte("unallowed-init"))
	})

	// Read counters back from the kernel and verify both drop terms incremented.
	backend := firewall.GetBackend()
	if backend == nil {
		t.Fatal("kernel firewall backend is nil")
	}
	counters := readTermCounters(t, backend, tableName, inputChainName)
	if deny := counters["wg_wg0_deny_v4"]; deny.Packets == 0 {
		t.Errorf("wg_wg0_deny_v4 counter = 0 packets, want > 0 for denied peer 192.0.2.66")
	}
	if defDrop := counters["wg_wg0_default_drop"]; defDrop.Packets == 0 {
		t.Errorf("wg_wg0_default_drop counter = 0 packets, want > 0 for non-allowed host 203.0.113.5")
	}

	// 4. Withdraw the table and confirm it disappears from the kernel.
	if err := firewall.RegisterTables(tableOwner, nil); err != nil {
		t.Fatalf("RegisterTables(nil): %v", err)
	}
	if err := firewall.ApplyAll(); err != nil {
		t.Fatalf("ApplyAll(withdraw): %v", err)
	}
	remaining, err := backend.ListTables()
	if err != nil {
		t.Fatalf("ListTables after withdraw: %v", err)
	}
	for i := range remaining {
		if remaining[i].Name == tableName {
			t.Fatalf("table %q survived withdrawal in kernel", tableName)
		}
	}
}

func bringUpLoopback(t *testing.T) {
	t.Helper()
	lo, err := netlink.LinkByName("lo")
	if err != nil {
		t.Fatalf("LinkByName(lo): %v", err)
	}
	if err := netlink.LinkSetUp(lo); err != nil {
		t.Fatalf("LinkSetUp(lo): %v", err)
	}
}

func createPeerNetNS(t *testing.T, serverNS netns.NsHandle, srvName, cliName, srvCIDR, cliCIDR string) netns.NsHandle {
	t.Helper()

	peerNS, err := netns.New()
	if err != nil {
		t.Fatalf("netns.New(%s): %v", cliName, err)
	}
	t.Cleanup(func() { _ = peerNS.Close() })

	if err := netns.Set(serverNS); err != nil {
		t.Fatalf("return to serverNS: %v", err)
	}

	veth := &netlink.Veth{PeerName: cliName}
	veth.Name = srvName
	if err := netlink.LinkAdd(veth); err != nil {
		t.Fatalf("LinkAdd(%s/%s): %v", srvName, cliName, err)
	}
	cliLink, err := netlink.LinkByName(cliName)
	if err != nil {
		t.Fatalf("LinkByName(%s): %v", cliName, err)
	}
	if err := netlink.LinkSetNsFd(cliLink, int(peerNS)); err != nil {
		t.Fatalf("LinkSetNsFd(%s): %v", cliName, err)
	}

	srvLink, err := netlink.LinkByName(srvName)
	if err != nil {
		t.Fatalf("LinkByName(%s): %v", srvName, err)
	}
	if err := netlink.AddrAdd(srvLink, mustNetlinkAddr(t, srvCIDR)); err != nil {
		t.Fatalf("AddrAdd(%s, %s): %v", srvName, srvCIDR, err)
	}
	if err := netlink.LinkSetUp(srvLink); err != nil {
		t.Fatalf("LinkSetUp(%s): %v", srvName, err)
	}
	cliNet := mustCIDR(t, cliCIDR)
	if err := netlink.RouteAdd(&netlink.Route{LinkIndex: srvLink.Attrs().Index, Dst: &cliNet}); err != nil {
		t.Fatalf("RouteAdd(%s -> %s): %v", srvName, cliCIDR, err)
	}

	inNetNS(t, peerNS, serverNS, func() {
		bringUpLoopback(t)
		link, err := netlink.LinkByName(cliName)
		if err != nil {
			t.Fatalf("LinkByName(%s) in peerNS: %v", cliName, err)
		}
		if err := netlink.AddrAdd(link, mustNetlinkAddr(t, cliCIDR)); err != nil {
			t.Fatalf("AddrAdd(%s, %s): %v", cliName, cliCIDR, err)
		}
		if err := netlink.LinkSetUp(link); err != nil {
			t.Fatalf("LinkSetUp(%s): %v", cliName, err)
		}
		srvNet := mustCIDR(t, srvCIDR)
		if err := netlink.RouteAdd(&netlink.Route{LinkIndex: link.Attrs().Index, Dst: &srvNet}); err != nil {
			t.Fatalf("RouteAdd(%s -> %s): %v", cliName, srvCIDR, err)
		}
	})

	return peerNS
}

func inNetNS(t *testing.T, target, restore netns.NsHandle, fn func()) {
	t.Helper()
	if err := netns.Set(target); err != nil {
		t.Fatalf("enter target netns: %v", err)
	}
	defer func() {
		if err := netns.Set(restore); err != nil {
			t.Fatalf("restore netns: %v", err)
		}
	}()
	fn()
}

func createWireguardLink(t *testing.T, name, cidr string) {
	t.Helper()
	link := &netlink.Wireguard{}
	link.Name = name
	if err := netlink.LinkAdd(link); err != nil {
		t.Fatalf("LinkAdd wireguard %s: %v", name, err)
	}
	if err := netlink.AddrAdd(link, mustNetlinkAddr(t, cidr)); err != nil {
		t.Fatalf("AddrAdd(%s, %s): %v", name, cidr, err)
	}
	if err := netlink.LinkSetUp(link); err != nil {
		t.Fatalf("LinkSetUp(%s): %v", name, err)
	}
}

func configureWireguard(t *testing.T, name string, cfg wgtypes.Config) {
	t.Helper()
	client, err := wgctrl.New()
	if err != nil {
		t.Fatalf("wgctrl.New: %v", err)
	}
	defer func() { _ = client.Close() }()
	if err := client.ConfigureDevice(name, cfg); err != nil {
		t.Fatalf("ConfigureDevice(%s): %v", name, err)
	}
}

func sendTunnelProbe(t *testing.T, srcIP, dstAddr, payload string) {
	t.Helper()
	sendUDPDatagram(t, srcIP, dstAddr, []byte(payload))
}

func sendUDPDatagram(t *testing.T, srcIP, dstAddr string, payload []byte) {
	t.Helper()
	dst, err := net.ResolveUDPAddr("udp4", dstAddr)
	if err != nil {
		t.Fatalf("ResolveUDPAddr(%s): %v", dstAddr, err)
	}
	conn, err := net.DialUDP("udp4", &net.UDPAddr{IP: net.ParseIP(srcIP)}, dst)
	if err != nil {
		t.Fatalf("DialUDP(%s -> %s): %v", srcIP, dstAddr, err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.Write(payload); err != nil {
		t.Fatalf("Write(%s -> %s): %v", srcIP, dstAddr, err)
	}
}

func expectTunnelPacket(t *testing.T, conn *net.UDPConn, want string, timeout time.Duration) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		t.Fatalf("SetReadDeadline: %v", err)
	}
	var buf [256]byte
	n, _, err := conn.ReadFromUDP(buf[:])
	if err != nil {
		t.Fatalf("expected tunnel packet %q within %s: %v", want, timeout, err)
	}
	if !bytes.Equal(buf[:n], []byte(want)) {
		t.Fatalf("tunnel packet = %q, want %q", string(buf[:n]), want)
	}
}

func expectNoTunnelPacket(t *testing.T, conn *net.UDPConn, timeout time.Duration) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		t.Fatalf("SetReadDeadline: %v", err)
	}
	var buf [256]byte
	n, addr, err := conn.ReadFromUDP(buf[:])
	if err == nil {
		t.Fatalf("unexpectedly received tunnel packet %q from %v after deny rule applied", string(buf[:n]), addr)
	}
}

func readTermCounters(t *testing.T, b firewall.Backend, tblName, chainName string) map[string]firewall.TermCounter {
	t.Helper()
	chains, err := b.GetCounters(tblName)
	if err != nil {
		t.Fatalf("GetCounters(%q): %v", tblName, err)
	}
	for _, c := range chains {
		if c.Chain != chainName {
			continue
		}
		out := make(map[string]firewall.TermCounter, len(c.Terms))
		for _, term := range c.Terms {
			out[term.Name] = term
		}
		return out
	}
	t.Fatalf("table %q holds no chain %q", tblName, chainName)
	return nil
}

func mustCIDR(t *testing.T, s string) net.IPNet {
	t.Helper()
	_, n, err := net.ParseCIDR(s)
	if err != nil {
		t.Fatalf("ParseCIDR(%q): %v", s, err)
	}
	return *n
}

func mustNetlinkAddr(t *testing.T, s string) *netlink.Addr {
	t.Helper()
	a, err := netlink.ParseAddr(s)
	if err != nil {
		t.Fatalf("netlink.ParseAddr(%q): %v", s, err)
	}
	return a
}
