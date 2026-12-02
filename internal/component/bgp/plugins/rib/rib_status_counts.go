// Design: docs/architecture/plugin/rib-storage-design.md — RIB status distinguishes paths from destinations
// Related: rib_commands.go — the status route count walk

package rib

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/textbuf"
)

type ribStatusCount struct {
	in       int
	out      int
	accepted int
	sent     int
}

func (c ribStatusCount) plus(other ribStatusCount) ribStatusCount {
	return ribStatusCount{
		in:       c.in + other.in,
		out:      c.out + other.out,
		accepted: c.accepted + other.accepted,
		sent:     c.sent + other.sent,
	}
}

type ribStatusCounts struct {
	byAddress map[string]ribStatusCount
	byOwner   map[string]ribStatusCount
}

func newRIBStatusCounts(peers int) ribStatusCounts {
	return ribStatusCounts{
		byAddress: make(map[string]ribStatusCount, peers),
		byOwner:   make(map[string]ribStatusCount, peers),
	}
}

func (c ribStatusCounts) add(owner uint64, address netip.Addr, count ribStatusCount) {
	path := address.String()
	c.byAddress[path] = c.byAddress[path].plus(count)
	if owner != 0 {
		var tb textbuf.Buffer
		tb.Uint(owner)
		key := tb.String()
		c.byOwner[key] = c.byOwner[key].plus(count)
	}
}

func encodeRIBStatusCounts(counts map[string]ribStatusCount, distinct bool) map[string]any {
	rows := make(map[string]any, len(counts))
	for key, count := range counts {
		row := map[string]any{"in": count.in, "out": count.out}
		if distinct {
			row["accepted-prefixes"] = count.accepted
			row["sent-prefixes"] = count.sent
		}
		rows[key] = row
	}
	return rows
}

// outDestinationCount uses the same semantic key as the advertised table,
// without its per-path identifier.
func outDestinationCount(routes map[ribOutKey]ribOutEntry) int {
	if len(routes) == 0 {
		return 0
	}
	distinct := make(map[ribOutKey]struct{}, len(routes))
	for key := range routes {
		key.PathID = 0
		distinct[key] = struct{}{}
	}
	return len(distinct)
}
