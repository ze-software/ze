//go:build linux

// Design: docs/architecture/firewall/README.md -- Linux nftables network-instance, sdifname, and VRF conntrack-zone integration
// Related: lower_linux.go -- MatchInputNetworkInstance, MatchOutputNetworkInstance, MatchInputInterface, SetCtZone
// Related: ../../../component/firewall/conntrack_zones.go -- BuildVRFConntrackTables

package firewallnft

import (
	"fmt"
	"io"
	"net"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

const (
	niTestIOwait      = 3 * time.Second
	niTestPacketCount = 3
)

func enableNetnsForwardingAndVRF(t *testing.T) {
	t.Helper()
	for _, sysctl := range []struct {
		path  string
		value string
	}{
		{"/proc/sys/net/ipv4/ip_forward", "1"},
		{"/proc/sys/net/ipv4/conf/all/rp_filter", "0"},
		{"/proc/sys/net/ipv4/conf/default/rp_filter", "0"},
		{"/proc/sys/net/ipv4/udp_l3mdev_accept", "1"},
	} {
		if err := os.WriteFile(sysctl.path, []byte(sysctl.value), 0o600); err != nil {
			t.Fatalf("write %s=%s: %v", sysctl.path, sysctl.value, err)
		}
	}
	if err := (iprule.L3mdev{Family: unix.AF_INET}).Add(); err != nil {
		t.Fatalf("add IPv4 l3mdev rule: %v", err)
	}
}

func newPeerNetNSWithVeth(t *testing.T, suffix, routerEnd, peerEnd, routerCIDR, peerCIDR, routerGW string, master netlink.Link) netns.NsHandle {
	t.Helper()
	routerNS, err := netns.Get()
	if err != nil {
		t.Fatalf("get router netns: %v", err)
	}
	t.Cleanup(func() { routerNS.Close() }) //nolint:errcheck // best-effort cleanup

	nsName := nftNetNSName(t.Name()) + "_" + suffix
	peerNS, err := netns.NewNamed(nsName)
	if err != nil {
		t.Fatalf("create peer netns %s: %v", suffix, err)
	}
	if err := netns.Set(routerNS); err != nil {
		t.Fatalf("restore router netns: %v", err)
	}
	t.Cleanup(func() {
		peerNS.Close()            //nolint:errcheck // best-effort cleanup
		netns.DeleteNamed(nsName) //nolint:errcheck // best-effort cleanup
	})

	veth := &netlink.Veth{
		LinkAttrs:     netlink.NewLinkAttrs(),
		PeerName:      peerEnd,
		PeerNamespace: netlink.NsFd(int(peerNS)),
	}
	veth.Name = routerEnd
	if err := netlink.LinkAdd(veth); err != nil {
		t.Fatalf("create veth %s/%s: %v", routerEnd, peerEnd, err)
	}

	routerLink, err := netlink.LinkByName(routerEnd)
	if err != nil {
		t.Fatalf("lookup %s: %v", routerEnd, err)
	}
	if master != nil {
		if err := netlink.LinkSetMaster(routerLink, master); err != nil {
			t.Fatalf("enslave %s to %s: %v", routerEnd, master.Attrs().Name, err)
		}
	}
	if err := netlink.LinkSetUp(routerLink); err != nil {
		t.Fatalf("set %s up: %v", routerEnd, err)
	}
	vrftest.AddAddress(t, routerLink, routerCIDR)

	peerHandle, err := netlink.NewHandleAt(peerNS)
	if err != nil {
		t.Fatalf("netlink handle in %s: %v", suffix, err)
	}
	t.Cleanup(peerHandle.Close)

	lo, err := peerHandle.LinkByName("lo")
	if err != nil {
		t.Fatalf("lookup peer lo in %s: %v", suffix, err)
	}
	if err := peerHandle.LinkSetUp(lo); err != nil {
		t.Fatalf("set peer lo up in %s: %v", suffix, err)
	}
	peerLink, err := peerHandle.LinkByName(peerEnd)
	if err != nil {
		t.Fatalf("lookup peer %s: %v", peerEnd, err)
	}
	if err := peerHandle.LinkSetUp(peerLink); err != nil {
		t.Fatalf("set peer %s up: %v", peerEnd, err)
	}
	peerAddr, err := netlink.ParseAddr(peerCIDR)
	if err != nil {
		t.Fatalf("parse %s: %v", peerCIDR, err)
	}
	if err := peerHandle.AddrAdd(peerLink, peerAddr); err != nil {
		t.Fatalf("add %s to %s: %v", peerCIDR, peerEnd, err)
	}
	if routerGW != "" {
		if err := peerHandle.RouteAdd(&netlink.Route{
			LinkIndex: peerLink.Attrs().Index,
			Gw:        net.ParseIP(routerGW),
		}); err != nil {
			t.Fatalf("add default route in %s via %s: %v", suffix, routerGW, err)
		}
	}
	return peerNS
}

func runInNetNS(ns netns.NsHandle, fn func() error) error {
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		if err := netns.Set(ns); err != nil {
			done <- err
			return
		}
		done <- fn()
	}()
	return <-done
}

