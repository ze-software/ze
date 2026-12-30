package tftpserver

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/tftp"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func closeUDP(t *testing.T, c *net.UDPConn) {
	t.Helper()
	if err := c.Close(); err != nil {
		t.Logf("close: %v", err)
	}
}

// syncBuf is a goroutine-safe io.Writer for capturing logger output written by
// the serve goroutine while the test goroutine reads it.
type syncBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

// TestTFTPReadRequestLogged verifies a read request is logged at info with the
// filename, so a provisioning operator sees the bootloader being fetched.
func TestTFTPReadRequestLogged(t *testing.T) {
	t.Parallel()

	rootDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootDir, "ipxe.efi"), []byte("boot"), 0o644); err != nil {
		t.Fatal(err)
	}

	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeUDP(t, conn) })

	var buf syncBuf
	log := slogutil.LoggerWithOutput("tftpserver", "info", &buf)
	sem := make(chan struct{}, 4)
	go serve(newTransferGeneration(), conn, rootDir, sem, log)

	srvAddr, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		t.Fatal("unexpected address type")
	}

	client, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer closeUDP(t, client)

	rrq := buildRRQPacket("ipxe.efi", "octet")
	if _, err := client.WriteToUDP(rrq, srvAddr); err != nil {
		t.Fatal(err)
	}

	// Wait for the DATA response: the read-request log is emitted synchronously
	// in the serve goroutine before the file transfer begins, so once the client
	// has DATA the log line is already in the buffer.
	rbuf := make([]byte, 516)
	if err := client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.ReadFromUDP(rbuf); err != nil {
		t.Fatalf("no DATA response: %v", err)
	}

	out := buf.String()
	if !strings.Contains(out, "read request") || !strings.Contains(out, "ipxe.efi") {
		t.Errorf("expected a read-request log naming ipxe.efi, got %q", out)
	}
}

// RFC requirement: RFC7440-3-1 positive -- a well-formed RRQ whose filename and mode
// fields each end in a single-byte NUL parses into the correct filename and mode
// (producer parseRRQ splits each field on its NUL terminator,
// internal/plugins/tftpserver/handler.go). RFC 7440 restates the RFC 2347 wire
// format; this same NUL-terminated field discipline governs the windowsize option
// field.
func TestTFTPParseRRQ(t *testing.T) {
	t.Parallel()

	pkt := make([]byte, 0, 30)
	pkt = binary.BigEndian.AppendUint16(pkt, tftp.OpRRQ)
	pkt = append(pkt, "bootloader.bin"...)
	pkt = append(pkt, 0)
	pkt = append(pkt, "octet"...)
	pkt = append(pkt, 0)

	filename, mode, _, err := parseRRQ(pkt)
	if err != nil {
		t.Fatalf("parseRRQ: %v", err)
	}
	if filename != "bootloader.bin" {
		t.Errorf("filename = %q, want bootloader.bin", filename)
	}
	if mode != "octet" {
		t.Errorf("mode = %q, want octet", mode)
	}
}

// RFC requirement: RFC7440-3-1 negative -- an RRQ whose filename or mode field lacks
// its single-byte NUL terminator is rejected: the "no filename NUL" and "no mode NUL"
// cases carry an unterminated field and parseRRQ returns an error rather than
// accepting it (producer parseRRQ returns "missing filename"/"missing mode" when no
// NUL follows the field, internal/plugins/tftpserver/handler.go).
func TestTFTPParseRRQInvalid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		pkt  []byte
	}{
		{"too short", []byte{0, 1, 'a'}},
		{"no filename NUL", func() []byte {
			p := make([]byte, 0, 10)
			p = binary.BigEndian.AppendUint16(p, tftp.OpRRQ)
			p = append(p, "abcd"...)
			return p
		}()},
		{"empty filename", func() []byte {
			p := make([]byte, 0, 10)
			p = binary.BigEndian.AppendUint16(p, tftp.OpRRQ)
			p = append(p, 0)
			p = append(p, "octet"...)
			p = append(p, 0)
			return p
		}()},
		{"no mode NUL", func() []byte {
			p := make([]byte, 0, 20)
			p = binary.BigEndian.AppendUint16(p, tftp.OpRRQ)
			p = append(p, "file"...)
			p = append(p, 0)
			p = append(p, "octet"...)
			return p
		}()},
		{"empty mode", func() []byte {
			p := make([]byte, 0, 10)
			p = binary.BigEndian.AppendUint16(p, tftp.OpRRQ)
			p = append(p, "file"...)
			p = append(p, 0, 0)
			return p
		}()},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, _, err := parseRRQ(tc.pkt)
			if err == nil {
				t.Error("expected error")
			}
		})
	}
}

func TestTFTPBuildErrorPacket(t *testing.T) {
	t.Parallel()

	pkt := tftp.BuildError(tftp.CodeFileNotFound, "file not found")

	if binary.BigEndian.Uint16(pkt[0:2]) != tftp.OpERROR {
		t.Errorf("opcode = %d, want %d", binary.BigEndian.Uint16(pkt[0:2]), tftp.OpERROR)
	}
	if binary.BigEndian.Uint16(pkt[2:4]) != tftp.CodeFileNotFound {
		t.Errorf("error code = %d, want %d", binary.BigEndian.Uint16(pkt[2:4]), tftp.CodeFileNotFound)
	}
	msg := string(pkt[4 : len(pkt)-1])
	if msg != "file not found" {
		t.Errorf("message = %q, want 'file not found'", msg)
	}
	if pkt[len(pkt)-1] != 0 {
		t.Error("missing NUL terminator")
	}
}

