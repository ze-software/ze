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
	"slices"
	"sort"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/engine"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	cmdShowVPNIPsec  = "show vpn ipsec"
	wireShowVPNIPsec = "ze-ike:show-vpn-ipsec"

	cmdClearVPNIPsecSAAll  = "clear vpn ipsec sa all"
	cmdClearVPNIPsecSAPeer = "clear vpn ipsec sa peer"

	pipeOpLimit   = "limit"
	pipeOpStatus  = "status"
	pipeOpSummary = "summary"

	limitKeyPeer = "peer"

	fixShowVPNIPsecLimit  = "show vpn ipsec | limit peer <name>"
	fixShowVPNIPsecStatus = "show vpn ipsec | status"

	msgIPsecEngineNotRunning = "ipsec engine not running"
	whyIPsecEngineNotRunning = "the IKEv2 engine is not running, so IPsec security associations cannot be read or cleared; this is not an empty SA table. Configure vpn ipsec and commit to start it, or run show doctor if vpn ipsec is already configured"

	jsonKeyPeerName = "peer-name"
	jsonKeySAs      = "sas"
	// The Child SA keys the row and its column order share.
	fieldVirtualIP   = "virtual-ip"
	fieldOriginalTSi = "original-tsi"
	fieldOriginalTSr = "original-tsr"
	jsonKeyIKESAs    = "ike-sas"
)

// ipsecEngineNotRunningFailure is the shared operational failure declared for
// IPsec SA show/clear commands and returned at runtime when no IKEv2 engine is
// running.
var ipsecEngineNotRunningFailure = command.CommandFailure{
	Message: msgIPsecEngineNotRunning,
	Why:     whyIPsecEngineNotRunning,
	Fix:     fixShowVPNIPsecStatus,
}

func ipsecEngineNotRunningResponse() *plugin.Response {
	return plugin.OperatorErrorResponse(opererr.New(
		msgIPsecEngineNotRunning,
		whyIPsecEngineNotRunning,
		fixShowVPNIPsecStatus,
	))
}

func init() {
	// Confine `show vpn ipsec` shape, columns, address-fields, and pipes so
	// child dataplane commands (`show vpn ipsec dataplane *`) never inherit them.
	command.RegisterChildBoundary(cmdShowVPNIPsec)

	command.RegisterShape([]string{cmdShowVPNIPsec}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowVPNIPsec}, command.ColumnOrder{
		jsonKeyPeerName, "state", "is-initiator",
		fieldInitiatorSPI, fieldResponderSPI,
		fieldEncryption, fieldIntegrity, "dh-group",
		"uptime-seconds", "rekey-count",
		"nat-detected", "behind-nat", "peer-behind-nat",
		fieldOriginalTSi, fieldOriginalTSr,
		"peer-window-size", fieldVirtualIP,
		"created-at", "established-at",
	})
	command.RegisterAddressFields([]string{cmdShowVPNIPsec},
		fieldVirtualIP, fieldOriginalTSi, fieldOriginalTSr,
	)
	command.RegisterPipeFilters([]string{cmdShowVPNIPsec},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow IPsec display to one peer by name",
			Argument:    command.ArgText,
			Keys:        []string{limitKeyPeer},
			// A peer is named in the config, so it is judged as a name and
			// the handler refuses a peer with no active SA, naming those that
			// have one.
			KeyKinds: map[string]string{limitKeyPeer: command.ValueKindName},
		},
		command.PipeFilter{
			Name:        pipeOpStatus,
			Description: "Show IKE engine operational health and SA counts",
			Argument:    command.ArgNone,
		},
		command.PipeFilter{
			Name:        pipeOpSummary,
			Description: "Show compact IPsec peer and SA totals",
			Argument:    command.ArgNone,
		},
	)

	registerShowVPNIPsecSelector()
	command.RegisterFailures([]string{cmdShowVPNIPsec}, ipsecEngineNotRunningFailure)

	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: wireShowVPNIPsec,
			Handler:    handleShowVPNIPsec,
		},
	)
}

