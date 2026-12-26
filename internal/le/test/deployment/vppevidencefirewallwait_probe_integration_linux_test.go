//go:build integration && linux

// Design: docs/architecture/testing/interop.md -- real Linux probes for firewall-links-wait and firewall-limit-rate
// Overview: vppevidencefirewallwait.go -- scenario runner that builds and invokes this binary inside container netns
// Related: vppevidencefirewallwait_pppoe_rate_probe_integration_linux_test.go -- PPPoE and AC-14 rate-limit probe modes
package testdeployment

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"golang.zx2c4.com/wireguard/wgctrl"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	vppFWWaitMode        = flag.String("vpp-fwwait-mode", "", "probe mode: sender, receiver, wg-setup, bgp-flowspec, bgp-dualstack, pppoe-client, rate-sender, rate-receiver")
	vppFWWaitDst         = flag.String("vpp-fwwait-dst", "", "destination IPv4 address for sender/rate-sender")
	vppFWWaitLocal       = flag.String("vpp-fwwait-local", "", "optional local IPv4 address to bind")
	vppFWWaitDeniedPort  = flag.Int("vpp-fwwait-denied-port", 40001, "UDP destination port for denied packets")
	vppFWWaitPermitPort  = flag.Int("vpp-fwwait-permit-port", 40002, "UDP destination port for permitted packets")
	vppFWWaitInterval    = flag.Duration("vpp-fwwait-interval", time.Millisecond, "interval between denied+permitted packet pairs")
	vppFWWaitDuration    = flag.Duration("vpp-fwwait-duration", 0, "optional run duration (0 = run until SIGTERM)")
	vppFWWaitStatsFile   = flag.String("vpp-fwwait-stats-file", "", "JSON stats file updated on SIGUSR1 and exit")
	vppFWWaitBindAddr    = flag.String("vpp-fwwait-bind", "0.0.0.0", "bind IP for receiver or BGP peer")
	vppFWWaitBindV6      = flag.String("vpp-fwwait-bind-v6", "", "bind IPv6 for bgp-dualstack peer")
	vppFWWaitBGPPort     = flag.Int("vpp-fwwait-bgp-port", 179, "TCP port for BGP peer modes")
	vppFWWaitBGPASN      = flag.Uint("vpp-fwwait-bgp-asn", 65002, "AS number for BGP peer modes")
	vppFWWaitBGPRouterID = flag.String("vpp-fwwait-bgp-rid", "10.61.3.2", "BGP router-id for BGP peer modes")
	vppFWWaitWGIf        = flag.String("vpp-fwwait-wg-if", "", "WireGuard Linux device name for wg-setup")
	vppFWWaitWGPrivKey   = flag.String("vpp-fwwait-wg-priv", "", "base64 WireGuard private key")
	vppFWWaitWGPeerPub   = flag.String("vpp-fwwait-wg-peer-pub", "", "base64 WireGuard peer public key")
	vppFWWaitWGPort      = flag.Int("vpp-fwwait-wg-port", 51820, "WireGuard listen port")
	vppFWWaitWGEndpoint  = flag.String("vpp-fwwait-wg-endpoint", "", "WireGuard peer endpoint host:port")
	vppFWWaitIfName      = flag.String("vpp-fwwait-if", "", "Linux interface name for AF_PACKET modes")
	vppFWWaitDstMAC      = flag.String("vpp-fwwait-dst-mac", "", "destination MAC address for AF_PACKET modes")
	vppFWWaitSessions    = flag.Int("vpp-fwwait-sessions", 1, "number of PPPoE sessions to open")
	vppFWWaitPPPoEUser   = flag.String("vpp-fwwait-pppoe-user", "alice", "PPPoE CHAP username")
	vppFWWaitPPPoEPass   = flag.String("vpp-fwwait-pppoe-pass", "s3cr3t", "PPPoE CHAP password")
	vppFWWaitRateKind    = flag.String("vpp-fwwait-rate-kind", "", "rate-sender kind: flood-denied-and-permit, fragments, vlan0, classify-miss")
	vppFWWaitRateBPS     = flag.Uint64("vpp-fwwait-rate-bps", 512000, "target send rate in bytes/sec")
	vppFWWaitPermitBPS   = flag.Uint64("vpp-fwwait-permit-bps", 400000, "permitted send rate in bytes/sec for flood-denied-and-permit")
	vppFWWaitWarmup      = flag.Duration("vpp-fwwait-warmup", time.Second, "warmup duration before measuring rate-receiver")
	vppFWWaitMeasure     = flag.Duration("vpp-fwwait-measure", 4*time.Second, "measurement duration for rate-receiver")
	vppFWWaitExtraSrc    = flag.String("vpp-fwwait-extra-src", "", "secondary source IPv4 for denied flood in rate-sender")
	vppFWWaitMissPort    = flag.Int("vpp-fwwait-miss-port", 41003, "UDP port for classify-miss packets")
)

