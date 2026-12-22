//go:build linux

// Design: docs/architecture/linux-limitations.md -- LL-XFRM-ESPINUDP-UDP-CHECKSUM
// Related: encap_integration_linux_test.go -- the addresses, the port and the key of these states
// Related: xfrm_linux.go -- xfrmStateFromParams, the transport state and its ESP-in-UDP template

package dataplane

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"net"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/test/userns"
)

const (
	encapChecksumSPI     = 0x00ABCDF1
	encapChecksumSrcPort = 40001
	encapChecksumDstPort = 40002
	encapChecksumWait    = 5 * time.Second

	// encapChecksumRealPeer is the peer's own address, behind the NAT. The peer
	// computes its transport checksum over it, and the packet arrives from
	// encapLoopbackPeerAddr, the address the NAT wrote.
	encapChecksumRealPeer = "10.9.9.9"
)

// encapChecksumUDP builds a UDP datagram to encapLoopbackAddr whose checksum is
// computed over src, the address its sender believes it has.
func encapChecksumUDP(src string, payload []byte) []byte {
	datagram := make([]byte, 8, 8+len(payload))
	binary.BigEndian.PutUint16(datagram[0:], encapChecksumSrcPort)
	binary.BigEndian.PutUint16(datagram[2:], encapChecksumDstPort)
	binary.BigEndian.PutUint16(datagram[4:], uint16(8+len(payload)))
	datagram = append(datagram, payload...)

	pseudo := bytes.Clone(net.ParseIP(src).To4())
	pseudo = append(pseudo, net.ParseIP(encapLoopbackAddr).To4()...)
	pseudo = append(pseudo, 0, unix.IPPROTO_UDP, datagram[4], datagram[5])
	binary.BigEndian.PutUint16(datagram[6:], icmpErrChecksum(append(pseudo, datagram...)))
	return datagram
}

// encapChecksumIPv4 puts body in an IPv4 datagram from the NAT's address. The kernel
// fills the header checksum of a raw IP_HDRINCL send.
func encapChecksumIPv4(body []byte) []byte {
	header := make([]byte, 20, 20+len(body))
	header[0] = 0x45
	binary.BigEndian.PutUint16(header[2:], uint16(20+len(body)))
	header[8] = 64
	header[9] = unix.IPPROTO_UDP
	copy(header[12:], net.ParseIP(encapLoopbackPeerAddr).To4())
	copy(header[16:], net.ParseIP(encapLoopbackAddr).To4())
	return append(header, body...)
}

