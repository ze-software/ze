// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- IKE SA state
// RFC: standards/rfc/short/rfc7296.md -- IKE SA SPIs and state (Section 2.6)
package engine

import (
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net"
	"net/netip"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/ike/crypto"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/transport"
	"github.com/ze-software/ze/internal/component/ike/wire"
	"github.com/ze-software/ze/internal/core/eap"
)

// SAState represents the FSM state of an IKE SA.
type SAState uint8

const (
	StateIdle           SAState = iota
	StateSAInitSent             // initiator sent IKE_SA_INIT, awaiting response
	StateSAInitReceived         // responder received IKE_SA_INIT, sent response
	StateAuthSent               // initiator sent IKE_AUTH, awaiting response
	StateAuthReceived           // responder answered a non-final IKE_AUTH, awaits the next RFC 4739 round
	StateEAPInProgress          // initiator EAP exchange in IKE_AUTH (RFC 7296 Section 2.16)
	StateEstablished            // IKE SA fully established
	StateDead                   // SA is being torn down
)

func (s SAState) String() string {
	switch s {
	case StateIdle:
		return "idle"
	case StateSAInitSent:
		return "sa-init-sent"
	case StateSAInitReceived:
		return "sa-init-responded"
	case StateAuthSent:
		return "auth-sent"
	case StateAuthReceived:
		return "auth-responded"
	case StateEAPInProgress:
		return "eap-in-progress"
	case StateEstablished:
		return "established"
	case StateDead:
		return "dead"
	default:
		panic("BUG: unknown IKE SA state")
	}
}