const (
	bgpHeaderLen = 19
)

// TestVPPFirewallWaitProbe runs real Linux packet senders, receivers, BGP
// peers, WireGuard setup, PPPoE subscriber clients, and rate-limit probes
// inside container network namespaces for firewall-links-wait and
// firewall-limit-rate.
//
// VALIDATES: real packets cross VPP continuously across boot, commit, kill,
// tunnels, external VPP, PPPoE, and rate-limit tests with exact packet counts.
// PREVENTS: mock-only assertions that never verify real forwarding behavior.
func TestVPPFirewallWaitProbe(t *testing.T) {
	if *vppFWWaitMode == "" {
		t.Skip("launched by firewall-links-wait / firewall-limit-rate scenarios inside container netns")
	}
	switch *vppFWWaitMode {
	case fwWaitProbeModeSender:
		runFWWaitSender(t)
	case fwWaitProbeModeReceiver:
		runFWWaitReceiver(t)
	case fwWaitProbeModeWGSetup:
		runFWWaitWGSetup(t)
	case fwWaitProbeModeBGPFlowSpec:
		runFWWaitBGPFlowSpec(t)
	case fwWaitProbeModeBGPDualStack:
		runFWWaitBGPDualStack(t)
	case fwWaitProbeModePPPoEClient:
		runFWWaitPPPoEClient(t)
	case fwWaitProbeModeRateSender:
		runFWWaitRateSender(t)
	case fwWaitProbeModeRateReceiver:
		runFWWaitRateReceiver(t)
	default:
		t.Fatalf("unknown -vpp-fwwait-mode %q", *vppFWWaitMode)
	}
}

