// Design: docs/contributing/gh-pages.md -- preserve the published settings in security excerpts.
package site

import (
	"crypto/x509"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/crypto/ocsp"
	"golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/core/shacrypt"
)

// VALIDATES: Each excerpt gets its prerequisites and keeps a misspelled leaf.
// PREVENTS: Sending Ze only the surrounding settings, or repairing the example.
func TestSiteSecurityContext(t *testing.T) {
	for _, tc := range []struct{ label, body, context string }{
		{"ze-security-profile", "edit { stale; }", "profile example {"},
		{"ze-security-authorization", "profile noc { stale; }", "authorization {"},
		{"ze-security-users", "system { authentication { stale; $2a$10$... $2a$10$... $2a$10$... } }", "profile noc {"},
		{"ze-security-login", "system { authorization { stale; } $2a$10$... $2a$10$... $9$encrypted-key }", "profile monitoring {"},
		{"ze-security-term", "term trusted { stale; }", "address-group noc {"},
		{"ze-security-snat", "then { stale; }", "hook postrouting;"},
		{"ze-security-groups", "firewall { stale; }", "address-group outside-home {"},
		{"ze-security-interface", "ethernet eth2 { stale; }", "interface {"},
		{"ze-security-lan", "interface ethernet eth1 { stale; }", "pppoe-client pppoe0 {"},
		{"ze-security-peer-set", "set vpn ipsec site-to-site peer branch stale;", "set vpn ipsec site-to-site peer branch ike-group "},
		{"ze-security-peer-set", "set vpn ipsec policy x order 900\nset vpn ipsec site-to-site peer head-office stale;", "set vpn ipsec site-to-site peer head-office ike-group "},
		{"ze-security-term-set", "set firewall table filter chain input term no-telnet stale;", "set firewall table filter family inet"},
		{"ze-security-df", "vpn {\n peer branch { stale; } }", "local-address 198.51.100.2;"},
		{"ze-security-selectors", "policy {}\nvpn { ipsec { site-to-site { peer branch-1 { stale; } } } }", "ike-group site-b-ike;"},
		{"ze-security-vti", "interface {}\nvpn ipsec site-to-site peer hq { stale; }", "esp-group site-b-esp;"},
		{"ze-security-transport", "vpn ipsec site-to-site peer host-1 { stale; }", "remote-address 10.0.0.4;"},
		{"ze-security-initiator", "vpn ipsec site-to-site peer hq { stale; }", "certificate ze-client {"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			got := preparedGuideInput(t, tc.label, tc.body)
			if !strings.Contains(got, tc.context) || strings.Count(got, "stale;") != 1 {
				t.Fatal("missing prerequisites or changed excerpt")
			}
			if strings.Contains(got, "$2a$10$...") || strings.Contains(got, "$9$encrypted-key") {
				t.Fatal("account redaction survived")
			}
		})
	}
}

// VALIDATES: The published SHA-crypt format, salt and rounds survive.
// PREVENTS: Supplying a different hash format.
func TestSiteSecuritySHA(t *testing.T) {
	const prefix = "$6$rounds=656000$examplesalt$"
	hash := preparedGuideInput(t, "ze-security-sha", prefix+"...")
	if !strings.HasPrefix(hash, prefix) || !shacrypt.IsHash(hash) {
		t.Fatal("expected a SHA-crypt digest with the published salt and rounds")
	}
}

// VALIDATES: The account uses a hashed password and two different SSH key types.
// PREVENTS: Using bare public key bytes in place of SSH data.
func TestSiteSecurityAccountKeys(t *testing.T) {
	const keys = "$2a$10$...\nAAAAC3NzaC1lZDI1NTE5AAAAIGtK...\nAAAAB3NzaC1yc2EAAAADAQABAAAB..."
	fields := strings.Fields(preparedGuideInput(t, "ze-security-keys", keys))
	if len(fields) != 3 {
		t.Fatal("expected a password hash and two public keys")
	}
	if _, err := bcrypt.Cost([]byte(fields[0])); err != nil {
		t.Fatal("invalid example password hash")
	}
	for i, want := range []string{ssh.KeyAlgoED25519, ssh.KeyAlgoRSA} {
		pub, err := ssh.ParsePublicKey(guideDER(t, fields[i+1]))
		if err != nil || pub.Type() != want {
			t.Fatalf("expected %s public key", want)
		}
	}
}

