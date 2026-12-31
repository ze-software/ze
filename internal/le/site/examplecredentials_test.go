// Design: website/AI.md -- published redactions get throwaway validation inputs.
// Related: examplecredentials.go supplies the reader's credentials and peer context.
package site

import (
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/base64"
	"strings"
	"testing"
)

// VALIDATES: the router article gets a matching certificate and device key.
// PREVENTS: replacing the published local-id to make a canned certificate fit.
func TestSiteCredentialInputHome(t *testing.T) {
	const body = `local-id CPE-0001
<ca-certificate-der-base64>
<device-certificate-der-base64>
<device-private-key>
<wireguard-private-key>
<laptop-public-key>
<laptop-preshared-key>
<phone-public-key>
<pppoe-password>`
	got, err := siteCredentialInput("ze-home", body)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(got, "\n")
	if len(lines) != 9 || lines[0] != "local-id CPE-0001" || strings.Contains(got, "<") {
		t.Fatal("expected the original identity and eight substituted credentials")
	}
	decode := func(line string) []byte {
		der, decodeErr := base64.StdEncoding.DecodeString(line)
		if decodeErr != nil {
			t.Fatal(decodeErr)
		}
		return der
	}
	ca, err := x509.ParseCertificate(decode(lines[1]))
	if err != nil {
		t.Fatal(err)
	}
	device, err := x509.ParseCertificate(decode(lines[2]))
	if err != nil {
		t.Fatal(err)
	}
	if device.Subject.CommonName != "CPE-0001" {
		t.Fatal("device certificate does not match the router's IKE identity")
	}
	if err := device.CheckSignatureFrom(ca); err != nil {
		t.Fatal(err)
	}
	key, err := x509.ParsePKCS8PrivateKey(decode(lines[3]))
	if err != nil {
		t.Fatal(err)
	}
	private, ok := key.(*ecdsa.PrivateKey)
	if !ok || !private.PublicKey.Equal(device.PublicKey) {
		t.Fatal("device key and certificate do not match")
	}
	checkSiteWireGuardKeys(t, lines[4:8])
}

// VALIDATES: each WireGuard value has the right size and its own key.
// PREVENTS: one global substitution for both identically redacted secrets.
func TestSiteCredentialInputWireGuard(t *testing.T) {
	const body = `private-key "$9$...";
public-key "<base64-32-byte-pubkey>";
preshared-key "$9$...";`
	got, err := siteCredentialInput("ze-wireguard", body)
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Split(got, `"`)
	if len(fields) != 7 || fields[0] != "private-key " || fields[2] != ";\npublic-key " ||
		fields[4] != ";\npreshared-key " || fields[6] != ";" {
		t.Fatal("WireGuard setting names or delimiters changed")
	}
	checkSiteWireGuardKeys(t, []string{fields[1], fields[3], fields[5]})
}

// VALIDATES: an example without a preshared key, which VPP refuses, gets its two
// keys, and one that shows two preshared keys is still refused.
// PREVENTS: a WireGuard example for VPP that has to show a setting VPP refuses.
func TestSiteCredentialInputWireGuardWithoutPresharedKey(t *testing.T) {
	const keys = `private-key "$9$...";
public-key "<base64-32-byte-pubkey>";`
	got, err := siteCredentialInput("ze-wireguard", keys)
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Split(got, `"`)
	if len(fields) != 5 {
		t.Fatal("WireGuard setting names or delimiters changed")
	}
	checkSiteWireGuardKeys(t, []string{fields[1], fields[3]})
	const psk = "\npreshared-key \"$9$...\";"
	if _, err := siteCredentialInput("ze-wireguard", keys+psk+psk); err == nil {
		t.Error("an example with two preshared keys was accepted")
	}
}

func checkSiteWireGuardKeys(t *testing.T, keys []string) {
	t.Helper()
	seen := make(map[string]bool)
	for _, key := range keys {
		decoded, err := base64.StdEncoding.DecodeString(key)
		if err != nil || len(decoded) != 32 || seen[key] {
			t.Fatal("expected distinct base64-encoded 32-byte WireGuard values")
		}
		seen[key] = true
	}
}

// VALIDATES: the validator gets the peer context omitted from both excerpts.
// PREVENTS: silently repairing a misspelled option or an incorrect identity.
func TestSiteCredentialInputIPsec(t *testing.T) {
	for _, tc := range []struct {
		kind string
		body string
		want string
	}{
		{"ze-second-round", "authentication { local-id wrong; pre-shared-secret <secret>; }", "local-id wrong; pre-shared-secret example-only;"},
		{"ze-staple", "authentication { mode eap-tls; bad-setting true; }", "mode eap-tls; bad-setting true;"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			got, err := siteCredentialInput(tc.kind, tc.body)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{tc.want, "ca site-ca {", "certificate ze-device {", "ike-group site-b-ike;", "esp-group site-b-esp;"} {
				if !strings.Contains(got, want) {
					t.Errorf("validator input missing %q", want)
				}
			}
			if strings.Contains(got, "server-identity") != (tc.kind == "ze-staple") {
				t.Error("server identity belongs only to the EAP-TLS example")
			}
		})
	}
}

// VALIDATES: a changed excerpt fails when its insertion point disappears.
// PREVENTS: submitting a wrapper on its own after the example is deleted.
func TestSiteCredentialInputRefusesMissingContext(t *testing.T) {
	for _, kind := range []string{"ze-home", "ze-wireguard", "ze-second-round", "ze-staple", "unexpected"} {
		if _, err := siteCredentialInput(kind, ""); err == nil {
			t.Errorf("%s accepted an empty input", kind)
		}
	}
}

// VALIDATES: only the documented authentication key is substituted.
func TestSiteCredentialInputOSPF(t *testing.T) {
	got, err := siteCredentialInput("ze-ospf-ipsec", "key <64-hex-characters>")
	if err != nil || !strings.HasPrefix(got, "key ") || len(got) != len("key ")+64 {
		t.Fatalf("unexpected key format: %v", err)
	}
	if _, err := siteCredentialInput("ze-ospf-ipsec", "key broken"); err == nil {
		t.Fatal("replaced a broken key")
	}
}
