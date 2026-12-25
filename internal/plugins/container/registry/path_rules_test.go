// VALIDATES: the registry client refuses a registry whose certificate chain breaks
// a certification path rule crypto/x509 leaves out, and sends it no request.
// PREVENTS: New building a transport without the check.

package registry

import (
	"net/http"
	"testing"

	"github.com/ze-software/ze/internal/core/certpath/certpathtest"
)

func TestRegistryClientAppliesThePathRules(t *testing.T) {
	certpathtest.RequireClientEnforces(t, func(t *testing.T, chain *certpathtest.Chain) *http.Client {
		client := newClient(t, Config{
			Registry: "registry.example.net", Transport: TransportHTTPS, TrustAnchor: chain.Roots(),
		})
		return &http.Client{Transport: client.registry.transport}
	})
}
