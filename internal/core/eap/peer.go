// Design: docs/architecture/ike/ipsec-11-interop-eap.md -- EAP peer (client/initiator) side
// RFC: standards/rfc/short/rfc3748.md -- EAP peer (client) side exchange
// RFC: standards/rfc/short/rfc7296.md -- Section 2.16: EAP in IKE_AUTH (initiator is EAP peer)
// RFC: standards/rfc/short/rfc5216.md -- EAP-TLS fragmentation (Section 2.1.5)

package eap

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
)

const maxEAPRounds = 20

var (
	ErrTooManyRounds = errors.New("eap: exceeded maximum exchange rounds")
	ErrEAPFailure    = errors.New("eap: authenticator sent Failure")

	// errNoPeerTrustAnchor refuses an EAP-TLS peer session that could not
	// path-validate the authenticator. RFC 5216 Section 5.3 makes that validation
	// mandatory, and the configured CA is the peer's only trust anchor.
	errNoPeerTrustAnchor = errors.New("eap-tls: no CA certificate configured: RFC 5216 Section 5.3 requires the peer to path-validate the authenticator chain, which needs a trust anchor")

	// errNoPeerServerIdentity refuses an EAP-TLS peer session that has no
	// expected server identity to verify the authenticator certificate against.
	// RFC 5216 Section 5.3 requires validating the server certificate identity
	// per RFC 2818 Section 3.1.
	errNoPeerServerIdentity = errors.New("eap-tls: no server-identity configured: RFC 5216 Section 5.3 requires verifying the authenticator certificate identity")

	// errTLSClientStalled reports a TLS client that settled and wrote nothing
	// while its handshake was still running. The other answer is the bare flags
	// octet. RFC 5216 Section 2.1.5 permits that empty EAP-TLS message only in
	// answer to a message with the M flag. An authenticator refuses it and fails
	// the method. The stall then reaches the operator as the peer's silence.
	errTLSClientStalled = errors.New("eap-tls: the TLS client produced no handshake data and its handshake is not complete")
)

// PeerResult is the outcome of processing one EAP-Request from the authenticator.
//
// Four outcomes, and the caller reads them in this order (handleEAPResponse,
// internal/component/ike/engine/fsm.go):
//
//	Err        the exchange failed, and the IKE SA is put in StateDead
//	Done       the exchange succeeded and MSK carries the key
//	Response   the exchange continues with this EAP-Response
//	Discarded  the packet was dropped and the exchange waits for the next one
//
// Discarded is a field rather than the absence of the other three. RFC 3748
// Section 4.2 makes a peer drop several packets in silence, and the wire
// behavior of dropping one is indistinguishable from a result that fell out of
// a branch nobody wrote: both send nothing and both end no exchange. A zero
// value that reads as a valid answer is what ai/rules/principles.md forbids, so
// the drop says so, and the caller logs it because a forged EAP-Success is a
// thing an operator wants named.
//
// Notified rides BESIDE Response rather than replacing it: a Type-2
// Notification Request draws a Notification Response AND owes the operator the
// message it carried, so a caller that read only one of the two would drop the
// other. It is a flag rather than a non-empty Notification, because the message
// can arrive zero octets long. RFC 3748 Section 5.2 asks for "a displayable
// message greater than zero octets in length", so an empty one is malformed and
// still owed a Response, and a caller branching on the string alone would read
// that malformed Request as no Notification at all.
type PeerResult struct {
	Response *Packet

	// Notification is the displayable message a Type-2 Request carried, valid
	// only when Notified is set. It is UNAUTHENTICATED and chosen by whoever sent
	// the packet, so a caller logs it as a value and never builds a path, a
	// command or a format string out of it.
	Notification string

	// Indication is the application data an EAP-TLS authenticator sent after its
	// handshake completed, decrypted by this peer. RFC 9190 Section 2.5 defines
	// one such payload, the single octet 0x00 that is the protected success
	// result indication, so a caller logs it to tell an authenticator that sent
	// one from an authenticator that did not.
	//
	// It is REPORTED here and REQUIRED elsewhere: on a TLS 1.3 exchange the
	// EAP-Success is refused unless this octet arrived, and the refusal is an
	// Err on the result that carries the EAP-Success rather than anything on
	// this field (requireSuccessIndication, peer_indication.go). A caller that
	// reads only this field therefore sees what arrived and never a verdict.
	Indication []byte

	MSK       [64]byte
	Done      bool
	Discarded bool
	Notified  bool
	Err       error
}

// PeerTLSConfig holds certificate material for the EAP-TLS peer (client).
type PeerTLSConfig struct {
	CertPEM   []byte
	KeyPEM    []byte
	CACertPEM []byte

	// CRLPEM holds the certificate revocation lists the peer checks the
	// authenticator chain against, concatenated as PEM. RFC 9190 Section 5.4
	// makes that check mandatory on TLS 1.3, so an empty value refuses a TLS 1.3
	// session rather than completing one whose revocation status nobody read
	// (checkChainRevocation, revocation.go).
	CRLPEM []byte

	// Resumption is this peering's ticket cache and the operator's
	// session-resumption setting. RFC 9190 Section 2.1.3 leaves the choice to
	// the peer -- "It is up to the EAP-TLS peer to use resumption" -- so a nil
	// value is a peer that offers no ticket and runs a full handshake every
	// time, which is what ze did before resumption existed.
	Resumption *Resumption

	// CertificateStatusRequest is the operator's answer to whether this peer
	// checks the authenticator's chain by the stapled OCSP response.
	//
	// RFC 9190 Section 5.4 puts its MUST on a peer that "uses Certificate Status
	// Requests to check the revocation status of the EAP-TLS server's
	// certificate chain", and this field is what makes ze one. The status_request
	// extension itself is on the wire either way: crypto/tls sets
	// clientHelloMsg.ocspStapling unconditionally (makeClientHello,
	// crypto/tls/handshake_client.go), and asking without reading the answer is
	// not checking a revocation status.
	//
	// It is false by default, and the peer then checks revocation by the
	// certificate revocation lists the same section's first sentence requires
	// (checkChainRevocation, revocation.go). Section 5.4's stapling sentence is
	// RECOMMENDED rather than required, so the operator chooses.
	CertificateStatusRequest bool

	// ServerIdentity is the expected EAP-TLS server certificate identity checked
	// under RFC 5216 Section 5.3 and RFC 2818 Section 3.1.
	ServerIdentity string
}

