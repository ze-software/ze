// VALIDATES: the client that asks an OCSP responder for a certificate's status
// refuses one whose own chain breaks a certification path rule crypto/x509 leaves out.
// PREVENTS: ocspClient building a transport without the check.

package engine

import (
	"net/http"
	"testing"

	"github.com/ze-software/ze/internal/core/certpath/certpathtest"
)

func TestOCSPClientAppliesThePathRules(t *testing.T) {
	certpathtest.RequireClientEnforces(t, func(t *testing.T, chain *certpathtest.Chain) *http.Client {
		client := ocspClient()
		transport, ok := client.Transport.(*http.Transport)
		if !ok {
			t.Fatalf("the client's transport is a %T", client.Transport)
		}
		transport.TLSClientConfig.RootCAs = chain.Roots() // stands in for the host's roots
		return client
	})
}
