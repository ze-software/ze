// Design: docs/research/l2tpv2-ze-integration.md -- RADIUS client transport
// Related: packet.go -- packet encode/decode
// Related: dict.go -- packet codes
// RFC: standards/rfc/short/rfc2865.md -- Request Authenticator (Section 4.1), retransmission (Section 2.5)
// RFC: standards/rfc/short/rfc2866.md -- Accounting-Request authenticator (Section 3)
// RFC: standards/rfc/short/rfc2869.md -- Message-Authenticator on a response (Section 5.14)
// RFC: standards/rfc/short/rfc3579.md -- Message-Authenticator signing (Section 3.2), attributes forbidden in accounting (Section 3.3), unsigned EAP answer discarded (Section 3.1)

package radius

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// Server holds configuration for a single RADIUS server.
type Server struct {
	Address   string // "host:port"
	SharedKey []byte // RADIUS shared secret (RFC 2865)
	// SourceAddress is the parsed outbound source-address for this server.
	// SourceAuto asks the operating system to choose (and omits NAS-IP-Address);
	// SourceAddr pins outbound packets to that IPv4 address (and sends it as
	// NAS-IP-Address).
	SourceAddress network.SourceAddress
	// SourceErr is non-nil when the server's configured source-address is
	// missing or unusable. Such a server stays in the configured list at
	// startup but never opens a socket and is never contacted.
	SourceErr error
	// AllowUnsignedResponse accepts an answer to an Access-Request that carries
	// no Message-Authenticator. It is the inverse of the per-server "require
	// Message-Authenticator" flag of draft-ietf-radext-deprecating-radius
	// Section 4.1, so the zero value is the secure one: a Server built without
	// the field discards unsigned answers. Only the config readers
	// (ExtractConfig, the l2tp authradius reader) set it, to true, when the
	// operator set require-message-authenticator false.
	AllowUnsignedResponse bool
	// ConfigPath is the config row of this server, such as
	// "system authentication radius server 192.0.2.1". The unsigned-answer
	// error builds its fix command from it. Empty for a caller with no config.
	ConfigPath string
	// NetworkInstance is the network instance whose VRF device sends packets
	// to this server ("default" or "" for the default network instance).
	NetworkInstance string
}

// ErrUnsignedResponse reports that a server answered an Access-Request only
// with datagrams carrying no Message-Authenticator, each discarded because the
// server's AllowUnsignedResponse is false. Exchange wraps it once every
// retry is spent, so a caller can tell this server from an unreachable one.
var ErrUnsignedResponse = errors.New("the answer carried no Message-Authenticator")

// unsignedLogInterval is the window in which one server's unsigned answers
// produce at most one warning (draft-ietf-radext-deprecating-radius
// Section 4.6, "with rate limits").
const unsignedLogInterval = 60 * time.Second

// unsignedLogState is the rate limiter of one server's unsigned-answer warning.
type unsignedLogState struct {
	last       time.Time // when the last warning was written
	suppressed uint64    // discards since then that wrote no warning
}

// ClientConfig holds configuration for the RADIUS client.
type ClientConfig struct {
	Servers       []Server
	Timeout       time.Duration // per-request timeout (default 3s)
	Retries       int           // retransmit count (default 3)
	SourceAddress net.IP        // bind outbound socket to this IP; nil = any
	Logger        *slog.Logger
	// Purpose is what this client's servers decide (aaa.PurposeLogin,
	// aaa.PurposeSubscriber), as show aaa servers names it. Empty for a client
	// that sends no Access-Request of its own, such as the accounting one.
	Purpose string
	// NASIdentifier names this device in the check of a server that is down. A
	// caller with a Purpose gives the name its own requests carry. Empty sends
	// "ze".
	NASIdentifier string
	// Clock times those checks; nil means the system clock.
	Clock clock.Clock
	// MonitorAccounting tracks silent accounting servers in this client's
	// ServerMonitor (asking down servers last, never skipping them) and
	// resets them after ServerCheckInterval without sending Access-Request
	// probes to an accounting port.
	MonitorAccounting bool
}

// socketKey identifies one UDP socket by normalized VRF device ("" for the
// default network instance) and outbound source address.
type socketKey struct {
	instance string
	source   network.SourceAddress
}

// listenUDPInDevice is a test seam over network.ListenUDPInDevice.
var listenUDPInDevice = network.ListenUDPInDevice

// deviceIndexInVRF is a test seam over vrfnet.DeviceIndex.
var deviceIndexInVRF = vrfnet.DeviceIndex

type vrfBindError struct {
	instance string
	cause    error
}

func (e vrfBindError) Error() string {
	return "radius: listen in network-instance " + e.instance + ": " + e.cause.Error()
}

func (e vrfBindError) Unwrap() []error {
	return []error{errServerSilent, e.cause}
}

// Client is a RADIUS UDP client with retransmit, failover, and one IPv4 UDP
// socket per distinct (network-instance, source-address) pair.
type Client struct {
	config  ClientConfig
	logger  *slog.Logger
	nextID  atomic.Uint32
	mu      sync.Mutex
	sockets map[socketKey]*clientSocket
	closed  bool
	done    chan struct{}
	wait    map[responseKey][]*responseWaiter
	// unsignedLog holds one limiter per server that sent an unsigned answer.
	// It is guarded by mu and bounded by the servers this client addresses,
	// because dispatchResponse reaches it only for a datagram a waiter matched.
	unsignedLog map[string]*unsignedLogState
	// servers holds which servers are down and checks those (silent_server.go).
	servers *aaa.ServerMonitor
	// monitorAccounting tracks silent accounting servers via ServerMonitor
	// when true (either set on ClientConfig or enabled via EnableAccountingMonitor).
	monitorAccounting atomic.Bool
}

