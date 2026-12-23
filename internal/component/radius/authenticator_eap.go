// Design: docs/guide/radius.md -- RADIUS/EAP admin login
// Overview: authenticator.go -- request and result, which this loop reuses
// Related: eap.go -- the EAP-Message split and concatenation
// Related: internal/core/eap -- the EAP peer this drives
// RFC: standards/rfc/short/rfc3579.md -- Sections 2.1, 2.6.3, 2.6.4, 3.1
// RFC: standards/rfc/short/rfc2865.md -- Section 5 invalid attribute length, Section 5.24 State

package radius

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/core/eap"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// errEAPNoResponse reports a challenge the peer answered with nothing: it
// discarded the packet, so there is no EAP-Response to put in the next
// Access-Request and the conversation cannot continue.
var errEAPNoResponse = errors.New("radius: the EAP peer discarded the challenge and has no response to send")

// authenticateEAPWith runs one RADIUS/EAP conversation for an operator login.
//
// Ze is both the NAS and the EAP peer. RFC 3579 Section 2.1 describes a NAS
// that "initially sends an EAP-Request/Identity message to the peer" and then
// forwards the peer's Response to the RADIUS server; here the peer is
// internal/core/eap, running in this process on the password the operator
// typed. Nothing is manufactured: the Identity Request below is the one the NAS
// sends its peer, and every EAP packet that reaches the wire came out of
// (*eap.PeerSession).Process.
//
// The loop is bounded on both axes, and a server can disable neither. The peer
// counts defined packets addressed to its role against maxEAPRounds and returns
// ErrTooManyRounds past it (internal/core/eap/peer.go); undefined and wrong-role
// Codes are discarded before that counter. The context carries the authenticator's
// time budget, which SendToServers cannot outlive. A server that challenges
// forever therefore ends the login with an error, and AAA tries the next backend.
//
// choice says which servers the first Access-Request may ask. Each later one
// goes to the server that sent the challenge it answers.
func (a *radiusAuthenticator) authenticateEAPWith(ctx context.Context, request aaa.AuthRequest, choice aaa.ServerChoice) (aaa.AuthResult, error) {
	method, ok := a.method.EAPType()
	if !ok {
		return aaa.AuthResult{}, fmt.Errorf("radius: auth method %s runs no EAP conversation", a.method)
	}

	session := eap.NewPeerSession(method, request.Username, request.Password)
	defer session.Close()

	// RFC 3579 Section 2.1: "if the NAS initially sends an EAP-Request/Identity
	// message to the peer, the NAS MUST copy the contents of the Type-Data field
	// of the EAP-Response/Identity received from the peer into the User-Name
	// attribute and MUST include the Type-Data field of the
	// EAP-Response/Identity in the User-Name attribute in every subsequent
	// Access-Request."
	//
	// Identifier 0 opens the conversation. RFC 3748 Section 4.1 binds a
	// Response's Identifier to the Request it answers, and this Request is ze's
	// own, so the pair is consistent by construction. The server's own Requests
	// arrive with its Identifiers, and the peer echoes each one.
	identity := session.Process(&eap.Packet{
		Code:       eap.CodeRequest,
		Identifier: 0,
		Type:       eap.TypeIdentity,
	})
	if identity.Err != nil {
		return aaa.AuthResult{}, fmt.Errorf("radius: EAP identity: %w", identity.Err)
	}
	if identity.Response == nil {
		return aaa.AuthResult{}, errEAPNoResponse
	}
	// The User-Name is the Type-Data the peer put in its own Identity Response,
	// read back from the packet rather than from request.Username, so the two can
	// never drift.
	username := string(identity.Response.TypeData)
	outbound := identity.Response.Encode()

	// State is the server's, opaque, and copied byte for byte. RFC 2865
	// Section 5.24: it "MUST be sent unmodified from the client to the server in
	// the new Access-Request reply to that challenge", and "the client MUST NOT
	// interpret the attribute locally". Nothing below parses it, logs it, or
	// keeps it past the login.
	var state []byte
	var issuer string // the server that sent the last challenge, and its State

	for {
		if err := ctx.Err(); err != nil {
			return aaa.AuthResult{}, fmt.Errorf("radius: EAP login budget: %w", err)
		}

		credential, err := eapCredential(outbound, state)
		if err != nil {
			return aaa.AuthResult{}, err
		}
		// RFC 3579 Section 3
		resp, server, err := a.request(ctx, username, request.Service, credential, choice, issuer)
		if err != nil {
			return aaa.AuthResult{}, err
		}
		issuer = server

		// RFC 3579 Section 2.6.4: "the NAS MUST first process the attributes,
		// including the EAP-Message attribute(s), prior to processing the
		// Accept/Reject indication." The peer sees the encapsulated packet here,
		// on EVERY code, before anything below reads resp.Code.
		result, processed, eapErr := a.processEAPMessage(session, resp)

		if resp.Code != CodeAccessChallenge {
			// RFC 3579 Section 2.6.3: "The NAS MUST make its access control
			// decision based solely on the RADIUS Packet Type
			// (Access-Accept/Access-Reject)", and "The access control decision MUST
			// NOT be based on the contents of the EAP packet encapsulated in one or
			// more EAP-Message attributes, if present."
			//
			// So eapErr is REPORTED and dropped. The two can disagree, and the
			// document is written because they do: an Access-Accept carrying an
			// EAP-Failure, or one the peer discarded, is still an Access-Accept, and
			// an Access-Reject carrying an EAP-Success is still a rejection.
			// Returning eapErr here would put the encapsulated packet back in charge
			// of the decision through the error path.
			//
			// An Access-Accept with an attribute of a wrong length is refused by
			// result (RFC 2865 Section 5). The event below would then be false,
			// because it says that Ze followed the packet code.
			followed := true
			if resp.Code == CodeAccessAccept {
				_, _, invalid := resp.InvalidAttributeLength()
				followed = !invalid
			}
			if eapErr != nil && followed {
				const fix = "inspect the RADIUS server EAP policy and run ze show log recent | limit level warn | limit component radius"
				a.logger.Warn("RADIUS admin EAP concluding packet disagreed with encapsulated EAP; Ze followed the RADIUS packet code per RFC 3579 Section 2.6.3. Inspect the RADIUS server EAP policy",
					"code", doctorCodeAdminEAPMismatch,
					"username", slogutil.BoundText(username),
					"radius-code", resp.Code,
					"fix", fix,
					"error", eapErr)
				subject := username
				if subject == "" {
					subject = "(no user name)"
				}
				var msg textbuf.Buffer
				msg.Str("RADIUS concluding packet code ").Uint(uint64(resp.Code)).
					Str(" disagreed with encapsulated EAP packet: ").Str(eapErr.Error())
				report.RaiseErrorFixOnce(aaaName, doctorCodeAdminEAPMismatch, subject,
					report.FitMessage(msg.String()), fix, time.Minute)
			}
			return a.result(resp, username)
		}

		// RFC 2865 Section 5. This comes before eapErr: a rejection ends the login,
		// and eapErr would send it to the next backend.
		if a.refusesAttributeLength(resp, username) {
			return aaa.AuthResult{Source: aaaName}, aaa.ErrAuthRejected
		}

		if eapErr != nil {
			return aaa.AuthResult{}, eapErr
		}

		if !processed || result.Response == nil {
			// The peer read the challenge and owes no Response: RFC 3748 Section 4.2
			// silently discards several packet shapes, and a discard leaves nothing
			// to send. There is no retransmission to wait for on this path, because
			// the RADIUS reply already arrived, so the login ends and the chain tries
			// the next backend.
			a.logger.Warn("RADIUS admin EAP login ended: the peer has no response to the challenge",
				"username", slogutil.BoundText(username), "method", a.method.String())
			return aaa.AuthResult{}, errEAPNoResponse
		}
		outbound = result.Response.Encode()
		state = resp.FindAttr(AttrState)
	}
}

