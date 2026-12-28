// Design: docs/architecture/testing/ci-format.md — test BGP peer
// Detail: message.go — BGP message types, wire helpers, and Message struct
// Detail: checker.go — message validation against expected patterns
// Detail: expect.go — .ci file loading and option parsing
// RFC: standards/rfc/short/rfc4724.md — the Graceful Restart capability a .ci declares here
// RFC: standards/rfc/short/rfc9494.md — the Long-Lived Graceful Restart stale time
// RFC: standards/rfc/short/draft-abraitis-idr-addpath-paths-limit.md — the PATHS-LIMIT entry
//
// Package testpeer provides a BGP test peer for functional testing.
//
// It can operate in several modes:
//   - Sink: Accept any BGP messages, reply with keepalive
//   - Echo: Accept any BGP messages, echo them back
//   - Check: Validate received messages against expected patterns
package peer

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/decode"
)

var errContextCanceled = errors.New("context canceled")

// ErrOpenMismatch is returned when the received OPEN message doesn't match expectations.
var ErrOpenMismatch = errors.New("OPEN mismatch")

// ErrExpectationsUnmet is the verdict of a check-mode peer that stopped before
// every expectation it holds was met. Run wraps it with the first unmet one.
var ErrExpectationsUnmet = errors.New("stopped with expectations unmet")

// ErrConnectionClosed is returned when the connection closes before all expected messages are received.
var ErrConnectionClosed = errors.New("connection closed before completion")

// Mode specifies testpeer operation mode.
type Mode int

const (
	ModeCheck  Mode = iota // Validate received messages against expectations (default)
	ModeSink               // Accept any BGP messages, reply with keepalive
	ModeEcho               // Accept any BGP messages, echo them back
	ModeInject             // Stream a pre-built bulk UPDATE image after OPEN (stress tests)
)

// Mode name constants.
const (
	modeNameCheck  = "check"
	modeNameSink   = "sink"
	modeNameEcho   = "echo"
	modeNameInject = "inject"
)

// String returns the mode name.
func (m Mode) String() string {
	switch m {
	case ModeCheck:
		return modeNameCheck
	case ModeSink:
		return modeNameSink
	case ModeEcho:
		return modeNameEcho
	case ModeInject:
		return modeNameInject
	default:
		panic("BUG: unknown peer mode")
	}
}

// ParseMode parses a mode string (case-insensitive).
// Returns the mode and true if valid, or ModeCheck and false if invalid.
func ParseMode(s string) (Mode, bool) {
	switch strings.ToLower(s) {
	case modeNameCheck:
		return ModeCheck, true
	case modeNameSink:
		return ModeSink, true
	case modeNameEcho:
		return ModeEcho, true
	case modeNameInject:
		return ModeInject, true
	default:
		return ModeCheck, false
	}
}

// CapabilityOverride specifies a capability to add or remove from the mirrored OPEN.
// Used to test require/refuse enforcement by controlling which capabilities ze-peer advertises.
type CapabilityOverride struct {
	Code  uint8  // Capability code (e.g., 65 for ASN4)
	Value []byte // Capability value bytes (only for Add)
	Add   bool   // true=add capability, false=drop capability
}

// OpenASBinding declares the AS ze-peer's OPEN carries, for one option=asn line.
//
// Addr is the ze endpoint the declaration applies to (option=asn:peer=<ip>).
// The zero Addr is the unkeyed declaration and applies to every connection no
// keyed one matched. A keyed declaration exists because one ze-peer process can
// serve several of ze's peers at once (option=conn_map), and each of them is
// configured for its own peer AS.
type OpenASBinding struct {
	Addr netip.Addr
	AS   uint32
}

// GracefulRestartDecl is what a `.ci` states about ze-peer's OWN Graceful
// Restart capability (option=open:value=graceful-restart:...).
//
// RFC 4724 Section 3 makes every one of these fields a statement by the SENDER:
// the Restart Time it asks a receiver to wait, the families whose forwarding
// state it preserves, and the F bit that says it preserved them. A mirror puts
// ze's answers to those three questions in ze-peer's name.
type GracefulRestartDecl struct {
	// Families is the <AFI, SAFI, Flags> list. Empty means the .ci stated none,
	// and ze-peer then states the families its own OPEN advertises.
	Families []family.Family
	// RestartTime is the Restart Time in seconds, 0..4095 (12 bits).
	RestartTime uint16
	// ForwardState is the F bit, set for every family in the list.
	ForwardState bool
}

// LLGRDecl is what a `.ci` states about ze-peer's OWN Long-Lived Graceful
// Restart capability (option=open:value=llgr:...).
//
// RFC 9494 Section 3 gives code 71 one 7-octet tuple per family, carrying the
// AFI, the SAFI, a flags octet and a 24-bit Long-Lived Stale Time. The stale
// time and the F bit are both the sender's declarations.
type LLGRDecl struct {
	// Families is the tuple list. Empty means the .ci stated none, and ze-peer
	// then states the families its own OPEN advertises.
	Families []family.Family
	// StaleTime is the Long-Lived Stale Time in seconds, 0..16777215 (24 bits).
	StaleTime uint32
	// ForwardState is the F bit, set for every family in the list.
	ForwardState bool
}

// PathsLimitDecl is one entry of ze-peer's OWN PATHS-LIMIT capability
// (option=open:value=paths-limit:family=<f>:limit=<N>).
//
// draft-abraitis-idr-addpath-paths-limit Section 3 makes the limit the number of
// paths the SENDER accepts for each prefix of that family, so a mirrored one
// makes ze police its own sending by its own number.
type PathsLimitDecl struct {
	Family family.Family
	Limit  uint16
}

