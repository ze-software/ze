// Design: (none -- new TACACS+ component)
// Overview: packet.go -- packet header and encryption
// Detail: authenticator.go -- bridges client to authz.Authenticator
// Detail: authorizer.go -- bridges client to per-command authorization
// Detail: accounting.go -- bridges client to aaa.Accountant

// TACACS+ TCP client with server failover.
// RFC 8907 Section 4 -- connection management.
package tacacs

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sync"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/core/bufpool"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// TACACS+ pool sizing. Ze bounds a body to 65535 bytes; the wire length is
// uint32 (RFC 8907 Section 4.1). Every wire read and write uses a buffer
// of hdrLen + maxBodyLen bytes. sync.Pool is the right
// structure because the client is consumed by three concurrent
// goroutines (SSH auth callback, dispatcher authorization, accounting
// worker) and sync.Pool's per-P local cache removes Get/Put contention.
//
// Seeding with poolBufs = 16 covers realistic peak (SSH max-sessions +
// accountant worker) without over-committing memory (16 * 65 547 B =
// ~1 MB). Under that load the pool's New func is practically never
// invoked; it is the last-resort fallback if bursts exceed the seed AND
// the GC has flushed the pool's victim cache in the same window.
const (
	poolBufSize = hdrLen + maxBodyLen // 12 + 65535 = 65547
	poolBufs    = 16
)

// defaultService is the TACACS+ port field a login's authentication START and
// session authorization carry when the caller names no access channel
// (AuthRequest.Service), and portSSH is the port field a command authorization
// or accounting record carries for a CLI session.
const (
	defaultService = "ssh"
	portSSH        = "ssh"
)

// Packet type constants used by the client.
const (
	typeAuthentication = 0x01
	typeAuthorization  = 0x02
	typeAccounting     = 0x03
)

// TacacsServer holds configuration for a single TACACS+ server.
type TacacsServer struct {
	Address         string // "host:port"
	Key             []byte // shared encryption key (RFC 8907 "shared secret")
	SourceAddress   string // outbound local source IP or "auto"
	NetworkInstance string // network instance (VRF) name; "" or "default" uses the default instance
}

// TacacsClientConfig holds configuration for the TACACS+ client.
type TacacsClientConfig struct {
	Servers []TacacsServer
	Timeout time.Duration // per-server connection timeout
	Logger  *slog.Logger
	Clock   clock.Clock // times the checks of a server that is down; nil means the system clock
}

// loginsAtOnce is how many logins may wait for a server at a time. The others wait
// for a place.
const loginsAtOnce = 4

// TacacsClient is a TACACS+ client that connects to servers in order.
//
// When a server supports single-connect (RFC 8907 Section 4.3, flag 0x04 echoed
// on the first reply), its TCP connection is retained in `pool` and reused
// for subsequent sessions. Request serialization per server is enforced by
// `serverMu[address]`: exactly one send/receive cycle may be in flight on
// any given TACACS+ server at a time, so the shared TCP stream cannot be
// interleaved by concurrent auth / authz / accounting goroutines.
//
// True concurrent multiplexing (multiple in-flight sessions on one TCP,
// demultiplexed by session ID on read) would allow more throughput but is
// not implemented; sequential reuse still saves one handshake per auth
// and matches how Cisco and IOS XR TACACS+ clients behave.
type TacacsClient struct {
	config TacacsClientConfig
	logger *slog.Logger

	poolMu   sync.Mutex
	pool     map[string]net.Conn    // server address -> reusable connection
	serverMu map[string]*sync.Mutex // server address -> I/O serialization mutex
	closed   bool                   // set by Close(); new pool inserts close the conn instead of storing
	bufs     *bufpool.Pool          // pre-allocated wire buffers; used for every read path

	// loggingIn holds a place for each login that waits for a server or talks to
	// one. Requests to a server go one at a time, in turn, and anybody can ask for
	// a login, so without it a crowd of logins would stand before the command
	// authorization of an operator who is in.
	loggingIn chan struct{}

	servers *aaa.ServerMonitor // which servers are down, and their checks (server_down.go)
}

// NewTacacsClient creates a TACACS+ client.
func NewTacacsClient(cfg TacacsClientConfig) *TacacsClient {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 5 * time.Second
	}
	c := &TacacsClient{
		config:   cfg,
		logger:   logger,
		pool:     make(map[string]net.Conn),
		serverMu: make(map[string]*sync.Mutex),

		loggingIn: make(chan struct{}, loginsAtOnce),
		bufs:      bufpool.New(poolBufs, poolBufSize, "tacacs"),
	}
	c.servers = c.newServerMonitor()
	return c
}

// lockServer returns the per-server I/O mutex, creating it on first use.
// Callers MUST hold this mutex across the entire send/receive cycle for a
// given server address so concurrent goroutines (auth, authz, accounting)
// never interleave bytes on a pooled TCP connection.
func (c *TacacsClient) lockServer(address string) *sync.Mutex {
	c.poolMu.Lock()
	defer c.poolMu.Unlock()
	mu, ok := c.serverMu[address]
	if !ok {
		mu = &sync.Mutex{}
		c.serverMu[address] = mu
	}
	return mu
}

