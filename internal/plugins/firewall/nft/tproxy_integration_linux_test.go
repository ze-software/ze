//go:build linux

// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- Linux nf_tables tproxy and socket-transparent kernel semantics
// Related: lower_linux.go -- lowerSocketTransparentMatch, lowerTProxy, orderTProxyActions
// Related: integration_linux_test.go -- withNftNetNS, newNftIntegrationBackend
// Related: local_dnat_integration_linux_test.go -- two-namespace veth test helper pattern

package firewallnft

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"runtime"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/google/nftables"
	"github.com/google/nftables/expr"
	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/test/kernelfeature"
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	tproxyRouterV4     = "10.250.0.1"
	tproxyClientV4     = "10.250.0.2"
	tproxyRouterV6     = "fd00:250::1"
	tproxyClientV6     = "fd00:250::2"
	tproxyRemoteV4     = "198.51.100.10"
	tproxyRemoteV4Miss = "198.51.100.11"
	tproxyRemoteV6     = "2001:db8:250::10"
	tproxyRemoteV6Miss = "2001:db8:250::11"
	tproxyRouterEnd    = "ztpr0"
	tproxyClientEnd    = "ztpc0"
	tproxyTCPDestPort  = 80
	tproxyUDPDestPort  = 5353
	tproxyListenPort   = 12345
	tproxyFWMark       = 0x1
	tproxyRouteTable   = 100
	tproxyTableInet    = "ze_tproxy_inet"
	tproxyTableIP4     = "ze_tproxy_ip4"
	tproxyTableIP6     = "ze_tproxy_ip6"
	tproxyChainPre     = "prerouting"
	tproxyTermExisting = "existing-tcp"
	tproxyTermTCP      = "tproxy-tcp"
	tproxyTermUnexpMrk = "unexpected-marked-tcp"
	tproxyTermAfterTCP = "after-tproxy-tcp"
	tproxyTermUDP      = "tproxy-udp"
	tproxyProtoTCP     = "tcp"
	tproxyProtoUDP     = "udp"
	tproxyDialTimeout  = 2 * time.Second
	tproxyReadTimeout  = 2 * time.Second
)

type tproxyTCPAcceptResult struct {
	localAddr  netip.AddrPort
	remoteAddr netip.AddrPort
	payload    string
	err        error
}

type tproxyUDPRecvResult struct {
	origDst netip.AddrPort
	srcAddr netip.AddrPort
	payload string
	err     error
}