// SA holds the state for a single IKE Security Association.
type SA struct {
	PeerName string
	PeerCfg  ipsec.SiteToSitePeer
	IKEGroup ipsec.IKEGroup
	ESPGroup ipsec.ESPGroup

	// childRekeyRefusal and ikeRekeyRefusal record what the peer refused for the rekey
	// of this SA's Child SA and of this SA itself (rekeyRefusalRecord, rekey.go). Owned
	// by the maintainSA loop. A successful rekey clears its record; a rekeyed IKE SA
	// starts with an empty one.
	childRekeyRefusal rekeyRefusalRecord
	ikeRekeyRefusal   rekeyRefusalRecord

	InitiatorSPI [8]byte
	ResponderSPI [8]byte
	IsInitiator  bool
	State        SAState
	// peerDeletedIKE records that the peer deleted this IKE SA (handleDeletePayload,
	// delete.go), so it is closed at both ends. It guards sayGoodbye: StateDead alone
	// cannot, because a rebind or a MOBIKE failure also sets StateDead on an SA the
	// peer still holds, and those exits owe the peer a Delete. Owned by the maintainSA
	// loop.
	peerDeletedIKE bool

	// IKE_SA_INIT exchange data
	LocalNonce  []byte
	RemoteNonce []byte
	LocalDH     *crypto.DHExchange
	RemoteDHPub []byte

	// Negotiated proposal
	Proposal crypto.IKEProposal

	// Key material
	SKKeys *crypto.SKKeys

	// IKE_SA_INIT message bytes for AUTH computation
	// RFC 7296 Section 2.15: signed octets include the first IKE_SA_INIT message
	InitiatorSAInitMsg []byte
	ResponderSAInitMsg []byte

	// Message ID counters
	// RFC 7296 Section 2.2: separate counters for initiator and responder
	NextMsgID     uint32
	ExpectedMsgID uint32

	// msgIDExhausted records that one of the two counters reached the 32-bit ceiling.
	// RFC 7296 Section 2.2 calls the Message ID replay protection. It requires the SA
	// to be closed or rekeyed rather than wrapped. The counter therefore freezes and
	// this flag is raised instead. reserveRequestWindow then refuses every later
	// request, and the maintainSA ticker closes the SA. The methods live in msgid.go,
	// and only the maintainSA owner loop touches the flag.
	msgIDExhausted bool

	// PeerWindowSize is the number of outstanding requests the peer promised to keep,
	// read from its SET_WINDOW_SIZE notify during IKE_AUTH (RFC 7296 Section 2.3).
	// Zero means the peer sent none, which the same section reads as a window of one.
	//
	// It bounds what Ze MAY SEND. It never widens what Ze ACCEPTS: the accept width is
	// set by the SET_WINDOW_SIZE that Ze itself sends, and Ze sends none. Wiring this
	// field into classifyInbound would make every id in the range a replay candidate
	// against the counter Section 2.2 calls replay protection.
	PeerWindowSize uint32

	// Established-SA request/response window (RFC 7296 Section 2.3, size 1).
	// Cached so a retransmitted peer request is answered without reprocessing.
	// Accessed only by the maintainSA owner loop after establishment.
	lastResponse    []byte
	lastResponseID  uint32
	lastResponseSet bool
	// A repeated rejection retains its wire bytes; a different source tuple
	// can require a transient MOBIKE error instead of the cached success.
	lastResponseMobikeError uint16

	// cachedReplayLimiter bounds how often this SA replays lastResponse to an address
	// it observed rather than to the configured peer.
	// RFC 7296 Section 2.4 MUST, requirement RFC7296-2.4-12: "Implementations MUST
	// limit the rate at which they take actions based on unprotected messages". That
	// is the obligation, not Section 2.21.4, which only says a node "needs to" limit
	// the rate and is not RFC 2119 language there.
	//
	// The cached response is the largest thing an unauthenticated datagram can draw
	// out of Ze (notify_error.go).
	cachedReplayLimiter *outboundNotifyLimiter

	// invalidMsgIDLimiter bounds how many INVALID_MESSAGE_ID notifications this SA
	// raises. RFC 7296 Section 2.3 MUST: "notifications of this type MUST be rate
	// limited". The emitter lives in notify_invalid_msgid.go.
	invalidMsgIDLimiter *outboundNotifyLimiter

	// suspiciousNotifyLimiter bounds how many INVALID_IKE_SPI notifications this SA
	// raises over itself for a suspicious message from the peer's address. RFC 7296
	// Section 2.21.4: "A node needs to limit the rate at which it will send messages in
	// response to unprotected messages." The emitter lives in notify_suspicious.go.
	suspiciousNotifyLimiter *outboundNotifyLimiter

	// The one self-initiated request this SA awaits an answer for. RFC 7296
	// Section 2.3 calls it the window for requests we send. Its size is one,
	// because Ze never sends a SET_WINDOW_SIZE notify and never reads one. Every
	// path that raises a request reserves this window before it reads NextMsgID,
	// and classifyInbound frees it when the answer arrives. The window methods
	// live in msgid.go, and only the maintainSA owner loop touches them.
	requestOutstanding bool
	requestMsgID       uint32
	requestSentAt      time.Time
	// endpointMovedSinceRequest says that a message of the peer moved peerEndpoint after
	// the request above was sent. The answer to that request can have left the peer before
	// that message did, so it moves the endpoint no more (followPeer, inbound.go).
	endpointMovedSinceRequest bool

	// requestMsg is the datagram of the request holding the window above, kept so the
	// owner loop can repeat it under its OWN Message ID (RFC 7296 Section 2.1).
	//
	// A request that spends a Message ID and keeps no copy of itself cannot be repeated.
	// If that datagram is lost, NextMsgID has moved and the peer still expects the id it
	// never saw. Every later request then falls outside the peer's window of one, and the
	// SA stalls until the liveness budget tears it down.
	//
	// The rekey and the DPD probe keep their own copies (pendingRekey.sentMsg,
	// dpdState.probeMsg) and never arm this slot. It serves the requests that have no
	// machine of their own: the INVALID_MESSAGE_ID notify, and every Delete.
	//
	// requestAttempts counts the repeats already made and requestLastSent is when the
	// last one went out. Together they drive the same backoff every other retransmit
	// in this package uses.
	requestMsg      []byte
	requestAttempts int
	requestLastSent time.Time

	// Retransmission
	LastSentMsg     []byte
	RetransmitTime  time.Time
	RetransmitCount int

	// Cookie is the COOKIE notification data a responder challenged this initiation
	// with, echoed as the FIRST payload of the next IKE_SA_INIT request.
	//
	// RFC 7296 Section 2.6 MUST: "If the IKE_SA_INIT response includes the COOKIE
	// notification, the initiator MUST then retry the IKE_SA_INIT request, and include
	// the COOKIE notification containing the received data as the first payload, and
	// all other payloads unchanged." Nil means the request carries no cookie, which is
	// what every first attempt does.
	//
	// It survives a later INVALID_KE_PAYLOAD retry, because Section 2.6.1's shorter
	// exchange carries the retained cookie beside a corrected KE payload.
	Cookie []byte

	// SAInitRetries counts the IKE_SA_INIT retries of this cycle, across BOTH causes.
	//
	// One shared counter, never one per cause. RFC 7296 Section 2.6.1 describes a
	// responder that folds KEi into its cookie calculation and therefore answers a
	// corrected retry with a NEW cookie; a per-cause counter would let that alternate
	// COOKIE / INVALID_KE_PAYLOAD without bound. The exchange must converge or give up,
	// never oscillate.
	SAInitRetries int

	// Lifecycle
	CreatedAt     time.Time
	EstablishedAt time.Time

	// hardExpiry is the instant this IKE SA's negotiated lifetime ends, held as unix
	// nanoseconds. Zero means no lifetime was configured, so the SA never expires.
	//
	// RFC 7296 Section 2.8: "When the lifetime of a Security Association expires, the
	// Security Association MUST NOT be used." The owner loop notices expiry once a
	// second and tears the SA down, but a send can be reached between two ticks, so
	// the deadline has to be readable from the send path itself rather than only from
	// the loop's stack.
	//
	// It is reached through atomic.LoadInt64 and atomic.StoreInt64, and is not declared
	// as an atomic.Int64. A test builds a twin SA of the opposite role from a copy of
	// this struct. atomic.Int64 carries noCopy, so go vet rejects that copy. A plain
	// int64 gives the same atomicity and permits the copy. The twin then inherits the
	// deadline by value, which is correct.
	hardExpiry int64 //nolint:modernize // atomic.Int64 carries noCopy, and the twin-SA test copies this struct.

	// RemoteHashAlgos holds the hash algorithms the peer announced in its
	// SIGNATURE_HASH_ALGORITHMS notify (RFC 7427 Section 4). It is nil until that
	// notify arrives, and parseHashAlgoNotify never answers nil, so nil means "no
	// notify received" and an empty list means "a notify that listed nothing".
	// computeX509Auth relies on that difference: nil selects the legacy signature
	// methods, anything else the Digital Signature method.
	RemoteHashAlgos []uint16

	// NAT Traversal state (RFC 7296 Section 2.23).
	//
	// NATDetected answers "is there a NAT on the path", and it is what selects UDP
	// encapsulation for the Child SA and starts the keepalive. It says nothing about
	// WHICH side the NAT translates, and the two fields below answer that.
	//
	// BehindNAT is true when THIS node's address was translated: the peer's
	// NAT_DETECTION_DESTINATION_IP hash did not match the address this node runs on.
	// PeerBehindNAT is true when the PEER's address was translated: the peer's
	// NAT_DETECTION_SOURCE_IP hash did not match the address this node sees it at.
	//
	// Both can be true at once, which is the two-NAT scenario RFC 7296 Section 2.23.1
	// draws. Neither is derivable from NATDetected, which is set by both branches, and
	// the Section 2.23.1 substitution is written in terms of the two separately: the TSi
	// address is replaced when the client is behind a NAT, and the TSr address when the
	// server is (ts_nat_substitute.go).
	NATDetected   bool
	BehindNAT     bool
	PeerBehindNAT bool

	// MOBIKE state is owned by the established-SA loop after IKE_AUTH.
	// replyLocal, replyRemote and replyNATT exist only while one request is handled.
	mobike      mobikeState
	replyLocal  *net.UDPAddr
	replyRemote *net.UDPAddr
	replyNATT   bool

	// peerEndpoint is the authenticated destination for self-initiated messages.
	// MOBIKE changes it only through an explicit address update. Replies use the
	// request's observed tuple without adopting that tuple for future requests.
	//
	// RFC 7296 Section 2.11 MUST: an implementation
	// "MUST respond to the address and port from which the request was received".
	// RFC 7296 Section 2.23 repeats it, and adds that the port matters because a NAT
	// translates it.
	//
	// adoptAuthenticatedEndpoint writes it after authentication outside MOBIKE;
	// setMobikePath writes it for MOBIKE. Nil means no authenticated endpoint has
	// been adopted, and remoteUDPAddr uses the configured remote.
	//
	// Owner-loop state after establishment, like lastResponse, so it needs no lock.
	peerEndpoint *net.UDPAddr

	// cycleRemote and cycleLocal are the addresses the connect cycle that built this SA
	// measured: the remote-address leaf resolved (it may be a DNS name), and the local
	// address the session sends from (the peer's literal, the interface address the
	// apply filled in, or the route-chosen source). They are written once, before the
	// SA is inserted into the table, and never after, so every goroutine reads them
	// without a lock. Nil means the cycle measured nothing and the readers fall back
	// to the configured literal (cycleRemoteAddress, cycleLocalAddress, cycle_addr.go).
	cycleRemote net.IP
	cycleLocal  net.IP

	// mobikeUp is 1 once MOBIKE was negotiated on this SA (acceptMobikeOffer). It is
	// the copy of sa.mobike.enabled the address worker reads from its own goroutine
	// (restartVanishedRouteSources, dynamic_wan.go; mobileSessionsOn, apply.go), through
	// atomic.LoadInt32 for the reason hardExpiry gives: the twin-SA test copies this
	// struct. acceptMobikeOffer stores it after the float to port 4500, so a reader that
	// loads 1 knows the SA sends from the NAT-T socket; inheritSendPath carries it to a
	// rekeyed IKE SA.
	mobikeUp int32

	// unauthenticatedDrops counts the messages for this SA that openProtected dropped
	// because nothing in them proved they came from the peer (dropUnauthenticated). The
	// ipsec-unauthenticated-input doctor check reads it from another goroutine, so it is
	// reached only through countUnauthenticatedDrop and unauthenticatedDropCount, as a
	// plain integer for the reason hardExpiry gives. It lives on the SA, not per peer,
	// so a handshake that establishes or a cycle that builds a new SA clears the warning
	// with no reset (doctor_unauthenticated_input.go).
	unauthenticatedDrops uint64 //nolint:modernize // atomic.Uint64 carries noCopy, and the twin-SA test copies this struct.

	// peerMalformedMessages counts the messages on this SA whose integrity check verified
	// and whose payloads do not parse, and which were dropped while the SA was kept
	// (countPeerMalformedMessage): the three kinds handleOwnedInbound drops on an
	// established SA without an answer, and the IKE_AUTH response of the RFC 4739 second
	// exchange whose padding is wrong, which handleAuthResponse drops on the handshake
	// SA. Only the peer holds the keys, so each
	// one is the peer's own. The ipsec-peer-malformed-message doctor check reads it from
	// another goroutine, under the same rule as unauthenticatedDrops.
	peerMalformedMessages uint64 //nolint:modernize // atomic.Uint64 carries noCopy, and the twin-SA test copies this struct.

	// localPort names the UDP port this SA sends FROM.
	//
	// RFC 7296 Section 2.23 MUST: an endpoint
	// "that discovers a NAT between it and its correspondent (as described below) MUST send all subsequent traffic from port 4500".
	//
	// Zero means the float decision has not been taken, and it reads as the IKE port.
	// A zero that read as 4500 would be the zero-value trap, so the single read site
	// in sendPath compares against transport.NATTPort rather than against zero.
	//
	// It answers a different question from NATDetected, which selects UDP
	// encapsulation for the Child SA and starts the keepalive. Merging the two is a
	// defect, recorded by spec-fixit-ike-responder-natt-port-float.
	//
	// The implication runs ONE way, and it holds at every writer of NATDetected.
	// detectResponderNAT (responder.go) and the two fsm.go branches set it and call
	// floatToNATTPort in the same branch. The two rekey sites (rekey.go) copy it from
	// the SA they replace and call inheritSendPath, which carries localPort across.
	//
	// The reverse is false, which is what makes reading one for the other a defect.
	// adoptAuthenticatedEndpoint floats on arrivedOnNATT alone, so a peer that moved
	// to 4500 with no NAT present floats this port and never sets NATDetected.
	// Reading NATDetected where the port is meant then sends that peer a datagram it
	// reads as ESP and drops.
	localPort uint16

	// ikeSocket and nattSocket are the two sockets this SA can send from. The session
	// binds both when it creates the SA.
	//
	// A nil nattSocket with a floated localPort sends nothing. A floated peer reads a
	// message from port 500 with no non-ESP marker as ESP, and drops it with no log.
	ikeSocket  *transport.UDPTransport
	nattSocket *transport.UDPTransport

	// EAP state (RFC 7296 Section 2.16).
	// EAPSession holds *eap.Session on the responder (the authenticator) and
	// *eap.PeerSession on the initiator (the peer). closeEAPSession recovers
	// whichever shape is present. Typed any so neither role's concrete type
	// appears in the SA declaration.
	EAPSession any
	EAPMSK     [64]byte

	// Resumption is the peering's EAP-TLS session-resumption state, shared by
	// every SA this peer ever has. It carries the session-ticket keys the
	// authenticator role issues under (RFC 9190 Section 2.1.2) and the ticket
	// cache the peer role redeems from, so a ticket minted for one SA is
	// redeemable on the next. An SA whose peer runs no EAP-TLS carries nil, and
	// so does one an IKE-SA rekey created before the config named a store.
	Resumption *eap.Resumption

	// innerSelectors is the engine's cross-peer inner-selector registry
	// (SATable.innerSelectors, inner_selectors.go). The narrowing filter reads it and
	// every Child SA this SA builds carries it. The peer session sets it on every SA it
	// creates and an IKE-SA rekey copies it; only an SA a test built by hand holds nil,
	// and its Child SAs are then not compared with any other peer's.
	innerSelectors *innerSelectorRegistry

	// certRecheck is the post-authentication revocation check of the EAP-TLS
	// authentication this SA rests on (RFC 9190 Section 5.4,
	// postauth_revocation.go). runEstablished starts it once the Child SA is
	// installed, and owns its stop; the owner loop selects on its verdict. It is
	// nil for an SA with nothing to check: a responder-role SA, or an EAP method
	// that presents no certificate.
	//
	// An IKE SA rekey carries it over, because CREATE_CHILD_SA re-authenticates
	// nothing (RFC 7296 Section 2.18). The rekeyed SA rests on the certificate the
	// old one authenticated with, so a verdict about that certificate is still its
	// verdict, and a rekey landing before the responder answers MUST NOT be a way
	// to keep a revoked certificate's tunnel up.
	certRecheck *serverCertRecheck

	// InitialContact records that the peer's first IKE_AUTH carried an INITIAL_CONTACT
	// notify (RFC 7296 Section 2.4): it asserts this is the only IKE SA to the peer
	// identity, authorizing us to delete any stale SA to it without waiting for a
	// timeout. Set on the responder in handleAuthRequest.
	InitialContact bool

	// Remote peer identity from IKE_AUTH response IDr payload.
	RemoteIDPayload *wire.PayloadID

	// Remote peer certificate from the FIRST IKE_AUTH CERT payload (DER-encoded X.509).
	// RFC 7296 Section 3.6 states the rule.
	// "If multiple certificates are sent, the first certificate MUST contain the public
	// key associated with the private key used to sign the AUTH payload."
	// The first payload is the peer certificate, and no later one is.
	RemoteCertRaw []byte

	// Every CERT payload after the first, in wire order (DER-encoded X.509). RFC 7296
	// Section 3.6 makes them the path from the peer certificate toward a trust anchor, so
	// getRemoteCert offers them to x509 as intermediates. A two-level authority cannot
	// chain without them: ca-certificate holds one anchor, not a path.
	RemoteCertChainRaw [][]byte

	// ChildProposalNum is the Proposal Num the peer put on the ESP proposal we
	// accepted from its SAi2. RFC 7296 Section 3.3.1 makes the response carry that
	// number, so the peer can tell which of its own proposals we took. Set by
	// selectResponderESP on the first IKE_AUTH, and read again on the final EAP
	// IKE_AUTH, which carries no SAi2 of its own. Zero means no selection ran.
	ChildProposalNum uint8

	// childNoneOffered says which Transform Types the same ESP proposal offered as
	// NONE, so the response can carry them (RFC 7296 Section 2.7, espAnswerWire). Set
	// and read with ChildProposalNum, the final EAP IKE_AUTH included.
	childNoneOffered espNoneOffer

	// ChildESN is the negotiated Extended Sequence Numbers choice for the IKE_AUTH
	// piggybacked Child SA (RFC 7296 Section 3.3.2, RFC 4303 Section 3.3.3). Set by
	// handleAuthResponse on the initiator (from SAr2) and by selectResponderESP on the
	// responder (from SAi2, surviving across EAP rounds for buildAuthResponse).
	ChildESN bool

	// Negotiated Child SA parameters from IKE_AUTH piggybacked exchange.
	ChildInboundSPI uint32 // our ESP SPI, sent in SAi2 as initiator and in SAr2 as responder
	// ChildOutboundSPI is the peer's ESP SPI, which ze sends ESP on: the SPI of SAr2 as
	// initiator, and of the SAi2 proposal ze accepted as responder (selectResponderESP).
	ChildOutboundSPI uint32
	// IKEAuthChildless is true when an authenticated IKE_AUTH response carried no SAr2,
	// so the IKE SA established with no Child SA (RFC 7296 Section 2.21.2).
	// handleAuthResponse (fsm.go) sets it and runEstablished (established.go) reads it
	// in place of building the first Child SA.
	IKEAuthChildless bool
	// eapChildRefusal is why the Child SA offered on an EAP responder's first IKE_AUTH
	// cannot be built. The initiator has not authenticated at that point, so the final
	// IKE_AUTH answers it (selectAuthChildSA, responder.go). Nil when nothing refused.
	eapChildRefusal error
	// cpRequest is the CFG_REQUEST decided from the peer's IKE_AUTH (decideCPRequest,
	// cp.go), nil when the peer sent none Ze serves. eapTSi and eapTSr keep a pool-bound
	// EAP peer's proposed selectors from the first IKE_AUTH, so the final IKE_AUTH narrows
	// them with the lease it grants.
	cpRequest      *cpRequest
	eapTSi, eapTSr *wire.PayloadTS
	// localRound and remoteRound are the RFC 4739 authentication round each direction
	// is in. localAuth and remoteAuth (multiple_auth.go) read them to pick the round's
	// credential, and only beginLocalSecondRound and beginRemoteSecondRound move them
	// past the first round.
	localRound, remoteRound authRound
	// peerMultipleAuth records that the peer announced MULTIPLE_AUTH_SUPPORTED. An
	// initiator SA learns it from the IKE_SA_INIT response (handleSAInitResponse,
	// fsm.go), a responder SA from the first IKE_AUTH request (handleAuthRequest,
	// responder.go). False means the notification did not arrive, which is the RFC's
	// own "this peer does not support the extension".
	peerMultipleAuth bool
	// secondAuthExchange records that the IKE_AUTH phase went past its first exchange
	// into the RFC 4739 second one (beginSecondAuthExchange, multiple_auth.go).
	// peerRoundOwed records that the peer announced ANOTHER_AUTH_FOLLOWS and that the
	// round it announced has not verified yet.
	secondAuthExchange bool
	peerRoundOwed      bool
	// heldSAi2, heldTSi and heldTSr keep the Child SA offer of a responder's first
	// IKE_AUTH request while RFC 4739 rounds follow. Only the final response answers
	// it (handleResponderAuthRound, multiple_auth.go). Nil when nothing was offered.
	heldSAi2         *wire.PayloadSA
	heldTSi, heldTSr *wire.PayloadTS
	// virtualIP is the lease set this IKE SA holds (assignVirtualIP), nil when it holds
	// none. Released once by forgetKeys, moved to a rekeyed successor by moveVirtualIP,
	// both on the owner goroutine, while `show vpn ipsec` ((*SA).VirtualIPs) reads it
	// from another goroutine. It is guarded by virtualIPMu (cp.go) and read only through
	// leaseGrant. The guard is a package mutex rather than a field, for the reason
	// hardExpiry above gives: a sync.Mutex or an atomic.Pointer carries noCopy, and the
	// twin-SA tests copy this struct. A grant is immutable once stored.
	virtualIP     *virtualIPGrant
	NegotiatedTSi *net.IPNet // narrowed initiator TS from AUTH response
	NegotiatedTSr *net.IPNet // narrowed responder TS from AUTH response

	// NegotiatedPairs is the full narrowed selector set, in TSi/TSr orientation.
	//
	// NegotiatedTSi/TSr above carry only the FIRST pair's prefixes, because the Child SA
	// and the dataplane policy have historically been single-selector. This slice keeps
	// the whole answer, including the port and protocol of each selector, so the payload
	// Ze puts on the wire and the policy Ze programs come from ONE source. RFC 7296
	// Section 2.9 permits several selectors, so a single prefix pair cannot represent
	// every conformant answer.
	//
	// The orientation is the LAST exchange's, not the IKE SA's. Every responder narrowing
	// overwrites this field (narrowChildSelectorsIn, ts_narrow.go). RFC 7296 Section 2.9
	// makes TSi the selector of whoever STARTED the exchange, and Section 1.3.2 lets
	// either end start a CREATE_CHILD_SA. A rekey the peer starts therefore leaves the
	// peer's side as TSi here, on a tunnel this node initiated.
	//
	// INVARIANT: the one reader that needs the IKE_AUTH orientation runs before any rekey
	// can write here. createFirstChildSA (child.go) copies this set onto the Child SA and
	// records its orientation beside it as SelectorsLocalIsTSi, taken from sa.IsInitiator.
	// Its two production callers both answer IKE_AUTH. initiatorFirstChildSA runs once,
	// from runEstablished, before maintainSA services any exchange, and buildAuthResponse
	// (responder.go) builds the IKE_AUTH response itself.
	//
	// A third caller placed after establishment would read an orientation that had since
	// moved, and would install a port-swapped policy. Such a caller MUST read
	// ChildSA.SelectorsLocalIsTSi instead. That flag travels with the selectors it
	// describes, and no rekey moves it.
	NegotiatedPairs []tsPair

	// ProposedChildPairs is the selector set Ze put in its OWN TSi/TSr.
	//
	// proposeChildTSPayloads (rekey.go) records it. That function is the single producer of
	// an initiator's Child SA proposal.
	//
	// RFC 7296 Section 2.9 lets a responder NARROW the proposal, and never widen it. This is
	// therefore the ceiling for the answer (recordInitiatorSelectorsIn, ts_narrow.go).
	// Without it the initiator installed whatever selectors came back. A hostile or buggy
	// responder then chose the traffic Ze forwards into the tunnel.
	//
	// An EMPTY slice means Ze proposed the wildcard. That is what a peer with no configured
	// traffic-selector list does. Everything is then within the proposal, and the configured
	// policy is the only constraint left. It is itself empty in that case.
	ProposedChildPairs []tsPair

	// OriginalTSiAddr and OriginalTSrAddr hold the traffic-selector addresses exactly as
	// they arrived on the wire, before the RFC 7296 Section 2.23.1 substitution replaced
	// them. Nil means no transport-mode selector set has been read yet.
	//
	// RFC 7296 Section 2.23.1, responder rules: "Store the original Traffic Selector IP
	// addresses as received source and destination address, in case undo address
	// substitution is needed, to use as the 'real source and destination address'
	// specified by [UDPENCAPS], and for TCP/UDP checksum fixup." The client rules carry
	// the same obligation as "Store the original Traffic Selectors as the received source
	// and destination address."
	//
	// They are stored BEFORE the substitution runs, on both roles, which is the ordering
	// the section states: "It needs to first store the old Traffic Selector IP addresses
	// to be used later for the incremental checksum fixup."
	//
	// The pair is in TSi/TSr order, which is the orientation of the exchange that read
	// them, exactly as NegotiatedPairs is.
	OriginalTSiAddr net.IP
	OriginalTSrAddr net.IP

	// UseTransportMode is the IKE_AUTH exchange's negotiated Child SA mode, and the input
	// to the first Child SA only (createFirstChildSA). It is NOT the mode of an installed
	// Child SA, which is ChildSA.Mode: an IKE SA rekey builds its successor without this
	// field (RFC 7296 Section 2.8), and every CREATE_CHILD_SA computes its own mode, so no
	// exchange but IKE_AUTH writes or reads it.
	//
	// RFC 7296 Section 1.3.1: transport mode is negotiated with the USE_TRANSPORT_MODE
	// notification, and "Except when using this option to negotiate transport mode, all
	// Child SAs will use tunnel mode." The field is false until the notification is both
	// sent and echoed, so an unanswered request leaves tunnel mode, which is the RFC's
	// own outcome for a declined request.
	UseTransportMode bool
}

