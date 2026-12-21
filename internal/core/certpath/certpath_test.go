// Design: docs/architecture/pki/pki-store.md -- the path rules Ze adds to crypto/x509
// Related: certpath.go -- the rules these cases judge
//
// VALIDATES: how a mail address, with a named host or an address in brackets, and a URI host
// are matched against each form of constraint,
// which spellings name one mailbox, which URI hosts count as fully qualified, which
// certificates a constraint reaches, and that one refused chain does not refuse the others.
// PREVENTS: a boundary error in a matcher, which would accept a name a CA excludes or refuse
// one it permits. The RFC-tagged cases drive the rules through IKE, EAP-TLS and the PKI store.

package certpath

import (
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net/url"
	"strings"
	"testing"
)

func named(name, issuer string, serial int64) *x509.Certificate {
	return &x509.Certificate{
		Raw:          []byte(name + "/" + issuer + "/" + big.NewInt(serial).String()),
		RawSubject:   []byte(name),
		RawIssuer:    []byte(issuer),
		Subject:      pkix.Name{CommonName: name},
		SerialNumber: big.NewInt(serial),
	}
}

func addressed(cert *x509.Certificate, address string) *x509.Certificate {
	cert.Subject.Names = []pkix.AttributeTypeAndValue{{Type: oidEmailAddress, Value: address}}
	return cert
}

// matchAddress reads address as the rules do, and says whether a constraint covers it.
func matchAddress(t *testing.T, constraints []string, address string, sameLocal func(a, b string) bool) bool {
	t.Helper()
	box, ok := readMailbox(address)
	if !ok {
		t.Fatalf("%q was not read as a mail address", address)
	}
	matched, err := matchesAnyAddress(readAddressConstraints(constraints), box, sameLocal)
	if err != nil {
		t.Fatalf("constraints %q against %q: %v", constraints, address, err)
	}
	return matched
}

func TestMatchesAnyAddress(t *testing.T) {
	for _, tc := range []struct {
		constraint, address string
		want                bool
	}{
		{"root@example.com", "root@example.com", true},
		{"root@example.com", "ROOT@EXAMPLE.COM", true},
		{"root@example.com", "toor@example.com", false},
		{"root@example.com", "root@host.example.com", false},
		{"example.com", "root@example.com", true},
		{"example.com", "root@Example.Com", true},
		{"example.com", "root@host.example.com", false},
		{"example.com", "root@badexample.com", false},
		{".example.com", "root@host.example.com", true},
		{".example.com", "root@a.b.example.com", true},
		{".example.com", "root@example.com", false},
		{".example.com", "root@badexample.com", false},
		{"", "root@example.com", true},
	} {
		if got := matchAddress(t, []string{tc.constraint}, tc.address, strings.EqualFold); got != tc.want {
			t.Errorf("constraint %q against %q answered %t, want %t", tc.constraint, tc.address, got, tc.want)
		}
	}
	if matchAddress(t, nil, "root@example.com", strings.EqualFold) {
		t.Error("no constraint matched an address")
	}
}

// TestMailboxSpellingsAreOneMailbox checks that a local part is compared by the mailbox it
// names, whichever side of the comparison is written with quotes or backslashes.
func TestMailboxSpellingsAreOneMailbox(t *testing.T) {
	spellings := []string{"root@example.org", `"root"@example.org`, `r\oot@example.org`, `"r\oot"@example.org`}
	for _, constraint := range spellings {
		for _, address := range spellings {
			if !matchAddress(t, []string{constraint}, address, sameText) {
				t.Errorf("constraint %q does not cover %q", constraint, address)
			}
		}
		// A space inside the quotes is part of the name, so this is another mailbox.
		if other := `" root"@example.org`; matchAddress(t, []string{constraint}, other, sameText) {
			t.Errorf("constraint %q covers %q", constraint, other)
		}
	}
	quotedAt := `"ro@ot"@example.org`
	if !matchAddress(t, []string{quotedAt}, `ro\@ot@example.org`, sameText) {
		t.Errorf("constraint %q does not cover the same mailbox written with a backslash", quotedAt)
	}
}

// TestUnreadableConstraintIsRefused checks that a constraint Ze cannot read refuses the
// certificate, because it might be the one that excludes it.
func TestUnreadableConstraintIsRefused(t *testing.T) {
	leaf := named("leaf", "ca", 2)
	leaf.EmailAddresses = []string{"ops@example.net"}
	for _, constraint := range []string{" root@example.org", "Root <root@example.org>", "@example.org", `"root@example.org`} {
		ca := named("ca", "root", 1)
		ca.ExcludedEmailAddresses = []string{constraint}
		err := checkAddresses(readAddressRules(ca), leaf)
		if err == nil || !strings.Contains(err.Error(), "which is not a mail address") {
			t.Errorf("the excluded address %q answered %v, want a refusal that says it is not a mail address", constraint, err)
		}
	}
}

