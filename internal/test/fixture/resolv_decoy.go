// Design: docs/architecture/resolve.md -- Ze never reads or uses /etc/resolv.conf
// Related: resolv_decoy_linux.go -- Linux mount-namespace /etc/resolv.conf bind-mount
// Related: resolv_decoy_other.go -- non-Linux stub refusing mount-namespace decoy
// Related: internal/test/userns/userns_linux.go -- unprivileged user+net+mount namespace
//
// resolv_decoy.go implements the reusable /etc/resolv.conf decoy DNS server and
// runner for spec-names-never-through-resolv-conf (R-4). Every test that
// asserts Ze never consults /etc/resolv.conf runs with this decoy: it starts a
// local UDP DNS server answering with a documentation decoy IP, proves the
// recorder is alive with an immediate self-check query before resetting the
// counter, optionally bind-mounts a private /etc/resolv.conf pointing at the
// decoy inside a Linux mount namespace, and fails via AssertDecoySilent if any
// query reaches the decoy while Ze runs.

package fixture

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"sync"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// DefaultResolvDecoyAddr is the loopback endpoint the decoy binds inside a
// private Linux network namespace so standard /etc/resolv.conf (port 53)
// reaches it without colliding with the host.
const DefaultResolvDecoyAddr = "127.0.0.53:53"

// resolvDecoySelfCheckName is the synthetic probe name sent during startup to
// prove the decoy UDP listener and recorder are live (Risk R-4).
const resolvDecoySelfCheckName = "selfcheck.decoy.invalid."

// resolvDecoySelfCheckTimeout bounds the startup self-check DNS exchange.
const resolvDecoySelfCheckTimeout = 2 * time.Second

// DefaultResolvDecoyIP is the RFC 5737 TEST-NET-2 IPv4 address returned by the
// decoy for any A query, so a leaked lookup is unmistakable even by answer.
var DefaultResolvDecoyIP = netip.MustParseAddr("198.51.100.250")

// DefaultResolvDecoyIPv6 is the RFC 3849 IPv6 documentation address returned by
// the decoy for any AAAA query.
var DefaultResolvDecoyIPv6 = netip.MustParseAddr("2001:db8::250")

// ErrResolvDecoyMountUnsupported is returned when MountResolvConf is requested
// on a platform without Linux mount namespaces.
var ErrResolvDecoyMountUnsupported = errors.New("resolv decoy: bind-mounting /etc/resolv.conf requires Linux mount namespaces")

// ErrResolvDecoyReceivedQueries is wrapped by AssertDecoySilent when one or
// more DNS queries reached the decoy server.
var ErrResolvDecoyReceivedQueries = errors.New("resolv decoy received unexpected DNS query")

// ResolvDecoyQuery records one DNS question received by the decoy server.
type ResolvDecoyQuery struct {
	Name   string
	Qtype  uint16
	Remote string
	At     time.Time
}

// ResolvDecoyOptions configures StartResolvDecoy and RunWithResolvDecoy.
type ResolvDecoyOptions struct {
	// ListenAddr is the UDP host:port to bind. Defaults to DefaultResolvDecoyAddr.
	ListenAddr string
	// DecoyIP is the IPv4 answer returned for A queries. Defaults to DefaultResolvDecoyIP.
	DecoyIP netip.Addr
	// DecoyIPv6 is the IPv6 answer returned for AAAA queries. Defaults to DefaultResolvDecoyIPv6.
	DecoyIPv6 netip.Addr
	// MountResolvConf bind-mounts a private /etc/resolv.conf pointing at the
	// decoy's IP inside the current Linux mount namespace. Requires Linux and
	// mount-namespace privilege (for example via EnterResolvDecoyUserns).
	MountResolvConf bool
	// ResolvConfExtra appends optional extra lines (such as a marker comment for
	// AC-19 support-archive tests) to the generated decoy resolv.conf file.
	ResolvConfExtra string
	// Env sets the environment for RunWithResolvDecoy's child process. Empty
	// inherits the caller's environment.
	Env []string
	// Dir sets the working directory for RunWithResolvDecoy's child process.
	Dir string
	// Stdin provides optional stdin for RunWithResolvDecoy's child process.
	Stdin io.Reader
}

// ResolvDecoyResult holds the output and observed decoy traffic of
// RunWithResolvDecoy.
type ResolvDecoyResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
	Queries  []ResolvDecoyQuery
}

// ResolvDecoy is a running UDP decoy DNS server and optional /etc/resolv.conf
// bind-mount. Safe for concurrent use. The caller MUST call Close when done.
type ResolvDecoy struct {
	mu           sync.Mutex
	queries      []ResolvDecoyQuery
	decoyIP      netip.Addr
	decoyIPv6    netip.Addr
	addr         netip.AddrPort
	server       *mdns.Server
	served       chan error
	mountCleanup func() error
	closed       bool
}