// PeerSession manages the EAP peer (client/initiator) side of an exchange.
type PeerSession struct {
	tlsFragmenter
	identity string
	password string
	method   uint8
	rounds   int
	state    peerState
	msk      [64]byte

	// emsk is where the EMSK the method exported STAYS. RFC 3748 Section 7.10:
	// "The EMSK is reserved for future use and MUST remain on the EAP peer and
	// EAP server where it is derived; it MUST NOT be transported to, or shared
	// with, additional parties, or used to derive any other keys."
	//
	// So PeerResult carries no EMSK beside its MSK, and there is no accessor for
	// one: this field is written by handleTLSRequest, cleared by Close, and read
	// by nothing else. "Reserved for future use" is why it has no consumer, and
	// holding it is what the MUST above asks of a method that derives keys.
	emsk [64]byte

	// methodCommitted records that the peer has answered an authentication
	// METHOD Request with a Response of that method's own Type. It is the
	// boundary RFC 3748 Section 2.1 draws: "A peer MUST NOT send a Nak (legacy or
	// expanded) in reply to a Request after an initial non-Nak Response has been
	// sent."
	//
	// The Identity Response does NOT set it, and the reading is load-bearing.
	// Section 5.4 describes a Nak sent in answer to the Request that follows the
	// Identity Response ("The Response MAY be either of Type 4 (MD5-Challenge),
	// Nak (Type 3), or Expanded Nak (Type 254)"), so an initial non-Nak Response
	// that counted the Identity Response would make Section 5.3.1's Nak MUST
	// unreachable in every conversation ze can have.
	methodCommitted bool

	// MSCHAPv2 state. The Authenticator Challenge and the NT-Response are held
	// from the Challenge round to the Success round, because RFC 2759 Section 5
	// makes the peer recompute the Authenticator Response over both of them.
	peerChallenge [16]byte
	authChallenge [16]byte
	ntResponse    [24]byte
	userName      string

	// EAP-TLS state.
	tlsCfg  *PeerTLSConfig
	tlsConn *tls.Conn

	// tlsCertificate is the certificate this peer answers every
	// certificate_request with (answerCertificateRequest). Written by
	// startTLSClient before the TLS engine starts, read by the engine.
	tlsCertificate tls.Certificate

	tlsTransport *eapTLSTransport
	tlsStarted   atomic.Bool
	tlsDone      atomic.Bool

	// serverCheck holds the certificate checks this peer ran on the
	// authenticator's chain, and the chain they accepted (peer_chain.go).
	//
	// It outlives the handshake because ServerChains reads it afterwards: RFC
	// 9190 Section 5.4 asks the peer to check revocation again once network
	// connectivity exists, and the chain to check is the one this session
	// accepted. Written by startTLSClient on the session's own goroutine before
	// the TLS engine starts, so a reader that has seen a completed handshake sees
	// it too.
	serverCheck *serverChainCheck

	// tlsErr holds the TLS handshake goroutine's error, so a failure reports its
	// cause rather than only the "no MSK" consequence.
	tlsErr atomic.Pointer[error]

	// indication holds the application data the authenticator sent after its
	// handshake completed, decrypted. RFC 9190 Section 2.5 defines exactly one
	// such payload, the single octet 0x00 that IS the protected success result
	// indication, so this is what ze OBSERVED the authenticator claim.
	//
	// consumePostHandshakeRecords writes it, readAndSendTLS reports it in
	// PeerResult.Indication so the operator's log line names what arrived, and
	// requireSuccessIndication (peer_indication.go) REQUIRES it on a TLS 1.3
	// exchange: nil there ends the exchange rather than concluding it.
	//
	// Atomic because the TLS reader goroutine writes it and the session's own
	// goroutine reads it, like tlsErr above.
	indication atomic.Pointer[[]byte]

	// indicationErr holds the failure that ended the post-handshake read, when
	// it was a failure rather than the transport closing.
	//
	// It exists so nil indication above means ONE thing, "the authenticator sent
	// no application data", and never doubles as "this peer could not read what
	// it sent" (ai/rules/principles.md). The two carry different repairs, so
	// requireSuccessIndication reports them as different errors.
	indicationErr atomic.Pointer[error]

	// pendingErr holds a TLS failure whose EAP-Response has already gone out, so
	// the round that follows can report it.
	//
	// RFC 5216 Section 2.1.3 makes the authenticator WAIT: "To ensure that the peer
	// receives the TLS alert message, the EAP server MUST wait for the peer to
	// reply with an EAP-Response packet." A peer that reports its failure INSTEAD
	// of replying leaves that wait unsatisfied, and the authenticator then sits
	// until its stale-handshake reaper rather than sending EAP-Failure. So the
	// reply goes out first and the cause is parked here.
	//
	// Written and read on the session's own goroutine, like state and identity
	// beside it.
	pendingErr error
}

type peerState uint8

const (
	peerStateIdentity peerState = iota
	peerStateMethod

	// peerStateMethodDone is the peer after its method conversation completed
	// SUCCESSFULLY and before the EAP-Success that concludes the exchange. It is
	// the only state in which an EAP-Success is answered, and the only one in
	// which an EAP-Failure is discarded, so the two obligations of RFC 3748
	// Section 4.2 that turn on "the method conversation has concluded" both read
	// this one value.
	//
	// Two sites reach it, and each is the moment its method indicates success to
	// the peer and the peer indicates success back:
	//
	//	handleMSCHAPv2Success  the Authenticator Response verified, and the
	//	                       acknowledgement RFC 2759 Section 5 owes going out
	//	handleTLSRequest       the TLS handshake complete and the MSK exported,
	//	                       with the peer's own final flight already sent
	//
	// The peer can still owe EAP-TLS fragments here, so a Request is dispatched
	// from this state exactly as it is from peerStateMethod (handleRequest).
	peerStateMethodDone

	peerStateDone
	peerStateFailed
)

// NewPeerSession creates an EAP peer session for the given method.
func NewPeerSession(method uint8, identity, password string) *PeerSession {
	return &PeerSession{
		identity: identity,
		password: password,
		method:   method,
		state:    peerStateIdentity,
		userName: stripDomain(identity),
	}
}

// NewPeerSessionTLS creates an EAP-TLS peer session with certificate material.
//
// The identity the operator configured never leaves this constructor. RFC 9190
// Section 2.1.8: "A client supporting TLS 1.3 MUST NOT send its username (or any
// other permanent identifiers) in cleartext in the Identity Response (or any
// message used instead of the Identity Response)." anonymousNAI (nai.go) derives
// the anonymous NAI that goes on the wire instead, and it keeps the realm the
// exchange routes on.
//
// Deriving it HERE is what makes the obligation unconditional for the role: this
// is the one constructor of an EAP-TLS peer, so no caller can reach the Identity
// Response with the configured identity still in it. NewPeerSession above
// carries the identity unchanged, because RFC 9190 governs EAP-TLS and the
// password methods put their own username inside the method exchange.
//
// userName is not set for the same reason. It is the MS-CHAPv2 name field
// (handleMSCHAPv2Request), which this method never reaches, so setting it would
// leave the operator's username on an EAP-TLS session that must not emit one.
//
// The peer's own certificate is the second source of the realm. RFC 9190
// Section 2.1.7: "When the client certificate contains an NAI as subject name or
// alternative subject name, an anonymous NAI SHOULD be derived from the NAI in
// the certificate". naiSource (nai.go) chooses between the two, and anonymousNAI
// is still the one function that decides what goes on the wire, so a realm read
// out of a certificate arrives here with its username already dropped.
func NewPeerSessionTLS(identity string, cfg *PeerTLSConfig) *PeerSession {
	// A session with no configuration reaches no handshake either: startTLSClient
	// refuses it. It still owes a valid NAI, because the Identity Response leaves
	// before the first EAP-Request/TLS-Start.
	var certPEM []byte
	if cfg != nil {
		certPEM = cfg.CertPEM
	}

	return &PeerSession{
		identity: anonymousNAI(naiSource(identity, certPEM)),
		method:   TypeTLS,
		state:    peerStateIdentity,
		tlsCfg:   cfg,
	}
}

