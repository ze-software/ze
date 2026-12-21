// Design: docs/architecture/ike/ipsec-6-ikev2-crypto.md -- IKEv2 certificate payload handling
// Related: cert_payload.go -- getRemoteCert, the reader every case drives
// Related: ../../../core/certpath/certpath.go -- the path rules these cases reach through it
// Related: rfc5280_peer_certificate_fields_test.go -- the certificate builders these cases use
//
// VALIDATES: getRemoteCert refuses a peer whose chain breaks a rule of RFC 5280 that
// crypto/x509 passes over: an issuer whose key usage sets no bit, a subject emailAddress
// outside the mail address constraints of a CA above it, an alternative name below a host its
// CA names, and a URI with an unqualified host below a CA that constrains URIs.
// PREVENTS: an IKE peer authenticating with a certificate its own CA was not allowed to
// issue. Every refusal is asserted beside the closest chain that must be accepted.

package engine

import (
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"net/url"
	"strings"
	"testing"
)

// emptyKeyUsage is a key usage extension that is present and sets no bit: a BIT STRING of
// no bits.
func emptyKeyUsage() pkix.Extension {
	return pkix.Extension{Id: oidExtensionKeyUsage, Critical: true, Value: []byte{0x03, 0x01, 0x00}}
}

// constrainedAuthority mints an intermediate whose critical name constraints edit sets.
func constrainedAuthority(t *testing.T, commonName string, issuer *mintedCertificate, edit func(template *x509.Certificate)) *mintedCertificate {
	t.Helper()
	template := authorityTemplate(commonName)
	template.PermittedDNSDomainsCritical = true
	edit(template)
	return mintCertificate(t, template, issuer)
}

// refusedNaming asserts that a certificate was refused, and that the refusal says detail.
func refusedNaming(t *testing.T, what string, err error, detail string) {
	t.Helper()
	if err == nil {
		t.Errorf("%s was accepted, want a refusal that says %q", what, detail)
		return
	}
	if !strings.Contains(err.Error(), detail) {
		t.Errorf("%s was refused for %v, want a refusal that says %q", what, err, detail)
	}
}

// TestRFC5280IssuerKeyUsageMustAllowCertificateSigning checks which key usage lets a CA
// certificate issue a peer's certificate.
//
// Method: CAs that differ only in their key usage extension sign a leaf each, once as an
// intermediate and once as the ca-certificate.
func TestRFC5280IssuerKeyUsageMustAllowCertificateSigning(t *testing.T) {
	const refusal = "does not set keyCertSign"
	withoutBits := func() *x509.Certificate {
		template := authorityTemplate("usage-authority")
		template.KeyUsage = 0
		template.ExtraExtensions = []pkix.Extension{emptyKeyUsage()}
		return template
	}

	// RFC requirement: RFC5280-4.2.1.3-3 positive -- a leaf is refused when the certificate
	// of the intermediate or of the ca-certificate that signed it carries a key usage
	// extension that sets no bit, so that keyCertSign is not set.
	root := mintAnchor(t, authorityTemplate("usage-root"))
	intermediate := mintCertificate(t, withoutBits(), root)
	if !hasCertExtension(intermediate.cert, oidExtensionKeyUsage) || intermediate.cert.KeyUsage != 0 {
		t.Fatalf("the intermediate reads as key usage %d, want an extension that sets no bit", intermediate.cert.KeyUsage)
	}
	_, err := presentCertificate(t, mintCertificate(t, peerTemplate("peer.example.net"), intermediate), intermediate)
	refusedNaming(t, "a leaf of an intermediate with an empty key usage", err, refusal)

	anchor := mintAnchor(t, withoutBits())
	_, err = presentCertificate(t, mintCertificate(t, peerTemplate("peer.example.net"), anchor))
	refusedNaming(t, "a leaf of a ca-certificate with an empty key usage", err, refusal)

	// RFC requirement: RFC5280-4.2.1.3-3 negative -- the leaf is accepted when that extension
	// sets keyCertSign, and when the issuing certificate carries no key usage extension.
	root = mintAnchor(t, authorityTemplate("usage-root"))
	signing := mintCertificate(t, authorityTemplate("usage-signing"), root)
	acceptedCertificate(t, mintCertificate(t, peerTemplate("peer.example.net"), signing), signing)

	silent := authorityTemplate("usage-absent")
	silent.KeyUsage = 0
	absent := mintCertificate(t, silent, root)
	if hasCertExtension(absent.cert, oidExtensionKeyUsage) {
		t.Fatal("the intermediate carries a key usage extension, want none")
	}
	acceptedCertificate(t, mintCertificate(t, peerTemplate("peer.example.net"), absent), absent)
}

