// Design: docs/architecture/provisioning/tftp-server.md -- TFTP server source access enforcement and reload

package tftpserver

import (
	"encoding/binary"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/tftp"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func sendRRQAndReadReply(t *testing.T, clientIP net.IP, srvAddr *net.UDPAddr) []byte {
	t.Helper()
	client, err := net.ListenUDP("udp4", &net.UDPAddr{IP: clientIP, Port: 0})
	if err != nil {
		t.Fatalf("listen client %s: %v", clientIP, err)
	}
	defer closeUDP(t, client)

	rrq := buildRRQPacket("ipxe.efi", "octet")
	if _, err := client.WriteToUDP(rrq, srvAddr); err != nil {
		t.Fatalf("write RRQ from %s: %v", clientIP, err)
	}
	if err := client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	buf := make([]byte, 1024)
	n, from, err := client.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("read reply to %s: %v", clientIP, err)
	}
	if n >= 4 && binary.BigEndian.Uint16(buf[0:2]) == tftp.OpDATA {
		ack := make([]byte, 4)
		binary.BigEndian.PutUint16(ack[0:2], tftp.OpACK)
		binary.BigEndian.PutUint16(ack[2:4], binary.BigEndian.Uint16(buf[2:4]))
		if _, err := client.WriteToUDP(ack, from); err != nil {
			t.Fatalf("write ACK from %s: %v", clientIP, err)
		}
	}
	return buf[:n]
}

func assertTFTPDataReply(t *testing.T, pkt []byte, wantPayload string) {
	t.Helper()
	if len(pkt) < 4 {
		t.Fatalf("reply too short: %d bytes", len(pkt))
	}
	op := binary.BigEndian.Uint16(pkt[0:2])
	if op != tftp.OpDATA {
		t.Fatalf("opcode = %d, want OpDATA (%d)", op, tftp.OpDATA)
	}
	if got := string(pkt[4:]); got != wantPayload {
		t.Fatalf("DATA payload = %q, want %q", got, wantPayload)
	}
}

func assertTFTPAccessViolation(t *testing.T, pkt []byte) {
	t.Helper()
	if len(pkt) < 4 {
		t.Fatalf("error reply too short: %d bytes", len(pkt))
	}
	op := binary.BigEndian.Uint16(pkt[0:2])
	if op != tftp.OpERROR {
		t.Fatalf("opcode = %d, want OpERROR (%d)", op, tftp.OpERROR)
	}
	code := binary.BigEndian.Uint16(pkt[2:4])
	if code != tftp.CodeAccessViolation {
		t.Fatalf("error code = %d, want CodeAccessViolation (%d)", code, tftp.CodeAccessViolation)
	}
}

// TestTFTPSourceAccessAdmitRefuseError2 proves that the TFTP listener admits
// allowed sources, replies with TFTP ERROR 2 (Access violation) to refused
// sources before opening any file, counts refusals by reason, and honors an
// atomic policy swap without rebinding.
// VALIDATES: spec-service-source-access-lists AC-17, AC-18, AC-24.
// PREVENTS: refused TFTP clients receiving files or silent timeouts instead of
// ERROR 2, or missing refusal counters by reason.
func TestTFTPSourceAccessAdmitRefuseError2(t *testing.T) {
	t.Parallel()

	rootDir := t.TempDir()
	const payload = "boot-image"
	if err := os.WriteFile(filepath.Join(rootDir, "ipxe.efi"), []byte(payload), 0o644); err != nil {
		t.Fatal(err)
	}

	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeUDP(t, conn) })

	p1, err := sourceaccess.Build("service tftp-server", []string{"127.0.0.1/32"}, nil, policygroup.Lookup{})
	if err != nil {
		t.Fatalf("build allow policy: %v", err)
	}
	var access atomic.Pointer[sourceaccess.Policy]
	access.Store(p1)

	var (
		mu      sync.Mutex
		reasons []string
	)
	counters := &sourceaccess.Counters{
		Report: func(reason string) {
			mu.Lock()
			reasons = append(reasons, reason)
			mu.Unlock()
		},
	}

	gen := newTransferGeneration()
	t.Cleanup(func() { gen.end(slogutil.DiscardLogger()) })
	sem := make(chan struct{}, 4)
	go serveLimitedWithIssues(gen, conn, rootDir, sem, defaultLimits(), &access, counters, slogutil.DiscardLogger(), nil, nil, nil)

	srvAddr, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		t.Fatal("unexpected listener address type")
	}

	pkt := sendRRQAndReadReply(t, net.IPv4(127, 0, 0, 1), srvAddr)
	assertTFTPDataReply(t, pkt, payload)
	if counters.NotAllowed() != 0 || counters.Denied() != 0 {
		t.Fatalf("admitted RRQ incremented refusal counters: not-allowed=%d denied=%d",
			counters.NotAllowed(), counters.Denied())
	}

	pkt = sendRRQAndReadReply(t, net.IPv4(127, 0, 0, 2), srvAddr)
	assertTFTPAccessViolation(t, pkt)
	if counters.NotAllowed() != 1 || counters.Denied() != 0 {
		t.Fatalf("not-allowed refusal counts = (%d, %d), want (1, 0)",
			counters.NotAllowed(), counters.Denied())
	}

	p2, err := sourceaccess.Build("service tftp-server", []string{"127.0.0.0/8"}, []string{"127.0.0.2/32"}, policygroup.Lookup{})
	if err != nil {
		t.Fatalf("build deny policy: %v", err)
	}
	access.Store(p2)

	pkt = sendRRQAndReadReply(t, net.IPv4(127, 0, 0, 2), srvAddr)
	assertTFTPAccessViolation(t, pkt)
	if counters.NotAllowed() != 1 || counters.Denied() != 1 {
		t.Fatalf("denied refusal counts = (%d, %d), want (1, 1)",
			counters.NotAllowed(), counters.Denied())
	}

	pkt = sendRRQAndReadReply(t, net.IPv4(127, 0, 0, 1), srvAddr)
	assertTFTPDataReply(t, pkt, payload)

	mu.Lock()
	gotReasons := slices.Clone(reasons)
	mu.Unlock()
	wantReasons := []string{"not-allowed", "denied"}
	if !slices.Equal(gotReasons, wantReasons) {
		t.Fatalf("reported reasons = %v, want %v", gotReasons, wantReasons)
	}
}

