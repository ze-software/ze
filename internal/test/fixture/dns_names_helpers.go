// Design: docs/architecture/resolve.md -- Ze never reads or uses /etc/resolv.conf
// Related: register_dns_names_helpers.go -- init() registration of these five fixtures
// Related: resolv_decoy.go -- mount-namespace /etc/resolv.conf decoy server and runner
// Related: register_appliance_e2fsck.go -- sibling appliance build fixture conventions
//
// dns_names_helpers.go implements five compiled Go test fixtures used by the
// spec-names-never-through-resolv-conf functional suites so no .ci file relies
// on python3 or ad-hoc sh -c loops:
//   - dns/stub: deterministic UDP DNS server logging every query and source IP
//   - dns/tcp-sink: IPv4/IPv6 TCP accept logger for source-family tests
//   - dns/udp-sink: UDP datagram logger for syslog and NTP tests
//   - dns/check-file: polling file and .tar.gz member assertion helper
//   - appliance/build-no-dns-warning: AC-34 appliance build driver under decoy

package fixture

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/appliance/permformat"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	fixtureDNSStub                  = "dns/stub"
	fixtureDNSTCPSink               = "dns/tcp-sink"
	fixtureDNSUDPSink               = "dns/udp-sink"
	fixtureDNSCheckFile             = "dns/check-file"
	fixtureApplianceBuildNoDNSWarn  = "appliance/build-no-dns-warning"
	helperReadyLine                 = "READY\n"
	helperCheckPollInterval         = 100 * time.Millisecond
	helperUDPBufBytes               = 65536
	applianceNoDNSName              = "nodns"
	applianceWarningResolvingFailed = "Resolving your hostname failed"
	applianceWarningDNSBroken       = "DNS may be broken"
	familyIPv4                      = "ipv4"
	familyIPv6                      = "ipv6"
	goosLinux                       = "linux"
)

// stringSliceFlag collects repeated string flag values in invocation order.
type stringSliceFlag []string

func (s *stringSliceFlag) String() string {
	return strings.Join(*s, ",")
}

func (s *stringSliceFlag) Set(value string) error {
	*s = append(*s, value)
	return nil
}

// helperLogWriter writes lines safely to an optional log file and a stdout writer.
type helperLogWriter struct {
	mu      sync.Mutex
	stdout  io.Writer
	logPath string
}

func (w *helperLogWriter) writeLine(line string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stdout != nil {
		_, _ = io.WriteString(w.stdout, line) //nolint:errcheck // best-effort test fixture stdout
	}
	if w.logPath == "" {
		return
	}
	f, err := os.OpenFile(w.logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) //nolint:gosec // test fixture log file path from CLI flag
	if err != nil {
		return
	}
	_, _ = f.WriteString(line) //nolint:errcheck // best-effort test fixture log write
	_ = f.Sync()               //nolint:errcheck // best-effort flush for polling readers
	_ = f.Close()              //nolint:errcheck // best-effort close
}

func (w *helperLogWriter) announceReady(stderr io.Writer) {
	w.mu.Lock()
	if w.stdout != nil {
		_, _ = io.WriteString(w.stdout, helperReadyLine) //nolint:errcheck // readiness line for test runner
	}
	w.mu.Unlock()
	if stderr != nil {
		_, _ = io.WriteString(stderr, helperReadyLine) //nolint:errcheck // readiness line for test runner
	}
}

// --- 1. dns/stub ---

type dnsStubRecords struct {
	v4 map[string][]netip.Addr
	v6 map[string][]netip.Addr
}

func parseDNSStubRecords(specs []string) (dnsStubRecords, error) {
	recs := dnsStubRecords{
		v4: make(map[string][]netip.Addr),
		v6: make(map[string][]netip.Addr),
	}
	for _, spec := range specs {
		rawName, rawIP, ok := strings.Cut(spec, "=")
		if !ok {
			return recs, fmt.Errorf("dns/stub: invalid --record %q (want <name>=<ip>)", spec)
		}
		name := strings.ToLower(mdns.Fqdn(strings.TrimSpace(rawName)))
		ip, err := netip.ParseAddr(strings.TrimSpace(rawIP))
		if err != nil {
			return recs, fmt.Errorf("dns/stub: invalid IP in --record %q: %w", spec, err)
		}
		ip = ip.Unmap()
		if ip.Is4() {
			recs.v4[name] = append(recs.v4[name], ip)
		} else {
			recs.v6[name] = append(recs.v6[name], ip)
		}
	}
	return recs, nil
}

