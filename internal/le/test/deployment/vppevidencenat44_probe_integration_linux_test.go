//go:build integration && linux

// Design: docs/architecture/testing/interop.md -- real Linux socket probe for firewall-nat44
// Overview: vppevidencenat44.go -- the scenario runner that builds and invokes this binary inside container netns
package testdeployment

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"io"
	"net"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	vppNAT44Mode      = flag.String("vpp-nat44-mode", "", "firewall-nat44 probe mode: server, tcp-client, tcp-hold, udp-client, icmp-sniffer")
	vppNAT44Label     = flag.String("vpp-nat44-label", "host", "label echoed in server replies")
	vppNAT44TCPAddr   = flag.String("vpp-nat44-tcp", "", "TCP listen or target host:port")
	vppNAT44UDPAddr   = flag.String("vpp-nat44-udp", "", "UDP listen or target host:port")
	vppNAT44LocalIP   = flag.String("vpp-nat44-local", "", "optional local IPv4 address to bind")
	vppNAT44TTL       = flag.Int("vpp-nat44-ttl", 0, "optional IPv4 TTL (> 0) for client sockets")
	vppNAT44Msg       = flag.String("vpp-nat44-msg", "hello", "payload sent by client")
	vppNAT44Expect    = flag.String("vpp-nat44-expect", "", "expected substring in tcp-hold replies")
	vppNAT44ReadyFile = flag.String("vpp-nat44-ready-file", "", "marker file created once tcp-hold verified initial reply")
	vppNAT44GoFile    = flag.String("vpp-nat44-go-file", "", "trigger file awaited before tcp-hold sends second message")
	vppNAT44Timeout   = flag.Duration("vpp-nat44-timeout", 5*time.Second, "per-operation socket timeout")
)

const (
	nat44TCPWorkerCount   = 4
	nat44TCPQueueDepth    = 16
	nat44ICMPReadBound    = 64
	nat44ICMPTypeEchoReq  = 8
	nat44HoldWaitMax      = 60 * time.Second
	nat44HoldPollInterval = 100 * time.Millisecond
)

// TestVPPNAT44SocketProbe runs real Linux TCP, UDP, and ICMP sockets inside
// the container's network namespaces for the firewall-nat44 deployment proof.
//
// VALIDATES: real Linux sockets observe the translated source address and
// receive replies translated back across VPP NAT44-ED.
// PREVENTS: mock-only NAT assertions that never move a real packet through VPP.
func TestVPPNAT44SocketProbe(t *testing.T) {
	if *vppNAT44Mode == "" {
		t.Skip("launched by firewall-nat44 deployment scenario inside container netns")
	}
	switch *vppNAT44Mode {
	case nat44ProbeModeServer:
		runNAT44ProbeServer(t)
	case nat44ProbeModeTCPClient:
		runNAT44ProbeTCPClient(t)
	case nat44ProbeModeTCPHold:
		runNAT44ProbeTCPHold(t)
	case nat44ProbeModeUDPClient:
		runNAT44ProbeUDPClient(t)
	case nat44ProbeModeICMPSniff:
		runNAT44ProbeICMPSniffer(t)
	default:
		t.Fatalf("unknown -vpp-nat44-mode %q", *vppNAT44Mode)
	}
}

func runNAT44ProbeServer(t *testing.T) {
	t.Helper()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	var wg sync.WaitGroup
	var tcpListener net.Listener
	if *vppNAT44TCPAddr != "" {
		var lc net.ListenConfig
		ln, err := lc.Listen(ctx, "tcp4", *vppNAT44TCPAddr)
		if err != nil {
			t.Fatalf("listen tcp4 %s: %v", *vppNAT44TCPAddr, err)
		}
		tcpListener = ln
		conns := make(chan net.Conn, nat44TCPQueueDepth)
		for range nat44TCPWorkerCount {
			wg.Go(func() {
				for conn := range conns {
					serveNAT44TCPConn(conn, *vppNAT44Label)
				}
			})
		}
		wg.Go(func() {
			defer close(conns)
			for {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				select {
				case conns <- conn:
				case <-ctx.Done():
					_ = conn.Close()
					return
				}
			}
		})
	}

	var udpConn net.PacketConn
	if *vppNAT44UDPAddr != "" {
		var lc net.ListenConfig
		pc, err := lc.ListenPacket(ctx, "udp4", *vppNAT44UDPAddr)
		if err != nil {
			if tcpListener != nil {
				_ = tcpListener.Close()
			}
			t.Fatalf("listen udp4 %s: %v", *vppNAT44UDPAddr, err)
		}
		udpConn = pc
		wg.Go(func() {
			serveNAT44UDPConn(pc, *vppNAT44Label)
		})
	}

	writeNAT44Line(vppNAT44ProbeReady)
	<-ctx.Done()
	if tcpListener != nil {
		_ = tcpListener.Close()
	}
	if udpConn != nil {
		_ = udpConn.Close()
	}
	wg.Wait()
}

