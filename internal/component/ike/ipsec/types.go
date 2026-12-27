// Design: docs/architecture/ike/ipsec-3-data-model.md -- IPsec data model types
// RFC: standards/rfc/short/rfc7296.md -- identity types (Section 3.5), certificate payloads (Section 3.6)
// Related: algorithm_support.go -- the predicates deciding which of these enums a build implements
// Related: config.go -- the parser that fills these types from the config tree

package ipsec

import (
	"net/netip"
	"reflect"
	"strconv"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/core/eap"
	"github.com/ze-software/ze/internal/core/network"
)

const unknownEnum = "unknown"

// EncryptionAlgo represents an IKE/ESP encryption algorithm.
// RFC 7296 Section 3.3.2: Transform Type 1 (Encryption).
type EncryptionAlgo int

const (
	EncryptionUnknown      EncryptionAlgo = iota
	EncryptionAES128                      // AES-CBC-128
	EncryptionAES256                      // AES-CBC-256
	EncryptionAES128GCM                   // AES-GCM-128 with 16-byte ICV
	EncryptionAES256GCM                   // AES-GCM-256 with 16-byte ICV
	EncryptionChaCha20Poly                // ChaCha20-Poly1305 AEAD
	Encryption3DES                        // Triple-DES-CBC (legacy)
	// RFC 5282 Section 7.2 gives AES CCM one Transform ID per ICV size, so the
	// algorithm names the ICV as well as the AES key length.
	EncryptionAES128CCM8  // AES-CCM-128 with 8-byte ICV
	EncryptionAES256CCM8  // AES-CCM-256 with 8-byte ICV
	EncryptionAES128CCM12 // AES-CCM-128 with 12-byte ICV
	EncryptionAES256CCM12 // AES-CCM-256 with 12-byte ICV
	EncryptionAES128CCM16 // AES-CCM-128 with 16-byte ICV
	EncryptionAES256CCM16 // AES-CCM-256 with 16-byte ICV
	// RFC 4303 Section 1: "Integrity-only ESP MUST be offered as a service selection
	// option, e.g., it must be negotiable in SA management protocols". The null cipher
	// (ENCR_NULL) is that option, for an ESP proposal only: an IKE proposal naming it is
	// refused at parse (EncryptionImplemented, RFC 7296 Section 5).
	EncryptionNull
)

// enumeration: gated by TestVocabularyMatchesModel
var encryptionNames = map[EncryptionAlgo]string{
	EncryptionAES128:       "aes128",
	EncryptionAES256:       "aes256",
	EncryptionAES128GCM:    "aes128gcm",
	EncryptionAES256GCM:    "aes256gcm",
	EncryptionChaCha20Poly: "chacha20poly1305",
	Encryption3DES:         "3des",
	EncryptionAES128CCM8:   "aes128ccm8",
	EncryptionAES256CCM8:   "aes256ccm8",
	EncryptionAES128CCM12:  "aes128ccm12",
	EncryptionAES256CCM12:  "aes256ccm12",
	EncryptionAES128CCM16:  "aes128ccm16",
	EncryptionAES256CCM16:  "aes256ccm16",
	EncryptionNull:         "null",
}

var encryptionByName map[string]EncryptionAlgo

func init() {
	encryptionByName = make(map[string]EncryptionAlgo, len(encryptionNames))
	for k, name := range encryptionNames {
		encryptionByName[name] = k
	}
}

func (e EncryptionAlgo) String() string {
	if name, ok := encryptionNames[e]; ok {
		return name
	}
	return unknownEnum
}

// ParseEncryptionAlgo returns the EncryptionAlgo for a YANG enum value.
func ParseEncryptionAlgo(s string) (EncryptionAlgo, bool) {
	a, ok := encryptionByName[s]
	return a, ok
}

// IsAEAD reports whether the algorithm provides integrated authentication
// (no separate integrity algorithm needed for ESP).
// RFC 7296 Section 3.3: AEAD ciphers; when proposing AEAD for ESP,
// INTEG must be NONE.
func (e EncryptionAlgo) IsAEAD() bool {
	// Selects algorithms with integrated authentication; all others are non-AEAD.
	//exhaustive:ignore
	switch e {
	case EncryptionAES128GCM, EncryptionAES256GCM, EncryptionChaCha20Poly:
		return true
	case EncryptionAES128CCM8, EncryptionAES256CCM8,
		EncryptionAES128CCM12, EncryptionAES256CCM12,
		EncryptionAES128CCM16, EncryptionAES256CCM16:
		// RFC 5282 Section 3.2: "AES CCM provides an encrypted ICV", so the transform
		// carries its own integrity and the proposal offers INTEG NONE beside it.
		return true
	case EncryptionUnknown, EncryptionAES128, EncryptionAES256, Encryption3DES, EncryptionNull:
		return false
	}
	return false
}

// IsAESCCM reports whether the algorithm is one of the AES CCM transforms of RFC 5282
// Section 7.2. EncryptionImplementedESP reads it, and that function states why the two
// SA kinds answer differently.
func (e EncryptionAlgo) IsAESCCM() bool {
	// Selects only AES-CCM variants; other algorithms are not CCM.
	//exhaustive:ignore
	switch e {
	case EncryptionAES128CCM8, EncryptionAES256CCM8,
		EncryptionAES128CCM12, EncryptionAES256CCM12,
		EncryptionAES128CCM16, EncryptionAES256CCM16:
		return true
	case EncryptionUnknown, EncryptionAES128, EncryptionAES256,
		EncryptionAES128GCM, EncryptionAES256GCM, EncryptionChaCha20Poly, Encryption3DES,
		EncryptionNull:
		return false
	}
	return false
}

// HashAlgo represents an integrity/PRF algorithm.
// RFC 7296 Section 3.3.2: Transform Type 3 (Integrity).
type HashAlgo int

const (
	HashUnknown HashAlgo = iota
	HashSHA1             // HMAC-SHA-1-96
	HashSHA256           // HMAC-SHA-256-128
	HashSHA384           // HMAC-SHA-384-192
	HashSHA512           // HMAC-SHA-512-256
)

