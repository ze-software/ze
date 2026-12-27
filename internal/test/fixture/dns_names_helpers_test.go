// Related: dns_names_helpers.go -- compiled Go helper fixtures for name-resolution tests

package fixture

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	mdns "github.com/miekg/dns"
)

const testLoopbackEphemeral = "127.0.0.1:0"

// VALIDATES: all five compiled name-resolution helper fixtures register under
// their exact CLI names in the fixture registry.
// PREVENTS: .ci functional tests failing with unknown fixture names.
func TestDNSNamesHelpersRegistered(t *testing.T) {
	registered := Names()
	for _, want := range []string{
		fixtureDNSStub,
		fixtureDNSTCPSink,
		fixtureDNSUDPSink,
		fixtureDNSCheckFile,
		fixtureApplianceBuildNoDNSWarn,
	} {
		if !slices.Contains(registered, want) {
			t.Errorf("fixture registry omits %q", want)
		}
	}
}

// VALIDATES: dns/stub answers A and AAAA queries with multiple records per
// name, emits READY, and writes QUERY lines with remote IP to both stdout and
// --log-file.
// PREVENTS: broken stub DNS responses or missing query logs in .ci tests.
func TestDNSStubFixture(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "dns-stub.log")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	boundCh := make(chan netip.AddrPort, 1)
	doneCh := make(chan error, 1)
	var stdout, stderr bytes.Buffer

	runner := func() {
		doneCh <- runDNSStub(ctx, []string{
			"--listen", testLoopbackEphemeral,
			"--record", "svc.example.test=192.0.2.10",
			"--record", "svc.example.test=192.0.2.11",
			"--record", "svc.example.test=2001:db8::10",
			"--log-file", logPath,
		}, &stdout, &stderr, func(ap netip.AddrPort) { boundCh <- ap })
	}
	go runner()

	var addr netip.AddrPort
	select {
	case addr = <-boundCh:
	case err := <-doneCh:
		t.Fatalf("dns/stub exited early: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for dns/stub to bind")
	}

	client := &mdns.Client{Net: "udp", Timeout: 2 * time.Second}
	reqA := new(mdns.Msg)
	reqA.SetQuestion("svc.example.test.", mdns.TypeA)
	respA, _, err := client.Exchange(reqA, addr.String())
	if err != nil {
		t.Fatalf("A query: %v", err)
	}
	if len(respA.Answer) != 2 {
		t.Fatalf("A answers = %d, want 2: %v", len(respA.Answer), respA.Answer)
	}

	reqAAAA := new(mdns.Msg)
	reqAAAA.SetQuestion("svc.example.test.", mdns.TypeAAAA)
	respAAAA, _, err := client.Exchange(reqAAAA, addr.String())
	if err != nil {
		t.Fatalf("AAAA query: %v", err)
	}
	if len(respAAAA.Answer) != 1 {
		t.Fatalf("AAAA answers = %d, want 1: %v", len(respAAAA.Answer), respAAAA.Answer)
	}

	cancel()
	if err := <-doneCh; err != nil {
		t.Fatalf("dns/stub shutdown error: %v", err)
	}

	if !strings.Contains(stdout.String(), "READY") {
		t.Errorf("stdout missing READY: %q", stdout.String())
	}
	logRaw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read log file: %v", err)
	}
	logText := string(logRaw)
	for _, want := range []string{
		"QUERY svc.example.test. A FROM 127.0.0.1",
		"QUERY svc.example.test. AAAA FROM 127.0.0.1",
	} {
		if !strings.Contains(logText, want) {
			t.Errorf("log file missing %q:\n%s", want, logText)
		}
	}
}

// VALIDATES: dns/tcp-sink accepts TCP connections, logs ACCEPT lines with
// address family and remote endpoint to --log-file and stdout, and shuts down
// cleanly.
// PREVENTS: broken TCP sink helpers in dial-keeps-source-family .ci tests.
func TestDNSTCPSinkFixture(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "tcp-sink.log")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	boundCh := make(chan netip.AddrPort, 1)
	doneCh := make(chan error, 1)
	var stdout, stderr bytes.Buffer

	runner := func() {
		doneCh <- runDNSTCPSink(ctx, []string{
			"--listen", testLoopbackEphemeral,
			"--log-file", logPath,
		}, &stdout, &stderr, func(v4, _ netip.AddrPort) { boundCh <- v4 })
	}
	go runner()

	var addr netip.AddrPort
	select {
	case addr = <-boundCh:
	case err := <-doneCh:
		t.Fatalf("dns/tcp-sink exited early: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for dns/tcp-sink")
	}

	dialer := &net.Dialer{Timeout: 2 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr.String())
	if err != nil {
		t.Fatalf("dial tcp-sink: %v", err)
	}
	_ = conn.Close()

	// Wait briefly for ACCEPT log line to be flushed before cancel.
	if err := runDNSCheckFile(ctx, []string{
		"--non-empty", logPath,
		"--contains", "ACCEPT ipv4 127.0.0.1:",
		"--await", "3",
	}, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatalf("dns/check-file on tcp-sink log: %v", err)
	}

	cancel()
	if err := <-doneCh; err != nil {
		t.Fatalf("dns/tcp-sink shutdown: %v", err)
	}
}

