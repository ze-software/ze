// Design: docs/architecture/core-design.md -- nftables batch buffer sizing and error classification
// Related: backend_linux.go -- Apply and nftApplyBatchError
// Related: deadline_linux.go -- batchBufferSpecFor and netlinkBatchBuffers

//go:build linux

package firewallnft

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/google/nftables"
	"github.com/mdlayher/netlink"
	"github.com/mdlayher/netlink/nltest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestBatchBufferSpecScalesAndBounds proves batchBufferSpecFor keeps the 4 MiB /
// 8 MiB floor for ordinary rulesets, scales send and receive buffers for large
// rule and set batches, and clamps to the configured ceiling.
//
// VALIDATES: issue #48 -- batch socket buffers grow with ruleset size and stay
// bounded.
// PREVENTS: a fixed ceiling breaking larger production rulesets or an unbounded
// allocation request from malformed config.
func TestBatchBufferSpecScalesAndBounds(t *testing.T) {
	t.Run("small batch keeps floor", func(t *testing.T) {
		spec := batchBufferSpecFor(1, []firewall.Table{{Name: "ze_small", Family: firewall.FamilyInet}})
		assert.Equal(t, netlinkBatchSendBytesMin, spec.requestedSend)
		assert.Equal(t, netlinkBatchReceiveBytesMin, spec.requestedRecv)
	})

	t.Run("large term count scales send and receive above floor", func(t *testing.T) {
		terms := make([]firewall.Term, 5000)
		spec := batchBufferSpecFor(1, []firewall.Table{{
			Name:   "ze_large",
			Family: firewall.FamilyInet,
			Chains: []firewall.Chain{{Name: "input", Terms: terms}},
		}})
		assert.Greater(t, spec.requestedSend, netlinkBatchSendBytesMin)
		assert.Greater(t, spec.requestedRecv, netlinkBatchReceiveBytesMin)
		assert.LessOrEqual(t, spec.requestedSend, netlinkBatchSendBytesMax)
		assert.LessOrEqual(t, spec.requestedRecv, netlinkBatchReceiveBytesMax)
	})

	t.Run("large set element count scales send without inflating receive", func(t *testing.T) {
		elems := make([]firewall.SetElement, 50000)
		spec := batchBufferSpecFor(1, []firewall.Table{{
			Name:   "ze_irr",
			Family: firewall.FamilyInet,
			Sets:   []firewall.Set{{Name: "prefixes", Elements: elems}},
		}})
		assert.Greater(t, spec.requestedSend, netlinkBatchSendBytesMin)
		assert.Equal(t, netlinkBatchReceiveBytesMin, spec.requestedRecv)
	})

	t.Run("extreme batch clamps to ceiling", func(t *testing.T) {
		terms := make([]firewall.Term, 100000)
		spec := batchBufferSpecFor(100, []firewall.Table{{
			Name:   "ze_huge",
			Family: firewall.FamilyInet,
			Chains: []firewall.Chain{{Name: "input", Terms: terms}},
		}})
		assert.Equal(t, netlinkBatchSendBytesMax, spec.requestedSend)
		assert.Equal(t, netlinkBatchReceiveBytesMax, spec.requestedRecv)
	})
}

// TestBatchBufferSpecClampDetection proves recvClamped and sendClamped account
// for Linux doubling the accepted SO_RCVBUF / SO_SNDBUF value.
//
// VALIDATES: issue #48 -- sysctl clamping is detected when getsockopt reports
// less than twice the requested buffer size.
// PREVENTS: silent fallback to net.core.rmem_max / wmem_max going unreported.
func TestBatchBufferSpecClampDetection(t *testing.T) {
	var nilSpec *batchBufferSpec
	assert.False(t, nilSpec.recvClamped())
	assert.False(t, nilSpec.sendClamped())

	unrecorded := batchBufferSpec{requestedSend: netlinkBatchSendBytesMin, requestedRecv: netlinkBatchReceiveBytesMin}
	assert.False(t, unrecorded.recvClamped())
	assert.False(t, unrecorded.sendClamped())

	clamped := batchBufferSpec{
		requestedSend: netlinkBatchSendBytesMin,
		requestedRecv: netlinkBatchReceiveBytesMin,
		actualSend:    425984,
		actualRecv:    425984,
	}
	assert.True(t, clamped.sendClamped())
	assert.True(t, clamped.recvClamped())

	unclamped := batchBufferSpec{
		requestedSend: netlinkBatchSendBytesMin,
		requestedRecv: netlinkBatchReceiveBytesMin,
		actualSend:    netlinkBatchSendBytesMin * 2,
		actualRecv:    netlinkBatchReceiveBytesMin * 2,
	}
	assert.False(t, unclamped.sendClamped())
	assert.False(t, unclamped.recvClamped())
}