// enumeration: gated by TestVocabularyMatchesModel
var hashNames = map[HashAlgo]string{
	HashSHA1:   "sha1",
	HashSHA256: "sha256",
	HashSHA384: "sha384",
	HashSHA512: "sha512",
}

var hashByName map[string]HashAlgo

func init() {
	hashByName = make(map[string]HashAlgo, len(hashNames))
	for k, name := range hashNames {
		hashByName[name] = k
	}
}

func (h HashAlgo) String() string {
	if name, ok := hashNames[h]; ok {
		return name
	}
	return unknownEnum
}

// parseHashAlgo returns the HashAlgo for a YANG enum value.
func parseHashAlgo(s string) (HashAlgo, bool) {
	a, ok := hashByName[s]
	return a, ok
}

// DHGroup is a Diffie-Hellman group number (RFC 7296 Section 3.3.2:
// Transform Type 4). Valid range: 1-31.
type DHGroup uint8

// ValidDHGroup reports whether g is a recognized DH group.
func ValidDHGroup(g DHGroup) bool {
	return g >= 1 && g <= 31
}

// PFSMode controls Perfect Forward Secrecy for Child SA rekeying.
type PFSMode int

const (
	PFSEnable PFSMode = iota
	PFSDisable
)

var pfsNames = map[PFSMode]string{
	PFSEnable:  "enable",
	PFSDisable: "disable",
}

var pfsByName map[string]PFSMode

func init() {
	pfsByName = make(map[string]PFSMode, len(pfsNames))
	for k, name := range pfsNames {
		pfsByName[name] = k
	}
}

func (p PFSMode) String() string {
	if name, ok := pfsNames[p]; ok {
		return name
	}
	return unknownEnum
}

// parsePFSMode returns the PFSMode for a YANG enum value.
func parsePFSMode(s string) (PFSMode, bool) {
	a, ok := pfsByName[s]
	return a, ok
}

// ESNMode controls Extended Sequence Number (ESN) negotiation for ESP Child SAs.
// RFC 7296 Section 3.3.2: Transform Type 5 (Extended Sequence Numbers).
type ESNMode uint8

const (
	// ESNDisabled offers only No-ESN (Transform ID 0), the zero value and YANG default.
	ESNDisabled ESNMode = iota
	// ESNOptional offers both No-ESN (0) and ESN (1), preferring ESN when both sides permit it.
	ESNOptional
	// ESNRequired offers only ESN (Transform ID 1) and rejects peers that do not select ESN.
	ESNRequired
)

// enumeration: gated by TestVocabularyMatchesModel
var esnModeNames = map[ESNMode]string{
	ESNDisabled: "disabled",
	ESNOptional: "optional",
	ESNRequired: "required",
}

// String returns the YANG enum name for m, or "unknown" for an unrecognized value.
func (m ESNMode) String() string {
	if name, ok := esnModeNames[m]; ok {
		return name
	}
	return unknownEnum
}

// ParseESNMode returns the ESNMode for a YANG enum value.
func ParseESNMode(s string) (ESNMode, bool) {
	for mode, name := range esnModeNames {
		if name == s {
			return mode, true
		}
	}
	return ESNDisabled, false
}

// AuthMode discriminates between PSK and X.509 authentication.
//
// AuthEAPMD5 is the one mode that runs an EAP method establishing no shared
// key. RFC 7296 Section 2.16: "EAP methods that do not establish a shared key
// SHOULD NOT be used, as they are subject to a number of man-in-the-middle
// attacks". It is never a default and no other mode reaches it, so an operator
// holds it only by writing it, and the engine warns once when it is adopted
// (warnKeylessEAPModes, internal/component/ike/engine/eap_auth.go).
type AuthMode uint8

const (
	AuthUnknown AuthMode = iota
	AuthPreSharedSecret
	AuthX509
	AuthEAPTLS
	AuthEAPMSCHAPv2
	AuthEAPMD5
)

// enumeration: gated by TestVocabularyMatchesModel
var authModeNames = map[AuthMode]string{ //nolint:gosec // enum name, not a credential
	AuthPreSharedSecret: "pre-shared-secret",
	AuthX509:            "x509",
	AuthEAPTLS:          "eap-tls",
	AuthEAPMSCHAPv2:     "eap-mschapv2",
	AuthEAPMD5:          "eap-md5",
}

var authModeByName map[string]AuthMode

func init() {
	authModeByName = make(map[string]AuthMode, len(authModeNames))
	for k, name := range authModeNames {
		authModeByName[name] = k
	}
}

func (a AuthMode) String() string {
	if name, ok := authModeNames[a]; ok {
		return name
	}
	return unknownEnum
}

// ParseAuthMode returns the AuthMode for a YANG enum value.
func ParseAuthMode(s string) (AuthMode, bool) {
	m, ok := authModeByName[s]
	return m, ok
}

// ConnectionType controls whether the local side initiates or waits. It is one octet so
// SiteToSitePeer packs it into the tail padding beside Mode (types_size_test.go).
type ConnectionType uint8

const (
	ConnectionInitiate ConnectionType = iota
	ConnectionRespond
)

var connectionTypeNames = map[ConnectionType]string{
	ConnectionInitiate: "initiate",
	ConnectionRespond:  "respond",
}

var connectionTypeByName map[string]ConnectionType

func init() {
	connectionTypeByName = make(map[string]ConnectionType, len(connectionTypeNames))
	for k, name := range connectionTypeNames {
		connectionTypeByName[name] = k
	}
}

func (c ConnectionType) String() string {
	if name, ok := connectionTypeNames[c]; ok {
		return name
	}
	return unknownEnum
}

// parseConnectionType returns the ConnectionType for a YANG enum value.
func parseConnectionType(s string) (ConnectionType, bool) {
	t, ok := connectionTypeByName[s]
	return t, ok
}

// CloseAction determines behavior when the peer closes the IKE SA.
type CloseAction int

const (
	CloseActionNone CloseAction = iota
	CloseActionStart
	CloseActionRestart
)

// enumeration: gated by TestVocabularyMatchesModel
var closeActionNames = map[CloseAction]string{
	CloseActionNone:    "none",
	CloseActionStart:   "start",
	CloseActionRestart: "restart",
}

var closeActionByName map[string]CloseAction