// Close releases every pooled single-connect TCP connection and marks the
// client as shut down so any in-flight request that dials a fresh conn
// after this point will close it instead of re-populating the pool.
// Safe to call multiple times. Callers should invoke this when the AAA
// bundle is replaced so the previous client's connections drain cleanly.
//
// It first stops the checks of servers that are down and waits for their
// workers, before it takes poolMu.
func (c *TacacsClient) Close() {
	c.servers.Close()

	c.poolMu.Lock()
	defer c.poolMu.Unlock()
	c.closed = true
	for addr, conn := range c.pool {
		// refuse-by-default: guards storeConn -- teardown drains the pool after c.closed is set; a socket close error cannot alter any settled AAA reply and leaves no operator action.
		if err := conn.Close(); err != nil {
			c.logger.Debug("TACACS+ close pooled connection", "server", addr, "error", err)
		}
		delete(c.pool, addr)
	}
}

// Authenticate performs PAP authentication against TACACS+ servers.
// Tries servers in order. Returns on first response (pass or fail).
// Returns error only on infrastructure failure (all servers unreachable).
//
// The request body uses a caller-owned pooled buffer. Username preparation
// may allocate normalized text; reply fields own their storage after the
// scratch buffer is cleared and returned to the pool.
func (c *TacacsClient) Authenticate(username, password, port, remAddr string) (*AuthenReply, error) {
	return c.authenticateWith(username, password, port, remAddr, aaa.AnyServer)
}

// authenticateWith is Authenticate for the servers choice allows.
func (c *TacacsClient) authenticateWith(username, password, port, remAddr string, choice aaa.ServerChoice) (reply *AuthenReply, err error) {
	// RFC 8907 Section 5.4.3
	defer requestTask.Contain(containRequest("authentication", &err))

	c.loggingIn <- struct{}{}
	defer func() { <-c.loggingIn }()

	start := NewPAPAuthenStart(username, password, port, remAddr)
	defer clear(start.Data)

	buf := c.bufs.Get()
	defer c.releaseBuffer(buf)

	replyData, err := c.sendToChosen(buf, start.MarshalBinaryInto, typeAuthentication, start.Version(), "authentication", choice, nil)
	if err != nil {
		return nil, err
	}

	reply, err = UnmarshalAuthenReply(replyData)
	if err != nil {
		return nil, fmt.Errorf("unmarshal authen reply: %w", err)
	}
	return reply, nil
}

// SendAuthorization sends an authorization REQUEST to the first reachable TACACS+ server.
// Returns the AuthorResponse on success or error if all servers are unreachable.
// RFC 8907 Section 6.
func (c *TacacsClient) SendAuthorization(req *AuthorRequest) (*AuthorResponse, error) {
	return c.sendAuthorizationWith(req, aaa.AnyServer, nil)
}

// sendAuthorizationWith is SendAuthorization for the servers choice allows.
// When grantAllows is non-nil, a PASS_ADD or PASS_REPL carrying invalid display
// text is checked by grantAllows before being discarded; a grant Ze could not
// apply is delivered as AuthorStatusFail (RFC 8907 Sections 6.1 and 10.5.4).
func (c *TacacsClient) sendAuthorizationWith(req *AuthorRequest, choice aaa.ServerChoice, grantAllows func(status uint8, args []string) bool) (resp *AuthorResponse, err error) {
	// RFC 8907 Section 5.4.3
	defer requestTask.Contain(containRequest("authorization", &err))

	buf := c.bufs.Get()
	defer c.releaseBuffer(buf)

	replyData, err := c.sendToChosen(buf, req.MarshalBinaryInto, typeAuthorization, 0xC0, "authorization", choice, grantAllows)
	if err != nil {
		return nil, err
	}

	resp, err = UnmarshalAuthorResponse(replyData)
	if err != nil {
		return nil, fmt.Errorf("unmarshal author response: %w", err)
	}
	return resp, nil
}

// SendAccounting sends an accounting REQUEST to the first reachable TACACS+ server.
// Returns the AcctReply on success or error if all servers are unreachable.
// Accounting errors are informational; callers log them without denying commands.
func (c *TacacsClient) SendAccounting(req *AcctRequest) (reply *AcctReply, err error) {
	// RFC 8907 Section 5.4.3
	defer requestTask.Contain(containRequest("accounting", &err))

	buf := c.bufs.Get()
	defer c.releaseBuffer(buf)

	replyData, err := c.sendToServers(buf, req.MarshalBinaryInto, typeAccounting, 0xC0, "accounting")
	if err != nil {
		return nil, err
	}

	reply, err = UnmarshalAcctReply(replyData)
	if err != nil {
		return nil, fmt.Errorf("unmarshal acct reply: %w", err)
	}
	return reply, nil
}

// releaseBuffer removes PAP credentials and decrypted administrative data
// before another request acquires the shared scratch.
func (c *TacacsClient) releaseBuffer(buf []byte) {
	clear(buf)
	c.bufs.Put(buf)
}