func TestTFTPPathTraversal(t *testing.T) {
	t.Parallel()

	rootDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootDir, "allowed.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		file    string
		wantErr bool
	}{
		{"valid file", "allowed.txt", false},
		{"dotdot", "../etc/passwd", true},
		{"absolute", "/etc/passwd", true},
		{"dotdot nested", "sub/../../etc/passwd", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := resolvePath(rootDir, tc.file)
			if tc.wantErr && err == nil {
				t.Error("expected error for path traversal")
			}
			if !tc.wantErr && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

func TestTFTPSymlinkTraversal(t *testing.T) {
	t.Parallel()

	rootDir := t.TempDir()
	outsideDir := t.TempDir()
	secretFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(secretFile, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	linkPath := filepath.Join(rootDir, "escape")
	if err := os.Symlink(outsideDir, linkPath); err != nil {
		t.Skip("symlinks not supported")
	}

	_, err := resolvePath(rootDir, "escape/secret.txt")
	if err == nil {
		t.Error("expected error for symlink traversal")
	}
}

func buildRRQPacket(filename, mode string) []byte {
	pkt := make([]byte, 0, 2+len(filename)+1+len(mode)+1)
	pkt = binary.BigEndian.AppendUint16(pkt, tftp.OpRRQ)
	pkt = append(pkt, filename...)
	pkt = append(pkt, 0)
	pkt = append(pkt, mode...)
	pkt = append(pkt, 0)
	return pkt
}

func buildRRQPacketWithOptions(filename string, opts ...string) []byte {
	pkt := buildRRQPacket(filename, "octet")
	for _, o := range opts {
		pkt = append(pkt, o...)
		pkt = append(pkt, 0)
	}
	return pkt
}

func buildWRQPacket(filename, mode string) []byte {
	pkt := make([]byte, 0, 2+len(filename)+1+len(mode)+1)
	pkt = binary.BigEndian.AppendUint16(pkt, tftp.OpWRQ)
	pkt = append(pkt, filename...)
	pkt = append(pkt, 0)
	pkt = append(pkt, mode...)
	pkt = append(pkt, 0)
	return pkt
}

func buildACKPacket(block uint16) []byte {
	pkt := make([]byte, 4)
	binary.BigEndian.PutUint16(pkt[0:2], tftp.OpACK)
	binary.BigEndian.PutUint16(pkt[2:4], block)
	return pkt
}

func startTestTFTPServer(t *testing.T, rootDir string, maxTransfers int) *net.UDPAddr {
	t.Helper()

	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeUDP(t, conn) })

	sem := make(chan struct{}, maxTransfers)
	log := slogutil.DiscardLogger()

	go serve(newTransferGeneration(), conn, rootDir, sem, log)

	addr, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		t.Fatal("unexpected address type")
	}
	return addr
}

// RFC requirement: RFC1350-4-1 positive -- the first DATA block carries block number 1
// (asserts buf[2:4] == 1; producer serveFile counts blocks from 1,
// internal/plugins/tftpserver/window_send.go).
func TestTFTPReadRequest(t *testing.T) {
	t.Parallel()

	rootDir := t.TempDir()
	content := []byte("hello tftp")
	if err := os.WriteFile(filepath.Join(rootDir, "test.bin"), content, 0o644); err != nil {
		t.Fatal(err)
	}

	srvAddr := startTestTFTPServer(t, rootDir, 10)

	client, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer closeUDP(t, client)

	rrq := buildRRQPacket("test.bin", "octet")
	if _, err := client.WriteToUDP(rrq, srvAddr); err != nil {
		t.Fatal(err)
	}

	buf := make([]byte, 516)
	if err := client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	n, _, err := client.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("no DATA response: %v", err)
	}

	if n < 4 {
		t.Fatalf("response too short: %d bytes", n)
	}
	if binary.BigEndian.Uint16(buf[0:2]) != tftp.OpDATA {
		t.Fatalf("opcode = %d, want %d (DATA)", binary.BigEndian.Uint16(buf[0:2]), tftp.OpDATA)
	}
	if binary.BigEndian.Uint16(buf[2:4]) != 1 {
		t.Fatalf("block = %d, want 1", binary.BigEndian.Uint16(buf[2:4]))
	}
	if !bytes.Equal(buf[4:n], content) {
		t.Errorf("data = %q, want %q", buf[4:n], content)
	}
}