func init() {
	closeActionByName = make(map[string]CloseAction, len(closeActionNames))
	for k, name := range closeActionNames {
		closeActionByName[name] = k
	}
}

func (c CloseAction) String() string {
	if name, ok := closeActionNames[c]; ok {
		return name
	}
	return unknownEnum
}

// parseCloseAction returns the CloseAction for a YANG enum value.
func parseCloseAction(s string) (CloseAction, bool) {
	a, ok := closeActionByName[s]
	return a, ok
}

// DPDAction determines behavior when Dead Peer Detection fires.
type DPDAction int

const (
	DPDActionRestart DPDAction = iota
	DPDActionHold
	DPDActionClear
)

// enumeration: gated by TestVocabularyMatchesModel
var dpdActionNames = map[DPDAction]string{
	DPDActionRestart: "restart",
	DPDActionHold:    "hold",
	DPDActionClear:   "clear",
}

var dpdActionByName map[string]DPDAction

func init() {
	dpdActionByName = make(map[string]DPDAction, len(dpdActionNames))
	for k, name := range dpdActionNames {
		dpdActionByName[name] = k
	}
}

func (d DPDAction) String() string {
	if name, ok := dpdActionNames[d]; ok {
		return name
	}
	return unknownEnum
}

// parseDPDAction returns the DPDAction for a YANG enum value.
func parseDPDAction(s string) (DPDAction, bool) {
	a, ok := dpdActionByName[s]
	return a, ok
}

// KeyExchange is the IKE protocol version.
type KeyExchange int

const (
	KeyExchangeIKEv2 KeyExchange = iota
	KeyExchangeIKEv1
)

var keyExchangeNames = map[KeyExchange]string{
	KeyExchangeIKEv1: "ikev1",
	KeyExchangeIKEv2: "ikev2",
}

var keyExchangeByName map[string]KeyExchange

func init() {
	keyExchangeByName = make(map[string]KeyExchange, len(keyExchangeNames))
	for k, name := range keyExchangeNames {
		keyExchangeByName[name] = k
	}
}

func (k KeyExchange) String() string {
	if name, ok := keyExchangeNames[k]; ok {
		return name
	}
	return unknownEnum
}

// parseKeyExchange returns the KeyExchange for a YANG enum value.
func parseKeyExchange(s string) (KeyExchange, bool) {
	v, ok := keyExchangeByName[s]
	return v, ok
}

// DPDConfig holds Dead Peer Detection parameters.
type DPDConfig struct {
	Action   DPDAction
	Interval uint16
	Timeout  uint16
}

// ESPProposal is a single ESP crypto proposal, ordered by Number.
type ESPProposal struct {
	Number     uint16
	Encryption EncryptionAlgo
	Hash       HashAlgo // zero when encryption is AEAD
	ESN        ESNMode
}

// ESPGroup is a named set of ESP proposals with shared lifetime and PFS settings.
type ESPGroup struct {
	Name        string
	Lifetime    uint32
	LifeBytes   uint64
	LifePackets uint64
	PFS         PFSMode
	Proposals   []ESPProposal
}

// IKEProposal is a single IKE crypto proposal, ordered by Number.
type IKEProposal struct {
	Number     uint16
	Encryption EncryptionAlgo
	Hash       HashAlgo
	DHGroup    DHGroup
	ESN        ESNMode // stored for config symmetry; inert on the wire (RFC 7296 Section 3.3.2)
}

// Equal reports whether two ESP groups are the same, including their proposals. A peer's
// SiteToSitePeer holds the group's NAME, so a peer comparison alone cannot see an operator
// rotating a cipher inside the group the peer points at. peerConfigChanged
// (engine/reconcile.go) asks this as well, because the running session holds the RESOLVED
// group and nothing refreshes it.
//
// Total for the same reason SiteToSitePeer.Equal is: a member added to the group, or to
// ESPProposal, is compared on the day it is added.
func (g ESPGroup) Equal(h ESPGroup) bool {
	return reflect.DeepEqual(g, h)
}

// IKEGroup is a named set of IKE proposals with shared DPD and lifetime settings.
type IKEGroup struct {
	Name        string
	KeyExchange KeyExchange
	Lifetime    uint32
	CloseAction CloseAction
	DPD         DPDConfig
	Proposals   []IKEProposal
}

// Equal reports whether two IKE groups are the same, including their proposals and their
// DPD settings. It answers the same question ESPGroup.Equal answers, for the other half of
// a peer's crypto, and for the same reason: the peer holds a NAME and the running session
// holds the resolved group.
func (g IKEGroup) Equal(h IKEGroup) bool {
	return reflect.DeepEqual(g, h)
}

// CertificateRefs is an ordered list of PKI store names, built once by the
// config parser and never changed after.
type CertificateRefs struct {
	Names []string
}

// List answers the names, and nil for a nil list: no names configured.
func (r *CertificateRefs) List() []string {
	if r == nil {
		return nil
	}
	return r.Names
}