// TestLocalPartCaseDependsOnWhereTheAddressIs checks that the local part of a subject
// emailAddress is compared without regard to case, and that of an rfc822Name exactly.
func TestLocalPartCaseDependsOnWhereTheAddressIs(t *testing.T) {
	permitting, excluding := named("ca", "root", 1), named("ca", "root", 1)
	permitting.PermittedEmailAddresses = []string{"root@example.org"}
	excluding.ExcludedEmailAddresses = []string{"root@example.org"}
	inName := addressed(named("leaf", "ca", 2), "Root@Example.org")
	inExtension := named("leaf", "ca", 3)
	inExtension.EmailAddresses = []string{"Root@Example.org"}

	if err := checkAddresses(readAddressRules(permitting), inName); err != nil {
		t.Errorf("a subject address the CA permits in another case was refused: %v", err)
	}
	if err := checkAddresses(readAddressRules(excluding), inName); err == nil {
		t.Error("a subject address the CA excludes in another case was accepted")
	}
	if err := checkAddresses(readAddressRules(permitting), inExtension); err == nil {
		t.Error("an rfc822Name of another mailbox was accepted")
	}
	if err := checkAddresses(readAddressRules(excluding), inExtension); err != nil {
		t.Errorf("an rfc822Name of a mailbox the CA does not exclude was refused: %v", err)
	}
	inExtension.EmailAddresses = []string{"root@Example.org"}
	if err := checkAddresses(readAddressRules(permitting), inExtension); err != nil {
		t.Errorf("an rfc822Name whose host is in another case was refused: %v", err)
	}
}

// TestAddressLiteralIsNoNamedHost checks a mailbox whose host is an address in brackets: a
// constraint on a host or a domain covers none, so an exclusion lets it pass and a permitted
// list does not. The address is read in the subject and in an rfc822Name.
func TestAddressLiteralIsNoNamedHost(t *testing.T) {
	for _, tc := range []struct {
		permitted, excluded []string
		address             string
		want                bool
	}{
		{nil, []string{"example.org"}, "ops@[192.0.2.1]", true},
		{nil, []string{".example.org"}, "ops@[IPv6:2001:db8::1]", true},
		{[]string{"example.net"}, nil, "ops@[192.0.2.1]", false},
		{[]string{".example.net"}, nil, "ops@[IPv6:2001:db8::1]", false},
		// The empty constraint covers every host.
		{nil, []string{""}, "ops@[192.0.2.1]", false},
		{[]string{""}, nil, "ops@[192.0.2.1]", true},
		// A constraint on one mailbox covers it however its address is written.
		{nil, []string{"ops@[192.0.2.1]"}, "ops@[192.0.2.1]", false},
		{nil, []string{"ops@[IPv6:2001:db8::1]"}, "ops@[ipv6:2001:DB8:0::1]", false},
		{nil, []string{"ops@[192.0.2.1]"}, "ops@[192.0.2.2]", true},
		{nil, []string{"root@[192.0.2.1]"}, "ops@[192.0.2.1]", true},
		{[]string{"ops@[192.0.2.1]"}, nil, "ops@[192.0.2.1]", true},
	} {
		ca := named("ca", "root", 1)
		ca.PermittedEmailAddresses, ca.ExcludedEmailAddresses = tc.permitted, tc.excluded
		inExtension := named("leaf", "ca", 3)
		inExtension.EmailAddresses = []string{tc.address}
		for place, leaf := range map[string]*x509.Certificate{
			inSubject:         addressed(named("leaf", "ca", 2), tc.address),
			inAlternativeName: inExtension,
		} {
			err := checkAddresses(readAddressRules(ca), leaf)
			if got := err == nil; got != tc.want {
				t.Errorf("permitted %q, excluded %q against %s in the %s answered %v, want accepted=%t",
					tc.permitted, tc.excluded, tc.address, place, err, tc.want)
			}
		}
	}
}

// TestURIHostMeetsThePermittedConstraints checks which hosts each form of URI constraint
// covers, and that one constraint of several is enough.
func TestURIHostMeetsThePermittedConstraints(t *testing.T) {
	for _, tc := range []struct {
		permitted []string
		uri       string
		want      bool
	}{
		{[]string{"example.net"}, "https://example.net/", true},
		{[]string{"example.net"}, "https://EXAMPLE.net:8443/", true},
		{[]string{"example.net"}, "https://router.example.net/", false},
		{[]string{".example.net"}, "https://router.example.net/", true},
		{[]string{".example.net"}, "https://a.b.example.net/", true},
		{[]string{".example.net"}, "https://example.net/", false},
		{[]string{".example.net"}, "https://badexample.net/", false},
		{[]string{"example.org", ".example.net"}, "https://router.example.net/", true},
		{[]string{""}, "https://router.example.net/", true},
	} {
		uri, err := url.Parse(tc.uri)
		if err != nil {
			t.Fatalf("parse %s: %v", tc.uri, err)
		}
		ca := named("ca", "root", 1)
		ca.PermittedURIDomains = tc.permitted
		leaf := named("leaf", "ca", 2)
		leaf.URIs = []*url.URL{uri}
		err = checkURIHosts(ca, leaf)
		if got := err == nil; got != tc.want {
			t.Errorf("permitted %q against %s answered %v, want accepted=%t", tc.permitted, tc.uri, err, tc.want)
		}
	}
}