// VALIDATES: AC-3, A-1, A-2 -- in real Linux network namespaces, Ze's nftables
// backend applies inet, ip, and ip6 tproxy and socket-transparent rules and
// reads them back intact (proving A-1 family encoding and vendorpatch unmarshal
// round-trip); live IPv4 and IPv6 TCP and UDP packets to remote non-local
// destinations are transparently delivered to local IP_TRANSPARENT sockets with
// original remote destination addresses preserved; established transparent TCP
// packets increment the socket-transparent rule counter (proving A-2 1-byte
// match width); and closing the transparent listener triggers NFT_BREAK before
// mark-set so packets fall through unmarked without looping.
// PREVENTS: tproxy family encoding mismatches, unmarshal readback corruption,
// wrong socket-transparent register compare width, or missing listeners still
// marking packets and creating routing loops.
func TestTProxyEndToEndNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNftNetNS(t, func() {
		clientNS := setupTProxyNamespaces(t)
		b := newNftIntegrationBackend(t)

		tables := buildTProxyIntegrationTables()
		if err := firewall.ValidateTables(tables); err != nil {
			t.Fatalf("ValidateTables: %v", err)
		}
		if err := b.Apply(tables); err != nil {
			t.Fatalf("Apply tproxy tables: %v%s", err,
				kernelfeature.Explain(
					"CONFIG_NF_TPROXY_IPV4", "CONFIG_NF_TPROXY_IPV6", "CONFIG_NFT_TPROXY",
					"CONFIG_NF_SOCKET_IPV4", "CONFIG_NF_SOCKET_IPV6", "CONFIG_NFT_SOCKET",
				))
		}

		// 1. Readback round-trip proof (A-1 + vendorpatch NFTA_TPROXY_FAMILY).
		verifyTProxyReadback(t)

		// 2. Bind transparent TCP and UDP listeners in routerNS.
		lnTCP4 := listenTransparentTCP(t, "tcp4", net.JoinHostPort("0.0.0.0", strconv.Itoa(tproxyListenPort)))
		lnTCP6 := listenTransparentTCP(t, "tcp6", net.JoinHostPort("::", strconv.Itoa(tproxyListenPort)))
		pcUDP4 := listenTransparentUDP(t, "udp4", net.JoinHostPort("0.0.0.0", strconv.Itoa(tproxyListenPort)))
		pcUDP6 := listenTransparentUDP(t, "udp6", net.JoinHostPort("::", strconv.Itoa(tproxyListenPort)))

		// 3. Live IPv4 and IPv6 TCP transparent interception + socket-transparent (A-2).
		verifyTransparentTCP(t, clientNS, lnTCP4, "tcp4", tproxyClientV4, tproxyRemoteV4, "hello-tproxy-v4")
		verifyTransparentTCP(t, clientNS, lnTCP6, "tcp6", tproxyClientV6, tproxyRemoteV6, "hello-tproxy-v6")

		afterLiveTCP := chainTermCounters(t, b, tproxyTableInet, tproxyChainPre)
		if afterLiveTCP[tproxyTermExisting].Packets == 0 {
			t.Fatalf("%s packets = 0 after established IPv4+IPv6 transparent TCP flows, want > 0 (A-2)", tproxyTermExisting)
		}
		if afterLiveTCP[tproxyTermTCP].Packets == 0 {
			t.Fatalf("%s packets = 0 after transparent TCP flows, want > 0", tproxyTermTCP)
		}
		if afterLiveTCP[tproxyTermUnexpMrk].Packets != 0 {
			t.Fatalf("%s packets = %d after live TCP flows, want 0", tproxyTermUnexpMrk, afterLiveTCP[tproxyTermUnexpMrk].Packets)
		}

		// 4. Live IPv4 and IPv6 UDP transparent interception + ORIGDSTADDR cmsg.
		verifyTransparentUDP(t, clientNS, pcUDP4, "udp4", tproxyClientV4, tproxyRemoteV4, "udp-tproxy-v4")
		verifyTransparentUDP(t, clientNS, pcUDP6, "udp6", tproxyClientV6, tproxyRemoteV6, "udp-tproxy-v6")

		afterLiveUDP := chainTermCounters(t, b, tproxyTableInet, tproxyChainPre)
		if afterLiveUDP[tproxyTermUDP].Packets < 2 {
			t.Fatalf("%s packets = %d after IPv4+IPv6 UDP datagrams, want >= 2", tproxyTermUDP, afterLiveUDP[tproxyTermUDP].Packets)
		}

		// 5. NFT_BREAK negative proof (AC-3b): close transparent TCP listeners and
		// confirm SYN packets trigger tproxy, skip mark-set, and fall through to
		// after-tproxy-tcp without matching unexpected-marked-tcp.
		if err := lnTCP4.Close(); err != nil {
			t.Fatalf("close tcp4 transparent listener: %v", err)
		}
		if err := lnTCP6.Close(); err != nil {
			t.Fatalf("close tcp6 transparent listener: %v", err)
		}

		beforeBreak := chainTermCounters(t, b, tproxyTableInet, tproxyChainPre)
		verifyTProxyBreakWhenListenerClosed(t, clientNS, "tcp4", tproxyRemoteV4Miss)
		verifyTProxyBreakWhenListenerClosed(t, clientNS, "tcp6", tproxyRemoteV6Miss)
		afterBreak := chainTermCounters(t, b, tproxyTableInet, tproxyChainPre)

		if afterBreak[tproxyTermTCP].Packets <= beforeBreak[tproxyTermTCP].Packets {
			t.Fatalf("%s packets did not increment on closed-listener SYNs: before=%d after=%d",
				tproxyTermTCP, beforeBreak[tproxyTermTCP].Packets, afterBreak[tproxyTermTCP].Packets)
		}
		if afterBreak[tproxyTermUnexpMrk].Packets != 0 {
			t.Fatalf("%s packets = %d, want 0 (NFT_BREAK must skip mark-set when listener is closed)",
				tproxyTermUnexpMrk, afterBreak[tproxyTermUnexpMrk].Packets)
		}
		if afterBreak[tproxyTermAfterTCP].Packets <= beforeBreak[tproxyTermAfterTCP].Packets {
			t.Fatalf("%s packets did not increment on closed-listener SYNs: before=%d after=%d",
				tproxyTermAfterTCP, beforeBreak[tproxyTermAfterTCP].Packets, afterBreak[tproxyTermAfterTCP].Packets)
		}
	})
}

