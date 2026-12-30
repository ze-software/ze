// Design: docs/architecture/iface/management.md -- VRF devices, their members and sockets
// Overview: vrfnet.go -- Listen, which opens a socket at an Endpoint
// Related: ../vrffollow/listener.go -- the listener that follows the device of an Endpoint

package vrfnet

import (
	"errors"
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// errNoAddress refuses an Endpoint with no address. The system reads an empty one as every
// address of the host and a port of its own choice.
var errNoAddress = errors.New("a socket has a network instance and no address")

// Endpoint is where a socket listens: a network instance and an address in it. Two instances
// can hold the same address and port, so the address alone does not find a socket.
//
// It is comparable, so it is the key of a map and the unit of a comparison of two lists. Two
// spellings of one address are two endpoints. It is a value, safe for concurrent use.
//
// The zero Endpoint is no socket, and never one of the default instance: Validate refuses it.
type Endpoint struct {
	scope   networkinstance.Scope
	address string
}

// NewEndpoint is the endpoint of address, a host and a port, in the instance scope. It
// refuses a scope that nobody stated and an empty address. It does not parse the address.
func NewEndpoint(scope networkinstance.Scope, address string) (Endpoint, error) {
	endpoint := Endpoint{scope: scope, address: address}
	if err := endpoint.Validate(); err != nil {
		return Endpoint{}, err
	}
	return endpoint, nil
}

// Validate answers nil for each Endpoint that NewEndpoint made, and an error for the zero one.
func (e Endpoint) Validate() error {
	if err := e.scope.Validate(); err != nil {
		return err
	}
	if e.address == "" {
		return errNoAddress
	}
	return nil
}

// Scope is the network instance of the socket.
func (e Endpoint) Scope() networkinstance.Scope { return e.scope }

// Address is the host and the port, with no instance in it.
func (e Endpoint) Address() string { return e.address }

// TCPNetwork answers "tcp4" for an IPv4 address, "tcp6" for one IPv6 address,
// and "tcp" otherwise. Using the address family prevents Linux from opening
// 0.0.0.0 as a dual-stack [::] socket whose bound Addr no longer matches
// 0.0.0.0 on reload.
//
// "::" answers "tcp", because it serves IPv6 and IPv4 clients on one socket and
// "tcp6" opens a socket that refuses IPv4. The bound Addr is [::] either way.
func (e Endpoint) TCPNetwork() string {
	const (
		tcp4 = "tcp4"
		tcp6 = "tcp6"
		tcp  = "tcp"
	)
	if ap, err := netip.ParseAddrPort(e.address); err == nil {
		if ap.Addr() == netip.IPv6Unspecified() {
			return tcp
		}
		if ap.Addr().Is6() {
			return tcp6
		}
		return tcp4
	}
	if strings.Contains(e.address, "[") {
		return tcp6
	}
	return tcp
}

// Device is the VRF device that the socket is bound to, which has the name of the instance.
// It is empty for the default instance, and Listen then binds the socket to no device. A
// caller that did not make e MUST call Validate first: the zero Endpoint has no device either.
func (e Endpoint) Device() string {
	if e.scope.IsDefault() {
		return ""
	}
	return e.scope.Name()
}

// String is the text for an operator. For the default instance it is the address alone, and
// for a named one the instance follows the address. Compare two endpoints with ==.
func (e Endpoint) String() string {
	if e.scope.IsDefault() {
		return e.address
	}
	var text textbuf.Buffer
	return text.Str(e.address).Str(" in network instance ").Str(e.scope.Name()).String()
}
