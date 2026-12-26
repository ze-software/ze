// Design: docs/architecture/config/yang-config-design.md -- Management commit lockout guard
// Related: commit_guard.go -- CommitOrigin, which carries NetworkInstance
// Related: commit_local_addr.go -- LocalAddr and HTTPLocalAddr

package sourceaccess

import (
	"context"
	"net"
	"net/http"
	"strings"
)

const defaultNetworkInstanceName = "default"

// addrWithNetworkInstance matches any net.Addr tagged with the accepting
// listener's network instance (such as vrfnet.InstanceAddr) without coupling
// sourceaccess to vrfnet.
type addrWithNetworkInstance interface {
	NetworkInstance() string
}

// normalizeNetworkInstance turns an instance name into the canonical
// CommitOrigin form: empty for the default instance, and the trimmed VRF name
// for any named instance.
func normalizeNetworkInstance(instance string) string {
	instance = strings.TrimSpace(instance)
	if instance == "" {
		return ""
	}
	if instance == defaultNetworkInstanceName {
		return ""
	}
	return instance
}

// WithNetworkInstance returns a copy of o with NetworkInstance set to the
// accepting listener's instance. Empty or "default" clears it to the default
// network instance.
func (o CommitOrigin) WithNetworkInstance(instance string) CommitOrigin {
	o.NetworkInstance = normalizeNetworkInstance(instance)
	return o
}

// AddrNetworkInstance returns the named network instance carried by addr (as
// stamped by the accepting listener), or empty for the default instance or an
// untagged net.Addr.
func AddrNetworkInstance(addr net.Addr) string {
	if tagged, ok := addr.(addrWithNetworkInstance); ok {
		return normalizeNetworkInstance(tagged.NetworkInstance())
	}
	return ""
}

// HTTPNetworkInstance returns the named network instance of the listener that
// accepted an HTTP request, from http.LocalAddrContextKey on ctx. It is empty
// for the default network instance or when ctx was not built by an HTTP server.
func HTTPNetworkInstance(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if addr, fromServer := ctx.Value(http.LocalAddrContextKey).(net.Addr); fromServer {
		return AddrNetworkInstance(addr)
	}
	return ""
}
