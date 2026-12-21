// Design: docs/architecture/ike/ipsec-6-ikev2-crypto.md -- IKEv2 certificate payload handling
// Related: cert_payload.go -- getRemoteCert, which hands the peer's chain to Verify
// Related: rfc5280_peer_certificate_fields_test.go -- the certificate builders these cases use
//
// VALIDATES: the path rules of RFC 5280 crypto/x509 applies when getRemoteCert verifies a
// peer's chain: who may issue, how names chain, and how policy and name constraints of an
// intermediate bind the certificates below it.
// PREVENTS: a Go release, or a change of the options getRemoteCert passes, that
// authenticates an IKE peer over a path RFC 5280 refuses. Every refusal is asserted beside
// the same chain without the offending property, which is accepted.

package engine

import (
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"errors"
	"strings"
	"testing"
)

// Certificate policies the policy cases assert, from the example private arc.
const (
	policyGold   = "1.3.6.1.4.1.32473.1.1"
	policySilver = "1.3.6.1.4.1.32473.1.2"
)

// Context tags of the PolicyConstraints fields (RFC 5280 Section 4.2.1.11).
const (
	requireExplicitPolicy = 0
	inhibitPolicyMapping  = 1
)

// refusedAs asserts that Verify refused the chain for the reason given, with detail in its
// message.
func refusedAs(t *testing.T, what string, err error, reason x509.InvalidReason, detail string) {
	t.Helper()
	invalid, ok := errors.AsType[x509.CertificateInvalidError](err)
	if !ok {
		t.Errorf("%s answered %v, want an invalid certificate", what, err)
		return
	}
	if invalid.Reason != reason || !strings.Contains(err.Error(), detail) {
		t.Errorf("%s was refused with reason %d, %v, want reason %d naming %q", what, invalid.Reason, err, reason, detail)
	}
}

// noPathNaming asserts that Verify found no path to the anchor, and that its message
// carries detail as the reason a candidate issuer was passed over.
func noPathNaming(t *testing.T, what string, err error, detail string) {
	t.Helper()
	if _, ok := errors.AsType[x509.UnknownAuthorityError](err); !ok {
		t.Errorf("%s answered %v, want an unknown authority", what, err)
		return
	}
	if !strings.Contains(err.Error(), detail) {
		t.Errorf("the refusal of %s does not say %q: %v", what, detail, err)
	}
}

// TestRFC5280PathChainsIssuerNameToSubjectName checks that a certificate chains to its
// issuer by name as well as by key.
//
// Method: an intermediate signs two leaves with one key. One names the intermediate as its
// issuer, the other names a CA nobody presented.
func TestRFC5280PathChainsIssuerNameToSubjectName(t *testing.T) {
	root := mintAnchor(t, authorityTemplate("name-root"))
	intermediate := mintCertificate(t, authorityTemplate("name-intermediate"), root)

	// RFC requirement: RFC5280-4.1.2.4-5 positive -- a leaf whose issuer is the subject of
	// the intermediate, whose own issuer is the subject of the anchor, is accepted.
	acceptedCertificate(t, mintCertificate(t, peerTemplate("peer.example.net"), intermediate), intermediate)

	// RFC requirement: RFC5280-4.1.2.4-5 negative -- a leaf the same key signed, whose
	// issuer names another CA, does not chain to the intermediate and is refused.
	renamed := *intermediate.cert
	renamed.RawSubject = nil
	renamed.Subject = pkix.Name{CommonName: "name-elsewhere"}
	stray := mintCertificate(t, peerTemplate("peer.example.net"), &mintedCertificate{cert: &renamed, key: intermediate.key})
	_, err := presentCertificate(t, stray, intermediate)
	noPathNaming(t, "a leaf naming an absent issuer", err, "unknown authority")
}

