// Design: docs/architecture/ike/ipsec-9-ikev2-eap-nat.md -- EAP-TLS method handler
// RFC: standards/rfc/short/rfc5216.md -- EAP-TLS: TLS handshake in EAP, fragmentation, MSK derivation

package eap

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/certpath"
)

// EAP-TLS flags byte (RFC 5216 Section 3).
const (
	eapTLSFlagL uint8 = 0x80 // Length included
	eapTLSFlagM uint8 = 0x40 // More fragments
	eapTLSFlagS uint8 = 0x20 // Start
)

const eapTLSFragmentSize = 1024
const eapTLSMaxReassembly = 65536

// eapTLSMaxPeerBuffered bounds the octets the EAP layer may hand the TLS engine
// before the engine has read them.
//
// A live handshake leaves nothing buffered between rounds: Process feeds the
// reassembled message, then waits for the engine to settle, and the engine
// settles only once it has consumed that message and parked in Read. So two
// messages' worth is the smallest ceiling a conformant exchange cannot reach --
// it leaves room for one whole undrained message plus the next full-size one --
// while still bounding the growth at a fixed 128 KiB.
//
// Past that the engine has stopped reading, which is what a failed handshake
// looks like: runTLSServer returns, and every later feed is pure accumulation.
// EAP-TLS runs before the peer is authenticated, so those octets come from an
// unauthenticated party and the refusal must be an error rather than more memory
// (ai/rules/evidence.md).
const eapTLSMaxPeerBuffered = 2 * eapTLSMaxReassembly

// tlsFragmenter holds fragmentation and reassembly state shared by
// both the EAP-TLS server (tlsMethod) and peer (PeerSession).
type tlsFragmenter struct {
	outBuf      []byte
	outOffset   int
	inBuf       []byte
	inExpected  int
	waitFragAck bool
}

// reassemble accumulates inbound TLS data from an EAP-TLS message.
// RFC 5216 Section 2.1.5: L flag on first fragment carries total length.
func (f *tlsFragmenter) reassemble(typeData []byte) error {
	if len(typeData) == 0 {
		return nil
	}
	flags := typeData[0]
	off := 1

	// RFC 5216 Section 3: "The L bit (length included) is set to indicate the
	// presence of the four-octet TLS Message Length field, and MUST be set for the
	// first fragment of a fragmented TLS message or set of messages."
	// A fragment with M set and no message in progress is the first fragment of a
	// fragmented message, so without L it is malformed and refused before any of
	// its octets are buffered.
	if flags&eapTLSFlagM != 0 && flags&eapTLSFlagL == 0 {
		if f.inExpected == 0 && len(f.inBuf) == 0 {
			return fmt.Errorf("eap-tls: first fragment of a fragmented TLS message lacks the L bit (flags %#02x)", flags)
		}
	}

	if flags&eapTLSFlagL != 0 {
		if len(typeData) < 5 {
			return fmt.Errorf("eap-tls: L flag set but message too short (%d bytes)", len(typeData))
		}
		totalLen := int(binary.BigEndian.Uint32(typeData[1:5]))
		if totalLen > eapTLSMaxReassembly {
			return fmt.Errorf("eap-tls: TLS message too large (%d bytes, limit %d)", totalLen, eapTLSMaxReassembly)
		}
		off = 5

		// RFC 5216 Section 2.1.5 REQUIRES the L flag on the first fragment and
		// permits it on the others, so a conformant peer can repeat it on every
		// fragment. Only the first one starts a message. Resetting the buffer on
		// each L kept the last fragment alone, reported no error, and handed
		// crypto/tls a truncated record.
		switch {
		case len(f.inBuf) > 0 && totalLen != f.inExpected:
			return fmt.Errorf("eap-tls: fragment re-declares length %d, but this message declared %d", totalLen, f.inExpected)
		case len(f.inBuf) == 0:
			f.inExpected = totalLen
			// Reuse existing buffer if capacity is sufficient.
			if cap(f.inBuf) >= totalLen {
				f.inBuf = f.inBuf[:0]
			} else {
				f.inBuf = make([]byte, 0, totalLen)
			}
		}
	}

	if off < len(typeData) {
		// Bound the buffer BEFORE it grows, whatever the peer declared. This
		// ceiling used to live inside the L-flag branch above, so a peer that
		// never set L left inExpected at 0, skipped the check, and grew this
		// buffer without any limit. EAP-TLS runs before the peer is
		// authenticated, so the octets arrive from an unauthenticated party
		// (ai/rules/evidence.md). Checking after the append would
		// still let each fragment overshoot by its own length.
		grown := len(f.inBuf) + len(typeData) - off
		if grown > eapTLSMaxReassembly {
			return fmt.Errorf("eap-tls: TLS message too large (%d bytes, limit %d)", grown, eapTLSMaxReassembly)
		}
		if f.inExpected > 0 && grown > f.inExpected {
			return fmt.Errorf("eap-tls: reassembled data (%d bytes) exceeds declared length (%d bytes)", grown, f.inExpected)
		}
		f.inBuf = append(f.inBuf, typeData[off:]...)
	}

	return nil
}

// reassemblyComplete reports whether every declared octet has arrived.
//
// A peer signals the end of a fragmented message by clearing the M flag, but
// that says only "I have stopped sending", never "you have it all". Feeding a
// short buffer to crypto/tls produces the opaque "local error: tls: error
// decoding message" several layers away from the cause, so the caller checks
// this before it drains (ai/rules/evidence.md).
//
// A message that declared no length has nothing to check against and is
// reported complete: RFC 5216 Section 2.1.5 requires the L flag only when a
// message is fragmented.
func (f *tlsFragmenter) reassemblyComplete() bool {
	return f.inExpected == 0 || len(f.inBuf) == f.inExpected
}

// drainReassembled returns the reassembled inbound data and resets length tracking.
// The caller must consume the returned slice before the next reassemble call.
func (f *tlsFragmenter) drainReassembled() []byte {
	data := f.inBuf
	f.inBuf = f.inBuf[:0]
	f.inExpected = 0
	return data
}

// startSending begins outbound fragmentation of data.
func (f *tlsFragmenter) startSending(data []byte) {
	f.outBuf = data
	f.outOffset = 0
}