func serveNAT44TCPConn(conn net.Conn, label string) {
	defer conn.Close() //nolint:errcheck // best-effort close of finished probe client socket
	peerIP := nat44RemoteIP(conn.RemoteAddr())
	scanner := bufio.NewScanner(conn)
	for scanner.Scan() {
		var tb textbuf.Buffer
		reply := tb.Str(label).Str(" peer=").Str(peerIP).Str(" data=").Str(scanner.Text()).Byte('\n').String()
		if _, err := io.WriteString(conn, reply); err != nil {
			return
		}
	}
}

func serveNAT44UDPConn(pc net.PacketConn, label string) {
	buf := make([]byte, 2048)
	for {
		n, addr, err := pc.ReadFrom(buf)
		if err != nil {
			return
		}
		peerIP := nat44RemoteIP(addr)
		var tb textbuf.Buffer
		reply := tb.Str(label).Str(" peer=").Str(peerIP).Str(" data=").Str(strings.TrimSpace(string(buf[:n]))).String()
		if _, err := pc.WriteTo([]byte(reply), addr); err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
		}
	}
}

func nat44RemoteIP(addr net.Addr) string {
	host, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		return addr.String()
	}
	return host
}

func nat44Dialer(localIP string, ttl int, timeout time.Duration) net.Dialer {
	d := net.Dialer{Timeout: timeout}
	if localIP != "" {
		ip := net.ParseIP(localIP)
		if ip != nil {
			d.LocalAddr = &net.TCPAddr{IP: ip}
		}
	}
	if ttl > 0 {
		d.Control = func(_, _ string, c syscall.RawConn) error {
			var setErr error
			if err := c.Control(func(fd uintptr) {
				setErr = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_TTL, ttl)
			}); err != nil {
				return err
			}
			return setErr
		}
	}
	return d
}

func runNAT44ProbeTCPClient(t *testing.T) {
	t.Helper()
	dialer := nat44Dialer(*vppNAT44LocalIP, *vppNAT44TTL, *vppNAT44Timeout)
	conn, err := dialer.Dial("tcp4", *vppNAT44TCPAddr)
	if err != nil {
		t.Fatalf("dial tcp4 %s: %v", *vppNAT44TCPAddr, err)
	}
	defer conn.Close() //nolint:errcheck // best-effort close after reading reply
	if err := conn.SetDeadline(time.Now().Add(*vppNAT44Timeout)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	if _, err := io.WriteString(conn, *vppNAT44Msg+"\n"); err != nil {
		t.Fatalf("write message: %v", err)
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		t.Fatalf("read reply: %v", err)
	}
	writeNAT44Line(vppNAT44ReplyPrefix + strings.TrimSpace(line))
}

func runNAT44ProbeTCPHold(t *testing.T) {
	t.Helper()
	dialer := nat44Dialer(*vppNAT44LocalIP, *vppNAT44TTL, *vppNAT44Timeout)
	conn, err := dialer.Dial("tcp4", *vppNAT44TCPAddr)
	if err != nil {
		t.Fatalf("dial tcp4 %s: %v", *vppNAT44TCPAddr, err)
	}
	defer conn.Close() //nolint:errcheck // best-effort close after hold check
	reader := bufio.NewReader(conn)

	if err := conn.SetDeadline(time.Now().Add(*vppNAT44Timeout)); err != nil {
		t.Fatalf("set initial deadline: %v", err)
	}
	if _, err := io.WriteString(conn, "before\n"); err != nil {
		t.Fatalf("write before: %v", err)
	}
	first, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("read before reply: %v", err)
	}
	first = strings.TrimSpace(first)
	if *vppNAT44Expect != "" {
		if !strings.Contains(first, *vppNAT44Expect) {
			t.Fatalf("before reply %q does not contain %q", first, *vppNAT44Expect)
		}
	}
	writeNAT44Line(vppNAT44HoldBeforePrefix + first)

	if err := conn.SetDeadline(time.Time{}); err != nil {
		t.Fatalf("clear hold deadline: %v", err)
	}
	if *vppNAT44ReadyFile != "" {
		if err := os.WriteFile(*vppNAT44ReadyFile, []byte(first+"\n"), 0o600); err != nil {
			t.Fatalf("write ready file: %v", err)
		}
	}
	if !waitForNAT44File(*vppNAT44GoFile, nat44HoldWaitMax) {
		t.Fatalf("trigger file %q did not appear within %s", *vppNAT44GoFile, nat44HoldWaitMax)
	}

	if err := conn.SetDeadline(time.Now().Add(*vppNAT44Timeout)); err != nil {
		t.Fatalf("set after deadline: %v", err)
	}
	if _, err := io.WriteString(conn, "after\n"); err != nil {
		t.Fatalf("write after: %v", err)
	}
	second, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("read after reply: %v", err)
	}
	second = strings.TrimSpace(second)
	if *vppNAT44Expect != "" {
		if !strings.Contains(second, *vppNAT44Expect) {
			t.Fatalf("after reply %q does not contain %q", second, *vppNAT44Expect)
		}
	}
	writeNAT44Line(vppNAT44HoldAfterPrefix + second)
}