// Process handles an incoming EAP packet (Request or Success/Failure) from the authenticator
// and returns the peer's response. On EAP-Success, Done is true and MSK is set.
func (ps *PeerSession) Process(request *Packet) PeerResult {
	// RFC 3748 Section 4: "Since EAP only defines Codes 1-4, EAP packets with
	// other codes MUST be silently discarded by both authenticators and peers."
	// The discard comes before every other guard, including the parked cause
	// below, because a discarded packet is one the peer never read: it can decide
	// nothing about the session, not even that the session is over.
	if request.Code == 0 || request.Code > CodeFailure {
		return peerDiscard()
	}

	// RFC 3748 Section 2.3: "Similarly, EAP packets received with Code=2
	// (Response) are demultiplexed by the EAP layer and delivered to the
	// authenticator layer." This session is the peer, not that authenticator.
	if request.Code == CodeResponse {
		return peerDiscard()
	}

	// Only defined packets addressed to this role consume the exchange budget.
	// Admission precedes even an exhausted budget: a discarded Code must not
	// change the state or reveal a parked method failure.
	ps.rounds++
	if ps.rounds > maxEAPRounds {
		ps.state = peerStateFailed
		return PeerResult{Err: ErrTooManyRounds}
	}

	// A parked TLS failure outranks whatever arrives next. The reply the RFC asks
	// for has gone out, so this packet ends the exchange whatever it is, and the
	// cause the operator needs is the handshake's rather than the generic "the
	// authenticator sent Failure" that names only the symptom.
	if ps.pendingErr != nil {
		ps.state = peerStateFailed
		return PeerResult{Err: ps.pendingErr}
	}

	// A session the peer ended stays ended, whatever arrives next. RFC 2759
	// Section 5 makes a missing or incorrect authenticator response end the
	// session, and an EAP-Success is what a rogue authenticator sends after that
	// refusal: answering it would hand out the MSK the refusal denied.
	if ps.state == peerStateFailed {
		// RFC 3748 Section 4.2: "The peer MUST silently discard Success packets."
		// A discard rather than an error, because the engine reads a non-nil Err
		// as a reason to kill the SA, and the session is already over by the
		// refusal that set this state. The MSK is denied either way; what
		// changes is that a rogue authenticator can no longer choose the moment
		// the SA dies by sending one packet after the refusal.
		return peerDiscard()
	}

	switch request.Code {
	case CodeSuccess:
		// RFC 3748 Section 4.2: "A peer EAP implementation receiving a Success or
		// Failure packet where sending one is not explicitly permitted MUST
		// silently discard it.  By default, an EAP peer MUST silently discard a
		// "canned" Success packet (a Success packet sent immediately upon
		// connection).  This ensures that a rogue authenticator will not be able to
		// bypass mutual authentication by sending a Success packet prior to
		// conclusion of the EAP method conversation."
		//
		// That conclusion is peerStateMethodDone, and nothing else here reaches the
		// MSK. Before it ps.msk is either all zero or a key no method has yet
		// authenticated the far end for, and the caller turns a Done result
		// straight into the IKEv2 AUTH payload (handleEAPResponse,
		// internal/component/ike/engine/fsm.go), so an authenticator that says
		// "Success" first and authenticates never would be believed.
		if ps.state != peerStateMethodDone {
			return peerDiscard()
		}

		// RFC 9190 Section 2.5 on TLS 1.3: the keying material "can be made
		// available to lower layers and the authenticator after the authenticated
		// success result indication has been sent or received". An EAP-Success is
		// not that indication -- it is unprotected, so any party on the path can
		// forge one -- and the caller turns this result straight into the IKEv2
		// AUTH payload (handleEAPResponse, internal/component/ike/engine/fsm.go).
		// So the protected statement is required first, and the MSK below is
		// reached only through it (requireSuccessIndication, peer_indication.go,
		// which states why ze is stricter here than the published RFC).
		//
		// It runs AFTER the state guard above, so an authenticator that says
		// "Success" before the method concluded is still discarded in silence
		// rather than answered with an error naming the missing indication.
		if err := ps.requireSuccessIndication(); err != nil {
			ps.state = peerStateFailed
			return PeerResult{Err: err}
		}
		ps.state = peerStateDone
		msk := ps.msk
		return PeerResult{Done: true, MSK: msk}

	case CodeFailure:
		// RFC 3748 Section 4.2: "On the peer, after success result indications have
		// been exchanged by both sides, a Failure packet MUST be silently
		// discarded."
		//
		// peerStateMethodDone is that state and only that state: the authenticator
		// indicated success through the method, and the peer indicated success back
		// (see the state's own comment). An EAP-Failure arriving there contradicts
		// an authentication both ends already agreed on, so it is dropped and the
		// peer keeps waiting for the EAP-Success. RFC 3748 Section 4.2 adds that
		// the peer "MAY, in the event that an EAP Success is not received, conclude
		// that the EAP Success packet was lost"; ze does not take that liberty and
		// waits for the packet.
		//
		// No path through the engine reaches this today, because ze's own
		// authenticator sends Success rather than Failure once the method
		// succeeded. The guard exists for the authenticator that does not: the
		// packet is unauthenticated, so any party on the path can forge one.
		if ps.state == peerStateMethodDone {
			return peerDiscard()
		}
		ps.state = peerStateFailed
		return PeerResult{Err: ErrEAPFailure}

	case CodeRequest:
		return ps.handleRequest(request)

	default:
		return PeerResult{Err: fmt.Errorf("eap: unexpected code %d", request.Code)}
	}
}

// peerDiscard is the result of a silent discard: the packet is dropped and the
// session waits for the next one.
//
// Silence is owed to the AUTHENTICATOR, never to the operator. No EAP-Response
// goes out, no error ends the exchange, and handleEAPResponse
// (internal/component/ike/engine/fsm.go) leaves the SA in StateEAPInProgress
// with its retransmit timer armed, which is the state a peer that never
// received the packet would be in. A discard that reported an error instead
// would end the exchange, and an authenticator that can end an exchange with
// one forged packet is the denial of service this guard would have introduced.
//
// Undefined and wrong-role Codes consume no round budget. Role-admitted packets
// still count against maxEAPRounds; the IKE carrier also bounds retransmissions.
func peerDiscard() PeerResult { return PeerResult{Discarded: true} }

// Succeeded reports whether the exchange completed successfully.
func (ps *PeerSession) Succeeded() bool { return ps.state == peerStateDone }

// DerivesKey reports whether the configured method fills PeerResult.MSK on
// success.
//
// RFC 7296 Section 2.16 makes the answer decide which AUTH payload the IKEv2
// initiator computes: "For EAP methods that create a shared key as a side effect
// of authentication, that shared key MUST be used by both the initiator and
// responder to generate AUTH payloads in messages 7 and 8", and "If EAP methods
// that do not generate a shared key are used, the AUTH payloads in messages 7
// and 8 MUST be generated using SK_pi and SK_pr, respectively."
//
// The carrier asks rather than reading the MSK, because an all-zero MSK is
// indistinguishable from a method that failed, and a zero that looks like a
// valid answer is the defect ai/rules/principles.md forbids.
//
// It answers from the configured Type and needs no method instance, because the
// peer half runs each method inline in this file and holds none. TypeDerivesKey
// is the single declaration both halves read.
func (ps *PeerSession) DerivesKey() bool { return TypeDerivesKey(ps.method) }

// Close releases every resource the peer session holds.
//
// The caller MUST call it once the exchange has ended, for ANY reason: an
// EAP-Success, an EAP-Failure, a refused method, or an authenticator that
// stopped answering. The EAP-TLS client runs its TLS engine on a goroutine
// parked in eapTLSTransport.Read, and only closing the transport releases it,
// so an exchange that ends without this call strands that goroutine together
// with the tls.Conn and the handshake secrets it holds.
//
// The guard reads tlsStarted rather than the pointer, because startTLSClient
// runs on the engine's dispatch goroutine while this runs on the session's
// owner goroutine. startTLSClient assigns tlsTransport BEFORE it stores that
// flag, so a load that sees true also sees the assignment.
//
// Idempotent, and safe on an MS-CHAPv2 session or on one whose TLS client never
// started.
func (ps *PeerSession) Close() {
	if ps == nil {
		return
	}
	// Erase the EMSK. RFC 3748 Section 7.10 confines that key to the peer and the
	// server that derived it, so the exchange that derived it is as long as it
	// lives. The MSK is NOT erased here: the carrier reads it after the exchange
	// ends to build the IKEv2 AUTH payload (RFC 7296 Section 2.16), and erases its
	// own copy when the SA goes down (SA.zeroize, internal/component/ike/engine).
	//
	// It runs before the tlsStarted guard below, because an MS-CHAPv2 session and
	// an abandoned one reach Close too and the erase is owed on every path.
	clear(ps.emsk[:])

	if !ps.tlsStarted.Load() {
		return
	}
	ps.tlsTransport.shutdown()
}

// handleRequest answers one EAP-Request, choosing between four outcomes by the
// Request's Type before any method sees it.
//
// The Type decides first because three of the four outcomes belong to the EAP
// framework rather than to a method: a Notification is answered whatever runs
// underneath, a Nak refuses a method that never starts, and a discard drops a
// Request no method asked for. Only the fourth reaches handleMethodRequest.
// Routing every Type into the method first, which this did until 2026-09-01,
// gave all four situations one answer -- an error that killed the IKE SA.
func (ps *PeerSession) handleRequest(req *Packet) PeerResult {
	// RFC 3748 Section 2.1: an authenticator "MUST NOT send a Request for an
	// additional method of any Type after completion of the initial
	// authentication method; a peer receiving such Requests MUST treat them as
	// invalid, and silently discard them."
	//
	// peerStateDone is that completion, and the discard is what the sentence asks
	// for. Reporting an error instead, which this did until 2026-09-01, let one
	// unauthenticated Request arriving after the EAP-Success kill the IKE SA:
	// handleEAPResponse (internal/component/ike/engine/fsm.go) reads any non-nil
	// Err as StateDead.
	//
	// peerStateFailed is not tested here. Process discards every packet in that
	// state before it dispatches, so no Request reaches this function holding it.
	if ps.state == peerStateDone {
		return peerDiscard()
	}

	if req.Type == TypeNotification {
		return ps.notificationResponse(req)
	}

	if ps.naks(req.Type) {
		return ps.nakResponse(req)
	}

	if req.Type == ps.method {
		// The state advances only OUT of the identity state. A method Request that
		// arrives in peerStateMethodDone is an EAP-TLS final flight still owing a
		// fragment, and moving it back to peerStateMethod would reopen the
		// EAP-Success gate that state exists to close.
		//
		// A method Request in the identity state is an authenticator that skipped
		// the Identity Request, which RFC 3748 Section 5.1 permits: the identity
		// "MAY be obtained via the lower layer".
		if ps.state == peerStateIdentity {
			ps.state = peerStateMethod
		}
		return ps.commitMethod(req)
	}

	if req.Type == TypeIdentity && ps.state == peerStateIdentity {
		ps.state = peerStateMethod
		return PeerResult{
			Response: &Packet{
				Code:       CodeResponse,
				Identifier: req.Identifier,
				Type:       TypeIdentity,
				TypeData:   []byte(ps.identity),
			},
		}
	}

	// RFC 3748 Section 2.1: "a peer receiving such Requests MUST treat them as
	// invalid, and silently discard them.  As a result, Identity Requery is not
	// supported."
	//
	// What reaches here is every Type the three answers above do not own: an
	// Identity Requery, a Type 3 that Section 5 forbids in a Request, a Type 0,
	// and an authentication Type arriving after the peer committed to its method.
	// None of them earns a Nak, and an error would let one unauthenticated packet
	// end the exchange.
	return peerDiscard()
}

