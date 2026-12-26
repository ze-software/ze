// Design: docs/guide/config-archive.md -- archive outbound source-address tests
// Related: archive.go -- ToHTTP, parseArchiveSource, archiveHTTPClientForSource
// Related: scheduler.go -- skipUnusableArchiveSource

package archive_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/archive"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestArchiveToHTTPSourceBinding verifies ToHTTP binds the configured source
// address and refuses missing, unspecified, and listener values before sending
// any request.
//
// VALIDATES: AC-4, AC-28 -- ToHTTP binds 127.0.0.2 and rejects unstated,
// 0.0.0.0, and listener values with zero requests sent.
// PREVENTS: HTTP(S) archive uploads falling back to OS-chosen source addresses.
func TestArchiveToHTTPSourceBinding(t *testing.T) {
	var hits atomic.Int32
	var seen atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		seen.Store(r.RemoteAddr)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	for _, rawSrc := range []string{"", "0.0.0.0", "listener"} {
		err := archive.ToHTTP([]byte("system { host r1; }\n"), &archive.ArchiveConfig{
			Name:          "offsite",
			Location:      srv.URL + "/upload",
			SourceAddress: rawSrc,
			Timeout:       5 * time.Second,
		}, "r1.conf")
		require.Error(t, err, "source %q must be refused", rawSrc)
	}
	assert.Zero(t, hits.Load(), "refused sources must send zero requests")

	err := archive.ToHTTP([]byte("system { host r1; }\n"), &archive.ArchiveConfig{
		Name:          "offsite",
		Location:      srv.URL + "/upload",
		SourceAddress: "127.0.0.2",
		Timeout:       5 * time.Second,
	}, "r1.conf")
	require.NoError(t, err)
	assert.Equal(t, int32(1), hits.Load())
	remote, _ := seen.Load().(string)
	assert.Contains(t, remote, "127.0.0.2:")
}

// TestArchiveSchedulerSkipsUnusableSourceAndKeepsHealthy verifies AC-16 and
// AC-27: a file:// archive without source-address succeeds alongside an HTTP
// archive with a valid source while an HTTP archive lacking source-address is
// skipped without sending any request.
//
// VALIDATES: AC-16, AC-27 -- file:// needs no source-address; unusable HTTP
// archive is skipped while healthy siblings upload.
// PREVENTS: one archive lacking source-address blocking sibling uploads or
// requiring source-address on file:// destinations.
func TestArchiveSchedulerSkipsUnusableSourceAndKeepsHealthy(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	dir := t.TempDir()
	configs := []archive.ArchiveConfig{
		{
			Name:     "local",
			Location: "file://" + dir,
			Trigger:  archive.TriggerDaily,
		},
		{
			Name:     "unconfigured-source",
			Location: srv.URL + "/bad",
			Trigger:  archive.TriggerDaily,
		},
		{
			Name:          "healthy-http",
			Location:      srv.URL + "/good",
			SourceAddress: "127.0.0.2",
			Timeout:       5 * time.Second,
			Trigger:       archive.TriggerDaily,
		},
	}

	raw := []byte("system { host r1; }\n")
	sched := archive.NewSnapshotScheduler(configs, filepath.Join(dir, "ze.conf"), raw, config.NewTree(), nil)
	sched.FireAllForTest(t.Context())

	assert.Equal(t, int32(1), hits.Load(), "only healthy-http must receive an upload")
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "file:// archive must succeed with no source-address")
}

// TestArchiveToHTTPResolvesHostnameViaSharedLookup proves ToHTTP resolves
// HTTPS destination hostnames through Ze's shared lookup
// (network.RegisterDNSClient) and fails closed with a no-DNS-server refusal
// when no DNS client is registered.
//
// VALIDATES: spec-names-never-through-resolv-conf Section 3 -- config archive
// HTTP uploads use network.NewHTTPTransport / network.RealDialer.
// PREVENTS: archiveClient falling back to Go's default resolver or
// /etc/resolv.conf.
func TestArchiveToHTTPResolvesHostnameViaSharedLookup(t *testing.T) {
	const archiveHost = "archive.ze-unit.invalid"

	t.Cleanup(network.SetHostsFilePath(""))

	t.Run("default-transport-fails-closed-without-dns-client", func(t *testing.T) {
		restore := network.RegisterDNSClient(nil)
		t.Cleanup(restore)

		err := archive.ToHTTP([]byte("system { host r1; }\n"), &archive.ArchiveConfig{
			Name:          "offsite",
			Location:      "https://" + archiveHost + ":443/upload",
			SourceAddress: "auto",
			Timeout:       2 * time.Second,
		}, "r1.conf")
		opErr, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "expected *opererr.Error refusal, got %v", err)
		assert.Contains(t, opErr.Problem(), "no DNS server")
	})

	cert, pool := archiveSelfSignedCert(t, archiveHost)
	var hits atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	srv.TLS = &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	}
	srv.StartTLS()
	t.Cleanup(srv.Close)

	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	require.NoError(t, err)
	targetURL := "https://" + net.JoinHostPort(archiveHost, port) + "/upload"

	archive.WithArchiveClientForTest(t, &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
		},
	})

	t.Run("routes-through-registered-dns-client", func(t *testing.T) {
		var queried atomic.Int32
		restore := network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
			assert.Equal(t, archiveHost, name)
			queried.Add(1)
			if qtype == network.DNSTypeA {
				return []string{"127.0.0.1"}, 60, "NOERROR", nil
			}
			return nil, 60, "NOERROR", nil
		}))
		t.Cleanup(restore)

		uploadErr := archive.ToHTTP([]byte("system { host r1; }\n"), &archive.ArchiveConfig{
			Name:          "offsite",
			Location:      targetURL,
			SourceAddress: "127.0.0.1",
			Timeout:       2 * time.Second,
		}, "r1.conf")
		require.NoError(t, uploadErr)
		assert.Equal(t, int32(1), hits.Load())
		assert.Positive(t, queried.Load())
	})

	t.Run("test-client-fails-closed-without-dns-client", func(t *testing.T) {
		restore := network.RegisterDNSClient(nil)
		t.Cleanup(restore)

		before := hits.Load()
		uploadErr := archive.ToHTTP([]byte("system { host r1; }\n"), &archive.ArchiveConfig{
			Name:          "offsite",
			Location:      targetURL,
			SourceAddress: "127.0.0.1",
			Timeout:       2 * time.Second,
		}, "r1.conf")
		opErr, ok := errors.AsType[*opererr.Error](uploadErr)
		require.True(t, ok, "expected *opererr.Error refusal, got %v", uploadErr)
		assert.Contains(t, opErr.Problem(), "no DNS server")
		assert.Equal(t, before, hits.Load())
	})
}

func archiveSelfSignedCert(t *testing.T, host string) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: host},
		DNSNames:     []string{host},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	parsed, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	pool := x509.NewCertPool()
	pool.AddCert(parsed)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}
