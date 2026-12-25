// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- client-mode PPP session negotiation
// Related: dialer.go -- discovery phase that precedes this
// Related: ipcp_request.go -- the outstanding IPCP request and the replies it accepts

package pppoeclient

import (
	"crypto/md5" //nolint:gosec // CHAP-MD5 per RFC 1994 Section 4; only its digest size is used here.
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	authTimeout         = 30 * time.Second
	ncpTimeout          = 30 * time.Second
	papRetryInterval    = 3 * time.Second
	papRequestsMax      = 5
	ipcpRestartInterval = 3 * time.Second
)

// sessionConfig carries parameters for negotiateSession and the connected
// session. keepaliveInterval and keepaliveFailures come from the pppoe-client
// keepalive leaves; newConnectedSession refuses a zero of either, so no zero
// interval reaches the echo ticker.
// LCP timing is a snapshot of the configured leaves, retained for reentry.
// negotiateLCP refuses missing or invalid timing before sending a request.
type sessionConfig struct {
	name              string
	mtu               uint16
	username          string
	password          string
	keepaliveInterval time.Duration
	keepaliveFailures int
	lcpRestartTimer   time.Duration
	lcpMaxConfigure   int
	lcpMaxFailure     int
	// echoRejected is session state, not configuration: every phase receives
	// this config, and a Code-Reject met in one phase binds the later ones.
	// Dial creates it, and newConnectedSession when it is nil.
	echoRejected *echoRejection
	// ipcpRequest is session state too: the last IPCP Configure-Request sent,
	// which a reply is matched with after IPCP opened as well. Dial creates it,
	// and newConnectedSession when it is nil.
	ipcpRequest *ipcpRequest
	// closing withdraws what the connected session still publishes, before a
	// phase waits after its Terminate-Ack. Only connectedSession.restart sets
	// it; nil means the session never came up and nothing is published.
	closing func()
}

// networkClosing tells the session owner that LCP closes for good.
//
// RFC 1661 Section 3.7: "When the link is closing, PPP informs the
// network-layer protocols so that they may take appropriate action."
func (cfg *sessionConfig) networkClosing() {
	// refuse-by-default: guards negotiateSession -- the initial negotiation has published no address to withdraw
	if cfg.closing == nil {
		return
	}
	cfg.closing()
}

// sessionResult is Dial's stable initial outcome and receive owner.
// newConnectedSession copies negotiated values for the worker; it MUST NOT mutate
// this record, because Dial snapshots it before starting that worker.
type sessionResult struct {
	localIP netip.Addr
	peerIP  netip.Addr
	// primaryDNS and secondaryDNS are the RFC 1877 servers IPCP learned; an
	// invalid address means the server supplied none for that option.
	primaryDNS   netip.Addr
	secondaryDNS netip.Addr
	negMTU       uint16
	magic        uint32
	// peerMagic is the Magic-Number the server negotiated, zero when it
	// negotiated none; every received Echo packet is held to it.
	peerMagic uint32
	reader    *frameReader // Shared by initial negotiation and the connected owner.
	// peerMRU bounds every Code-Reject, Protocol-Reject and Echo-Reply of the
	// network phase, and ipcpCodeRejectID is the Identifier of the last IPCP
	// Code-Reject sent.
	peerMRU          uint16
	ipcpCodeRejectID uint8
	ipcpIdentifier   uint8
	lcpIdentifier    uint8
	papIdentifier    uint8
	// chap is non-nil when LCP negotiated CHAP, so keepaliveLoop answers a
	// Challenge the authenticator sends in the network phase.
	chap *networkPhaseCHAP
}

// readFrame is a frame delivered from the reader goroutine.
type readFrame struct {
	data []byte
	err  error
}

// lcpReentry is an admitted Configure-Request, constructed by requestLCPReentry.
// Its packet borrows the reader-owned frame, which frameReader never reuses.
// The caller MUST transfer the frame without further mutation and consume this
// handoff before resuming authentication or IPCP. Nil means no pending request.
// The zero value is uninitialized and negotiateLCP rejects it before any write.
// Callers MUST NOT return a typed nil as an error.
type lcpReentry struct {
	request ppp.LCPPacket
}

func (*lcpReentry) Error() string {
	return "pppoe-client: LCP renegotiation requested"
}

// requestLCPReentry admits a parsed request before the current phase can end.
// RFC 1661 Section 3.4: "The receipt of the LCP Configure-Request causes a return
// to the Link Establishment phase from the Network-Layer Protocol phase or
// Authentication phase."
// The caller MUST retain its phase on false. On true it MUST transfer the
// immutable frame to the phase owner through the returned handoff.
// RFC 1661 Section 6 option offsets within pkt.Data:
//
//	0 Type | 1 Length (including header) | 2..Length-1 Data
func requestLCPReentry(pkt ppp.LCPPacket) (*lcpReentry, bool) {
	if pkt.Code != ppp.LCPConfigureRequest {
		return nil, false
	}
	// RFC 1661 Section 6: "When the Data field is indicated by the Length to
	// extend beyond the end of the Information field, the entire packet is
	// silently discarded without affecting the automaton."
	if ppp.WalkLCPOptions(pkt.Data).Fault.Discards() {
		return nil, false
	}
	return &lcpReentry{request: pkt}, true
}

// negotiateSession drives LCP, authentication, and IPCP on the PPP
// channel fd. Returns the negotiated addresses and MTU. ipv6 is nil when no
// ipv6 is configured; otherwise IPv6CP runs beside IPCP and the automaton
// keeps the state it reached for the connected session.
func negotiateSession(chanFile io.ReadWriteCloser, reader *frameReader, cfg sessionConfig, stopCh <-chan struct{}, logger *slog.Logger, ipv6 *clientIPv6CP) (sessionResult, error) {
	// Admission precedes the first LCP write, including for a typed-nil link.
	link, ok := chanFile.(*sessionLink)
	if !ok {
		return sessionResult{}, errors.New("pppoe-client: PPPIOCCONNECT requires sessionLink lifecycle ownership")
	}
	if link == nil {
		return sessionResult{}, errors.New("pppoe-client: PPPIOCCONNECT requires a non-nil sessionLink")
	}
	var ipcpIdentifier, lcpIdentifier, papIdentifier, ipcpCodeRejectID uint8
	// RFC 1661 Sections 3.4-3.6: the same owner drives initial and connected negotiation.
	state, err := negotiatePhases(chanFile, reader, cfg, 0, nil, &ipcpIdentifier, stopCh, logger, &lcpIdentifier, &papIdentifier, &ipcpCodeRejectID, ipv6)
	if err != nil {
		// The caller logs every failed attempt; this names the one the access
		// concentrator caused, once, and keepaliveLoop does it after this.
		reportFatalReject(logger, err)
		return sessionResult{}, err
	}

	// Phase 4: PPPIOCCONNECT + PPPIOCSMRU.
	// The PADT watcher and Dial cleanup MUST close descriptors under this
	// same lock, so these ioctls cannot target a reused descriptor.
	link.mu.Lock()
	defer link.mu.Unlock()
	if link.closed {
		return sessionResult{}, io.ErrClosedPipe
	}
	if err := link.client.Connect(); err != nil {
		return sessionResult{}, fmt.Errorf("pppoe-client: PPPIOCCONNECT: %w", err)
	}
	// RFC 1661 Section 6.1 requires reception of the full 1500-octet
	// Information field even after requesting a smaller MRU.
	if err := link.client.SetReceiveMRU(ppp.MaxFrameLen); err != nil {
		return sessionResult{}, fmt.Errorf("pppoe-client: PPPIOCSMRU: %w", err)
	}

	// The pair admits unit input only after both exact attachment and MRU
	// succeed, under this same lifecycle lock. No caller-side cache can drift.
	return connectedResult(state, reader, ipcpCodeRejectID, ipcpIdentifier, lcpIdentifier, papIdentifier), nil
}

// connectedResult is Dial's result for the negotiated state: every value the
// phases negotiated, the receive owner, and the identifiers the connected
// worker continues. A value of state this leaves out never reaches the
// interface, as the RFC 1877 servers once did not: the session came up with
// no DNS servers and Ze wrote no resolv.conf.
func connectedResult(state negotiatedSession, reader *frameReader,
	ipcpCodeRejectID, ipcpIdentifier, lcpIdentifier, papIdentifier uint8) sessionResult {
	return sessionResult{
		localIP:          state.localIP,
		peerIP:           state.peerIP,
		primaryDNS:       state.primaryDNS,
		secondaryDNS:     state.secondaryDNS,
		negMTU:           state.negMTU,
		magic:            state.magic,
		peerMagic:        state.peerMagic,
		reader:           reader,
		peerMRU:          state.peerMRU,
		ipcpCodeRejectID: ipcpCodeRejectID,
		ipcpIdentifier:   ipcpIdentifier,
		lcpIdentifier:    lcpIdentifier,
		papIdentifier:    papIdentifier,
		chap:             state.chap,
	}
}

type lcpResult struct {
	peerMRU    uint16
	authProto  uint16
	authData   []byte
	localMagic uint32
	// peerMagic is the Magic-Number of the Configure-Request last Acked, zero
	// when it carried none.
	peerMagic uint32
	// identifier is the session's LCP Identifier sequence, which the packets
	// sent during authentication continue.
	identifier *uint8
}

