// Design: docs/contributing/gh-pages.md -- validate security guide excerpts with temporary credentials.
package site

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/crypto/ocsp"
	"golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/component/config/secret"
)

// siteSecurityInput keeps the operator's settings intact. The caller MUST
// send the result only to Ze because it can contain a temporary private key.
func siteSecurityInput(kind, body string) (string, error) {
	if _, err := siteStandaloneExample(body); err != nil {
		return "", err
	}
	const radiusKey = "$9$encrypted-key"
	const appendCommand = `cat >>"$CONFIG_SET" <<EOF`
	switch kind {
	case "ze-security-sha":
		// The excerpt shows the rounds and salt. Supply only the missing
		// 86-character SHA-512 digest so Ze still checks those fields.
		return siteGuideValues(body, "$...", "$"+strings.Repeat(".", 86))
	case "ze-security-password":
		return siteExamplePasswords(body, 1)
	case "ze-security-keys":
		return siteAccountKeys(body)
	case "ze-security-passwords-shell":
		return siteExpandedExample(body, appendCommand, "$ADMIN_HASH", "$NOC_HASH", "$OPERATOR_HASH")
	case "ze-security-key-shell":
		return siteExpandedExample(body, appendCommand, "$ALICE_KEY")
	case "ze-security-users":
		users, err := siteExamplePasswords(body, 3)
		if err != nil {
			return "", err
		}
		return siteExampleInsert(users, `authorization { profile noc { run { default-action deny; } }
profile monitoring { run { default-action deny; } } }`, "system {")
	case "ze-security-login":
		users, err := siteExamplePasswords(body, 2)
		if err != nil {
			return "", err
		}
		users, err = siteExampleSecret(users, radiusKey, 1)
		if err != nil {
			return "", err
		}
		return siteExampleInsert(users, "profile monitoring { run { default-action deny; } }", "system {", "authorization {")
	case "ze-security-profile":
		return "system { authorization { profile example {\n" + body + "\n} } }", nil
	case "ze-security-authorization":
		return "system { authorization {\n" + body + "\n} }", nil
	case "ze-security-radius":
		return siteExampleSecret(body, radiusKey, 1)
	case "ze-security-radius-pair":
		return siteExampleSecret(body, radiusKey, 2)
	case "ze-security-term":
		return `policy { address-group noc { cidr [ 198.51.100.0/24 ]; } }
firewall { backend kernel; table wan { family inet; chain input {
    type filter; hook input; priority 0; policy drop;
` + body + "\n} } }", nil
	case "ze-security-term-set":
		if !strings.Contains(body, "set firewall table filter chain input term no-telnet ") {
			return "", errors.New("expected set commands for the term no-telnet of the chain input")
		}
		return `set interface ethernet uplink mac match a0:36:9f:12:34:56
set firewall backend kernel
set firewall table filter family inet
set firewall table filter chain input type filter
set firewall table filter chain input hook input
set firewall table filter chain input priority 0
set firewall table filter chain input policy accept
set firewall table filter chain input term no-telnet when protocol tcp
set firewall table filter chain input term no-telnet when destination-port 23
set firewall table filter chain input term no-telnet then drop
` + body, nil
	case "ze-security-snat":
		return `firewall { backend kernel; table nat-rules { family ip; chain postrouting {
    type nat; hook postrouting; priority 100; policy accept;
    term pool {
` + body + "\n} } } }", nil
	case "ze-security-groups":
		// These are the five sourced groups from step 1 of Operator Workflow.
		// Their country groups need all five registries, as that step says.
		return `system { rir {
    delegation-source afrinic { url https://ftp.afrinic.net/pub/stats/afrinic/delegated-afrinic-extended-latest; source-address auto; }
    delegation-source apnic { url https://ftp.apnic.net/pub/stats/apnic/delegated-apnic-extended-latest; source-address auto; }
    delegation-source arin { url https://ftp.arin.net/pub/stats/arin/delegated-arin-extended-latest; source-address auto; }
    delegation-source lacnic { url https://ftp.lacnic.net/pub/stats/lacnic/delegated-lacnic-extended-latest; source-address auto; }
    delegation-source ripencc { url https://ftp.ripe.net/pub/stats/ripencc/delegated-ripencc-extended-latest; source-address auto; }
} }
policy {
    address-group drop-list { url https://lists.example.net/drop.txt; source-address auto; }
    address-group cdn { dns [ api.example.com cdn.example.com ]; }
    address-group home { country [ NL BE ]; }
    address-group abroad { country [ US ]; }
    address-group outside-home { country [ NL ]; invert yes; }
}
` + body, nil
	case "ze-security-wireguard":
		return siteWireGuardInput(body, "<base64-key>")
	case "ze-security-interface":
		return "interface {\n" + body + "\n}", nil
	case "ze-security-lan":
		return `interface {
    ethernet eth2 { }
    pppoe-client pppoe0 {
        source-interface eth2;
        authentication { username user@isp.example; password "` + rand.Text() + `"; }
        ipv6 { enabled true; dhcpv6 { enabled true; pd { length 56; } } }
    }
}
` + body, nil
	case "ze-security-psk":
		return siteExampleSecret(body, "$9$encoded", 1)
	case "ze-security-peer-set":
		return siteIPsecSet(body)
	case "ze-security-df":
		return sitePeerExcerpt(body, "branch", "local-address 198.51.100.2;"+sitePeerAuth())
	case "ze-security-selectors":
		return sitePeerExcerpt(body, "branch-1", sitePeerAddresses+sitePeerAuth())
	case "ze-security-vti":
		return sitePeerExcerpt(body, "hq", sitePeerAddresses+sitePeerAuth())
	case "ze-security-transport":
		return sitePeerExcerpt(body, "host-1", "local-address 10.0.0.3; remote-address 10.0.0.4;"+sitePeerAuth())
	case "ze-security-initiator":
		id, err := siteIdentity("ze-client.example.com")
		if err != nil {
			return "", err
		}
		input := `pki {
    ca corp-root { certificate ` + id.ca + `; }
    certificate ze-client { certificate ` + id.certificate + "; private-key " + id.key + "; }\n}\n"
		return sitePeerExcerpt(input+body, "hq", "local-address 198.51.100.2;")
	case siteCertExample, siteCRLExample, siteOCSPExample, siteResponderExample:
		return siteIPsecCertificates(kind, body)
	default:
		return "", fmt.Errorf("unknown security example label %q", kind)
	}
}

