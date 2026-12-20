//go:build linux

// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- end-to-end dual-stack TPROXY interception, bypass, and reload preservation
// Related: tproxy_integration_linux_test.go -- transparent socket and two-namespace veth helpers
// Related: concat_external_set_integration_linux_test.go -- external set preservation
// Related: fib_inet_mss_integration_linux_test.go -- family inet FIB address-type and MSS clamping
// Related: integration_linux_test.go -- withNftNetNS, newNftIntegrationBackend

package firewallnft

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/google/nftables"
	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/kernelfeature"
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	umbrellaWildcardV4      = "0.0.0.0"
	umbrellaWildcardV6      = "::"
	umbrellaMaskV4          = "/24"
	umbrellaMaskV6          = "/64"
	umbrellaClientV4        = "10.251.0.2"
	umbrellaRouterClientV4  = "10.251.0.1"
	umbrellaClientV6        = "fd00:251::2"
	umbrellaRouterClientV6  = "fd00:251::1"
	umbrellaRouterOriginV4  = "198.51.100.1"
	umbrellaOriginHitV4     = "198.51.100.10"
	umbrellaOriginBypassV4  = "198.51.100.20"
	umbrellaOriginMissV4    = "198.51.100.130"
	umbrellaRouterOriginV6  = "2001:db8:251::1"
	umbrellaOriginHitV6     = "2001:db8:251::10"
	umbrellaOriginBypassV6  = "2001:db8:251::20"
	umbrellaOriginMissV6    = "2001:db8:251::130"
	umbrellaDevClient       = "zumbc0"
	umbrellaDevRouterClient = "zumbr0"
	umbrellaDevRouterOrigin = "zumbr1"
	umbrellaDevOrigin       = "zumbo0"
	umbrellaDevLo           = "lo"
	umbrellaTCPPort         = 80
	umbrellaUDPPort         = 5353
	umbrellaProxyPort       = 12345
	umbrellaRulePriority    = 100
	umbrellaFWMark          = 0x1
	umbrellaFWMarkMask      = 0x1
	umbrellaRouteTable      = 100
	umbrellaTableName       = "ze_umbrella_tproxy"
	umbrellaChainPre        = "prerouting"
	umbrellaChainFwd        = "forward"
	umbrellaSetExtV4        = "pg4_ext-bypass-v4"
	umbrellaSetExtV6        = "pg6_ext-bypass-v6"
	umbrellaTermBypassLocal = "bypass-local"
	umbrellaTermBypassExtV4 = "bypass-ext-v4"
	umbrellaTermBypassExtV6 = "bypass-ext-v6"
	umbrellaTermExistingTCP = "existing-tcp"
	umbrellaTermTCPV4       = "intercept-tcp"
	umbrellaTermTCPV6       = "intercept-tcp_v6"
	umbrellaTermUDPV4       = "intercept-udp"
	umbrellaTermUDPV6       = "intercept-udp_v6"
	umbrellaTermClampMSS    = "clamp-mss"
	umbrellaTermAuditUDP    = "audit-udp-19999"
	umbrellaNetTCP4         = "tcp4"
	umbrellaNetTCP6         = "tcp6"
	umbrellaNetUDP4         = "udp4"
	umbrellaNetUDP6         = "udp6"
	umbrellaPrefixProxy     = "proxy:"
	umbrellaPrefixOrigin    = "origin:"
	umbrellaPrefixLocal     = "local:"
	umbrellaDialTimeout     = 2 * time.Second
	umbrellaIOTimeout       = 2 * time.Second
)

type umbrellaTopology struct {
	routerNS netns.NsHandle
	clientNS netns.NsHandle
	originNS netns.NsHandle
}

type umbrellaProbeResult struct {
	reply string
	err   error
}

type umbrellaOriginListeners struct {
	tcp4 net.Listener
	tcp6 net.Listener
	udps []*net.UDPConn
	err  error
}