// GenerateSPI generates a random 8-byte SPI value using crypto/rand.
// RFC 7296 Section 2.6: SPI values MUST NOT be zero.
func GenerateSPI() ([8]byte, error) {
	var spi [8]byte
	for {
		if _, err := rand.Read(spi[:]); err != nil {
			return spi, err
		}
		if spi != [8]byte{} {
			return spi, nil
		}
	}
}

// GenerateNonce generates a random nonce of the given length.
// RFC 7296 Section 2.10: nonces MUST be at least 16 bytes and no more than 256 bytes.
func GenerateNonce(length int) ([]byte, error) {
	nonce := make([]byte, length)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return nonce, nil
}

// sPIPairKey returns a string key for the SPI pair, used as a map key.
func sPIPairKey(initiator, responder [8]byte) string {
	return hex.EncodeToString(initiator[:]) + ":" + hex.EncodeToString(responder[:])
}

// SPIHex returns the hex string of an SPI.
func SPIHex(spi [8]byte) string {
	return hex.EncodeToString(spi[:])
}

// setHardExpiry records the instant this IKE SA's lifetime ends. A zero instant
// clears the deadline, which is what an unconfigured lifetime means.
func (sa *SA) setHardExpiry(at time.Time) {
	if at.IsZero() {
		atomic.StoreInt64(&sa.hardExpiry, 0)
		return
	}
	atomic.StoreInt64(&sa.hardExpiry, at.UnixNano())
}