// peerMagicNumber returns the Magic-Number of an acknowledged option list, or
// zero when the peer negotiated none. The first instance counts, as in
// extractServerOptions.
func peerMagicNumber(opts []ppp.LCPOption) uint32 {
	for _, opt := range opts {
		if opt.Type != ppp.LCPOptMagic {
			continue
		}
		if len(opt.Data) != lcpMagicLen {
			return 0
		}
		return binary.BigEndian.Uint32(opt.Data)
	}
	return 0
}

// The caller MUST supply the existing reader so non-LCP traffic consumed in
// this phase is discarded before another descriptor read is authorized.
// The caller MUST retain identifier for the session lifetime, including restarts.
func negotiateLCP(w io.Writer, reader *frameReader, buf []byte, cfg sessionConfig, magic uint32, pending *lcpReentry, stopCh <-chan struct{}, logger *slog.Logger, identifier *uint8) (lcpResult, error) {
	if cfg.lcpRestartTimer < 100*time.Millisecond {
		return lcpResult{}, errors.New("pppoe-client: lcp restart-timer is below 100 milliseconds; configure a value in 100..60000")
	}
	if cfg.lcpRestartTimer > 60*time.Second {
		return lcpResult{}, errors.New("pppoe-client: lcp restart-timer exceeds 60000 milliseconds; configure a value in 100..60000")
	}
	if cfg.lcpRestartTimer%time.Millisecond != 0 {
		return lcpResult{}, errors.New("pppoe-client: lcp restart-timer is not a whole number of milliseconds; configure a whole number in 100..60000")
	}
	if cfg.lcpMaxConfigure < 1 {
		return lcpResult{}, errors.New("pppoe-client: lcp max-configure is below 1; configure a value in 1..255")
	}
	if cfg.lcpMaxConfigure > 255 {
		return lcpResult{}, errors.New("pppoe-client: lcp max-configure exceeds 255; configure a value in 1..255")
	}
	if cfg.lcpMaxFailure < 1 {
		return lcpResult{}, invalidClientLCPMaxFailure(cfg)
	}
	if cfg.lcpMaxFailure > 255 {
		return lcpResult{}, invalidClientLCPMaxFailure(cfg)
	}
	if pending != nil {
		if pending.request.Code != ppp.LCPConfigureRequest {
			return lcpResult{}, errors.New("pppoe-client: uninitialized LCP reentry")
		}
	}
	var (
		result lcpResult
		state  = ppp.LCPStateReqSent
	)
	// RFC 1661 Section 5.1: "The Identifier field MUST be changed whenever the
	// contents of the Options field changes, and whenever a valid reply has been
	// received for a previous request."
	*identifier++

	// Retain the sent packet separately: replies and Echo responses reuse buf.
	// RFC 1661 Section 5.2: "Additionally, the Configuration Options in a
	// Configure-Ack MUST exactly match those of the last transmitted
	// Configure-Request."
	var request [ppp.MaxFrameBufLen]byte
	requestLen, err := sendLCPConfigRequest(w, request[:], *identifier, cfg.mtu, magic, logger)
	if err != nil {
		return lcpResult{}, err
	}
	localMRU := cfg.mtu
	localMagic := magic
	var mruRejected, magicRejected bool

	// RFC 1661 Section 4.5: "Implementors should keep this in mind and SHOULD
	// implement loop detection mechanisms or higher level timeouts."
	// A valid Nak renews the request budget forever. Twice the configured
	// silent-peer budget bounds that loop without truncating a silent peer's
	// request budget. Validated bounds keep the product within 8.5 hours.
	convergenceTimeout := 2 * time.Duration(cfg.lcpMaxConfigure) * cfg.lcpRestartTimer
	deadline := time.NewTimer(convergenceTimeout)
	defer deadline.Stop()
	// RFC 1661 Section 4.4, scr: "The Restart timer is started when the
	// Configure-Request packet is transmitted, to guard against packet loss.
	// The Restart counter is decremented each time a Configure-Request is
	// sent." Every send below calls sent, so the timer measures the time since
	// the LAST request, never a fixed cadence from the first. The counter
	// starts at Max-Configure (irc) and counts the request already on the wire.
	configureRemaining := cfg.lcpMaxConfigure - 1
	restart := time.NewTimer(cfg.lcpRestartTimer)
	defer restart.Stop()
	sent := func() {
		configureRemaining--
		restart.Reset(cfg.lcpRestartTimer)
	}
	naksSent := 0
	// RFC 1661 Section 4.6: "Any further Configure-Nak packets for peer
	// requested options are converted to Configure-Reject packets, and locally
	// desired options are no longer appended." Keep the original walk beside
	// the suggestions so conversion never substitutes a suggested value.
	sendOptions := func(walk ppp.LCPOptionWalk, code, id uint8, options []ppp.LCPOption) error {
		if code == ppp.LCPConfigureNak {
			if naksSent >= cfg.lcpMaxFailure {
				// RFC 1661 Sections 4.6 and 5.4.
				options = ppp.LCPRejectNakOptions(walk, options, clientLCPPolicy(cfg, magic))
				code = ppp.LCPConfigureReject
			}
		}
		// The MRU the peer has established is that of its last Acked request.
		written, err := sendLCPOptionReply(w, buf, code, id, options, ppp.TransmitMRU(result.peerMRU, cfg.mtu), logger)
		if err != nil {
			return err
		}
		if written {
			if code == ppp.LCPConfigureNak {
				naksSent++
			}
		}
		// RFC 1661 Section 4.1: RCR- in Ack-Sent returns to Req-Sent. A
		// refused newer proposal invalidates the prior Ack, also when the
		// refusal was too long to send (replyWithheld).
		if state == ppp.LCPStateAckSent {
			state = ppp.LCPStateReqSent
		}
		return nil
	}

	for state != ppp.LCPStateOpened {
		var pkt ppp.LCPPacket
		if pending != nil {
			// RFC 1661 Section 4.1, Opened/RCR: scr precedes sca/scn.
			// The initial request above is on the wire before this first event.
			pkt = pending.request
			pending = nil
		} else {
			select {
			case <-stopCh:
				return lcpResult{}, errors.New("pppoe-client: stopped during LCP")
			case <-deadline.C:
				return lcpResult{}, fmt.Errorf("pppoe-client: LCP timeout: negotiation did not converge within %s; check the access concentrator's PPP configuration", convergenceTimeout)
			case <-restart.C:
				// RFC 1661 Section 4.3: "The TO- event indicates that the
				// Restart counter is not greater than zero, and no more packets
				// need to be retransmitted."
				if configureRemaining <= 0 {
					return lcpResult{}, fmt.Errorf("pppoe-client: LCP timeout: the access concentrator did not complete negotiation within %d unanswered Configure-Requests; check that it runs PPP on this session", cfg.lcpMaxConfigure)
				}
				// RFC 1661 Section 5.1: "The Identifier field MUST be changed
				// whenever the contents of the Options field changes, and whenever
				// a valid reply has been received for a previous request."
				if state == ppp.LCPStateAckRcvd {
					*identifier++
					request[3] = *identifier
					state = ppp.LCPStateReqSent
				}
				// RFC 1661 Section 4.3: "The TO+ event indicates that the
				// Restart counter continues to be greater than zero, which
				// triggers the corresponding Configure-Request or
				// Terminate-Request packet to be retransmitted."
				if err := writeClientLCPRequest(w, request[:requestLen]); err != nil {
					return lcpResult{}, err
				}
				sent()
				continue
			case frame, ok := <-reader.next():
				reader.received()
				if !ok {
					return lcpResult{}, io.EOF
				}
				if frame.err != nil {
					return lcpResult{}, frame.err
				}
				proto, payload, _, parseErr := ppp.ParseFrame(frame.data)
				if parseErr != nil {
					continue
				}
				if proto != ppp.ProtoLCP {
					// RFC 1661 Section 3.4: "Any non-LCP packets received during this phase MUST be silently discarded."
					continue
				}
				parsed, pktErr := ppp.ParseLCPPacket(payload)
				if pktErr != nil {
					continue
				}
				pkt = parsed
			}
		}
		switch pkt.Code {
		case ppp.LCPConfigureAck, ppp.LCPConfigureNak, ppp.LCPConfigureReject:
			// request[3] is the Identifier of the outstanding request. A
			// Code-Reject sent since then advanced *identifier past it.
			if !ppp.ValidateLCPReply(pkt, request[3], request[6:requestLen]) {
				continue
			}
		}
		if lcpCodeUnknown(pkt.Code) {
			// RFC 1661 Section 5.6: a Code-Reject is owed in every state this
			// negotiation runs in (Section 4.1, RUC), and changes none of them.
			opening := newOpenedLCP(localMagic, result.peerMagic, ppp.TransmitMRU(result.peerMRU, cfg.mtu), identifier, cfg.echoRejected)
			if err := opening.rejectCode(w, buf, pkt); err != nil {
				return lcpResult{}, err
			}
			continue
		}

		switch pkt.Code {
		case ppp.LCPConfigureRequest:
			walk := ppp.WalkLCPOptions(pkt.Data)
			if walk.Fault.Discards() {
				// RFC 1661 Section 6: "When the Data field is
				// indicated by the Length to extend beyond the end
				// of the Information field, the entire packet is
				// silently discarded without affecting the
				// automaton."
				//
				// The silence is owed twice. Any reply to a packet
				// an off-path sender can forge makes ze a
				// reflector, and echoing the sender's own octets
				// back is the reflection it would perform.
				logger.Debug("pppoe-client: LCP Configure-Request silently discarded",
					"id", pkt.Identifier,
					"len", len(pkt.Data))
				continue
			}
			if walk.Fault == ppp.LCPOptionsBadLength {
				// The options are contained in the packet, so the
				// fault is one option's own Length. RFC 1661
				// Section 6 answers that with a Configure-Nak
				// carrying the desired option, and Section 5.4 with
				// a Configure-Reject for a Type ze holds no value
				// for. ppp.LCPNakOrReject picks between them, so
				// the client and the LNS answer alike.
				code, opts, reply := ppp.LCPNakOrReject(walk, clientLCPPolicy(cfg, magic))
				if !reply {
					// Nothing to name in the answer. RFC 1661
					// Section 5.3 fills the Options field with
					// "only the unacceptable Configuration
					// Options from the Configure-Request", so an
					// empty Configure-Nak is a packet the section
					// does not describe. The client sends nothing
					// and says so, and the server's own
					// retransmission drives the negotiation.
					logger.Warn("pppoe-client: LCP reply suppressed, no option to carry in it",
						"id", pkt.Identifier,
						"len", len(pkt.Data))
					// RFC 1661 Section 4.1: RCR- in Ack-Sent returns to Req-Sent.
					if state == ppp.LCPStateAckSent {
						state = ppp.LCPStateReqSent
					}
					continue
				}
				if err := sendOptions(walk, code, pkt.Identifier, opts); err != nil {
					return lcpResult{}, err
				}
				continue
			}
			// The options are contained in the packet and each
			// one's own Length is valid, so the remaining question
			// is whether their VALUES are acceptable. RFC 1661
			// Section 5.3: "If every instance of the received
			// Configuration Options is recognizable, but some
			// values are not acceptable, then the implementation
			// MUST transmit a Configure-Nak." Section 5.4 does the
			// same for an option that is "not recognizable or
			// not acceptable for negotiation", and takes
			// precedence: a reply is a Configure-Reject or a
			// Configure-Nak, never both.
			//
			// The client runs the SAME negotiator the LNS side runs
			// (ppp.NegotiatePeerOptions), so one peer gets one
			// answer from ze whichever role ze is in. Until this
			// branch existed the client Acked every parseable
			// Configure-Request unread, which acknowledged a
			// Magic-Number of zero that RFC 1661 Section 6.4 says
			// "MUST always be Nak'd, if it is not Rejected
			// outright", and the LNS side Nak'd it.
			_, naks, rejects := ppp.NegotiatePeerOptions(walk.Options, clientLCPPolicy(cfg, magic))
			if len(rejects) > 0 {
				if err := sendOptions(walk, ppp.LCPConfigureReject, pkt.Identifier, rejects); err != nil {
					return lcpResult{}, err
				}
				continue
			}
			if len(naks) > 0 {
				if err := sendOptions(walk, ppp.LCPConfigureNak, pkt.Identifier, naks); err != nil {
					return lcpResult{}, err
				}
				continue
			}

			authProto, authData, mru := extractServerOptions(walk.Options)
			// The shared negotiator checks the option shape. This client
			// implements PAP and CHAP-MD5; other methods need a new offer,
			// never an Ack followed by a different authentication algorithm.
			authSupported := true
			for _, opt := range walk.Options {
				if opt.Type != ppp.LCPOptAuthProto {
					continue
				}
				authSupported = false
				if authProto == ppp.ProtoPAP {
					authSupported = len(opt.Data) == 2
				}
				if authProto == ppp.ProtoCHAP {
					if len(authData) == 1 {
						authSupported = authData[0] == 5
					}
				}
				break // The shared negotiator evaluates only the first instance of a Type.
			}
			if !authSupported {
				// RFC 1661 Section 6.2 permits a Nak containing a
				// supported Authentication-Protocol as an alternative.
				if err := sendOptions(walk, ppp.LCPConfigureNak, pkt.Identifier,
					[]ppp.LCPOption{{Type: ppp.LCPOptAuthProto, Data: []byte{0xc2, 0x23, 5}}}); err != nil {
					return lcpResult{}, err
				}
				continue
			}
			// The Ack establishes the MRU this request names, so that MRU
			// already bounds the Ack.
			if replyWithheld("LCP", ppp.LCPConfigureAck, lcpHeaderLen+len(pkt.Data), ppp.TransmitMRU(mru, cfg.mtu), logger) {
				// RFC 1661 Section 4.1: RCR- in Ack-Sent returns to Req-Sent.
				if state == ppp.LCPStateAckSent {
					state = ppp.LCPStateReqSent
				}
				continue
			}
			if err := sendLCPAck(w, buf, pkt); err != nil {
				return lcpResult{}, err
			}
			result.peerMRU = mru
			result.authProto = authProto
			result.authData = authData
			result.peerMagic = peerMagicNumber(walk.Options)
			// RFC 1661 Section 4.6: "Max-Failure indicates the number of
			// Configure-Nak packets sent without sending a Configure-Ack
			// before assuming that configuration is not converging."
			naksSent = 0
			if state == ppp.LCPStateAckRcvd {
				state = ppp.LCPStateOpened
			} else {
				state = ppp.LCPStateAckSent
			}

		case ppp.LCPConfigureAck:
			switch state {
			case ppp.LCPStateReqSent:
				// RFC 1661 Section 4.1, Req-Sent/RCA: "irc/7". Ack-Rcvd
				// still waits for the peer's request with the timer running.
				configureRemaining = cfg.lcpMaxConfigure
				state = ppp.LCPStateAckRcvd
			case ppp.LCPStateAckSent:
				state = ppp.LCPStateOpened
			case ppp.LCPStateAckRcvd:
				// RFC 1661 Section 4.1: a duplicate RCA in Ack-Rcvd
				// sends a fresh Configure-Request and returns to Req-Sent.
				*identifier++
				request[3] = *identifier
				if err := writeClientLCPRequest(w, request[:requestLen]); err != nil {
					return lcpResult{}, err
				}
				sent()
				state = ppp.LCPStateReqSent
			case ppp.LCPStateInitial, ppp.LCPStateStarting, ppp.LCPStateClosed,
				ppp.LCPStateStopped, ppp.LCPStateClosing, ppp.LCPStateStopping, ppp.LCPStateOpened:
				// The other named states do not participate in this negotiation.
			default:
				panic("BUG: invalid LCP negotiation state")
			}

		case ppp.LCPConfigureNak, ppp.LCPConfigureReject:
			if pkt.Code == ppp.LCPConfigureReject {
				// RFC 1661 Section 5.4: "Reception of a valid
				// Configure-Reject indicates that when a new
				// Configure-Request is sent, it MUST NOT include any of the
				// Configuration Options listed in the Configure-Reject."
				for _, opt := range ppp.WalkLCPOptions(pkt.Data).Options {
					switch opt.Type {
					case ppp.LCPOptMRU:
						localMRU = 0
						mruRejected = true
					case ppp.LCPOptMagic:
						localMagic = 0
						magicRejected = true
					}
				}
			}
			if pkt.Code == ppp.LCPConfigureNak {
				for _, opt := range ppp.WalkLCPOptions(pkt.Data).Options {
					switch opt.Type {
					case ppp.LCPOptMRU:
						if mruRejected {
							continue
						}
						if len(opt.Data) != 2 {
							continue
						}
						mru := binary.BigEndian.Uint16(opt.Data)
						if mru >= ppp.MinFrameLen {
							if mru <= cfg.mtu {
								localMRU = mru
							}
						}
					case ppp.LCPOptMagic:
						if magicRejected {
							continue
						}
						if len(opt.Data) != 4 {
							continue
						}
						// RFC 1661 Section 6.4: "If the Magic-Number is
						// equal to the one sent in the last Configure-Nak,
						// the possibility of a looped-back link is
						// increased, and a new Magic-Number MUST be chosen."
						localMagic, err = generateDifferentMagic(localMagic)
						if err != nil {
							return lcpResult{}, err
						}
					}
				}
			}
			magic = localMagic
			// RFC 1661 Section 4.1: RCN is "irc,scr/6" in Req-Sent and
			// "irc,scr/8" in Ack-Sent, but "scr/6" in Ack-Rcvd. A valid
			// reply proves the peer responds, so its counter starts again.
			if state != ppp.LCPStateAckRcvd {
				configureRemaining = cfg.lcpMaxConfigure
			}
			*identifier++
			requestLen, err = sendLCPConfigRequest(w, request[:], *identifier, localMRU, localMagic, logger)
			if err != nil {
				return lcpResult{}, err
			}
			sent()
			if state != ppp.LCPStateAckSent {
				state = ppp.LCPStateReqSent
			}

		case ppp.LCPEchoRequest:
			// RFC 1661 Section 5.8: "Echo-Request and Echo-Reply
			// packets MUST only be sent in the LCP Opened state."
			continue

		case ppp.LCPCodeReject:
			// RFC 1661 Section 4.3: "The RXJ- event arises when the rejected
			// value is catastrophic, such as a Code-Reject of
			// Configure-Request, or a Protocol-Reject of LCP! This event
			// communicates an unrecoverable error that terminates the
			// connection." Section 4.1 gives RXJ- as "tlf/3" in Req-Sent,
			// Ack-Rcvd and Ack-Sent, so no Terminate-Request is sent here.
			if err := lcpFatalReject(pkt); err != nil {
				return lcpResult{}, err
			}
			// An Echo-Request of the previous LCP epoch can be rejected late.
			opening := newOpenedLCP(localMagic, result.peerMagic, ppp.TransmitMRU(result.peerMRU, cfg.mtu), identifier, cfg.echoRejected)
			opening.stopRejectedCode(pkt, logger)

		case ppp.LCPProtocolReject:
			// RFC 1661 Section 5.7: "Protocol-Reject packets received in any
			// state other than the LCP Opened state SHOULD be silently
			// discarded."
			continue

		case ppp.LCPTerminateRequest:
			cfg.networkClosing()
			// RFC 1661 Section 3.7: one Restart time passes before this
			// client disconnects (acknowledgeTerminate).
			opening := newOpenedLCP(localMagic, result.peerMagic, ppp.TransmitMRU(result.peerMRU, cfg.mtu), identifier, cfg.echoRejected)
			if err := opening.acknowledgeTerminate(w, reader, buf, pkt, cfg.lcpRestartTimer, stopCh, logger); err != nil {
				return lcpResult{}, fmt.Errorf("pppoe-client: server terminated LCP: %w", err)
			}
			return lcpResult{}, errors.New("pppoe-client: server terminated LCP")
		}
	}
	result.identifier = identifier
	result.localMagic = localMagic
	return result, nil
}

