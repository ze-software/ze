// Design: docs/research/l2tpv2-ze-integration.md -- CoA/DM listener: the Disconnect-Request
// RFC: standards/rfc/short/rfc5176.md -- Section 2.3 Disconnect-NAK, Section 3 attributes, Section 3.5 Error-Cause
// Related: coa.go -- the listener that admits a Disconnect-Request and answers it
// Related: coa_health.go -- recordDisconnectFailure raises the finding a failed Disconnect leaves

package l2tpauthradius

import (
	"context"
	"net"
	"time"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/internal/component/radius"
)

// disconnectSupportedAttrs are the attribute types this NAS accepts in a
// Disconnect-Request. RFC 5176 Section 3: "A Disconnect-Request MUST contain
// only NAS and session identification attributes." The rest of this set is what
// the Section 3.6 Disconnect table allows in a Request: Reply-Message, Class,
// Acct-Terminate-Cause, Proxy-State, Event-Timestamp and Message-Authenticator.
// Service-Type and State are 0 in that table, so neither is here.
//
// EAP-Message is in that table and is NOT here. This subscriber NAS offers its
// PPP peers no EAP service (only the admin login runs EAP, in the radius
// package), and RFC 2865 Section 1.1 says "A NAS that does not implement a
// given service MUST NOT implement the RADIUS attributes for that service".
// Section 2.3 gives the answer for an attribute the NAS does not support: a
// Disconnect-NAK with Error-Cause 401.
//
// Vendor-Specific is in that table and is NOT here either. This NAS reads no
// vendor attribute in a Disconnect-Request, and Section 2.3 makes every
// attribute mandatory, so one it would ignore is refused with a 401.
var disconnectSupportedAttrs = map[uint8]bool{
	radius.AttrUserName:             true,
	radius.AttrNASPort:              true,
	radius.AttrReplyMessage:         true,
	radius.AttrClass:                true,
	radius.AttrProxyState:           true,
	radius.AttrAcctSessionID:        true,
	radius.AttrAcctTerminateCause:   true,
	radius.AttrEventTimestamp:       true,
	radius.AttrMessageAuthenticator: true,
}

// handleDisconnect ends the one session an authenticated Disconnect-Request
// names and answers Disconnect-ACK, or Disconnect-NAK when it cannot.
func (cl *coaListener) handleDisconnect(pkt *radius.Packet, from *net.UDPAddr) {
	// A registry hit of any transport but L2TP is ended by the disconnect
	// handler its transport registered. An L2TP hit takes the walk below,
	// which binds the original L2TP session before it tears it down.
	if subSess, ok := cl.findSubscriberSession(pkt); ok && subSess.AccessType != subscriber.AccessL2TP {
		cl.disconnectSubscriber(pkt, from, &subSess)
		return
	}

	matched, found := cl.oneSession(pkt, from, radius.CodeDisconnectNAK)
	if !found {
		return
	}

	// The session was located, and the L2TP service that would remove it stopped
	// in between. RFC 5176 Section 3.5: "\"Session Context Not Removable\" is a
	// fatal error sent in response to a Disconnect-Request if the NAS was able to
	// locate the session context, but could not remove it for some reason." 503
	// (Session Context Not Found) is for a context that "does not exist on the
	// NAS", which is not what the NAS saw.
	original, err := captureCoASession(matched)
	if err != nil {
		cl.sendResponse(from, pkt, radius.CodeDisconnectNAK, radius.ErrorCauseSessionNotRemovable)
		return
	}
	sid := matched.LocalSID

	// RFC 5176 Section 2.3: "a NAS MUST send a Disconnect-NAK in reply if any of
	// the matching sessions cannot be successfully terminated."
	// RFC 5176 Section 3.5: "\"Session Context Not Removable\" is a fatal error
	// sent in response to a Disconnect-Request if the NAS was able to locate the
	// session context, but could not remove it for some reason. It MUST NOT be
	// sent within a CoA-ACK, CoA-NAK, or Disconnect-ACK, only within a
	// Disconnect-NAK." The session was found, so 503 would misreport it.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := original.Teardown(ctx, l2tpevents.TerminateCauseAdminReset, "RADIUS Disconnect-Request"); err != nil {
		// The same finding a PPPoE session's failed Disconnect leaves
		// (disconnectSubscriber), cleared by the session's session-down.
		logger().Warn("coa: Disconnect-Request could not end the L2TP session; the RADIUS server was answered Disconnect-NAK",
			"code", codeDoctorRADIUSCoAApply, "subscriber", matched.SubscriberID, "tunnel", matched.TunnelLocalTID,
			"session", sid, "error", err, "from", from, "fix", disconnectFailureFix)
		recordDisconnectFailure(&subscriber.Session{
			ID: matched.SubscriberID, AccessType: subscriber.AccessL2TP,
			TunnelID: matched.TunnelLocalTID, SessionID: sid,
		}, err)
		cl.sendResponse(from, pkt, radius.CodeDisconnectNAK, radius.ErrorCauseSessionNotRemovable)
		return
	}

	cl.sendResponse(from, pkt, radius.CodeDisconnectACK, 0)
	logger().Info("coa: disconnected session", "session", sid, "from", from)
}

// disconnectSubscriber ends sess, which a Disconnect-Request named through the
// registry, by the DisconnectHandler its transport registered under its access
// type, with cause Admin Reset, and answers Disconnect-ACK once the transport
// removed it. A transport with no handler (it stopped after the lookup), or a
// handler that could not remove the session in time, draws Disconnect-NAK 504.
//
// RFC 5176 Section 3.5: "\"Session Context Not Removable\" is a fatal error
// sent in response to a Disconnect-Request if the NAS was able to locate the
// session context, but could not remove it for some reason. It MUST NOT be
// sent within a CoA-ACK, CoA-NAK, or Disconnect-ACK, only within a
// Disconnect-NAK." The session was located, so 503 would misreport it.
func (cl *coaListener) disconnectSubscriber(pkt *radius.Packet, from *net.UDPAddr, sess *subscriber.Session) {
	handler, registered := subscriber.GetDisconnectHandler(sess.AccessType)
	if !registered {
		logger().Info("coa: disconnect-request names a session whose transport is not running",
			"subscriber", sess.ID, "access-type", sess.AccessType, "from", from)
		cl.sendResponse(from, pkt, radius.CodeDisconnectNAK, radius.ErrorCauseSessionNotRemovable)
		return
	}
	// RFC 5176 Section 2.3: "a NAS MUST send a Disconnect-NAK in reply if any
	// of the matching sessions cannot be successfully terminated."
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	// RFC 2866 Section 5.10 value 6, Admin Reset: "Administrator reset the port
	// or session."
	if err := handler(ctx, sess, l2tpevents.TerminateCauseAdminReset, "RADIUS Disconnect-Request"); err != nil {
		logger().Warn("coa: Disconnect-Request could not end the subscriber session; the RADIUS server was answered Disconnect-NAK",
			"code", codeDoctorRADIUSCoAApply, "subscriber", sess.ID, "error", err, "from", from, "fix", exampleShowDoctor)
		recordDisconnectFailure(sess, err)
		cl.sendResponse(from, pkt, radius.CodeDisconnectNAK, radius.ErrorCauseSessionNotRemovable)
		return
	}
	cl.sendResponse(from, pkt, radius.CodeDisconnectACK, 0)
	logger().Info("coa: disconnected session", "subscriber", sess.ID, "from", from)
}
