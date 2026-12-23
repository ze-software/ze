// Design: docs/architecture/wire/capabilities.md -- a received capability ze ignores
// Overview: session.go -- BGP session struct and lifecycle
// Related: session_open_as.go -- validateOpenPeerAS, the one parse of a received OPEN
// RFC: standards/rfc/short/rfc7911.md -- an ADD-PATH Send/Receive value outside 1 to 3

package reactor

import (
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// logIgnoredCapabilities warns about each capability instance of a received OPEN
// that ze knows and ignores because of its value (capability.IsIgnored). The
// session goes on without it, so nothing else tells the operator why the peer's
// capability has no effect. A capability ze has no decoder for is not reported:
// RFC 5492 Section 3 makes ignoring it the normal case.
//
// RFC 7911 Section 4: "If any other value is received, then the capability SHOULD
// be treated as not understood and ignored [RFC5492]."
func (s *Session) logIgnoredCapabilities(caps []capability.Capability) {
	for _, c := range caps {
		if !capability.IsIgnored(c) {
			continue
		}
		wire := make([]byte, c.Len()) // cold path: at most a few per OPEN
		c.WriteTo(wire, 0)
		sessionLogger().Warn("ignoring a capability in the peer's OPEN: it holds a value its RFC does not define",
			"code", codeDoctorBGPMalformedFromPeer, "fix", peerShowFix(s.settings.Address.String()),
			"peer", s.settings.Address,
			"capability", c.Code().String(),
			"value", textbuf.StringHexUpper(wire[2:]),
			"effect", "the session continues as if the peer had not sent this capability instance",
			"action", ignoredCapabilityAction(c.Code()))
	}
}

// ignoredCapabilityAction names what the operator changes on the remote peer.
func ignoredCapabilityAction(code capability.Code) string {
	if code == capability.CodeAddPath {
		return "on the remote peer, advertise ADD-PATH with Send/Receive 1, 2 or 3 for every family (RFC 7911 Section 4)"
	}
	return "on the remote peer, correct the value of this capability"
}