// invalidClientLCPMaxFailure refuses a missing or invalid snapshot before I/O.
func invalidClientLCPMaxFailure(cfg sessionConfig) error {
	return opererr.New(fmt.Sprintf("pppoe-client %q lcp max-failure %d is outside 1..255", cfg.name, cfg.lcpMaxFailure),
		"LCP cannot bound consecutive Configure-Naks with this limit",
		fmt.Sprintf("set interface pppoe-client %s lcp max-failure 5", cfg.name))
}

// The reader has the same exclusive-consumer contract as negotiateLCP.
// The caller MUST retain identifier for every PAP request in the session.
func runClientAuth(w io.ReadWriteCloser, reader *frameReader, buf []byte, lcp lcpResult, cfg sessionConfig, magic uint32, stopCh <-chan struct{}, logger *slog.Logger, identifier *uint8) error {
	opened := newOpenedLCP(magic, lcp.peerMagic, ppp.TransmitMRU(lcp.peerMRU, cfg.mtu), lcp.identifier, cfg.echoRejected)
	if err := credentialsTooLong(lcp.authProto, opened.replyMax, cfg); err != nil {
		return err
	}
	deadline := time.NewTimer(authTimeout)
	defer deadline.Stop()

	var papRequest []byte
	var papRestart <-chan time.Time
	papRequests := 0
	var chapID uint8
	chapResponseSent := false
	if lcp.authProto == ppp.ProtoPAP {
		// RFC 1334 Section 2.2.1: "The link peer MUST transmit a PAP packet
		// with the Code field set to 1 (Authenticate-Request) during the
		// Authentication phase."
		// RFC 1334 Section 2.2.1: "The Identifier field MUST be changed each
		// time an Authenticate-Request packet is issued."
		*identifier++
		papRequest = buildPAPAuthRequest(*identifier, cfg.username, cfg.password)
		if err := writeClientPAPRequest(w, buf, papRequest); err != nil {
			return err
		}
		papRequests++
		restart := time.NewTicker(papRetryInterval)
		defer restart.Stop()
		papRestart = restart.C
		logger.Info("pppoe-client: PAP auth-request sent")
	}

	for {
		select {
		case <-stopCh:
			return errors.New("pppoe-client: stopped during auth")
		case <-deadline.C:
			return errors.New("pppoe-client: auth timeout")
		case <-papRestart:
			// RFC 1334 Section 2.2.1: "The Authenticate-Request packet MUST be
			// repeated until a valid reply packet is received, or an optional
			// retry counter expires."
			if papRequests == papRequestsMax {
				return errors.New("pppoe-client: PAP retry limit reached")
			}
			// RFC 1334 Section 2.2.1: "The Identifier field MUST be changed
			// each time an Authenticate-Request packet is issued."
			*identifier++
			papRequest[1] = *identifier
			if err := writeClientPAPRequest(w, buf, papRequest); err != nil {
				return err
			}
			papRequests++
		case frame, ok := <-reader.next():
			reader.received()
			if !ok {
				return io.EOF
			}
			if frame.err != nil {
				return frame.err
			}
			proto, payload, _, parseErr := ppp.ParseFrame(frame.data)
			if parseErr != nil {
				continue
			}
			if proto == ppp.ProtoLCP {
				pkt, err := ppp.ParseLCPPacket(payload)
				if err != nil {
					continue
				}
				// RFC 1661 Section 4.3, RXJ-: no NCP runs yet, so only the
				// Terminate-Request is owed (openedLCP.terminate).
				if cause := lcpFatalReject(pkt); cause != nil {
					return opened.terminate(w, buf, cause)
				}
				switch pkt.Code {
				case ppp.LCPConfigureRequest:
					// RFC 1661 Sections 3.4 and 6: discard before phase reentry.
					reentry, admitted := requestLCPReentry(pkt)
					if !admitted {
						continue
					}
					return reentry
				case ppp.LCPTerminateRequest:
					cfg.networkClosing()
					// RFC 1334 Section 2.2.1: LCP termination is an
					// alternative failure indication when a PAP Nak is lost.
					// RFC 1661 Section 3.7: one Restart time passes before this
					// client disconnects (acknowledgeTerminate).
					if err := opened.acknowledgeTerminate(w, reader, buf, pkt, cfg.lcpRestartTimer, stopCh, logger); err != nil {
						return fmt.Errorf("pppoe-client: server terminated during auth: %w", err)
					}
					return errors.New("pppoe-client: server terminated during auth")
				case ppp.LCPProtocolReject:
					// RFC 1661 Section 5.7: "Upon reception of a
					// Protocol-Reject, the implementation MUST stop sending
					// packets of the indicated protocol at the earliest
					// opportunity." No NCP has started, so the authentication
					// protocol is the only one in use beside LCP.
					if rejectsProtocol(pkt, lcp.authProto) {
						return authProtocolRejected(lcp.authProto)
					}
				default:
					if _, err := opened.receive(w, buf, pkt, logger); err != nil {
						return err
					}
				}
				continue
			}

			// RFC 1994 CHAP: server sends Challenge, client responds.
			if proto == ppp.ProtoCHAP && lcp.authProto == ppp.ProtoCHAP {
				pkt, pktErr := ppp.ParseLCPPacket(payload)
				if pktErr != nil {
					continue
				}
				switch pkt.Code {
				case 1: // Challenge
					resp := buildCHAPResponse(pkt, cfg)
					if resp == nil {
						continue
					}
					off := ppp.WriteFrame(buf, 0, ppp.ProtoCHAP, resp)
					if err := writeClientPacket(w, buf[:off]); err != nil {
						return fmt.Errorf("pppoe-client: CHAP Response: %w", err)
					}
					chapID = pkt.Identifier
					chapResponseSent = true
					logger.Info("pppoe-client: CHAP response sent")
				case 3, 4: // Success or Failure
					// RFC 1994 Section 4.2: the Identifier MUST be copied
					// from the Response which caused this reply.
					if !chapResponseSent {
						continue
					}
					if pkt.Identifier != chapID {
						continue
					}
					if pkt.Code == 4 {
						return errors.New("pppoe-client: CHAP auth failed")
					}
					logger.Info("pppoe-client: CHAP auth success")
					return nil
				}
				continue
			}

			// PAP response.
			if proto == ppp.ProtoPAP && lcp.authProto == ppp.ProtoPAP {
				pkt, pktErr := ppp.ParseLCPPacket(payload)
				if pktErr != nil {
					continue
				}
				// RFC 1334 Section 2.2.2: "The Identifier field MUST be copied
				// from the Identifier field of the Authenticate-Request which
				// caused this reply."
				if pkt.Identifier != papRequest[1] {
					continue
				}
				// RFC 1334 Section 2.2.2: Msg-Length counts the Message
				// octets. ParseLCPPacket already removes link-layer padding.
				if len(pkt.Data) == 0 {
					continue
				}
				if int(pkt.Data[0]) != len(pkt.Data)-1 {
					continue
				}
				switch pkt.Code {
				case 2: // Authenticate-Ack
					logger.Info("pppoe-client: PAP auth success")
					return nil
				case 3: // Authenticate-Nak
					return errors.New("pppoe-client: PAP auth rejected")
				}
			}
		}
	}
}

