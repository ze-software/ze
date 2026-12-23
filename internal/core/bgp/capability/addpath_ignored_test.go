package capability

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// parseOneCapability parses tlv and returns the only capability it holds.
func parseOneCapability(t *testing.T, tlv []byte) Capability {
	t.Helper()
	caps, err := Parse(tlv)
	require.NoError(t, err)
	require.Len(t, caps, 1)
	return caps[0]
}

// TestAddPathInvalidModeIgnoresTheInstance parses ADD-PATH capabilities that
// hold one Send/Receive value outside 1 to 3, alone and beside a valid tuple.
//
// VALIDATES: one such value makes the whole instance an ignored one, and the
// instance still encodes to the octets received.
// PREVENTS: the valid tuples of such a capability being negotiated, and the
// received value being lost to the display surfaces.
// MUTATION: without the mode check in parseAddPath each case parses as an
// ordinary AddPath and IsIgnored answers false.
func TestAddPathInvalidModeIgnoresTheInstance(t *testing.T) {
	for name, tlv := range map[string][]byte{
		"zero":              {69, 4, 0, 1, 1, 0},
		"four":              {69, 4, 0, 1, 1, 4},
		"255":               {69, 4, 0, 1, 1, 255},
		"after-valid-tuple": {69, 8, 0, 1, 1, 3, 0, 2, 1, 4},
		"before-valid":      {69, 8, 0, 1, 1, 0, 0, 2, 1, 3},
	} {
		t.Run(name, func(t *testing.T) {
			c := parseOneCapability(t, tlv)
			require.True(t, IsIgnored(c), "got %T", c)
			assert.Equal(t, CodeAddPath, c.Code())
			octets := make([]byte, c.Len())
			require.Equal(t, len(octets), c.WriteTo(octets, 0))
			assert.Equal(t, tlv, octets)
		})
	}
}

// TestValidAndUnknownCapabilitiesAreNotIgnored is the other polarity.
//
// VALIDATES: ADD-PATH with 1, 2 or 3 is an AddPath, and a code with no decoder
// here is not reported as ignored, because a plugin may own it.
// PREVENTS: a defined value refused, or IsIgnored answering true for the Role
// capability, which would make the refused-capability check miss it.
func TestValidAndUnknownCapabilitiesAreNotIgnored(t *testing.T) {
	for mode := AddPathReceive; mode <= AddPathBoth; mode++ {
		c := parseOneCapability(t, []byte{69, 4, 0, 1, 1, byte(mode)})
		assert.False(t, IsIgnored(c))
		addPath, ok := c.(*AddPath)
		require.True(t, ok, "got %T", c)
		assert.Equal(t, []AddPathFamily{{AFI: AFIIPv4, SAFI: SAFIUnicast, Mode: mode}}, addPath.Families)
	}
	assert.False(t, IsIgnored(parseOneCapability(t, []byte{9, 1, 3})), "Role")
	assert.False(t, IsIgnored(parseOneCapability(t, []byte{254, 1, 3})), "unassigned code")
}

// TestNegotiateSkipsIgnoredAddPath negotiates a local ADD-PATH send/receive for
// IPv4 and IPv6 unicast against peers whose OPEN holds an ignored ADD-PATH.
//
// VALIDATES: an ignored instance negotiates no family, is not advertised to
// PeerAdvertised, CheckRefusedCodes or CheckRequiredCodes, and does not displace
// a valid instance, whichever comes first.
// PREVENTS: only the bad tuple being dropped, and `refuse` closing a session on
// a capability the RFC says to ignore.
// MUTATION: without the IsIgnored skip in Negotiate, PeerAdvertised is true in
// the two ignored-only cases.
func TestNegotiateSkipsIgnoredAddPath(t *testing.T) {
	v4 := Family{AFI: AFIIPv4, SAFI: SAFIUnicast}
	v6 := Family{AFI: AFIIPv6, SAFI: SAFIUnicast}
	multiprotocol := []byte{1, 4, 0, 1, 0, 1, 1, 4, 0, 2, 0, 1}
	local, err := Parse(append(append([]byte{}, multiprotocol...), 69, 8, 0, 1, 1, 3, 0, 2, 1, 3))
	require.NoError(t, err)

	for _, tc := range []struct {
		name       string
		addPath    []byte
		advertised bool
	}{
		{name: "one-bad-tuple", addPath: []byte{69, 8, 0, 1, 1, 3, 0, 2, 1, 4}},
		{name: "mode-zero", addPath: []byte{69, 4, 0, 1, 1, 0}},
		{name: "valid-instance-after", addPath: []byte{69, 4, 0, 2, 1, 4, 69, 4, 0, 1, 1, 3}, advertised: true},
		{name: "valid-instance-before", addPath: []byte{69, 4, 0, 1, 1, 3, 69, 4, 0, 2, 1, 4}, advertised: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			remote, err := Parse(append(append([]byte{}, multiprotocol...), tc.addPath...))
			require.NoError(t, err)
			neg := Negotiate(local, remote, PeerIdentity{LocalASN: 65001, PeerASN: 65002})

			wantV4 := AddPathNone
			var missing, present []Code
			if tc.advertised {
				wantV4 = AddPathBoth
				present = []Code{CodeAddPath}
			} else {
				missing = []Code{CodeAddPath}
			}
			assert.Equal(t, wantV4, neg.AddPathMode(v4))
			assert.Equal(t, AddPathNone, neg.AddPathMode(v6))
			assert.Equal(t, tc.advertised, neg.PeerAdvertised(CodeAddPath))
			assert.Equal(t, missing, neg.CheckRequiredCodes([]Code{CodeAddPath}))
			assert.Equal(t, present, neg.CheckRefusedCodes([]Code{CodeAddPath}))
		})
	}
}