// countUnauthenticatedDrop records one message openProtected dropped for this SA.
// Safe for concurrent use with unauthenticatedDropCount.
func (sa *SA) countUnauthenticatedDrop() {
	atomic.AddUint64(&sa.unauthenticatedDrops, 1)
}

// unauthenticatedDropCount answers how many messages openProtected dropped for this SA.
// Safe for concurrent use with countUnauthenticatedDrop.
func (sa *SA) unauthenticatedDropCount() uint64 {
	return atomic.LoadUint64(&sa.unauthenticatedDrops)
}

// countPeerMalformedMessage records one authenticated message from the peer whose
// payloads do not parse. Safe for concurrent use with peerMalformedMessageCount.
func (sa *SA) countPeerMalformedMessage() {
	atomic.AddUint64(&sa.peerMalformedMessages, 1)
}

// peerMalformedMessageCount answers how many authenticated messages from the peer did
// not parse on this SA. Safe for concurrent use with countPeerMalformedMessage.
func (sa *SA) peerMalformedMessageCount() uint64 {
	return atomic.LoadUint64(&sa.peerMalformedMessages)
}

// lifetimeExpired reports whether this IKE SA's negotiated lifetime has run out.
// RFC 7296 Section 2.8 forbids using the SA once it has.
//
// An SA with no configured lifetime never expires, so a zero deadline reports
// false rather than "expired at the epoch".
func (sa *SA) lifetimeExpired(now time.Time) bool {
	deadline := atomic.LoadInt64(&sa.hardExpiry)
	if deadline == 0 {
		return false
	}
	return !now.Before(time.Unix(0, deadline))
}