func buildTProxyIntegrationTables() []firewall.Table {
	port80 := []firewall.PortRange{{Lo: tproxyTCPDestPort, Hi: tproxyTCPDestPort}}
	port5353 := []firewall.PortRange{{Lo: tproxyUDPDestPort, Hi: tproxyUDPDestPort}}
	mark1 := firewall.SetMark{Value: tproxyFWMark, Mask: 0xFFFFFFFF}

	return []firewall.Table{
		{
			Name:   tproxyTableInet,
			Family: firewall.FamilyInet,
			Chains: []firewall.Chain{{
				Name:     tproxyChainPre,
				IsBase:   true,
				Type:     firewall.ChainFilter,
				Hook:     firewall.HookPrerouting,
				Priority: -150,
				Policy:   firewall.PolicyAccept,
				Terms: []firewall.Term{
					{
						Name: tproxyTermExisting,
						Matches: []firewall.Match{
							firewall.MatchProtocol{Protocol: tproxyProtoTCP},
							firewall.MatchSocketTransparent{},
						},
						Actions: []firewall.Action{
							firewall.Counter{},
							mark1,
							firewall.Accept{},
						},
					},
					{
						Name: tproxyTermTCP,
						Matches: []firewall.Match{
							firewall.MatchProtocol{Protocol: tproxyProtoTCP},
							firewall.MatchDestinationPort{Ranges: port80},
						},
						Actions: []firewall.Action{
							firewall.Counter{},
							firewall.TProxy{Port: tproxyListenPort},
							mark1,
							firewall.Accept{},
						},
					},
					{
						Name: tproxyTermUnexpMrk,
						Matches: []firewall.Match{
							firewall.MatchProtocol{Protocol: tproxyProtoTCP},
							firewall.MatchMark{Value: tproxyFWMark, Mask: 0xFFFFFFFF},
							firewall.MatchDestinationPort{Ranges: port80},
						},
						Actions: []firewall.Action{
							firewall.Counter{},
							firewall.Drop{},
						},
					},
					{
						Name: tproxyTermAfterTCP,
						Matches: []firewall.Match{
							firewall.MatchProtocol{Protocol: tproxyProtoTCP},
							firewall.MatchDestinationPort{Ranges: port80},
						},
						Actions: []firewall.Action{
							firewall.Counter{},
							firewall.Accept{},
						},
					},
					{
						Name: tproxyTermUDP,
						Matches: []firewall.Match{
							firewall.MatchProtocol{Protocol: tproxyProtoUDP},
							firewall.MatchDestinationPort{Ranges: port5353},
						},
						Actions: []firewall.Action{
							firewall.Counter{},
							firewall.TProxy{Port: tproxyListenPort},
							mark1,
							firewall.Accept{},
						},
					},
				},
			}},
		},
		{
			Name:   tproxyTableIP4,
			Family: firewall.FamilyIP,
			Chains: []firewall.Chain{{
				Name:     tproxyChainPre,
				IsBase:   true,
				Type:     firewall.ChainFilter,
				Hook:     firewall.HookPrerouting,
				Priority: -140,
				Policy:   firewall.PolicyAccept,
				Terms: []firewall.Term{{
					Name: "tp4",
					Matches: []firewall.Match{
						firewall.MatchProtocol{Protocol: tproxyProtoTCP},
						firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 8081, Hi: 8081}}},
					},
					Actions: []firewall.Action{
						firewall.TProxy{Port: tproxyListenPort},
						firewall.Accept{},
					},
				}},
			}},
		},
		{
			Name:   tproxyTableIP6,
			Family: firewall.FamilyIP6,
			Chains: []firewall.Chain{{
				Name:     tproxyChainPre,
				IsBase:   true,
				Type:     firewall.ChainFilter,
				Hook:     firewall.HookPrerouting,
				Priority: -140,
				Policy:   firewall.PolicyAccept,
				Terms: []firewall.Term{{
					Name: "tp6",
					Matches: []firewall.Match{
						firewall.MatchProtocol{Protocol: tproxyProtoTCP},
						firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 8082, Hi: 8082}}},
					},
					Actions: []firewall.Action{
						firewall.TProxy{Port: tproxyListenPort},
						firewall.Accept{},
					},
				}},
			}},
		},
	}
}