// VALIDATES: spec-tproxy-intercept-0-umbrella AC-1 and AC-2 -- in a live
// three-namespace (clientNS <-> routerNS <-> originNS) Linux topology combining
// all four child capabilities (tproxy + socket-transparent, table-100 RTN_LOCAL
// routes + iprule.Mark IPv4/IPv6 rules, dual-stack unary address-group +
// external bypass sets, and family inet destination-local + tcp-flags + MSS
// clamping):
//  1. Forwarded IPv4 and IPv6 TCP and UDP flows matching (client -> /25 or
//     /120) are intercepted by routerNS IP_TRANSPARENT listeners with original
//     client IP and original destination IP:port intact, advancing existing-tcp
//     and intercept counters.
//  2. Forwarded IPv4 and IPv6 TCP and UDP flows to addresses inside the pair
//     prefix that are also populated out-of-band in pg4_ext-bypass-v4 /
//     pg6_ext-bypass-v6 bypass TPROXY completely and reach originNS with zero
//     proxy intercepts.
//  3. IPv4 and IPv6 TCP and UDP flows addressed to routerNS local IPs hit
//     bypass-local (family inet destination-local) and reach routerNS local
//     listeners with zero proxy intercepts.
//  4. Non-matched forwarded IPv4 and IPv6 TCP and UDP flows outside /25 and /120
//     miss intercept-targets and reach originNS with zero proxy intercepts.
//  5. An unrelated firewall reload adding a forward-chain term preserves live
//     out-of-band external bypass entries in the kernel (verified via
//     GetSetElements), keeps bypassed flows reaching originNS with zero proxy
//     intercepts, and keeps matched flows intercepted with addresses intact.
//
// PREVENTS: broken cross-child composition across TPROXY, RTN_LOCAL/iprule,
// dual-stack address-group matching, external set in-place reload preservation,
// or family inet destination-local bypass on live forwarded IPv4 and IPv6 traffic.
func TestTProxyInterceptUmbrellaEndToEndNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNftNetNS(t, func() {
		topo := setupUmbrellaTopology(t)
		b := newNftIntegrationBackend(t)

		initialTables := buildUmbrellaFirewallTables(t, false)
		if err := b.Apply(initialTables); err != nil {
			t.Fatalf("Apply umbrella tables: %v%s", err,
				kernelfeature.Explain(
					"CONFIG_NF_TABLES",
					"CONFIG_NF_TPROXY_IPV4", "CONFIG_NF_TPROXY_IPV6", "CONFIG_NFT_TPROXY",
					"CONFIG_NF_SOCKET_IPV4", "CONFIG_NF_SOCKET_IPV6", "CONFIG_NFT_SOCKET",
					"CONFIG_NFT_FIB_IPV4", "CONFIG_NFT_FIB_IPV6", "CONFIG_NFT_FIB_INET",
				))
		}
		t.Cleanup(func() { _ = b.Apply(nil) })

		var proxyIntercepts atomic.Int64
		startUmbrellaListeners(t, topo, &proxyIntercepts)
		populateUmbrellaExternalBypassSets(t)

		// Phase A (AC-1): live forwarded IPv4 + IPv6 TCP and UDP before reload.
		verifyUmbrellaInterceptedFlows(t, topo.clientNS, &proxyIntercepts, "phaseA")

		afterIntercept := chainTermCounters(t, b, umbrellaTableName, umbrellaChainPre)
		if afterIntercept[umbrellaTermExistingTCP].Packets == 0 {
			t.Fatalf("%s packets = 0 after intercepted IPv4+IPv6 TCP flows, want > 0", umbrellaTermExistingTCP)
		}
		for _, term := range []string{umbrellaTermTCPV4, umbrellaTermTCPV6, umbrellaTermUDPV4, umbrellaTermUDPV6} {
			if afterIntercept[term].Packets == 0 {
				t.Fatalf("%s packets = 0 after intercepted flows, want > 0", term)
			}
		}

		verifyUmbrellaBypassedFlows(t, topo.clientNS, &proxyIntercepts, "phaseA")

		afterBypass := chainTermCounters(t, b, umbrellaTableName, umbrellaChainPre)
		if afterBypass[umbrellaTermBypassExtV4].Packets == 0 {
			t.Fatalf("%s packets = 0 after external-bypassed IPv4 flows, want > 0", umbrellaTermBypassExtV4)
		}
		if afterBypass[umbrellaTermBypassExtV6].Packets == 0 {
			t.Fatalf("%s packets = 0 after external-bypassed IPv6 flows, want > 0", umbrellaTermBypassExtV6)
		}

		verifyUmbrellaLocalFlows(t, topo.clientNS, &proxyIntercepts)

		afterLocal := chainTermCounters(t, b, umbrellaTableName, umbrellaChainPre)
		if afterLocal[umbrellaTermBypassLocal].Packets == 0 {
			t.Fatalf("%s packets = 0 after router-local IPv4+IPv6 flows, want > 0", umbrellaTermBypassLocal)
		}

		verifyUmbrellaNonPairFlows(t, topo.clientNS, &proxyIntercepts)

		fwdCounters := chainTermCounters(t, b, umbrellaTableName, umbrellaChainFwd)
		if fwdCounters[umbrellaTermClampMSS].Packets == 0 {
			t.Fatalf("%s packets = 0 after forwarded IPv4+IPv6 TCP flows, want > 0", umbrellaTermClampMSS)
		}

		// Phase B (AC-2): unrelated firewall reload preserves external bypass entries and live datapath.
		reloadedTables := buildUmbrellaFirewallTables(t, true)
		if err := b.Apply(reloadedTables); err != nil {
			t.Fatalf("Apply reloaded umbrella tables: %v", err)
		}

		verifyUmbrellaExternalSetKernelReadback(t)
		verifyUmbrellaBypassedFlows(t, topo.clientNS, &proxyIntercepts, "phaseB")
		verifyUmbrellaInterceptedFlows(t, topo.clientNS, &proxyIntercepts, "phaseB")
	})
}

func buildUmbrellaFirewallTables(t *testing.T, includeAuditTerm bool) []firewall.Table {
	t.Helper()

	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"intercept-clients": map[string]any{
				"cidr": []any{"10.251.0.0/24", "fd00:251::/64"},
			},
			"intercept-targets": map[string]any{
				"cidr": []any{"198.51.100.0/25", "2001:db8:251::/120"},
			},
			"ext-bypass-v4": map[string]any{
				"external": map[string]any{
					"family":   "ipv4",
					"interval": true,
					"size":     1024,
					"timeout":  300,
				},
			},
			"ext-bypass-v6": map[string]any{
				"external": map[string]any{
					"family":   "ipv6",
					"interval": true,
					"size":     1024,
					"timeout":  300,
				},
			},
		},
	})

	var tb textbuf.Buffer
	tb.Str(`{"firewall":{"table":{"umbrella_tproxy":{"family":"inet","chain":{` +
		`"prerouting":{"type":"filter","hook":"prerouting","priority":"-150","policy":"accept",` +
		`"@term":["bypass-local","bypass-ext-v4","bypass-ext-v6","existing-tcp","intercept-tcp","intercept-udp"],"term":{` +
		`"bypass-local":{"when":{"destination-local":""},"then":{"counter":{},"accept":""}},` +
		`"bypass-ext-v4":{"when":{"destination-address":"@ext-bypass-v4"},"then":{"counter":{},"accept":""}},` +
		`"bypass-ext-v6":{"when":{"destination-address":"@ext-bypass-v6"},"then":{"counter":{},"accept":""}},` +
		`"existing-tcp":{"when":{"protocol":"tcp","socket-transparent":""},"then":{"counter":{},"mark-set":{"value":"0x1"},"accept":""}},` +
		`"intercept-tcp":{"when":{"protocol":"tcp","source-address":"@intercept-clients","destination-address":"@intercept-targets"},"then":{"counter":{},"tproxy":{"to-port":"12345"},"mark-set":{"value":"0x1"},"accept":""}},` +
		`"intercept-udp":{"when":{"protocol":"udp","source-address":"@intercept-clients","destination-address":"@intercept-targets"},"then":{"counter":{},"tproxy":{"to-port":"12345"},"mark-set":{"value":"0x1"},"accept":""}}` +
		`}},` +
		`"forward":{"type":"filter","hook":"forward","priority":"-150","policy":"accept","@term":["clamp-mss"`)
	if includeAuditTerm {
		tb.Str(`,"`).Str(umbrellaTermAuditUDP).Byte('"')
	}
	tb.Str(`],"term":{"clamp-mss":{"when":{"protocol":"tcp","tcp-flags":"syn/syn,rst"},"then":{"counter":{},"tcp-mss-clamp-to-pmtu":""}}`)
	if includeAuditTerm {
		tb.Str(`,"`).Str(umbrellaTermAuditUDP).Str(`":{"when":{"protocol":"udp","destination-port":"19999"},"then":{"counter":{},"accept":""}}`)
	}
	tb.Str(`}}}}}}}`)

	return parseAndValidateDynamic(t, tb.String(), groups)
}