type dnsStubServer struct {
	records dnsStubRecords
	log     *helperLogWriter
	server  *mdns.Server
	served  chan error
}

func (s *dnsStubServer) serve() {
	s.served <- s.server.ActivateAndServe()
}

func (s *dnsStubServer) handle(w mdns.ResponseWriter, req *mdns.Msg) {
	remoteIP := ""
	if w.RemoteAddr() != nil {
		raw := w.RemoteAddr().String()
		if host, _, err := net.SplitHostPort(raw); err == nil {
			remoteIP = host
		} else {
			remoteIP = raw
		}
	}

	reply := new(mdns.Msg)
	reply.SetReply(req)
	reply.Authoritative = true

	for _, q := range req.Question {
		qtype := mdns.TypeToString[q.Qtype]
		var tb textbuf.Buffer
		tb.Str("QUERY ").Str(q.Name).Byte(' ')
		if qtype == "" {
			tb.Str("TYPE").Uint(uint64(q.Qtype))
		} else {
			tb.Str(qtype)
		}
		tb.Str(" FROM ").Str(remoteIP).Byte('\n')
		s.log.writeLine(tb.String())

		key := strings.ToLower(mdns.Fqdn(q.Name))
		switch q.Qtype {
		case mdns.TypeA:
			for _, ip := range s.records.v4[key] {
				b := ip.As4()
				reply.Answer = append(reply.Answer, &mdns.A{
					Hdr: mdns.RR_Header{Name: q.Name, Rrtype: mdns.TypeA, Class: mdns.ClassINET, Ttl: 0},
					A:   net.IP(b[:]),
				})
			}
		case mdns.TypeAAAA:
			for _, ip := range s.records.v6[key] {
				b := ip.As16()
				reply.Answer = append(reply.Answer, &mdns.AAAA{
					Hdr:  mdns.RR_Header{Name: q.Name, Rrtype: mdns.TypeAAAA, Class: mdns.ClassINET, Ttl: 0},
					AAAA: net.IP(b[:]),
				})
			}
		}
	}

	_ = w.WriteMsg(reply) //nolint:errcheck // best-effort UDP test stub reply
}

func runDNSStubDriver(ctx context.Context, args []string) error {
	sigCtx, stop := signal.NotifyContext(ctx, syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	return runDNSStub(sigCtx, args, os.Stdout, os.Stderr, nil)
}

func runDNSStub(ctx context.Context, args []string, stdout, stderr io.Writer, onBound func(netip.AddrPort)) error {
	flags := flag.NewFlagSet(fixtureDNSStub, flag.ContinueOnError)
	flags.SetOutput(stderr)
	listen := flags.String("listen", "", "UDP host:port to bind")
	logFile := flags.String("log-file", "", "optional file to append query lines to")
	var recordSpecs stringSliceFlag
	flags.Var(&recordSpecs, "record", "DNS record mapping <name>=<ip> (repeatable)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *listen == "" {
		return errors.New("dns/stub: --listen is required")
	}
	records, err := parseDNSStubRecords(recordSpecs)
	if err != nil {
		return err
	}

	lc := &net.ListenConfig{}
	conn, err := lc.ListenPacket(ctx, "udp", *listen)
	if err != nil {
		return fmt.Errorf("dns/stub: listen on %s: %w", *listen, err)
	}
	bound, err := netip.ParseAddrPort(conn.LocalAddr().String())
	if err != nil {
		_ = conn.Close() //nolint:errcheck // cleanup after parse failure
		return fmt.Errorf("dns/stub: parse bound addr %q: %w", conn.LocalAddr(), err)
	}

	stub := &dnsStubServer{
		records: records,
		log:     &helperLogWriter{stdout: stdout, logPath: *logFile},
		served:  make(chan error, 1),
	}
	listening := make(chan struct{})
	stub.server = &mdns.Server{
		PacketConn:        conn,
		Handler:           mdns.HandlerFunc(stub.handle),
		NotifyStartedFunc: func() { close(listening) },
	}
	// One worker goroutine per server lifecycle; Shutdown stops it cleanly.
	go stub.serve()

	select {
	case <-listening:
	case serveErr := <-stub.served:
		if serveErr == nil {
			serveErr = errors.New("stopped before listening")
		}
		return fmt.Errorf("dns/stub: serve on %s: %w", *listen, serveErr)
	}

	stub.log.announceReady(stderr)
	if onBound != nil {
		onBound(bound)
	}

	select {
	case <-ctx.Done():
		_ = stub.server.Shutdown() //nolint:errcheck // graceful shutdown on signal/cancel
		if err := <-stub.served; err != nil {
			if !errors.Is(err, net.ErrClosed) {
				return fmt.Errorf("dns/stub: shutdown: %w", err)
			}
		}
		return nil
	case serveErr := <-stub.served:
		return serveErr
	}
}

// --- 2. dns/tcp-sink ---

type dnsTCPSink struct {
	log *helperLogWriter
	wg  sync.WaitGroup
}

func (s *dnsTCPSink) acceptLoop(ln net.Listener, defaultFamily string) {
	defer s.wg.Done()
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		remote := ""
		family := defaultFamily
		if conn.RemoteAddr() != nil {
			remote = conn.RemoteAddr().String()
			if ap, parseErr := netip.ParseAddrPort(remote); parseErr == nil {
				if ap.Addr().Unmap().Is4() {
					family = familyIPv4
				} else {
					family = familyIPv6
				}
			}
		}
		var tb textbuf.Buffer
		tb.Str("ACCEPT ").Str(family).Byte(' ').Str(remote).Byte('\n')
		s.log.writeLine(tb.String())
		_ = conn.Close() //nolint:errcheck // sink closes accepted connection immediately
	}
}

