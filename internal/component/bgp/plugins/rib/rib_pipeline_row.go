// Design: docs/architecture/rib/unified-locrib.md -- the show rib row every protocol provider answers
// Overview: rib_pipeline.go -- the sources whose items these rows write
// Related: rib_pipeline_best.go -- the | best walk, one row per member path of BGP's selection
// Related: rib_pipeline_bestfact.go -- the best and exclusion facts a row carries

package rib

import (
	"encoding/json"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The core keys of a show rib row this file writes beside rowKeyPrefix,
// rowKeyFamily, rowKeyNextHop and rowKeyAge. They are the json keys of
// ribrows.Core, the one declaration of the row (umbrella D-3, child 3's E-1):
// TestBGPBestEnvelope and TestBGPRowCoreKeysAndAttributes compare every BGP
// row with ribrows.CoreColumns, so a key added there and not written here is
// a red test, not a silent gap. BGP writes its rows itself, rather than
// through ribrows.Core, because `metric` is null on a path without MED and
// `age` null on a best row, values Core cannot say.
const (
	rowKeyProtocol     = "protocol"
	rowKeySelected     = "selected"
	rowKeyInterface    = "interface"
	rowKeyDistance     = "distance"
	rowKeyMetric       = "metric"
	rowKeyTable        = "table"
	rowKeyTableID      = ribrows.KeyTableID
	rowKeyRouteType    = "route-type"
	rowKeyHidden       = "hidden"
	rowKeyHiddenReason = "hidden-reason"
	rowKeyECMPPaths    = "ecmp-paths"
)

// rowTableDefault is the routing table every one of BGP's own rows sits in
// (E-3). An injected protocol's row sits in none of Ze's tables and writes
// `table` null with no `attributes.table-id`. A row of a table that has a number
// and no name also writes `table` null, and does carry `attributes.table-id`.
const rowTableDefault = "default"

// showRow is the one row of every BGP route answer: received, advertised,
// sent-received, candidates, `| best` and an injected protocol's rows alike.
// The fourteen core keys of a show rib row are all present, a key BGP holds
// no value for written null, never a zero (E-1): `interface`, `distance` and
// `route-type` are always null, because BGP holds no outgoing interface,
// offers the Loc-RIB no distance and has no OSPF path type. BGP's own fields
// and the path attributes sit under `attributes` (routeRowAttributes). The
// streamed walks (routeRowWriter), the whole documents (routesDocument), the
// provenance rows (detailPath) and the match stage (showRowJSON) all read
// it, so what `| match` searches is what the answer shows. It reads the
// item's pool entry, so it MUST run while that entry is retained.
func showRow(item *RouteItem) map[string]any {
	var selectedVal any
	switch item.selected {
	case selectionNotSelected:
		selectedVal = false
	case selectionSelected:
		selectedVal = true
	case selectionUnknown:
		selectedVal = nil
	default:
		panic("BUG: selectionState outside its set")
	}
	attrs := routeRowAttributes(item)
	tableName := item.tableName
	if tableName == "" {
		tableName = rowTableDefault
	}
	row := map[string]any{
		rowKeyPrefix:       item.Prefix,
		rowKeyFamily:       item.Family,
		rowKeyProtocol:     protocolNameBGP,
		rowKeySelected:     selectedVal,
		rowKeyNextHop:      nil,
		rowKeyInterface:    nil,
		rowKeyDistance:     nil,
		rowKeyMetric:       nil,
		rowKeyAge:          nil,
		rowKeyTable:        tableName,
		rowKeyRouteType:    nil,
		rowKeyHidden:       false,
		rowKeyHiddenReason: nil,
		rowKeyECMPPaths:    nil,
		rowKeyAttributes:   attrs,
	}
	if item.injected != "" {
		row[rowKeyProtocol] = item.injected
		row[rowKeyTable] = nil
	}
	// The next hop is a core key: it leaves the attributes, so it appears once.
	if nextHop, ok := attrs[rowKeyNextHop]; ok {
		row[rowKeyNextHop] = nextHop
		delete(attrs, rowKeyNextHop)
	}
	if med, ok := routeMED(item); ok {
		row[rowKeyMetric] = med
	}
	if item.HasInEntry {
		// A best row carries no reading (bestSource.Next), so its age stays null.
		writeRouteAge(row, item.InEntry.ChangedAt, item.readAt)
	}
	if reason, isHidden := item.hidden.keyword(); isHidden {
		row[rowKeyHidden] = true
		row[rowKeyHiddenReason] = reason
	}
	if item.ecmpPaths >= 2 {
		row[rowKeyECMPPaths] = item.ecmpPaths
	}
	return row
}

// routeRowAttributes is what a BGP row carries under `attributes`: the path
// attributes, and BGP's own route facts beside them (C-2 of
// spec-show-rib-5-bgp-rib): the peer, the direction, the path identifier, the
// raw NLRI, the stale marks, the local origin's identity and, on a received
// row, whether the election recorded the path as its winner. The next hop is
// written here too and showRow lifts it to the core key.
func routeRowAttributes(item *RouteItem) map[string]any {
	attrs := map[string]any{rowKeyPeer: item.Peer}
	if item.Origin != nil {
		attrs[rowKeyDirection] = "local"
		attrs["origin-peer-owner"] = item.Origin.PeerOwner
		attrs["origin-receipt"] = item.Origin.Receipt
		attrs["origin-source"] = item.Origin.Source
	} else {
		attrs[rowKeyDirection] = item.Direction.String()
	}

	if item.HasInEntry {
		enrichRouteMapFromEntry(attrs, item.InEntry)
		writeStaleFact(attrs, item.InEntry.StaleLevel)
		if item.addPath {
			attrs["path-id"] = item.pathID
			attrs["add-path"] = true
		}
		writeBestFact(attrs, item.Best)
		return attrs
	}
	if item.OutRoute != nil {
		if item.OutRoute.AddPath {
			attrs["path-id"] = item.OutRoute.PathID
			attrs["add-path"] = true
		}
		if item.OutRoute.RawNLRI != "" {
			attrs["raw-nlri"] = item.OutRoute.RawNLRI
		}
		if item.OutRoute.NextHop != "" {
			attrs[rowKeyNextHop] = item.OutRoute.NextHop
		}
		enrichRouteMapFromRoute(attrs, item.OutRoute)
	}
	return attrs
}

// routeMED is the path's MULTI_EXIT_DISC (RFC 4271 Section 5.1.4), written as
// the row's `metric`. ok is false for a path that carries none, whose row
// writes `metric` null.
func routeMED(item *RouteItem) (uint32, bool) {
	if item.HasInEntry {
		bundle := item.InEntry.GetBundle()
		if !bundle.HasMED() {
			return 0, false
		}
		data, err := pool.MED.Get(bundle.MED)
		if err != nil {
			return 0, false
		}
		return formatUint32Attr(data)
	}
	if item.OutRoute != nil {
		if item.OutRoute.MED != nil {
			return *item.OutRoute.MED, true
		}
	}
	return 0, false
}

// showRowJSON is the rowEncoder of every BGP route answer: the bytes of
// showRow. The match stage searches them, so `| match` keeps a path by what
// its row shows.
func showRowJSON(item *RouteItem) ([]byte, error) {
	return json.Marshal(showRow(item))
}

// routeRowCapacity is the room one encoded row is given before the buffer
// has to grow. A row carries a prefix, a next hop, the core keys and the
// handful of attributes enrichRouteMapFromEntry renders, so 768 bytes holds a
// common one, and the buffer keeps whatever width the widest row of the walk
// grew it to.
const routeRowCapacity = 768

// routeRowWriter builds one row at a time and hands its bytes to the answer
// writer.
//
// ONE writer serves a whole walk. The answer writer appends a row into its
// own buffer before the yield that carried it returns and keeps no reference
// to it (rpc.Row), so this buffer is refilled in place for every row.
// NOT safe for concurrent use: one walk owns it.
type routeRowWriter struct {
	buf     []byte
	encoder *json.Encoder
}

func newRouteRowWriter() *routeRowWriter {
	w := &routeRowWriter{buf: make([]byte, 0, routeRowCapacity)}
	w.encoder = json.NewEncoder(w)
	return w
}

// Write is how the row's encoder reaches the buffer the row is read from. It
// satisfies io.Writer for that one use and is not part of the row contract.
func (w *routeRowWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	return len(p), nil
}

// AppendTo appends the row built by the last record call. It is rpc.Row, the
// contract the answer writer takes every row through.
func (w *routeRowWriter) AppendTo(buf []byte) []byte {
	return append(buf, w.buf...)
}

// record builds the row for item and reports it as the record the walk
// yields. It reads the item's pool entry, so it MUST run while that entry is
// retained, which holds inside the pull that produced the item.
//
// Encoder and Marshal write the same bytes for the same value, which keeps a
// streamed row and the document a bounded walk collapses to identical (AC-5).
//
// A value that cannot be encoded is reported as a REJECTED row rather than
// ending the answer: refusing one row must not cost the operator the rows
// around it. The cause goes to the log, because a fault payload reaches an
// operator.
func (w *routeRowWriter) record(item *RouteItem) rpc.RowRecord {
	w.buf = w.buf[:0]
	if err := w.encoder.Encode(showRow(item)); err != nil {
		var issues *issuequeue.Queue
		if mgr := activeManager.Load(); mgr != nil {
			issues = mgr.issues
		}
		msg := textbuf.New().Str("bgp-rib: route row could not be encoded for ").
			Str(item.Family.String()).Byte(' ').Str(item.Prefix).Str(": ").Err(err).String()
		reportErr := raiseTransientIssue(issues, diagnostic.CodeDoctorInternalDefect, item.Prefix, msg, fixShowErrors)
		logger().Warn("route row could not be encoded",
			"code", diagnostic.CodeDoctorInternalDefect,
			"family", item.Family.String(), "prefix", item.Prefix, "error", err, issuequeue.Outcome(reportErr))
		var tb textbuf.Buffer
		tb.Str(`{"message":"route row could not be encoded","peer":`).
			Quoted(item.Peer).
			Str(`,"prefix":`).
			Quoted(item.Prefix).
			Byte('}')
		return rpc.RowRecord{Fault: rpc.RawRow(tb.String())}
	}
	// Encode ends the value with a newline; a record line is the value alone.
	w.buf = w.buf[:len(w.buf)-1]
	return rpc.RowRecord{Item: w}
}

// streamRows yields the row of each item current hands over, through one
// routeRowWriter, until the items run out or the consumer stops. Once the
// items ran out, a non-nil fault() is yielded as a rejected row: the
// inspection run's refusal, which ends a walk only after its rows. It reports
// whether the consumer stayed open past the last yield.
func streamRows(current pipelineIterator, fault func() error, yield func(rpc.RowRecord) bool) bool {
	row := newRouteRowWriter()
	for item, more := current.Next(); more; item, more = current.Next() {
		if !yield(row.record(&item)) {
			return false
		}
	}
	if err := fault(); err != nil {
		var tb textbuf.Buffer
		tb.Str(`{"message":`).Quoted(err.Error()).Byte('}')
		return yield(rpc.RowRecord{Fault: rpc.RawRow(tb.String())})
	}
	return true
}