func setupUmbrellaTopology(t *testing.T) umbrellaTopology {
	t.Helper()

	routerNS, err := netns.Get()
	if err != nil {
		t.Fatalf("read router namespace: %v", err)
	}
	t.Cleanup(func() { routerNS.Close() }) //nolint:errcheck // test cleanup

	clientNS := createPeerNamespace(t, routerNS, nftNetNSName(t.Name())+"c")
	originNS := createPeerNamespace(t, routerNS, nftNetNSName(t.Name())+"o")

	addVethToPeer(t, umbrellaDevRouterClient, umbrellaDevClient, clientNS)
	addVethToPeer(t, umbrellaDevRouterOrigin, umbrellaDevOrigin, originNS)

	routerH := netlinkHandleOrFail(t, netns.None())
	clientH := netlinkHandleOrFail(t, clientNS)
	originH := netlinkHandleOrFail(t, originNS)

	bringUpLoopback(t, routerH)
	bringUpLoopback(t, clientH)
	bringUpLoopback(t, originH)

	configureInterfaceAddrs(t, clientH, umbrellaDevClient,
		[]string{umbrellaClientV4 + umbrellaMaskV4},
		[]string{umbrellaClientV6 + umbrellaMaskV6},
	)
	addDefaultRoutes(t, clientH, umbrellaDevClient, umbrellaRouterClientV4, umbrellaRouterClientV6)

	configureInterfaceAddrs(t, routerH, umbrellaDevRouterClient,
		[]string{umbrellaRouterClientV4 + umbrellaMaskV4},
		[]string{umbrellaRouterClientV6 + umbrellaMaskV6},
	)
	configureInterfaceAddrs(t, routerH, umbrellaDevRouterOrigin,
		[]string{umbrellaRouterOriginV4 + umbrellaMaskV4},
		[]string{umbrellaRouterOriginV6 + umbrellaMaskV6},
	)

	configureInterfaceAddrs(t, originH, umbrellaDevOrigin,
		[]string{
			umbrellaOriginHitV4 + umbrellaMaskV4,
			umbrellaOriginBypassV4 + umbrellaMaskV4,
			umbrellaOriginMissV4 + umbrellaMaskV4,
		},
		[]string{
			umbrellaOriginHitV6 + umbrellaMaskV6,
			umbrellaOriginBypassV6 + umbrellaMaskV6,
			umbrellaOriginMissV6 + umbrellaMaskV6,
		},
	)
	addDefaultRoutes(t, originH, umbrellaDevOrigin, umbrellaRouterOriginV4, umbrellaRouterOriginV6)

	enableUmbrellaRouterDataplane(t, routerH)

	// The global addresses above carry IFA_F_NODAD, but the link-local address
	// the kernel makes when a link comes up does not, and it stays tentative
	// until DAD ends. A router that forwards a packet whose source is not its
	// own solicits the next hop from its link-local address, and sends no
	// solicitation while that address is tentative (ndisc_solicit,
	// ndisc_send_ns). The first forwarded IPv6 flow, the bypass to the origin,
	// then waits on an unresolved neighbor past the dial timeout. Every link
	// is ready only once its link-local address has left DAD.
	for _, link := range []struct {
		handle *netlink.Handle
		dev    string
	}{
		{routerH, umbrellaDevRouterClient},
		{routerH, umbrellaDevRouterOrigin},
		{clientH, umbrellaDevClient},
		{originH, umbrellaDevOrigin},
	} {
		waitLinkLocalReady(t, link.handle, link.dev)
	}

	return umbrellaTopology{
		routerNS: routerNS,
		clientNS: clientNS,
		originNS: originNS,
	}
}

func createPeerNamespace(t *testing.T, routerNS netns.NsHandle, name string) netns.NsHandle {
	t.Helper()

	peerNS, err := netns.NewNamed(name)
	if err != nil {
		t.Fatalf("create namespace %s: %v", name, err)
	}
	if err := netns.Set(routerNS); err != nil {
		peerNS.Close()          //nolint:errcheck // best-effort cleanup on setup failure
		netns.DeleteNamed(name) //nolint:errcheck // best-effort cleanup on setup failure
		t.Fatalf("return to router namespace after creating %s: %v", name, err)
	}
	t.Cleanup(func() {
		peerNS.Close()          //nolint:errcheck // test cleanup
		netns.DeleteNamed(name) //nolint:errcheck // test cleanup
	})
	return peerNS
}

func addVethToPeer(t *testing.T, routerDev, peerDev string, peerNS netns.NsHandle) {
	t.Helper()

	veth := &netlink.Veth{
		Name:          routerDev,
		PeerName:      peerDev,
		PeerNamespace: netlink.NsFd(int(peerNS)),
	}
	if err := netlink.LinkAdd(veth); err != nil {
		t.Fatalf("create veth %s/%s: %v", routerDev, peerDev, err)
	}
}

func bringUpLoopback(t *testing.T, h *netlink.Handle) {
	t.Helper()

	lo, err := h.LinkByName(umbrellaDevLo)
	if err != nil {
		t.Fatalf("find %s: %v", umbrellaDevLo, err)
	}
	if err := h.LinkSetUp(lo); err != nil {
		t.Fatalf("raise %s: %v", umbrellaDevLo, err)
	}
}

