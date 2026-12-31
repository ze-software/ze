// Design: docs/architecture/rib/unified-locrib.md — BGP `| totals` and `| histogram` in show rib's ribrows shapes.
// Related: rib_pipeline.go — pipeline terminals and item walks.

package rib

import (
	"encoding/json"
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/core/rib/ribrows"
)

// totalsTerminal drains the upstream and counts rows one at a time into show
// rib's ribrows.Totals format (one row per family and protocol, with
// routes-total, prefixes-total and routes-selected matching the routes envelope).
type totalsTerminal struct {
	upstream pipelineIterator
	meta     PipelineMeta
	drained  bool
}

func newTotalsTerminal(upstream pipelineIterator) *totalsTerminal {
	return &totalsTerminal{upstream: upstream}
}

func (t *totalsTerminal) Next() (RouteItem, bool) {
	if !t.drained {
		t.drain()
	}
	return RouteItem{}, false
}

func (t *totalsTerminal) drain() {
	t.drained = true

	var counter ribrows.TotalsCounter
	var prefixBuf []byte
	count := 0
	for {
		item, ok := t.upstream.Next()
		if !ok {
			break
		}
		count++
		protocol := protocolNameBGP
		if item.injected != "" {
			protocol = item.injected
		}
		prefixBuf = appendItemDestination(prefixBuf[:0], &item)
		counter.Count(item.Family, protocol, prefixBuf, itemSelection(item.selected))
	}

	t.meta.Count = count
	data, err := json.Marshal(counter.Totals())
	if err != nil {
		t.meta.Refusal = err
		return
	}
	t.meta.JSON = string(data)
}

func (t *totalsTerminal) Meta() PipelineMeta {
	if !t.drained {
		t.drain()
	}
	return t.meta
}

// itemSelection converts a route row's selection state into ribrows.Selection
// so TotalsCounter and the routes envelope agree by construction.
func itemSelection(state selectionState) ribrows.Selection {
	switch state {
	case selectionSelected:
		return ribrows.SelectionSelected
	case selectionNotSelected:
		return ribrows.SelectionNotSelected
	case selectionUnknown:
		return ribrows.SelectionUnspecified
	default:
		panic("BUG: rib: selectionState outside its set")
	}
}

// appendItemDestination appends item's canonical destination key to buf so
// TotalsCounter and HistogramCounter count received and advertised copies of
// the same route (including FlowSpec rules whose wire length encoding differs
// between directions) as one prefix.
func appendItemDestination(buf []byte, item *RouteItem) []byte {
	switch {
	case item.route.IsValid():
		return item.route.AppendTo(buf)
	case item.nativeDestination != "":
		return append(buf, item.nativeDestination...)
	default:
		return append(buf, item.Prefix...)
	}
}

// itemPrefixLength answers the prefix length of item for `| histogram`, or the
// zero PrefixLength (JSON null) for families whose routes carry no prefix
// length (such as EVPN or FlowSpec). VPN routes carry "<RD> <prefix>" and count
// at the length of their IP prefix.
func itemPrefixLength(item *RouteItem) ribrows.PrefixLength {
	if item.route.IsValid() {
		return ribrows.PrefixLengthOf(item.route.Bits())
	}
	text := item.Prefix
	if isVPNFamily(item.Family) {
		if _, after, ok := strings.Cut(text, " "); ok {
			text = after
		}
	}
	if pfx, err := netip.ParsePrefix(text); err == nil {
		return ribrows.PrefixLengthOf(pfx.Bits())
	}
	return ribrows.PrefixLength{}
}
