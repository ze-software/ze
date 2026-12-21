// Design: docs/architecture/pki/pki-store.md -- the local CA that issues leaves
// Related: rfc5280_ca_profile_test.go -- the fields Ze's template sets on the same certificates
//
// VALIDATES: the octets of the certificates Ze issues: the local CA root generateRoot
// mints, the leaf Root.IssueLeafFor signs and the self-signed web certificate
// selfcert.GenerateWebCertWithNames writes. crypto/x509 decides every field asserted here,
// so the DER is read with encoding/asn1 alone and never through x509.ParseCertificate,
// which answers normalized values whatever the encoding was.
// PREVENTS: a Go release, or a template change, that encodes a date, a name, an address
// or an extension in a form RFC 5280 forbids while every parsed field still reads right.

package pki

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"math/big"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ze-software/ze/internal/core/selfcert"
)

// Extension identifiers of RFC 5280 Section 4.2.1 this file reads.
var (
	oidSubjectKeyIdentifier   = asn1.ObjectIdentifier{2, 5, 29, 14}
	oidSubjectAlternativeName = asn1.ObjectIdentifier{2, 5, 29, 17}
	oidAuthorityKeyIdentifier = asn1.ObjectIdentifier{2, 5, 29, 35}
)

// generalNameIPAddress is the tag of the iPAddress choice of GeneralName (RFC 5280
// Section 4.2.1.6).
const generalNameIPAddress = 7

// derExtension is one Extension of a certificate as it is encoded.
type derExtension struct {
	id       asn1.ObjectIdentifier
	critical bool
	value    []byte
}

// derCertificate holds the encoded elements of one certificate.
type derCertificate struct {
	name           string
	version        []byte // the whole [0] element, nil when the encoding omits it
	innerAlgorithm []byte // tbsCertificate.signature
	outerAlgorithm []byte // signatureAlgorithm
	issuer         []byte
	subject        []byte
	notBefore      asn1.RawValue
	notAfter       asn1.RawValue
	trailing       []asn1.RawValue // every element after subjectPublicKeyInfo
	extensions     []derExtension
}