// remoteUDPAddr returns the destination for a message this SA sends on its own
// initiative. A response goes to the source of its request instead (sendRaw).
//
// The authenticated observation is preferred over the configured remote, because a NAT
// can translate the peer's address and port, and the configured pair then reaches nobody
// (RFC 7296 Section 2.23).
//
// The fallback is the CONFIGURED remote, never the datagram in hand. An
// unauthenticated source address is attacker-chosen, and a fallback that used it
// would let one forged packet aim the SA at a victim
// (ai/rules/evidence.md). The port of that fallback follows localPort, so
// a floated SA reaches the peer's port 4500 before its first authenticated message.
//
// It returns a COPY. established.go rewrites the port of the value it gets back, and
// a shared pointer would let that rewrite corrupt the SA's own state.
func (sa *SA) remoteUDPAddr() *net.UDPAddr {
	if sa.peerEndpoint != nil {
		return &net.UDPAddr{
			IP:   append(net.IP(nil), sa.peerEndpoint.IP...),
			Port: sa.peerEndpoint.Port,
			Zone: sa.peerEndpoint.Zone,
		}
	}
	// Accept numeric IPv4 addresses only: the connect cycle lookup (cycleRemote)
	// is the single source for DNS resolution, and configured hostnames are never
	// resolved here.
	var addr netip.Addr
	if sa.cycleRemote != nil {
		parsed, ok := netip.AddrFromSlice(sa.cycleRemote)
		// refuse-by-default: guards maintainSA -- an invalid cycleRemote refuses to build a send destination.
		if !ok {
			return nil
		}
		addr = parsed.Unmap()
	} else {
		parsed, err := netip.ParseAddr(sa.PeerCfg.RemoteAddress)
		// refuse-by-default: guards maintainSA -- a hostname without cycleRemote refuses to resolve or send.
		if err != nil {
			return nil
		}
		addr = parsed.Unmap()
	}
	if !addr.Is4() {
		return nil
	}
	destination := ikeAddr(addr.String())
	if sa.localPort == transport.NATTPort {
		destination = nattAddr(addr.String())
	}
	_, portText, err := net.SplitHostPort(destination)
	// refuse-by-default: guards maintainSA -- a malformed IKE destination refuses to build a send address.
	if err != nil {
		return nil
	}
	port, err := strconv.Atoi(portText)
	// refuse-by-default: guards maintainSA -- a non-numeric port refuses to build a send address.
	if err != nil {
		return nil
	}
	return &net.UDPAddr{
		IP:   addr.AsSlice(),
		Port: port,
	}
}