// RFC requirement: RFC2348-x-4 positive -- a data block shorter than the negotiated
// blocksize signals the end of the transfer: a 1500-byte file over the 512-byte
// blocksize ends after exactly three blocks (512+512+476), the last one short
// (RFC 2348; producer windowSender.sendWindow marks the block with n < blksize final,
// internal/plugins/tftpserver/window_send.go).
// RFC requirement: RFC2348-x-5 negative -- when the transfer size is NOT an exact
// multiple of the blocksize (1500 vs 512), NO extra zero-length data packet is sent:
// the short final block itself ends the transfer (only three blocks total).
// RFC requirement: RFC1350-2-1 positive -- a 1500-byte octet file is framed in fixed
// 512-byte blocks with a short final block ending the transfer (512+512+476); producer
// serveFile and windowSender.sendWindow, internal/plugins/tftpserver/window_send.go.
// RFC requirement: RFC1350-2-2 positive -- lockstep: the client ACKs each DATA block before
// the next is read, so the server advances only after the ACK
// (windowSender.awaitACK, internal/plugins/tftpserver/window_send.go).
// RFC requirement: RFC1350-4-1 positive -- block numbers are consecutive (1,2,3), asserted
// gotBlock == block each iteration (serveFile, internal/plugins/tftpserver/window_send.go).
func TestTFTPReadLargeFile(t *testing.T) {
	t.Parallel()

	rootDir := t.TempDir()
	content := make([]byte, 1500)
	for i := range content {
		content[i] = byte(i % 251) // no two 512-octet blocks are alike
	}
	if err := os.WriteFile(filepath.Join(rootDir, "large.bin"), content, 0o644); err != nil {
		t.Fatal(err)
	}

	srvAddr := startTestTFTPServer(t, rootDir, 10)

	client, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer closeUDP(t, client)

	rrq := buildRRQPacket("large.bin", "octet")
	if _, err := client.WriteToUDP(rrq, srvAddr); err != nil {
		t.Fatal(err)
	}

	var received []byte
	buf := make([]byte, 1024) // longer than a full block, so an oversized one is seen
	// expectSilence fails when a datagram arrives within the wait. The wait is
	// shorter than the server's retransmission timeout, so a repeat of the
	// current block cannot arrive in it.
	expectSilence := func(when string) {
		t.Helper()
		if err := client.SetReadDeadline(time.Now().Add(300 * time.Millisecond)); err != nil {
			t.Fatal(err)
		}
		n, _, err := client.ReadFromUDP(buf)
		if err == nil {
			t.Fatalf("%s: got a %d-octet datagram starting % x, want none", when, n, buf[:min(n, 4)])
		}
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("%s: %v", when, err)
		}
	}

	for i, wantLen := range []int{512, 512, 476} {
		block := uint16(i + 1) //nolint:gosec // G115: three blocks
		if err := client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
			t.Fatal(err)
		}
		n, senderAddr, readErr := client.ReadFromUDP(buf)
		if readErr != nil {
			t.Fatalf("block %d: no DATA: %v", block, readErr)
		}

		if binary.BigEndian.Uint16(buf[0:2]) != tftp.OpDATA {
			t.Fatalf("block %d: opcode = %d, want DATA", block, binary.BigEndian.Uint16(buf[0:2]))
		}
		gotBlock := binary.BigEndian.Uint16(buf[2:4])
		if gotBlock != block {
			t.Fatalf("got block %d, want %d", gotBlock, block)
		}

		if n-4 != wantLen {
			t.Fatalf("block %d carries %d octets, want %d", block, n-4, wantLen)
		}
		received = append(received, buf[4:n]...)

		expectSilence(fmt.Sprintf("block %d not acknowledged yet", block))

		ack := buildACKPacket(block)
		if _, wErr := client.WriteToUDP(ack, senderAddr); wErr != nil {
			t.Fatal(wErr)
		}
	}
	expectSilence("after the ACK of the short final block")

	if len(received) != len(content) {
		t.Fatalf("received %d bytes, want %d", len(received), len(content))
	}
	for i := range content {
		if received[i] != content[i] {
			t.Fatalf("mismatch at byte %d: got %d, want %d", i, received[i], content[i])
		}
	}
}

// RFC requirement: RFC2348-x-5 positive -- when the transfer size is an exact multiple
// of the blocksize (512 bytes over the 512-byte block), an extra zero-length data packet
// is sent to end the transfer: block 1 carries 512 bytes and block 2 carries 0 bytes
// (RFC 2348; producer windowSender.sendWindow keeps reading until a short/zero block,
// internal/plugins/tftpserver/window_send.go).
// RFC requirement: RFC2348-x-4 negative -- a FULL block (exactly the blocksize) does NOT
// signal end of transfer: block 1 is 512 bytes and the transfer continues to block 2, so
// only a shorter-than-blocksize block ends it.
// RFC requirement: RFC1350-2-1 positive -- a full 512-byte block does not end the transfer:
// block 1 carries 512 bytes and the transfer continues, only a short/zero block ends it
// (windowSender.sendWindow, internal/plugins/tftpserver/window_send.go).
// RFC requirement: RFC1350-5-3 positive -- a file that is an exact multiple of the block
// size ends with a zero-length DATA block: a 512-byte file yields block 1 (512B) then
// block 2 (0B) (windowSender.readBlock and sendWindow, internal/plugins/tftpserver/window_send.go).
func TestTFTPReadExact512(t *testing.T) {
	t.Parallel()

	rootDir := t.TempDir()
	content := make([]byte, 512)
	for i := range content {
		content[i] = byte(i)
	}
	if err := os.WriteFile(filepath.Join(rootDir, "exact.bin"), content, 0o644); err != nil {
		t.Fatal(err)
	}

	srvAddr := startTestTFTPServer(t, rootDir, 10)

	client, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer closeUDP(t, client)

	rrq := buildRRQPacket("exact.bin", "octet")
	if _, err := client.WriteToUDP(rrq, srvAddr); err != nil {
		t.Fatal(err)
	}

	buf := make([]byte, 516)

	// Block 1: 512 bytes
	if err := client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	n, senderAddr, err := client.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("block 1: %v", err)
	}
	if n-4 != 512 {
		t.Fatalf("block 1: data = %d bytes, want 512", n-4)
	}

	ack := buildACKPacket(1)
	if _, err := client.WriteToUDP(ack, senderAddr); err != nil {
		t.Fatal(err)
	}

	// Block 2: 0 bytes (signals end)
	if err := client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	n, _, err = client.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("block 2: %v", err)
	}
	if binary.BigEndian.Uint16(buf[2:4]) != 2 {
		t.Fatalf("block number = %d, want 2", binary.BigEndian.Uint16(buf[2:4]))
	}
	if n-4 != 0 {
		t.Fatalf("block 2: data = %d bytes, want 0 (end signal)", n-4)
	}
}

// RFC requirement: RFC1350-5-3 positive -- an empty file (the zero-length exact-multiple
// case) is served as a single zero-length DATA block 1 that ends the transfer
// (windowSender.readBlock and sendWindow, internal/plugins/tftpserver/window_send.go).
func TestTFTPReadEmptyFile(t *testing.T) {
	t.Parallel()

	rootDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootDir, "empty.bin"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	srvAddr := startTestTFTPServer(t, rootDir, 10)

	client, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer closeUDP(t, client)

	rrq := buildRRQPacket("empty.bin", "octet")
	if _, err := client.WriteToUDP(rrq, srvAddr); err != nil {
		t.Fatal(err)
	}

	buf := make([]byte, 516)
	if err := client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	n, _, err := client.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("no DATA: %v", err)
	}
	if binary.BigEndian.Uint16(buf[0:2]) != tftp.OpDATA {
		t.Fatalf("opcode = %d, want DATA", binary.BigEndian.Uint16(buf[0:2]))
	}
	if binary.BigEndian.Uint16(buf[2:4]) != 1 {
		t.Fatalf("block = %d, want 1", binary.BigEndian.Uint16(buf[2:4]))
	}
	if n-4 != 0 {
		t.Fatalf("data = %d bytes, want 0", n-4)
	}
}

