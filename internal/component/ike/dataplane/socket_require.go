// Design: docs/architecture/ospf/ospf-ext-16-ipsec-auth.md -- the receive requirement on the OSPFv3 socket
// Detail: socket_require_linux.go -- the kernel's per-socket policy
// Detail: socket_require_other.go -- the refusal off Linux

package dataplane

// SocketIPsec is the protection RequireSocketIPsec demands of every packet a socket
// receives: a transport-mode SA of this protocol, installed under this reqid.
type SocketIPsec struct {
	Proto uint8 // ProtoESP or ProtoAH
	ReqID uint32
}
