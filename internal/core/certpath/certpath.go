// Design: docs/architecture/pki/pki-store.md -- the path rules Ze adds to crypto/x509
// Related: ../eap/revocation.go -- the revocation check that runs over the chains this keeps
// Related: connection.go -- the same rules on a connection whose chain crypto/tls verifies
// RFC: standards/rfc/short/rfc5280.md -- Sections 4.2.1.3, 4.2.1.10 and 6.1

// Package certpath applies the certification path rules of RFC 5280 that
// crypto/x509 does not.
//
// x509.Certificate.Verify builds a path and checks its signatures, dates, name
// chaining, policies and most name constraints. This package holds rules it
// leaves out, so that every part of Ze that verifies a peer applies the same
// ones: Conforming where Ze calls Verify itself, and Enforce where crypto/tls
// does. They are not every rule it leaves out: standards/rfc/short/rfc5280.md
// records the rest as gaps (4.2.1.4-2, 4.2.1.10-1, 4.2.1.10-3 and 6.1-1).
//
// It reads the chains Verify returned and builds none. It is not a second
// verifier: a chain Verify did not accept MUST NOT be handed to it.
package certpath

import (
	"bytes"
	"crypto/x509"
	"encoding/asn1"
	"errors"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	// oidKeyUsage is id-ce-keyUsage (RFC 5280 Section 4.2.1.3).
	oidKeyUsage = asn1.ObjectIdentifier{2, 5, 29, 15}
	// oidEmailAddress is id-emailAddress (RFC 5280 Appendix A.1).
	oidEmailAddress = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 1}
)

// errNoChain refuses an empty set of chains. The chains are what the check is
// about, so their absence is a failure to check and never a clean result.
var errNoChain = errors.New("no verified certificate chain to check")

// Conforming answers the chains that meet every rule of this package, in the
// order given. When none does it answers an error that says why the first was
// refused.
//
// A chain is dropped rather than the whole set refused, because one valid path
// is enough to accept a certificate: a CA with two certificates gives its
// leaves two paths, and a fault in one says nothing about the other. The caller
// MUST use the chains answered here from then on, never the set it passed.
//
// Chains are leaf first and trust anchor last, as x509.Certificate.Verify
// returns them. Safe for concurrent use: it reads its argument only.
func Conforming(chains [][]*x509.Certificate) ([][]*x509.Certificate, error) {
	if len(chains) == 0 {
		return nil, errNoChain
	}
	var refusal error
	conforming := make([][]*x509.Certificate, 0, len(chains))
	for _, chain := range chains {
		if err := checkChain(chain); err != nil {
			if refusal == nil {
				refusal = err
			}
			continue
		}
		conforming = append(conforming, chain)
	}
	if len(conforming) == 0 {
		return nil, refusal
	}
	return conforming, nil
}

// checkChain applies the rules to one chain. Its length is bounded by the 100
// signature checks crypto/x509 allows one Verify call.
func checkChain(chain []*x509.Certificate) error {
	// RFC 5280 Section 6.1
	if err := checkNoRepeat(chain); err != nil {
		return err
	}
	for i := 1; i < len(chain); i++ {
		// RFC 5280 Section 4.2.1.3
		if err := checkCertificateSigner(chain[i]); err != nil {
			return err
		}
		// RFC 5280 Section 4.2.1.10
		if err := checkNameConstraints(chain[i], chain[:i]); err != nil {
			return err
		}
	}
	return nil
}

// checkNoRepeat refuses a chain that holds one certificate twice.
//
// RFC 5280 Section 6.1: "A certificate MUST NOT appear more than once in a prospective
// certification path."
//
// crypto/x509 stops its own search at the first certificate with the same name
// and key where only one of the two has a subjectAltName, so a repeat behind
// such a certificate goes unseen.
//
// The trust anchor is compared too, although the section leaves a self-signed
// one out of the path. That refuses no peer: a chain that passes through its
// anchor early has a shorter one that ends there.
func checkNoRepeat(chain []*x509.Certificate) error {
	for i, cert := range chain {
		if slices.ContainsFunc(chain[:i], cert.Equal) {
			var problem textbuf.Buffer
			return opererr.New(
				problem.Str("certificate ").Str(describe(cert)).Str(" appears twice in its own certification path").String(),
				"a path that repeats a certificate is not a valid one (RFC 5280 Section 6.1)",
				"remove the CA certificates that certify each other from the chain that is sent")
		}
	}
	return nil
}

