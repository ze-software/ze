// Design: docs/architecture/pki/pki-store.md -- the exported local CA verifies both daemon transports.
// Related: misc_fixture_managed_ca_trust.go -- the public CA export observer.

package fixture

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"time"
)

func pkiLocalCATLS(ctx context.Context, args []string) error {
	if len(args) != 4 {
		return errors.New("usage: plugin/pki-local-ca-tls <directory> <export-file> <plugin-port> <managed-port>")
	}
	directory, exportPath := args[0], args[1]
	certPath := filepath.Join(directory, "ca-cert.pem")
	if err := checkLocalCAFixtureMode(directory, fs.ModeDir|0o700); err != nil {
		return err
	}
	for _, path := range []string{certPath, filepath.Join(directory, "ca-key.pem")} {
		if err := checkLocalCAFixtureMode(path, 0o600); err != nil {
			return err
		}
	}
	configured, err := readLocalCAFixtureCertificate(certPath)
	if err != nil {
		return err
	}
	exported, err := readLocalCAFixtureCertificate(exportPath)
	if err != nil {
		return err
	}
	if !bytes.Equal(exported.Raw, configured.Raw) {
		return errors.New("the external plugin exported a different CA from the configured directory")
	}

	const host = "127.0.0.1"
	roots := x509.NewCertPool()
	roots.AddCert(exported)
	tlsConfig := &tls.Config{ServerName: host, RootCAs: roots, MinVersion: tls.VersionTLS13}
	for _, port := range args[2:] {
		addr := net.JoinHostPort(host, port)
		if err := verifyLocalCAFixtureListener(ctx, addr, tlsConfig, exported.Raw); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintln(os.Stdout, "The exported local CA verified the plugin and managed TLS listeners")
	return err
}

func checkLocalCAFixtureMode(path string, expected fs.FileMode) error {
	stat, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if stat.Mode() != expected {
		return fmt.Errorf("%s mode %s, want %s", path, stat.Mode(), expected)
	}
	return nil
}

func readLocalCAFixtureCertificate(path string) (*x509.Certificate, error) {
	data, err := os.ReadFile(path) //nolint:gosec // both paths are fixture files named in the .ci
	if err != nil {
		return nil, err
	}
	data = bytes.TrimSpace(data)
	if !bytes.HasPrefix(data, []byte("-----BEGIN CERTIFICATE-----\n")) {
		return nil, fmt.Errorf("%s did not begin with a public certificate", path)
	}
	block, rest := pem.Decode(data)
	switch {
	case block == nil, len(rest) != 0, bytes.Count(data, []byte("-----BEGIN ")) != 1:
		return nil, fmt.Errorf("%s did not contain exactly one public certificate", path)
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if !cert.IsCA {
		return nil, fmt.Errorf("%s contains a certificate that cannot act as a CA", path)
	}
	return cert, nil
}

func verifyLocalCAFixtureListener(ctx context.Context, addr string, tlsConfig *tls.Config, root []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // closure cannot change the handshake verdict
	client := tls.Client(conn, tlsConfig)
	if err := client.HandshakeContext(ctx); err != nil {
		return fmt.Errorf("verify the TLS listener at %s: %w", addr, err)
	}
	if bytes.Equal(client.ConnectionState().PeerCertificates[0].Raw, root) {
		return fmt.Errorf("listener %s used its CA certificate as the server leaf", addr)
	}
	return nil
}
