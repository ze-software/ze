// Design: docs/architecture/ike/ipsec-10-cli-diag.md -- show vpn ipsec handlers.
// Related: monitor_ipsec.go -- streaming `monitor vpn ipsec` sibling of these
// one-shot show handlers.
// Related: complete_peer.go -- Tab completion of the peer name.
// RFC: standards/rfc/short/rfc7296.md -- the SA facts this payload reports: the NAT verdict per
// side and the pre-substitution selector addresses (Sections 2.3, 2.23 and 2.23.1)
// Owned by the ike component so that removing it removes the `show vpn ipsec ...`
// command, its schema, and these handlers together. See
// ai/rules/plugins.md.

package cmd

import (
	"net"
	"net/netip"
	"sort"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/engine"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

func init() {
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod: "ze-ike:show-vpn-ipsec-sa",
			Handler:    handleShowVPNIPsecSA,
		},
		pluginserver.RPCRegistration{
			WireMethod: "ze-ike:show-vpn-ipsec-status",
			Handler:    handleShowVPNIPsecStatus,
		},
		pluginserver.RPCRegistration{
			WireMethod: "ze-ike:show-vpn-ipsec-peer",
			Handler:    handleShowVPNIPsecPeer,
			Complete:   completePeersWithSA,
		},
	)
}

func handleShowVPNIPsecSA(_ *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	table := engine.ActiveTable()
	if table == nil {
		return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{"peers": []map[string]any{}}}, nil
	}

	allSAs := table.All()
	sort.Slice(allSAs, func(i, j int) bool { return allSAs[i].PeerName < allSAs[j].PeerName })

	peerInfos, kernel := readSADCounters()
	now := time.Now()
	rows := make([]map[string]any, 0, len(allSAs))
	for _, sa := range allSAs {
		row := saToMap(sa, now, peerInfos, kernel)
		rows = append(rows, row)
	}

	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{"peers": rows}}, nil
}

func handleShowVPNIPsecStatus(_ *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	table := engine.ActiveTable()
	peers := engine.ActivePeers()

	running := table != nil
	configuredPeers := 0
	activeSAs := 0
	establishedSAs := 0

	if peers != nil {
		configuredPeers = len(peers)
	}
	if table != nil {
		allSAs := table.All()
		activeSAs = len(allSAs)
		for _, sa := range allSAs {
			if sa.State == engine.StateEstablished {
				establishedSAs++
			}
		}
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"engine-running":   running,
			"configured-peers": configuredPeers,
			"active-ike-sas":   activeSAs,
			"established-sas":  establishedSAs,
		},
	}, nil
}

func handleShowVPNIPsecPeer(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	// The command's last path word `name` is the leaf keyword, so the
	// dispatcher binds the word after it as the peer selector and
	// `show vpn ipsec peer name <name>` arrives with no token. With the keyword
	// typed twice, `show vpn ipsec peer name name <name>` (the line Tab builds
	// when the operator picks the keyword first), the selector holds the
	// keyword and the peer arrives as the one token. A bare positional with no
	// selector is accepted for programmatic callers.
	args := validated.Tokens()
	peerName := ctx.Selector(peerNameLeaf)
	if len(args) > 0 {
		if peerName != "" {
			if !strings.EqualFold(peerName, peerNameLeaf) {
				return showPeerExtraWords(), nil
			}
		}
		if len(args) > 1 {
			return showPeerExtraWords(), nil
		}
		peerName = args[0]
	}
	if peerName == "" {
		return &plugin.Response{Status: plugin.StatusError, Error: "usage: show vpn ipsec peer name <name>"}, nil
	}
	if len(peerName) > 255 {
		return &plugin.Response{Status: plugin.StatusError, Error: "peer name must be 1-255 characters"}, nil
	}

	table := engine.ActiveTable()
	if table == nil {
		return &plugin.Response{Status: plugin.StatusError, Error: "ipsec engine not running"}, nil
	}

	allSAs := table.All()
	peerInfos, kernel := readSADCounters()
	now := time.Now()
	var matched []map[string]any
	for _, sa := range allSAs {
		if sa.PeerName == peerName {
			matched = append(matched, saToMap(sa, now, peerInfos, kernel))
		}
	}

	if len(matched) == 0 {
		return &plugin.Response{Status: plugin.StatusError, Error: "peer not found: " + peerName}, nil
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"peer-name": peerName,
			"ike-sas":   matched,
		},
	}, nil
}