func sendUDPDatagramsFromNS(t *testing.T, ns netns.NsHandle, localIP, remoteIP string, remotePort int) {
	t.Helper()
	err := runInNetNS(ns, func() error {
		conn, err := net.DialUDP("udp4",
			&net.UDPAddr{IP: net.ParseIP(localIP)},
			&net.UDPAddr{IP: net.ParseIP(remoteIP), Port: remotePort},
		)
		if err != nil {
			return err
		}
		defer conn.Close() //nolint:errcheck // best-effort cleanup
		for i := range niTestPacketCount {
			if _, err := fmt.Fprintf(conn, "pkt-%d", i); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("send %d UDP packets %s -> %s:%d: %v", niTestPacketCount, localIP, remoteIP, remotePort, err)
	}
}

func startUDPSinkInNS(t *testing.T, ns netns.NsHandle, addr string) {
	t.Helper()
	ready := make(chan error, 1)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		runtime.LockOSThread()
		if err := netns.Set(ns); err != nil {
			ready <- err
			return
		}
		var lc net.ListenConfig
		pc, err := lc.ListenPacket(t.Context(), "udp4", addr)
		if err != nil {
			ready <- err
			return
		}
		ready <- nil
		go func() {
			<-stop
			pc.Close() //nolint:errcheck // test shutdown unblocks ReadFrom
		}()
		buf := make([]byte, 256)
		for {
			if _, _, err := pc.ReadFrom(buf); err != nil {
				return
			}
		}
	})
	if err := <-ready; err != nil {
		t.Fatalf("start UDP sink %s: %v", addr, err)
	}
	t.Cleanup(func() {
		close(stop)
		wg.Wait()
	})
}

func startUDPSinkInCurrentNS(t *testing.T, addr string) {
	t.Helper()
	var lc net.ListenConfig
	pc, err := lc.ListenPacket(t.Context(), "udp4", addr)
	if err != nil {
		t.Fatalf("listen UDP %s: %v", addr, err)
	}
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		buf := make([]byte, 256)
		for {
			select {
			case <-done:
				return
			default:
			}
			if _, _, err := pc.ReadFrom(buf); err != nil {
				return
			}
		}
	})
	t.Cleanup(func() {
		close(done)
		pc.Close() //nolint:errcheck // test shutdown unblocks ReadFrom
		wg.Wait()
	})
}

func sendUDPBoundToDevice(t *testing.T, dev, localIP, remoteIP string, port, count int) {
	t.Helper()
	d := net.Dialer{
		LocalAddr: &net.UDPAddr{IP: net.ParseIP(localIP)},
		Control: func(_, _ string, c syscall.RawConn) error {
			var sockErr error
			if err := c.Control(func(fd uintptr) {
				sockErr = unix.SetsockoptString(int(fd), unix.SOL_SOCKET, unix.SO_BINDTODEVICE, dev)
			}); err != nil {
				return err
			}
			return sockErr
		},
	}
	conn, err := d.Dial("udp4", net.JoinHostPort(remoteIP, strconv.Itoa(port)))
	if err != nil {
		t.Fatalf("dial UDP dev %s -> %s:%d: %v", dev, remoteIP, port, err)
	}
	defer conn.Close() //nolint:errcheck // test cleanup
	for i := range count {
		if _, err := fmt.Fprintf(conn, "out-%d", i); err != nil {
			t.Fatalf("send UDP dev %s pkt %d: %v", dev, i, err)
		}
	}
}