// TestNetlinkBatchBuffersUnsupportedSocketReturnsError proves netlinkBatchBuffers
// returns the setter error when the underlying socket does not support buffer
// sizing.
//
// VALIDATES: netlinkBatchBuffers fails closed instead of ignoring setter errors.
func TestNetlinkBatchBuffersUnsupportedSocketReturnsError(t *testing.T) {
	conn := nltest.Dial(func([]netlink.Message) ([]netlink.Message, error) {
		return nil, io.EOF
	})
	spec := batchBufferSpec{
		requestedSend: netlinkBatchSendBytesMin,
		requestedRecv: netlinkBatchReceiveBytesMin,
	}
	err := netlinkBatchBuffers(&spec)(conn)
	require.Error(t, err)
	assert.Zero(t, spec.actualSend)
	assert.Zero(t, spec.actualRecv)
}

// TestNftApplyBatchErrorClassifiesOverflowAndTooLarge covers every branch of
// nftApplyBatchError: unclamped and clamped receive ENOBUFS, kernel-reply
// ENOBUFS, send ENOBUFS, unclamped and clamped send EMSGSIZE, timeouts, and
// ordinary kernel refusals.
//
// VALIDATES: issue #48 -- receive-side ENOBUFS and send-side EMSGSIZE produce
// actionable operator errors without misclassifying kernel error replies.
// PREVENTS: a regression that reports a receive overflow as a ruleset refusal
// or mislabels a kernel reply with a sequence number as an unconfirmed commit.
func TestNftApplyBatchErrorClassifiesOverflowAndTooLarge(t *testing.T) {
	unclamped := &batchBufferSpec{
		requestedSend: netlinkBatchSendBytesMin,
		requestedRecv: netlinkBatchReceiveBytesMin,
		actualSend:    netlinkBatchSendBytesMin * 2,
		actualRecv:    netlinkBatchReceiveBytesMin * 2,
	}
	clamped := &batchBufferSpec{
		requestedSend: netlinkBatchSendBytesMin,
		requestedRecv: netlinkBatchReceiveBytesMin,
		actualSend:    425984,
		actualRecv:    425984,
	}

	t.Run("receive syscall ENOBUFS unclamped", func(t *testing.T) {
		cause := &netlink.OpError{Op: "receive", Err: os.NewSyscallError("recvmsg", unix.ENOBUFS)}
		err := nftApplyBatchError(cause, unclamped)
		require.ErrorIs(t, err, unix.ENOBUFS)
		opErr, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "receive ENOBUFS must return *opererr.Error, got %T", err)
		assert.False(t, strings.HasSuffix(opErr.Problem(), "."), "problem must not end with a period: %q", opErr.Problem())
		assert.Contains(t, opErr.Why(), "may already be active")
		assert.NotContains(t, opErr.Why(), "net.core.rmem_max")
		assert.Equal(t, "nft list ruleset", opErr.Fix())
	})

	t.Run("receive syscall ENOBUFS clamped mentions rmem_max", func(t *testing.T) {
		cause := &netlink.OpError{Op: "receive", Err: os.NewSyscallError("recvmsg", unix.ENOBUFS)}
		err := nftApplyBatchError(cause, clamped)
		require.ErrorIs(t, err, unix.ENOBUFS)
		opErr, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok)
		assert.Contains(t, opErr.Why(), "net.core.rmem_max")
		assert.Equal(t, "nft list ruleset", opErr.Fix())
	})

	t.Run("kernel reply ENOBUFS with sequence is not unconfirmed", func(t *testing.T) {
		cause := &netlink.OpError{Op: "receive", Sequence: 42, Err: unix.ENOBUFS}
		err := nftApplyBatchError(cause, unclamped)
		require.ErrorIs(t, err, unix.ENOBUFS)
		_, ok := errors.AsType[*opererr.Error](err)
		assert.False(t, ok, "kernel reply with sequence must stay a flush error")
		assert.Contains(t, err.Error(), "firewallnft: flush:")
	})

	t.Run("send syscall ENOBUFS is not unconfirmed", func(t *testing.T) {
		cause := fmt.Errorf("SendMessages: %w", &netlink.OpError{Op: "send-messages", Err: os.NewSyscallError("sendmsg", unix.ENOBUFS)})
		err := nftApplyBatchError(cause, unclamped)
		require.ErrorIs(t, err, unix.ENOBUFS)
		_, ok := errors.AsType[*opererr.Error](err)
		assert.False(t, ok)
		assert.Contains(t, err.Error(), "firewallnft: flush:")
	})

	t.Run("send EMSGSIZE unclamped returns operator error", func(t *testing.T) {
		cause := fmt.Errorf("SendMessages: %w", &netlink.OpError{Op: "send-messages", Err: os.NewSyscallError("sendmsg", unix.EMSGSIZE)})
		err := nftApplyBatchError(cause, unclamped)
		require.ErrorIs(t, err, unix.EMSGSIZE)
		opErr, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok)
		assert.Contains(t, opErr.Why(), "no rules changed")
		assert.Equal(t, "nft list ruleset", opErr.Fix())
	})

	t.Run("send EMSGSIZE clamped names sysctl wmem_max fix", func(t *testing.T) {
		cause := fmt.Errorf("SendMessages: %w", &netlink.OpError{Op: "send-messages", Err: os.NewSyscallError("sendmsg", unix.EMSGSIZE)})
		err := nftApplyBatchError(cause, clamped)
		require.ErrorIs(t, err, unix.EMSGSIZE)
		opErr, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok)
		assert.Contains(t, opErr.Why(), "net.core.wmem_max")
		assert.Equal(t, "sysctl -w net.core.wmem_max="+strconv.Itoa(clamped.requestedSend), opErr.Fix())
	})

	t.Run("deadline exceeded tags ErrKernelTimeout", func(t *testing.T) {
		cause := fmt.Errorf("conn.Receive: %w", os.ErrDeadlineExceeded)
		err := nftApplyBatchError(cause, unclamped)
		require.ErrorIs(t, err, firewall.ErrKernelTimeout)
		_, ok := errors.AsType[*opererr.Error](err)
		assert.False(t, ok)
	})

	t.Run("ordinary kernel refusal stays a flush error", func(t *testing.T) {
		cause := &netlink.OpError{Op: "receive", Sequence: 7, Err: unix.EINVAL}
		err := nftApplyBatchError(cause, unclamped)
		require.ErrorIs(t, err, unix.EINVAL)
		assert.NotErrorIs(t, err, firewall.ErrKernelTimeout)
		_, ok := errors.AsType[*opererr.Error](err)
		assert.False(t, ok)
		assert.Contains(t, err.Error(), "firewallnft: flush:")
	})
}