// Config holds test peer configuration.
type Config struct {
	// Port to listen on (default 179)
	Port int
	// OpenAS declares the AS ze-peer puts in BOTH carriers RFC 6793 defines: the
	// My Autonomous System field, narrowed to AS_TRANS above 65535, and the
	// Capability Value of capability 65 (option=asn:value=N). An empty list means
	// the .ci declared none, and ze-peer then mirrors ze's own AS.
	OpenAS []OpenASBinding
	// BindAddr overrides the listen address (default "127.0.0.1", or "::1" if IPv6).
	// Useful for multi-peer tests where each peer listens on a different loopback address.
	BindAddr string
	// TCPConnections is the number of TCP connections to accept for multi-connection tests.
	// Used with option:tcp_connections:N in .ci files. Default 1.
	TCPConnections int
	// Mode: operation mode (check, sink, echo). Default ModeCheck.
	Mode Mode
	// Linger: a check peer that never closes a connection itself
	// (option=linger:value=true). Without it a check peer closes the moment a
	// connection's own script completes, and ze correctly treats that as
	// session-down and withdraws the peer's routes -- racing any forwarding
	// still in flight toward other peers.
	//
	// After ALL expectations complete it announces success and keeps the
	// session open, reading and answering KEEPALIVEs, until the test tears the
	// peer down (completed, reject.go).
	//
	// Between connections, where one connection's expectations are met and a
	// later connection is still owed, it holds that connection open until the
	// REMOTE closes it (endSequence, reject.go). A test asserting that the
	// daemon stopped and restarted a session needs that: a peer that closes
	// first makes the daemon's close unobservable, because ze dials again on
	// its retry timer whoever closed.
	Linger bool

	// Repeats: a check peer accepts an UPDATE identical to the last one it
	// matched for the same route (option=repeats:value=true).
	Repeats bool
	// RemoteClose requires EOF or reset after the last expectation, before success.
	// It never announces success merely because teardown canceled the peer.
	RemoteClose bool
	// Silent stops the AUTOMATIC KEEPALIVE reply a check peer otherwise writes
	// for every message it receives (replyKeepalive, called from the check-mode
	// arm of runMessageLoop). The peer holds the TCP connection open and keeps
	// reading and matching expectations (option=silent:value=true).
	//
	// Needed because ze sends its own KEEPALIVEs every hold/3 seconds and each
	// automatic reply resets ze's receive hold timer, so a "the peer went
	// quiet" scenario is otherwise unexpressible and ze's dead-peer detection
	// can never be reached from a .ci. Going quiet WITHOUT closing the socket
	// is the whole distinction the receive hold timer exists to detect: a FIN
	// is a different event (handleConnectionClose) on a different code path.
	//
	// It is not a global mute, and the name should not be read as one. The OPEN
	// handshake still writes, so do action=send and action=notification, and so
	// does the post-completion KEEPALIVE loop of option=linger -- silent with
	// linger is not silent. Sink and echo are separate modes and ignore it.
	Silent bool
	// StopReading makes a check peer stop READING one connection once the
	// daemon's first UPDATE has arrived on it (option=stop-reading:value=true).
	// It is the mirror of Silent: the peer keeps the connection open and keeps
	// writing KEEPALIVEs, so the daemon's receive hold timer never fires, while
	// everything the daemon writes piles up unread until its writes block
	// (stop_reading.go). Nil when the option is not declared.
	StopReading *StopReadingDecl
	// EstablishedFile names a file ze-peer creates, empty, when the daemon's
	// first UPDATE arrives (option=established-file:path=<name>). A relative
	// name resolves against ze-peer's working directory, which the functional
	// runner sets to the test's own work directory, so a compiled fixture finds
	// it under the same name.
	//
	// It exists so a fixture can act on "the session is Established" as a state
	// rather than guess it with a fixed delay. The first UPDATE, not ze's
	// KEEPALIVE, is the event. RFC 4271 Section 9: "An UPDATE message may be
	// received only in the Established state." A conforming daemon therefore
	// sends one only once it is Established itself, so the UPDATE proves the
	// DAEMON reached that state. ze's KEEPALIVE proves only that it left
	// OpenSent, and the daemon can still be reading ze-peer's KEEPALIVE when
	// it arrives. The daemon logs
	// "session established" before it sends its initial routes
	// (peer_run.go), so the file also implies that line was written.
	//
	// Each session writes one marker, on its first UPDATE: the first session
	// writes <name>, the Nth writes <name>-N, so a fixture can wait for the
	// session a reload restarted (await-file established-2) as it waits for
	// the first. A session that never receives an UPDATE writes none, and the
	// fixture waiting on it then fails with its own message.
	EstablishedFile string
	// AwaitFile names a file ze-peer waits for before it sends anything after
	// the OPEN handshake (option=await-file:path=<name>). It resolves like
	// EstablishedFile, so one peer block can hold its first UPDATE until another
	// peer block's established-file says the daemon has that session
	// Established.
	//
	// It exists for a relay test whose sender must not race the receiver's
	// session: ze forwards nothing to a peer it does not yet hold Established,
	// and a route that arrives first reaches the receiver later through a
	// peer-up replay instead of the forward path the test asserts. The wait is
	// bounded by AwaitFileBound and fails with a message naming the file.
	// While it waits, ze-peer answers the daemon's KEEPALIVEs (awaitFile).
	AwaitFile string
	// AwaitFileBound is the bound of the AwaitFile wait
	// (option=await-file:timeout=<duration>). Zero means the option declared
	// none, and awaitFileMax applies.
	AwaitFileBound time.Duration
	// IPv6: bind to IPv6 instead of IPv4
	IPv6 bool
	// Decode: decode messages to human-readable format in output
	Decode bool
	// SendUnknownCapability: add unknown capability 66 to OPEN message
	SendUnknownCapability bool
	// SendDefaultRoute: send a default route (0.0.0.0/0) UPDATE after OPEN
	SendDefaultRoute bool
	// SendRoutes: custom routes to send after OPEN (option=update:value=send-route:...)
	SendRoutes []RouteToSend
	// WithdrawRoutes: explicit route withdrawals to send after OPEN
	// (option=update:value=withdraw-route:prefix=<cidr>[:after-file=<path>]).
	WithdrawRoutes []WithdrawRoute
	// SendBulk: generated prefix runs to send after OPEN
	// (option=update:value=send-bulk:...). Each spec is expanded by buildUpdates
	// into whole BGP messages, so one entry with a large MaxMsgLen produces a
	// single oversize UPDATE rather than many standard ones. This is how a `.ci`
	// expresses an UPDATE too large to write as a hex literal: a max-size RFC
	// 8654 message is 131070 hex characters, which no reviewer can check and
	// which exceeds the 64 KiB line limit of the `.ci` and peer-block scanners.
	SendBulk []InjectSpec
	// InspectOpenMessage: validate received OPEN message against expectations
	InspectOpenMessage bool
	// SendUnknownMessage: send an unknown message type (255) after OPEN
	SendUnknownMessage bool
	// CapabilityOverrides: capabilities to add/remove from mirrored OPEN response
	CapabilityOverrides []CapabilityOverride
	// RouterID overrides the BGP Identifier of the mirrored OPEN response
	// (option=open:value=router-id:id=<a.b.c.d>). Nil keeps the default, which is ze's own
	// identifier with the last octet incremented. Set it to drive an RFC-invalid identifier:
	// 0.0.0.0 (RFC 6286 Section 2.2 zero), or ze's own router-id over an iBGP session.
	RouterID *uint32
	// HoldTime is the Hold Time ze-peer's OPEN states
	// (option=open:value=hold-time:seconds=N). Nil means the .ci stated none, and
	// ze-peer states peerHoldTime.
	//
	// RFC 4271 Section 4.2 makes the negotiated hold time the smaller of the two
	// advertised values, so this is the only way a .ci can make ze hold on the
	// PEER's number rather than on its own.
	HoldTime *uint16
	// GracefulRestart is ze-peer's own code-64 value
	// (option=open:value=graceful-restart:...). Nil means the .ci stated none,
	// and ze-peer states peerRestartTime over its own advertised families.
	GracefulRestart *GracefulRestartDecl
	// LLGR is ze-peer's own code-71 value (option=open:value=llgr:...). Nil means
	// the .ci stated none, and ze-peer states peerStaleTime over its own
	// advertised families.
	LLGR *LLGRDecl
	// PathsLimit is ze-peer's own code-76 entries
	// (option=open:value=paths-limit:family=<f>:limit=N). An empty list means the
	// .ci stated none, and ze-peer states peerPathsLimit for each of its own
	// advertised families.
	PathsLimit []PathsLimitDecl
	// ConnMap determines how accepted connections map to conn= numbers in .ci files.
	// "router-id": sort each accepted batch by OPEN router-id.
	// "remote-ip": sort each accepted batch by TCP source address.
	// Empty: sequential accept order (default, existing behavior).
	ConnMap string
	// AwaitEOR makes a conn_map batch wait for ze's End-of-RIB on EVERY
	// connection before handing the batch to the per-connection scripts.
	//
	// The plain batch waits only for ze's KEEPALIVE, which proves ze left
	// OpenSent -- not that the route server has registered the peer as a
	// forward target. bgp-rs registers at the state=up event and captures its
	// peer-up cut there, and ze emits the EoR only after that peer's initial
	// sync, so the EoR is the first frame that proves the peer IS a live
	// target. A test whose assertions depend on one connection being a
	// forward target before another sends needs this; without it the source's
	// UPDATE lands on the replay side of the cut and the receiver sees an
	// announce where a withdrawal was expected.
	//
	// Opt-in, NOT the default: six of the nine conn_map tests declare the EoR
	// as an expectation, and Checker.consumeMatches runs before the
	// silent-accept arm, so consuming it here would rob them of a frame they
	// assert. Only a test with no EoR expectation may set this.
	AwaitEOR bool
	// Expect: list of expected messages from .ci file
	Expect []string
	// Inject: bulk UPDATE stream descriptor for ModeInject (stress tests).
	// Must be non-nil when Mode == ModeInject. See inject.go.
	Inject *InjectSpec
	// Dial, if set, makes the peer act as the active BGP role: it dials the
	// given "host:port" instead of listening. Currently only supported with
	// Mode == ModeInject; handshake is driven by inject.go.
	Dial string
	// TTL, when non-zero, is the outgoing IPv4 TTL / IPv6 hop limit set on the
	// listen socket, so every packet this peer emits -- including the kernel's
	// SYN-ACK, which is sent before the application ever sees the connection --
	// carries it. 255 makes this peer a conforming RFC 5082 GTSM speaker.
	//
	// Needed because GTSM is real only on Linux: ze sets IP_MINTTL on its side
	// (internal/core/network/ttl_linux.go setIPMinTTL) and the kernel then drops
	// anything arriving below that, while the non-Linux stub returns
	// "unsupported" and the option is silently absent
	// (internal/core/network/ttl_other.go). A test peer left at the default TTL
	// therefore handshakes fine on macOS and is dropped on Linux, which is
	// exactly how test/plugin/bgp-gtsm.ci passed for the maintainer and hung to
	// its timeout on every CI run.
	TTL uint8
	// Output: writer for logging (defaults to os.Stdout)
	Output io.Writer
}