// encapChecksumESPInUDP protects one UDP datagram in transport mode with
// encapTestAEADKey, and wraps the ESP packet in a UDP 4500 header whose checksum is
// zero, as RFC 3948 Section 2.1 asks of the sender.
func encapChecksumESPInUDP(t *testing.T, seq uint32, datagram []byte) []byte {
	t.Helper()
	block, err := aes.NewCipher(encapTestAEADKey[:32])
	if err != nil {
		t.Fatalf("the test's own cipher: %v", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatalf("the test's own cipher: %v", err)
	}

	// RFC 4303 Section 2.4: the padding octets count up from 1, and the Next Header
	// octet ends on a four-octet boundary.
	plain := bytes.Clone(datagram)
	var pad byte
	for (len(plain)+2)%4 != 0 {
		pad++
		plain = append(plain, pad)
	}
	plain = append(plain, pad, unix.IPPROTO_UDP)

	// RFC 4106 Sections 4 and 5: the nonce is the salt and the IV, and the SPI and the
	// sequence number are the additional authenticated data.
	esp := make([]byte, 16, 16+len(plain)+aead.Overhead())
	binary.BigEndian.PutUint32(esp[0:], encapChecksumSPI)
	binary.BigEndian.PutUint32(esp[4:], seq)
	binary.BigEndian.PutUint64(esp[8:], uint64(seq))
	nonce := append(bytes.Clone(encapTestAEADKey[32:]), esp[8:16]...)
	esp = aead.Seal(esp, nonce, plain, esp[:8])

	outer := make([]byte, 8, 8+len(esp))
	binary.BigEndian.PutUint16(outer[0:], encapNATTPortForTests)
	binary.BigEndian.PutUint16(outer[2:], encapNATTPortForTests)
	binary.BigEndian.PutUint16(outer[4:], uint16(8+len(esp)))
	return append(outer, esp...)
}

// encapChecksumReceived answers the UDP checksum field of the datagram that carries
// payload, as a raw UDP socket on the receiving host reads it. Go strips the IPv4
// header, and the socket also sees the outer port 4500 datagrams, which it passes over.
func encapChecksumReceived(t *testing.T, raw net.PacketConn, payload []byte) uint16 {
	t.Helper()
	if err := raw.SetReadDeadline(time.Now().Add(encapChecksumWait)); err != nil {
		t.Fatalf("set the raw socket's deadline: %v", err)
	}
	buf := make([]byte, 2048)
	for {
		n, _, err := raw.ReadFrom(buf)
		if err != nil {
			t.Fatalf("no decapsulated datagram carrying %q reached the raw socket: %v", payload, err)
		}
		if n < 8 || binary.BigEndian.Uint16(buf[2:]) != encapChecksumDstPort {
			continue
		}
		if bytes.Equal(buf[8:n], payload) {
			return binary.BigEndian.Uint16(buf[6:])
		}
	}
}

// encapChecksumDelivered answers the next payload the application's UDP socket reads.
func encapChecksumDelivered(t *testing.T, app *net.UDPConn) []byte {
	t.Helper()
	if err := app.SetReadDeadline(time.Now().Add(encapChecksumWait)); err != nil {
		t.Fatalf("set the application socket's deadline: %v", err)
	}
	buf := make([]byte, 2048)
	n, err := app.Read(buf)
	if err != nil {
		t.Fatalf("the application's UDP socket received nothing: %v", err)
	}
	return buf[:n]
}

// VALIDATES: what Linux does with the UDP checksum of a packet it decapsulates from
// ESP-in-UDP in transport mode, when a NAT changed the address the peer computed that
// checksum over. The state is built by the backend Ze installs with. The field reaches
// the host as the peer wrote it, wrong for the addresses beside it, and the payload is
// delivered.
// PREVENTS: reading the delivery as RFC 3948 Section 3.1.2 done. For a UDP header the
// section allows the checksum to be recomputed or the field to be set to zero; the
// option to flag the stack not to compute it is given for TCP alone. A receiver that
// skips the check and leaves the field alone delivers the same payload, so only the
// field tells the two apart.
//
// It carries no RFC requirement tag on purpose. It records what the kernel does, which
// is the gap half of the {partial} row RFC3948-3.1.2-1, and a gap tag belongs to a
// {gap} row only. It fails on the kernel that starts to conform, and the message names
// what to change then.
func TestEncapTransportLeavesInnerUDPChecksum(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	b := &xfrmBackend{}
	sa := SAParams{
		SPI: encapChecksumSPI, Proto: ProtoESP, Mode: ModeTransport, Dir: SADirIn,
		Src: net.ParseIP(encapLoopbackPeerAddr), Dst: net.ParseIP(encapLoopbackAddr),
		IsAEAD: true, EncAlgo: "aes256gcm", EncKey: bytes.Clone(encapTestAEADKey),
		UDPEncap: true, UDPEncapSPort: encapNATTPortForTests, UDPEncapDPort: encapNATTPortForTests,
	}
	if err := b.InstallSA(sa); err != nil {
		t.Fatalf("InstallSA: %v", err)
	}
	t.Cleanup(func() {
		if err := b.RemoveSA(sa.SPI, sa.Dst, sa.Proto); err != nil {
			t.Errorf("RemoveSA: %v", err)
		}
	})

	local := net.ParseIP(encapLoopbackAddr)
	natt, err := net.ListenUDP("udp4", &net.UDPAddr{IP: local, Port: encapNATTPortForTests})
	if err != nil {
		t.Fatalf("bind udp %d: %v", encapNATTPortForTests, err)
	}
	t.Cleanup(func() { _ = natt.Close() })
	rc, err := natt.SyscallConn()
	if err != nil {
		t.Fatalf("syscall conn: %v", err)
	}
	var setErr error
	if ctlErr := rc.Control(func(fd uintptr) {
		setErr = unix.SetsockoptInt(int(fd), unix.IPPROTO_UDP, unix.UDP_ENCAP, unix.UDP_ENCAP_ESPINUDP)
	}); ctlErr != nil {
		t.Fatalf("control: %v", ctlErr)
	}
	if setErr != nil {
		t.Fatalf("UDP_ENCAP: %v", setErr)
	}
	app, err := net.ListenUDP("udp4", &net.UDPAddr{IP: local, Port: encapChecksumDstPort})
	if err != nil {
		t.Fatalf("bind udp %d: %v", encapChecksumDstPort, err)
	}
	t.Cleanup(func() { _ = app.Close() })
	raw, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "ip4:udp", encapLoopbackAddr)
	if err != nil {
		t.Fatalf("open a raw UDP socket in the test's own namespace: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })

	// Control 1: with no ESP this host verifies the checksum. The wrong datagram goes
	// first, so the application reading the right one shows the wrong one was dropped.
	clearWrong, clearRight := []byte("clear, wrong checksum"), []byte("clear, right checksum")
	encapInjectRaw(t, encapLoopbackAddr, encapChecksumIPv4(encapChecksumUDP(encapChecksumRealPeer, clearWrong)))
	encapInjectRaw(t, encapLoopbackAddr, encapChecksumIPv4(encapChecksumUDP(encapLoopbackPeerAddr, clearRight)))
	if got := encapChecksumDelivered(t, app); !bytes.Equal(got, clearRight) {
		t.Fatalf("the application read %q first, want %q: this host verifies no UDP checksum, so nothing below means anything", got, clearRight)
	}

	// Control 2: a datagram no NAT touched comes out of ESP with the checksum it had.
	espRight := []byte("ESP, right checksum")
	right := encapChecksumUDP(encapLoopbackPeerAddr, espRight)
	encapInjectRaw(t, encapLoopbackAddr, encapChecksumIPv4(encapChecksumESPInUDP(t, 1, right)))
	if got, want := encapChecksumReceived(t, raw, espRight), binary.BigEndian.Uint16(right[6:]); got != want {
		t.Fatalf("a right checksum %#04x came out of ESP as %#04x", want, got)
	}
	if got := encapChecksumDelivered(t, app); !bytes.Equal(got, espRight) {
		t.Fatalf("the application read %q, want %q", got, espRight)
	}

	// The measurement: the peer computed the checksum over its real address, and the
	// packet arrives from the NAT's.
	espWrong := []byte("ESP, checksum of the real address")
	wrong := encapChecksumUDP(encapChecksumRealPeer, espWrong)
	sent := binary.BigEndian.Uint16(wrong[6:])
	recomputed := binary.BigEndian.Uint16(encapChecksumUDP(encapLoopbackPeerAddr, espWrong)[6:])
	if sent == recomputed || sent == 0 {
		t.Fatalf("the test's own checksum %#04x is not wrong for the addresses the packet arrives with", sent)
	}
	encapInjectRaw(t, encapLoopbackAddr, encapChecksumIPv4(encapChecksumESPInUDP(t, 2, wrong)))
	switch got := encapChecksumReceived(t, raw, espWrong); got {
	case sent:
		t.Logf("the UDP checksum field is still %#04x, and %#04x is right for the addresses beside it", got, recomputed)
	case 0, recomputed:
		t.Errorf("the UDP checksum field is %#04x, which RFC 3948 Section 3.1.2 allows: Linux now conforms. "+
			"Lift LL-XFRM-ESPINUDP-UDP-CHECKSUM (docs/architecture/linux-limitations.md) and the {partial} of RFC3948-3.1.2-1 "+
			"(standards/rfc/short/rfc3948.md)", got)
	default:
		t.Errorf("the UDP checksum field is %#04x: neither the %#04x the peer sent, nor zero, nor the right %#04x", got, sent, recomputed)
	}
	if got := encapChecksumDelivered(t, app); !bytes.Equal(got, espWrong) {
		t.Errorf("the application read %q, want %q", got, espWrong)
	}
}