// credentialsTooLong refuses credentials whose PAP Authenticate-Request or
// CHAP Response is longer than replyMax, or that do not fit the PAP length
// octets, before any packet of the authentication is sent. RFC 1334 Section
// 2.2.1 and RFC 1994 Section 4.1 let neither packet be cut. nil means they fit.
//
// RFC 1661 Section 5: "The Length MUST NOT exceed the MRU of the link."
func credentialsTooLong(authProto, replyMax uint16, cfg sessionConfig) error {
	// setting names what the packet carries, longer the part to shorten.
	name, setting, longer := "CHAP Response", usernameLeaf, usernameLeaf
	// RFC 1994 Section 4.1: Code, Identifier, Length, Value-Size, the MD5
	// digest, then the Name.
	size := lcpHeaderLen + 1 + md5.Size + len(cfg.username)
	if authProto == ppp.ProtoPAP {
		// RFC 1334 Section 2.2.1.
		if err := papValueTooLong(cfg.name, usernameLeaf, cfg.username); err != nil {
			return err
		}
		if err := papValueTooLong(cfg.name, passwordLeaf, cfg.password); err != nil {
			return err
		}
		name, setting = "PAP Authenticate-Request", "username or password"
		if len(cfg.password) > len(cfg.username) {
			longer = passwordLeaf
		}
		// RFC 1334 Section 2.2.1: Code, Identifier, Length, then each value
		// behind its own length octet.
		size = lcpHeaderLen + 1 + len(cfg.username) + 1 + len(cfg.password)
	}
	if size <= int(replyMax) {
		return nil
	}
	why, fix := aboveServerMRU(cfg.name, setting, size), shortenCredential(cfg.name, longer)
	if replyMax == cfg.mtu {
		why = "the limit is the mtu of this interface, and the packet cannot be cut"
		var command textbuf.Buffer
		command.Str("set interface pppoe-client ").Str(cfg.name).Str(" mtu ").Int(int64(size))
		fix = command.String()
	}
	var problem textbuf.Buffer
	problem.Str("pppoe-client ").Quoted(cfg.name).Str(" cannot authenticate: its ").Str(name).
		Str(" is ").Int(int64(size)).Str(" octets and the PPPoE session carries ").Uint16(replyMax)
	return opererr.New(problem.String(), why, fix)
}

