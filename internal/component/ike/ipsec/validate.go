// Design: docs/architecture/ike/ipsec-3-data-model.md -- IPsec cross-reference validation
// RFC: standards/rfc/short/rfc7296.md -- Section 2.16, EAP responder public-key authentication
// Related: identity.go -- the remote-id-type name-to-number mapping these checks read

package ipsec

import (
	"crypto/x509"
	"fmt"
	"maps"
	"math"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/eap"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// IsEAPMode reports whether an auth mode runs the EAP exchange. RFC 7296
// Section 2.16 puts an extra obligation on these modes, so several layers need
// to ask the question.
//
// Every EAP mode is here, including the one whose method establishes no shared
// key. Section 2.16 obliges the responder to authenticate itself with a
// public-key signature whichever method runs, and ValidatePKIRefs reads this
// answer to demand the certificate and the trust anchor that carry it.
func IsEAPMode(mode AuthMode) bool {
	return mode == AuthEAPMSCHAPv2 || mode == AuthEAPTLS || mode == AuthEAPMD5
}

// IsEAPPasswordMode reports whether an auth mode runs an EAP method whose
// credential is the password an operator configured.
//
// RFC 3748 Section 5.4 makes MD5-Challenge the CHAP exchange of RFC 1994, whose
// "secret" is that password. MS-CHAPv2 hashes the same value into the NT
// password hash. One credential therefore serves both methods.
//
// Five layers ask which modes carry that credential. parseEAPUser and
// parseAuthConfig read the leaves. ValidateRemoteAccess refuses an empty one.
// engine.eapMethodConfig builds the authenticator's method from it, and
// engine.startEAPExchange builds the peer's. Each layer held its own copy of the
// list until 2026-09-01, so a sixth password method needed five edits
// (ai/rules/principles.md).
//
// EAP-TLS is not one of these: it authenticates with a certificate.
// Pre-shared-secret is not one either. parseAuthConfig reads the same leaf for
// it, but no EAP exchange runs there, so nothing else asks this question of it.
func IsEAPPasswordMode(mode AuthMode) bool {
	// Only password-based EAP methods use this credential; other modes do not.
	//exhaustive:ignore
	switch mode {
	case AuthEAPMSCHAPv2, AuthEAPMD5:
		return true
	case AuthUnknown, AuthPreSharedSecret, AuthX509, AuthEAPTLS:
		return false
	}
	return false
}

// rdnAttributes are the X.500 attribute names an operator writes at the head of a
// distinguished name. RFC 4514 Section 3 gives the short forms, and OpenSSL and
// strongSwan add a few more.
var rdnAttributes = map[string]bool{
	"c": true, "cn": true, "dc": true, "e": true, "emailaddress": true,
	"g": true, "gn": true, "l": true, "o": true, "ou": true,
	"postalcode": true, "serialnumber": true, "sn": true, "st": true,
	"street": true, "t": true, "uid": true,
}

// IsDistinguishedName reports whether an identity value is written as an X.500
// distinguished name. The test is the FIRST relative distinguished name: an attribute
// name from rdnAttributes, then an equals sign. A value such as "gw=1" is not one, so an
// opaque key id that happens to hold an equals sign still passes.
//
// It is exported because the engine's identity classifier must make the SAME reading as
// the commit-time validator. Two independent notions of "this value is a DN" would let a
// config commit on one reading and then be compared under the other
// (ai/rules/evidence.md).
func IsDistinguishedName(value string) bool {
	return distinguishedName(value)
}

func distinguishedName(value string) bool {
	head, _, found := strings.Cut(value, "=")
	if !found {
		return false
	}
	return rdnAttributes[strings.ToLower(strings.TrimSpace(head))]
}

// IsDistinguishedNameSubtree reports whether an identity value names a distinguished-name
// SUB-TREE rather than one complete distinguished name.
//
// RFC 4301 Section 4.4.3.1: "an entry may encompass a group of peers by specifying a
// sub-tree, e.g., an entry of the form "C = US, SP = MA" might be used to match all DNs
// that contain these two attributes as the top two Relative Distinguished Names (RDNs)."
//
// The section leaves the syntax to the implementation: "The specific syntax used by an
// implementation to accommodate sub-tree matching for distinguished names, domain names
// or RFC 822 e-mail addresses is a local matter." Ze writes the sub-tree as the RFC 4514
// rendering of its top RDNs with the RDN separator in front: ",ST=MA,C=US". RFC 4514
// renders the most significant RDN LAST, so the top of the tree is the TAIL of the string
// and a sub-tree is a suffix of every member.
//
// The leading separator is what makes the comparison land on an RDN boundary, and it is
// the same shape the other two name types take: a domain sub-tree leads with the label
// separator (".example.com") and a mail sub-tree with the local-part separator
// ("@example.com"). IdentitySubtree reads all three.
func IsDistinguishedNameSubtree(value string) bool {
	rest, found := strings.CutPrefix(value, ",")
	return found && distinguishedName(rest)
}

// IdentitySubtree reports whether an identity value names a sub-tree of peers rather than
// one peer, for any of the three name types RFC 4301 Section 4.4.3.1 gives a sub-tree
// form: a domain name, an RFC 822 mail address, and a distinguished name.
//
// It is exported because two surfaces must make the SAME reading. remoteIDMatches
// (engine/remote_id.go) admits a set of peers when it is true, and ValidateIdentities
// refuses a local-id when it is true, because ze SENDS local-id verbatim as ID_FQDN and a
// pattern names no identity a peer can verify.
//
// ID_KEY_ID is deliberately outside it. Section 4.4.3.1: "For this name type, only
// exact-match syntax MUST be supported (since there is no explicit structure for this ID
// type)." remoteIDMatches keeps its KEY_ID arm exact whatever this reports.
func IdentitySubtree(value string) bool {
	if strings.HasPrefix(value, ".") || strings.HasPrefix(value, "@") {
		return len(value) > 1
	}
	return IsDistinguishedNameSubtree(value)
}

// IsAddressRange reports whether an identity value names a range of addresses rather than
// one address.
//
// RFC 4301 Section 4.4.3.1: "For IPv4 and IPv6 addresses, the same address range syntax
// used for SPD entries MUST be supported." An SPD entry in ze writes its addresses as a
// zt:ip-prefix (the traffic-selector prefix leaves of ze-ipsec-conf.yang), so a CIDR
// prefix is that syntax and a PAD entry takes the same form.
func IsAddressRange(value string) bool {
	_, err := netip.ParsePrefix(value)
	return err == nil
}

// ValidateIdentities refuses a local-id that no IKE_AUTH can ever satisfy.
//
// A distinguished-name LOCAL-id is still refused. encodeIKEID derives the type ze sends
// from the shape of the value, and it has no ID_DER_ASN1_DN branch. It would therefore
// send the literal text as ID_FQDN, and a peer expecting a distinguished name refuses
// that. Ze cannot deliver what the config asks for, so the config does not commit
// (ai/rules/protocol.md).
//
// A distinguished-name REMOTE-id is now accepted. The refusal that used to cover it was
// lifted in the same change that gave the engine the capability. RFC 7296 Section 4
// requires it be possible to configure ze to accept a PKIX certificate "where the ID
// passed is any of ID_KEY_ID, ID_FQDN, ID_RFC822_ADDR, or ID_DER_ASN1_DN". assertedIdentity
// now renders the asserted DER in RFC 4514 form for the policy comparison.
// certificateCarriesIdentity then binds it against the certificate's own RawSubject with
// bytes.Equal, which is exact and needs no canonical text form at all. The objection this
// function used to record was correct about comparing a DN with operator TEXT and does not
// reach the certificate comparison.
func (c *IPsecConfig) ValidateIdentities() error {
	for name := range c.Peers {
		auth := c.Peers[name].Auth
		local := identityLeaf{leaf: "local-id", value: auth.LocalID}
		remote := identityLeaf{leaf: "remote-id", value: auth.RemoteID}
		if err := validateIdentityLeaves(name, local, remote, auth.RemoteIDType); err != nil {
			return err
		}
	}
	return nil
}

// identityLeaf is one identity value with the config path an error names for it.
type identityLeaf struct{ leaf, value string }

// validateIdentityLeaves applies the identity rules to the identity ze asserts
// (local) and the identity the peer must assert (remote). ValidateIdentities runs
// it over local-id and remote-id, and ValidateSecondRounds over the id leaves of
// the RFC 4739 second round, so both rounds meet one set of rules.
func validateIdentityLeaves(name string, local, remote identityLeaf, remoteIDType uint8) error {
	// RFC 7296 Section 3.5, ID_FQDN: "The string MUST NOT contain any terminators
	// (e.g., NULL, CR, etc.)." Section 3.5, ID_RFC822_ADDR: "The string MUST NOT
	// contain any terminators."
	//
	// THE CHECK IS PER ID TYPE, because the prohibition is. Section 3.5 states it
	// for ID_FQDN and repeats it for ID_RFC822_ADDR, and those two alone. ID_KEY_ID
	// is "an opaque octet stream", and ID_DER_ASN1_DN is "the binary Distinguished
	// Encoding Rules (DER) encoding" -- binary forms in which a control octet is
	// ordinary content, not a terminator.
	//
	// Applying the string rule to every type refused at COMMIT a key-id the wire
	// path accepts on receipt (refuseIDTerminators, engine/remote_id.go, gates on
	// the same two types). Two gates over one obligation disagreeing means one of
	// them is wrong, and Section 3.5 says which: the config gate was.
	//
	// local-id needs no type test. encodeIKEID (engine/auth.go) derives the type ze
	// SENDS from the value's shape, and it has exactly two branches: an IP address,
	// or ID_FQDN. So a local-id is always one of the two types the prohibition
	// covers, or an address in which a terminator cannot appear.
	//
	// Both refusals land at COMMIT rather than at encode time. encodeIKEID would put
	// local-id on the wire verbatim, and a silent repair there would send an identity
	// the operator never wrote (ai/rules/protocol.md). remote-id is checked
	// for the same reason from the other direction: a conformant peer can never
	// assert an ID_FQDN or ID_RFC822_ADDR holding a terminator, so such a remote-id
	// matches nothing and the tunnel would fail authentication with no stated cause.
	checked := []identityLeaf{local}
	if remoteIDIsTerminatorFree(remoteIDType) {
		checked = append(checked, remote)
	}
	for _, id := range checked {
		if c, found := IDTerminator(id.value); found {
			return fmt.Errorf(
				"ipsec peer %q: %s %q contains the terminator octet %#02x, and RFC 7296 "+
					"Section 3.5 forbids a terminator in an ID_FQDN or ID_RFC822_ADDR "+
					"string. Remove the control character",
				name, id.leaf, id.value, c)
		}
	}
	if distinguishedName(local.value) {
		return fmt.Errorf(
			"ipsec peer %q: %s %q is a distinguished name, and ze sends the identity "+
				"type derived from the value's shape, which has no ID_DER_ASN1_DN form. "+
				"Set it to an address, an FQDN, a mail address, or a key id",
			name, local.leaf, local.value)
	}
	// A local-id names the ONE identity ze asserts, so a PAD pattern cannot stand
	// there. remote-id takes a sub-tree or an address range to admit a SET of peers
	// (RFC 4301 Section 4.4.3.1), and encodeIKEID (engine/auth.go) would put the
	// pattern text on the wire verbatim as ID_FQDN. The peer would then compare a
	// literal ".example.com" against its own expectation and refuse the tunnel with
	// no stated cause, so the config does not commit (ai/rules/protocol.md).
	if IdentitySubtree(local.value) || IsAddressRange(local.value) {
		return fmt.Errorf(
			"ipsec peer %q: %s %q names a set of identities, and ze asserts exactly "+
				"one. A sub-tree and an address range belong in %s. "+
				"Set %s to a single address, FQDN, mail address, or key id",
			name, local.leaf, local.value, remote.leaf, local.leaf)
	}
	return nil
}

// spdRankMin and spdRankMax bound an SPD rank: a peer's policy-priority and the order
// of an operator entry (ze-ipsec-conf.yang, range "1..2147483647" on both leaves).
// TestSPDRankBoundsMatchTheYANGRanges holds the two declarations together.
//
// No rank is reserved for IKE: the IKE exchange is exempt on Ze's own IKE sockets
// (dataplane.BypassIKESocket), which the kernel consults before any SPD entry.
//
// Zero is refused for two reasons. The engine reads a zero PolicyPriority as "no rank
// stated" and installs dataplane.PriorityChildSA instead (childPairPolicy,
// engine/child.go), so a 0 that reached it would install at 2000, not where the
// operator ranked it. And the kernel resolves equal priorities by insertion order, so
// a 0 ties with every policy another tool installs without a priority.
//
// The ceiling keeps every rank inside what each dataplane carries (vppPriority holds
// an int32) and below the catch-all entries (dataplane.PriorityUnmatched).
const (
	spdRankMin = 1
	spdRankMax = math.MaxInt32
)

// spdRankValid reports whether rank is inside the SPD rank range.
func spdRankValid(rank uint32) bool {
	if rank < spdRankMin {
		return false
	}
	return rank <= spdRankMax
}

// ValidatePolicyOrder refuses a peer whose SPD rank is outside the SPD rank range.
//
// RFC 4301 Section 4.4.1 requires the ordering: "Thus, a user or administrator MUST be
// able to order the entries to express a desired access control policy." It orders the
// entries of ONE database, in the range spdRankMin documents.
//
// The YANG range refuses the same values. This check is its pair for a peer that
// reached the engine without the schema: parseSiteToSitePeer resolves an absent leaf
// to dataplane.PriorityChildSA, so a parsed config carries a 0 only when the leaf was
// written as 0 and the schema did not run.
func (c *IPsecConfig) ValidatePolicyOrder() error {
	for name := range c.Peers {
		priority := c.Peers[name].PolicyPriority
		if spdRankValid(priority) {
			continue
		}
		return fmt.Errorf(
			"ipsec peer %q: policy-priority %d is not a rank. A rank runs from %d to %d, "+
				"and the lowest is searched first. Set a rank in that range: "+
				"set vpn ipsec site-to-site peer %s policy-priority <rank>",
			name, priority, spdRankMin, spdRankMax, name)
	}
	return nil
}

// ValidateIntermediateRefs checks every peer's intermediate-certificate list:
// each name MUST be a ca entry of the PKI store holding a CA certificate, and
// the list MUST sit on a peer in eap-tls mode, the only mode that reads it.
//
// caCert answers the certificate of the named PKI ca entry, or nil when the
// entry holds none. A name the candidate PKI section does not define never
// reaches here: the leaf-list carries `ze:reference "pki-ca"`
// (ze-ipsec-conf.yang), which every commit door checks before this plugin
// verify runs.
//
// RFC 5216 Section 5.3: "either it will need to be pre-configured with the
// necessary intermediate certificates to complete path validation or it will
// rely on the EAP-TLS peer to provide this information". An entry that holds
// no certificate, or a certificate that cannot sign another, completes no path,
// so the config is refused here rather than read as a working pre-configuration
// (ai/rules/protocol.md). The EAP core refuses a non-CA certificate too
// (parseIntermediateCAs, internal/core/eap/client_chain.go).
func (c *IPsecConfig) ValidateIntermediateRefs(caCert func(string) *x509.Certificate) error {
	for name := range c.Peers {
		peer := c.Peers[name]
		if len(peer.Auth.Intermediates()) == 0 {
			continue
		}
		if peer.Auth.Mode != AuthEAPTLS {
			return fmt.Errorf(
				"ipsec peer %q: intermediate-certificate is read only in eap-tls mode, where it completes the client chain, "+
					"and this peer uses %s; remove authentication intermediate-certificate or set authentication mode eap-tls",
				name, peer.Auth.Mode)
		}
		for _, ref := range peer.Auth.Intermediates() {
			cert := caCert(ref)
			if cert == nil {
				return fmt.Errorf(
					"ipsec peer %q: intermediate-certificate %q: certificate not found in that PKI ca entry, "+
						"so it completes no path; set pki ca %s certificate <pem>, or remove it from the list",
					name, ref, ref)
			}
			if !cert.BasicConstraintsValid {
				return intermediateNotCA(name, ref, cert)
			}
			if !cert.IsCA {
				return intermediateNotCA(name, ref, cert)
			}
		}
	}
	return nil
}

// intermediateNotCA is ValidateIntermediateRefs' refusal of a certificate that
// cannot issue another.
func intermediateNotCA(peer, ref string, cert *x509.Certificate) error {
	return fmt.Errorf(
		"ipsec peer %q: intermediate-certificate %q holds %q, which is not a CA certificate, "+
			"so it cannot issue a certificate on the client's path; name the CA that issued the client certificate instead",
		peer, ref, cert.Subject.String())
}

const (
	eapTLSPeerPrefix         = "ipsec peer "
	eapTLSVerbSet            = command.VerbSet
	eapTLSVerbDelete         = command.VerbDelete
	eapTLSAllowedPath        = "authentication allowed-identities"
	eapTLSAllowedSetTail     = "authentication allowed-identities <identity>"
	eapTLSServerIdentityPath = "authentication server-identity"
	eapTLSServerSetTail      = "authentication server-identity <hostname-or-ip>"
)

func eapTLSPeerCmd(verb, name, tail string) string {
	var tb textbuf.Buffer
	return tb.Str(verb).Str(" vpn ipsec site-to-site peer ").Str(name).Str(" ").Str(tail).String()
}

func eapTLSPeerProblem(name, rest string) string {
	var tb textbuf.Buffer
	return tb.Str(eapTLSPeerPrefix).Quoted(name).Str(" ").Str(rest).String()
}

// ValidateEAPTLSIdentities enforces RFC 5216 Section 5.3 fail-closed identity
// constraints on every site-to-site peer: responder eap-tls peers require
// allowed-identities, initiator eap-tls peers require server-identity or an
// unambiguous FQDN remote-address, and neither leaf is permitted on the wrong
// connection-type or on a non-eap-tls mode.
func (c *IPsecConfig) ValidateEAPTLSIdentities() error {
	for _, name := range slices.Sorted(maps.Keys(c.Peers)) {
		peer := c.Peers[name]
		if err := ValidatePeerEAPTLSIdentity(name, &peer); err != nil {
			return err
		}
	}
	return nil
}

// ValidatePeerEAPTLSIdentity checks one site-to-site peer's EAP-TLS certificate
// identity policy against RFC 5216 Section 5.3 and RFC 2818 Section 3.1.
// Returns nil when the peer is valid, or an operator error naming the peer,
// reason, and exact fix command when it is not.
func ValidatePeerEAPTLSIdentity(name string, peer *SiteToSitePeer) *opererr.Error {
	if peer.Auth.Mode != AuthEAPTLS {
		return validateNonEAPTLSIdentity(name, peer)
	}
	switch peer.ConnectionType {
	case ConnectionRespond:
		return validateResponderEAPTLSIdentity(name, peer)
	case ConnectionInitiate:
		return validateInitiatorEAPTLSIdentity(name, peer)
	default:
		// Open-set guard for a ConnectionType constructed outside parseSiteToSitePeer.
		var problem textbuf.Buffer
		problem.Str(eapTLSPeerPrefix).Quoted(name).Str(" has unsupported connection-type ").Uint8(uint8(peer.ConnectionType))
		return opererr.New(
			problem.String(),
			"eap-tls certificate identity authorization requires connection-type initiate or respond",
			eapTLSPeerCmd(eapTLSVerbSet, name, "connection-type initiate"),
		)
	}
}

func validateNonEAPTLSIdentity(name string, peer *SiteToSitePeer) *opererr.Error {
	if len(peer.Auth.AllowedIdentities()) > 0 {
		var problem textbuf.Buffer
		problem.Str(eapTLSPeerPrefix).Quoted(name).Str(" sets authentication allowed-identities in ").Str(peer.Auth.Mode.String()).Str(" mode")
		return opererr.New(
			problem.String(),
			"allowed-identities authorizes EAP-TLS client certificates (RFC 5216 Section 5.3) and is read only in eap-tls mode",
			eapTLSPeerCmd(eapTLSVerbDelete, name, eapTLSAllowedPath),
		)
	}
	if peer.Auth.ServerIdentity() != "" {
		var problem textbuf.Buffer
		problem.Str(eapTLSPeerPrefix).Quoted(name).Str(" sets authentication server-identity in ").Str(peer.Auth.Mode.String()).Str(" mode")
		return opererr.New(
			problem.String(),
			"server-identity verifies EAP-TLS server certificates (RFC 5216 Section 5.3 / RFC 2818 Section 3.1) and is read only in eap-tls mode",
			eapTLSPeerCmd(eapTLSVerbDelete, name, eapTLSServerIdentityPath),
		)
	}
	return nil
}

func validateResponderEAPTLSIdentity(name string, peer *SiteToSitePeer) *opererr.Error {
	if peer.Auth.ServerIdentity() != "" {
		return opererr.New(
			eapTLSPeerProblem(name, "sets authentication server-identity with connection-type respond"),
			"server-identity is read only when Ze initiates as the EAP-TLS peer (connection-type initiate); a responding authenticator authorizes clients with allowed-identities",
			eapTLSPeerCmd(eapTLSVerbDelete, name, eapTLSServerIdentityPath),
		)
	}
	allowed := peer.Auth.AllowedIdentities()
	if len(allowed) == 0 {
		return opererr.New(
			eapTLSPeerProblem(name, "uses eap-tls with connection-type respond and has no allowed-identities"),
			"RFC 5216 Section 5.3 requires an EAP-TLS authenticator to authorize client certificate identities; without allowed-identities any certificate issued by ca-certificate would be accepted (use \"*\" alone to opt in explicitly)",
			eapTLSPeerCmd(eapTLSVerbSet, name, eapTLSAllowedSetTail),
		)
	}
	hasWildcardAny := false
	for _, entry := range allowed {
		parsed, err := eap.ParseAllowedIdentity(entry)
		if err != nil {
			var problem textbuf.Buffer
			problem.Str(eapTLSPeerPrefix).Quoted(name).Str(" has invalid authentication allowed-identities entry ").Quoted(entry)
			return opererr.Wrap(
				err,
				problem.String(),
				"each allowed-identities entry must be a DNS name, \"*.domain.tld\" wildcard, NAI/email, \"@realm\", IP address, URI, or lone \"*\"",
				eapTLSPeerCmd(eapTLSVerbSet, name, eapTLSAllowedSetTail),
			)
		}
		if parsed.IsWildcardAny() {
			hasWildcardAny = true
		}
	}
	if hasWildcardAny {
		if len(allowed) > 1 {
			return opererr.New(
				eapTLSPeerProblem(name, "mixes wildcard \"*\" with specific entries in authentication allowed-identities"),
				"\"*\" accepts any valid CA-signed client certificate, making the specific allowed-identities entries dead configuration",
				eapTLSPeerCmd(eapTLSVerbDelete, name, eapTLSAllowedPath),
			)
		}
	}
	return nil
}

func validateInitiatorEAPTLSIdentity(name string, peer *SiteToSitePeer) *opererr.Error {
	if len(peer.Auth.AllowedIdentities()) > 0 {
		return opererr.New(
			eapTLSPeerProblem(name, "sets authentication allowed-identities with connection-type initiate"),
			"allowed-identities is read only when Ze responds as the EAP-TLS authenticator (connection-type respond); an initiating peer verifies the server with server-identity or an unambiguous FQDN remote-address",
			eapTLSPeerCmd(eapTLSVerbDelete, name, eapTLSAllowedPath),
		)
	}
	serverID := peer.Auth.ServerIdentity()
	if serverID != "" {
		if _, err := eap.ParseServerIdentity(serverID); err != nil {
			var problem textbuf.Buffer
			problem.Str(eapTLSPeerPrefix).Quoted(name).Str(" has invalid authentication server-identity ").Quoted(serverID)
			return opererr.Wrap(
				err,
				problem.String(),
				"server-identity must be an exact IP address, DNS hostname/FQDN, or user@realm NAI without wildcards (RFC 5216 Section 5.3 / RFC 2818 Section 3.1)",
				eapTLSPeerCmd(eapTLSVerbSet, name, eapTLSServerSetTail),
			)
		}
		return nil
	}
	if eap.IsUnambiguousFQDN(peer.RemoteAddress) {
		return nil
	}
	return opererr.New(
		eapTLSPeerProblem(name, "uses eap-tls with connection-type initiate and has no server-identity or unambiguous FQDN remote-address"),
		"RFC 5216 Section 5.3 and RFC 2818 Section 3.1 require an EAP-TLS peer to verify the server certificate identity; an IP literal, single-label name, or empty remote-address does not constrain the server certificate",
		eapTLSPeerCmd(eapTLSVerbSet, name, eapTLSServerSetTail),
	)
}

// ValidatePKIRefs checks that an X.509 or EAP peer names the certificate and
// ca-certificate its mode needs, and that an x509 local-id matches the
// certificate's subject CN.
//
// Whether a named entry exists in the PKI store is not checked here: both
// leaves carry `ze:reference "pki-certificate"` and `ze:reference "pki-ca"`
// (ze-ipsec-conf.yang), so every commit door refuses a name the candidate's
// pki section does not define before this plugin verify runs
// (config.ValidateCustomSections, run by config.LoadConfig).
//
// certCN answers the subject CN of the named certificate entry.
func (c *IPsecConfig) ValidatePKIRefs(certCN func(string) string) error {
	for name := range c.Peers {
		peer := c.Peers[name]
		if peer.Auth.Mode != AuthX509 && !IsEAPMode(peer.Auth.Mode) {
			continue
		}
		// RFC 7296 Section 2.16 covers EAP. It says such methods "MUST be used in
		// conjunction with a public-key-signature-based authentication of the
		// responder to the initiator". The responder signs its AUTH with the
		// certificate named here. An EAP peer without one cannot meet that
		// obligation. Refuse the config rather than let the daemon decide at
		// session setup (ai/rules/protocol.md).
		//
		// Before this check, eap-mschapv2 with no certificate was accepted. The
		// responder then signed its AUTH with a pre-shared key, which is not a
		// public-key signature. The runtime refuses it too, in
		// engine.computeServerAuth.
		if IsEAPMode(peer.Auth.Mode) && peer.Auth.Certificate == "" {
			return fmt.Errorf(
				"ipsec peer %q: %s requires a certificate so the responder can sign its AUTH, "+
					"set authentication certificate to a PKI store name (RFC 7296 Section 2.16)",
				name, peer.Auth.Mode)
		}
		// RFC 5216 Section 5.3: "The EAP-TLS peer SHOULD support validating
		// the server certificate using RFC 3280 [RFC3280] compliant path
		// validation." Ze makes that validation mandatory. An EAP-TLS peer
		// validates the authenticator against its configured trust anchor and
		// has no other way to do so, because EAP carries no server hostname to
		// check. Without one the session authenticates nothing, so the config
		// is refused here rather than at
		// session setup (ai/rules/protocol.md). The runtime refuses it too,
		// in eap.PeerSession.startTLSClient and engine.buildPeerTLSConfig.
		if peer.Auth.Mode == AuthEAPTLS && peer.Auth.CACertificate == "" {
			return fmt.Errorf(
				"ipsec peer %q: eap-tls requires a ca-certificate to validate the authenticator (RFC 5216 Section 5.3)",
				name)
		}
		// The certificate above is only half of the obligation. RFC 7296
		// Section 2.16 wants a public-key signature the INITIATOR can attribute to
		// the responder, and a signature it cannot chain to a trust anchor
		// attributes nothing. ca-certificate is the only anchor Ze holds, so
		// without it engine.getRemoteCert had no chain to build and any
		// self-signed certificate carrying a valid signature authenticated. For
		// eap-mschapv2 Ze then sent the user challenge and response to whoever
		// answered. The same reasoning covers x509, which authenticates the peer
		// by that certificate alone. The runtime refuses both too, in
		// engine.getRemoteCert.
		if IsEAPMode(peer.Auth.Mode) || peer.Auth.Mode == AuthX509 {
			if peer.Auth.CACertificate == "" {
				return fmt.Errorf(
					"ipsec peer %q: %s requires a ca-certificate to validate the remote certificate, "+
						"set authentication ca-certificate to a PKI store name (RFC 7296 Section 2.16)",
					name, peer.Auth.Mode)
			}
		}
		cert := peer.Auth.Certificate
		if cert != "" {
			// X.509 only. For EAP-TLS the IKE AUTH is derived from the EAP MSK,
			// not signed by this certificate, and local-id is the EAP identity
			// (an NAI); nothing in RFC 5216 or RFC 7296 binds it to the
			// certificate subject. Requiring equality there would reject the
			// ordinary deployment of a user identity with a device certificate.
			if peer.Auth.Mode == AuthX509 && peer.Auth.LocalID != "" {
				cn := certCN(cert)
				if cn != "" && peer.Auth.LocalID != cn {
					return fmt.Errorf(
						"ipsec peer %q: local-id %q does not match certificate CN %q",
						name, peer.Auth.LocalID, cn)
				}
			}
		}
	}
	return nil
}

// ValidateCertificateChains refuses a peer whose certificate-count is smaller than the
// certificate chain its PKI entry actually holds.
//
// certChainLen reports the number of certificates a PKI entry would put on the wire: the
// device certificate plus its intermediates. It returns 0 for a name the candidate PKI
// section does not carry. That 0 passes every limit, so it is a guard: it relies on the
// `ze:reference "pki-certificate"` of both certificate leaves (ze-ipsec-conf.yang), which
// refuses an undefined name at every commit door before this plugin verify runs.
//
// Without this check the send path had two honest options and both are wrong. Truncating
// the chain silently sends a path the peer cannot complete. The operator then sees a peer
// that refuses ze's certificate, with nothing in ze's own logs to explain it. Ignoring the
// bound makes certificate-count a decoration on the send side. Refusing at commit is the
// third option, and it is the one ai/rules/protocol.md requires. Ze cannot deliver
// exactly what the config asks for, so the config does not commit.
func (c *IPsecConfig) ValidateCertificateChains(certChainLen func(string) int) error {
	for name := range c.Peers {
		peer := c.Peers[name]
		limit := int(peer.Auth.CertificateChainLimit())
		if err := validateCertificateChain(name, "certificate", peer.Auth.Certificate, limit, certChainLen); err != nil {
			return err
		}
		// The RFC 4739 second round sends its own chain under the same bound.
		rounds := peer.Auth.SecondRound()
		if rounds == nil {
			continue
		}
		if rounds.Local == nil {
			continue
		}
		leaf := secondRoundLocalPath + " certificate"
		if err := validateCertificateChain(name, leaf, rounds.Local.Certificate, limit, certChainLen); err != nil {
			return err
		}
	}
	return nil
}

// validateCertificateChain refuses one certificate whose PKI chain is longer
// than the peer's certificate-count. An empty name is not configured and passes.
func validateCertificateChain(name, leaf, cert string, limit int, certChainLen func(string) int) error {
	if cert == "" {
		return nil
	}
	held := certChainLen(cert)
	if held > limit {
		return fmt.Errorf(
			"ipsec peer %q: %s %q holds a chain of %d and certificate-count allows %d, "+
				"so ze would have to send a path the peer cannot complete. Raise "+
				"certificate-count to %d, or name fewer intermediate certificates",
			name, leaf, cert, held, limit, held)
	}
	return nil
}

// ValidateInterfaceRef checks that the interface binding leaf references
// a known interface.
func (c *IPsecConfig) ValidateInterfaceRef(exists func(string) bool) error {
	if c.Interface == "" {
		return nil
	}
	if !exists(c.Interface) {
		return fmt.Errorf("ipsec: interface %q not found", c.Interface)
	}
	return nil
}

// ValidateRemoteAccess checks remote-access pool ranges and EAP user credentials.
func (c *IPsecConfig) ValidateRemoteAccess() error {
	if c.RemoteAccess == nil {
		return nil
	}
	ra := c.RemoteAccess

	if err := validateVirtualIPPools(ra.Pools); err != nil {
		return err
	}

	for name := range ra.Users {
		user := ra.Users[name]
		// A password method refuses an empty credential. MD5-Challenge hashes
		// this value with the challenge (RFC 1994 Section 4.1), so an empty one
		// authenticates every peer that guesses the identity.
		if IsEAPPasswordMode(ra.Auth.Mode) && user.Password == "" {
			return fmt.Errorf("ipsec eap-user %q: password is required for %s", name, ra.Auth.Mode)
		}
		if ra.Auth.Mode == AuthEAPTLS && user.Certificate == "" {
			return fmt.Errorf("ipsec eap-user %q: certificate is required for eap-tls", name)
		}
	}

	return nil
}

// validateVirtualIPPools checks every pool on its own, then every pair: two pools whose
// ranges overlap could each lease one address, which is the duplicate inner address RFC 3948
// Section 5.1 forbids, so the overlap is refused here where the operator can fix it.
func validateVirtualIPPools(pools map[string]VirtualIPPool) error {
	names := slices.Sorted(maps.Keys(pools))
	for _, name := range names {
		if err := validateVirtualIPPool(name, pools[name]); err != nil {
			return err
		}
	}
	for i, a := range names {
		for _, b := range names[i+1:] {
			if leaf, ok := poolsOverlap(pools[a], pools[b]); ok {
				return fmt.Errorf("ipsec remote-access pools %q and %q: their %s values overlap, so both "+
					"could lease one inner address to two peers (RFC 3948 Section 5.1); make the ranges "+
					"disjoint", a, b, leaf)
			}
		}
	}
	return nil
}

// validateVirtualIPPool checks one pool: a range to lease from, bounded prefixes, DNS
// addresses, and no domain.
func validateVirtualIPPool(name string, pool VirtualIPPool) error {
	if pool.Range == "" && pool.Range6 == "" {
		return fmt.Errorf("ipsec remote-access pool %q: neither range nor range6 is set, so the pool "+
			"has no address to lease; set `range` or `range6`, or delete the pool", name)
	}
	if pool.Range != "" {
		if err := validatePoolPrefix(pool.Range, 8, 30); err != nil {
			return fmt.Errorf("ipsec remote-access pool %q range: %w", name, err)
		}
	}
	if pool.Range6 != "" {
		if err := validatePoolPrefix(pool.Range6, 48, 126); err != nil {
			return fmt.Errorf("ipsec remote-access pool %q range6: %w", name, err)
		}
	}
	for _, server := range pool.DNS {
		if _, err := netip.ParseAddr(server); err != nil {
			return fmt.Errorf("ipsec remote-access pool %q: dns %q is not an IP address; "+
				"set an IPv4 or IPv6 server address", name, server)
		}
	}
	if pool.Domain != "" {
		return fmt.Errorf("ipsec remote-access pool %q: domain is not supported, because the IKEv2 "+
			"Configuration payload (RFC 7296 Section 3.15.1) has no search-domain attribute, so no "+
			"client could receive it; delete `domain` from the pool", name)
	}
	return nil
}

// poolsOverlap reports whether two validated pools share an address, and in which leaf.
func poolsOverlap(a, b VirtualIPPool) (string, bool) {
	if prefixesOverlap(a.Range, b.Range) {
		return "range", true
	}
	if prefixesOverlap(a.Range6, b.Range6) {
		return "range6", true
	}
	return "", false
}

// prefixesOverlap reports whether two CIDR strings name overlapping prefixes. An empty side
// names no prefix and overlaps nothing; validatePoolPrefix has already refused a malformed one.
func prefixesOverlap(a, b string) bool {
	pa, errA := netip.ParsePrefix(a)
	if errA != nil {
		return false
	}
	pb, errB := netip.ParsePrefix(b)
	if errB != nil {
		return false
	}
	return pa.Masked().Overlaps(pb.Masked())
}

// ValidateVirtualIPPoolBindings checks every peer's virtual-ip-pool leaf. The pool MUST be
// declared. The peer MUST be a respond peer, because Ze answers a CFG_REQUEST only as the
// IKE_AUTH responder and never sends one. When the peer has traffic selectors, a remote
// prefix MUST cover each pool range: the lease replaces the peer's proposed inner address,
// and a policy that excludes it would refuse every Child SA.
func (c *IPsecConfig) ValidateVirtualIPPoolBindings() error {
	for _, name := range slices.Sorted(maps.Keys(c.Peers)) {
		peer := c.Peers[name]
		if peer.VirtualIP == nil {
			continue
		}
		poolName := peer.VirtualIP.Pool
		// An empty name would read as no binding at all (VirtualIPPoolName), so the peer
		// would run unbound while its configuration says it is bound.
		if poolName == "" {
			return fmt.Errorf("ipsec peer %q: virtual-ip-pool is empty, so it names no pool and the peer "+
				"would lease no address; set it to a pool declared under `vpn ipsec remote-access pool "+
				"<name>`, or delete `virtual-ip-pool` to leave the peer unbound", name)
		}
		var pool VirtualIPPool
		found := false
		if c.RemoteAccess != nil {
			pool, found = c.RemoteAccess.Pools[poolName]
		}
		if !found {
			return fmt.Errorf("ipsec peer %q: virtual-ip-pool %q is not declared, so the peer would have "+
				"no address to lease; declare it under `vpn ipsec remote-access pool %s` or correct the name",
				name, poolName, poolName)
		}
		if peer.ConnectionType != ConnectionRespond {
			return fmt.Errorf("ipsec peer %q: virtual-ip-pool needs `connection-type respond`, because Ze "+
				"assigns an address only when answering a peer's IKE_AUTH and never requests one; set "+
				"`connection-type respond` or delete `virtual-ip-pool`", name)
		}
		if err := selectorsCoverPool(peer.TrafficSelectors, pool); err != nil {
			return fmt.Errorf("ipsec peer %q: virtual-ip-pool %q: %w", name, poolName, err)
		}
	}
	return nil
}

// selectorsCoverPool returns an error when a non-empty selector policy has no remote prefix
// containing a configured range of the pool. An empty policy allows everything.
func selectorsCoverPool(selectors []TrafficSelectorPolicy, pool VirtualIPPool) error {
	if len(selectors) == 0 {
		return nil
	}
	for _, cidr := range []string{pool.Range, pool.Range6} {
		if cidr == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(cidr)
		if err != nil {
			return fmt.Errorf("range %q: %w", cidr, err)
		}
		prefix = prefix.Masked()
		if !anyRemoteCovers(selectors, prefix) {
			return fmt.Errorf("no traffic-selector remote prefix contains the pool range %s, so every "+
				"leased address would be refused with TS_UNACCEPTABLE; widen a traffic-selector `remote "+
				"prefix` to cover %s", prefix, prefix)
		}
	}
	return nil
}

// anyRemoteCovers reports whether some selector's remote prefix contains all of prefix.
func anyRemoteCovers(selectors []TrafficSelectorPolicy, prefix netip.Prefix) bool {
	for i := range selectors {
		remote := selectors[i].RemotePrefix
		if remote == nil {
			continue
		}
		addr, ok := netip.AddrFromSlice(remote.IP)
		if !ok {
			continue
		}
		addr = addr.Unmap()
		if addr.BitLen() != prefix.Addr().BitLen() {
			continue
		}
		ones, _ := remote.Mask.Size()
		covering := netip.PrefixFrom(addr, ones).Masked()
		if covering.Bits() <= prefix.Bits() && covering.Contains(prefix.Addr()) {
			return true
		}
	}
	return false
}

func validatePoolPrefix(cidr string, minBits, maxBits int) error {
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil {
		return fmt.Errorf("invalid CIDR %q: %w", cidr, err)
	}
	bits := prefix.Bits()
	if bits < minBits || bits > maxBits {
		return fmt.Errorf("prefix length /%d out of range /%d-/%d", bits, minBits, maxBits)
	}
	return nil
}
