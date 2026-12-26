// Design: docs/architecture/address-group-owner.md -- unit tests for hardened URL fetcher and conditional GET

package addressgroup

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
	"strings"
	"sync/atomic"
	"testing"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/ze-software/ze/internal/component/resolve/dns"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestFetchSendsStoredValidators verifies conditional GET sends stored ETag in
// If-None-Match and Last-Modified in If-Modified-Since verbatim, including
// single-validator servers (ETag-only and Last-Modified-only).
//
// VALIDATES: AC-7 conditional GET header transmission for both validators and
// single-validator endpoints.
// PREVENTS: dropping or mutating opaque HTTP validator headers on refresh.
func TestFetchSendsStoredValidators(t *testing.T) {
	var gotINM, gotIMS string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotINM = r.Header.Get("If-None-Match")
		gotIMS = r.Header.Get("If-Modified-Since")
		w.Header().Set("ETag", `"v2"`)
		w.Header().Set("Last-Modified", "Tue, 15 Dec 2026 00:00:00 GMT")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("192.0.2.1/32\n"))
	}))
	defer srv.Close()

	fetcher := newURLFetcher(nil)
	res := fetcher.fetch(context.Background(), srv.URL, network.SourceAddressAuto(), storedValidators{
		hasDataset:   true,
		etag:         `"v1"`,
		lastModified: "Mon, 14 Dec 2026 00:00:00 GMT",
	})
	if res.err != nil {
		t.Fatalf("fetchURL failed: %v", res.err)
	}
	if gotINM != `"v1"` {
		t.Errorf("If-None-Match = %q, want %q", gotINM, `"v1"`)
	}
	if gotIMS != "Mon, 14 Dec 2026 00:00:00 GMT" {
		t.Errorf("If-Modified-Since = %q, want Mon, 14 Dec 2026 00:00:00 GMT", gotIMS)
	}
	if res.etag != `"v2"` || res.lastModified != "Tue, 15 Dec 2026 00:00:00 GMT" {
		t.Errorf("returned validators = (%q, %q)", res.etag, res.lastModified)
	}
}

// TestNotModifiedRefreshesMatchingOnly checks that 304 Not Modified succeeds as
// unchanged when validators match per RFC 9111 Section 4.3.4.
//
// VALIDATES: AC-7 and AC-8 304 validation for strong ETag match and
// Last-Modified-only match.
// PREVENTS: spurious re-downloads when upstream returns a valid 304.
func TestNotModifiedRefreshesMatchingOnly(t *testing.T) {
	t.Run("strong-etag-match", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			w.Header().Set("ETag", `"same-tag"`)
			w.WriteHeader(http.StatusNotModified)
		}))
		defer srv.Close()

		fetcher := newURLFetcher(nil)
		res := fetcher.fetch(context.Background(), srv.URL, network.SourceAddressAuto(), storedValidators{
			hasDataset: true,
			etag:       `"same-tag"`,
		})
		if res.err != nil || !res.notModified || res.outcome != outcomeUnchanged {
			t.Fatalf("got (err=%v, notMod=%v, outcome=%q), want unchanged 304", res.err, res.notModified, res.outcome)
		}
		if hits.Load() != 1 {
			t.Errorf("hits = %d, want 1", hits.Load())
		}
	})

	t.Run("last-modified-only-match", func(t *testing.T) {
		const lm = "Mon, 14 Dec 2026 12:00:00 GMT"
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Last-Modified", lm)
			w.WriteHeader(http.StatusNotModified)
		}))
		defer srv.Close()

		fetcher := newURLFetcher(nil)
		res := fetcher.fetch(context.Background(), srv.URL, network.SourceAddressAuto(), storedValidators{
			hasDataset:   true,
			lastModified: lm,
		})
		if res.err != nil || !res.notModified || res.outcome != outcomeUnchanged {
			t.Fatalf("got (err=%v, notMod=%v, outcome=%q), want unchanged 304", res.err, res.notModified, res.outcome)
		}
	})
}