// showPeerExtraWords is the refusal for a word after the peer name: the
// command shows one peer and takes nothing else.
func showPeerExtraWords() *plugin.Response {
	return plugin.OperatorErrorResponse(opererr.New(
		"show vpn ipsec peer: unexpected words after the peer name",
		"the command shows one peer and takes no other argument",
		"show vpn ipsec peer name <name>, with a peer name that show vpn ipsec sa lists"))
}

// sadCounters is the kernel SAD, indexed by full identity, for one observation.
//
// known says whether the SAD was read against a stable Child SA generation. It
// is distinct from whether a given SA exists in that observation.
type sadCounters struct {
	known bool
	byID  map[dataplane.SAIdentity]dataplane.SAInfo
}

// lookup returns the counters for one SA, and whether they are known.
func (c sadCounters) lookup(id dataplane.SAIdentity) (bytes, packets uint64, ok bool) {
	if !c.known {
		return 0, 0, false
	}
	info, found := c.byID[id]
	if !found {
		return 0, 0, false
	}
	return info.BytesCurrent, info.PacketsCurrent, true
}

// readSADCounters dumps the kernel SAD for the counter columns.
//
// A failure is NOT an error for the caller. `show vpn ipsec sa` reports engine
// belief and has done so since before this surface existed; losing the kernel
// columns must not lose the command. The failure is recorded as "not known" and
// every counter renders as null rather than as zero.
func readSADCounters() (map[string]engine.PeerInfo, sadCounters) {
	observation, err := observeDataplane()
	if err != nil {
		return observation.Peers, sadCounters{}
	}
	byID := make(map[dataplane.SAIdentity]dataplane.SAInfo, len(observation.SAs))
	for i := range observation.SAs {
		sa := observation.SAs[i]
		byID[dataplane.IdentityOf(sa.SPI, sa.Dst, sa.Proto, sa.IfID)] = sa
	}
	return observation.Peers, sadCounters{known: true, byID: byID}
}

func saToMap(sa *engine.SA, now time.Time, peerInfos map[string]engine.PeerInfo, kernel sadCounters) map[string]any {
	var uptimeSeconds float64
	if sa.State == engine.StateEstablished && !sa.EstablishedAt.IsZero() {
		uptimeSeconds = now.Sub(sa.EstablishedAt).Seconds()
	}

	m := map[string]any{
		"peer-name":      sa.PeerName,
		"state":          sa.State.String(),
		"initiator-spi":  engine.SPIHex(sa.InitiatorSPI),
		"responder-spi":  engine.SPIHex(sa.ResponderSPI),
		"is-initiator":   sa.IsInitiator,
		"encryption":     sa.Proposal.Encryption.ID.String(),
		"integrity":      sa.Proposal.Integrity.ID.String(),
		"dh-group":       sa.Proposal.DHGroup.ID.String(),
		"created-at":     sa.CreatedAt.UTC().Format(time.RFC3339),
		"established-at": sa.EstablishedAt.UTC().Format(time.RFC3339),
		"uptime-seconds": uptimeSeconds,
		"nat-detected":   sa.NATDetected,
		// RFC 7296 Section 2.23.1 writes the transport-mode selector substitution in terms
		// of WHICH side is translated, not merely whether a NAT is present, so an operator
		// diagnosing a transport-mode tunnel needs the same two facts nat-detected hides.
		// behind-nat is this node, peer-behind-nat is the far end, and both can be true at
		// once in the two-NAT case that section draws.
		"behind-nat":      sa.BehindNAT,
		"peer-behind-nat": sa.PeerBehindNAT,
		// RFC 7296 Section 2.23.1: "Store the original Traffic Selector IP addresses as
		// received source and destination address". Behind a NAT the selectors on the wire
		// and the selectors the kernel programs are different addresses, and ts-local and
		// ts-remote below report only the programmed pair. These two report what the peer
		// really sent, which is the fact an operator needs to tell a substitution that ran
		// from a peer that proposed the wrong thing.
		"original-tsi": selectorAddressText(sa.OriginalTSiAddr),
		"original-tsr": selectorAddressText(sa.OriginalTSrAddr),
		"rekey-count":  uint64(0),
		// RFC 7296 Section 2.3: the number of outstanding requests the peer promised to
		// keep in its SET_WINDOW_SIZE notify. Zero means the peer sent none, which the
		// same section reads as a window of one.
		"peer-window-size": sa.PeerWindowSize,
		// The inner addresses this IKE SA leased to its peer from a remote-access pool
		// (RFC 7296 Section 2.19), empty when the peer is bound to no pool.
		"virtual-ip": virtualIPText(sa.VirtualIPs()),
	}

	if info, ok := peerInfos[sa.PeerName]; ok {
		m["rekey-count"] = info.RekeyCount
		if info.HasChild {
			child := map[string]any{
				"inbound-spi":    info.ChildInSPI,
				"outbound-spi":   info.ChildOutSPI,
				jsonKeyIfID:      info.ChildIfID,
				"ts-local":       info.TSLocal,
				"ts-remote":      info.TSRemote,
				"esp-encryption": info.ESPEncryption,
				"esp-integrity":  info.ESPIntegrity,
				"lifetime":       info.Lifetime,
				// The three installed facts beside the transform that size an ESP packet.
				// mode is the RFC 4301 encapsulation mode, udp-encapsulation says whether
				// the SA receives ESP inside UDP (RFC 3948), and remote-address is the
				// endpoint the SA was installed on, which behind a NAT is not the
				// configured one. esp-encryption and esp-integrity above name the
				// proposal the peer ACCEPTED, not the first one configured.
				jsonKeyMode:         ipsecModeName(info.ChildMode),
				"udp-encapsulation": info.ChildUDPEncap,
				"remote-address":    installedAddressText(info.ChildRemoteAddr),
			}
			// Info leaves ESPIntegrity unset when the installed proposal did not
			// resolve, so an empty string there would read as a negotiated value.
			// The error replaces it.
			if info.ESPTransformErr != nil {
				delete(child, "esp-integrity")
				child["esp-transform-error"] = info.ESPTransformErr.Error()
			}
			addChildCounters(child, &info, kernel)
			m["child-sa"] = child
		}
	}

	return m
}