// AuthConfig holds peer authentication settings.
type AuthConfig struct {
	PSK           string // decoded plaintext (only for pre-shared-secret mode)
	LocalID       string
	RemoteID      string
	CACertificate string // PKI store name (x509 and EAP modes)
	// Additions holds the per-peer authentication additions most peers leave
	// unset: the EAP-TLS intermediate certificates and the RFC 4739 second
	// round. It is ONE pointer for both so SiteToSitePeer stays under the
	// hugeParam threshold (TestSiteToSitePeerStaysUnderTheHugeParamThreshold):
	// a pointer per addition pushed the peer to exactly 288 bytes. Nil means the
	// operator configured neither, and parseAuthConfig leaves it nil then, so
	// Equal still compares a bare peer with a bare peer. Read it through
	// Intermediates and SecondRound, which answer for a nil Additions.
	Additions *AuthAdditions
	// Certificate is a PKI store name. X.509 mode uses it, and every EAP mode
	// requires it, because RFC 7296 Section 2.16 makes the responder sign its
	// AUTH with a public key. ValidatePKIRefs enforces that.
	Certificate string

	// RemoteIDType pins the IKE ID type the peer must assert, as the type number
	// from RFC 7296 Section 3.5 (wire.IDType*). Zero means unset, which is the
	// default and keeps the historical behavior of accepting any comparable type.
	//
	// It is ACCEPT-SIDE ONLY. encodeIKEID still derives the type ze SENDS from
	// local-id alone. The reason is that strongSwan refuses an IP value sent as
	// ID_FQDN, and overloading one leaf across both directions would change that.
	RemoteIDType uint8

	// CertificateCount bounds the X.509 certificate chain in BOTH directions:
	// the most ze sends, and the most it accepts before it refuses the message.
	// RFC 7296 Section 3.6 sets the figure at four, and the YANG default is four
	// so an operator who never touches the leaf gets the conformant behavior.
	CertificateCount uint8

	// HashAndURL turns on the Hash and URL certificate encodings of RFC 7296
	// Section 3.6. Ze sends them, advertises HTTP_CERT_LOOKUP_SUPPORTED, and
	// resolves one a peer sends. HashAndURL defaults to FALSE, and that default
	// is a security property rather than a preference.
	//
	// Resolving a received payload means fetching a URL chosen by a peer that is
	// not yet authenticated. With the leaf off, ze advertises nothing. A
	// conforming peer then sends no such payload, and the collection loops drop a
	// non-conforming one. As a result, certurl.go is unreachable.
	HashAndURL bool

	// SessionResumption lets an EAP-TLS exchange with this peer resume an earlier
	// one instead of running a full handshake. The YANG default is true, and
	// parseAuthConfig writes that default, so a config an operator never touched
	// arrives here true.
	//
	// It governs ACCEPTING a resumed session as the authenticator and OFFERING a
	// ticket as the peer, which RFC 9190 Section 2.1.3 leaves to each end. It
	// NEVER governs issuing one: Section 2.1.2 makes that a MUST with no
	// condition attached, so ze sends a NewSessionTicket either way.
	//
	// A zero value means no resumption, which is what ze did before resumption
	// existed and is conformant on its own. Only parseAuthConfig produces an
	// AuthConfig an operator wrote (eap_tls_resumption_wiring_test.go pins that
	// the default reaches both roles as true).
	//
	// It sits BESIDE HashAndURL so it fills the tail padding of that word rather
	// than adding one (TestSiteToSitePeerStaysUnderTheHugeParamThreshold).
	SessionResumption bool

	// CertificateStatusRequest makes a ze EAP-TLS peer check this peer's
	// certificate chain by the OCSP response it staples, on top of the crl check
	// that runs either way.
	//
	// RFC 9190 Section 5.4 puts a MUST on a peer that "uses Certificate Status
	// Requests to check the revocation status of the EAP-TLS server's
	// certificate chain": every CertificateEntry except the trust anchor then
	// needs a valid CertificateStatus, or the handshake aborts. This leaf is what
	// makes ze such a peer, so it also decides whether that MUST binds.
	//
	// The YANG default is FALSE, because turning it on refuses every
	// authenticator that staples nothing, and Section 5.4 makes stapling
	// RECOMMENDED rather than required. It governs the PEER role alone: as the
	// authenticator ze answers a Certificate Status Request whenever the pki
	// certificate it presents carries an ocsp-response, which Section 5.4 makes
	// unconditional.
	//
	// It sits BESIDE SessionResumption and HashAndURL so the three bools share
	// one word (TestSiteToSitePeerStaysUnderTheHugeParamThreshold).
	CertificateStatusRequest bool

	// Mode sits beside the bools above so the five one-octet members and it
	// share one word (TestSiteToSitePeerStaysUnderTheHugeParamThreshold).
	Mode AuthMode

	// CertificateURL is the http URL at which ze's own certificate is published,
	// sent beside the SHA-1 in a Hash and URL CERT payload.
	CertificateURL string

	// CertificateURLAllow widens the fetcher's destination deny list. It is empty
	// by default, leaving loopback, private, link-local and metadata addresses
	// refused.
	CertificateURLAllow []netip.Prefix
}

// Equal reports whether two authentication configurations are the same. It is the ONE
// producer of that answer for the remote-access profile, and SiteToSitePeer.Equal reaches
// the same comparison for a peer through its Auth member. A reload decision therefore
// cannot disagree between a site-to-site peer and the remote-access profile.
//
// The comparison is deliberately structural rather than a list of field names. Every
// scalar field is compared by the `==` below, so a leaf added later is covered the day it
// is added. A leaf that was merely NAMED in a hand-written field list would be inert on
// reload. The operator edits it, the config commits, and `show configuration` agrees. But
// the session never renegotiates, because nothing noticed the change.
//
// reflect.DeepEqual is what makes that total. A hand-written field list is the shape this
// package already got wrong. The peer comparison named six auth fields, and
// remoteAccessEqual used struct equality. The two therefore disagreed about what "changed"
// meant, and a seventh field would have had to be remembered twice. Reload is a cold path,
// because it runs when an operator commits. The reflection therefore costs nothing that
// matters, and healthcheck/config.go and reactor_api.go already take the same trade for
// the same reason.
func (a AuthConfig) Equal(b AuthConfig) bool {
	return reflect.DeepEqual(a, b)
}

// SecondRoundAuth is the RFC 4739 second authentication round of a site-to-site
// peer, one AuthConfig per direction.
//
// RFC 4739 Section 2.1: "The IKE_AUTH phase is considered successful only if all
// the individual authentication exchanges complete successfully."
//
// Local is the credential ze proves in its second round: Mode, PSK, LocalID and
// Certificate. Remote is the credential the peer must prove: Mode, PSK, RemoteID,
// RemoteIDType and CACertificate. Each is nil when its container is absent, and
// a non-nil round always carries Mode pre-shared-secret or x509 (parseSecondRound
// refuses every other mode). Each round's CertificateCount is the peer's own, so
// one chain bound applies to the peer whichever round sends or receives a chain.
type SecondRoundAuth struct {
	Local  *AuthConfig
	Remote *AuthConfig
}