// naks reports whether a Request of this Type owes a legacy Nak.
//
// RFC 3748 Section 5.3.1: "Where a peer receives a Request for an unacceptable
// authentication Type (4-253,255), or a peer lacking support for Expanded Types
// receives a Request for Type 254, a Nak Response (Type 3) MUST be sent."
//
// RFC 3748 Section 5.7 is what puts Type 254 here rather than in the discard:
// "Peers not equipped to interpret the Expanded Type MUST send a Nak as
// described in Section 5.3.1, and negotiate a more suitable authentication
// method." ze reads no Expanded Type, so every Type-254 Request takes that
// route, and ze never composes an Expanded Nak of its own.
func (ps *PeerSession) naks(t uint8) bool {
	if t == ps.method {
		return false
	}
	if ps.methodCommitted {
		return false
	}
	if t == typeExperimental || t == TypeExpandedEAP {
		return true
	}
	return t >= typeAuthenticationLow && t <= typeAuthenticationHigh
}

// nakResponse refuses an authentication Type and names the one ze runs.
//
// RFC 3748 Section 5.3.1: "The Type-Data field of the Nak Response (Type 3)
// MUST contain one or more octets indicating the desired authentication
// Type(s), one octet per Type, or the value zero (0) to indicate no proposed
// alternative."
//
// The one octet is the configured method, never the zero. Zero tells the
// authenticator to stop ("the authenticator SHOULD NOT send another Request
// after receiving a Nak Response containing a zero value"), and ze always has
// the alternative the operator configured. Naming it is what turns a refusal
// into the negotiation the RFC intends.
//
// RFC 3748 Section 5.3.1 on the Identifier: "The Identifier field of a legacy
// Nak Response MUST match the Identifier field of the Request packet that it is
// sent in response to." The Request's own value is copied rather than counted
// from, so no counter of this session's can drift away from it.
func (ps *PeerSession) nakResponse(req *Packet) PeerResult {
	return PeerResult{
		Response: &Packet{
			Code:       CodeResponse,
			Identifier: req.Identifier,
			Type:       TypeNAK,
			TypeData:   []byte{ps.method},
		},
	}
}

// notificationMax bounds the displayable message the peer carries out of a
// Notification Request.
//
// RFC 3748 Section 5.2: "Note that the default maximum length of a Notification
// Request is 1020 octets.  By default, this leaves at most 1015 octets for the
// human readable message." The packet is unauthenticated and arrives before any
// key exists, so the carrier's own limit is what bounds it otherwise, and an
// IKE_AUTH payload is far larger than the RFC's budget.
const notificationMax = 1015

// notificationResponse answers a Type-2 Notification Request.
//
// RFC 3748 Section 5.2: "The peer MUST respond to a Notification Request with a
// Notification Response unless the EAP authentication method specification
// prohibits the use of Notification messages." Ze runs three methods, and no
// specification behind any of them carries such a prohibition: RFC 3748 Section
// 5.4 for MD5-Challenge, RFC 2759 for MS-CHAPv2 and RFC 5216 for EAP-TLS. So all
// three owe the Response.
//
// RFC 3748 Section 5.2 on the packet: "A Response MUST be sent in reply to the
// Request with a Type field of 2 (Notification).  The Type-Data field of the
// Response is zero octets in length."
//
// RFC 3748 Section 5.2 on what it is NOT: "In any case, a Nak Response MUST NOT
// be sent in response to a Notification Request." Type 2 is answered above the
// Nak test in handleRequest, and it sits below the 4-253 range that test reads,
// so neither route can produce one.
//
// The peer state and every method field are untouched. Section 5.2: the
// Notification "is not an error indication, and therefore does not change the
// state of the peer".
func (ps *PeerSession) notificationResponse(req *Packet) PeerResult {
	message := req.TypeData
	if len(message) > notificationMax {
		message = message[:notificationMax]
	}
	return PeerResult{
		Notified:     true,
		Notification: string(message),
		Response: &Packet{
			Code:       CodeResponse,
			Identifier: req.Identifier,
			Type:       TypeNotification,
		},
	}
}

// commitMethod dispatches a Request of the method's own Type and records the
// commitment when the method answers it.
//
// The commitment is the Response leaving, not the Request arriving: a method
// that discards or errors has sent nothing, so RFC 3748 Section 2.1's "initial
// non-Nak Response" has not been sent and the peer may still Nak.
func (ps *PeerSession) commitMethod(req *Packet) PeerResult {
	res := ps.handleMethodRequest(req)
	if res.Response != nil {
		ps.methodCommitted = true
	}
	return res
}

func (ps *PeerSession) handleMethodRequest(req *Packet) PeerResult {
	switch ps.method {
	case TypeMD5Challenge:
		return ps.handleMD5ChallengeRequest(req)
	case TypeMSCHAPv2:
		return ps.handleMSCHAPv2Request(req)
	case TypeTLS:
		return ps.handleTLSRequest(req)
	default:
		return PeerResult{Err: fmt.Errorf("%w: peer type %d", ErrUnsupportedMethod, ps.method)}
	}
}

// handleMD5ChallengeRequest answers a Request of Type 4. handleRequest routes
// only a Request whose Type is the configured method here, so the Type is
// settled before this is called and the Value-Size octet is the first thing left
// to read.
//
// RFC 3748 Section 5.4: "The Request contains a "challenge" message to the peer.
// A Response MUST be sent in reply to the Request." Ze runs MD5-Challenge when
// the operator configured it, so the Response is that method's own and never a
// Nak: naks() answers false for the configured Type.
//
// The Request body is the CHAP Challenge of RFC 1994 Section 4.1, and the
// Response ze composes has the same three fields:
//
//	 0        1                            1+Value-Size        len(TypeData)
//	+--------+----------------------------+-------------------+
//	| Value- |          Value             |       Name        |
//	|  Size  |  (Value-Size octets)       |  (rest of packet) |
//	+--------+----------------------------+-------------------+
//	    16     the MD5 response             the peer identity
//
// Every length is read against the Type-Data actually present before it indexes
// it. This packet arrives unauthenticated from the network, and it arrives before
// any key exists, so a Value-Size that overruns the packet is a shape the peer
// must expect rather than a shape it may assume away.
//
// The Name runs to the end of the packet. RFC 1994 Section 4.1: "The Name should
// not be NUL or CR/LF terminated.  The size is determined from the Length
// field." DecodePacket sized TypeData from the EAP Length field, so the end of
// the slice IS that size and nothing scans for a terminator.
//
// No MSK is derived. RFC 3748 Section 5.4 Security Claims: "Key derivation:
// No". ps.msk stays all zero through a successful MD5-Challenge exchange, which
// is why the carrier reads DerivesKey rather than the array.
func (ps *PeerSession) handleMD5ChallengeRequest(req *Packet) PeerResult {
	td := req.TypeData
	if len(td) == 0 {
		return PeerResult{Err: fmt.Errorf("eap-md5: the Request carries no Type-Data, so it has no Value-Size octet")}
	}

	// RFC 1994 Section 4.1: "The Value field is one or more octets." A zero
	// Value-Size names an empty challenge, which would make every peer holding the
	// same secret produce the same response for a given Identifier.
	valueSize := int(td[0])
	if valueSize == 0 {
		return PeerResult{Err: fmt.Errorf("eap-md5: the Request declares Value-Size 0, and RFC 1994 Section 4.1 gives the Value one or more octets")}
	}
	if len(td) < 1+valueSize {
		return PeerResult{Err: fmt.Errorf("eap-md5: the Request declares Value-Size %d but carries %d octets after it", valueSize, len(td)-1)}
	}
	challenge := td[1 : 1+valueSize]

	// The Identifier hashed is the Request's own. RFC 1994 Section 4.1: "The
	// Response Identifier MUST be copied from the Identifier field of the
	// Challenge which caused the Response", and the Response carries it below.
	// RFC 3748 Section 5.4 permits the authenticator to retransmit this Request
	// unchanged, so the same Identifier and the same challenge produce the same
	// Value, and a retransmission is answered rather than refused.
	value := md5ChallengeResponse(req.Identifier, ps.password, challenge)

	name := []byte(ps.identity)
	resp := make([]byte, 1+len(value)+len(name))
	resp[0] = byte(len(value))
	copy(resp[1:], value[:])
	copy(resp[1+len(value):], name)

	// The method conversation concludes with this Response, so the peer may accept
	// the EAP-Success that follows it.
	//
	// RFC 3748 Section 4.2 gates that acceptance: "By default, an EAP peer MUST
	// silently discard a "canned" Success packet (a Success packet sent immediately
	// upon connection).  This ensures that a rogue authenticator will not be able
	// to bypass mutual authentication by sending a Success packet prior to
	// conclusion of the EAP method conversation." MD5-Challenge has one round and
	// no mutual authentication to bypass. Section 5.4 Security Claims: "Mutual
	// authentication:     No". So the conversation concludes here, and there is
	// nothing further for the peer to verify: unlike MS-CHAPv2, which reaches this
	// state only after checking the Authenticator Response, this method gives the
	// peer no evidence about the authenticator at all. That is the method's own
	// weakness rather than this state's, and it is why RFC 7296 Section 2.16 sends
	// the AUTH payload to SK_pi and SK_pr instead of to an MSK.
	ps.state = peerStateMethodDone

	return PeerResult{
		Response: &Packet{
			Code:       CodeResponse,
			Identifier: req.Identifier,
			Type:       TypeMD5Challenge,
			TypeData:   resp,
		},
	}
}

