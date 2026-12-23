// Design: docs/architecture/firewall/README.md -- what an error of Backend.Apply says about the kernel
// Related: backend_linux.go -- batchUnconfirmed, nftApplyBatchError

//go:build linux

package firewallnft

import (
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/mdlayher/netlink"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
)

// VALIDATES: a batch that was sent and got no answer that Ze could read is reported as one
// the kernel can hold, whatever failed, and no other is. The cause stays readable in the
// error.
// PREVENTS: a refused commit that leaves its rules in the kernel, and a second
// apply, which resets the counters, after a refusal or a batch never sent.
// MUTATION: nftApplyBatchError without firewall.ErrApplyUnconfirmed turns the "answer" cases
// red. batchUnconfirmed that names ENOBUFS and the deadline only, as before, turns the last
// five of them red.
func TestNftApplyReportsAnUnconfirmedBatch(t *testing.T) {
	dialed := batchBufferSpec{actualSend: 1, actualRecv: 1}
	received := func(cause error) error { return &netlink.OpError{Op: "receive", Err: cause} }
	unread := errors.New("expected header error, but got done")
	truncated := errors.New("not enough data for netlink error code")
	unparsed := errors.New("invalid attribute; length too short or too large")
	for name, test := range map[string]struct {
		err   error
		cause error
		spec  batchBufferSpec
		want  bool
	}{
		"answer late":                   {received(os.ErrDeadlineExceeded), os.ErrDeadlineExceeded, dialed, true},
		"answer overflowed":             {received(os.NewSyscallError("recvmsg", unix.ENOBUFS)), unix.ENOBUFS, dialed, true},
		"answer with no memory":         {received(os.NewSyscallError("recvmsg", unix.ENOMEM)), unix.ENOMEM, dialed, true},
		"answer truncated":              {fmt.Errorf("conn.Receive: %w", received(truncated)), truncated, dialed, true},
		"answer not parsed":             {received(unparsed), unparsed, dialed, true},
		"answer of another kind":        {fmt.Errorf("conn.Receive: %w", unread), unread, dialed, true},
		"answer late, no netlink error": {fmt.Errorf("conn.Receive: %w", os.ErrDeadlineExceeded), os.ErrDeadlineExceeded, dialed, true},
		"refused":                       {&netlink.OpError{Op: "receive", Sequence: 7, Err: unix.EINVAL}, unix.EINVAL, dialed, false},
		"kernel ENOBUFS":                {&netlink.OpError{Op: "receive", Sequence: 7, Err: unix.ENOBUFS}, unix.ENOBUFS, dialed, false},
		"not sent in time":              {&netlink.OpError{Op: "send-messages", Err: os.ErrDeadlineExceeded}, os.ErrDeadlineExceeded, dialed, false},
		"too large to send":             {&netlink.OpError{Op: "send-messages", Err: os.NewSyscallError("sendmsg", unix.EMSGSIZE)}, unix.EMSGSIZE, dialed, false},
		"never dialed":                  {unparsed, unparsed, batchBufferSpec{}, false},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, test.want, batchUnconfirmed(test.err, &test.spec))
			err := nftApplyBatchError(test.err, &test.spec)
			require.ErrorIs(t, err, test.cause)
			if !test.want {
				require.NotErrorIs(t, err, firewall.ErrApplyUnconfirmed)
				return
			}
			require.ErrorIs(t, err, firewall.ErrApplyUnconfirmed)
		})
	}
}
