//go:build integration && linux

// Design: docs/architecture/iface/vlan-qos-map.md -- raw AF_PACKET Ethernet probe
// Overview: vppifacestandalone.go -- standalone VPP runner that builds and invokes this probe
//
// This test binary runs inside Linux peer and VPP containers to inject and
// capture raw Ethernet frames over AF_PACKET SOCK_RAW without Python or
// tcpdump text parsing. PACKET_AUXDATA is enabled on receive so offloaded
// 802.1Q tags are reconstructed into raw wire bytes before reporting.

package testdeployment

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"flag"
	"net"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	vppWireMode         = flag.String("vpp-wire-mode", "", "wire probe mode: send or recv")
	vppWireIf           = flag.String("vpp-wire-if", "", "Linux network interface name")
	vppWireFrameHex     = flag.String("vpp-wire-frame", "", "hex-encoded Ethernet frame for send mode")
	vppWireCount        = flag.Int("vpp-wire-count", 3, "number of frames to transmit in send mode (1..16)")
	vppWireMatchTag     = flag.String("vpp-wire-match-tag", "", "ASCII payload marker to match in recv mode")
	vppWireRSVPType     = flag.Int("vpp-wire-rsvp-type", 0, "RSVP message type to match in recv mode (1=PATH, 2=RESV, 5=PathTear)")
	vppWireExpectAbsent = flag.Bool("vpp-wire-expect-absent", false, "succeed cleanly when no matching frame arrives before timeout")
	vppWireTimeout      = flag.Duration("vpp-wire-timeout", 8*time.Second, "capture deadline in recv mode")
)

const (
	vppWireSendCountMax   = 16
	vppWireSendGap        = 100 * time.Millisecond
	vppWireRecvFrameBound = 2048
	vppWireAuxDataSize    = 20
)

// TestVPPIfaceWireProbe injects or captures raw Ethernet frames over AF_PACKET
// inside a Linux container for standalone vpp-iface proofs.
//
// VALIDATES: real Ethernet bytes (802.1Q PCP and 0x8847 MPLS) cross VPP and
// arrive on peer veth interfaces intact.
// PREVENTS: CLI-only assertions or tcpdump text parsing hiding wire defects.
func TestVPPIfaceWireProbe(t *testing.T) {
	if *vppWireMode == "" {
		t.Skip("launched by standalone vpp-iface scenarios inside Linux containers")
	}
	switch *vppWireMode {
	case vppWireProbeModeSend:
		runVPPIfaceWireSend(t)
	case vppWireProbeModeRecv:
		runVPPIfaceWireRecv(t)
	default:
		t.Fatalf("unknown -vpp-wire-mode %q", *vppWireMode)
	}
}

func htons16(v uint16) uint16 {
	var b [2]byte
	binary.BigEndian.PutUint16(b[:], v)
	return binary.NativeEndian.Uint16(b[:])
}

func runVPPIfaceWireSend(t *testing.T) {
	t.Helper()
	if *vppWireIf == "" {
		t.Fatal("missing -vpp-wire-if")
	}
	frame, err := hex.DecodeString(*vppWireFrameHex)
	if err != nil {
		t.Fatalf("decode -vpp-wire-frame: %v", err)
	}
	if len(frame) < 14 {
		t.Fatalf("Ethernet frame too short: %d bytes", len(frame))
	}
	count := min(max(*vppWireCount, 1), vppWireSendCountMax)

	iface, err := net.InterfaceByName(*vppWireIf)
	if err != nil {
		t.Fatalf("lookup interface %q: %v", *vppWireIf, err)
	}
	proto := htons16(unix.ETH_P_ALL)
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW|unix.SOCK_CLOEXEC, int(proto))
	if err != nil {
		t.Fatalf("open AF_PACKET send socket: %v", err)
	}
	defer func() {
		if closeErr := unix.Close(fd); closeErr != nil {
			t.Errorf("close AF_PACKET send socket: %v", closeErr)
		}
	}()

	var dst [8]byte
	copy(dst[:6], frame[:6])
	addr := &unix.SockaddrLinklayer{
		Protocol: proto,
		Ifindex:  iface.Index,
		Halen:    6,
		Addr:     dst,
	}
	for i := range count {
		if err := unix.Sendto(fd, frame, 0, addr); err != nil {
			t.Fatalf("sendto %s (attempt %d): %v", *vppWireIf, i+1, err)
		}
		if i+1 < count {
			time.Sleep(vppWireSendGap)
		}
	}
}