// setupTProxyNamespaces creates clientNS joined to the current routerNS via a
// veth pair, configures IPv4 and IPv6 addresses (with IFA_F_NODAD), default
// routes on clientNS, forwarding sysctls on routerNS, and fwmark 0x1 -> local
// table 100 policy routing on routerNS.
func setupTProxyNamespaces(t *testing.T) netns.NsHandle {
	t.Helper()

	routerNS, err := netns.Get()
	if err != nil {
		t.Fatalf("read router namespace: %v", err)
	}
	t.Cleanup(func() { routerNS.Close() }) //nolint:errcheck // test cleanup

	clientName := nftNetNSName(t.Name()) + "c"
	clientNS, err := netns.NewNamed(clientName)
	if err != nil {
		t.Fatalf("create client namespace: %v", err)
	}
	if err := netns.Set(routerNS); err != nil {
		t.Fatalf("return to router namespace: %v", err)
	}
	t.Cleanup(func() {
		clientNS.Close()              //nolint:errcheck // test cleanup
		netns.DeleteNamed(clientName) //nolint:errcheck // test cleanup
	})

	veth := &netlink.Veth{
		Name:          tproxyRouterEnd,
		PeerName:      tproxyClientEnd,
		PeerNamespace: netlink.NsFd(int(clientNS)),
	}
	if err := netlink.LinkAdd(veth); err != nil {
		t.Fatalf("create veth pair: %v", err)
	}

	routerHandle := netlinkHandleOrFail(t, netns.None())
	clientHandle := netlinkHandleOrFail(t, clientNS)

	configureTProxyEnd(t, routerHandle, tproxyRouterEnd, tproxyRouterV4+"/24", tproxyRouterV6+"/64", false)
	configureTProxyEnd(t, clientHandle, tproxyClientEnd, tproxyClientV4+"/24", tproxyClientV6+"/64", true)

	enableTProxyRouterForwardingAndPolicyRouting(t, routerHandle)
	return clientNS
}

func configureTProxyEnd(t *testing.T, h *netlink.Handle, dev, cidrV4, cidrV6 string, addDefaultRoutes bool) {
	t.Helper()

	lo, err := h.LinkByName("lo")
	if err != nil {
		t.Fatalf("find lo: %v", err)
	}
	if err := h.LinkSetUp(lo); err != nil {
		t.Fatalf("raise lo: %v", err)
	}

	end, err := h.LinkByName(dev)
	if err != nil {
		t.Fatalf("find %s: %v", dev, err)
	}
	addr4, err := netlink.ParseAddr(cidrV4)
	if err != nil {
		t.Fatalf("parse %s: %v", cidrV4, err)
	}
	if err := h.AddrAdd(end, addr4); err != nil {
		t.Fatalf("add %s on %s: %v", cidrV4, dev, err)
	}
	addr6, err := netlink.ParseAddr(cidrV6)
	if err != nil {
		t.Fatalf("parse %s: %v", cidrV6, err)
	}
	addr6.Flags = unix.IFA_F_NODAD
	if err := h.AddrAdd(end, addr6); err != nil {
		t.Fatalf("add %s on %s: %v", cidrV6, dev, err)
	}
	if err := h.LinkSetUp(end); err != nil {
		t.Fatalf("raise %s: %v", dev, err)
	}

	if !addDefaultRoutes {
		return
	}
	defaultV4 := &netlink.Route{
		LinkIndex: end.Attrs().Index,
		Gw:        net.ParseIP(tproxyRouterV4),
	}
	if err := h.RouteAdd(defaultV4); err != nil {
		t.Fatalf("add ipv4 default route on %s: %v", dev, err)
	}
	defaultV6 := &netlink.Route{
		LinkIndex: end.Attrs().Index,
		Gw:        net.ParseIP(tproxyRouterV6),
	}
	if err := h.RouteAdd(defaultV6); err != nil {
		t.Fatalf("add ipv6 default route on %s: %v", dev, err)
	}
}

