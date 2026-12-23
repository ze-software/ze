// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- the undo of a failed apply
// Related: reconcile_linux.go -- undoApply, which asks what a failed request did
// Related: timeout_linux.go -- the reply deadline and the typed timeout error

//go:build linux

package firewallvpp

import (
	"errors"
	"io"
	"net"

	"go.fd.io/govpp/core"
)

// mayHaveTakenEffect reports whether VPP can have carried out a request that
// failed: it did not answer in time, or the socket broke under the request.
// GoVPP passes a socket error on as it is.
func mayHaveTakenEffect(err error) bool {
	for _, unanswered := range []error{core.ErrReplyTimeout, net.ErrClosed, io.EOF} {
		if errors.Is(err, unanswered) {
			return true
		}
	}
	_, isSocket := errors.AsType[*net.OpError](err)
	return isSocket
}