// clientSocket owns one IPv4 UDP socket bound to source and its single reader
// goroutine. Close closes conn and waits for done.
type clientSocket struct {
	source     network.SourceAddress
	conn       *net.UDPConn
	writeToUDP func([]byte, *net.UDPAddr) (int, error)
	done       chan struct{}
	ifindex    int
	hasIfindex bool
}

type responseKey struct {
	socket *clientSocket
	server string
	id     uint8
}

type responseWaiter struct {
	key    responseKey
	sent   time.Time // zero until the first successful send of this packet
	sentAt time.Time // monitor clock at sent; zero when no send succeeded
	auth   [AuthenticatorLen]byte
	secret []byte
	ch     chan []byte
	// requireMessageAuthenticator is true only for an Access-Request to a
	// server whose flag is set: draft-ietf-radext-deprecating-radius
	// Section 4.6 says the flag "MUST NOT be consulted for responses to other
	// types of request packets", so an Accounting-Request waiter never has it.
	requireMessageAuthenticator bool
	// configPath is the server's config row (Server.ConfigPath), so the
	// discard warning can give the exact command that accepts this server.
	configPath string
	// unsignedDiscarded records that dispatchResponse discarded an answer to
	// this waiter for carrying no Message-Authenticator. Exchange reads it to
	// report ErrUnsignedResponse rather than an unreachable server.
	unsignedDiscarded atomic.Bool
	// unverified records that dispatchResponse discarded an answer to this
	// waiter that did not pass verification: another shared secret, or a
	// forgery. It only words the cause; the timers run on.
	unverified atomic.Bool
	// malformed records an answer Ze discarded because its attribute list does
	// not decode. It passed the Response Authenticator, so the shared secret is
	// the right one. It only words the cause; the timers run on.
	malformed atomic.Bool
}

// NewClient creates a RADIUS client. It opens one IPv4 UDP socket per distinct
// usable server source address and skips servers carrying SourceErr so they
// remain configured without being contacted.
func NewClient(cfg ClientConfig) (*Client, error) {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 3 * time.Second
	}
	if cfg.Retries == 0 {
		cfg.Retries = 3
	}

	c := &Client{
		config:      cfg,
		logger:      logger,
		sockets:     make(map[socketKey]*clientSocket),
		done:        make(chan struct{}),
		wait:        make(map[responseKey][]*responseWaiter),
		unsignedLog: make(map[string]*unsignedLogState),
	}
	c.monitorAccounting.Store(cfg.MonitorAccounting)

	if len(cfg.Servers) == 0 {
		src, err := c.defaultSource()
		if err != nil {
			return nil, err
		}
		if _, err := c.openSocketLocked(socketKey{source: src}); err != nil {
			return nil, err
		}
	} else {
		for _, srv := range cfg.Servers {
			if srv.SourceErr != nil {
				continue
			}
			src, err := c.effectiveSource(srv)
			if err != nil {
				c.closeAllSocketsLocked()
				return nil, err
			}
			key := socketKey{
				instance: network.NormalizeDevice(srv.NetworkInstance),
				source:   src,
			}
			if _, exists := c.sockets[key]; exists {
				continue
			}
			if _, err := c.openSocketLocked(key); err != nil {
				if key.instance != "" {
					// A named VRF device may be absent at startup; leave the socket
					// unopened so Exchange fails over cleanly without falling back
					// to the default instance.
					logger.Warn("radius: could not bind socket for network-instance; server will fail over until device exists",
						"code", doctorCodeAdminUnreachable,
						"server", srv.Address,
						"network-instance", key.instance,
						"error", err)
					continue
				}
				c.closeAllSocketsLocked()
				return nil, err
			}
		}
	}

	c.servers = c.newServerMonitor()
	return c, nil
}

func (c *Client) defaultSource() (network.SourceAddress, error) {
	if len(c.config.SourceAddress) == 0 {
		return network.SourceAddressAuto(), nil
	}
	addr, ok := netip.AddrFromSlice(c.config.SourceAddress)
	if !ok {
		return network.SourceAddress{}, fmt.Errorf("radius: invalid source-address %q", c.config.SourceAddress)
	}
	src, err := network.SourceAddressFromAddr(addr)
	if err != nil {
		return network.SourceAddress{}, fmt.Errorf("radius: %w", err)
	}
	return src, nil
}

func (c *Client) effectiveSource(srv Server) (network.SourceAddress, error) {
	if srv.SourceErr != nil {
		return network.SourceAddress{}, srv.SourceErr
	}
	if srv.SourceAddress.IsStated() {
		return srv.SourceAddress, nil
	}
	return c.defaultSource()
}

// openSocketLocked binds one udp4 socket for key and starts its reader
// goroutine. Caller MUST hold c.mu (or be inside NewClient before publication).
func (c *Client) openSocketLocked(key socketKey) (*clientSocket, error) {
	conn, err := listenUDPInDevice("udp4", key.source, key.instance)
	if err != nil {
		if key.instance != "" {
			return nil, vrfBindError{instance: key.instance, cause: err}
		}
		return nil, fmt.Errorf("radius: listen: %w", err)
	}
	sock := &clientSocket{
		source:     key.source,
		conn:       conn,
		writeToUDP: conn.WriteToUDP,
		done:       make(chan struct{}),
	}
	if key.instance != "" {
		if idx, idxErr := deviceIndexInVRF(key.instance); idxErr == nil && idx > 0 {
			sock.ifindex = idx
			sock.hasIfindex = true
		}
	}
	c.sockets[key] = sock
	go c.readLoop(sock)
	return sock, nil
}

// evictSocket removes sock from c.sockets if still current, closes it outside
// c.mu (readLoop/dispatchResponse acquire c.mu), and joins its reader.
func (c *Client) evictSocket(key socketKey, sock *clientSocket) {
	if sock == nil {
		return
	}
	c.mu.Lock()
	if c.sockets[key] != sock {
		c.mu.Unlock()
		return
	}
	delete(c.sockets, key)
	c.mu.Unlock()
	_ = sock.conn.Close() //nolint:errcheck // best-effort close of superseded VRF socket
	<-sock.done
}

