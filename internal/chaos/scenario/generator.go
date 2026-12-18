// Design: docs/architecture/chaos-web-dashboard.md — scenario generation

package scenario

import (
	"fmt"
	"math/rand"
	"net/netip"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/plugins/nlri/evpn"
	"github.com/ze-software/ze/internal/component/bgp/plugins/nlri/flowspec"
	"github.com/ze-software/ze/internal/component/bgp/plugins/nlri/vpn"
	"github.com/ze-software/ze/internal/core/family"
)

// GeneratorParams holds all inputs needed to generate a scenario.
type GeneratorParams struct {
	Seed            uint64
	Peers           int
	IBGPRatio       float64
	LocalAS         uint32
	Routes          int
	HeavyPeers      int
	HeavyRoutes     int
	BasePort        int
	ListenBase      int
	Families        []string      // Include filter: only these families (empty = all).
	ExcludeFamilies []string      // Exclude filter: remove these families.
	SlowPeers       int           // Number of peers with slow reads (0 = none).
	SlowReadDelay   time.Duration // Read delay for slow peers (0 = use default 1s).
}

// Generate creates a deterministic set of PeerProfiles from the given parameters.
// The same parameters always produce the same profiles.
func Generate(params GeneratorParams) ([]PeerProfile, error) {
	if params.Peers < 1 || params.Peers > 50 {
		return nil, fmt.Errorf("peers must be 1-50, got %d", params.Peers)
	}

	//nolint:gosec // Deterministic RNG from seed — not for cryptography.
	rng := rand.New(rand.NewSource(int64(params.Seed)))

	ibgpCount := int(float64(params.Peers) * params.IBGPRatio)

	// Generate unique eBGP ASNs from private range 64512-65534, excluding LocalAS.
	ebgpASNs := generateEBGPASNs(rng, params.Peers-ibgpCount, params.LocalAS)

	profiles := make([]PeerProfile, params.Peers)
	ebgpIdx := 0

	for i := range profiles {
		p := &profiles[i]
		p.Index = i
		p.HoldTime = 90

		// First ibgpCount peers are iBGP, rest are eBGP.
		if i < ibgpCount {
			p.IsIBGP = true
			p.ASN = params.LocalAS
		} else {
			p.IsIBGP = false
			p.ASN = ebgpASNs[ebgpIdx]
			ebgpIdx++
		}

		// Router ID: 10.255.P.Q where P and Q are derived from index.
		// Each peer gets a unique IP in 10.255.0.0/16.
		p.RouterID = netip.AddrFrom4([4]byte{10, 255, byte((i + 1) >> 8), byte((i + 1) & 0xFF)})

		// Connection mode: ~50% active, ~50% passive (deterministic from RNG).
		if rng.Intn(2) == 0 {
			p.Mode = ModeActive
		} else {
			p.Mode = ModePassive
		}

		// Port assignment: each peer gets a unique port starting from ListenBase.
		p.Port = params.ListenBase + i

		// Ze-facing port: each peer gets a unique Ze listen port.
		// This allows all peers to run on 127.0.0.1 without loopback aliases.
		p.ZePort = params.BasePort + i

		// Unique address per peer: 127.0.0.{2+i}.
		// Required for config key uniqueness (YANG list key = address).
		// Simulators don't bind to these — they dial Ze's per-peer port instead.
		p.Address = netip.AddrFrom4([4]byte{127, 0, 0, byte(2 + i)})

		// Route count: first HeavyPeers peers (by RNG selection) get heavy routes.
		p.RouteCount = params.Routes
	}

	// Assign heavy route counts to randomly selected peers.
	assignHeavyPeers(rng, profiles, params.HeavyPeers, params.HeavyRoutes)

	// Assign address families to each peer.
	pool := buildFamilyPool(params.Families, params.ExcludeFamilies)
	assignFamilies(rng, profiles, pool)

	// Assign slow-read delays to randomly selected peers.
	assignSlowPeers(rng, profiles, params.SlowPeers, params.SlowReadDelay)

	return profiles, nil
}

// topologyHoldTime is the hold time of a topology's speakers, in seconds, the
// value Generate gives every seed-generated peer.
const topologyHoldTime = 90