func runDNSTCPSinkDriver(ctx context.Context, args []string) error {
	sigCtx, stop := signal.NotifyContext(ctx, syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	return runDNSTCPSink(sigCtx, args, os.Stdout, os.Stderr, nil)
}

func runDNSTCPSink(ctx context.Context, args []string, stdout, stderr io.Writer, onBound func(v4, v6 netip.AddrPort)) error {
	flags := flag.NewFlagSet(fixtureDNSTCPSink, flag.ContinueOnError)
	flags.SetOutput(stderr)
	listen := flags.String("listen", "", "primary TCP host:port to bind")
	listenV6 := flags.String("listen-v6", "", "optional IPv6 TCP host:port to bind")
	logFile := flags.String("log-file", "", "optional file to append ACCEPT lines to")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *listen == "" {
		return errors.New("dns/tcp-sink: --listen is required")
	}

	lc := &net.ListenConfig{}
	ln1, err := lc.Listen(ctx, "tcp", *listen)
	if err != nil {
		return fmt.Errorf("dns/tcp-sink: listen on %s: %w", *listen, err)
	}
	ap1, err := netip.ParseAddrPort(ln1.Addr().String())
	if err != nil {
		_ = ln1.Close() //nolint:errcheck // cleanup after parse error
		return fmt.Errorf("dns/tcp-sink: parse bound addr %q: %w", ln1.Addr(), err)
	}

	var ln2 net.Listener
	var ap2 netip.AddrPort
	if *listenV6 != "" {
		ln2, err = lc.Listen(ctx, "tcp6", *listenV6)
		if err != nil {
			_ = ln1.Close() //nolint:errcheck // cleanup first listener
			return fmt.Errorf("dns/tcp-sink: listen-v6 on %s: %w", *listenV6, err)
		}
		ap2, err = netip.ParseAddrPort(ln2.Addr().String())
		if err != nil {
			_ = ln1.Close() //nolint:errcheck // cleanup first listener
			_ = ln2.Close() //nolint:errcheck // cleanup second listener
			return fmt.Errorf("dns/tcp-sink: parse bound v6 addr %q: %w", ln2.Addr(), err)
		}
	}

	sink := &dnsTCPSink{log: &helperLogWriter{stdout: stdout, logPath: *logFile}}
	fam1 := familyIPv4
	if !ap1.Addr().Unmap().Is4() {
		fam1 = familyIPv6
	}
	sink.wg.Add(1)
	go sink.acceptLoop(ln1, fam1)
	if ln2 != nil {
		sink.wg.Add(1)
		go sink.acceptLoop(ln2, familyIPv6)
	}

	sink.log.announceReady(stderr)
	if onBound != nil {
		onBound(ap1, ap2)
	}

	<-ctx.Done()
	_ = ln1.Close() //nolint:errcheck // shutdown listener on signal/cancel
	if ln2 != nil {
		_ = ln2.Close() //nolint:errcheck // shutdown v6 listener on signal/cancel
	}
	sink.wg.Wait()
	return nil
}

// --- 3. dns/udp-sink ---

type dnsUDPSink struct {
	log       *helperLogWriter
	logRemote bool
	wg        sync.WaitGroup
}

func (s *dnsUDPSink) readLoop(conn net.PacketConn) {
	defer s.wg.Done()
	buf := make([]byte, helperUDPBufBytes)
	for {
		n, remote, err := conn.ReadFrom(buf)
		if err != nil {
			return
		}
		payload := strings.TrimRight(string(buf[:n]), "\r\n")
		var tb textbuf.Buffer
		if s.logRemote && remote != nil {
			remoteIP := remote.String()
			if ap, parseErr := netip.ParseAddrPort(remoteIP); parseErr == nil {
				remoteIP = ap.Addr().Unmap().String()
			}
			tb.Str("FROM ").Str(remoteIP).Byte(' ')
		}
		tb.Str(payload).Byte('\n')
		s.log.writeLine(tb.String())
	}
}

func runDNSUDPSinkDriver(ctx context.Context, args []string) error {
	sigCtx, stop := signal.NotifyContext(ctx, syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	return runDNSUDPSink(sigCtx, args, os.Stdout, os.Stderr, nil)
}

func runDNSUDPSink(ctx context.Context, args []string, stdout, stderr io.Writer, onBound func(netip.AddrPort)) error {
	flags := flag.NewFlagSet(fixtureDNSUDPSink, flag.ContinueOnError)
	flags.SetOutput(stderr)
	listen := flags.String("listen", "", "UDP host:port to bind")
	logFile := flags.String("log-file", "", "optional file to append datagram lines to")
	logRemote := flags.Bool("log-remote", false, "prefix logged lines with FROM <remoteIP>")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *listen == "" {
		return errors.New("dns/udp-sink: --listen is required")
	}

	lc := &net.ListenConfig{}
	conn, err := lc.ListenPacket(ctx, "udp", *listen)
	if err != nil {
		return fmt.Errorf("dns/udp-sink: listen on %s: %w", *listen, err)
	}
	ap, err := netip.ParseAddrPort(conn.LocalAddr().String())
	if err != nil {
		_ = conn.Close() //nolint:errcheck // cleanup after parse error
		return fmt.Errorf("dns/udp-sink: parse bound addr %q: %w", conn.LocalAddr(), err)
	}

	sink := &dnsUDPSink{
		log:       &helperLogWriter{stdout: stdout, logPath: *logFile},
		logRemote: *logRemote,
	}
	sink.wg.Add(1)
	go sink.readLoop(conn)

	sink.log.announceReady(stderr)
	if onBound != nil {
		onBound(ap)
	}

	<-ctx.Done()
	_ = conn.Close() //nolint:errcheck // shutdown socket on signal/cancel
	sink.wg.Wait()
	return nil
}

// --- 4. dns/check-file ---

type dnsCheckFileOptions struct {
	emptyPath   string
	nonEmpty    string
	tarGlob     string
	tarMember   string
	afterMarker string
	inOrder     bool
	contains    []string
	notContains []string
}

func runDNSCheckFileDriver(ctx context.Context, args []string) error {
	return runDNSCheckFile(ctx, args, os.Stdout, os.Stderr)
}

func runDNSCheckFile(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet(fixtureDNSCheckFile, flag.ContinueOnError)
	flags.SetOutput(stderr)
	emptyPath := flags.String("empty", "", "path that must exist and be empty")
	nonEmpty := flags.String("non-empty", "", "path that must exist and be non-empty")
	awaitSec := flags.Int("await", 0, "maximum seconds to poll until checks pass")
	tarGlob := flags.String("tar-glob", "", "glob matching a .tar.gz archive in CWD")
	tarMember := flags.String("tar-member", "", "member name inside the archive matched by --tar-glob")
	afterMarker := flags.String("after", "", "only evaluate content after the last occurrence of this marker")
	inOrder := flags.Bool("in-order", false, "require --contains substrings to appear strictly in argument order")
	var contains stringSliceFlag
	var notContains stringSliceFlag
	flags.Var(&contains, "contains", "substring that must appear in the checked content (repeatable)")
	flags.Var(&notContains, "not-contains", "substring that must NOT appear in the checked content (repeatable)")
	if err := flags.Parse(args); err != nil {
		return err
	}

	opts := dnsCheckFileOptions{
		emptyPath:   *emptyPath,
		nonEmpty:    *nonEmpty,
		tarGlob:     *tarGlob,
		tarMember:   *tarMember,
		afterMarker: *afterMarker,
		inOrder:     *inOrder,
		contains:    contains,
		notContains: notContains,
	}
	if opts.emptyPath == "" && opts.nonEmpty == "" && opts.tarGlob == "" {
		return errors.New("dns/check-file: one of --empty, --non-empty, or --tar-glob is required")
	}
	if opts.tarGlob != "" && opts.tarMember == "" {
		return errors.New("dns/check-file: --tar-member is required with --tar-glob")
	}

	deadline := time.Now().Add(time.Duration(*awaitSec) * time.Second)
	var lastErr error
	for {
		content, emitContent, err := evaluateCheckFile(opts)
		if err == nil {
			if emitContent && content != "" {
				_, _ = io.WriteString(stdout, content) //nolint:errcheck // member output for test assertions
				if content[len(content)-1] != '\n' {
					_, _ = io.WriteString(stdout, "\n") //nolint:errcheck // trailing newline
				}
			}
			_, _ = io.WriteString(stdout, "OK: dns/check-file matched\n") //nolint:errcheck // verdict output
			return nil
		}
		lastErr = err
		if *awaitSec <= 0 {
			return lastErr
		}
		if time.Now().After(deadline) {
			return lastErr
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("dns/check-file canceled (last error: %w): %w", lastErr, ctx.Err())
		case <-time.After(helperCheckPollInterval):
		}
	}
}

func evaluateCheckFile(opts dnsCheckFileOptions) (string, bool, error) {
	var content string
	emitContent := false

	if opts.emptyPath != "" {
		raw, err := os.ReadFile(opts.emptyPath) //nolint:gosec // test fixture path from CLI flag
		if err != nil {
			return "", false, fmt.Errorf("dns/check-file: read --empty %s: %w", opts.emptyPath, err)
		}
		if len(raw) != 0 {
			return "", false, fmt.Errorf("dns/check-file: %s is not empty (%d bytes): %q", opts.emptyPath, len(raw), string(raw))
		}
		content = string(raw)
	}

	if opts.nonEmpty != "" {
		raw, err := os.ReadFile(opts.nonEmpty) //nolint:gosec // test fixture path from CLI flag
		if err != nil {
			return "", false, fmt.Errorf("dns/check-file: read --non-empty %s: %w", opts.nonEmpty, err)
		}
		if len(raw) == 0 {
			return "", false, fmt.Errorf("dns/check-file: %s is empty", opts.nonEmpty)
		}
		content = string(raw)
	}

	if opts.tarGlob != "" {
		memberBytes, err := readTarGzMember(opts.tarGlob, opts.tarMember)
		if err != nil {
			return "", false, err
		}
		content = string(memberBytes)
		emitContent = true
	}

	if opts.afterMarker != "" {
		idx := strings.LastIndex(content, opts.afterMarker)
		if idx < 0 {
			return "", false, fmt.Errorf("dns/check-file: --after marker %q not found", opts.afterMarker)
		}
		content = content[idx+len(opts.afterMarker):]
	}

	if err := checkContains(content, opts.contains, opts.inOrder); err != nil {
		return "", false, err
	}
	for _, needle := range opts.notContains {
		if strings.Contains(content, needle) {
			return "", false, fmt.Errorf("dns/check-file: content unexpectedly contains %q", needle)
		}
	}
	return content, emitContent, nil
}

func checkContains(content string, needles []string, inOrder bool) error {
	if !inOrder {
		for _, needle := range needles {
			if !strings.Contains(content, needle) {
				return fmt.Errorf("dns/check-file: content does not contain %q", needle)
			}
		}
		return nil
	}
	searchFrom := 0
	for _, needle := range needles {
		rel := strings.Index(content[searchFrom:], needle)
		if rel < 0 {
			if !strings.Contains(content, needle) {
				return fmt.Errorf("dns/check-file: content does not contain %q", needle)
			}
			return fmt.Errorf("dns/check-file: %q does not appear after previous --contains substring", needle)
		}
		searchFrom += rel + len(needle)
	}
	return nil
}

func readTarGzMember(globPattern, memberName string) ([]byte, error) {
	matches, err := filepath.Glob(globPattern)
	if err != nil {
		return nil, fmt.Errorf("dns/check-file: invalid --tar-glob %q: %w", globPattern, err)
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("dns/check-file: no archive matches %q", globPattern)
	}
	archivePath := matches[0]
	f, err := os.Open(archivePath) //nolint:gosec // archive matched by test glob
	if err != nil {
		return nil, fmt.Errorf("dns/check-file: open %s: %w", archivePath, err)
	}
	defer f.Close() //nolint:errcheck // read-only archive

	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("dns/check-file: gzip reader %s: %w", archivePath, err)
	}
	defer gz.Close() //nolint:errcheck // read-only archive

	tr := tar.NewReader(gz)
	want := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(memberName)), "./")
	for {
		hdr, nextErr := tr.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			return nil, fmt.Errorf("dns/check-file: read tar %s: %w", archivePath, nextErr)
		}
		got := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(hdr.Name)), "./")
		matched := got == want
		if !matched {
			matched = strings.HasSuffix(got, "/"+want)
		}
		if matched {
			data, readErr := io.ReadAll(tr)
			if readErr != nil {
				return nil, fmt.Errorf("dns/check-file: read member %s from %s: %w", hdr.Name, archivePath, readErr)
			}
			return data, nil
		}
	}
	return nil, fmt.Errorf("dns/check-file: member %q not found in %s", memberName, archivePath)
}