// TestNftApplyReceiveOverflowTracksDesiredTablesForSubsequentWithdraw proves
// that when Flush returns a receive-side ENOBUFS (so the kernel may have
// committed the batch), Apply unions desiredNames into b.applied so a later
// reconcile that withdraws the newly added table still deletes it.
//
// VALIDATES: issue #48 -- unconfirmed ENOBUFS cannot orphan a newly added table
// on reload or rollback.
// PREVENTS: a table committed during an ENOBUFS batch staying in the kernel
// forever because shouldDeleteTable only deletes tables in desiredNames or
// b.applied.
func TestNftApplyReceiveOverflowTracksDesiredTablesForSubsequentWithdraw(t *testing.T) {
	listConn, err := nftables.New(nftables.WithTestDial(func([]netlink.Message) ([]netlink.Message, error) {
		return nil, io.EOF
	}))
	require.NoError(t, err)

	overflowBatch := func(*batchBufferSpec) (*nftables.Conn, error) {
		return nftables.New(nftables.WithTestDial(func([]netlink.Message) ([]netlink.Message, error) {
			return nil, unix.ENOBUFS
		}))
	}

	b := &backend{
		conn:         listConn,
		newBatchConn: overflowBatch,
		applied:      map[string]struct{}{"ze_old": {}},
	}

	err = b.Apply([]firewall.Table{
		{Name: "ze_new", Family: firewall.FamilyInet},
	})
	require.ErrorIs(t, err, unix.ENOBUFS)
	_, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok)

	// Both the previous table (in case the batch aborted) and the new table (in
	// case the batch committed) must be tracked so a subsequent withdraw deletes
	// whichever one exists in the kernel, while foreign ze_* tables stay untouched.
	assert.True(t, b.shouldDeleteTable(&nftables.Table{Name: "ze_old"}, map[string]struct{}{}))
	assert.True(t, b.shouldDeleteTable(&nftables.Table{Name: "ze_new"}, map[string]struct{}{}))
	assert.False(t, b.shouldDeleteTable(&nftables.Table{Name: "ze_foreign"}, map[string]struct{}{}))
}
