// Design: docs/architecture/testing/interop.md -- BGP over the ports of a real VPP
// Overview: vppifacebgp.go -- the table that names these proofs
// Related: vppifacebgpcheck.go -- the states these steps wait for
// Related: internal/plugins/iface/vpp/wireguard_routes.go -- the routes to WireGuard peers

package testdeployment

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// bgpTunnel is one tunnel between VPP and FRR, over the port. net is the first
// three octets of its network: the router is .1 there and FRR .9.
type bgpTunnel struct {
	name string // the interface of Ze, and its Linux device
	far  string // the device of FRR
	// settings are the parameters of Ze's encapsulation block beside its ends.
	settings string
	kind     string
	link     string // the arguments of ip link add beside the ends
	net      string
	device   string // the kind of the Linux device VPP makes
}

func (t *bgpTunnel) address() string { return t.net + ".1/24" }

// The WireGuard interface of Ze and that of FRR, and the link types of a TUN and
// a TAP. The kernel makes gre0 and tunl0 by itself in each namespace, so no
// tunnel here has such a name.
const (
	bgpOverWireguard    = "wgtun0"
	bgpOverWireguardFar = "wg-ze"

	linkTUN = "none"
	linkTAP = "ether"
)

var bgpTunnels = []bgpTunnel{
	{name: "gretun0", far: "gre-ze", kind: "gre", link: "type gre ttl 64", net: "198.18.81", device: linkTUN},
	{name: "ipiptun0", far: "ipip-ze", kind: "ipip", link: "type ipip ttl 64", net: "198.18.82", device: linkTUN},
	{name: "vxtun0", far: "vxlan-ze", kind: "vxlan", settings: " vni 300;", link: "type vxlan id 300 dstport 4789", net: "198.18.84", device: linkTAP},
}

// The WireGuard network. FRR holds two addresses of each family, one in each
// half of the prefix, because allowed-ips of 0.0.0.0/0 give Ze a route for each
// half.
const (
	bgpOverWireguard4    = "198.18.83.1"
	bgpOverWireguard6    = "2001:db8:83::1"
	bgpOverWireguardNet6 = "2001:db8:83::/64"

	bgpOverWireguardLow4  = "198.18.83.9"
	bgpOverWireguardHigh4 = "198.18.83.200"
	bgpOverWireguardLow6  = "2001:db8:83::9"
	bgpOverWireguardHigh6 = "2001:db8:83:0:8000::9"

	bgpOverWireguardLowHalf4  = "198.18.83.0/25"
	bgpOverWireguardHighHalf4 = "198.18.83.128/25"
	bgpOverWireguardLowHalf6  = "2001:db8:83::/65"
	bgpOverWireguardHighHalf6 = "2001:db8:83:0:8000::/65"

	// fibSourceWireguard is the FIB source of Ze's routes to WireGuard peers.
	fibSourceWireguard = "ze-wireguard"

	// WireGuard makes new keys by itself 120 seconds after a handshake. A
	// handshake younger than bgpHandshakeYoung leaves time to judge a commit
	// before bgpHandshakeOld.
	bgpHandshakeYoung = 60
	bgpHandshakeOld   = 110
)

var (
	bgpOverWireguardLow  = []string{bgpOverWireguardLow4 + "/32", bgpOverWireguardLow6 + "/128"}
	bgpOverWireguardHigh = []string{bgpOverWireguardHigh4 + "/32", bgpOverWireguardHigh6 + "/128"}
	bgpOverWireguardEach = slices.Concat(bgpOverWireguardLow, bgpOverWireguardHigh)
	bgpOverWireguardAny  = []string{"0.0.0.0/0", "::/0"}
	bgpOverWireguardHalf = []string{bgpOverWireguardLowHalf4, bgpOverWireguardHighHalf4, bgpOverWireguardLowHalf6, bgpOverWireguardHighHalf6}
	bgpOverWireguardFars = []string{bgpOverWireguardLow4, bgpOverWireguardHigh4, bgpOverWireguardLow6, bgpOverWireguardHigh6}
)