// authProtocolRejected is the error that ends an authentication whose own
// protocol the peer Protocol-Rejected. negotiateLCP admits PAP and CHAP only.
func authProtocolRejected(proto uint16) error {
	name := "CHAP"
	if proto == ppp.ProtoPAP {
		name = "PAP"
	}
	return fmt.Errorf("pppoe-client: the access concentrator asked for %s and then rejected it, so the session cannot authenticate; check the PPP authentication protocols of the access concentrator", name)
}

// writeClientPAPRequest writes the complete PAP request or reports failure.
// RFC 1334 Section 2.2.1, offsets inside request:
//
//	0 Code | 1 Identifier | 2..3 Length | 4 Peer-ID-Length
//	5.. Peer-ID | 5+Peer-ID-Length Passwd-Length | 6+Peer-ID-Length.. Password
func writeClientPAPRequest(w io.Writer, buf, request []byte) error {
	off := ppp.WriteFrame(buf, 0, ppp.ProtoPAP, request)
	n, err := w.Write(buf[:off])
	if err != nil {
		return fmt.Errorf("pppoe-client: PAP Authenticate-Request: %w", err)
	}
	if n != off {
		return fmt.Errorf("pppoe-client: PAP Authenticate-Request: %w", io.ErrShortWrite)
	}
	return nil
}

type ipcpResult struct {
	localIP netip.Addr
	peerIP  netip.Addr
	// primaryDNS and secondaryDNS are invalid when the server Rejected the
	// option or Acknowledged the 0.0.0.0 request (learnedDNS).
	primaryDNS   netip.Addr
	secondaryDNS netip.Addr
}

// ipcpRequestLenMax is the largest IPCP Configure-Request frame this client
// sends: the PPP protocol field, the packet header and the three 6-octet
// options IP-Address, Primary-DNS-Address and Secondary-DNS-Address.
const ipcpRequestLenMax = 2 + 4 + 3*6

// ipcpInitialRequest is the option set of the first IPCP Configure-Request:
// IP-Address, Primary-DNS-Address and Secondary-DNS-Address, each 0.0.0.0,
// in that order.
//
// The client wants an address assigned, so IP-Address also carries 0.0.0.0.
//
// RFC 1877 Section 1.1: "If all four octets are set to zero, it indicates an
// explicit request that the peer provide the address information in a
// Config-Nak packet." Section 1.3 states the same for the secondary server.
func ipcpInitialRequest() ppp.IPCPOptions {
	return ppp.IPCPOptions{
		IPAddress: netip.IPv4Unspecified(), HasIPAddress: true,
		PrimaryDNS: netip.IPv4Unspecified(), HasPrimary: true,
		SecondaryDNS: netip.IPv4Unspecified(), HasSecondary: true,
	}
}

// adoptNakDNS answers the server value a Configure-Nak carried for one DNS
// option, or current when that value is not a usable server. requested says
// the outstanding request still carries the option: a Rejected option is
// never requested again, whatever a later Nak names. A 0.0.0.0 or other
// non-unicast value is not adopted, so the request keeps asking and the IPCP
// timeout bounds a server that never names one.
//
// RFC 1877 Section 1.1: "If local peer requests an invalid server address
// (which it will typically do intentionally) the remote peer specifies the
// address by NAKing this option, and returning the IP address of a valid DNS
// server."
func adoptNakDNS(current netip.Addr, requested, naked bool, value netip.Addr) netip.Addr {
	if !requested {
		return current
	}
	if !naked {
		return current
	}
	if !value.IsGlobalUnicast() {
		return current
	}
	return value
}

// learnedDNS answers the server an Acknowledged request names for one DNS
// option: the invalid address when the option was not requested, or when the
// server Acknowledged the 0.0.0.0 request and so named no server.
func learnedDNS(requested bool, value netip.Addr) netip.Addr {
	if !requested {
		return netip.Addr{}
	}
	if !value.IsGlobalUnicast() {
		return netip.Addr{}
	}
	return value
}

// errStopDuringIPCP is what negotiateIPCP and runIPCP return when the
// session's stop signal closes before IPCP reaches Opened. It is the session
// ending, not the RFC 1661 Stopped state, which ipcpStoppedError reports.
var errStopDuringIPCP = errors.New("pppoe-client: stopped during IPCP")

// negotiateIPCP opens IPCP. chap is nil when LCP did not negotiate CHAP, and
// a CHAP frame is then dropped; otherwise a Challenge is answered, because
// IPCP negotiation is already the Network-Layer Protocol phase.
// peerMRU is the MRU the server negotiated in LCP, zero when it sent none,
// and bounds the Rejected-Packet of a Code-Reject.
// identifier MUST point to the session-owned last Configure-Request Identifier.
// The caller MUST retain it across interrupted negotiations; zero starts at 1.
// codeRejectID MUST point to the session-owned last Code-Reject Identifier.
// The caller MUST retain it across interrupted negotiations and network handling.
// The caller MUST supply the existing ordered reader, which enables the unit
// only after PPPIOCCONNECT and dispatches channel control before unit input.
//
// ipv6 is nil when the pppoe-client configures no ipv6: that nil is a guard,
// and an IPv6CP or IPv6 frame is then answered with an LCP Protocol-Reject
// (RFC 1661 Section 5.7) while LCP is Opened.
// Otherwise IPv6CP starts here beside IPCP and runs on the same reader until
// IPCP opens; the automaton keeps whatever state it reached, and the caller
// applies it (connectedSession.enableIPv6CP, connectedSession.restart). IPv6
// stays discarded on the unit for the whole call.
func negotiateIPCP(w io.Writer, reader *frameReader, buf []byte, magic uint32, peerMRU uint16, chap *networkPhaseCHAP, identifier *uint8, stopCh <-chan struct{}, logger *slog.Logger, codeRejectID *uint8, ipv6 *clientIPv6CP) (ipcpResult, error) {
	return runIPCP(w, reader, buf, magic, peerMRU, chap, identifier, stopCh, logger, codeRejectID, ipcpRun{ipv6: ipv6, lcpIdentifier: new(uint8)})
}

