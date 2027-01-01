package rib

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/attrpool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

func mustInternMRT(t *testing.T, p *attrpool.Pool, data []byte) attrpool.Handle {
	t.Helper()
	h, err := p.Intern(data)
	require.NoError(t, err)
	return h
}

// storedMRTRoute stores a route that carries attrs, each a whole path attribute,
// in the order given. The caller MUST release it.
func storedMRTRoute(t *testing.T, attrs ...[]byte) storage.RouteEntry {
	t.Helper()
	entry, err := storage.ParseAttributes(concatBytes(attrs...))
	require.NoError(t, err)
	return entry
}

func TestReconstructWireAttrs_RoundTrip(t *testing.T) {
	originVal := []byte{0x00}
	aspathVal := []byte{0x02, 0x01, 0x00, 0x00, 0xFD, 0xE9}
	localPrefVal := []byte{0x00, 0x00, 0x00, 0x64}

	b := storage.NewBundle()
	b.Origin = mustInternMRT(t, pool.Origin, originVal)
	b.LocalPref = mustInternMRT(t, pool.LocalPref, localPrefVal)
	bundleH := storage.Bundles.Intern(b)
	aspathH := mustInternMRT(t, pool.ASPath, aspathVal)

	entry := storage.RouteEntry{
		Bundle: bundleH,
		ASPath: aspathH,
	}
	defer entry.Release()

	wire := reconstructWireAttrs(entry, nil)
	require.NotNil(t, wire)
	require.True(t, len(wire) > 0)

	iter := attribute.NewAttrIterator(wire)
	found := map[attribute.AttributeCode][]byte{}
	for code, _, value, ok := iter.Next(); ok; code, _, value, ok = iter.Next() {
		cp := make([]byte, len(value))
		copy(cp, value)
		found[code] = cp
	}

	assert.Equal(t, originVal, found[attribute.AttrOrigin], "ORIGIN value mismatch")
	assert.Equal(t, aspathVal, found[attribute.AttrASPath], "AS_PATH value mismatch")
	assert.Equal(t, localPrefVal, found[attribute.AttrLocalPref], "LOCAL_PREF value mismatch")
}

func TestReconstructWireAttrs_EmptyEntry(t *testing.T) {
	entry := storedMRTRoute(t)
	defer entry.Release()

	wire := reconstructWireAttrs(entry, nil)
	assert.Equal(t, 0, len(wire))
}

func TestReconstructWireAttrs_ExtendedLength(t *testing.T) {
	bigCommunity := make([]byte, 300)
	for i := range bigCommunity {
		bigCommunity[i] = byte(i)
	}

	// COMMUNITIES with a two-octet length of 300.
	entry := storedMRTRoute(t, append([]byte{0xD0, 8, 0x01, 0x2C}, bigCommunity...))
	defer entry.Release()

	wire := reconstructWireAttrs(entry, nil)
	require.True(t, len(wire) > 300)

	iter := attribute.NewAttrIterator(wire)
	code, flags, value, ok := iter.Next()
	require.True(t, ok)
	assert.Equal(t, attribute.AttrCommunity, code)
	assert.True(t, flags&attribute.FlagExtLength != 0, "should use extended length for >255 byte value")
	assert.Equal(t, 300, len(value))
	assert.Equal(t, bigCommunity, value)
}

// TestReconstructWireAttrs_ValueGrownPastOneOctetLength attaches a community to
// a route whose COMMUNITIES arrived with a one-octet length of 252.
//
// VALIDATES: the writer sets Extended Length from the length of the stored value.
// PREVENTS: a writer that repeats the received flags, and so states a length of 0
// for a value of 256 octets.
func TestReconstructWireAttrs_ValueGrownPastOneOctetLength(t *testing.T) {
	received := make([]byte, 0, 252)
	for i := range byte(63) {
		received = append(received, 0xFD, 0xE8, 0x00, i)
	}
	entry := storedMRTRoute(t, append([]byte{0xC0, 8, 252}, received...))
	defer entry.Release()
	attached := []byte{0xFF, 0xFF, 0x00, 0x06}
	require.True(t, newTestRIBManager(t).attachCommunity(&entry, attached))

	wire := reconstructWireAttrs(entry, nil)

	iter := attribute.NewAttrIterator(wire)
	code, flags, value, ok := iter.Next()
	require.True(t, ok)
	assert.Equal(t, attribute.AttrCommunity, code)
	assert.True(t, flags&attribute.FlagExtLength != 0, "256 octets need a two-octet length")
	assert.Equal(t, 256, len(value))
	assert.Equal(t, append(received, attached...), value)
}