// VALIDATES: spec-vrf-7-firewall-and-conntrack AC-1, AC-5 -- end-to-end
// Linux netlink programming, readback, single-increment counters, and live
// packet filtering across default vs VRF instances, exact/wildcard/group
// input-interface (via meta sdifname + positive twin rules without iifkind !=),
// input-network-instance, and output-network-instance.
// PREVENTS: broken sdifname lowering, iifkind != "vrf" dropping kindless NICs
// or loopback, or double-counted twin-rule counters.
func TestNetworkInstanceFirewallEndToEndNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNftNetNS(t, func() {
		loopbackUp(t)
		redLink := vrftest.AddDevice(t, "red", 1001, "")
		blueLink := vrftest.AddDevice(t, "blue", 1002, "")
		enableNetnsForwardingAndVRF(t)

		peerDef := newPeerNetNSWithVeth(t, "def", "zedef0", "zpdef0", "10.10.0.1/24", "10.10.0.2/24", "10.10.0.1", nil)
		peerRed0 := newPeerNetNSWithVeth(t, "red0", "zered0", "zpred0", "10.20.0.1/24", "10.20.0.2/24", "10.20.0.1", redLink)
		peerRed1 := newPeerNetNSWithVeth(t, "red1", "zered1", "zpred1", "10.21.0.1/24", "10.21.0.2/24", "10.21.0.1", redLink)
		peerBlue := newPeerNetNSWithVeth(t, "blue", "zeblu0", "zpblu0", "10.30.0.1/24", "10.30.0.2/24", "10.30.0.1", blueLink)

		const (
			probePort    = 24101
			outPort      = 24102
			fwdPort      = 24103
			packetCount  = 3
			tableName    = "ze_ni_e2e"
			inChainName  = "input"
			fwdChainName = "forward"
			outChainName = "output"
		)

		startUDPSinkInCurrentNS(t, net.JoinHostPort("0.0.0.0", strconv.Itoa(probePort)))
		startUDPSinkInNS(t, peerRed1, net.JoinHostPort("10.21.0.2", strconv.Itoa(fwdPort)))
		startUDPSinkInNS(t, peerBlue, net.JoinHostPort("10.30.0.2", strconv.Itoa(outPort)))
		startUDPSinkInNS(t, peerDef, net.JoinHostPort("10.10.0.2", strconv.Itoa(outPort)))

		topo := &firewall.NetworkTopology{
			Instances: []firewall.NetworkInstanceTopology{
				{Name: "blue", TableID: 1002, Members: []string{"zeblu0"}},
				{Name: "red", TableID: 1001, Members: []string{"zered0", "zered1"}},
			},
			DefaultInterfaces: []string{"zedef0"},
		}

		portMatch := func(port uint16) firewall.Match {
			return firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: port, Hi: port}}}
		}
		udpMatch := firewall.MatchProtocol{Protocol: "udp"}
		nonTerminal := firewall.SetMark{Value: 1, Mask: 0x1}

		tables := []firewall.Table{{
			Name:     tableName,
			Family:   firewall.FamilyInet,
			Topology: topo,
			Sets: []firewall.Set{{
				Name:     "pgi_mixed",
				Type:     firewall.SetTypeIfname,
				Elements: []firewall.SetElement{{Value: "zedef0"}, {Value: "zered0"}},
			}},
			Chains: []firewall.Chain{
				{
					Name: inChainName, IsBase: true, Type: firewall.ChainFilter, Hook: firewall.HookInput, Policy: firewall.PolicyAccept,
					Terms: []firewall.Term{
						{
							Name:    "in-ni-red",
							Matches: []firewall.Match{udpMatch, portMatch(probePort), firewall.MatchInputNetworkInstance{Name: "red"}},
							Actions: []firewall.Action{nonTerminal},
						},
						{
							Name:    "in-ni-default",
							Matches: []firewall.Match{udpMatch, portMatch(probePort), firewall.MatchInputNetworkInstance{Name: "default"}},
							Actions: []firewall.Action{nonTerminal},
						},
						{
							Name:    "in-if-lo",
							Matches: []firewall.Match{udpMatch, portMatch(probePort), firewall.MatchInputInterface{Name: "lo"}},
							Actions: []firewall.Action{nonTerminal},
						},
						{
							Name:    "in-if-red0",
							Matches: []firewall.Match{udpMatch, portMatch(probePort), firewall.MatchInputInterface{Name: "zered0"}},
							Actions: []firewall.Action{nonTerminal},
						},
						{
							Name:    "in-if-def0",
							Matches: []firewall.Match{udpMatch, portMatch(probePort), firewall.MatchInputInterface{Name: "zedef0"}},
							Actions: []firewall.Action{nonTerminal},
						},
						{
							Name:    "in-if-wild",
							Matches: []firewall.Match{udpMatch, portMatch(probePort), firewall.MatchInputInterface{Name: "ze", Wildcard: true}},
							Actions: []firewall.Action{nonTerminal},
						},
						{
							Name:    "in-if-group",
							Matches: []firewall.Match{udpMatch, portMatch(probePort), firewall.MatchInSet{SetName: "pgi_mixed", MatchField: firewall.SetFieldInputIface}},
							Actions: []firewall.Action{nonTerminal},
						},
					},
				},
				{
					Name: fwdChainName, IsBase: true, Type: firewall.ChainFilter, Hook: firewall.HookForward, Policy: firewall.PolicyAccept,
					Terms: []firewall.Term{
						{
							Name:    "fwd-red-red",
							Matches: []firewall.Match{udpMatch, portMatch(fwdPort), firewall.MatchInputNetworkInstance{Name: "red"}, firewall.MatchOutputNetworkInstance{Name: "red"}},
							Actions: []firewall.Action{firewall.Accept{}},
						},
						{
							Name:    "fwd-default",
							Matches: []firewall.Match{udpMatch, portMatch(fwdPort), firewall.MatchOutputNetworkInstance{Name: "default"}},
							Actions: []firewall.Action{firewall.Accept{}},
						},
					},
				},
				{
					Name: outChainName, IsBase: true, Type: firewall.ChainFilter, Hook: firewall.HookOutput, Policy: firewall.PolicyAccept,
					Terms: []firewall.Term{
						{
							Name:    "out-ni-blue",
							Matches: []firewall.Match{udpMatch, portMatch(outPort), firewall.MatchOutputNetworkInstance{Name: "blue"}},
							Actions: []firewall.Action{nonTerminal},
						},
						{
							Name:    "out-ni-default",
							Matches: []firewall.Match{udpMatch, portMatch(outPort), firewall.MatchOutputNetworkInstance{Name: "default"}},
							Actions: []firewall.Action{nonTerminal},
						},
					},
				},
			},
		}}

		if err := firewall.ValidateTables(tables); err != nil {
			t.Fatalf("ValidateTables: %v", err)
		}
		b := newNftIntegrationBackend(t)
		if err := b.Apply(tables); err != nil {
			t.Fatalf("Apply: %v", err)
		}

		// Send packets across default, lo (kindless), red, and blue.
		sendUDPDatagramsFromNS(t, peerDef, "10.10.0.2", "10.10.0.1", probePort)
		sendUDPDatagramsFromNS(t, peerRed0, "10.20.0.2", "10.20.0.1", probePort)
		sendUDPDatagramsFromNS(t, peerBlue, "10.30.0.2", "10.30.0.1", probePort)

		// Send local loopback packets in router namespace.
		loConn, err := net.DialUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")}, &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: probePort})
		if err != nil {
			t.Fatalf("dial lo: %v", err)
		}
		for i := range packetCount {
			if _, err := fmt.Fprintf(loConn, "lo-%d", i); err != nil {
				t.Fatalf("write lo %d: %v", i, err)
			}
		}
		loConn.Close() //nolint:errcheck // best-effort cleanup

		// Forwarded traffic inside VRF red.
		sendUDPDatagramsFromNS(t, peerRed0, "10.20.0.2", "10.21.0.2", fwdPort)

		// Locally originated output traffic in VRF blue vs default.
		sendUDPBoundToDevice(t, "blue", "10.30.0.1", "10.30.0.2", outPort, packetCount)
		sendUDPBoundToDevice(t, "zedef0", "10.10.0.1", "10.10.0.2", outPort, packetCount)

		// Verify input counters.
		inCtrs := chainTermCounters(t, b, tableName, inChainName)
		wantIn := map[string]uint64{
			"in-ni-red":     packetCount,     // zered0 only
			"in-ni-default": packetCount * 2, // zedef0 + kindless lo
			"in-if-lo":      packetCount,     // lo only
			"in-if-red0":    packetCount,     // zered0 via sdifname
			"in-if-def0":    packetCount,     // zedef0 via iifname
			"in-if-wild":    packetCount * 3, // zedef0 + zered0 + zeblu0 (single increment per packet)
			"in-if-group":   packetCount * 2, // zedef0 + zered0 via twin lookup
		}
		for name, want := range wantIn {
			if got := inCtrs[name].Packets; got != want {
				t.Errorf("input counter %q = %d, want %d", name, got, want)
			}
		}

		// Verify forward counters.
		fwdCtrs := chainTermCounters(t, b, tableName, fwdChainName)
		if got := fwdCtrs["fwd-red-red"].Packets; got != packetCount {
			t.Errorf("forward counter fwd-red-red = %d, want %d", got, packetCount)
		}
		if got := fwdCtrs["fwd-default"].Packets; got != 0 {
			t.Errorf("forward counter fwd-default = %d, want 0", got)
		}

		// Verify output counters. A socket bound to VRF master "blue" enters
		// NF_INET_LOCAL_OUT twice in Linux (first oif=blue, then oif=zeblu0
		// after vrf_xmit), so output-network-instance counts 2x while fwd-red-red
		// proves single-increment egress on routed forwarding.
		outCtrs := chainTermCounters(t, b, tableName, outChainName)
		if got := outCtrs["out-ni-blue"].Packets; got != packetCount*2 {
			t.Errorf("output counter out-ni-blue = %d, want %d", got, packetCount*2)
		}
		if got := outCtrs["out-ni-default"].Packets; got != packetCount {
			t.Errorf("output counter out-ni-default = %d, want %d", got, packetCount)
		}

		// Verify netlink readback collapses twin rules cleanly and preserves sets/chains.
		readBack, err := b.ListTables()
		if err != nil {
			t.Fatalf("ListTables: %v", err)
		}
		var found *firewall.Table
		for i := range readBack {
			if readBack[i].Name == tableName {
				found = &readBack[i]
				break
			}
		}
		if found == nil {
			t.Fatalf("table %q absent from ListTables", tableName)
		}
		if len(found.Chains) != 3 {
			t.Fatalf("readBack chains = %d, want 3", len(found.Chains))
		}
		if len(found.Chains[0].Terms) != 7 {
			t.Fatalf("readBack input terms = %d, want 7 (collapsed twin rules)", len(found.Chains[0].Terms))
		}
		if len(found.Sets) != 1 || found.Sets[0].Name != "pgi_mixed" {
			t.Fatalf("readBack sets = %+v, want [pgi_mixed]", found.Sets)
		}
	})
}

