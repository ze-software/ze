// Design: docs/architecture/core-design.md -- the attach action of the COMMUNITIES handler
// RFC: standards/rfc/short/rfc9494.md -- Section 4.6, NO_EXPORT on stale routes
// Related: attach.go -- emitAttached, refuseMalformedAttach

package filter_community

import (
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

const (
	attachOrdinary  = uint32(0x0064_0001) // 100:1
	attachOther     = uint32(0x00C8_0002) // 200:2
	attachNoExport  = uint32(attribute.CommunityNoExport)
	attachLLGRStale = uint32(attribute.CommunityLLGRStale)
)

// attachOp is one COMMUNITIES operation over values.
func attachOp(action uint8, values ...uint32) filterapi.AttrOp {
	return filterapi.AttrOp{Code: byte(attribute.AttrCommunity), Action: action, Buf: buildCommunityValues(values...)}
}

// attachResult runs ops over a COMMUNITIES attribute holding source, or over no
// attribute when source is empty, and answers the communities the plan writes, nil
// when it drops the attribute.
func attachResult(t *testing.T, source []uint32, ops ...filterapi.AttrOp) []uint32 {
	t.Helper()
	var attr []byte
	if len(source) > 0 {
		attr = buildFullCommunityAttr(buildCommunityValues(source...))
	}
	out, ok := planHandlerBytes(communityAttrModHandler, byte(attribute.AttrCommunity), attr, ops)
	if !ok {
		return nil
	}
	require.GreaterOrEqual(t, len(out), 4)
	require.Zero(t, len(out)%4)
	var values []uint32
	for off := 4; off < len(out); off += 4 {
		values = append(values, binary.BigEndian.Uint32(out[off:off+4]))
	}
	return values
}

// TestCommunityHandler_AttachSurvivesSuppress proves that a Suppress on
// COMMUNITIES does not take off a value an Attach names. Method: record the
// Suppress before the Attach and after it, over a route that holds the value, one
// that holds others, and one with no COMMUNITIES attribute.
//
// RFC 9494 Section 4.6: "The NO_EXPORT community [RFC1997] MUST be attached to the stale routes."
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-5, the handler.
// PREVENTS: `community { send none }` taking NO_EXPORT off a stale route.
//
// RFC requirement: RFC9494-4.6-2 positive -- an Attach of NO_EXPORT beside a Suppress leaves COMMUNITIES holding NO_EXPORT, whichever of the two is recorded first and whether or not the route brought the community.
func TestCommunityHandler_AttachSurvivesSuppress(t *testing.T) {
	// Not parallel: the preserved set is process-wide.
	registerPreservedForTest(t, attachLLGRStale)
	suppress := filterapi.AttrOp{Code: byte(attribute.AttrCommunity), Action: filterapi.AttrModSuppress}
	attach := attachOp(filterapi.AttrModAttach, attachNoExport)

	for name, tc := range map[string]struct{ source, want []uint32 }{
		"no attribute":       {want: []uint32{attachNoExport}},
		"other communities":  {source: []uint32{attachOrdinary}, want: []uint32{attachNoExport}},
		"value on the route": {source: []uint32{attachNoExport, attachOrdinary}, want: []uint32{attachNoExport}},
		"preserved value": {source: []uint32{attachOrdinary, attachLLGRStale},
			want: []uint32{attachLLGRStale, attachNoExport}},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, attachResult(t, tc.source, suppress, attach), "suppress first")
			assert.Equal(t, tc.want, attachResult(t, tc.source, attach, suppress), "attach first")
		})
	}
}

// TestCommunityHandler_AddDroppedBySuppress proves that only an Attach survives a
// Suppress: an Add of the same community is still dropped with the attribute.
//
// VALIDATES: the Suppress contract of `session { community { send ... } }`.
// PREVENTS: every community a policy adds passing a neighbor's send-community.
//
// RFC requirement: RFC9494-4.6-2 negative -- with no Attach recorded, a Suppress drops the whole COMMUNITIES attribute, a NO_EXPORT added by an Add or brought by the route included.
func TestCommunityHandler_AddDroppedBySuppress(t *testing.T) {
	suppress := filterapi.AttrOp{Code: byte(attribute.AttrCommunity), Action: filterapi.AttrModSuppress}
	assert.Nil(t, attachResult(t, []uint32{attachOrdinary}, attachOp(filterapi.AttrModAdd, attachNoExport), suppress))
	assert.Nil(t, attachResult(t, []uint32{attachNoExport}, suppress))
}