// Result holds the test result.
type Result struct {
	Success bool
	Error   error
}

// Peer is a BGP test peer.
type Peer struct {
	config    *Config
	checker   *Checker
	output    io.Writer
	mu        sync.Mutex    // protects output writes from concurrent connection handlers
	ready     chan struct{} // closed when listener is bound and accepting
	readyOnce sync.Once     // ensures ready is closed exactly once
	// signalFired records that a sighup or sigterm action ran, so the daemon is
	// expected to tear the current sessions down. runConnMap consumes it to
	// decide whether the batch must wait for those teardowns before it accepts
	// the next batch (see waitBatchClosed in peer_connmap.go).
	signalFired atomic.Bool
	// sessions counts the sessions that wrote an established-file marker, so
	// each session's first UPDATE names its own file (markEstablished).
	sessions atomic.Int32
	// remoteClosed is set only by an observed EOF/reset in waitRemoteClose.
	// The final Run verdict checks it even when another completion path returns.
	remoteClosed atomic.Bool
	// connections counts the connections handleConnection has served, so the
	// one in hand is numbered from 1 in the order the peer met them
	// (option=stop-reading names its connection by that number). A check peer
	// serves one connection at a time, so the count is the connection in hand.
	connections atomic.Int32
}

// New creates a new test peer.
// Returns error if expect rules are invalid.
func New(config *Config) (*Peer, error) {
	if config.RemoteClose {
		if config.Mode != ModeCheck {
			return nil, errors.New("remote_close requires check mode")
		}
		if config.Linger {
			return nil, errors.New("remote_close cannot be combined with linger")
		}
		if config.ConnMap != "" {
			return nil, errors.New("remote_close cannot be combined with conn_map")
		}
	}
	if config.StopReading != nil {
		if err := config.StopReading.validate(config); err != nil {
			return nil, err
		}
	}
	output := config.Output
	if output == nil {
		output = os.Stdout
	}
	if config.Repeats && config.ConnMap != "" {
		return nil, errors.New("option=repeats cannot be combined with conn_map: the peer holds routes for one connection at a time")
	}
	checker, err := newChecker(config.Expect)
	if err != nil {
		return nil, fmt.Errorf("invalid expect rules: %w", err)
	}
	checker.repeats = config.Repeats
	// The second half of the pair check LoadExpectFile already ran. The two
	// halves of a contradiction can arrive one from a command-line flag and one
	// from the file, and only this point sees both.
	if err := config.validateOpenDeclarations(); err != nil {
		return nil, err
	}
	// A rejection is keyed by connection number, and only check mode reads one
	// connection at a time (processConnBatch, peer_connmap.go). Sink and echo
	// run every accepted connection concurrently against one Checker, so the
	// connection a frame arrived on is not the connection the checker is
	// matching: reject=bgp:conn=2 could never fire and conn=1 would fire on any
	// connection's frames. Refused here rather than enforced on the wrong
	// connection, because a rejection that fires on the wrong session is worse
	// than one that does not exist.
	if config.Mode != ModeCheck && checker.hasRejections() {
		return nil, fmt.Errorf("reject=bgp is enforced only in check mode, not %q: "+
			"a non-check peer reads its connections concurrently, so the rejection could "+
			"not be attributed to the connection its conn= names", config.Mode)
	}
	return &Peer{
		config:  config,
		checker: checker,
		output:  output,
		ready:   make(chan struct{}),
	}, nil
}