// nextFragment returns the next outbound fragment as EAP-TLS TypeData.
//
// RFC 5216 Section 2.1.5 gives a fragmented message L+M on its first fragment, M
// on each middle one and neither on the last. RFC 9190 Section 2.1.9 amends that
// for the message that needs no fragmenting at all: "Implementations MUST NOT
// set the L bit in unfragmented messages, but they MUST accept unfragmented
// messages with and without the L bit set."
//
// So the L bit, and the four-octet TLS Message Length it announces, go out on
// the first fragment of a message that CONTINUES and nowhere else. A message
// that fits in one fragment is both the first and the last, and it leaves as a
// bare flags octet with its TLS data behind it.
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|L M S R R R R R|   TLS Message Length (only while L is set)    |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|  ...length    |               TLS Data ...
//	+-+-+-+-+-+-+-+-+
//
// Offset 0 is the flags octet. Offsets 1 to 4 are the TLS Message Length and
// exist only while the L bit is set, so the TLS data starts at offset 5 on a
// fragmented message's first fragment and at offset 1 on every other message.
//
// The fragment boundary is independent of that header: chunkSize is measured
// against eapTLSFragmentSize alone, so dropping four octets of header changes
// which flags a fragment carries and never how the message is cut.
func (f *tlsFragmenter) nextFragment() []byte {
	remaining := len(f.outBuf) - f.outOffset
	if remaining <= 0 {
		return []byte{0}
	}

	isFirst := f.outOffset == 0
	chunkSize := min(remaining, eapTLSFragmentSize)
	isLast := f.outOffset+chunkSize >= len(f.outBuf)

	// RFC 9190 Section 2.1.9: "Implementations MUST NOT set the L bit in
	// unfragmented messages". A first fragment that is also the last one IS an
	// unfragmented message.
	declaresLength := isFirst && !isLast

	var flags uint8
	headerSize := 1
	if declaresLength {
		flags |= eapTLSFlagL
		headerSize = 5
	}
	if !isLast {
		flags |= eapTLSFlagM
		f.waitFragAck = true
	}

	td := make([]byte, headerSize+chunkSize)
	td[0] = flags
	if declaresLength {
		binary.BigEndian.PutUint32(td[1:5], uint32(len(f.outBuf)))
	}
	copy(td[headerSize:], f.outBuf[f.outOffset:f.outOffset+chunkSize])
	f.outOffset += chunkSize

	if isLast {
		f.outBuf = nil
		f.outOffset = 0
	}

	return td
}

// EAP-TLS key derivation labels. The label and the exporter inputs depend on the
// negotiated TLS version, so a single label is wrong for one of them. Both
// versions export ONE 128-octet block and cut it in the same two places.
//
// RFC 5216 Section 2.3 (TLS 1.2 and below):
//
//	Key_Material = TLS-PRF-128(master_secret, "client EAP encryption",
//	                           client.random || server.random)
//	MSK          = Key_Material(0,63)
//	EMSK         = Key_Material(64,127)
//
// RFC 9190 Section 2.3 (TLS 1.3) replaces it, because TLS 1.3 has no
// master_secret to run the old PRF over:
//
//	Key_Material = TLS-Exporter("EXPORTER_EAP_TLS_Key_Material", Type-Code, 128)
//	MSK          = Key_Material(0, 63)
//	EMSK         = Key_Material(64, 127)
const (
	eapTLSLabelRFC5216 = "client EAP encryption"
	eapTLSLabelRFC9190 = "EXPORTER_EAP_TLS_Key_Material"

	// eapTLSKeyMaterialLen is the export length both derivations name: 64 octets
	// of MSK followed by 64 of EMSK.
	eapTLSKeyMaterialLen = 128

	// eapTLSKeyLen is the length of each half, and the floor RFC 3748 Section
	// 7.10 states: "an EAP method supporting key derivation MUST export a Master
	// Session Key (MSK) of at least 64 octets, and an Extended Master Session Key
	// (EMSK) of at least 64 octets".
	eapTLSKeyLen = 64
)

// eapTLSTypeCode is the EAP-TLS method type, used verbatim as the RFC 9190
// exporter context.
var eapTLSTypeCode = []byte{TypeTLS}

// exportEAPTLSKeys derives the EAP-TLS MSK and EMSK from a completed TLS
// connection, choosing the derivation the negotiated TLS version defines.
//
// RFC 3748 Section 7.10: "an EAP method supporting key derivation MUST export a
// Master Session Key (MSK) of at least 64 octets, and an Extended Master Session
// Key (EMSK) of at least 64 octets." Both come from one exporter call, because
// RFC 5216 Section 2.3 and RFC 9190 Section 2.3 each define them as the two
// halves of one 128-octet Key_Material block. RFC 9190 Section 2.3 also forbids
// asking for less: "If an implementation intends to use only a part of the output
// of the TLS-Exporter function, then it MUST ask for the full output and then
// only use the desired part."
//
// The EMSK stops here. It is returned to this package and to nothing else: no
// field of MethodResult or PeerResult that another package can read carries it,
// and no accessor publishes it. RFC 3748 Section 7.10: "The EMSK is reserved for
// future use and MUST remain on the EAP peer and EAP server where it is derived;
// it MUST NOT be transported to, or shared with, additional parties, or used to
// derive any other keys."
//
// It returns an error rather than a zero key when the material cannot be
// exported. An all-zero MSK is a valid-looking answer the caller cannot tell from
// a real key: ze would compute its IKEv2 AUTH payload (RFC 7296 Section 2.16)
// over 64 zero octets, and two ends that both failed this way would agree on
// zeros and authenticate nothing (ai/rules/evidence.md).
func exportEAPTLSKeys(cs tls.ConnectionState) (msk, emsk [64]byte, err error) {
	if !cs.HandshakeComplete {
		return msk, emsk, errors.New("eap-tls: TLS handshake did not complete, so no key material exists")
	}

	var material []byte
	if cs.Version >= tls.VersionTLS13 {
		material, err = cs.ExportKeyingMaterial(eapTLSLabelRFC9190, eapTLSTypeCode, eapTLSKeyMaterialLen)
		if err != nil {
			return msk, emsk, fmt.Errorf("eap-tls: export key material (RFC 9190 Section 2.3): %w", err)
		}
	} else {
		material, err = cs.ExportKeyingMaterial(eapTLSLabelRFC5216, nil, eapTLSKeyMaterialLen)
		if err != nil {
			return msk, emsk, eapTLS12ExportRefused(cs, err)
		}
	}

	// A short block would leave one or both keys part zero, and a partly zero key
	// reads at the call site exactly like a real one. Refuse instead
	// (ai/rules/evidence.md). crypto/tls answers the requested length or an error,
	// so this states the invariant the two branches above rely on.
	if len(material) != eapTLSKeyMaterialLen {
		return msk, emsk, fmt.Errorf(
			"eap-tls: the TLS exporter yielded %d octets, and RFC 5216 Section 2.3 needs %d: %d of MSK and %d of EMSK",
			len(material), eapTLSKeyMaterialLen, eapTLSKeyLen, eapTLSKeyLen)
	}

	copy(msk[:], material[:eapTLSKeyLen])
	copy(emsk[:], material[eapTLSKeyLen:])
	return msk, emsk, nil
}