func siteExamplePasswords(body string, count int) (string, error) {
	values := make([]string, count)
	for i := range values {
		hash, err := bcrypt.GenerateFromPassword([]byte(rand.Text()), bcrypt.DefaultCost)
		if err != nil {
			return "", fmt.Errorf("generate example password hash: %w", err)
		}
		values[i] = string(hash)
	}
	return siteGuideValues(body, "$2a$10$...", values...)
}

func siteExampleSecret(body, marker string, count int) (string, error) {
	values := make([]string, count)
	for i := range values {
		value, err := secret.Encode(rand.Text())
		if err != nil {
			return "", fmt.Errorf("encode example shared secret: %w", err)
		}
		values[i] = value
	}
	return siteGuideValues(body, marker, values...)
}

func siteAccountKeys(body string) (string, error) {
	body, err := siteExamplePasswords(body, 1)
	if err != nil {
		return "", err
	}
	laptop, err := siteEd25519PublicKey()
	if err != nil {
		return "", err
	}
	body, err = siteGuideValues(body, "AAAAC3NzaC1lZDI1NTE5AAAAIGtK...", laptop)
	if err != nil {
		return "", err
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", fmt.Errorf("generate example RSA key: %w", err)
	}
	workstation, err := siteSSHPublicKey(&key.PublicKey)
	if err != nil {
		return "", err
	}
	return siteGuideValues(body, "AAAAB3NzaC1yc2EAAAADAQABAAAB...", workstation)
}

func siteEd25519PublicKey() (string, error) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", fmt.Errorf("generate example Ed25519 key: %w", err)
	}
	return siteSSHPublicKey(pub)
}

func siteSSHPublicKey(key crypto.PublicKey) (string, error) {
	pub, err := ssh.NewPublicKey(key)
	if err != nil {
		return "", fmt.Errorf("encode example SSH public key: %w", err)
	}
	return base64.StdEncoding.EncodeToString(pub.Marshal()), nil
}

const sitePeerAddresses = "local-address 198.51.100.2; remote-address 198.51.100.1;"

func sitePeerAuth() string {
	return `authentication { mode pre-shared-secret; pre-shared-secret "` + rand.Text() + `"; }`
}

// The address groups or interfaces in some examples precede the peer.
func sitePeerExcerpt(body, name, settings string) (string, error) {
	header := "peer " + name + " {"
	if strings.Count(body, header) != 1 {
		return "", fmt.Errorf("expected one IPsec peer block opening with %q", header)
	}
	before, _, _ := strings.Cut(body, header)
	line := strings.TrimSpace(before[strings.LastIndexByte(before, '\n')+1:])
	switch line {
	case "", "vpn ipsec site-to-site", "vpn { ipsec { site-to-site {":
		// The guide uses both nested and compact paths to the peer.
	default:
		return "", fmt.Errorf("expected %q at the start of a peer declaration", header)
	}
	peer, err := siteExampleInsert(body[len(before):], "ike-group site-b-ike; esp-group site-b-esp;\n"+settings, header)
	if err != nil {
		return "", err
	}
	return siteIPsecProposals + before + peer, nil
}