// AuthAdditions is the part of AuthConfig most peers leave unset, behind the one
// AuthConfig.Additions pointer.
type AuthAdditions struct {
	// IntermediateCertificates names PKI store CA entries that an EAP-TLS
	// authenticator adds to path validation of the client chain, beside the
	// intermediates the client sends (RFC 5216 Section 5.3). They are never
	// trust anchors. ValidateIntermediateRefs refuses a name that is missing,
	// that is not a CA certificate, or that is set on a peer not in eap-tls mode.
	// Nil means the operator configured none.
	IntermediateCertificates *CertificateRefs
	// SecondRound holds the RFC 4739 second authentication round, one per
	// direction. Nil means the operator configured no second-round container,
	// which keeps the exchange to one authentication each way.
	SecondRound *SecondRoundAuth
	// AllowedIdentities holds the authorized client certificate identities for
	// an EAP-TLS responder peer (connection-type respond, RFC 5216 Section 5.3).
	// Nil when unset.
	AllowedIdentities []string
	// ServerIdentity holds the expected server certificate identity for an
	// EAP-TLS initiator peer (connection-type initiate, RFC 5216 Section 5.3 /
	// RFC 2818 Section 3.1). Empty when unset.
	ServerIdentity string
}

// Intermediates answers the configured EAP-TLS intermediate certificate names,
// and nil when none are configured.
func (a AuthConfig) Intermediates() []string {
	if a.Additions == nil {
		return nil
	}
	return a.Additions.IntermediateCertificates.List()
}

// AllowedIdentities answers the configured EAP-TLS client identity allow-list,
// and nil when none is configured.
func (a AuthConfig) AllowedIdentities() []string {
	if a.Additions == nil {
		return nil
	}
	return a.Additions.AllowedIdentities
}

// ServerIdentity answers the configured EAP-TLS expected server identity, and
// empty when none is configured.
func (a AuthConfig) ServerIdentity() string {
	if a.Additions == nil {
		return ""
	}
	return a.Additions.ServerIdentity
}

// SecondRound answers the RFC 4739 second round, and nil when none is
// configured.
func (a AuthConfig) SecondRound() *SecondRoundAuth {
	if a.Additions == nil {
		return nil
	}
	return a.Additions.SecondRound
}

// HasSecondRound reports whether the peer configures a second authentication
// round in either direction. Ze announces MULTIPLE_AUTH_SUPPORTED only to a peer
// for which this answers true.
func (a AuthConfig) HasSecondRound() bool {
	rounds := a.SecondRound()
	if rounds == nil {
		return false
	}
	if rounds.Local != nil {
		return true
	}
	return rounds.Remote != nil
}

// DefaultCertificateCount is the X.509 certificate chain bound ze applies when the
// certificate-count leaf is absent. RFC 7296 Section 3.6 names four.
const DefaultCertificateCount uint8 = 4

// CertificateChainLimit reports the configured chain bound, substituting the RFC's
// figure when the leaf is unset. Every consumer reads the bound through this, so a
// zero-valued AuthConfig (a test fixture, a peer parsed before the leaf existed)
// cannot silently mean "no limit" (ai/rules/evidence.md).
func (a AuthConfig) CertificateChainLimit() uint8 {
	if a.CertificateCount == 0 {
		return DefaultCertificateCount
	}
	return a.CertificateCount
}