// runIPCP is negotiateIPCP with the run said by run; see ipcpRun.
func runIPCP(w io.Writer, reader *frameReader, buf []byte, magic uint32, peerMRU uint16, chap *networkPhaseCHAP, identifier *uint8, stopCh <-chan struct{}, logger *slog.Logger, codeRejectID *uint8, run ipcpRun) (ipcpResult, error) {
	ipv6 := run.ipv6
	lcpID := run.lcpIdentifier
	if lcpID == nil {
		lcpID = new(uint8)
	}
	opened := newOpenedLCP(magic, run.peerMagic, ppp.TransmitMRU(peerMRU, run.mtu), lcpID, run.echoRejected)
	var result ipcpResult
	requested := ipcpInitialRequest()
	if run.first != nil {
		requested = *run.first
	}
	last := run.request
	if last == nil {
		last = new(ipcpRequest)
	}
	// RFC 1332 Section 2 uses the LCP exchange mechanism. A new exchange
	// advances the session sequence so an interrupted exchange cannot supply
	// the reply to this request (RFC 1661 Section 5.1).
	*identifier++
	state := ppp.LCPStateReqSent
	if err := last.send(w, *identifier, requested); err != nil {
		return ipcpResult{}, err
	}
	if ipv6 != nil {
		// RFC 1661 Section 3.6: "Once PPP has finished the previous phases,
		// each network-layer protocol (such as IP, IPX, or AppleTalk) MUST be
		// separately configured by the appropriate Network Control Protocol
		// (NCP)."
		// RFC 5072 Section 3: "IPV6CP packets may not be exchanged until PPP
		// has reached the network-layer protocol phase."
		// Both NCPs open from the same point, so IPv6CP never waits for IPCP.
		// An access concentrator that holds IPv6CP passive (accel-ppp with
		// ipv6=allow) activates the session as soon as IPCP opens; it MUST
		// have seen this request by then, or it brings the session up IPv4-only.
		// A connected renegotiation of IPCP alone leaves IPv6CP where it is.
		if run.applyIPv6 == nil {
			ipv6.replyMax = opened.replyMax
			if err := ipv6.start(w, buf); err != nil {
				return ipcpResult{}, err
			}
		}
	}

	deadline := time.NewTimer(ncpTimeout)
	defer deadline.Stop()
	// IPCP retains its own period; IPv6CP's configured one-shot timer stays
	// with its automaton when ownership passes to the connected worker.
	restart := time.NewTicker(ipcpRestartInterval)
	defer restart.Stop()
	var ipv6Restart <-chan time.Time
	if ipv6 != nil {
		ipv6Restart = ipv6.restart.C
	}

	// RFC 1332 Section 2 uses the LCP exchange mechanism. Keep the exact
	// outstanding request until a valid reply changes it (RFC 1661 Section 5).
	for state != ppp.LCPStateOpened {
		if run.queued != nil {
			// RFC 1661 Section 4.1: the Configure-Request that took IPCP out
			// of Opened or Stopped is answered after this side's scr.
			pkt := *run.queued
			run.queued = nil
			if err := answerIPCPRequest(w, buf, pkt, &result, &state, opened.replyMax, logger); err != nil {
				return ipcpResult{}, err
			}
			continue
		}
		var frame readFrame
		var ok bool
		select {
		case <-stopCh:
			return ipcpResult{}, errStopDuringIPCP
		case <-deadline.C:
			return ipcpResult{}, ipcpStoppedError{reason: "pppoe-client: IPCP timeout"}
		case <-run.idleChannel():
			// RFC 1661 Section 3.7: the no-NCP idle-period timer expired before
			// any NCP reached Opened.
			return ipcpResult{}, errNoNCPIdleExpired
		case <-restart.C:
			if state == ppp.LCPStateAckRcvd {
				*identifier++
				state = ppp.LCPStateReqSent
			}
			if err := last.resend(w, *identifier); err != nil {
				return ipcpResult{}, err
			}
			continue
		case <-ipv6Restart:
			if err := ipv6.tick(w, buf, logger); err != nil {
				return ipcpResult{}, err
			}
			continue
		case frame, ok = <-reader.next():
			reader.received()
		}
		if !ok {
			return ipcpResult{}, fmt.Errorf("pppoe-client: PPP input closed during IPCP: %w", io.EOF)
		}
		if frame.err != nil {
			return ipcpResult{}, frame.err
		}
		proto, payload, _, parseErr := ppp.ParseFrame(frame.data)
		if parseErr != nil {
			continue
		}
		if !clientSupportsProtocol(proto, ipv6 != nil) {
			// RFC 1661 Section 5.7: "If the LCP automaton is in the Opened
			// state, then this MUST be reported back to the peer by
			// transmitting a Protocol-Reject."
			*lcpID++
			if err := sendProtocolReject(w, buf, proto, payload, *lcpID, opened.replyMax); err != nil {
				return ipcpResult{}, err
			}
			continue
		}
		switch proto {
		case ppp.ProtoIPv4, ppp.ProtoIPv6, ppp.ProtoPAP:
			// RFC 1661 Section 3.6: "Any supported network-layer protocol
			// packets received when the corresponding NCP is not in the Opened
			// state MUST be silently discarded." PAP outside the Authentication
			// phase is supported by this implementation and likewise discarded.
			continue
		}
		pkt, pktErr := ppp.ParseLCPPacket(payload)
		if pktErr != nil {
			continue
		}
		if proto == ppp.ProtoLCP {
			if cause := lcpFatalReject(pkt); cause != nil {
				// RFC 1661 Section 4.1, RXJ- in Opened: tld precedes str. The
				// request is sent even when IPv6 could not be stopped.
				return ipcpResult{}, opened.terminate(w, buf, errors.Join(cause, run.linkDown()))
			}
			switch pkt.Code {
			case ppp.LCPConfigureRequest:
				// RFC 1661 Sections 3.4 and 6: discard before phase reentry.
				reentry, admitted := requestLCPReentry(pkt)
				if !admitted {
					continue
				}
				return ipcpResult{}, reentry
			case ppp.LCPTerminateRequest:
				if err := run.linkDown(); err != nil {
					// RFC 1661 Section 5.5: "Upon reception of a
					// Terminate-Request, a Terminate-Ack MUST be transmitted."
					// IPv6 cannot be stopped short of closing the unit, so the
					// session ends without the wait.
					return ipcpResult{}, errors.Join(fmt.Errorf("pppoe-client: server terminated during IPCP: %w", err),
						sendTerminateAck(w, buf, pkt))
				}
				// RFC 1661 Section 3.7: one Restart time passes before this
				// client disconnects (acknowledgeTerminate).
				if err := opened.acknowledgeTerminate(w, reader, buf, pkt, run.lcpRestartTimer, stopCh, logger); err != nil {
					return ipcpResult{}, fmt.Errorf("pppoe-client: server terminated during IPCP: %w", err)
				}
				return ipcpResult{}, errors.New("pppoe-client: server terminated during IPCP")
			case ppp.LCPProtocolReject:
				if rejectsProtocol(pkt, ppp.ProtoIPCP) {
					// RFC 1661 Section 5.7: "Upon reception of a
					// Protocol-Reject, the implementation MUST stop sending
					// packets of the indicated protocol at the earliest
					// opportunity." A connected session keeps the link and
					// IPv6CP (renegotiateIPCP). The initial negotiation ends,
					// because a session is not admitted without an IPv4
					// address (newNegotiatedSession).
					return ipcpResult{}, ipcpStoppedError{reason: "pppoe-client: the access concentrator rejected IPCP, so no IPv4 address can be assigned; enable IPv4 for PPPoE sessions on the access concentrator"}
				}
				if ipv6 == nil {
					continue
				}
				if !rejectsProtocol(pkt, ppp.ProtoIPv6CP) {
					continue
				}
				// In the initial negotiation the automaton was never applied to
				// the unit, so its event changes nothing yet; the caller applies
				// the final state. A connected renegotiation applies it now.
				logger.Info("pppoe-client: the access concentrator rejected IPv6CP; IPv4 continues")
				if err := run.apply(ipv6.protocolRejected()); err != nil {
					return ipcpResult{}, err
				}
			default:
				alive, err := opened.receive(w, buf, pkt, logger)
				if err != nil {
					return ipcpResult{}, err
				}
				if alive {
					run.creditEcho()
				}
			}
			continue
		}
		if proto == ppp.ProtoIPv6CP {
			if ipv6 == nil {
				continue
			}
			// RFC 7084 Section 4.2 WLL-3: IPv6CP negotiates beside IPCP; its
			// outcome never ends IPCP. In the initial negotiation the event is
			// not applied: IPv6 stays discarded until the caller applies the
			// final state. A connected renegotiation applies it now.
			event, err := ipv6.handle(w, buf, pkt, logger)
			if err != nil {
				return ipcpResult{}, err
			}
			if err := run.apply(event); err != nil {
				return ipcpResult{}, err
			}
			continue
		}
		if proto == ppp.ProtoCHAP {
			if chap == nil {
				continue
			}
			// RFC 1994 Section 4.1 (re-challenge) and Section 4.2 (result).
			if err := chap.handle(w, buf, pkt, logger); err != nil {
				return ipcpResult{}, err
			}
			continue
		}
		if proto != ppp.ProtoIPCP {
			continue
		}
		// RFC 1332 Section 2: "Other Codes should be treated as
		// unrecognized and should result in Code-Rejects."
		if ipcpCodeUnrecognized(pkt.Code) {
			// RFC 1661 Section 5.6: "The Identifier field MUST be changed for
			// each Code-Reject sent."
			*codeRejectID++
			if err := sendCodeReject(w, buf, ppp.ProtoIPCP, pkt, *codeRejectID, opened.replyMax); err != nil {
				return ipcpResult{}, err
			}
			continue
		}
		switch pkt.Code {
		case ppp.LCPConfigureAck, ppp.LCPConfigureNak, ppp.LCPConfigureReject:
			// RFC 1661 Section 5: "When a packet is received with an invalid
			// Identifier field, the packet is silently discarded without
			// affecting the automaton."
			if !last.answeredBy(pkt) {
				continue
			}
		}

		switch pkt.Code {
		case ppp.LCPConfigureRequest:
			if err := answerIPCPRequest(w, buf, pkt, &result, &state, opened.replyMax, logger); err != nil {
				return ipcpResult{}, err
			}
		case ppp.LCPConfigureAck:
			// answeredBy matched the Ack to the outstanding request
			// byte for byte, so its values are the request's.
			result.localIP = requested.IPAddress
			result.primaryDNS = learnedDNS(requested.HasPrimary, requested.PrimaryDNS)
			result.secondaryDNS = learnedDNS(requested.HasSecondary, requested.SecondaryDNS)
			switch state {
			case ppp.LCPStateReqSent:
				state = ppp.LCPStateAckRcvd
			case ppp.LCPStateAckSent:
				state = ppp.LCPStateOpened
			case ppp.LCPStateAckRcvd:
				*identifier++
				if err := last.resend(w, *identifier); err != nil {
					return ipcpResult{}, err
				}
				state = ppp.LCPStateReqSent
			case ppp.LCPStateInitial, ppp.LCPStateStarting, ppp.LCPStateClosed,
				ppp.LCPStateStopped, ppp.LCPStateClosing, ppp.LCPStateStopping, ppp.LCPStateOpened:
				// The other named states do not participate in this negotiation.
			default:
				panic("BUG: invalid IPCP negotiation state")
			}
		case ppp.LCPConfigureNak, ppp.LCPConfigureReject:
			if err := absorbIPCPReply(&requested, pkt); err != nil {
				return ipcpResult{}, err
			}
			*identifier++
			if err := last.send(w, *identifier, requested); err != nil {
				return ipcpResult{}, err
			}
			if state != ppp.LCPStateAckSent {
				state = ppp.LCPStateReqSent
			}
		case ppp.LCPTerminateRequest:
			off := ppp.WriteFrame(buf, 0, ppp.ProtoIPCP, nil)
			off += ppp.WriteLCPPacket(buf, off, ppp.LCPTerminateAck, pkt.Identifier, nil)
			if err := writeClientPacket(w, buf[:off]); err != nil {
				return ipcpResult{}, err
			}
			return ipcpResult{}, ipcpStoppedError{reason: "pppoe-client: server terminated IPCP"}
		}
	}
	if !result.localIP.IsGlobalUnicast() {
		return ipcpResult{}, errors.New("pppoe-client: IPCP did not assign a usable local address")
	}
	if !result.peerIP.IsGlobalUnicast() {
		return ipcpResult{}, errors.New("pppoe-client: IPCP did not supply a usable peer address")
	}
	return result, nil
}

