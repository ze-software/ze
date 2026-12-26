// Design: docs/features/ai-first.md -- reachability probe timeout override tests

package diagnostic

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/network/source"
	"github.com/ze-software/ze/internal/core/redact"
)

// TestDoctorProbeTimeout verifies the DoctorProbeTimeoutEnv override only ever
// shortens a probe timeout (so functional tests fail fast against unreachable
// fixtures) and never lengthens it (so production keeps its per-check default).
func TestDoctorProbeTimeout(t *testing.T) {
	const def = 5 * time.Second

	// Unset: returns the per-check default.
	if got := DoctorProbeTimeout(def); got != def {
		t.Fatalf("unset: got %v, want %v", got, def)
	}

	t.Run("smaller override caps the timeout", func(t *testing.T) {
		if err := env.Set(DoctorProbeTimeoutEnv, "250ms"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = env.Set(DoctorProbeTimeoutEnv, "") })
		if got := DoctorProbeTimeout(def); got != 250*time.Millisecond {
			t.Fatalf("override 250ms with 5s default: got %v, want 250ms", got)
		}
		// A check whose own default is already smaller than the override keeps
		// its default -- the override is a cap, not a floor.
		if got := DoctorProbeTimeout(100 * time.Millisecond); got != 100*time.Millisecond {
			t.Fatalf("override 250ms with 100ms default: got %v, want 100ms", got)
		}
	})

	t.Run("larger override does not lengthen", func(t *testing.T) {
		if err := env.Set(DoctorProbeTimeoutEnv, "30s"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = env.Set(DoctorProbeTimeoutEnv, "") })
		if got := DoctorProbeTimeout(def); got != def {
			t.Fatalf("override 30s with 5s default: got %v, want %v (cap only shortens)", got, def)
		}
	})

	t.Run("invalid override falls back to default", func(t *testing.T) {
		if err := env.Set(DoctorProbeTimeoutEnv, "not-a-duration"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = env.Set(DoctorProbeTimeoutEnv, "") })
		if got := DoctorProbeTimeout(def); got != def {
			t.Fatalf("invalid override: got %v, want %v", got, def)
		}
	})
}

// TestDoctorProbeWritableDirRefusesAnEmptyPath pins the one input that must not
// be read as "writable": an unset config leaf arrives here as "".
//
// VALIDATES: an empty directory is an error rather than a silent success.
// PREVENTS: a check reporting a destination as usable because nothing was
// configured for it (docs/contributing/ze-go-style.md, "A zero value is never
// an answer").
func TestDoctorProbeWritableDirRefusesAnEmptyPath(t *testing.T) {
	if err := DoctorProbeWritableDir(""); err == nil {
		t.Fatal("an empty directory must be an error, not a writable destination")
	}
	if err := DoctorProbeWritableDir(t.TempDir()); err != nil {
		t.Fatalf("a fresh temp dir must be writable: %v", err)
	}
}

// TestDoctorHTTPReachable drives the HEAD probe against a live server and
// against a port nothing listens on.
//
// VALIDATES: a server that answers, with any status, is reachable; a closed
// port is an error.
// PREVENTS: a probe that reads a 404 as "unreachable" and sends the operator
// after a network fault that is not there.
func TestDoctorHTTPReachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)

	if err := DoctorHTTPReachable(srv.URL+"/version.json", time.Second); err != nil {
		t.Fatalf("live server: %v", err)
	}

	closed := srv.URL
	srv.Close()
	if err := DoctorHTTPReachable(closed, time.Second); err == nil {
		t.Fatal("closed port: reported reachable")
	}
}

// TestDoctorHTTPReachableFrom verifies source-address binding and refusal of
// unstated sources before any TCP socket opens.
//
// VALIDATES: DoctorHTTPReachableFrom binds the configured loopback source IP,
// accepts SourceAuto, and refuses SourceUnstated without contacting the server.
// PREVENTS: doctor HTTP HEAD probes falling back to OS-chosen source addresses.
func TestDoctorHTTPReachableFrom(t *testing.T) {
	var seen atomic.Value
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		seen.Store(r.RemoteAddr)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	if err := DoctorHTTPReachableFrom(srv.URL+"/version.json", source.SourceAddress{}, time.Second); err == nil {
		t.Fatal("unstated source: expected refusal")
	}
	if hits.Load() != 0 {
		t.Fatalf("unstated source sent %d probes, want 0", hits.Load())
	}

	if err := DoctorHTTPReachableFrom(srv.URL+"/version.json", source.SourceAddressAuto(), time.Second); err != nil {
		t.Fatalf("auto source: %v", err)
	}

	src, err := source.SourceAddressFromAddr(netip.MustParseAddr("127.0.0.2"))
	if err != nil {
		t.Fatalf("SourceAddressFromAddr: %v", err)
	}
	if err := DoctorHTTPReachableFrom(srv.URL+"/version.json", src, time.Second); err != nil {
		t.Fatalf("127.0.0.2 source: %v", err)
	}
	remote, _ := seen.Load().(string)
	host, _, splitErr := net.SplitHostPort(remote)
	if splitErr != nil {
		t.Fatalf("SplitHostPort(%q): %v", remote, splitErr)
	}
	if host != "127.0.0.2" {
		t.Fatalf("server saw remote host %q, want 127.0.0.2", host)
	}
}

