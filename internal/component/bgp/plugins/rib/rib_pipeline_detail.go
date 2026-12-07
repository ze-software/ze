// Design: docs/architecture/plugin/rib-storage-design.md — inspecting paths for one route
// Related: rib_pipeline_covering.go — the received trie walks used by detail
// Related: rib_pipeline_best.go — reusable best-path explanation

package rib

import (
	"cmp"
	"encoding/binary"
	"iter"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/store"
)

func parseDetailWalk(value string) (receivedWalk, string) {
	if strings.Contains(value, "/") {
		prefix, problem := parseExactPrefix(value)
		if problem != "" {
			return nil, problem
		}
		return exactRead{prefix: prefix}, ""
	}
	address, problem := parseCoveringAddress(value)
	if problem != "" {
		return nil, problem
	}
	return coveringRead{address: address}, ""
}

type routePrefixDetail struct {
	family family.Family
	prefix netip.Prefix
	paths  []routeDetailPath
}

type routeDetailPath struct {
	row    map[string]any
	source detailSourcePath
}

// detailSourcePath identifies the generation and ADD-PATH identity of an
// original received path. The advertised path ID belongs to the destination.
type detailSourcePath struct {
	owner, connection, message, policyEpoch uint64
	pathID                                  uint32
	addPath                                 bool
}

func (s detailSourcePath) recorded() bool {
	return s.owner != 0 && s.connection != 0 && s.message != 0
}

func (r *RIBManager) routeDetail(source pipelineIterator, scope, query string, walk receivedWalk) any {
	// The trie walks only routes covering the address or exactly matching
	// the prefix. For an address the selected prefix can differ by family.
	_, isLookup := walk.(coveringRead)
	byFamily := make(map[family.Family]*routePrefixDetail)
	for {
		item, ok := source.Next()
		if !ok {
			break
		}
		prefix := item.route
		if !prefix.IsValid() {
			prefix, _ = netip.ParsePrefix(item.Prefix)
		}
		if !prefix.IsValid() {
			continue
		}
		current := byFamily[item.Family]
		if current == nil || isLookup && prefix.Bits() > current.prefix.Bits() {
			current = &routePrefixDetail{family: item.Family, prefix: prefix}
			byFamily[item.Family] = current
		}
		if prefix == current.prefix {
			current.paths = append(current.paths, r.detailPath(item))
		}
	}

	results := make([]map[string]any, 0, len(byFamily))
	families := make([]family.Family, 0, len(byFamily))
	for fam := range byFamily {
		families = append(families, fam)
	}
	slices.SortFunc(families, func(a, b family.Family) int {
		if order := cmp.Compare(a.AFI, b.AFI); order != 0 {
			return order
		}
		return cmp.Compare(a.SAFI, b.SAFI)
	})
	for _, fam := range families {
		detail := byFamily[fam]
		advertised, bySource := r.detailAdvertisements(fam, detail.prefix)
		paths := make([]map[string]any, 0, len(detail.paths))
		for _, path := range detail.paths {
			if peers := bySource[path.source]; len(peers) != 0 {
				path.row["advertised-peers"] = peers
			}
			paths = append(paths, path.row)
		}
		row := map[string]any{
			rowKeyFamily:       fam,
			"prefix":           detail.prefix.String(),
			"path-count":       len(paths),
			"paths":            paths,
			"advertised-peers": advertised,
		}
		if selection := r.detailLearnedSelection(fam, detail.prefix); selection != nil {
			row["learned-best-path"] = selection
		}
		results = append(results, row)
	}
	return map[string]any{
		"query": query, "scope": scope, "match-count": len(results), "matches": results,
	}
}

