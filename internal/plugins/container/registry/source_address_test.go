// Design: docs/architecture/container/image-store.md -- source-address binding on registry, token, redirect, and mirror connections
// Related: client.go, auth.go -- per-origin HTTP clients built from registry.Config

package registry

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/test/ociregistry"
)

func remoteIP(t *testing.T, addr string) string {
	t.Helper()
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("split RemoteAddr %q: %v", addr, err)
	}
	return host
}

// VALIDATES: AC-8 and AC-9 of spec-no-built-in-servers: registry.New refuses
// an unstated SourceAddress and refuses a Mirror without MirrorSourceAddress.
// A concrete SourceAddress binds requests to the registry, its bearer token
// service, and any blob redirect host; a concrete MirrorSourceAddress binds
// mirror requests while credentials go only to the registry.
// PREVENTS: outbound registry, token, redirect, or mirror connections dialing
// without a configured source-address or leaking credentials to a mirror.
func TestRegistryClientSourceAddress(t *testing.T) {
	loopback, err := network.SourceAddressFromAddr(netip.MustParseAddr("127.0.0.1"))
	if err != nil {
		t.Fatalf("SourceAddressFromAddr: %v", err)
	}

	t.Run("missing-source-refused", func(t *testing.T) {
		if _, err := New(Config{Registry: "registry.example.net"}); err == nil {
			t.Fatal("New accepted empty SourceAddress, want refusal")
		}
		if _, err := New(Config{
			Registry:      "registry.example.net",
			SourceAddress: loopback,
			Mirror:        "mirror.example.net:5000",
		}); err == nil {
			t.Fatal("New accepted Mirror with empty MirrorSourceAddress, want refusal")
		}
	})

	t.Run("binds-registry-token-and-redirect", func(t *testing.T) {
		var (
			mu         sync.Mutex
			tokenPeers []string
			blobPeers  []string
			regPeers   []string
		)
		layer := []byte("redirected layer payload")
		backing := startRegistry(t, ociregistry.Options{Auth: ociregistry.AuthNone})
		_, layerDesc := putImage(t, backing, "app", "1", layer)

		// Redirect blob fetches to a separate HTTP server so we prove the
		// redirect target also dials from SourceAddress.
		blobServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			mu.Lock()
			blobPeers = append(blobPeers, remoteIP(t, req.RemoteAddr))
			mu.Unlock()
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(layer)
		}))
		t.Cleanup(blobServer.Close)

		// Wrap a token endpoint and registry handler that issues a Bearer
		// challenge pointing to tokenServer and redirects blobs to blobServer.
		tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			mu.Lock()
			tokenPeers = append(tokenPeers, remoteIP(t, req.RemoteAddr))
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"tok-1"}`))
		}))
		t.Cleanup(tokenServer.Close)

		front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			mu.Lock()
			regPeers = append(regPeers, remoteIP(t, req.RemoteAddr))
			mu.Unlock()
			if req.Header.Get("Authorization") != "Bearer tok-1" {
				w.Header().Set("Www-Authenticate", `Bearer realm="`+tokenServer.URL+`/token",service="reg",scope="repository:app:pull"`)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if strings.Contains(req.URL.Path, "/blobs/") && strings.HasSuffix(req.URL.Path, layerDesc.Digest) {
				http.Redirect(w, req, blobServer.URL+"/blob", http.StatusTemporaryRedirect)
				return
			}
			backing.ServeHTTP(w, req)
		}))
		t.Cleanup(front.Close)

		frontHost := strings.TrimPrefix(front.URL, "http://")
		c, err := New(Config{
			Registry:      frontHost,
			Transport:     TransportHTTP,
			Architecture:  ArchitectureAMD64,
			SourceAddress: loopback,
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		t.Cleanup(c.Close)

		ref := mustReference(t, frontHost+"/app:1")
		if _, err := c.Resolve(t.Context(), ref); err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		got, err := fetchToFile(t, t.Context(), c, ref, blobOf(t, layerDesc))
		if err != nil {
			t.Fatalf("FetchBlob: %v", err)
		}
		if !bytes.Equal(got, layer) {
			t.Fatalf("blob = %q, want %q", got, layer)
		}

		mu.Lock()
		defer mu.Unlock()
		if len(regPeers) == 0 || len(tokenPeers) == 0 || len(blobPeers) == 0 {
			t.Fatalf("missing observed peers: reg=%v token=%v blob=%v", regPeers, tokenPeers, blobPeers)
		}
		for _, peer := range append(append(regPeers, tokenPeers...), blobPeers...) {
			if peer != "127.0.0.1" {
				t.Errorf("observed peer %q, want 127.0.0.1", peer)
			}
		}
	})

	t.Run("mirror-binds-own-source-without-credentials", func(t *testing.T) {
		var (
			mu          sync.Mutex
			mirrorPeers []string
			mirrorAuths []string
			regPeers    []string
			regAuths    []string
		)
		const user, pass = "alice", "secret-pass"
		reg := startRegistry(t, ociregistry.Options{
			Auth:     ociregistry.AuthBasic,
			Username: user,
			Password: pass,
		})
		putImage(t, reg, "app", "1", []byte("from-registry"))

		regProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			mu.Lock()
			regPeers = append(regPeers, remoteIP(t, req.RemoteAddr))
			regAuths = append(regAuths, req.Header.Get("Authorization"))
			mu.Unlock()
			reg.ServeHTTP(w, req)
		}))
		t.Cleanup(regProxy.Close)

		mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			mu.Lock()
			mirrorPeers = append(mirrorPeers, remoteIP(t, req.RemoteAddr))
			mirrorAuths = append(mirrorAuths, req.Header.Get("Authorization"))
			mu.Unlock()
			http.NotFound(w, req)
		}))
		t.Cleanup(mirror.Close)

		regHost := strings.TrimPrefix(regProxy.URL, "http://")
		mirrorHost := strings.TrimPrefix(mirror.URL, "http://")
		c, err := New(Config{
			Registry:            regHost,
			Transport:           TransportHTTP,
			Credentials:         NewCredentials(user, pass),
			Architecture:        ArchitectureAMD64,
			SourceAddress:       loopback,
			Mirror:              mirrorHost,
			MirrorSourceAddress: loopback,
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		t.Cleanup(c.Close)

		if _, err := c.Resolve(t.Context(), mustReference(t, regHost+"/app:1")); err != nil {
			t.Fatalf("Resolve with mirror fallback: %v", err)
		}

		mu.Lock()
		defer mu.Unlock()
		if len(mirrorPeers) == 0 {
			t.Fatal("mirror was not queried")
		}
		for _, peer := range mirrorPeers {
			if peer != "127.0.0.1" {
				t.Errorf("mirror peer = %q, want 127.0.0.1", peer)
			}
		}
		for _, auth := range mirrorAuths {
			if auth != "" {
				t.Errorf("mirror received Authorization header %q, want empty", auth)
			}
		}
		if len(regPeers) == 0 {
			t.Fatal("registry was not queried after mirror miss")
		}
		for _, peer := range regPeers {
			if peer != "127.0.0.1" {
				t.Errorf("registry peer = %q, want 127.0.0.1", peer)
			}
		}
		sawCreds := false
		for _, auth := range regAuths {
			if strings.HasPrefix(auth, "Basic ") {
				sawCreds = true
			}
		}
		if !sawCreds {
			t.Errorf("registry saw no Basic credentials: %v", regAuths)
		}
	})
}

// TestRegistryClientResolvesHostnameViaSharedLookup proves registry HTTP
// connections built by newOriginHTTP route hostnames through Ze's shared
// lookup (network.RegisterDNSClient) and fail closed with a no-DNS-server
// refusal when no DNS client is registered.
//
// VALIDATES: spec-names-never-through-resolv-conf Section 3 -- container
// registry client uses network.NewHTTPTransport.
// PREVENTS: bespoke http.Transport dialing hostnames through Go's default
// resolver or /etc/resolv.conf.
func TestRegistryClientResolvesHostnameViaSharedLookup(t *testing.T) {
	const registryHost = "registry.ze-unit.invalid"

	t.Cleanup(network.SetHostsFilePath(""))

	backing := startRegistry(t, ociregistry.Options{Auth: ociregistry.AuthNone})
	putImage(t, backing, "app", "1", []byte("layer-via-shared-lookup"))

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		backing.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatalf("split listener addr: %v", err)
	}
	hostPort := net.JoinHostPort(registryHost, port)

	c, err := New(Config{
		Registry:      hostPort,
		Transport:     TransportHTTP,
		Architecture:  ArchitectureAMD64,
		SourceAddress: network.SourceAddressAuto(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	c.retryDelay = 1 // avoid 1s backoff in failure subcase
	t.Cleanup(c.Close)

	ref := mustReference(t, hostPort+"/app:1")

	t.Run("routes-through-registered-dns-client", func(t *testing.T) {
		var queried atomic.Int32
		restore := network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
			if name != registryHost {
				t.Errorf("DNS queried %q, want %q", name, registryHost)
			}
			queried.Add(1)
			if qtype == network.DNSTypeA {
				return []string{"127.0.0.1"}, 60, "NOERROR", nil
			}
			return nil, 60, "NOERROR", nil
		}))
		t.Cleanup(restore)

		if _, resolveErr := c.Resolve(t.Context(), ref); resolveErr != nil {
			t.Fatalf("Resolve via registered DNS client failed: %v", resolveErr)
		}
		if queried.Load() == 0 {
			t.Fatal("expected registered DNS client to be queried")
		}
	})

	t.Run("fails-closed-without-dns-client", func(t *testing.T) {
		c.Close() // drop idle keep-alive sockets from the prior subtest so Resolve dials fresh
		restore := network.RegisterDNSClient(nil)
		t.Cleanup(restore)

		before := hits.Load()
		_, resolveErr := c.Resolve(t.Context(), ref)
		opErr, ok := errors.AsType[*opererr.Error](resolveErr)
		if !ok || !strings.Contains(opErr.Problem(), "no DNS server") {
			t.Fatalf("Resolve without DNS client err = %v, want no-DNS-server refusal", resolveErr)
		}
		if hits.Load() != before {
			t.Fatalf("registry server received %d unexpected requests without DNS client", hits.Load()-before)
		}
	})
}
