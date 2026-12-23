// Design: docs/architecture/bgp/structural-forwarding.md -- a withheld route gives back the configured one it displaced
// Related: peer_static_restore.go -- staticRouteKey, the key form both sides are read in, and the hand-back
// Related: refused_give_back.go -- the refresh that reads the names of recorded routes

package reactor

import (
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
)

// routeName is what tells one route from another whoever announces it: the
// family, the Path Identifier, and the prefix key of the family. The key has the
// form of a withdrawal, so a label is never part of it (staticRouteKey).
type routeName struct {
	family family.Family
	pathID uint32
	key    string
}

// staticRouteName returns the name of r.
func staticRouteName(r *StaticRoute) routeName {
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	return routeName{family: r.Family(), pathID: r.PathID, key: string(staticRouteKey(r, scratch[:]))}
}

// staticRouteIndex finds a configured static route by its name. It is immutable.
type staticRouteIndex struct {
	routes []StaticRoute
	byName map[routeName]int
}

// newStaticRouteIndex indexes routes. The first of two routes with one name wins.
func newStaticRouteIndex(routes []StaticRoute) *staticRouteIndex {
	index := &staticRouteIndex{routes: routes, byName: make(map[routeName]int, len(routes))}
	for i := range routes {
		name := staticRouteName(&routes[i])
		if _, taken := index.byName[name]; !taken {
			index.byName[name] = i
		}
	}
	return index
}

// find returns the static route that names the route of fam with Path Identifier
// pathID and native NLRI raw, nil for none.
//
// RFC 8277 Section 2.4: "Upon reception, the value of the Compatibility field
// MUST be ignored." A withdrawn labeled or VPN NLRI carries that field where the
// announcement carried its label stack, so the label is not part of the name, and
// a configured route is named whatever label it was given.
func (x *staticRouteIndex) find(fam family.Family, pathID uint32, raw []byte) *StaticRoute {
	if len(x.routes) == 0 {
		return nil
	}
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	key, err := nlrisplit.GetPrefixKey(fam)(raw, scratch[:], true)
	// refuse-by-default: guards restoreConfiguredWhere -- an NLRI the family cannot frame names no configured route
	if err != nil {
		return nil
	}
	at, found := x.byName[routeName{family: fam, pathID: pathID, key: string(key)}]
	// refuse-by-default: guards restoreConfiguredWhere -- no configured route has that name, so none is given back
	if !found {
		return nil
	}
	return &x.routes[at]
}

// forNLRI returns the static route that names n, nil for none.
func (x *staticRouteIndex) forNLRI(n nlri.NLRI) *StaticRoute {
	if n == nil {
		return nil
	}
	if len(x.routes) == 0 {
		return nil
	}
	return x.find(n.Family(), n.PathID(), originNativeBytes(n))
}

// staticIndex returns the index of p's configured static routes. It is built once
// for each set: every writer of PeerSettings.StaticRoutes replaces the slice and
// none changes its elements (sameStaticRouteSet). A policy can deny most of a full
// table to a peer, and each denied route is looked up here. MUST be called without
// p.mu held.
func (p *Peer) staticIndex() *staticRouteIndex {
	routes := p.staticRoutes()
	if index := p.staticIndexed.Load(); index != nil && sameStaticRouteSet(index.routes, routes) {
		return index
	}
	index := newStaticRouteIndex(routes)
	p.staticIndexed.Store(index)
	return index
}

// directEntryIndex finds a recorded route of a participant by its name.
type directEntryIndex map[routeName]int

// indexDirectEntries returns the place in entries of each route, by its name.
func indexDirectEntries(entries []directOriginSnapshotEntry) directEntryIndex {
	index := make(directEntryIndex, len(entries))
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	for i := range entries {
		entry := &entries[i]
		key, err := nlrisplit.GetPrefixKey(entry.family)(entry.build.native, scratch[:], true)
		if err != nil {
			continue // Such a route names no configured one.
		}
		name := routeName{family: entry.family, pathID: entry.pathID, key: string(key)}
		if _, taken := index[name]; !taken {
			index[name] = i
		}
	}
	return index
}

// covers reports whether a recorded route has the name of r.
func (x directEntryIndex) covers(r *StaticRoute) bool {
	if len(x) == 0 {
		return false
	}
	_, found := x[staticRouteName(r)]
	return found
}

// coveredByDirect returns the question whether a recorded route of entries has the
// name of a configured one. The index is built at the first question, so a peer
// with no configured route pays nothing.
func coveredByDirect(entries []directOriginSnapshotEntry) func(*StaticRoute) bool {
	var index directEntryIndex
	return func(r *StaticRoute) bool {
		if index == nil {
			index = indexDirectEntries(entries)
		}
		return index.covers(r)
	}
}