// siteIPsecSetPeers are the peers of the guides whose set commands siteIPsecSet completes.
var siteIPsecSetPeers = []string{"branch", "spoke-a", "head-office"}

// siteIPsecSet gives the peer that the set commands of body add to the settings that the
// reader gave it before. Ze reads either a sequence of set commands or a hierarchical
// configuration, so the settings are set commands too.
func siteIPsecSet(body string) (string, error) {
	const peerPath = "set vpn ipsec site-to-site peer "
	for _, name := range siteIPsecSetPeers {
		if !strings.Contains("\n"+body, "\n"+peerPath+name+" ") {
			continue
		}
		peer := peerPath + name + " "
		return `set vpn ipsec ike-group site-b-ike key-exchange ikev2
set vpn ipsec ike-group site-b-ike proposal 1 encryption aes256gcm
set vpn ipsec ike-group site-b-ike proposal 1 hash sha256
set vpn ipsec ike-group site-b-ike proposal 1 dh-group 14
set vpn ipsec esp-group site-b-esp proposal 1 encryption aes256gcm
` + peer + "ike-group site-b-ike\n" +
			peer + "esp-group site-b-esp\n" +
			peer + "local-address 198.51.100.2\n" +
			peer + "remote-address 198.51.100.1\n" +
			peer + "authentication mode pre-shared-secret\n" +
			peer + "authentication pre-shared-secret " + rand.Text() + "\n" + body, nil
	}
	return "", errors.New("expected set commands for an IPsec peer of the guides: " + strings.Join(siteIPsecSetPeers, ", "))
}

const (
	siteCertExample      = "ze-security-x509"
	siteCRLExample       = "ze-security-crl"
	siteOCSPExample      = "ze-security-ocsp"
	siteResponderExample = "ze-security-responder"
)

func siteIPsecCertificates(kind, body string) (string, error) {
	id, err := siteIdentityChain("vpn.example.com", nil, kind != siteCertExample, kind == siteResponderExample)
	if err != nil {
		return "", err
	}
	ca := [2]string{"<ca-certificate-der-base64>", id.ca}
	crl := [2]string{"<ca-crl-der-base64>", id.crl}
	device := [2]string{"<device-certificate-der-base64>", id.certificate}
	key := [2]string{"<device-private-key>", id.key}
	var replacements [][2]string
	switch kind {
	case siteCertExample:
		replacements = [][2]string{ca, device, key}
	case siteCRLExample:
		replacements = [][2]string{ca, crl}
	case siteOCSPExample:
		replacements = [][2]string{ca, device, key, {"<ocsp-response-der-base64>", id.ocsp}}
	case siteResponderExample:
		replacements = [][2]string{ca, crl,
			{"<intermediate-certificate-der-base64>", id.intermediate},
			{"<intermediate-crl-der-base64>", id.intermediateCRL},
		}
		server := "certificate ze-server { certificate " + id.certificate + "; private-key " + id.key + "; }"
		body, err = siteExampleInsert(body, server, "pki {")
		if err != nil {
			return "", err
		}
		body, err = sitePeerExcerpt(body, "branch", sitePeerAddresses)
		if err != nil {
			return "", err
		}
	default:
		return "", fmt.Errorf("unknown certificate example %q", kind)
	}
	for _, pair := range replacements {
		body, err = siteGuideValues(body, pair[0], pair[1])
		if err != nil {
			return "", err
		}
	}
	return body, nil
}

// Issue both status records from the same in-memory issuer as the certificate.
func siteRevocationData(issuer *x509.Certificate, key *ecdsa.PrivateKey, der []byte) (string, string, error) {
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return "", "", fmt.Errorf("parse example certificate: %w", err)
	}
	now := time.Now()
	crl, err := x509.CreateRevocationList(rand.Reader, &x509.RevocationList{
		Number:     big.NewInt(1),
		ThisUpdate: now.Add(-time.Minute),
		NextUpdate: now.Add(time.Hour),
	}, issuer, key)
	if err != nil {
		return "", "", fmt.Errorf("create example revocation list: %w", err)
	}
	response, err := ocsp.CreateResponse(issuer, issuer, ocsp.Response{
		Status:       ocsp.Good,
		SerialNumber: cert.SerialNumber,
		ThisUpdate:   now.Add(-time.Minute),
		NextUpdate:   now.Add(time.Hour),
	}, key)
	if err != nil {
		return "", "", fmt.Errorf("create example OCSP response: %w", err)
	}
	encode := base64.StdEncoding.EncodeToString
	return encode(crl), encode(response), nil
}
