// Design: docs/architecture/iface/management.md -- VRF devices, their members and sockets
// Detail: udp.go -- UDP sockets and device index in a network instance
// Detail: bind_linux.go -- the socket option
// Detail: bind_other.go -- the refusal on other systems
// Detail: links_linux.go -- which links of the kernel belong to a network instance
// Detail: links_other.go -- the same question on other systems
// Detail: members.go -- which links of a list belong to a network instance
// Detail: inuse.go -- whether this router has a network instance
// Detail: endpoint.go -- a network instance and an address in it
// Related: ../vrffollow/follower.go -- tells a user of a device that it was deleted or made again
//
// Package vrfnet opens sockets inside a named network instance, tells which links belong
// to one, and holds whether this router has one. A named instance is a Linux VRF device
// with the name of the instance. It is a core leaf: the interface component makes the
// devices, and every protocol and service uses this package without importing that
// component.
package vrfnet

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"syscall"
)

// OwnedAliasPrefix opens the interface alias of each device Ze owns, and the name of
// the owner follows it. A VRF device without it was made by somebody else, and is no
// network instance. It is a copy of ownedDeviceAliasPrefix in
// internal/component/iface/device_owner.go, which core cannot import;
// TestOwnedAliasPrefixIsTheInterfaceComponents compares the two.
const OwnedAliasPrefix = "ze:owned:"

// Listen opens a listener inside the network instance with this device. An empty
// device is the default instance: the socket is then bound to no device.
func Listen(ctx context.Context, device, network, address string) (net.Listener, error) {
	var config net.ListenConfig
	if device != "" {
		config.Control = bindControl(device)
	}
	return config.Listen(ctx, network, address)
}

// Dial connects from inside the network instance with this device. An empty device is
// the default instance: the socket is then bound to no device.
//
// Dial accepts numeric IP addresses only (for IP networks) and refuses any host
// name before invoking net.Dialer so a caller must resolve names through
// network.LookupHost first.
//
// An address of the router that two instances hold is reached in the one of device
// only while the rule of the local table is at iprule.LocalPriorityWithInstance. At
// its usual place that rule comes first, and the address in the default instance wins.
func Dial(ctx context.Context, device, network, address string) (net.Conn, error) {
	if err := requireDialIPAddress(network, address); err != nil {
		return nil, err
	}
	var dialer net.Dialer
	if device != "" {
		dialer.Control = bindControl(device)
	}
	return dialer.DialContext(ctx, network, address)
}

func requireDialIPAddress(network, address string) error {
	if isRawIPNetwork(network) {
		if _, err := netip.ParseAddr(address); err != nil {
			return refuseNonIPHost(address)
		}
		return nil
	}
	switch network {
	case "unix", "unixgram", "unixpacket":
		return nil
	case "tcp", "tcp4", "tcp6", "udp", "udp4", "udp6":
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		if _, err := netip.ParseAddr(host); err != nil {
			return refuseNonIPHost(host)
		}
		return nil
	case "ip", "ip4", "ip6":
		if _, err := netip.ParseAddr(address); err != nil {
			return refuseNonIPHost(address)
		}
		return nil
	default:
		return fmt.Errorf("vrfnet.Dial: unsupported network %q", network)
	}
}

func isRawIPNetwork(network string) bool {
	if len(network) <= 4 {
		return false
	}
	switch network[:4] {
	case "ip4:", "ip6:":
		return true
	default:
		return false
	}
}

func refuseNonIPHost(host string) error {
	return fmt.Errorf("vrfnet.Dial refuses non-IP host %q: resolve names through network.LookupHost first", host)
}

// bindControl binds the socket before the bind or connect of its address.
func bindControl(device string) func(network, address string, c syscall.RawConn) error {
	return func(_, _ string, c syscall.RawConn) error {
		var bindErr error
		if err := c.Control(func(fd uintptr) { bindErr = Bind(int(fd), device) }); err != nil {
			return fmt.Errorf("raw conn control: %w", err)
		}
		return bindErr
	}
}
