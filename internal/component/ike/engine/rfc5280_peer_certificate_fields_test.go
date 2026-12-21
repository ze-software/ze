// Design: docs/architecture/ike/ipsec-6-ikev2-crypto.md -- IKEv2 certificate payload handling
// Related: cert_payload.go -- getRemoteCert, the reader every case drives
// Related: rfc5280_peer_chain_rules_test.go -- the path rules the same reader applies
//
// VALIDATES: getRemoteCert accepts a peer certificate whose fields take the forms RFC 5280
// obliges a certificate user to handle, and answers the values the peer encoded. The
// decoding is crypto/x509's, so each case also checks that the octets it hands over hold
// the form it is about.
// PREVENTS: a Go release that stops reading a date, a name, a serial number or an object
// identifier in one of those forms, which would refuse a conforming IKE peer.

package engine

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/pki"
)

// profileAnchor is the pki ca entry every case configures as the peer's ca-certificate.
const profileAnchor = "profile-root"

// mintedCertificate is one certificate a case built and the key it certifies.
type mintedCertificate struct {
	cert *x509.Certificate
	der  []byte
	key  *ecdsa.PrivateKey
}

// mintCertificate signs template with issuer, or with its own new key when issuer is nil.
// A template that names no serial number or no validity gets a fixed serial number and an
// hour either side of now.
func mintCertificate(t *testing.T, template *x509.Certificate, issuer *mintedCertificate) *mintedCertificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate a certificate key: %v", err)
	}
	if template.SerialNumber == nil {
		template.SerialNumber = big.NewInt(7)
	}
	if template.NotAfter.IsZero() {
		template.NotBefore = time.Now().Add(-time.Hour)
		template.NotAfter = time.Now().Add(time.Hour)
	}
	if issuer == nil {
		issuer = &mintedCertificate{cert: template, key: key}
	}
	der, err := x509.CreateCertificate(rand.Reader, template, issuer.cert, &key.PublicKey, issuer.key)
	if err != nil {
		t.Fatalf("create the certificate: %v", err)
	}
	return parseMinted(t, der, key)
}

func parseMinted(t *testing.T, der []byte, key *ecdsa.PrivateKey) *mintedCertificate {
	t.Helper()
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse the certificate: %v", err)
	}
	return &mintedCertificate{cert: cert, der: der, key: key}
}

// reissueCertificate rebuilds minted from the tbsCertificate elements edit answers, and
// signs the result with issuer's key. It reaches the shapes x509.CreateCertificate never
// writes. A version 3 certificate offers edit eight elements: version, serialNumber,
// signature, issuer, validity, subject, subjectPublicKeyInfo and extensions.
func reissueCertificate(t *testing.T, minted, issuer *mintedCertificate, edit func(elements [][]byte) [][]byte) *mintedCertificate {
	t.Helper()
	parts := sequenceElements(t, minted.der)
	tbs := derSequenceOf(t, edit(sequenceElements(t, parts[0]))...)
	digest := sha256.Sum256(tbs)
	signature, err := ecdsa.SignASN1(rand.Reader, issuer.key, digest[:])
	if err != nil {
		t.Fatalf("sign the edited certificate: %v", err)
	}
	signatureBits := marshalDER(t, asn1.BitString{Bytes: signature, BitLength: len(signature) * 8})
	return parseMinted(t, derSequenceOf(t, tbs, parts[1], signatureBits), minted.key)
}

// sequenceElements answers the whole octets of each element of one encoded SEQUENCE.
func sequenceElements(t *testing.T, der []byte) [][]byte {
	t.Helper()
	var sequence asn1.RawValue
	if _, err := asn1.Unmarshal(der, &sequence); err != nil {
		t.Fatalf("read a SEQUENCE: %v", err)
	}
	var elements [][]byte
	for rest := sequence.Bytes; len(rest) > 0; {
		var element asn1.RawValue
		next, err := asn1.Unmarshal(rest, &element)
		if err != nil {
			t.Fatalf("read a SEQUENCE element: %v", err)
		}
		elements = append(elements, element.FullBytes)
		rest = next
	}
	return elements
}

// derSequenceOf encodes a SEQUENCE of elements that are already encoded.
func derSequenceOf(t *testing.T, elements ...[]byte) []byte {
	t.Helper()
	return marshalDER(t, asn1.RawValue{Tag: asn1.TagSequence, IsCompound: true, Bytes: bytes.Join(elements, nil)})
}

