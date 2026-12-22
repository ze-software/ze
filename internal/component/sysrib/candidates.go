// Design: docs/architecture/rib/unified-locrib.md -- the Loc-RIB candidate paths bare show rib lists, the hidden paths and the chain that hid each
// Related: show_rib.go -- showRIBAnswer, which turns each candidateEntry into the flat rows of show rib
// Related: route_view_worker_operations.go -- routeViewClient.Candidates, which pages the daemon scan
// Related: route_view_candidates.go -- readCandidates, the daemon scan that renders each prefix with candidateEntryOf

package sysrib

import (
	"net/netip"

	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
)

// candidatePath is one path a protocol offered for a prefix: selected,
// standing by, or hidden by an import chain. It is the record the daemon scan
// sends the system RIB plugin, never an answer: show rib renders it as one
// flat row per next hop (showRIBAnswer).
type candidatePath struct {
	Source    string     `json:"source"`
	Instance  uint32     `json:"instance"`
	NextHop   netip.Addr `json:"next-hop,omitzero"`
	Interface string     `json:"interface,omitempty"`
	// NextHopTableID is the table NextHop is looked up in, 0 for the path's own.
	// show rib prints it nowhere: it joins a row to the forwarding member of one
	// of two next hops that share an address.
	NextHopTableID uint32 `json:"next-hop-table-id,omitempty"`
	// ECMP is the path's own equal-cost next hops (locrib.Path.ECMP), for a
	// producer whose one path names a whole next-hop set (BGP multipath, a
	// static route with several next hops). Empty for every other path.
	ECMP     []candidateNextHop `json:"ecmp,omitempty"`
	Distance uint8              `json:"distance"`
	Metric   uint32             `json:"metric"`
	// Tag is present only when the producer states one (HasTag): zero is a
	// real tag, so the absent case is a nil pointer, not 0.
	Tag       *uint32 `json:"tag,omitempty"`
	Level     uint8   `json:"level,omitempty"`
	RouteType string  `json:"route-type,omitempty"`
	Selected  bool    `json:"selected"`
	Hidden    bool    `json:"hidden"`
	// HiddenBy is "source" or "central"; Chain is the attachment whose chain
	// hid the path ("isis import", "rib import"). Both are omitted for a path
	// no chain hid.
	HiddenBy string `json:"hidden-by,omitempty"`
	Chain    string `json:"chain,omitempty"`
}

// candidateNextHop is one target of a path's own equal-cost next-hop set.
type candidateNextHop struct {
	NextHop   netip.Addr `json:"next-hop,omitzero"`
	Interface string     `json:"interface,omitempty"`
	OnLink    bool       `json:"on-link,omitempty"`
	Weight    uint8      `json:"weight,omitempty"`
	// NextHopTableID is the path's own candidatePath.NextHopTableID.
	NextHopTableID uint32 `json:"next-hop-table-id,omitempty"`
}

// candidateEntry is one prefix of one route table and every path offered for it. A prefix is the
// unit the daemon scan pages, because its paths are judged together.
type candidateEntry struct {
	Prefix  netip.Prefix    `json:"prefix"`
	Family  family.Family   `json:"family"`
	TableID uint32          `json:"table-id"`
	Paths   []candidatePath `json:"paths"`
}

// candidateEntryOf renders one PathGroup of table: every Loc-RIB path for the prefix,
// hidden ones included. A hidden path is stored in the Loc-RIB but never
// selected, so the selected state alone cannot show it. The chain is read from
// the path (HiddenBy, written by the gate when it hid the path), so the answer
// is the verdict the RIB acted on, not a fresh evaluation that a reload in
// flight could change. readCandidates calls it for each prefix it scans.
func candidateEntryOf(table uint32, fam family.Family, prefix netip.Prefix, g *locrib.PathGroup) candidateEntry {
	e := candidateEntry{Prefix: prefix, Family: fam, TableID: table, Paths: make([]candidatePath, 0, len(g.Paths))}
	for i := range g.Paths {
		e.Paths = append(e.Paths, candidatePathOf(&g.Paths[i], i == g.Best))
	}
	return e
}

// candidatePathOf renders one path.
func candidatePathOf(p *locrib.Path, selected bool) candidatePath {
	c := candidatePath{
		Source:    redistevents.ProtocolName(p.Source),
		Instance:  p.Instance,
		NextHop:   p.NextHop,
		Interface: p.Interface,
		Distance:  p.AdminDistance,
		Metric:    p.Metric,
		Level:     uint8(p.Level),
		Selected:  selected,
		Hidden:    p.Hidden,

		NextHopTableID: p.NextHopTableID,
	}
	if len(p.ECMP) > 0 {
		c.ECMP = make([]candidateNextHop, len(p.ECMP))
		for i, hop := range p.ECMP {
			c.ECMP[i] = candidateNextHop{NextHop: hop.Addr, Interface: hop.Interface, OnLink: hop.OnLink, Weight: hop.Weight, NextHopTableID: p.NextHopTableID}
		}
	}
	if p.HasTag {
		tag := p.Tag
		c.Tag = &tag
	}
	if name, ok := policy.RouteTypeName(p.OSPFRouteType); ok {
		c.RouteType = name
	}
	if p.HiddenBy != ribpolicy.ChainRoleUnspecified {
		c.HiddenBy = p.HiddenBy.String()
		if chain, ok := policy.ImportAttachment(p.Source, p.HiddenBy); ok {
			c.Chain = chain
		}
	}
	return c
}