// TestRFC5280OnlyACACertificateIssues checks which intermediates may sign a certificate.
//
// Method: three intermediates under one root differ only in their basicConstraints. Each
// signs a leaf and is presented with it.
func TestRFC5280OnlyACACertificateIssues(t *testing.T) {
	root := mintAnchor(t, authorityTemplate("issuer-root"))
	present := func(edit func(template *x509.Certificate)) error {
		template := authorityTemplate("issuer-intermediate")
		edit(template)
		intermediate := mintCertificate(t, template, root)
		if intermediate.cert.Version != 3 {
			t.Fatalf("the intermediate is version %d, want 3", intermediate.cert.Version)
		}
		_, err := presentCertificate(t, mintCertificate(t, peerTemplate("peer.example.net"), intermediate), intermediate)
		return err
	}
	const cannotSign = "parent certificate cannot sign this kind of certificate"

	// RFC requirement: RFC5280-4.2.1.9-2 positive -- the key of a version 3 intermediate
	// with no basicConstraints extension, and of one whose cA is not asserted, verifies no
	// certificate signature: the leaf each signed is refused for it.
	noPathNaming(t, "an issuer with no basicConstraints",
		present(func(template *x509.Certificate) { template.BasicConstraintsValid, template.IsCA = false, false }), cannotSign)
	noPathNaming(t, "an issuer that does not assert cA",
		present(func(template *x509.Certificate) { template.IsCA = false }), cannotSign)
	// RFC requirement: RFC5280-4.2.1.9-2 negative -- the leaf an intermediate that asserts cA
	// signed is accepted.
	if err := present(func(*x509.Certificate) {}); err != nil {
		t.Errorf("an issuer that asserts cA was refused: %v", err)
	}
}

// TestRFC5280OldVersionIntermediateIsNotACA checks an intermediate that cannot say it is a
// CA, because its version carries no extension.
//
// Method: one intermediate is reissued as version 1 and as version 2 with the same name
// and key, and no extensions. The leaf it signed is presented with each form.
func TestRFC5280OldVersionIntermediateIsNotACA(t *testing.T) {
	root := mintAnchor(t, authorityTemplate("version-root"))
	intermediate := mintCertificate(t, authorityTemplate("version-intermediate"), root)
	leaf := mintCertificate(t, peerTemplate("peer.example.net"), intermediate)

	for _, tc := range []struct {
		name    string
		version int
		edit    func(elements [][]byte) [][]byte
	}{
		{"a version 1 intermediate", 1, func(elements [][]byte) [][]byte { return elements[1:7] }},
		{"a version 2 intermediate", 2, func(elements [][]byte) [][]byte {
			return append([][]byte{{0xa0, 0x03, 0x02, 0x01, 0x01}}, elements[1:7]...)
		}},
	} {
		// RFC requirement: RFC5280-6.1.4-1 positive -- a version 1 and a version 2
		// certificate a peer presents as an intermediate are each refused as not authorized
		// to sign certificates.
		old := reissueCertificate(t, intermediate, root, tc.edit)
		if old.cert.Version != tc.version {
			t.Fatalf("%s reads as version %d", tc.name, old.cert.Version)
		}
		_, err := presentCertificate(t, leaf, old)

		// The refusal is not the unknown authority a version 3 certificate without cA ends
		// in. CheckSignatureFrom asks for basicConstraints of a version 3 parent alone, so
		// the signature of an older one verifies, and isValid then refuses the certificate
		// itself. buildChains answers that error in place of an unknown authority.
		refusedAs(t, tc.name, err, x509.NotAuthorizedToSign, "certificate is not authorized to sign other certificates")
		if invalid, ok := errors.AsType[x509.CertificateInvalidError](err); ok && !invalid.Cert.Equal(old.cert) {
			t.Errorf("the refusal of %s names certificate %q, want the intermediate", tc.name, invalid.Cert.Subject)
		}
	}

	// RFC requirement: RFC5280-6.1.4-1 negative -- the version 3 form of the same
	// intermediate, which asserts cA, is accepted above the same leaf.
	acceptedCertificate(t, leaf, intermediate)
}