// sendToServers marshals a request body into the caller-owned pool buffer
// at buf[hdrLen:] and sends it to TACACS+ servers in order, returning
// the first successful response body. Shared by Authenticate,
// SendAuthorization, and SendAccounting. Re-marshals on every server
// attempt so a previous attempt's in-place Encrypt does not corrupt the
// body on retry.
func (c *TacacsClient) sendToServers(buf []byte, marshalBody func([]byte) (int, error), pktType, version uint8, purpose string) ([]byte, error) {
	return c.sendToChosen(buf, marshalBody, pktType, version, purpose, aaa.AnyServer, nil)
}

// sendToChosen is sendToServers for the servers choice allows. The error names
// the servers it left out too, each with aaa.ErrServerDown. When grantAllows is
// non-nil, an authorization grant with invalid display text is judged by it
// before being discarded.
func (c *TacacsClient) sendToChosen(
	buf []byte,
	marshalBody func([]byte) (int, error),
	pktType, version uint8,
	purpose string,
	choice aaa.ServerChoice,
	grantAllows func(status uint8, args []string) bool,
) ([]byte, error) {
	// Validate before selecting a destination: invalid credentials or policy
	// remain a terminal local refusal even when no server is configured.
	bodyLen, err := marshalBody(buf[hdrLen:])
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errRequestInvalid, err)
	}
	var failures serverFailures
	order, skipped := c.orderServers(choice)
	for index, srv := range order {
		if _, srcErr := parseServerSource(srv); srcErr != nil {
			c.logger.Warn("TACACS+ server has no usable source-address and will not be contacted",
				"code", codeDoctorServiceNotStarted,
				"purpose", purpose, "server", srv.Address, "error", srcErr,
				"fix", "set system authentication tacacs server "+serverHost(srv.Address)+" source-address auto")
			failures = append(failures, serverFailure{address: srv.Address, err: srcErr})
			continue
		}
		if index > 0 {
			// The preceding exchange overwrote the plaintext in this buffer.
			bodyLen, err = marshalBody(buf[hdrLen:])
			if err != nil {
				return nil, fmt.Errorf("%w: %w", errRequestInvalid, err)
			}
		}
		sessionID, err := randomSessionID()
		if err != nil {
			return nil, fmt.Errorf("generate session ID: %w", err)
		}
		pkt := &Packet{
			Header: PacketHeader{
				Version:   version,
				Type:      pktType,
				SeqNo:     1,
				SessionID: sessionID,
			},
			Body: buf[hdrLen : hdrLen+bodyLen],
		}

		replyData, sendErr := c.sendReceive(buf, marshalBody, srv, pkt)
		choice.NoteAsked(srv.Address, sendErr)
		if sendErr != nil {
			if errors.Is(sendErr, errRequestInvalid) {
				return nil, sendErr
			}
			if errors.Is(sendErr, errObfuscationMismatch) {
				// RFC 8907 Section 10.5.2: "process the response in
				// the same way that a TAC_PLUS_AUTHEN_STATUS_FAIL ...
				// or TAC_PLUS_AUTHOR_STATUS_FAIL ... was received."
				clear(buf[hdrLen : hdrLen+6])
				switch pktType {
				case typeAuthentication:
					buf[hdrLen] = AuthenStatusFail
					return buf[hdrLen : hdrLen+6], nil
				case typeAuthorization:
					buf[hdrLen] = AuthorStatusFail
					return buf[hdrLen : hdrLen+6], nil
				default:
					return nil, sendErr
				}
			}
			if textErr, ok := errors.AsType[replyTextError](sendErr); ok {
				if reply, handled := c.handleInvalidTextReply(buf, pktType, purpose, srv.Address, textErr, grantAllows); handled {
					return reply, nil
				}
			}
			c.logger.Warn("TACACS+ server unreachable",
				"purpose", purpose, "server", srv.Address, "error", sendErr)
			failures = append(failures, serverFailure{address: srv.Address, err: sendErr})
			continue
		}

		return replyData, nil
	}

	for _, srv := range skipped {
		failures = append(failures, serverFailure{address: srv.Address, err: aaa.ErrServerDown})
	}
	return nil, c.allServersFailed(purpose, failures)
}

const (
	fixInvalidReplyText      = "configure the TACACS+ server to send only printable US-ASCII in reply text"
	fixUnapplicableGrantText = "configure the TACACS+ server to return only printable US-ASCII and arguments Ze supports"
)