func marshalDER(t *testing.T, value any) []byte {
	t.Helper()
	der, err := asn1.Marshal(value)
	if err != nil {
		t.Fatalf("encode %T: %v", value, err)
	}
	return der
}

// authorityTemplate is a CA certificate that may sign certificates.
func authorityTemplate(commonName string) *x509.Certificate {
	return &x509.Certificate{
		Subject:               pkix.Name{CommonName: commonName},
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
}

// peerTemplate is an end-entity certificate an IKE peer may sign AUTH with.
func peerTemplate(dnsNames ...string) *x509.Certificate {
	return &x509.Certificate{
		Subject:  pkix.Name{CommonName: "profile-peer"},
		DNSNames: dnsNames,
		KeyUsage: x509.KeyUsageDigitalSignature,
	}
}

// mintAnchor builds a self-signed root from template and loads it as the ca-certificate
// presentCertificate configures.
func mintAnchor(t *testing.T, template *x509.Certificate) *mintedCertificate {
	t.Helper()
	root := mintCertificate(t, template, nil)
	loadPKIForTest(t, &pki.CACertEntry{Name: profileAnchor, Certificate: root.cert, Raw: root.der})
	return root
}

// presentCertificate answers what getRemoteCert answers for a peer whose IKE_AUTH carried
// leaf and then the intermediates given, in wire order. No remote-id is configured, so a
// refusal never comes from the identity check.
func presentCertificate(t *testing.T, leaf *mintedCertificate, intermediates ...*mintedCertificate) (*x509.Certificate, error) {
	t.Helper()
	sa := testSAWithKeys(t)
	sa.PeerCfg.Auth.Mode = ipsec.AuthX509
	sa.PeerCfg.Auth.CACertificate = profileAnchor
	sa.RemoteCertRaw = leaf.der
	for _, intermediate := range intermediates {
		sa.RemoteCertChainRaw = append(sa.RemoteCertChainRaw, intermediate.der)
	}
	return getRemoteCert(sa)
}

// acceptedCertificate is presentCertificate for a certificate that must be accepted.
func acceptedCertificate(t *testing.T, leaf *mintedCertificate, intermediates ...*mintedCertificate) *x509.Certificate {
	t.Helper()
	cert, err := presentCertificate(t, leaf, intermediates...)
	if err != nil {
		t.Fatalf("the peer certificate was refused: %v", err)
	}
	return cert
}

// TestRFC5280PeerCertificateVersionAndSerial checks the version and the serial number
// getRemoteCert reads.
//
// Method: the root signs one leaf whose serial number fills 20 octets. The octets are
// checked for version 3 and for the 20-octet INTEGER before the leaf is presented.
func TestRFC5280PeerCertificateVersionAndSerial(t *testing.T) {
	root := mintAnchor(t, authorityTemplate("version-root"))
	serial := []byte{0x7f, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19}
	template := peerTemplate("peer.example.net")
	template.SerialNumber = new(big.Int).SetBytes(serial)
	leaf := mintCertificate(t, template, root)

	versionAndSerial := append([]byte{0xa0, 0x03, 0x02, 0x01, 0x02, 0x02, 0x14}, serial...)
	if !bytes.Contains(leaf.der, versionAndSerial) {
		t.Fatalf("the presented leaf does not open with version 3 and a 20-octet serial number: % x", leaf.der)
	}
	got := acceptedCertificate(t, leaf)

	// RFC requirement: RFC5280-4.1.2.1-2 positive -- a leaf whose version is encoded as 2 is
	// accepted and read as version 3, and the subject alternative name extension only that
	// version carries is read from it.
	if got.Version != 3 {
		t.Errorf("the version reads as %d, want 3", got.Version)
	}
	if len(got.DNSNames) != 1 || got.DNSNames[0] != "peer.example.net" {
		t.Errorf("the subject alternative names read as %v, want [peer.example.net]", got.DNSNames)
	}
	// RFC requirement: RFC5280-4.1.2.2-4 positive -- a leaf whose serialNumber holds 20
	// content octets is accepted and its value is read whole.
	if got.SerialNumber.Cmp(template.SerialNumber) != 0 {
		t.Errorf("the serial number reads as %x, want %x", got.SerialNumber, template.SerialNumber)
	}
}

// TestRFC5280PeerCertificateValidityEncodings checks the instants getRemoteCert reads from
// each encoding of a validity date.
//
// Method: one leaf is reissued with validity dates written octet by octet, and each date
// answered is compared with the instant its text names.
func TestRFC5280PeerCertificateValidityEncodings(t *testing.T) {
	root := mintAnchor(t, authorityTemplate("validity-root"))
	leaf := mintCertificate(t, peerTemplate("peer.example.net"), root)

	for _, tc := range []struct {
		name           string
		tag            int
		begins, ends   string
		wantNB, wantNA time.Time
	}{
		// RFC requirement: RFC5280-4.1.2.5.1-2 positive -- a UTCTime whose YY is 50 is read
		// as 1950: the leaf is already valid, and its notBefore is 1950-01-01.
		// RFC requirement: RFC5280-4.1.2.5.1-3 positive -- a UTCTime whose YY is 49 is read
		// as 2049: the leaf has not expired, and its notAfter is 2049-12-31.
		{
			"UTCTime", asn1.TagUTCTime, "500101000000Z", "491231235959Z",
			time.Date(1950, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2049, 12, 31, 23, 59, 59, 0, time.UTC),
		},
		// RFC requirement: RFC5280-4.1.2.5-2 positive -- a leaf whose two dates are UTCTime
		// (above) and one whose two dates are GeneralizedTime are both accepted, each date
		// read as the instant its text names.
		{
			"GeneralizedTime", asn1.TagGeneralizedTime, "20200229120000Z", "20510630235959Z",
			time.Date(2020, 2, 29, 12, 0, 0, 0, time.UTC), time.Date(2051, 6, 30, 23, 59, 59, 0, time.UTC),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dated := reissueCertificate(t, leaf, root, func(elements [][]byte) [][]byte {
				elements[4] = derSequenceOf(t,
					marshalDER(t, asn1.RawValue{Tag: tc.tag, Bytes: []byte(tc.begins)}),
					marshalDER(t, asn1.RawValue{Tag: tc.tag, Bytes: []byte(tc.ends)}))
				return elements
			})
			got := acceptedCertificate(t, dated)
			if !got.NotBefore.Equal(tc.wantNB) {
				t.Errorf("notBefore %s reads as %s, want %s", tc.begins, got.NotBefore, tc.wantNB)
			}
			if !got.NotAfter.Equal(tc.wantNA) {
				t.Errorf("notAfter %s reads as %s, want %s", tc.ends, got.NotAfter, tc.wantNA)
			}
		})
	}
}

