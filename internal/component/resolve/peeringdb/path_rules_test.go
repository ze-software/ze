// VALIDATES: once the default transport applies the certification path rules, a
// client for a loopback server, which verifies no certificate, still connects,
// and a client for any other host carries the check.
// PREVENTS: the loopback client keeping the check it inherits with the cloned
// transport, which refuses every connection that has no verified chain.

package peeringdb

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ze-software/ze/internal/core/certpath"
)

func TestClientsUnderTheEnforcedDefaultTransport(t *testing.T) {
	original := http.DefaultTransport
	standard, ok := original.(*http.Transport)
	if !ok {
		t.Fatalf("http.DefaultTransport is a %T", original)
	}
	http.DefaultTransport = standard.Clone() // the other tests keep the one they share
	t.Cleanup(func() { http.DefaultTransport = original })
	certpath.EnforceDefaultTransport()

	srv := httptest.NewTLSServer(http.HandlerFunc(fakeHandler))
	defer srv.Close()
	localClient, err := NewPeeringDB(srv.URL)
	if err != nil {
		t.Fatalf("NewPeeringDB(%q): %v", srv.URL, err)
	}
	localClient.SetSourceAddress("auto")
	counts, err := localClient.LookupASN(context.Background(), 65001)
	if err != nil {
		t.Fatalf("lookup from a loopback HTTPS server: %v", err)
	}
	if counts.IPv4 != 65001 {
		t.Errorf("IPv4 = %d, want 65001", counts.IPv4)
	}

	remoteClient, err := NewPeeringDB("https://www.peeringdb.com")
	if err != nil {
		t.Fatalf("NewPeeringDB remote: %v", err)
	}
	remote, ok := remoteClient.http.Transport.(*http.Transport)
	if !ok {
		t.Fatal("the client for a remote server has no *http.Transport")
	}
	if remote.TLSClientConfig.InsecureSkipVerify {
		t.Error("the client for a remote server verifies no certificate")
	}
	if remote.TLSClientConfig.VerifyConnection == nil {
		t.Fatal("the client for a remote server lost the path check")
	}
	if remote.TLSClientConfig.VerifyConnection(tls.ConnectionState{}) == nil {
		t.Error("the client for a remote server accepts a connection with no verified chain")
	}
}