// registerShowVPNIPsecSelector declares what the dispatcher judges before
// handleShowVPNIPsec runs: one word is the value of `| limit peer`
// (`show vpn ipsec site-b` runs as `| limit peer site-b`), `status` and
// `summary` run their views.
func registerShowVPNIPsecSelector() {
	command.RegisterDefaultSelector([]string{cmdShowVPNIPsec}, command.SelectByKey(limitKeyPeer))
}

// handleShowVPNIPsec answers every SA, one peer's SAs under `| limit peer`, or
// the `| status` and `| summary` views. Every word typed after the command
// reached the dispatcher first, so the handler reads only pipes.
func handleShowVPNIPsec(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	ops := validated.PipeOperations()
	hasStatus := command.HasPipeOperation(ops, pipeOpStatus)
	hasSummary := command.HasPipeOperation(ops, pipeOpSummary)
	if hasStatus && hasSummary {
		return plugin.OperatorErrorResponse(opererr.New(
			"show vpn ipsec: conflicting view pipe operations",
			"choose either | status or | summary, not both",
			fixShowVPNIPsecStatus,
		)), nil
	}

	peerFilters := command.PipeKeyValues(ops, pipeOpLimit, limitKeyPeer)
	if len(peerFilters) > 1 {
		return plugin.OperatorErrorResponse(opererr.New(
			"show vpn ipsec: multiple limit peer filters are not supported",
			"show vpn ipsec narrows to one peer name at a time",
			fixShowVPNIPsecLimit,
		)), nil
	}

	if len(peerFilters) == 1 {
		return showVPNIPsecPeerDetail(peerFilters[0]), nil
	}
	if hasStatus {
		return showVPNIPsecStatus(), nil
	}
	if hasSummary {
		return showVPNIPsecSummary(), nil
	}
	return showVPNIPsecAllSAs(), nil
}

func showVPNIPsecAllSAs() *plugin.Response {
	table := engine.ActiveTable()
	if table == nil {
		return ipsecEngineNotRunningResponse()
	}

	allSAs := table.All()
	sort.Slice(allSAs, func(i, j int) bool { return allSAs[i].PeerName < allSAs[j].PeerName })

	peerInfos, kernel := readSADCounters()
	now := time.Now()
	rows := make([]map[string]any, 0, len(allSAs))
	for _, sa := range allSAs {
		rows = append(rows, saToMap(sa, now, peerInfos, kernel))
	}

	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{jsonKeySAs: rows}}
}

func showVPNIPsecStatus() *plugin.Response {
	table := engine.ActiveTable()
	running := table != nil
	configuredPeers := 0
	activeSAs := 0
	establishedSAs := 0

	if running {
		if peers := engine.ActivePeers(); peers != nil {
			configuredPeers = len(peers)
		}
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
	}
}

func showVPNIPsecSummary() *plugin.Response {
	table := engine.ActiveTable()
	running := table != nil
	configuredPeers := 0
	activeSAs := 0
	establishedSAs := 0
	childSAs := 0

	if running {
		if peers := engine.ActivePeers(); peers != nil {
			configuredPeers = len(peers)
		}
		allSAs := table.All()
		activeSAs = len(allSAs)
		for _, sa := range allSAs {
			if sa.State == engine.StateEstablished {
				establishedSAs++
			}
		}
		peerInfos, _ := readSADCounters()
		for i := range peerInfos {
			if peerInfos[i].HasChild {
				childSAs++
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
			"child-sas":        childSAs,
		},
	}
}

// showVPNIPsecPeerDetail answers the SAs of peerName, a value the name kind
// accepted, or refuses a peer with no active IKE SA, naming the peers that
// have one, so an unknown peer never answers no rows.
func showVPNIPsecPeerDetail(peerName string) *plugin.Response {
	table := engine.ActiveTable()
	if table == nil {
		return ipsecEngineNotRunningResponse()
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
		return plugin.OperatorErrorResponse(opererr.New(
			"peer not found: "+peerName,
			activePeersWhy(allSAs),
			cmdShowVPNIPsec,
		))
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			jsonKeyPeerName: peerName,
			jsonKeyIKESAs:   matched,
		},
	}
}