// nameAttribute is one attribute of a distinguished name and the string type it is
// encoded in.
type nameAttribute struct {
	id    asn1.ObjectIdentifier
	tag   int
	value string
}

// TestRFC5280PeerCertificateNameAttributes checks the issuer and subject names
// getRemoteCert reads.
//
// Method: each case names the CA with a list of attributes in a chosen string type, and
// the leaf it issues with the same list and a common name. The leaf must chain to that CA,
// and every attribute must be answered with its type and its value, in both names.
func TestRFC5280PeerCertificateNameAttributes(t *testing.T) {
	domainComponent := asn1.ObjectIdentifier{0, 9, 2342, 19200300, 100, 1, 25}
	organization := asn1.ObjectIdentifier{2, 5, 4, 10}

	for _, tc := range []struct {
		name       string
		attributes []nameAttribute
	}{
		// RFC requirement: RFC5280-4.1.2.4-3 positive -- a leaf whose issuer name holds
		// country, organization, organizational unit, distinguished name qualifier, state or
		// province name, common name and serial number is accepted, and all seven are read.
		{"the standard attribute set", []nameAttribute{
			{asn1.ObjectIdentifier{2, 5, 4, 6}, asn1.TagPrintableString, "GB"},
			{organization, asn1.TagPrintableString, "Example Networks"},
			{asn1.ObjectIdentifier{2, 5, 4, 11}, asn1.TagPrintableString, "Routing"},
			{asn1.ObjectIdentifier{2, 5, 4, 46}, asn1.TagPrintableString, "qualifier-7"},
			{asn1.ObjectIdentifier{2, 5, 4, 8}, asn1.TagPrintableString, "London"},
			{asn1.ObjectIdentifier{2, 5, 4, 3}, asn1.TagPrintableString, "Issuing CA"},
			{asn1.ObjectIdentifier{2, 5, 4, 5}, asn1.TagPrintableString, "SN 0042"},
		}},
		// RFC requirement: RFC5280-4.1.2.4-4 positive -- a leaf whose issuer and subject names
		// hold two domainComponent attributes, each an IA5String, is accepted, and both are
		// read in order.
		{"domain components", []nameAttribute{
			{domainComponent, asn1.TagIA5String, "net"},
			{domainComponent, asn1.TagIA5String, "example"},
		}},
		// RFC requirement: RFC5280-7.1-1 positive -- a leaf whose issuer and subject names
		// hold an organization encoded as PrintableString, and one that encodes it as
		// UTF8String with characters outside ASCII, are both accepted and read.
		{"a PrintableString", []nameAttribute{{organization, asn1.TagPrintableString, "Example Networks"}}},
		{"a UTF8String", []nameAttribute{{organization, asn1.TagUTF8String, "Beispiel Zürich 例"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			extra := make([]pkix.AttributeTypeAndValue, 0, len(tc.attributes)+1)
			for _, attribute := range tc.attributes {
				extra = append(extra, pkix.AttributeTypeAndValue{
					Type:  attribute.id,
					Value: asn1.RawValue{Tag: attribute.tag, Bytes: []byte(attribute.value)},
				})
			}
			authority := authorityTemplate("")
			authority.Subject = pkix.Name{ExtraNames: extra}
			root := mintAnchor(t, authority)

			peer := peerTemplate("peer.example.net")
			peer.Subject = pkix.Name{ExtraNames: append(extra, pkix.AttributeTypeAndValue{
				Type: asn1.ObjectIdentifier{2, 5, 4, 3}, Value: "profile-peer",
			})}
			leaf := mintCertificate(t, peer, root)
			for _, attribute := range tc.attributes {
				encoded := marshalDER(t, asn1.RawValue{Tag: attribute.tag, Bytes: []byte(attribute.value)})
				if count := bytes.Count(leaf.der, encoded); count < 2 {
					t.Fatalf("the leaf encodes %q with tag %d %d times, want once in each name", attribute.value, attribute.tag, count)
				}
			}

			got := acceptedCertificate(t, leaf)
			if len(got.Issuer.Names) != len(tc.attributes) {
				t.Fatalf("the issuer reads as %d attributes, want %d", len(got.Issuer.Names), len(tc.attributes))
			}
			if len(got.Subject.Names) != len(tc.attributes)+1 {
				t.Fatalf("the subject reads as %d attributes, want %d", len(got.Subject.Names), len(tc.attributes)+1)
			}
			for i, want := range tc.attributes {
				for _, read := range []pkix.AttributeTypeAndValue{got.Issuer.Names[i], got.Subject.Names[i]} {
					if !read.Type.Equal(want.id) || read.Value != want.value {
						t.Errorf("attribute %d reads as %s=%v, want %s=%s", i, read.Type, read.Value, want.id, want.value)
					}
				}
			}
		})
	}
}

// TestRFC5280PeerCertificateLongInternationalizedName checks the longest dNSName an
// internationalized name takes in its ASCII form.
//
// Method: the leaf names one host of 253 octets, made of xn-- labels of up to 63 octets.
//
// RFC requirement: RFC5280-7.2-4 positive -- a leaf whose dNSName is 253 octets of ASCII
// Compatible Encoding labels is accepted, and the name is read whole.
func TestRFC5280PeerCertificateLongInternationalizedName(t *testing.T) {
	root := mintAnchor(t, authorityTemplate("idn-root"))
	label := "xn--" + strings.Repeat("a", 59)
	name := strings.Join([]string{label, label, label, label[:61]}, ".")
	if len(label) != 63 || len(name) != 253 {
		t.Fatalf("the case builds a label of %d octets in a name of %d, want 63 and 253", len(label), len(name))
	}
	got := acceptedCertificate(t, mintCertificate(t, peerTemplate(name), root))
	if len(got.DNSNames) != 1 || got.DNSNames[0] != name {
		t.Errorf("the dNSName reads as %q, want %q", got.DNSNames, name)
	}
}

// marshalPolicyOID encodes an x509.OID as an ASN.1 OBJECT IDENTIFIER.
func marshalPolicyOID(t *testing.T, oid x509.OID) []byte {
	t.Helper()
	content, err := oid.MarshalBinary()
	if err != nil {
		t.Fatalf("encode %s: %v", oid, err)
	}
	return marshalDER(t, asn1.RawValue{Tag: asn1.TagOID, Bytes: content})
}

// TestRFC5280PeerCertificateObjectIdentifiers checks the object identifiers getRemoteCert
// reads at the limits RFC 5280 Appendix B sets.
//
// Method: each case puts one identifier in four places of a leaf: a subject attribute
// type, an extended key usage, a certificate policy and a non-critical extension. All four
// must be answered unchanged.
func TestRFC5280PeerCertificateObjectIdentifiers(t *testing.T) {
	root := mintAnchor(t, authorityTemplate("oid-root"))
	for _, tc := range []struct {
		name     string
		dotted   string
		elements int
		octets   int
	}{
		// RFC requirement: RFC5280-B-3 positive -- an identifier with an arc element of 0
		// and one of 268435455, the two ends of the range, is read unchanged as an attribute
		// type, a key purpose, a policy and an extension identifier.
		{"arc limits", "1.3.6.1.4.1.32473.0.268435455", 9, 29},
		// RFC requirement: RFC5280-B-4 positive -- an identifier whose dotted decimal form is
		// 100 bytes is read unchanged in the same four places.
		// RFC requirement: RFC5280-B-5 positive -- an identifier of 20 elements is read
		// unchanged in the same four places.
		{
			"length limits",
			"1.3.6.1.4.1.32473.100001.100002.100003.100004.100005" +
				".10001.10002.10003.10004.10005.10006.10007.10008",
			20, 100,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			policy, err := x509.ParseOID(tc.dotted)
			if err != nil {
				t.Fatalf("parse %s: %v", tc.dotted, err)
			}
			var id asn1.ObjectIdentifier
			if _, err := asn1.Unmarshal(marshalPolicyOID(t, policy), &id); err != nil {
				t.Fatalf("convert %s: %v", tc.dotted, err)
			}
			if len(id) != tc.elements || len(tc.dotted) != tc.octets {
				t.Fatalf("%s holds %d elements in %d bytes, want %d and %d", tc.dotted, len(id), len(tc.dotted), tc.elements, tc.octets)
			}

			peer := peerTemplate("peer.example.net")
			peer.Subject.ExtraNames = []pkix.AttributeTypeAndValue{{Type: id, Value: "marker"}}
			peer.UnknownExtKeyUsage = []asn1.ObjectIdentifier{oidKeyPurposeIPsecIKE, id}
			peer.Policies = []x509.OID{policy}
			peer.ExtraExtensions = []pkix.Extension{{Id: id, Value: []byte{asn1.TagNull, 0}}}
			got := acceptedCertificate(t, mintCertificate(t, peer, root))

			attributeRead := false
			for _, attribute := range got.Subject.Names {
				if attribute.Type.String() == tc.dotted && attribute.Value == "marker" {
					attributeRead = true
				}
			}
			if !attributeRead {
				t.Errorf("no subject attribute reads as %s: %v", tc.dotted, got.Subject.Names)
			}
			if len(got.UnknownExtKeyUsage) != 2 || got.UnknownExtKeyUsage[1].String() != tc.dotted {
				t.Errorf("the key purposes read as %v, want %s second", got.UnknownExtKeyUsage, tc.dotted)
			}
			if len(got.Policies) != 1 || got.Policies[0].String() != tc.dotted {
				t.Errorf("the certificate policies read as %v, want %s", got.Policies, tc.dotted)
			}
			if !hasCertExtension(got, id) {
				t.Errorf("no extension reads as %s", tc.dotted)
			}
		})
	}
}