func runNAT44ProbeUDPClient(t *testing.T) {
	t.Helper()
	dialer := nat44Dialer(*vppNAT44LocalIP, *vppNAT44TTL, *vppNAT44Timeout)
	if *vppNAT44LocalIP != "" {
		ip := net.ParseIP(*vppNAT44LocalIP)
		if ip != nil {
			dialer.LocalAddr = &net.UDPAddr{IP: ip}
		}
	}
	conn, err := dialer.Dial("udp4", *vppNAT44UDPAddr)
	if err != nil {
		t.Fatalf("dial udp4 %s: %v", *vppNAT44UDPAddr, err)
	}
	defer conn.Close() //nolint:errcheck // best-effort close after UDP probe
	if err := conn.SetDeadline(time.Now().Add(*vppNAT44Timeout)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	if _, err := conn.Write([]byte(*vppNAT44Msg)); err != nil {
		t.Fatalf("write udp message: %v", err)
	}
	buf := make([]byte, 2048)
	n, err := conn.Read(buf)
	if err != nil {
		t.Fatalf("read udp reply: %v", err)
	}
	writeNAT44Line(vppNAT44ReplyPrefix + strings.TrimSpace(string(buf[:n])))
}

func runNAT44ProbeICMPSniffer(t *testing.T) {
	t.Helper()
	bind := *vppNAT44LocalIP
	if bind == "" {
		bind = "0.0.0.0"
	}
	var lc net.ListenConfig
	pc, err := lc.ListenPacket(t.Context(), "ip4:icmp", bind)
	if err != nil {
		t.Fatalf("listen ip4:icmp %s: %v", bind, err)
	}
	defer pc.Close() //nolint:errcheck // best-effort close after ICMP capture
	if err := pc.SetReadDeadline(time.Now().Add(*vppNAT44Timeout)); err != nil {
		t.Fatalf("set icmp deadline: %v", err)
	}
	writeNAT44Line(vppNAT44SnifferReady)
	buf := make([]byte, 1500)
	for range nat44ICMPReadBound {
		n, addr, err := pc.ReadFrom(buf)
		if err != nil {
			t.Fatalf("read icmp echo request: %v", err)
		}
		if n < 1 {
			continue
		}
		if buf[0] != nat44ICMPTypeEchoReq {
			continue
		}
		writeNAT44Line(vppNAT44ICMPSrcPrefix + addr.String())
		return
	}
	t.Fatal("bound reached without observing an ICMP echo request")
}

func waitForNAT44File(path string, timeout time.Duration) bool {
	if path == "" {
		return true
	}
	deadline := time.Now().Add(timeout)
	for {
		if _, err := os.Stat(path); err == nil {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(nat44HoldPollInterval)
	}
}

func writeNAT44Line(line string) {
	_, _ = os.Stdout.WriteString(line + "\n")
}