func configureInterfaceAddrs(t *testing.T, h *netlink.Handle, dev string, v4CIDRs, v6CIDRs []string) {
	t.Helper()

	link, err := h.LinkByName(dev)
	if err != nil {
		t.Fatalf("find %s: %v", dev, err)
	}
	for _, cidr := range v4CIDRs {
		addr, parseErr := netlink.ParseAddr(cidr)
		if parseErr != nil {
			t.Fatalf("parse %s: %v", cidr, parseErr)
		}
		if addErr := h.AddrAdd(link, addr); addErr != nil {
			t.Fatalf("add %s on %s: %v", cidr, dev, addErr)
		}
	}
	for _, cidr := range v6CIDRs {
		addr, parseErr := netlink.ParseAddr(cidr)
		if parseErr != nil {
			t.Fatalf("parse %s: %v", cidr, parseErr)
		}
		addr.Flags = unix.IFA_F_NODAD
		if addErr := h.AddrAdd(link, addr); addErr != nil {
			t.Fatalf("add %s on %s: %v", cidr, dev, addErr)
		}
	}
	if err := h.LinkSetUp(link); err != nil {
		t.Fatalf("raise %s: %v", dev, err)
	}
}

func addDefaultRoutes(t *testing.T, h *netlink.Handle, dev, gwV4, gwV6 string) {
	t.Helper()

	link, err := h.LinkByName(dev)
	if err != nil {
		t.Fatalf("find %s for default routes: %v", dev, err)
	}
	idx := link.Attrs().Index
	if err := h.RouteAdd(&netlink.Route{LinkIndex: idx, Gw: net.ParseIP(gwV4)}); err != nil {
		t.Fatalf("add ipv4 default route on %s via %s: %v", dev, gwV4, err)
	}
	if err := h.RouteAdd(&netlink.Route{LinkIndex: idx, Gw: net.ParseIP(gwV6)}); err != nil {
		t.Fatalf("add ipv6 default route on %s via %s: %v", dev, gwV6, err)
	}
}

// umbrellaLinkLocalWait bounds the wait for a link-local address to leave DAD.
// One DAD probe, after the kernel's random start delay of up to one second and
// its one-second retransmit interval, ends well inside it.
const umbrellaLinkLocalWait = 10 * time.Second

// waitLinkLocalReady returns once dev holds a link-local IPv6 address that is
// no longer tentative, and fails the test when DAD failed on it or did not end
// within umbrellaLinkLocalWait.
func waitLinkLocalReady(t *testing.T, h *netlink.Handle, dev string) {
	t.Helper()

	link, err := h.LinkByName(dev)
	if err != nil {
		t.Fatalf("find %s for link-local readiness: %v", dev, err)
	}
	const interval = 20 * time.Millisecond
	const attempts = int(umbrellaLinkLocalWait/interval) + 1
	var addresses []netlink.Addr
	// Read the address state first, then wait only between reads. The attempt
	// count bounds the loop.
	for attempt := range attempts {
		addresses, err = h.AddrList(link, netlink.FAMILY_V6)
		if err != nil {
			t.Fatalf("list IPv6 addresses of %s: %v", dev, err)
		}
		for _, address := range addresses {
			if address.IPNet == nil {
				continue
			}
			if !address.IP.IsLinkLocalUnicast() {
				continue
			}
			if address.Flags&unix.IFA_F_DADFAILED != 0 {
				t.Fatalf("the link-local address %s of %s failed DAD", address.IP, dev)
			}
			if address.Flags&unix.IFA_F_TENTATIVE != 0 {
				continue
			}
			return
		}
		if attempt+1 < attempts {
			time.Sleep(interval)
		}
	}
	t.Fatalf("%s holds no link-local IPv6 address out of DAD after %s: %+v", dev, umbrellaLinkLocalWait, addresses)
}

func enableUmbrellaRouterDataplane(t *testing.T, h *netlink.Handle) {
	t.Helper()

	if err := os.WriteFile("/proc/sys/net/ipv4/ip_forward", []byte("1\n"), 0o600); err != nil {
		t.Fatalf("enable ipv4 forwarding: %v", err)
	}
	if err := os.WriteFile("/proc/sys/net/ipv6/conf/all/forwarding", []byte("1\n"), 0o600); err != nil {
		t.Fatalf("enable ipv6 forwarding: %v", err)
	}

	lo, err := h.LinkByName(umbrellaDevLo)
	if err != nil {
		t.Fatalf("find router %s: %v", umbrellaDevLo, err)
	}
	loIdx := lo.Attrs().Index

	// Match internal/plugins/static buildLocalNetlinkRoute: RTN_LOCAL with
	// rtproto.Static, SCOPE_HOST on IPv4 and SCOPE_UNIVERSE on IPv6.
	localV4 := &netlink.Route{
		LinkIndex: loIdx,
		Scope:     unix.RT_SCOPE_HOST,
		Type:      unix.RTN_LOCAL,
		Table:     umbrellaRouteTable,
		Protocol:  netlink.RouteProtocol(rtproto.Static),
		Dst:       &net.IPNet{IP: net.IPv4zero, Mask: net.CIDRMask(0, 32)},
	}
	if err := h.RouteAdd(localV4); err != nil {
		t.Fatalf("add local ipv4 route in table %d: %v", umbrellaRouteTable, err)
	}
	localV6 := &netlink.Route{
		LinkIndex: loIdx,
		Scope:     netlink.SCOPE_UNIVERSE,
		Type:      unix.RTN_LOCAL,
		Table:     umbrellaRouteTable,
		Protocol:  netlink.RouteProtocol(rtproto.Static),
		Dst:       &net.IPNet{IP: net.IPv6zero, Mask: net.CIDRMask(0, 128)},
	}
	if err := h.RouteAdd(localV6); err != nil {
		t.Fatalf("add local ipv6 route in table %d: %v", umbrellaRouteTable, err)
	}

	// Install IPv4 and IPv6 fwmark rules using Ze's production iprule.Mark.
	for _, fam := range []int{unix.AF_INET, unix.AF_INET6} {
		markRule := iprule.Mark{
			Priority: umbrellaRulePriority,
			Mark:     umbrellaFWMark,
			Mask:     umbrellaFWMarkMask,
			Table:    umbrellaRouteTable,
			Family:   fam,
		}
		if err := markRule.Add(); err != nil {
			t.Fatalf("add iprule.Mark family %d: %v", fam, err)
		}
	}
}