func runFWWaitSender(t *testing.T) {
	t.Helper()
	dstIP := net.ParseIP(*vppFWWaitDst).To4()
	if dstIP == nil {
		t.Fatalf("invalid -vpp-fwwait-dst %q", *vppFWWaitDst)
	}
	var localAddr *net.UDPAddr
	if *vppFWWaitLocal != "" {
		ip := net.ParseIP(*vppFWWaitLocal).To4()
		if ip == nil {
			t.Fatalf("invalid -vpp-fwwait-local %q", *vppFWWaitLocal)
		}
		localAddr = &net.UDPAddr{IP: ip}
	}
	conn, err := net.ListenUDP("udp4", localAddr)
	if err != nil {
		t.Fatalf("listen udp4 sender: %v", err)
	}
	defer conn.Close() //nolint:errcheck // best-effort cleanup of finished probe socket

	// Linux veth TX checksum offload leaves inner UDP checksums CHECKSUM_PARTIAL
	// inside ipip/gre tunnels; VPP's af_packet reads raw frames without vnet_hdr,
	// so the receiver netns would drop 65535/65536 tunneled UDP packets on bad
	// checksum. Zero IPv4 UDP checksum (RFC 768) avoids partial-offload corruption.
	rawConn, err := conn.SyscallConn()
	if err != nil {
		t.Fatalf("sender SyscallConn: %v", err)
	}
	var sockErr error
	if err := rawConn.Control(func(fd uintptr) {
		sockErr = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_NO_CHECK, 1)
	}); err != nil {
		t.Fatalf("sender rawConn.Control: %v", err)
	}
	if sockErr != nil {
		t.Fatalf("sender SO_NO_CHECK: %v", sockErr)
	}

	deniedDst := &net.UDPAddr{IP: dstIP, Port: *vppFWWaitDeniedPort}
	permitDst := &net.UDPAddr{IP: dstIP, Port: *vppFWWaitPermitPort}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	if *vppFWWaitDuration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *vppFWWaitDuration)
		defer cancel()
	}

	interval := *vppFWWaitInterval
	if interval <= 0 {
		interval = time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	writeFWWaitLine(fwWaitSenderReady)
	var seq uint64
	var sentDenied, sentPermitted uint64
	var denyBuf [32]byte
	var permBuf [32]byte
	copy(denyBuf[:4], "DENY")
	copy(permBuf[:4], "PERM")

	for {
		select {
		case <-ctx.Done():
			var tb textbuf.Buffer
			writeFWWaitLine(tb.Str("FWWAIT-SENDER-STATS sent_denied=").Uint(sentDenied).
				Str(" sent_permitted=").Uint(sentPermitted).String())
			return
		case <-ticker.C:
			seq++
			binary.BigEndian.PutUint64(denyBuf[4:12], seq)
			binary.BigEndian.PutUint64(permBuf[4:12], seq)
			// Tolerate transient ENETUNREACH/EHOSTUNREACH while VPP links are
			// down or restarting: the sender never pauses.
			if _, err := conn.WriteToUDP(denyBuf[:], deniedDst); err == nil {
				sentDenied++
			}
			if _, err := conn.WriteToUDP(permBuf[:], permitDst); err == nil {
				sentPermitted++
			}
		}
	}
}

type fwWaitRecvState struct {
	mu       sync.Mutex
	snap     fwWaitRecvSnapshot
	bySource map[string]*fwWaitRecvBucket
}

func newFWWaitRecvState() *fwWaitRecvState {
	return &fwWaitRecvState{bySource: make(map[string]*fwWaitRecvBucket, 128)}
}

func (s *fwWaitRecvState) record(srcIP string, denied bool, bytesLen, seq uint64, nowNs int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.bySource[srcIP]
	if !ok {
		b = &fwWaitRecvBucket{}
		s.bySource[srcIP] = b
	}
	if denied {
		s.snap.ReceivedDenied++
		s.snap.DeniedBytes += bytesLen
		b.Denied++
		b.DeniedBytes += bytesLen
		if b.FirstDeniedSeq == 0 {
			b.FirstDeniedSeq = seq
		}
		return
	}
	s.snap.ReceivedPermitted++
	s.snap.PermittedBytes += bytesLen
	b.Permitted++
	b.PermittedBytes += bytesLen
	b.LastPermittedSq = seq
	if b.FirstPermitNs == 0 {
		b.FirstPermitNs = nowNs
	}
}

func (s *fwWaitRecvState) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snap = fwWaitRecvSnapshot{}
	clear(s.bySource)
}

func (s *fwWaitRecvState) snapshot() fwWaitRecvSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.snap
	if len(s.bySource) > 0 {
		out.BySource = make(map[string]fwWaitRecvBucket, len(s.bySource))
		for k, v := range s.bySource {
			out.BySource[k] = *v
		}
	}
	return out
}

