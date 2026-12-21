// VALIDATES: the TLS configuration a plugin process dials the engine with refuses a
// chain that breaks a certification path rule crypto/x509 leaves out. The test dials
// with that configuration itself, not through the code that sends the token.
// PREVENTS: TLSConfigWithRoot answering a configuration without the check, which
// no other test of it would notice.
//
// It is an external test package for the reason tls_root_test.go gives.
package ipc_test

import (
	"crypto/tls"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/core/certpath/certpathtest"
)

func TestTLSConfigWithRootAppliesThePathRules(t *testing.T) {
	certpathtest.RequireConfigEnforces(t, certpathtest.LoopbackHost, func(t *testing.T, chain *certpathtest.Chain) *tls.Config {
		config, err := ipc.TLSConfigWithRoot(chain.RootPEM())
		if err != nil {
			t.Fatalf("TLSConfigWithRoot: %v", err)
		}
		return config
	})
}
