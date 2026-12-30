// Design: docs/architecture/testing/ci-format.md -- compiled VRF client capture, decoy watcher, and file marker fixtures
// Related: register_vrf_clients_capture.go -- init() registration of client/vrf-* capture fixtures
// Related: dns_names_helpers.go -- shared helperLogWriter and signal shutdown patterns

package fixture

import (
	"context"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	bmpHeaderBytes     = 6
	bmpVersion3        = 3
	bmpMsgTypeInit     = 4
	bmpMaxFrameBytes   = 65536
	bmpConnReadTimeout = 5 * time.Second
	bmpWorkerCount     = 4
)

type vrfBMPCollector struct {
	ln   net.Listener
	log  *helperLogWriter
	wg   sync.WaitGroup
	mu   sync.Mutex
	conn map[net.Conn]struct{}
}

func (c *vrfBMPCollector) closeAll() {
	_ = c.ln.Close() //nolint:errcheck // shutdown listener on cancel
	c.mu.Lock()
	for conn := range c.conn {
		_ = conn.Close() //nolint:errcheck // shutdown active client connection on cancel
	}
	c.mu.Unlock()
}

func (c *vrfBMPCollector) trackConn(conn net.Conn) {
	c.mu.Lock()
	c.conn[conn] = struct{}{}
	c.mu.Unlock()
}

func (c *vrfBMPCollector) untrackConn(conn net.Conn) {
	c.mu.Lock()
	delete(c.conn, conn)
	c.mu.Unlock()
	_ = conn.Close() //nolint:errcheck // connection cleanup
}

func (c *vrfBMPCollector) acceptLoop(ctx context.Context, connCh chan<- net.Conn) {
	defer c.wg.Done()
	defer close(connCh)
	for {
		conn, err := c.ln.Accept()
		if err != nil {
			return
		}
		select {
		case connCh <- conn:
		case <-ctx.Done():
			_ = conn.Close() //nolint:errcheck // shutdown race cleanup
			return
		}
	}
}

func (c *vrfBMPCollector) connWorker(ctx context.Context, connCh <-chan net.Conn) {
	defer c.wg.Done()
	for conn := range connCh {
		c.trackConn(conn)
		handleBMPCollectorConn(ctx, conn, c.log)
		c.untrackConn(conn)
	}
}

func runVRFBMPCollectorDriver(ctx context.Context, args []string) error {
	sigCtx, stop := signal.NotifyContext(ctx, syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	return runVRFBMPCollector(sigCtx, args, os.Stdout, os.Stderr, nil)
}

func runVRFBMPCollector(ctx context.Context, args []string, stdout, stderr io.Writer, onBound func(netip.AddrPort)) error {
	flags := flag.NewFlagSet("client/vrf-bmp-collector", flag.ContinueOnError)
	flags.SetOutput(stderr)
	listen := flags.String("listen", "", "TCP host:port to bind")
	logFile := flags.String("log-file", "", "optional file to append Initiation receipts to")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *listen == "" {
		return errors.New("client/vrf-bmp-collector: --listen is required")
	}

	lc := &net.ListenConfig{}
	ln, err := lc.Listen(ctx, "tcp", *listen)
	if err != nil {
		return fmt.Errorf("client/vrf-bmp-collector: listen on %s: %w", *listen, err)
	}
	ap, err := netip.ParseAddrPort(ln.Addr().String())
	if err != nil {
		_ = ln.Close() //nolint:errcheck // cleanup after parse error
		return fmt.Errorf("client/vrf-bmp-collector: parse bound addr %q: %w", ln.Addr(), err)
	}

	collector := &vrfBMPCollector{
		ln:   ln,
		log:  &helperLogWriter{stdout: stdout, logPath: *logFile},
		conn: make(map[net.Conn]struct{}),
	}
	stopClose := context.AfterFunc(ctx, collector.closeAll)
	defer stopClose()

	connCh := make(chan net.Conn)
	collector.wg.Add(1 + bmpWorkerCount)
	go collector.acceptLoop(ctx, connCh)
	for range bmpWorkerCount {
		go collector.connWorker(ctx, connCh)
	}

	collector.log.announceReady(stderr)
	if onBound != nil {
		onBound(ap)
	}

	<-ctx.Done()
	collector.closeAll()
	collector.wg.Wait()
	return nil
}

func handleBMPCollectorConn(ctx context.Context, conn net.Conn, log *helperLogWriter) {
	remoteIP := formatRemoteIP(conn.RemoteAddr())
	hdr := make([]byte, bmpHeaderBytes)
	sawInit := false

	for {
		if ctx.Err() != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(bmpConnReadTimeout)) //nolint:errcheck // keep loop interruptible
		if _, err := io.ReadFull(conn, hdr); err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() && ctx.Err() == nil {
				continue
			}
			return
		}
		if hdr[0] != bmpVersion3 {
			return
		}
		frameLen := binary.BigEndian.Uint32(hdr[1:5])
		if frameLen < bmpHeaderBytes {
			return
		}
		if frameLen > bmpMaxFrameBytes {
			return
		}
		bodyLen := int(frameLen) - bmpHeaderBytes
		if bodyLen > 0 {
			body := make([]byte, bodyLen)
			_ = conn.SetReadDeadline(time.Now().Add(bmpConnReadTimeout)) //nolint:errcheck // bounded frame read
			if _, err := io.ReadFull(conn, body); err != nil {
				return
			}
		}
		if !sawInit {
			if hdr[5] != bmpMsgTypeInit {
				return
			}
			sawInit = true
			var line textbuf.Buffer
			line.Str("INITIATION FROM ").Str(remoteIP).Byte('\n')
			log.writeLine(line.String())
		}
	}
}