// closeAllSocketsLocked closes every opened socket and joins its reader
// goroutine. Used only on NewClient error unwind before c is published.
func (c *Client) closeAllSocketsLocked() {
	dones := make([]chan struct{}, 0, len(c.sockets))
	for _, sock := range c.sockets {
		dones = append(dones, sock.done)
		//nolint:errcheck // best-effort unwind before NewClient returns the bind error
		sock.conn.Close()
	}
	for _, done := range dones {
		<-done
	}
}

func (c *Client) socketForServer(srv Server) (*clientSocket, network.SourceAddress, error) {
	src, err := c.effectiveSource(srv)
	if err != nil {
		return nil, network.SourceAddress{}, err
	}
	key := socketKey{
		instance: network.NormalizeDevice(srv.NetworkInstance),
		source:   src,
	}
	for {
		c.mu.Lock()
		if c.closed {
			c.mu.Unlock()
			return nil, network.SourceAddress{}, errors.New("radius: client closed")
		}
		sock, ok := c.sockets[key]
		if ok {
			if key.instance == "" {
				c.mu.Unlock()
				return sock, src, nil
			}
			if !sock.hasIfindex {
				c.mu.Unlock()
				return sock, src, nil
			}
			c.mu.Unlock()

			curIdx, idxErr := deviceIndexInVRF(key.instance)
			if idxErr == nil && curIdx == sock.ifindex {
				return sock, src, nil
			}
			c.evictSocket(key, sock)
			if idxErr != nil {
				return nil, network.SourceAddress{}, vrfBindError{instance: key.instance, cause: idxErr}
			}
			continue
		}
		sock, err := c.openSocketLocked(key)
		c.mu.Unlock()
		if err != nil {
			return nil, network.SourceAddress{}, err
		}
		return sock, src, nil
	}
}