// handleMSCHAPv2Request answers a Request of Type 26. handleRequest routes only
// a Request whose Type is the configured method here, so the Type is settled
// before this is called and the opcode is the first thing left to read.
func (ps *PeerSession) handleMSCHAPv2Request(req *Packet) PeerResult {
	td := req.TypeData
	if len(td) < 4 {
		return PeerResult{Err: fmt.Errorf("eap-mschapv2: request too short")}
	}

	opCode := td[0]
	switch opCode {
	case mschapv2OpChallenge:
		return ps.handleMSCHAPv2Challenge(req.Identifier, td)
	case mschapv2OpSuccess:
		return ps.handleMSCHAPv2Success(req.Identifier, td)
	case mschapv2OpFailure:
		return ps.handleMSCHAPv2Failure(req.Identifier, td)
	default:
		return PeerResult{Err: fmt.Errorf("eap-mschapv2: unexpected opcode %d", opCode)}
	}
}

func (ps *PeerSession) handleMSCHAPv2Challenge(identifier uint8, td []byte) PeerResult {
	if len(td) < 21 {
		return PeerResult{Err: fmt.Errorf("eap-mschapv2: challenge too short: %d", len(td))}
	}
	valueSize := td[4]
	if valueSize != 16 {
		return PeerResult{Err: fmt.Errorf("eap-mschapv2: unexpected challenge size %d", valueSize)}
	}
	var authChallenge [16]byte
	copy(authChallenge[:], td[5:21])

	if _, err := rand.Read(ps.peerChallenge[:]); err != nil {
		return PeerResult{Err: fmt.Errorf("eap-mschapv2: generate peer challenge: %w", err)}
	}

	ntResponse := GenerateNTResponse(authChallenge, ps.peerChallenge, ps.userName, ps.password)
	ps.authChallenge = authChallenge
	ps.ntResponse = ntResponse
	ps.msk = DeriveMSK(ps.password, ntResponse)
	// The EMSK RFC 3748 Section 7.10 requires beside the MSK. It goes no further
	// than this field: PeerResult carries none, there is no accessor, and Close
	// erases it (deriveEMSK, mschapv2.go).
	ps.emsk = deriveEMSK(ps.password, ntResponse)

	// MS-CHAPv2 Response: OpCode(1) + MS-ID(1) + MS-Length(2) + ValueSize(1) + Response(49) + Name.
	msID := td[1]
	nameBytes := []byte(ps.identity)
	msLen := 5 + 49 + len(nameBytes)
	resp := make([]byte, msLen)
	resp[0] = mschapv2OpResponse
	resp[1] = msID
	resp[2] = byte(msLen >> 8)
	resp[3] = byte(msLen)
	resp[4] = 49
	copy(resp[5:21], ps.peerChallenge[:])
	copy(resp[29:53], ntResponse[:])
	copy(resp[54:], nameBytes)

	return PeerResult{
		Response: &Packet{
			Code:       CodeResponse,
			Identifier: identifier,
			Type:       TypeMSCHAPv2,
			TypeData:   resp,
		},
	}
}

// authenticatorResponseDigits is the size of the S= value in the Success
// Message: a 20-octet number written as 40 hexadecimal digits.
const authenticatorResponseDigits = 40

// handleMSCHAPv2Success verifies that the authenticator knows the password
// before it acknowledges the Success packet, which is the second half of
// MS-CHAPv2 mutual authentication.
//
// RFC 2759 Section 5: "The authenticating peer MUST verify the authenticator
// response when a Success packet is received.  The method for verifying the
// authenticator is described in section 8.8, below.  If the authenticator
// response is either missing or incorrect, the peer MUST end the session."
//
// Ending the session has two parts here. The state goes to peerStateFailed, so
// no later packet is answered, and the error reaches startEAPExchange
// (internal/component/ike/engine/fsm.go), which puts the IKE SA in StateDead.
func (ps *PeerSession) handleMSCHAPv2Success(identifier uint8, td []byte) PeerResult {
	received, err := parseAuthenticatorResponse(td)
	if err != nil {
		ps.state = peerStateFailed
		return PeerResult{Err: err}
	}

	expected := GenerateAuthenticatorResponse(ps.password, ps.ntResponse, ps.peerChallenge, ps.authChallenge, ps.userName)
	if !constantTimeEqual(expected[:], received[:]) {
		ps.state = peerStateFailed
		return PeerResult{Err: errors.New("eap-mschapv2: the authenticator response does not match the expected value, so the authenticator does not know the password")}
	}

	// The method conversation has concluded successfully: the authenticator
	// indicated success with this packet, and the acknowledgement below is the
	// peer's own success result indication. RFC 3748 Section 4.2 turns two
	// obligations on that fact, and Process reads this state for both: an
	// EAP-Success is answered only from here, and an EAP-Failure is discarded only
	// from here.
	ps.state = peerStateMethodDone

	// RFC 2759: peer acknowledges Success with an MSCHAPv2 Success packet (OpCode=3).
	msID := td[1]
	ack := []byte{mschapv2OpSuccess, msID, 0, 4}
	return PeerResult{
		Response: &Packet{
			Code:       CodeResponse,
			Identifier: identifier,
			Type:       TypeMSCHAPv2,
			TypeData:   ack,
		},
	}
}

// parseAuthenticatorResponse reads the 20-octet authenticator response out of
// the Message field of an MS-CHAPv2 Success packet.
//
// RFC 2759 Section 5 gives the Message field as "S=<auth_string> M=<message>",
// where "The <auth_string> quantity is a 20 octet number encoded in ASCII as 40
// hexadecimal digits."  The Message starts after the four-octet header, and it
// carries no length of its own: it runs to the end of the packet.
//
//	 0        1        2        3        4                        len(td)
//	+--------+--------+--------+--------+-------------------------+
//	| OpCode | MS-ID  |    MS-Length    | S=<40 hex> M=<message>  |
//	+--------+--------+--------+--------+-------------------------+
//
// Every shape that carries no readable authenticator response is an error, the
// absent Message included. RFC 2759 Section 5 treats a missing response and an
// incorrect one the same way, so neither may reach the acknowledgement.
func parseAuthenticatorResponse(td []byte) ([20]byte, error) {
	var response [20]byte
	if len(td) <= 4 {
		return response, errors.New("eap-mschapv2: the Success packet carries no Message, so it carries no authenticator response")
	}

	message := string(td[4:])
	if !strings.HasPrefix(message, "S=") {
		return response, fmt.Errorf("eap-mschapv2: the Success Message carries no S= authenticator response: %q", message)
	}

	end := 2 + authenticatorResponseDigits
	if len(message) < end {
		return response, fmt.Errorf("eap-mschapv2: the authenticator response is %d characters, want %d hexadecimal digits", len(message)-2, authenticatorResponseDigits)
	}

	if _, err := hex.Decode(response[:], []byte(message[2:end])); err != nil {
		return response, fmt.Errorf("eap-mschapv2: the authenticator response is not hexadecimal: %w", err)
	}
	return response, nil
}