// bgpTunnelPeers has one session over each tunnel, and both families over
// WireGuard. Each side opens some, and every packet has a TTL of 1. The two over
// WireGuard are last, IPv6 at the end.
var bgpTunnelPeers = []bgpPeer{
	{name: "gre4", local: "198.18.81.1", remote: "198.18.81.9", dials: true, oneHop: true},
	{name: "ipip4", local: "198.18.82.1", remote: "198.18.82.9", oneHop: true},
	{name: "vxlan4", local: "198.18.84.1", remote: "198.18.84.9", oneHop: true},
	{name: "wg4", local: bgpOverWireguard4, remote: bgpOverWireguardLow4, dials: true, oneHop: true},
	{name: "wg6", local: bgpOverWireguard6, remote: bgpOverWireguardLow6, oneHop: true},
}

// bgpFarPeer is a neighbor on the loopback of FRR, outside every network of
// Ze's interfaces.
var bgpFarPeer = bgpPeer{name: "far4", local: bgpSide4, remote: "198.18.99.9", dials: true, far: true}

// inNeighbor runs shell commands with the tools of the VPP image in the network
// namespace of FRR, whose own ip command makes no tunnel.
func (l *bgpLab) inNeighbor(what string, commands ...string) error {
	_, err := l.borrow(what, interoplab.OneShotContainer{
		Image: l.Image, Network: joined(bgpContainerNetwork, l.neighbor),
		Arguments: []string{dockerPlatformFlag, l.Platform, entrypointFlag, "sh"},
		Command:   []string{runScript, strings.Join(commands, "\n")},
	})
	return err
}

// wireguardTool runs a shell command that needs wg in the namespace of FRR. The
// scratch directory of the scenario is /lab there.
func (l *bgpLab) wireguardTool(what, command string) (string, error) {
	return l.borrow(what, interoplab.OneShotContainer{
		Image: wireguardImage, Network: joined(bgpContainerNetwork, l.neighbor),
		Mounts:    []interoplab.Mount{{Source: l.work, Target: "/lab", ReadOnly: true}},
		Arguments: []string{entrypointFlag, "sh"},
		Command:   []string{runScript, command},
	})
}

// bgpKeys is one WireGuard key pair, as text. It protects nothing: it lives as
// long as the containers of the scenario.
type bgpKeys struct{ private, public string }

func newBGPKeys() (bgpKeys, error) {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return bgpKeys{}, fmt.Errorf("make a WireGuard key: %w", err)
	}
	return bgpKeys{
		private: base64.StdEncoding.EncodeToString(key.Bytes()),
		public:  base64.StdEncoding.EncodeToString(key.PublicKey().Bytes()),
	}, nil
}

// bgpTunnelProof is the lab with the keys of its WireGuard tunnel.
type bgpTunnelProof struct {
	*bgpLab
	router bgpKeys
	far    bgpKeys
}

// bgpTunnelSetup is one configuration of the scenario.
type bgpTunnelSetup struct {
	lcp string
	// allowed is the allowed-ips of the WireGuard peer. Empty means no peer.
	allowed []string
	// addresses are those of the WireGuard interface. Empty means no interface.
	addresses []string
	static    string
	extra     string
	peers     []bgpPeer
}