func writeFWWaitSnapshotAtomic(path string, snap fwWaitRecvSnapshot) error {
	if path == "" {
		return nil
	}
	data, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func runFWWaitReceiver(t *testing.T) {
	t.Helper()
	bindIP := net.ParseIP(*vppFWWaitBindAddr)
	if bindIP == nil {
		t.Fatalf("invalid -vpp-fwwait-bind %q", *vppFWWaitBindAddr)
	}
	denyConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: bindIP, Port: *vppFWWaitDeniedPort})
	if err != nil {
		t.Fatalf("listen denied udp4 %s:%d: %v", bindIP, *vppFWWaitDeniedPort, err)
	}
	defer denyConn.Close() //nolint:errcheck // cleanup on exit
	var permConn *net.UDPConn
	if *vppFWWaitPermitPort > 0 {
		permConn, err = net.ListenUDP("udp4", &net.UDPAddr{IP: bindIP, Port: *vppFWWaitPermitPort})
		if err != nil {
			t.Fatalf("listen permitted udp4 %s:%d: %v", bindIP, *vppFWWaitPermitPort, err)
		}
		defer permConn.Close() //nolint:errcheck // cleanup on exit
	}

	state := newFWWaitRecvState()
	var wg sync.WaitGroup
	readLoop := func(conn *net.UDPConn, denied bool) {
		defer wg.Done()
		var buf [2048]byte
		for {
			n, from, readErr := conn.ReadFromUDP(buf[:])
			if readErr != nil {
				return
			}
			var seq uint64
			if n >= 12 {
				seq = binary.BigEndian.Uint64(buf[4:12])
			}
			state.record(from.IP.String(), denied, uint64(n), seq, time.Now().UnixNano())
		}
	}
	wg.Add(1)
	go readLoop(denyConn, true)
	if permConn != nil {
		wg.Add(1)
		go readLoop(permConn, false)
	}

	sigCh := make(chan os.Signal, 8)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT, syscall.SIGUSR1, syscall.SIGUSR2)
	defer signal.Stop(sigCh)

	_ = writeFWWaitSnapshotAtomic(*vppFWWaitStatsFile, state.snapshot())
	writeFWWaitLine(fwWaitReceiverReady)

	for sig := range sigCh {
		switch sig {
		case syscall.SIGUSR1:
			_ = writeFWWaitSnapshotAtomic(*vppFWWaitStatsFile, state.snapshot())
		case syscall.SIGUSR2:
			state.reset()
			_ = writeFWWaitSnapshotAtomic(*vppFWWaitStatsFile, state.snapshot())
		default:
			_ = denyConn.Close()
			if permConn != nil {
				_ = permConn.Close()
			}
			wg.Wait()
			snap := state.snapshot()
			_ = writeFWWaitSnapshotAtomic(*vppFWWaitStatsFile, snap)
			data, _ := json.Marshal(snap)
			writeFWWaitLine("FWWAIT-RECV-STATS:" + string(data))
			return
		}
	}
}

func runFWWaitWGSetup(t *testing.T) {
	t.Helper()
	if *vppFWWaitWGIf == "" {
		t.Fatal("missing -vpp-fwwait-wg-if")
	}
	priv, err := wgtypes.ParseKey(*vppFWWaitWGPrivKey)
	if err != nil {
		t.Fatalf("parse -vpp-fwwait-wg-priv: %v", err)
	}
	peerPub, err := wgtypes.ParseKey(*vppFWWaitWGPeerPub)
	if err != nil {
		t.Fatalf("parse -vpp-fwwait-wg-peer-pub: %v", err)
	}
	endpoint, err := net.ResolveUDPAddr("udp4", *vppFWWaitWGEndpoint)
	if err != nil {
		t.Fatalf("resolve -vpp-fwwait-wg-endpoint %q: %v", *vppFWWaitWGEndpoint, err)
	}
	_, anyV4, err := net.ParseCIDR("0.0.0.0/0")
	if err != nil {
		t.Fatalf("parse 0.0.0.0/0: %v", err)
	}
	client, err := wgctrl.New()
	if err != nil {
		t.Fatalf("wgctrl.New: %v", err)
	}
	defer client.Close() //nolint:errcheck // best-effort netlink close

	port := *vppFWWaitWGPort
	keepalive := 5 * time.Second
	cfg := wgtypes.Config{
		PrivateKey:   &priv,
		ListenPort:   &port,
		ReplacePeers: true,
		Peers: []wgtypes.PeerConfig{{
			PublicKey:                   peerPub,
			Endpoint:                    endpoint,
			ReplaceAllowedIPs:           true,
			AllowedIPs:                  []net.IPNet{*anyV4},
			PersistentKeepaliveInterval: &keepalive,
		}},
	}
	if err := client.ConfigureDevice(*vppFWWaitWGIf, cfg); err != nil {
		t.Fatalf("wgctrl ConfigureDevice(%s): %v", *vppFWWaitWGIf, err)
	}
	writeFWWaitLine(fwWaitWGReady)
}