// Close fences new requests, closes every UDP socket, and joins all answer
// readers and the server checks. Every concurrent/idempotent caller joins the
// same goroutines before returning.
func (c *Client) Close() error {
	defer c.servers.Close()
	c.mu.Lock()
	if c.closed {
		dones := make([]chan struct{}, 0, len(c.sockets))
		for _, sock := range c.sockets {
			dones = append(dones, sock.done)
		}
		c.mu.Unlock()
		for _, done := range dones {
			<-done
		}
		return nil
	}
	c.closed = true
	close(c.done)
	dones := make([]chan struct{}, 0, len(c.sockets))
	var errs []error
	for _, sock := range c.sockets {
		dones = append(dones, sock.done)
		if err := sock.conn.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	c.mu.Unlock()
	for _, done := range dones {
		<-done
	}
	return errors.Join(errs...)
}

// NextID returns the next RADIUS packet identifier (0-255 cycling).
func (c *Client) NextID() uint8 {
	return uint8(c.nextID.Add(1))
}

// Exchange sends a RADIUS request to a single server with retransmit.
// Returns the decoded response or error.
//
// RFC 2865 Section 5.2: User-Password attributes are XOR-encoded with
// the server's shared secret before sending. RFC 2866 Section 3:
// Accounting-Request authenticators are computed (not random). An
// Access-Request is signed with a Message-Authenticator under srv's secret
// (encodeRequest), and an unsigned answer to it is discarded unless srv's
// AllowUnsignedResponse is set (dispatchResponse).
func (c *Client) Exchange(ctx context.Context, pkt *Packet, srv Server) (*Packet, error) {
	resp, _, err := c.exchange(ctx, pkt, srv, nil)
	return resp, err
}

// EnableAccountingMonitor turns on ServerMonitor tracking and down-last
// ordering for Accounting-Request exchanges on this dedicated accounting client.
func (c *Client) EnableAccountingMonitor() {
	c.monitorAccounting.Store(true)
}

func (c *Client) exchange(ctx context.Context, pkt *Packet, srv Server, observe func(RequestWrite)) (*Packet, time.Time, error) {
	if srv.SourceErr != nil {
		return nil, time.Time{}, srv.SourceErr
	}
	secret, serverAddr := srv.SharedKey, srv.Address
	// RFC 2865 Section 3: "The secret MUST NOT be empty (length 0) since this
	// would allow packets to be trivially forged." Every RADIUS packet ze sends
	// leaves through here, so this is the one place that has to hold the rule.
	// ExtractConfig (config.go) refuses the empty secret when the operator's
	// configuration is read; this is the paired check at the socket.
	if len(secret) == 0 {
		return nil, time.Time{}, fmt.Errorf("radius: empty shared secret for %s", serverAddr)
	}
	sock, src, err := c.socketForServer(srv)
	if err != nil {
		return nil, time.Time{}, err
	}
	if srv.SourceAddress.IsStated() {
		pkt = packetForServer(pkt, srv.SourceAddress, c.nasIdentifier())
	}

	buf := Bufs.Get()
	defer Bufs.Put(buf)

	// The instant the client began trying to send this record. RFC 2866
	// Section 5.2 defines Acct-Delay-Time as "how many seconds the client has
	// been trying to send this record", so it is measured from here and not
	// from the event the record describes.
	firstAttempt := time.Now()

	// A record whose author held Acct-Delay-Time back carries no value for this
	// client to update, so it is replayed byte for byte the way an
	// Access-Request is. RFC 2866 Section 4.1 asks for the new Identifier only
	// "if Acct-Delay-Time is included in the attributes of an
	// Accounting-Request".
	stampsAcctDelayTime := pkt.Code == CodeAccountingReq && !pkt.OmitAcctDelayTime
	if stampsAcctDelayTime {
		setAcctDelayTime(pkt, 0)
	}

	n, requestAuth, err := encodeRequest(pkt, secret, buf)
	if err != nil {
		return nil, time.Time{}, err
	}

	addr, err := resolveRequestAddressForSource(ctx, serverAddr, src)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("radius: resolve %s: %w", serverAddr, c.lookupFailed(ctx, err, firstAttempt))
	}
	// draft-ietf-radext-deprecating-radius-10 Section 4.6: "This flag MUST NOT
	// be consulted for responses to other types of request packets."
	requireMessageAuthenticator := pkt.Code == CodeAccessRequest && !srv.AllowUnsignedResponse
	key := responseKey{socket: sock, server: addr.String(), id: pkt.Identifier}
	waiter := newResponseWaiter(key, requestAuth, secret, requireMessageAuthenticator, srv.ConfigPath)
	// A retry can replace the waiter, so cleanup reads the current pair.
	defer func() { c.unregisterWaiter(waiter.key, waiter) }()

	var firstSent time.Time
	var firstSentAt time.Time
	timeout := c.config.Timeout

retryLoop:
	for attempt := range c.config.Retries {
		if err := context.Cause(ctx); err != nil {
			return nil, firstSentAt, c.requestEnded(ctx,
				fmt.Errorf("radius: request to %s ended before it was sent: %w", serverAddr, err),
				firstSent, waiter.silence(srv))
		}

		// The two request codes want OPPOSITE things from this loop.
		//
		// RFC 2865 Section 2.5 governs an Access-Request: nothing about it
		// changes between attempts, so it is replayed byte for byte and the
		// server can still match the reply. TestAccessRequestRetransmitIsByte-
		// Identical holds that.
		//
		// RFC 2866 Section 4.1 governs an Accounting-Request: "if
		// Acct-Delay-Time is included in the attributes of an Accounting-Request
		// then the Acct-Delay-Time value will be updated when the packet is
		// retransmitted, changing the content of the Attributes field and
		// requiring a new Identifier and Request Authenticator." Section 3 makes
		// that authenticator an MD5 over the attributes, so it moves with them
		// by construction. A constant delay is not a shortcut around this: it
		// reports a number that is never true after the first attempt.
		if attempt > 0 && stampsAcctDelayTime {
			c.unregisterWaiter(waiter.key, waiter)
			setAcctDelayTime(pkt, time.Since(firstAttempt))
			pkt.Identifier = c.NextID()
			n, requestAuth, err = encodeRequest(pkt, secret, buf)
			if err != nil {
				return nil, firstSentAt, err
			}
			key.id = pkt.Identifier
			waiter = newResponseWaiter(key, requestAuth, secret, requireMessageAuthenticator, srv.ConfigPath)
		}

		writeErr := c.sendRequest(ctx, sock, buf[:n], addr, observe, waiter)
		if firstSent.IsZero() {
			if !waiter.sent.IsZero() {
				firstSent = waiter.sent
				firstSentAt = waiter.sentAt
			}
		}
		if writeErr != nil {
			_, transient := errors.AsType[retryableSend](writeErr)
			canRetry := transient && attempt+1 < c.config.Retries
			if !canRetry {
				if inst := network.NormalizeDevice(srv.NetworkInstance); inst != "" {
					c.evictSocket(socketKey{instance: inst, source: src}, sock)
				}
				if !firstSent.IsZero() {
					// A prior send already waited a full interval for an answer.
					writeErr = waitedError{error: writeErr, silence: waiter.silence(srv)}
				}
				return nil, firstSentAt, fmt.Errorf("radius: write to %s: %w", serverAddr, writeErr)
			}
		}

		// Until the first successful send, dispatchResponse cannot find
		// this waiter. A late answer to an earlier send still counts.
		timer := time.NewTimer(timeout)
		for {
			select {
			case data := <-waiter.ch:
				resp, decErr := Decode(data)
				if decErr != nil {
					waiter.malformed.Store(true)
					c.logger.Warn("radius: decode response failed",
						"server", serverAddr, "error", decErr)
					continue
				}
				// RFC 2866 Section 4.2 gives an Accounting-Response Code 5
				// and says invalid packets are silently discarded. Keep this
				// request's wait and timer active after a wrong-kind reply.
				if pkt.Code == CodeAccountingReq && resp.Code != CodeAccountingResp {
					continue
				}
				stopTimer(timer)
				return resp, firstSentAt, nil
			case <-timer.C:
				// Retry with exponential backoff.
				timeout *= 2
				continue retryLoop
			case <-ctx.Done():
				stopTimer(timer)
				return nil, firstSentAt, c.requestEnded(ctx,
					fmt.Errorf("radius: request to %s ended before it answered: %w", serverAddr, context.Cause(ctx)),
					firstSent, waiter.silence(srv))
			case <-c.done:
				stopTimer(timer)
				return nil, firstSentAt, fmt.Errorf("radius: client closed before %s answered", serverAddr)
			}
		}
	}

	silence := waiter.silence(srv)
	if errors.Is(silence, ErrUnsignedResponse) {
		return nil, firstSentAt, fmt.Errorf("radius: %w", silence)
	}
	return nil, firstSentAt, fmt.Errorf("radius: all %d retries exhausted for %s: %w", c.config.Retries, serverAddr, silence)
}

// packetForServer returns a shallow copy of pkt with per-server NAS identity
// attributes applied for src. A concrete IPv4 source sends NAS-IP-Address;
// auto sends no NAS-IP-Address and always sends NAS-Identifier (RFC 2865
// Section 4.1, RFC 2866 Section 4.1).
func packetForServer(pkt *Packet, src network.SourceAddress, nasID string) *Packet {
	if !src.IsStated() {
		return pkt
	}
	if pkt.Code != CodeAccessRequest && pkt.Code != CodeAccountingReq {
		return pkt
	}
	attrs := make([]Attr, 0, len(pkt.Attrs)+2)
	hasNASID := false
	for _, a := range pkt.Attrs {
		if a.Type == AttrNASIPAddress {
			continue
		}
		if a.Type == AttrNASIdentifier {
			hasNASID = true
		}
		attrs = append(attrs, a)
	}
	if src.IsAddr() {
		unmapped := src.Addr().Unmap()
		if unmapped.Is4() {
			attrs = append(attrs, Attr{Type: AttrNASIPAddress, Value: unmapped.AsSlice()})
		}
	}
	if !hasNASID && src.IsAuto() {
		attrs = AppendTextAttr(attrs, AttrNASIdentifier, nasID)
	}
	copied := *pkt
	copied.Attrs = attrs
	return &copied
}

