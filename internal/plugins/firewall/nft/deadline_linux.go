// Design: docs/architecture/firewall/README.md -- nftables backend Linux implementation
// Related: backend_linux.go -- newBackend, which installs this deadline on every dial
// Upstream: https://github.com/google/nftables v0.3.0 and https://github.com/mdlayher/netlink v1.11.2.

//go:build linux

package firewallnft

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/google/nftables"
	"github.com/mdlayher/netlink"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/env"
)

const (
	// defaultNetlinkTimeout bounds one nftables netlink round-trip.
	//
	// This is load-bearing rather than cosmetic: firewall.ApplyAll holds the
	// process-wide reconcileMu across Backend.Apply, so an unbounded kernel call
	// stalls EVERY firewall owner (copp, policy-routes, ddos-local, the firewall
	// engine), not merely concurrent reconciles of the same owner.
	defaultNetlinkTimeout = 10 * time.Second
	// minNetlinkTimeout is the floor. Zero is deliberately NOT accepted: "no
	// deadline" is the defect this exists to remove, so it must not be
	// reachable by configuration.
	minNetlinkTimeout = 1 * time.Second
	// maxNetlinkTimeout is the shared contract ceiling, not a local choice:
	// the apply-latency histogram's last finite bucket is derived from the same
	// constant, so raising one here alone would silently push every
	// max-deadline timeout into +Inf (firewall.MaxBackendDeadline).
	maxNetlinkTimeout = firewall.MaxBackendDeadline

	// Flush sends the whole transaction in one datagram. Linux then queues
	// per-operation ACKs and rule echoes before Flush can drain the socket.
	// The receive budget is larger because Linux accounts for each reply's
	// packet overhead. These limits apply only to transient writer sockets.
	netlinkBatchSendBytesMin    = 4 << 20
	netlinkBatchReceiveBytesMin = 8 << 20
	netlinkBatchSendBytesMax    = 32 << 20
	netlinkBatchReceiveBytesMax = 64 << 20

	// Per-operation estimates used to size large batches above the floor.
	// Each rule takes ~256-512 B on send and queues both an echo and an ACK
	// skb (~2-4 KiB kernel truesize) on receive. Set elements are packed into
	// one NEWSETELEM message per set, so elements grow only the send datagram.
	netlinkBatchSendPerTerm    = 1024
	netlinkBatchReceivePerTerm = 4096
	netlinkBatchSendPerOp      = 1024
	netlinkBatchReceivePerOp   = 4096
	netlinkBatchSendPerElem    = 128
)

var _ = env.MustRegister(env.EnvEntry{
	Key:         "ze.firewall.nft.netlink-timeout",
	Type:        "duration",
	Default:     "10s",
	Description: "Bound on each nftables netlink round-trip; a wedged kernel fails the apply instead of stalling every firewall owner",
})

// netlinkTimeout returns the per-operation netlink deadline, clamped to
// [minNetlinkTimeout, maxNetlinkTimeout]. An out-of-range or unparseable value
// clamps rather than disabling the bound, because an unbounded call is the
// failure mode this guard exists to prevent.
func netlinkTimeout() time.Duration {
	d := env.GetDuration("ze.firewall.nft.netlink-timeout", defaultNetlinkTimeout)
	return min(max(d, minNetlinkTimeout), maxNetlinkTimeout)
}

// withNetlinkDeadline builds the ConnOption that bounds every
// netlink round-trip.
//
// The deadline is per-DIAL, not per-Conn: ze's nftables.Conn is not lasting
// (AsLasting is never passed), so dialNetlink opens a fresh netlink socket for
// each operation and re-applies every SockOption to it
// (vendor/github.com/google/nftables/conn.go dialNetlink). The closure below
// therefore re-evaluates time.Now() on each dial, giving each operation a full
// deadline instead of one absolute instant that lapses after the first call.
func withNetlinkDeadline(d time.Duration) nftables.ConnOption {
	return nftables.WithSockOptions(netlinkDeadlineOption(d))
}

// netlinkDeadlineOption is the SockOption itself, split out so a test can apply
// the real thing to a real netlink socket rather than reimplementing it.
func netlinkDeadlineOption(d time.Duration) nftables.SockOption {
	return func(c *netlink.Conn) error {
		return c.SetDeadline(time.Now().Add(d))
	}
}

