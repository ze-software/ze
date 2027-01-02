//go:build integration && linux

// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- the forward entry and the delivery entry, which a tunnel with one prefix on both sides does not have
// Related: every_address_lab_integration_linux_test.go -- the lab, the places where a packet is seen, and the table
// Related: child.go -- appendChildOutboundForwardPolicy and appendChildDeliveryPolicy, which leave their entry out
// Related: tunnel_hold_outside_integration_linux_test.go -- TestUnnamedTunnelThatIsUp, the packets that another tunnel brings

package engine

import (
	"testing"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
)

const (
	everyLANPrefix = "10.2.0.0/24"
	everyAnyNet6   = "::/0"

	// everyPeerRank is the policy-priority of the peer. The entries of the operator come before.
	everyPeerRank    = 2000
	everyLANRank     = 900
	everyAnswersRank = 901
)

// The packets inside IPv4. fragmentHostAddress is the LAN host, fragmentRouterAddress the
// address of Ze on the LAN, and sadSelInnerRemote a host behind the far end. espPolZeOuter and
// espPolPeerOuter are the two ends of the WAN link.
var (
	everyHostToFar      = everyPacket{"a LAN host to a host behind the tunnel", everyFromLAN, fragmentHostAddress, sadSelInnerRemote, everyWAN}
	everyHostToInternet = everyPacket{"a LAN host to the Internet", everyFromLAN, fragmentHostAddress, everyInternet, everyWAN}
	everyFarToHost      = everyPacket{"brought by the tunnel, for a LAN host", everyFromFar, sadSelInnerRemote, fragmentHostAddress, everyUnspecified}
	everyZeToHost       = everyPacket{"Ze to a LAN host", everyFromZe, fragmentRouterAddress, fragmentHostAddress, everyLAN}
	everyHostToZe       = everyPacket{"a LAN host to Ze, in the clear", everyFromLAN, fragmentHostAddress, fragmentRouterAddress, everyZe}
	everyZeToFar        = everyPacket{"Ze to a host behind the tunnel", everyFromZe, fragmentRouterAddress, sadSelInnerRemote, everyWAN}
	everyFarToZe        = everyPacket{"brought by the tunnel, for Ze", everyFromFar, sadSelInnerRemote, fragmentRouterAddress, everyUnspecified}
	everyWANToZe        = everyPacket{"the WAN to Ze, in the clear", everyFromWAN, espPolPeerOuter, espPolZeOuter, everyZe}
	everyZeToWAN        = everyPacket{"Ze to the WAN", everyFromZe, espPolZeOuter, espPolPeerOuter, everyWAN}
	everyForgedToHost   = everyPacket{"the WAN to a LAN host, in the clear, with a source behind the tunnel", everyFromWAN, sadSelInnerRemote, fragmentHostAddress, everyLAN}
)

// The same packets inside IPv6, and the neighbor messages of the LAN. The router on the WAN and
// the host behind the tunnel have one address.
var (
	everyHostToFar6    = everyPacket{"IPv6, a LAN host to a host behind the tunnel", everyFromLAN, fragmentIPv6HostAddress, fragmentIPv6PeerAddress, everyWAN}
	everyFarToHost6    = everyPacket{"IPv6, brought by the tunnel, for a LAN host", everyFromFar, fragmentIPv6PeerAddress, fragmentIPv6HostAddress, everyUnspecified}
	everyZeToHost6     = everyPacket{"IPv6, Ze to a LAN host", everyFromZe, fragmentIPv6RouterAddress, fragmentIPv6HostAddress, everyLAN}
	everyHostToZe6     = everyPacket{"IPv6, a LAN host to Ze, in the clear", everyFromLAN, fragmentIPv6HostAddress, fragmentIPv6RouterAddress, everyZe}
	everyZeToFar6      = everyPacket{"IPv6, Ze to a host behind the tunnel", everyFromZe, fragmentIPv6RouterAddress, fragmentIPv6PeerAddress, everyWAN}
	everyFarToZe6      = everyPacket{"IPv6, brought by the tunnel, for Ze", everyFromFar, fragmentIPv6PeerAddress, fragmentIPv6RouterAddress, everyUnspecified}
	everyWANToZe6      = everyPacket{"IPv6, the WAN to Ze, in the clear", everyFromWAN, fragmentIPv6PeerAddress, fragmentIPv6ZeAddress, everyZe}
	everyForgedToHost6 = everyPacket{"IPv6, the WAN to a LAN host, in the clear", everyFromWAN, fragmentIPv6PeerAddress, fragmentIPv6HostAddress, everyLAN}
	everyZeAsks6       = everyPacket{"IPv6, Ze asks for the link address of a LAN host", everyAsksForLAN, fragmentIPv6RouterAddress, fragmentIPv6HostAddress, everyLAN}
	everyHostAsks6     = everyPacket{"IPv6, a LAN host asks for the one of Ze, and Ze answers", everyAsksForZe, fragmentIPv6HostAddress, fragmentIPv6RouterAddress, everyLAN}
)