// checkCertificateSigner refuses an issuer whose key usage does not let its key
// sign certificates.
//
// RFC 5280 Section 4.2.1.3: "If the keyUsage extension is present, then the subject public key
// MUST NOT be used to verify signatures on certificates or CRLs unless
// the corresponding keyCertSign or cRLSign bit is set."
//
// Presence is read from the extension. crypto/x509 reads it from a non-zero
// value, so to it an extension that sets no bit looks absent.
func checkCertificateSigner(issuer *x509.Certificate) error {
	if !hasKeyUsage(issuer) {
		return nil
	}
	if issuer.KeyUsage&x509.KeyUsageCertSign == 0 {
		var problem textbuf.Buffer
		return opererr.New(
			problem.Str("the key usage of CA certificate ").Str(describe(issuer)).Str(" does not set keyCertSign").String(),
			"that key may not sign certificates, so none below that CA can be accepted (RFC 5280 Section 4.2.1.3)",
			"reissue that CA certificate with keyCertSign in its key usage")
	}
	return nil
}

// CheckCRLIssuer refuses an issuer whose key usage does not let its key sign a
// certificate revocation list. The caller MUST also check the signature.
//
// RFC 5280 Section 4.2.1.3: "If the keyUsage extension is present, then the subject public key
// MUST NOT be used to verify signatures on certificates or CRLs unless
// the corresponding keyCertSign or cRLSign bit is set."
//
// x509.RevocationList.CheckSignatureFrom reads presence from a non-zero value,
// so it accepts an extension that sets no bit. Safe for concurrent use.
func CheckCRLIssuer(issuer *x509.Certificate) error {
	if !hasKeyUsage(issuer) {
		return nil
	}
	if issuer.KeyUsage&x509.KeyUsageCRLSign == 0 {
		var problem textbuf.Buffer
		return opererr.New(
			problem.Str("the key usage of CA certificate ").Str(describe(issuer)).Str(" does not set cRLSign").String(),
			"that key may not sign a revocation list, so the list cannot be used (RFC 5280 Section 4.2.1.3)",
			"reissue that CA certificate with cRLSign in its key usage")
	}
	return nil
}

// EmptyKeyUsage says whether the certificate carries a key usage extension that
// sets no bit. A configuration refuses a CA certificate like that when it is
// loaded, because no certificate below it can ever be accepted.
//
// RFC 5280 Section 4.2.1.3: "When the
// keyUsage extension appears in a certificate, at least one of the bits
// MUST be set to 1."
//
// It does not ask for keyCertSign: a trust anchor may be the peer's own
// certificate, which signs nothing. Safe for concurrent use.
func EmptyKeyUsage(cert *x509.Certificate) bool {
	return hasKeyUsage(cert) && cert.KeyUsage == 0
}

// checkNameConstraints applies to the certificates below ca the name
// constraints crypto/x509 passes over. below is leaf first.
func checkNameConstraints(ca *x509.Certificate, below []*x509.Certificate) error {
	addresses := readAddressRules(ca)
	constrainsAddress := len(addresses.permitted)+len(addresses.excluded) > 0
	constrainsURI := len(ca.PermittedURIDomains)+len(ca.ExcludedURIDomains) > 0
	for i, cert := range below {
		// RFC 5280 Section 4.2.1.10: "Name constraints are not applied to self-issued certificates (unless
		// the certificate is the final certificate in the path)."
		// The final certificate is the leaf, which is first here.
		if i > 0 && bytes.Equal(cert.RawSubject, cert.RawIssuer) {
			continue
		}
		if constrainsAddress {
			if err := checkAddresses(addresses, cert); err != nil {
				return err
			}
		}
		if constrainsURI {
			if err := checkURIHosts(ca, cert); err != nil {
				return err
			}
		}
	}
	return nil
}