func enableTProxyRouterForwardingAndPolicyRouting(t *testing.T, h *netlink.Handle) {
	t.Helper()

	if err := os.WriteFile("/proc/sys/net/ipv4/ip_forward", []byte("1\n"), 0o600); err != nil {
		t.Fatalf("enable ipv4 forwarding: %v", err)
	}
	if err := os.WriteFile("/proc/sys/net/ipv6/conf/all/forwarding", []byte("1\n"), 0o600); err != nil {
		t.Fatalf("enable ipv6 forwarding: %v", err)
	}

	lo, err := h.LinkByName("lo")
	if err != nil {
		t.Fatalf("find router lo: %v", err)
	}

	for _, fam := range []int{unix.AF_INET, unix.AF_INET6} {
		rule := netlink.NewRule()
		rule.Family = fam
		rule.Mark = tproxyFWMark
		mask := uint32(0xffffffff)
		rule.Mask = &mask
		rule.Table = tproxyRouteTable
		if err := h.RuleAdd(rule); err != nil {
			t.Fatalf("add fwmark rule family %d: %v", fam, err)
		}
	}

	localV4 := &netlink.Route{
		LinkIndex: lo.Attrs().Index,
		Scope:     netlink.SCOPE_HOST,
		Type:      unix.RTN_LOCAL,
		Table:     tproxyRouteTable,
		Dst:       &net.IPNet{IP: net.IPv4zero, Mask: net.CIDRMask(0, 32)},
	}
	if err := h.RouteAdd(localV4); err != nil {
		t.Fatalf("add local ipv4 route in table %d: %v", tproxyRouteTable, err)
	}
	localV6 := &netlink.Route{
		LinkIndex: lo.Attrs().Index,
		Scope:     netlink.SCOPE_UNIVERSE,
		Type:      unix.RTN_LOCAL,
		Table:     tproxyRouteTable,
		Dst:       &net.IPNet{IP: net.IPv6zero, Mask: net.CIDRMask(0, 128)},
	}
	if err := h.RouteAdd(localV6); err != nil {
		t.Fatalf("add local ipv6 route in table %d: %v", tproxyRouteTable, err)
	}
}

// verifyTProxyReadback reads programmed rules back through google/nftables and
// verifies expr.Socket and expr.TProxy attributes across inet, ip, and ip6.
func verifyTProxyReadback(t *testing.T) {
	t.Helper()

	conn, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New for readback: %v", err)
	}

	inetRules := getRulesOrFail(t, conn, tproxyTableInet, nftables.TableFamilyINet, tproxyChainPre)
	foundSocket := false
	inetFamilies := make(map[byte]bool, 2)
	for _, r := range inetRules {
		switch string(r.UserData) {
		case tproxyTermExisting:
			for _, e := range r.Exprs {
				if sock, ok := e.(*expr.Socket); ok {
					if sock.Key == expr.SocketKeyTransparent {
						foundSocket = true
					}
				}
			}
		case tproxyTermTCP:
			for _, e := range r.Exprs {
				tp, ok := e.(*expr.TProxy)
				if !ok {
					continue
				}
				if tp.RegPort != 2 {
					t.Errorf("inet %s readback RegPort = %d, want 2", tproxyTermTCP, tp.RegPort)
				}
				inetFamilies[tp.Family] = true
			}
		}
	}
	if !foundSocket {
		t.Fatalf("readback of %s/%s missing expr.Socket{Key: SocketKeyTransparent}", tproxyTableInet, tproxyTermExisting)
	}
	if !inetFamilies[unix.AF_INET] {
		t.Fatalf("readback of %s/%s missing expr.TProxy with Family=AF_INET: got %v", tproxyTableInet, tproxyTermTCP, inetFamilies)
	}
	if !inetFamilies[unix.AF_INET6] {
		t.Fatalf("readback of %s/%s missing expr.TProxy with Family=AF_INET6: got %v", tproxyTableInet, tproxyTermTCP, inetFamilies)
	}

	singleFamilyCases := []struct {
		table      string
		family     nftables.TableFamily
		wantFamily byte
		term       string
	}{
		{table: tproxyTableIP4, family: nftables.TableFamilyIPv4, wantFamily: unix.AF_INET, term: "tp4"},
		{table: tproxyTableIP6, family: nftables.TableFamilyIPv6, wantFamily: unix.AF_INET6, term: "tp6"},
	}
	for _, tc := range singleFamilyCases {
		rules := getRulesOrFail(t, conn, tc.table, tc.family, tproxyChainPre)
		found := false
		for _, r := range rules {
			if string(r.UserData) != tc.term {
				continue
			}
			for _, e := range r.Exprs {
				tp, ok := e.(*expr.TProxy)
				if !ok {
					continue
				}
				found = true
				if tp.Family != tc.wantFamily {
					t.Errorf("%s/%s readback Family = %d, want %d", tc.table, tc.term, tp.Family, tc.wantFamily)
				}
				if tp.RegPort != 2 {
					t.Errorf("%s/%s readback RegPort = %d, want 2", tc.table, tc.term, tp.RegPort)
				}
			}
		}
		if !found {
			t.Fatalf("readback of %s/%s missing *expr.TProxy", tc.table, tc.term)
		}
	}
}