// handleInvalidTextReply decides whether a length-validated reply carrying
// invalid display text must still be delivered as a bare refusal body. It
// always wipes buf[hdrLen : hdrLen+textErr.bodyLen] so no invalid text bytes
// survive in the scratch buffer.
func (c *TacacsClient) handleInvalidTextReply(
	buf []byte,
	pktType uint8,
	purpose, server string,
	textErr replyTextError,
	grantAllows func(status uint8, args []string) bool,
) ([]byte, bool) {
	body := buf[hdrLen : hdrLen+textErr.bodyLen]
	if isRefusalStatus(pktType, textErr.status) {
		clear(body)
		buf[hdrLen] = textErr.status
		var msg textbuf.Buffer
		msg.Str("TACACS+ server refused the ").Str(purpose).
			Str(" request; its message was dropped because it is not printable ASCII (").
			Str(textErr.Error()).Byte(')')
		c.logger.Warn("TACACS+ server refused the request; its message was dropped because it is not printable ASCII",
			"code", codeTACACSReplyInvalidText,
			"purpose", purpose,
			"server", server,
			"error", textErr.Error(),
			"fix", fixInvalidReplyText)
		report.RaiseErrorFixOnce(backendName, codeTACACSReplyInvalidText, server,
			report.FitMessage(msg.String()), fixInvalidReplyText, time.Minute)
		return buf[hdrLen : hdrLen+6], true
	}
	if pktType == typeAuthorization {
		switch textErr.status {
		case AuthorStatusPassAdd, AuthorStatusPassRepl:
			if grantAllows != nil {
				respArgs := sliceAuthorResponseArgs(body)
				clear(body)
				if !grantAllows(textErr.status, respArgs) {
					buf[hdrLen] = AuthorStatusFail
					var msg textbuf.Buffer
					msg.Str("TACACS+ server permitted the ").Str(purpose).
						Str(" request with arguments Ze cannot apply, so Ze refused it (").
						Str(textErr.Error()).Byte(')')
					c.logger.Warn("TACACS+ server permitted the request with arguments Ze cannot apply, so Ze refused it",
						"code", codeTACACSReplyInvalidText,
						"purpose", purpose,
						"server", server,
						"error", textErr.Error(),
						"fix", fixUnapplicableGrantText)
					report.RaiseErrorFixOnce(backendName, codeTACACSReplyInvalidText, server,
						report.FitMessage(msg.String()), fixUnapplicableGrantText, time.Minute)
					return buf[hdrLen : hdrLen+6], true
				}
				return nil, false
			}
		}
	}
	clear(body)
	return nil, false
}

// allServersFailed builds the operator error sendToServers returns when no
// server gave a usable answer. The error names each server tried, in order,
// with its cause, then each server that is down and was not asked, and the fix
// for the first cause it names. Unwrap reaches every server's
// own error, so errors.Is still sees ErrBadSecret or a refused connection.
func (c *TacacsClient) allServersFailed(purpose string, failures serverFailures) error {
	if len(failures) == 0 {
		var problem textbuf.Buffer
		if len(c.config.Servers) > 0 {
			problem.Str("no TACACS+ server is left to ask, so the ").Str(purpose).Str(" request was not sent")
			return opererr.New(problem.String(),
				"this login already asked every configured server", "show aaa servers")
		}
		// Build refuses to make the TACACS+ backend from an empty server
		// list, so only a client built by hand reaches this.
		problem.Str("no TACACS+ server is configured, so the ").Str(purpose).Str(" request was not sent")
		return opererr.New(problem.String(),
			"the TACACS+ backend needs one server or more to send a request to",
			"set system authentication tacacs server <address> key <shared secret>\n"+
				"set system authentication tacacs server <address> source-address auto")
	}
	var problem textbuf.Buffer
	problem.Str("no TACACS+ server answered the ").Str(purpose).Str(" request")
	why := "Ze tried each configured server in order, and each one failed"
	if errors.Is(failures, aaa.ErrServerDown) {
		why = "Ze does not ask a server that is down, and each server it asked failed"
	}
	return opererr.Wrap(failures, problem.String(), why, failures[0].fix())
}

// serverFailure is why one TACACS+ server gave no usable answer. It holds the
// server's address and the transport or decode error, never the shared
// secret: no error a server exchange returns carries the key.
type serverFailure struct {
	address string // host:port, as net.JoinHostPort built it
	err     error
}

// serverFailures is the cause of allServersFailed's error: one failure per
// server tried, in order. Error renders one clause per server, separated by
// "; ", so the operator error keeps its three lines. Unwrap answers every
// server's error. Not safe for concurrent mutation; sendToServers owns it.
type serverFailures []serverFailure

func (f serverFailures) Error() string {
	var b textbuf.Buffer
	for i, failure := range f {
		if i > 0 {
			b.Str("; ")
		}
		failure.describe(&b)
	}
	return b.String()
}

func (f serverFailures) Unwrap() []error {
	errs := make([]error, len(f))
	for i, failure := range f {
		errs[i] = failure.err
	}
	return errs
}

// failureClass is the cause class of one server's failure. The zero value is
// failureOther, the class every error not named below falls into.
type failureClass uint8

const (
	failureOther     failureClass = iota // any other transport or decode error
	failureRefused                       // nothing listens on the server's port
	failureTimeout                       // no answer within the configured timeout
	failureBadSecret                     // the reply does not de-obfuscate with the configured key
	failureDown                          // the server is marked down, so this request did not ask it
	failureSource                        // the server's source-address is missing or unusable
)

// class sorts the failure's error into the cause the operator acts on.
func (f serverFailure) class() failureClass {
	if errors.Is(f.err, aaa.ErrServerDown) {
		return failureDown
	}
	if isSourceError(f.err) {
		return failureSource
	}
	if errors.Is(f.err, ErrBadSecret) {
		return failureBadSecret
	}
	if errors.Is(f.err, syscall.ECONNREFUSED) {
		return failureRefused
	}
	var netErr net.Error
	if errors.As(f.err, &netErr) && netErr.Timeout() {
		return failureTimeout
	}
	return failureOther
}