// handleMSCHAPv2Failure answers the authenticator's Failure packet and ends the
// conversation behind it.
//
// RFC 2759 Section 6: "The Failure packet is identical in format to the standard
// CHAP Failure packet.  There is, however, formatted text stored in the Message
// field which, contrary to the standard CHAP rules, does affect the operation of
// the protocol."
//
// ACKNOWLEDGE NOW, REPORT ON THE ROUND AFTER. The authenticator still owes an
// EAP-Failure: RFC 3748 Section 4.2 says that after a failure result indication,
// "regardless of the response from the peer, it MUST subsequently send a Failure
// packet", and RFC 7296 Section 2.16 gives each IKE_AUTH message one EAP payload,
// so that packet needs a round of its own. A peer that answered nothing here
// would leave the authenticator with no round to send it in.
//
// The cause is parked rather than returned, for the reason pendingErr exists:
// PeerResult carries a response and an error, and the IKE engine reads the error
// first (handleEAPResponse, internal/component/ike/engine/fsm.go), so a cause
// returned beside the acknowledgement discards the acknowledgement. Parking it
// also ends the exchange whatever arrives next, which is what RFC 3748 Section
// 4.2 asks of a peer whose method completed unsuccessfully: "The peer MUST
// silently discard Success packets".
//
// Ze does not retry behind the R= flag. Taking a retry needs new credentials, and
// RFC 2759 Section 6 says where they come from: the authenticator expects "the
// peer to prompt the user for new credentials and resubmit the response". An
// IKEv2 EAP exchange in a router has no user at the keyboard, and Section 6
// obliges no peer to retry.
func (ps *PeerSession) handleMSCHAPv2Failure(identifier uint8, td []byte) PeerResult {
	failure, err := parseMSCHAPv2Failure(td)
	if err != nil {
		// A Failure packet Ze cannot read is still a refusal, and it is one with
		// nothing to acknowledge: the conversation ends here rather than sending
		// an acknowledgement of a packet whose contents were not understood.
		ps.state = peerStateFailed
		return PeerResult{Err: err}
	}

	// ErrEAPFailure stays the identity of "the authenticator refused us", which
	// is what the IKE engine and every test of that path read. The MS-CHAPv2
	// reason rides with it, because the EAP-Failure to come carries no field for
	// one (RFC 3748 Section 4.2: "Success and Failure packets MUST NOT contain
	// additional data").
	ps.pendingErr = fmt.Errorf("%w: %w", ErrEAPFailure, failure)

	// RFC 2759 Section 6 over the draft-kamath EAP encapsulation: the peer
	// answers the Failure packet with the OpCode alone, framed by the same
	// four-octet header the Success acknowledgement uses.
	// RFC 3748 Section 4.1: "The Identifier field of the Response MUST match
	// that of the currently outstanding Request."
	ack := []byte{mschapv2OpFailure, td[1], 0, 4}
	return PeerResult{
		Response: &Packet{
			Code:       CodeResponse,
			Identifier: identifier,
			Type:       TypeMSCHAPv2,
			TypeData:   ack,
		},
	}
}

// parseMSCHAPv2Failure reads the Message field of an MS-CHAPv2 Failure packet.
//
// RFC 2759 Section 6 gives the format as
// "E=eeeeeeeeee R=r C=cccccccccccccccccccccccccccccccc V=vvvvvvvvvv M=<msg>".
// The Message starts after the four-octet header and carries no length of its
// own: it runs to the end of the packet, and M= runs to the end of the Message.
//
//	 0        1        2        3        4                        len(td)
//	+--------+--------+--------+--------+-------------------------+
//	| OpCode | MS-ID  |    MS-Length    | E= R= C= V= M=<message> |
//	+--------+--------+--------+--------+-------------------------+
//
// Two fields are checked, and they are the two the RFC states an obligation
// about. E= carries the error code the caller logs. C= "MUST be exactly 32
// octets long and MUST be present", so a Message without one is named as the
// malformed packet it is rather than reported as an ordinary refusal. R= and V=
// are read past: R= offers a retry Ze does not take, and V= names a
// password-changing protocol Ze does not speak.
//
// Case is not part of the C= mandate, so a lowercase challenge is accepted here
// while sendFailure writes uppercase (eap_mschapv2.go).
func parseMSCHAPv2Failure(td []byte) (*mschapv2FailureError, error) {
	if len(td) <= 4 {
		return nil, fmt.Errorf("%w: the Failure packet carries no Message", errFailureChallenge)
	}
	message := string(td[4:])

	challenge, ok := mschapv2FailureField(message, "C=")
	if !ok {
		return nil, fmt.Errorf("%w: the Message carries no C= field: %q", errFailureChallenge, message)
	}
	if len(challenge) != mschapv2ChallengeDigits {
		return nil, fmt.Errorf("%w: the C= field is %d octets, want exactly %d", errFailureChallenge, len(challenge), mschapv2ChallengeDigits)
	}
	if _, err := hex.DecodeString(challenge); err != nil {
		return nil, fmt.Errorf("%w: the C= field is not hexadecimal: %w", errFailureChallenge, err)
	}

	digits, ok := mschapv2FailureField(message, "E=")
	if !ok {
		return nil, fmt.Errorf("eap-mschapv2: the Failure Message carries no E= error code: %q", message)
	}
	code, err := strconv.Atoi(digits)
	if err != nil {
		return nil, fmt.Errorf("eap-mschapv2: the E= error code %q is not a decimal number", digits)
	}

	// M= is the last field, and RFC 2759 Section 6 makes it "human-readable text
	// in the appropriate charset and language", so it runs to the end of the
	// Message rather than to the next space.
	text := ""
	if _, after, found := strings.Cut(message, "M="); found {
		text = after
	}

	return &mschapv2FailureError{code: code, message: text}, nil
}

// mschapv2FailureField returns the value of one space-delimited field of a
// Failure Message, and reports whether the field is present.
func mschapv2FailureField(message, prefix string) (string, bool) {
	for field := range strings.SplitSeq(message, " ") {
		if value, found := strings.CutPrefix(field, prefix); found {
			return value, true
		}
	}
	return "", false
}

// errFailureChallenge reports an MS-CHAPv2 Failure packet whose C= field is
// absent or is not 32 hexadecimal digits.
//
// RFC 2759 Section 6, on the C= field: "This field MUST be exactly 32 octets
// long and MUST be present." A Failure packet that breaks either half of that
// mandate is refused with this error rather than read as an ordinary refusal.
var errFailureChallenge = errors.New("eap-mschapv2: the Failure packet carries no conformant C= challenge")

// mschapv2FailureError is the authenticator's refusal, read as an error so the
// caller logs the code the authenticator sent rather than the bare fact that
// the exchange failed.
type mschapv2FailureError struct {
	code    int
	message string
}

func (e *mschapv2FailureError) Error() string {
	return "eap-mschapv2: the authenticator refused the credentials with error code " + strconv.Itoa(e.code) + ": " + e.message
}