func getRulesOrFail(t *testing.T, conn *nftables.Conn, tableName string, family nftables.TableFamily, chainName string) []*nftables.Rule {
	t.Helper()
	tbl := &nftables.Table{Name: tableName, Family: family}
	ch := &nftables.Chain{Name: chainName, Table: tbl}
	rules, err := conn.GetRules(tbl, ch)
	if err != nil {
		t.Fatalf("GetRules(%s, %s): %v", tableName, chainName, err)
	}
	return rules
}

func listenTransparentTCP(t *testing.T, network, addr string) net.Listener {
	t.Helper()
	lc := net.ListenConfig{
		Control: func(_, _ string, rawConn syscall.RawConn) error {
			var sockErr error
			if err := rawConn.Control(func(fd uintptr) {
				sockErr = configureTransparentTCPSock(int(fd), network == "tcp6")
			}); err != nil {
				return err
			}
			return sockErr
		},
	}
	ln, err := lc.Listen(t.Context(), network, addr)
	if err != nil {
		t.Fatalf("listen %s %s: %v", network, addr, err)
	}
	t.Cleanup(func() { ln.Close() }) //nolint:errcheck // test cleanup
	return ln
}

func configureTransparentTCPSock(fd int, isV6 bool) error {
	if err := unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1); err != nil {
		return fmt.Errorf("SO_REUSEADDR: %w", err)
	}
	if isV6 {
		if err := unix.SetsockoptInt(fd, unix.SOL_IPV6, unix.IPV6_V6ONLY, 1); err != nil {
			return fmt.Errorf("IPV6_V6ONLY: %w", err)
		}
		if err := unix.SetsockoptInt(fd, unix.SOL_IPV6, unix.IPV6_TRANSPARENT, 1); err != nil {
			return fmt.Errorf("IPV6_TRANSPARENT: %w", err)
		}
		return nil
	}
	if err := unix.SetsockoptInt(fd, unix.SOL_IP, unix.IP_TRANSPARENT, 1); err != nil {
		return fmt.Errorf("IP_TRANSPARENT: %w", err)
	}
	return nil
}

func listenTransparentUDP(t *testing.T, network, addr string) *net.UDPConn {
	t.Helper()
	lc := net.ListenConfig{
		Control: func(_, _ string, rawConn syscall.RawConn) error {
			var sockErr error
			if err := rawConn.Control(func(fd uintptr) {
				sockErr = configureTransparentUDPSock(int(fd), network == "udp6")
			}); err != nil {
				return err
			}
			return sockErr
		},
	}
	pc, err := lc.ListenPacket(t.Context(), network, addr)
	if err != nil {
		t.Fatalf("listenPacket %s %s: %v", network, addr, err)
	}
	uc, ok := pc.(*net.UDPConn)
	if !ok {
		pc.Close() //nolint:errcheck // test cleanup
		t.Fatalf("ListenPacket(%s) returned %T, want *net.UDPConn", network, pc)
	}
	t.Cleanup(func() { uc.Close() }) //nolint:errcheck // test cleanup
	return uc
}

func configureTransparentUDPSock(fd int, isV6 bool) error {
	if err := unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1); err != nil {
		return fmt.Errorf("SO_REUSEADDR: %w", err)
	}
	if isV6 {
		if err := unix.SetsockoptInt(fd, unix.SOL_IPV6, unix.IPV6_V6ONLY, 1); err != nil {
			return fmt.Errorf("IPV6_V6ONLY: %w", err)
		}
		if err := unix.SetsockoptInt(fd, unix.SOL_IPV6, unix.IPV6_TRANSPARENT, 1); err != nil {
			return fmt.Errorf("IPV6_TRANSPARENT: %w", err)
		}
		if err := unix.SetsockoptInt(fd, unix.SOL_IPV6, unix.IPV6_RECVORIGDSTADDR, 1); err != nil {
			return fmt.Errorf("IPV6_RECVORIGDSTADDR: %w", err)
		}
		return nil
	}
	if err := unix.SetsockoptInt(fd, unix.SOL_IP, unix.IP_TRANSPARENT, 1); err != nil {
		return fmt.Errorf("IP_TRANSPARENT: %w", err)
	}
	if err := unix.SetsockoptInt(fd, unix.SOL_IP, unix.IP_RECVORIGDSTADDR, 1); err != nil {
		return fmt.Errorf("IP_RECVORIGDSTADDR: %w", err)
	}
	return nil
}