// everyFinals are the two values of `unmatched`.
var everyFinals = [...]dataplane.SPAction{dataplane.SPActionDiscard, dataplane.SPActionBypass}

// works is a row that an operator needs.
func (p *everyPacket) works(want everyPlace) everyRow {
	return everyRow{packet: p, want: want, needed: true}
}

// reads is a row that says what the code of Ze does, for a packet that is not dropped.
func (p *everyPacket) reads(want everyPlace) everyRow {
	return everyRow{packet: p, want: want}
}

// drops is a row that says that Ze drops the packet, and which counter rises.
func (p *everyPacket) drops(counter string) everyRow {
	return everyRow{packet: p, want: everyDropped, counter: counter}
}

// follows is the row of a packet that no entry of the tunnel names: `unmatched bypass` passes
// it, and `unmatched discard` drops it.
func (p *everyPacket) follows(final dataplane.SPAction, counter string) everyRow {
	if final == dataplane.SPActionBypass {
		return p.reads(p.open)
	}
	return p.drops(counter)
}

// everyCase is one configuration with one tunnel that is up, and its packets. The peer has no
// traffic-selector when local is empty.
type everyCase struct {
	name                          string
	ipv6, routed                  bool
	local, remote                 string
	answeredLocal, answeredRemote string
	policies                      map[string]ipsec.SPDPolicy
	rows                          func(final dataplane.SPAction) []everyRow
}

// run runs c under one value of `unmatched`. It requires that the order check of a commit
// takes the configuration.
func (c *everyCase) run(t *testing.T, final dataplane.SPAction) {
	t.Helper()
	rows := c.rows(final)
	lab := newEveryLab(t, c.ipv6)
	lab.control(t, rows)

	peer := holdPeer(t, "head-office", espPolPeerOuter, c.local, c.remote, everyPeerRank)
	if c.routed {
		lab.routeBased(t)
		peer.VTIBind = icmpForwardXFRMLink
	}
	cfg := &ipsec.IPsecConfig{
		Unmatched: final, Policies: c.policies,
		Peers: map[string]ipsec.SiteToSitePeer{peer.Name: peer},
	}
	if err := verifySPDOrder(cfg); err != nil {
		t.Errorf("a commit refuses this configuration: %v", err)
	}
	lab.configure(t, cfg)
	lab.bringUp(t, &peer, c.answeredLocal, c.answeredRemote)
	lab.measure(t, c.name+", unmatched "+unmatchedActionName(final), rows)
}

// everyRunAll runs each case under both values of `unmatched`.
func everyRunAll(t *testing.T, cases []everyCase) {
	t.Helper()
	for i := range cases {
		for _, final := range everyFinals {
			t.Run(cases[i].name+", unmatched "+unmatchedActionName(final), func(t *testing.T) { cases[i].run(t, final) })
		}
	}
}

// everyBypass is a `bypass` of the operator for every protocol and port.
func everyBypass(t *testing.T, name string, order uint32, direction ipsec.SPDDirection, local, remote string) ipsec.SPDPolicy {
	t.Helper()
	return ipsec.SPDPolicy{
		Name: name, Action: dataplane.SPActionBypass, Order: order, Direction: direction,
		LocalPrefix: mustCIDRNet(t, local), LocalPort: ipsec.AnyPort(),
		RemotePrefix: mustCIDRNet(t, remote), RemotePort: ipsec.AnyPort(),
	}
}