// eapTLS12ExportRefused explains a refused TLS 1.2 key material export to the
// operator who reads the log.
//
// crypto/tls refuses the export whenever the session is neither TLS 1.3 nor
// carries the RFC 7627 extended master secret (Conn.connectionStateLocked selects
// noEKMBecauseNoEMS on `c.vers != VersionTLS13 && !c.extMasterSecret`). RFC 5216
// Section 2.3 defines the EAP-TLS MSK as that export, so the peer cannot
// authenticate. strongSwan 5.9.14 lands here by DEFAULT rather than by
// limitation: charon ships `version_max = 1.2` and negotiates no RFC 7627, but
// `charon.tls.version_max = 1.3` on the same build reaches an established SA
// (test/interop-ipsec/scenarios/eap-tls13). The first remedy in the message
// below is therefore a peer config edit, not a peer upgrade.
//
// The message carries the remedies because there is no longer a way to override
// the refusal. Go 1.27 removed the tlsunsafeekm setting, and the runtime raises a
// fatal error before main() when that key is set to its old value, so an operator
// who reaches for it stops the daemon instead of starting a session
// (cmd/ze/main.go states the same thing for a reader of the source).
//
// The wrapped error keeps the crypto/tls sentence, which names the refusal ze
// actually met rather than the one ze expects.
func eapTLS12ExportRefused(cs tls.ConnectionState, err error) error {
	return fmt.Errorf(
		"eap-tls: cannot export the RFC 5216 Section 2.3 MSK for peer %s on %s. "+
			"The export needs TLS 1.3, or a TLS 1.2 session that negotiated the RFC 7627 extended master secret. "+
			"Move the peer to TLS 1.3 (RFC 9190), add RFC 7627 to its TLS 1.2 stack, or configure another EAP method: %w",
		eapTLSPeerName(cs), tls.VersionName(cs.Version), err)
}

// eapTLSPeerName names the other end of the EAP-TLS exchange for a log line.
//
// Both roles require a certificate from the other end, so a completed handshake
// has one: the authenticator sets RequireAndVerifyClientCert (newTLSMethod) and
// the peer verifies the authenticator chain (PeerSession). The empty case is
// therefore unreachable today, and it answers a placeholder rather than an empty
// string so a log line never reads as if ze knew the peer and found no name.
func eapTLSPeerName(cs tls.ConnectionState) string {
	if len(cs.PeerCertificates) == 0 {
		return "(no certificate)"
	}
	return certificatePrimaryID(cs.PeerCertificates[0])
}

type tlsState uint8

const (
	tlsStateStart tlsState = iota
	tlsStateHandshake
	tlsStateDone
)

type tlsMethod struct {
	tlsFragmenter
	tlsConfig  *tls.Config
	state      tlsState
	conn       *tls.Conn
	transport  *eapTLSTransport
	handshaked atomic.Bool

	// peerCertIDs publishes the verified certificate identities extracted from
	// the authenticated client leaf in certificate wire order (RFC 5216 Section
	// 5.2). Written inside VerifyConnection on the TLS server goroutine and read
	// through Session.PeerID/PeerIDs after handshake completion.
	peerCertIDs atomic.Pointer[[]string]

	// successIndicated records that the RFC 9190 Section 2.5 protected success
	// result indication has already gone out. Step 3 of that procedure forbids
	// any further EAP-Request once it has been sent, so the write happens on
	// exactly one round. Written and read on the dispatch goroutine alone, like
	// state and the fragmenter fields beside it.
	successIndicated bool

	// started publishes the transport to Close, which runs on the session's
	// owner goroutine while Start and Process run on the dispatch goroutine.
	// Start assigns transport BEFORE it stores this, so a Close that reads true
	// is guaranteed to see the assignment.
	started atomic.Bool
}

// eapTLSSuccessIndication is the payload RFC 9190 Section 2.5 defines as the
// protected success result indication: one octet of application data, 0x00,
// carried in an encrypted TLS record.
var eapTLSSuccessIndication = []byte{0x00}

// _ references the marker the patched GOROOT's crypto/tls adds, so the
// authenticator does not compile against a crypto/tls that leaves the TLS 1.2
// ServerHello session_id empty. RFC 5216 Section 2.1.1: "If the peer's
// sessionId is null or unrecognized by the server, the server MUST choose the
// sessionId to establish a new session."
// docs/contributing/patching-the-standard-library.md says how the tree is
// built and selected.
const _ = tls.ZeServerChoosesSessionID

// supportedVersionsExtension is the TLS extension number of
// supported_versions (RFC 8446 Section 4.2).
const supportedVersionsExtension = 43

// negotiatesTLS13 answers whether crypto/tls will negotiate TLS 1.3 for hello
// under base: base allows TLS 1.3 (MaxVersion zero or at least 1.3), the
// ClientHello carries the supported_versions extension, AND that extension
// lists TLS 1.3. Without the extension crypto/tls negotiates TLS 1.2 or
// earlier even when legacy_version says 0x0304, while SupportedVersions still
// lists 1.3 (readClientHello, clientHelloInfo in
// crypto/tls/handshake_server.go), so SupportedVersions alone is not the
// answer. base is read per handshake, so a MaxVersion set after
// newTLSMethod returns is the one that counts.
func negotiatesTLS13(base *tls.Config, hello *tls.ClientHelloInfo) bool {
	return (base.MaxVersion == 0 || base.MaxVersion >= tls.VersionTLS13) &&
		slices.Contains(hello.Extensions, supportedVersionsExtension) &&
		slices.Contains(hello.SupportedVersions, tls.VersionTLS13)
}

// tls12WithoutTickets answers the authenticator config with session tickets
// disabled, for a handshake negotiatesTLS13 classifies as TLS 1.2.
//
// RFC 5216 Section 2.1.1: "If the peer's sessionId is null or unrecognized by
// the server, the server MUST choose the sessionId to establish a new
// session." The patched doFullHandshake chooses it when no ticket is issued
// (docs/contributing/patching-the-standard-library.md).
func tls12WithoutTickets(base *tls.Config) *tls.Config {
	config := base.Clone()
	config.SessionTicketsDisabled = true
	return config
}