// StartResolvDecoy starts a UDP decoy DNS server, runs the mandatory R-4
// self-check proving the recorder is alive, resets the recorded query slice,
// and optionally bind-mounts a private /etc/resolv.conf over the host path on
// Linux. The caller MUST call Close on the returned decoy.
func StartResolvDecoy(opts ResolvDecoyOptions) (*ResolvDecoy, error) {
	listenAddr := opts.ListenAddr
	if listenAddr == "" {
		listenAddr = DefaultResolvDecoyAddr
	}
	decoyIP := opts.DecoyIP
	if !decoyIP.IsValid() {
		decoyIP = DefaultResolvDecoyIP
	}
	decoyIPv6 := opts.DecoyIPv6
	if !decoyIPv6.IsValid() {
		decoyIPv6 = DefaultResolvDecoyIPv6
	}

	lc := &net.ListenConfig{}
	conn, err := lc.ListenPacket(context.Background(), "udp", listenAddr)
	if err != nil {
		return nil, fmt.Errorf("resolv decoy: listen on %s: %w", listenAddr, err)
	}
	bound, err := netip.ParseAddrPort(conn.LocalAddr().String())
	if err != nil {
		_ = conn.Close() //nolint:errcheck // cleanup after parse failure
		return nil, fmt.Errorf("resolv decoy: parse bound addr %q: %w", conn.LocalAddr(), err)
	}

	d := &ResolvDecoy{
		decoyIP:   decoyIP,
		decoyIPv6: decoyIPv6,
		addr:      bound,
		served:    make(chan error, 1),
	}
	listening := make(chan struct{})
	d.server = &mdns.Server{
		PacketConn:        conn,
		Handler:           mdns.HandlerFunc(d.handle),
		NotifyStartedFunc: func() { close(listening) },
	}

	// One long-lived worker for this decoy's lifecycle; Close calls
	// d.server.Shutdown to stop serve and release the socket.
	go d.serve()

	select {
	case <-listening:
	case serveErr := <-d.served:
		if serveErr == nil {
			serveErr = errors.New("stopped before listening")
		}
		return nil, fmt.Errorf("resolv decoy: serve on %s: %w", listenAddr, serveErr)
	}

	if err := d.selfCheck(); err != nil {
		_ = d.Close() //nolint:errcheck // cleanup after failed self-check
		return nil, err
	}

	if opts.MountResolvConf {
		content := buildDecoyResolvConf(bound.Addr(), opts.ResolvConfExtra)
		cleanup, mountErr := mountResolvConf(content)
		if mountErr != nil {
			_ = d.Close() //nolint:errcheck // cleanup after failed mount
			return nil, mountErr
		}
		d.mountCleanup = cleanup
	}

	return d, nil
}

// serve runs the decoy UDP server until Close shuts it down.
func (d *ResolvDecoy) serve() {
	d.served <- d.server.ActivateAndServe()
}

// buildDecoyResolvConf formats the decoy /etc/resolv.conf content pointing at
// server, with optional extra lines appended.
func buildDecoyResolvConf(server netip.Addr, extra string) string {
	var tb textbuf.Buffer
	tb.Str("# ze test decoy resolv.conf\n")
	if extra != "" {
		tb.Str(extra)
		if extra[len(extra)-1] != '\n' {
			tb.Byte('\n')
		}
	}
	tb.Str("nameserver ").Str(server.String()).Byte('\n')
	return tb.String()
}

