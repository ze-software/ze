// Design: docs/architecture/core-design.md -- LLGR_STALE preservation on egress
// RFC: standards/rfc/short/rfc9494.md -- Section 4.3, LLGR_STALE MUST NOT be removed on readvertisement
// Related: handler.go -- genericCommunityHandler

package filter_community

import (
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// TestRFC9494LLGRStaleNotRemovedOnEgress verifies that egress community
// suppression (send-community none/extended), explicit AttrModRemove, and
// AttrModSet never strip LLGR_STALE (0xFFFF0006) from a readvertised route,
// while still removing ordinary communities as configured. LLGR_STALE is
// registered as preserved here as bgp-gr's init() registers it, which
// TestGRInitRegistersLLGRStalePreserved (plugins/gr) proves.
//
// RFC 9494 Section 4.3: "The LLGR_STALE community MUST NOT be removed when the
// route is further advertised."
//
// RFC requirement: RFC9494-4.3-2 positive -- with LLGR_STALE registered as
// preserved, AttrModSuppress (send-community none), AttrModRemove targeting
// 0xFFFF0006, and AttrModSet all preserve LLGR_STALE (0xFFFF0006) in the
// emitted COMMUNITIES attribute while dropping non-LLGR_STALE communities.
// RFC requirement: RFC9494-4.3-2 negative -- when LLGR_STALE is absent,
// AttrModSuppress and AttrModRemove strip ordinary communities normally and
// drop an emptied COMMUNITIES attribute.
func TestRFC9494LLGRStaleNotRemovedOnEgress(t *testing.T) {
	// Not parallel: bgp-gr's registration, which this package does not link, is
	// process-wide.
	const otherComm = uint32(0x0064_0001) // 100:1
	const llgrStale = uint32(attribute.CommunityLLGRStale)
	registerPreservedForTest(t, llgrStale)
	const replacement = uint32(0x00C8_0002) // 200:2

	withLLGR := buildFullCommunityAttr(buildCommunityValues(otherComm, llgrStale))
	withoutLLGR := buildFullCommunityAttr(buildCommunityValues(otherComm))

	t.Run("suppress-preserves-llgr-stale", func(t *testing.T) {
		ops := []filterapi.AttrOp{{Code: byte(attribute.AttrCommunity), Action: filterapi.AttrModSuppress}}
		out, ok := planHandlerBytes(communityAttrModHandler, byte(attribute.AttrCommunity), withLLGR, ops)
		require.True(t, ok, "COMMUNITIES carrying LLGR_STALE must not be dropped by suppress")
		require.Len(t, out, 8, "header(4) + LLGR_STALE(4)")
		assert.Equal(t, llgrStale, binary.BigEndian.Uint32(out[4:8]))

		outPlain, okPlain := planHandlerBytes(communityAttrModHandler, byte(attribute.AttrCommunity), withoutLLGR, ops)
		assert.False(t, okPlain, "ordinary COMMUNITIES without LLGR_STALE must still be suppressed")
		assert.Empty(t, outPlain)
	})

	t.Run("remove-preserves-llgr-stale", func(t *testing.T) {
		rmBoth := buildCommunityValues(otherComm, llgrStale)
		ops := []filterapi.AttrOp{{Code: byte(attribute.AttrCommunity), Action: filterapi.AttrModRemove, Buf: rmBoth}}
		out, ok := planHandlerBytes(communityAttrModHandler, byte(attribute.AttrCommunity), withLLGR, ops)
		require.True(t, ok, "explicit remove targeting LLGR_STALE must preserve it")
		require.Len(t, out, 8, "header(4) + LLGR_STALE(4)")
		assert.Equal(t, llgrStale, binary.BigEndian.Uint32(out[4:8]))

		outPlain, okPlain := planHandlerBytes(communityAttrModHandler, byte(attribute.AttrCommunity), withoutLLGR, ops)
		assert.False(t, okPlain, "ordinary communities matching remove must still be removed")
		assert.Empty(t, outPlain)
	})

	t.Run("set-preserves-llgr-stale", func(t *testing.T) {
		ops := []filterapi.AttrOp{{
			Code:   byte(attribute.AttrCommunity),
			Action: filterapi.AttrModSet,
			Buf:    buildCommunityValues(replacement),
		}}
		out, ok := planHandlerBytes(communityAttrModHandler, byte(attribute.AttrCommunity), withLLGR, ops)
		require.True(t, ok)
		require.Len(t, out, 12, "header(4) + replacement(4) + LLGR_STALE(4)")
		assert.Equal(t, replacement, binary.BigEndian.Uint32(out[4:8]))
		assert.Equal(t, llgrStale, binary.BigEndian.Uint32(out[8:12]))

		outPlain, okPlain := planHandlerBytes(communityAttrModHandler, byte(attribute.AttrCommunity), withoutLLGR, ops)
		require.True(t, okPlain)
		require.Len(t, outPlain, 8, "header(4) + replacement(4)")
		assert.Equal(t, replacement, binary.BigEndian.Uint32(outPlain[4:8]))
	})
}

// registerPreservedForTest registers community as bgp-gr's init() registers
// LLGR_STALE, and takes it back when t and its subtests are done. The set is
// process-wide, so a test that calls it MUST NOT call t.Parallel itself.
func registerPreservedForTest(t *testing.T, community uint32) {
	t.Helper()
	snap := filterapi.Snapshot()
	t.Cleanup(func() { filterapi.Restore(snap) })
	var value [4]byte
	binary.BigEndian.PutUint32(value[:], community)
	filterapi.RegisterPreservedCommunity(value)
}

// TestCommunityHandler_PreservedFromRegistry proves that the COMMUNITIES handler
// keeps exactly the communities a plugin registered, and knows none itself.
// Method: run Suppress, Set and Remove over one source list with LLGR_STALE and a
// second value registered, then with nothing registered, and read the values the
// plan writes.
//
// RFC 9494 Section 4.3: "The LLGR_STALE community MUST NOT be removed when the
// route is further advertised."
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-1, AC-2.
// PREVENTS: a protocol's community named in this package, a second registered
// value lost beside the first, and a value nobody registered surviving an edit.
//
// RFC requirement: RFC9494-4.3-2 positive -- with LLGR_STALE registered, Suppress, Set and Remove each keep it on a route that carries it, beside a second registered value.
// RFC requirement: RFC9494-4.3-2 negative -- a route without LLGR_STALE loses its ordinary communities to the same Suppress, Set and Remove, and gains no LLGR_STALE the edit does not name.
func TestCommunityHandler_PreservedFromRegistry(t *testing.T) {
	const ordinary = uint32(0x0064_0001)    // 100:1
	const replacement = uint32(0x00C8_0002) // 200:2
	const second = uint32(0x012C_0003)      // 300:3
	const llgrStale = uint32(attribute.CommunityLLGRStale)

	code := byte(attribute.AttrCommunity)
	op := func(action uint8, values ...uint32) []filterapi.AttrOp {
		return []filterapi.AttrOp{{Code: code, Action: action, Buf: buildCommunityValues(values...)}}
	}
	edits := map[string]struct {
		ops        []filterapi.AttrOp
		registered []uint32 // what is left of a source holding all three values
		plain      []uint32 // what is left when none of them is preserved
	}{
		"suppress": {
			ops:        []filterapi.AttrOp{{Code: code, Action: filterapi.AttrModSuppress}},
			registered: []uint32{llgrStale, second},
		},
		"set": {
			ops:        op(filterapi.AttrModSet, replacement),
			registered: []uint32{replacement, llgrStale, second},
			plain:      []uint32{replacement},
		},
		"set that names a preserved value": {
			ops:        op(filterapi.AttrModSet, replacement, llgrStale),
			registered: []uint32{replacement, llgrStale, second},
			plain:      []uint32{replacement, llgrStale},
		},
		"remove": {
			ops:        op(filterapi.AttrModRemove, ordinary, llgrStale, second),
			registered: []uint32{llgrStale, second},
		},
	}
	// left answers the communities the plan writes, nil when it drops the attribute.
	left := func(t *testing.T, ops []filterapi.AttrOp, source ...uint32) []uint32 {
		t.Helper()
		out, ok := planHandlerBytes(communityAttrModHandler, code, buildFullCommunityAttr(buildCommunityValues(source...)), ops)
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

	for name, edit := range edits {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, edit.plain, left(t, edit.ops, ordinary, llgrStale, second),
				"with nothing registered the edit applies to every value")

			registerPreservedForTest(t, llgrStale)
			registerPreservedForTest(t, second)
			assert.Equal(t, edit.registered, left(t, edit.ops, ordinary, llgrStale, second))
			assert.Equal(t, edit.plain, left(t, edit.ops, ordinary),
				"a route that carries no registered value gains none and keeps none")
		})
	}
}

