// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- The holds: a commit that gives a tunnel its own session
// Related: tunnel_hold.go -- peerHolds, the traffic that a tunnel takes, up or down
// Related: register_commit_lockout.go -- the registration of refuseTunnelOverSession
// Related: config.go -- parseVPNSections, the parser this reads both configurations with

package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// protoTCP is the protocol of every management session.
const protoTCP = 6

// refuseTunnelOverSession refuses a plain commit after which the traffic of a policy-based
// tunnel names the packets of the session that commits, when no bypass of the operator
// passes them first and the running configuration did not do so already. Ze then sends the
// answers into the tunnel, or drops them while it is down. It is a
// sourceaccess.CommitCheck, which is not asked about a confirmed commit.
//
// An unnamed tunnel names no packet. An address that nobody knows can be any, so a commit
// that gives a tunnel new traffic is then refused. Safe for concurrent use.
func refuseTunnelOverSession(origin sourceaccess.CommitOrigin, previous, candidate map[string]any) error {
	if sameTunnelConfig(previous, candidate) {
		return nil
	}
	next, err := ipsecOfRoots(candidate)
	if err != nil {
		if refusal, isRefusal := errors.AsType[*opererr.Error](err); isRefusal {
			return refusal
		}
		return unjudgedTunnel(origin, err, "it cannot read `vpn ipsec` of the new configuration")
	}
	running := ipsec.EmptyConfig()
	if previous != nil {
		// A running configuration that Ze cannot read has no tunnel that Ze knows, so each
		// one of the new configuration counts as new.
		if read, readErr := ipsecOfRoots(previous); readErr == nil {
			running = read
		}
	}
	if !origin.RemoteAddr.IsValid() {
		if namesNewTraffic(running, next) {
			return unjudgedTunnel(origin, errSessionAddressUnknown, "it does not know the address of this session")
		}
		return nil
	}
	taker := sessionTaker(next, origin)
	if taker == nil {
		return nil
	}
	// What the running configuration did to the session counts only when it is certain.
	if findSessionTaker(running, origin, false) != nil {
		return nil
	}
	return taker.refusal(origin)
}

var errSessionAddressUnknown = errors.New("the transport of this session reports no usable client address")

// sameTunnelConfig reports whether both configurations have the same `vpn` and the same
// address groups.
func sameTunnelConfig(previous, candidate map[string]any) bool {
	if !reflect.DeepEqual(previous[configRootVPN], candidate[configRootVPN]) {
		return false
	}
	return reflect.DeepEqual(previous[policy.RootName], candidate[policy.RootName])
}

// ipsecOfRoots parses `vpn ipsec` of a whole configuration, as the plugin gets it.
func ipsecOfRoots(root map[string]any) (*ipsec.IPsecConfig, error) {
	sections := make([]sdk.ConfigSection, 0, 2)
	for _, name := range []string{configRootVPN, policy.RootName} {
		block, ok := root[name]
		if !ok {
			continue
		}
		data, err := json.Marshal(map[string]any{name: block})
		if err != nil {
			return nil, fmt.Errorf("encode the %s block: %w", name, err)
		}
		sections = append(sections, sdk.ConfigSection{Root: name, Data: string(data)})
	}
	return parseVPNSections(sections)
}

// unjudgedTunnel refuses a commit that Ze cannot judge. reason says what Ze cannot do.
func unjudgedTunnel(origin sourceaccess.CommitOrigin, cause error, reason string) error {
	return opererr.Wrap(cause,
		"this commit changes the traffic of an IPsec tunnel, and that can be the traffic of your own session",
		"Ze cannot check that this session goes on: "+reason, origin.ConfirmFix())
}

// namesNewTraffic reports whether a tunnel of next names traffic that no tunnel of running
// names.
func namesNewTraffic(running, next *ipsec.IPsecConfig) bool {
	held, named := namedTraffic(running), namedTraffic(next)
	for i := range named {
		known := false
		for j := range held {
			known = known || selectorCovers(&held[j], &named[i])
		}
		if !known {
			return true
		}
	}
	return false
}

// namedTraffic answers the OUT selector of each named traffic of cfg, on either backend.
func namedTraffic(cfg *ipsec.IPsecConfig) []dataplane.SPParams {
	out := make([]dataplane.SPParams, 0, len(cfg.Peers))
	for _, name := range slices.Sorted(maps.Keys(cfg.Peers)) {
		peer := cfg.Peers[name]
		out = append(out, peerHolds(cfg, name, &peer)...)
	}
	return out
}

// sessionTakeover is the tunnel that takes the packets of the session.
type sessionTakeover struct {
	peer     string
	priority uint32
	traffic  dataplane.SPParams
}

// sessionTaker answers the first tunnel of cfg that names the packets from this router to
// the client of origin, unless a bypass passes the session before it. It is nil when the
// session keeps its way. A port of the session that nobody knows is taken for any port that a
// tunnel names, and for none that a bypass names, so the doubt refuses.
func sessionTaker(cfg *ipsec.IPsecConfig, origin sourceaccess.CommitOrigin) *sessionTakeover {
	return findSessionTaker(cfg, origin, true)
}