// selfCheck proves the decoy listener and query recorder are live before any
// system under test runs (spec Risk R-4), then clears the recorded queries.
func (d *ResolvDecoy) selfCheck() error {
	req := new(mdns.Msg)
	req.SetQuestion(resolvDecoySelfCheckName, mdns.TypeA)

	client := &mdns.Client{
		Net:     "udp",
		Timeout: resolvDecoySelfCheckTimeout,
	}
	resp, _, err := client.Exchange(req, d.addr.String())
	if err != nil {
		return fmt.Errorf("resolv decoy self-check: probe query to %s failed: %w", d.addr, err)
	}
	if resp == nil {
		return fmt.Errorf("resolv decoy self-check: nil DNS reply from %s", d.addr)
	}
	if resp.Rcode != mdns.RcodeSuccess {
		return fmt.Errorf("resolv decoy self-check: unexpected rcode %s from %s", mdns.RcodeToString[resp.Rcode], d.addr)
	}
	if !replyContainsAddr(resp, d.decoyIP) {
		return fmt.Errorf("resolv decoy self-check: reply from %s did not carry decoy IP %s", d.addr, d.decoyIP)
	}

	recorded := d.Queries()
	found := false
	for _, q := range recorded {
		if q.Name == resolvDecoySelfCheckName && q.Qtype == mdns.TypeA {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("resolv decoy self-check: probe query for %s was answered but not recorded (recorder broken)", resolvDecoySelfCheckName)
	}

	d.Reset()
	if after := d.Queries(); len(after) != 0 {
		return fmt.Errorf("resolv decoy self-check: Reset left %d recorded queries", len(after))
	}
	return nil
}

func replyContainsAddr(resp *mdns.Msg, want netip.Addr) bool {
	for _, rr := range resp.Answer {
		a, ok := rr.(*mdns.A)
		if !ok {
			continue
		}
		got, ok := netip.AddrFromSlice(a.A)
		if ok && got.Unmap() == want.Unmap() {
			return true
		}
	}
	return false
}

func (d *ResolvDecoy) handle(w mdns.ResponseWriter, req *mdns.Msg) {
	now := time.Now()
	remote := ""
	if w.RemoteAddr() != nil {
		remote = w.RemoteAddr().String()
	}

	d.mu.Lock()
	for _, q := range req.Question {
		d.queries = append(d.queries, ResolvDecoyQuery{
			Name:   q.Name,
			Qtype:  q.Qtype,
			Remote: remote,
			At:     now,
		})
	}
	d.mu.Unlock()

	reply := new(mdns.Msg)
	reply.SetReply(req)
	reply.Authoritative = true
	for _, q := range req.Question {
		switch q.Qtype {
		case mdns.TypeA:
			if d.decoyIP.Is4() {
				ip4 := d.decoyIP.As4()
				reply.Answer = append(reply.Answer, &mdns.A{
					Hdr: mdns.RR_Header{
						Name:   q.Name,
						Rrtype: mdns.TypeA,
						Class:  mdns.ClassINET,
						Ttl:    0,
					},
					A: net.IP(ip4[:]),
				})
			}
		case mdns.TypeAAAA:
			if d.decoyIPv6.Is6() {
				ip6 := d.decoyIPv6.As16()
				reply.Answer = append(reply.Answer, &mdns.AAAA{
					Hdr: mdns.RR_Header{
						Name:   q.Name,
						Rrtype: mdns.TypeAAAA,
						Class:  mdns.ClassINET,
						Ttl:    0,
					},
					AAAA: net.IP(ip6[:]),
				})
			}
		}
	}
	_ = w.WriteMsg(reply) //nolint:errcheck // best-effort UDP test decoy reply
}

// Addr returns the bound UDP address of the decoy server.
func (d *ResolvDecoy) Addr() netip.AddrPort {
	return d.addr
}

// Queries returns a snapshot copy of every DNS query recorded since Start or
// the last Reset.
func (d *ResolvDecoy) Queries() []ResolvDecoyQuery {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]ResolvDecoyQuery, len(d.queries))
	copy(out, d.queries)
	return out
}

// Reset clears the recorded query log.
func (d *ResolvDecoy) Reset() {
	d.mu.Lock()
	d.queries = nil
	d.mu.Unlock()
}

// AssertDecoySilent returns nil when zero DNS queries reached the decoy server.
// Otherwise it returns an error wrapping ErrResolvDecoyReceivedQueries that
// lists every recorded query name, type, and source address.
func (d *ResolvDecoy) AssertDecoySilent() error {
	queries := d.Queries()
	if len(queries) == 0 {
		return nil
	}
	var tb textbuf.Buffer
	tb.Int(int64(len(queries))).Str(" query(s) reached ").Str(d.addr.String()).Str(": ")
	for i, q := range queries {
		if i > 0 {
			tb.Str(", ")
		}
		qtype := mdns.TypeToString[q.Qtype]
		tb.Str(q.Name).Byte(' ')
		if qtype == "" {
			tb.Str("TYPE").Uint(uint64(q.Qtype))
		} else {
			tb.Str(qtype)
		}
		if q.Remote != "" {
			tb.Str(" from ").Str(q.Remote)
		}
	}
	return fmt.Errorf("%w: %s", ErrResolvDecoyReceivedQueries, tb.String())
}

// Close unmounts /etc/resolv.conf (when mounted) and shuts down the decoy UDP
// server. Safe to call more than once.
func (d *ResolvDecoy) Close() error {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil
	}
	d.closed = true
	cleanup := d.mountCleanup
	d.mountCleanup = nil
	d.mu.Unlock()

	var errs []error
	if cleanup != nil {
		if err := cleanup(); err != nil {
			errs = append(errs, err)
		}
	}
	if d.server != nil {
		if err := d.server.Shutdown(); err != nil {
			errs = append(errs, fmt.Errorf("resolv decoy: shutdown: %w", err))
		}
	}
	return errors.Join(errs...)
}

