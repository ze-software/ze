// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: listener.go -- Accept, which takes a place for each connection

package sourceaccess

import (
	"io"
	"net"
	"net/netip"
	"sync"
)

// The connections one service listener holds open at once. A connection costs a
// file descriptor and a goroutine before its sender logs in, and every service of
// the daemon shares one descriptor limit with BGP and the CLI. A connection past
// a limit is closed at once, so its client can tell.
const (
	// connectionsMax bounds a listener.
	connectionsMax = 4096
	// connectionsPerSourceMax bounds one source, so that one host cannot take a
	// listener's every place. A source is one IPv4 address or one IPv6 /64, which
	// is what one site gets. Loopback has no such limit: a reverse proxy on this
	// router carries all its clients from there.
	connectionsPerSourceMax = 256
)

// The reasons a limit reports to Counters.Report.
const (
	reasonFull      = "full"
	reasonPerSource = "per-source"
)

// Limits are the connections one listener holds open at once.
type Limits struct {
	// Max bounds the listener, and PerSource one source. Loopback is bound by Max
	// alone.
	Max, PerSource int
	// PerAddress counts each IPv6 address as a source of its own. It is for a
	// service whose clients share one link, and so one /64.
	PerAddress bool
}

// ServiceLimits are the limits of a listener that NewListener makes.
func ServiceLimits() Limits {
	return Limits{Max: connectionsMax, PerSource: connectionsPerSourceMax}
}

// places counts the open connections of one listener. Safe for concurrent use.
type places struct {
	limits   Limits
	mu       sync.Mutex
	open     int
	bySource map[netip.Prefix]int
}

// sourceOf answers the prefix that src is counted under.
func (p *places) sourceOf(src netip.Addr) netip.Prefix {
	src = src.Unmap().WithZone("")
	bits := src.BitLen()
	if src.Is6() && !p.limits.PerAddress {
		bits = 64
	}
	// Prefix fails only for an invalid address, whose zero Prefix is then the
	// one key for every connection with no readable source.
	prefix, _ := src.Prefix(bits) //nolint:errcheck // see above
	return prefix
}

// take claims a place for src. It answers the reason when there is none.
func (p *places) take(src netip.Addr) (reason string, taken bool) {
	source := p.sourceOf(src)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.open >= p.limits.Max {
		return reasonFull, false
	}
	if p.bySource[source] >= p.limits.PerSource && !src.Unmap().IsLoopback() {
		return reasonPerSource, false
	}
	if p.bySource == nil {
		p.bySource = make(map[netip.Prefix]int)
	}
	p.open++
	p.bySource[source]++
	return "", true
}

// give returns the place that take claimed for src.
func (p *places) give(src netip.Addr) {
	source := p.sourceOf(src)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.open--
	p.bySource[source]--
	if p.bySource[source] == 0 {
		delete(p.bySource, source)
	}
}

// LimitListener answers socket with limits on its open connections. A connection
// past one is closed at once, and refused is called for it. It checks no source
// list, for a service that checks one for each request.
func LimitListener(socket net.Listener, limits Limits, refused func()) net.Listener {
	return &limitedListener{Listener: socket, places: &places{limits: limits}, refused: refused}
}

type limitedListener struct {
	net.Listener
	places  *places
	refused func()
}

// Accept waits for a connection that finds a place, or for a listener error.
func (l *limitedListener) Accept() (net.Conn, error) {
	// Closing the listener ends the loop even while every connection is refused.
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		src := peerAddr(conn)
		if _, taken := l.places.take(src); taken {
			return &placedConn{Conn: conn, give: sync.OnceFunc(func() { l.places.give(src) })}, nil
		}
		l.refused()
		_ = conn.Close() //nolint:errcheck // The refused connection cannot be reused.
	}
}

// peerAddr answers the source of a TCP connection, or the zero address when it
// cannot be read. Every policy refuses the zero address, and the limits count
// every connection that has it as one source.
func peerAddr(conn net.Conn) netip.Addr {
	peer, ok := conn.RemoteAddr().(*net.TCPAddr)
	// refuse-by-default: guards Counters.Admit -- a policy refuses the zero address, so a source nobody can read is admitted nowhere
	if !ok {
		return netip.Addr{}
	}
	if peer == nil {
		return netip.Addr{}
	}
	return peer.AddrPort().Addr()
}

// placedConn gives its place back on the first Close.
type placedConn struct {
	net.Conn
	give func()
}

// Close closes the connection and frees its place.
func (c *placedConn) Close() error {
	err := c.Conn.Close()
	c.give()
	return err
}

// ReadFrom keeps the kernel copy that the wrapped connection has for a file.
func (c *placedConn) ReadFrom(r io.Reader) (int64, error) { return io.Copy(c.Conn, r) }