func isSourceError(err error) bool {
	if errors.Is(err, network.ErrUnstatedSource) {
		return true
	}
	if errors.Is(err, network.ErrUnspecifiedSource) {
		return true
	}
	if errors.Is(err, network.ErrSourceFamilyMismatch) {
		return true
	}
	if errors.Is(err, network.ErrListenerSourceUnresolved) {
		return true
	}
	return false
}

// serverHost returns the host portion of a host:port TACACS+ server address.
func serverHost(address string) string {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		// Config builds every address with net.JoinHostPort; only a client
		// built by hand holds another form, and the address itself is then
		// the best name for the server.
		return address
	}
	return host
}

// host answers the server's host without its port, as the config key of
// `system authentication tacacs server` holds it.
func (f serverFailure) host() string {
	return serverHost(f.address)
}

// describe appends the server and its cause in plain words. A class the
// operator cannot recognize from the words alone carries the Go error after
// them as evidence.
func (f serverFailure) describe(b *textbuf.Buffer) {
	b.Str(f.address)
	switch f.class() {
	case failureRefused:
		b.Str(" refused the connection")
	case failureTimeout:
		b.Str(" did not answer in time")
	case failureBadSecret:
		b.Str(" sent a reply that does not decode with the configured key")
	case failureDown:
		b.Str(" is down, so Ze did not ask it")
	case failureSource:
		b.Str(" has no usable source-address (").Err(f.err).Byte(')')
	case failureOther:
		b.Str(" failed (").Err(f.err).Byte(')')
	}
}

// fix answers the command that fixes this failure's cause.
func (f serverFailure) fix() string {
	var b textbuf.Buffer
	switch f.class() {
	case failureRefused:
		b.Str("set system authentication tacacs server ").Str(f.host()).Str(" port <the port the server listens on>")
	case failureTimeout:
		b.Str("show ping ").Str(f.host())
	case failureBadSecret:
		b.Str("set system authentication tacacs server ").Str(f.host()).Str(" key <the server's shared secret>")
	case failureDown:
		b.Str("show aaa servers")
	case failureSource:
		b.Str("set system authentication tacacs server ").Str(f.host()).Str(" source-address auto")
	case failureOther:
		b.Str("ze doctor")
	}
	return b.String()
}

// sendReceive connects to a server (or reuses a pooled single-connect TCP),
// sends a packet, and reads the response. Returns a slice of `buf` that
// aliases the decrypted response body -- the caller MUST parse it before
// releasing `buf` back to the pool.
//
// Concurrency:
//   - A per-server mutex is held for the entire send/receive so concurrent
//     goroutines (auth callback, dispatcher authorization, accounting worker)
//     cannot interleave bytes on a pooled TCP.
//
// Single-connect handshake (RFC 8907 Section 4.3):
//   - On a fresh TCP, the client sets FlagSingleConnect on the first packet.
//   - If the server echoes FlagSingleConnect on its reply, the connection is
//     retained in the pool for future sessions; subsequent packets do NOT
//     set the flag.
//   - If the server does not echo the flag, the connection is closed after
//     the exchange and the next session opens a fresh TCP.
//   - A pooled connection that has become dead (read/write failure) is
//     evicted and a fresh dial retried once; persistent failure surfaces
//     to the caller which will try the next server.
func (c *TacacsClient) sendReceive(buf []byte, marshalBody func([]byte) (int, error), srv TacacsServer, pkt *Packet) ([]byte, error) {
	before, monitored := c.servers.SilenceCount(srv.Address)
	mu := c.lockServer(srv.Address)
	mu.Lock()
	defer mu.Unlock()
	// A server the monitor does not hold is never marked down, so it is asked.
	if monitored {
		// The server failed the request this one waited for. Asking it again would
		// make requests sent together wait for a dead server one after the other.
		if now, _ := c.servers.SilenceCount(srv.Address); now != before {
			return nil, aaa.ErrServerDown
		}
	}
	started := c.servers.Now()
	reply, err := c.sendLocked(buf, marshalBody, srv, pkt)
	// Recorded before the unlock, so the next request in the queue sees it.
	c.noteExchange(srv.Address, started, err)
	return reply, err
}

// sendLocked is sendReceive for a caller that holds the server's mutex.
func (c *TacacsClient) sendLocked(buf []byte, marshalBody func([]byte) (int, error), srv TacacsServer, pkt *Packet) ([]byte, error) {
	if reply, err := c.trySend(buf, srv, pkt, true); err == nil {
		return reply, nil
	} else if !isPooledConnError(err) {
		return nil, err
	}
	// Pooled connection was dead: trySend already closed and removed it via
	// closeAndEvict before returning pooledConnErr, so retry directly with a
	// fresh dial. The retry must re-run marshalBody because the first
	// trySend's in-place Encrypt XOR'd buf[hdrLen:], leaving it in a state
	// that a second MarshalInto+Encrypt would XOR back to plaintext
	// (double-encrypt == identity for stream ciphers) and put cleartext
	// bytes on the wire.
	sessionID, err := randomSessionID()
	if err != nil {
		return nil, fmt.Errorf("generate retry session ID: %w", err)
	}
	pkt.Header.SessionID = sessionID
	bodyLen, err := marshalBody(buf[hdrLen:])
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errRequestInvalid, err)
	}
	pkt.Body = buf[hdrLen : hdrLen+bodyLen]
	return c.trySend(buf, srv, pkt, false)
}