func (t *bgpTunnelProof) config(setup *bgpTunnelSetup) string {
	entries := []string{
		bgpEthernet(bgpPort, bgpPortVPP, bgpPortUnit),
		bgpEthernet(bgpSide, bgpSideVPP, bgpUnit("", bgpSide4+"/24", bgpSide6+"/64")),
		setup.extra,
	}
	for i := range bgpTunnels {
		one := &bgpTunnels[i]
		entries = append(entries, bgpEntry("tunnel", one.name, joined("        encapsulation {\n            ", one.kind,
			" { local { ip ", bgpPort4, "; } remote { ip ", bgpNeighbor4, "; }", one.settings, " }\n        }\n"),
			bgpUnit("", one.address())))
	}
	if len(setup.addresses) > 0 {
		peer := ""
		if len(setup.allowed) > 0 {
			peer = joined("        peer neighbor {\n            public-key \"", t.far.public, "\";\n            endpoint { ip ",
				bgpNeighbor4, "; port 51820; }\n            allowed-ips [ ", strings.Join(setup.allowed, " "), " ];\n        }\n")
		}
		entries = append(entries, bgpEntry("wireguard", bgpOverWireguard, "        listen-port 51820;\n        source-address "+bgpPort4+";\n        private-key \"",
			t.router.private, "\";\n", peer, bgpUnit("", setup.addresses...)))
	}
	text := joined(bgpVPPBlock(setup.lcp), bgpInterfaces(entries...), setup.static)
	if len(setup.peers) == 0 {
		return text
	}
	return joined(text, bgpBlock(setup.peers...))
}

// makeFar gives FRR the other end of each tunnel. The devices stay when VPP
// restarts, because they are bound to no cable.
func (t *bgpTunnelProof) makeFar() error {
	if err := t.writeInput("wg.key", t.far.private); err != nil {
		return err
	}
	commands := make([]string, 0, 3*len(bgpTunnels)+1)
	for i := range bgpTunnels {
		one := &bgpTunnels[i]
		commands = append(commands,
			joined("ip link add ", one.far, " ", one.link, " local ", bgpNeighbor4, " remote ", bgpPort4),
			joined("ip addr add ", one.net, ".9/24 dev ", one.far), joined("ip link set ", one.far, " up"))
	}
	commands = append(commands, "ip link add "+bgpOverWireguardFar+" type wireguard")
	if err := t.inNeighbor("give FRR its tunnels", commands...); err != nil {
		return err
	}
	if _, err := t.wireguardTool("give FRR its WireGuard peer", joined("wg set ", bgpOverWireguardFar,
		" listen-port 51820 private-key /lab/wg.key peer ", t.router.public, " allowed-ips 0.0.0.0/0,::/0 endpoint ",
		bgpPort4, ":51820")); err != nil {
		return err
	}
	const device = " dev " + bgpOverWireguardFar
	// Add the high IPv6 address before the BGP peer's low address: Linux IPv6
	// source-address selection prefers the most recently added address in a
	// prefix, so FRR connects from bgpOverWireguardLow6 (2001:db8:83::9).
	// Also assign an IPv6 link-local address: Linux WireGuard devices carry no
	// MAC and do not auto-generate fe80::, and FRR requires a link-local
	// address on a single-hop IPv6 eBGP interface (RFC 2545 nexthop_set).
	return t.inNeighbor("start the WireGuard device of FRR",
		"ip addr add "+bgpOverWireguardLow4+"/24"+device, "ip addr add "+bgpOverWireguardHigh4+"/24"+device,
		"ip addr add fe80::9/64"+device+" nodad",
		"ip addr add "+bgpOverWireguardHigh6+"/64"+device+" nodad", "ip addr add "+bgpOverWireguardLow6+"/64"+device+" nodad",
		"ip link set "+bgpOverWireguardFar+" up")
}

// linuxKind wants a device of that kind, which tells a TUN from a TAP.
func (l *bgpLab) linuxKind(device, kind string) bgpState {
	return func() string {
		links, err := l.links()
		if err != nil {
			return err.Error()
		}
		if got := links[device].Kind; got != kind {
			return joined("the Linux device ", device, " has the link type ", strconv.Quote(got), ", want ", kind)
		}
		return ""
	}
}

// peerRoutes wants a route of Ze to a WireGuard peer for each prefix, or for
// none when held is false.
func (t *bgpTunnelProof) peerRoutes(held bool, prefixes ...string) bgpState {
	return func() string {
		for _, prefix := range prefixes {
			if pending := t.routeHeld(prefix, fibSourceWireguard, held)(); pending != "" {
				return pending
			}
		}
		return ""
	}
}

