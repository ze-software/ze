// Design: docs/architecture/dns/server-harness.md -- the TCP connection cap
// Related: manager.go -- bind, bindDoT and bindDoH, which limit each listener

package dnsserver

import (
	"net"
	"time"

	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// The per-connection deadlines every TCP and DoT listener runs with. They are
// the miekg/dns defaults, passed at the call site so a changed library default
// cannot change Ze in silence. Together with the connection cap they bound
// what one client can hold: a connection that sends nothing is closed after
// tcpReadTimeout, and one that goes quiet between queries after tcpIdleTimeout.
const (
	tcpReadTimeout  = 2 * time.Second
	tcpWriteTimeout = 2 * time.Second
	tcpIdleTimeout  = 8 * time.Second
	// tcpQueriesMax is how many queries one connection may carry before the
	// server closes it, the miekg/dns default.
	tcpQueriesMax = 128
)

// limitConnections bounds the connections that ln holds open at once. Without a
// bound anybody could take the file descriptors that the DNS services share with
// the rest of the daemon. A connection past it is closed at once and counted, so
// its client retries elsewhere instead of timing out against a full server.
//
// Options.TCPConnMax asks for a bound of its own, for a service whose clients share
// one link, and gives one address a sixteenth of it. Zero takes the bound that
// every service listener has (sourceaccess.ServiceLimits).
func (m *Manager) limitConnections(ln net.Listener) net.Listener {
	if m.opts.TCPConnMax < 0 {
		panic("BUG: dnsserver: negative Options.TCPConnMax")
	}
	limits := sourceaccess.ServiceLimits()
	if m.opts.TCPConnMax > 0 {
		limits = sourceaccess.Limits{Max: m.opts.TCPConnMax, PerSource: max(m.opts.TCPConnMax/16, 1), PerAddress: true}
	}
	return sourceaccess.LimitListener(ln, limits, hmetrics().tcpConnRefused.Inc)
}