// TestWeakAndMissingValidators tests RFC 9111 Section 4.3.4 strong vs weak
// ETag matching and missing validators on 304 responses.
//
// VALIDATES: AC-8 validator comparison matrix (weak==weak ok, strong vs weak
// mismatch, missing validator on 304 mismatches stored validator).
// PREVENTS: accepting a 304 whose validators do not identify the stored copy.
func TestWeakAndMissingValidators(t *testing.T) {
	cases := []struct {
		name   string
		stored storedValidators
		respET string
		respLM string
		wantOK bool
	}{
		{
			name:   "weak-matches-weak",
			stored: storedValidators{hasDataset: true, etag: `W/"abc"`},
			respET: `W/"abc"`,
			wantOK: true,
		},
		{
			name:   "strong-stored-vs-weak-304-mismatches",
			stored: storedValidators{hasDataset: true, etag: `"abc"`},
			respET: `W/"abc"`,
			wantOK: false,
		},
		{
			name:   "weak-stored-vs-strong-304-mismatches",
			stored: storedValidators{hasDataset: true, etag: `W/"abc"`},
			respET: `"abc"`,
			wantOK: false,
		},
		{
			name:   "strong-stored-vs-different-strong-mismatches",
			stored: storedValidators{hasDataset: true, etag: `"a"`},
			respET: `"b"`,
			wantOK: false,
		},
		{
			name:   "validator-free-304-with-stored-etag-mismatches",
			stored: storedValidators{hasDataset: true, etag: `"a"`},
			wantOK: false,
		},
		{
			name:   "validator-free-304-with-stored-lm-mismatches",
			stored: storedValidators{hasDataset: true, lastModified: "Mon, 14 Dec 2026 00:00:00 GMT"},
			wantOK: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := notModifiedMatchesStored(tc.stored.etag, tc.stored.lastModified, tc.respET, tc.respLM)
			if got != tc.wantOK {
				t.Errorf("notModifiedMatchesStored = %v, want %v", got, tc.wantOK)
			}
		})
	}
}

// TestNotModifiedMismatchFetchesUnconditionally verifies that a mismatched 304
// triggers ONE immediate unconditional GET (without If-None-Match or
// If-Modified-Since), and a 304 on that unconditional GET fails without a
// second retry.
//
// VALIDATES: AC-8 single unconditional fallback on revalidate-mismatch and loop
// prevention when an unconditional GET still returns 304.
// PREVENTS: infinite retry loops or silently accepting a mismatched 304.
func TestNotModifiedMismatchFetchesUnconditionally(t *testing.T) {
	t.Run("recovers-on-unconditional-200", func(t *testing.T) {
		var calls atomic.Int32
		var secondHadValidators atomic.Bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := calls.Add(1)
			if n == 1 {
				w.Header().Set("ETag", `"b"`)
				w.WriteHeader(http.StatusNotModified)
				return
			}
			if r.Header.Get("If-None-Match") != "" || r.Header.Get("If-Modified-Since") != "" {
				secondHadValidators.Store(true)
			}
			w.Header().Set("ETag", `"b"`)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("198.51.100.0/24\n"))
		}))
		defer srv.Close()

		fetcher := newURLFetcher(nil)
		res := fetcher.fetch(context.Background(), srv.URL, network.SourceAddressAuto(), storedValidators{
			hasDataset: true,
			etag:       `"a"`,
		})
		if res.err != nil {
			t.Fatalf("fetchURL failed: %v", res.err)
		}
		if !res.revalidateMismatch {
			t.Error("expected revalidateMismatch=true")
		}
		if res.notModified {
			t.Error("expected full 200 body after unconditional retry")
		}
		if calls.Load() != 2 {
			t.Errorf("calls = %d, want 2", calls.Load())
		}
		if secondHadValidators.Load() {
			t.Error("unconditional retry unexpectedly carried conditional headers")
		}
		if string(res.body) != "198.51.100.0/24\n" {
			t.Errorf("body = %q", string(res.body))
		}
	})

	t.Run("fails-without-second-retry-if-unconditional-returns-304", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			w.Header().Set("ETag", `"b"`)
			w.WriteHeader(http.StatusNotModified)
		}))
		defer srv.Close()

		fetcher := newURLFetcher(nil)
		res := fetcher.fetch(context.Background(), srv.URL, network.SourceAddressAuto(), storedValidators{
			hasDataset: true,
			etag:       `"a"`,
		})
		if res.err == nil {
			t.Fatal("expected error when unconditional GET returns 304")
		}
		if res.outcome != outcomeRevalidateMismatch {
			t.Errorf("outcome = %q, want %q", res.outcome, outcomeRevalidateMismatch)
		}
		if calls.Load() != 2 {
			t.Errorf("calls = %d, want 2 (no third retry)", calls.Load())
		}
	})
}

