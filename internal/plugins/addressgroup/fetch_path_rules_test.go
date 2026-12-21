// VALIDATES: the HTTP client of the list fetcher the plugin runs with refuses a
// server whose certificate chain breaks a certification path rule crypto/x509
// leaves out, and sends it no request.
// PREVENTS: newOwner building its fetcher without the check.

package addressgroup

import (
	"net/http"
	"testing"

	"github.com/ze-software/ze/internal/core/certpath/certpathtest"
)

func TestOwnerFetcherAppliesThePathRules(t *testing.T) {
	certpathtest.RequireClientEnforces(t, func(t *testing.T, chain *certpathtest.Chain) *http.Client {
		client := newOwner(newMemStateStore(), nil, nil, nil, nil).fetcher.client
		transport, ok := client.Transport.(*http.Transport)
		if !ok {
			t.Fatalf("the client's transport is a %T", client.Transport)
		}
		if transport.TLSClientConfig == nil {
			t.Fatal("the plugin's fetcher has no TLS configuration, so nothing applies the path rules")
		}
		transport.TLSClientConfig.RootCAs = chain.Roots() // stands in for the host's roots
		return client
	})
}