// GenerateFromTopology creates one PeerProfile per speaker of topology, in the
// order of Topology.Speakers: the routers of the AS, then the external
// neighbors. The topology is the input beside the seed: the profiles keep the
// shape Generate gives them, and each one carries, as its RouteSet, the routes
// the model computed for that speaker.
//
// Address and RouterID are both the speaker's address, the one the collector
// MUST know the peer by, because the looking glass matches a next hop to a
// router by that address. Every profile dials the daemon (ModeActive) and
// speaks IPv4 unicast alone, the one family the model computes. ZePort is left
// zero: the caller chooses how the daemon tells the speakers apart, one listen
// port each or one source address each.
//
// A speaker whose session kind the model left unspecified is refused.
func GenerateFromTopology(topology *Topology) ([]PeerProfile, error) {
	speakers := topology.Speakers()
	profiles := make([]PeerProfile, len(speakers))
	for index := range speakers {
		speaker := &speakers[index]
		internal, err := speaker.Session.internal()
		if err != nil {
			return nil, fmt.Errorf("topology: speaker %s: %w", speaker.Address, err)
		}
		profiles[index] = PeerProfile{
			Index:      index,
			ASN:        speaker.AS,
			RouterID:   speaker.Address,
			IsIBGP:     internal,
			RouteCount: len(speaker.Announcements),
			Mode:       ModeActive,
			HoldTime:   topologyHoldTime,
			Families:   []string{familyIPv4Unicast},
			Address:    speaker.Address,
			RouteSet:   &RouteSet{Announcements: slices.Clone(speaker.Announcements)},
		}
	}
	return profiles, nil
}

// internal reports whether the session kind is an iBGP one. The unspecified
// kind has no answer and is an error.
func (k SessionKind) internal() (bool, error) {
	switch k {
	case SessionKindInternal:
		return true, nil
	case SessionKindExternal:
		return false, nil
	case SessionKindUnspecified:
		// The refusal below answers for it: the model left the kind unset.
	}
	return false, fmt.Errorf("session kind %d is neither internal nor external: the model must set it", k)
}

// generateEBGPASNs returns count unique ASNs from the private range 64512-65534,
// excluding localAS.
func generateEBGPASNs(rng *rand.Rand, count int, localAS uint32) []uint32 {
	const (
		privateStart = 64512
		privateEnd   = 65534
	)

	available := make([]uint32, 0, privateEnd-privateStart+1)
	for asn := uint32(privateStart); asn <= privateEnd; asn++ {
		if asn != localAS {
			available = append(available, asn)
		}
	}

	// Shuffle and take first count elements.
	rng.Shuffle(len(available), func(i, j int) {
		available[i], available[j] = available[j], available[i]
	})

	if count > len(available) {
		count = len(available)
	}

	return available[:count]
}

// The Ze family names a generated scenario assigns. familyIPv4Unicast is the
// mandatory family present on all peers.
//
// Each name is read back from the registry that composed it
// (internal/core/family/registry.go), so this file chooses WHICH families a
// scenario exercises without spelling any of them a second time.
var (
	familyIPv4Unicast   = family.IPv4Unicast.String()
	familyIPv6Unicast   = family.IPv6Unicast.String()
	familyIPv4Multicast = family.IPv4Multicast.String()
	familyIPv6Multicast = family.IPv6Multicast.String()
	familyIPv4VPN       = vpn.IPv4VPN.String()
	familyIPv6VPN       = vpn.IPv6VPN.String()
	familyL2VPNEVPN     = evpn.L2VPNEVPN.String()
	familyIPv4Flow      = flowspec.IPv4FlowSpec.String()
	familyIPv6Flow      = flowspec.IPv6FlowSpec.String()
)

// rsFamilies are address families that bgp-rs can fully handle (forward + withdraw).
// Complex families (VPN, EVPN, FlowSpec) require hex-mode withdrawals that bgp-rs
// doesn't support yet — the text command parser can't round-trip their NLRI encoding.
//
// TODO: le chaos run currently only supports route-server mode (bgp-rs). Future modes:
//   - route-reflector: iBGP peers, cluster-id, all families (no NLRI re-encoding needed)
//   - router: best-path selection, all families via hex withdrawal path
//
// When those modes are added, allFamilies should be used for them, and rsFamilies
// only for route-server mode.
var rsFamilies = []string{
	familyIPv4Unicast,
	familyIPv6Unicast,
	familyIPv4Multicast,
	familyIPv6Multicast,
}

// allFamilies is the full set of address families for future router/reflector modes.
var allFamilies = []string{
	familyIPv4Unicast,
	familyIPv6Unicast,
	familyIPv4Multicast,
	familyIPv6Multicast,
	familyIPv4VPN,
	familyIPv6VPN,
	familyL2VPNEVPN,
	familyIPv4Flow,
	familyIPv6Flow,
}

// optionalFamilyWeights maps each optional family to its assignment probability.
// ipv4/unicast is mandatory and always assigned.
var optionalFamilyWeights = map[string]float64{
	familyIPv6Unicast:   0.7,
	familyIPv4Multicast: 0.3,
	familyIPv6Multicast: 0.2,
}