func (r *RIBManager) detailPath(item RouteItem) routeDetailPath {
	row := showRow(item)
	result := routeDetailPath{row: row}
	if !item.HasInEntry {
		return result
	}
	changedAt := item.InEntry.ChangedAt
	if r.routeClock.source != nil && changedAt != storage.RouteTimeUnrecorded {
		// The retained reading is monotonic, with whole-second resolution.
		seconds := time.Duration(changedAt-1) * time.Second
		row["attributes-changed-at"] = r.routeClock.epoch.Add(seconds).UTC().Format(time.RFC3339)
	}
	owner := item.InEntry.SourcePeerOwner()
	connection := item.InEntry.SourceConnectionID()
	if owner == 0 {
		return result
	}
	if connection == 0 {
		return result
	}
	result.source = detailSourcePath{owner: owner, connection: connection, message: item.InEntry.MsgID,
		policyEpoch: item.InEntry.SourcePolicyEpoch, pathID: item.pathID, addPath: item.addPath}
	row["source-peer-owner"] = owner
	row["source-connection-id"] = connection
	r.peerMu.RLock()
	if observed := r.peerMeta[owner]; observed != nil && observed.ConnectionID == connection {
		if observed.RemoteRouterID != 0 {
			var address [4]byte
			binary.BigEndian.PutUint32(address[:], observed.RemoteRouterID)
			row["source-router-id"] = netip.AddrFrom4(address).String()
		}
		if observed.LocalASN != 0 && observed.PeerASN != 0 {
			link := "external"
			if observed.IsIBGP {
				link = "internal"
			}
			row["peer-type"] = link
		}
	}
	r.peerMu.RUnlock()
	return result
}

type detailAdvertisedPeer struct {
	Peer  string `json:"peer"`
	Owner uint64 `json:"peer-owner"`
}

func (r *RIBManager) detailAdvertisements(fam family.Family, prefix netip.Prefix) ([]detailAdvertisedPeer, map[detailSourcePath][]detailAdvertisedPeer) {
	needle := ribOutKey{Prefix: prefix}
	// Labeled unicast keys store the plain CIDR wire bytes in Native.
	var labeled ribOutKey
	if fam.SAFI == family.SAFIMPLSLabel {
		var buf [17]byte
		labeled.Native = string(store.PrefixToNLRIInto(prefix, buf[:]))
	}
	r.peerMu.RLock()
	owners := make([]uint64, 0)
	r.ribOut.RangePeers(func(owner uint64) bool {
		if r.ribOut.HasFamily(owner, fam) {
			owners = append(owners, owner)
		}
		return true
	})
	r.peerMu.RUnlock()
	slices.Sort(owners)
	peers := make([]detailAdvertisedPeer, 0)
	bySource := make(map[detailSourcePath][]detailAdvertisedPeer)
	for _, owner := range owners {
		r.peerMu.RLock()
		address, known := r.peerAddressLocked(owner)
		if !known {
			r.peerMu.RUnlock()
			continue
		}
		peer := detailAdvertisedPeer{Peer: address.String(), Owner: owner}
		found := false
		routes := r.ribOut.FamilyView(owner, fam)
		for entry := range sentPathsAtPrefix(routes, needle, labeled, r.sentUsesSingleKeyLocked(owner, fam)) {
			if !found {
				peers = append(peers, peer)
				found = true
			}
			source := detailSourcePath{owner: entry.SourceOwner, connection: entry.SourceConnectionID,
				message: entry.SourceMessageID, policyEpoch: entry.SourcePolicyEpoch,
				pathID: entry.SourcePath, addPath: entry.SourceAddPath}
			if source.recorded() && !entry.LocalOrigin {
				matches := bySource[source]
				if len(matches) == 0 || matches[len(matches)-1].Owner != owner {
					bySource[source] = append(matches, peer)
				}
			}
		}
		r.peerMu.RUnlock()
	}
	return peers, bySource
}

func sentPathsAtPrefix(routes ribOutFamilyView, needle, labeled ribOutKey, singleKey bool) iter.Seq[ribOutEntry] {
	return func(yield func(ribOutEntry) bool) {
		if singleKey {
			if entry, exists := routes.Get(needle); exists && !yield(entry) {
				return
			}
			if labeled.Native != "" {
				if entry, exists := routes.Get(labeled); exists {
					yield(entry)
				}
			}
			return
		}
		routes.Range(func(key ribOutKey, entry ribOutEntry) bool {
			key.PathID = 0
			if key == needle {
				return yield(entry)
			}
			if labeled.Native != "" && key == labeled {
				return yield(entry)
			}
			return true
		})
	}
}

func (r *RIBManager) detailLearnedSelection(fam family.Family, prefix netip.Prefix) *reasonEntry {
	var buf [17]byte
	nlri := store.PrefixToNLRIInto(prefix, buf[:])
	r.peerMu.RLock()
	candidates := r.gatherCandidatesForLocked(fam, nlri, false, candidateAdmissionInspect)
	r.peerMu.RUnlock()
	defer releaseCandidates(candidates)
	learned := partitionReceivedCandidates(candidates)
	return explainBestCandidates(fam, prefix.String(), candidates[:learned])
}