func newTLSMethod(config MethodConfig) (*tlsMethod, error) {
	cert, err := tls.X509KeyPair(config.ServerCertPEM, config.ServerKeyPEM)
	if err != nil {
		return nil, fmt.Errorf("eap-tls: load server cert: %w", err)
	}

	// RFC 9190 Section 5.4: "EAP-TLS servers supporting TLS 1.3 MUST implement
	// Certificate Status Requests (OCSP stapling) as specified in [RFC6066] and
	// Section 4.4.2.1 of [RFC8446]."
	//
	// This assignment IS that implementation on this role. crypto/tls owns the
	// extension mechanics: it records the client's status_request
	// (clientHelloMsg.ocspStapling) and writes this response into the leaf
	// CertificateEntry when the client asked for one and this field is set
	// (certificateMsgTLS13.marshal, crypto/tls/handshake_messages.go). A client
	// that asked for nothing is sent nothing, so the field costs a peer that does
	// not use Certificate Status Requests exactly nothing.
	//
	// An operator who configured no response leaves it nil, and the extension is
	// then answered with no status, which RFC 6066 Section 8 permits. The peer
	// then falls back to the certificate revocation lists Section 5.4's first
	// sentence already requires (checkChainRevocation, revocation.go).
	cert.OCSPStaple = config.OCSPStaple

	// RFC 9190 Section 2.1.2: "To enable resumption when using EAP-TLS with TLS
	// 1.3, the EAP-TLS server MUST send one or more post-handshake
	// NewSessionTicket messages ... in the initial authentication."
	//
	// The keys are the peering's, not this session's, and the caller is the only
	// thing that knows which peering this is. A session with none is REFUSED
	// rather than falling back to a key crypto/tls would mint per tls.Config: a
	// ticket minted under such a key is undecryptable in every later session, so
	// the fallback would satisfy the MUST on the wire and deliver nothing
	// (ai/rules/principles.md).
	if config.Resumption == nil {
		return nil, errors.New("eap-tls: no resumption state, so the RFC 9190 Section 2.1.2 session ticket would be unredeemable")
	}
	ticketKeys, err := config.Resumption.TicketKeys()
	if err != nil {
		return nil, err
	}

	// Parse the revocation material HERE rather than at the handshake. A CRL the
	// operator pasted wrong is a configuration error, and it is reported when the
	// session is built, where the message can name the config, instead of as a
	// refused peer whose certificate is in fact valid.
	crls, err := parseCRLs(config.CRLPEM)
	if err != nil {
		return nil, fmt.Errorf("eap-tls: %w", err)
	}

	pool := x509.NewCertPool()
	if len(config.CACertPEM) > 0 {
		if !pool.AppendCertsFromPEM(config.CACertPEM) {
			return nil, errors.New("eap-tls: failed to parse CA certificate")
		}
	}

	// RFC 5216 Section 5.3: "Once a TLS session is established, EAP-TLS peer and
	// server implementations MUST validate that the identities represented in the
	// certificate are appropriate and authorized for use with EAP-TLS."
	if len(config.AllowedIdentities) == 0 {
		return nil, errors.New("eap-tls: no allowed-identities configured: RFC 5216 Section 5.3 requires authorizing client certificate identities")
	}
	allowed := make([]AllowedIdentity, 0, len(config.AllowedIdentities))
	for _, raw := range config.AllowedIdentities {
		rule, parseErr := ParseAllowedIdentity(raw)
		if parseErr != nil {
			return nil, fmt.Errorf("eap-tls: allowed-identities %q: %w", raw, parseErr)
		}
		allowed = append(allowed, rule)
	}
	if len(allowed) > 1 {
		for _, rule := range allowed {
			if rule.IsWildcardAny() {
				return nil, errors.New("eap-tls: allowed-identities wildcard \"*\" must be the only entry")
			}
		}
	}

	m := &tlsMethod{
		state: tlsStateStart,
	}

	tlsCfg := &tls.Config{
		Certificates: []tls.Certificate{cert},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    pool,
		MinVersion:   tls.VersionTLS12,

		// RFC 9190 Section 1: "Therefore, implementations MUST limit the maximum
		// TLS version they use to 1.3, unless later versions are explicitly
		// enabled by the administrator." Ze offers the administrator no leaf that
		// raises this ceiling, so the exception has nothing to switch on. Naming
		// the ceiling here rather than leaving it to the crypto/tls default is
		// also what keeps a toolchain that adds a version from moving it
		// (docs/contributing/ze-go-style.md).
		MaxVersion: tls.VersionTLS13,

		// RFC 9190 Section 5.4: "When EAP-TLS is used with TLS 1.3, the
		// revocation status of all the certificates in the certificate chains
		// MUST be checked (except the trust anchor)."
		//
		// ClientAuth is RequireAndVerifyClientCert above, so crypto/tls has
		// already built and verified the client's chain against ClientCAs by the
		// time this runs, and hands it over in VerifiedChains. This callback is
		// where the check belongs rather than VerifyPeerCertificate, because
		// ConnectionState carries the NEGOTIATED version and Section 5.4's
		// obligation turns on it. crypto/tls calls it straight after
		// processCertsFromClient and sends a fatal bad_certificate alert for a
		// non-nil return (serverHandshakeStateTLS13.readClientCertificate,
		// crypto/tls/handshake_server_tls13.go).
		VerifyConnection: func(cs tls.ConnectionState) error {
			// RFC 5280 Sections 4.2.1.3, 4.2.1.10 and 6.1
			chains, err := certpath.Conforming(cs.VerifiedChains)
			if err != nil {
				return fmt.Errorf("eap-tls: client certificate chain refused: %w", err)
			}
			if err := checkChainRevocation(crls, chains, cs.Version, time.Now()); err != nil {
				return err
			}
			// RFC 5216 Section 5.3 / RFC 9190 Section 5.7: authorize the client
			// certificate identity on both full and resumed TLS handshakes.
			return m.authorizeClient(cs.PeerCertificates, allowed)
		},
	}

	// RFC 5216 Section 5.3: "Where the EAP-TLS server is unable to retrieve
	// intermediate certificates, either it will need to be pre-configured with
	// the necessary intermediate certificates to complete path validation or it
	// will rely on the EAP-TLS peer to provide this information".
	//
	// With intermediates configured, crypto/tls cannot verify the chain, because
	// it pools the client's own intermediates and nothing else. The
	// authenticator then verifies it (clientChainVerifier, client_chain.go) and
	// hands the paths it built to the same revocation check. Without any, the
	// crypto/tls verification above stays, and with it the alert crypto/tls
	// picks for each failure (unknown_ca, certificate_expired).
	configured, err := parseIntermediateCAs(config.IntermediateCertPEM)
	if err != nil {
		return nil, err
	}
	if len(configured) > 0 {
		chain := &clientChainVerifier{roots: pool, configured: configured}
		tlsCfg.ClientAuth = tls.RequireAnyClientCert
		tlsCfg.VerifyConnection = func(cs tls.ConnectionState) error {
			now := time.Now()
			chains, vErr := chain.verify(cs.PeerCertificates, now)
			if vErr != nil {
				return vErr
			}
			if err := checkChainRevocation(crls, chains, cs.Version, now); err != nil {
				return err
			}
			// RFC 5216 Section 5.3 / RFC 9190 Section 5.7: authorize the client
			// certificate identity on both full and resumed TLS handshakes.
			return m.authorizeClient(cs.PeerCertificates, allowed)
		}
	}

	// SetSessionTicketKeys rather than a Config field, because it is the only
	// route Go offers and it is what makes the key the PEERING's instead of this
	// tls.Config's. crypto/tls encrypts under the first key and tries every key
	// to decrypt, so a ticket a previous exchange with this peer minted is
	// redeemable here (Config.SetSessionTicketKeys, crypto/tls/common.go).
	tlsCfg.SetSessionTicketKeys(ticketKeys)

	// RFC 9190 Section 2.1.3: "the EAP-TLS server MAY choose to require a full
	// handshake". The operator's session-resumption leaf is that choice, and it
	// governs ACCEPTING alone: on TLS 1.3 the ticket above goes out either way,
	// because Section 2.1.2 puts no condition on issuing one. TLS 1.2 issues
	// none (tls12WithoutTickets below).
	//
	// The refusal is UnwrapSession rather than VerifyConnection. crypto/tls reads
	// a nil session from UnwrapSession as "no such session" and runs the full
	// handshake Section 5.7 asks for, where an error out of VerifyConnection
	// would send a fatal bad_certificate alert instead (refuseResumption,
	// resumption.go).
	//
	// With resumption on, the authenticator still matches no TLS 1.2 session
	// (redeemTLS13Only, resumption.go): crypto/tls cannot send the resumed TLS
	// 1.2 flight RFC 5216 Section 2.1.2 demands.
	if config.Resumption.Enabled() {
		tlsCfg.UnwrapSession = authenticatorTickets{cfg: tlsCfg}.redeemTLS13Only
	} else {
		tlsCfg.UnwrapSession = refuseResumption
	}

	// RFC 5216 Section 2.1.1: "If the peer's sessionId is null or unrecognized
	// by the server, the server MUST choose the sessionId to establish a new
	// session." The patched GOROOT's doFullHandshake chooses it whenever the
	// TLS 1.2 handshake issues no session ticket, so a TLS 1.2 handshake
	// answers a config with tickets disabled
	// (docs/contributing/patching-the-standard-library.md).
	//
	// RFC 9190 Section 2.1.2: "the EAP-TLS server MUST send one or more
	// post-handshake NewSessionTicket messages". handshake_server_tls13.go
	// reads the same SessionTicketsDisabled, so the base config keeps tickets
	// on and the choice is made per handshake.
	tlsCfg.GetConfigForClient = func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
		if negotiatesTLS13(tlsCfg, hello) {
			return tlsCfg, nil // the base config, tickets on
		}
		return tls12WithoutTickets(tlsCfg), nil
	}

	m.tlsConfig = tlsCfg
	return m, nil
}