// --- Minimal BGP-4 peers for FlowSpec churn (Row 4) and Dual-Stack (Row 8) ---

const (
	bgpTypeOpen     = 1
	bgpTypeUpdate   = 2
	bgpTypeKeepalve = 4
)

func buildBGPOpen(asn uint32, hold uint16, routerID net.IP, caps [][]byte) []byte {
	var optParams []byte
	for _, capBody := range caps {
		optParams = append(optParams, 2, byte(len(capBody)))
		optParams = append(optParams, capBody...)
	}
	myAS16 := uint16(23456)
	if asn <= 0xffff {
		myAS16 = uint16(asn)
	}
	body := make([]byte, 10+len(optParams))
	body[0] = 4 // BGP-4
	binary.BigEndian.PutUint16(body[1:3], myAS16)
	binary.BigEndian.PutUint16(body[3:5], hold)
	copy(body[5:9], routerID.To4())
	body[9] = byte(len(optParams))
	copy(body[10:], optParams)
	return wrapBGPMessage(bgpTypeOpen, body)
}

func bgpCapMP(afi uint16, safi uint8) []byte {
	b := []byte{1, 4, 0, 0, 0, safi}
	binary.BigEndian.PutUint16(b[2:4], afi)
	return b
}

func bgpCapAS4(asn uint32) []byte {
	b := []byte{65, 4, 0, 0, 0, 0}
	binary.BigEndian.PutUint32(b[2:6], asn)
	return b
}

func wrapBGPMessage(msgType byte, body []byte) []byte {
	total := bgpHeaderLen + len(body)
	msg := make([]byte, total)
	for i := range 16 {
		msg[i] = 0xff
	}
	binary.BigEndian.PutUint16(msg[16:18], uint16(total))
	msg[18] = msgType
	copy(msg[bgpHeaderLen:], body)
	return msg
}

func buildBGPUnicastCover(asn uint32) []byte {
	var attrs []byte
	// ORIGIN = IGP (0)
	attrs = append(attrs, 0x40, 1, 1, 0)
	// AS_PATH = AS_SEQUENCE(1, asn4)
	asPath := []byte{0x40, 2, 6, 2, 1, 0, 0, 0, 0}
	binary.BigEndian.PutUint32(asPath[5:9], asn)
	attrs = append(attrs, asPath...)
	// NEXT_HOP = 192.0.2.1 (RFC 4271 Section 6.3 requires a non-loopback unicast address)
	attrs = append(attrs, 0x40, 3, 4, 192, 0, 2, 1)

	nlri := []byte{24, 198, 51, 100}
	body := make([]byte, 4+len(attrs)+len(nlri))
	binary.BigEndian.PutUint16(body[0:2], 0)
	binary.BigEndian.PutUint16(body[2:4], uint16(len(attrs)))
	copy(body[4:], attrs)
	copy(body[4+len(attrs):], nlri)
	return wrapBGPMessage(bgpTypeUpdate, body)
}

