// Design: docs/architecture/web-interface.md -- self-signed TLS certificate helpers

// Package selfcert generates and persists self-signed HTTPS certificates for
// local Ze services.
package selfcert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"time"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// PEMPair holds one PEM-encoded certificate (or chain) and its private key.
type PEMPair struct {
	CertPEM []byte
	KeyPEM  []byte
}

// CertStore abstracts certificate persistence.
//
// Implementations store PEM-encoded certificate and key data in zefs, the local
// filesystem, or another caller-owned backend.
type CertStore interface {
	// ReadCert returns the stored certificate PEM data.
	// Returns an error if no certificate has been stored.
	ReadCert() ([]byte, error)

	// ReadKey returns the stored private key PEM data.
	// Returns an error if no key has been stored.
	ReadKey() ([]byte, error)

	// WriteCert stores the certificate PEM data.
	// Permissions are handled by the store implementation.
	WriteCert(data []byte) error

	// WriteKey stores the private key PEM data.
	// The store MUST restrict read access to the owning process.
	WriteKey(data []byte) error

	// Exists returns true if both certificate and key are present in the store.
	Exists() bool
}

// certValidityDuration is the lifetime of generated self-signed certificates.
const certValidityDuration = 365 * 24 * time.Hour

var certLogger = slogutil.Logger("web.server")

// generateWebCert creates a self-signed ECDSA P-384 certificate suitable for
// local HTTPS access. The certificate includes SANs for localhost, 127.0.0.1,
// and ::1.
func generateWebCert() (certPEM, keyPEM []byte, err error) {
	return GenerateWebCertWithNames("", nil, 0)
}

// GenerateWebCertWithAddr creates a self-signed ECDSA P-384 certificate with
// SANs for localhost, 127.0.0.1, ::1, and the host portion of listenAddr (if it
// parses as a valid IP not already covered by the defaults).
func GenerateWebCertWithAddr(listenAddr string) (certPEM, keyPEM []byte, err error) {
	if listenAddr == "" {
		return generateWebCert()
	}
	return GenerateWebCertWithNames(listenAddr, nil, 0)
}

// GenerateWebCertWithNames creates a self-signed ECDSA P-384 certificate with
// SANs for localhost, 127.0.0.1, ::1, the host portion of listenAddr, and any
// extra DNS names provided. Extra names that parse as IPs are added as IP SANs
// instead of DNS SANs. A zero validity uses the default one-year lifetime.
func GenerateWebCertWithNames(listenAddr string, extraNames []string, validity time.Duration) (certPEM, keyPEM []byte, err error) {
	return GenerateWebCertInInstance(networkinstance.DefaultScope(), listenAddr, extraNames, validity)
}

// GenerateWebCertInInstance creates a self-signed ECDSA P-384 certificate whose
// SANs are scoped to the network instance scope (WebCertHostsInInstance).
// Default-instance certificates match GenerateWebCertWithNames identically;
// named-instance certificates name only the addresses of that instance and none
// of the default instance's addresses.
func GenerateWebCertInInstance(scope networkinstance.Scope, listenAddr string, extraNames []string, validity time.Duration) (certPEM, keyPEM []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("generate ECDSA key: %w", err)
	}

	// RFC 5280 Section 4.1.2.2: "The serial number MUST be a positive integer
	// assigned by the CA to each certificate."
	// rand.Int draws from [0, max), so the draw is from one below 2^128 and one
	// is added: the serial is in [1, 2^128 - 1], never zero.
	one := big.NewInt(1)
	serialMax := new(big.Int).Lsh(one, 128)
	serialMax.Sub(serialMax, one)
	serialNumber, err := rand.Int(rand.Reader, serialMax)
	if err != nil {
		return nil, nil, fmt.Errorf("generate serial number: %w", err)
	}
	serialNumber.Add(serialNumber, one)

	if validity <= 0 {
		validity = certValidityDuration
	}

	now := time.Now()
	template := x509.Certificate{
		SerialNumber:          serialNumber,
		NotBefore:             now,
		NotAfter:              now.Add(validity),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}

	// A host that parses as an IP address becomes an IP SAN, and every other
	// host a DNS SAN.
	for _, host := range WebCertHostsInInstance(scope, listenAddr, extraNames) {
		if ip := net.ParseIP(host); ip != nil {
			template.IPAddresses = append(template.IPAddresses, ip)
			continue
		}
		template.DNSNames = append(template.DNSNames, host)
	}

	certDER, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		return nil, nil, fmt.Errorf("create certificate: %w", err)
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})

	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal private key: %w", err)
	}
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	return certPEM, keyPEM, nil
}