// Where a certificate holds a mail address, as a refusal names the place.
const (
	inSubject         = "subject"
	inAlternativeName = "subject alternative name"
)

// addressRules holds the rfc822Name constraints of one CA, read once for every
// address below it.
type addressRules struct {
	ca                  *x509.Certificate
	permitted, excluded []addressConstraint
}

// addressConstraint is one rfc822Name constraint. box is the mailbox it names,
// and nil when it names a host or a domain. unreadable is why it could not be
// read, which matters only once an address is compared with it.
type addressConstraint struct {
	text       string
	box        *mailbox
	unreadable error
}

func readAddressRules(ca *x509.Certificate) addressRules {
	return addressRules{
		ca:        ca,
		permitted: readAddressConstraints(ca.PermittedEmailAddresses),
		excluded:  readAddressConstraints(ca.ExcludedEmailAddresses),
	}
}

func readAddressConstraints(texts []string) []addressConstraint {
	constraints := make([]addressConstraint, 0, len(texts))
	for _, text := range texts {
		constraint := addressConstraint{text: text}
		if strings.Contains(text, "@") {
			box, ok := readMailbox(text)
			constraint.box = &box
			if !ok {
				var problem textbuf.Buffer
				constraint.unreadable = opererr.New(
					problem.Str("a CA on the certification path constrains mail addresses by ").Quoted(text).Str(", which is not a mail address").String(),
					"Ze cannot tell which certificates that constraint refuses (RFC 5280 Section 4.2.1.10)",
					"reissue the CA certificate with a mail address, a host name or a domain in that constraint")
			}
		}
		constraints = append(constraints, constraint)
	}
	return constraints
}

// checkAddresses applies the rfc822Name constraints of a CA to every mail address
// of cert: the emailAddress attributes of its subject, and the rfc822Names of
// its subjectAltName.
//
// RFC 5280 Section 4.2.1.10: "If a name constraints extension that is marked as critical
// imposes constraints on a particular name form, and an instance of
// that name form appears in the subject field or subjectAltName
// extension of a subsequent certificate, then the application MUST
// either process the constraint or reject the certificate."
//
// RFC 5280 Section 4.2.1.10: "When constraints are imposed on the
// rfc822Name name form, but the certificate does not include a subject
// alternative name, the rfc822Name constraint MUST be applied to the
// attribute of type emailAddress in the subject distinguished name."
//
// The second sentence is about a certificate with no subjectAltName. The first
// is not, so an address in the subject is judged whether or not there is one.
// crypto/x509 never judges the subject. It judges the subjectAltName by the
// rule for a dNSName, under which "example.net" also covers the hosts below it.
//
// The local part of a subject address is compared without regard to case,
// unlike an rfc822Name, because of what it is stored in. RFC 5280 Section
// 4.1.2.6: "emailAddress attribute values
// are not case-sensitive (e.g., "subscriber@example.com" is the same as
// "SUBSCRIBER@EXAMPLE.COM")."
func checkAddresses(rules addressRules, cert *x509.Certificate) error {
	for _, attribute := range cert.Subject.Names {
		if !attribute.Type.Equal(oidEmailAddress) {
			continue
		}
		address, ok := attribute.Value.(string)
		if !ok {
			return constrainedAddressError(rules.ca, cert, inSubject, "", "which is not text")
		}
		if err := checkAddress(rules, cert, inSubject, address, strings.EqualFold); err != nil {
			return err
		}
	}
	for _, address := range cert.EmailAddresses {
		if err := checkAddress(rules, cert, inAlternativeName, address, sameText); err != nil {
			return err
		}
	}
	return nil
}

func sameText(a, b string) bool { return a == b }