func buildBGPFlowSpecAnnounce(asn uint32, dstIP [4]byte) []byte {
	// NLRI: length=6, type=1 (dest prefix), prefixlen=32, 4-byte IP.
	nlri := []byte{6, 1, 32, dstIP[0], dstIP[1], dstIP[2], dstIP[3]}
	var attrs []byte
	// ORIGIN = IGP (0)
	attrs = append(attrs, 0x40, 1, 1, 0)
	// AS_PATH = AS_SEQUENCE(1, asn4)
	asPath := []byte{0x40, 2, 6, 2, 1, 0, 0, 0, 0}
	binary.BigEndian.PutUint32(asPath[5:9], asn)
	attrs = append(attrs, asPath...)
	// EXTENDED_COMMUNITIES = FlowSpec traffic-rate 0.0 (discard)
	attrs = append(attrs, 0xc0, 16, 8, 0x80, 0x06, 0, 0, 0, 0, 0, 0)
	// MP_REACH_NLRI: AFI=1, SAFI=133, NHlen=0, Reserved=0, NLRI
	mpReach := make([]byte, 0, 5+len(nlri))
	mpReach = append(mpReach, 0x00, 0x01, 133, 0, 0)
	mpReach = append(mpReach, nlri...)
	attrs = append(attrs, 0x80, 14, byte(len(mpReach)))
	attrs = append(attrs, mpReach...)

	body := make([]byte, 4+len(attrs))
	binary.BigEndian.PutUint16(body[0:2], 0)
	binary.BigEndian.PutUint16(body[2:4], uint16(len(attrs)))
	copy(body[4:], attrs)
	return wrapBGPMessage(bgpTypeUpdate, body)
}

func buildBGPFlowSpecWithdraw(dstIP [4]byte) []byte {
	nlri := []byte{6, 1, 32, dstIP[0], dstIP[1], dstIP[2], dstIP[3]}
	mpUnreach := make([]byte, 0, 3+len(nlri))
	mpUnreach = append(mpUnreach, 0x00, 0x01, 133)
	mpUnreach = append(mpUnreach, nlri...)
	attrs := append([]byte{0x80, 15, byte(len(mpUnreach))}, mpUnreach...)

	body := make([]byte, 4+len(attrs))
	binary.BigEndian.PutUint16(body[0:2], 0)
	binary.BigEndian.PutUint16(body[2:4], uint16(len(attrs)))
	copy(body[4:], attrs)
	return wrapBGPMessage(bgpTypeUpdate, body)
}

func readBGPMessage(r io.Reader) (byte, error) {
	var hdr [bgpHeaderLen]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, err
	}
	length := int(binary.BigEndian.Uint16(hdr[16:18]))
	if length < bgpHeaderLen || length > 4096 {
		return 0, errors.New("invalid BGP message length")
	}
	body := make([]byte, length-bgpHeaderLen)
	if len(body) > 0 {
		if _, err := io.ReadFull(r, body); err != nil {
			return 0, err
		}
	}
	return hdr[18], nil
}

func serveBGPConn(ctx context.Context, conn net.Conn, asn uint32, rid net.IP, caps [][]byte, churnFlowSpec bool) {
	defer conn.Close() //nolint:errcheck // best-effort cleanup of peer session
	open := buildBGPOpen(asn, 30, rid, caps)
	keepalive := wrapBGPMessage(bgpTypeKeepalve, nil)
	if _, err := conn.Write(open); err != nil {
		return
	}
	// Await peer OPEN and send KEEPALIVE.
	if err := conn.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return
	}
	msgType, err := readBGPMessage(conn)
	if err != nil || msgType != bgpTypeOpen {
		return
	}
	if _, err := conn.Write(keepalive); err != nil {
		return
	}
	// Wait for peer KEEPALIVE so session is Established.
	msgType, err = readBGPMessage(conn)
	if err != nil || msgType != bgpTypeKeepalve {
		return
	}
	_ = conn.SetReadDeadline(time.Time{})

	var closed atomic.Bool
	go func() {
		defer closed.Store(true)
		for {
			if _, readErr := readBGPMessage(conn); readErr != nil {
				return
			}
		}
	}()

	kaTicker := time.NewTicker(8 * time.Second)
	defer kaTicker.Stop()

	if !churnFlowSpec {
		for {
			if closed.Load() {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-kaTicker.C:
				if _, err := conn.Write(keepalive); err != nil {
					return
				}
			}
		}
	}

	// Send an RFC 8955 covering IPv4 unicast route (198.51.100.0/24) before
	// churning FlowSpec so Ze's FlowSpec validation selects every announcement.
	cover := buildBGPUnicastCover(asn)
	if _, err := conn.Write(cover); err != nil {
		return
	}

	announce := buildBGPFlowSpecAnnounce(asn, [4]byte{198, 51, 100, 250})
	withdraw := buildBGPFlowSpecWithdraw([4]byte{198, 51, 100, 250})
	churn := time.NewTicker(fwWaitBGPChurnGap)
	defer churn.Stop()
	announced := false
	for {
		if closed.Load() {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-kaTicker.C:
			if _, err := conn.Write(keepalive); err != nil {
				return
			}
		case <-churn.C:
			msg := announce
			if announced {
				msg = withdraw
			}
			if _, err := conn.Write(msg); err != nil {
				return
			}
			announced = !announced
		}
	}
}