func TestTFTPWriteRejected(t *testing.T) {
	t.Parallel()

	rootDir := t.TempDir()
	srvAddr := startTestTFTPServer(t, rootDir, 10)

	client, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer closeUDP(t, client)

	wrq := buildWRQPacket("file.bin", "octet")
	if _, err := client.WriteToUDP(wrq, srvAddr); err != nil {
		t.Fatal(err)
	}

	buf := make([]byte, 100)
	if err := client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	n, _, err := client.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("no ERROR response: %v", err)
	}
	if binary.BigEndian.Uint16(buf[0:2]) != tftp.OpERROR {
		t.Fatalf("opcode = %d, want ERROR", binary.BigEndian.Uint16(buf[0:2]))
	}
	if binary.BigEndian.Uint16(buf[2:4]) != tftp.CodeIllegalOperation {
		t.Errorf("error code = %d, want %d (illegal operation)", binary.BigEndian.Uint16(buf[2:4]), tftp.CodeIllegalOperation)
	}
	_ = n
}

func TestTFTPFileNotFound(t *testing.T) {
	t.Parallel()

	rootDir := t.TempDir()
	srvAddr := startTestTFTPServer(t, rootDir, 10)

	client, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer closeUDP(t, client)

	rrq := buildRRQPacket("nonexistent.bin", "octet")
	if _, err := client.WriteToUDP(rrq, srvAddr); err != nil {
		t.Fatal(err)
	}

	buf := make([]byte, 100)
	if err := client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	n, _, err := client.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("no ERROR response: %v", err)
	}

	opcode := binary.BigEndian.Uint16(buf[0:2])

	// Server may send access violation (from handleRRQ path validation)
	// or file not found (from serveFile). Both are correct.
	if opcode != tftp.OpERROR {
		t.Fatalf("opcode = %d, want ERROR", opcode)
	}
	errCode := binary.BigEndian.Uint16(buf[2:4])
	if errCode != tftp.CodeFileNotFound && errCode != tftp.CodeAccessViolation {
		t.Errorf("error code = %d, want file-not-found (%d) or access-violation (%d)",
			errCode, tftp.CodeFileNotFound, tftp.CodeAccessViolation)
	}
	_ = n
}

func TestTFTPModeHandling(t *testing.T) {
	t.Parallel()

	rootDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootDir, "test.bin"), []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}

	srvAddr := startTestTFTPServer(t, rootDir, 10)

	// "netascii" mode should be rejected
	client, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer closeUDP(t, client)

	rrq := buildRRQPacket("test.bin", "netascii")
	if _, err := client.WriteToUDP(rrq, srvAddr); err != nil {
		t.Fatal(err)
	}

	buf := make([]byte, 100)
	if err := client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	n, _, err := client.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("no ERROR response: %v", err)
	}
	if binary.BigEndian.Uint16(buf[0:2]) != tftp.OpERROR {
		t.Fatalf("opcode = %d, want ERROR", binary.BigEndian.Uint16(buf[0:2]))
	}
	if binary.BigEndian.Uint16(buf[2:4]) != tftp.CodeIllegalOperation {
		t.Errorf("error code = %d, want %d (illegal operation)", binary.BigEndian.Uint16(buf[2:4]), tftp.CodeIllegalOperation)
	}
	_ = n
}

func TestTFTPConcurrentLimit(t *testing.T) {
	t.Parallel()

	rootDir := t.TempDir()
	// Create a file large enough that transfers take time
	content := make([]byte, 10*tftp.DefaultBlockSize)
	if err := os.WriteFile(filepath.Join(rootDir, "big.bin"), content, 0o644); err != nil {
		t.Fatal(err)
	}

	srvAddr := startTestTFTPServer(t, rootDir, 1)

	// Start first transfer (will hold the semaphore)
	client1, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer closeUDP(t, client1)

	rrq1 := buildRRQPacket("big.bin", "octet")
	if _, err := client1.WriteToUDP(rrq1, srvAddr); err != nil {
		t.Fatal(err)
	}

	// Wait for first transfer to start
	buf := make([]byte, 516)
	if err := client1.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client1.ReadFromUDP(buf); err != nil {
		t.Fatalf("first transfer didn't start: %v", err)
	}
	// RFC requirement: RFC1350-2-2 negative -- the client receives DATA block 1 but sends no
	// ACK, so the server does not advance to block 2: it stays blocked in windowSender.awaitACK
	// (internal/plugins/tftpserver/window_send.go) holding the semaphore, which is what
	// lets the second transfer below be rejected.
	// Don't ACK - keeps the transfer alive and holding the semaphore

	// Try second transfer - should get rejected
	client2, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer closeUDP(t, client2)

	rrq2 := buildRRQPacket("big.bin", "octet")
	if _, err := client2.WriteToUDP(rrq2, srvAddr); err != nil {
		t.Fatal(err)
	}

	if err := client2.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	n, _, err := client2.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("no response for second transfer: %v", err)
	}
	if binary.BigEndian.Uint16(buf[0:2]) != tftp.OpERROR {
		t.Fatalf("expected ERROR for concurrent limit, got opcode %d", binary.BigEndian.Uint16(buf[0:2]))
	}
	_ = n
}