// WebCertHosts returns the subject alternative names a Ze web certificate
// carries in the default network instance: localhost and the two loopback
// addresses, the host part of listenAddr, and every extra name the caller
// names. It is the one declaration of that set. GenerateWebCertWithNames builds
// its own template from it, and the appliance build host passes it to the
// certificate authority, so a self-signed leaf and an issued one identify the
// same listener.
//
// Listening on the unspecified address expands to the default-instance
// interface addresses of the machine this call runs on, so a client that
// reaches the listener by any of them still verifies the name.
func WebCertHosts(listenAddr string, extraNames []string) []string {
	return WebCertHostsInInstance(networkinstance.DefaultScope(), listenAddr, extraNames)
}

// WebCertHostsInInstance returns the subject alternative names a Ze web or
// looking-glass self-signed certificate carries for a listener in scope.
//
// For the default network instance, it includes localhost, 127.0.0.1, ::1, and
// for an unspecified listen address every non-loopback unicast IP on UP
// interfaces of the default instance.
//
// For a named network instance, it omits the default instance's loopback and
// interface addresses and expands an unspecified listen address strictly to
// non-loopback unicast IPs on UP member interfaces of that named instance.
// If no IP or DNS name is collected for a named instance, "localhost" is added
// as a DNS SAN fallback so the generated certificate remains RFC 5280 compliant.
func WebCertHostsInInstance(scope networkinstance.Scope, listenAddr string, extraNames []string) []string {
	if scope.Validate() != nil {
		scope = networkinstance.DefaultScope()
	}

	hosts := make([]string, 0, len(extraNames)+4)
	if scope.IsDefault() {
		hosts = append(hosts, "localhost", net.IPv4(127, 0, 0, 1).String(), net.IPv6loopback.String())
	}

	if listenAddr != "" {
		host, _, splitErr := net.SplitHostPort(listenAddr)
		if splitErr != nil {
			host = listenAddr
		}
		if ip := net.ParseIP(host); ip != nil && !ip.IsLoopback() {
			if ip.IsUnspecified() {
				own, err := interfaceHostsInInstance(scope)
				if err != nil {
					certLogger.Warn("the self-signed certificate does not name the addresses of this machine, because they cannot be listed, so a client that connects to one of them cannot verify it",
						"error", err,
						"network-instance", scope.Name(),
						"fix", "check that these answer without an error: ip link show; ip rule show. Until then, connect by a name or an address the certificate holds")
				}
				hosts = append(hosts, own...)
			} else {
				hosts = append(hosts, ip.String())
			}
		}
	}

	hosts = append(hosts, extraNames...)
	if len(hosts) == 0 {
		hosts = append(hosts, "localhost")
	}
	return hosts
}

// hostInterface is a minimal snapshot of one network interface for SAN
// discovery, decoupled from net.Interface so unit tests can supply
// deterministic interface sets on any OS.
type hostInterface struct {
	Index    int
	Up       bool
	Loopback bool
	Addrs    []net.IP
}

// hostInterfacesReader reads host interfaces and their VRF instance ownership.
// Replaced only by unit tests in this package.
var hostInterfacesReader = defaultHostInterfacesReader

func defaultHostInterfacesReader() ([]hostInterface, map[int]string, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, nil, err
	}
	instances, err := vrfnet.InstanceLinkNames()
	if err != nil {
		return nil, nil, err
	}
	out := make([]hostInterface, 0, len(ifaces))
	for _, iface := range ifaces {
		hi := hostInterface{
			Index:    iface.Index,
			Up:       iface.Flags&net.FlagUp != 0,
			Loopback: iface.Flags&net.FlagLoopback != 0,
		}
		if hi.Up && !hi.Loopback {
			if addrs, addrErr := iface.Addrs(); addrErr == nil {
				for _, addr := range addrs {
					if ipNet, ok := addr.(*net.IPNet); ok {
						hi.Addrs = append(hi.Addrs, ipNet.IP)
					}
				}
			}
		}
		out = append(out, hi)
	}
	return out, instances, nil
}