// authorizeClient runs RFC 5216 Section 5.3 peer-identity authorization against
// the client leaf certificate (on both full and resumed sessions, RFC 9190
// Section 5.7) and publishes the verified identities on m.
func (m *tlsMethod) authorizeClient(peerCerts []*x509.Certificate, allowed []AllowedIdentity) error {
	var leaf *x509.Certificate
	if len(peerCerts) > 0 {
		leaf = peerCerts[0]
	}
	ids, err := authorizePeerCertificate(leaf, allowed)
	if err != nil {
		return err
	}
	m.peerCertIDs.Store(&ids)
	return nil
}

func (m *tlsMethod) peerID() string {
	ids := m.peerCertIDs.Load()
	if ids == nil {
		return ""
	}
	if len(*ids) == 0 {
		return ""
	}
	return (*ids)[0]
}

func (m *tlsMethod) peerIDs() []string {
	ids := m.peerCertIDs.Load()
	if ids == nil {
		return nil
	}
	if len(*ids) == 0 {
		return nil
	}
	return slices.Clone(*ids)
}

func (m *tlsMethod) Type() uint8 { return TypeTLS }

// resumed reports whether this exchange resumed a ticket the authenticator
// issued in an earlier one (RFC 9190 Section 2.1.3). It implements
// resumingMethod (eap.go), which is what Session.Resumed reads.
//
// It answers false before the handshake completes, because ConnectionState.
// DidResume is written during it. The caller reads it after Succeeded.
func (m *tlsMethod) resumed() bool {
	if m.conn == nil {
		return false
	}
	return m.conn.ConnectionState().DidResume
}

// DerivesKey answers true: deriveKeys exports the MSK and the EMSK RFC 5216
// Section 2.3 defines from the TLS master secret. TypeDerivesKey holds the single
// declaration.
func (m *tlsMethod) DerivesKey() bool { return TypeDerivesKey(TypeTLS) }

// Start sends the EAP-TLS Start request (S flag set, no TLS data).
// RFC 5216 Section 2.1: server initiates with EAP-Request/EAP-TLS with S flag.
func (m *tlsMethod) Start(identifier uint8) *Packet {
	m.transport = newEAPTLSTransport()
	// Publish the transport BEFORE the goroutine exists. Close reads this flag
	// from the session's owner goroutine, and a Close that observed a started
	// method with no transport yet would return without releasing the goroutine
	// this line is about to start.
	m.started.Store(true)
	m.state = tlsStateHandshake

	go m.runTLSServer()

	return &Packet{
		Code:       CodeRequest,
		Identifier: identifier,
		Type:       TypeTLS,
		TypeData:   []byte{eapTLSFlagS},
	}
}