// SiteToSitePeer is a remote IPsec VPN peer.
type SiteToSitePeer struct {
	Name          string
	IKEGroup      string // reference to IKEGroup.Name
	ESPGroup      string // reference to ESPGroup.Name
	LocalAddress  string
	RemoteAddress string
	Auth          AuthConfig
	VTIBind       string // VTI interface name
	// VirtualIP binds this peer to a remote-access pool, or is nil for an unbound peer.
	// A bound peer MUST send a CFG_REQUEST in IKE_AUTH: Ze answers with a lease and
	// narrows the peer's inner selector to it, or refuses the Child SA (RFC 7296 Section
	// 2.19, RFC 3948 Section 5.1). It is a pointer so the struct stays under the
	// hugeParam size (types_size_test.go); read it through VirtualIPPoolName.
	VirtualIP *VirtualIPBinding
	IfID      uint32 // XFRM if_id for SA binding (must match the XFRM interface)

	// ProhibitNAT rejects translated paths. False preserves the existing NAT-T
	// policy; true also protects MOBIKE address updates with NO_NATS_ALLOWED.
	ProhibitNAT bool

	// DFBit, OuterDSCP and SkipICMPErrorCheck are one octet each and fill the three
	// octets of padding between ProhibitNAT and TrafficSelectors, so they add nothing to
	// the struct's size (types_size_test.go holds it).
	//
	// DFBit is the DF treatment of this peer's outbound tunnel-mode Child SAs, the
	// df-bit leaf. RFC 4301 Section 8.1: "This means that it MUST be possible to
	// configure the implementation's treatment of the DF bit (set, clear, copy from
	// inner header) for each SA." The zero value is dataplane.DFCopy, the option the
	// same section makes mandatory, so a peer that states nothing copies the bit as
	// every peer did before the leaf existed. ValidateOuterHeader refuses a treatment
	// no dataplane can apply.
	DFBit dataplane.DFTreatment

	// OuterDSCP is the DSCP this peer's outbound tunnel-mode Child SAs write into the
	// outer header, the dscp-map leaf: copy (the zero value) or one fixed value.
	// RFC 4301 Section 5.1.2.1 note 5: "If the packet will immediately enter a domain
	// for which the DSCP value in the outer header is not appropriate, that value MUST
	// be mapped to an appropriate value for the domain".
	OuterDSCP dataplane.OuterDSCP

	// SkipICMPErrorCheck is the operator turning the RFC 4301 Section 6.2 ICMP error
	// processing off for this peer's Child SAs: an inbound ICMP error whose own headers
	// match none of the SA's selectors is then dropped without its payload being read,
	// and an outbound ICMP error no SA or SPD entry carries is not mapped to the return
	// SA. Carriage is then decided by the SPD entries alone, which is the RFC's own
	// convention for an administrator who wants no payload inspection.
	//
	// RFC 4301 Section 6.2: "However, not all contexts may require such checks, so it is
	// also necessary to allow a local administrator to configure an implementation to NOT
	// perform such checks." The field is negative so the zero value is the RFC's
	// processing, which the `icmp-error-check` leaf defaults to.
	SkipICMPErrorCheck bool

	// TrafficSelectors is the operator policy RFC 7296 Section 2.9 narrows a peer's
	// proposed TSi/TSr against. An EMPTY slice means "allow everything", which
	// preserves the behavior of every config written before this field existed: such a
	// peer accepts whatever the initiator proposes. It is the load-bearing default,
	// because narrowing an unconfigured peer to the empty set would answer every
	// existing deployment with TS_UNACCEPTABLE.
	TrafficSelectors []TrafficSelectorPolicy

	// Mode is the Child SA encapsulation mode this peer asks for: dataplane.ModeTunnel
	// or dataplane.ModeTransport. RFC 7296 Section 1.3.1: "Except when using this option
	// to negotiate transport mode, all Child SAs will use tunnel mode", so tunnel is the
	// default and it is the RFC's own default rather than a Ze preference.
	Mode uint8

	// ConnectionType sits here, in the tail padding beside Mode, to keep the struct packed.
	ConnectionType ConnectionType

	// TransportRequired records that tunnel mode is unacceptable to this peer.
	//
	// RFC 7296 Section 1.3.1: "If the responder declines the request, the Child SA will
	// be established in tunnel mode. If this is unacceptable to the initiator, the
	// initiator MUST delete the SA." Only the operator knows whether it is unacceptable,
	// so the MUST is conditional on this leaf. It fails SAFE rather than closed on
	// purpose: the default false keeps a declined request as a working tunnel-mode SA,
	// and setting it true is the operator stating that a silent downgrade to tunnel mode
	// is worse than no tunnel at all.
	TransportRequired bool

	// LocalAddressKind records whether LocalAddress is unstated, auto, or an explicit
	// address. It is one octet and fills the single byte of tail padding between
	// TransportRequired and PolicyPriority so SiteToSitePeer stays under the hugeParam
	// threshold (types_size_test.go). Read and update it through LocalSource and
	// SetLocalSource. A respond peer with no local-address parses as SourceAuto with
	// empty LocalAddress so writing auto later leaves the struct equal.
	LocalAddressKind network.SourceKind

	// PolicyPriority is where this peer's SPD entries sit in the operator's ordering of
	// the Security Policy Database. LOWER VALUE MEANS HIGHER PRECEDENCE, in ze and in
	// the kernel (dataplane.PriorityChildSA).
	//
	// RFC 4301 Section 4.4.1: "The ordering requirement arises because entries often
	// will overlap due to the presence of (non-trivial) ranges as values for selectors.
	// Thus, a user or administrator MUST be able to order the entries to express a
	// desired access control policy." The same section binds the management interface:
	// it "MUST support (total) ordering of these entries, as seen via this interface".
	//
	// Every peer took the one constant dataplane.PriorityChildSA before this member
	// existed, so two peers whose selectors overlap reached the kernel at equal rank and
	// the winner was whichever established last. This member is the operator's answer.
	// parseSiteToSitePeer resolves an absent leaf to that same constant, so a peer that
	// states no order installs what it installed before.
	//
	// ValidatePolicyOrder refuses a rank outside 1 to 2147483647 (spdRankMin).
	//
	// It sits LAST on purpose. Mode and TransportRequired above are one octet each, so
	// the struct already carried six octets of tail padding and this member fits inside
	// it. Moved anywhere else it adds eight octets, the struct reaches 288, and every
	// function taking a peer by value crosses the gocritic hugeParam threshold
	// (TestSiteToSitePeerStaysUnderTheHugeParamThreshold holds it).
	PolicyPriority uint32
}

// Equal reports whether two site-to-site peer configurations are the same. It is the ONE
// producer of that answer: peerConfigChanged (engine/reconcile.go) asks it whether a
// reload gave a running session a configuration it is no longer serving, and Changed asks
// it which peers a new config file moved. The two therefore cannot disagree about what
// "changed" means.
//
// The comparison is TOTAL, and that is the point. It subtracts no member, so a member
// added to SiteToSitePeer is compared on the day it is added and the conservative answer,
// which is "this peer changed", is what an unclassified member draws.
//
// The alternative shape is a list of field names, and this package got that shape wrong
// twice over. The reload guard named eight members and this function named a DIFFERENT
// eight, so the two disagreed, and TrafficSelectors, Mode and TransportRequired were in
// neither. An operator narrowed a live peer's traffic selectors, the commit succeeded,
// `show configuration` agreed, and the tunnel kept carrying the prefix the edit removed.
//
// Subtracting a member later is allowed, and it MUST be done by NAME with the reason
// stated here. A member absorbed by a running session without a restart, or one that
// changes on every parse without an operator edit, is a decision somebody made. A member
// nobody thought about is not, and omission MUST NOT be how the two are told apart.
// TestPeerConfigChangedIsFailClosed (engine/reconcile_test.go) walks every member, so a
// member added tomorrow that this comment does not classify reddens that test.
//
// reflect.DeepEqual compares every member, and it follows the *net.IPNet in each
// TrafficSelectorPolicy to the prefix it points at rather than comparing pointers.
// Reload is a cold path, because it runs when an operator commits, so the reflection costs
// nothing that matters. AuthConfig.Equal above takes the same trade for the same reason.
func (p SiteToSitePeer) Equal(q SiteToSitePeer) bool {
	return reflect.DeepEqual(p, q)
}

// LocalSource returns the peer's local-address selection mode and concrete address.
// When LocalAddress is non-empty it takes precedence so existing literal-only test
// structs and interface-filled copies resolve as SourceAddr; an invalid literal returns
// the zero SourceUnstated value without panicking.
func (p SiteToSitePeer) LocalSource() network.SourceAddress {
	if p.LocalAddress != "" {
		addr, err := netip.ParseAddr(p.LocalAddress)
		// refuse-by-default: guards parseSiteToSitePeerWithGroups -- malformed text returns SourceUnstated without panicking.
		if err != nil {
			return network.SourceAddress{}
		}
		src, err := network.SourceAddressFromAddr(addr)
		// refuse-by-default: guards parseSiteToSitePeerWithGroups -- unspecified or zoned text returns SourceUnstated without panicking.
		if err != nil {
			return network.SourceAddress{}
		}
		return src
	}
	// network.SourceKind is defined outside this package; default keeps it safe if extended.
	switch p.LocalAddressKind {
	case network.SourceAuto:
		return network.SourceAddressAuto()
	case network.SourceUnstated, network.SourceListener, network.SourceAddr:
		return network.SourceAddress{}
	default:
		return network.SourceAddress{}
	}
}

