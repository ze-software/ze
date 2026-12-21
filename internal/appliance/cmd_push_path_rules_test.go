// VALIDATES: the TLS configuration ze appliance push builds for a device refuses a chain
// that breaks a certification path rule crypto/x509 leaves out. The test dials with that
// configuration itself. cmd_push_certificate_test.go drives the push.
// PREVENTS: loadDeviceTLS answering a configuration without the check.

package appliance

import (
	"crypto/tls"
	"os"
	"path/filepath"
	"testing"

	"github.com/ze-software/ze/internal/core/certpath/certpathtest"
)

func TestDeviceTLSAppliesThePathRules(t *testing.T) {
	certpathtest.RequireConfigEnforces(t, certpathtest.LoopbackHost, func(t *testing.T, chain *certpathtest.Chain) *tls.Config {
		const device = "edge"
		base := t.TempDir()
		dir := tLSDir(base, device)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "cert.pem"), chain.RootPEM(), 0o600); err != nil {
			t.Fatal(err)
		}
		config, err := loadDeviceTLS(base, device)
		if err != nil {
			t.Fatalf("loadDeviceTLS: %v", err)
		}
		return config
	})
}