// nextHopsUnheld wants the next hop of each route to be an address FRR does not
// hold. The packets that then arrive show that VPP needs no such address.
func (t *bgpTunnelProof) nextHopsUnheld(prefixes ...string) bgpState {
	return func() string {
		for _, prefix := range prefixes {
			output, err := t.fib(prefix)
			if err != nil {
				return err.Error()
			}
			hops, _ := vppFIBSourceNextHops(output, prefix, fibSourceWireguard)
			if len(hops) != 1 {
				return joined("the route of Ze for ", prefix, " has ", strconv.Itoa(len(hops)), " next hops, want 1")
			}
			if slices.Contains(bgpOverWireguardFars, hops[0]) {
				return joined("the route of Ze for ", prefix, " has the next hop ", hops[0], ", which FRR holds")
			}
		}
		return ""
	}
}

// arrives wants packets of the host to reach each address through WireGuard, and
// their answers to come back.
func (t *bgpTunnelProof) arrives(addresses ...string) []bgpState {
	states := make([]bgpState, 0, 2*len(addresses))
	for _, address := range addresses {
		states = append(states, t.forwards(address), t.counts(received(t.neighbor, bgpOverWireguardFar), true, t.host, address))
	}
	return states
}

// proveOverTunnel runs BGP over each kind of tunnel, and forwards packets of the
// host to a WireGuard peer with each form of allowed-ips, through every change
// that adds or removes a route to the peer. Then a new VPP does it with no Linux
// side at all.
func (l *bgpLab) proveOverTunnel() error {
	router, err := newBGPKeys()
	if err != nil {
		return err
	}
	far, err := newBGPKeys()
	if err != nil {
		return err
	}
	proof := &bgpTunnelProof{bgpLab: l, router: router, far: far}
	if err := l.startLab(); err != nil {
		return err
	}
	if err := proof.makeFar(); err != nil {
		return err
	}
	both := []string{bgpOverWireguard4 + "/24", bgpOverWireguard6 + "/64"}
	each := bgpTunnelSetup{allowed: bgpOverWireguardEach, addresses: both, peers: bgpTunnelPeers}
	if err := l.startZe(proof.config(&each)); err != nil {
		return err
	}
	devices := []bgpState{l.portHolds(), l.linuxHolds(bgpOverWireguard, both...), l.linuxKind(bgpOverWireguard, linkTUN)}
	for i := range bgpTunnels {
		one := &bgpTunnels[i]
		devices = append(devices, l.linuxHolds(one.name, one.address()), l.linuxKind(one.name, one.device))
	}
	works := []bgpState{l.established(bgpTunnelPeers...), l.silent(codePair, codeListenerDown)}
	if err := l.prove(
		bgpStep{name: "each tunnel has a Linux side of its kind, beside that of the port", states: devices},
		bgpStep{name: "BGP is up over each tunnel, with a TTL of 1", states: works},
		bgpStep{name: "packets of another port reach each address of the WireGuard peer", states: append(
			[]bgpState{proof.peerRoutes(true, bgpOverWireguardEach...)}, proof.arrives(bgpOverWireguardFars...)...)},
	); err != nil {
		return err
	}
	if err := proof.keepsPeer(&each); err != nil {
		return err
	}
	if err := proof.changePeerRoutes(both); err != nil {
		return err
	}

	apart := each
	apart.lcp, apart.peers = "    lcp { enabled false; }\n", nil
	apartAny := apart
	apartAny.allowed = bgpOverWireguardAny
	return l.prove(
		bgpStep{name: "a new VPP without the Linux control plane forwards to the peer too", act: func() error {
			l.stopZe()
			if err := l.restartVPP(true); err != nil {
				return err
			}
			return l.startZe(proof.config(&apart))
		}, states: append([]bgpState{
			proof.peerRoutes(true, bgpOverWireguardEach...), l.paired(bgpSideVPP, false), l.linuxLacks(bgpPort, bgpOverWireguard),
		}, proof.arrives(bgpOverWireguardFars...)...)},
		bgpStep{name: "so it does with allowed-ips that hold everything",
			act: func() error { return l.commit(proof.config(&apartAny)) }, states: append([]bgpState{
				proof.peerRoutes(true, bgpOverWireguardHalf...), proof.peerRoutes(false, bgpOverWireguardEach...),
			}, proof.arrives(bgpOverWireguardFars...)...)},
	)
}