// Process handles an EAP-Response/EAP-TLS from the peer.
// RFC 5216 Section 2.1.5: handles fragment reassembly and outbound fragmentation.
func (m *tlsMethod) Process(response *Packet) MethodResult {
	if response.Type != TypeTLS {
		// A rejected peer cannot reach this and replace the cause the operator
		// reads. The refusal goes out as the method's last word, which moves the
		// exchange to stateLastWord (eap.go), and every packet that arrives after it
		// draws the EAP-Failure without this method being asked anything.
		return MethodResult{Err: ErrMethodFailed}
	}

	// If we sent a fragment with M flag and are waiting for an ACK,
	// the peer's response is a fragment ACK (empty TLS data). Send next fragment.
	if m.waitFragAck {
		m.waitFragAck = false
		return MethodResult{
			Response: &Packet{Code: CodeRequest, Type: TypeTLS, TypeData: m.nextFragment()},
		}
	}

	// Reassemble inbound fragments from peer.
	if err := m.reassemble(response.TypeData); err != nil {
		return MethodResult{Err: err}
	}

	// If peer set M flag, more fragments coming. Send ACK (empty EAP-TLS).
	if len(response.TypeData) > 0 && response.TypeData[0]&eapTLSFlagM != 0 {
		return MethodResult{
			Response: &Packet{Code: CodeRequest, Type: TypeTLS, TypeData: []byte{0}},
		}
	}

	// The peer cleared the M flag, so it has stopped sending. Refuse a message
	// that is shorter than the length it declared rather than passing the short
	// buffer to crypto/tls.
	if !m.reassemblyComplete() {
		return MethodResult{Err: fmt.Errorf("eap-tls: peer ended a TLS message after %d of %d declared bytes", len(m.inBuf), m.inExpected)}
	}

	// All fragments received. Feed reassembled data to TLS.
	if data := m.drainReassembled(); len(data) > 0 {
		if err := m.transport.feedPeerData(data); err != nil {
			return MethodResult{Err: err}
		}
	}

	// Read TLS engine output, waiting for the engine to settle so the whole
	// flight goes out in one EAP message.
	serverData := m.transport.waitServerData()

	// Report a rejected handshake as the failure it is, and report it with its
	// CAUSE. runTLSServer records the engine's error and returns, so from here on
	// the engine produces nothing: without this check waitServerData keeps
	// answering empty, the branch below keeps sending a bare fragment ACK, and a
	// peer whose certificate was refused is ACKed until the session reaper fires
	// 30s later while feedPeerData accumulates everything it sends. Placed before
	// the handshaked branch because a failed handshake never sets that flag, so
	// the alternative report is the "no MSK exists" consequence rather than the
	// certificate error that caused it.
	if err := m.transport.handshakeError(); err != nil {
		failure := fmt.Errorf("eap-tls: TLS handshake failed: %w", err)

		// The engine failed without producing an alert, so there is nothing for the
		// peer to receive and nothing for it to answer. Waiting would leave the
		// exchange to the stale-handshake reaper, which is the regression this
		// handshake-error read removed, so the failure is reported at once.
		if len(serverData) == 0 {
			return MethodResult{Err: failure}
		}

		// The last word is ONE packet, so the alert has to fit one EAP-TLS fragment.
		// A fatal alert is a single TLS record: a 5-octet record header, two octets
		// of payload, and at most 17 octets of AEAD expansion when the TLS 1.3
		// handshake keys are already in force, against an eapTLSFragmentSize of
		// 1024. A flight that does not fit is a state this engine does not produce,
		// and a truncated TLS message tells the peer less than no alert does, so the
		// failure is reported at once instead.
		if len(serverData) > eapTLSFragmentSize {
			return MethodResult{Err: failure}
		}

		// SEND THE ALERT NOW, AND RECORD THE CAUSE NOW. serverData holds the fatal
		// TLS alert the engine produced in this same round, and MethodResult.
		// FinalRequest (eap.go) is the field built for a packet a method owes a peer
		// it has already refused: Session.finalRequest sends it, writes the cause to
		// Session.err in this round, and answers the peer's reply with the
		// EAP-Failure and nothing else.
		//
		// The cause is written HERE rather than on the round that emits EAP-Failure
		// because the PEER decides whether that round ever happens. strongSwan
		// abandons the exchange after the alert, so a cause parked for the next
		// round reached the operator never, and a refused certificate and a dead
		// network read the same
		// (plan/journal/diagnosis-parked-until-a-round-the-peer-may-never-send.md).
		//
		// Returning the alert as MethodResult.Response BESIDE the error puts it
		// nowhere: Session.handleMethod tests Err first and answers with s.failure(),
		// so the Response is discarded and the alert octets never reach the wire.
		//
		// RFC 5216 Section 2.1.3 spends two rounds on this deliberately. The server
		// SHOULD send the alert "so as to allow the peer to inform the user or log
		// the cause of the failure", it "MUST wait for the peer to reply with an
		// EAP-Response packet", and only then "MUST send an EAP-Failure packet and
		// terminate the conversation". stateLastWord is what spends the second
		// round: it answers whatever the peer replies with an EAP-Failure, and it
		// never calls this method again.
		//
		// Ze does not implement the OPTIONAL restart. The section leaves that to the
		// server -- "It is up to the EAP server whether to allow restarts" -- so a
		// reply carrying a fresh client_hello ends the conversation exactly as an
		// empty one does.
		m.startSending(serverData)
		return MethodResult{
			FinalRequest: &Packet{Code: CodeRequest, Type: TypeTLS, TypeData: m.nextFragment()},
			Err:          failure,
		}
	}

	if m.handshaked.Load() {
		// Send the engine's closing flight before concluding. Go's TLS 1.2
		// server writes ChangeCipherSpec and Finished and only THEN returns from
		// HandshakeContext, so those octets are produced in the very round that
		// sets handshaked. Returning Done here dropped the server Finished, the
		// peer waited for it forever, and its MSK stayed zero while ours did
		// not: the two IKEv2 AUTH payloads (RFC 7296 Section 2.16) were then
		// computed over keys the ends did not share. The peer side documents the
		// same ordering in handleTLSRequest; this is its mirror.
		//
		// On TLS 1.3 the protected success result indication rides in that same
		// flight, so the exchange keeps the round count it had before.
		indication, err := m.indicateSuccess()
		if err != nil {
			return MethodResult{Err: err}
		}
		serverData = append(serverData, indication...)

		if len(serverData) > 0 {
			m.startSending(serverData)
			return MethodResult{
				Response: &Packet{Code: CodeRequest, Type: TypeTLS, TypeData: m.nextFragment()},
			}
		}
		m.state = tlsStateDone
		msk, emsk, err := m.deriveKeys()
		if err != nil {
			return MethodResult{Err: err}
		}
		return MethodResult{MSK: msk, emsk: emsk, Done: true}
	}

	// The peer half reports a stall here instead of an ACK (readAndSendTLS,
	// peer.go, errTLSClientStalled). This half MUST NOT. The two branches above
	// already turn every state runTLSServer leaves into an error, so what remains
	// is a defensive path. The ACK also keeps the eapTLSMaxPeerBuffered ceiling
	// reachable. feedPeerData runs BEFORE waitServerData, so an error here ends
	// the exchange on the first message. No second message reaches the ceiling
	// (TestEAPTLSProcessRefusesUnboundedPeerBuffer).
	if len(serverData) == 0 {
		return MethodResult{
			Response: &Packet{Code: CodeRequest, Type: TypeTLS, TypeData: []byte{0}},
		}
	}

	// Start sending (possibly fragmented) server TLS data.
	m.startSending(serverData)
	return MethodResult{
		Response: &Packet{Code: CodeRequest, Type: TypeTLS, TypeData: m.nextFragment()},
	}
}