func runVPPIfaceWireRecv(t *testing.T) {
	t.Helper()
	if *vppWireIf == "" {
		t.Fatal("missing -vpp-wire-if")
	}
	if *vppWireRSVPType < 0 || *vppWireRSVPType > 255 {
		t.Fatalf("invalid -vpp-wire-rsvp-type %d (want 0..255)", *vppWireRSVPType)
	}
	iface, err := net.InterfaceByName(*vppWireIf)
	if err != nil {
		t.Fatalf("lookup interface %q: %v", *vppWireIf, err)
	}
	proto := htons16(unix.ETH_P_ALL)
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, int(proto))
	if err != nil {
		t.Fatalf("open AF_PACKET recv socket: %v", err)
	}
	defer func() {
		if closeErr := unix.Close(fd); closeErr != nil {
			t.Errorf("close AF_PACKET recv socket: %v", closeErr)
		}
	}()
	if err := unix.SetsockoptInt(fd, unix.SOL_PACKET, unix.PACKET_AUXDATA, 1); err != nil {
		t.Fatalf("enable PACKET_AUXDATA on %s: %v", *vppWireIf, err)
	}
	if err := unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: proto, Ifindex: iface.Index}); err != nil {
		t.Fatalf("bind AF_PACKET to %s: %v", *vppWireIf, err)
	}

	writeWireProbeLine(vppWireProbeReady)

	match := []byte(*vppWireMatchTag)
	deadline := time.Now().Add(*vppWireTimeout)
	var buf [4096]byte
	var oob [256]byte
	seen := 0
	for range vppWireRecvFrameBound {
		if !time.Now().Before(deadline) {
			break
		}
		poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		if _, err := unix.Poll(poll, 100); err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			t.Fatalf("poll %s: %v", *vppWireIf, err)
		}
		n, oobn, _, from, err := unix.Recvmsg(fd, buf[:], oob[:], 0)
		if errors.Is(err, unix.EAGAIN) {
			continue
		}
		if err != nil {
			t.Fatalf("recvmsg %s: %v", *vppWireIf, err)
		}
		link, ok := from.(*unix.SockaddrLinklayer)
		if !ok {
			continue
		}
		if link.Pkttype == unix.PACKET_OUTGOING {
			continue
		}
		seen++
		frame := make([]byte, n)
		copy(frame, buf[:n])
		if tpid, tci, hasVLAN := parsePacketAuxVLAN(oob[:oobn]); hasVLAN {
			frame = reconstructAuxVLANFrame(frame, tpid, tci)
		}
		if len(match) > 0 && !bytes.Contains(frame, match) {
			continue
		}
		if *vppWireRSVPType > 0 && !matchRSVPWireFrame(frame, uint8(*vppWireRSVPType)) {
			continue
		}
		var tb textbuf.Buffer
		writeWireProbeLine(tb.Str(vppWireProbeFramePrefix).Str(hex.EncodeToString(frame)).String())
		if *vppWireExpectAbsent {
			t.Fatalf("unexpected matching Ethernet frame captured on %s", *vppWireIf)
		}
		return
	}
	if *vppWireExpectAbsent {
		writeWireProbeLine(vppWireProbeNone)
		return
	}
	t.Fatalf("no Ethernet frame matching tag=%q rsvp-type=%d captured on %s within %s (saw %d frames)",
		*vppWireMatchTag, *vppWireRSVPType, *vppWireIf, *vppWireTimeout, seen)
}

func parsePacketAuxVLAN(oob []byte) (tpid, tci uint16, ok bool) {
	cmsgs, err := unix.ParseSocketControlMessage(oob)
	if err != nil {
		return 0, 0, false
	}
	for _, msg := range cmsgs {
		if msg.Header.Level != unix.SOL_PACKET {
			continue
		}
		if msg.Header.Type != unix.PACKET_AUXDATA {
			continue
		}
		if len(msg.Data) < vppWireAuxDataSize {
			continue
		}
		status := binary.NativeEndian.Uint32(msg.Data[0:4])
		if status&unix.TP_STATUS_VLAN_VALID == 0 {
			continue
		}
		tci = binary.NativeEndian.Uint16(msg.Data[16:18])
		tpid = binary.NativeEndian.Uint16(msg.Data[18:20])
		if status&unix.TP_STATUS_VLAN_TPID_VALID == 0 || tpid == 0 {
			tpid = ethType8021Q
		}
		return tpid, tci, true
	}
	return 0, 0, false
}

func writeWireProbeLine(line string) {
	_, _ = os.Stdout.WriteString(line + "\n")
}