// extension answers the certificate's one extension with that identifier, and fails the
// test when it carries none or several.
func (c *derCertificate) extension(t *testing.T, id asn1.ObjectIdentifier) derExtension {
	t.Helper()
	var found []derExtension
	for _, ext := range c.extensions {
		if ext.id.Equal(id) {
			found = append(found, ext)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%s carries extension %s %d times, want once", c.name, id, len(found))
	}
	return found[0]
}

// derElements splits the content octets of a constructed element into its elements.
func derElements(t *testing.T, what string, content []byte) []asn1.RawValue {
	t.Helper()
	var elements []asn1.RawValue
	for rest := content; len(rest) > 0; {
		var element asn1.RawValue
		next, err := asn1.Unmarshal(rest, &element)
		if err != nil {
			t.Fatalf("%s: read an element: %v", what, err)
		}
		elements = append(elements, element)
		rest = next
	}
	return elements
}

// derSequence reads der as exactly one SEQUENCE and answers its elements.
func derSequence(t *testing.T, what string, der []byte) []asn1.RawValue {
	t.Helper()
	outer := derElements(t, what, der)
	if len(outer) != 1 {
		t.Fatalf("%s holds %d elements, want one SEQUENCE", what, len(outer))
	}
	if outer[0].Class != asn1.ClassUniversal || outer[0].Tag != asn1.TagSequence {
		t.Fatalf("%s has class %d tag %d, want a SEQUENCE", what, outer[0].Class, outer[0].Tag)
	}
	return derElements(t, what, outer[0].Bytes)
}

// readDERCertificate splits one certificate into the elements RFC 5280 Section 4.1 names:
//
//	Certificate ::= SEQUENCE { tbsCertificate, signatureAlgorithm, signatureValue }
//	TBSCertificate ::= SEQUENCE { version [0], serialNumber, signature, issuer, validity,
//	    subject, subjectPublicKeyInfo, issuerUniqueID [1], subjectUniqueID [2], extensions [3] }
func readDERCertificate(t *testing.T, name string, der []byte) *derCertificate {
	t.Helper()
	parts := derSequence(t, name, der)
	if len(parts) != 3 {
		t.Fatalf("%s holds %d elements, want 3", name, len(parts))
	}
	cert := &derCertificate{name: name, outerAlgorithm: parts[1].FullBytes}

	tbs := derSequence(t, name+" tbsCertificate", parts[0].FullBytes)
	if len(tbs) > 0 && tbs[0].Class == asn1.ClassContextSpecific && tbs[0].Tag == 0 {
		cert.version = tbs[0].FullBytes
		tbs = tbs[1:]
	}
	if len(tbs) < 6 {
		t.Fatalf("%s tbsCertificate holds %d elements after its version, want at least 6", name, len(tbs))
	}
	cert.innerAlgorithm = tbs[1].FullBytes
	cert.issuer = tbs[2].FullBytes
	cert.subject = tbs[4].FullBytes
	cert.trailing = tbs[6:]

	validity := derSequence(t, name+" validity", tbs[3].FullBytes)
	if len(validity) != 2 {
		t.Fatalf("%s validity holds %d dates, want 2", name, len(validity))
	}
	cert.notBefore, cert.notAfter = validity[0], validity[1]

	for _, element := range cert.trailing {
		if element.Class != asn1.ClassContextSpecific || element.Tag != 3 {
			continue
		}
		for _, ext := range derSequence(t, name+" extensions", element.Bytes) {
			cert.extensions = append(cert.extensions, readDERExtension(t, name, ext.FullBytes))
		}
	}
	return cert
}

// readDERExtension reads one Extension ::= SEQUENCE { extnID, critical BOOLEAN DEFAULT
// FALSE, extnValue OCTET STRING }.
func readDERExtension(t *testing.T, name string, der []byte) derExtension {
	t.Helper()
	fields := derSequence(t, name+" extension", der)
	if len(fields) != 2 && len(fields) != 3 {
		t.Fatalf("%s: an extension holds %d fields, want 2 or 3", name, len(fields))
	}
	var ext derExtension
	if _, err := asn1.Unmarshal(fields[0].FullBytes, &ext.id); err != nil {
		t.Fatalf("%s: read an extension identifier: %v", name, err)
	}
	if len(fields) == 3 {
		if _, err := asn1.Unmarshal(fields[1].FullBytes, &ext.critical); err != nil {
			t.Fatalf("%s: read the critical flag of %s: %v", name, ext.id, err)
		}
	}
	if _, err := asn1.Unmarshal(fields[len(fields)-1].FullBytes, &ext.value); err != nil {
		t.Fatalf("%s: read the value of %s: %v", name, ext.id, err)
	}
	return ext
}

// derAttribute is one AttributeTypeAndValue of a distinguished name as it is encoded.
type derAttribute struct {
	id    asn1.ObjectIdentifier
	tag   int
	value string
}

// derDistinguishedName reads der as a Name and fails the test on any other structure:
//
//	RDNSequence ::= SEQUENCE OF RelativeDistinguishedName
//	RelativeDistinguishedName ::= SET SIZE (1..MAX) OF AttributeTypeAndValue
//	AttributeTypeAndValue ::= SEQUENCE { type OBJECT IDENTIFIER, value ANY }
func derDistinguishedName(t *testing.T, what string, der []byte) []derAttribute {
	t.Helper()
	var attributes []derAttribute
	for _, rdn := range derSequence(t, what, der) {
		if rdn.Class != asn1.ClassUniversal || rdn.Tag != asn1.TagSet {
			t.Fatalf("%s: a relative distinguished name has class %d tag %d, want a SET", what, rdn.Class, rdn.Tag)
		}
		members := derElements(t, what, rdn.Bytes)
		if len(members) == 0 {
			t.Fatalf("%s: a relative distinguished name is empty", what)
		}
		for _, member := range members {
			pair := derSequence(t, what+" attribute", member.FullBytes)
			if len(pair) != 2 {
				t.Fatalf("%s: an attribute holds %d fields, want a type and a value", what, len(pair))
			}
			attribute := derAttribute{tag: pair[1].Tag, value: string(pair[1].Bytes)}
			if _, err := asn1.Unmarshal(pair[0].FullBytes, &attribute.id); err != nil {
				t.Fatalf("%s: read an attribute type: %v", what, err)
			}
			attributes = append(attributes, attribute)
		}
	}
	return attributes
}

// issuedHosts are the names the issued leaf and the web certificate are asked to carry.
// The IPv6 address has a different value in each group, so an octet out of place shows.
var issuedHosts = []string{"node.example.net", "192.0.2.1", "2001:db8:1:2:3:4:5:6"}

// issueCertificates runs the three producers of certificates in Ze and reads what each
// one wrote. Every certificate outlives the call by validity.
func issueCertificates(t *testing.T, validity time.Duration) (root, leaf, web *derCertificate) {
	t.Helper()
	ca, _, _, err := generateRoot(validity)
	if err != nil {
		t.Fatalf("generateRoot: %v", err)
	}
	issued, err := ca.IssueLeafFor("ze-test", issuedHosts, validity)
	if err != nil {
		t.Fatalf("IssueLeafFor: %v", err)
	}
	webPEM, _, err := selfcert.GenerateWebCertWithNames("192.0.2.7:443", issuedHosts, validity)
	if err != nil {
		t.Fatalf("GenerateWebCertWithNames: %v", err)
	}
	block, _ := pem.Decode(webPEM)
	if block == nil {
		t.Fatal("the web certificate is not PEM")
	}
	return readDERCertificate(t, "the root", ca.cert.Raw),
		readDERCertificate(t, "the leaf", issued.Certificate[0]),
		readDERCertificate(t, "the web certificate", block.Bytes)
}

// TestRFC5280IssuedCertificatesEncodeTheProfile reads the structure, the extension list
// and the key usage bits of all three certificates.
//
// Method: one root, one leaf and one web certificate are issued, split into their DER
// elements, and every rule is asserted on the octets.
func TestRFC5280IssuedCertificatesEncodeTheProfile(t *testing.T) {
	root, leaf, web := issueCertificates(t, time.Hour)

	for _, cert := range []*derCertificate{root, leaf, web} {
		// RFC requirement: RFC5280-4.1.1.2-1 positive -- in the root, the leaf and the web
		// certificate, the signatureAlgorithm octets equal the octets of the signature
		// field of tbsCertificate.
		if len(cert.outerAlgorithm) == 0 || !bytes.Equal(cert.outerAlgorithm, cert.innerAlgorithm) {
			t.Errorf("%s: signatureAlgorithm is % x and tbsCertificate.signature is % x", cert.name, cert.outerAlgorithm, cert.innerAlgorithm)
		}

		// RFC requirement: RFC5280-4.1.2.1-1 positive -- all three certificates carry
		// extensions, and the version of each is encoded as [0] INTEGER 2 (a0 03 02 01 02).
		// RFC requirement: RFC5280-4.1.2.9-1 positive -- all three certificates carry the
		// extensions field, and the version of each is encoded as 2, which is version 3.
		if len(cert.extensions) == 0 {
			t.Errorf("%s carries no extension", cert.name)
		}
		if want := []byte{0xa0, 0x03, 0x02, 0x01, 0x02}; !bytes.Equal(cert.version, want) {
			t.Errorf("%s: the version is % x, want % x", cert.name, cert.version, want)
		}

		// RFC requirement: RFC5280-4.1.2.8-1 positive -- the only element after
		// subjectPublicKeyInfo in each certificate is [3], so neither unique identifier
		// field appears, in a certificate of any version.
		// RFC requirement: RFC5280-4.1.2.8-2 positive -- no certificate Ze issues carries
		// issuerUniqueID [1] or subjectUniqueID [2].
		if len(cert.trailing) != 1 || cert.trailing[0].Class != asn1.ClassContextSpecific || cert.trailing[0].Tag != 3 {
			t.Errorf("%s: the elements after subjectPublicKeyInfo are %+v, want the extensions field alone", cert.name, cert.trailing)
		}

		// RFC requirement: RFC5280-4.2-3 positive -- no extension identifier occurs twice in
		// the root, the leaf or the web certificate.
		seen := make(map[string]bool, len(cert.extensions))
		for _, ext := range cert.extensions {
			if seen[ext.id.String()] {
				t.Errorf("%s carries extension %s twice", cert.name, ext.id)
			}
			seen[ext.id.String()] = true
		}
	}

	// RFC requirement: RFC5280-B-2 positive -- keyUsage ends with its last set bit. The
	// root's last set bit is bit 6 (cRLSign), so 1 bit is unused (03 02 01 86); the last
	// set bit of the leaf and of the web certificate is bit 0, so 7 are (03 02 07 80).
	for _, usage := range []struct {
		cert *derCertificate
		want []byte
	}{
		{root, []byte{0x03, 0x02, 0x01, 0x86}},
		{leaf, []byte{0x03, 0x02, 0x07, 0x80}},
		{web, []byte{0x03, 0x02, 0x07, 0x80}},
	} {
		if value := usage.cert.extension(t, keyUsageOID).value; !bytes.Equal(value, usage.want) {
			t.Errorf("%s: keyUsage is % x, want % x", usage.cert.name, value, usage.want)
		}
	}
}

// TestRFC5280KeyIdentifiersLinkTheLeafToItsRoot reads the two key identifier extensions
// that let a relying party find the root from the leaf.
//
// Method: the subjectKeyIdentifier of a generated root and the authorityKeyIdentifier of
// a leaf it signed are decoded from the DER and compared.
func TestRFC5280KeyIdentifiersLinkTheLeafToItsRoot(t *testing.T) {
	root, leaf, _ := issueCertificates(t, time.Hour)

	// RFC requirement: RFC5280-4.2.1.2-1 positive -- the root, whose basicConstraints
	// asserts cA, carries a subjectKeyIdentifier extension holding a non-empty identifier.
	subjectExt := root.extension(t, oidSubjectKeyIdentifier)
	var subjectKeyID []byte
	if rest, err := asn1.Unmarshal(subjectExt.value, &subjectKeyID); err != nil || len(rest) != 0 {
		t.Fatalf("the root's subjectKeyIdentifier % x is not one OCTET STRING: %v", subjectExt.value, err)
	}
	if len(subjectKeyID) == 0 {
		t.Fatal("the root's subjectKeyIdentifier is empty")
	}
	var constraints struct {
		IsCA       bool `asn1:"optional"`
		MaxPathLen int  `asn1:"optional,default:-1"`
	}
	if _, err := asn1.Unmarshal(root.extension(t, oidBasicConstraints).value, &constraints); err != nil {
		t.Fatalf("the root's basicConstraints: %v", err)
	}
	if !constraints.IsCA {
		t.Error("the root does not assert cA, so the identifier above is not a CA certificate's")
	}

	// RFC requirement: RFC5280-4.2.1.1-1 positive -- the leaf the root signed carries an
	// authorityKeyIdentifier extension whose keyIdentifier [0] is present and not empty.
	authorityExt := leaf.extension(t, oidAuthorityKeyIdentifier)
	fields := derSequence(t, "the leaf's authorityKeyIdentifier", authorityExt.value)
	if len(fields) == 0 {
		t.Fatal("the leaf's authorityKeyIdentifier is an empty SEQUENCE")
	}
	if fields[0].Class != asn1.ClassContextSpecific || fields[0].Tag != 0 || len(fields[0].Bytes) == 0 {
		t.Fatalf("the leaf's authorityKeyIdentifier % x carries no keyIdentifier", authorityExt.value)
	}

	// RFC requirement: RFC5280-4.2.1.2-2 positive -- the root's subjectKeyIdentifier octets
	// are the keyIdentifier octets of the leaf it issued.
	if !bytes.Equal(fields[0].Bytes, subjectKeyID) {
		t.Errorf("the leaf's keyIdentifier is % x and the root's subjectKeyIdentifier is % x", fields[0].Bytes, subjectKeyID)
	}

	// RFC requirement: RFC5280-A.2-1 positive -- the leaf's authorityKeyIdentifier holds
	// keyIdentifier alone: authorityCertIssuer [1] and authorityCertSerialNumber [2] are
	// both absent.
	if len(fields) != 1 {
		t.Errorf("the leaf's authorityKeyIdentifier holds %d fields, want keyIdentifier alone", len(fields))
	}

	// RFC requirement: RFC5280-4.2.1.1-2 positive -- the leaf's authorityKeyIdentifier is
	// not marked critical.
	if authorityExt.critical {
		t.Error("the leaf's authorityKeyIdentifier is marked critical")
	}
	// RFC requirement: RFC5280-4.2.1.2-3 positive -- the root's subjectKeyIdentifier is not
	// marked critical.
	if subjectExt.critical {
		t.Error("the root's subjectKeyIdentifier is marked critical")
	}
	// The flag above is read from the same field that is TRUE on basicConstraints, so a
	// reader that never sees a critical extension cannot pass it.
	if !root.extension(t, oidBasicConstraints).critical {
		t.Error("the root's basicConstraints does not read as critical")
	}
}

// TestRFC5280AddressesAreStoredInNetworkByteOrder reads the iPAddress entries of the
// leaf and of the web certificate.
//
// Method: both certificates are issued for an IPv4 and an IPv6 address given as text. The
// content octets of every [7] entry of subjectAltName are compared with the addresses.
func TestRFC5280AddressesAreStoredInNetworkByteOrder(t *testing.T) {
	_, leaf, web := issueCertificates(t, time.Hour)
	ipv4 := []byte{192, 0, 2, 1}
	ipv6 := []byte{0x20, 0x01, 0x0d, 0xb8, 0, 1, 0, 2, 0, 3, 0, 4, 0, 5, 0, 6}

	// RFC requirement: RFC5280-4.2.1.6-4 positive -- 192.0.2.1 is stored as c0 00 02 01 and
	// 2001:db8:1:2:3:4:5:6 with its most significant octet first, in the leaf and in the
	// web certificate.
	// RFC requirement: RFC5280-4.2.1.6-5 positive -- every IPv4 iPAddress of the leaf and of
	// the web certificate is exactly four octets.
	// RFC requirement: RFC5280-4.2.1.6-6 positive -- every IPv6 iPAddress of the leaf and of
	// the web certificate is exactly sixteen octets.
	for _, tc := range []struct {
		cert *derCertificate
		want [][]byte
	}{
		{leaf, [][]byte{ipv4, ipv6}},
		// The web certificate names the two loopback addresses and its listen address
		// before the names its caller gave (selfcert.WebCertHosts).
		{web, [][]byte{{127, 0, 0, 1}, netip.IPv6Loopback().AsSlice(), {192, 0, 2, 7}, ipv4, ipv6}},
	} {
		var addresses [][]byte
		for _, name := range derSequence(t, tc.cert.name+" subjectAltName", tc.cert.extension(t, oidSubjectAlternativeName).value) {
			if name.Class == asn1.ClassContextSpecific && name.Tag == generalNameIPAddress {
				addresses = append(addresses, name.Bytes)
			}
		}
		if len(addresses) != len(tc.want) {
			t.Fatalf("%s stores %d addresses, want %d", tc.cert.name, len(addresses), len(tc.want))
		}
		for i, want := range tc.want {
			if !bytes.Equal(addresses[i], want) {
				t.Errorf("%s: address %d is stored as % x, want % x", tc.cert.name, i, addresses[i], want)
			}
		}
	}
}

// TestRFC5280ValidityDatesPickTheirEncodingByYear reads both validity dates of all three
// certificates around the end of 2049.
//
// Method: the certificates are issued inside a synctest bubble, whose clock reads
// 2000-01-01 00:00:00 UTC and does not move, so each date lands exactly where the case
// puts it. The type and the text of each date are compared with the profile's form.
func TestRFC5280ValidityDatesPickTheirEncodingByYear(t *testing.T) {
	for _, tc := range []struct {
		name     string
		notAfter time.Time
		tag      int
		text     string
	}{
		// RFC requirement: RFC5280-4.1.2.5-1 positive -- a notAfter in the last second of
		// 2049 is a UTCTime, and one in the first second of 2050 is a GeneralizedTime, in
		// the root, the leaf and the web certificate.
		{"last second of 2049", time.Date(2049, 12, 31, 23, 59, 59, 0, time.UTC), asn1.TagUTCTime, "491231235959Z"},
		// RFC requirement: RFC5280-4.1.2.5.2-1 positive -- a GeneralizedTime Ze issues is
		// YYYYMMDDHHMMSSZ, here 20500101000000Z, whose seconds are written though they are
		// zero.
		{"first second of 2050", time.Date(2050, 1, 1, 0, 0, 0, 0, time.UTC), asn1.TagGeneralizedTime, "20500101000000Z"},
		// RFC requirement: RFC5280-4.1.2.5.2-2 positive -- a validity that ends half a
		// second past a whole second is encoded with no fractional seconds.
		{"half a second into 2050", time.Date(2050, 1, 1, 0, 0, 0, 500_000_000, time.UTC), asn1.TagGeneralizedTime, "20500101000000Z"},
		// RFC requirement: RFC5280-4.1.2.5.1-1 positive -- a UTCTime Ze issues is
		// YYMMDDHHMMSSZ, here 300601120000Z and the notBefore dates below, whose seconds
		// are written though they are zero.
		{"zero seconds before 2050", time.Date(2030, 6, 1, 12, 0, 0, 0, time.UTC), asn1.TagUTCTime, "300601120000Z"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				root, leaf, web := issueCertificates(t, time.Until(tc.notAfter))
				for _, cert := range []*derCertificate{root, leaf, web} {
					// The CA backdates notBefore by five minutes, and the web certificate
					// starts at the bubble's own clock.
					notBefore := "991231235500Z"
					if cert == web {
						notBefore = "000101000000Z"
					}
					if cert.notBefore.Tag != asn1.TagUTCTime || string(cert.notBefore.Bytes) != notBefore {
						t.Errorf("%s: notBefore has tag %d and text %q, want UTCTime %q",
							cert.name, cert.notBefore.Tag, cert.notBefore.Bytes, notBefore)
					}
					if cert.notAfter.Tag != tc.tag || string(cert.notAfter.Bytes) != tc.text {
						t.Errorf("%s: notAfter has tag %d and text %q, want tag %d and %q",
							cert.name, cert.notAfter.Tag, cert.notAfter.Bytes, tc.tag, tc.text)
					}
				}
			})
		})
	}
}

