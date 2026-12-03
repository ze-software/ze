// Design: docs/architecture/core-design.md -- nftables batch buffer sizing against a real netlink socket
// Related: deadline_linux.go -- netlinkBatchBuffers

//go:build integration && linux

package firewallnft

import (
	"testing"

	"github.com/mdlayher/netlink"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

// TestNetlinkBatchBuffersAppliesAndReadsRealSocket proves netlinkBatchBuffers
// sizes a real NETLINK_NETFILTER socket and records the kernel-applied buffer
// sizes without error.
//
// VALIDATES: issue #48 -- batch socket buffer configuration works end to end
// against a real Linux kernel netlink socket.
func TestNetlinkBatchBuffersAppliesAndReadsRealSocket(t *testing.T) {
	conn, err := netlink.Dial(unix.NETLINK_NETFILTER, nil)
	if err != nil {
		t.Skipf("netlink socket unavailable in this environment: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	spec := batchBufferSpec{
		requestedSend: netlinkBatchSendBytesMin,
		requestedRecv: netlinkBatchReceiveBytesMin,
	}
	require.NoError(t, netlinkBatchBuffers(&spec)(conn))
	assert.Positive(t, spec.actualSend, "kernel must report a positive SO_SNDBUF")
	assert.Positive(t, spec.actualRecv, "kernel must report a positive SO_RCVBUF")
}