// Ready returns a channel that is closed when the listener is bound and accepting.
func (p *Peer) Ready() <-chan struct{} {
	return p.ready
}

// dialTarget dials Config.Dial, retrying until the target binds or the budget
// runs out. A dialing peer has no bind barrier of its own and the runner gives it
// none (runner_exec.go), so the daemon it dials is usually still starting: a
// single attempt would race the listener rather than test anything.
func (p *Peer) dialTarget(ctx context.Context) (net.Conn, error) {
	p.printf("dialing %s...\n", p.config.Dial)
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	if p.config.BindAddr != "" {
		if ip := net.ParseIP(p.config.BindAddr); ip != nil {
			dialer.LocalAddr = &net.TCPAddr{IP: ip}
		}
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		conn, err := dialer.DialContext(ctx, "tcp", p.config.Dial)
		if err == nil {
			return conn, nil
		}
		if ctx.Err() != nil {
			return nil, fmt.Errorf("dial canceled: %w", ctx.Err())
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("dial %s: %w", p.config.Dial, err)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// runDialCheck is the scripted peer in the ACTIVE role: it dials the daemon and
// then runs the same expect/action script a listening peer runs.
//
// It exists for the one topology a listening peer cannot express: ze accepting a
// connection it never dials, which is what a dynamic peer group is
// (reactor_dynamic.go). handleConnection reads the remote's OPEN first, and that
// is role-agnostic here -- a BGP speaker that accepts a connection sends its OPEN
// on TcpConnectionConfirmed (RFC 4271 Section 8.2.2), so the daemon speaks first
// either way.
func (p *Peer) runDialCheck(ctx context.Context) Result {
	conn, err := p.dialTarget(ctx)
	if err != nil {
		return Result{Success: false, Error: err}
	}
	defer func() { _ = conn.Close() }()

	if tcpConn, ok := conn.(*net.TCPConn); ok {
		_ = tcpConn.SetNoDelay(true)
	}
	// There is no listener to bind, so nothing can wait for one.
	p.readyOnce.Do(func() { close(p.ready) })

	return p.handleConnection(ctx, conn)
}

// Run starts the test peer and blocks until completion or context cancellation.
//
// A check-mode Result reports Success only when every expectation the peer holds
// was met. The paths that end the peer are many (a canceled Accept, a dialing
// peer's one connection, a conn_map batch torn down mid-handshake), and several
// answer Success because nothing failed on the wire. That is not the same fact:
// a peer stopped while it waited for connection 2 read nothing wrong and proved
// nothing about connection 2. So the verdict is decided here, once, against the
// checker, and a peer stopped short fails with ErrExpectationsUnmet naming the
// first expectation still owed. The runner reads the "successful" line the
// caller prints for a Success, so this guard is what keeps that line honest.
func (p *Peer) Run(ctx context.Context) Result {
	p.remoteClosed.Store(false)
	result := p.run(ctx)
	if p.config.RemoteClose {
		if result.Success {
			if !p.remoteClosed.Load() {
				return Result{Error: errors.New("remote_close: no remote transport end was observed")}
			}
		}
	}
	if p.config.Mode != ModeCheck {
		return result // sink, echo and inject hold no expectations to meet
	}
	if p.checker.Completed() {
		return result
	}
	if result.Success || result.Error == nil || errors.Is(result.Error, errContextCanceled) {
		return Result{Success: false, Error: fmt.Errorf("%w: %s", ErrExpectationsUnmet, p.checker.unmet())}
	}
	return result // a named failure (mismatch, OPEN, rejection) already says what broke
}

// run is Run without the check-mode verdict; see Run.
func (p *Peer) run(ctx context.Context) Result {
	if p.config.Dial != "" {
		if p.config.Mode == ModeInject {
			return p.runActive(ctx)
		}
		return p.runDialCheck(ctx)
	}
	switch p.config.ConnMap {
	case "":
	case connMapRouterID, connMapRemoteIP:
		return p.runConnMap(ctx)
	default:
		return Result{Success: false, Error: fmt.Errorf("unknown conn_map %q", p.config.ConnMap)}
	}
	host := p.config.BindAddr
	if host == "" {
		host = "127.0.0.1"
		if p.config.IPv6 {
			host = "::1"
		}
	}
	addr := net.JoinHostPort(host, strconv.Itoa(p.config.Port))

	ln, err := p.listen(ctx, addr)
	if err != nil {
		return Result{Success: false, Error: fmt.Errorf("listen: %w", err)}
	}
	defer func() { _ = ln.Close() }()

	p.printf("listening on %s\n", addr)
	p.readyOnce.Do(func() { close(p.ready) }) // signal that listener is bound

	resultCh := make(chan Result, 1)

	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()

	// Track connection count for multi-connection tests
	connCount := 0
	maxConns := p.config.TCPConnections
	if maxConns <= 0 {
		maxConns = 1
	}

	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-ctx.Done():
				// The normal exit of sink and echo. For a check peer, Run
				// turns it into ErrExpectationsUnmet unless the checker finished.
				return Result{Success: true}
			default:
				if !errors.Is(err, net.ErrClosed) {
					p.printf("accept error: %v\n", err)
				}
				continue
			}
		}

		connCount++

		// Disable Nagle's algorithm to reduce message batching delays
		if tcpConn, ok := conn.(*net.TCPConn); ok {
			_ = tcpConn.SetNoDelay(true)
		}

		go func(c net.Conn) {
			defer func() { _ = c.Close() }()
			result := p.handleConnection(ctx, c)
			select {
			case resultCh <- result:
			default:
			}
		}(conn)

		// In sink/echo mode, don't wait for completion
		if p.config.Mode != ModeCheck {
			continue
		}

		// Wait for connection to complete
		select {
		case result := <-resultCh:
			if !result.Success {
				return result
			}
			// Check if all expectations are met
			if p.checker.Completed() {
				return Result{Success: true}
			}
			// More connections expected - continue accepting
			p.printf("\nwaiting for next connection (%d/%d)...\n", connCount, maxConns)
			continue
		case <-ctx.Done():
			// A lingering peer holds its session open past completion, so
			// teardown-by-cancel is its NORMAL success exit.
			if p.config.Linger && p.checker.Completed() {
				return Result{Success: true}
			}
			return Result{Success: false, Error: errContextCanceled}
		}
	}
}