func startUmbrellaListeners(t *testing.T, topo umbrellaTopology, proxyIntercepts *atomic.Int64) {
	t.Helper()

	var wg sync.WaitGroup
	// Register wg.Wait before listener closes so LIFO t.Cleanup closes every
	// listener first, waking worker loops before waiting for them to exit.
	t.Cleanup(wg.Wait)

	// 1. Router transparent TCP and UDP listeners on port 12345.
	proxyPortStr := strconv.Itoa(umbrellaProxyPort)
	lnProxyTCP4 := listenTransparentTCP(t, umbrellaNetTCP4, net.JoinHostPort(umbrellaWildcardV4, proxyPortStr))
	lnProxyTCP6 := listenTransparentTCP(t, umbrellaNetTCP6, net.JoinHostPort(umbrellaWildcardV6, proxyPortStr))
	ucProxyUDP4 := listenTransparentUDP(t, umbrellaNetUDP4, net.JoinHostPort(umbrellaWildcardV4, proxyPortStr))
	ucProxyUDP6 := listenTransparentUDP(t, umbrellaNetUDP6, net.JoinHostPort(umbrellaWildcardV6, proxyPortStr))

	startTransparentTCPWorker(&wg, lnProxyTCP4, proxyIntercepts)
	startTransparentTCPWorker(&wg, lnProxyTCP6, proxyIntercepts)
	startTransparentUDPWorker(t, &wg, topo.routerNS, ucProxyUDP4, false, proxyIntercepts)
	startTransparentUDPWorker(t, &wg, topo.routerNS, ucProxyUDP6, true, proxyIntercepts)

	// 2. Router regular local listeners on 10.251.0.1 and fd00:251::1.
	tcpPortStr := strconv.Itoa(umbrellaTCPPort)
	udpPortStr := strconv.Itoa(umbrellaUDPPort)
	lnLocalTCP4 := listenRegularTCP(t, umbrellaNetTCP4, net.JoinHostPort(umbrellaRouterClientV4, tcpPortStr))
	lnLocalTCP6 := listenRegularTCP(t, umbrellaNetTCP6, net.JoinHostPort(umbrellaRouterClientV6, tcpPortStr))
	ucLocalUDP4 := listenRegularUDP(t, umbrellaNetUDP4, net.JoinHostPort(umbrellaRouterClientV4, udpPortStr))
	ucLocalUDP6 := listenRegularUDP(t, umbrellaNetUDP6, net.JoinHostPort(umbrellaRouterClientV6, udpPortStr))

	startTaggedTCPWorker(&wg, lnLocalTCP4, umbrellaPrefixLocal)
	startTaggedTCPWorker(&wg, lnLocalTCP6, umbrellaPrefixLocal)
	startTaggedUDPWorker(&wg, ucLocalUDP4, umbrellaPrefixLocal)
	startTaggedUDPWorker(&wg, ucLocalUDP6, umbrellaPrefixLocal)

	// 3. Origin regular TCP and per-IP UDP listeners inside originNS.
	origin := bindOriginListenersInNS(t, topo.originNS)
	t.Cleanup(func() {
		origin.tcp4.Close() //nolint:errcheck // test cleanup
		origin.tcp6.Close() //nolint:errcheck // test cleanup
		for _, uc := range origin.udps {
			uc.Close() //nolint:errcheck // test cleanup
		}
	})
	startTaggedTCPWorker(&wg, origin.tcp4, umbrellaPrefixOrigin)
	startTaggedTCPWorker(&wg, origin.tcp6, umbrellaPrefixOrigin)
	for _, uc := range origin.udps {
		startTaggedUDPWorker(&wg, uc, umbrellaPrefixOrigin)
	}
}

func listenRegularTCP(t *testing.T, network, addr string) net.Listener {
	t.Helper()

	ln, err := listenRegularTCPWithCtx(t.Context(), network, addr)
	if err != nil {
		t.Fatalf("listen %s %s: %v", network, addr, err)
	}
	t.Cleanup(func() { ln.Close() }) //nolint:errcheck // test cleanup
	return ln
}

func listenRegularTCPWithCtx(ctx context.Context, network, addr string) (net.Listener, error) {
	isV6 := network == umbrellaNetTCP6
	lc := net.ListenConfig{
		Control: func(_, _ string, rawConn syscall.RawConn) error {
			var sockErr error
			if err := rawConn.Control(func(fd uintptr) {
				sockErr = configureRegularSock(int(fd), isV6)
			}); err != nil {
				return err
			}
			return sockErr
		},
	}
	return lc.Listen(ctx, network, addr)
}

func listenRegularUDP(t *testing.T, network, addr string) *net.UDPConn {
	t.Helper()

	uc, err := listenRegularUDPWithCtx(t.Context(), network, addr)
	if err != nil {
		t.Fatalf("listenPacket %s %s: %v", network, addr, err)
	}
	t.Cleanup(func() { uc.Close() }) //nolint:errcheck // test cleanup
	return uc
}

func listenRegularUDPWithCtx(ctx context.Context, network, addr string) (*net.UDPConn, error) {
	isV6 := network == umbrellaNetUDP6
	lc := net.ListenConfig{
		Control: func(_, _ string, rawConn syscall.RawConn) error {
			var sockErr error
			if err := rawConn.Control(func(fd uintptr) {
				sockErr = configureRegularSock(int(fd), isV6)
			}); err != nil {
				return err
			}
			return sockErr
		},
	}
	pc, err := lc.ListenPacket(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	uc, ok := pc.(*net.UDPConn)
	if !ok {
		pc.Close() //nolint:errcheck // unexpected type cleanup
		return nil, fmt.Errorf("ListenPacket(%s) returned %T, want *net.UDPConn", network, pc)
	}
	return uc, nil
}

func configureRegularSock(fd int, isV6 bool) error {
	if err := unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1); err != nil {
		return fmt.Errorf("SO_REUSEADDR: %w", err)
	}
	if isV6 {
		if err := unix.SetsockoptInt(fd, unix.SOL_IPV6, unix.IPV6_V6ONLY, 1); err != nil {
			return fmt.Errorf("IPV6_V6ONLY: %w", err)
		}
	}
	return nil
}