// installedAddressText renders an installed Child SA endpoint for the SA payload.
//
// An invalid address answers null. It is invalid only when the Child SA carries no
// parseable endpoint, which no install path produces, so null there reads as "no
// address" rather than as an address nobody holds (ai/rules/principles.md).
func installedAddressText(addr netip.Addr) any {
	if !addr.IsValid() {
		return nil
	}
	return addr.String()
}

// selectorAddressText renders a stored pre-substitution selector address for the SA
// payload.
//
// A nil address answers null rather than the empty string. Nil means no transport-mode
// selector set was ever read on this SA, which is every tunnel-mode SA and every SA that
// has not reached IKE_AUTH, and an empty string there reads as an address nobody holds
// (ai/rules/principles.md).
func selectorAddressText(ip net.IP) any {
	if ip == nil {
		return nil
	}
	return ip.String()
}

// virtualIPText renders the leased inner addresses as a list of strings. An SA that
// holds no lease answers an empty list, never null, because holding none is a fact
// the engine knows rather than an unread value.
func virtualIPText(addrs []netip.Addr) []string {
	out := make([]string, 0, len(addrs))
	for _, a := range addrs {
		out = append(out, a.String())
	}
	return out
}

// addChildCounters fills the four counter keys the `sa` and `peer name` YANG
// descriptions have advertised as "byte counts" since 2026-06-03.
//
// They come from the kernel because the IKE engine never sees ESP payload: the
// kernel moves those bytes, so counting them in userspace would report zero for
// a working tunnel.
//
// EVERY KEY IS ALWAYS PRESENT, and an unknown counter is null rather than zero.
// The two are different answers: zero says the SA carried nothing, null says
// nobody could ask. A caller that renders null as 0 would reintroduce exactly the
// false-green this spec exists to remove (ai/rules/evidence.md).
func addChildCounters(child map[string]any, info *engine.PeerInfo, kernel sadCounters) {
	inBytes, inPackets, inKnown := kernel.lookup(info.ChildInID)
	outBytes, outPackets, outKnown := kernel.lookup(info.ChildOutID)

	child["bytes-in"] = counterOrNil(inBytes, inKnown)
	child["packets-in"] = counterOrNil(inPackets, inKnown)
	child["bytes-out"] = counterOrNil(outBytes, outKnown)
	child["packets-out"] = counterOrNil(outPackets, outKnown)

	// A successful, stable dump with a missing identity is drift and leaves that
	// SA's counters null. An unreadable or changing observation makes the whole
	// counter observation unknown.
	//
	// Deriving this from whether the lookups hit would collapse the two and throw
	// the more interesting one away.
	child["counters-known"] = kernel.known
}

func counterOrNil(v uint64, known bool) any {
	if !known {
		return nil
	}
	return v
}