// pauseForSignal gives the daemon time to act on a signal the peer just sent.
//
// Sequential mode has no observable signal that the daemon acted, so it still
// waits a fixed 500ms -- the connection it goes on to read is the same one the
// daemon may be about to close, and there is nothing else to key on.
//
// conn_map mode does have one and must not use a duration: runConnMap waits for
// the daemon to close EVERY connection in the batch before accepting the next
// batch (waitBatchClosed, peer_connmap.go). That is the condition this pause was
// standing in for, so a batch peer returns immediately and the amount of time
// the daemon takes to apply the reload stops mattering.
func (p *Peer) pauseForSignal() {
	if p.config.ConnMap != "" {
		return
	}
	time.Sleep(500 * time.Millisecond)
}

// replyKeepalive answers a received message with a KEEPALIVE, which is what
// keeps a check peer's session alive for the length of its script.
//
// A silent peer (option=silent) answers nothing, so ze's receive hold timer is
// never reset and its dead-peer detection is reachable from a .ci.
//
// A write error is reported and not returned: the remote closing mid-exchange
// is a normal outcome here, and the caller detects it on its next read, where
// the EOF/reset arm already decides whether the exchange had completed.
func (p *Peer) replyKeepalive(conn net.Conn) {
	if p.config.Silent {
		return
	}
	if _, err := conn.Write(KeepaliveMsg()); err != nil {
		p.printf("keepalive reply failed: %v\n", err)
	}
}

// markEstablished creates this session's Config.EstablishedFile marker, on the
// session's first UPDATE: <name> for the first session, <name>-N for the Nth.
// The caller calls it once per session. It does nothing when no file was
// declared. A failed write is returned rather than logged: the fixture waiting
// on the file would otherwise time out with no word of the cause.
func (p *Peer) markEstablished() error {
	if p.config.EstablishedFile == "" {
		return nil
	}
	marker := p.config.EstablishedFile
	if session := p.sessions.Add(1); session > 1 {
		marker += "-" + strconv.Itoa(int(session))
	}
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		return fmt.Errorf("write established-file %q: %w", marker, err)
	}
	p.printf("\nsession established, wrote %s\n", marker)
	return nil
}

func (p *Peer) printf(format string, args ...any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, err := fmt.Fprintf(p.output, format, args...); err != nil { //nolint:errcheck // output
		return // best-effort test output
	}
}

// doOpenHandshake reads the peer's OPEN, sends our mirrored OPEN + KEEPALIVE,
// and returns the peer's router-id extracted from the OPEN body. Under
// inspect-open-message a NOTIFICATION in place of the OPEN is returned as is,
// with no reply and a zero router-id.
func (p *Peer) doOpenHandshake(conn net.Conn) (header, body []byte, routerID uint32, err error) {
	header, body, err = newMessageReader(conn).readMessage()
	if err != nil {
		return nil, nil, 0, fmt.Errorf("read OPEN: %w", err)
	}
	// A daemon may refuse a connection with a NOTIFICATION before any OPEN (a
	// held-down peer answers Cease, Connection Rejected, RFC 4486 Section 4).
	// Under inspect-open-message the first message is itself an expectation, so
	// it goes back to the checker unanswered: no OPEN is sent to a speaker that
	// has already closed the session.
	if header[18] == MsgNOTIFICATION {
		if p.config.InspectOpenMessage {
			p.printPayload("notification recv", header, body)
			return header, body, 0, nil
		}
	}
	if header[18] != MsgOPEN {
		return nil, nil, 0, fmt.Errorf("expected OPEN, got type %d", header[18])
	}
	p.printf("\nnew session:\n")
	p.printPayload("open recv", header, body)
	if len(body) >= 9 {
		routerID = binary.BigEndian.Uint32(body[5:9])
	}
	ourOpen, err := buildOpen(body, p.openIdentity(body, conn), p.config)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("build OPEN: %w", err)
	}
	p.printPayload("open sent", ourOpen[:HeaderLen], ourOpen[HeaderLen:])
	if _, err := conn.Write(ourOpen); err != nil {
		return nil, nil, 0, fmt.Errorf("write OPEN: %w", err)
	}
	if _, err := conn.Write(KeepaliveMsg()); err != nil {
		return nil, nil, 0, fmt.Errorf("write KEEPALIVE: %w", err)
	}
	return header, body, routerID, nil
}