// SetLocalSource updates LocalAddressKind and LocalAddress together so the two fields
// stay consistent. SourceAuto and SourceUnstated both clear LocalAddress, so a respond
// peer with no local-address and one with local-address auto produce equal structs.
func (p *SiteToSitePeer) SetLocalSource(src network.SourceAddress) {
	// network.SourceKind is defined outside this package; default keeps it safe if extended.
	switch src.Kind() {
	case network.SourceAddr:
		if src.IsAddr() {
			p.LocalAddressKind = network.SourceAddr
			p.LocalAddress = src.Addr().String()
			return
		}
		p.LocalAddressKind = network.SourceUnstated
		p.LocalAddress = ""
	case network.SourceAuto:
		p.LocalAddressKind = network.SourceAuto
		p.LocalAddress = ""
	case network.SourceUnstated, network.SourceListener:
		p.LocalAddressKind = network.SourceUnstated
		p.LocalAddress = ""
	default:
		p.LocalAddressKind = network.SourceUnstated
		p.LocalAddress = ""
	}
}

// VirtualIPBinding is a peer's virtual-ip-pool leaf: the pool it leases its inner address
// from.
type VirtualIPBinding struct {
	Pool string
}

// VirtualIPPoolName returns the pool this peer is bound to, or "" for an unbound peer.
func (p *SiteToSitePeer) VirtualIPPoolName() string {
	if p.VirtualIP == nil {
		return ""
	}
	return p.VirtualIP.Pool
}

// EffectiveEAPTLSServerIdentity returns the server identity an initiating
// EAP-TLS peer verifies the authenticator's certificate against: the explicit
// server-identity leaf when set, or remote-address when it is an unambiguous
// multi-label FQDN. Returns empty when neither provides one.
func (p *SiteToSitePeer) EffectiveEAPTLSServerIdentity() string {
	if id := p.Auth.ServerIdentity(); id != "" {
		return id
	}
	if eap.IsUnambiguousFQDN(p.RemoteAddress) {
		return p.RemoteAddress
	}
	return ""
}

// EAPUser is a remote-access EAP user entry.
type EAPUser struct {
	Name        string
	Password    string `json:"-"` //nolint:gosec // decoded plaintext, never serialized
	Certificate string // PKI store name (EAP-TLS only)
}

// VirtualIPPool is one configured `remote-access pool` entry: the ranges a responder
// leases inner addresses from (RFC 7296 Section 2.19) and the DNS servers sent with them.
type VirtualIPPool struct {
	Name   string
	Range  string   // IPv4 CIDR (e.g. "10.10.0.0/24"), optional
	Range6 string   // IPv6 CIDR (e.g. "fd00::/64"), optional
	DNS    []string // DNS servers of either family, split by family on the wire
	// Domain is parsed only so commit can refuse it: RFC 7296 defines no search-domain
	// attribute, so no value set here could reach a client (ValidateRemoteAccess).
	Domain string
}

// RemoteAccessConfig holds EAP-based remote access VPN settings.
type RemoteAccessConfig struct {
	IKEGroup string // reference to IKEGroup.Name
	ESPGroup string // reference to ESPGroup.Name
	Auth     AuthConfig
	// Pools holds every configured pool by name. A respond peer draws from the one its
	// virtual-ip-pool leaf names.
	Pools map[string]VirtualIPPool
	Users map[string]EAPUser
}

// IPsecConfig holds the complete parsed IPsec configuration.
type IPsecConfig struct {
	// Backend is the IPsec dataplane plane selector from `vpn ipsec backend`
	// ("kernel" by default when a `vpn ipsec` block is present, or "vpp" on
	// ze_vpp builds). Empty on EmptyConfig() when no `vpn ipsec` block exists.
	Backend string

	Interface string

	// CookieThreshold is the number of half-open IKE SAs the responder tolerates
	// before an inbound IKE_SA_INIT must answer a COOKIE challenge (RFC 7296
	// Section 2.6). Zero, the YANG default, challenges every inbound initiation.
	CookieThreshold uint32

	ESPGroups    map[string]ESPGroup
	IKEGroups    map[string]IKEGroup
	Peers        map[string]SiteToSitePeer
	RemoteAccess *RemoteAccessConfig

	// Policies are the operator-authored Security Policy Database entries: the
	// BYPASS and DISCARD dispositions of RFC 4301 Section 4.4.1 that no Child SA
	// negotiation produces. Peers above produce the PROTECT entries. An EMPTY map is
	// what every configuration written before the list existed carries, and it
	// installs nothing (spd_policy.go).
	Policies map[string]SPDPolicy

	// Unmatched is the disposition of the catch-all entry installed LAST in the
	// SPD, so that a packet no other entry names still meets one (RFC 4301 Section
	// 5: "If no policy is found in the SPD that matches a packet ... the packet MUST
	// be discarded"). It is SPActionDiscard or SPActionBypass. The parser writes
	// SPActionDiscard for an absent leaf inside `vpn ipsec` (EmptyConfig writes
	// SPActionBypass when there is no such block), so the SPAction zero value
	// (PROTECT) never reads as a disposition the operator did not write
	// (ai/rules/principles.md).
	Unmatched dataplane.SPAction

	// UnmatchedByDefault is true when `vpn ipsec` exists and its `unmatched` leaf
	// does not, so Unmatched holds the YANG default rather than the operator's word.
	// It is a GUARD: the commit check refuses a configuration that would turn the
	// discard catch-all on while this is true (refuseImplicitDiscard,
	// engine/unmatched.go). Its zero value, false, is what EmptyConfig and a written
	// leaf carry, and both answer "nothing to refuse".
	UnmatchedByDefault bool

	// ApplicationOverride is the administrator's answer to RFC 4301 Section 4.4.1:
	// whether a user or application may override Ze's SPD with a per-socket policy.
	// The parser writes ApplicationOverrideDeny for an absent leaf inside `vpn ipsec`,
	// and EmptyConfig writes ApplicationOverrideAllow, because a box with no `vpn
	// ipsec` block holds no SPD boundary to guard. The zero value is
	// ApplicationOverrideUnspecified, which the apply refuses (engine
	// application_override.go), so a configuration built by hand names one.
	ApplicationOverride ApplicationOverride
}

