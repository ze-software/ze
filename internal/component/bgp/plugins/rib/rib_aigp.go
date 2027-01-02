// Design: docs/architecture/route-selection.md
// RFC: standards/rfc/short/rfc7311.md -- Sections 3.4.3 and 4.1
package rib

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/store"
)

// runAIGPSelection never enters BGP or Loc-RIB locks from an OnChange callback.
// Bursts coalesce, while a change during a scan leaves a second scan pending.
// The initial scan covers changes made before the subscription was installed.
// It also runs when this router got or lost an address (setRouterAddresses). A
// forked RIB elects for both at its next poll of the engine (runRemoteMetrics).
func (r *RIBManager) runAIGPSelection(ctx context.Context) {
	if r.forkRIB != nil {
		r.runRemoteMetrics(ctx)
		return
	}
	loc := r.locRIB.Load()
	if loc == nil {
		return
	}
	changed := make(chan struct{}, 1)
	unsubscribe := loc.OnChange(func(_ locrib.Change) {
		select {
		case changed <- struct{}{}:
		default:
		}
	})
	defer unsubscribe()
	r.reselectAIGPRoutes()
	for {
		select {
		case <-ctx.Done():
			return
		case <-changed:
		case <-r.selfNextHopsMoved:
		}
		// A new address also brings its connected route. One election answers both
		// wakes, because it reads the routes and the addresses as they are now.
		select {
		case <-changed:
		default:
		}
		select {
		case <-r.selfNextHopsMoved:
		default:
		}
		r.reselectAIGPRoutes()
	}
}

// reselectAIGPRoutes runs best-path selection again over every stored
// prefix and publishes what changed. Three inputs change a winner without an
// UPDATE: a next-hop distance (RFC 7311 AIGP, the loop above), an address of this
// router (RFC 4271 Section 5.1.3, the same loop) and a selection rule a config
// reload installed (installConfig, config_tx.go). The name predates the last two,
// and an RFC-tagged test calls it.
//
// One election runs per route, not per stored path: every peer that holds a
// prefix stores it, and one election already gathers every peer's path, so a
// walk per stored path ran the same election once per peer holding it. The
// config reload runs this walk inside its apply deadline.
func (r *RIBManager) reselectAIGPRoutes() {
	// Reset overflow counters before the full-table scan while keeping tracked
	// entries intact: routes that still overflow re-count accurately without
	// inflating across repeated reselections, and full resolution clears to 0.
	r.clearUnresolvedOverflow()
	// Copy keys while their pools are retained by PeerRIB.Iterate, then release
	// every read lock before checkBestPathChange can publish into Loc-RIB.
	var keys []affectedPrefix
	elected := make(map[reselectKey]struct{})
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	r.peerMu.RLock()
	collect := func(routes *storage.PeerRIB) {
		addPath := routes.AddPathFamilies()
		routes.Iterate(func(fam family.Family, nlri []byte, entry storage.RouteEntry) bool {
			key, ok := newReselectKey(fam, nlri, addPath[fam], scratch[:])
			if ok {
				if _, seen := elected[key]; seen {
					return true
				}
				elected[key] = struct{}{}
			}
			keys = append(keys, affectedPrefix{fam: fam, nlriBytes: bytes.Clone(nlri), addPath: addPath[fam]})
			return true
		})
	}
	for _, routes := range r.bgpPeers {
		collect(routes)
	}
	for _, routes := range r.ribInPool[bgpProtocolID] {
		collect(routes)
	}
	if r.vrfLeaks != nil {
		for pk := range r.vrfLeaks.byPrefix {
			key := reselectKey{fam: pk.fam, pfx: pk.pfx}
			if _, seen := elected[key]; seen {
				continue
			}
			var nlriBuf [cidrKeyOctetsMax]byte
			nlri := store.PrefixToNLRIInto(pk.pfx, nlriBuf[:])
			if nlri == nil {
				continue
			}
			elected[key] = struct{}{}
			keys = append(keys, affectedPrefix{fam: pk.fam, nlriBytes: bytes.Clone(nlri)})
		}
	}
	r.peerMu.RUnlock()
	batch := r.beginForkedBatch()
	defer batch.end()
	pass := r.beginAggregateReselection()
	defer pass.end()
	for _, key := range keys {
		change, changed := r.electRoute(key.fam, key.nlriBytes, key.addPath, false, nil, pass)
		if changed {
			r.publishElected([]bestChangeEntry{change}, key.fam)
		}
	}
}

// reselectKey names one election: the family and the key the election is
// keyed by, the prefix for a CIDR family and the route key for any other
// (checkRouteBestChange). The path identifier is in neither, so the paths of
// one prefix from several peers or add-path ids share one key.
type reselectKey struct {
	fam   family.Family
	pfx   netip.Prefix
	route string
}

// newReselectKey returns the election key of one stored NLRI. A NLRI no key
// can be computed for answers false; the caller then elects it on its own, and
// checkRouteBestChange refuses it there as it does for an UPDATE.
func newReselectKey(fam family.Family, nlri []byte, addPath bool, scratch []byte) (reselectKey, bool) {
	if storage.IsCIDRFamily(fam) {
		_, pfx, ok := parsePrevKey(fam, nlri, addPath)
		return reselectKey{fam: fam, pfx: pfx}, ok
	}
	route, ok := routeIdentity(fam, nlri, addPath, false, scratch)
	return reselectKey{fam: fam, route: string(route)}, ok
}

// entryAIGP reads the first metric from OtherAttrs' type/flags/uint16-length
// storage framing. That framing differs from a BGP path-attribute header.
func entryAIGP(entry storage.RouteEntry) (uint64, bool) {
	stored := entry.Attributes()
	if !stored.HasOtherAttrs() {
		return 0, false
	}
	data, err := stored.OtherAttrs()
	if err != nil {
		return 0, false
	}
	for off := 0; off+4 <= len(data); {
		code := attribute.AttributeCode(data[off])
		length := int(binary.BigEndian.Uint16(data[off+2:]))
		off += 4
		if length > len(data)-off {
			return 0, false
		}
		if code == attribute.AttrAIGP {
			value := data[off : off+length]
			metric, err := attribute.AIGPMetricOffset(value)
			if err != nil {
				return 0, false
			}
			if metric < 0 {
				return 0, false
			}
			return binary.BigEndian.Uint64(value[metric:]), true
		}
		off += length
	}
	return 0, false
}