// buildCHAPResponse builds a CHAP Response for a received Challenge.
// RFC 1994 Section 4.1.
func buildCHAPResponse(challenge ppp.LCPPacket, cfg sessionConfig) []byte {
	if len(challenge.Data) < 1 {
		return nil
	}
	valueSize := int(challenge.Data[0])
	if valueSize == 0 {
		return nil
	}
	if len(challenge.Data) < 1+valueSize {
		return nil
	}
	challengeValue := challenge.Data[1 : 1+valueSize]

	digest := chapMD5Response(challenge.Identifier, cfg.password, challengeValue)
	nameBytes := []byte(cfg.username)
	respLen := 4 + 1 + len(digest) + len(nameBytes)
	resp := make([]byte, respLen)
	resp[0] = 2 // Response
	resp[1] = challenge.Identifier
	binary.BigEndian.PutUint16(resp[2:4], uint16(respLen)) //nolint:gosec // respLen bounded
	resp[4] = byte(len(digest))
	copy(resp[5:5+len(digest)], digest[:])
	copy(resp[5+len(digest):], nameBytes)
	return resp
}

// extractServerOptions retains the same first-instance choice as the shared
// negotiator, so a duplicate cannot replace the authentication method it judged.
// RFC 1661 Section 6: "(None of the Configuration Options in this specification
// can be listed more than once.)"
func extractServerOptions(opts []ppp.LCPOption) (authProto uint16, authData []byte, mru uint16) {
	var listed [4]uint64
	for _, opt := range opts {
		word, bit := opt.Type/64, uint64(1)<<(opt.Type%64)
		if listed[word]&bit != 0 {
			continue
		}
		listed[word] |= bit
		switch opt.Type {
		case ppp.LCPOptAuthProto:
			if len(opt.Data) >= 2 {
				authProto = binary.BigEndian.Uint16(opt.Data[:2])
				if len(opt.Data) > 2 {
					authData = opt.Data[2:]
				}
			}
		case ppp.LCPOptMRU:
			if len(opt.Data) == 2 {
				mru = binary.BigEndian.Uint16(opt.Data)
			}
		}
	}
	return
}

func sendLCPConfigRequest(w io.Writer, buf []byte, id uint8, mtu uint16, magic uint32, logger *slog.Logger) (int, error) {
	opts := ppp.BuildLocalConfigRequest(ppp.LCPOptions{
		MRU:   mtu,
		Magic: magic,
	})
	off := ppp.WriteFrame(buf, 0, ppp.ProtoLCP, nil)
	dataOff := off + 4 // lcpHeaderLen
	// Rejected options may be omitted, but a request must never contain a
	// truncated option list. Report failure before writing any packet.
	dataLen, fits := ppp.WriteLCPOptions(buf, dataOff, opts)
	if !fits {
		logger.Warn("pppoe-client: LCP Configure-Request not sent, its options do not fit a frame",
			"id", id,
			"options", len(opts))
		return 0, errors.New("pppoe-client: LCP Configure-Request does not fit")
	}
	off += ppp.WriteLCPPacket(buf, off, ppp.LCPConfigureRequest, id, buf[dataOff:dataOff+dataLen])
	if err := writeClientLCPRequest(w, buf[:off]); err != nil {
		return 0, err
	}
	return off, nil
}

// writeClientLCPRequest sends a retained Configure-Request, including its
// original Identifier on timeout retransmissions. RFC 1661 Section 5.1:
//
//	0..1 PPP Protocol | 2 Code | 3 Identifier | 4..5 Length | 6.. Options
func writeClientLCPRequest(w io.Writer, frame []byte) error {
	if err := writeClientPacket(w, frame); err != nil {
		return fmt.Errorf("pppoe-client: LCP Configure-Request: %w", err)
	}
	return nil
}

// writeClientPacket refuses a short write before any negotiation state advances.
func writeClientPacket(w io.Writer, frame []byte) error {
	n, err := w.Write(frame)
	if err != nil {
		return err
	}
	if n != len(frame) {
		return io.ErrShortWrite
	}
	return nil
}

// sendLCPAck writes the Configure-Ack of req, which repeats all its options.
// The caller MUST have checked its length with replyWithheld.
func sendLCPAck(w io.Writer, buf []byte, req ppp.LCPPacket) error {
	off := ppp.WriteFrame(buf, 0, ppp.ProtoLCP, nil)
	off += ppp.WriteLCPPacket(buf, off, ppp.LCPConfigureAck, req.Identifier, req.Data)
	return writeClientPacket(w, buf[:off])
}

// clientLCPPolicy validates both option lengths and values. Authentication is
// negotiated here because the peer chooses the method; negotiateLCP limits the
// accepted methods to those runClientAuth implements. MaxMRU bounds the peer's
// receive offer to the PPPoE transport MTU.
func clientLCPPolicy(cfg sessionConfig, magic uint32) ppp.LCPNegPolicy {
	return ppp.LCPNegPolicy{
		MinMRU:          sessionMTUMin,
		MaxMRU:          cfg.mtu,
		AcceptAuthProto: true,
		LocalMagic:      magic,
		PPPoE:           true,
	}
}

// sendLCPOptionReply writes a Configure-Nak or Configure-Reject carrying
// opts. The reply carries only the options that earned it, never the
// request's own Data: RFC 1661 Section 5.3 fills a Nak with the values ze
// wants instead, and Section 5.4 fills a Reject with the refused options
// alone. Echoing the whole request back would reflect octets an off-path
// sender chose.
//
// The server sizes this reply, so it can be larger than the request that
// produced it and larger than buf. RFC 1661 Section 5.4 fills the Options
// field with "only the unacceptable Configuration Options from the
// Configure-Request", so the prefix that fits is a different packet: the
// client writes nothing and says so, and the server's own retransmission
// drives the negotiation.
//
// A write that fails or is short is returned: the reply did not reach the
// peer, so the negotiation it answers cannot advance.
// Written is false only for the deliberately withheld oversized answer; its
// caller MUST NOT spend a Nak budget when no reply was transmitted.
//
// RFC 1661 Section 5: "The Length MUST NOT exceed the MRU of the link." The
// options are written into no more of buf than replyMax allows.
func sendLCPOptionReply(w io.Writer, buf []byte, code, id uint8, opts []ppp.LCPOption, replyMax uint16, logger *slog.Logger) (bool, error) {
	buf = buf[:min(ppp.ProtoFieldLen+int(replyMax), len(buf))]
	off := ppp.WriteFrame(buf, 0, ppp.ProtoLCP, nil)
	dataOff := off + 4 // lcpHeaderLen
	dataLen, fits := ppp.WriteLCPOptions(buf, dataOff, opts)
	// refuse-by-default: guards negotiateLCP -- a reply that does not fit is withheld on purpose, and the peer's retransmission drives the negotiation
	if !fits {
		logger.Warn("pppoe-client: LCP reply suppressed, its options do not fit a frame",
			"code", ppp.LCPCodeName(code),
			"id", id,
			"options", len(opts))
		return false, nil
	}
	off += ppp.WriteLCPPacket(buf, off, code, id, buf[dataOff:dataOff+dataLen])
	if err := writeClientPacket(w, buf[:off]); err != nil {
		return false, fmt.Errorf("pppoe-client: LCP %s: %w", ppp.LCPCodeName(code), err)
	}
	return true, nil
}

// sendTerminateAck answers a Terminate-Request; a failed or short write is
// returned.
func sendTerminateAck(w io.Writer, buf []byte, req ppp.LCPPacket) error {
	off := ppp.WriteFrame(buf, 0, ppp.ProtoLCP, nil)
	off += ppp.WriteLCPPacket(buf, off, ppp.LCPTerminateAck, req.Identifier, nil)
	if err := writeClientPacket(w, buf[:off]); err != nil {
		return fmt.Errorf("pppoe-client: LCP Terminate-Ack: %w", err)
	}
	return nil
}