// everyLANStaysHere is the `bypass` between two addresses of the LAN.
func everyLANStaysHere(t *testing.T) map[string]ipsec.SPDPolicy {
	t.Helper()
	const name = "lan-stays-here"
	return map[string]ipsec.SPDPolicy{name: everyBypass(t, name, everyLANRank, ipsec.SPDDirBoth, everyLANPrefix, everyLANPrefix)}
}

// everyEqual10 is what happens to the packets of a tunnel with 10.0.0.0/8 on both sides.
// toInternet is the row of a packet that the tunnel does not name on one side.
func everyEqual10(final dataplane.SPAction, toInternet everyRow) []everyRow {
	return []everyRow{
		everyHostToFar.drops(transitDeliveryStatTmplMismatch),
		everyFarToHost.reads(everyTunnel),
		everyZeToHost.reads(everyTunnel),
		everyHostToZe.drops(transitDeliveryStatTmplMismatch),
		everyForgedToHost.drops(transitDeliveryStatTmplMismatch),
		everyZeToFar.works(everyTunnel),
		everyFarToZe.works(everyZe),
		toInternet,
		everyWANToZe.follows(final, inStepStatPolBlock),
		everyZeToWAN.follows(final, holdStatOutBlock),
	}
}

// TestTunnelForEveryAddressCutsTheLANOff PINS A DEFECT. Its rows "read in the code" are what Ze
// does today and not what an operator needs:
// plan/release/fixes/spec-ipsec-tunnel-for-every-address-drops-the-lan.md. That spec warns about
// such a tunnel and then refuses it at a commit. It changes no entry, so these rows stay true for
// a tunnel that a start brings up, or that the far end narrows to one prefix. A change that
// carries one of these packets has to turn its row round.
//
// VALIDATES: where each packet goes while a policy-based tunnel with one prefix on both sides is
// up. What a LAN host sends is dropped. What the tunnel brings for a LAN host goes back into the
// tunnel, and so does what Ze sends to its LAN. Ze takes no packet in the clear. Only Ze itself
// and the far end reach each other, which are the rows that have to work.
// PREVENTS: a message or a page that tells an operator something else than what his packets do.
//
// Method: the prefix is every IPv4 address, 10.0.0.0/8, or every IPv6 address. 10.0.0.0/8 comes
// once from the configuration and once from a far end that narrowed 0.0.0.0/0 to it. The tunnel
// comes up through recordInitiatorSelectors and createFirstChildSA. The lab decrypts what leaves
// in the tunnel with the key of the kernel, so a packet counts as carried only when it is that
// packet. For a drop the counter of its reason has to rise. Control: with no tunnel, under
// `unmatched bypass`, each packet in the clear is seen where it belongs.
//
//ze:guest-root
func TestTunnelForEveryAddressCutsTheLANOff(t *testing.T) {
	const mismatch = transitDeliveryStatTmplMismatch
	everyRunAll(t, []everyCase{
		{
			name: "0.0.0.0/0 twice, and no traffic-selector", answeredLocal: forwardAnyNet, answeredRemote: forwardAnyNet,
			rows: func(dataplane.SPAction) []everyRow {
				return []everyRow{
					everyHostToFar.drops(mismatch),
					everyHostToInternet.drops(mismatch),
					everyFarToHost.reads(everyTunnel),
					everyZeToHost.reads(everyTunnel),
					everyHostToZe.drops(mismatch),
					everyWANToZe.drops(mismatch),
					everyZeToWAN.reads(everyTunnel),
					everyForgedToHost.drops(mismatch),
					everyZeToFar.works(everyTunnel),
					everyFarToZe.works(everyZe),
				}
			},
		},
		{
			name: "10.0.0.0/8 twice", local: forwardHubSide, remote: forwardHubSide,
			answeredLocal: forwardHubSide, answeredRemote: forwardHubSide,
			rows: func(final dataplane.SPAction) []everyRow {
				return everyEqual10(final, everyHostToInternet.follows(final, sadSelStatNoPols))
			},
		},
		{
			name: "0.0.0.0/0 narrowed to 10.0.0.0/8 twice", local: forwardHubSide, remote: forwardAnyNet,
			answeredLocal: forwardHubSide, answeredRemote: forwardHubSide,
			rows: func(final dataplane.SPAction) []everyRow {
				// This peer names its networks, so its hold drops in OUT what FWD lets pass.
				toInternet := everyHostToInternet.drops(holdStatOutBlock)
				if final == dataplane.SPActionDiscard {
					toInternet = everyHostToInternet.drops(sadSelStatNoPols)
				}
				return everyEqual10(final, toInternet)
			},
		},
		{
			name: "every IPv6 address twice", ipv6: true, local: everyAnyNet6, remote: everyAnyNet6,
			answeredLocal: everyAnyNet6, answeredRemote: everyAnyNet6,
			rows: func(dataplane.SPAction) []everyRow {
				return []everyRow{
					everyHostToFar6.drops(mismatch),
					everyFarToHost6.reads(everyTunnel),
					everyZeToHost6.reads(everyTunnel),
					everyHostToZe6.drops(mismatch),
					everyWANToZe6.drops(mismatch),
					everyForgedToHost6.drops(mismatch),
					everyZeAsks6.reads(everyTunnel),
					everyHostAsks6.drops(mismatch),
					everyZeToFar6.works(everyTunnel),
					everyFarToZe6.works(everyZe),
				}
			},
		},
	})
}