// bindSockets gives the SA the two sockets its session owns. The session calls it
// once, when it creates the SA.
func (sa *SA) bindSockets(ike, natt *transport.UDPTransport) {
	sa.ikeSocket = ike
	sa.nattSocket = natt
	_, sa.mobike.canMigrate = dataplane.Get().(dataplane.TunnelMigrator)
}

// inheritSendPath copies the send path of the SA this one replaces: both sockets,
// the float and NAT verdicts, and the authenticated endpoints.
//
// RFC 7296 Section 2.18 makes a rekeyed IKE SA the same conversation, with the same
// peer, over the same path. These properties are not renegotiated.
//
// A replacement that started at port 500 with no endpoint drops every NAT-traversing
// tunnel on its first rekey. That failure appears an hour after establishment.
func (sa *SA) inheritSendPath(old *SA) {
	sa.ikeSocket = old.ikeSocket
	sa.nattSocket = old.nattSocket
	sa.localPort = old.localPort
	sa.peerEndpoint = old.peerEndpoint
	sa.NATDetected = old.NATDetected
	sa.BehindNAT = old.BehindNAT
	sa.PeerBehindNAT = old.PeerBehindNAT
	sa.mobike = old.mobike
	// The address worker's copy of mobike.enabled goes with it, or a rebind would read
	// a rekeyed MOBIKE SA as one without MOBIKE and restart it (mobileSessionsOn,
	// restartVanishedRouteSources).
	atomic.StoreInt32(&sa.mobikeUp, atomic.LoadInt32(&old.mobikeUp))
	sa.mobike.pending = nil
	if old.mobike.pending != nil {
		if sa.mobike.originalInitiator {
			sa.mobike.updatePending = true
		} else {
			sa.mobike.checkPending = true
		}
	}
}

