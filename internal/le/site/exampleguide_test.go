// Design: docs/contributing/gh-pages.md -- verify the credentials supplied to guide excerpts.
package site

import (
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/ze-software/ze/internal/component/config/secret"
	"github.com/ze-software/ze/pkg/updatesig"
)

// Keep generated credentials out of failure messages.
func preparedGuideInput(t *testing.T, label, body string) string {
	t.Helper()
	input, err := siteExampleInput(label, body)
	if err != nil {
		t.Fatal(err)
	}
	return input
}

func guideDER(t *testing.T, value string) []byte {
	t.Helper()
	der, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func guideCertificate(t *testing.T, value string) *x509.Certificate {
	t.Helper()
	cert, err := x509.ParseCertificate(guideDER(t, value))
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

// VALIDATES: Each dependent guide keeps the reference as written.
// PREVENTS: Substituting a known name for an incorrect one in the excerpt.
func TestSiteGuideReferences(t *testing.T) {
	const body = "certificate misspelled;"
	for _, tc := range []struct {
		label string
		want  []string
	}{
		{"ze-guide-lan", []string{"ca corp-ca {", "certificate lan {"}},
		{"ze-guide-ipsec", []string{"ca exa-vpn-ca {", "certificate EXAFO000000400 {", "pppoe-client pppoe0 {", "xfrm vti0 {"}},
		{"ze-guide-hub", []string{"ca central-hub-root {"}},
	} {
		t.Run(tc.label, func(t *testing.T) {
			input := preparedGuideInput(t, tc.label, body)
			if !strings.HasSuffix(input, body) {
				t.Fatal("lost the original reference")
			}
			for _, want := range tc.want {
				if !strings.Contains(input, want) {
					t.Errorf("missing context %q", want)
				}
			}
		})
	}
}

// VALIDATES: The root, device, intermediate and matching key occupy the
// correct slots in both templates, including the encoded private key.
// PREVENTS: Filling repeated placeholders with the same certificate.
func TestSiteGuideCertificateChain(t *testing.T) {
	const marker = "<PEM or base64-DER>\n"
	for _, label := range []string{"ze-guide-pki", "ze-guide-tls"} {
		t.Run(label, func(t *testing.T) {
			body := "corp-ca lan\n" + strings.Repeat(marker, 4)
			if label == "ze-guide-pki" {
				body = "<name> <name>\n" + strings.Repeat(marker, 3) + "$9$...\n"
			}
			lines := strings.Split(preparedGuideInput(t, label, body), "\n")
			if len(lines) != 6 || lines[0] != "corp-ca lan" {
				t.Fatal("expected two names and four values")
			}
			root := guideCertificate(t, lines[1])
			device := guideCertificate(t, lines[2])
			intermediate := guideCertificate(t, lines[3])
			if err := intermediate.CheckSignatureFrom(root); err != nil {
				t.Fatal(err)
			}
			if err := device.CheckSignatureFrom(intermediate); err != nil {
				t.Fatal(err)
			}
			key := lines[4]
			if label == "ze-guide-pki" {
				decoded, err := secret.Decode(key)
				if err != nil {
					t.Fatal(err)
				}
				key = decoded
			}
			parsed, err := x509.ParsePKCS8PrivateKey(guideDER(t, key))
			if err != nil {
				t.Fatal(err)
			}
			private, ok := parsed.(*ecdsa.PrivateKey)
			if !ok || !private.PublicKey.Equal(device.PublicKey) {
				t.Fatal("wrong device key")
			}
		})
	}
}

// VALIDATES: The fleet CA stays a multiline PEM document.
// PREVENTS: Replacing the entire quoted setting with a single DER value.
func TestSiteGuideFleetCA(t *testing.T) {
	const body = "-----BEGIN CERTIFICATE-----\nMIIB...\n-----END CERTIFICATE-----"
	block, rest := pem.Decode([]byte(preparedGuideInput(t, "ze-guide-fleet-ca", body)))
	if block == nil || block.Type != "CERTIFICATE" || len(rest) != 0 {
		t.Fatal("expected exactly one PEM certificate")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil || !cert.IsCA {
		t.Fatal("missing fleet CA certificate")
	}
}

// VALIDATES: Each shared secret receives its own Ze-encoded value.
// PREVENTS: Reusing one secret for multiple servers.
func TestSiteGuideSharedSecrets(t *testing.T) {
	for _, tc := range []struct {
		label, marker string
		count         int
	}{
		{"ze-guide-ospf", "$9$encoded", 1},
		{"ze-guide-tacacs", "$9$encrypted-key", 2},
		{"ze-security-radius", "$9$encrypted-key", 1},
		{"ze-security-radius-pair", "$9$encrypted-key", 2},
		{"ze-security-psk", "$9$encoded", 1},
	} {
		t.Run(tc.label, func(t *testing.T) {
			body := strings.Repeat(tc.marker+"\n", tc.count)
			keys := strings.Fields(preparedGuideInput(t, tc.label, body))
			if len(keys) != tc.count {
				t.Fatal("wrong number of secrets")
			}
			seen := make(map[string]bool)
			for _, key := range keys {
				plain, err := secret.Decode(key)
				if err != nil || plain == "" || seen[plain] {
					t.Fatal("expected distinct Ze-encoded secrets")
				}
				seen[plain] = true
			}
		})
	}
}

// VALIDATES: The password redactions keep their published bcrypt cost.
// PREVENTS: Substituting plaintext for a password hash.
func TestSiteGuidePasswords(t *testing.T) {
	for _, label := range []string{"ze-guide-password", "ze-security-password"} {
		hash := preparedGuideInput(t, label, "$2a$10$...")
		if cost, err := bcrypt.Cost([]byte(hash)); err != nil || cost != 10 {
			t.Errorf("%s did not supply a cost-10 bcrypt hash", label)
		}
	}
}

// VALIDATES: Ze accepts the published update key after the checker fills
// only the redacted OpenSSH blob.
// PREVENTS: Passing a key accepted for SSH login but refused for updates.
func TestSiteGuideUpdateKey(t *testing.T) {
	const command = `set system update-check trusted-key "ecdsa-sha2-nistp384 <base64> ops@example.com"`
	parts := strings.Split(preparedGuideInput(t, "ze-guide-update", command), `"`)
	if len(parts) != 3 || parts[0] != "set system update-check trusted-key " || parts[2] != "" {
		t.Fatal("changed the trusted-key command")
	}
	pub, err := updatesig.ParsePublicKey(parts[1])
	if err != nil || pub.Type() != updatesig.KeyTypeECDSAP384 || pub.Comment() != "ops@example.com" {
		t.Fatal("expected a trusted P-384 update key with the original comment")
	}
}

// VALIDATES: An unsupported update key type fails even with a valid marker.
// PREVENTS: Silently repairing the former Ed25519 example.
func TestSiteGuideUpdateKeyRefusal(t *testing.T) {
	for _, line := range []string{
		"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAA...",
		"ssh-ed25519 <base64>",
		"ecdsa-sha2-nistp384 <base64> <base64>",
	} {
		if got, err := siteExampleInput("ze-guide-update", `trusted-key "`+line+` ops@example.com"`); err == nil || got != "" {
			t.Errorf("accepted invalid update key template %q", line)
		}
	}
}

// VALIDATES: Both migration redactions receive distinct values.
// PREVENTS: Passing migration markers to the configuration validator.
func TestSiteGuideMigration(t *testing.T) {
	const migration = "<<SECRET:pppoe-pppoe0-password>> <<SECRET:user-admin-password>>"
	got := preparedGuideInput(t, "ze-guide-migration", migration)
	values := strings.Fields(got)
	if len(values) != 2 || values[0] == values[1] || strings.Contains(got, "<<") {
		t.Fatal("expected two distinct migration secrets")
	}
}

// VALIDATES: A label must have exactly its documented placeholders.
// PREVENTS: Silently accepting a missing or additional secret.
func TestSiteGuideMarkerRefusal(t *testing.T) {
	for _, tc := range []struct{ label, body string }{
		{"ze-guide-unknown", "system {}"},
		{"ze-guide-migration", "<<SECRET:pppoe-pppoe0-password>>"},
		{"ze-guide-fleet-ca", "MIIB..."},
		{"ze-guide-tacacs", "$9$encrypted-key"},
		{"ze-guide-ospf", "$9$encoded $9$encoded"},
		{"ze-guide-pki", "<name>\n<PEM or base64-DER>"},
		{"ze-guide-tls", strings.Repeat("<PEM or base64-DER>", 3)},
	} {
		if input, err := siteExampleInput(tc.label, tc.body); err == nil || input != "" {
			t.Errorf("%s accepted a changed template", tc.label)
		}
	}
}
