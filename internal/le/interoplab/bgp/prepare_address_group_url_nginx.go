// Design: docs/architecture/testing/interop.md -- nginx HTTPS peer preparation and per-run IP-SAN TLS generation.
// Related: prepare.go -- invokes prepareNginxPeer when a scenario carries nginx.conf.
// Related: check_address_group_url_nginx.go -- drives conditional GET and refresh assertions against this peer.
package bgp

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	// peerNginx is the nginx HTTPS peer container role and registered image name.
	peerNginx = "nginx"

	// nginxHostNumber is the last octet of the nginx peer container on the lab
	// IPv4 subnet (172.30.0.44 on the default network).
	nginxHostNumber = uint8(44)

	// nginxConfigFile selects the nginx HTTPS peer in scenarioPeers.
	nginxConfigFile = "nginx.conf"
	nginxDropV1File = "drop-v1.txt"
	nginxDropV2File = "drop-v2.txt"

	// nginxTLSCAFile, nginxTLSServerCertFile, and nginxTLSServerKeyFile are
	// written into the per-run rendered scenario directory (removed at cleanup).
	nginxTLSCAFile         = "nginx-ca.crt"
	nginxTLSServerCertFile = "nginx-server.crt"
	nginxTLSServerKeyFile  = "nginx-server.key"

	// nginxHTTPSPort is the TLS port nginx listens on inside the lab container.
	nginxHTTPSPort = "443"

	// nginxZeCAMountPath is where the per-run test CA certificate is mounted
	// inside the Ze container, referenced by SSL_CERT_FILE.
	nginxZeCAMountPath = "/etc/ssl/certs/interop-ca.crt"

	// nginxAccessLogPath is the JSONL access log file nginx writes per request.
	nginxAccessLogPath = "/run/nginx/access.jsonl"

	// nginxListV1Target, nginxListV2Target, and nginxListLivePath are the
	// read-only list mounts and writable served file path inside the nginx container.
	nginxListV1Target = "/etc/nginx/lists/drop-v1.txt"
	nginxListV2Target = "/etc/nginx/lists/drop-v2.txt"
	nginxListLivePath = "/srv/lists/drop.txt"
)

// nginxLabTLS holds the rendered filesystem paths of the per-run CA and server
// TLS material generated for one nginx scenario run.
type nginxLabTLS struct {
	caCert     string
	serverCert string
	serverKey  string
}

// prepareNginxPeer generates an ephemeral CA and IP-SAN leaf certificate for
// the lab subnet's nginx address and returns the prepared nginx PeerConfig
// alongside the CA path to trust in the Ze container.
func prepareNginxPeer(scenario, suffix string, network interoplab.Network) (interoplab.PeerConfig, nginxLabTLS, error) {
	configPath := filepath.Join(scenario, nginxConfigFile)
	v1Path := filepath.Join(scenario, nginxDropV1File)
	v2Path := filepath.Join(scenario, nginxDropV2File)
	if !regularFile(v1Path) {
		return interoplab.PeerConfig{}, nginxLabTLS{}, errors.New("nginx scenario is missing " + nginxDropV1File)
	}
	if !regularFile(v2Path) {
		return interoplab.PeerConfig{}, nginxLabTLS{}, errors.New("nginx scenario is missing " + nginxDropV2File)
	}
	nginxIP := networkHostAddress(network, nginxHostNumber)
	tlsPaths, err := writeNginxLabTLS(scenario, nginxIP)
	if err != nil {
		return interoplab.PeerConfig{}, nginxLabTLS{}, err
	}
	mount := func(source, target string) interoplab.Mount {
		return interoplab.Mount{Source: source, Target: target, ReadOnly: true}
	}
	peer := interoplab.PeerConfig{
		Name:      peerNginx,
		Container: containerName(peerNginx, suffix),
		Image:     peerNginx,
		Host:      nginxHostNumber,
		Mounts: []interoplab.Mount{
			mount(configPath, "/etc/nginx/nginx.conf"),
			mount(v1Path, nginxListV1Target),
			mount(v2Path, nginxListV2Target),
			mount(tlsPaths.serverCert, "/etc/nginx/tls/server.crt"),
			mount(tlsPaths.serverKey, "/etc/nginx/tls/server.key"),
		},
		Ready: listenerReadyProbe([]string{nginxHTTPSPort}),
	}
	return peer, tlsPaths, nil
}

// writeNginxLabTLS creates an ephemeral ECDSA P-256 test CA and a leaf server
// certificate carrying an IP SAN for nginxIP inside scenario.
func writeNginxLabTLS(scenario, nginxIP string) (nginxLabTLS, error) {
	ip := net.ParseIP(nginxIP)
	if ip == nil {
		return nginxLabTLS{}, errors.New("invalid nginx IP address: " + nginxIP)
	}
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nginxLabTLS{}, errors.New("generate nginx lab CA key: " + err.Error())
	}
	now := time.Now().UTC()
	caTemplate := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "ze-interop-nginx-ca"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	if err != nil {
		return nginxLabTLS{}, errors.New("create nginx lab CA cert: " + err.Error())
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		return nginxLabTLS{}, errors.New("parse nginx lab CA cert: " + err.Error())
	}

	serverKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nginxLabTLS{}, errors.New("generate nginx lab server key: " + err.Error())
	}
	serverTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: nginxIP},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{ip},
	}
	serverDER, err := x509.CreateCertificate(rand.Reader, serverTemplate, caCert, &serverKey.PublicKey, caKey)
	if err != nil {
		return nginxLabTLS{}, errors.New("create nginx lab server cert: " + err.Error())
	}
	serverKeyDER, err := x509.MarshalECPrivateKey(serverKey)
	if err != nil {
		return nginxLabTLS{}, errors.New("marshal nginx lab server key: " + err.Error())
	}

	paths := nginxLabTLS{
		caCert:     filepath.Join(scenario, nginxTLSCAFile),
		serverCert: filepath.Join(scenario, nginxTLSServerCertFile),
		serverKey:  filepath.Join(scenario, nginxTLSServerKeyFile),
	}
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	serverCertPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: serverDER})
	serverKeyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: serverKeyDER})

	if err := os.WriteFile(paths.caCert, caPEM, 0o644); err != nil { //nolint:gosec // public test CA certificate mounted into container
		return nginxLabTLS{}, errors.New("write nginx lab CA cert: " + err.Error())
	}
	if err := os.WriteFile(paths.serverCert, serverCertPEM, 0o644); err != nil { //nolint:gosec // public test server certificate mounted into container
		return nginxLabTLS{}, errors.New("write nginx lab server cert: " + err.Error())
	}
	if err := os.WriteFile(paths.serverKey, serverKeyPEM, 0o600); err != nil {
		return nginxLabTLS{}, errors.New("write nginx lab server key: " + err.Error())
	}
	return paths, nil
}