type decoyUDPConn struct {
	port int
	conn net.PacketConn
}

type decoyTCPListener struct {
	port int
	ln   net.Listener
}

func runVRFDecoyWatchDriver(ctx context.Context, args []string) error {
	sigCtx, stop := signal.NotifyContext(ctx, syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	return runVRFDecoyWatch(sigCtx, args, os.Stdout, os.Stderr, nil)
}

func runVRFDecoyWatch(ctx context.Context, args []string, stdout, stderr io.Writer, onBound func(udpAddrs, tcpAddrs []netip.AddrPort)) error {
	flags := flag.NewFlagSet("client/vrf-decoy-watch", flag.ContinueOnError)
	flags.SetOutput(stderr)
	bind := flags.String("bind", "", "bind IP address inside the decoy namespace")
	logFile := flags.String("log-file", "", "file truncated to empty at startup where leaked packets/connections are recorded")
	var udpPorts stringSliceFlag
	var tcpPorts stringSliceFlag
	flags.Var(&udpPorts, "udp", "UDP port to watch (repeatable)")
	flags.Var(&tcpPorts, "tcp", "TCP port to watch (repeatable)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *bind == "" {
		return errors.New("client/vrf-decoy-watch: --bind is required")
	}
	if *logFile == "" {
		return errors.New("client/vrf-decoy-watch: --log-file is required")
	}
	bindAddr, err := netip.ParseAddr(*bind)
	if err != nil {
		return fmt.Errorf("client/vrf-decoy-watch: parse --bind %q: %w", *bind, err)
	}
	udpNums, err := parsePortList(udpPorts, "udp")
	if err != nil {
		return err
	}
	tcpNums, err := parsePortList(tcpPorts, "tcp")
	if err != nil {
		return err
	}
	if len(udpNums) == 0 && len(tcpNums) == 0 {
		return errors.New("client/vrf-decoy-watch: at least one --udp or --tcp port is required")
	}

	if err := os.WriteFile(*logFile, nil, 0o600); err != nil { //nolint:gosec // test fixture log path from CLI flag; cliio:allow test fixture initializes a log file path that helperLogWriter later appends to, never stdout
		return fmt.Errorf("client/vrf-decoy-watch: initialize log %s: %w", *logFile, err)
	}

	udpConns, udpAddrs, tcpListeners, tcpAddrs, err := openDecoySockets(ctx, bindAddr, udpNums, tcpNums)
	if err != nil {
		return err
	}

	log := &helperLogWriter{stdout: stdout, logPath: *logFile}
	var wg sync.WaitGroup
	stopClose := context.AfterFunc(ctx, func() {
		closeDecoySockets(udpConns, tcpListeners)
	})
	defer stopClose()

	for _, entry := range udpConns {
		wg.Add(1)
		go watchDecoyUDP(entry.port, entry.conn, log, &wg)
	}
	for _, entry := range tcpListeners {
		wg.Add(1)
		go watchDecoyTCP(entry.port, entry.ln, log, &wg)
	}

	log.announceReady(stderr)
	if onBound != nil {
		onBound(udpAddrs, tcpAddrs)
	}

	<-ctx.Done()
	closeDecoySockets(udpConns, tcpListeners)
	wg.Wait()
	return nil
}

func openDecoySockets(ctx context.Context, bindAddr netip.Addr, udpPorts, tcpPorts []int) ([]decoyUDPConn, []netip.AddrPort, []decoyTCPListener, []netip.AddrPort, error) {
	lc := &net.ListenConfig{}
	udpConns := make([]decoyUDPConn, 0, len(udpPorts))
	udpAddrs := make([]netip.AddrPort, 0, len(udpPorts))
	tcpListeners := make([]decoyTCPListener, 0, len(tcpPorts))
	tcpAddrs := make([]netip.AddrPort, 0, len(tcpPorts))
	bindIP := bindAddr.Unmap().String()

	for _, port := range udpPorts {
		addr := net.JoinHostPort(bindIP, strconv.Itoa(port))
		conn, err := lc.ListenPacket(ctx, "udp", addr)
		if err != nil {
			closeDecoySockets(udpConns, tcpListeners)
			return nil, nil, nil, nil, fmt.Errorf("client/vrf-decoy-watch: listen udp %s: %w", addr, err)
		}
		ap, err := netip.ParseAddrPort(conn.LocalAddr().String())
		if err != nil {
			_ = conn.Close() //nolint:errcheck // cleanup after parse error
			closeDecoySockets(udpConns, tcpListeners)
			return nil, nil, nil, nil, fmt.Errorf("client/vrf-decoy-watch: parse udp addr %q: %w", conn.LocalAddr(), err)
		}
		udpConns = append(udpConns, decoyUDPConn{port: port, conn: conn})
		udpAddrs = append(udpAddrs, ap)
	}

	for _, port := range tcpPorts {
		addr := net.JoinHostPort(bindIP, strconv.Itoa(port))
		ln, err := lc.Listen(ctx, "tcp", addr)
		if err != nil {
			closeDecoySockets(udpConns, tcpListeners)
			return nil, nil, nil, nil, fmt.Errorf("client/vrf-decoy-watch: listen tcp %s: %w", addr, err)
		}
		ap, err := netip.ParseAddrPort(ln.Addr().String())
		if err != nil {
			_ = ln.Close() //nolint:errcheck // cleanup after parse error
			closeDecoySockets(udpConns, tcpListeners)
			return nil, nil, nil, nil, fmt.Errorf("client/vrf-decoy-watch: parse tcp addr %q: %w", ln.Addr(), err)
		}
		tcpListeners = append(tcpListeners, decoyTCPListener{port: port, ln: ln})
		tcpAddrs = append(tcpAddrs, ap)
	}
	return udpConns, udpAddrs, tcpListeners, tcpAddrs, nil
}

func closeDecoySockets(udpConns []decoyUDPConn, tcpListeners []decoyTCPListener) {
	for _, entry := range udpConns {
		_ = entry.conn.Close() //nolint:errcheck // shutdown decoy UDP listener
	}
	for _, entry := range tcpListeners {
		_ = entry.ln.Close() //nolint:errcheck // shutdown decoy TCP listener
	}
}

func watchDecoyUDP(port int, conn net.PacketConn, log *helperLogWriter, wg *sync.WaitGroup) {
	defer wg.Done()
	buf := make([]byte, helperUDPBufBytes)
	for {
		n, remote, err := conn.ReadFrom(buf)
		if err != nil {
			return
		}
		var line textbuf.Buffer
		line.Str("LEAK UDP :").Int(int64(port)).Str(" FROM ").Str(formatRemoteIP(remote)).Str(" (").Int(int64(n)).Str(" bytes)\n")
		log.writeLine(line.String())
	}
}

func watchDecoyTCP(port int, ln net.Listener, log *helperLogWriter, wg *sync.WaitGroup) {
	defer wg.Done()
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		var line textbuf.Buffer
		line.Str("LEAK TCP :").Int(int64(port)).Str(" FROM ").Str(formatRemoteIP(conn.RemoteAddr())).Byte('\n')
		log.writeLine(line.String())
		_ = conn.Close() //nolint:errcheck // decoy immediately rejects/closes leaked connections
	}
}