// changePeerRoutes takes the routes to the WireGuard peer through each change of
// the configuration that adds or removes one.
func (t *bgpTunnelProof) changePeerRoutes(both []string) error {
	apply := func(setup *bgpTunnelSetup) func() error {
		return func() error { return t.commit(t.config(setup)) }
	}
	works := []bgpState{t.established(bgpTunnelPeers...), t.silent(codePair, codeListenerDown)}
	open := bgpTunnelSetup{allowed: bgpOverWireguardAny, addresses: both, peers: bgpTunnelPeers}
	static := open
	static.static = bgpStaticRoute(bgpOverWireguardHighHalf4, bgpNeighbor4)
	low := bgpTunnelSetup{allowed: bgpOverWireguardLow, addresses: both, peers: bgpTunnelPeers}
	without6 := low
	without6.addresses, without6.peers = both[:1], bgpTunnelPeers[:4]
	unpeered := without6
	unpeered.allowed, unpeered.peers = nil, bgpTunnelPeers[:3]
	removed := unpeered
	removed.addresses = nil

	return t.prove(
		bgpStep{name: "allowed-ips that hold everything give a route for each half of the prefix", act: apply(&open),
			states: slices.Concat([]bgpState{
				t.peerRoutes(true, bgpOverWireguardHalf...), t.peerRoutes(false, bgpOverWireguardEach...), t.nextHopsUnheld(bgpOverWireguardHalf...),
			}, t.arrives(bgpOverWireguardFars...), works)},
		bgpStep{name: "a static route for one half wins while it exists", act: apply(&static), states: []bgpState{
			t.routeWins(bgpOverWireguardHighHalf4, VPPFIBSourceName), t.peerRoutes(true, bgpOverWireguardHalf...),
			t.forwards(bgpOverWireguardHigh4), t.counts(received(t.neighbor, bgpOverWireguardFar), false, t.host, bgpOverWireguardHigh4),
		}},
		bgpStep{name: "the route to the peer is used again without it", act: apply(&open), states: append([]bgpState{
			t.routeWins(bgpOverWireguardHighHalf4, fibSourceWireguard),
		}, t.arrives(bgpOverWireguardHigh4)...)},
		bgpStep{name: "a restart of Ze with narrower allowed-ips leaves only the routes they need",
			act: func() error { return t.restartZe(t.config(&low)) }, states: slices.Concat([]bgpState{
				t.peerRoutes(true, bgpOverWireguardLow...), t.peerRoutes(false, bgpOverWireguardHalf...), t.peerRoutes(false, bgpOverWireguardHigh...),
			}, t.arrives(bgpOverWireguardLow4, bgpOverWireguardLow6), works)},
		bgpStep{name: "the routes of a family go with its address", act: apply(&without6), states: append([]bgpState{
			t.peerRoutes(true, bgpOverWireguardLow4+"/32"), t.peerRoutes(false, bgpOverWireguardLow6+"/128"),
		}, t.arrives(bgpOverWireguardLow4)...)},
		bgpStep{name: "the routes to a peer go with it", act: apply(&unpeered), states: []bgpState{
			t.peerRoutes(false, bgpOverWireguardLow...), t.linuxHolds(bgpOverWireguard, both[0]),
		}},
		bgpStep{name: "a peer that comes back has its routes again", act: apply(&low), states: append([]bgpState{
			t.peerRoutes(true, bgpOverWireguardLow...),
		}, t.arrives(bgpOverWireguardLow4, bgpOverWireguardLow6)...)},
		bgpStep{name: "the routes to the peers go with the interface", act: apply(&removed), states: []bgpState{
			t.peerRoutes(false, bgpOverWireguardLow...), t.linuxLacks(bgpOverWireguard), t.established(bgpTunnelPeers[:3]...),
		}},
	)
}

