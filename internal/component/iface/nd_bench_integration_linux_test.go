//go:build linux

// Design: docs/architecture/iface/management.md -- the addresses and IPv6 sysctls Ze installs, and what the kernel does with them
// Related: rfc4861_nd_message_integration_linux_test.go -- RFC 4861 Sections 4 and 7.1
// Related: rfc4861_nd_router_discovery_integration_linux_test.go -- RFC 4861 Section 6
// Related: rfc4861_nd_resolution_integration_linux_test.go -- RFC 4861 Sections 7.2 and 7.3
// Related: rfc4861_nd_redirect_integration_linux_test.go -- RFC 4861 Sections 4.5, 8 and 9
// Related: rfc4862_address_lifetime_integration_linux_test.go -- RFC 4862 Section 5.5
// Related: rfc7084_wan_kernel_integration_linux_test.go -- RFC 7084 Sections 4.1 and 4.2
//
// The IPv6 Neighbor Discovery bench. One veth pair in the test's own network
// namespace: Ze configures the end called ndDevice, and the test drives the
// other end over a packet socket, so it is every router and neighbor on the
// link. The peer end has IPv6 disabled, so the kernel answers only for Ze.

package iface

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	"github.com/ze-software/ze/internal/core/nldump"
)

const (
	ndDevice     = "ndz0" // the end Ze configures
	ndPeerDevice = "ndp0" // the end the test drives

	// ndWait bounds every wait for a state or a frame that must come.
	ndWait = 10 * time.Second

	ndTypeUnreachable     = 1
	ndTypeEchoRequest     = 128
	ndTypeEchoReply       = 129
	ndTypeRouterSolicit   = 133
	ndTypeRouterAdvert    = 134
	ndTypeNeighborSolicit = 135
	ndTypeNeighborAdvert  = 136
	ndTypeRedirect        = 137

	ndOptSourceLLA  = 1
	ndOptTargetLLA  = 2
	ndOptPrefix     = 3
	ndOptRedirected = 4
	ndOptMTU        = 5
	ndOptUnknown    = 253 // RFC 4727 experiment 1, which the kernel does not read

	ndFlagRouter    = 0x80
	ndFlagSolicited = 0x40
	ndFlagOverride  = 0x20

	ndPrefixOnLink = 0x80
	ndPrefixAuto   = 0x40

	ndProtoTCP    = 6
	ndProtoUDP    = 17
	ndProtoICMPv6 = 58

	ndConfAcceptDAD     = "conf/accept_dad"
	ndConfSolicits      = "conf/router_solicitations"
	ndConfSolicitDelay  = "conf/router_solicitation_delay"
	ndConfDisableIPv6   = "conf/disable_ipv6"
	ndConfMTU           = "conf/mtu"
	ndNeighFirstProbe   = "neigh/delay_first_probe_time"
	ndNeighRetransTimer = "neigh/retrans_time_ms"

	ndGlobalCIDR  = "2001:db8:1::1/64" // Ze's own address
	ndOffLinkCIDR = "2001:db8:f::/64"
)

// ndRole is what the bench asks Ze to make of the interface.
type ndRole uint8

const (
	ndRoleUnspecified ndRole = iota
	// ndRoleHost: no forwarding, Router Advertisements accepted.
	ndRoleHost
	// ndRoleRouter: forwarding, Router Advertisements ignored.
	ndRoleRouter
	// ndRoleCustomerEdge: forwarding, Router Advertisements accepted all the
	// same, which is the WAN side of a customer edge router.
	ndRoleCustomerEdge
)

// ndRoleConfig answers the unit's ipv6 container for role, as an operator
// writes it.
func ndRoleConfig(role ndRole) string {
	switch role {
	case ndRoleHost:
		return `{"autoconf": "true", "accept-ra": "1", "forwarding": "false"}`
	case ndRoleRouter:
		return `{"autoconf": "false", "accept-ra": "0", "forwarding": "true"}`
	case ndRoleCustomerEdge:
		return `{"autoconf": "true", "accept-ra": "2", "forwarding": "true"}`
	case ndRoleUnspecified:
		panic("BUG: a Neighbor Discovery bench needs a role")
	}
	panic("BUG: unknown Neighbor Discovery bench role")
}

// ndStation is one node the test plays on the link.
type ndStation struct {
	addr netip.Addr
	mac  net.HardwareAddr
}

// at answers the station at the same IP address with another link-layer address.
func (s ndStation) at(mac net.HardwareAddr) ndStation { return ndStation{s.addr, mac} }

var (
	ndAllNodes   = netip.MustParseAddr("ff02::1")
	ndAllRouters = netip.MustParseAddr("ff02::2")

	ndGlobal    = netip.MustParseAddr("2001:db8:1::1")
	ndGlobalNet = netip.MustParsePrefix("2001:db8:1::/64")
	ndOffLink   = netip.MustParseAddr("2001:db8:f::1")

	ndRouterOne   = ndStation{netip.MustParseAddr("fe80::a1"), net.HardwareAddr{2, 0, 0, 0, 0, 0xa1}}
	ndRouterTwo   = ndStation{netip.MustParseAddr("fe80::a2"), net.HardwareAddr{2, 0, 0, 0, 0, 0xa2}}
	ndNeighbor    = ndStation{netip.MustParseAddr("2001:db8:1::10"), net.HardwareAddr{2, 0, 0, 0, 0, 0x10}}
	ndNeighborTwo = ndStation{netip.MustParseAddr("2001:db8:1::20"), net.HardwareAddr{2, 0, 0, 0, 0, 0x20}}
	ndSentinel    = ndStation{netip.MustParseAddr("fe80::5e"), net.HardwareAddr{2, 0, 0, 0, 0, 0x5e}}
	// ndNameless sends from the unspecified address.
	ndNameless = ndStation{netip.IPv6Unspecified(), net.HardwareAddr{2, 0, 0, 0, 0, 0x99}}

	// ndOtherMAC is a link-layer address no station owns.
	ndOtherMAC = net.HardwareAddr{2, 0, 0, 0, 0, 0xee}
)