func (p *Peer) handleConnection(ctx context.Context, conn net.Conn) Result {
	p.printf("\nnew connection from %s\n", conn.RemoteAddr())
	p.connections.Add(1)
	if p.stopsReading() {
		// Before the handshake, so the kernel never holds more of the daemon's
		// bytes for this connection than the shrunk buffer allows.
		if err := shrinkReceiveBuffer(conn); err != nil {
			return Result{Success: false, Error: err}
		}
	}
	p.checker.Init()
	header, body, _, err := p.doOpenHandshake(conn)
	if err != nil {
		return Result{Success: false, Error: err}
	}

	// Inject mode: stream the bulk UPDATE image after handshake, then dwell.
	if p.config.Mode == ModeInject {
		// RFC 4271 Section 5.1.5: preserve this accepted session's OPEN identity.
		return p.doInject(ctx, conn, p.ebgpSenderAS(body, conn))
	}

	// Send unknown message type if requested.
	if p.config.SendUnknownMessage {
		unknown := make([]byte, 19)
		copy(unknown, Marker)
		binary.BigEndian.PutUint16(unknown[16:], 19)
		unknown[18] = 255
		_, _ = conn.Write(unknown)
	}

	// Check OPEN if requested.
	if p.config.InspectOpenMessage {
		msg := &Message{Header: header, Body: body}
		if !p.checker.Expected(msg) {
			return Result{Success: false, Error: ErrOpenMismatch}
		}
		if p.checker.Completed() {
			// An inspected refusal is terminal, not a live session to
			// hold. A matched OPEN uses the same completion policy as UPDATEs.
			if header[18] == MsgOPEN {
				return p.completed(ctx, conn)
			}
			return Result{Success: true}
		}
	}

	return p.runMessageLoop(ctx, conn, p.ebgpSenderAS(body, conn))
}