func TestReconstructWireAttrs_AttributeOrder(t *testing.T) {
	// The attributes arrive in the reverse order, so the order below is the writer's.
	entry := storedMRTRoute(t,
		[]byte{0x40, 5, 4, 0, 0, 0, 100},
		[]byte{0x80, 4, 4, 0, 0, 0, 10},
		[]byte{0x40, 3, 4, 10, 0, 0, 1},
		[]byte{0x40, 2, 6, 0x02, 0x01, 0x00, 0x00, 0xFD, 0xE9},
		[]byte{0x40, 1, 1, 0x00},
	)
	defer entry.Release()

	wire := reconstructWireAttrs(entry, nil)

	var codes []attribute.AttributeCode
	iter := attribute.NewAttrIterator(wire)
	for code, _, _, ok := iter.Next(); ok; code, _, _, ok = iter.Next() {
		codes = append(codes, code)
	}

	assert.Equal(t, []attribute.AttributeCode{
		attribute.AttrOrigin,
		attribute.AttrASPath,
		attribute.AttrNextHop,
		attribute.AttrMED,
		attribute.AttrLocalPref,
	}, codes, "attributes should be in type-code order")
}

func TestAppendWireAttr_ShortValue(t *testing.T) {
	buf := appendWireAttr(nil, 1, 0x40, []byte{0x00})
	assert.Equal(t, []byte{0x40, 0x01, 0x01, 0x00}, buf)
}

func TestAppendWireAttr_ExtendedLength(t *testing.T) {
	value := make([]byte, 256)
	buf := appendWireAttr(nil, 8, 0xC0, value)
	assert.Equal(t, byte(0xD0), buf[0], "flags should include Extended Length bit")
	assert.Equal(t, byte(8), buf[1], "type code")
	assert.Equal(t, byte(1), buf[2], "length high byte")
	assert.Equal(t, byte(0), buf[3], "length low byte")
	assert.Equal(t, 4+256, len(buf), "total length")
}

func TestAppendOtherAttrsWire(t *testing.T) {
	// OtherAttrs pool format: typeCode(1) + flags(1) + lenHi(1) + lenLo(1) + value
	poolData := []byte{
		99, 0xC0, 0, 3, 0x0A, 0x0B, 0x0C,
	}
	buf := appendOtherAttrsWire(nil, poolData)

	iter := attribute.NewAttrIterator(buf)
	code, flags, value, ok := iter.Next()
	require.True(t, ok)
	assert.Equal(t, attribute.AttributeCode(99), code)
	assert.True(t, flags.IsOptional())
	assert.True(t, flags.IsTransitive())
	assert.Equal(t, []byte{0x0A, 0x0B, 0x0C}, value)
}

// TestAppendOtherAttrsWirePreservesShortExtendedHeader walks a reconstructed
// MP_REACH followed by a tunnel attribute, with both legal length-header forms.
// RFC 4271 Section 4.3: "If the Extended Length bit of the Attribute Flags octet
// is set to 1, the third and fourth octets of the path attribute contain the
// length of the attribute data in octets."
// A short value does not permit a one-octet length when the retained flag says two.
func TestAppendOtherAttrsWirePreservesShortExtendedHeader(t *testing.T) {
	mp := []byte{0, 2, 1, 16, 0x20, 1, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 48, 0x20, 1, 0x0d, 0xb8, 0, 1}
	tunnel := []byte{0, 2, 0, 8, 6, 6, 0, 0, 0, 0, 0, 0}
	for _, tc := range []struct {
		name   string
		flags  byte
		header []byte
	}{
		{"short", 0x80, []byte{0x80, 14, 28}},
		{"extended", 0x90, []byte{0x90, 14, 0, 28}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The pool always uses two length octets, independently of flags.
			pooled := append([]byte{14, tc.flags, 0, byte(len(mp))}, mp...)
			pooled = append(pooled, 23, 0xc0, 0, byte(len(tunnel)))
			pooled = append(pooled, tunnel...)
			want := append(append([]byte{}, tc.header...), mp...)
			want = append(want, 0xc0, 23, byte(len(tunnel)))
			want = append(want, tunnel...)
			wire := appendOtherAttrsWire(nil, pooled)
			require.Equal(t, want, wire, "header form agrees with the retained Extended Length flag")
			iter := attribute.NewAttrIterator(wire)
			code, flags, value, ok := iter.Next()
			require.True(t, ok)
			require.Equal(t, attribute.AttrMPReachNLRI, code)
			require.Equal(t, attribute.AttributeFlags(tc.flags), flags)
			require.Equal(t, mp, value)
			code, _, value, ok = iter.Next()
			require.True(t, ok, "the next attribute remains reachable")
			require.Equal(t, attribute.AttrTunnelEncap, code)
			require.Equal(t, tunnel, value)
			_, _, _, ok = iter.Next()
			require.False(t, ok)
		})
	}
}