// RFC requirement: RFC1350-6-1 positive -- when the last DATA goes unacknowledged the server
// retransmits the identical block after the ACK timeout (asserts the retransmit equals the
// original; serveFile, internal/plugins/tftpserver/window_send.go).
// RFC requirement: RFC1350-7-1 positive -- the server uses a read timeout to detect the
// missing ACK: the deadline expiry (windowSender.awaitACK, internal/plugins/tftpserver/window_send.go) is what
// triggers the retransmission this test observes.
func TestTFTPRetransmitOnTimeout(t *testing.T) {
	t.Parallel()

	rootDir := t.TempDir()
	content := []byte("retransmit test data")
	if err := os.WriteFile(filepath.Join(rootDir, "retry.bin"), content, 0o644); err != nil {
		t.Fatal(err)
	}

	srvAddr := startTestTFTPServer(t, rootDir, 10)

	client, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer closeUDP(t, client)

	rrq := buildRRQPacket("retry.bin", "octet")
	if _, err := client.WriteToUDP(rrq, srvAddr); err != nil {
		t.Fatal(err)
	}

	buf := make([]byte, 516)
	if err := client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	n, senderAddr, err := client.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("first DATA: %v", err)
	}
	if binary.BigEndian.Uint16(buf[0:2]) != tftp.OpDATA || binary.BigEndian.Uint16(buf[2:4]) != 1 {
		t.Fatalf("expected DATA block 1, got opcode=%d block=%d",
			binary.BigEndian.Uint16(buf[0:2]), binary.BigEndian.Uint16(buf[2:4]))
	}
	firstData := make([]byte, n)
	copy(firstData, buf[:n])

	// Do NOT send ACK. Wait for retransmission (5s timeout + margin).
	if err := client.SetReadDeadline(time.Now().Add(7 * time.Second)); err != nil {
		t.Fatal(err)
	}
	n2, _, err := client.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("retransmit: %v", err)
	}

	if n2 != n {
		t.Fatalf("retransmit size %d != original %d", n2, n)
	}
	if !bytes.Equal(buf[:n2], firstData) {
		t.Error("retransmitted packet differs from original")
	}

	// Now ACK to cleanly end the transfer
	ack := buildACKPacket(1)
	if _, err := client.WriteToUDP(ack, senderAddr); err != nil {
		t.Fatal(err)
	}
}

// VALIDATES: RFC 2347 option parsing extracts blksize and tsize from RRQ.
func TestTFTPParseRRQWithOptions(t *testing.T) {
	t.Parallel()

	pkt := buildRRQPacketWithOptions("ipxe.efi",
		"tsize", "0", "blksize", "1468", "windowsize", "4")

	filename, mode, opts, err := parseRRQ(pkt)
	if err != nil {
		t.Fatalf("parseRRQ: %v", err)
	}
	if filename != "ipxe.efi" {
		t.Errorf("filename = %q, want ipxe.efi", filename)
	}
	if mode != "octet" {
		t.Errorf("mode = %q, want octet", mode)
	}
	if opts.blksize != 1468 {
		t.Errorf("blksize = %d, want 1468", opts.blksize)
	}
	if !opts.tsize {
		t.Error("tsize = false, want true")
	}
	if !opts.windowsize {
		t.Error("windowsize = false, want true")
	}
}

// VALIDATES: parseRRQ with no options returns zero-value rrqOptions.
func TestTFTPParseRRQNoOptions(t *testing.T) {
	t.Parallel()

	pkt := buildRRQPacket("file.bin", "octet")
	_, _, opts, err := parseRRQ(pkt)
	if err != nil {
		t.Fatalf("parseRRQ: %v", err)
	}
	if opts.blksize != 0 {
		t.Errorf("blksize = %d, want 0", opts.blksize)
	}
	if opts.tsize {
		t.Error("tsize = true, want false")
	}
}

// VALIDATES: blksize out of RFC 2348 range [8, 65464] is ignored.
func TestTFTPParseRRQBlksizeOutOfRange(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		val  string
	}{
		{"too small", "4"},
		{"too large", "70000"},
		{"negative", "-1"},
		{"not a number", "abc"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pkt := buildRRQPacketWithOptions("f.bin", "blksize", tc.val)
			_, _, opts, err := parseRRQ(pkt)
			if err != nil {
				t.Fatalf("parseRRQ: %v", err)
			}
			if opts.blksize != 0 {
				t.Errorf("blksize = %d, want 0 (ignored)", opts.blksize)
			}
		})
	}
}

// VALIDATES: RFC 2347 option names are case-insensitive.
func TestTFTPParseRRQOptionsCaseInsensitive(t *testing.T) {
	t.Parallel()

	pkt := buildRRQPacketWithOptions("f.bin", "BLKSIZE", "1024", "TSIZE", "0")
	_, _, opts, err := parseRRQ(pkt)
	if err != nil {
		t.Fatalf("parseRRQ: %v", err)
	}
	if opts.blksize != 1024 {
		t.Errorf("blksize = %d, want 1024", opts.blksize)
	}
	if !opts.tsize {
		t.Error("tsize = false, want true")
	}
}

// VALIDATES: buildOACK produces correct wire format per RFC 2347.
func TestTFTPBuildOACK(t *testing.T) {
	t.Parallel()

	pkt := buildOACK([]string{"blksize", "1468", "tsize", "65536"})

	if binary.BigEndian.Uint16(pkt[0:2]) != tftp.OpOACK {
		t.Fatalf("opcode = %d, want %d (OACK)", binary.BigEndian.Uint16(pkt[0:2]), tftp.OpOACK)
	}

	// Parse the option pairs back out.
	payload := pkt[2:]
	var parts []string
	for len(payload) > 0 {
		nul := -1
		for i, b := range payload {
			if b == 0 {
				nul = i
				break
			}
		}
		if nul < 0 {
			break
		}
		parts = append(parts, string(payload[:nul]))
		payload = payload[nul+1:]
	}

	want := []string{"blksize", "1468", "tsize", "65536"}
	if len(parts) != len(want) {
		t.Fatalf("got %d parts, want %d", len(parts), len(want))
	}
	for i := range want {
		if parts[i] != want[i] {
			t.Errorf("part[%d] = %q, want %q", i, parts[i], want[i])
		}
	}
}