// unsignedResponseError names the server whose only answers were unsigned,
// why they were dropped, and the two fixes: a server that signs, or the leaf
// that accepts a legacy server. The caller adds the package name.
func unsignedResponseError(srv Server) error {
	return fmt.Errorf("server %s: %w, so Ze discarded it (BlastRADIUS, CVE-2024-3596); %s",
		srv.Address, ErrUnsignedResponse, unsignedResponseFix(srv.ConfigPath))
}

// unsignedResponseFix answers the two fixes for a server that answers
// unsigned, with the exact command for its config row. The error and the
// rate-limited discard warning both carry it.
func unsignedResponseFix(configPath string) string {
	row := configPath
	if row == "" {
		row = "<this server's config row>"
	}
	return "configure the server to sign its answers, or accept a legacy server with " +
		"'set " + row + " require-message-authenticator false'"
}

// encodeRequest writes the packet into buf and returns its length and the
// Request Authenticator the reply will be verified against.
//
// An Accounting-Request's authenticator is DERIVED from the bytes rather than
// carried in the packet: RFC 2866 Section 3 computes it over "the Code +
// Identifier + Length + 16 zero octets + request attributes + shared secret",
// so it has to be recomputed whenever any attribute changes.
//
// The Message-Authenticator is signed here, after the encode and before that
// derivation, because RFC 3579 Section 3.2 hashes "the entire Access-Request
// packet, including Type, ID, Length and Authenticator": there is no packet to
// hash until the attributes are laid out. The same section adds that the value
// "is calculated and inserted in the packet before the Response Authenticator
// is calculated", which is the order the two steps run in below.
func encodeRequest(pkt *Packet, secret, buf []byte) (int, [AuthenticatorLen]byte, error) {
	// RFC 3579 Section 3.3: "The EAP-Message and Message-Authenticator
	// attributes specified in this document MUST NOT be present in an
	// Accounting-Request." Every RADIUS packet ze sends leaves through
	// Exchange, so this is the one place that has to hold the rule, and it
	// refuses rather than stripping: a caller that built one of these into an
	// accounting record wants the record it built or an error, never a quietly
	// different record.
	if pkt.Code == CodeAccountingReq {
		for _, a := range pkt.Attrs {
			if a.Type == AttrEAPMessage || a.Type == AttrMessageAuthenticator {
				return 0, [AuthenticatorLen]byte{}, fmt.Errorf(
					"radius: attribute %d is forbidden in an Accounting-Request (RFC 3579 Section 3.3)", a.Type)
			}
		}
	}

	// RFC 3579 Section 3.3 Note 1: "An Access-Request that contains either a
	// User-Password or CHAP-Password or ARAP-Password or one or more
	// EAP-Message attributes MUST NOT contain more than one type of those four
	// attributes." RFC 2865 Section 4.1 states the User-Password/CHAP-Password
	// half on its own, and the authenticator's `credential` selects rather than
	// appends, so this is the paired check at the socket: a builder that ever
	// appended two would be caught here rather than by a permissive server.
	//
	// ARAP-Password is named by its type alone (credentialTypeARAPPassword):
	// Ze builds no ARAP attribute, which RFC 2869 Section 1.1 requires of a NAS
	// that cannot offer the service, but a caller-supplied one is still refused.
	if pkt.Code == CodeAccessRequest {
		if err := oneCredentialType(pkt); err != nil {
			return 0, [AuthenticatorLen]byte{}, err
		}
		// RFC 2869 Section 5.14: "There MUST NOT be more than one
		// Message-Authenticator attribute in a packet." encodeRequest adds the
		// one an Access-Request carries, so a caller-supplied one would be a
		// second.
		for _, a := range pkt.Attrs {
			if a.Type == AttrMessageAuthenticator {
				return 0, [AuthenticatorLen]byte{}, errors.New(
					"radius: the caller supplied a Message-Authenticator; Ze adds the Access-Request's own, " +
						"and RFC 2869 Section 5.14 forbids more than one")
			}
		}
	}

	wirePkt, err := prepareWirePacket(pkt, secret)
	if err != nil {
		return 0, [AuthenticatorLen]byte{}, err
	}
	n, err := wirePkt.EncodeTo(buf, 0)
	if err != nil {
		return 0, [AuthenticatorLen]byte{}, fmt.Errorf("radius: encode: %w", err)
	}
	if pkt.Code == CodeAccessRequest {
		// draft-ietf-radext-deprecating-radius-10 Section 4.2: "Clients MUST add
		// Message-Authenticator to all Access-Request packets." The same section:
		// "This behavior MUST NOT be configurable." and "The
		// Message-Authenticator SHOULD be the first attribute in all
		// Access-Request packets."
		n, err = insertMessageAuthenticatorFirst(buf, n)
		if err != nil {
			return 0, [AuthenticatorLen]byte{}, err
		}
	}

	signed, err := SignMessageAuthenticator(buf, n, secret)
	if err != nil {
		return 0, [AuthenticatorLen]byte{}, err
	}
	// RFC 3579 Section 3.1: "the Message-Authenticator attribute MUST be used
	// to protect all Access-Request, Access-Challenge, Access-Accept, and
	// Access-Reject packets containing an EAP-Message attribute." Every
	// Access-Request is signed above, so this is the paired check at the
	// socket: no other request code can put an unprotected EAP packet on the wire.
	if !signed && carriesEAPMessage(pkt) {
		return 0, [AuthenticatorLen]byte{}, errors.New(
			"radius: an EAP-Message packet needs a Message-Authenticator (RFC 3579 Section 3.1)")
	}

	if pkt.Code != CodeAccountingReq {
		return n, pkt.Authenticator, nil
	}
	auth := AccountingRequestAuth(buf, n, secret)
	copy(buf[4:4+AuthenticatorLen], auth[:])
	return n, auth, nil
}