// checkAddress applies the rfc822Name constraints of a CA to one address, found in
// place. sameLocal compares two local parts. An address that cannot be read is
// refused, because no constraint can be applied to it.
func checkAddress(rules addressRules, cert *x509.Certificate, place, address string, sameLocal func(a, b string) bool) error {
	box, ok := readMailbox(address)
	if !ok {
		return constrainedAddressError(rules.ca, cert, place, address, "which is not a mail address")
	}
	if !mailHost(box.host) {
		return constrainedAddressError(rules.ca, cert, place, address, "whose host is not a domain name or an address in brackets")
	}
	excluded, err := matchesAnyAddress(rules.excluded, box, sameLocal)
	if err != nil {
		return err
	}
	if excluded {
		return constrainedAddressError(rules.ca, cert, place, address, "which that CA excludes")
	}
	if len(rules.permitted) == 0 {
		return nil
	}
	permitted, err := matchesAnyAddress(rules.permitted, box, sameLocal)
	if err != nil {
		return err
	}
	if !permitted {
		return constrainedAddressError(rules.ca, cert, place, address, "which that CA does not permit")
	}
	return nil
}

func constrainedAddressError(ca, cert *x509.Certificate, place, address, why string) error {
	var problem textbuf.Buffer
	problem.Str("CA ").Str(describe(ca)).Str(" constrains mail addresses, and the ").Str(place).
		Str(" of certificate ").Str(describe(cert)).Str(" holds ").Quoted(address).Str(", ").Str(why)
	return opererr.New(problem.String(),
		"a certificate may hold only the mail addresses every CA above it allows (RFC 5280 Section 4.2.1.10)",
		"reissue the certificate without that mail address, or with one the CA permits")
}

// mailbox is a mail address as RFC 2821 Section 4.1.2 defines one. local is the
// local part with its quotes and backslashes resolved, so two spellings of one
// mailbox read the same.
type mailbox struct {
	local, host string
}

// readMailbox reads an address, and says whether it is one. The host is not
// checked here (mailHost).
//
// RFC 2821 Section 4.1.2 writes a local part as a Dot-string or as a
// Quoted-string, and lets a backslash quote the character after it. So
// "root"@example.org and r\oot@example.org are both root@example.org, and a
// comparison of the text would let either past an exclusion of that mailbox.
//
// It reads every address crypto/x509 reads in a constraint or a subjectAltName,
// the backslash outside quotes included, so it refuses none that a parsed
// certificate holds.
func readMailbox(text string) (mailbox, bool) {
	rest, quoted := strings.CutPrefix(text, `"`)
	local := make([]byte, 0, len(text))
	for {
		if rest == "" {
			return mailbox{}, false
		}
		char := rest[0]
		rest = rest[1:]
		if quoted && char == '"' {
			host, ok := strings.CutPrefix(rest, "@")
			return mailbox{local: string(local), host: host}, ok
		}
		if !quoted && char == '@' {
			return mailbox{local: string(local), host: rest}, dotString(string(local))
		}
		switch {
		case char == '\\':
			if rest == "" {
				return mailbox{}, false
			}
			char = rest[0]
			rest = rest[1:]
		case !quoted && !atomByte(char):
			return mailbox{}, false
		}
		if char > unicode.MaxASCII {
			return mailbox{}, false
		}
		local = append(local, char)
	}
}

// dotString says whether an unquoted local part is atoms with one dot between
// each two.
func dotString(local string) bool {
	for atom := range strings.SplitSeq(local, ".") {
		if atom == "" {
			return false
		}
	}
	return true
}

// atomByte says whether a byte may stand unquoted in a local part: the atext of
// RFC 2822 Section 3.2.4, and the dot between two atoms.
func atomByte(char byte) bool {
	return hostByte(char) || strings.IndexByte("!#$%&'*+/=?^`{|}~.", char) >= 0
}