// floatToNATTPort records that every later message this SA sends leaves from port
// 4500. RFC 7296 Section 2.23 MUST: an endpoint
// "that discovers a NAT between it and its correspondent (as described below) MUST send all subsequent traffic from port 4500".
//
// The float is sticky. The same sentence says ALL subsequent traffic, so nothing
// moves the SA back to port 500 once a NAT is known.
func (sa *SA) floatToNATTPort() {
	sa.localPort = transport.NATTPort
}

// sendPath returns the socket this SA sends from, and whether that socket frames its
// messages with the non-ESP marker of RFC 3948 Section 2.2.
//
// The fallback covers an SA the session never bound, which is every SA a unit test
// builds by hand. It reports the role of the socket it was handed.
//
// It fails closed on the one case that matters. A floated SA with no NAT-T socket
// returns nil, so nothing is sent.
//
// A floated peer reads a message from port 500 with no marker as ESP, and drops it
// with no log. A silent fallback would therefore look like a working tunnel and
// carry nothing (ai/rules/evidence.md).
func (sa *SA) sendPath(fallback *transport.UDPTransport) (*transport.UDPTransport, bool) {
	if sa.localPort == transport.NATTPort {
		if sa.nattSocket == nil {
			return nil, false
		}
		return sa.nattSocket, true
	}
	if sa.ikeSocket != nil {
		return sa.ikeSocket, sa.ikeSocket.IsNATT()
	}
	natT := fallback.IsNATT()
	return fallback, natT
}

// adoptAuthenticatedEndpoint records where an AUTHENTICATED message came from, and
// floats the SA when that message arrived on the NAT-T socket.
//
// CALLER OBLIGATIONS. Both are RFC conditions, and neither can be checked here.
//
//   - The message MUST have decrypted and its integrity check MUST have passed.
//     RFC 7296 Section 2.23 names the trigger as a packet
//     "whose integrity protection validates".
//   - The Message ID window check MUST have run first. The same section states that
//     "dynamic updates can only be done safely if replay protection is enabled",
//     and the Message ID counter of Section 2.2 IS that replay protection.
//
// The caller therefore calls this AFTER openProtected opened the message, and
// never from a branch that only compared a Message ID.
//
// The FIRST observation always lands. It associates an endpoint with the SA rather
// than changing one, and RFC 7296 Section 2.11 requires the response to reach the
// port the request came from.
//
// A LATER observation that DIFFERS is the dynamic address update of RFC 7296
// Section 2.23. It is refused while this node is behind a NAT. "A host behind a NAT
// SHOULD NOT do this type of dynamic address update if a validated packet has
// different port and/or address values because it opens a possible DoS attack".
//
// It reports true only when it MOVED an endpoint already stored: the later, differing
// observation adopted below. A first observation reports false, so the callers that run
// before establishment ignore the result, and handleOwnedInbound reads true as the
// trigger to move the installed Child SAs (rebindChildSAs).
func (sa *SA) adoptAuthenticatedEndpoint(observed *net.UDPAddr, arrivedOnNATT bool, log *slog.Logger) bool {
	if arrivedOnNATT {
		sa.floatToNATTPort()
	}
	if observed == nil {
		return false
	}
	if sa.peerEndpoint == nil {
		sa.peerEndpoint = copyUDPAddr(observed)
		sa.endpointMovedSinceRequest = true
		return false
	}
	if sameUDPEndpoint(sa.peerEndpoint, observed) {
		return false
	}
	// RFC 4555 Section 3.8: "When MOBIKE is in use, the dynamic updates (specified in
	// [IKEv2], Section 2.23), where the peer address and port are updated from the
	// last valid authenticated packet, work in a slightly different fashion. The host
	// not behind a NAT MUST NOT use these dynamic updates for IKEv2 packets, but MAY
	// use them for ESP packets." MOBIKE updates the pair explicitly instead, with
	// UPDATE_SA_ADDRESSES, so the refusal is logged: a peer that moved without
	// sending one stays on the stored endpoint.
	if sa.mobike.enabled {
		log.Debug("ike: authenticated packet came from a new endpoint, not adopted because MOBIKE is in use and the peer must send UPDATE_SA_ADDRESSES (RFC 4555 Section 3.8)",
			"peer", sa.PeerName, "stored", sa.peerEndpoint, "observed", observed)
		return false
	}
	if sa.BehindNAT {
		log.Debug("ike: authenticated packet came from a new endpoint, not adopted because this node is behind a NAT",
			"peer", sa.PeerName, "stored", sa.peerEndpoint, "observed", observed)
		return false
	}
	log.Info("ike: peer endpoint moved, adopting the address of the validated packet",
		"peer", sa.PeerName, "old", sa.peerEndpoint, "new", observed)
	sa.peerEndpoint = copyUDPAddr(observed)
	sa.endpointMovedSinceRequest = true
	return true
}