// addressedPeer is an end-entity template whose subject holds an emailAddress attribute.
func addressedPeer(address string, dnsNames ...string) *x509.Certificate {
	template := peerTemplate(dnsNames...)
	template.Subject.ExtraNames = []pkix.AttributeTypeAndValue{{
		Type:  asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 1},
		Value: asn1.RawValue{Tag: asn1.TagIA5String, Bytes: []byte(address)},
	}}
	return template
}

// subjectAddressCases presents leaves with the dNSNames given and an emailAddress in the
// subject, below a CA that permits example.net and one that excludes example.org, and
// answers what each address met under each CA.
func subjectAddressCases(t *testing.T, dnsNames ...string) (outside, inside map[string]error) {
	t.Helper()
	root := mintAnchor(t, authorityTemplate("address-root"))
	permitting := constrainedAuthority(t, "address-permitting", root, func(template *x509.Certificate) {
		template.PermittedEmailAddresses = []string{"example.net"}
	})
	excluding := constrainedAuthority(t, "address-excluding", root, func(template *x509.Certificate) {
		template.ExcludedEmailAddresses = []string{"example.org"}
	})
	unconstrained := mintCertificate(t, authorityTemplate("address-unconstrained"), root)

	present := func(address string, issuer *mintedCertificate) error {
		leaf := mintCertificate(t, addressedPeer(address, dnsNames...), issuer)
		if hasCertExtension(leaf.cert, oidSubjectAltName) != (len(dnsNames) > 0) {
			t.Fatalf("the leaf for %s does not have the subject alternative name the case asks for", address)
		}
		_, err := presentCertificate(t, leaf, issuer)
		return err
	}
	outside = map[string]error{
		"an address the CA does not permit": present("ops@example.org", permitting),
		"an address the CA excludes":        present("ops@example.org", excluding),
	}
	inside = map[string]error{
		"an address the CA permits":            present("ops@example.net", permitting),
		"an address the CA does not exclude":   present("ops@example.net", excluding),
		"an address below an unconstrained CA": present("ops@example.org", unconstrained),
	}
	return outside, inside
}

// TestRFC5280SubjectAddressMeetsTheNameConstraints checks an emailAddress in the subject of
// a leaf that also has a subject alternative name.
//
// Method: the leaf's subject alternative name holds a dNSName alone, so the subject is the
// only place a mail address appears.
func TestRFC5280SubjectAddressMeetsTheNameConstraints(t *testing.T) {
	outside, inside := subjectAddressCases(t, "peer.example.net")

	// RFC requirement: RFC5280-4.2.1.10-2 positive -- below a CA whose critical name
	// constraints cover mail addresses, a leaf whose subject holds an emailAddress outside
	// them is refused, although it has a subject alternative name with no mail address.
	for what, err := range outside {
		refusedNaming(t, what, err, "constrains mail addresses")
	}
	// RFC requirement: RFC5280-4.2.1.10-2 negative -- the leaf is accepted when the address
	// meets the constraints, and when no CA above it constrains mail addresses.
	for what, err := range inside {
		if err != nil {
			t.Errorf("%s was refused: %v", what, err)
		}
	}
}