// sendLCPTerminateRequest transmits an LCP Terminate-Request to close the link.
//
// RFC 1661 Section 3.7: "LCP is used to close the link through an exchange of
// Terminate packets."
// RFC 1661 Section 5.5: "The Identifier field MUST be changed whenever the
// content of the Data field changes, and whenever a valid reply has been
// received for a previous request."
//
// Wire format (RFC 1661 Section 5.5), offsets from the start of buf:
//
//	0       2        3            4        6
//	+-------+--------+------------+--------+
//	| c0 21 | Code=5 | Identifier | Len=4  |
//	+-------+--------+------------+--------+
func sendLCPTerminateRequest(w io.Writer, buf []byte, id uint8) error {
	off := ppp.WriteFrame(buf, 0, ppp.ProtoLCP, nil)
	off += ppp.WriteLCPPacket(buf, off, ppp.LCPTerminateRequest, id, nil)
	if err := writeClientPacket(w, buf[:off]); err != nil {
		return fmt.Errorf("pppoe-client: LCP Terminate-Request: %w", err)
	}
	return nil
}

// clientSupportsProtocol reports whether the PPPoE client implements proto on
// this session while LCP is Opened.
//
// RFC 1661 Section 3.6: "While LCP is in the Opened state, any protocol packet
// which is unsupported by the implementation MUST be returned in a Protocol-
// Reject (described later).  Only protocols which are supported are silently
// discarded."
//
// ipv6Configured is true when IPv6CP is configured for this session. When
// false, IPv6CP and IPv6 are unsupported and draw a Protocol-Reject so a
// dual-stack access concentrator stops retrying IPv6CP.
func clientSupportsProtocol(proto uint16, ipv6Configured bool) bool {
	switch proto {
	case ppp.ProtoLCP, ppp.ProtoPAP, ppp.ProtoCHAP, ppp.ProtoIPCP, ppp.ProtoIPv4:
		return true
	case ppp.ProtoIPv6CP, ppp.ProtoIPv6:
		return ipv6Configured
	}
	return false
}

// sendProtocolReject transmits an LCP Protocol-Reject for an unsupported PPP
// protocol received while LCP is Opened.
//
// RFC 1661 Section 5.7: "Reception of a PPP packet with an unknown Protocol
// field indicates that the peer is attempting to use a protocol which is
// unsupported.  This usually occurs when the peer attempts to configure a new
// protocol.  If the LCP automaton is in the Opened state, then this MUST be
// reported back to the peer by transmitting a Protocol-Reject."
//
// Wire format (RFC 1661 Section 5.7), offsets from the start of the LCP
// packet, which starts 2 octets into the frame:
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|   Code = 8    |  Identifier   |            Length             |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|       Rejected-Protocol       |      Rejected-Information ...
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// Octet 0 Code, 1 Identifier, 2-3 Length, 4-5 Rejected-Protocol, 6 onward
// Rejected-Information (info, the received frame's Information field after the
// 2-octet PPP Protocol field).
//
// RFC 1661 Section 5.7: "The Identifier field MUST be changed for each
// Protocol-Reject sent." The caller owns the LCP Identifier counter and passes
// the next value.
//
// RFC 1661 Section 5.7: "The Rejected-Information MUST be truncated to comply
// with the peer's established MRU." replyMax MUST come from ppp.TransmitMRU,
// which also keeps the packet within this client's own MTU.
func sendProtocolReject(w io.Writer, buf []byte, proto uint16, info []byte, id uint8, replyMax uint16) error {
	limit := min(int(replyMax)+ppp.ProtoFieldLen, len(buf))
	room := limit - ppp.ProtoFieldLen - 4 - 2
	if room < 0 {
		return errors.New("pppoe-client: LCP Protocol-Reject: no room for the Rejected-Protocol header")
	}
	if len(info) > room {
		info = info[:room]
	}

	off := ppp.WriteFrame(buf, 0, ppp.ProtoLCP, nil)
	// Write Rejected-Protocol and Rejected-Information directly where
	// WriteLCPPacket places its Data field so no scratch slice is allocated.
	data := buf[off+4:]
	binary.BigEndian.PutUint16(data[:2], proto)
	n := copy(data[2:], info)
	off += ppp.WriteLCPPacket(buf, off, ppp.LCPProtocolReject, id, data[:2+n])
	if err := writeClientPacket(w, buf[:off]); err != nil {
		return fmt.Errorf("pppoe-client: LCP Protocol-Reject: %w", err)
	}
	return nil
}

// sendEchoReply writes the Echo-Reply to req, returning its whole Data; a
// failed or short write is returned. A caller answering a received packet MUST
// go through openedLCP.answerEcho, which checks the Magic-Number and cuts Data
// to openedLCP.replyMax.
func sendEchoReply(w io.Writer, buf []byte, req ppp.LCPPacket, magic uint32) error {
	off := ppp.WriteFrame(buf, 0, ppp.ProtoLCP, nil)
	off += ppp.BuildLCPEchoReply(buf, off, req.Identifier, magic, req.Data)
	if err := writeClientPacket(w, buf[:off]); err != nil {
		return fmt.Errorf("pppoe-client: LCP Echo-Reply: %w", err)
	}
	return nil
}

// sendIPCPRequest writes the IPCP Configure-Request carrying options into buf
// and sends it, answering the frame length. buf MUST hold ipcpRequestLenMax
// octets; ipcpRequest keeps it as the request a reply is matched with.
//
// Wire format (RFC 1661 Section 5.1, RFC 1332 Section 3.3, RFC 1877
// Sections 1.1 and 1.3), offsets from the start of buf:
//
//	0       2    3    4        6
//	+-------+----+----+--------+------------------------------+
//	| 80 21 | 01 | ID | Length | options, 6 octets each:      |
//	+-------+----+----+--------+ type(1) length=6(1) addr(4) |
//	                           +------------------------------+
func sendIPCPRequest(w io.Writer, buf []byte, id uint8, options ppp.IPCPOptions) (int, error) {
	off := ppp.WriteFrame(buf, 0, ppp.ProtoIPCP, nil)
	optionsLen := ppp.WriteIPCPOptions(buf, off+4, options)
	// WriteLCPPacket copies the options onto themselves: they are already in place.
	off += ppp.WriteLCPPacket(buf, off, ppp.LCPConfigureRequest, id, buf[off+4:off+4+optionsLen])
	if err := writeClientPacket(w, buf[:off]); err != nil {
		return 0, fmt.Errorf("pppoe-client: IPCP Configure-Request: %w", err)
	}
	return off, nil
}

// sendCodeReject answers a packet of the control protocol proto (LCP, IPCP or
// IPv6CP) whose Code that protocol does not use.
//
// RFC 1661 Section 5.6: "Reception of a LCP packet with an unknown Code
// indicates that the peer is operating with a different version. This MUST be
// reported back to the sender of the unknown Code by transmitting a
// Code-Reject."
// RFC 1332 Section 2: "Other Codes should be treated as unrecognized and
// should result in Code-Rejects."
//
// Wire format (RFC 1661 Section 5.6), offsets from the start of the control
// packet, which itself starts 2 octets into the frame:
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|     Code = 7  |  Identifier   |            Length             |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|    Rejected-Packet ...
//	+-+-+-+-+-+-+-+-+-+-+-+-+
//
// Octet 0 Code, 1 Identifier, 2-3 Length, 4 onward the rejected packet's own
// Code, Identifier, Length and Data.
//
// RFC 1661 Section 5.6: "The Rejected-Packet MUST be truncated to comply with
// the peer's established MRU." The copy takes the smaller of replyMax, which
// MUST come from ppp.TransmitMRU, and buf, less the 2-octet Protocol field and
// the 4-octet Code-Reject header.
//
// RFC 1661 Section 5.6: "The Identifier field MUST be changed for each
// Code-Reject sent." The caller owns the counter and passes the next value.
func sendCodeReject(w io.Writer, buf []byte, proto uint16, rejected ppp.LCPPacket, id uint8, replyMax uint16) error {
	room := min(int(replyMax)+ppp.ProtoFieldLen, len(buf)) - ppp.ProtoFieldLen - 4
	if room < 4 {
		return errors.New("pppoe-client: Code-Reject: no room for the Rejected-Packet header")
	}

	off := ppp.WriteFrame(buf, 0, proto, nil)
	// The Rejected-Packet is written where WriteLCPPacket needs its Data
	// field, so the copy that call makes is onto itself.
	data := buf[off+4:]
	data[0] = rejected.Code
	data[1] = rejected.Identifier
	binary.BigEndian.PutUint16(data[2:4], uint16(4+len(rejected.Data))) //nolint:gosec // ParseLCPPacket bounded Data by a 16-bit Length
	n := 4 + copy(data[4:room], rejected.Data)
	off += ppp.WriteLCPPacket(buf, off, ppp.LCPCodeReject, id, data[:n])
	if err := writeClientPacket(w, buf[:off]); err != nil {
		return fmt.Errorf("pppoe-client: Code-Reject: %w", err)
	}
	return nil
}

func generateMagic() (uint32, error) {
	var b [4]byte
	for range 8 {
		if _, err := rand.Read(b[:]); err != nil {
			return 0, err
		}
		v := binary.BigEndian.Uint32(b[:])
		if v != 0 {
			return v, nil
		}
	}
	return 0, errors.New("pppoe-client: crypto/rand returned zero 8 times")
}

// generateDifferentMagic bounds repeated entropy draws when a peer Naks Magic.
// Zero and the last proposal cannot escape as the replacement value.
func generateDifferentMagic(previous uint32) (uint32, error) {
	for range 8 {
		magic, err := generateMagic()
		if err != nil {
			return 0, fmt.Errorf("pppoe-client: Magic-Number after Configure-Nak: %w", err)
		}
		if magic != previous {
			return magic, nil
		}
	}
	return 0, errors.New("pppoe-client: crypto/rand repeated the previous Magic-Number 8 times")
}