// --- 5. appliance/build-no-dns-warning ---

func runApplianceBuildNoDNSWarning(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("appliance/build-no-dns-warning takes no arguments")
	}
	if runtime.GOOS != goosLinux {
		return writeSkip("appliance/build-no-dns-warning: requires Linux build host")
	}

	repoRoot := os.Getenv(envRepoRoot)
	if repoRoot == "" {
		return writeSkip("appliance/build-no-dns-warning: ZE_REPO_ROOT is not set")
	}
	arch := runtime.GOARCH
	if !kernelbuilder.ArchSupported(arch) {
		return writeSkip("appliance/build-no-dns-warning: unsupported host arch " + arch)
	}
	for _, tool := range []string{permformat.CheckTool, permformat.FormatTool} {
		if toolErr := checkToolInSbinOrPath(tool); toolErr != nil {
			return writeSkip("appliance/build-no-dns-warning: " + toolErr.Error())
		}
	}
	modcache := filepath.Join(repoRoot, "third_party", "gokrazy", "modcache")
	info, statErr := os.Stat(modcache)
	if statErr != nil {
		return writeSkip("appliance/build-no-dns-warning: third_party/gokrazy/modcache not present")
	}
	if !info.IsDir() {
		return writeSkip("appliance/build-no-dns-warning: third_party/gokrazy/modcache is not a directory")
	}
	if goErr := checkGoToolchain(); goErr != nil {
		return writeSkip("appliance/build-no-dns-warning: " + goErr.Error())
	}
	if _, kernelErr := appliance.CachedRuntimeKernelTree(repoRoot, arch, func(a string) string {
		return "ze appliance kernel --target runtime --arch " + a
	}); kernelErr != nil {
		return writeSkip("appliance/build-no-dns-warning: runtime kernel not cached for " + arch)
	}

	// Re-enter a private Linux mount namespace before bind-mounting
	// /etc/resolv.conf so the host's file is never touched.
	handled, nsErr := enterResolvDecoyMountNS(ctx, os.Stdout, os.Stderr)
	if handled {
		return nsErr
	}

	zeBin, err := uiZEBinary()
	if err != nil {
		return err
	}
	relDir, err := os.MkdirTemp(".", "appliance-no-dns-")
	if err != nil {
		return err
	}
	dir, err := filepath.Abs(relDir)
	if err != nil {
		_ = os.RemoveAll(relDir) //nolint:errcheck // cleanup after Abs failure
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture-owned scratch tree

	appliancesDir := filepath.Join(dir, "appliances")
	if err := os.MkdirAll(appliancesDir, 0o750); err != nil {
		return err
	}

	var cfgBuf textbuf.Buffer
	cfgBuf.Str("{\n").
		Str(`  "identity": {"name": "nodns", "hostname": "nodns"},` + "\n").
		Str(`  "credentials": {"username": "admin", "admin-enabled": true},` + "\n").
		Str(`  "ssh": {"host": "0.0.0.0", "port": "22"},` + "\n").
		Str(`  "web": {"enabled": true, "host": "0.0.0.0", "port": "8080"},` + "\n").
		Str(`  "tls": {"cert-name": "nodns", "validity-years": 10},` + "\n").
		Str(`  "managed": false,` + "\n").
		Str(`  "device": {"address": "192.0.2.10", "update-port": 443},` + "\n").
		Str(`  "image": {"arch": "`).Str(arch).Str(`", "size-bytes": 2147483648},` + "\n").
		Str(`  "qemu": {"ssh-port": 2222, "web-port": 28080, "gokrazy-port": 18080}` + "\n").
		Str("}\n")
	cfgPath := filepath.Join(dir, "nodns-config.json")
	if err := writeFixtureFileAtomic(cfgPath, []byte(cfgBuf.String()), 0o600); err != nil {
		return err
	}

	buildEnv := extra1Environment(map[string]string{
		applianceE2fsckSSHPassword:   valueSecret,
		applianceE2fsckPassphraseEnv: "",
	})
	initCmd := exec.CommandContext(ctx, zeBin, applianceSubcommand, "--dir", appliancesDir, argInit, "--config", cfgPath, applianceNoDNSName) //nolint:gosec // fixture runs real ze appliance init
	initCmd.Env = buildEnv
	if initOut, initErr := initCmd.CombinedOutput(); initErr != nil {
		return fmt.Errorf("ze appliance init failed: %w\n%s", initErr, strings.TrimSpace(string(initOut)))
	}

	res, err := RunWithResolvDecoy(ctx, ResolvDecoyOptions{
		MountResolvConf: true,
		Env:             buildEnv,
		Dir:             repoRoot,
	}, zeBin, applianceSubcommand, "--dir", appliancesDir, "build", applianceNoDNSName)
	if err != nil {
		return fmt.Errorf("appliance/build-no-dns-warning: build under decoy failed: %w\nstdout:\n%s\nstderr:\n%s",
			err, strings.TrimSpace(res.Stdout), strings.TrimSpace(res.Stderr))
	}

	combined := res.Stdout + "\n" + res.Stderr
	if strings.Contains(combined, applianceWarningResolvingFailed) {
		return fmt.Errorf("appliance/build-no-dns-warning: build output contains forbidden warning %q:\n%s",
			applianceWarningResolvingFailed, strings.TrimSpace(combined))
	}
	if strings.Contains(combined, applianceWarningDNSBroken) {
		return fmt.Errorf("appliance/build-no-dns-warning: build output contains forbidden warning %q:\n%s",
			applianceWarningDNSBroken, strings.TrimSpace(combined))
	}

	var tb textbuf.Buffer
	line := tb.Str("OK: appliance build completed with no DNS warning and decoy silent\n").String()
	_, _ = os.Stdout.WriteString(line) //nolint:errcheck // verdict output
	return nil
}

func writeSkip(reason string) error {
	var tb textbuf.Buffer
	line := tb.Str("SKIP: ").Str(reason).Byte('\n').String()
	_, _ = os.Stdout.WriteString(line) //nolint:errcheck // skip marker for .ci
	_, _ = os.Stderr.WriteString(line) //nolint:errcheck // skip marker for .ci
	return nil
}

func checkToolInSbinOrPath(tool string) error {
	for _, dir := range []string{"/usr/sbin", "/sbin", "/usr/local/sbin"} {
		if _, err := os.Stat(filepath.Join(dir, tool)); err == nil {
			return nil
		}
	}
	if _, err := exec.LookPath(tool); err != nil {
		return fmt.Errorf("missing build tool %s: %w", tool, err)
	}
	return nil
}

func checkGoToolchain() error {
	if goroot := os.Getenv("GOROOT"); goroot != "" {
		if _, err := os.Stat(filepath.Join(goroot, "bin", "go")); err == nil {
			return nil
		}
	}
	if _, err := exec.LookPath("go"); err != nil {
		return fmt.Errorf("go toolchain not available: %w", err)
	}
	return nil
}
