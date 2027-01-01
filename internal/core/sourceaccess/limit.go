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

// places counts the open connections of one listener. Safe for concurrent use.
type places struct {
	mu       sync.Mutex
	open     int
	bySource map[netip.Prefix]int
}

// sourceOf answers the prefix that src is counted under.
func sourceOf(src netip.Addr) netip.Prefix {
	src = src.Unmap().WithZone("")
	bits := src.BitLen()
	if src.Is6() {
		bits = 64
	}
	// Prefix fails only for an invalid address, whose zero Prefix is then the
	// one key for every connection with no readable source.
	prefix, _ := src.Prefix(bits) //nolint:errcheck // see above
	return prefix
}

// take claims a place for src. It answers the reason when there is none.
func (p *places) take(src netip.Addr) (reason string, taken bool) {
	source := sourceOf(src)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.open >= connectionsMax {
		return reasonFull, false
	}
	if p.bySource[source] >= connectionsPerSourceMax && !src.Unmap().IsLoopback() {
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
	source := sourceOf(src)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.open--
	p.bySource[source]--
	if p.bySource[source] == 0 {
		delete(p.bySource, source)
	}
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