func tftpAccessSections(root, allowExpr, groupPrefix string) []sdk.ConfigSection {
	return []sdk.ConfigSection{
		{
			Root: configRootService,
			Data: `{"service":{"tftp-server":{"enabled":"true","listen-interface":["eth0"],` +
				`"root-directory":"` + root + `","max-transfers":"4","allow-from":["` + allowExpr + `"]}}}`,
		},
		{
			Root: policy.RootName,
			Data: `{"policy":{"address-group":{"pxe":{"cidr":["` + groupPrefix + `"]}}}}`,
		},
	}
}

// TestTFTPSourceAccessAddressGroupAndReloadSwap proves that service tftp-server
// resolves @group entries from the delivered policy section, hot-swaps the
// policy without rebinding listeners when only the referenced address group
// changes, and rejects unknown @group references at verify time.
// VALIDATES: spec-service-source-access-lists AC-2, AC-3, AC-5, AC-17, AC-18.
// PREVENTS: TFTP server failing to receive policy updates, rebinding sockets
// on group-only reloads, or accepting dangling @group references.
func TestTFTPSourceAccessAddressGroupAndReloadSwap(t *testing.T) {
	rootDir := t.TempDir()
	const payload = "pxe-loader"
	if err := os.WriteFile(filepath.Join(rootDir, "ipxe.efi"), []byte(payload), 0o644); err != nil {
		t.Fatal(err)
	}

	tx, srv, _ := newTestTFTPConfigTx(t)
	if err := tx.Configure(tftpAccessSections(rootDir, "@pxe", "127.0.0.1/32")); err != nil {
		t.Fatalf("configure: %v", err)
	}
	if len(srv.listeners) != 1 {
		t.Fatalf("listeners = %d, want 1", len(srv.listeners))
	}
	booted := srv.listeners[0]
	srvAddr, ok := booted.conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		t.Fatal("unexpected listener address type")
	}

	pkt := sendRRQAndReadReply(t, net.IPv4(127, 0, 0, 1), srvAddr)
	assertTFTPDataReply(t, pkt, payload)

	pkt = sendRRQAndReadReply(t, net.IPv4(127, 0, 0, 2), srvAddr)
	assertTFTPAccessViolation(t, pkt)

	// Reload changing only the referenced address-group must swap the policy
	// without rebinding the listener.
	updated := tftpAccessSections(rootDir, "@pxe", "127.0.0.2/32")
	if err := tx.Verify(updated); err != nil {
		t.Fatalf("verify group update: %v", err)
	}
	if err := tx.Apply(); err != nil {
		t.Fatalf("apply group update: %v", err)
	}
	if len(srv.listeners) != 1 || srv.listeners[0] != booted {
		t.Fatal("group-only reload rebound the TFTP listener")
	}

	pkt = sendRRQAndReadReply(t, net.IPv4(127, 0, 0, 1), srvAddr)
	assertTFTPAccessViolation(t, pkt)

	pkt = sendRRQAndReadReply(t, net.IPv4(127, 0, 0, 2), srvAddr)
	assertTFTPDataReply(t, pkt, payload)

	// Unknown @group must be refused at verify time.
	if err := tx.Verify(tftpAccessSections(rootDir, "@missing", "127.0.0.2/32")); err == nil {
		t.Fatal("verify accepted unknown @group reference")
	}
}

// TestTFTPServiceBlockAndPolicyReadRegistration proves that tftpserver declares
// policy in ConfigReads and registers service/tftp-server as a service block.
// VALIDATES: spec-service-source-access-lists AC-32.
// PREVENTS: startup failure isolation dropping sibling services or missing
// policy section delivery to tftpserver.
func TestTFTPServiceBlockAndPolicyReadRegistration(t *testing.T) {
	t.Parallel()

	block, svc, ok := config.MatchServiceBlock("service/tftp-server/allow-from")
	if !ok || block != tftpServiceBlock || svc != "tftp-server" {
		t.Fatalf("MatchServiceBlock(service/tftp-server/allow-from) = (%q, %q, %v), want (%q, %q, true)",
			block, svc, ok, tftpServiceBlock, "tftp-server")
	}
	reads := registry.ConfigReadsOf("tftpserver")
	if !slices.Contains(reads, policy.RootName) {
		t.Fatalf("ConfigReadsOf(tftpserver) = %v, want %q included", reads, policy.RootName)
	}
}