// VALIDATES: UEFI-style RRQ with tsize+blksize gets OACK then DATA with negotiated blksize.
func TestTFTPReadWithOACK(t *testing.T) {
	t.Parallel()

	rootDir := t.TempDir()
	content := []byte("hello uefi pxe boot")
	if err := os.WriteFile(filepath.Join(rootDir, "ipxe.efi"), content, 0o644); err != nil {
		t.Fatal(err)
	}

	srvAddr := startTestTFTPServer(t, rootDir, 10)

	client, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer closeUDP(t, client)

	rrq := buildRRQPacketWithOptions("ipxe.efi", "tsize", "0", "blksize", "1468")
	if _, err := client.WriteToUDP(rrq, srvAddr); err != nil {
		t.Fatal(err)
	}

	buf := make([]byte, 2000)
	if err := client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	n, senderAddr, err := client.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("no OACK response: %v", err)
	}

	if binary.BigEndian.Uint16(buf[0:2]) != tftp.OpOACK {
		t.Fatalf("expected OACK (opcode %d), got opcode %d", tftp.OpOACK, binary.BigEndian.Uint16(buf[0:2]))
	}

	// Verify OACK contains tsize with correct file size.
	oackPayload := string(buf[2:n])
	wantTsize := strconv.Itoa(len(content))
	if !strings.Contains(oackPayload, "tsize\x00"+wantTsize+"\x00") {
		t.Errorf("OACK missing tsize=%s, payload=%q", wantTsize, oackPayload)
	}
	if !strings.Contains(oackPayload, "blksize\x00") {
		t.Error("OACK missing blksize")
	}

	// RFC 2347: ACK block 0 to confirm OACK.
	ack := buildACKPacket(0)
	if _, err := client.WriteToUDP(ack, senderAddr); err != nil {
		t.Fatal(err)
	}

	// Now expect DATA block 1 with the file content.
	if err := client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	n, _, err = client.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("no DATA after OACK: %v", err)
	}
	if binary.BigEndian.Uint16(buf[0:2]) != tftp.OpDATA {
		t.Fatalf("expected DATA, got opcode %d", binary.BigEndian.Uint16(buf[0:2]))
	}
	if binary.BigEndian.Uint16(buf[2:4]) != 1 {
		t.Fatalf("block = %d, want 1", binary.BigEndian.Uint16(buf[2:4]))
	}
	if !bytes.Equal(buf[4:n], content) {
		t.Errorf("data = %q, want %q", buf[4:n], content)
	}
}

// VALIDATES: large file transfer with negotiated blksize uses the negotiated block size.
func TestTFTPReadLargeFileWithBlksize(t *testing.T) {
	t.Parallel()

	rootDir := t.TempDir()
	content := make([]byte, 3000)
	for i := range content {
		content[i] = byte(i % 256)
	}
	if err := os.WriteFile(filepath.Join(rootDir, "big.efi"), content, 0o644); err != nil {
		t.Fatal(err)
	}

	srvAddr := startTestTFTPServer(t, rootDir, 10)

	client, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer closeUDP(t, client)

	rrq := buildRRQPacketWithOptions("big.efi", "blksize", "1468")
	if _, err := client.WriteToUDP(rrq, srvAddr); err != nil {
		t.Fatal(err)
	}

	buf := make([]byte, 2000)

	// Expect OACK first.
	if err := client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	_, senderAddr, err := client.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("no OACK: %v", err)
	}
	if binary.BigEndian.Uint16(buf[0:2]) != tftp.OpOACK {
		t.Fatalf("expected OACK, got opcode %d", binary.BigEndian.Uint16(buf[0:2]))
	}

	// ACK block 0.
	if _, err := client.WriteToUDP(buildACKPacket(0), senderAddr); err != nil {
		t.Fatal(err)
	}

	// With blksize=1468: 3000 bytes = block 1 (1468) + block 2 (1468) + block 3 (64).
	var received []byte
	for block := uint16(1); block <= 3; block++ {
		if err := client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
			t.Fatal(err)
		}
		n, addr, readErr := client.ReadFromUDP(buf)
		if readErr != nil {
			t.Fatalf("block %d: %v", block, readErr)
		}
		if binary.BigEndian.Uint16(buf[0:2]) != tftp.OpDATA {
			t.Fatalf("block %d: expected DATA, got opcode %d", block, binary.BigEndian.Uint16(buf[0:2]))
		}
		if binary.BigEndian.Uint16(buf[2:4]) != block {
			t.Fatalf("expected block %d, got %d", block, binary.BigEndian.Uint16(buf[2:4]))
		}
		received = append(received, buf[4:n]...)

		if _, wErr := client.WriteToUDP(buildACKPacket(block), addr); wErr != nil {
			t.Fatal(wErr)
		}
	}

	if !bytes.Equal(received, content) {
		t.Errorf("received %d bytes, want %d", len(received), len(content))
	}
}

