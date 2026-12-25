// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- the last IPCP Configure-Request and the replies it accepts
// Related: session.go -- runIPCP, which sends the request and matches replies while IPCP negotiates
// Related: ipcp_independent.go -- handleIPCP, which matches replies once IPCP is Opened or Stopped
//
// RFC: standards/rfc/short/rfc1661.md, standards/rfc/short/rfc1332.md

package pppoeclient

import (
	"fmt"
	"io"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
)

// ipcpRequest is the last IPCP Configure-Request this session sent. A reply is
// matched with it in every IPCP state, so it lives as long as the session. The
// worker that drives the session is its only user. Its zero value is a session
// that has sent no request, which no reply can answer.
//
// frame holds what sendIPCPRequest wrote: 0..1 PPP Protocol, 2 Code,
// 3 Identifier, 4..5 Length, 6 onward the options.
type ipcpRequest struct {
	frame  [ipcpRequestLenMax]byte
	length int
}

// send transmits a new Configure-Request and retains it.
func (r *ipcpRequest) send(w io.Writer, identifier uint8, options ppp.IPCPOptions) error {
	length, err := sendIPCPRequest(w, r.frame[:], identifier, options)
	if err != nil {
		return err
	}
	r.length = length
	return nil
}

// resend transmits the retained options again under identifier. The caller
// MUST have called send.
func (r *ipcpRequest) resend(w io.Writer, identifier uint8) error {
	r.frame[3] = identifier
	return writeClientPacket(w, r.frame[:r.length])
}

// answeredBy reports whether pkt, a Configure-Ack, Configure-Nak or
// Configure-Reject, is a valid reply to the retained request. The caller MUST
// discard any other reply and leave its automaton as it is.
//
// RFC 1661 Section 5.2: "On reception of a Configure-Ack, the Identifier field
// MUST match that of the last transmitted Configure-Request."
// RFC 1661 Section 5.3: "On reception of a Configure-Nak, the Identifier field
// MUST match that of the last transmitted Configure-Request."
// RFC 1661 Section 5.4: "On reception of a Configure-Reject, the Identifier
// field MUST match that of the last transmitted Configure-Request."
//
// ppp.ValidateLCPReply also compares the options of an Ack and a Reject. The
// widths it demands of a Nak are those of LCP, so a Nak is parsed as IPCP.
func (r *ipcpRequest) answeredBy(pkt ppp.LCPPacket) bool {
	// refuse-by-default: guards handleIPCP -- with no request sent, no reply can be valid
	if r.length == 0 {
		return false
	}
	if pkt.Code == ppp.LCPConfigureNak {
		if pkt.Identifier != r.frame[3] {
			return false
		}
		_, err := ppp.ParseIPCPOptions(pkt.Data)
		return err == nil
	}
	if !ppp.ValidateLCPReply(pkt, r.frame[3], r.frame[6:r.length]) {
		return false
	}
	if pkt.Code == ppp.LCPConfigureReject {
		// A Reject that names no option asks for no change.
		return len(pkt.Data) != 0
	}
	return true
}

// next is the option set to request after reply, a valid Configure-Nak or
// Configure-Reject of the retained request (answeredBy).
func (r *ipcpRequest) next(reply ppp.LCPPacket) (ppp.IPCPOptions, error) {
	requested, err := ppp.ParseIPCPOptions(r.frame[6:r.length])
	if err != nil {
		return ppp.IPCPOptions{}, fmt.Errorf("pppoe-client: the last IPCP Configure-Request cannot be read: %w", err)
	}
	if err := absorbIPCPReply(&requested, reply); err != nil {
		return ppp.IPCPOptions{}, err
	}
	return requested, nil
}

// absorbIPCPReply changes requested as a valid Configure-Nak or
// Configure-Reject asks. A rejected IP-Address answers ipcpStoppedError,
// because IPCP has nothing left to negotiate. The caller MUST have checked
// reply with answeredBy.
func absorbIPCPReply(requested *ppp.IPCPOptions, reply ppp.LCPPacket) error {
	options, err := ppp.ParseIPCPOptions(reply.Data)
	if err != nil {
		return fmt.Errorf("pppoe-client: the IPCP %s cannot be read: %w", ppp.LCPCodeName(reply.Code), err)
	}
	if reply.Code == ppp.LCPConfigureNak {
		if options.HasIPAddress {
			requested.IPAddress = options.IPAddress
		}
		// RFC 1877 Section 1.1 and Section 1.3: the server names each DNS
		// server by NAKing the 0.0.0.0 request.
		requested.PrimaryDNS = adoptNakDNS(requested.PrimaryDNS, requested.HasPrimary, options.HasPrimary, options.PrimaryDNS)
		requested.SecondaryDNS = adoptNakDNS(requested.SecondaryDNS, requested.HasSecondary, options.HasSecondary, options.SecondaryDNS)
		return nil
	}
	if options.HasIPAddress {
		return ipcpStoppedError{reason: "pppoe-client: the access concentrator rejected the IPCP IP-Address option, so no IPv4 address can be assigned; configure an address pool for PPPoE sessions on the access concentrator"}
	}
	// RFC 1661 Section 5.4: "Reception of a valid Configure-Reject indicates that when a new Configure-Request is sent, it MUST NOT include any of the Configuration Options listed in the Configure-Reject."
	// A server with no DNS to offer Rejects 129 and 131; the session
	// continues without learned servers.
	if options.HasPrimary {
		requested.HasPrimary = false
	}
	if options.HasSecondary {
		requested.HasSecondary = false
	}
	return nil
}