// findSessionTaker is sessionTaker, where unknownTakes says what an unknown port of the
// session means. It is false for the running configuration: a tunnel that names a port then
// does not have the session already, and a bypass that names one can be what passes it. So
// the doubt refuses there too.
func findSessionTaker(cfg *ipsec.IPsecConfig, origin sourceaccess.CommitOrigin, unknownTakes bool) *sessionTakeover {
	remote, local := origin.RemoteAddr.Unmap().WithZone(""), origin.LocalAddr.Unmap().WithZone("")
	for _, name := range slices.Sorted(maps.Keys(cfg.Peers)) {
		peer := cfg.Peers[name]
		if sessionPassedBefore(cfg, peer.PolicyPriority, local, remote, origin.LocalPort, unknownTakes) {
			continue
		}
		traffic := peerHolds(cfg, name, &peer)
		for i := range traffic {
			out := &traffic[i]
			if out.UpperProto != 0 && out.UpperProto != protoTCP {
				continue
			}
			if !holdsAddr(out.Dst, remote) {
				continue
			}
			if local.IsValid() && !holdsAddr(out.Src, local) {
				continue
			}
			// A tunnel for the ports of another service, such as BGP, takes no session.
			if !portNames(out.SrcPort, origin.LocalPort, unknownTakes) {
				continue
			}
			if !portNames(out.DstPort, origin.RemotePort, unknownTakes) {
				continue
			}
			return &sessionTakeover{peer: name, priority: peer.PolicyPriority, traffic: *out}
		}
	}
	// refuse-by-default: guards refuseTunnelOverSession -- no tunnel names the session, so no commit can have given it to one
	return nil
}

// sessionPassedBefore reports whether the operator passes the session in both directions
// with entries of an order before priority. One direction is not enough: once the tunnel is
// up, its inbound entry drops the clear packets of the client.
//
// An entry with a local port counts only when that is localPort, the port of the session, or
// when nobody knows that port and unknownTakes is false (findSessionTaker). One
// with a remote port never does, because the client takes another port the next time.
func sessionPassedBefore(cfg *ipsec.IPsecConfig, priority uint32, local, remote netip.Addr, localPort uint16, unknownTakes bool) bool {
	var out, in bool
	for name := range cfg.Policies {
		entry := cfg.Policies[name]
		if entry.Action != dataplane.SPActionBypass {
			continue
		}
		if entry.Order >= priority {
			continue
		}
		if entry.Protocol != 0 && entry.Protocol != protoTCP {
			continue
		}
		if !entry.RemotePort.IsAny() {
			continue
		}
		if !portNames(spdPortMatch(entry.LocalPort), localPort, !unknownTakes) {
			continue
		}
		if !slices.ContainsFunc(entry.EffectivePairs(), func(pair ipsec.SPDPrefixPair) bool {
			if !holdsAddr(pair.RemotePrefix, remote) {
				return false
			}
			return !local.IsValid() || holdsAddr(pair.LocalPrefix, local)
		}) {
			continue
		}
		out = out || spdPolicyHasDirection(entry.Direction, dataplane.SADirOut)
		in = in || spdPolicyHasDirection(entry.Direction, dataplane.SADirIn)
	}
	return out && in
}

// portNames reports whether a selector's port covers port. Zero is a port that the transport
// of the session did not tell: unknown is then the answer for a selector that names one.
func portNames(selector dataplane.PortMatch, port uint16, unknown bool) bool {
	if selector.IsAny() {
		return true
	}
	if port == 0 {
		return unknown
	}
	return (selector.Port^port)&selector.Mask == 0
}

// holdsAddr reports whether addr is in prefix.
func holdsAddr(prefix *net.IPNet, addr netip.Addr) bool {
	span, ok := netipPrefix(prefix)
	return ok && span.Contains(addr)
}

// refusal is the operator error for a commit that gives the session to the tunnel.
func (t *sessionTakeover) refusal(origin sourceaccess.CommitOrigin) *opererr.Error {
	remote := origin.RemoteAddr.Unmap().WithZone("")
	local := ipNetText(t.traffic.Src)
	if origin.LocalAddr.IsValid() {
		own := origin.LocalAddr.Unmap().WithZone("")
		local = netip.PrefixFrom(own, own.BitLen()).String()
	}
	order, steps := orderBefore(t.peer, t.priority)
	entry := "set vpn ipsec policy my-session "
	steps = append(steps,
		entry+"action bypass",
		entry+"direction both",
		entry+"local prefix "+local,
		entry+"remote prefix "+netip.PrefixFrom(remote, remote.BitLen()).String(),
		entry+"protocol "+strconv.Itoa(protoTCP),
		entry+"order "+order)
	return opererr.New(
		"this commit gives the traffic of your own session from "+remote.String()+" to the IPsec tunnel of site-to-site peer "+t.peer,
		"the peer names "+ipNetText(t.traffic.Src)+" to "+ipNetText(t.traffic.Dst)+", so Ze sends the answers to your session "+
			"into that tunnel, or drops them while it is down, and your session ends",
		origin.ConfirmFix()+", or keep the session outside the tunnel: "+strings.Join(steps, "; ")+
			" (an entry with a local port counts only when it is the port of your session)")
}