// processEAPMessage hands the reply's encapsulated EAP packet to the peer. The
// second return names the absence: false says the reply carried no EAP-Message
// at all, which is a legal reply and a different thing from a peer that read
// one and answered nothing.
//
// RFC 3579 Section 2.2: "the NAS MUST validate the EAP header fields (Code,
// Identifier, Length) prior to forwarding an EAP packet to or from the RADIUS
// server." Three checks make it. eap.DecodePacket refuses a packet shorter than
// four octets, a Length below four, a Length past the octets received, and a
// Request or Response too short to carry its Type field. An Access-Challenge
// whose packet is not a Request is refused next. A packet that fails either
// never reaches the peer. The peer's Response is then held to the Request's
// Identifier by checkEAPResponseHeader before it can be forwarded.
func (a *radiusAuthenticator) processEAPMessage(session *eap.PeerSession, resp *Packet) (eap.PeerResult, bool, error) {
	encoded, err := eapPacketFrom(resp)
	if err != nil {
		return eap.PeerResult{}, false, err
	}
	if encoded == nil {
		return eap.PeerResult{}, false, nil
	}
	packet, err := eap.DecodePacket(encoded)
	if err != nil {
		return eap.PeerResult{}, false, fmt.Errorf("radius: EAP header from the server: %w", err)
	}
	if resp.Code == CodeAccessChallenge {
		// RFC 3579 Section 2.2: "On receiving an EAP packet from the RADIUS
		// server (encapsulated within an Access-Challenge), the NAS checks the
		// Code (1) and Length fields, then updates the current Identifier value."
		// An Access-Accept or Access-Reject may carry a Success or a Failure, so
		// the Code is pinned for a challenge only.
		if packet.Code != eap.CodeRequest {
			return eap.PeerResult{}, false, fmt.Errorf("radius: EAP header from the server: code %d in an Access-Challenge is not a Request", packet.Code)
		}
	}
	result := session.Process(packet)
	if result.Err != nil {
		return eap.PeerResult{}, true, fmt.Errorf("radius: EAP exchange: %w", result.Err)
	}
	if result.Response != nil {
		if err := checkEAPResponseHeader(packet, result.Response); err != nil {
			return eap.PeerResult{}, true, err
		}
	}
	if result.Notified {
		// RFC 3579 Section 1.2: a displayable message "MUST NOT affect operation of
		// the protocol". It is logged as a value and nothing branches on it, and
		// the peer has already produced the Notification Response the RFC owes.
		a.logger.Info("RADIUS admin EAP notification", "message", result.Notification)
	}
	return result, true, nil
}