// interfaceHostsInInstance returns every non-loopback unicast IP of this
// machine's interfaces belonging to scope. For the default network instance it
// skips every link that belongs to a named instance; for a named instance it
// returns only the addresses of links belonging to that named instance.
func interfaceHostsInInstance(scope networkinstance.Scope) ([]string, error) {
	ifaces, instances, err := hostInterfacesReader()
	if err != nil {
		return nil, err
	}

	wantDefault := scope.IsDefault()
	wantName := scope.Name()
	var hosts []string
	for _, iface := range ifaces {
		if !iface.Up {
			continue
		}
		if iface.Loopback {
			continue
		}
		owner, isNamed := instances[iface.Index]
		if wantDefault {
			if isNamed {
				continue
			}
		} else {
			if !isNamed {
				continue
			}
			if owner != wantName {
				continue
			}
		}
		for _, ip := range iface.Addrs {
			if ip.IsLoopback() {
				continue
			}
			if ip.IsLinkLocalUnicast() {
				continue
			}
			hosts = append(hosts, ip.String())
		}
	}
	return hosts, nil
}

// DefaultCurvePreferences returns Ze's preferred TLS key-exchange group order:
// NIST P-384 + ML-KEM-1024 first, then X25519 + ML-KEM-768, then classical
// P-384 and P-521 ahead of 256-bit fallbacks.
func DefaultCurvePreferences() []tls.CurveID {
	return []tls.CurveID{
		tls.SecP384r1MLKEM1024,
		tls.X25519MLKEM768,
		tls.CurveP384,
		tls.CurveP521,
		tls.X25519,
		tls.CurveP256,
	}
}

// NewTLSConfig creates a tls.Config from PEM-encoded certificate and key data.
// The config enforces TLS 1.2 as the minimum version and sets Ze's default
// post-quantum and P-384-first key-exchange group preferences.
func NewTLSConfig(certPEM, keyPEM []byte) (*tls.Config, error) {
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("parse TLS key pair: %w", err)
	}

	return &tls.Config{
		Certificates:     []tls.Certificate{cert},
		MinVersion:       tls.VersionTLS12,
		CurvePreferences: DefaultCurvePreferences(),
	}, nil
}

// LoadOrGenerateCert retrieves existing TLS material from the store, or
// generates a new self-signed certificate for the default network instance and
// persists it. The listenAddr is used to add an extra SAN for the configured
// listen address.
func LoadOrGenerateCert(store CertStore, listenAddr string) (certPEM, keyPEM []byte, err error) {
	return LoadOrGenerateCertInInstance(store, networkinstance.DefaultScope(), listenAddr)
}

// LoadOrGenerateCertInInstance retrieves existing TLS material from store, or
// generates a new self-signed certificate scoped to scope and persists it.
func LoadOrGenerateCertInInstance(store CertStore, scope networkinstance.Scope, listenAddr string) (certPEM, keyPEM []byte, err error) {
	if store.Exists() {
		certPEM, err = store.ReadCert()
		if err != nil {
			return nil, nil, fmt.Errorf("load certificate from store: %w", err)
		}
		keyPEM, err = store.ReadKey()
		if err != nil {
			return nil, nil, fmt.Errorf("load key from store: %w", err)
		}
		certLogger.Info("loaded TLS certificate from store", "network-instance", scope.Name())
		return certPEM, keyPEM, nil
	}

	certPEM, keyPEM, err = GenerateWebCertInInstance(scope, listenAddr, nil, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("generate self-signed certificate: %w", err)
	}

	if writeErr := store.WriteCert(certPEM); writeErr != nil {
		return nil, nil, fmt.Errorf("store certificate: %w", writeErr)
	}
	// Note: if WriteKey fails after WriteCert succeeds, the store may contain an
	// orphaned certificate. The next call to LoadOrGenerateCertInInstance will
	// attempt to load both and fail on the missing key, triggering regeneration.
	if writeErr := store.WriteKey(keyPEM); writeErr != nil {
		certLogger.Warn("WriteKey failed after WriteCert succeeded; store may have orphaned certificate", "error", writeErr)
		return nil, nil, fmt.Errorf("store private key: %w", writeErr)
	}

	certLogger.Info("generated and stored self-signed TLS certificate", "listen-addr", listenAddr, "network-instance", scope.Name())
	return certPEM, keyPEM, nil
}