// ApplicationOverride is the value of `vpn ipsec application-override`.
type ApplicationOverride uint8

const (
	// ApplicationOverrideUnspecified is the zero value: nobody chose. It is never a
	// disposition, and the apply refuses it.
	ApplicationOverrideUnspecified ApplicationOverride = iota
	// ApplicationOverrideDeny refuses every per-socket IPsec policy in Ze's network
	// namespace except the one Ze's own ESP form reader sets.
	ApplicationOverrideDeny
	// ApplicationOverrideAllow leaves per-socket IPsec policies to Linux's own
	// CAP_NET_ADMIN check.
	ApplicationOverrideAllow
)

// applicationOverrideNames is the one declaration of each value's config word.
var applicationOverrideNames = [...]string{
	ApplicationOverrideUnspecified: "unspecified",
	ApplicationOverrideDeny:        "deny",
	ApplicationOverrideAllow:       "allow",
}

// String answers the config word. A value outside the declared set is a Ze defect,
// and is named with its number rather than passed off as a declared value.
func (o ApplicationOverride) String() string {
	if int(o) < len(applicationOverrideNames) {
		return applicationOverrideNames[o]
	}
	return "invalid-application-override-" + strconv.Itoa(int(o))
}

// Changed returns the peer names whose configuration differs between
// the old config and c. Includes added, removed, and modified peers,
// including peers whose referenced ESPGroup or IKEGroup changed (such as
// a proposal's ESN mode, cipher, or lifetime).
// The special name "remote-access" is included if the remote-access
// config or its referenced ESPGroup/IKEGroup changed. The special name
// "backend" is included if the dataplane backend changed, and every
// surviving peer is included because switching backends restarts every
// tunnel.
func (c *IPsecConfig) Changed(old *IPsecConfig) []string {
	if old == nil && c == nil {
		return nil
	}

	var changed []string
	oldBackend := ""
	if old != nil {
		oldBackend = old.Backend
	}
	newBackend := ""
	if c != nil {
		newBackend = c.Backend
	}
	backendChanged := oldBackend != newBackend
	if backendChanged {
		changed = append(changed, "backend")
	}

	oldPeers := make(map[string]SiteToSitePeer)
	if old != nil {
		oldPeers = old.Peers
	}
	newPeers := make(map[string]SiteToSitePeer)
	if c != nil {
		newPeers = c.Peers
	}

	for name := range oldPeers {
		if _, ok := newPeers[name]; !ok {
			changed = append(changed, name)
		}
	}

	for name := range newPeers {
		oldPeer, ok := oldPeers[name]
		if !ok {
			changed = append(changed, name)
			continue
		}
		if backendChanged {
			changed = append(changed, name)
			continue
		}
		newPeer := newPeers[name]
		if !oldPeer.Equal(newPeer) {
			changed = append(changed, name)
			continue
		}
		if espGroupChanged(old, c, newPeer.ESPGroup) {
			changed = append(changed, name)
			continue
		}
		if ikeGroupChanged(old, c, newPeer.IKEGroup) {
			changed = append(changed, name)
		}
	}

	oldRemote := oldRA(old)
	newRemote := oldRA(c)
	raChanged := !remoteAccessEqual(oldRemote, newRemote)
	if !raChanged {
		if newRemote != nil {
			if espGroupChanged(old, c, newRemote.ESPGroup) {
				raChanged = true
			}
			if ikeGroupChanged(old, c, newRemote.IKEGroup) {
				raChanged = true
			}
		}
	}
	if backendChanged {
		if oldRemote != nil {
			raChanged = true
		}
		if newRemote != nil {
			raChanged = true
		}
	}
	if raChanged {
		changed = append(changed, "remote-access")
	}

	return changed
}

func espGroupChanged(old, cur *IPsecConfig, name string) bool {
	if name == "" {
		return false
	}
	oldG, oldOK := lookupESPGroup(old, name)
	newG, newOK := lookupESPGroup(cur, name)
	if oldOK != newOK {
		return true
	}
	if !oldOK {
		return false
	}
	return !oldG.Equal(newG)
}

func ikeGroupChanged(old, cur *IPsecConfig, name string) bool {
	if name == "" {
		return false
	}
	oldG, oldOK := lookupIKEGroup(old, name)
	newG, newOK := lookupIKEGroup(cur, name)
	if oldOK != newOK {
		return true
	}
	if !oldOK {
		return false
	}
	return !oldG.Equal(newG)
}

func lookupESPGroup(cfg *IPsecConfig, name string) (ESPGroup, bool) {
	if cfg == nil {
		return ESPGroup{}, false
	}
	g, ok := cfg.ESPGroups[name]
	return g, ok
}

func lookupIKEGroup(cfg *IPsecConfig, name string) (IKEGroup, bool) {
	if cfg == nil {
		return IKEGroup{}, false
	}
	g, ok := cfg.IKEGroups[name]
	return g, ok
}

func oldRA(cfg *IPsecConfig) *RemoteAccessConfig {
	if cfg == nil {
		return nil
	}
	return cfg.RemoteAccess
}

func remoteAccessEqual(a, b *RemoteAccessConfig) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if a.IKEGroup != b.IKEGroup || a.ESPGroup != b.ESPGroup {
		return false
	}
	if !a.Auth.Equal(b.Auth) {
		return false
	}
	// Every pool is compared whole, so a DNS or range edit on any pool is a change.
	if !reflect.DeepEqual(a.Pools, b.Pools) {
		return false
	}
	if len(a.Users) != len(b.Users) {
		return false
	}
	for name, au := range a.Users {
		bu, ok := b.Users[name]
		if !ok || au.Password != bu.Password || au.Certificate != bu.Certificate {
			return false
		}
	}
	return true
}