// criticalExtensions answers the eight extensions RFC 5280 Section 4.2 obliges an
// application to recognize, each marked critical.
func criticalExtensions(t *testing.T) []pkix.Extension {
	t.Helper()
	contextTag := func(tag int, compound bool, content []byte) []byte {
		return marshalDER(t, asn1.RawValue{Class: asn1.ClassContextSpecific, Tag: tag, IsCompound: compound, Bytes: content})
	}
	policy := marshalDER(t, asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 32473, 1, 1})
	purpose := marshalDER(t, oidKeyPurposeIPsecIKE)

	extensions := []pkix.Extension{
		// keyUsage: digitalSignature.
		{Id: oidExtensionKeyUsage, Value: []byte{0x03, 0x02, 0x07, 0x80}},
		// certificatePolicies: one policy with no qualifier.
		{Id: asn1.ObjectIdentifier{2, 5, 29, 32}, Value: derSequenceOf(t, derSequenceOf(t, policy))},
		// subjectAltName: one dNSName [2].
		{Id: oidSubjectAltName, Value: derSequenceOf(t, contextTag(2, false, []byte("peer.example.net")))},
		// basicConstraints: the empty SEQUENCE, so cA is not asserted.
		{Id: asn1.ObjectIdentifier{2, 5, 29, 19}, Value: derSequenceOf(t)},
		// nameConstraints: permittedSubtrees [0] of one dNSName [2].
		{Id: asn1.ObjectIdentifier{2, 5, 29, 30}, Value: derSequenceOf(t,
			contextTag(0, true, derSequenceOf(t, contextTag(2, false, []byte("example.net")))))},
		// policyConstraints: requireExplicitPolicy [0] 5.
		{Id: asn1.ObjectIdentifier{2, 5, 29, 36}, Value: derSequenceOf(t, contextTag(0, false, []byte{5}))},
		// extKeyUsage: id-kp-ipsecIKE.
		{Id: oidExtensionExtKeyUsage, Value: derSequenceOf(t, purpose)},
		// inhibitAnyPolicy: INTEGER 2.
		{Id: asn1.ObjectIdentifier{2, 5, 29, 54}, Value: marshalDER(t, 2)},
	}
	for i := range extensions {
		extensions[i].Critical = true
	}
	return extensions
}

