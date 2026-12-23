package reactor

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/core/bgp/capability"
)

// The capability octets the sessions below exchange. Ze advertises ADD-PATH
// send/receive for IPv4 and IPv6 unicast.
var (
	invalidModeLocalAddPath  = []byte{69, 8, 0, 1, 1, 3, 0, 2, 1, 3}
	invalidModePeerFamilies  = []byte{1, 4, 0, 1, 0, 1, 1, 4, 0, 2, 0, 1}
	invalidModeSecondTuple   = []byte{69, 8, 0, 1, 1, 3, 0, 2, 1, 4}
	invalidModeValidInstance = []byte{69, 4, 0, 1, 1, 3}
)

// invalidModeSession returns an OpenSent session that advertises ADD-PATH for
// both families, and the OPEN body of a peer that sends addPath after its two
// Multiprotocol capabilities.
func invalidModeSession(t *testing.T, required []capability.Code, configure func(*PeerSettings), addPath ...[]byte) (*Session, *recordingConn, int, []byte) {
	t.Helper()
	local, err := capability.Parse(invalidModeLocalAddPath)
	require.NoError(t, err)
	s, conn, sent := newCapabilityOpenSession(t,
		append([]capability.Capability{capIPv4(), capIPv6()}, local...), required, configure)
	caps := append([]byte{}, invalidModePeerFamilies...)
	for _, instance := range addPath {
		caps = append(caps, instance...)
	}
	return s, conn, sent, openBodyWithParameters(caps)
}

// Goal: prove one undefined Send/Receive value makes ze ignore the whole
// ADD-PATH capability at the session, and says so in the log.
// Method: the peer OPEN carries one ADD-PATH with IPv4 unicast 3 and IPv6
// unicast 4, once plainly and once at a session that refuses ADD-PATH.
//
// VALIDATES: the session reaches OpenConfirm with ADD-PATH negotiated for
// neither family and the capability not counted as advertised, `refuse`
// included, and one warning names the peer, the received octets and a fix.
// PREVENTS: ADD-PATH negotiated for IPv4 alone, and a refused session closed on
// a capability that is to be ignored.
// MUTATION: without the mode check in parseAddPath, IPv4 unicast negotiates
// send/receive, and the refusing session is closed.
//
// RFC requirement: RFC7911-4-2 positive -- an OPEN whose one ADD-PATH capability holds Send/Receive 3 for IPv4 unicast and 4 for IPv6 unicast is accepted with ADD-PATH negotiated for neither family and code 69 not counted as advertised, also at a session configured to refuse ADD-PATH.
func TestRFC7911InvalidModeIgnoresTheCapabilityAtTheSession(t *testing.T) {
	for name, configure := range map[string]func(*PeerSettings){
		"enabled": func(*PeerSettings) {},
		"refused": func(settings *PeerSettings) {
			settings.RefusedCapabilities = []capability.Code{capability.CodeAddPath}
		},
	} {
		t.Run(name, func(t *testing.T) {
			logged := captureSessionLog(t, slog.LevelWarn)
			s, conn, sent, body := invalidModeSession(t, nil, configure, invalidModeSecondTuple)

			require.NoError(t, s.handleOpen(body))
			require.Equal(t, fsm.StateOpenConfirm, s.State())
			requireOnlyKeepalive(t, conn.written()[sent:])
			require.Equal(t, capability.AddPathNone, s.Negotiated().AddPathMode(familyIPv4Unicast))
			require.Equal(t, capability.AddPathNone, s.Negotiated().AddPathMode(familyIPv6Unicast))
			require.False(t, s.Negotiated().PeerAdvertised(capability.CodeAddPath))

			out := logged.String()
			require.Contains(t, out, "ignoring a capability in the peer's OPEN")
			require.Contains(t, out, "peer=192.0.2.1")
			require.Contains(t, out, "value=0001010300020104")
			require.Contains(t, out, codeDoctorBGPMalformedFromPeer)
			require.Contains(t, out, "Send/Receive 1, 2 or 3")
		})
	}
}