// TestDoctorProbesUseSharedLookup proves DoctorTCPReachable,
// DoctorHTTPReachable, and DoctorHTTPReachableFrom resolve hostnames through
// Ze's registered DNS client and refuse when none is registered.
//
// VALIDATES: DoctorTCPReachable, DoctorHTTPReachable, and
// DoctorHTTPReachableFrom route hostnames through network.LookupHost instead
// of Go's default resolver or /etc/resolv.conf.
// PREVENTS: offline or daemon doctor probes leaking DNS queries to
// /etc/resolv.conf.
func TestDoctorProbesUseSharedLookup(t *testing.T) {
	t.Cleanup(network.SetHostsFilePath(filepath.Join(t.TempDir(), "no-hosts")))
	t.Cleanup(network.EnforceNoResolvConf())

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatalf("SplitHostPort: %v", err)
	}
	namedAddr := net.JoinHostPort("probe.ze-unit.invalid", port)
	namedURL := "http://" + namedAddr + "/health"

	// With no DNS client registered, every probe refuses without contacting srv.
	restoreNil := network.RegisterDNSClient(nil)
	if DoctorTCPReachable(namedAddr, time.Second) {
		restoreNil()
		t.Fatal("DoctorTCPReachable succeeded with no DNS client")
	}
	httpErr := DoctorHTTPReachable(namedURL, time.Second)
	if reason, _, ok := DoctorNoDNSServerReason(httpErr); !ok || reason != doctorNotCheckedNoConfig {
		restoreNil()
		t.Fatalf("DoctorHTTPReachable without DNS: err=%v, reason=%q ok=%v", httpErr, reason, ok)
	}
	fromErr := DoctorHTTPReachableFrom(namedURL, source.SourceAddressAuto(), time.Second)
	if reason, _, ok := DoctorNoDNSServerReason(fromErr); !ok || reason != doctorNotCheckedNoConfig {
		restoreNil()
		t.Fatalf("DoctorHTTPReachableFrom without DNS: err=%v, reason=%q ok=%v", fromErr, reason, ok)
	}
	if hits.Load() != 0 {
		restoreNil()
		t.Fatalf("server received %d requests without DNS, want 0", hits.Load())
	}
	restoreNil()

	// With a DNS client registered, all three probes reach the resolved server.
	restoreClient := network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
		if name == "probe.ze-unit.invalid" && qtype == network.DNSTypeA {
			return []string{"127.0.0.1"}, 60, "NOERROR", nil
		}
		return nil, 0, "NOERROR", nil
	}))
	t.Cleanup(restoreClient)

	if !DoctorTCPReachable(namedAddr, time.Second) {
		t.Fatal("DoctorTCPReachable failed with registered DNS client")
	}
	if err := DoctorHTTPReachable(namedURL, time.Second); err != nil {
		t.Fatalf("DoctorHTTPReachable with registered DNS client: %v", err)
	}
	if err := DoctorHTTPReachableFrom(namedURL, source.SourceAddressAuto(), time.Second); err != nil {
		t.Fatalf("DoctorHTTPReachableFrom with registered DNS client: %v", err)
	}
	if hits.Load() < 2 {
		t.Fatalf("server received %d HTTP requests, want at least 2", hits.Load())
	}
}

// TestDoctorNoDNSServerReason verifies classification of every no-DNS-server
// refusal shape (including wrapped *url.Error and redact.URLError) versus
// ordinary network failures.
//
// VALIDATES: AC-17 helper classifies no-DNS-server and sourceless-server
// refusals as "not checked, ..." while leaving ordinary dial errors false.
// PREVENTS: offline ze doctor reporting a destination as unreachable when no
// DNS server is configured or when the configured server states no source.
func TestDoctorNoDNSServerReason(t *testing.T) {
	noServer := network.NoServerError("archive.example.net", network.NoServerSpec{
		Reason: network.NoServerNoneConfiguredOrLearned,
	})
	wrappedURL := redact.URLError(&url.Error{
		Op:  "Head",
		URL: "https://archive.example.net/configs",
		Err: noServer,
	})
	reason, fix, ok := DoctorNoDNSServerReason(wrappedURL)
	if !ok || reason != "not checked, no DNS server in the configuration" {
		t.Fatalf("default refusal: reason=%q ok=%v", reason, ok)
	}
	if fix != "set system name-server 192.0.2.53 source-address auto" {
		t.Fatalf("default refusal fix=%q", fix)
	}

	sourceless := network.NoServerError("archive.example.net", network.NoServerSpec{
		Reason:                network.NoServerConfiguredSourceless,
		FirstSourcelessServer: "198.51.100.53",
	})
	reason, fix, ok = DoctorNoDNSServerReason(&url.Error{Op: "Head", URL: "https://archive.example.net", Err: sourceless})
	if !ok || reason != "not checked, system name-server 198.51.100.53 states no source-address" {
		t.Fatalf("sourceless refusal: reason=%q ok=%v", reason, ok)
	}
	if fix != "set system name-server 198.51.100.53 source-address auto" {
		t.Fatalf("sourceless refusal fix=%q", fix)
	}

	if reason, _, ok := DoctorNoDNSServerReason(network.ErrNoDNSServer); !ok || reason != "not checked, no DNS server in the configuration" {
		t.Fatalf("sentinel refusal: reason=%q ok=%v", reason, ok)
	}

	if _, _, ok := DoctorNoDNSServerReason(errors.New("connection refused")); ok {
		t.Fatal("ordinary dial error must not match DoctorNoDNSServerReason")
	}
}
