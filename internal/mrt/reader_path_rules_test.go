// VALIDATES: the MRT download client refuses a server whose certificate chain
// breaks a certification path rule crypto/x509 leaves out.
// PREVENTS: newDumpClient building a transport without the check.

package mrt

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ze-software/ze/internal/core/certpath/certpathtest"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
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

// TestDumpClientResolvesHostnameViaSharedLookup proves newDumpClient dials
// URL hostnames through Ze's shared lookup (network.RegisterDNSClient) and
// fails closed with a no-DNS-server refusal when no DNS client is registered.
//
// VALIDATES: spec-names-never-through-resolv-conf Section 3 -- MRT dump
// downloads use Ze's shared HTTP transport.
// PREVENTS: bespoke http.Transport in newDumpClient falling back to
// /etc/resolv.conf.
func TestDumpClientResolvesHostnameViaSharedLookup(t *testing.T) {
	const dumpHost = "mrt.ze-unit.invalid"

	t.Cleanup(network.SetHostsFilePath(""))

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatalf("split listener addr: %v", err)
	}
	targetURL := "http://" + net.JoinHostPort(dumpHost, port) + "/dump.mrt"

	t.Run("routes-through-registered-dns-client", func(t *testing.T) {
		var queried atomic.Int32
		restore := network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
			if name != dumpHost {
				t.Errorf("DNS queried %q, want %q", name, dumpHost)
			}
			queried.Add(1)
			if qtype == network.DNSTypeA {
				return []string{"127.0.0.1"}, 60, "NOERROR", nil
			}
			return nil, 60, "NOERROR", nil
		}))
		t.Cleanup(restore)

		req, reqErr := http.NewRequestWithContext(t.Context(), http.MethodGet, targetURL, http.NoBody)
		if reqErr != nil {
			t.Fatalf("NewRequest: %v", reqErr)
		}
		resp, getErr := newDumpClient().Do(req)
		if getErr != nil {
			t.Fatalf("newDumpClient().Do failed: %v", getErr)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		if queried.Load() == 0 {
			t.Fatal("expected registered DNS client to be queried")
		}
	})

	t.Run("fails-closed-without-dns-client", func(t *testing.T) {
		restore := network.RegisterDNSClient(nil)
		t.Cleanup(restore)

		before := hits.Load()
		req, reqErr := http.NewRequestWithContext(t.Context(), http.MethodGet, targetURL, http.NoBody)
		if reqErr != nil {
			t.Fatalf("NewRequest: %v", reqErr)
		}
		resp, getErr := newDumpClient().Do(req)
		if resp != nil {
			_ = resp.Body.Close()
		}
		opErr, ok := errors.AsType[*opererr.Error](getErr)
		if !ok || !strings.Contains(opErr.Problem(), "no DNS server") {
			t.Fatalf("newDumpClient().Do without DNS client err = %v, want no-DNS-server refusal", getErr)
		}
		if hits.Load() != before {
			t.Fatalf("server received %d unexpected requests without DNS client", hits.Load()-before)
		}
	})
}
