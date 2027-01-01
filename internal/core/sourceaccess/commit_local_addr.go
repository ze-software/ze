// Design: docs/architecture/config/yang-config-design.md -- Management commit lockout guard
// Related: commit_guard.go -- CommitOrigin, which carries the address

package sourceaccess

import (
	"context"
	"net"
	"net/http"
)

// WithLocalAddr returns a copy of o with the address and port of this router that the session
// is connected to, as its socket gives it (host:port, [ipv6]:port or a bare IP). An empty or
// malformed address leaves LocalAddr invalid, and a commit check then judges by the far end
// alone.
func (o CommitOrigin) WithLocalAddr(localAddr string) CommitOrigin {
	o.LocalAddr, o.LocalPort = parseRemoteAddr(localAddr), parsePort(localAddr)
	return o
}

// HTTPLocalAddr returns the local address of the connection that an HTTP request came by,
// from the context of the request or one derived from it. It is empty when an HTTP server
// did not make the context.
func HTTPLocalAddr(ctx context.Context) string {
	if addr, fromServer := ctx.Value(http.LocalAddrContextKey).(net.Addr); fromServer {
		return addr.String()
	}
	return ""
}
