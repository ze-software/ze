// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- a VPP that does not answer
// Related: backend_linux.go -- Apply and mayHaveTakenEffect, which ask these questions
// Upstream: https://github.com/FDio/govpp v0.13.0, core/request_handler.go
// (processRequest) and adapter/socketclient (writeMsg), for the errors below.

//go:build linux

package trafficvpp

import (
	"context"
	"errors"
	"io"
	"net"

	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/traffic"
)

// connectionBroke reports whether the socket to VPP failed under a request. The
// write can fail after VPP received it. GoVPP passes the socket error on as it
// is, and closes the connection.
func connectionBroke(err error) bool {
	if errors.Is(err, net.ErrClosed) {
		return true
	}
	if errors.Is(err, io.EOF) {
		return true
	}
	_, isSocket := errors.AsType[*net.OpError](err)
	return isSocket
}

// noAnswer reports whether err says that VPP did not answer, and not that it
// refused a request.
func noAnswer(err error) bool {
	if errors.Is(err, core.ErrNotConnected) {
		return true
	}
	if errors.Is(err, core.ErrReplyTimeout) {
		return true
	}
	// The deadline of the caller, spent on requests VPP did not answer
	// (deadlineChannel).
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	return connectionBroke(err)
}

// unreached marks the error of a VPP that did not answer. A canceled ctx is the
// daemon that stops, and says nothing about VPP. One past its deadline is a
// caller that waited for VPP as long as it could.
func unreached(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return err
	}
	return traffic.DataplaneUnreachable(err)
}