// insertMessageAuthenticatorFirst moves the attributes of the encoded packet in
// buf[:length] up by eighteen octets and writes a Message-Authenticator
// placeholder (sixteen zero octets) in front of them, then rewrites Length. It
// returns the new length. SignMessageAuthenticator fills the value afterwards.
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|  Code (1)     |  Identifier   |            Length             |  0..3
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|              Request Authenticator (16 octets)                |  4..19
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|   Type = 80   |  Length = 18  |  Message-Authenticator ...    |  20..37
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|  Remaining attributes ...                                     |  38..Length-1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// The move is in place inside the caller's pooled buffer, so no attribute is
// copied out of it.
func insertMessageAuthenticatorFirst(buf []byte, length int) (int, error) {
	const attrLen = 2 + AuthenticatorLen
	total := length + attrLen
	if total > MaxPacketLen {
		return 0, errors.New("radius: packet exceeds 4096 bytes once the Message-Authenticator is added")
	}
	if total > len(buf) {
		return 0, fmt.Errorf("radius: a %d-octet buffer cannot hold a %d-octet packet", len(buf), total)
	}
	copy(buf[HeaderLen+attrLen:total], buf[HeaderLen:length])
	buf[HeaderLen] = AttrMessageAuthenticator
	buf[HeaderLen+1] = attrLen
	clear(buf[HeaderLen+2 : HeaderLen+attrLen])
	binary.BigEndian.PutUint16(buf[2:4], uint16(total))
	return total, nil
}

// carriesEAPMessage reports whether the packet encapsulates an EAP packet.
func carriesEAPMessage(pkt *Packet) bool {
	for _, a := range pkt.Attrs {
		if a.Type == AttrEAPMessage {
			return true
		}
	}
	return false
}

// credentialTypeARAPPassword is the RFC 2869 Section 5.4 type of
// ARAP-Password. It is an unexported literal here, and never an Attr constant
// in dict.go, because RFC 2869 Section 1.1 forbids a NAS that cannot offer ARAP
// from implementing the ARAP attributes (rfc2869_unoffered_service_attributes_test.go
// holds dict.go to that). Recognizing the type in order to refuse a pair
// implements no ARAP service.
const credentialTypeARAPPassword uint8 = 70

// oneCredentialType refuses an Access-Request carrying more than one of the
// credential types RFC 3579 Section 3.3 Note 1 makes exclusive.
//
// All four types the note names are in the set. Ze builds three of them; the
// fourth, ARAP-Password, reaches here only from a caller of Client.Exchange
// that supplied the attribute. The error names both offenders so the builder
// that appended rather than selected is identifiable from the log.
func oneCredentialType(pkt *Packet) error {
	// RFC 3579 Section 3.3 Note 1: "An Access-Request that contains either a
	// User-Password or CHAP-Password or ARAP-Password or one or more
	// EAP-Message attributes MUST NOT contain more than one type of those four
	// attributes."
	names := map[uint8]string{
		AttrUserPassword:           "User-Password",
		AttrCHAPPassword:           "CHAP-Password",
		credentialTypeARAPPassword: "ARAP-Password",
		AttrEAPMessage:             "EAP-Message",
	}
	found := ""
	for _, a := range pkt.Attrs {
		name, credential := names[a.Type]
		if !credential {
			continue
		}
		if found == "" {
			found = name
			continue
		}
		if found != name {
			return fmt.Errorf(
				"radius: an Access-Request carries %s beside %s; RFC 3579 Section 3.3 Note 1 permits one credential type",
				name, found)
		}
	}
	return nil
}

// setAcctDelayTime records how long the client has been trying to send this
// record, replacing any value already present rather than appending a second
// one: RFC 2866 Section 5.13 gives Acct-Delay-Time a count of 0-1.
//
// A sub-second elapsed time is zero seconds, which is the truth on the first
// attempt and is why the attribute is written before the first send as well as
// before each retransmission. What would be false is leaving that zero in place
// on a later attempt.
func setAcctDelayTime(pkt *Packet, elapsed time.Duration) {
	seconds := uint32(0)
	if elapsed > 0 {
		seconds = uint32(elapsed / time.Second)
	}
	value := AttrUint32(seconds)
	for index := range pkt.Attrs {
		if pkt.Attrs[index].Type == AttrAcctDelayTime {
			pkt.Attrs[index].Value = value
			return
		}
	}
	pkt.Attrs = append(pkt.Attrs, Attr{Type: AttrAcctDelayTime, Value: value})
}

// readLoop is one socket's answer reader: one goroutine per clientSocket,
// started by openSocketLocked and ended by Close, which closes sock.conn and
// waits for sock.done. The reading is the read task (readAnswers), entered
// again after a contained panic, so a Ze defect met in one answer drops that
// answer and never stops the client hearing its servers.
func (c *Client) readLoop(sock *clientSocket) {
	defer close(sock.done)
	buf := make([]byte, MaxPacketLen)
	for c.readAnswers(sock, buf) {
		// The pass ended on a contained panic; the next one reads on.
	}
}