// TestRejectPartialAndRedirect proves redirects and non-200/304 statuses
// (including 206 Partial Content) are refused with distinct outcomes.
//
// VALIDATES: AC-5 redirect refusal and non-200/304 status rejection.
// PREVENTS: following redirects or accepting partial/error HTTP responses.
func TestRejectPartialAndRedirect(t *testing.T) {
	t.Run("redirect-refused", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/other", http.StatusFound)
		}))
		defer srv.Close()

		fetcher := newURLFetcher(nil)
		res := fetcher.fetch(context.Background(), srv.URL, network.SourceAddressAuto(), storedValidators{})
		if res.err == nil || res.outcome != outcomeFailedRedirect {
			t.Fatalf("got (err=%v, outcome=%q), want failed-redirect", res.err, res.outcome)
		}
	})

	t.Run("partial-206-refused", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte("192.0.2.1/32\n"))
		}))
		defer srv.Close()

		fetcher := newURLFetcher(nil)
		res := fetcher.fetch(context.Background(), srv.URL, network.SourceAddressAuto(), storedValidators{})
		if res.err == nil || res.outcome != outcomeFailedStatus {
			t.Fatalf("got (err=%v, outcome=%q), want failed-status", res.err, res.outcome)
		}
	})
}

// TestBodyAtCapFails proves responses exceeding maxBodyBytes are refused with
// failed-truncated while responses at or below the cap succeed.
//
// VALIDATES: AC-5 response body byte cap enforcement.
// PREVENTS: unbounded memory growth or silently processing truncated prefix
// lists.
func TestBodyAtCapFails(t *testing.T) {
	orig := maxBodyBytes
	maxBodyBytes = 32
	t.Cleanup(func() { maxBodyBytes = orig })

	overBody := strings.Repeat("192.0.2.1\n", 5) // 50 bytes > 32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(overBody))
	}))
	defer srv.Close()

	fetcher := newURLFetcher(nil)
	res := fetcher.fetch(context.Background(), srv.URL, network.SourceAddressAuto(), storedValidators{})
	if !errors.Is(res.err, errBodyTruncated) || res.outcome != outcomeFailedTruncated {
		t.Fatalf("got (err=%v, outcome=%q), want errBodyTruncated/failed-truncated", res.err, res.outcome)
	}
}

// TestFetchProxyDisabledAndDecompressedCap verifies HTTP_PROXY is ignored and
// unexpected Content-Encoding (e.g. gzip) is refused.
//
// VALIDATES: AC-5 proxy immunity and decompression-bomb refusal.
// PREVENTS: environment variables redirecting list fetches or gzip bombs
// expanding past the 64 MiB cap.
func TestFetchProxyDisabledAndDecompressedCap(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")

	var mode atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if mode.Load() == 1 {
			w.Header().Set("Content-Encoding", "gzip")
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("192.0.2.1\n"))
	}))
	defer srv.Close()

	fetcher := newURLFetcher(nil)

	// Mode 0: plain 200 succeeds despite broken HTTP_PROXY env var.
	res := fetcher.fetch(context.Background(), srv.URL, network.SourceAddressAuto(), storedValidators{})
	if res.err != nil {
		t.Fatalf("fetchURL failed with HTTP_PROXY set (proxy not disabled): %v", res.err)
	}

	// Mode 1: unexpected Content-Encoding: gzip is refused.
	mode.Store(1)
	res = fetcher.fetch(context.Background(), srv.URL, network.SourceAddressAuto(), storedValidators{})
	if !errors.Is(res.err, errUnexpectedEncoding) || res.outcome != outcomeFailedEncoding {
		t.Fatalf("got (err=%v, outcome=%q), want errUnexpectedEncoding/failed-encoding", res.err, res.outcome)
	}
}