// ndSysctlBus is the event bus the interface component emits its sysctls on.
// It writes each value to the kernel, which is the sysctl component's part of
// the path, so a test sees the kernel act on the value Ze chose.
type ndSysctlBus struct{ t *testing.T }

func (b *ndSysctlBus) Emit(namespace, eventType string, data any) (int, error) {
	if namespace != sysctlevents.Namespace {
		return 0, nil
	}
	payload, ok := data.(string)
	if !ok {
		b.t.Errorf("sysctl event %s carries %T, want the JSON string the interface component emits", eventType, data)
		return 0, nil
	}
	var setting struct {
		Key    string `json:"key"`
		Value  string `json:"value"`
		Source string `json:"source"`
	}
	if err := json.Unmarshal([]byte(payload), &setting); err != nil {
		b.t.Errorf("sysctl event %s payload %q: %v", eventType, payload, err)
		return 0, err
	}
	key, value := strings.ReplaceAll(setting.Key, ".", "/"), setting.Value
	switch eventType {
	case sysctlevents.EventDefault:
	case sysctlevents.EventClearSourceDefaults:
		if setting.Source != sourceIPv6Forwarding {
			b.t.Errorf("unexpected withdrawal of the sysctl defaults of %q", setting.Source)
			return 0, nil
		}
		key, value = "net/ipv6/conf/all/forwarding", "0"
	default: // the bus is open: an event this bench does not carry out must not pass unseen
		b.t.Errorf("unexpected sysctl event %s", eventType)
		return 0, nil
	}
	if err := ndSetSysctl(key, value); err != nil {
		b.t.Errorf("write %s to %s: %v", value, key, err)
		return 0, err
	}
	return 1, nil
}

func (b *ndSysctlBus) Subscribe(_, _ string, _ func(any)) func() { return func() {} }

func ndSetSysctl(key, value string) error {
	return os.WriteFile("/proc/sys/"+key, []byte(value), 0o600)
}

// ndBench is one link. NOT safe for concurrent use.
type ndBench struct {
	t       *testing.T
	link    netlink.Link
	peer    netlink.Link
	mac     net.HardwareAddr
	fd      int
	lla     netip.Addr
	buf     [4096]byte
	control [256]byte
}

// newNDBench builds the link, applies role through applySysctl, and brings IPv6
// up on Ze's end. The capture opens before IPv6 starts, so the first frame the
// kernel sends is in it. Duplicate Address Detection and Router Solicitations
// are off unless a tunable turns them on, and a tunable names a kernel setting
// of the interface (conf/<name> or neigh/<name>).
//
// The caller MUST enter userns first.
func newNDBench(t *testing.T, role ndRole, tunables map[string]string) *ndBench {
	t.Helper()
	ensureBackendForIntegration(t)
	// A device inherits this, so neither end speaks IPv6 before it is told to.
	if err := ndSetSysctl("net/ipv6/conf/default/disable_ipv6", "1"); err != nil {
		t.Fatalf("keep new devices quiet: %v", err)
	}
	createVethForTest(t, ndDevice, ndPeerDevice)

	b := &ndBench{t: t, link: ndLink(t, ndDevice), peer: ndLink(t, ndPeerDevice)}
	b.mac = b.link.Attrs().HardwareAddr
	b.openCapture()

	settings := map[string]string{
		ndConfAcceptDAD:   "0",
		ndConfSolicits:    "0",
		ndNeighFirstProbe: "60",
	}
	maps.Copy(settings, tunables)
	for key, value := range settings {
		ndTune(t, ndDevice, key, value)
	}

	SetEventBus(&ndSysctlBus{t})
	t.Cleanup(func() {
		applyIPv6ForwardingSwitch(false)
		SetEventBus(nil)
	})
	b.applyRole(role)

	ndTune(t, ndDevice, ndConfDisableIPv6, "0")
	b.lla = b.awaitLinkLocal()
	return b
}

func ndLink(t *testing.T, name string) netlink.Link {
	t.Helper()
	link, err := netlink.LinkByName(name)
	if err != nil {
		t.Fatalf("link %s: %v", name, err)
	}
	return link
}

// ndTune writes one kernel setting of device, key being conf/<name> or
// neigh/<name>.
func ndTune(t *testing.T, device, key, value string) {
	t.Helper()
	table, name, ok := strings.Cut(key, "/")
	if !ok {
		t.Fatalf("kernel setting %q names no table", key)
	}
	if err := ndSetSysctl("net/ipv6/"+table+"/"+device+"/"+name, value); err != nil {
		t.Fatalf("set %s of %s: %v", key, device, err)
	}
}

// setting reads one kernel setting of Ze's end.
func (b *ndBench) setting(key string) string {
	b.t.Helper()
	table, name, ok := strings.Cut(key, "/")
	if !ok {
		b.t.Fatalf("kernel setting %q names no table", key)
	}
	raw, err := os.ReadFile("/proc/sys/net/ipv6/" + table + "/" + ndDevice + "/" + name)
	if err != nil {
		b.t.Fatalf("read %s: %v", key, err)
	}
	return strings.TrimSpace(string(raw))
}