// activePeersShownMax bounds the peer names an unknown-peer refusal names.
const activePeersShownMax = 10

// activePeersWhy words the why of an unknown-peer refusal: the names of the
// peers holding an active IKE SA in sas, deduplicated and sorted, at most
// activePeersShownMax, and how many more. The walk is bounded by the SA table.
func activePeersWhy(sas []*engine.SA) string {
	names := make([]string, 0, len(sas))
	for _, sa := range sas {
		names = append(names, sa.PeerName)
	}
	slices.Sort(names)
	names = slices.Compact(names)
	if len(names) == 0 {
		return "no peer has an active IKE SA now"
	}
	shown := names[:min(len(names), activePeersShownMax)]
	var why textbuf.Buffer
	why.Str("no active IKE SA exists for that peer; the peers with one are ").Str(textbuf.Join(shown, ", "))
	if hidden := len(names) - len(shown); hidden > 0 {
		why.Str(", and ").Int(int64(hidden)).Str(" more")
	}
	return why.String()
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
	if info.CountersUnknown {
		return 0, 0, false
	}
	return info.BytesCurrent, info.PacketsCurrent, true
}

// countersUnknown reports whether the SA is present in the read SAD with
// unmeasured counters (SAInfo.CountersUnknown), as distinct from an absent SA
// (drift) or a failed dump (!c.known).
func (c sadCounters) countersUnknown(id dataplane.SAIdentity) bool {
	if !c.known {
		return false
	}
	info, found := c.byID[id]
	if !found {
		return false
	}
	return info.CountersUnknown
}

// readSADCounters dumps the kernel SAD for the counter columns.
//
// A failure is NOT an error for the caller. `show vpn ipsec` reports engine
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
		jsonKeyPeerName:   sa.PeerName,
		"state":           sa.State.String(),
		fieldInitiatorSPI: engine.SPIHex(sa.InitiatorSPI),
		fieldResponderSPI: engine.SPIHex(sa.ResponderSPI),
		"is-initiator":    sa.IsInitiator,
		fieldEncryption:   sa.Proposal.Encryption.ID.String(),
		fieldIntegrity:    sa.Proposal.Integrity.ID.String(),
		"dh-group":        sa.Proposal.DHGroup.ID.String(),
		"created-at":      sa.CreatedAt.UTC().Format(time.RFC3339),
		"established-at":  sa.EstablishedAt.UTC().Format(time.RFC3339),
		"uptime-seconds":  uptimeSeconds,
		"nat-detected":    sa.NATDetected,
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
		fieldOriginalTSi: selectorAddressText(sa.OriginalTSiAddr),
		fieldOriginalTSr: selectorAddressText(sa.OriginalTSrAddr),
		"rekey-count":    uint64(0),
		// RFC 7296 Section 2.3: the number of outstanding requests the peer promised to
		// keep in its SET_WINDOW_SIZE notify. Zero means the peer sent none, which the
		// same section reads as a window of one.
		"peer-window-size": sa.PeerWindowSize,
		// The inner addresses this IKE SA leased to its peer from a remote-access pool
		// (RFC 7296 Section 2.19), empty when the peer is bound to no pool.
		fieldVirtualIP: virtualIPText(sa.VirtualIPs()),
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
				// RFC 7296 Section 3.3.2: Transform Type 5 (ESN); value 0 = No ESN, value 1 = ESN.
				jsonKeyESN: info.ChildESN,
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
	// SA's counters null while keeping counters-known true. An unreadable or
	// changing observation, or an SA present in the dump with CountersUnknown,
	// makes the child's counter observation unknown.
	//
	// Deriving this solely from whether the lookups hit would collapse drift and
	// an unread dataplane into one signal and throw the distinction away.
	countersKnown := kernel.known
	if kernel.countersUnknown(info.ChildInID) {
		countersKnown = false
	}
	if kernel.countersUnknown(info.ChildOutID) {
		countersKnown = false
	}
	child["counters-known"] = countersKnown
}

func counterOrNil(v uint64, known bool) any {
	if !known {
		return nil
	}
	return v
}