// indicateSuccess writes the RFC 9190 Section 2.5 protected success result
// indication and returns the ciphertext the TLS record layer produced for it.
// It answers nil on every round but one.
//
// RFC 9190 Section 2.5: "When an EAP-TLS server has successfully processed the
// TLS client Finished and sent its last handshake message (Finished or a
// post-handshake message), it sends an encrypted TLS record with application
// data 0x00. The encrypted TLS record with application data 0x00 is a protected
// success result indication."
//
// THE VERSION TEST READS THE NEGOTIATED VERSION, NOT THE CONFIGURED ONE. The
// section is new against RFC 5216 and "only applies to TLS 1.3", so a TLS 1.2
// exchange must conclude with the bare EAP-Success it concluded with before.
// TestEAPTLS12SendsNoProtectedSuccessIndication (rfc9190_test.go) is that proof:
// it drives a TLS 1.2 flight and asserts the authenticator sends no
// application_data record at all. The interop lab cannot prove it, because ze is
// the EAP PEER in every TLS 1.2 scenario and this function runs on the
// authenticator side. tlsConfig.MinVersion is TLS 1.2 and says nothing about
// what this session settled on.
//
// THE CALLER MUST HAVE OBSERVED m.handshaked, which is what satisfies
// RFC9190-2.5-2, the MUST NOT against sending the indication early. runTLSServer
// stores that flag only after HandshakeContext returns, and Go's TLS 1.3 server
// writes its whole post-handshake flight inside that call: sendSessionTickets is
// invoked from readClientCertificate (crypto/tls/handshake_server_tls13.go),
// which runs before readClientFinished. So a round that sees handshaked has both
// processed the client Finished and sent the last handshake message.
//
// THE RFC 9190 SECTION 2.1.2 NEWSESSIONTICKET IS ALREADY IN THE TRANSPORT WHEN
// THIS RUNS, for that same reason: sendSessionTickets writes its record from
// readClientCertificate, one call before HandshakeContext returns. Process has
// collected it with waitServerData, and the ciphertext this function returns is
// appended to it. Ticket and indication therefore leave in ONE EAP-Request,
// which is the flight RFC 9190 Figure 2 draws, and the exchange keeps the round
// count it had while ze issued no ticket.
//
// It is written ONCE. Step 3 of the procedure says the server "must not send any
// more EAP-Requests and may only send an EAP-Success" after the request carrying
// the indication, so a second write would be a violation rather than a retry.
func (m *tlsMethod) indicateSuccess() ([]byte, error) {
	if m.successIndicated || m.conn == nil {
		return nil, nil
	}
	if m.conn.ConnectionState().Version < tls.VersionTLS13 {
		return nil, nil
	}

	// tls.Conn.Write applies the record layer, so what reaches the transport is
	// the ENCRYPTED record the section asks for. Writing the octet to the
	// transport directly would put a bare 0x00 on the wire and protect nothing.
	if _, err := m.conn.Write(eapTLSSuccessIndication); err != nil {
		return nil, fmt.Errorf("eap-tls: write the RFC 9190 Section 2.5 protected success indication: %w", err)
	}
	m.successIndicated = true

	// The engine goroutine has already returned, so the transport is settled and
	// this collects the record Write just produced without waiting for one.
	return m.transport.waitServerData(), nil
}

// Close releases the TLS engine goroutine Start launched.
//
// runTLSServer parks in eapTLSTransport.Read whenever it has consumed every
// octet the peer sent, and Read returns from that park only after the transport
// is closed. Every exchange that ends before the handshake completes therefore
// strands that goroutine, along with the tls.Conn and the handshake secrets it
// holds. The peer chooses when to stop answering, and it is unauthenticated
// until the exchange finishes, so the count is the peer's to pick.
//
// Idempotent: eapTLSTransport.Close only sets a flag under its mutex. Safe
// before Start, when there is no transport and no goroutine to release.
func (m *tlsMethod) Close() {
	if !m.started.Load() {
		return
	}
	m.transport.shutdown()
}

func (m *tlsMethod) runTLSServer() {
	m.conn = tls.Server(m.transport, m.tlsConfig)
	err := m.conn.HandshakeContext(context.Background())
	if err != nil {
		m.transport.setError(err)
		return
	}
	// Publish the outcome BEFORE the wakeup: handshakeFinished releases a
	// waiter in Process, which reads handshaked to decide the method is done.
	m.handshaked.Store(true)
	m.transport.handshakeFinished()
}

// deriveKeys derives the authenticator's MSK and EMSK from the completed TLS
// connection.
//
// A failed export is an error, never a substitute key. This used to fall back to
// sha256(TLSUnique), which no other implementation computes: the peer derives the
// RFC 5216 MSK, the two keys disagree, and the IKEv2 AUTH payload built from them
// (RFC 7296 Section 2.16) fails to verify with no usable reason. A locally
// invented key is indistinguishable from a real one at the call site, which is
// what makes it dangerous (ai/rules/evidence.md).
func (m *tlsMethod) deriveKeys() (msk, emsk [64]byte, err error) {
	if m.conn == nil {
		return msk, emsk, errors.New("eap-tls: no TLS connection to derive the key material from")
	}
	return exportEAPTLSKeys(m.conn.ConnectionState())
}

// notifyCh sends a non-blocking signal on a buffered channel.
// The channel is a level-style wakeup for a waiter that re-reads all available
// buffered data on each loop, so at most one pending token is ever needed.
//
// This MUST use default (skip only when a token is already queued), NOT
// case <-time.After(0): time.After(0) is essentially always ready, so the
// select would choose at random and drop roughly half of all wakeups even when
// the buffer has space -- permanently parking a Read blocked on <-ch and
// deadlocking the EAP-TLS handshake.
func notifyCh(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default: // A wakeup is already queued; the waiter will observe the latest data.
	}
}

// eapTLSSettleBackstop bounds waitServerData against a TLS engine that neither
// reads, writes, nor returns. It is a BACKSTOP, never the primary signal: the
// engine settles in microseconds through readIdle, finished, closed or err, so a
// fire here means the engine is wedged and the caller is better served by the
// empty answer than by a blocked IKE exchange.
const eapTLSSettleBackstop = 2 * time.Second

// eapTLSTransport implements net.Conn for piping TLS through EAP packets.
//
// It carries a wakeup in each direction. peerCh wakes the TLS engine when EAP
// delivers peer bytes. serverCh wakes the EAP side when the engine produces
// bytes or stops producing them. Both are needed: the EAP side must send the
// engine's whole flight in one EAP message, and it cannot know the flight is
// complete from a buffer snapshot, because an empty buffer reads the same
// whether the engine has finished writing or has not started.
type eapTLSTransport struct {
	mu        sync.Mutex
	peerBuf   []byte
	serverBuf []byte
	peerCh    chan struct{}
	serverCh  chan struct{}
	err       error
	closed    bool

	// readIdle records that the TLS engine is parked in Read with no input
	// available. The engine writes its whole flight before it reads again, so
	// readIdle is the signal that the flight is complete.
	readIdle bool

	// finished records that the TLS engine goroutine has returned. It produces
	// no further output, so a waiter must stop waiting for any.
	finished bool
}

