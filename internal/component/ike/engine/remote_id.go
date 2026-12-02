// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- remote identity policy
// Related: auth.go -- AUTH verification, which calls both checks below
// RFC: standards/rfc/short/rfc7296.md -- Identification payloads (Section 3.5)
package engine

import (
	"bytes"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"fmt"
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/wire"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// oidSubjectAltName is the subject alternative name extension, RFC 5280 Section 4.2.1.6.
var oidSubjectAltName = asn1.ObjectIdentifier{2, 5, 29, 17}

// idTypeName names an IKE identity type for an operator who reads a refusal. RFC 7296
// Section 3.5 gives the values. An unassigned value prints as its number.
func idTypeName(idType uint8) string {
	switch idType {
	case wire.IDTypeIPv4Addr:
		return "ID_IPV4_ADDR"
	case wire.IDTypeFQDN:
		return "ID_FQDN"
	case wire.IDTypeRFC822Addr:
		return "ID_RFC822_ADDR"
	case wire.IDTypeIPv6Addr:
		return "ID_IPV6_ADDR"
	case wire.IDTypeDERASN1DN:
		return "ID_DER_ASN1_DN"
	case wire.IDTypeDERASN1GN:
		return "ID_DER_ASN1_GN"
	case wire.IDTypeKeyID:
		return "ID_KEY_ID"
	}
	var b textbuf.Buffer
	return b.Str("ID type ").Uint8(idType).String()
}

// asciiLower folds one ASCII letter to lower case and leaves every other octet alone.
func asciiLower(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

// asciiEqualFold compares two strings with the ASCII letters folded.
//
// RFC 7296 Section 3.5 makes ID_FQDN ASCII, and a domain name is case-insensitive, so
// the fold belongs here. It is deliberately narrower than strings.EqualFold, which folds
// by Unicode rules. Unicode folding maps the Kelvin sign onto the letter k, so two
// different octet strings would read as one identity.
func asciiEqualFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range len(a) {
		if asciiLower(a[i]) != asciiLower(b[i]) {
			return false
		}
	}
	return true
}

// assertedAddr reads an address identity out of an ID payload. RFC 7296 Section 3.5
// gives ID_IPV4_ADDR four octets and ID_IPV6_ADDR sixteen, so any other length is
// malformed. The result is unmapped, which makes one IPv4 address compare equal however
// the peer encoded it.
func assertedAddr(p *wire.PayloadID) (netip.Addr, bool) {
	switch p.IDType {
	case wire.IDTypeIPv4Addr:
		if len(p.IDData) != 4 {
			return netip.Addr{}, false
		}
	case wire.IDTypeIPv6Addr:
		if len(p.IDData) != 16 {
			return netip.Addr{}, false
		}
	default:
		return netip.Addr{}, false
	}
	addr, ok := netip.AddrFromSlice(p.IDData)
	if !ok {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

// opaqueText renders an opaque identity. Printable ASCII prints as itself, because that
// is how an operator writes it in remote-id. Anything else prints as hex.
func opaqueText(data []byte) string {
	for _, c := range data {
		if c < 0x20 || c > 0x7e {
			var b textbuf.Buffer
			return b.Str("0x").Hex(data).String()
		}
	}
	return string(data)
}

// assertedIdentity renders the identity a peer asserted, and reports whether ze can
// compare it with a configured remote-id.
//
// Ze compares six of the seven types RFC 7296 Section 3.5 assigns: ID_IPV4_ADDR,
// ID_IPV6_ADDR, ID_FQDN, ID_RFC822_ADDR, ID_KEY_ID, and ID_DER_ASN1_DN. The first four
// are the ones every implementation MUST accept, then the address type an IPv6-capable
// implementation MUST accept, then the distinguished name.
//
// ID_DER_ASN1_DN is compared through an RFC 4514 rendering assertedDN produces. That
// is the form OpenSSL and strongSwan print, and therefore the form an operator writes.
// ID_DER_ASN1_GN remains uncomparable: it is a binary X.500 GeneralName with no
// conventional text form, and RFC 7296 states no rule for one. Ze does not guess at it.
// The text is always filled so a refusal can print it.
func assertedIdentity(p *wire.PayloadID) (text string, comparable bool) {
	if p == nil {
		return "none", false
	}
	switch p.IDType {
	case wire.IDTypeIPv4Addr, wire.IDTypeIPv6Addr:
		addr, ok := assertedAddr(p)
		if !ok {
			var b textbuf.Buffer
			return b.Str(idTypeName(p.IDType)).Str(" of ").Int(int64(len(p.IDData))).Str(" octets").String(), false
		}
		return addr.String(), true
	case wire.IDTypeFQDN, wire.IDTypeRFC822Addr, wire.IDTypeKeyID:
		// Every text type renders through opaqueText. RFC 7296 Section 3.5 makes
		// ID_FQDN and ID_RFC822_ADDR ASCII. A peer that breaks that rule must not put
		// a control octet into a log line, or into an error a caller formats with %s.
		return opaqueText(p.IDData), true
	case wire.IDTypeDERASN1DN:
		name, ok := assertedDN(p)
		if !ok {
			var b textbuf.Buffer
			return b.Str("ID_DER_ASN1_DN that is not a valid DER distinguished name").String(), false
		}
		return name, true
	}
	var b textbuf.Buffer
	return b.Str(idTypeName(p.IDType)).Str(" ").Str(opaqueText(p.IDData)).String(), false
}

// assertedDN renders an ID_DER_ASN1_DN payload as an RFC 4514 distinguished-name string.
//
// RFC 7296 Section 3.5 carries the value as "the binary DER encoding of an ASN.1 X.500
// Distinguished Name". Comparing that against operator TEXT needs a canonical string
// form, and RFC 4514 is the conventional one. pkix.RDNSequence.String implements RFC 4514.
// An operator therefore writes a remote-id in the same form OpenSSL and strongSwan print.
//
// The rendering is used for the POLICY comparison against remote-id only. The binding
// against the certificate is done on the DER itself in certificateCarriesIdentity, where
// no rendering and therefore no canonicalization question arises.
func assertedDN(p *wire.PayloadID) (string, bool) {
	var rdn pkix.RDNSequence
	rest, err := asn1.Unmarshal(p.IDData, &rdn)
	if err != nil || len(rest) != 0 {
		return "", false
	}
	return rdn.String(), true
}

// identityClass groups the certificate fields that one configured remote-id value can be
// carried by. RFC 7296 Section 3.5 carries an address as four or sixteen raw octets.
// It carries every other comparable identity as text.
// The two classes therefore never name the same thing.
type identityClass uint8

const (
	classText identityClass = iota
	classAddress
	// classDN is the X.500 distinguished name carried by ID_DER_ASN1_DN. It is its own
	// class because it is neither an address nor free text. The wire form is DER. The
	// configured form is that DER rendered as an RFC 4514 string. And the certificate
	// field it binds against is RawSubject rather than a SAN entry.
	classDN
)

// configuredClass reads the class the operator wrote. encodeIKEID makes the same reading
// for the local identity, so both ends of one configuration agree on it.
// certificateCarriesIdentity reads it to pick the one certificate field that CAN bind.
func configuredClass(want string) identityClass {
	if _, err := netip.ParseAddr(want); err == nil {
		return classAddress
	}
	// RFC 4301 Section 4.4.3.1: "For IPv4 and IPv6 addresses, the same address range
	// syntax used for SPD entries MUST be supported." A prefix is an address entry that
	// admits a set, so it belongs to the address class exactly as a single address does.
	// Reading it as text was the whole defect: an ID_FQDN spelling "10.0.0.0/24" matched
	// it, and no address ever did.
	if ipsec.IsAddressRange(want) {
		return classAddress
	}
	// The DN reading is the validator's own predicate rather than a second one. A value
	// that commits as a DN is therefore compared as a DN, and a DN SUB-TREE with it.
	if ipsec.IsDistinguishedName(want) || ipsec.IsDistinguishedNameSubtree(want) {
		return classDN
	}
	return classText
}

// subtreeMatches reports whether an asserted identity falls under a configured sub-tree.
//
// RFC 4301 Section 4.4.3.1: "But, at a minimum, sub-tree matching of the sort described
// above MUST be supported."
//
// ONE rule serves all three name types, because a ze sub-tree pattern carries the
// hierarchy separator as its first character: ".example.com", "@example.com",
// ",ST=MA,C=US". That separator is what makes a suffix comparison land on a boundary, so
// the match is a plain case-folded suffix and cannot cut a label, a local part, or an RDN
// in half. It is why ".example.com" admits "vpn.example.com" and refuses "notexample.com",
// which is the substring match the same section leaves optional: "(Substring matching
// within a DN, DNS name, or RFC 822 address MAY be supported, but is not required.)"
//
// The asserted value must be STRICTLY longer than the pattern. The sub-tree root is
// therefore not a member of its own sub-tree: ".example.com" admits no peer asserting the
// literal text ".example.com", and "@example.com" admits no address with an empty local
// part. An operator who means the apex writes it exactly, with no leading separator.
func subtreeMatches(want, asserted string) bool {
	if len(asserted) <= len(want) {
		return false
	}
	return asciiEqualFold(asserted[len(asserted)-len(want):], want)
}

// textIdentityMatches compares an asserted ID_FQDN or ID_RFC822_ADDR with the configured
// remote-id, as a sub-tree when the operator wrote one and exactly otherwise.
func textIdentityMatches(want, asserted string) bool {
	if ipsec.IdentitySubtree(want) {
		return subtreeMatches(want, asserted)
	}
	return asciiEqualFold(asserted, want)
}

// trailingDotOnly reports whether two names agree once a trailing dot is removed. It only
// shapes a refusal message. The comparison itself stays exact.
func trailingDotOnly(asserted, want string) bool {
	return asserted != want &&
		asciiEqualFold(strings.TrimSuffix(asserted, "."), strings.TrimSuffix(want, "."))
}

// assertedClass reads the class of the identity type a peer put on the wire. RFC 7296
// Section 3.5 carries ID_IPV4_ADDR and ID_IPV6_ADDR as raw octets, and every other
// comparable type as text. A type ze cannot compare belongs to neither class, and the
// second result says so.
func assertedClass(idType uint8) (identityClass, bool) {
	switch idType {
	case wire.IDTypeIPv4Addr, wire.IDTypeIPv6Addr:
		return classAddress, true
	case wire.IDTypeFQDN, wire.IDTypeRFC822Addr, wire.IDTypeKeyID:
		return classText, true
	case wire.IDTypeDERASN1DN:
		return classDN, true
	}
	return classText, false
}

// classMismatchHint explains a refusal whose two sides print the same characters. An
// address-valued remote-id names an address, so ID_FQDN carrying the text of that address
// is refused while it renders identically. Without the hint an operator reads
// "asserted 10.0.0.1, expects 10.0.0.1" and sees no difference (ai/rules/cli.md).
func classMismatchHint(want string, p *wire.PayloadID) string {
	var b textbuf.Buffer
	b.Str(" The two texts agree and the types do not. The peer asserted ")
	b.Str(idTypeName(p.IDType)).Str(", and remote-id holds ")
	// One arm per class. With two arms for three classes, a DN-valued remote-id that
	// refused an asserted ID_FQDN was told ID_FQDN is what it accepts. That is the one
	// sentence an operator cannot act on.
	switch configuredClass(want) {
	case classAddress:
		b.Str("an address, which accepts ID_IPV4_ADDR and ID_IPV6_ADDR alone.")
	case classDN:
		b.Str("a distinguished name, which accepts ID_DER_ASN1_DN alone.")
	case classText:
		b.Str("text, which accepts ID_FQDN, ID_RFC822_ADDR, and ID_KEY_ID alone.")
	default:
		panic("BUG: unknown configured IKE identity class")
	}
	return b.String()
}

// remoteIDMatches reports whether the identity a peer asserted equals the configured
// remote-id. Both sides must belong to one class before any comparison runs, and the
// CONFIGURED value picks that class. certificateCarriesIdentity reads it the same way.
//
// Without the class gate remote-id "10.0.0.1" was satisfied by a peer asserting ID_FQDN
// whose text reads 10.0.0.1. For X.509 and EAP certificateCarriesIdentity then denied that
// peer, because it binds an address value against cert.IPAddresses alone. A
// pre-shared-secret peer has no certificate half, so nothing denied it. The policy half
// now refuses the class the operator did not write (ai/rules/evidence.md).
func remoteIDMatches(want string, p *wire.PayloadID) bool {
	class, known := assertedClass(p.IDType)
	if !known || class != configuredClass(want) {
		return false
	}
	switch p.IDType {
	case wire.IDTypeIPv4Addr, wire.IDTypeIPv6Addr:
		asserted, ok := assertedAddr(p)
		if !ok {
			return false
		}
		return addressEntryMatches(want, asserted)
	case wire.IDTypeFQDN, wire.IDTypeRFC822Addr:
		return textIdentityMatches(want, string(p.IDData))
	case wire.IDTypeKeyID:
		// RFC 4301 Section 4.4.3.1: "For this name type, only exact-match syntax MUST be
		// supported (since there is no explicit structure for this ID type)." An opaque
		// octet string has no hierarchy, so a leading '.' or '@' in it is content and
		// never a sub-tree marker.
		return string(p.IDData) == want
	case wire.IDTypeDERASN1DN:
		// The asserted DER is rendered to RFC 4514 and compared with the operator's
		// text. Attribute names are case-insensitive in that form, and the values are
		// compared as written. Ze does not apply X.500 string-preparation rules,
		// because RFC 7296 states none.
		name, ok := assertedDN(p)
		return ok && textIdentityMatches(want, name)
	}
	return false
}

// addressEntryMatches reports whether an asserted address falls in the configured PAD
// address entry, which is one address or a prefix.
//
// RFC 4301 Section 4.4.3.1: "For IPv4 and IPv6 addresses, the same address range syntax
// used for SPD entries MUST be supported. This allows specification of an individual
// address (via a trivial range), an address prefix (by choosing a range that adheres to
// Classless Inter-Domain Routing (CIDR)-style prefixes), or an arbitrary address range."
// A ze SPD entry writes its addresses as a zt:ip-prefix, so the CIDR prefix IS the range
// syntax this section binds ze to, and an individual address is the /32 or /128 case.
//
// The prefix is masked before the test, so a value an operator wrote with host bits set
// admits the block the operator named rather than a block that depends on those bits.
func addressEntryMatches(want string, asserted netip.Addr) bool {
	if configured, err := netip.ParseAddr(want); err == nil {
		return asserted == configured.Unmap()
	}
	prefix, err := netip.ParsePrefix(want)
	if err != nil {
		return false
	}
	return prefix.Masked().Contains(asserted)
}

// refuseIDTerminators refuses a peer whose asserted ID_FQDN or ID_RFC822_ADDR carries a
// terminator octet.
//
// RFC 7296 Section 3.5, ID_FQDN: "The string MUST NOT contain any terminators (e.g.,
// NULL, CR, etc.)." Section 3.5, ID_RFC822_ADDR: "The string MUST NOT contain any
// terminators." Only those two types are text the section constrains. ID_KEY_ID is an opaque octet string the same section puts no
// character rule on, and the address and DER types are not text at all, so none of them
// is examined here.
//
// The refusal matters beyond conformance. The value is compared with remote-id and with
// a certificate's own names, and an embedded NUL is the classic way to make two strings
// compare equal in one layer and unequal in another. Refusing the octet at the boundary
// keeps every later comparison reading the same bytes.
func refuseIDTerminators(peerName string, p *wire.PayloadID) error {
	if p == nil {
		return nil
	}
	if p.IDType != wire.IDTypeFQDN && p.IDType != wire.IDTypeRFC822Addr {
		return nil
	}
	c, found := ipsec.IDTerminator(string(p.IDData))
	if !found {
		return nil
	}
	return fmt.Errorf(
		"ike auth: peer %q asserted %s containing the terminator octet %#02x, and RFC 7296 "+
			"Section 3.5 forbids a terminator in that string. Configure the peer to send an "+
			"identity with no control character",
		peerName, idTypeName(p.IDType), c)
}

// checkRemoteIdentity refuses a peer whose asserted identity is not the one remote-id
// names. It is the policy half of the remote-id contract, and it runs for every
// authentication mode.
//
// An empty remote-id runs no check. The operator stated no expectation, so there is
// nothing to compare. getRemoteCert states the consequence in the log for the
// certificate case, where it matters.
func checkRemoteIdentity(sa *SA) error {
	// The terminator refusal runs BEFORE the empty-remote-id return below. RFC 7296
	// Section 3.5's MUST NOT is a property of the wire value, not of what this node
	// configured, so a peer that breaks it is refused whether or not remote-id names an
	// expectation. Placing it after the return would leave every peer with no
	// configured remote-id unchecked, which is the common configuration.
	if err := refuseIDTerminators(sa.PeerName, sa.RemoteIDPayload); err != nil {
		return err
	}
	remote := sa.remoteAuth()
	want := remote.RemoteID
	if want == "" {
		return nil
	}
	if sa.RemoteIDPayload == nil {
		return fmt.Errorf(
			"ike auth: peer %q sent no identification payload, and %s expects %q. "+
				"Configure the peer to send its identity, or clear %s",
			sa.PeerName, sa.remoteLeafName(remoteLeafID), want, sa.remoteLeafName(remoteLeafID))
	}
	asserted, comparable := assertedIdentity(sa.RemoteIDPayload)
	if !comparable {
		return fmt.Errorf(
			"ike auth: peer %q asserted %s, which ze cannot compare with the configured %s %q. "+
				"Configure the peer to send ID_IPV4_ADDR, ID_IPV6_ADDR, ID_FQDN, ID_RFC822_ADDR, "+
				"ID_KEY_ID, or ID_DER_ASN1_DN",
			sa.PeerName, asserted, sa.remoteLeafName(remoteLeafID), want)
	}

	// remote-id-type pins the ONE type this peer can assert. Without it a text-valued
	// remote-id accepts ID_FQDN, ID_RFC822_ADDR and ID_KEY_ID alike, because
	// remoteIDMatches compares all three as text once the class agrees. That widening is
	// harmless when the operator only knows the value. And it is exactly what an operator
	// who knows the value is a mail address wants to close.
	if pinned := remote.RemoteIDType; pinned != 0 && sa.RemoteIDPayload.IDType != pinned {
		return fmt.Errorf(
			"ike auth: peer %q asserted %s and %s pins %s. "+
				"Configure the peer to assert %s, or change %s",
			sa.PeerName, idTypeName(sa.RemoteIDPayload.IDType), sa.remoteLeafName(remoteLeafIDType),
			idTypeName(pinned), idTypeName(pinned), sa.remoteLeafName(remoteLeafIDType))
	}

	if !remoteIDMatches(want, sa.RemoteIDPayload) {
		hint := ""
		switch {
		case trailingDotOnly(asserted, want):
			hint = " The two differ only by a trailing dot, " +
				"and RFC 7296 Section 3.5 puts the exact label on the wire."
		case asserted == want && ipsec.IdentitySubtree(want):
			// The two texts agree AND the types agree, so classMismatchHint below would
			// name a cause that is not the cause. remote-id holds a sub-tree, and
			// RFC 4301 Section 4.4.3.1 puts the peers UNDER a sub-tree in it and not its
			// root, so the one identity this entry can never admit is its own text.
			hint = " remote-id names a sub-tree, which admits the identities below it and " +
				"not the sub-tree itself. Remove the leading separator to name this one identity."
		case asserted == want:
			// Equal text that still failed the comparison leaves one cause. The two
			// identities belong to different classes, and only the type says so.
			hint = classMismatchHint(want, sa.RemoteIDPayload)
		}
		return fmt.Errorf(
			"ike auth: peer %q asserted identity %q, and %s expects %q.%s "+
				"Correct %s, or configure the peer to assert the expected identity",
			sa.PeerName, asserted, sa.remoteLeafName(remoteLeafID), want, hint, sa.remoteLeafName(remoteLeafID))
	}
	return nil
}

// hasSubjectAltName reports whether the certificate carries a subject alternative name
// extension. crypto/x509 records every parsed extension in Extensions, and its own
// hasSANExtension reads the same OID for the same question.
func hasSubjectAltName(cert *x509.Certificate) bool {
	for _, ext := range cert.Extensions {
		if ext.Id.Equal(oidSubjectAltName) {
			return true
		}
	}
	return false
}

// certificateCarriesIdentity reports whether the certificate authority attested that
// this certificate speaks for the asserted identity.
//
// RFC 7296 Section 3.5 leaves the binding to the implementation. It says the identity
// "does not necessarily have to match anything in the CERT payload". It then permits an
// implementation to use both fields for an access control decision. Ze uses both.
//
// The chain alone proves only that the authority issued the certificate. The peer picks
// the identity its signature covers. One authority that issues to many clients therefore
// lets any client assert any identity, until this check runs.
//
// A subject alternative name binds. A subject common name binds ONLY when the certificate
// carries no alternative name extension at all. The fallback is needed: gen-pki.sh mints
// client.pem with no alternative name, and many deployments predate them.
//
// The two fields do NOT carry the same attestation, which is why the fallback is
// conditional. crypto/x509 checkChainConstraints applies a permitted or excluded subtree
// to DNSNames, URIs, EmailAddresses and IPAddresses only, and skips a certificate that
// carries no alternative name extension. The subject distinguished name is never
// constrained. An authority that permits only dNSName .branch.example.com therefore binds
// the alternative name and leaves the common name free. Reading the common name after a
// present alternative name authenticates the holder as the identity the authority
// constrained it away from (ai/rules/evidence.md).
//
// The test is the EXTENSION, not the field. A certificate CAN carry an address
// alternative name and no name, and only the extension tells "the authority named nothing
// here" from "the authority named something else here".
//
// An empty asserted identity never binds. asciiEqualFold("", "") is true, so the guard is
// stated here rather than left to the want != "" gate in getRemoteCert.
//
// The CONFIGURED value picks the certificate field, never the asserted type. remote-id
// "172.28.0.3" was satisfiable as ID_IPV4_ADDR against cert.IPAddresses, and equally as
// ID_FQDN against cert.DNSNames. One configured value reached two certificate fields, and
// the peer chose. An authority issues an address alternative name under a tighter policy
// than a name, so the peer chose the weaker field (ai/rules/evidence.md).
//
// ID_KEY_ID never binds. A certificate holds no field that corresponds to an opaque
// vendor identity, so the check denies rather than guesses (ai/rules/evidence.md).
func certificateCarriesIdentity(cert *x509.Certificate, p *wire.PayloadID, want string, pinnedType uint8) bool {
	if cert == nil || p == nil || len(p.IDData) == 0 {
		return false
	}
	cn := ""
	if !hasSubjectAltName(cert) {
		cn = cert.Subject.CommonName
	}

	// RFC 7296 Section 4 requires that it be possible to configure ze to accept a PKIX
	// certificate "where the ID passed is any of ID_KEY_ID, ID_FQDN, ID_RFC822_ADDR, or
	// ID_DER_ASN1_DN".
	//
	// ID_KEY_ID is the one that cannot be derived. It is an opaque vendor value, and no
	// certificate field corresponds to it. Ze therefore cannot prove the certificate
	// carries it, and it denies by default rather than guessing.
	//
	// remote-id-type key-id is the operator stating that a chain to ca-certificate PLUS
	// the exact key id IS the binding they intend. checkRemoteIdentity has already proven
	// the asserted octets equal remote-id exactly. What is accepted here is a named value
	// from a named authority, not any certificate that authority issued.
	if p.IDType == wire.IDTypeKeyID {
		return pinnedType == wire.IDTypeKeyID
	}

	// The CONFIGURED value picks the certificate FIELD, and the ASSERTED value is what
	// that field must carry. The two are equal for an exact remote-id, and they part
	// company for a PAD entry that admits a set (RFC 4301 Section 4.4.3.1): a sub-tree or
	// an address prefix names no identity a certificate can carry. Binding on the pattern
	// would deny every legitimate peer under it, and dropping the bind would accept any
	// certificate the authority issued, which is the hole remote-id exists to close.
	// checkRemoteIdentity has already proven the asserted value lies inside the entry.
	if configuredClass(want) == classAddress {
		configured, ok := assertedAddr(p)
		if !ok {
			return false
		}
		for _, ip := range cert.IPAddresses {
			if named, ok := netip.AddrFromSlice(ip); ok && named.Unmap() == configured {
				return true
			}
		}
		named, err := netip.ParseAddr(cn)
		return err == nil && named.Unmap() == configured
	}

	switch p.IDType {
	case wire.IDTypeDERASN1DN:
		// The asserted value and the certificate's own subject are BOTH DER, so the
		// comparison is exact and canonical with nothing guessed. This package records
		// an objection against comparing a DN: no rule in RFC 7296 gives a canonical
		// text form. That objection applies to comparing a DN against operator TEXT.
		// It dissolves here, because bytes.Equal needs no text form at all.
		return bytes.Equal(p.IDData, cert.RawSubject)
	case wire.IDTypeFQDN:
		asserted := string(p.IDData)
		for _, name := range cert.DNSNames {
			if asciiEqualFold(name, asserted) {
				return true
			}
		}
		return asciiEqualFold(cn, asserted)
	case wire.IDTypeRFC822Addr:
		asserted := string(p.IDData)
		for _, mail := range cert.EmailAddresses {
			if asciiEqualFold(mail, asserted) {
				return true
			}
		}
		return asciiEqualFold(cn, asserted)
	}
	return false
}
