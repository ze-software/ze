// Design: docs/architecture/testing/ci-format.md -- unit tests for VRF client capture, decoy watch, and marker fixtures
// Related: vrf_clients_capture_fixture.go -- implementations under test

package fixture

import (
	"bytes"
	"context"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func buildBMPInitForTest() []byte {
	// RFC 7854 Initiation: version 3, length 6 (header-only minimal Initiation), type 4.
	return []byte{3, 0, 0, 0, 6, 4}
}

// VALIDATES: client/vrf-bmp-collector logs Initiation source IPs, holds sessions open until
// close or cancel, and rejects malformed non-Initiation first frames.
// PREVENTS: BMP collector premature close or missing source-IP verification in VRF tests.
func TestVRFBMPCollectorFixture(t *testing.T) {
	t.Parallel()
	logPath := filepath.Join(t.TempDir(), "bmp.log")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	boundCh := make(chan netip.AddrPort, 1)
	doneCh := make(chan error, 1)
	var stdout, stderr bytes.Buffer

	runner := func() {
		doneCh <- runVRFBMPCollector(ctx, []string{
			"--listen", testLoopbackEphemeral,
			"--log-file", logPath,
		}, &stdout, &stderr, func(ap netip.AddrPort) { boundCh <- ap })
	}
	go runner()

	var addr netip.AddrPort
	select {
	case addr = <-boundCh:
	case err := <-doneCh:
		t.Fatalf("client/vrf-bmp-collector exited early: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for client/vrf-bmp-collector")
	}

	dialer := &net.Dialer{Timeout: 2 * time.Second}

	// Send a non-Initiation frame first; collector must close it without logging.
	badConn, err := dialer.DialContext(ctx, "tcp", addr.String())
	if err != nil {
		t.Fatalf("dial bad bmp conn: %v", err)
	}
	if _, writeErr := badConn.Write([]byte{3, 0, 0, 0, 6, 0}); writeErr != nil {
		t.Fatalf("write bad bmp frame: %v", writeErr)
	}
	_ = badConn.Close()

	// Send valid Initiation and hold connection open briefly while verifying receipt.
	conn, err := dialer.DialContext(ctx, "tcp", addr.String())
	if err != nil {
		t.Fatalf("dial bmp conn: %v", err)
	}
	if _, writeErr := conn.Write(buildBMPInitForTest()); writeErr != nil {
		t.Fatalf("write bmp init: %v", writeErr)
	}

	if err := runDNSCheckFile(ctx, []string{
		"--non-empty", logPath,
		"--contains", "INITIATION FROM 127.0.0.1",
		"--await", "3",
	}, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		_ = conn.Close()
		t.Fatalf("dns/check-file on bmp log: %v", err)
	}
	_ = conn.Close()

	cancel()
	if err := <-doneCh; err != nil {
		t.Fatalf("client/vrf-bmp-collector shutdown: %v", err)
	}
}

// VALIDATES: client/vrf-decoy-watch initializes an empty log file at READY and records
// any leaked UDP datagram or TCP connection along with its port and remote IP.
// PREVENTS: silent false-negatives if decoy listeners fail to capture default-table leaks.
func TestVRFDecoyWatchFixture(t *testing.T) {
	t.Parallel()
	logPath := filepath.Join(t.TempDir(), "decoy.log")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	type boundInfo struct {
		udp []netip.AddrPort
		tcp []netip.AddrPort
	}
	boundCh := make(chan boundInfo, 1)
	doneCh := make(chan error, 1)
	var stdout, stderr bytes.Buffer

	runner := func() {
		doneCh <- runVRFDecoyWatch(ctx, []string{
			"--bind", "127.0.0.1",
			"--udp", "0",
			"--tcp", "0",
			"--log-file", logPath,
		}, &stdout, &stderr, func(u, tcp []netip.AddrPort) {
			boundCh <- boundInfo{udp: u, tcp: tcp}
		})
	}
	go runner()

	var info boundInfo
	select {
	case info = <-boundCh:
	case err := <-doneCh:
		t.Fatalf("client/vrf-decoy-watch exited early: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for client/vrf-decoy-watch")
	}

	if err := runDNSCheckFile(ctx, []string{"--empty", logPath}, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatalf("decoy log not initialized empty: %v", err)
	}

	dialer := &net.Dialer{Timeout: 2 * time.Second}
	uConn, err := dialer.DialContext(ctx, "udp", info.udp[0].String())
	if err != nil {
		t.Fatalf("dial decoy udp: %v", err)
	}
	if _, writeErr := uConn.Write([]byte("leak")); writeErr != nil {
		t.Fatalf("write decoy udp: %v", writeErr)
	}
	_ = uConn.Close()

	tConn, err := dialer.DialContext(ctx, "tcp", info.tcp[0].String())
	if err != nil {
		t.Fatalf("dial decoy tcp: %v", err)
	}
	_ = tConn.Close()

	if err := runDNSCheckFile(ctx, []string{
		"--non-empty", logPath,
		"--contains", "LEAK UDP :0 FROM 127.0.0.1",
		"--contains", "LEAK TCP :0 FROM 127.0.0.1",
		"--await", "3",
	}, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatalf("dns/check-file on decoy log: %v", err)
	}

	cancel()
	if err := <-doneCh; err != nil {
		t.Fatalf("client/vrf-decoy-watch shutdown: %v", err)
	}
}

// VALIDATES: client/vrf-file-mark appends a marker line to every target log file.
// PREVENTS: missing post-delete log boundaries in VRF recreate tests.
func TestVRFFileMarkFixture(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	first := filepath.Join(dir, "first.log")
	second := filepath.Join(dir, "second.log")
	if err := os.WriteFile(first, []byte("before\n"), 0o600); err != nil {
		t.Fatalf("seed first: %v", err)
	}

	if err := runVRFFileMark(context.Background(), []string{
		"--marker", "AFTER_DELETE",
		"--file", first,
		"--file", second,
	}); err != nil {
		t.Fatalf("runVRFFileMark: %v", err)
	}

	for _, path := range []string{first, second} {
		if err := runDNSCheckFile(context.Background(), []string{
			"--non-empty", path,
			"--contains", "AFTER_DELETE",
		}, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
			t.Fatalf("check %s: %v", path, err)
		}
	}
}