// Goal: prove the three defined values are not ignored.
// Method: the peer OPEN carries one ADD-PATH for IPv4 unicast with each of
// them, at a session that advertises send/receive.
//
// VALIDATES: each negotiates its complement and no warning is written.
// PREVENTS: a check that also rejects a value the RFC defines.
//
// RFC requirement: RFC7911-4-2 negative -- an ADD-PATH capability holding Send/Receive 1, 2 or 3 for IPv4 unicast is not ignored: a session advertising 3 negotiates send, receive and send/receive in turn, with code 69 counted as advertised.
func TestRFC7911DefinedModesAreNotIgnoredAtTheSession(t *testing.T) {
	for sentMode, negotiated := range map[byte]capability.AddPathMode{
		1: capability.AddPathSend,
		2: capability.AddPathReceive,
		3: capability.AddPathBoth,
	} {
		t.Run(negotiated.Label(), func(t *testing.T) {
			logged := captureSessionLog(t, slog.LevelWarn)
			s, conn, sent, body := invalidModeSession(t, nil, func(*PeerSettings) {}, []byte{69, 4, 0, 1, 1, sentMode})

			require.NoError(t, s.handleOpen(body))
			requireOnlyKeepalive(t, conn.written()[sent:])
			require.Equal(t, negotiated, s.Negotiated().AddPathMode(familyIPv4Unicast))
			require.True(t, s.Negotiated().PeerAdvertised(capability.CodeAddPath))
			require.NotContains(t, logged.String(), "ignoring a capability")
		})
	}
}

// TestIgnoredAddPathFailsTheRequiredCheck requires ADD-PATH of a peer whose only
// instance is ignored.
//
// VALIDATES: the session is refused with Unsupported Capability, whose Data is
// ze's own ADD-PATH.
// PREVENTS: the valid tuple of an ignored capability satisfying `require`.
// MUTATION: without the mode check in parseAddPath the OPEN is accepted.
func TestIgnoredAddPathFailsTheRequiredCheck(t *testing.T) {
	s, conn, sent, body := invalidModeSession(t, []capability.Code{capability.CodeAddPath},
		func(*PeerSettings) {}, invalidModeSecondTuple)

	require.ErrorIs(t, s.handleOpen(body), ErrInvalidState)
	requireUnsupportedCapabilityData(t, conn.written()[sent:], invalidModeLocalAddPath)
}

// TestValidAddPathBesideAnIgnoredOne sends a valid and an ignored instance in
// one OPEN, in both orders.
//
// VALIDATES: the valid instance negotiates, and a session that refuses ADD-PATH
// is closed with a Data field listing the valid instance alone.
// PREVENTS: an ignored instance taking a valid one with it, and one that caused
// no refusal being listed as its cause (RFC 5492 Section 5).
// MUTATION: passing peerCaps unfiltered to buildUnsupportedCapabilityDataCodes
// lists both instances.
func TestValidAddPathBesideAnIgnoredOne(t *testing.T) {
	for name, instances := range map[string][][]byte{
		"valid-first":   {invalidModeValidInstance, invalidModeSecondTuple},
		"ignored-first": {invalidModeSecondTuple, invalidModeValidInstance},
	} {
		t.Run(name+"/enabled", func(t *testing.T) {
			s, conn, sent, body := invalidModeSession(t, nil, func(*PeerSettings) {}, instances...)
			require.NoError(t, s.handleOpen(body))
			requireOnlyKeepalive(t, conn.written()[sent:])
			require.Equal(t, capability.AddPathBoth, s.Negotiated().AddPathMode(familyIPv4Unicast))
			require.Equal(t, capability.AddPathNone, s.Negotiated().AddPathMode(familyIPv6Unicast))
		})
		t.Run(name+"/refused", func(t *testing.T) {
			s, conn, sent, body := invalidModeSession(t, nil, func(settings *PeerSettings) {
				settings.RefusedCapabilities = []capability.Code{capability.CodeAddPath}
			}, instances...)
			require.ErrorIs(t, s.handleOpen(body), ErrInvalidState)
			requireUnsupportedCapabilityData(t, conn.written()[sent:], invalidModeValidInstance)
		})
	}
}

// TestReloadReadsAnIgnoredCapabilityAsNotAdvertised asks the reload check about
// the capabilities of such an OPEN.
//
// VALIDATES: peerAdvertised answers false for an ignored instance and true for a
// valid one beside it.
// PREVENTS: a changed declaration of a capability that is not in use restarting
// the session.
func TestReloadReadsAnIgnoredCapabilityAsNotAdvertised(t *testing.T) {
	ignored, err := capability.Parse(invalidModeSecondTuple)
	require.NoError(t, err)
	valid, err := capability.Parse(invalidModeValidInstance)
	require.NoError(t, err)

	code := uint8(capability.CodeAddPath)
	require.False(t, peerAdvertised(ignored, code))
	require.True(t, peerAdvertised(append(ignored, valid...), code))
}