// VALIDATES: RFC 2348 zero-length final block when file is exact multiple of negotiated blksize.
func TestTFTPReadExactBlksizeMultiple(t *testing.T) {
	t.Parallel()

	rootDir := t.TempDir()
	content := make([]byte, 1468)
	for i := range content {
		content[i] = byte(i % 256)
	}
	if err := os.WriteFile(filepath.Join(rootDir, "exact-blk.efi"), content, 0o644); err != nil {
		t.Fatal(err)
	}

	srvAddr := startTestTFTPServer(t, rootDir, 10)

	client, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer closeUDP(t, client)

	rrq := buildRRQPacketWithOptions("exact-blk.efi", "blksize", "1468")
	if _, err := client.WriteToUDP(rrq, srvAddr); err != nil {
		t.Fatal(err)
	}

	buf := make([]byte, 2000)

	// OACK
	if err := client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	_, senderAddr, err := client.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("no OACK: %v", err)
	}
	if binary.BigEndian.Uint16(buf[0:2]) != tftp.OpOACK {
		t.Fatalf("expected OACK, got opcode %d", binary.BigEndian.Uint16(buf[0:2]))
	}
	if _, err := client.WriteToUDP(buildACKPacket(0), senderAddr); err != nil {
		t.Fatal(err)
	}

	// Block 1: 1468 bytes (full block)
	if err := client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	n, addr, err := client.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("block 1: %v", err)
	}
	if n-4 != 1468 {
		t.Fatalf("block 1: data = %d bytes, want 1468", n-4)
	}
	if _, err := client.WriteToUDP(buildACKPacket(1), addr); err != nil {
		t.Fatal(err)
	}

	// Block 2: 0 bytes (signals end per RFC 2348)
	if err := client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	n, _, err = client.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("block 2: %v", err)
	}
	if binary.BigEndian.Uint16(buf[0:2]) != tftp.OpDATA {
		t.Fatalf("block 2: expected DATA, got opcode %d", binary.BigEndian.Uint16(buf[0:2]))
	}
	if binary.BigEndian.Uint16(buf[2:4]) != 2 {
		t.Fatalf("block number = %d, want 2", binary.BigEndian.Uint16(buf[2:4]))
	}
	if n-4 != 0 {
		t.Fatalf("block 2: data = %d bytes, want 0 (end signal)", n-4)
	}
}

// VALIDATES: plain RFC 1350 RRQ (no options) still works after option support added.
func TestTFTPReadPlainRRQStillWorks(t *testing.T) {
	t.Parallel()

	rootDir := t.TempDir()
	content := []byte("plain rfc1350 transfer")
	if err := os.WriteFile(filepath.Join(rootDir, "plain.bin"), content, 0o644); err != nil {
		t.Fatal(err)
	}

	srvAddr := startTestTFTPServer(t, rootDir, 10)

	client, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer closeUDP(t, client)

	rrq := buildRRQPacket("plain.bin", "octet")
	if _, err := client.WriteToUDP(rrq, srvAddr); err != nil {
		t.Fatal(err)
	}

	buf := make([]byte, 516)
	if err := client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	n, _, err := client.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("no DATA response: %v", err)
	}

	// Plain RRQ must get DATA directly (no OACK).
	if binary.BigEndian.Uint16(buf[0:2]) != tftp.OpDATA {
		t.Fatalf("expected DATA (no OACK for plain RRQ), got opcode %d", binary.BigEndian.Uint16(buf[0:2]))
	}
	if binary.BigEndian.Uint16(buf[2:4]) != 1 {
		t.Fatalf("block = %d, want 1", binary.BigEndian.Uint16(buf[2:4]))
	}
	if !bytes.Equal(buf[4:n], content) {
		t.Errorf("data = %q, want %q", buf[4:n], content)
	}
}

func TestTFTPIOErrorMidTransfer(t *testing.T) {
	t.Parallel()

	rootDir := t.TempDir()
	filePath := filepath.Join(rootDir, "vanish.bin")
	content := make([]byte, 1024)
	for i := range content {
		content[i] = byte(i % 256)
	}
	if err := os.WriteFile(filePath, content, 0o644); err != nil {
		t.Fatal(err)
	}

	srvAddr := startTestTFTPServer(t, rootDir, 10)

	client, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer closeUDP(t, client)

	rrq := buildRRQPacket("vanish.bin", "octet")
	if _, err := client.WriteToUDP(rrq, srvAddr); err != nil {
		t.Fatal(err)
	}

	buf := make([]byte, 516)
	if err := client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	_, senderAddr, err := client.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("block 1: %v", err)
	}
	if binary.BigEndian.Uint16(buf[0:2]) != tftp.OpDATA {
		t.Fatalf("expected DATA, got opcode %d", binary.BigEndian.Uint16(buf[0:2]))
	}

	// Truncate the file to 0 bytes while transfer is in progress
	if err := os.Truncate(filePath, 0); err != nil {
		t.Fatal(err)
	}

	// ACK block 1 to trigger read of block 2 (which should fail or return short)
	ack := buildACKPacket(1)
	if _, err := client.WriteToUDP(ack, senderAddr); err != nil {
		t.Fatal(err)
	}

	if err := client.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	n, _, err := client.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("block 2 response: %v", err)
	}

	opcode := binary.BigEndian.Uint16(buf[0:2])
	// Either an ERROR packet (read error) or a short DATA block (file truncated
	// between reads, Read returns 0 bytes which is < tftp.DefaultBlockSize, ending transfer)
	// are acceptable. Both correctly handle the I/O anomaly.
	switch opcode {
	case tftp.OpERROR:
		// Server detected I/O error
	case tftp.OpDATA:
		dataLen := n - 4
		if dataLen >= tftp.DefaultBlockSize {
			t.Errorf("expected short DATA block after truncation, got %d bytes", dataLen)
		}
	default:
		t.Fatalf("unexpected opcode %d", opcode)
	}
}

type tftpStubPublisher struct {
	mu     sync.Mutex
	raises []sdk.Issue
	clears []struct{ code, subject string }
}

func (p *tftpStubPublisher) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.raises = append(p.raises, issue)
	return nil
}

func (p *tftpStubPublisher) ClearIssue(_ context.Context, code, subject string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.clears = append(p.clears, struct{ code, subject string }{code: code, subject: subject})
	return nil
}

func (p *tftpStubPublisher) raisedByCode(code string) []sdk.Issue {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []sdk.Issue
	for _, r := range p.raises {
		if r.Code == code {
			out = append(out, r)
		}
	}
	return out
}

//nolint:unparam // test stub mirrors raisedByCode and intentionally accepts any diagnostic code
func (p *tftpStubPublisher) clearedByCode(code string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, c := range p.clears {
		if c.code == code {
			n++
		}
	}
	return n
}