func newEAPTLSTransport() *eapTLSTransport {
	return &eapTLSTransport{
		peerCh:   make(chan struct{}, 1),
		serverCh: make(chan struct{}, 1),
	}
}

// feedPeerData hands the TLS engine octets the peer sent.
//
// It REFUSES data that would grow the unread backlog past
// eapTLSMaxPeerBuffered and returns an error saying so, rather than appending.
// The caller MUST report that error and end the exchange: an engine that has
// stopped reading never drains what is already queued, so continuing would
// accumulate whatever an unauthenticated peer chooses to send
// (ai/rules/evidence.md).
func (t *eapTLSTransport) feedPeerData(data []byte) error {
	t.mu.Lock()
	// Check BEFORE the append, so the refused message is never held at all.
	if grown := len(t.peerBuf) + len(data); grown > eapTLSMaxPeerBuffered {
		buffered := len(t.peerBuf)
		t.mu.Unlock()
		return fmt.Errorf("eap-tls: peer sent %d more bytes with %d still unread by the TLS engine, over the %d byte limit", len(data), buffered, eapTLSMaxPeerBuffered)
	}
	t.peerBuf = append(t.peerBuf, data...)
	// Input is available, so the engine is no longer idle. Clearing this here
	// rather than in Read closes a race: the engine clears it only once it is
	// scheduled, and a waiter that ran first would read the stale idle set by
	// the previous park and return before the engine answered.
	t.readIdle = false
	t.mu.Unlock()
	notifyCh(t.peerCh)
	return nil
}

// handshakeError returns the error the TLS engine goroutine recorded, or nil.
//
// waitServerData settles on a FAILED handshake exactly as readily as on a
// finished flight, and its return value cannot tell the two apart: both can be
// empty. A caller that does not read this therefore treats "the handshake was
// rejected" as "the engine produced nothing this round" and answers with a bare
// fragment ACK forever (ai/rules/evidence.md). This mirrors the peer
// side, which keeps the same error in PeerSession.tlsErr and reports it from
// deriveTLSKeys.
func (t *eapTLSTransport) handshakeError() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.err
}

// waitServerData blocks until the TLS engine settles, then returns everything it
// produced. The engine has settled when it parks in Read with no input, when its
// goroutine has returned, when the transport is closed, or when it failed.
//
// A snapshot of serverBuf cannot answer this question. Reading it without the
// wait returns an empty slice while the engine is still building the flight,
// which the EAP layer then sends as a bare fragment ACK. RFC 5216 Section 2.1.5
// permits that ACK only in answer to a message carrying the M flag, so a peer
// refuses it and the method fails before any TLS record crosses.
func (t *eapTLSTransport) waitServerData() []byte {
	backstop := time.NewTimer(eapTLSSettleBackstop)
	defer backstop.Stop()

	for {
		t.mu.Lock()
		if t.readIdle || t.finished || t.closed || t.err != nil {
			data := t.serverBuf
			t.serverBuf = nil
			t.mu.Unlock()
			return data
		}
		t.mu.Unlock()

		select {
		case <-t.serverCh:
		case <-backstop.C:
			t.mu.Lock()
			data := t.serverBuf
			t.serverBuf = nil
			t.mu.Unlock()
			return data
		}
	}
}

// setError records a failed TLS handshake. The engine goroutine returns on this
// path, so it also marks the engine finished.
func (t *eapTLSTransport) setError(err error) {
	t.mu.Lock()
	t.err = err
	t.finished = true
	t.mu.Unlock()
	notifyCh(t.serverCh)
}

// handshakeFinished marks the TLS engine goroutine as returned. The caller MUST
// publish the handshake outcome (the tlsDone / handshaked flag) BEFORE it calls
// this: the call is the wakeup that lets a waiter observe the outcome.
func (t *eapTLSTransport) handshakeFinished() {
	t.mu.Lock()
	t.finished = true
	t.mu.Unlock()
	notifyCh(t.serverCh)
}

// Read implements net.Conn.Read (called by TLS to read peer data).
func (t *eapTLSTransport) Read(p []byte) (int, error) {
	for {
		t.mu.Lock()
		if len(t.peerBuf) > 0 {
			n := copy(p, t.peerBuf)
			t.peerBuf = t.peerBuf[n:]
			t.readIdle = false
			t.mu.Unlock()
			return n, nil
		}
		if t.closed {
			t.readIdle = false
			t.mu.Unlock()
			return 0, io.EOF
		}
		// The engine is about to block with no input, so it has written
		// everything it can for this flight. Publish that before releasing the
		// lock, then wake the EAP side.
		t.readIdle = true
		t.mu.Unlock()
		notifyCh(t.serverCh)
		<-t.peerCh
	}
}

// Write implements net.Conn.Write (called by TLS to send server data).
func (t *eapTLSTransport) Write(p []byte) (int, error) {
	t.mu.Lock()
	t.serverBuf = append(t.serverBuf, p...)
	t.mu.Unlock()
	notifyCh(t.serverCh)
	return len(p), nil
}

// shutdown releases the TLS engine goroutine and every waiter on this
// transport. Read answers io.EOF once closed is set, and the two wakeups below
// are what lets a parked reader or waiter observe it.
//
// It cannot fail, so it returns nothing: the net.Conn Close below exists only
// to satisfy the interface, and an error return there would make every internal
// caller either check a value that is always nil or suppress it.
//
// Idempotent. Safe to call from any goroutine, and safe to call more than once.
func (t *eapTLSTransport) shutdown() {
	t.mu.Lock()
	t.closed = true
	t.mu.Unlock()
	notifyCh(t.peerCh)
	notifyCh(t.serverCh)
}

// Close implements net.Conn.Close.
func (t *eapTLSTransport) Close() error {
	t.shutdown()
	return nil
}

func (t *eapTLSTransport) LocalAddr() net.Addr  { return eapAddr{} }
func (t *eapTLSTransport) RemoteAddr() net.Addr { return eapAddr{} }

func (t *eapTLSTransport) SetDeadline(deadline time.Time) error {
	return fmt.Errorf("eap-tls: deadlines not supported (got %v)", deadline)
}

func (t *eapTLSTransport) SetReadDeadline(deadline time.Time) error {
	return fmt.Errorf("eap-tls: deadlines not supported (got %v)", deadline)
}

func (t *eapTLSTransport) SetWriteDeadline(deadline time.Time) error {
	return fmt.Errorf("eap-tls: deadlines not supported (got %v)", deadline)
}

type eapAddr struct{}

func (eapAddr) Network() string { return "eap" }
func (eapAddr) String() string  { return "eap" }