func parsePortList(raw []string, kind string) ([]int, error) {
	out := make([]int, 0, len(raw))
	for _, item := range raw {
		port, err := strconv.Atoi(item)
		if err != nil {
			return nil, fmt.Errorf("client/vrf-decoy-watch: invalid --%s port %q", kind, item)
		}
		if port < 0 {
			return nil, fmt.Errorf("client/vrf-decoy-watch: invalid --%s port %q", kind, item)
		}
		if port > 65535 {
			return nil, fmt.Errorf("client/vrf-decoy-watch: invalid --%s port %q", kind, item)
		}
		out = append(out, port)
	}
	return out, nil
}

func formatRemoteIP(addr net.Addr) string {
	if addr == nil {
		return valueUnknown
	}
	raw := addr.String()
	if ap, err := netip.ParseAddrPort(raw); err == nil {
		return ap.Addr().Unmap().String()
	}
	return raw
}

func runVRFFileMark(_ context.Context, args []string) error {
	flags := flag.NewFlagSet("client/vrf-file-mark", flag.ContinueOnError)
	marker := flags.String("marker", "", "marker line appended to each target file")
	var files stringSliceFlag
	flags.Var(&files, "file", "file path to append the marker line to (repeatable)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *marker == "" {
		return errors.New("client/vrf-file-mark: --marker is required")
	}
	if len(files) == 0 {
		return errors.New("client/vrf-file-mark: at least one --file is required")
	}
	var line textbuf.Buffer
	line.Str(*marker).Byte('\n')
	payload := line.String()
	for _, path := range files {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) //nolint:gosec // test fixture target path from CLI flag
		if err != nil {
			return fmt.Errorf("client/vrf-file-mark: open %s: %w", path, err)
		}
		_, writeErr := f.WriteString(payload)
		syncErr := f.Sync()
		closeErr := f.Close()
		if writeErr != nil {
			return fmt.Errorf("client/vrf-file-mark: write %s: %w", path, writeErr)
		}
		if syncErr != nil {
			return fmt.Errorf("client/vrf-file-mark: sync %s: %w", path, syncErr)
		}
		if closeErr != nil {
			return fmt.Errorf("client/vrf-file-mark: close %s: %w", path, closeErr)
		}
	}
	return nil
}