// matchesAnyAddress says whether a mailbox falls within one of the rfc822Name
// constraints. sameLocal compares two local parts.
//
// RFC 5280 Section 4.2.1.10: "A name constraint for Internet mail addresses MAY specify a
// particular mailbox, all addresses at a particular host, or all
// mailboxes in a domain."
//
// It answers an error for a constraint it cannot read, which might be the one
// that excludes the mailbox.
func matchesAnyAddress(constraints []addressConstraint, box mailbox, sameLocal func(a, b string) bool) (bool, error) {
	for _, constraint := range constraints {
		if constraint.unreadable != nil {
			return false, constraint.unreadable
		}
		if constraint.box == nil {
			if coversHost(constraint.text, box.host) {
				return true, nil
			}
			continue
		}
		if sameLocal(constraint.box.local, box.local) && sameMailHost(constraint.box.host, box.host) {
			return true, nil
		}
	}
	return false, nil
}

// mailHost says whether a mailbox may have this host: a domain name, or an
// address in brackets.
func mailHost(host string) bool {
	if _, ok := hostLabels(host); ok {
		return true
	}
	_, ok := addressLiteral(host)
	return ok
}

// addressLiteral reads a mail host written as an address in brackets, such as
// [192.0.2.1] or [IPv6:2001:db8::1], and says whether it is one.
//
// RFC 5280 Section 4.2.1.6: "The format of an
// rfc822Name is a "Mailbox" as defined in Section 4.1.2 of [RFC2821]."
//
// That definition allows an address literal where it allows a domain name. The
// address names no host, so a constraint on a host or a domain does not cover
// it. The empty constraint, which covers every host, does, and so does one on
// that mailbox. A literal of any other address family is not read.
func addressLiteral(host string) (netip.Addr, bool) {
	inside, ok := strings.CutPrefix(host, "[")
	if !ok {
		return netip.Addr{}, false
	}
	inside, ok = strings.CutSuffix(inside, "]")
	if !ok {
		return netip.Addr{}, false
	}
	const tag = "IPv6:"
	tagged := len(inside) >= len(tag) && strings.EqualFold(inside[:len(tag)], tag)
	if tagged {
		inside = inside[len(tag):]
	}
	address, err := netip.ParseAddr(inside)
	if err != nil {
		return netip.Addr{}, false
	}
	if address.Zone() != "" {
		return netip.Addr{}, false
	}
	if address.Is6() != tagged {
		return netip.Addr{}, false
	}
	return address, true
}

// sameMailHost says whether two mailboxes are on one host. Two literals are
// compared by their address, because one IPv6 address has several spellings and
// another one MUST NOT pass the exclusion of a mailbox.
func sameMailHost(a, b string) bool {
	if strings.EqualFold(a, b) {
		return true
	}
	first, ok := addressLiteral(a)
	if !ok {
		return false
	}
	second, ok := addressLiteral(b)
	return ok && first == second
}

// coversHost says whether a constraint on mail addresses or on URIs, written as
// a host or a domain, covers host.
//
// RFC 5280 Section 4.2.1.10, on URIs: "When the constraint does not begin with
// a period, it specifies a host." And on mail addresses: "To indicate all Internet mail addresses on a
// particular host, the constraint is specified as the host name."
//
// So "example.net" covers that host alone, and ".example.net" covers every host
// below it but not that one. A constraint on a dNSName reads differently.
func coversHost(constraint, host string) bool {
	switch {
	case constraint == "":
		// The empty name is the root of every domain, so it covers them all.
		return true
	case constraint[0] == '.':
		return len(host) > len(constraint) && strings.EqualFold(host[len(host)-len(constraint):], constraint)
	}
	return strings.EqualFold(constraint, host)
}