// trySend performs one send/receive cycle using the provided pool buffer.
// Layout within `buf`:
//
//	[0 : hdrLen]               request/response header (written twice)
//	[hdrLen : hdrLen+bodyLen]  body (request written first, then overwritten
//	                            by the response read)
//
// One buffer serves the request marshal, the wire write, the response
// header read, and the response body read. No `make([]byte, N)` anywhere.
// When `allowPool` is true the pooled connection (if any) is used;
// otherwise a fresh TCP is always dialed. The caller supplies fresh plaintext
// in pkt.Body for each attempt because Encrypt mutates the shared buffer.
//
// The connection is closed and evicted by one deferred call unless the
// exchange settled it (kept pooled, promoted, or closed as non-reusable), so
// every error return and a panic's unwind alike leave no connection mid-stream
// in the pool and leak none. RFC 8907 Section 4.4: "If an ERROR status is
// received in reply to a packet sent while in single connection mode, then
// any further new sessions MUST NOT be accepted on the connection."
func (c *TacacsClient) trySend(buf []byte, srv TacacsServer, pkt *Packet, allowPool bool) ([]byte, error) {
	conn, reused, err := c.acquireConn(srv, allowPool)
	if err != nil {
		return nil, fmt.Errorf("connect %s: %w", srv.Address, err)
	}

	settled := false
	defer func() {
		if !settled {
			c.closeAndEvict(srv.Address, conn)
		}
	}()

	// On a fresh TCP, set FlagSingleConnect on the first packet so the
	// server can advertise support. On a reused pooled TCP, the flag is
	// omitted -- the server already agreed on the first exchange.
	if !reused {
		pkt.Header.Flags |= FlagSingleConnect
	}

	reply, keepOpen, err := c.exchange(conn, buf, srv, pkt)
	if err != nil {
		// Only a failure of the connection itself is a reason to dial again: a
		// reply Ze refused arrived on a working connection.
		var silent silenceError
		if reused && errors.As(err, &silent) {
			return nil, pooledConnErr{err: silent.cause}
		}
		return nil, err
	}

	// Post-exchange connection disposition: if this was a fresh TCP AND
	// the server echoed FlagSingleConnect, promote the conn to the pool;
	// otherwise close it. When reused == true the connection is already in
	// the pool and stays there. settled is set only once the disposition
	// returned, so a panic inside it still closes the connection.
	if !reused {
		if keepOpen {
			c.storeConn(srv.Address, conn)
		} else {
			// refuse-by-default: guards sendReceive -- the TACACS+ reply is already read and validated; a close error on the non-reusable socket must not overturn the settled AAA answer or trigger aaa.ErrAuthRejected.
			if closeErr := conn.Close(); closeErr != nil {
				c.logger.Debug("TACACS+ close non-reusable connection",
					"server", srv.Address, "error", closeErr)
			}
		}
	}
	settled = true
	return reply, nil
}