// readAnswers is the read task: it dispatches answers until sock.conn closes,
// answering false, or until a panic ends the pass, answering true. The answer
// being dispatched is then lost, as a silently discarded packet is, and its
// waiter retransmits on its timer. dispatchResponse holds c.mu only under defer,
// so the unwind leaves it free.
func (c *Client) readAnswers(sock *clientSocket, buf []byte) (again bool) {
	var server string // the server whose answer is being dispatched
	describe := func() taskguard.Context {
		return taskguard.Context{Unit: "answer from server " + server}
	}
	// RFC 2865 Section 1.2: "The implementation SHOULD provide the capability of
	// logging the error, including the contents of the silently discarded packet,
	// and SHOULD record the event in a statistics counter." The guard logs the
	// panic and counts it in ze_task_panics_total.
	defer readTask.Contain(describe, func(*taskguard.Panic) { again = true })

	for {
		n, from, err := sock.conn.ReadFromUDP(buf)
		// refuse-by-default: guards Client.readLoop -- socket close ends the reader goroutine.
		if err != nil {
			return false
		}
		if n < MinPacketLen {
			continue
		}
		pktLen := int(binary.BigEndian.Uint16(buf[2:4]))
		if pktLen < MinPacketLen || pktLen > n || pktLen > MaxPacketLen {
			continue
		}
		server = from.String()
		c.dispatchResponse(responseKey{socket: sock, server: server, id: buf[1]}, buf[:pktLen])
	}
}

func newResponseWaiter(key responseKey, auth [AuthenticatorLen]byte, secret []byte,
	requireMessageAuthenticator bool, configPath string,
) *responseWaiter {
	return &responseWaiter{
		key:    key,
		auth:   auth,
		secret: secret,
		ch:     make(chan []byte, 4),

		requireMessageAuthenticator: requireMessageAuthenticator,
		configPath:                  configPath,
	}
}

// publishWaiterLocked makes the first successful send visible to the reader.
// The caller MUST hold c.mu and MUST unregister the waiter when finished.
func (c *Client) publishWaiterLocked(w *responseWaiter) {
	w.sent = time.Now()
	if c.servers != nil {
		w.sentAt = c.servers.Now()
	}
	c.wait[w.key] = append(c.wait[w.key], w)
}

// unregisterWaiter MUST follow publishWaiterLocked and is safe for a packet
// that never left the socket.
func (c *Client) unregisterWaiter(key responseKey, waiter *responseWaiter) {
	c.mu.Lock()
	defer c.mu.Unlock()
	waits := c.wait[key]
	for i, w := range waits {
		if w == waiter {
			waits = append(waits[:i], waits[i+1:]...)
			break
		}
	}
	if len(waits) == 0 {
		delete(c.wait, key)
		return
	}
	c.wait[key] = waits
}

func (c *Client) dispatchResponse(key responseKey, data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	waits := c.wait[key]
	judged := false // a waiter gave the datagram a verdict of its own
	for _, w := range waits {
		// draft-ietf-radext-deprecating-radius-10 Section 4.6: "Response packets
		// which do not contain Message-Authenticator MUST be silently discarded.
		// This check MUST be done before the Response Authenticator or Message-
		// Authenticator has been verified."
		//
		// The discard touches neither w.ch nor the waiter's timer. The same
		// section: "any retransmission timers MUST NOT be modified as a result of
		// receiving a packet which is silently discarded."
		//
		// A datagram whose attribute list does not walk is not judged here: the
		// checks below discard it as malformed, so it is never accepted.
		if w.requireMessageAuthenticator {
			if _, present, walks := messageAuthenticatorValueOffset(data); walks && !present {
				w.unsignedDiscarded.Store(true)
				// RFC 3579 Section 3.1: an unsigned EAP answer keeps its own count.
				if datagramCarriesAttr(data, AttrEAPMessage) {
					countUnsignedEAPDiscard()
				}
				c.discardUnsignedResponse(key.server, w.configPath)
				judged = true
				continue
			}
		}
		if !VerifyResponseAuth(data, w.auth, w.secret) {
			w.unverified.Store(true)
			continue
		}
		// RFC 2869 Section 5.14: "A RADIUS Client receiving an Access-Accept,
		// Access-Reject or Access-Challenge with a Message-Authenticator
		// Attribute present MUST calculate the correct value of the
		// Message-Authenticator and silently discard the packet if it does not
		// match the value sent."
		//
		// RFC 3579 Section 3.1: the same verdict discards an EAP-bearing
		// answer that carries no Message-Authenticator, counted on
		// ze_radius_unsigned_eap_discards_total.
		verdict := verifyResponseMessageAuthenticator(data, w.auth, w.secret)
		if verdict == responseIntegrityUnsignedEAP {
			countUnsignedEAPDiscard()
		}
		if verdict != responseIntegrityAccepted {
			c.logger.Warn("radius: discarding the answer", "server", key.server, "reason", verdict.String())
			w.noteDiscard(verdict)
			judged = true
			continue
		}
		copyData := make([]byte, len(data))
		copy(copyData, data)
		select {
		case w.ch <- copyData:
		default:
		}
		return
	}
	if len(waits) > 0 && !judged {
		c.logger.Warn("radius: bad response authenticator, discarding", "server", key.server)
	}
}

// discardUnsignedResponse counts one unsigned answer from server and warns at
// most once per unsignedLogInterval for that server, reporting in the next
// warning how many it suppressed. The warning carries the exact command for
// configPath, the server's config row. The caller MUST hold c.mu.
//
// draft-ietf-radext-deprecating-radius-10 Section 4.6: "The client SHOULD log
// the fact that the packet was discarded (with rate limits)".
func (c *Client) discardUnsignedResponse(server, configPath string) {
	countUnsignedResponseDiscard(server)
	state := c.unsignedLog[server]
	if state == nil {
		state = &unsignedLogState{}
		c.unsignedLog[server] = state
	}
	now := time.Now()
	if !state.last.IsZero() && now.Sub(state.last) < unsignedLogInterval {
		state.suppressed++
		return
	}
	c.logger.Warn("radius: discarding an answer without Message-Authenticator (BlastRADIUS, CVE-2024-3596)",
		"server", server,
		"suppressed", state.suppressed,
		"fix", unsignedResponseFix(configPath))
	state.last = now
	state.suppressed = 0
}

func stopTimer(timer *time.Timer) {
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
}