// TestTunnelForEveryAddressThatTheFarEndNarrows proves that a peer with no traffic-selector
// carries the packets of a LAN host in both directions when its far end answers with two
// different networks.
//
// VALIDATES: the defect of TestTunnelForEveryAddressCutsTheLANOff comes from the equal prefixes
// of the answer, and not from the missing traffic-selector.
// PREVENTS: a warning that says such a tunnel always drops what the LAN sends.
// Method: the lab of that test, with the answer 10.2.0.0/16 to 10.1.0.0/16.
//
//ze:guest-root
func TestTunnelForEveryAddressThatTheFarEndNarrows(t *testing.T) {
	everyRunAll(t, []everyCase{{
		name: "no traffic-selector, narrowed to two networks", answeredLocal: forwardSpokeB, answeredRemote: forwardSpokeA,
		rows: func(final dataplane.SPAction) []everyRow {
			return []everyRow{
				everyHostToFar.works(everyTunnel),
				everyFarToHost.works(everyLAN),
				everyZeToFar.works(everyTunnel),
				everyFarToZe.works(everyZe),
				everyForgedToHost.drops(transitDeliveryStatTmplMismatch),
				everyZeToHost.follows(final, holdStatOutBlock),
				everyHostToZe.follows(final, inStepStatPolBlock),
				everyHostToInternet.follows(final, sadSelStatNoPols),
				everyWANToZe.follows(final, inStepStatPolBlock),
			}
		},
	}})
}