// TestCommunityHandler_AttachSurvivesSet proves that a Set of the attribute, before
// or after the Attach, keeps the attached value beside its own.
//
// VALIDATES: the AttrModAttach contract (filterapi) for a Set.
func TestCommunityHandler_AttachSurvivesSet(t *testing.T) {
	attach := attachOp(filterapi.AttrModAttach, attachNoExport)
	set := attachOp(filterapi.AttrModSet, attachOther)
	want := []uint32{attachOther, attachNoExport}
	assert.Equal(t, want, attachResult(t, []uint32{attachOrdinary}, set, attach))
	assert.Equal(t, want, attachResult(t, []uint32{attachOrdinary}, attach, set))
	assert.Equal(t, []uint32{attachNoExport},
		attachResult(t, []uint32{attachOrdinary}, attachOp(filterapi.AttrModSet), attach), "an empty Set drops the rest")
}

// TestCommunityHandler_AttachNoDuplicateWhenPresent proves that an attached value
// the result already holds is written once, wherever it came from, and that a value
// another operation took off is written again.
//
// VALIDATES: the AttrModAttach contract (filterapi), "a value the result already
// holds is not written twice".
// PREVENTS: NO_EXPORT twice in COMMUNITIES when the neighbor's send-community lets
// standard communities through, where the chain's own Add already put it.
func TestCommunityHandler_AttachNoDuplicateWhenPresent(t *testing.T) {
	attach := attachOp(filterapi.AttrModAttach, attachNoExport)
	for name, tc := range map[string]struct {
		source []uint32
		ops    []filterapi.AttrOp
		want   []uint32
	}{
		"on the route": {source: []uint32{attachNoExport, attachOrdinary}, ops: []filterapi.AttrOp{attach},
			want: []uint32{attachNoExport, attachOrdinary}},
		"added": {source: []uint32{attachOrdinary}, ops: []filterapi.AttrOp{attachOp(filterapi.AttrModAdd, attachNoExport), attach},
			want: []uint32{attachOrdinary, attachNoExport}},
		"in the Set": {source: []uint32{attachOrdinary}, ops: []filterapi.AttrOp{attachOp(filterapi.AttrModSet, attachNoExport), attach},
			want: []uint32{attachNoExport}},
		"attached twice": {source: []uint32{attachOrdinary}, ops: []filterapi.AttrOp{attach, attach},
			want: []uint32{attachOrdinary, attachNoExport}},
		"twice in one buffer": {ops: []filterapi.AttrOp{attachOp(filterapi.AttrModAttach, attachNoExport, attachOther, attachNoExport)},
			want: []uint32{attachNoExport, attachOther}},
		"removed from the route": {source: []uint32{attachNoExport, attachOrdinary},
			ops:  []filterapi.AttrOp{attachOp(filterapi.AttrModRemove, attachNoExport), attach},
			want: []uint32{attachOrdinary, attachNoExport}},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, attachResult(t, tc.source, tc.ops...))
		})
	}
}

// TestCommunityHandler_MalformedAttachRefused proves that an Attach buffer that is
// not a whole number of values refuses the plan, so the route is not sent.
//
// PREVENTS: corrupt community octets on the wire, and a route sent without the
// community its protocol obliges.
func TestCommunityHandler_MalformedAttachRefused(t *testing.T) {
	bad := filterapi.AttrOp{Code: byte(attribute.AttrCommunity), Action: filterapi.AttrModAttach, Buf: []byte{0xff, 0xff, 0xff}}
	for name, ops := range map[string][]filterapi.AttrOp{
		"alone":           {bad},
		"with a Suppress": {{Code: byte(attribute.AttrCommunity), Action: filterapi.AttrModSuppress}, bad},
	} {
		t.Run(name, func(t *testing.T) {
			source := buildFullCommunityAttr(buildCommunityValues(attachOrdinary))
			edit, id := planAttr(communityAttrModHandler, byte(attribute.AttrCommunity), source, ops)
			assert.True(t, edit.SlotFailed(id))
		})
	}
}