// TestRFC5280SubjectAddressStandsInForAMissingAlternativeName checks an emailAddress in the
// subject of a leaf with no subject alternative name.
func TestRFC5280SubjectAddressStandsInForAMissingAlternativeName(t *testing.T) {
	outside, inside := subjectAddressCases(t)

	// RFC requirement: RFC5280-4.2.1.10-5 positive -- a leaf with no subject alternative name
	// is refused when the emailAddress of its subject is outside the rfc822Name constraints
	// of a CA above it.
	for what, err := range outside {
		refusedNaming(t, what, err, "constrains mail addresses")
	}
	// RFC requirement: RFC5280-4.2.1.10-5 negative -- the leaf is accepted when that address
	// meets the constraints, and when no CA above it constrains mail addresses.
	for what, err := range inside {
		if err != nil {
			t.Errorf("%s was refused: %v", what, err)
		}
	}
}

// TestRFC5280AlternativeNameMeetsAHostConstraint checks the rfc822Names and URIs a leaf may
// hold below a CA that permits one host, and below one that permits a domain.
//
// Method: "example.net" permits that host and ".example.net" the hosts below it. crypto/x509
// reads the first as it reads a dNSName, which would also permit the hosts below. Each leaf
// holds one mail address or one URI.
func TestRFC5280AlternativeNameMeetsAHostConstraint(t *testing.T) {
	const onHost, belowHost = "example.net", "router.example.net"
	root := mintAnchor(t, authorityTemplate("host-root"))
	permitting := func(constraint string) *mintedCertificate {
		return constrainedAuthority(t, "host-permitting", root, func(template *x509.Certificate) {
			template.PermittedEmailAddresses = []string{constraint}
			template.PermittedURIDomains = []string{constraint}
		})
	}
	host, domain := permitting("example.net"), permitting(".example.net")
	presentAddress := func(name string, issuer *mintedCertificate) error {
		template := peerTemplate("peer.example.net")
		template.EmailAddresses = []string{"ops@" + name}
		_, err := presentCertificate(t, mintCertificate(t, template, issuer), issuer)
		return err
	}
	presentURI := func(name string, issuer *mintedCertificate) error {
		template := peerTemplate("peer.example.net")
		template.URIs = []*url.URL{{Scheme: "https", Host: name, Path: "/"}}
		_, err := presentCertificate(t, mintCertificate(t, template, issuer), issuer)
		return err
	}

	// RFC requirement: RFC5280-4.2.1.10-2 positive -- below a CA whose critical name
	// constraints permit one host, for mail addresses and for URIs, a leaf is refused when
	// its subject alternative name holds a mail address or a URI on a host below that one.
	refusedNaming(t, "a mail address below the host", presentAddress(belowHost, host), "which that CA does not permit")
	refusedNaming(t, "a URI below the host", presentURI(belowHost, host), "whose host that CA does not permit")

	// RFC requirement: RFC5280-4.2.1.10-2 negative -- the leaf is accepted when that name is
	// on the permitted host itself, and when the CA permits the domain with a leading period.
	for what, err := range map[string]error{
		"a mail address on the host":             presentAddress(onHost, host),
		"a URI on the host":                      presentURI(onHost, host),
		"a mail address in the permitted domain": presentAddress(belowHost, domain),
		"a URI in the permitted domain":          presentURI(belowHost, domain),
	} {
		if err != nil {
			t.Errorf("%s was refused: %v", what, err)
		}
	}
}