// checkURIHosts refuses a certificate below a CA that constrains URIs when one
// of its URIs does not name its host by a fully qualified domain name, or names
// a host the CA does not permit.
//
// RFC 5280 Section 4.2.1.10: "If a constraint is applied to the
// uniformResourceIdentifier name form and a subsequent certificate
// includes a subjectAltName extension with a uniformResourceIdentifier
// that does not include an authority component with a host name
// specified as a fully qualified domain name (e.g., if the URI either
// does not include an authority component or includes an authority
// component in which the host name is specified as an IP address), then
// the application MUST reject the certificate."
//
// crypto/x509 refuses the two shapes of the example. It lets the others through
// when the CA only excludes names, because an unqualified host matches no
// excluded one.
//
// The excluded constraints are not read again here. crypto/x509 applies them by
// the rule for a dNSName, which refuses every host they cover, and more.
func checkURIHosts(ca, cert *x509.Certificate) error {
	for _, uri := range cert.URIs {
		if !qualifiedHost(uri.Host, uri.Hostname()) {
			return constrainedURIError(ca, cert, uri, "whose host is not a fully qualified domain name",
				"reissue the certificate with a full host name in that URI, such as router.example.net")
		}
		if len(ca.PermittedURIDomains) == 0 {
			continue
		}
		covers := func(constraint string) bool { return coversHost(constraint, uri.Hostname()) }
		if !slices.ContainsFunc(ca.PermittedURIDomains, covers) {
			return constrainedURIError(ca, cert, uri, "whose host that CA does not permit",
				"reissue the certificate without that URI, or with a host the CA permits")
		}
	}
	return nil
}

func constrainedURIError(ca, cert *x509.Certificate, uri *url.URL, why, fix string) error {
	var problem textbuf.Buffer
	problem.Str("CA ").Str(describe(ca)).Str(" constrains URIs, and certificate ").Str(describe(cert)).
		Str(" holds URI ").Quoted(uri.Redacted()).Str(", ").Str(why)
	return opererr.New(problem.String(),
		"a certificate may hold only the URIs every CA above it allows (RFC 5280 Section 4.2.1.10)", fix)
}

// qualifiedHost says whether the host of a URI is a fully qualified domain
// name. authority is the host as the URI writes it, with any port, and name is
// the host alone.
//
// RFC 5280 does not define the term. Ze takes it as the full name of a system
// and not its hostname alone, so a single label is not one
// (docs/architecture/pki/pki-store.md, "Certification path rules").
func qualifiedHost(authority, name string) bool {
	if strings.HasPrefix(authority, "[") {
		// Brackets hold an IP literal, never a name.
		return false
	}
	if _, err := netip.ParseAddr(name); err == nil {
		return false
	}
	labels, ok := hostLabels(name)
	if !ok {
		return false
	}
	if labels < 2 {
		return false
	}
	// A last label of digits is an address in a form netip does not read, such
	// as 192.168.001.001. No top-level domain is a number.
	last := name[strings.LastIndexByte(name, '.')+1:]
	return strings.Trim(last, "0123456789") != ""
}

// hostLabels counts the labels of a domain name, and says whether it is one:
// labels that are not empty, made of letters, digits, hyphens and underscores.
// A name that ends in a dot is not one here, because no constraint is written
// that way (crypto/x509 refuses it at parse), so none could ever match it.
func hostLabels(name string) (int, bool) {
	labels := 0
	for label := range strings.SplitSeq(name, ".") {
		if label == "" {
			return 0, false
		}
		for _, char := range []byte(label) {
			if !hostByte(char) {
				return 0, false
			}
		}
		labels++
	}
	return labels, true
}

func hostByte(char byte) bool {
	switch {
	case char >= 'a' && char <= 'z', char >= 'A' && char <= 'Z', char >= '0' && char <= '9':
		return true
	}
	return char == '-' || char == '_'
}

// hasKeyUsage says whether the certificate carries a key usage extension,
// whatever bits it sets.
func hasKeyUsage(cert *x509.Certificate) bool {
	for _, extension := range cert.Extensions {
		if extension.Id.Equal(oidKeyUsage) {
			return true
		}
	}
	return false
}

// describe names a certificate for an operator by its subject and serial
// number. The two together tell apart two certificates of one CA.
func describe(cert *x509.Certificate) string {
	var tb textbuf.Buffer
	return tb.Quoted(cert.Subject.String()).Str(" (serial ").Str(cert.SerialNumber.String()).Byte(')').String()
}