// handleTLSRequest processes EAP-TLS requests from the authenticator.
// RFC 5216 Section 2.1.5: handles Start, fragmented data, and fragment ACKs.
// handleTLSRequest answers a Request of Type 13. handleRequest routes only a
// Request whose Type is the configured method here, so the Type is settled
// before this is called and the flags octet is the first thing left to read.
func (ps *PeerSession) handleTLSRequest(req *Packet) PeerResult {
	// If we're waiting for a fragment ACK, the server's response is an ACK. Send next fragment.
	if ps.waitFragAck {
		ps.waitFragAck = false
		return PeerResult{
			Response: &Packet{
				Code:       CodeResponse,
				Identifier: req.Identifier,
				Type:       TypeTLS,
				TypeData:   ps.nextFragment(),
			},
		}
	}

	td := req.TypeData
	if len(td) == 0 {
		return PeerResult{Err: fmt.Errorf("eap-tls: empty request")}
	}
	flags := td[0]

	// EAP-TLS Start: initialize the TLS client handshake.
	if flags&eapTLSFlagS != 0 {
		if err := ps.startTLSClient(); err != nil {
			return PeerResult{Err: err}
		}
		return ps.readAndSendTLS(req.Identifier)
	}

	// Reassemble inbound TLS data.
	if err := ps.reassemble(td); err != nil {
		return PeerResult{Err: err}
	}

	// If M flag set, more fragments coming. Send fragment ACK (empty EAP-TLS).
	if flags&eapTLSFlagM != 0 {
		return PeerResult{
			Response: &Packet{
				Code:       CodeResponse,
				Identifier: req.Identifier,
				Type:       TypeTLS,
				TypeData:   []byte{0},
			},
		}
	}

	// The authenticator cleared the M flag, so it has stopped sending. Refuse a
	// message shorter than the length it declared rather than passing the short
	// buffer to crypto/tls, which reports it as the opaque "local error: tls:
	// error decoding message" with no mention of the missing octets.
	if !ps.reassemblyComplete() {
		return PeerResult{Err: fmt.Errorf("eap-tls: authenticator ended a TLS message after %d of %d declared bytes", len(ps.inBuf), ps.inExpected)}
	}

	// All fragments received. Feed to TLS engine.
	//
	// A refusal here means the authenticator kept sending while this side's TLS
	// engine had stopped reading. The exchange cannot recover, so it ends with
	// that error rather than queueing more (ai/rules/evidence.md).
	if data := ps.drainReassembled(); len(data) > 0 {
		if err := ps.tlsTransport.feedPeerData(data); err != nil {
			ps.state = peerStateFailed
			return PeerResult{Err: err}
		}
	}

	result := ps.readAndSendTLS(req.Identifier)

	// Capture the MSK once the handshake has completed, so it is ready when the
	// authenticator sends EAP-Success.
	//
	// This is read AFTER readAndSendTLS, never before: the data just fed is what
	// completes the handshake, and readAndSendTLS waits for the engine to settle,
	// so the round that finishes the handshake is the round whose wait observes
	// it. Reading tlsDone before the wait sees the previous round's value, and
	// the MSK is then still zero when EAP-Success arrives.
	//
	// Completion does NOT end the EAP exchange here: with TLS 1.3 the peer
	// produces its final flight (client Certificate/CertificateVerify/Finished)
	// at the same instant the handshake completes, and readAndSendTLS above has
	// just sent that flight. The EAP layer only concludes on the EAP-Success the
	// authenticator sends after it has verified the flight (handled in Process,
	// CodeSuccess). Returning Done here would drop the unsent flight and stall
	// the authenticator forever.
	if ps.tlsDone.Load() {
		msk, emsk, err := ps.deriveTLSKeys()
		if err != nil {
			// REPLY FIRST, REPORT ON THE NEXT ROUND. readAndSendTLS has already
			// built the EAP-Response for this round, and RFC 5216 Section 2.1.3
			// makes the authenticator wait for exactly that packet before it may
			// send EAP-Failure. Returning the error here instead discards the
			// response (the engine drops PeerResult.Response whenever Err is set),
			// so the authenticator waits out its stale-handshake reaper rather than
			// terminating in the round it would otherwise terminate in.
			//
			// Reachable whenever the authenticator's fatal alert lands before this
			// side's handshake completes: a TLS 1.2 client-certificate rejection, or
			// a rejection at ClientHello in any version.
			if result.Err == nil && result.Response != nil {
				ps.pendingErr = err
				return result
			}
			ps.state = peerStateFailed
			return PeerResult{Err: err}
		}
		ps.msk = msk
		// The EMSK goes no further than this field. RFC 3748 Section 7.10 requires
		// a key-deriving method to export one and requires it to stay where it was
		// derived, and this assignment is both halves.
		ps.emsk = emsk

		// The method conversation has concluded successfully. Both ends have shown
		// the other a Finished the other verified, and readAndSendTLS above has
		// already sent the peer's half. RFC 3748 Section 4.2 lets an EAP-Success be
		// answered only from here (Process), and this is the assignment that puts a
		// real key behind the Done result it produces.
		ps.state = peerStateMethodDone
	}

	return result
}

func (ps *PeerSession) startTLSClient() error {
	if ps.tlsCfg == nil {
		return fmt.Errorf("eap-tls: no TLS config")
	}

	cert, err := tls.X509KeyPair(ps.tlsCfg.CertPEM, ps.tlsCfg.KeyPEM)
	if err != nil {
		return fmt.Errorf("eap-tls: load client cert: %w", err)
	}

	// RFC 5216 Section 5.3: "The EAP-TLS peer SHOULD support validating the
	// server certificate using RFC 3280 [RFC3280] compliant path validation."
	// The RFC recommends the support; Ze makes the validation mandatory, because
	// a peer that skips it authenticates nothing. The configured trust anchor is
	// the peer's only means of doing so, so a session with none is refused
	// rather than started unauthenticated.
	if len(ps.tlsCfg.CACertPEM) == 0 {
		return errNoPeerTrustAnchor
	}
	rootCAs := x509.NewCertPool()
	if !rootCAs.AppendCertsFromPEM(ps.tlsCfg.CACertPEM) {
		return fmt.Errorf("eap-tls: failed to parse peer CA certificate")
	}

	// Go's default hostname verification (tls.Config.ServerName without
	// InsecureSkipVerify) emits a cleartext SNI extension, dropped Common Name
	// fallback in Go 1.15 (violating RFC 5216 Section 5.2 / RFC 2818 Section 3.1
	// for SAN-less server certificates), and does not match rfc822Name SANs.
	// InsecureSkipVerify disables only Go's built-in check; the chain is always
	// verified against the trust anchor in verifyPeerCertificate (and
	// rebuildResumedChains), and RFC 2818 Section 3.1 server-identity matching
	// runs in verifyConnection on both full and resumed sessions.

	// Parse the revocation material HERE rather than at the handshake. A CRL the
	// operator pasted wrong is a configuration error, and it is reported when the
	// client is built, where the message can name the config, instead of as a
	// refused authenticator whose certificate is in fact valid.
	crls, err := parseCRLs(ps.tlsCfg.CRLPEM)
	if err != nil {
		return fmt.Errorf("eap-tls: %w", err)
	}
	// RFC 5216 Section 5.3: "Once a TLS session is established, EAP-TLS peer and
	// server implementations MUST validate that the identities represented in the
	// certificate are appropriate and authorized for use with EAP-TLS."
	if ps.tlsCfg.ServerIdentity == "" {
		return errNoPeerServerIdentity
	}
	expectedServer, err := ParseServerIdentity(ps.tlsCfg.ServerIdentity)
	if err != nil {
		return fmt.Errorf("eap-tls: server-identity %q: %w", ps.tlsCfg.ServerIdentity, err)
	}
	check := &serverChainCheck{
		roots:          rootCAs,
		crls:           crls,
		requireStatus:  ps.tlsCfg.CertificateStatusRequest,
		expectedServer: expectedServer,
	}
	ps.serverCheck = check

	ps.tlsCertificate = cert
	ps.tlsTransport = newEAPTLSTransport()
	ps.tlsConn = tls.Client(ps.tlsTransport, ps.tlsClientConfig(rootCAs, check))
	ps.tlsStarted.Store(true)

	go ps.runTLSClient()

	return nil
}

// answerCertificateRequest is the peer's GetClientCertificate: it returns the
// configured certificate whatever the certificate_request names.
//
// Ze implements no Section 2.1.4 privacy mode, so the "unless" never applies and
// the certificate is owed on every certificate_request. Whether the
// authenticator trusts its issuer is the authenticator's Section 5.3 decision,
// taken on the certificate it receives, and it is the authenticator that must
// see it to take it.
func (ps *PeerSession) answerCertificateRequest(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
	// RFC 5216 Section 2.1.1: "If the EAP server sent a certificate_request
	// message in the preceding EAP-Request packet, then unless the peer is
	// configured for privacy (see Section 2.1.4) the peer MUST send, in
	// addition, certificate and certificate_verify messages."
	return &ps.tlsCertificate, nil
}

