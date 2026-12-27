// Design: docs/architecture/iface/management.md -- VRF devices, their members and sockets
// Related: endpoint.go -- Endpoint, the network instance and address of a listening socket
// Related: ../vrffollow/listener.go -- tags accepted connections with the listener's instance

package vrfnet

import (
	"net"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

// InstanceAddr is a net.Addr that also names the network instance of the
// listening socket that accepted the connection. Network and String keep the
// exact underlying address text so callers that format or parse the address do
// not change.
type InstanceAddr interface {
	net.Addr
	NetworkInstance() string
}

type scopedAddr struct {
	net.Addr
	instance string
}

func (a scopedAddr) NetworkInstance() string { return a.instance }

// Unwrap returns the underlying net.Addr for callers that inspect concrete
// transport address types such as *net.TCPAddr.
func (a scopedAddr) Unwrap() net.Addr { return a.Addr }

type scopedConn struct {
	net.Conn
	localAddr net.Addr
}

func (c *scopedConn) LocalAddr() net.Addr { return c.localAddr }

// NetConn returns the underlying net.Conn for callers that inspect or unwrap
// transport connections.
func (c *scopedConn) NetConn() net.Conn { return c.Conn }

// TagAddrInstance returns a net.Addr carrying scope's network instance name
// when scope is a named instance. For nil addr, the default instance, or an
// unstated scope it returns addr unchanged.
func TagAddrInstance(addr net.Addr, scope networkinstance.Scope) net.Addr {
	if addr == nil {
		return nil
	}
	if scope.Validate() != nil {
		return addr
	}
	if scope.IsDefault() {
		return addr
	}
	return scopedAddr{Addr: addr, instance: scope.Name()}
}

// WrapConnInstance wraps conn so LocalAddr carries scope's network instance
// name when scope is a named instance. For nil conn, the default instance, or
// an unstated scope it returns conn unchanged.
func WrapConnInstance(conn net.Conn, scope networkinstance.Scope) net.Conn {
	if conn == nil {
		return nil
	}
	if scope.Validate() != nil {
		return conn
	}
	if scope.IsDefault() {
		return conn
	}
	return &scopedConn{
		Conn:      conn,
		localAddr: TagAddrInstance(conn.LocalAddr(), scope),
	}
}

// AddrNetworkInstance returns the named network instance carried by addr, or
// empty for the default instance or an untagged address.
func AddrNetworkInstance(addr net.Addr) string {
	if tagged, ok := addr.(InstanceAddr); ok {
		return tagged.NetworkInstance()
	}
	return ""
}