// checkEAPResponseHeader validates the peer's answer to request before it is
// forwarded to the server. The peer runs in this process and echoes the
// Identifier by construction, so this is the paired check: a peer defect that
// broke the echo would otherwise reach a server that cannot match it.
//
// RFC 3579 Section 2.2: "On receiving an EAP packet from the peer, the NAS
// checks the Code (2) and Length fields, and matches the Identifier value
// against the current Identifier, supplied by the RADIUS server in the most
// recently validated EAP-Request." and "Pending EAP Responses that do not
// match the current Identifier value are silently discarded by the NAS." The
// Length is the one Encode writes, so the Code and the Identifier are what can
// be wrong here.
func checkEAPResponseHeader(request, response *eap.Packet) error {
	if response.Code != eap.CodeResponse {
		return fmt.Errorf("radius: EAP header to the server: code %d is not a Response", response.Code)
	}
	if response.Identifier != request.Identifier {
		return fmt.Errorf("radius: EAP header to the server: identifier %d does not match the current Request's %d",
			response.Identifier, request.Identifier)
	}
	return nil
}

// eapCredential builds the credential attributes of one EAP Access-Request:
// the EAP packet in consecutive EAP-Message attributes, and the server's State
// when it sent one.
//
// RFC 3579 Section 3.1: "the Message-Authenticator attribute MUST be used to
// protect all Access-Request, Access-Challenge, Access-Accept, and
// Access-Reject packets containing an EAP-Message attribute." No builder adds
// it: encodeRequest (client.go) puts it first in every Access-Request and signs
// it over the finished bytes, and it refuses a caller-supplied one.
//
// The State attribute goes LAST, after the EAP-Message run, because RFC 3579
// Section 3.1 requires the EAP-Message attributes to be consecutive and a State
// placed between them would break the run.
func eapCredential(packet, state []byte) ([]Attr, error) {
	attrs, err := appendEAPMessage(make([]Attr, 0, 4), packet)
	if err != nil {
		return nil, err
	}
	if len(state) > 0 {
		// RFC 2865 Section 5.24: "A packet must have only zero or one State
		// Attribute." One append, of the value the challenge carried, unread.
		attrs = append(attrs, Attr{Type: AttrState, Value: state})
	}
	return attrs, nil
}