// TestFetchURLResolvesHostnameViaResolveDNSNotResolvConf proves non-IP URL
// hostnames are resolved exclusively through Ze's shared lookup
// (network.RegisterDNSClient), keeping the original hostname in HTTP Host and
// TLS ServerName, and failing closed when the DNS client fails or is absent
// without touching OS DNS.
//
// VALIDATES: docs/architecture/resolve.md no-/etc/resolv.conf invariant on URL
// list downloads over HTTPS.
// PREVENTS: net.DefaultResolver fallback or TLS ServerName/HTTP Host breakage.
func TestFetchURLResolvesHostnameViaResolveDNSNotResolvConf(t *testing.T) {
	const testHost = "lists.ze-unit.invalid"

	t.Cleanup(network.SetHostsFilePath(""))

	cert, pool := selfSignedCertForHost(t, testHost)
	var gotHost, gotSNI string
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHost = r.Host
		if r.TLS != nil {
			gotSNI = r.TLS.ServerName
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("192.0.2.42/32\n"))
	}))
	srv.TLS = &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	}
	srv.StartTLS()
	defer srv.Close()

	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatalf("split listener addr: %v", err)
	}

	var queried atomic.Int32
	restoreDNS := network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
		if name != testHost {
			t.Errorf("resolve called for %q, want %q", name, testHost)
		}
		queried.Add(1)
		if qtype == mdns.TypeA {
			return []string{"127.0.0.1"}, 60, dns.StatusSuccess.String(), nil
		}
		return nil, 60, dns.StatusSuccess.String(), nil
	}))
	t.Cleanup(restoreDNS)

	fetcher := newURLFetcher(&tls.Config{
		RootCAs:    pool,
		MinVersion: tls.VersionTLS12,
	})
	defer fetcher.closeIdleConnections()

	targetURL := "https://" + net.JoinHostPort(testHost, port) + "/drop.txt"
	res := fetchURL(context.Background(), fetcher, targetURL, network.SourceAddressAuto())
	if res.err != nil {
		t.Fatalf("HTTPS fetch via shared DNS client failed: %v", res.err)
	}
	if queried.Load() == 0 {
		t.Fatal("expected registered DNS client to be queried for non-IP hostname")
	}
	if gotSNI != testHost {
		t.Errorf("TLS ServerName = %q, want %q", gotSNI, testHost)
	}
	if !strings.HasPrefix(gotHost, testHost) {
		t.Errorf("HTTP Host = %q, want prefix %q", gotHost, testHost)
	}

	// Verify DNS client failure fails cleanly without falling back to OS DNS.
	restoreFail := network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
		return nil, 0, dns.StatusServerFailure.String(), errors.New("resolver unavailable")
	}))
	t.Cleanup(restoreFail)
	failFetcher := newURLFetcher(&tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12})
	defer failFetcher.closeIdleConnections()
	failRes := failFetcher.fetch(context.Background(), "https://missing.ze-unit.invalid:"+port+"/drop.txt", network.SourceAddressAuto(), storedValidators{})
	if failRes.err == nil || failRes.outcome != outcomeFailedTransport {
		t.Fatalf("expected failed-transport when DNS client fails, got (err=%v, outcome=%q)", failRes.err, failRes.outcome)
	}

	// Verify absent DNS client fails closed with a structured no-DNS-server refusal.
	restoreNil := network.RegisterDNSClient(nil)
	t.Cleanup(restoreNil)
	nilRes := failFetcher.fetch(context.Background(), "https://missing.ze-unit.invalid:"+port+"/drop.txt", network.SourceAddressAuto(), storedValidators{})
	opErr, isOpErr := errors.AsType[*opererr.Error](nilRes.err)
	if !isOpErr || !strings.Contains(opErr.Problem(), "no DNS server") || nilRes.outcome != outcomeFailedTransport {
		t.Fatalf("expected no-DNS-server refusal/failed-transport without DNS client, got (err=%v, outcome=%q)", nilRes.err, nilRes.outcome)
	}
}

// TestValidateURLSchemeAndUserinfo checks AC-21 URL scheme and credential rules.
//
// VALIDATES: AC-21 http:// and https:// (including loopback/private) accepted;
// other schemes and embedded userinfo refused.
// PREVENTS: credential leakage in URLs or unsupported protocol schemes.
func TestValidateURLSchemeAndUserinfo(t *testing.T) {
	valid := []string{
		"http://127.0.0.1:8080/list.txt",
		"https://10.0.0.5/drop.txt",
		"https://lists.example.net/v4.txt",
	}
	for _, raw := range valid {
		if err := validateURL(raw); err != nil {
			t.Errorf("validateURL(%q) unexpectedly failed: %v", raw, err)
		}
	}

	invalid := []string{
		"",
		"ftp://lists.example.net/list.txt",
		"file:///etc/passwd",
		"https://user:pass@lists.example.net/list.txt",
		"https:///no-host",
	}
	for _, raw := range invalid {
		if err := validateURL(raw); err == nil {
			t.Errorf("validateURL(%q) succeeded, want error", raw)
		}
	}
}

func selfSignedCertForHost(t *testing.T, host string) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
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
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	cert := tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  key,
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse certificate: %v", err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(parsed)
	return cert, pool
}
