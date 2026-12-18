// Design: docs/architecture/plugin/rib-storage-design.md — RIB status distinguishes paths from destinations
// Related: rib_commands.go — the status route count walk

package rib

import (
	"net/netip"
	"slices"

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

type ribStatusOwnerEntry struct {
	address netip.Addr
	name    string
	count   ribStatusCount
}

type ribStatusCounts struct {
	byAddress     map[string]ribStatusCount
	nameByAddress map[string]string
	ambiguousAddr map[string]bool
	byOwner       map[uint64]ribStatusOwnerEntry
}

func newRIBStatusCounts(peers int) ribStatusCounts {
	return ribStatusCounts{
		byAddress:     make(map[string]ribStatusCount, peers),
		nameByAddress: make(map[string]string, peers),
		ambiguousAddr: make(map[string]bool),
		byOwner:       make(map[uint64]ribStatusOwnerEntry, peers),
	}
}

func (c ribStatusCounts) add(owner uint64, address netip.Addr, peerName string, count ribStatusCount) {
	path := address.String()
	c.byAddress[path] = c.byAddress[path].plus(count)
	if peerName != "" && !c.ambiguousAddr[path] {
		if prev, seen := c.nameByAddress[path]; seen && prev != peerName {
			delete(c.nameByAddress, path)
			c.ambiguousAddr[path] = true
		} else {
			c.nameByAddress[path] = peerName
		}
	}
	if owner != 0 {
		entry := c.byOwner[owner]
		entry.address = address
		if peerName != "" {
			entry.name = peerName
		}
		entry.count = entry.count.plus(count)
		c.byOwner[owner] = entry
	}
}

// addPeerKey records a count under a composite peer key (for injected protocol
// RIBs such as BMP, whose peer keys include the monitored router identity).
func (c ribStatusCounts) addPeerKey(peerKey string, count ribStatusCount) {
	c.byAddress[peerKey] = c.byAddress[peerKey].plus(count)
}

func (c ribStatusCounts) encodeAddressRows(distinct bool) []map[string]any {
	addrs := make([]string, 0, len(c.byAddress))
	for addr := range c.byAddress {
		addrs = append(addrs, addr)
	}
	slices.Sort(addrs)

	rows := make([]map[string]any, 0, len(addrs))
	for _, addr := range addrs {
		count := c.byAddress[addr]
		row := map[string]any{
			rowKeyAddress: addr,
			"in":          count.in,
			"out":         count.out,
		}
		if name := c.nameByAddress[addr]; name != "" {
			row[rowKeyPeer] = name
		}
		if distinct {
			row["accepted-prefixes"] = count.accepted
			row["sent-prefixes"] = count.sent
		}
		rows = append(rows, row)
	}
	return rows
}

func (c ribStatusCounts) encodeOwnerRows(distinct bool) []map[string]any {
	owners := make([]uint64, 0, len(c.byOwner))
	for owner := range c.byOwner {
		owners = append(owners, owner)
	}
	slices.Sort(owners)

	rows := make([]map[string]any, 0, len(owners))
	for _, owner := range owners {
		entry := c.byOwner[owner]
		row := map[string]any{
			kwBoundOwner: textbuf.StringUint(owner),
			"in":         entry.count.in,
			"out":        entry.count.out,
		}
		if entry.address.IsValid() {
			row[rowKeyAddress] = entry.address.String()
		}
		if entry.name != "" {
			row[rowKeyPeer] = entry.name
		}
		if distinct {
			row["accepted-prefixes"] = entry.count.accepted
			row["sent-prefixes"] = entry.count.sent
		}
		rows = append(rows, row)
	}
	return rows
}

// outDestinationCount uses the same semantic key as the advertised table,
// without its per-path identifier.
func outDestinationCount(routes ribOutFamilyView) int {
	return routes.DistinctPrefixCount()
}
