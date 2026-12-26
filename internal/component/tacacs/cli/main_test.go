// Design: docs/architecture/aaa-tacacs.md -- ze tacacs show reachability probe
//
// VALIDATES: `ze tacacs show <config>` probes every TACACS+ server the config
//   names and reports each one's reachability as a row, with the verdict over
//   all of them as the exit code.
// PREVENTS: the deleted `--json` flag coming back as a second, hand-written
//   renderer, and a probe that reports a listening server unreachable or a
//   released port reachable.

package cli

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	// The probe parses a config file, so the TACACS+ YANG module has to be
	// registered for `system { authentication { tacacs ... } }` to parse. The
	// shipped binaries get it through internal/component/plugin/all.
	tacacspkg "github.com/ze-software/ze/internal/component/tacacs"
	_ "github.com/ze-software/ze/internal/component/tacacs/yang"
	"github.com/ze-software/ze/internal/core/network"
)

// writeProbeConfig writes a config naming one TACACS+ server at host:port with
// source-address auto and answers the config's path.
//
// One server per config, because the server list is keyed by address: two
// entries on 127.0.0.1 collide and the second is stored under a disambiguated
// key that is no longer a dialable address.
func writeProbeConfig(t *testing.T, name, address string) string {
	t.Helper()

	host, port, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatalf("split %q: %v", address, err)
	}
	configPath := filepath.Join(t.TempDir(), name)
	config := "system {\n\tauthentication {\n\t\ttacacs {\n" +
		"\t\t\tserver " + host + " { port " + port + "; key \"probe\"; source-address auto; }\n" +
		"\t\t\ttimeout 1;\n\t\t}\n\t}\n}\n"
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return configPath
}

// TestProbeBindsConfiguredSource verifies ze tacacs show dials from each
// server's configured source-address and refuses missing source without dialing.
//
// VALIDATES: AC-20 -- ze tacacs show probes from the server's source-address.
// PREVENTS: offline probes dialing from the kernel's choice instead of the
// configured source.
func TestProbeBindsConfiguredSource(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	accepted := make(chan string, 1)
	go func() {
		conn, acceptErr := ln.Accept()
		if acceptErr != nil {
			return
		}
		host, _, _ := net.SplitHostPort(conn.RemoteAddr().String())
		accepted <- host
		_ = conn.Close()
	}()

	// Explicit 127.0.0.1 source reaches the listener from 127.0.0.1.
	results := probeServers(tacacspkg.ExtractedConfig{
		Servers: []tacacspkg.TacacsServer{{Address: ln.Addr().String(), SourceAddress: "127.0.0.1"}},
		Timeout: time.Second,
	})
	if len(results) != 1 || !results[0].Reachable {
		t.Fatalf("explicit source probe = %#v, want reachable", results)
	}
	select {
	case got := <-accepted:
		if got != "127.0.0.1" {
			t.Fatalf("peer saw source %q, want 127.0.0.1", got)
		}
	case <-time.After(time.Second):
		t.Fatal("listener did not accept probe")
	}

	// Missing source sends nothing and reports source-address error.
	bad := probeServers(tacacspkg.ExtractedConfig{
		Servers: []tacacspkg.TacacsServer{{Address: ln.Addr().String()}},
		Timeout: 200 * time.Millisecond,
	})
	if len(bad) != 1 || bad[0].Reachable || !strings.Contains(bad[0].Error, "source-address") {
		t.Fatalf("missing source probe = %#v, want unreachable with source-address error", bad)
	}
	select {
	case got := <-accepted:
		t.Fatalf("missing source probe dialed listener from %q", got)
	case <-time.After(150 * time.Millisecond):
	}
}

// listening answers the address of a listener this test owns, which a probe
// against it reports as reachable.
func listening(t *testing.T) string {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() {
		_ = listener.Close()
	})
	return listener.Addr().String()
}

// released answers the address of a listener that has been closed, which a
// probe against it reports as unreachable without waiting for a timeout.
func released(t *testing.T) string {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for a released port: %v", err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatalf("release the port: %v", err)
	}
	return address
}