// policyOIDs parses the dotted policies given.
func policyOIDs(t *testing.T, dotted ...string) []x509.OID {
	t.Helper()
	policies := make([]x509.OID, 0, len(dotted))
	for _, text := range dotted {
		oid, err := x509.ParseOID(text)
		if err != nil {
			t.Fatalf("parse %s: %v", text, err)
		}
		policies = append(policies, oid)
	}
	return policies
}

// policyConstraints encodes a critical policyConstraints extension of the fields given,
// each with the value 0:
//
//	PolicyConstraints ::= SEQUENCE { requireExplicitPolicy [0], inhibitPolicyMapping [1] }
func policyConstraints(t *testing.T, fields ...int) pkix.Extension {
	t.Helper()
	encoded := make([][]byte, 0, len(fields))
	for _, field := range fields {
		encoded = append(encoded, marshalDER(t, asn1.RawValue{Class: asn1.ClassContextSpecific, Tag: field, Bytes: []byte{0}}))
	}
	return pkix.Extension{Id: asn1.ObjectIdentifier{2, 5, 29, 36}, Critical: true, Value: derSequenceOf(t, encoded...)}
}

// goldToSilver encodes a critical policyMappings extension that maps the issuer's gold
// policy to the subject's silver one.
func goldToSilver(t *testing.T) pkix.Extension {
	t.Helper()
	policies := policyOIDs(t, policyGold, policySilver)
	return pkix.Extension{
		Id:       asn1.ObjectIdentifier{2, 5, 29, 33},
		Critical: true,
		Value:    derSequenceOf(t, derSequenceOf(t, marshalPolicyOID(t, policies[0]), marshalPolicyOID(t, policies[1]))),
	}
}

// policyAuthority mints an intermediate that asserts the gold policy and carries the
// extensions given.
func policyAuthority(t *testing.T, commonName string, issuer *mintedCertificate, extensions ...pkix.Extension) *mintedCertificate {
	t.Helper()
	template := authorityTemplate(commonName)
	template.Policies = policyOIDs(t, policyGold)
	template.ExtraExtensions = extensions
	return mintCertificate(t, template, issuer)
}

// policyPeer mints a leaf that asserts the policies given.
func policyPeer(t *testing.T, issuer *mintedCertificate, dotted ...string) *mintedCertificate {
	t.Helper()
	template := peerTemplate("peer.example.net")
	template.Policies = policyOIDs(t, dotted...)
	return mintCertificate(t, template, issuer)
}