// tlsClientConfig builds the peer role's tls.Config for one EAP-TLS exchange.
//
// It is the peer's counterpart to newTLSMethod (eap_tls.go), and the two are
// read against each other whenever a question is about what BOTH roles accept:
// the version range, the trust anchor, and the chain callbacks. Naming it makes
// each role's answer reachable on its own.
//
// The certificate is answered through GetClientCertificate and never through
// Certificates: crypto/tls picks from Certificates only one that matches the
// certificate_request, and with no match it sends an empty certificate_list.
func (ps *PeerSession) tlsClientConfig(rootCAs *x509.CertPool, check *serverChainCheck) *tls.Config {
	return &tls.Config{
		GetClientCertificate: ps.answerCertificateRequest,
		InsecureSkipVerify:   true, //nolint:gosec // chain is verified in verifyPeerCertificate/rebuildResumedChains and RFC 2818 Section 3.1 server identity in verifyConnection
		MinVersion:           tls.VersionTLS12,

		// RFC 9190 Section 1: "Therefore, implementations MUST limit the maximum
		// TLS version they use to 1.3, unless later versions are explicitly
		// enabled by the administrator." Ze offers the administrator no leaf that
		// raises this ceiling, so the exception has nothing to switch on. Naming
		// the ceiling here rather than leaving it to the crypto/tls default is
		// also what keeps a toolchain that adds a version from moving it
		// (docs/contributing/ze-go-style.md).
		MaxVersion: tls.VersionTLS13,

		RootCAs: rootCAs,
		// RFC 9190 Section 2.1.3: "It is up to the EAP-TLS peer to use
		// resumption". This cache IS that decision, and it belongs to ONE
		// peering: Conn.clientSessionCacheKey keys on ServerName and falls back
		// to the transport's remote address, EAP-TLS sets no ServerName, and
		// eapTLSTransport.RemoteAddr answers the constant "eap". A cache shared
		// across peerings would file every ticket under that one key and offer
		// one authenticator's ticket, with its cached chain, to another.
		//
		// Go skips VerifyPeerCertificate on a resumed session, so the chain
		// check that callback performs is rebuilt in verifyConnection above.
		ClientSessionCache:    peerSessionCache(ps.tlsCfg.Resumption),
		VerifyPeerCertificate: check.verifyPeerCertificate,
		VerifyConnection:      check.verifyConnection,
	}
}

// runTLSClient is the peer's TLS engine goroutine: it drives the handshake and
// then reads whatever the authenticator sends after it.
//
// It mirrors tlsMethod.runTLSServer on the authenticator side, and it lives
// LONGER than that one does. Close releases it: eapTLSTransport.Read answers
// io.EOF once the transport is closed, which ends the read below.
func (ps *PeerSession) runTLSClient() {
	// Keep the handshake error. Discarding it left every TLS failure (rejected
	// certificate, unsupported version, bad record) reported as the same
	// downstream symptom, "no MSK exists", which names the consequence and not
	// the cause.
	if err := ps.tlsConn.HandshakeContext(context.Background()); err != nil {
		ps.tlsErr.Store(&err)
		// Publish the outcome BEFORE the wakeup: handshakeFinished releases a
		// waiter in readAndSendTLS, and handleTLSRequest reads tlsDone straight
		// after that wait to decide whether to capture the MSK.
		ps.tlsDone.Store(true)
		ps.tlsTransport.handshakeFinished()
		return
	}
	ps.tlsDone.Store(true)

	// A COMPLETED handshake does NOT end this goroutine, and does not mark the
	// transport finished: it moves into the post-handshake read below, which
	// parks in eapTLSTransport.Read and sets readIdle there. readIdle settles
	// waitServerData exactly as finished does, and it is set on this goroutine
	// AFTER the tlsDone above, so a waiter that observes the settle still
	// observes the outcome.
	ps.consumePostHandshakeRecords()
	ps.tlsTransport.handshakeFinished()
}

// readAndSendTLS reads TLS engine output and sends it (possibly fragmented).
//
// It WAITS for the engine to settle. A snapshot taken before the engine writes
// its flight yields an empty slice. That empty slice reads as the bare fragment
// ACK below. RFC 5216 Section 2.1.5 permits that ACK only in answer to a message
// with the M flag. An authenticator refuses it, and the method fails before the
// ClientHello crosses.
//
// The wait is BOUNDED by eapTLSSettleBackstop, so it also returns empty for an
// engine that never answered. That case is reported, never sent.
func (ps *PeerSession) readAndSendTLS(identifier uint8) PeerResult {
	clientData := ps.tlsTransport.waitServerData()

	if len(clientData) == 0 {
		// An empty answer is owed in two states, and they are the same shape from
		// here: the engine is finished and has nothing left to send.
		//
		// RFC 5216 Section 2.1.3, on TLS 1.2: "If the EAP server authenticates
		// successfully, the peer MUST send an EAP-Response packet of
		// EAP-Type=EAP-TLS, and no data." The closing round reaches here with the
		// engine finished and its output drained, and the authenticator waits for
		// that packet before EAP-Success.
		//
		// RFC 9190 Section 2.5 step 4, on TLS 1.3: the authenticator's last
		// EAP-Request carries the protected success result indication, an
		// encrypted TLS record holding application data 0x00, and the peer
		// answers it with "an EAP-Response of EAP-Type=EAP-TLS and no data".
		// THAT IS THE SAME PACKET THIS BRANCH ALREADY BUILDS: handleTLSRequest
		// feeds the record to the transport, consumePostHandshakeRecords reads
		// the indication and the NewSessionTicket beside it and produces nothing
		// to send, and tlsDone is already set.
		//
		// The bare EAP-Response is owed EITHER WAY, so nothing is judged here.
		// RFC 5216 Section 2.1.3 makes the authenticator wait for this packet
		// before it may conclude, and an authenticator whose indication was
		// missing or malformed is still waiting for it. The verdict is taken one
		// round later, on the EAP-Success, by requireSuccessIndication
		// (peer_indication.go): refusing here would leave that wait unsatisfied,
		// which is the same reply-first discipline pendingErr exists for.
		//
		// A handshake that is still running means the engine settled and wrote
		// nothing. The bounded wait's backstop fired on a wedged client, or the
		// transport closed under it. The flags octet would then answer a Start, or
		// a data message, with a fragment ACK. That is the form that fails the
		// method, so the stall is reported by name. An empty buffer alone cannot
		// tell "finished with nothing left" from "never produced anything"
		// (ai/rules/evidence.md).
		if !ps.tlsDone.Load() {
			ps.state = peerStateFailed
			return PeerResult{Err: errTLSClientStalled}
		}
		result := PeerResult{
			Response: &Packet{
				Code:       CodeResponse,
				Identifier: identifier,
				Type:       TypeTLS,
				TypeData:   []byte{0},
			},
		}
		if seen := ps.indication.Load(); seen != nil {
			result.Indication = *seen
		}
		return result
	}

	ps.startSending(clientData)
	return PeerResult{
		Response: &Packet{
			Code:       CodeResponse,
			Identifier: identifier,
			Type:       TypeTLS,
			TypeData:   ps.nextFragment(),
		},
	}
}

// Resumed reports whether this exchange resumed a ticket a previous EAP-TLS
// exchange with the same authenticator issued (RFC 9190 Section 2.1.3).
//
// It is meaningful once PeerResult.Done reports true. A peer running a method
// with no session to resume answers false, which is that method's true answer
// and not a missing one.
func (ps *PeerSession) Resumed() bool {
	if ps == nil || ps.tlsConn == nil {
		return false
	}
	return ps.tlsConn.ConnectionState().DidResume
}

// ServerID returns the primary verified certificate identity of the
// authenticated EAP-TLS server (RFC 5216 Section 5.2), or empty when the
// session has none.
//
// Safe for concurrent use.
func (ps *PeerSession) ServerID() string {
	if ps == nil {
		return ""
	}
	if ps.serverCheck == nil {
		return ""
	}
	return ps.serverCheck.primaryServerID()
}

// ServerIDs returns all verified certificate identities of the authenticated
// EAP-TLS server in certificate wire order (RFC 5216 Section 5.2), or nil when
// the session has none.
//
// Safe for concurrent use.
func (ps *PeerSession) ServerIDs() []string {
	if ps == nil {
		return nil
	}
	if ps.serverCheck == nil {
		return nil
	}
	return ps.serverCheck.verifiedServerIDs()
}

// deriveTLSKeys derives the peer's EAP-TLS MSK and EMSK from the completed TLS
// connection.
//
// tlsDone is also set when the TLS handshake FAILED (e.g. the authenticator's
// certificate was rejected), and ExportKeyingMaterial panics on a connection
// whose handshake did not complete, so exportEAPTLSKeys guards on it and reports
// an error rather than returning a zero MSK that reads as a real key.
func (ps *PeerSession) deriveTLSKeys() (msk, emsk [64]byte, err error) {
	if ps.tlsConn == nil {
		return msk, emsk, errors.New("eap-tls: no TLS connection to derive the key material from")
	}
	// Report the handshake's own error when it has one. It names the cause; the
	// missing key material is only the consequence.
	if tlsErr := ps.tlsErr.Load(); tlsErr != nil {
		return msk, emsk, fmt.Errorf("eap-tls: TLS handshake failed: %w", *tlsErr)
	}
	return exportEAPTLSKeys(ps.tlsConn.ConnectionState())
}