// applyRole parses an operator's unit and applies it the way the interface
// component's config apply does: the unit's sysctls, then the global switch.
func (b *ndBench) applyRole(role ndRole) {
	b.t.Helper()
	cfg := mustParseIfaceJSON(b.t, `{"interface": {"ethernet": {"`+ndDevice+`": {"unit": {"0": {"ipv6": `+
		ndRoleConfig(role)+`}}}}}}`)
	if len(cfg.Ethernet) != 1 || len(cfg.Ethernet[0].Units) != 1 {
		b.t.Fatalf("parsed %d ethernet entries, want one with one unit", len(cfg.Ethernet))
	}
	unit := &cfg.Ethernet[0].Units[0]
	applySysctl(ndDevice, *unit)
	applyIPv6ForwardingSwitch(unit.forwardsIPv6())
	want := "0"
	if unit.forwardsIPv6() {
		want = "1"
	}
	if got := b.setting("conf/forwarding"); got != want {
		b.t.Fatalf("forwarding of %s is %s after Ze applied %s, want %s", ndDevice, got, ndRoleConfig(role), want)
	}
}

// ---- addresses, neighbors and routes, read over netlink ----

func (b *ndBench) addresses() []netlink.Addr {
	b.t.Helper()
	list, err := nldump.Complete(func() ([]netlink.Addr, error) {
		return netlink.AddrList(b.link, netlink.FAMILY_V6)
	})
	if err != nil {
		b.t.Fatalf("read addresses of %s: %v", ndDevice, err)
	}
	return list
}

// addressFlags answers the IFA_F_* flags of addr, and false when the interface
// does not hold it.
func (b *ndBench) addressFlags(addr netip.Addr) (int, bool) {
	b.t.Helper()
	list := b.addresses()
	for i := range list {
		if list[i].IP.Equal(net.IP(addr.AsSlice())) {
			return list[i].Flags, true
		}
	}
	return 0, false
}

func (b *ndBench) awaitLinkLocal() netip.Addr {
	b.t.Helper()
	var found netip.Addr
	b.until("a usable link-local address on "+ndDevice, func() bool {
		list := b.addresses()
		for i := range list {
			addr, ok := netip.AddrFromSlice(list[i].IP)
			if ok && addr.IsLinkLocalUnicast() && list[i].Flags&unix.IFA_F_TENTATIVE == 0 {
				found = addr
				return true
			}
		}
		return false
	})
	return found
}

// addAddress installs cidr through Ze and waits until the kernel uses it.
func (b *ndBench) addAddress(cidr string) {
	b.t.Helper()
	if err := AddAddress(ndDevice, cidr); err != nil {
		b.t.Fatalf("AddAddress %s: %v", cidr, err)
	}
	b.awaitUsable(netip.MustParsePrefix(cidr).Addr())
}

func (b *ndBench) awaitUsable(addr netip.Addr) {
	b.t.Helper()
	b.until("usable address "+addr.String(), func() bool {
		flags, ok := b.addressFlags(addr)
		return ok && flags&unix.IFA_F_TENTATIVE == 0
	})
}

// autoconfigured answers the address the kernel forms in prefix: the interface
// identifier of its link-local address under the prefix.
func (b *ndBench) autoconfigured(prefix netip.Prefix) netip.Addr {
	addr, lla := prefix.Addr().As16(), b.lla.As16()
	copy(addr[8:], lla[8:])
	return netip.AddrFrom16(addr)
}

// neighbors lists the unicast entries of the interface's Neighbor Cache.
func (b *ndBench) neighbors() []netlink.Neigh {
	b.t.Helper()
	list, err := nldump.Complete(func() ([]netlink.Neigh, error) {
		return netlink.NeighList(b.link.Attrs().Index, netlink.FAMILY_V6)
	})
	if err != nil {
		b.t.Fatalf("read the Neighbor Cache of %s: %v", ndDevice, err)
	}
	return slices.DeleteFunc(list, func(n netlink.Neigh) bool { return n.IP.IsMulticast() })
}

func (b *ndBench) neighbor(addr netip.Addr) (netlink.Neigh, bool) {
	b.t.Helper()
	list := b.neighbors()
	for i := range list {
		if list[i].IP.Equal(net.IP(addr.AsSlice())) {
			return list[i], true
		}
	}
	return netlink.Neigh{}, false
}

// cache puts station in the Neighbor Cache in a known state, the starting
// point of a case.
func (b *ndBench) cache(station ndStation, state int, router bool) {
	b.t.Helper()
	entry := &netlink.Neigh{
		LinkIndex: b.link.Attrs().Index, Family: netlink.FAMILY_V6, State: state,
		IP: net.IP(station.addr.AsSlice()), HardwareAddr: station.mac,
	}
	if router {
		entry.Flags = netlink.NTF_ROUTER
	}
	if err := netlink.NeighSet(entry); err != nil {
		b.t.Fatalf("seed the Neighbor Cache with %s: %v", station.addr, err)
	}
	b.requireNeighbor("the seeded entry", station, state, router)
}