// exchange writes pkt to conn and reads its reply, both in buf. It returns the
// decrypted reply body, a slice of buf that the caller MUST parse before it
// releases buf, and whether the server agreed to keep the connection for later
// sessions (RFC 8907 Section 4.3). It leaves conn open: the caller owns it.
//
// An error that wraps silenceError says the server did not answer.
func (c *TacacsClient) exchange(conn net.Conn, buf []byte, srv TacacsServer, pkt *Packet) (reply []byte, keepOpen bool, err error) {
	if deadlineErr := conn.SetDeadline(time.Now().Add(c.config.Timeout)); deadlineErr != nil {
		return nil, false, fmt.Errorf("set deadline: %w", deadlineErr)
	}

	// Marshal the full packet into the pool buffer -- header written into
	// buf[:hdrLen] and body encrypted in place via the self-aliased copy.
	wireLen, marshalErr := pkt.MarshalInto(buf, srv.Key)
	if marshalErr != nil {
		return nil, false, fmt.Errorf("marshal packet: %w", marshalErr)
	}
	written, writeErr := conn.Write(buf[:wireLen])
	if writeErr == nil {
		if written != wireLen {
			writeErr = io.ErrShortWrite
		}
	}
	if writeErr != nil {
		return nil, false, fmt.Errorf("write: %w", silenceError{writeErr})
	}

	// Read the response header into the same buffer (overwrites the
	// request bytes that have already been flushed to the socket).
	if _, readErr := io.ReadFull(conn, buf[:hdrLen]); readErr != nil {
		return nil, false, fmt.Errorf("read header: %w", silenceError{readErr})
	}
	respHdr, hdrErr := UnmarshalPacketHeader(buf[:hdrLen])
	if hdrErr != nil {
		return nil, false, fmt.Errorf("parse header: %w", hdrErr)
	}
	if err := validateResponseHeader(pkt.Header, respHdr); err != nil {
		return nil, false, err
	}

	// RFC 8907 Section 10.5.2: "the TACACS+ client MUST close the TCP session, and
	// process the response in the same way that a TAC_PLUS_AUTHEN_STATUS_FAIL
	// (authentication sessions) or TAC_PLUS_AUTHOR_STATUS_FAIL (authorization
	// sessions) was received" when the obfuscation state of a reply disagrees with
	// the configuration of the server it came from. Without this an off-path packet
	// carrying TAC_PLUS_UNENCRYPTED_FLAG authenticates a user with no proof of the
	// shared secret at all, because the client would simply skip de-obfuscation and
	// read the attacker's cleartext PASS.
	if unencrypted := respHdr.Flags&FlagUnencrypted != 0; unencrypted != (len(srv.Key) == 0) {
		return nil, false, errObfuscationMismatch
	}

	if respHdr.SessionID != pkt.Header.SessionID {
		return nil, false, fmt.Errorf("session ID mismatch: sent %x, got %x",
			pkt.Header.SessionID, respHdr.SessionID)
	}
	if respHdr.Length > maxBodyLen {
		return nil, false, ErrBodyTooBig
	}

	// Read the response body directly into the buffer slot immediately
	// after the header.
	bodyEnd := hdrLen + int(respHdr.Length)
	if _, bodyErr := io.ReadFull(conn, buf[hdrLen:bodyEnd]); bodyErr != nil {
		return nil, false, fmt.Errorf("read body: %w", silenceError{bodyErr})
	}

	// The obfuscation guard above already refused every reply whose flag disagrees
	// with the configuration, so a configured key means an obfuscated body.
	if len(srv.Key) > 0 {
		Encrypt(buf[hdrLen:bodyEnd], respHdr.SessionID, srv.Key, respHdr.Version, respHdr.SeqNo)
	}

	status, bodyErr := validateReplyBody(pkt.Header.Type, buf[hdrLen:bodyEnd])
	if bodyErr != nil {
		if textErr, ok := errors.AsType[replyTextError](bodyErr); ok {
			// Component lengths consumed the body, so status is known. Judge
			// status first: ERROR stays errServerFailure (RFC 8907 Section 4.4)
			// and an unknown status stays a status error.
			if statusErr := validateReplyStatus(pkt.Header.Type, status); statusErr != nil {
				clear(buf[hdrLen:bodyEnd])
				return nil, false, statusErr
			}
			// Leave buf[hdrLen:bodyEnd] intact for sendToChosen's grant check;
			// sendToChosen always wipes it before returning. Returning textErr
			// keeps trySend unsettled so the connection is closed and evicted.
			return nil, false, textErr
		}
		clear(buf[hdrLen:bodyEnd])
		// RFC 8907 Section 4.4: "Once all active sessions are completed,
		// then the connection MUST be closed." This client serializes them.
		return nil, false, bodyErr
	}
	if err := validateReplyStatus(pkt.Header.Type, status); err != nil {
		clear(buf[hdrLen:bodyEnd])
		return nil, false, err
	}
	return buf[hdrLen:bodyEnd], respHdr.Flags&FlagSingleConnect != 0, nil
}

// silenceError marks an error as the server not answering: the connection could
// not be made, or it failed or timed out before the whole reply arrived. It
// keeps the text of its cause.
type silenceError struct{ cause error }

func (e silenceError) Error() string { return e.cause.Error() }

func (e silenceError) Unwrap() error { return e.cause }

func validateResponseHeader(req, resp PacketHeader) error {
	if resp.Type != req.Type {
		return fmt.Errorf("type mismatch: sent %d, got %d", req.Type, resp.Type)
	}
	if resp.Version&0xF0 != req.Version&0xF0 {
		return fmt.Errorf("major version mismatch: sent %#x, got %#x", req.Version, resp.Version)
	}
	if resp.Version != req.Version {
		return fmt.Errorf("minor version mismatch: sent %#x, got %#x", req.Version, resp.Version)
	}
	expectedSeq := req.SeqNo + 1
	if resp.SeqNo != expectedSeq {
		return fmt.Errorf("sequence mismatch: want %d, got %d", expectedSeq, resp.SeqNo)
	}
	// RFC 8907 Section 4.1: "All other bits MUST be ignored when reading,
	// and SHOULD be set to zero when writing."
	return nil
}

func validateReplyStatus(kind, status uint8) error {
	// RFC 8907 Section 4.4: on ERROR "The client cannot apply the result,
	// and it MUST behave as if the server could not be connected to."
	switch kind {
	case typeAuthentication:
		switch status {
		case AuthenStatusPass, AuthenStatusFail, AuthenStatusRestart, AuthenStatusFollow:
			return nil
		case AuthenStatusError:
			return errServerFailure
		}
	case typeAuthorization:
		switch status {
		case AuthorStatusPassAdd, AuthorStatusPassRepl, AuthorStatusFail, AuthorStatusFollow:
			return nil
		case AuthorStatusError:
			return errServerFailure
		}
	case typeAccounting:
		if status == AcctStatusSuccess {
			return nil
		}
		if status == AcctStatusError {
			return errServerFailure
		}
	}
	return fmt.Errorf("invalid reply status %#x for packet type %d", status, kind)
}

var (
	errRequestInvalid      = errors.New("invalid TACACS+ request")
	errObfuscationMismatch = errors.New("TACACS+ reply obfuscation disagrees with server configuration")
	errServerFailure       = errors.New("TACACS+ server returned ERROR")
)