func startTCPEchoServerInNS(t *testing.T, ns netns.NsHandle, addr, reply string) {
	t.Helper()
	ready := make(chan error, 1)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		runtime.LockOSThread()
		if err := netns.Set(ns); err != nil {
			ready <- err
			return
		}
		var lc net.ListenConfig
		ln, err := lc.Listen(t.Context(), "tcp4", addr)
		if err != nil {
			ready <- err
			return
		}
		ready <- nil
		go func() {
			<-stop
			ln.Close() //nolint:errcheck // test shutdown unblocks Accept
		}()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			buf := make([]byte, 64)
			_ = conn.SetDeadline(time.Now().Add(niTestIOwait))
			if n, rErr := conn.Read(buf); rErr == nil && n > 0 {
				_, _ = conn.Write([]byte(reply))
			}
			// Keep connection open until client reads reply and closes, so both
			// overlapping conntrack entries exist concurrently.
			_, _ = io.ReadAll(conn)
			conn.Close() //nolint:errcheck // test cleanup
		}
	})
	if err := <-ready; err != nil {
		t.Fatalf("start TCP echo server %s: %v", addr, err)
	}
	t.Cleanup(func() {
		close(stop)
		wg.Wait()
	})
}

// VALIDATES: spec-vrf-7-firewall-and-conntrack AC-2 -- two VRFs with
// overlapping RFC1918 source and destination addresses and identical 5-tuples
// maintain concurrent bidirectional stateful TCP connections when
// ze_vrf_conntrack isolates original tuples via ct original zone set <tableID>
// while leaving reply tuples in zone 0 alongside the empty inet postrouting NAT
// chain, and ListTables reads back ze_vrf_conntrack intact.
// PREVENTS: conntrack tuple collision drops across VRFs with overlapping IPs
// or unmarshal failures on ct original zone readback.
func TestVRFConntrackZonesCollisionNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNftNetNS(t, func() {
		loopbackUp(t)
		redLink := vrftest.AddDevice(t, "red", 1001, "")
		blueLink := vrftest.AddDevice(t, "blue", 1002, "")
		enableNetnsForwardingAndVRF(t)

		// Both VRFs use identical overlapping RFC1918 subnets 10.0.0.0/24 and 172.16.0.0/24.
		clientRed := newPeerNetNSWithVeth(t, "cr", "zrc0", "zpcr0", "10.0.0.1/24", "10.0.0.2/24", "10.0.0.1", redLink)
		serverRed := newPeerNetNSWithVeth(t, "sr", "zrs0", "zpsr0", "172.16.0.1/24", "172.16.0.2/24", "172.16.0.1", redLink)
		clientBlue := newPeerNetNSWithVeth(t, "cb", "zbc0", "zpcb0", "10.0.0.1/24", "10.0.0.2/24", "10.0.0.1", blueLink)
		serverBlue := newPeerNetNSWithVeth(t, "sb", "zbs0", "zpbs0", "172.16.0.1/24", "172.16.0.2/24", "172.16.0.1", blueLink)

		const (
			serverPort = 18080
			clientPort = 45100
		)
		serverAddr := net.JoinHostPort("172.16.0.2", strconv.Itoa(serverPort))
		startTCPEchoServerInNS(t, serverRed, serverAddr, "pong-red")
		startTCPEchoServerInNS(t, serverBlue, serverAddr, "pong-blue")

		topo := &firewall.NetworkTopology{
			Instances: []firewall.NetworkInstanceTopology{
				{Name: "blue", TableID: 1002, Members: []string{"zbc0", "zbs0"}},
				{Name: "red", TableID: 1001, Members: []string{"zrc0", "zrs0"}},
			},
		}
		vrfCTTables, err := firewall.BuildVRFConntrackTables(topo)
		if err != nil {
			t.Fatalf("BuildVRFConntrackTables: %v", err)
		}
		if err := firewall.ValidateTables(vrfCTTables); err != nil {
			t.Fatalf("ValidateTables(ze_vrf_conntrack): %v", err)
		}

		// Pair ze_vrf_conntrack with a stateful forward filter so conntrack must
		// track both concurrent identical-5-tuple flows without dropping replies.
		statefulFilter := firewall.Table{
			Name:     "ze_ct_stateful",
			Family:   firewall.FamilyInet,
			Topology: topo,
			Chains: []firewall.Chain{{
				Name: "forward", IsBase: true, Type: firewall.ChainFilter, Hook: firewall.HookForward, Policy: firewall.PolicyDrop,
				Terms: []firewall.Term{
					{
						Name:    "allow-established",
						Matches: []firewall.Match{firewall.MatchConnState{States: firewall.ConnStateEstablished | firewall.ConnStateRelated}},
						Actions: []firewall.Action{firewall.Accept{}},
					},
					{
						Name:    "allow-new",
						Matches: []firewall.Match{firewall.MatchConnState{States: firewall.ConnStateNew}},
						Actions: []firewall.Action{firewall.Accept{}},
					},
				},
			}},
		}

		b := newNftIntegrationBackend(t)
		desired := slices.Concat(vrfCTTables, []firewall.Table{statefulFilter})
		if err := b.Apply(desired); err != nil {
			t.Fatalf("Apply ze_vrf_conntrack + stateful filter: %v", err)
		}

		// Open both identical-5-tuple TCP connections concurrently and keep both
		// open until both finish their request/reply exchange.
		openAndExchange := func(ns netns.NsHandle, ping, wantPong string) (<-chan error, chan<- struct{}) {
			errCh := make(chan error, 1)
			hold := make(chan struct{})
			go func() {
				runtime.LockOSThread()
				if err := netns.Set(ns); err != nil {
					errCh <- err
					return
				}
				dialer := net.Dialer{
					Timeout:   niTestIOwait,
					LocalAddr: &net.TCPAddr{IP: net.ParseIP("10.0.0.2"), Port: clientPort},
				}
				conn, err := dialer.Dial("tcp4", serverAddr)
				if err != nil {
					errCh <- err
					return
				}
				defer conn.Close() //nolint:errcheck // test cleanup
				_ = conn.SetDeadline(time.Now().Add(niTestIOwait))
				if _, err := conn.Write([]byte(ping)); err != nil {
					errCh <- err
					return
				}
				buf := make([]byte, 32)
				n, err := conn.Read(buf)
				if err != nil {
					errCh <- err
					return
				}
				if got := string(buf[:n]); got != wantPong {
					errCh <- fmt.Errorf("reply = %q, want %q", got, wantPong)
					return
				}
				errCh <- nil
				<-hold
			}()
			return errCh, hold
		}

		redErrCh, releaseRed := openAndExchange(clientRed, "ping-red", "pong-red")
		if err := <-redErrCh; err != nil {
			close(releaseRed)
			t.Fatalf("red overlapping TCP flow failed: %v", err)
		}
		blueErrCh, releaseBlue := openAndExchange(clientBlue, "ping-blue", "pong-blue")
		blueErr := <-blueErrCh
		close(releaseRed)
		close(releaseBlue)
		if blueErr != nil {
			t.Fatalf("blue concurrent identical-5-tuple TCP flow failed: %v", blueErr)
		}

		// Verify ze_vrf_conntrack counters incremented for both VRFs.
		preCtrs := chainTermCounters(t, b, "ze_vrf_conntrack", "prerouting")
		if preCtrs["vrf-zone-1001"].Packets == 0 {
			t.Errorf("ze_vrf_conntrack prerouting vrf-zone-1001 packets = 0, want > 0")
		}
		if preCtrs["vrf-zone-1002"].Packets == 0 {
			t.Errorf("ze_vrf_conntrack prerouting vrf-zone-1002 packets = 0, want > 0")
		}

		// Verify readback of ze_vrf_conntrack (prerouting, output, empty postrouting NAT, sets, terms).
		readBack, err := b.ListTables()
		if err != nil {
			t.Fatalf("ListTables: %v", err)
		}
		var ctTbl *firewall.Table
		for i := range readBack {
			if readBack[i].Name == "ze_vrf_conntrack" {
				ctTbl = &readBack[i]
				break
			}
		}
		if ctTbl == nil {
			t.Fatal("ze_vrf_conntrack missing from ListTables readback")
		}
		if len(ctTbl.Chains) != 3 {
			t.Fatalf("ze_vrf_conntrack chains = %d, want 3", len(ctTbl.Chains))
		}
		if len(ctTbl.Sets) != 2 {
			t.Fatalf("ze_vrf_conntrack sets = %d, want 2", len(ctTbl.Sets))
		}
		// Check empty postrouting NAT chain preserved in readback.
		var sawNAT bool
		for _, ch := range ctTbl.Chains {
			if ch.Name == "postrouting" && ch.Type == firewall.ChainNAT && ch.Hook == firewall.HookPostrouting && ch.Priority == 105 && len(ch.Terms) == 0 {
				sawNAT = true
			}
			if strings.HasPrefix(ch.Name, firewall.DynamicHelperChainPrefix) {
				t.Errorf("unexpected helper chain %q in ze_vrf_conntrack", ch.Name)
			}
		}
		if !sawNAT {
			t.Fatalf("expected empty postrouting NAT (priority 105) chain in ze_vrf_conntrack readback: %+v", ctTbl.Chains)
		}
	})
}