// TestRFC5280PeerCertificateRecognizesTheMandatoryExtensions checks that no extension of
// the mandatory set is refused as unrecognized, and that each one is decoded.
//
// Method: one leaf carries all eight extensions, each critical, and is accepted with a
// value read from every one. The same leaf with one more critical extension, of an
// identifier nothing defines, is refused for it.
func TestRFC5280PeerCertificateRecognizesTheMandatoryExtensions(t *testing.T) {
	root := mintAnchor(t, authorityTemplate("extension-root"))
	peer := &x509.Certificate{
		Subject:         pkix.Name{CommonName: "profile-peer"},
		ExtraExtensions: criticalExtensions(t),
	}
	got := acceptedCertificate(t, mintCertificate(t, peer, root))

	// RFC requirement: RFC5280-4.2-6 positive -- a leaf carrying key usage, certificate
	// policies, subject alternative name, basic constraints, name constraints, policy
	// constraints, extended key usage and inhibit anyPolicy, each critical, is accepted, and
	// the value of each is read.
	for _, read := range []struct {
		extension string
		ok        bool
	}{
		{"key usage", got.KeyUsage == x509.KeyUsageDigitalSignature},
		{"certificate policies", len(got.Policies) == 1 && got.Policies[0].String() == "1.3.6.1.4.1.32473.1.1"},
		{"subject alternative name", len(got.DNSNames) == 1 && got.DNSNames[0] == "peer.example.net"},
		{"basic constraints", got.BasicConstraintsValid && !got.IsCA},
		{"name constraints", len(got.PermittedDNSDomains) == 1 && got.PermittedDNSDomains[0] == "example.net"},
		{"policy constraints", got.RequireExplicitPolicy == 5},
		{"extended key usage", len(got.UnknownExtKeyUsage) == 1 && got.UnknownExtKeyUsage[0].Equal(oidKeyPurposeIPsecIKE)},
		{"inhibit anyPolicy", got.InhibitAnyPolicy == 2},
	} {
		if !read.ok {
			t.Errorf("the critical %s extension was accepted and its value was not read", read.extension)
		}
	}
	criticals := 0
	for _, ext := range got.Extensions {
		if ext.Critical {
			criticals++
		}
	}
	if criticals != 8 {
		t.Errorf("the leaf carries %d critical extensions, want 8", criticals)
	}

	// RFC requirement: RFC5280-4.2-6 negative -- the same leaf with a ninth critical
	// extension, of an identifier nothing defines, is refused as carrying an unhandled
	// critical extension.
	peer.ExtraExtensions = append(peer.ExtraExtensions, pkix.Extension{
		Id: asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 32473, 9}, Critical: true, Value: []byte{asn1.TagNull, 0},
	})
	_, err := presentCertificate(t, mintCertificate(t, peer, root))
	if _, ok := errors.AsType[x509.UnhandledCriticalExtension](err); !ok {
		t.Errorf("a leaf with an unknown critical extension answered %v, want an unhandled critical extension", err)
	}
}
