// Design: docs/architecture/appliance/builder.md -- managed hub and first-start DNS seed keys
// Related: cache.go, cmd_kernel.go, cmd_push.go, cmd_config_push.go, cmd_init.go, cmd_assemble.go

package appliance

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/configupload"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/zefs"
)

func loopbackDNSClient(t *testing.T, wantHost string, hits *atomic.Int32) network.DNSClient {
	t.Helper()
	return network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
		if !strings.EqualFold(name, wantHost) {
			return nil, 0, "NXDOMAIN", nil
		}
		hits.Add(1)
		if qtype == 1 {
			return []string{"127.0.0.1"}, 60, "NOERROR", nil
		}
		return nil, 0, "NOERROR", nil
	})
}

func serverPort(t *testing.T, rawURL string) string {
	t.Helper()
	parsed, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	_, port, err := net.SplitHostPort(parsed.Host)
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func runCapturingStderr(t *testing.T, fn func() int) (code int, stderr string) {
	t.Helper()
	stderr = captureStderr(t, func() {
		code = fn()
	})
	return code, stderr
}

func assertNoDNSServerRefusal(t *testing.T, label string, err error) {
	t.Helper()
	opErr, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("%s error = %T (%v), want *opererr.Error no-DNS-server refusal", label, err, err)
	}
	if !strings.Contains(opErr.Problem(), "no DNS server") {
		t.Fatalf("%s problem = %q, want substring %q", label, opErr.Problem(), "no DNS server")
	}
}