// VALIDATES: dns/udp-sink records received UDP datagram payloads to --log-file
// and stdout and exits cleanly on cancel.
// PREVENTS: broken UDP sink helpers in syslog and NTP .ci tests.
func TestDNSUDPSinkFixture(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "udp-sink.log")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	boundCh := make(chan netip.AddrPort, 1)
	doneCh := make(chan error, 1)
	var stdout, stderr bytes.Buffer

	runner := func() {
		doneCh <- runDNSUDPSink(ctx, []string{
			"--listen", testLoopbackEphemeral,
			"--log-file", logPath,
			"--log-remote",
		}, &stdout, &stderr, func(ap netip.AddrPort) { boundCh <- ap })
	}
	go runner()

	var addr netip.AddrPort
	select {
	case addr = <-boundCh:
	case err := <-doneCh:
		t.Fatalf("dns/udp-sink exited early: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for dns/udp-sink")
	}

	dialer := &net.Dialer{Timeout: 2 * time.Second}
	conn, err := dialer.DialContext(ctx, "udp", addr.String())
	if err != nil {
		t.Fatalf("dial udp-sink: %v", err)
	}
	if _, err := conn.Write([]byte("<14>ze test syslog line\n")); err != nil {
		t.Fatalf("write udp-sink: %v", err)
	}
	_ = conn.Close()

	if err := runDNSCheckFile(ctx, []string{
		"--non-empty", logPath,
		"--contains", "FROM 127.0.0.1 ",
		"--contains", "ze test syslog line",
		"--await", "3",
	}, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatalf("dns/check-file on udp-sink log: %v", err)
	}

	cancel()
	if err := <-doneCh; err != nil {
		t.Fatalf("dns/udp-sink shutdown: %v", err)
	}
}

// VALIDATES: dns/check-file validates --empty, --non-empty, --contains,
// --not-contains, and --tar-glob + --tar-member without external shell tools.
// PREVENTS: false passes on missing/matching content or tar member extraction.
func TestDNSCheckFileFixture(t *testing.T) {
	dir := t.TempDir()
	emptyPath := filepath.Join(dir, "empty.log")
	if err := os.WriteFile(emptyPath, nil, 0o600); err != nil {
		t.Fatalf("write empty file: %v", err)
	}
	dataPath := filepath.Join(dir, "data.log")
	if err := os.WriteFile(dataPath, []byte("configured 192.0.2.53\n"), 0o600); err != nil {
		t.Fatalf("write data file: %v", err)
	}

	var out, errBuf bytes.Buffer
	if err := runDNSCheckFile(context.Background(), []string{"--empty", emptyPath}, &out, &errBuf); err != nil {
		t.Fatalf("--empty on empty file failed: %v", err)
	}
	if !strings.Contains(out.String(), "OK:") {
		t.Errorf("stdout missing OK: %q", out.String())
	}
	if err := runDNSCheckFile(context.Background(), []string{"--empty", dataPath}, &out, &errBuf); err == nil {
		t.Error("--empty unexpectedly accepted non-empty file")
	}
	if err := runDNSCheckFile(context.Background(), []string{
		"--non-empty", dataPath,
		"--contains", "192.0.2.53",
		"--not-contains", "decoy-marker",
	}, &out, &errBuf); err != nil {
		t.Fatalf("--non-empty/--contains/--not-contains failed: %v", err)
	}
	if err := runDNSCheckFile(context.Background(), []string{
		"--non-empty", dataPath,
		"--not-contains", "192.0.2.53",
	}, &out, &errBuf); err == nil {
		t.Error("--not-contains unexpectedly accepted matching substring")
	}

	// Build a .tar.gz archive and verify --tar-glob + --tar-member extraction.
	archivePath := filepath.Join(dir, "support-bundle.tar.gz")
	writeTestTarGz(t, archivePath, "dns/resolvers.txt", "origin: configured\nserver: 192.0.2.53\n")

	out.Reset()
	if err := runDNSCheckFile(context.Background(), []string{
		"--tar-glob", filepath.Join(dir, "support-*.tar.gz"),
		"--tar-member", "dns/resolvers.txt",
		"--contains", "192.0.2.53",
		"--not-contains", "HOST_MARKER",
	}, &out, &errBuf); err != nil {
		t.Fatalf("--tar-glob/--tar-member failed: %v", err)
	}
	if !strings.Contains(out.String(), "origin: configured") {
		t.Errorf("tar member stdout missing contents: %q", out.String())
	}

	orderedPath := filepath.Join(dir, "ordered.log")
	if err := os.WriteFile(orderedPath, []byte("seq3 before\nMARK\nseq1\nseq2\nseq3\n"), 0o600); err != nil {
		t.Fatalf("write ordered file: %v", err)
	}
	if err := runDNSCheckFile(context.Background(), []string{
		"--non-empty", orderedPath,
		"--after", "MARK",
		"--in-order",
		"--contains", "seq1",
		"--contains", "seq2",
		"--contains", "seq3",
	}, &out, &errBuf); err != nil {
		t.Fatalf("--after/--in-order failed: %v", err)
	}
	if err := runDNSCheckFile(context.Background(), []string{
		"--non-empty", orderedPath,
		"--after", "MARK",
		"--in-order",
		"--contains", "seq2",
		"--contains", "seq1",
	}, &out, &errBuf); err == nil {
		t.Error("--in-order unexpectedly accepted reversed order")
	}
	if err := runDNSCheckFile(context.Background(), []string{
		"--non-empty", orderedPath,
		"--after", "MISSING_MARK",
		"--contains", "seq1",
	}, &out, &errBuf); err == nil {
		t.Error("--after unexpectedly succeeded when marker missing")
	}
}

func writeTestTarGz(t *testing.T, archivePath, memberName, body string) {
	t.Helper()
	f, err := os.Create(archivePath)
	if err != nil {
		t.Fatalf("create archive: %v", err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	hdr := &tar.Header{
		Name: memberName,
		Mode: 0o600,
		Size: int64(len(body)),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatalf("write tar header: %v", err)
	}
	if _, err := tw.Write([]byte(body)); err != nil {
		t.Fatalf("write tar body: %v", err)
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close archive: %v", err)
	}
}