// TestTFTPServerSideErrorsAreWarnedAndRaised verifies AC-2 and AC-3 for all
// three TFTP server-side Answer-2 sites: transfer dial failure (rate-limited
// RaiseError), file-read failure in sendWindow (rate-limited RaiseError), and
// a listen interface whose selector names no single device, which stays unbound
// (RaiseWarning + ClearWarning on clean apply, silent for a name with no
// selector).
//
// VALIDATES: spec-dropped-error-4-system-plugins AC-2, AC-3 (tftpserver).
// PREVENTS: TFTP server-side dial, file-read, and interface-resolution errors
// dropping below WARN with no report-bus visibility.
func TestTFTPServerSideErrorsAreWarnedAndRaised(t *testing.T) {
	t.Run("transfer-dial-failed", func(t *testing.T) {
		origDial := dialTransferUDP
		t.Cleanup(func() { dialTransferUDP = origDial })
		dialTransferUDP = func(*net.UDPAddr) (*net.UDPConn, error) {
			return nil, errors.New("no route to host")
		}

		pub := &tftpStubPublisher{}
		q := issuequeue.Start(pub)
		t.Cleanup(q.Stop)

		var buf syncBuf
		log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))
		gen := newTransferGeneration()
		sem := make(chan struct{}, 4)

		for range 3 {
			sem <- struct{}{}
			tr := &transfer{
				clientAddr: &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 54321},
				path:       "/srv/tftp/boot.efi",
				blksize:    tftp.DefaultBlockSize,
				timeout:    time.Second,
				windowsize: 1,
				issues:     q,
			}
			runTransfer(gen, tr, sem, log)
		}
		q.Flush()

		out := strings.TrimSpace(buf.String())
		if out == "" {
			t.Fatalf("expected rate-limited WARN line with %q, got empty log", codeDoctorTFTPTransferDialFailed)
		}
		lines := strings.Split(out, "\n")
		if len(lines) != 1 {
			t.Fatalf("WARN lines = %d, want 1 (rate-limited):\n%s", len(lines), out)
		}
		for _, want := range []string{"level=WARN", codeDoctorTFTPTransferDialFailed, "report=queued"} {
			if !strings.Contains(lines[0], want) {
				t.Errorf("WARN line missing %q:\n%s", want, lines[0])
			}
		}

		raised := pub.raisedByCode(codeDoctorTFTPTransferDialFailed)
		if len(raised) != 1 {
			t.Fatalf("raised issues = %d, want 1 (rate-limited)", len(raised))
		}
		if raised[0].Severity != rpc.ReportError {
			t.Errorf("severity = %q, want %q", raised[0].Severity, rpc.ReportError)
		}
		if raised[0].Subject != "transfer-dial" {
			t.Errorf("subject = %q, want transfer-dial", raised[0].Subject)
		}
		if raised[0].Fix == "" {
			t.Error("raised issue has empty Fix")
		}
	})

	t.Run("file-read-failed", func(t *testing.T) {
		rootDir := t.TempDir()
		filePath := filepath.Join(rootDir, "kernel.bin")
		if err := os.WriteFile(filePath, []byte("payload"), 0o644); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(filePath)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}

		clientConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { closeUDP(t, clientConn) })

		clientAddr, ok := clientConn.LocalAddr().(*net.UDPAddr)
		if !ok {
			t.Fatalf("unexpected addr type %T", clientConn.LocalAddr())
		}
		xferConn, err := net.DialUDP("udp4", nil, clientAddr)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { closeUDP(t, xferConn) })

		pub := &tftpStubPublisher{}
		q := issuequeue.Start(pub)
		t.Cleanup(q.Stop)

		var buf syncBuf
		log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))

		sender := &windowSender{
			conn:       xferConn,
			file:       f,
			path:       filePath,
			issues:     q,
			blksize:    tftp.DefaultBlockSize,
			windowsize: 1,
			timeout:    time.Second,
			packet:     make([]byte, tftp.HeaderOctets+tftp.DefaultBlockSize),
			ackBuf:     make([]byte, tftp.HeaderOctets),
		}
		for range 3 {
			_, _, ok := sender.sendWindow(1, log)
			if ok {
				t.Fatal("sendWindow succeeded on closed file")
			}
		}
		q.Flush()

		out := strings.TrimSpace(buf.String())
		if out == "" {
			t.Fatalf("expected rate-limited WARN line with %q, got empty log", codeDoctorTFTPFileReadFailed)
		}
		lines := strings.Split(out, "\n")
		if len(lines) != 1 {
			t.Fatalf("WARN lines = %d, want 1 (rate-limited):\n%s", len(lines), out)
		}
		for _, want := range []string{"level=WARN", codeDoctorTFTPFileReadFailed, "report=queued"} {
			if !strings.Contains(lines[0], want) {
				t.Errorf("WARN line missing %q:\n%s", want, lines[0])
			}
		}

		raised := pub.raisedByCode(codeDoctorTFTPFileReadFailed)
		if len(raised) != 1 {
			t.Fatalf("raised issues = %d, want 1 (rate-limited)", len(raised))
		}
		if raised[0].Severity != rpc.ReportError {
			t.Errorf("severity = %q, want %q", raised[0].Severity, rpc.ReportError)
		}
		if raised[0].Subject != filePath {
			t.Errorf("subject = %q, want %q", raised[0].Subject, filePath)
		}
		if raised[0].Fix == "" {
			t.Error("raised issue has empty Fix")
		}
	})

	t.Run("interface-unresolved", func(t *testing.T) {
		// A host that holds only eth0, so the selector of lan is what names no
		// device. With no backend, ze blames the missing backend instead.
		useSelectorHost(t, map[string]string{"eth0": "02:00:5e:00:53:99"})
		testTFTPInterfaceUnresolvedWarnAndRaise(t)
	})
}