// keepsPeer commits a change beside the WireGuard interface, and wants VPP to
// keep the peer. A peer that VPP gets again has no keys, so its next packet
// takes a new handshake. It then restarts Ze, which compares the peer it wants
// with the one VPP reports, and records whether that peer was kept: Ze may
// write a peer again when VPP reports it in another form.
func (t *bgpTunnelProof) keepsPeer(setup *bgpTunnelSetup) error {
	marked := *setup
	marked.extra = bgpExtraEntry
	before, err := t.youngHandshake()
	if err != nil {
		return err
	}
	const step = "a commit beside the WireGuard interface keeps its peer"
	if err := t.prove(bgpStep{name: "a commit adds a dummy beside the WireGuard interface",
		act: func() error { return t.commit(t.config(&marked)) }, states: append([]bgpState{
			t.linuxHolds(bgpExtra, bgpExtra4),
		}, t.arrives(bgpOverWireguardLow4)...)}); err != nil {
		return err
	}
	kept, err := t.keptSince(before)
	if err != nil {
		return err
	}
	switch kept {
	case peerKept:
		t.pass(step)
	case peerReplaced:
		return &bgpUnmet{step: step, pending: "WireGuard made a new handshake long before its keys were old"}
	case peerUndecided:
		return errors.New("the lab: the keys of WireGuard grew old before the step ended, so the new handshake proves nothing")
	default:
		return errors.New("the lab: the handshake of WireGuard was not judged")
	}

	if before, err = t.youngHandshake(); err != nil {
		return err
	}
	if err := t.prove(bgpStep{name: "packets reach the WireGuard peer after a restart of Ze",
		act:    func() error { return t.restartZe(t.config(&marked)) },
		states: append([]bgpState{t.peerRoutes(true, bgpOverWireguardEach...)}, t.arrives(bgpOverWireguardFars...)...)}); err != nil {
		return err
	}
	if kept, err = t.keptSince(before); err != nil {
		return err
	}
	switch kept {
	case peerKept:
		t.measured("a restart of Ze kept the WireGuard peer in VPP")
	case peerReplaced:
		t.measured("a restart of Ze gave VPP the WireGuard peer again")
	case peerUndecided:
		t.measured("whether a restart of Ze keeps the WireGuard peer in VPP is unknown: the restart took too long")
	default:
		return errors.New("the lab: the handshake of WireGuard was not judged")
	}
	return nil
}

// bgpPeerFate is what became of the WireGuard peer VPP had. The zero value is no
// answer.
type bgpPeerFate uint8

const (
	peerKept bgpPeerFate = iota + 1
	// peerReplaced is a peer that VPP was given again.
	peerReplaced
	// peerUndecided means that WireGuard may have made new keys by itself.
	peerUndecided
)

// handshake answers when FRR last made keys with VPP, and the time now, both in
// seconds of the clock of the containers.
func (t *bgpTunnelProof) handshake() (at, now uint64, err error) {
	output, err := t.wireguardTool("read the WireGuard handshake",
		joined("wg show ", bgpOverWireguardFar, " latest-handshakes; date +%s"))
	if err != nil {
		return 0, 0, err
	}
	return decodeHandshake(output)
}

// youngHandshake sends packets until the last handshake is young, and answers
// when it was.
func (t *bgpTunnelProof) youngHandshake() (uint64, error) {
	var at uint64
	err := t.await("the keys of WireGuard are new", func() string {
		if _, err := t.ping(t.host, bgpOverWireguardLow4); err != nil {
			return err.Error()
		}
		made, now, err := t.handshake()
		if err != nil {
			return err.Error()
		}
		if now >= made+bgpHandshakeYoung {
			return "the last handshake of WireGuard is too old to judge a change by"
		}
		at = made
		return ""
	})
	if err != nil {
		return 0, labFault(err)
	}
	return at, nil
}