// VALIDATES: The access list guide receives a WireGuard private key.
// PREVENTS: Leaving the short key placeholder unexpanded.
func TestSiteSecurityWireGuard(t *testing.T) {
	checkSiteWireGuardKeys(t, []string{preparedGuideInput(t, "ze-security-wireguard", "<base64-key>")})
}

// VALIDATES: The RBAC scripts contribute only the set commands, including
// the literal dollar that anchors the regular expression.
// PREVENTS: Including shell commands or dropping the default-deny exception.
func TestSiteSecurityShell(t *testing.T) {
	const start = "set -e\ncat >>\"$CONFIG_SET\" <<EOF\n"
	const end = "EOF\nexit 1"
	const passwords = `set user admin "$ADMIN_HASH"
set user noc "$NOC_HASH"
set user operator "$OPERATOR_HASH"
set match "^show version$"
`
	got := preparedGuideInput(t, "ze-security-passwords-shell", start+passwords+end)
	lines := strings.Split(got, "\n")
	if len(lines) != 5 || lines[3] != `set match "^show version$"` || lines[4] != "" {
		t.Fatal("the extracted RBAC body or regex changed")
	}
	for _, line := range lines[:3] {
		_, hash, found := strings.Cut(line, `"`)
		if !found {
			t.Fatal("missing quoted hash")
		}
		if _, err := bcrypt.Cost([]byte(strings.TrimSuffix(hash, `"`))); err != nil {
			t.Fatal("invalid bcrypt hash")
		}
	}
	got = preparedGuideInput(t, "ze-security-key-shell", start+"set key \"$ALICE_KEY\"\n"+end)
	parts := strings.Split(got, `"`)
	if len(parts) != 3 || parts[0] != "set key " || parts[2] != "\n" {
		t.Fatal("expected just the set command")
	}
	pub, err := ssh.ParsePublicKey(guideDER(t, parts[1]))
	if err != nil || pub.Type() != ssh.KeyAlgoED25519 {
		t.Fatal("expected a temporary Ed25519 key")
	}
}

// VALIDATES: Each revocation record corresponds to the issuer or device in
// its excerpt, including separate root and intermediate revocation lists.
// PREVENTS: Using a list for the wrong CA or stapling an unrelated response.
func TestSiteSecurityCertificates(t *testing.T) {
	const ca = "<ca-certificate-der-base64>"
	const crl = "<ca-crl-der-base64>"
	const device = "<device-certificate-der-base64>"
	const key = "<device-private-key>"
	chain := strings.Fields(preparedGuideInput(t, "ze-security-x509", ca+" "+device+" "+key))
	if len(chain) != 3 {
		t.Fatal("expected a root, a device and a key")
	}
	if err := guideCertificate(t, chain[1]).CheckSignatureFrom(guideCertificate(t, chain[0])); err != nil {
		t.Fatal(err)
	}
	if _, err := x509.ParsePKCS8PrivateKey(guideDER(t, chain[2])); err != nil {
		t.Fatal(err)
	}
	staple := strings.Fields(preparedGuideInput(t, "ze-security-ocsp", ca+" "+device+" <ocsp-response-der-base64> "+key))
	if len(staple) != 4 {
		t.Fatal("expected the issuing CA, certificate, OCSP response and key")
	}
	issuer := guideCertificate(t, staple[0])
	leaf := guideCertificate(t, staple[1])
	if err := leaf.CheckSignatureFrom(issuer); err != nil {
		t.Fatal(err)
	}
	status, err := ocsp.ParseResponseForCert(guideDER(t, staple[2]), leaf, issuer)
	if err != nil || status.Status != ocsp.Good {
		t.Fatal("invalid OCSP status for the device")
	}
	checkGuideCRL(t, preparedGuideInput(t, "ze-security-crl", ca+" "+crl))
	const body = "pki {\nroot " + ca + " " + crl + "\nsub <intermediate-certificate-der-base64> <intermediate-crl-der-base64>\n}\n" +
		"vpn ipsec site-to-site peer branch { authentication { intermediate-certificate corp-sub; } }"
	got := preparedGuideInput(t, "ze-security-responder", body)
	for _, prefix := range []string{"\nroot ", "\nsub "} {
		_, rest, ok := strings.Cut(got, prefix)
		if !ok {
			t.Fatal("lost a CA entry")
		}
		line, _, _ := strings.Cut(rest, "\n")
		checkGuideCRL(t, line)
	}
	if !strings.Contains(got, "certificate ze-server {") || !strings.Contains(got, "intermediate-certificate corp-sub;") {
		t.Fatal("missing responder certificate or original intermediate reference")
	}
}