func bindOriginListenersInNS(t *testing.T, originNS netns.NsHandle) umbrellaOriginListeners {
	t.Helper()

	ctx := t.Context()
	resCh := make(chan umbrellaOriginListeners, 1)
	go func() {
		// Lock OS thread in originNS without unlocking so Go discards the thread
		// after creating all originNS sockets.
		runtime.LockOSThread()
		if err := netns.Set(originNS); err != nil {
			resCh <- umbrellaOriginListeners{err: err}
			return
		}
		tcpPortStr := strconv.Itoa(umbrellaTCPPort)
		udpPortStr := strconv.Itoa(umbrellaUDPPort)

		tcp4, err := listenRegularTCPWithCtx(ctx, umbrellaNetTCP4, net.JoinHostPort(umbrellaWildcardV4, tcpPortStr))
		if err != nil {
			resCh <- umbrellaOriginListeners{err: err}
			return
		}
		tcp6, err := listenRegularTCPWithCtx(ctx, umbrellaNetTCP6, net.JoinHostPort(umbrellaWildcardV6, tcpPortStr))
		if err != nil {
			tcp4.Close() //nolint:errcheck // setup rollback
			resCh <- umbrellaOriginListeners{err: err}
			return
		}

		// Bind one UDP listener per origin address so replies always carry the
		// exact destination IP the client sent to (never defaulting to .10/::10).
		udpTargets := []struct {
			network string
			ip      string
		}{
			{umbrellaNetUDP4, umbrellaOriginHitV4},
			{umbrellaNetUDP4, umbrellaOriginBypassV4},
			{umbrellaNetUDP4, umbrellaOriginMissV4},
			{umbrellaNetUDP6, umbrellaOriginHitV6},
			{umbrellaNetUDP6, umbrellaOriginBypassV6},
			{umbrellaNetUDP6, umbrellaOriginMissV6},
		}
		udps := make([]*net.UDPConn, 0, len(udpTargets))
		for _, target := range udpTargets {
			uc, bindErr := listenRegularUDPWithCtx(ctx, target.network, net.JoinHostPort(target.ip, udpPortStr))
			if bindErr != nil {
				tcp4.Close() //nolint:errcheck // setup rollback
				tcp6.Close() //nolint:errcheck // setup rollback
				for _, opened := range udps {
					opened.Close() //nolint:errcheck // setup rollback
				}
				resCh <- umbrellaOriginListeners{err: bindErr}
				return
			}
			udps = append(udps, uc)
		}
		resCh <- umbrellaOriginListeners{tcp4: tcp4, tcp6: tcp6, udps: udps}
	}()

	res := <-resCh
	if res.err != nil {
		t.Fatalf("bind originNS listeners: %v", res.err)
	}
	return res
}

func startTransparentTCPWorker(wg *sync.WaitGroup, ln net.Listener, intercepts *atomic.Int64) {
	wg.Go(func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			handleTransparentTCPConn(conn, intercepts)
		}
	})
}

func handleTransparentTCPConn(conn net.Conn, intercepts *atomic.Int64) {
	defer conn.Close() //nolint:errcheck // test connection cleanup
	if err := conn.SetDeadline(time.Now().Add(umbrellaIOTimeout)); err != nil {
		return
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return
	}
	payload := strings.TrimSuffix(line, "\n")
	origDst, err := netip.ParseAddrPort(conn.LocalAddr().String())
	if err != nil {
		return
	}
	origSrc, err := netip.ParseAddrPort(conn.RemoteAddr().String())
	if err != nil {
		return
	}
	intercepts.Add(1)
	var tb textbuf.Buffer
	tb.Str(umbrellaPrefixProxy).Str(origDst.String()).Byte('|').Str(origSrc.String()).Byte('|').Str(payload).Byte('\n')
	_, _ = conn.Write(tb.Bytes()) //nolint:errcheck // test reply best-effort
}

func startTransparentUDPWorker(t *testing.T, wg *sync.WaitGroup, routerNS netns.NsHandle, uc *net.UDPConn, isV6 bool, intercepts *atomic.Int64) {
	t.Helper()

	ctx := t.Context()
	readyCh := make(chan error, 1)
	wg.Go(func() {
		// Lock OS thread in routerNS without unlocking so per-datagram
		// IP_TRANSPARENT reply sockets are created in routerNS.
		runtime.LockOSThread()
		if err := netns.Set(routerNS); err != nil {
			readyCh <- err
			return
		}
		readyCh <- nil

		buf := make([]byte, 512)
		oob := make([]byte, 256)
		for {
			n, oobn, _, from, err := uc.ReadMsgUDPAddrPort(buf, oob)
			if err != nil {
				return
			}
			origDst, err := parseOrigDstAddr(oob[:oobn], isV6)
			if err != nil {
				continue
			}
			intercepts.Add(1)
			var tb textbuf.Buffer
			tb.Reset().Str(umbrellaPrefixProxy).Str(origDst.String()).Byte('|').Str(from.String()).Byte('|').Str(string(buf[:n]))
			_ = sendTransparentUDPReply(ctx, isV6, origDst, from, tb.Bytes()) //nolint:errcheck // test reply best-effort
		}
	})
	if err := <-readyCh; err != nil {
		t.Fatalf("enter routerNS for transparent UDP worker: %v", err)
	}
}

func sendTransparentUDPReply(ctx context.Context, isV6 bool, origDst, clientAddr netip.AddrPort, msg []byte) error {
	network := umbrellaNetUDP4
	if isV6 {
		network = umbrellaNetUDP6
	}
	lc := net.ListenConfig{
		Control: func(_, _ string, rawConn syscall.RawConn) error {
			var sockErr error
			if err := rawConn.Control(func(fd uintptr) {
				sockErr = configureTransparentTCPSock(int(fd), isV6)
			}); err != nil {
				return err
			}
			return sockErr
		},
	}
	pc, err := lc.ListenPacket(ctx, network, origDst.String())
	if err != nil {
		return err
	}
	defer pc.Close() //nolint:errcheck // test reply socket cleanup
	uc, ok := pc.(*net.UDPConn)
	if !ok {
		return fmt.Errorf("ListenPacket(%s) returned %T, want *net.UDPConn", network, pc)
	}
	_, err = uc.WriteToUDPAddrPort(msg, clientAddr)
	return err
}

func startTaggedTCPWorker(wg *sync.WaitGroup, ln net.Listener, prefix string) {
	wg.Go(func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			handleTaggedTCPConn(conn, prefix)
		}
	})
}

