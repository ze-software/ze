// Design: docs/contributing/gh-pages.md -- the credentials and references omitted from guide examples.
package site

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"

	"github.com/ze-software/ze/internal/component/config/secret"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/updatesig"
)

// siteGuideInput supplies only explicit redactions and prerequisites. Ze
// validates the reader's configuration, including all references by name.
func siteGuideInput(kind, body string) (string, error) {
	switch kind {
	case "ze-guide-password":
		return siteExamplePasswords(body, 1)
	case "ze-guide-ospf":
		return siteExampleSecret(body, "$9$encoded", 1)
	case "ze-guide-tacacs":
		return siteExampleSecret(body, "$9$encrypted-key", 2)
	case "ze-guide-update":
		// Leave the command, key type and comment for Ze to validate.
		const marker = "<base64>"
		if !strings.Contains(body, `"`+updatesig.KeyTypeECDSAP384+" "+marker) {
			return "", errors.New("expected a quoted ecdsa-sha2-nistp384 update key with a <base64> placeholder")
		}
		key, _, err := updatesig.GenerateKey()
		if err != nil {
			return "", fmt.Errorf("generate an example update key: %w", err)
		}
		return siteGuideValues(body, marker, base64.StdEncoding.EncodeToString(key.WireBlob()))
	case "ze-guide-migration":
		input, err := siteGuideValues(body, "<<SECRET:pppoe-pppoe0-password>>", rand.Text())
		if err != nil {
			return "", err
		}
		return siteGuideValues(input, "<<SECRET:user-admin-password>>", rand.Text())
	case "ze-guide-pki", "ze-guide-tls":
		return siteGuideChain(kind, body)
	case "ze-guide-lan":
		return siteGuideDevice(body, "corp-ca", "lan")
	case "ze-guide-ipsec":
		return siteGuideDevice(siteGuideInterfaces+body, "exa-vpn-ca", "EXAFO000000400")
	case "ze-guide-hub", "ze-guide-fleet-ca":
		return siteGuideHub(kind, body)
	default:
		return "", fmt.Errorf("unknown Ze guide example label %q", kind)
	}
}

// Repeated placeholders are filled in the template's order. Refuse a
// missing or additional occurrence before substituting any credential.
func siteGuideValues(body, marker string, values ...string) (string, error) {
	if strings.Count(body, marker) != len(values) {
		return "", fmt.Errorf("expected %d occurrences of the example placeholder %q", len(values), marker)
	}
	for _, value := range values {
		body = strings.Replace(body, marker, value, 1)
	}
	return body, nil
}

// Both examples name the root, device and intermediate in that order.
// The generic PKI example also abbreviates both names and the encoded key.
func siteGuideChain(kind, body string) (string, error) {
	identity, err := siteIdentityChain("lan", nil, false, true)
	if err != nil {
		return "", err
	}
	const marker = "<PEM or base64-DER>"
	if kind == "ze-guide-tls" {
		return siteGuideValues(body, marker, identity.ca, identity.certificate, identity.intermediate, identity.key)
	}
	input, err := siteGuideValues(body, "<name>", "corp-ca", "lan")
	if err != nil {
		return "", err
	}
	input, err = siteGuideValues(input, marker, identity.ca, identity.certificate, identity.intermediate)
	if err != nil {
		return "", err
	}
	encoded, err := secret.Encode(identity.key)
	if err != nil {
		return "", fmt.Errorf("encode the example private key: %w", err)
	}
	return siteGuideValues(input, "$9$...", encoded)
}

// The site-to-site example assumes these two interfaces already exist.
const siteGuideInterfaces = `interface {
    ethernet eth2 {}
    pppoe-client pppoe0 {
        source-interface eth2;
        authentication { username subscriber; password example-only; }
    }
    xfrm vti0 { if-id 7; }
}
`

func siteGuideDevice(body, ca, device string) (string, error) {
	identity, err := siteIdentity(device)
	if err != nil {
		return "", err
	}
	var config textbuf.Buffer
	config.Str("pki { ca ").Str(ca).Str(" { certificate ").Str(identity.ca)
	config.Str("; } certificate ").Str(device).Str(" { certificate ").Str(identity.certificate)
	config.Str("; private-key ").Str(identity.key).Str("; } }\n").Str(body)
	return config.String(), nil
}

func siteGuideHub(kind, body string) (string, error) {
	identity, err := siteIdentity("hub")
	if err != nil {
		return "", err
	}
	if kind == "ze-guide-hub" {
		return "pki { ca central-hub-root { certificate " + identity.ca + "; } }\n" + body, nil
	}
	// The fleet page shows a multiline PEM value, including its delimiters.
	der, err := base64.StdEncoding.DecodeString(identity.ca)
	if err != nil {
		return "", fmt.Errorf("decode the example hub CA: %w", err)
	}
	certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	const marker = "-----BEGIN CERTIFICATE-----\nMIIB...\n-----END CERTIFICATE-----"
	return siteGuideValues(body, marker, strings.TrimSpace(string(certificate)))
}