// RunWithResolvDecoy starts a decoy DNS server (with R-4 self-check and
// optional Linux /etc/resolv.conf bind-mount), runs binary with args, and
// asserts that the decoy remained silent throughout the command's execution.
//
// If the decoy receives any query, the returned error wraps
// ErrResolvDecoyReceivedQueries. If the child exits non-zero, ResolvDecoyResult
// carries ExitCode, Stdout, Stderr, and Queries alongside the error.
func RunWithResolvDecoy(ctx context.Context, opts ResolvDecoyOptions, binary string, args ...string) (ResolvDecoyResult, error) {
	decoy, err := StartResolvDecoy(opts)
	if err != nil {
		return ResolvDecoyResult{}, err
	}
	defer func() {
		_ = decoy.Close() //nolint:errcheck // explicit Close error checked below
	}()

	cmd := exec.CommandContext(ctx, binary, args...) //nolint:gosec // test fixture runner invokes test-controlled binary
	if len(opts.Env) > 0 {
		cmd.Env = opts.Env
	}
	if opts.Dir != "" {
		cmd.Dir = opts.Dir
	}
	if opts.Stdin != nil {
		cmd.Stdin = opts.Stdin
	}

	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	runErr := cmd.Run()
	exitCode := 0
	if runErr != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](runErr); ok {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}

	queries := decoy.Queries()
	silenceErr := decoy.AssertDecoySilent()
	closeErr := decoy.Close()

	result := ResolvDecoyResult{
		Stdout:   stdoutBuf.String(),
		Stderr:   stderrBuf.String(),
		ExitCode: exitCode,
		Queries:  queries,
	}

	if silenceErr != nil {
		return result, errors.Join(silenceErr, runErr, closeErr)
	}
	if runErr != nil {
		return result, errors.Join(runErr, closeErr)
	}
	return result, closeErr
}

// resolvDecoyFixtureName is the registered `le test fixture` command name.
const resolvDecoyFixtureName = "dns/resolv-decoy"

// resolvDecoyDriver is the `le test fixture dns/resolv-decoy` entry point.
func resolvDecoyDriver(ctx context.Context, args []string) error {
	return runResolvDecoyDriver(ctx, args, os.Stdout, os.Stderr)
}

func runResolvDecoyDriver(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet(resolvDecoyFixtureName, flag.ContinueOnError)
	flags.SetOutput(stderr)
	mount := flags.Bool("mount", false, "bind-mount /etc/resolv.conf inside a private Linux mount namespace")
	resolvExtra := flags.String("resolv-extra", "", "extra line(s) appended to the decoy /etc/resolv.conf")
	expectExit := flags.Int("expect-exit", 0, "expected exit code of the wrapped command")
	listenAddr := flags.String("listen", "", "UDP listen address for the decoy (defaults to 127.0.0.53:53 with --mount, 127.0.0.1:0 otherwise)")
	if err := flags.Parse(args); err != nil {
		return err
	}

	cmdArgs := flags.Args()
	if len(cmdArgs) == 0 {
		return errors.New("usage: dns/resolv-decoy [--mount] [--resolv-extra <text>] [--expect-exit <N>] [--listen <addr>] -- <cmd> [args...]")
	}

	if *mount {
		handled, err := enterResolvDecoyMountNS(ctx, stdout, stderr)
		if handled {
			return err
		}
	}

	addr := *listenAddr
	if addr == "" {
		if *mount {
			addr = DefaultResolvDecoyAddr
		} else {
			addr = "127.0.0.1:0"
		}
	}

	decoy, err := StartResolvDecoy(ResolvDecoyOptions{
		ListenAddr:      addr,
		MountResolvConf: *mount,
		ResolvConfExtra: *resolvExtra,
	})
	if err != nil {
		return err
	}
	defer func() {
		_ = decoy.Close() //nolint:errcheck // explicit Close error checked below
	}()

	cmd := exec.CommandContext(ctx, cmdArgs[0], cmdArgs[1:]...) //nolint:gosec // test fixture driver runs caller-supplied command
	cmd.Stdin = os.Stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	runErr := cmd.Run()
	exitCode := 0
	if runErr != nil {
		exitErr, ok := errors.AsType[*exec.ExitError](runErr)
		if !ok {
			_ = decoy.Close() //nolint:errcheck // primary exec error returned below
			return fmt.Errorf("dns/resolv-decoy: run %s: %w", cmdArgs[0], runErr)
		}
		exitCode = exitErr.ExitCode()
	}

	silenceErr := decoy.AssertDecoySilent()
	closeErr := decoy.Close()
	if silenceErr != nil {
		return errors.Join(silenceErr, closeErr)
	}
	if exitCode != *expectExit {
		var tb textbuf.Buffer
		exitMismatch := errors.New(tb.Str("dns/resolv-decoy: command ").Str(cmdArgs[0]).
			Str(" exited with ").Int(int64(exitCode)).
			Str(", want ").Int(int64(*expectExit)).String())
		return errors.Join(exitMismatch, closeErr)
	}
	return closeErr
}
