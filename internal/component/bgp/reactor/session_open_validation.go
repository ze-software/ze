// Design: docs/architecture/core-design.md — BGP OPEN message validation
// Overview: session.go — BGP session struct and lifecycle
// Related: session_handlers.go — validateOpenLocked, which calls these validators for every OPEN
// Related: session_connection.go — processOpen, the already-parsed OPEN path, reached only from tests
// RFC: standards/rfc/short/rfc6286.md — AS-wide unique BGP Identifier

package reactor

import (
	"errors"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
)

// validateOpenIdentifier enforces RFC 6286 Section 2.2 on a received OPEN.
//
// RFC 6286 Section 2.2: "If the BGP Identifier field of the OPEN message is zero, or if it is the
// same as the BGP Identifier of the local BGP speaker and the message is from an internal peer,
// then the Error Subcode is set to 'Bad BGP Identifier'."
//
// "Internal peer" is the same test the RFC 7606 path uses for iBGP (isIBGPWith,
// session_as_migration.go), preferring the CONFIGURED peer AS because the two-octet My AS carries
// AS_TRANS for a 4-byte AS (RFC 6793) and would misjudge exactly the speakers most likely to be
// renumbering. Taking the shared rule also carries RFC 7705 Section 4.2 here: a session running
// under the migration ASN is internal for Section 2.2 exactly as it is for every other decision,
// so the identifier check does not change meaning for the speakers actually mid-renumbering.
//
// A DYNAMIC peer has no configured AS here: buildDynamicPeerSettings sets PeerAS to 0 and
// resolveDynamicPeerSettings only fills it at establishment, long after this runs. Reading that 0
// as the peer's AS made `internal` false for every dynamic peer against any real LocalAS, so the
// second MUST of Section 2.2 -- reject this speaker's OWN identifier from an internal peer -- was
// never enforced on that rail: a genuine iBGP dynamic peer presenting our identifier was ACCEPTED.
// The zero value silently selected the permissive branch (ai/rules/evidence.md). So when
// the configured AS is absent, fall back to the AS the peer advertises (judgedPeerAS,
// session_open_as.go). On a session that advertises the Four-octet AS capability that is the
// capability value, so a 4-byte-AS peer is judged on its real ASN and not on AS_TRANS; on one
// configured `asn4 disable` it is My AS, the AS validateOpenPeerAS accepted (RFC 6793 Section 4.1).
//
// validateOpenLocked calls this for every OPEN; on rejection it sends the NOTIFICATION,
// logs the FSM error event, and closes the connection, so no caller can skip the mandated report.
func (s *Session) validateOpenIdentifier(open *message.Open) error {
	proposal, err := s.openProposal()
	if err != nil {
		return err
	}
	peerAS := proposal.judgedPeerAS(open)
	internal := proposal.settings.isIBGPWith(peerAS)
	err = open.ValidateBGPIdentifier(proposal.message.BGPIdentifier, internal)
	if err == nil {
		return nil
	}

	s.mu.RLock()
	conn := s.conn
	s.mu.RUnlock()

	if notif, ok := errors.AsType[*message.Notification](err); ok {
		s.logNotifyErr(conn, notif.ErrorCode, notif.ErrorSubcode, notif.Data)
	}
	s.logFSMEvent(fsm.EventBGPOpenMsgErr)
	s.closeConn()

	sessionLogger().Warn("RFC 6286 Section 2.2: bad BGP Identifier in OPEN",
		"peer", s.settings.Address,
		"bgp-identifier", open.RouterID(),
		"local-identifier", localRouterIDString(proposal.message.BGPIdentifier),
		"internal-peer", internal,
		"code", codeOpenConnectionRefused, "effect", "this BGP connection is refused",
		"action", openIdentifierRefusalAction, "fix", openConnectionRefusalFix)
	s.reportOpenConnectionRefusal("the peer sent an unacceptable BGP Identifier",
		openIdentifierRefusalAction, map[string]any{"bgp-identifier": open.RouterID(),
			"local-identifier": localRouterIDString(proposal.message.BGPIdentifier), "internal-peer": internal})

	return fmt.Errorf("%w: bgp identifier %s", ErrBadBGPIdentifier, open.RouterID())
}

// localRouterIDString renders this speaker's BGP Identifier for a log line.
func localRouterIDString(id uint32) string {
	return netip.AddrFrom4([4]byte{byte(id >> 24), byte(id >> 16), byte(id >> 8), byte(id)}).String()
}

// openPeerID is the peer a validate-open request names: its configured name,
// which is how a plugin looks its configuration up, else its address.
func openPeerID(settings *PeerSettings) string {
	if settings.Name != "" {
		return settings.Name
	}
	return settings.Address.String()
}

// runOpenValidator invokes the peer-level OPEN validator (plugin validation such as RFC 9234 Role,
// plus the RFC 6286 Section 2.1 AS-wide identifier claim) and enforces its verdict.
//
// validateOpenLocked calls it for every OPEN, one read from a second inbound connection included
// (incomingCandidate.admitFrame). A path that skipped it would let a peer bypass its OPEN policy by
// arriving as the second connection.
func (s *Session) runOpenValidator(open *message.Open) error {
	if s.openValidator == nil {
		return nil
	}
	proposal, err := s.openProposal()
	if err != nil {
		return err
	}

	err = s.openValidator(openPeerID(s.settings), proposal.message, open)
	if err == nil {
		return nil
	}

	s.mu.RLock()
	valConn := s.conn
	s.mu.RUnlock()

	// A validator that could not answer is not a validator that accepted, and the two
	// need opposite operator actions. The peer's role pair may be perfectly legal here:
	// what failed is the plugin holding the policy, so the log names it rather than
	// leaving the operator to look at the peer's configuration.
	if unavailable, ok := errors.AsType[*bgpserver.OpenValidationUnavailableError](err); ok {
		sessionLogger().Warn("RFC 9234 Section 4.2: OPEN refused because per-peer validation could not run",
			"peer", openPeerID(s.settings),
			"plugins", unavailable.Plugins,
			"effect", "the session is refused with NOTIFICATION 2/11 rather than established with the role check absent",
			"remedy", "repair or restart the named plugin, or remove this peer's role configuration",
			"code", bgpserver.CodeDoctorBGPOpenValidationUnavailable,
			"fix", bgpserver.OpenValidationUnavailableFix)
	}

	// Check for OpenValidationError with specific NOTIFICATION codes.
	var valErr interface{ NotifyCodes() (uint8, uint8) }
	notifyCode := message.NotifyOpenMessage
	notifySubcode := message.NotifyOpenRoleMismatch
	if errors.As(err, &valErr) {
		code, sub := valErr.NotifyCodes()
		notifyCode = message.NotifyErrorCode(code)
		notifySubcode = sub
	}

	s.logNotifyErr(valConn, notifyCode, notifySubcode, nil)
	// RFC 4271 Section 8.1.5: "An event is generated when an OPEN message has
	// been received with errors." Event22 owns Idle and the counter before
	// an unselected candidate's retirement can report transport closure.
	s.logFSMEvent(fsm.EventBGPOpenMsgErr)
	s.closeConn()
	return fmt.Errorf("open validation failed: %w", err)
}
