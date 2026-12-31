// Design: docs/architecture/plugin/rib-storage-design.md — inspecting paths for one route
// Design: docs/architecture/api/commands.md — unified show rib route row layout and nested BGP attributes
// Related: rib_pipeline_covering.go — the received trie walks used by detail
// Related: rib_pipeline_best.go — reusable best-path explanation

package rib

import (
	"encoding/binary"
	"iter"
	"net/netip"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/store"
)

type routeDetailPath struct {
	row    map[string]any // the row's attributes, where the provenance goes
	full   map[string]any // the row itself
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

// enrichRouteProvenance drains source and enriches each matching route row
// lazily with route provenance fields (`attributes-changed-at`,
// `source-peer-owner`, `source-connection-id`, `source-router-id`,
// `peer-type`, `advertised-peers`, and `learned-best-path`), omitting
// `advertised-peers` and `learned-best-path` when empty (AC-6, R-8).
func (r *RIBManager) enrichRouteProvenance(source pipelineIterator) map[string]any {
	type prefixKey struct {
		fam    family.Family
		prefix netip.Prefix
	}
	type prefixProvenance struct {
		advertised []detailAdvertisedPeer
		bySource   map[detailSourcePath][]detailAdvertisedPeer
		selection  *reasonEntry
	}
	cache := make(map[prefixKey]prefixProvenance)
	rows := make([]map[string]any, 0)

	for {
		item, ok := source.Next()
		if !ok {
			break
		}
		dp := r.detailPath(&item)
		prefix := item.route
		if !prefix.IsValid() {
			prefix, _ = netip.ParsePrefix(item.Prefix)
		}
		if prefix.IsValid() {
			key := prefixKey{fam: item.Family, prefix: prefix}
			prov, cached := cache[key]
			if !cached {
				adv, bySrc := r.detailAdvertisements(item.Family, prefix)
				prov = prefixProvenance{
					advertised: adv,
					bySource:   bySrc,
					selection:  r.detailLearnedSelection(item.Family, prefix),
				}
				cache[key] = prov
			}
			if peers := prov.bySource[dp.source]; len(peers) > 0 {
				dp.row["advertised-peers"] = peers
			} else if !dp.source.recorded() && len(prov.advertised) > 0 {
				dp.row["advertised-peers"] = prov.advertised
			}
			if prov.selection != nil {
				dp.row["learned-best-path"] = prov.selection
			}
		}
		rows = append(rows, dp.full)
	}
	return map[string]any{showRowsEnvelopeKey: rows}
}

// detailPath is the row of one path with its provenance. The provenance is
// BGP's own, so it sits under the row's `attributes` beside the peer (C-2);
// the row itself is showRow's, every core key on it. result.row is the
// attributes map, which the caller extends; result.full is the row.
func (r *RIBManager) detailPath(item *RouteItem) routeDetailPath {
	full := showRow(item)
	row, _ := full[rowKeyAttributes].(map[string]any)
	result := routeDetailPath{row: row, full: full}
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