func TestQualifiedHost(t *testing.T) {
	for _, tc := range []struct {
		uri  string
		want bool
	}{
		{"https://router.example.net/", true},
		{"https://router.example.net:8443/", true},
		{"https://user@router.example.net/", true},
		{"https://3com.example/", true},
		{"https://router/", false},
		{"https://router:8443/", false},
		{"https://192.0.2.1/", false},
		{"https://192.168.001.001/", false},
		{"https://[2001:db8::1]/", false},
		{"https://[2001:db8::1]:8443/", false},
		{"https://router.example.net./", false},
		{"https://router..example/", false},
		{"urn:example:router", false},
		{"file:///etc/hosts", false},
	} {
		uri, err := url.Parse(tc.uri)
		if err != nil {
			t.Fatalf("parse %s: %v", tc.uri, err)
		}
		if got := qualifiedHost(uri.Host, uri.Hostname()); got != tc.want {
			t.Errorf("the host of %s answered %t, want %t", tc.uri, got, tc.want)
		}
	}
}

// TestUnreadableAddressIsRefused checks that an address the constraint cannot be applied to
// is refused, and never passed as one that no constraint matched.
func TestUnreadableAddressIsRefused(t *testing.T) {
	ca := named("ca", "root", 1)
	ca.ExcludedEmailAddresses = []string{"example.org"}
	for _, address := range []string{
		"", "example.org", "@example.org", "ops@", "ops@example.org.", "Ops <ops@example.org>",
		"ops@[example.org]", "ops@[192.0.2.1", "ops@192.0.2.1]", "ops@[]", "ops@[2001:db8::1]", "ops@[IPv6:192.0.2.1]",
		"ops@[IPv6:fe80::1%eth0]", " ops@example.org", `"ops@example.org`, `ops\`, "o..ps@example.org", ".ops@example.org", "ops.@example.org",
	} {
		if err := checkAddresses(readAddressRules(ca), addressed(named("leaf", "ca", 2), address)); err == nil {
			t.Errorf("emailAddress %q was accepted", address)
		}
	}
}

// TestNameConstraintsSkipSelfIssuedCertificates checks which certificates below a CA its
// constraints reach.
func TestNameConstraintsSkipSelfIssuedCertificates(t *testing.T) {
	ca := named("ca", "root", 1)
	ca.PermittedEmailAddresses = []string{"example.net"}
	const outside = "ops@example.org"
	leaf := named("leaf", "sub", 3)

	if err := checkNameConstraints(ca, []*x509.Certificate{leaf, addressed(named("sub", "sub", 2), outside)}); err != nil {
		t.Errorf("a self-issued intermediate was held to the constraint: %v", err)
	}
	if err := checkNameConstraints(ca, []*x509.Certificate{leaf, addressed(named("sub", "ca", 2), outside)}); err == nil {
		t.Error("an intermediate outside the constraint was accepted")
	}
	if err := checkNameConstraints(ca, []*x509.Certificate{addressed(named("leaf", "leaf", 3), outside)}); err == nil {
		t.Error("a self-issued final certificate outside the constraint was accepted")
	}
}

// TestConformingKeepsTheChainsThatPass checks that a refused chain is dropped alone, that the
// set handed in is not changed, and that an empty set is never an acceptance.
func TestConformingKeepsTheChainsThatPass(t *testing.T) {
	leaf, sub, root := named("leaf", "sub", 3), named("sub", "root", 2), named("root", "root", 1)
	good := []*x509.Certificate{leaf, sub, root}
	repeated := []*x509.Certificate{leaf, sub, sub, root}

	chains := [][]*x509.Certificate{repeated, good}
	kept, err := Conforming(chains)
	if err != nil {
		t.Fatalf("a set with one good chain was refused: %v", err)
	}
	if len(kept) != 1 || len(kept[0]) != len(good) {
		t.Errorf("%d chains were kept, want the good one alone", len(kept))
	}
	if len(chains) != 2 || len(chains[0]) != len(repeated) {
		t.Error("the set handed in was changed")
	}

	kept, err = Conforming([][]*x509.Certificate{repeated})
	if err == nil || !strings.Contains(err.Error(), "appears twice") {
		t.Errorf("a set with no good chain answered %d chains and %v", len(kept), err)
	}
	if _, err := Conforming(nil); !errors.Is(err, errNoChain) {
		t.Errorf("an empty set answered %v, want errNoChain", err)
	}
}