// TestRFC5280DistinguishedNamesUseAPermittedStringType reads the names of the root and of
// leaves whose common names need different string types.
//
// Method: one root issues a leaf for each common name. The issuer and subject of every
// certificate are read as RDNSequences, and the string type of each value is compared with
// the one its characters allow.
func TestRFC5280DistinguishedNamesUseAPermittedStringType(t *testing.T) {
	ca, _, _, err := generateRoot(time.Hour)
	if err != nil {
		t.Fatalf("generateRoot: %v", err)
	}

	// commonName asserts that the name holds the one attribute Ze puts there, a common
	// name of that value in that string type.
	commonName := func(what string, der []byte, want string, tag int) {
		t.Helper()
		attributes := derDistinguishedName(t, what, der)
		if len(attributes) != 1 {
			t.Fatalf("%s holds %d attributes, want 1", what, len(attributes))
		}
		if !attributes[0].id.Equal(commonNameOID) || attributes[0].value != want {
			t.Errorf("%s holds %s=%q, want a common name %q", what, attributes[0].id, attributes[0].value, want)
		}
		if attributes[0].tag != tag {
			t.Errorf("%s encodes %q with tag %d, want tag %d", what, want, attributes[0].tag, tag)
		}
	}

	// RFC requirement: RFC5280-4.1.2.6-4 positive -- the subject of the root and of each
	// leaf is not empty and is an RDNSequence: a SEQUENCE of non-empty SETs of
	// AttributeTypeAndValue.
	// RFC requirement: RFC5216-5.2-5 positive -- the non-empty subject of the root and of
	// each leaf the CA issues is an RDNSequence holding one common name.
	// RFC requirement: RFC5280-4.1.2.4-2 positive -- the CA encodes every issuer and subject
	// value as PrintableString (19) or UTF8String (12).
	root := readDERCertificate(t, "the root", ca.cert.Raw)
	commonName("the root's issuer", root.issuer, rootSubjectCN, asn1.TagPrintableString)
	commonName("the root's subject", root.subject, rootSubjectCN, asn1.TagPrintableString)

	for _, tc := range []struct {
		commonName string
		tag        int
	}{
		{"ze-test", asn1.TagPrintableString},
		{"routeur-été", asn1.TagUTF8String},
		// RFC requirement: RFC5280-B-1 positive -- a common name holding an underscore or an
		// at sign is encoded as UTF8String, never as PrintableString.
		{"ze_test", asn1.TagUTF8String},
		{"ze@example.net", asn1.TagUTF8String},
	} {
		issued, err := ca.IssueLeafFor(tc.commonName, issuedHosts, time.Hour)
		if err != nil {
			t.Fatalf("IssueLeafFor(%q): %v", tc.commonName, err)
		}
		leaf := readDERCertificate(t, "leaf "+tc.commonName, issued.Certificate[0])
		commonName(leaf.name+" issuer", leaf.issuer, rootSubjectCN, asn1.TagPrintableString)
		commonName(leaf.name+" subject", leaf.subject, tc.commonName, tc.tag)
	}
}