func handleTaggedTCPConn(conn net.Conn, prefix string) {
	defer conn.Close() //nolint:errcheck // test connection cleanup
	if err := conn.SetDeadline(time.Now().Add(umbrellaIOTimeout)); err != nil {
		return
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return
	}
	payload := strings.TrimSuffix(line, "\n")
	var tb textbuf.Buffer
	tb.Str(prefix).Str(payload).Byte('\n')
	_, _ = conn.Write(tb.Bytes()) //nolint:errcheck // test reply best-effort
}

func startTaggedUDPWorker(wg *sync.WaitGroup, uc *net.UDPConn, prefix string) {
	wg.Go(func() {
		buf := make([]byte, 512)
		for {
			n, from, err := uc.ReadFromUDPAddrPort(buf)
			if err != nil {
				return
			}
			var tb textbuf.Buffer
			tb.Reset().Str(prefix).Str(string(buf[:n]))
			_, _ = uc.WriteToUDPAddrPort(tb.Bytes(), from) //nolint:errcheck // test reply best-effort
		}
	})
}

func populateUmbrellaExternalBypassSets(t *testing.T) {
	t.Helper()

	conn, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New for external set write: %v", err)
	}
	tbl := &nftables.Table{Name: umbrellaTableName, Family: nftables.TableFamilyINet}

	addSingleHostInterval(t, conn, tbl, umbrellaSetExtV4, netip.MustParseAddr(umbrellaOriginBypassV4))
	addSingleHostInterval(t, conn, tbl, umbrellaSetExtV6, netip.MustParseAddr(umbrellaOriginBypassV6))

	if err := conn.Flush(); err != nil {
		t.Fatalf("Flush out-of-band external set elements: %v", err)
	}
}

func addSingleHostInterval(t *testing.T, conn *nftables.Conn, tbl *nftables.Table, setName string, addr netip.Addr) {
	t.Helper()

	ks, err := conn.GetSetByName(tbl, setName)
	if err != nil {
		t.Fatalf("GetSetByName(%s): %v", setName, err)
	}
	elems := []nftables.SetElement{
		{Key: addr.AsSlice()},
		{Key: addr.Next().AsSlice(), IntervalEnd: true},
	}
	if err := conn.SetAddElements(ks, elems); err != nil {
		t.Fatalf("SetAddElements(%s, %s): %v", setName, addr, err)
	}
}

func verifyUmbrellaExternalSetKernelReadback(t *testing.T) {
	t.Helper()

	conn, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New for post-reload readback: %v", err)
	}
	tbl := &nftables.Table{Name: umbrellaTableName, Family: nftables.TableFamilyINet}

	requireKernelIntervalElement(t, conn, tbl, umbrellaSetExtV4, netip.MustParseAddr(umbrellaOriginBypassV4))
	requireKernelIntervalElement(t, conn, tbl, umbrellaSetExtV6, netip.MustParseAddr(umbrellaOriginBypassV6))
}

func requireKernelIntervalElement(t *testing.T, conn *nftables.Conn, tbl *nftables.Table, setName string, want netip.Addr) {
	t.Helper()

	ks, err := conn.GetSetByName(tbl, setName)
	if err != nil {
		t.Fatalf("GetSetByName(%s) after reload: %v", setName, err)
	}
	elems, err := conn.GetSetElements(ks)
	if err != nil {
		t.Fatalf("GetSetElements(%s) after reload: %v", setName, err)
	}
	wantKey := want.AsSlice()
	for _, el := range elems {
		if el.IntervalEnd {
			continue
		}
		if bytes.Equal(el.Key, wantKey) {
			return
		}
	}
	t.Fatalf("external set %s missing %s after unrelated reload; kernel elements = %+v", setName, want, elems)
}

func verifyUmbrellaInterceptedFlows(t *testing.T, clientNS netns.NsHandle, proxyIntercepts *atomic.Int64, stage string) {
	t.Helper()

	before := proxyIntercepts.Load()

	// Send TCP before UDP for each family to warm ARP/NDP cleanly.
	cases := []struct {
		isUDP      bool
		network    string
		clientIP   string
		dstIP      string
		dstPort    int
		payloadTag string
	}{
		{false, umbrellaNetTCP4, umbrellaClientV4, umbrellaOriginHitV4, umbrellaTCPPort, stage + "-hit-tcp4"},
		{true, umbrellaNetUDP4, umbrellaClientV4, umbrellaOriginHitV4, umbrellaUDPPort, stage + "-hit-udp4"},
		{false, umbrellaNetTCP6, umbrellaClientV6, umbrellaOriginHitV6, umbrellaTCPPort, stage + "-hit-tcp6"},
		{true, umbrellaNetUDP6, umbrellaClientV6, umbrellaOriginHitV6, umbrellaUDPPort, stage + "-hit-udp6"},
	}

	for _, tc := range cases {
		var reply string
		if tc.isUDP {
			reply = probeUDPFromNS(t, clientNS, tc.network, tc.dstIP, tc.payloadTag)
		} else {
			reply = probeTCPFromNS(t, clientNS, tc.network, tc.dstIP, tc.payloadTag)
		}
		assertProxyReply(t, stage+"/"+tc.network, reply, tc.dstIP, tc.dstPort, tc.clientIP, tc.payloadTag)
	}

	if got := proxyIntercepts.Load() - before; got != int64(len(cases)) {
		t.Fatalf("%s: proxy intercept delta = %d, want %d", stage, got, len(cases))
	}
}

func assertProxyReply(t *testing.T, label, reply, wantDstIP string, wantDstPort int, wantClientIP, wantPayload string) {
	t.Helper()

	body, ok := strings.CutPrefix(reply, umbrellaPrefixProxy)
	if !ok {
		t.Fatalf("%s: reply = %q, want %q prefix", label, reply, umbrellaPrefixProxy)
	}
	parts := strings.SplitN(body, "|", 3)
	if len(parts) != 3 {
		t.Fatalf("%s: malformed proxy reply %q", label, reply)
	}
	gotDst, err := netip.ParseAddrPort(parts[0])
	if err != nil {
		t.Fatalf("%s: parse origDst %q: %v", label, parts[0], err)
	}
	wantDst := netip.AddrPortFrom(netip.MustParseAddr(wantDstIP), uint16(wantDstPort))
	if gotDst != wantDst {
		t.Errorf("%s: origDst = %s, want %s", label, gotDst, wantDst)
	}
	gotSrc, err := netip.ParseAddrPort(parts[1])
	if err != nil {
		t.Fatalf("%s: parse origSrc %q: %v", label, parts[1], err)
	}
	wantSrcIP := netip.MustParseAddr(wantClientIP)
	if gotSrc.Addr() != wantSrcIP {
		t.Errorf("%s: origSrc IP = %s, want %s", label, gotSrc.Addr(), wantSrcIP)
	}
	if parts[2] != wantPayload {
		t.Errorf("%s: payload = %q, want %q", label, parts[2], wantPayload)
	}
}