// runMessageLoop handles the post-OPEN message loop: send configured routes,
// process action/expect rules, and validate received messages. Called by both
// sequential handleConnection and router-id-mapped runConnMapRouterID.
// senderAS is ze-peer's own AS on an eBGP session and 0 on iBGP
// (ebgpSenderAS); send-default-route and every send-route prepend it.
func (p *Peer) runMessageLoop(ctx context.Context, conn net.Conn, senderAS uint32) Result {
	// marked records that this session wrote its established-file marker.
	marked := false

	// Hold every send until the awaited file exists (option=await-file). The
	// wait may hand back a connection that replays a frame it read, so every
	// read below goes through the connection it returns.
	conn, err := p.awaitFile(ctx, conn)
	if err != nil {
		return Result{Success: false, Error: err}
	}

	// Send default route if requested.
	if p.config.SendDefaultRoute {
		p.printf("sending default-route\n")
		msg, err := buildRouteMsg(defaultRoute(senderAS))
		if err != nil {
			return Result{Success: false, Error: fmt.Errorf("build default route: %w", err)}
		}
		if _, err := conn.Write(msg); err != nil {
			return Result{Success: false, Error: fmt.Errorf("write default route: %w", err)}
		}
	}

	// Send custom routes if configured.
	for _, route := range p.config.SendRoutes {
		route.SenderAS = senderAS
		p.printf("sending route %s origin-as=%d\n", route.Prefix, route.OriginAS)
		msg, err := buildRouteMsg(route)
		if err != nil {
			return Result{Success: false, Error: fmt.Errorf("build route %s: %w", route.Prefix, err)}
		}
		if _, err := conn.Write(msg); err != nil {
			return Result{Success: false, Error: fmt.Errorf("write route %s: %w", route.Prefix, err)}
		}
	}

	// Send generated prefix runs if configured. buildUpdates sizes the whole
	// byte image up front, so a spec whose MaxMsgLen was raised emits ONE
	// oversize UPDATE and the daemon sees a single message, which is the input
	// such a test exists to produce.
	for i, spec := range p.config.SendBulk {
		// RFC 4271 Section 5.1.5: senderAS is resolved from this session's OPENs.
		data, msgs, err := buildUpdates(spec, senderAS)
		if err != nil {
			return Result{Success: false, Error: fmt.Errorf("build bulk %d (%s x%d): %w", i, spec.Prefix, spec.Count, err)}
		}
		p.printf("sending bulk %s x%d as %d message(s), %d bytes\n", spec.Prefix, spec.Count, msgs, len(data))
		if _, err := conn.Write(data); err != nil {
			return Result{Success: false, Error: fmt.Errorf("write bulk %d: %w", i, err)}
		}
	}

	pending, err := p.flushReadyWithdrawals(conn, slices.Clone(p.config.WithdrawRoutes))
	if err != nil {
		return Result{Success: false, Error: err}
	}

	// Check for close action after OPEN handshake.
	// Close without NOTIFICATION — triggers GR activation in ze.
	if p.checker.nextCloseAction() {
		p.printf("\nclosing connection (action=close)\n")
		return Result{Success: true}
	}

	// Check for notification action after OPEN handshake.
	if ok, text := p.checker.nextNotificationAction(); ok {
		p.printf("\nsending notification: %q\n", text)
		if _, err := conn.Write(notificationMsg(text)); err != nil {
			return Result{Success: false, Error: fmt.Errorf("write notification: %w", err)}
		}
		// Notification closes the session.
		if p.checker.Completed() {
			return Result{Success: true}
		}
		// More sequences expected - connection will close and client should reconnect.
		return Result{Success: true}
	}

	// Check for send action after OPEN handshake.
	for {
		ok, hexData := p.checker.nextSendAction()
		if !ok {
			break
		}
		data, err := hex.DecodeString(hexData)
		if err != nil {
			return Result{Success: false, Error: fmt.Errorf("invalid send hex: %w", err)}
		}
		p.printf("\nsending %d bytes to peer\n", len(data))
		if _, err := conn.Write(data); err != nil {
			return Result{Success: false, Error: fmt.Errorf("write send: %w", err)}
		}
		if p.checker.Completed() {
			return p.completedWithWithdrawals(ctx, conn, pending)
		}
	}

	// Check for close action after OPEN sends (send → close sequence).
	if p.checker.nextCloseAction() {
		p.printf("\nclosing connection (action=close)\n")
		return Result{Success: true}
	}

	// If the current connection's sequence is exhausted after sends
	// (e.g., conn=1 had only send actions, conn=2 has the expects),
	// return so the next connection can start reading.
	if p.checker.sequenceEnded() {
		return p.endSequence(ctx, conn)
	}

	// Main message loop.
	counter := 0
	reader := newMessageReader(conn)
	for {
		select {
		case <-ctx.Done():
			return Result{Success: false, Error: errContextCanceled}
		default:
		}

		pending, err = p.flushReadyWithdrawals(conn, pending)
		if err != nil {
			return Result{Success: false, Error: err}
		}

		readWait := 100 * time.Millisecond
		if len(pending) > 0 {
			readWait = 20 * time.Millisecond
		}
		_ = conn.SetReadDeadline(time.Now().Add(readWait))
		header, body, err := reader.readMessage()
		if err != nil {
			if isTimeout(err) {
				continue
			}
			if errors.Is(err, io.EOF) || isConnReset(err) {
				if p.checker.Completed() {
					if len(pending) > 0 {
						return Result{Success: false, Error: ErrConnectionClosed}
					}
					return Result{Success: true}
				}
				// Connection closed (EOF) or reset (RST). Both mean the remote
				// side is done. If all expectations are not yet met, check if
				// a reconnection is expected (sighup reload, prefix teardown).
				if p.checker.expectingClose() {
					return Result{Success: true}
				}
				return Result{Success: false, Error: ErrConnectionClosed}
			}
			return Result{Success: false, Error: fmt.Errorf("read: %w", err)}
		}

		msg := &Message{Header: header, Body: body}

		// Refused in every mode, at the first frame that carries the needle and
		// before any expectation is consumed (reject.go).
		if res, rejected := p.rejected(msg); rejected {
			return res
		}

		if header[18] == MsgUPDATE && !marked {
			marked = true
			if err := p.markEstablished(); err != nil {
				return Result{Success: false, Error: err}
			}
		}

		// For sink/echo modes, handle all messages
		if p.config.Mode == ModeSink {
			counter++
			p.printPayload("msg  recv", header, body)
			p.printPayload(textbuf.StrInt("sank    #", int64(counter)), header, body)
			_, _ = conn.Write(KeepaliveMsg())
			continue
		}

		if p.config.Mode == ModeEcho {
			counter++
			p.printPayload("msg  recv", header, body)
			p.printPayload(textbuf.StrInt("echo'd  #", int64(counter)), header, body)
			_, _ = conn.Write(append(header, body...))
			continue
		}

		// Check mode: try to match message against expectations
		p.replyKeepalive(conn)

		// option=stop-reading: the daemon's first UPDATE on the connection the
		// option names is the last frame the peer reads from it. The frame is
		// still judged below like any other, and only then does the peer stop.
		lastRead := header[18] == MsgUPDATE && p.stopsReading()

		matched, silentAccept := p.checker.expectedOrKeepalive(msg)
		if !matched && !silentAccept && p.checker.repeatsHeld(msg) {
			p.printPayload("msg  repeat", header, body)
			if lastRead {
				return p.stopReading(ctx, conn)
			}
			continue
		}
		if silentAccept {
			// KEEPALIVE not in expectations, silently accept. A marker that also
			// matched an expectation still owed is accepted the same way and said
			// out loud, because a run that then TIMES OUT gets no other report
			// (checker.go, TakeMisorderNote).
			if note := p.checker.takeMisorderNote(); note != "" {
				p.printf("\n%s\n", note)
			}
			if lastRead {
				return p.stopReading(ctx, conn)
			}
			continue
		}

		// Count and print non-silent messages
		counter++
		p.printPayload("msg  recv", header, body)

		if !matched {
			expected, received := p.checker.lastMismatch()
			diff := mismatchDiff(expected, received)
			// Every marker accepted in silence that a remaining expectation
			// matched is repeated here. When THIS mismatch is the consequence of
			// one of them, the diff alone names two innocent frames.
			return Result{Success: false, Error: fmt.Errorf("message mismatch%s%s", diff, p.checker.misorderNotes())}
		}

		if lastRead {
			return p.stopReading(ctx, conn)
		}

		if p.checker.Completed() {
			return p.completedWithWithdrawals(ctx, conn, pending)
		}

		// Check if this message completed a sequence - connection should close
		// and a new connection is expected.
		if p.checker.sequenceEnded() {
			// More sequences expected - let connection close and wait for reconnect.
			return p.endSequence(ctx, conn)
		}

		// Check for close action after matched message.
		// Close without NOTIFICATION — triggers GR activation in ze.
		if p.checker.nextCloseAction() {
			p.printf("\nclosing connection (action=close)\n")
			return Result{Success: true}
		}

		// Check for notification action after matched message.
		if ok, text := p.checker.nextNotificationAction(); ok {
			p.printf("\nsending notification: %q\n", text)
			if _, err := conn.Write(notificationMsg(text)); err != nil {
				return Result{Success: false, Error: fmt.Errorf("write notification: %w", err)}
			}
			if p.checker.Completed() {
				return p.completedWithWithdrawals(ctx, conn, pending)
			}
			// More sequences expected - connection will close and client should reconnect.
			return Result{Success: true}
		}

		// Check for send action after matched message.
		// Unlike notification, send doesn't close connection - continue loop.
		for {
			ok, hexData := p.checker.nextSendAction()
			if !ok {
				break
			}
			data, err := hex.DecodeString(hexData)
			if err != nil {
				return Result{Success: false, Error: fmt.Errorf("invalid send hex: %w", err)}
			}
			p.printf("\nsending %d bytes to peer\n", len(data))
			if _, err := conn.Write(data); err != nil {
				return Result{Success: false, Error: fmt.Errorf("write send: %w", err)}
			}
			if p.checker.Completed() {
				return p.completedWithWithdrawals(ctx, conn, pending)
			}
		}

		// The sends just made ended this connection's script: the rest belongs
		// to the next connection, so this one ends here, as it does when its
		// script holds only sends (above the loop).
		if p.checker.sequenceEnded() {
			return p.endSequence(ctx, conn)
		}

		// Check for close action after sends (send → close sequence).
		if p.checker.nextCloseAction() {
			p.printf("\nclosing connection (action=close)\n")
			return Result{Success: true}
		}

		// Check for rewrite action after matched message.
		// Copies source file to dest in the peer's working directory (tmpfs).
		for {
			ok, source, dest := p.checker.nextRewriteAction()
			if !ok {
				break
			}
			p.printf("\nrewriting %s -> %s\n", source, dest)
			data, err := os.ReadFile(source) //nolint:gosec // test peer, path from .ci file
			if err != nil {
				return Result{Success: false, Error: fmt.Errorf("rewrite read %s: %w", source, err)}
			}
			if err := os.WriteFile(dest, data, 0o600); err != nil {
				return Result{Success: false, Error: fmt.Errorf("rewrite write %s: %w", dest, err)}
			}
			// A rewrite can be the last item the file queues, and then the
			// exchange is over: every arm that consumes an action answers
			// completion the same way. Without this the peer kept matching, and
			// the daemon's shutdown NOTIFICATION arrived against an empty
			// expectation list and was reported as a message mismatch
			// (test/reload/config-apply-ordering-address-swap.ci, walk-1.log of
			// 2026-09-11).
			if p.checker.Completed() {
				return p.completedWithWithdrawals(ctx, conn, pending)
			}
		}

		// Check for sighup action after matched message.
		// Reads daemon PID from daemon.pid and sends SIGHUP.
		if p.checker.nextSighupAction() {
			pidData, err := os.ReadFile("daemon.pid")
			if err != nil {
				return Result{Success: false, Error: fmt.Errorf("read daemon.pid: %w", err)}
			}
			pid, err := strconv.Atoi(strings.TrimSpace(string(pidData)))
			if err != nil {
				return Result{Success: false, Error: fmt.Errorf("parse daemon.pid: %w", err)}
			}
			p.printf("\nsending SIGHUP to pid %d\n", pid)
			if err := syscall.Kill(pid, syscall.SIGHUP); err != nil {
				return Result{Success: false, Error: fmt.Errorf("sighup pid %d: %w", pid, err)}
			}
			p.signalFired.Store(true)
			p.pauseForSignal()
			if p.checker.Completed() {
				return p.completedWithWithdrawals(ctx, conn, pending)
			}
		}

		// Check for sigterm action after matched message.
		// Reads daemon PID from daemon.pid and sends SIGTERM.
		if p.checker.nextSigtermAction() {
			pidData, err := os.ReadFile("daemon.pid")
			if err != nil {
				return Result{Success: false, Error: fmt.Errorf("read daemon.pid: %w", err)}
			}
			pid, err := strconv.Atoi(strings.TrimSpace(string(pidData)))
			if err != nil {
				return Result{Success: false, Error: fmt.Errorf("parse daemon.pid: %w", err)}
			}
			p.printf("\nsending SIGTERM to pid %d\n", pid)
			if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
				return Result{Success: false, Error: fmt.Errorf("sigterm pid %d: %w", pid, err)}
			}
			p.signalFired.Store(true)
			p.pauseForSignal()
			if p.checker.Completed() {
				return p.completedWithWithdrawals(ctx, conn, pending)
			}
		}
	}
}