// VALIDATES: defaultHTTPGet, downloadFirmwareBlob, doPushUpdater, and
// sshExecReal all dial hostnames through Ze's network DNS resolver and fail
// closed with Ze's no-DNS-server refusal when no DNS client is registered.
// PREVENTS: appliance HTTP/SSH helpers silently falling back to Go's default
// resolver or /etc/resolv.conf.
func TestApplianceHTTPAndSSHUseNetworkDNS(t *testing.T) {
	t.Run("defaultHTTPGet", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "ok") //nolint:errcheck // test server
		}))
		defer srv.Close()
		hostURL := "http://artifact.example.invalid:" + serverPort(t, srv.URL) + "/blob"

		undoNil := network.RegisterDNSClient(nil)
		resp, err := defaultHTTPGet(hostURL)
		undoNil()
		if err == nil {
			_ = resp.Body.Close() //nolint:errcheck // test cleanup
			t.Fatal("defaultHTTPGet succeeded without a DNS client")
		}
		assertNoDNSServerRefusal(t, "defaultHTTPGet", err)

		var hits atomic.Int32
		undoDNS := network.RegisterDNSClient(loopbackDNSClient(t, "artifact.example.invalid", &hits))
		defer undoDNS()
		resp, err = defaultHTTPGet(hostURL)
		if err != nil {
			t.Fatalf("defaultHTTPGet with DNS client failed: %v", err)
		}
		body, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close() //nolint:errcheck // test cleanup
		if readErr != nil {
			t.Fatal(readErr)
		}
		if string(body) != "ok" {
			t.Fatalf("body = %q, want %q", string(body), "ok")
		}
		if hits.Load() == 0 {
			t.Fatal("expected DNS client to be queried")
		}
	})

	t.Run("downloadFirmwareBlob", func(t *testing.T) {
		pinned := []byte("firmware-bytes")
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write(pinned) //nolint:errcheck,gosec // test server
		}))
		defer srv.Close()
		blob := kernelbuilder.FirmwareBlob{
			Path:   "i915/test.bin",
			Commit: strings.Repeat("b", 40),
			SHA256: firmwareDigest(pinned),
		}
		hostURL := "http://firmware.example.invalid:" + serverPort(t, srv.URL) + "/fw"
		dest := filepath.Join(t.TempDir(), "i915", "test.bin")

		undoNil := network.RegisterDNSClient(nil)
		err := downloadFirmwareBlob(hostURL, dest, blob)
		undoNil()
		if err == nil {
			t.Fatal("downloadFirmwareBlob succeeded without a DNS client")
		}
		assertNoDNSServerRefusal(t, "downloadFirmwareBlob", err)

		var hits atomic.Int32
		undoDNS := network.RegisterDNSClient(loopbackDNSClient(t, "firmware.example.invalid", &hits))
		defer undoDNS()
		if err := downloadFirmwareBlob(hostURL, dest, blob); err != nil {
			t.Fatalf("downloadFirmwareBlob with DNS client failed: %v", err)
		}
		if hits.Load() == 0 {
			t.Fatal("expected DNS client to be queried")
		}
	})

	t.Run("doPushUpdater", func(t *testing.T) {
		disk, _, _ := pushDiskFixture("valid")
		var reached atomic.Bool
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			reached.Store(true)
			w.WriteHeader(http.StatusUnauthorized)
		}))
		defer srv.Close()
		hostURL := "https://device.example.invalid:" + serverPort(t, srv.URL) + "/"
		tlsCfg := &tls.Config{InsecureSkipVerify: true} //nolint:gosec // test-only loopback TLS server

		undoNil := network.RegisterDNSClient(nil)
		err := doPushUpdater(hostURL, writePushFixture(t, disk), "tok", tlsCfg, pushOpts{})
		undoNil()
		if err == nil {
			t.Fatal("doPushUpdater succeeded without a DNS client")
		}
		assertNoDNSServerRefusal(t, "doPushUpdater", err)

		var hits atomic.Int32
		undoDNS := network.RegisterDNSClient(loopbackDNSClient(t, "device.example.invalid", &hits))
		defer undoDNS()
		_ = doPushUpdater(hostURL, writePushFixture(t, disk), "tok", tlsCfg, pushOpts{})
		if hits.Load() == 0 {
			t.Fatal("expected DNS client to be queried by doPushUpdater")
		}
		if !reached.Load() {
			t.Fatal("expected doPushUpdater to reach the TLS server via Ze DNS")
		}
	})

	t.Run("sshExecReal", func(t *testing.T) {
		peer := newConfigPushSSHPeer(t, 0, configupload.Receipt, false)
		_, port, err := net.SplitHostPort(peer.listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		target := net.JoinHostPort("router.example.invalid", port)

		undoNil := network.RegisterDNSClient(nil)
		res := sshExecReal(target, "operator", configupload.Subsystem, "set system host-name router\n")
		undoNil()
		if res.Err == nil {
			t.Fatal("sshExecReal succeeded without a DNS client")
		}
		assertNoDNSServerRefusal(t, "sshExecReal", res.Err)
	})
}