// prepareWirePacket returns a copy of pkt with User-Password attributes
// XOR-encoded per RFC 2865 Section 5.2. The original packet is not modified
// so failover to a different server (different secret) re-encodes correctly.
// A password no User-Password can carry answers ErrUserPasswordTooLong.
func prepareWirePacket(pkt *Packet, secret []byte) (*Packet, error) {
	hasUserPassword := false
	for _, a := range pkt.Attrs {
		if a.Type == AttrUserPassword {
			hasUserPassword = true
			break
		}
	}
	if !hasUserPassword {
		return pkt, nil
	}

	encoded := make([]Attr, len(pkt.Attrs))
	copy(encoded, pkt.Attrs)
	for i := range encoded {
		if encoded[i].Type == AttrUserPassword {
			hidden, err := EncodeUserPassword(encoded[i].Value, secret, pkt.Authenticator)
			if err != nil {
				return nil, err
			}
			encoded[i].Value = hidden
		}
	}
	return &Packet{
		Code:          pkt.Code,
		Identifier:    pkt.Identifier,
		Authenticator: pkt.Authenticator,
		Attrs:         encoded,
	}, nil
}

// SendToServers sends a request to RADIUS servers in failover order: the
// configured order, with a server that is down tried last (route). Returns the
// first successful response, or a serverFailures error naming every server and
// why its answer was not used.
func (c *Client) SendToServers(ctx context.Context, pkt *Packet) (*Packet, error) {
	return c.sendToServers(ctx, pkt, nil)
}

func (c *Client) sendToServers(ctx context.Context, pkt *Packet, observe func(RequestWrite)) (*Packet, error) {
	resp, _, err := c.askChosen(ctx, pkt, aaa.AnyServer, "", observe)
	return resp, err
}

// askChosen sends pkt to each server choice and issuer allow (route) until one
// gives a usable answer, and returns that answer with the server's address. The
// error names the servers choice left out too, each with aaa.ErrServerDown.
func (c *Client) askChosen(ctx context.Context, pkt *Packet, choice aaa.ServerChoice, issuer string, observe func(RequestWrite)) (*Packet, string, error) {
	order, skipped := c.route(pkt, choice, issuer)
	var failures serverFailures
	for i, srv := range order {
		pkt.Identifier = c.NextID()

		// RFC 2865 Section 4.1: "The Request Authenticator value MUST be changed
		// each time a new Identifier is used."
		// RFC 2865 Section 2.5: "If any attributes have changed, you MUST use a
		// new Request Authenticator and ID."
		//
		// Failover is not a retransmission: the next server gets a new Identifier
		// on the line above, and the User-Password is re-encoded under that
		// server's own secret, so both sentences apply. prepareWirePacket reads
		// this field inside Exchange, so writing it here also re-derives the
		// User-Password keystream, which is MD5(secret + Request Authenticator).
		auth, err := RandomAuthenticator()
		if err != nil {
			return nil, "", err
		}
		pkt.Authenticator = auth

		// Budget the parent deadline across remaining accounting servers so a
		// silent earlier server cannot exhaust acctRecordBound alone. The last
		// server keeps the full remaining parent context.
		srvCtx := ctx
		var srvCancel context.CancelFunc
		if pkt.Code == CodeAccountingReq {
			if deadline, ok := ctx.Deadline(); ok {
				if left := len(order) - i; left > 1 {
					if remaining := time.Until(deadline); remaining > 0 {
						slice := remaining / time.Duration(left)
						srvCtx, srvCancel = context.WithTimeout(
							context.WithValue(ctx, acctSliceBudgetKey{}, slice),
							slice,
						)
					}
				}
			}
		}

		started := c.servers.Now()
		resp, firstSentAt, err := c.exchange(srvCtx, pkt, srv, observe)
		if srvCancel != nil {
			srvCancel()
		}
		if errors.Is(err, ErrUserPasswordTooLong) {
			return nil, "", err // no server can be sent it, and none was asked
		}
		if pkt.Code == CodeAccessRequest || (pkt.Code == CodeAccountingReq && c.monitorAccounting.Load()) {
			if !firstSentAt.IsZero() {
				started = firstSentAt
			}
			c.noteResult(srv.Address, started, err)
		}
		choice.NoteAsked(srv.Address, err)
		if err != nil {
			c.logger.Warn("radius: no usable answer from server, trying the next",
				"server", srv.Address, "error", err)
			failures = append(failures, err)
			// A request whose context ended cannot be answered by the next
			// server either; trying it would only repeat this cause.
			if ctx.Err() != nil {
				break
			}
			continue
		}
		return resp, srv.Address, nil
	}
	for _, srv := range skipped {
		failures = append(failures, fmt.Errorf("radius: %s: %w", srv.Address, aaa.ErrServerDown))
	}
	if len(failures) == 0 {
		if len(c.config.Servers) > 0 {
			return nil, "", errors.New("radius: this login already asked every server")
		}
		return nil, "", errors.New("radius: no server is configured, so the request was not sent")
	}
	return nil, "", failures
}

// serverFailures is the error of a SendToServers call in which no server gave
// a usable answer: one Exchange error per server tried, in order. A failure
// that involved the server names it with its cause (a timeout, a send failure,
// the request's context ending while it waited, an answer discarded as
// unsigned with the command that accepts it); a failure inside Ze before the
// datagram left (encoding, a client already closed) names the cause alone.
// The joined text tells the operator why, which "all servers unreachable" did
// not when the servers did answer. Unwrap keeps errors.Is(err, ErrUnsignedResponse) true.
type serverFailures []error

func (f serverFailures) Error() string {
	var tb textbuf.Buffer
	tb.Str("radius: no configured server gave a usable answer: ")
	for i, err := range f {
		if i > 0 {
			tb.Str("; ")
		}
		tb.Err(err)
	}
	return tb.String()
}

func (f serverFailures) Unwrap() []error { return f }