func checkGuideCRL(t *testing.T, input string) {
	t.Helper()
	fields := strings.Fields(input)
	if len(fields) != 2 {
		t.Fatal("expected an issuer and its revocation list")
	}
	list, err := x509.ParseRevocationList(guideDER(t, fields[1]))
	if err != nil {
		t.Fatal(err)
	}
	if err := list.CheckSignatureFrom(guideCertificate(t, fields[0])); err != nil {
		t.Fatal(err)
	}
}

// VALIDATES: Changed labels, anchor points and redactions fail before validation.
// PREVENTS: Injecting a peer under a comment or accepting an empty wrapper.
func TestSiteSecurityRefusal(t *testing.T) {
	for _, tc := range []struct{ label, body string }{
		{"ze-security-unknown", "system {}"},
		{"ze-security-term", "# deleted"},
		{"ze-security-peer-set", "set vpn ipsec site-to-site peer other df-bit clear"},
		{"ze-security-term-set", "set firewall table filter chain input term other then drop"},
		{"ze-security-selectors", "peer wrong { stale; }"},
		{"ze-security-selectors", "policy {}\n# peer branch-1 {\nother {}"},
		{"ze-security-selectors", "peer branch-1 { }"},
		{"ze-security-vti", "peer hq { a; }\npeer hq { b; }"},
		{"ze-security-ocsp", "<ca-certificate-der-base64> <device-certificate-der-base64> <device-private-key>"},
		{"ze-security-ocsp", "<device-certificate-der-base64> <ocsp-response-der-base64> <device-private-key>"},
		{"ze-security-crl", "<ca-certificate-der-base64> <ca-crl-der-base64> <ca-crl-der-base64>"},
		{"ze-security-key-shell", "cat >>\"$CONFIG_SET\" <<EOF\nset key \"$ALICE_KEY\"\nset path $HOME\nEOF"},
	} {
		if input, err := siteExampleInput(tc.label, tc.body); err == nil || input != "" {
			t.Errorf("%s accepted a changed excerpt", tc.label)
		}
	}
}

// VALIDATES: The sourced groups name every registry and the address each request leaves from.
// PREVENTS: Ze refusing the excerpt for a source the page itself configures.
func TestSiteSecurityGroupsNameEveryRegistry(t *testing.T) {
	got := preparedGuideInput(t, "ze-security-groups", "firewall { }")
	for _, registry := range []string{"afrinic", "apnic", "arin", "lacnic", "ripencc"} {
		if !strings.Contains(got, "delegation-source "+registry+" { url https://") {
			t.Errorf("the groups name no source for %s", registry)
		}
	}
	if count := strings.Count(got, "source-address auto;"); count != 6 {
		t.Errorf("five registries and one list state a source address, got %d", count)
	}
}
