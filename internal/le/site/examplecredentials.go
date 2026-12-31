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
	"net"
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
		markers := []string{`private-key "$9$..."`, "<base64-32-byte-pubkey>"}
		// A preshared key is optional, and VPP refuses one.
		if psk := `preshared-key "$9$..."`; strings.Contains(body, psk) {
			markers = append(markers, psk)
		}
		return siteWireGuardInput(body, markers...)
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
`).Str(siteIPsecProposals).Str(body).String(), nil
}

const siteIPsecProposals = `vpn { ipsec {
    ike-group site-b-ike {
        key-exchange ikev2;
        proposal 1 { encryption aes256gcm; hash sha256; dh-group 14; }
    }
    esp-group site-b-esp {
        proposal 1 { encryption aes256gcm; }
    }
} }
`

type sitePKI struct {
	ca              string
	intermediate    string
	certificate     string
	key             string
	crl             string
	intermediateCRL string
	ocsp            string
}

// siteIdentity issues a short-lived certificate whose common name matches
// the published IKE identity. Only the device needs a private key in Ze.
func siteIdentity(name string) (sitePKI, error) {
	return siteIssuedIdentity(name, nil, false)
}

// RTR authenticates a source address. IPsec examples that discuss revocation
// also need a CRL and an OCSP response issued by the same in-memory CA.
func siteIssuedIdentity(name string, addresses []net.IP, revocation bool) (sitePKI, error) {
	return siteIdentityChain(name, addresses, revocation, false)
}

// A template with an intermediate needs a real issuing CA between the
// trusted root and the device. Each issuer signs its own revocation list.
func siteIdentityChain(name string, addresses []net.IP, revocation, intermediate bool) (sitePKI, error) {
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
	if revocation {
		ca.KeyUsage |= x509.KeyUsageCRLSign
	}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		return sitePKI{}, fmt.Errorf("create example CA: %w", err)
	}
	issuer, err := x509.ParseCertificate(caDER)
	if err != nil {
		return sitePKI{}, fmt.Errorf("parse example CA: %w", err)
	}
	encode := base64.StdEncoding.EncodeToString
	identity := sitePKI{ca: encode(caDER)}
	if intermediate {
		interKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return sitePKI{}, fmt.Errorf("generate example intermediate key: %w", err)
		}
		ca.SerialNumber = big.NewInt(3)
		ca.Subject.CommonName = "Ze example intermediate"
		interDER, err := x509.CreateCertificate(rand.Reader, ca, issuer, &interKey.PublicKey, caKey)
		if err != nil {
			return sitePKI{}, fmt.Errorf("create example intermediate: %w", err)
		}
		identity.intermediate = encode(interDER)
		if revocation {
			identity.crl, _, err = siteRevocationData(issuer, caKey, interDER)
			if err != nil {
				return sitePKI{}, err
			}
		}
		issuer, err = x509.ParseCertificate(interDER)
		if err != nil {
			return sitePKI{}, fmt.Errorf("parse example intermediate: %w", err)
		}
		caKey = interKey
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return sitePKI{}, fmt.Errorf("generate example device key: %w", err)
	}
	device := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: name},
		DNSNames:     []string{name},
		IPAddresses:  addresses,
		NotBefore:    ca.NotBefore,
		NotAfter:     ca.NotAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, device, issuer, &key.PublicKey, caKey)
	if err != nil {
		return sitePKI{}, fmt.Errorf("create example device certificate: %w", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return sitePKI{}, fmt.Errorf("encode example device key: %w", err)
	}
	identity.certificate = encode(der)
	identity.key = encode(keyDER)
	if revocation {
		crl, ocsp, err := siteRevocationData(issuer, caKey, der)
		if err != nil {
			return sitePKI{}, err
		}
		identity.ocsp = ocsp
		if intermediate {
			identity.intermediateCRL = crl
		} else {
			identity.crl = crl
		}
	}
	return identity, nil
}