// requireNeighbor fails unless the cache holds station's link-layer address in
// state, with the IsRouter flag router.
func (b *ndBench) requireNeighbor(when string, station ndStation, state int, router bool) {
	b.t.Helper()
	n, ok := b.neighbor(station.addr)
	if !ok {
		b.t.Fatalf("%s: no Neighbor Cache entry for %s", when, station.addr)
	}
	if !bytes.Equal(n.HardwareAddr, station.mac) {
		b.t.Errorf("%s: %s is cached at %s, want %s", when, station.addr, n.HardwareAddr, station.mac)
	}
	if n.State != state {
		b.t.Errorf("%s: %s is in state %#x, want %#x", when, station.addr, n.State, state)
	}
	if got := n.Flags&netlink.NTF_ROUTER != 0; got != router {
		b.t.Errorf("%s: IsRouter of %s is %v, want %v", when, station.addr, got, router)
	}
}

func (b *ndBench) requireNoNeighbor(when string, addr netip.Addr) {
	b.t.Helper()
	if n, ok := b.neighbor(addr); ok {
		b.t.Errorf("%s: the Neighbor Cache holds %s at %s in state %#x, want no entry", when, addr, n.HardwareAddr, n.State)
	}
}

// requireMACUnused fails when any cache entry took mac.
func (b *ndBench) requireMACUnused(when string, mac net.HardwareAddr) {
	b.t.Helper()
	list := b.neighbors()
	for i := range list {
		if bytes.Equal(list[i].HardwareAddr, mac) {
			b.t.Errorf("%s: the Neighbor Cache took %s for %s", when, mac, list[i].IP)
		}
	}
}

func (b *ndBench) routes() []netlink.Route {
	b.t.Helper()
	list, err := netlink.RouteListFiltered(netlink.FAMILY_V6,
		&netlink.Route{LinkIndex: b.link.Attrs().Index}, netlink.RT_FILTER_OIF)
	if err != nil {
		b.t.Fatalf("read routes of %s: %v", ndDevice, err)
	}
	return list
}

// defaultRouters lists the gateways of the IPv6 default routes.
func (b *ndBench) defaultRouters() []netip.Addr {
	b.t.Helper()
	var routers []netip.Addr
	list := b.routes()
	for i := range list {
		if list[i].Dst != nil {
			if ones, _ := list[i].Dst.Mask.Size(); ones != 0 {
				continue
			}
		}
		if gateway, ok := netip.AddrFromSlice(list[i].Gw); ok {
			routers = append(routers, gateway)
		}
	}
	return routers
}

func (b *ndBench) hasDefaultRouter(addr netip.Addr) bool {
	b.t.Helper()
	return slices.Contains(b.defaultRouters(), addr)
}

// prefixOnLink reports whether the kernel holds prefix as an on-link route.
func (b *ndBench) prefixOnLink(prefix netip.Prefix) bool {
	b.t.Helper()
	list := b.routes()
	for i := range list {
		if list[i].Dst != nil && list[i].Dst.String() == prefix.String() && list[i].Gw == nil {
			return true
		}
	}
	return false
}

// groupJoined reports whether Ze's end is a member of group, as the kernel
// lists it in /proc/net/igmp6.
func (b *ndBench) groupJoined(group netip.Addr) bool {
	b.t.Helper()
	raw, err := os.ReadFile("/proc/net/igmp6")
	if err != nil {
		b.t.Fatalf("read IPv6 group memberships: %v", err)
	}
	want := hex.EncodeToString(group.AsSlice())
	for line := range strings.Lines(string(raw)) {
		fields := strings.Fields(line)
		if len(fields) >= 3 && fields[1] == ndDevice && fields[2] == want {
			return true
		}
	}
	return false
}