// TestAllTrafficOfALANThroughATunnel proves that the two configurations which an operator uses to
// send all traffic of a LAN through one tunnel carry it in both directions:
// plan/release/fixes/spec-ipsec-tunnel-for-every-address-drops-the-lan.md, AC-1 and AC-2.
//
// VALIDATES: the packets that an operator needs, the rows that "have to work". The policy-based
// tunnel names the LAN and has 0.0.0.0/0 on the far side. The route-based one has 0.0.0.0/0
// twice, and the default route goes into its XFRM interface.
// PREVENTS: a guide that shows a configuration which drops traffic.
//
// Method: the lab of TestTunnelForEveryAddressCutsTheLANOff. Each configuration runs without and
// with the `bypass` that the spec names for the LAN. The rows "read in the code" are packets whose
// fate the guide has to tell: what the LAN loses without that `bypass`, and what the WAN reaches
// in the clear.
//
// Read in the code, a route-based tunnel under `unmatched discard` drops what it brings for a LAN
// host. The OUT lookup of that packet is at if_id 0, where a Child SA with an if_id has no delivery
// entry. So the row can be red. Then the red is the finding, and the row MUST stay as it is
// until the spec decides the repair. The last configuration has a `bypass` from every address to
// the LAN. It lets the answers pass, and also what the WAN sends to the LAN in the clear.
//
//ze:guest-root
func TestAllTrafficOfALANThroughATunnel(t *testing.T) {
	const mismatch = transitDeliveryStatTmplMismatch
	policyBasedRows := func(final dataplane.SPAction, lan ...everyRow) []everyRow {
		return append([]everyRow{
			everyHostToFar.works(everyTunnel),
			everyHostToInternet.works(everyTunnel),
			everyFarToHost.works(everyLAN),
			everyZeToFar.works(everyTunnel),
			everyFarToZe.works(everyZe),
			everyForgedToHost.drops(mismatch),
			everyWANToZe.follows(final, inStepStatPolBlock),
			everyZeToWAN.follows(final, holdStatOutBlock),
		}, lan...)
	}
	routeBasedRows := func(final dataplane.SPAction, lan ...everyRow) []everyRow {
		return append([]everyRow{
			everyHostToFar.works(everyTunnel),
			everyHostToInternet.works(everyTunnel),
			everyFarToHost.works(everyLAN),
			everyZeToFar.works(everyTunnel),
			everyFarToZe.works(everyZe),
			everyWANToZe.follows(final, inStepStatPolBlock),
			everyZeToWAN.follows(final, holdStatOutBlock),
		}, lan...)
	}
	const answers = "answers-to-the-lan"
	lanAndAnswers := everyLANStaysHere(t)
	lanAndAnswers[answers] = everyBypass(t, answers, everyAnswersRank, ipsec.SPDDirOut, forwardAnyNet, everyLANPrefix)

	everyRunAll(t, []everyCase{
		{
			name: "policy-based, from the LAN to every address", local: everyLANPrefix, remote: forwardAnyNet,
			answeredLocal: everyLANPrefix, answeredRemote: forwardAnyNet,
			rows: func(final dataplane.SPAction) []everyRow {
				return policyBasedRows(final, everyZeToHost.reads(everyTunnel), everyHostToZe.drops(mismatch))
			},
		},
		{
			name: "policy-based, with the bypass for the LAN", local: everyLANPrefix, remote: forwardAnyNet,
			answeredLocal: everyLANPrefix, answeredRemote: forwardAnyNet, policies: everyLANStaysHere(t),
			rows: func(final dataplane.SPAction) []everyRow {
				return policyBasedRows(final, everyZeToHost.works(everyLAN), everyHostToZe.works(everyZe))
			},
		},
		{
			name: "route-based", routed: true, local: forwardAnyNet, remote: forwardAnyNet,
			answeredLocal: forwardAnyNet, answeredRemote: forwardAnyNet,
			rows: func(final dataplane.SPAction) []everyRow {
				return routeBasedRows(final, everyZeToHost.follows(final, holdStatOutBlock), everyHostToZe.follows(final, inStepStatPolBlock),
					everyForgedToHost.follows(final, sadSelStatNoPols))
			},
		},
		{
			name: "route-based, with the bypass for the LAN", routed: true, local: forwardAnyNet, remote: forwardAnyNet,
			answeredLocal: forwardAnyNet, answeredRemote: forwardAnyNet, policies: everyLANStaysHere(t),
			rows: func(final dataplane.SPAction) []everyRow {
				return routeBasedRows(final, everyZeToHost.works(everyLAN), everyHostToZe.works(everyZe),
					everyForgedToHost.follows(final, sadSelStatNoPols))
			},
		},
		{
			name: "route-based, with a bypass for the LAN and one for the answers", routed: true, local: forwardAnyNet, remote: forwardAnyNet,
			answeredLocal: forwardAnyNet, answeredRemote: forwardAnyNet, policies: lanAndAnswers,
			rows: func(final dataplane.SPAction) []everyRow {
				return routeBasedRows(final, everyZeToHost.works(everyLAN), everyHostToZe.works(everyZe),
					everyForgedToHost.reads(everyLAN))
			},
		},
	})
}