// copyUDPAddr detaches an address from the packet buffer that carried it, so a later
// read of the SA cannot see a reused slice.
func copyUDPAddr(a *net.UDPAddr) *net.UDPAddr {
	return &net.UDPAddr{IP: append(net.IP(nil), a.IP...), Port: a.Port, Zone: a.Zone}
}

// sameUDPEndpoint reports whether two addresses name one endpoint. It compares the
// address and the port, because RFC 7296 Section 2.23 makes a changed PORT alone a
// reason to move the SA.
func sameUDPEndpoint(a, b *net.UDPAddr) bool {
	return a.Port == b.Port && a.IP.Equal(b.IP)
}

// initiatorNonce and responderNonce return the two IKE_SA_INIT nonces in the
// absolute RFC 7296 order (Ni = the IKE-SA initiator's nonce, Nr = the
// responder's), independent of which side this SA is. Key derivation (SKEYSEED,
// SK_*, and Child SA KEYMAT) is defined over the absolute pair Ni|Nr, so
// responder-side derivation MUST NOT feed Local/Remote directly — for a responder
// SA LocalNonce is Nr and RemoteNonce is Ni. For an initiator SA these return
// LocalNonce/RemoteNonce respectively, so existing initiator call sites are
// unchanged. RFC 7296 Section 2.14, Section 2.17.
func (sa *SA) initiatorNonce() []byte {
	if sa.IsInitiator {
		return sa.LocalNonce
	}
	return sa.RemoteNonce
}

func (sa *SA) responderNonce() []byte {
	if sa.IsInitiator {
		return sa.RemoteNonce
	}
	return sa.LocalNonce
}

// forgetKeys erases every secret this IKE SA holds, and every input from which those
// secrets could be derived again.
//
// RFC 7296 Section 2.12 MUST: "Achieving perfect forward secrecy requires that when a
// connection is closed, each endpoint MUST forget not only the keys used by the
// connection but also any information that could be used to recompute those keys."
//
// The second clause is the wider one, and it decides what this erases beyond SKKeys:
//
//	SK_d        recomputes a rekeyed SA's whole key set (Section 2.18), so it is the
//	            load-bearing member of SKKeys rather than one of seven.
//	LocalDH     holds the private exponent. With the peer's public value it recomputes
//	            the shared secret g^ir, and SKEYSEED with it. This is the secret that
//	            makes the rest of the input useless on its own.
//	EAPMSK      generates the AUTH payloads of the EAP exchange (Section 2.16).
//	the nonces  SKEYSEED = prf(Ni | Nr, g^ir) (Section 2.14), so Ni and Nr complete
//	            that input.
//
// The three secrets are OVERWRITTEN. The two nonces are only DROPPED, and the
// difference is deliberate. Ni and Nr travel in cleartext in IKE_SA_INIT, so they are
// public and overwriting them buys no secrecy. Their buffers are also borrowed: a nonce
// is taken from a decoded payload or handed in by the caller that generated it, and
// this SA is not their only reader. Zeroing one corrupts whoever else holds it, which
// is a live defect rather than a hardening step. Releasing the reference is what
// "forget" means for a value that was never secret.
//
// Safe on a partly built SA and on a nil SA: every field is optional and a nil one is
// skipped. Called once per SA, on the path that closes it.
func (sa *SA) forgetKeys() {
	if sa == nil {
		return
	}
	if sa.SKKeys != nil {
		sa.SKKeys.Clear()
	}
	if sa.LocalDH != nil {
		sa.LocalDH.Clear()
	}
	sa.closeEAPSession()
	sa.releaseVirtualIP()
	clear(sa.EAPMSK[:])
	sa.LocalNonce = nil
	sa.RemoteNonce = nil
}

// closeEAPSession ends whatever EAP exchange this SA carried.
//
// It belongs on the close path for two reasons. An EAP-TLS exchange runs its TLS
// engine on a goroutine parked in a read that only this call releases, so an SA
// that ends mid-exchange strands that goroutine; and the goroutine holds a live
// tls.Conn, so erasing EAPMSK beside a surviving connection would forget the
// derived key while leaving the material that derives it, which is the wider
// clause of Section 2.12 above.
//
// This runs only where the SA is already over. Calling it during a live exchange
// would fail the handshake, but every caller of forgetKeys has just erased
// SK_d and the DH private value, so no exchange can continue past this point.
//
// The field is typed any (see the SA declaration), so the two session shapes are
// recovered by assertion. Both Close methods are idempotent and nil-safe.
func (sa *SA) closeEAPSession() {
	switch s := sa.EAPSession.(type) {
	case *eap.Session:
		s.Close()
	case *eap.PeerSession:
		s.Close()
	}
}
