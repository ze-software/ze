// Design: website/AI.md -- validate published examples with their documented prerequisites.
// Related: examplecredentials_test.go checks the material supplied only to the validator.
package site

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// stapleExampleKind is the fence label of an IPsec example whose peer
// authenticates with a certificate (OCSP stapling): the validator supplies
// the certificate names the published excerpt leaves out.
const stapleExampleKind = "ze-staple"

// siteCredentialInput supplies the values the reader must provide. Keep the
// visible settings, including local-id, intact so the real validator sees
// changes to them. The caller must keep the result out of pages and logs.
func siteCredentialInput(kind, body string) (string, error) {
	switch kind {
	case "ze-ospf-ipsec":
		const placeholder = "<64-hex-characters>"
		if strings.Count(body, placeholder) != 1 {
			return "", fmt.Errorf("expected one OSPF authentication key placeholder %q", placeholder)
		}
		var key [32]byte
		if _, err := rand.Read(key[:]); err != nil {
			return "", fmt.Errorf("generate example OSPF authentication key: %w", err)
		}
		return strings.Replace(body, placeholder, hex.EncodeToString(key[:]), 1), nil
	case "ze-wireguard":
		return siteWireGuardInput(body, `private-key "$9$..."`, `preshared-key "$9$..."`, "<base64-32-byte-pubkey>")
	case "ze-home":
		return siteHomeInput(body)
	case "ze-second-round", stapleExampleKind:
		return siteIPsecInput(kind, body)
	default:
		return "", fmt.Errorf("unknown site credential example %q", kind)
	}
}

// Each key in a tunnel gets its own 32 bytes, including the two redactions
// with the same spelling in the site-to-site guide.
func siteWireGuardInput(body string, markers ...string) (string, error) {
	for _, marker := range markers {
		if strings.Count(body, marker) != 1 {
			return "", fmt.Errorf("expected one WireGuard placeholder %q", marker)
		}
		var key [32]byte
		if _, err := rand.Read(key[:]); err != nil {
			return "", fmt.Errorf("generate example WireGuard key: %w", err)
		}
		value := base64.StdEncoding.EncodeToString(key[:])
		if strings.Contains(marker, "$9$...") {
			value = strings.Replace(marker, "$9$...", value, 1)
		}
		body = strings.Replace(body, marker, value, 1)
	}
	return body, nil
}

func siteHomeInput(body string) (string, error) {
	body, err := siteWireGuardInput(body, "<wireguard-private-key>", "<laptop-public-key>",
		"<laptop-preshared-key>", "<phone-public-key>")
	if err != nil {
		return "", err
	}
	identity, err := siteIdentity("CPE-0001")
	if err != nil {
		return "", err
	}
	return strings.NewReplacer(
		"<ca-certificate-der-base64>", identity.ca,
		"<device-certificate-der-base64>", identity.certificate,
		"<device-private-key>", identity.key,
		"<pppoe-password>", "example-only",
	).Replace(body), nil
}

// The two authentication excerpts extend the site-to-site peer in the
// IPsec guide. The reader already has proposals, addresses and a PKI store.
func siteIPsecInput(kind, body string) (string, error) {
	const auth = "authentication {"
	if strings.Count(body, auth) != 1 {
		return "", fmt.Errorf("%s needs a single authentication block", kind)
	}
	const peer = `ike-group site-b-ike; esp-group site-b-esp;
        remote-address 192.0.2.1; local-address 192.0.2.2;
        connection-type initiate;
        `
	body = strings.Replace(body, auth, peer+auth, 1)
	if kind == stapleExampleKind {
		body = strings.Replace(body, auth, auth+`
            certificate ze-device; ca-certificate site-ca;
            server-identity "vpn.example.com";`, 1)
	} else {
		body = strings.ReplaceAll(body, "<secret>", "example-only")
	}
	identity, err := siteIdentity("ze-device.example.com")
	if err != nil {
		return "", err
	}
	var input textbuf.Buffer
	return input.Str(`pki {
    ca site-ca { certificate `).Str(identity.ca).Str(`; }
    certificate ze-device { certificate `).Str(identity.certificate).Str(`; private-key `).Str(identity.key).Str(`; }
}
vpn { ipsec {
    ike-group site-b-ike {
        key-exchange ikev2;
        proposal 1 { encryption aes256gcm; hash sha256; dh-group 14; }
    }
    esp-group site-b-esp {
        proposal 1 { encryption aes256gcm; }
    }
} }
`).Str(body).String(), nil
}

type sitePKI struct {
	ca          string
	certificate string
	key         string
}

// siteIdentity issues a short-lived certificate whose common name matches
// the published IKE identity. Only the device needs a private key in Ze.
func siteIdentity(name string) (sitePKI, error) {
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return sitePKI{}, fmt.Errorf("generate example CA key: %w", err)
	}
	now := time.Now()
	ca := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Ze example CA"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(time.Hour),
		BasicConstraintsValid: true,
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		return sitePKI{}, fmt.Errorf("create example CA: %w", err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return sitePKI{}, fmt.Errorf("generate example device key: %w", err)
	}
	device := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: name},
		DNSNames:     []string{name},
		NotBefore:    ca.NotBefore,
		NotAfter:     ca.NotAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, device, ca, &key.PublicKey, caKey)
	if err != nil {
		return sitePKI{}, fmt.Errorf("create example device certificate: %w", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return sitePKI{}, fmt.Errorf("encode example device key: %w", err)
	}
	encode := base64.StdEncoding.EncodeToString
	return sitePKI{ca: encode(caDER), certificate: encode(der), key: encode(keyDER)}, nil
}