func verifyTransparentTCP(t *testing.T, clientNS netns.NsHandle, ln net.Listener, network, clientIP, remoteIP, payload string) {
	t.Helper()

	if tcpLn, ok := ln.(*net.TCPListener); ok {
		if err := tcpLn.SetDeadline(time.Now().Add(tproxyReadTimeout)); err != nil {
			t.Fatalf("set accept deadline on %s listener: %v", network, err)
		}
	}

	acceptCh := make(chan tproxyTCPAcceptResult, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			acceptCh <- tproxyTCPAcceptResult{err: err}
			return
		}
		defer conn.Close() //nolint:errcheck // test cleanup
		if err := conn.SetDeadline(time.Now().Add(tproxyReadTimeout)); err != nil {
			acceptCh <- tproxyTCPAcceptResult{err: err}
			return
		}
		buf := make([]byte, len(payload))
		if _, err := io.ReadFull(conn, buf); err != nil {
			acceptCh <- tproxyTCPAcceptResult{err: err}
			return
		}
		if _, err := conn.Write(buf); err != nil {
			acceptCh <- tproxyTCPAcceptResult{err: err}
			return
		}
		localAP, err := netip.ParseAddrPort(conn.LocalAddr().String())
		if err != nil {
			acceptCh <- tproxyTCPAcceptResult{err: err}
			return
		}
		remoteAP, err := netip.ParseAddrPort(conn.RemoteAddr().String())
		if err != nil {
			acceptCh <- tproxyTCPAcceptResult{err: err}
			return
		}
		acceptCh <- tproxyTCPAcceptResult{
			localAddr:  localAP,
			remoteAddr: remoteAP,
			payload:    string(buf),
		}
	}()

	ctx := t.Context()
	clientErrCh := make(chan error, 1)
	go func() {
		// Lock OS thread in clientNS and never unlock so Go discards the thread
		// when the goroutine finishes instead of returning it in clientNS.
		runtime.LockOSThread()
		if err := netns.Set(clientNS); err != nil {
			clientErrCh <- err
			return
		}
		dialer := net.Dialer{Timeout: tproxyDialTimeout}
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(remoteIP, strconv.Itoa(tproxyTCPDestPort)))
		if err != nil {
			clientErrCh <- err
			return
		}
		defer conn.Close() //nolint:errcheck // test cleanup
		if err := conn.SetDeadline(time.Now().Add(tproxyReadTimeout)); err != nil {
			clientErrCh <- err
			return
		}
		if _, err := conn.Write([]byte(payload)); err != nil {
			clientErrCh <- err
			return
		}
		reply := make([]byte, len(payload))
		if _, err := io.ReadFull(conn, reply); err != nil {
			clientErrCh <- err
			return
		}
		if !bytes.Equal(reply, []byte(payload)) {
			clientErrCh <- fmt.Errorf("echo mismatch: got %q, want %q", string(reply), payload)
			return
		}
		clientErrCh <- nil
	}()

	clientErr := <-clientErrCh
	accepted := <-acceptCh
	if clientErr != nil {
		t.Fatalf("%s client dial/exchange to %s:%d failed: %v", network, remoteIP, tproxyTCPDestPort, clientErr)
	}
	if accepted.err != nil {
		t.Fatalf("%s transparent listener accept/exchange failed: %v", network, accepted.err)
	}

	wantLocal := netip.AddrPortFrom(netip.MustParseAddr(remoteIP), tproxyTCPDestPort)
	if accepted.localAddr != wantLocal {
		t.Errorf("%s accepted LocalAddr = %s, want original destination %s", network, accepted.localAddr, wantLocal)
	}
	wantClient := netip.MustParseAddr(clientIP)
	if accepted.remoteAddr.Addr() != wantClient {
		t.Errorf("%s accepted RemoteAddr IP = %s, want client %s", network, accepted.remoteAddr.Addr(), wantClient)
	}
	if accepted.payload != payload {
		t.Errorf("%s accepted payload = %q, want %q", network, accepted.payload, payload)
	}
}