// batchBufferSpec carries the requested netlink batch socket buffer sizes and
// records the kernel-reported sizes applied on dial so flush error reporting
// can distinguish sysctl clamping (net.core.rmem_max / wmem_max) from a batch
// that exceeded the requested budget.
type batchBufferSpec struct {
	requestedSend int
	requestedRecv int
	actualSend    int
	actualRecv    int
}

// dialed reports whether the batch socket was opened, which is where Flush starts to
// send. netlinkBatchBuffers records the sizes then.
func (s *batchBufferSpec) dialed() bool {
	if s == nil {
		return false
	}
	return s.actualRecv > 0
}

// recvClamped reports whether Linux clamped SO_RCVBUF below requestedRecv.
// Linux doubles the accepted setsockopt value when storing sk_rcvbuf, so an
// unclamped socket reports at least 2*requestedRecv from getsockopt(SO_RCVBUF).
func (s *batchBufferSpec) recvClamped() bool {
	if s == nil {
		return false
	}
	if s.actualRecv <= 0 {
		return false
	}
	return s.actualRecv < s.requestedRecv*2
}

// sendClamped reports whether Linux clamped SO_SNDBUF below requestedSend.
// Linux doubles the accepted setsockopt value when storing sk_sndbuf, so an
// unclamped socket reports at least 2*requestedSend from getsockopt(SO_SNDBUF).
func (s *batchBufferSpec) sendClamped() bool {
	if s == nil {
		return false
	}
	if s.actualSend <= 0 {
		return false
	}
	return s.actualSend < s.requestedSend*2
}

// batchBufferSpecFor estimates the send and receive netlink socket buffers for
// one atomic nftables batch, clamped to [min, max] bounds.
func batchBufferSpecFor(extraOps int, desired []firewall.Table) batchBufferSpec {
	ops := max(extraOps, 0)
	terms := 0
	elems := 0
	for i := range desired {
		tbl := &desired[i]
		ops++ // AddTable
		ops += len(tbl.Sets) + len(tbl.Flowtables) + len(tbl.CtHelpers) + len(tbl.Chains)
		for j := range tbl.Sets {
			count := len(tbl.Sets[j].Elements)
			if count > 0 {
				ops++ // AddSet NEWSETELEM message
				elems += count
			}
		}
		for j := range tbl.Chains {
			terms += len(tbl.Chains[j].Terms)
		}
	}
	send := ops*netlinkBatchSendPerOp + terms*netlinkBatchSendPerTerm + elems*netlinkBatchSendPerElem
	recv := ops*netlinkBatchReceivePerOp + terms*netlinkBatchReceivePerTerm
	return batchBufferSpec{
		requestedSend: min(max(send, netlinkBatchSendBytesMin), netlinkBatchSendBytesMax),
		requestedRecv: min(max(recv, netlinkBatchReceiveBytesMin), netlinkBatchReceiveBytesMax),
	}
}

// netlinkBatchBuffers returns a SockOption that sizes one transient batch
// socket for spec and records the kernel-applied buffer sizes on spec.
// A failure closes c so google/nftables dialNetlink does not leak the socket.
func netlinkBatchBuffers(spec *batchBufferSpec) nftables.SockOption {
	return func(c *netlink.Conn) error {
		// The setters try the privileged Linux options first and fall back to
		// the regular socket options, which are capped by the host's sysctls.
		if err := c.SetWriteBuffer(spec.requestedSend); err != nil {
			return errors.Join(err, c.Close())
		}
		if err := c.SetReadBuffer(spec.requestedRecv); err != nil {
			return errors.Join(err, c.Close())
		}
		actualSend, err := c.WriteBuffer()
		if err != nil {
			return errors.Join(err, c.Close())
		}
		actualRecv, err := c.ReadBuffer()
		if err != nil {
			return errors.Join(err, c.Close())
		}
		spec.actualSend = actualSend
		spec.actualRecv = actualRecv
		return nil
	}
}

// asKernelTimeout tags a deadline-exceeded netlink error as
// firewall.ErrKernelTimeout so callers can tell "the kernel is wedged" from
// "the ruleset was rejected". Any other error is returned unchanged.
func asKernelTimeout(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return fmt.Errorf("%w: %w", firewall.ErrKernelTimeout, err)
	}
	return err
}
