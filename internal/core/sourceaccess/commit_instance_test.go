// Design: docs/architecture/config/yang-config-design.md -- Management commit lockout guard
// Related: commit_instance.go -- WithNetworkInstance, AddrNetworkInstance, HTTPNetworkInstance

package sourceaccess

import (
	"context"
	"net"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
)

type fakeInstanceAddr struct {
	net.Addr
	instance string
}

func (a fakeInstanceAddr) NetworkInstance() string { return a.instance }

// VALIDATES: spec-vrf-management-listeners AC-15 -- CommitOrigin carries the
// accepting listener's network instance separately from LocalAddr, normalizes
// "default" to empty, projects it to VerifyOrigin, and reads it from tagged
// net.Addr and HTTP request contexts.
// PREVENTS: guessing a session's network instance from its IP address when two
// instances hold the same address.
func TestCommitOriginCarriesNetworkInstance(t *testing.T) {
	base := RemoteCommitOrigin(SurfaceSSH, "alice", "198.51.100.7:50000", false, true).WithLocalAddr("192.0.2.1:22")
	assert.Empty(t, base.NetworkInstance)
	assert.Empty(t, base.ToVerifyOrigin().NetworkInstance)

	mgmt := base.WithNetworkInstance("mgmt")
	assert.Equal(t, "mgmt", mgmt.NetworkInstance)
	assert.Equal(t, "mgmt", mgmt.ToVerifyOrigin().NetworkInstance)

	def := mgmt.WithNetworkInstance("default")
	assert.Empty(t, def.NetworkInstance)
	assert.Empty(t, def.ToVerifyOrigin().NetworkInstance)

	plainAddr := &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 443}
	assert.Empty(t, AddrNetworkInstance(nil))
	assert.Empty(t, AddrNetworkInstance(plainAddr))

	taggedAddr := fakeInstanceAddr{Addr: plainAddr, instance: "mgmt"}
	assert.Equal(t, "mgmt", AddrNetworkInstance(taggedAddr))
	assert.Equal(t, "192.0.2.1:443", taggedAddr.String())

	ctx := context.WithValue(t.Context(), http.LocalAddrContextKey, taggedAddr)
	assert.Equal(t, "192.0.2.1:443", HTTPLocalAddr(ctx))
	assert.Equal(t, "mgmt", HTTPNetworkInstance(ctx))
	assert.Empty(t, HTTPNetworkInstance(t.Context()))
}