// until polls done until it answers true, and fails the test after ndWait.
func (b *ndBench) until(what string, done func() bool) {
	b.t.Helper()
	deadline := time.Now().Add(ndWait)
	for !done() {
		if time.Now().After(deadline) {
			b.t.Fatalf("no %s within %s", what, ndWait)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// ---- the capture ----

// ndFrame is one IPv6 frame the kernel sent out of Ze's interface.
type ndFrame struct {
	at         time.Time // kernel receive time on the peer end
	ethDst     net.HardwareAddr
	ethSrc     net.HardwareAddr
	src        netip.Addr
	dst        netip.Addr
	nextHeader uint8
	hopLimit   uint8
	size       int    // octets of the IPv6 packet, header included
	payload    []byte // what follows the IPv6 header
}

// is reports whether f is an ICMPv6 message of type kind.
func (f *ndFrame) is(kind uint8) bool {
	return f.nextHeader == ndProtoICMPv6 && len(f.payload) >= 8 && f.payload[0] == kind
}

// target is the Target Address of a Neighbor Solicitation, a Neighbor
// Advertisement or a Redirect, and the zero Addr when the message is too short
// to hold one.
func (f *ndFrame) target() netip.Addr { return f.addressAt(8) }

// destination is the Destination Address field of a Redirect.
func (f *ndFrame) destination() netip.Addr { return f.addressAt(24) }

func (f *ndFrame) addressAt(offset int) netip.Addr {
	if len(f.payload) < offset+16 {
		return netip.Addr{}
	}
	addr, _ := netip.AddrFromSlice(f.payload[offset : offset+16])
	return addr
}

// concerns reports whether f is an ICMPv6 message of type kind about target.
func (f *ndFrame) concerns(kind uint8, target netip.Addr) bool {
	return f.is(kind) && f.target() == target
}

// option answers the first option of type kind, header included. f MUST be an
// ICMPv6 message.
func (f *ndFrame) option(kind uint8) ([]byte, bool) {
	fixed := len(f.payload)
	switch f.payload[0] {
	case ndTypeRouterSolicit:
		fixed = 8
	case ndTypeNeighborSolicit, ndTypeNeighborAdvert:
		fixed = 24
	case ndTypeRedirect:
		fixed = 40
	default: // the set is open: no other ICMPv6 type the kernel sends here carries options
	}
	for offset := fixed; offset+8 <= len(f.payload); {
		size := int(f.payload[offset+1]) * 8
		if size == 0 || offset+size > len(f.payload) {
			return nil, false
		}
		if f.payload[offset] == kind {
			return f.payload[offset : offset+size], true
		}
		offset += size
	}
	return nil, false
}

// requireLinkLayer fails unless f carries option kind holding mac in the
// Ethernet form: one unit of eight octets.
func (b *ndBench) requireLinkLayer(what string, f *ndFrame, kind uint8, mac net.HardwareAddr) {
	b.t.Helper()
	option, ok := f.option(kind)
	if !ok {
		b.t.Errorf("%s carries no option %d: % x", what, kind, f.payload)
		return
	}
	if want := ndLinkLayer(kind, mac); !bytes.Equal(option, want) {
		b.t.Errorf("%s option %d is % x, want % x", what, kind, option, want)
	}
}

func (b *ndBench) openCapture() {
	b.t.Helper()
	const protocol = unix.ETH_P_IPV6<<8&0xff00 | unix.ETH_P_IPV6>>8
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, protocol)
	if err != nil {
		b.t.Fatalf("packet socket: %v", err)
	}
	b.t.Cleanup(func() { _ = unix.Close(fd) })
	if err := unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_TIMESTAMPNS, 1); err != nil {
		b.t.Fatalf("packet socket timestamps: %v", err)
	}
	if err := unix.Bind(fd, &unix.SockaddrLinklayer{Ifindex: b.peer.Attrs().Index, Protocol: protocol}); err != nil {
		b.t.Fatalf("bind packet socket to %s: %v", ndPeerDevice, err)
	}
	b.fd = fd
	b.awaitKernelStamps()
}

// awaitKernelStamps returns once frames carry the time the kernel received
// them. The first socket that asks for receive times makes the kernel turn them
// on from a work queue, and until that has run a frame is stamped when it is
// read (net/core/dev.c, net_enable_timestamp), which would shorten a gap
// measured to it. A marker frame crosses the link and waits before it is read,
// so a stamp older than the read is the kernel's.
func (b *ndBench) awaitKernelStamps() {
	b.t.Helper()
	const wait = 5 * time.Millisecond
	const protoNone = 59 // No Next Header
	peerMAC := b.peer.Attrs().HardwareAddr
	marker := slices.Concat(peerMAC, b.mac, []byte{0x86, 0xdd}, ndIPv6Header(ndSentinel.addr, ndSentinel.addr, protoNone, 1, 0))
	out := &unix.SockaddrLinklayer{Ifindex: b.link.Attrs().Index, Halen: 6}
	copy(out.Addr[:], peerMAC)
	b.until("kernel receive time on the capture", func() bool {
		if err := unix.Sendto(b.fd, marker, 0, out); err != nil {
			b.t.Fatalf("send a marker frame on %s: %v", ndDevice, err)
		}
		time.Sleep(wait)
		frame, _ := b.read()
		return frame != nil && time.Since(frame.at) >= wait
	})
	b.drain()
}

// next answers the next captured frame, or false once deadline has passed.
func (b *ndBench) next(deadline time.Time) (ndFrame, bool) {
	b.t.Helper()
	poll := []unix.PollFd{{Fd: int32(b.fd), Events: unix.POLLIN}}
	for {
		frame, more := b.read()
		if frame != nil {
			return *frame, true
		}
		if more {
			continue
		}
		if !time.Now().Before(deadline) {
			return ndFrame{}, false
		}
		if _, err := unix.Poll(poll, 10); err != nil && !errors.Is(err, unix.EINTR) {
			b.t.Fatalf("poll the capture: %v", err)
		}
	}
}

// read takes one frame off the socket. It answers no frame and more true for a
// frame the kernel did not send as a whole IPv6 packet, and more false on an
// empty socket.
func (b *ndBench) read() (frame *ndFrame, more bool) {
	b.t.Helper()
	n, controlLen, _, from, err := unix.Recvmsg(b.fd, b.buf[:], b.control[:], 0)
	if errors.Is(err, unix.EAGAIN) {
		return nil, false
	}
	if errors.Is(err, unix.EINTR) {
		return nil, true
	}
	if err != nil {
		b.t.Fatalf("read the capture: %v", err)
	}
	if sender, ok := from.(*unix.SockaddrLinklayer); ok && sender.Pkttype == unix.PACKET_OUTGOING {
		return nil, true
	}
	if n < 14+40 {
		return nil, true
	}
	raw := bytes.Clone(b.buf[:n])
	ip := raw[14:]
	size := 40 + int(binary.BigEndian.Uint16(ip[4:6]))
	if size > len(ip) {
		return nil, true
	}
	src, _ := netip.AddrFromSlice(ip[8:24])
	dst, _ := netip.AddrFromSlice(ip[24:40])
	return &ndFrame{
		at: b.stamp(b.control[:controlLen]), ethDst: raw[:6], ethSrc: raw[6:12], src: src, dst: dst,
		nextHeader: ip[6], hopLimit: ip[7], size: size, payload: ip[40:size],
	}, true
}

// stamp reads the kernel's receive time from the control messages of a frame.
func (b *ndBench) stamp(control []byte) time.Time {
	b.t.Helper()
	messages, err := unix.ParseSocketControlMessage(control)
	if err != nil {
		b.t.Fatalf("parse the capture's control messages: %v", err)
	}
	for _, m := range messages {
		if m.Header.Level == unix.SOL_SOCKET && m.Header.Type == unix.SCM_TIMESTAMPNS && len(m.Data) >= 16 {
			return time.Unix(int64(binary.NativeEndian.Uint64(m.Data)), int64(binary.NativeEndian.Uint64(m.Data[8:])))
		}
	}
	b.t.Fatal("a captured frame carries no kernel timestamp")
	return time.Time{}
}

// await answers the first captured frame match accepts, and fails the test
// when none comes within ndWait.
func (b *ndBench) await(what string, match func(*ndFrame) bool) ndFrame {
	b.t.Helper()
	deadline := time.Now().Add(ndWait)
	for {
		frame, ok := b.next(deadline)
		if !ok {
			b.t.Fatalf("no %s within %s", what, ndWait)
		}
		if match(&frame) {
			return frame
		}
	}
}

// collect answers every frame captured in window.
func (b *ndBench) collect(window time.Duration) []ndFrame {
	b.t.Helper()
	var frames []ndFrame
	deadline := time.Now().Add(window)
	for {
		frame, ok := b.next(deadline)
		if !ok {
			return frames
		}
		frames = append(frames, frame)
	}
}

// drain discards what the capture holds.
func (b *ndBench) drain() {
	b.t.Helper()
	b.collect(0)
}

// settle proves the interface still answers and has processed every frame sent
// before this call: it solicits Ze's link-local address and waits for the
// advertisement, which the kernel sends after it took the earlier frames off
// the same queue. It answers the frames that came before that advertisement.
// The path being alive is what makes a frame missing from them a refusal.
func (b *ndBench) settle() []ndFrame {
	b.t.Helper()
	b.send(b.packet(ndSentinel, ndSolicitedNode(b.lla), ndSolicit(b.lla, ndLinkLayer(ndOptSourceLLA, ndSentinel.mac))))
	var before []ndFrame
	deadline := time.Now().Add(ndWait)
	for {
		frame, ok := b.next(deadline)
		if !ok {
			b.t.Fatalf("%s no longer answers a valid Neighbor Solicitation", ndDevice)
		}
		if frame.concerns(ndTypeNeighborAdvert, b.lla) && frame.dst == ndSentinel.addr {
			return before
		}
		before = append(before, frame)
	}
}

// ndSelect answers the frames match accepts.
func ndSelect(frames []ndFrame, match func(*ndFrame) bool) []ndFrame {
	var selected []ndFrame
	for i := range frames {
		if match(&frames[i]) {
			selected = append(selected, frames[i])
		}
	}
	return selected
}

// ---- what the test sends ----

// ndPacket is one ICMPv6 message from a station on the link.
type ndPacket struct {
	ethSrc   net.HardwareAddr
	ethDst   net.HardwareAddr
	src      netip.Addr
	dst      netip.Addr
	hopLimit uint8
	icmp     []byte // checksum field zero
	corrupt  bool   // send a checksum that does not verify
}

// ndFlaw makes a valid message fail one validity check of the RFC.
type ndFlaw struct {
	name  string
	apply func(p *ndPacket)
}

// ndCommonFlaws are the checks every Neighbor Discovery message shares. minimum
// is the shortest ICMP length the RFC accepts for the message.
func ndCommonFlaws(minimum int) []ndFlaw {
	return []ndFlaw{
		{"Hop Limit 254", func(p *ndPacket) { p.hopLimit = 254 }},
		{"wrong ICMP Checksum", func(p *ndPacket) { p.corrupt = true }},
		{"ICMP Code 1", func(p *ndPacket) { p.icmp[1] = 1 }},
		{"ICMP length below the minimum", func(p *ndPacket) { p.icmp = p.icmp[:minimum-4] }},
		{"option of length zero", func(p *ndPacket) { p.icmp = append(p.icmp, ndOptUnknown, 0, 0, 0, 0, 0, 0, 0) }},
	}
}

// packet addresses icmp from station to dst as a valid Neighbor Discovery
// message: Hop Limit 255, and the Ethernet address dst maps to on this link.
func (b *ndBench) packet(from ndStation, dst netip.Addr, icmp []byte) ndPacket {
	ethDst := b.mac
	if dst.IsMulticast() {
		ethDst = ndMulticastMAC(dst)
	}
	return ndPacket{ethSrc: from.mac, ethDst: ethDst, src: from.addr, dst: dst, hopLimit: 255, icmp: icmp}
}

func (b *ndBench) send(p ndPacket) {
	b.t.Helper()
	icmp := bytes.Clone(p.icmp)
	sum := ndChecksum(p.src, p.dst, ndProtoICMPv6, icmp)
	if p.corrupt {
		sum ^= 0x5555
	}
	binary.BigEndian.PutUint16(icmp[2:4], sum)
	b.sendIPv6(ndStation{p.src, p.ethSrc}, ndStation{p.dst, p.ethDst}, ndProtoICMPv6, p.hopLimit, icmp)
}

// sendIPv6 puts one IPv6 packet on the link, from and to naming both the IPv6
// and the Ethernet addresses.
func (b *ndBench) sendIPv6(from, to ndStation, nextHeader, hopLimit uint8, payload []byte) {
	b.t.Helper()
	frame := make([]byte, 0, 14+40+len(payload))
	frame = append(frame, to.mac...)
	frame = append(frame, from.mac...)
	frame = append(frame, 0x86, 0xdd)
	frame = append(frame, ndIPv6Header(from.addr, to.addr, nextHeader, hopLimit, len(payload))...)
	frame = append(frame, payload...)
	sa := &unix.SockaddrLinklayer{Ifindex: b.peer.Attrs().Index, Halen: 6}
	copy(sa.Addr[:], to.mac)
	if err := unix.Sendto(b.fd, frame, 0, sa); err != nil {
		b.t.Fatalf("send on %s: %v", ndPeerDevice, err)
	}
}

func ndIPv6Header(src, dst netip.Addr, nextHeader, hopLimit uint8, length int) []byte {
	header := make([]byte, 8, 40)
	header[0] = 0x60
	binary.BigEndian.PutUint16(header[4:6], uint16(length))
	header[6], header[7] = nextHeader, hopLimit
	header = append(header, src.AsSlice()...)
	return append(header, dst.AsSlice()...)
}

// ndDatagram is a UDP datagram from src to port at dst.
func ndDatagram(src, dst netip.Addr, port uint16, payload []byte) []byte {
	udp := make([]byte, 8, 8+len(payload))
	binary.BigEndian.PutUint16(udp[0:2], 40000)
	binary.BigEndian.PutUint16(udp[2:4], port)
	binary.BigEndian.PutUint16(udp[4:6], uint16(8+len(payload)))
	udp = append(udp, payload...)
	binary.BigEndian.PutUint16(udp[6:8], ndChecksum(src, dst, ndProtoUDP, udp))
	return udp
}

func ndEcho(sequence uint8) []byte {
	return []byte{ndTypeEchoRequest, 0, 0, 0, 0x5a, 0x45, 0, sequence, 'n', 'd', 'z', 'e'}
}

// ndChecksum is the upper-layer checksum over the IPv6 pseudo-header.
func ndChecksum(src, dst netip.Addr, nextHeader uint8, data []byte) uint16 {
	var sum uint32
	add := func(octets []byte) {
		for i := 0; i+1 < len(octets); i += 2 {
			sum += uint32(binary.BigEndian.Uint16(octets[i:]))
		}
		if len(octets)%2 == 1 {
			sum += uint32(octets[len(octets)-1]) << 8
		}
	}
	add(src.AsSlice())
	add(dst.AsSlice())
	sum += uint32(len(data)) + uint32(nextHeader)
	add(data)
	for sum>>16 != 0 {
		sum = sum&0xffff + sum>>16
	}
	return ^uint16(sum)
}

// ndMulticastMAC is the Ethernet address of an IPv6 group (RFC 2464 Section 7).
func ndMulticastMAC(group netip.Addr) net.HardwareAddr {
	g := group.As16()
	return net.HardwareAddr{0x33, 0x33, g[12], g[13], g[14], g[15]}
}

// ndSolicitedNode is the solicited-node group of addr (RFC 4291 Section 2.7.1).
func ndSolicitedNode(addr netip.Addr) netip.Addr {
	a := addr.As16()
	return netip.AddrFrom16([16]byte{0: 0xff, 1: 0x02, 11: 1, 12: 0xff, 13: a[13], 14: a[14], 15: a[15]})
}

func ndRouterSolicit(options ...[]byte) []byte {
	return ndMessage(ndTypeRouterSolicit, 0, nil, options)
}

func ndSolicit(target netip.Addr, options ...[]byte) []byte {
	return ndMessage(ndTypeNeighborSolicit, 0, target.AsSlice(), options)
}

func ndAdvert(flags uint8, target netip.Addr, options ...[]byte) []byte {
	return ndMessage(ndTypeNeighborAdvert, flags, target.AsSlice(), options)
}

func ndRedirect(target, destination netip.Addr, options ...[]byte) []byte {
	return ndMessage(ndTypeRedirect, 0, slices.Concat(target.AsSlice(), destination.AsSlice()), options)
}

// ndMessage is a Neighbor Discovery message whose Reserved word opens with
// flags, followed by its addresses and options.
func ndMessage(kind, flags uint8, addresses []byte, options [][]byte) []byte {
	return slices.Concat([]byte{kind, 0, 0, 0, flags, 0, 0, 0}, addresses, slices.Concat(options...))
}

// ndReserve fills the 32-bit Reserved word of icmp with ones, except the bits
// keep names, which the message defines.
func ndReserve(icmp []byte, keep uint8) []byte {
	icmp[4] |= ^keep
	icmp[5], icmp[6], icmp[7] = 0xff, 0xff, 0xff
	return icmp
}

// ndRouterFields is the fixed part of a Router Advertisement.
type ndRouterFields struct {
	hopLimit  uint8
	flags     uint8
	lifetime  uint16
	reachable uint32 // milliseconds
	retrans   uint32 // milliseconds
}

func ndRouterAdvert(fields ndRouterFields, options ...[]byte) []byte {
	fixed := make([]byte, 16)
	fixed[0], fixed[4], fixed[5] = ndTypeRouterAdvert, fields.hopLimit, fields.flags
	binary.BigEndian.PutUint16(fixed[6:8], fields.lifetime)
	binary.BigEndian.PutUint32(fixed[8:12], fields.reachable)
	binary.BigEndian.PutUint32(fixed[12:16], fields.retrans)
	return slices.Concat(fixed, slices.Concat(options...))
}

func ndLinkLayer(kind uint8, mac net.HardwareAddr) []byte {
	return append([]byte{kind, 1}, mac...)
}

func ndPrefixInfo(prefix netip.Prefix, flags uint8, valid, preferred uint32) []byte {
	option := make([]byte, 16, 32)
	option[0], option[1], option[2], option[3] = ndOptPrefix, 4, uint8(prefix.Bits()), flags
	binary.BigEndian.PutUint32(option[4:8], valid)
	binary.BigEndian.PutUint32(option[8:12], preferred)
	return append(option, prefix.Addr().AsSlice()...)
}

func ndMTU(mtu uint32) []byte {
	return binary.BigEndian.AppendUint32([]byte{ndOptMTU, 1, 0, 0}, mtu)
}

// ndRedirected is a Redirected Header option holding an echo request from src
// to dst, the packet the redirect is about.
func ndRedirected(src, dst netip.Addr) []byte {
	return slices.Concat([]byte{ndOptRedirected, 7, 0, 0, 0, 0, 0, 0},
		ndIPv6Header(src, dst, ndProtoICMPv6, 64, 8), []byte{ndTypeEchoRequest, 0, 0, 0, 0, 1, 0, 1})
}

// ndUnknown is an option of a type the kernel does not recognize.
func ndUnknown() []byte { return []byte{ndOptUnknown, 1, 0xde, 0xad, 0xbe, 0xef, 0xde, 0xad} }

// advertise sends one Router Advertisement from router to all nodes and waits
// until the kernel has taken it.
func (b *ndBench) advertise(router ndStation, fields ndRouterFields, options ...[]byte) {
	b.t.Helper()
	b.send(b.packet(router, ndAllNodes, ndRouterAdvert(fields, options...)))
	b.settle()
}

// learnRouter makes router a default router of the host, its link-layer
// address known.
func (b *ndBench) learnRouter(router ndStation) {
	b.t.Helper()
	b.advertise(router, ndRouterFields{lifetime: 1800}, ndLinkLayer(ndOptSourceLLA, router.mac))
	if !b.hasDefaultRouter(router.addr) {
		b.t.Fatalf("the host did not take %s as a default router, it holds %v", router.addr, b.defaultRouters())
	}
}

// ---- traffic of Ze's own host stack ----

// dial opens a UDP socket to dst. The kernel caches the route on it.
func (b *ndBench) dial(dst netip.Addr) net.Conn {
	b.t.Helper()
	conn, err := (&net.Dialer{}).DialContext(b.t.Context(), "udp6", netip.AddrPortFrom(dst, 4789).String())
	if err != nil {
		b.t.Fatalf("open a UDP socket to %s: %v", dst, err)
	}
	b.t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func (b *ndBench) write(conn net.Conn) {
	b.t.Helper()
	if _, err := conn.Write([]byte("ze")); err != nil {
		b.t.Fatalf("send a datagram to %s: %v", conn.RemoteAddr(), err)
	}
}

// ndDatagramTo matches a UDP datagram to dst.
func ndDatagramTo(dst netip.Addr) func(*ndFrame) bool {
	return func(f *ndFrame) bool { return f.nextHeader == ndProtoUDP && f.dst == dst }
}

// ndSolicitationFor matches a Neighbor Solicitation for target.
func ndSolicitationFor(target netip.Addr) func(*ndFrame) bool {
	return func(f *ndFrame) bool { return f.concerns(ndTypeNeighborSolicit, target) }
}

// ndAdvertisementFor matches a Neighbor Advertisement for target.
func ndAdvertisementFor(target netip.Addr) func(*ndFrame) bool {
	return func(f *ndFrame) bool { return f.concerns(ndTypeNeighborAdvert, target) }
}

// datagramTo sends one datagram to dst from a new socket and answers the frame
// it left in.
func (b *ndBench) datagramTo(dst netip.Addr) ndFrame {
	b.t.Helper()
	b.drain()
	b.write(b.dial(dst))
	return b.await("datagram to "+dst.String(), ndDatagramTo(dst))
}

// requireFirstHop fails unless a datagram to dst leaves for mac, which is the
// next hop the kernel chose, seen on the wire.
func (b *ndBench) requireFirstHop(when string, dst netip.Addr, mac net.HardwareAddr) {
	b.t.Helper()
	if frame := b.datagramTo(dst); !bytes.Equal(frame.ethDst, mac) {
		b.t.Errorf("%s: a datagram to %s left for %s, want %s", when, dst, frame.ethDst, mac)
	}
}

// solicitationFor sends a datagram to dst, whose link-layer address the kernel
// does not know, and answers the Neighbor Solicitation it sends for dst itself.
// The kernel solicits dst only when it holds dst on-link: for any other
// destination the datagram leaves for a router, which fails the test.
func (b *ndBench) solicitationFor(when string, dst netip.Addr) ndFrame {
	b.t.Helper()
	b.drain()
	b.write(b.dial(dst))
	frame := b.await(when+": solicitation for "+dst.String(), func(f *ndFrame) bool {
		return ndSolicitationFor(dst)(f) || ndDatagramTo(dst)(f)
	})
	if !frame.is(ndTypeNeighborSolicit) {
		b.t.Fatalf("%s: a datagram to %s left for %s, want the kernel to resolve %s itself", when, dst, frame.ethDst, dst)
	}
	return frame
}