func TestProbeReportsEachServerReachability(t *testing.T) {
	reachable := listening(t)
	unreachable := released(t)

	for name, testCase := range map[string]struct {
		address string
		up      bool
	}{
		"listening server": {address: reachable, up: true},
		"released port":    {address: unreachable},
	} {
		t.Run(name, func(t *testing.T) {
			results, code := probeConfig([]string{writeProbeConfig(t, "probe.conf", testCase.address)})
			if code != exitOK {
				t.Fatalf("probeConfig code = %d, want %d", code, exitOK)
			}
			if len(results) != 1 {
				t.Fatalf("probeConfig answered %#v, want one row", results)
			}
			row := results[0]
			if row.Address != testCase.address {
				t.Errorf("row address = %q, want %q", row.Address, testCase.address)
			}
			if row.Reachable != testCase.up {
				t.Errorf("row reachable = %t, want %t: %#v", row.Reachable, testCase.up, row)
			}
			if (row.Error == "") != testCase.up {
				t.Errorf("row error = %q, want one only when unreachable", row.Error)
			}
			if row.RTT == "" || row.Port == 0 {
				t.Errorf("row lost its rtt or port: %#v", row)
			}
		})
	}
}

// An unreachable server is a ROW, not a failure of the probe: the rows are the
// answer, and the verdict over all of them is the exit code.
func TestProbeAnswersEvenWhenNoServerIsReachable(t *testing.T) {
	configPath := writeProbeConfig(t, "all-down.conf", released(t))

	results, code := probeConfig([]string{configPath})
	if code != exitOK {
		t.Fatalf("probeConfig code = %d, want %d", code, exitOK)
	}
	if len(results) != 1 {
		t.Fatalf("probeConfig answered %#v, want one row", results)
	}
	if got := showExitCode(results); got != exitAllUnreach {
		t.Errorf("showExitCode = %d, want %d", got, exitAllUnreach)
	}
}

// TestProbeResolvesHostnameViaSharedLookup proves ze tacacs show probes server
// hostnames through network.RealDialer / network.RegisterDNSClient and fails
// closed without a DNS client.
//
// VALIDATES: spec-names-never-through-resolv-conf Section 3 -- TACACS+ CLI
// probe uses network.RealDialer.
// PREVENTS: offline TACACS+ probe consulting Go's default resolver or
// /etc/resolv.conf.
func TestProbeResolvesHostnameViaSharedLookup(t *testing.T) {
	const tacacsHost = "tacacs-cli.ze-unit.invalid"

	t.Cleanup(network.SetHostsFilePath(""))

	addr := listening(t)
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("split listener addr: %v", err)
	}
	hostPort := net.JoinHostPort(tacacsHost, port)

	t.Run("routes-through-registered-dns-client", func(t *testing.T) {
		var queried atomic.Int32
		restore := network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
			if name != tacacsHost {
				t.Errorf("DNS queried %q, want %q", name, tacacsHost)
			}
			queried.Add(1)
			if qtype == network.DNSTypeA {
				return []string{"127.0.0.1"}, 60, "NOERROR", nil
			}
			return nil, 60, "NOERROR", nil
		}))
		t.Cleanup(restore)

		results := probeServers(tacacspkg.ExtractedConfig{
			Servers: []tacacspkg.TacacsServer{{Address: hostPort, SourceAddress: "auto"}},
			Timeout: time.Second,
		})
		if len(results) != 1 || !results[0].Reachable {
			t.Fatalf("probeServers via registered DNS = %#v, want reachable", results)
		}
		if queried.Load() == 0 {
			t.Fatal("expected registered DNS client to be queried")
		}
	})

	t.Run("fails-closed-without-dns-client", func(t *testing.T) {
		restore := network.RegisterDNSClient(nil)
		t.Cleanup(restore)

		results := probeServers(tacacspkg.ExtractedConfig{
			Servers: []tacacspkg.TacacsServer{{Address: hostPort, SourceAddress: "auto"}},
			Timeout: time.Second,
		})
		if len(results) != 1 || results[0].Reachable || !strings.Contains(results[0].Error, "no DNS server") {
			t.Fatalf("probeServers without DNS = %#v, want unreachable with no DNS server error", results)
		}
	})
}