func (p *Peer) flushReadyWithdrawals(conn net.Conn, pending []WithdrawRoute) ([]WithdrawRoute, error) {
	if len(pending) == 0 {
		return nil, nil
	}
	var remaining []WithdrawRoute
	for _, w := range pending {
		if w.AfterFile != "" {
			if _, err := os.Stat(w.AfterFile); err != nil {
				remaining = append(remaining, w)
				continue
			}
		}
		data, err := buildWithdrawMsg(w.Prefix)
		if err != nil {
			return nil, fmt.Errorf("build withdraw %s: %w", w.Prefix, err)
		}
		p.printf("withdrawing route %s\n", w.Prefix)
		if _, err := conn.Write(data); err != nil {
			return nil, fmt.Errorf("write withdraw %s: %w", w.Prefix, err)
		}
	}
	return remaining, nil
}

func (p *Peer) printPayload(prefix string, header, body []byte) {
	h := textbuf.StringHexUpper(header)
	b := textbuf.StringHexUpper(body)

	if len(h) >= 38 {
		p.printf("%-12s%s:%s:%s:%s\n", prefix, h[:32], h[32:36], h[36:38], b)
	} else {
		p.printf("%-12s%s%s\n", prefix, h, b)
	}

	// Show decoded output if enabled
	if p.config.Decode {
		fullMsg := make([]byte, len(header)+len(body))
		copy(fullMsg, header)
		copy(fullMsg[len(header):], body)
		if decoded, err := decode.DecodeMessageBytes(fullMsg); err == nil {
			for line := range strings.SplitSeq(decoded.String(), "\n") {
				if line != "" {
					p.printf("             %s\n", line)
				}
			}
		}
	}
}