// TestIngressStripExemptsPreservedCommunity proves that a named strip set never
// takes off a standard community its protocol forbids removing. Method: parse
// one definition that names LLGR_STALE beside an ordinary community, then run it
// as an ingress strip and as an ingress tag, with the community registered as
// bgp-gr registers it and with nothing registered.
//
// RFC 9494 Section 4.3: "The LLGR_STALE community MUST NOT be removed when the route is further advertised."
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-3.
// PREVENTS: `community { strip }` taking LLGR_STALE off a route at import, and a
// strip exemption that also stops `tag` from adding the value.
//
// RFC requirement: RFC9494-4.3-2 positive -- an ingress strip of a definition naming 65535:6 and 100:1 takes off 100:1 and leaves LLGR_STALE on the route.
// RFC requirement: RFC9494-4.3-2 negative -- a route without LLGR_STALE loses 100:1 to the same strip and its COMMUNITIES attribute with it.
func TestIngressStripExemptsPreservedCommunity(t *testing.T) {
	const ordinary = uint32(0x0064_0001) // 100:1
	const llgrStale = uint32(attribute.CommunityLLGRStale)

	parse := func(t *testing.T) *communityDef {
		t.Helper()
		defs, err := parseCommunityDefinitions(map[string]any{"community": map[string]any{
			"standard": map[string]any{"mixed": map[string]any{"value": []any{"65535:6", "100:1"}}},
			"large":    map[string]any{"wide": map[string]any{"value": []any{"65535:6:1"}}},
			"extended": map[string]any{"target": map[string]any{"value": []any{"target:65000:100"}}},
		}})
		require.NoError(t, err)
		require.Len(t, defs["wide"].stripWireValues, 1, "a large community definition is stripped as configured")
		require.Len(t, defs["target"].stripWireValues, 1, "an extended community definition is stripped as configured")
		return defs["mixed"]
	}
	run := func(def *communityDef, fc filterConfig, values ...uint32) []byte {
		payload := buildPayload(append(buildOriginAttr(), buildCommunityAttr(values...)...))
		return applyIngressFilter(payload, communityDefs{"mixed": def}, fc, 0, 0, 0)
	}
	strip := filterConfig{ingressStrip: []string{"mixed"}}
	tag := filterConfig{ingressTag: []string{"mixed"}}

	t.Run("registered", func(t *testing.T) {
		registerPreservedForTest(t, llgrStale)
		def := parse(t)
		require.Len(t, def.wireValues, 2, "the definition keeps every value for tag")

		assert.Equal(t, []uint32{llgrStale}, extractCommunities(run(def, strip, ordinary, llgrStale)))
		assert.Nil(t, run(def, strip, llgrStale), "a route that holds nothing to strip is not rewritten")

		stripped := run(def, strip, ordinary)
		require.NotNil(t, stripped)
		assert.Nil(t, extractCommunities(stripped), "an ordinary community is still stripped")

		assert.Equal(t, []uint32{ordinary, llgrStale, ordinary}, extractCommunities(run(def, tag, ordinary)))
	})
	t.Run("not registered", func(t *testing.T) {
		stripped := run(parse(t), strip, ordinary, llgrStale)
		require.NotNil(t, stripped)
		assert.Nil(t, extractCommunities(stripped), "a value nobody registered is stripped as configured")
	})
}