// keptSince reports what became of the peer of the handshake at before.
func (t *bgpTunnelProof) keptSince(before uint64) (bgpPeerFate, error) {
	at, _, err := t.handshake()
	if err != nil {
		return 0, err
	}
	return peerFate(before, at), nil
}

// peerFate compares two handshakes. A new one is the work of Ze only when it is
// too early for WireGuard to have made new keys by itself.
func peerFate(before, at uint64) bgpPeerFate {
	if at == before {
		return peerKept
	}
	if at < before+bgpHandshakeOld {
		return peerReplaced
	}
	return peerUndecided
}

// decodeHandshake reads the answer of `wg show <device> latest-handshakes` for
// one peer, followed by the time. No handshake is an error: its time would read
// as a very old one.
func decodeHandshake(output string) (at, now uint64, err error) {
	fields := strings.Fields(output)
	if len(fields) != 3 {
		return 0, 0, errors.New("WireGuard did not report exactly one peer: " + strings.TrimSpace(output))
	}
	if at, err = strconv.ParseUint(fields[1], 10, 64); err != nil {
		return 0, 0, fmt.Errorf("read the time of the WireGuard handshake: %w", err)
	}
	if at == 0 {
		return 0, 0, errors.New("WireGuard completed no handshake")
	}
	if now, err = strconv.ParseUint(fields[2], 10, 64); err != nil {
		return 0, 0, fmt.Errorf("read the time of the containers: %w", err)
	}
	return at, now, nil
}

// proveFarNeighbor gives Ze a neighbor that VPP has a route to and Linux has
// not. The finding names it, and the two blocks of its fix bring the session.
func (l *bgpLab) proveFarNeighbor() error {
	config := func(fib string) string {
		return joined(bgpVPPBlockWith("", fib), bgpInterfaces(bgpEthernet(bgpPort, bgpPortVPP, bgpPortUnit), bgpSideEntry),
			bgpStaticRoute("198.18.99.0/24", bgpNeighbor4), bgpBlock(bgpFarPeer))
	}
	if err := l.startLab(); err != nil {
		return err
	}
	if err := l.ip(l.neighbor, joined("addr replace ", bgpFarPeer.remote, "/32 dev lo")); err != nil {
		return err
	}
	if err := l.startZe(config("vpp { }")); err != nil {
		return err
	}
	return l.prove(
		bgpStep{name: "Ze names the neighbor that Linux has no route to, and the two blocks that give it one", states: []bgpState{
			l.portHolds(), l.forwards(bgpFarPeer.remote),
			l.reports(zeDiagnostic{Code: codeHostRoutes, Severity: severityWarning}, bgpFarPeer.remote),
			l.fixNames(codeHostRoutes, "set fib vpp", "set fib kernel"),
		}},
		bgpStep{name: "with both blocks the session is up and Ze reports nothing",
			act:    func() error { return l.commit(config("vpp { }\n    kernel { }")) },
			states: []bgpState{l.established(bgpFarPeer), l.silent(codeHostRoutes, codeListenerDown)}},
	)
}

// fixNames wants each finding of the code to have the words in its fix.
func (l *bgpLab) fixNames(code string, words ...string) bgpState {
	return func() string {
		found, err := l.findings(code)
		if err != nil {
			return err.Error()
		}
		if len(found) == 0 {
			return joined("Ze has no finding of ", code)
		}
		for i := range found {
			for _, word := range words {
				if !strings.Contains(found[i].Fix, word) {
					return joined("the fix of ", code, " does not name ", strconv.Quote(word), ": ", found[i].Fix)
				}
			}
		}
		return ""
	}
}