// TestRFC5280PolicyConstraintsBindTheCertificatesBelow checks the policy extensions of an
// intermediate.
//
// Method: intermediates that assert the gold policy carry policyConstraints and
// policyMappings in turn, each critical. Each constraint is asserted by a leaf it refuses
// and by the closest leaf or path it lets through.
func TestRFC5280PolicyConstraintsBindTheCertificatesBelow(t *testing.T) {
	root := mintAnchor(t, authorityTemplate("policy-root"))
	const invalidPolicies = "invalid policies"

	// RFC requirement: RFC5280-4.2.1.11-1 positive -- below an intermediate whose
	// requireExplicitPolicy is 0, a leaf that asserts no policy is refused for its policies
	// and a leaf that asserts the intermediate's policy is accepted.
	strict := policyAuthority(t, "policy-strict", root, policyConstraints(t, requireExplicitPolicy))
	_, err := presentCertificate(t, policyPeer(t, strict), strict)
	refusedAs(t, "a leaf with no policy under requireExplicitPolicy", err, x509.NoValidChains, invalidPolicies)
	acceptedCertificate(t, policyPeer(t, strict, policyGold), strict)
	// RFC requirement: RFC5280-4.2.1.11-1 negative -- below an intermediate without the
	// field, a leaf that asserts no policy is accepted.
	relaxed := policyAuthority(t, "policy-relaxed", root)
	acceptedCertificate(t, policyPeer(t, relaxed), relaxed)

	// RFC requirement: RFC5280-4.2.1.11-2 positive -- where an explicit policy is required
	// and the intermediate maps its gold policy to silver, a leaf that asserts silver is
	// accepted and a leaf that asserts gold is refused, so policyMappings is processed.
	mapping := policyAuthority(t, "policy-mapping", root, policyConstraints(t, requireExplicitPolicy), goldToSilver(t))
	acceptedCertificate(t, policyPeer(t, mapping, policySilver), mapping)
	_, err = presentCertificate(t, policyPeer(t, mapping, policyGold), mapping)
	refusedAs(t, "a leaf asserting a policy its issuer mapped away", err, x509.NoValidChains, invalidPolicies)

	// RFC requirement: RFC5280-4.2.1.11-3 positive -- below a CA whose critical
	// policyConstraints extension sets inhibitPolicyMapping to 0, a leaf that relies on a
	// policy mapping is refused, so the field is processed and never passed over.
	upper := policyAuthority(t, "policy-upper", root, policyConstraints(t, requireExplicitPolicy, inhibitPolicyMapping))
	lower := policyAuthority(t, "policy-lower", upper, goldToSilver(t))
	_, err = presentCertificate(t, policyPeer(t, lower, policySilver), lower, upper)
	refusedAs(t, "a leaf relying on an inhibited mapping", err, x509.NoValidChains, invalidPolicies)
	// RFC requirement: RFC5280-4.2.1.11-3 negative -- the same path below a CA whose critical
	// extension leaves inhibitPolicyMapping out is accepted.
	upper = policyAuthority(t, "policy-upper", root, policyConstraints(t, requireExplicitPolicy))
	lower = policyAuthority(t, "policy-lower", upper, goldToSilver(t))
	acceptedCertificate(t, policyPeer(t, lower, policySilver), lower, upper)
}

// TestRFC5280NameConstraintsMatchLabelByLabel checks how a dNSName is matched against the
// name constraints of an intermediate.
//
// Method: one intermediate permits Example.NET and another excludes it. Each signs leaves
// whose dNSName differs from that name in case, by added labels, or by characters added to
// its first label.
func TestRFC5280NameConstraintsMatchLabelByLabel(t *testing.T) {
	root := mintAnchor(t, authorityTemplate("constraint-root"))
	permitting := authorityTemplate("constraint-permitting")
	permitting.PermittedDNSDomainsCritical = true
	permitting.PermittedDNSDomains = []string{"Example.NET"}
	permitted := mintCertificate(t, permitting, root)

	excluding := authorityTemplate("constraint-excluding")
	excluding.PermittedDNSDomainsCritical = true
	excluding.ExcludedDNSDomains = []string{"Example.NET"}
	excluded := mintCertificate(t, excluding, root)

	for _, tc := range []struct {
		dnsName string
		within  bool
	}{
		// RFC requirement: RFC5280-7.2-3 positive -- names equal to the constraint, or to it
		// with whole labels added on the left, match it whatever their case: they are
		// accepted where it is permitted and refused where it is excluded.
		{"example.net", true},
		{"EXAMPLE.net", true},
		{"node.eXample.neT", true},
		{"a.b.example.net", true},
		// RFC requirement: RFC5280-7.2-3 negative -- a name that ends with the constraint's
		// characters inside a longer label, or that differs in one label, does not match it:
		// it is refused where the constraint is permitted and accepted where it is excluded.
		{"badexample.net", false},
		{"node.example.org", false},
	} {
		accepting, refusing := permitted, excluded
		if !tc.within {
			accepting, refusing = excluded, permitted
		}
		if _, err := presentCertificate(t, mintCertificate(t, peerTemplate(tc.dnsName), accepting), accepting); err != nil {
			t.Errorf("%s was refused under %s: %v", tc.dnsName, accepting.cert.Subject.CommonName, err)
		}
		_, err := presentCertificate(t, mintCertificate(t, peerTemplate(tc.dnsName), refusing), refusing)
		refusedAs(t, tc.dnsName+" under "+refusing.cert.Subject.CommonName, err, x509.CANotAuthorizedForThisName, tc.dnsName)
	}
}
