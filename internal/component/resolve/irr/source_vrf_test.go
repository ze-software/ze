// Design: docs/architecture/resolve.md -- VRF-scoped IRR whois dialing without fallback

package irr

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestIRRNetworkInstanceDialer verifies SetNetworkInstance normalizes "default"
// to empty, connects to a local fake whois server in the default instance, and
// fails without dialing default when a named VRF device does not exist.
func TestIRRNetworkInstanceDialer(t *testing.T) {
	var accepted atomic.Int32
	addr, stop := fakeIRRServer(t, func(conn net.Conn) {
		defer func() { _ = conn.Close() }()
		accepted.Add(1)
		buf := make([]byte, 256)
		_, _ = conn.Read(buf)
		_, _ = conn.Write([]byte("A6\n64496\nC\n"))
	})
	defer stop()

	c := mustNewIRR(t, addr)
	c.timeout = 2 * time.Second
	c.SetNetworkInstance("default")
	assert.Empty(t, c.networkInstance)

	reply, err := c.query(context.Background(), "!iAS-TEST\n")
	require.NoError(t, err)
	assert.Contains(t, reply, "64496")
	assert.Equal(t, int32(1), accepted.Load())

	c.SetNetworkInstance("vrf-nonexistent")
	assert.Equal(t, "vrf-nonexistent", c.networkInstance)

	_, err = c.query(context.Background(), "!iAS-TEST\n")
	require.Error(t, err)
	assert.Equal(t, int32(1), accepted.Load(), "absent VRF device must never fall back to default instance")
}