func runFWWaitBGPFlowSpec(t *testing.T) {
	t.Helper()
	rid := net.ParseIP(*vppFWWaitBGPRouterID).To4()
	if rid == nil {
		t.Fatalf("invalid -vpp-fwwait-bgp-rid %q", *vppFWWaitBGPRouterID)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	addr := net.JoinHostPort(*vppFWWaitBindAddr, strconv.Itoa(*vppFWWaitBGPPort))
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp4", addr)
	if err != nil {
		t.Fatalf("listen bgp-flowspec %s: %v", addr, err)
	}
	defer ln.Close() //nolint:errcheck // cleanup on exit

	caps := [][]byte{bgpCapMP(1, 1), bgpCapMP(1, 133), bgpCapAS4(uint32(*vppFWWaitBGPASN))}
	var wg sync.WaitGroup
	wg.Go(func() {
		<-ctx.Done()
		_ = ln.Close()
	})
	writeFWWaitLine(fwWaitBGPReady)
	for {
		conn, acceptErr := ln.Accept()
		if acceptErr != nil {
			break
		}
		wg.Go(func() {
			serveBGPConn(ctx, conn, uint32(*vppFWWaitBGPASN), rid, caps, true)
		})
	}
	wg.Wait()
}

func runFWWaitBGPDualStack(t *testing.T) {
	t.Helper()
	rid := net.ParseIP(*vppFWWaitBGPRouterID).To4()
	if rid == nil {
		t.Fatalf("invalid -vpp-fwwait-bgp-rid %q", *vppFWWaitBGPRouterID)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	var lc net.ListenConfig
	portStr := strconv.Itoa(*vppFWWaitBGPPort)
	ln4, err := lc.Listen(ctx, "tcp4", net.JoinHostPort(*vppFWWaitBindAddr, portStr))
	if err != nil {
		t.Fatalf("listen bgp v4: %v", err)
	}
	defer ln4.Close() //nolint:errcheck // cleanup on exit

	ln6, err := lc.Listen(ctx, "tcp6", net.JoinHostPort(*vppFWWaitBindV6, portStr))
	if err != nil {
		t.Fatalf("listen bgp v6: %v", err)
	}
	defer ln6.Close() //nolint:errcheck // cleanup on exit

	caps4 := [][]byte{bgpCapMP(1, 1), bgpCapAS4(uint32(*vppFWWaitBGPASN))}
	caps6 := [][]byte{bgpCapMP(2, 1), bgpCapAS4(uint32(*vppFWWaitBGPASN))}

	var wg sync.WaitGroup
	wg.Go(func() {
		<-ctx.Done()
		_ = ln4.Close()
		_ = ln6.Close()
	})
	acceptLoop := func(ln net.Listener, caps [][]byte) {
		defer wg.Done()
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			wg.Go(func() {
				serveBGPConn(ctx, conn, uint32(*vppFWWaitBGPASN), rid, caps, false)
			})
		}
	}
	wg.Add(2)
	go acceptLoop(ln4, caps4)
	go acceptLoop(ln6, caps6)

	writeFWWaitLine(fwWaitBGPReady)
	wg.Wait()
}

func writeFWWaitLine(line string) {
	_, _ = os.Stdout.WriteString(strings.TrimRight(line, "\n") + "\n")
}