// pooledConnErr marks an error as coming from a reused pooled connection so
// sendReceive can choose to retry with a fresh dial. Never surfaces to
// callers outside this file.
type pooledConnErr struct{ err error }

func (e pooledConnErr) Error() string { return e.err.Error() }

func isPooledConnError(err error) bool {
	var p pooledConnErr
	return errors.As(err, &p)
}

// acquireConn returns a connection to srv.Address. When allowPool is true
// and the pool has a live connection, it is returned with reused=true; the
// caller should not dial or negotiate single-connect again. Otherwise a
// fresh TCP is dialed using srv.SourceAddress.
func (c *TacacsClient) acquireConn(srv TacacsServer, allowPool bool) (net.Conn, bool, error) {
	if allowPool {
		c.poolMu.Lock()
		if conn, ok := c.pool[srv.Address]; ok {
			c.poolMu.Unlock()
			return conn, true, nil
		}
		c.poolMu.Unlock()
	}
	conn, err := c.dialContext(context.Background(), srv)
	if err != nil {
		return nil, false, err
	}
	return conn, false, nil
}

// storeConn promotes a fresh connection to the pool. If another connection
// is already pooled (rare, from concurrent negotiations) the new one is
// stored and the prior one closed. If the client has already been Close()d
// (for example, a retry after a config-reload-triggered bundle swap), the
// fresh conn is closed instead of being stashed into an abandoned pool
// that nothing will drain.
func (c *TacacsClient) storeConn(address string, conn net.Conn) {
	c.poolMu.Lock()
	defer c.poolMu.Unlock()
	if c.closed {
		// refuse-by-default: guards Close -- client shutdown already closed the pool; discarding a post-close connection cannot change the settled AAA answer.
		if err := conn.Close(); err != nil {
			c.logger.Debug("TACACS+ discard post-close connection", "server", address, "error", err)
		}
		return
	}
	if prev, ok := c.pool[address]; ok && prev != conn {
		// refuse-by-default: guards acquireConn -- replacing a superseded pooled socket after a settled exchange; a close error on the evicted socket must not affect the settled AAA answer.
		if err := prev.Close(); err != nil {
			c.logger.Debug("TACACS+ replace pooled connection", "server", address, "error", err)
		}
	}
	c.pool[address] = conn
}

// closeAndEvict removes a pooled connection and closes it. trySend defers it
// for every exchange that did not settle: an error, local or from the server,
// or a panic's unwind, after which the connection may still be alive but
// cannot be trusted for subsequent sessions.
func (c *TacacsClient) closeAndEvict(address string, conn net.Conn) {
	c.poolMu.Lock()
	if pooled, ok := c.pool[address]; ok && pooled == conn {
		delete(c.pool, address)
	}
	c.poolMu.Unlock()
	// refuse-by-default: guards trySend -- evicting an already-failed or unwound connection; a close error must not mask the exchange error or alter AAA chain fallthrough.
	if err := conn.Close(); err != nil {
		c.logger.Debug("TACACS+ close on error", "server", address, "error", err)
	}
}

// parseServerSource parses and validates a TACACS+ server's outbound
// source-address. Unstated, unspecified, listener, invalid, and wrong-family
// values are refused with no fallback so no socket opens.
func parseServerSource(srv TacacsServer) (network.SourceAddress, error) {
	src, err := network.ParseSourceAddress(srv.SourceAddress)
	if err != nil {
		return network.SourceAddress{}, err
	}
	if src.IsListener() {
		return network.SourceAddress{}, fmt.Errorf("%w: source-address listener is not supported on TACACS+ servers", network.ErrListenerSourceUnresolved)
	}
	if err := network.CheckSourceFamily(src, srv.Address); err != nil {
		return network.SourceAddress{}, err
	}
	return src, nil
}

// dialTacacsContext is a test seam over RealDialer.DialContext.
var dialTacacsContext = defaultDialTacacsContext

func defaultDialTacacsContext(ctx context.Context, dialer *network.RealDialer, nw, address string) (net.Conn, error) {
	return dialer.DialContext(ctx, nw, address)
}

// dialContext creates a TCP connection to srv with the configured timeout,
// srv.SourceAddress, and srv.NetworkInstance. It ends early when ctx does. A
// failure to connect is a silenceError; an unstated or invalid source-address
// returns before dialing. Named network instances never fall back to default.
func (c *TacacsClient) dialContext(ctx context.Context, srv TacacsServer) (net.Conn, error) {
	src, err := parseServerSource(srv)
	if err != nil {
		return nil, err
	}
	dialer := &network.RealDialer{
		Timeout: c.config.Timeout,
		Device:  network.NormalizeDevice(srv.NetworkInstance),
	}
	if err := dialer.SetSourceAddress(src); err != nil {
		return nil, err
	}
	conn, err := dialTacacsContext(ctx, dialer, "tcp", srv.Address)
	if err != nil {
		return nil, silenceError{err}
	}
	return conn, nil
}

// randomSessionID generates a cryptographically random 4-byte session ID.
func randomSessionID() (uint32, error) {
	var buf [4]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint32(buf[:]), nil
}