// buildFamilyPool returns the set of families available for assignment after
// applying include and exclude filters.
func buildFamilyPool(include, exclude []string) []string {
	var base []string
	if len(include) > 0 {
		// Include filter: only these families.
		allowed := make(map[string]bool, len(include))
		for _, f := range include {
			allowed[f] = true
		}
		for _, f := range allFamilies {
			if allowed[f] {
				base = append(base, f)
			}
		}
	} else {
		// Route-server mode: only families bgp-rs can fully handle.
		// See rsFamilies comment for future router/reflector modes.
		base = append(base, rsFamilies...)
	}

	if len(exclude) > 0 {
		excluded := make(map[string]bool, len(exclude))
		for _, f := range exclude {
			excluded[f] = true
		}
		filtered := base[:0]
		for _, f := range base {
			if !excluded[f] {
				filtered = append(filtered, f)
			}
		}
		base = filtered
	}

	// Ensure ipv4/unicast is always present.
	if !slices.Contains(base, familyIPv4Unicast) {
		base = append([]string{familyIPv4Unicast}, base...)
	}

	return base
}

// assignFamilies assigns a random subset of families to each peer.
// ipv4/unicast is always included. Other families are assigned with
// weighted probability from optionalFamilyWeights.
// A post-assignment pass ensures every family in the pool has at least
// 2 peers so that route transfer through the RR can be observed.
func assignFamilies(rng *rand.Rand, profiles []PeerProfile, pool []string) {
	for i := range profiles {
		families := []string{familyIPv4Unicast}
		for _, f := range pool {
			if f == familyIPv4Unicast {
				continue // Already included.
			}
			weight, ok := optionalFamilyWeights[f]
			if !ok {
				weight = 0.3 // Default for unknown families.
			}
			if rng.Float64() < weight {
				families = append(families, f)
			}
		}
		profiles[i].Families = families
	}

	// Ensure at least 2 peers per family so routes can flow sender → RR → receiver.
	ensureMinPeersPerFamily(rng, profiles, pool, 2)
}

// ensureMinPeersPerFamily adds families to random peers until every family
// in the pool has at least minPeers peers assigned. Skipped when there are
// fewer peers than minPeers (nothing useful to guarantee).
func ensureMinPeersPerFamily(rng *rand.Rand, profiles []PeerProfile, pool []string, minPeers int) {
	if len(profiles) < minPeers {
		return
	}
	for _, fam := range pool {
		// Count how many peers have this family.
		var have []int // indices that have it
		var lack []int // indices that don't
		for i := range profiles {
			if slices.Contains(profiles[i].Families, fam) {
				have = append(have, i)
			} else {
				lack = append(lack, i)
			}
		}
		for len(have) < minPeers && len(lack) > 0 {
			// Pick a random peer from lack.
			pick := rng.Intn(len(lack))
			idx := lack[pick]
			profiles[idx].Families = append(profiles[idx].Families, fam)
			have = append(have, idx)
			lack[pick] = lack[len(lack)-1]
			lack = lack[:len(lack)-1]
		}
	}
}

// assignHeavyPeers selects heavyCount peers to receive heavyRoutes instead of
// their default route count.
func assignHeavyPeers(rng *rand.Rand, profiles []PeerProfile, heavyCount, heavyRoutes int) {
	if heavyCount <= 0 || heavyCount > len(profiles) {
		return
	}

	// Build index list and shuffle to pick heavy peers.
	indices := make([]int, len(profiles))
	for i := range indices {
		indices[i] = i
	}

	rng.Shuffle(len(indices), func(i, j int) {
		indices[i], indices[j] = indices[j], indices[i]
	})

	for _, idx := range indices[:heavyCount] {
		profiles[idx].RouteCount = heavyRoutes
	}
}

// assignSlowPeers selects slowCount peers to read slowly, simulating
// backpressure on Ze's outbound writes. Uses the same shuffle-and-pick
// pattern as assignHeavyPeers.
func assignSlowPeers(rng *rand.Rand, profiles []PeerProfile, slowCount int, delay time.Duration) {
	if slowCount <= 0 || slowCount > len(profiles) {
		return
	}

	if delay == 0 {
		delay = 1 * time.Second // Default: 1s between reads.
	}

	indices := make([]int, len(profiles))
	for i := range indices {
		indices[i] = i
	}

	rng.Shuffle(len(indices), func(i, j int) {
		indices[i], indices[j] = indices[j], indices[i]
	})

	for _, idx := range indices[:slowCount] {
		profiles[idx].SlowRead = delay
	}
}