// TestRespelledMailboxMeetsTheExclusion checks that a leaf does not pass the exclusion of one
// mailbox by writing its local part another way, in the subject or in an rfc822Name.
func TestRespelledMailboxMeetsTheExclusion(t *testing.T) {
	root := mintAnchor(t, authorityTemplate("mailbox-root"))
	for _, constraint := range []string{"root@example.org", `"root"@example.org`} {
		excluding := constrainedAuthority(t, "mailbox-excluding", root, func(template *x509.Certificate) {
			template.ExcludedEmailAddresses = []string{constraint}
		})
		inSubject := func(address string) error {
			_, err := presentCertificate(t, mintCertificate(t, addressedPeer(address, "peer.example.net"), excluding), excluding)
			return err
		}
		inExtension := func(address string) error {
			template := peerTemplate("peer.example.net")
			template.EmailAddresses = []string{address}
			_, err := presentCertificate(t, mintCertificate(t, template, excluding), excluding)
			return err
		}

		for _, address := range []string{
			"root@example.org", "ROOT@example.org", `"root"@example.org`, `r\oot@example.org`,
			" root@example.org", "Root <root@example.org>",
		} {
			refusedNaming(t, "subject address "+address, inSubject(address), "constrains mail addresses")
		}
		for _, address := range []string{`"root"@example.org`, `r\oot@example.org`} {
			if err := inExtension(address); err == nil {
				t.Errorf("rfc822Name %s was accepted below a CA that excludes %s", address, constraint)
			}
		}
		if err := inSubject("ops@example.org"); err != nil {
			t.Errorf("a subject address of another mailbox was refused: %v", err)
		}
		// The local part of an rfc822Name is case-sensitive, so this is another mailbox.
		if err := inExtension("ROOT@example.org"); err != nil {
			t.Errorf("an rfc822Name of another mailbox was refused: %v", err)
		}
	}
}

// TestRFC5280ConstrainedURINeedsAQualifiedHost checks the URIs a leaf may hold below a CA
// that constrains URIs.
//
// Method: the CA excludes example.org and permits nothing by name, so no URI here is refused
// for matching. Each leaf holds one URI.
func TestRFC5280ConstrainedURINeedsAQualifiedHost(t *testing.T) {
	root := mintAnchor(t, authorityTemplate("uri-root"))
	excluding := constrainedAuthority(t, "uri-excluding", root, func(template *x509.Certificate) {
		template.ExcludedURIDomains = []string{"example.org"}
	})
	unconstrained := mintCertificate(t, authorityTemplate("uri-unconstrained"), root)

	present := func(text string, issuer *mintedCertificate) error {
		uri, err := url.Parse(text)
		if err != nil {
			t.Fatalf("parse %s: %v", text, err)
		}
		template := peerTemplate("peer.example.net")
		template.URIs = []*url.URL{uri}
		_, err = presentCertificate(t, mintCertificate(t, template, issuer), issuer)
		return err
	}

	// RFC requirement: RFC5280-4.2.1.10-4 positive -- below a CA that constrains URIs, a leaf
	// is refused when its URI has no authority, names its host by an IP address in either
	// notation, or names it by a single label.
	for _, tc := range []struct{ uri, detail string }{
		{"urn:example:router", "cannot be matched against constraints"},
		{"https://192.0.2.1/", "cannot be matched against constraints"},
		{"https://192.168.001.001/", "not a fully qualified domain name"},
		{"https://router/", "not a fully qualified domain name"},
		{"https://router:8443/", "not a fully qualified domain name"},
	} {
		refusedNaming(t, tc.uri, present(tc.uri, excluding), tc.detail)
		// RFC requirement: RFC5280-4.2.1.10-4 negative -- each of those URIs is accepted below
		// a CA that does not constrain URIs, and a URI with a fully qualified host is accepted
		// below the CA that does.
		if err := present(tc.uri, unconstrained); err != nil {
			t.Errorf("%s was refused below a CA with no constraint: %v", tc.uri, err)
		}
	}
	for _, uri := range []string{"https://router.example.net/", "https://router.example.net:8443/status"} {
		if err := present(uri, excluding); err != nil {
			t.Errorf("%s was refused: %v", uri, err)
		}
	}
}