func verifyUmbrellaBypassedFlows(t *testing.T, clientNS netns.NsHandle, proxyIntercepts *atomic.Int64, stage string) {
	t.Helper()

	verifyZeroInterceptTaggedFlows(t, clientNS, proxyIntercepts, stage+"-ext-bypass",
		umbrellaOriginBypassV4, umbrellaOriginBypassV6, umbrellaPrefixOrigin)
}

func verifyUmbrellaLocalFlows(t *testing.T, clientNS netns.NsHandle, proxyIntercepts *atomic.Int64) {
	t.Helper()

	verifyZeroInterceptTaggedFlows(t, clientNS, proxyIntercepts, "phaseA-local",
		umbrellaRouterClientV4, umbrellaRouterClientV6, umbrellaPrefixLocal)
}

func verifyUmbrellaNonPairFlows(t *testing.T, clientNS netns.NsHandle, proxyIntercepts *atomic.Int64) {
	t.Helper()

	verifyZeroInterceptTaggedFlows(t, clientNS, proxyIntercepts, "phaseA-non-pair",
		umbrellaOriginMissV4, umbrellaOriginMissV6, umbrellaPrefixOrigin)
}

func verifyZeroInterceptTaggedFlows(t *testing.T, clientNS netns.NsHandle, proxyIntercepts *atomic.Int64, stage, dstV4, dstV6, wantPrefix string) {
	t.Helper()

	before := proxyIntercepts.Load()

	cases := []struct {
		isUDP   bool
		network string
		dstIP   string
		dstPort int
		payload string
	}{
		{false, umbrellaNetTCP4, dstV4, umbrellaTCPPort, stage + "-tcp4"},
		{true, umbrellaNetUDP4, dstV4, umbrellaUDPPort, stage + "-udp4"},
		{false, umbrellaNetTCP6, dstV6, umbrellaTCPPort, stage + "-tcp6"},
		{true, umbrellaNetUDP6, dstV6, umbrellaUDPPort, stage + "-udp6"},
	}

	for _, tc := range cases {
		var reply string
		if tc.isUDP {
			reply = probeUDPFromNS(t, clientNS, tc.network, tc.dstIP, tc.payload)
		} else {
			reply = probeTCPFromNS(t, clientNS, tc.network, tc.dstIP, tc.payload)
		}
		want := wantPrefix + tc.payload
		if reply != want {
			t.Fatalf("%s/%s to %s:%d: reply = %q, want %q", stage, tc.network, tc.dstIP, tc.dstPort, reply, want)
		}
	}

	if delta := proxyIntercepts.Load() - before; delta != 0 {
		t.Fatalf("%s: proxy intercept delta = %d, want 0", stage, delta)
	}
}

func probeTCPFromNS(t *testing.T, clientNS netns.NsHandle, network, dstIP, payload string) string {
	t.Helper()

	ctx := t.Context()
	resCh := make(chan umbrellaProbeResult, 1)
	go func() {
		runtime.LockOSThread()
		if err := netns.Set(clientNS); err != nil {
			resCh <- umbrellaProbeResult{err: err}
			return
		}
		dialer := net.Dialer{Timeout: umbrellaDialTimeout}
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(dstIP, strconv.Itoa(umbrellaTCPPort)))
		if err != nil {
			resCh <- umbrellaProbeResult{err: err}
			return
		}
		defer conn.Close() //nolint:errcheck // test connection cleanup
		if err := conn.SetDeadline(time.Now().Add(umbrellaIOTimeout)); err != nil {
			resCh <- umbrellaProbeResult{err: err}
			return
		}
		if _, err := conn.Write([]byte(payload + "\n")); err != nil {
			resCh <- umbrellaProbeResult{err: err}
			return
		}
		line, err := bufio.NewReader(conn).ReadString('\n')
		if err != nil {
			resCh <- umbrellaProbeResult{err: err}
			return
		}
		resCh <- umbrellaProbeResult{reply: strings.TrimSuffix(line, "\n")}
	}()

	res := <-resCh
	if res.err != nil {
		t.Fatalf("%s probe to %s:%d failed: %v", network, dstIP, umbrellaTCPPort, res.err)
	}
	return res.reply
}

func probeUDPFromNS(t *testing.T, clientNS netns.NsHandle, network, dstIP, payload string) string {
	t.Helper()

	ctx := t.Context()
	resCh := make(chan umbrellaProbeResult, 1)
	go func() {
		runtime.LockOSThread()
		if err := netns.Set(clientNS); err != nil {
			resCh <- umbrellaProbeResult{err: err}
			return
		}
		dialer := net.Dialer{Timeout: umbrellaDialTimeout}
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(dstIP, strconv.Itoa(umbrellaUDPPort)))
		if err != nil {
			resCh <- umbrellaProbeResult{err: err}
			return
		}
		defer conn.Close() //nolint:errcheck // test connection cleanup
		if err := conn.SetDeadline(time.Now().Add(umbrellaIOTimeout)); err != nil {
			resCh <- umbrellaProbeResult{err: err}
			return
		}
		if _, err := conn.Write([]byte(payload)); err != nil {
			resCh <- umbrellaProbeResult{err: err}
			return
		}
		buf := make([]byte, 512)
		n, err := conn.Read(buf)
		if err != nil {
			resCh <- umbrellaProbeResult{err: err}
			return
		}
		if n == 0 {
			resCh <- umbrellaProbeResult{err: errors.New("empty UDP reply")}
			return
		}
		resCh <- umbrellaProbeResult{reply: string(buf[:n])}
	}()

	res := <-resCh
	if res.err != nil {
		t.Fatalf("%s probe to %s:%d failed: %v", network, dstIP, umbrellaUDPPort, res.err)
	}
	return res.reply
}
