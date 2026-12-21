// Design: docs/guide/rpki.md -- mutual TLS cache configuration and authentication
// Related: rtr_tls.go -- buildRTRTLSConfig
//
// VALIDATES: the TLS configuration of an RPKI cache session refuses a cache whose
// chain breaks a certification path rule crypto/x509 leaves out. The test dials with
// that configuration itself, not through the RTR session.
// PREVENTS: buildRTRTLSConfig answering a configuration without the check.

package rpki

import (
	"crypto/tls"
	"testing"

	"github.com/ze-software/ze/internal/component/pki"
	"github.com/ze-software/ze/internal/core/certpath/certpathtest"
)

func TestRTRTLSConfigAppliesThePathRules(t *testing.T) {
	const cache = "cache.rtr.test"
	certpathtest.RequireConfigEnforces(t, cache, func(t *testing.T, chain *certpathtest.Chain) *tls.Config {
		store := newRTRTLSFixture(t).store // the router's own certificate
		store.CACerts["cache-ca"] = &pki.CACertEntry{Name: "cache-ca", Certificate: chain.Root, Raw: chain.Root.Raw}
		config, err := buildRTRTLSConfig(&rtrTLSSettings{
			ServerName: cache, Certificate: "router", CACertificate: "cache-ca",
		}, store)
		if err != nil {
			t.Fatalf("buildRTRTLSConfig: %v", err)
		}
		return config
	})
}