func verifyTransparentUDP(t *testing.T, clientNS netns.NsHandle, uc *net.UDPConn, network, clientIP, remoteIP, payload string) {
	t.Helper()

	recvCh := make(chan tproxyUDPRecvResult, 1)
	go func() {
		if err := uc.SetReadDeadline(time.Now().Add(tproxyReadTimeout)); err != nil {
			recvCh <- tproxyUDPRecvResult{err: err}
			return
		}
		buf := make([]byte, 128)
		oob := make([]byte, 256)
		n, oobn, _, from, err := uc.ReadMsgUDPAddrPort(buf, oob)
		if err != nil {
			recvCh <- tproxyUDPRecvResult{err: err}
			return
		}
		origDst, err := parseOrigDstAddr(oob[:oobn], network == "udp6")
		if err != nil {
			recvCh <- tproxyUDPRecvResult{err: err}
			return
		}
		recvCh <- tproxyUDPRecvResult{
			origDst: origDst,
			srcAddr: from,
			payload: string(buf[:n]),
		}
	}()

	ctx := t.Context()
	sendErrCh := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		if err := netns.Set(clientNS); err != nil {
			sendErrCh <- err
			return
		}
		dialer := net.Dialer{Timeout: tproxyDialTimeout}
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(remoteIP, strconv.Itoa(tproxyUDPDestPort)))
		if err != nil {
			sendErrCh <- err
			return
		}
		defer conn.Close() //nolint:errcheck // test cleanup
		_, err = conn.Write([]byte(payload))
		sendErrCh <- err
	}()

	sendErr := <-sendErrCh
	got := <-recvCh
	if sendErr != nil {
		t.Fatalf("%s client send to %s:%d failed: %v", network, remoteIP, tproxyUDPDestPort, sendErr)
	}
	if got.err != nil {
		t.Fatalf("%s transparent UDP receive failed: %v", network, got.err)
	}

	wantOrig := netip.AddrPortFrom(netip.MustParseAddr(remoteIP), tproxyUDPDestPort)
	if got.origDst != wantOrig {
		t.Errorf("%s ORIGDSTADDR = %s, want %s", network, got.origDst, wantOrig)
	}
	wantClient := netip.MustParseAddr(clientIP)
	if got.srcAddr.Addr() != wantClient {
		t.Errorf("%s sender IP = %s, want %s", network, got.srcAddr.Addr(), wantClient)
	}
	if got.payload != payload {
		t.Errorf("%s payload = %q, want %q", network, got.payload, payload)
	}
}

func parseOrigDstAddr(oob []byte, isV6 bool) (netip.AddrPort, error) {
	msgs, err := unix.ParseSocketControlMessage(oob)
	if err != nil {
		return netip.AddrPort{}, fmt.Errorf("parse cmsg: %w", err)
	}
	wantLevel := int32(unix.SOL_IP)
	wantType := int32(unix.IP_ORIGDSTADDR)
	if isV6 {
		wantLevel = unix.SOL_IPV6
		wantType = unix.IPV6_ORIGDSTADDR
	}
	for _, msg := range msgs {
		if msg.Header.Level != wantLevel {
			continue
		}
		if msg.Header.Type != wantType {
			continue
		}
		if isV6 {
			if len(msg.Data) < 24 {
				return netip.AddrPort{}, fmt.Errorf("IPV6_ORIGDSTADDR short data: %d bytes", len(msg.Data))
			}
			port := binary.BigEndian.Uint16(msg.Data[2:4])
			addr := netip.AddrFrom16([16]byte(msg.Data[8:24]))
			return netip.AddrPortFrom(addr, port), nil
		}
		if len(msg.Data) < 8 {
			return netip.AddrPort{}, fmt.Errorf("IP_ORIGDSTADDR short data: %d bytes", len(msg.Data))
		}
		port := binary.BigEndian.Uint16(msg.Data[2:4])
		addr := netip.AddrFrom4([4]byte(msg.Data[4:8]))
		return netip.AddrPortFrom(addr, port), nil
	}
	return netip.AddrPort{}, errors.New("missing IP_ORIGDSTADDR/IPV6_ORIGDSTADDR control message")
}

func verifyTProxyBreakWhenListenerClosed(t *testing.T, clientNS netns.NsHandle, network, remoteIP string) {
	t.Helper()

	ctx := t.Context()
	errCh := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		if err := netns.Set(clientNS); err != nil {
			errCh <- err
			return
		}
		dialer := net.Dialer{Timeout: 500 * time.Millisecond}
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(remoteIP, strconv.Itoa(tproxyTCPDestPort)))
		if err == nil {
			conn.Close() //nolint:errcheck // unexpected connection cleanup
		}
		errCh <- err
	}()

	if err := <-errCh; err == nil {
		t.Fatalf("%s dial to %s:%d succeeded after transparent listener was closed", network, remoteIP, tproxyTCPDestPort)
	}
}