// VALIDATES: appliance init --managed and appliance assemble refuse a managed
// hub written as a hostname when no first-start DNS server is supplied, accept
// an IP hub without DNS, refuse a hostname as --system-name-server, and store
// both KeyManagedHubAddress and KeyManagedFirstStartDNS in database.zefs when
// supplied.
// PREVENTS: a managed appliance image being built with an unresolvable hub
// hostname and no first-start DNS server.
func TestApplianceManagedHubAndFirstStartDNS(t *testing.T) {
	origBaseDir := baseDir
	t.Cleanup(func() { baseDir = origBaseDir })

	dir := t.TempDir()
	baseDir = dir
	t.Setenv("ZE_APPLIANCE_SSH_PASSWORD", "test-password")
	t.Setenv("ZE_SYSTEM_NAME_SERVER", "")
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	t.Run("hub by hostname without DNS refused and creates nothing", func(t *testing.T) {
		code, stderr := runCapturingStderr(t, func() int {
			return runInit([]string{"--managed", "--hub", "hub.example.net:1791", "edge-refused"})
		})
		if code == exitOK {
			t.Fatal("runInit accepted hostname hub without DNS server")
		}
		for _, want := range []string{"hub.example.net", "IP address", "--system-name-server"} {
			if !strings.Contains(stderr, want) {
				t.Errorf("stderr missing %q:\n%s", want, stderr)
			}
		}
		if _, err := os.Stat(AppliancePath(dir, "edge-refused")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("refused init created directory %s (stat: %v)", AppliancePath(dir, "edge-refused"), err)
		}
	})

	t.Run("hostname as system-name-server refused", func(t *testing.T) {
		code, _ := runCapturingStderr(t, func() int {
			return runInit([]string{
				"--managed",
				"--hub", "hub.example.net:1791",
				"--system-name-server", "dns.example.net",
				"edge-baddns",
			})
		})
		if code == exitOK {
			t.Fatal("runInit accepted hostname as --system-name-server")
		}
		if _, err := os.Stat(AppliancePath(dir, "edge-baddns")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("refused init created directory %s", AppliancePath(dir, "edge-baddns"))
		}
	})

	t.Run("hub by IP without DNS accepted and stored", func(t *testing.T) {
		code, stderr := runCapturingStderr(t, func() int {
			return runInit([]string{"--managed", "--hub", "192.0.2.10:1791", "edge-ip"})
		})
		if code != exitOK {
			t.Fatalf("runInit failed for IP hub: %s", stderr)
		}
		code, stderr = runCapturingStderr(t, func() int {
			return runAssemble([]string{"--keep", "edge-ip"})
		})
		if code != exitOK {
			t.Fatalf("runAssemble failed: %s", stderr)
		}
		store, err := zefs.Open(databasePath(dir, "edge-ip"))
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close() //nolint:errcheck // test cleanup
		gotHub, err := store.ReadFile(zefs.KeyManagedHubAddress.Pattern)
		if err != nil {
			t.Fatalf("missing %s: %v", zefs.KeyManagedHubAddress.Pattern, err)
		}
		if string(gotHub) != "192.0.2.10:1791" {
			t.Fatalf("hub = %q, want %q", string(gotHub), "192.0.2.10:1791")
		}
		if _, err := store.ReadFile(zefs.KeyManagedFirstStartDNS.Pattern); err == nil {
			t.Fatalf("unexpected %s written when no DNS server was given", zefs.KeyManagedFirstStartDNS.Pattern)
		}
	})

	t.Run("hub by hostname with system-name-server stores both keys in ZeFS", func(t *testing.T) {
		code, stderr := runCapturingStderr(t, func() int {
			return runInit([]string{
				"--managed",
				"--hub", "hub.example.net:1791",
				"--system-name-server", "192.0.2.53 source-address auto",
				"edge-dns",
			})
		})
		if code != exitOK {
			t.Fatalf("runInit failed with --system-name-server: %s", stderr)
		}
		code, stderr = runCapturingStderr(t, func() int {
			return runAssemble([]string{"--keep", "edge-dns"})
		})
		if code != exitOK {
			t.Fatalf("runAssemble failed: %s", stderr)
		}
		store, err := zefs.Open(databasePath(dir, "edge-dns"))
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close() //nolint:errcheck // test cleanup
		gotHub, err := store.ReadFile(zefs.KeyManagedHubAddress.Pattern)
		if err != nil {
			t.Fatalf("missing %s: %v", zefs.KeyManagedHubAddress.Pattern, err)
		}
		if string(gotHub) != "hub.example.net:1791" {
			t.Fatalf("hub = %q, want %q", string(gotHub), "hub.example.net:1791")
		}
		gotDNS, err := store.ReadFile(zefs.KeyManagedFirstStartDNS.Pattern)
		if err != nil {
			t.Fatalf("missing %s: %v", zefs.KeyManagedFirstStartDNS.Pattern, err)
		}
		if string(gotDNS) != "192.0.2.53 source-address auto" {
			t.Fatalf("first-start DNS = %q, want %q", string(gotDNS), "192.0.2.53 source-address auto")
		}
	})
}