// TestRFC5280LeafIssuerRepeatsTheCASubjectOctets compares the encoding of a CA's name in
// its own certificate with its encoding in a leaf it issued.
//
// Method: a generated root issues a leaf. So does a configured CA whose common name is a
// UTF8String although every character of it is printable: an issuer that encoded the name
// afresh would write a PrintableString there.
func TestRFC5280LeafIssuerRepeatsTheCASubjectOctets(t *testing.T) {
	generated, _, _, err := generateRoot(time.Hour)
	if err != nil {
		t.Fatalf("generateRoot: %v", err)
	}
	configured := utf8NamedCA(t, "Ze Site CA")

	// RFC requirement: RFC5280-4.1.2.6-6 positive -- the issuer octets of a leaf equal the
	// subject octets of the CA that issued it, for the generated root and for a configured
	// CA whose printable name is encoded as UTF8String.
	for _, ca := range []*Root{generated, configured} {
		issued, err := ca.IssueLeafFor("ze-test", issuedHosts, time.Minute)
		if err != nil {
			t.Fatalf("IssueLeafFor under %q: %v", ca.cert.Subject, err)
		}
		authority := readDERCertificate(t, "the CA", ca.cert.Raw)
		leaf := readDERCertificate(t, "the leaf", issued.Certificate[0])
		if !bytes.Equal(leaf.issuer, authority.subject) {
			t.Errorf("the leaf's issuer is % x and the CA's subject is % x", leaf.issuer, authority.subject)
		}
	}
	authority := readDERCertificate(t, "the configured CA", configured.cert.Raw)
	if name := derDistinguishedName(t, "the configured CA's subject", authority.subject); len(name) != 1 || name[0].tag != asn1.TagUTF8String {
		t.Errorf("the configured CA's subject is %+v, want one UTF8String, so the comparison above proves nothing", name)
	}
}

// utf8NamedCA builds a CA whose common name is encoded as UTF8String whatever its
// characters are, and loads it the way pki local-ca loads a configured pair.
func utf8NamedCA(t *testing.T, commonName string) *Root {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatalf("generate the CA key: %v", err)
	}
	subject, err := asn1.Marshal(pkix.RDNSequence{{{
		Type:  commonNameOID,
		Value: asn1.RawValue{Tag: asn1.TagUTF8String, Bytes: []byte(commonName)},
	}}})
	if err != nil {
		t.Fatalf("encode the CA subject: %v", err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		RawSubject:            subject,
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	certDER, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create the CA certificate: %v", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("encode the CA key: %v", err)
	}
	root, err := parseRootMaterial(
		pem.EncodeToMemory(&pem.Block{Type: pemBlockCertificate, Bytes: certDER}),
		pem.EncodeToMemory(&pem.Block{Type: pemBlockPrivateKey, Bytes: keyDER}))
	if err != nil {
		t.Fatalf("parseRootMaterial: %v", err)
	}
	root, err = explicitLocalCA(root)
	if err != nil {
		t.Fatalf("explicitLocalCA: %v", err)
	}
	return root
}
