// VALIDATES: the MRT download client refuses a server whose certificate chain
// breaks a certification path rule crypto/x509 leaves out.
// PREVENTS: newDumpClient building a transport without the check.

package mrt

import (
	"net/http"
	"testing"

	"github.com/ze-software/ze/internal/core/certpath/certpathtest"
)

func TestDumpClientAppliesThePathRules(t *testing.T) {
	certpathtest.RequireClientEnforces(t, func(t *testing.T, chain *certpathtest.Chain) *http.Client {
		client := newDumpClient()
		transport, ok := client.Transport.(*http.Transport)
		if !ok {
			t.Fatalf("the client's transport is a %T", client.Transport)
		}
		transport.TLSClientConfig.RootCAs = chain.Roots() // stands in for the host's roots
		return client
	})
}
