// Design: docs/research/l2tpv2-ze-integration.md -- cancellable bounded RADIUS requests
// Related: client.go -- request encoding/retry; client_observed.go -- actual write outcome
package radius

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/network"
)

// resolveRequestAddress resolves a RADIUS server destination through Ze's
// shared LookupHost seam under auto source selection. Numeric destinations
// take no DNS lookup.
func resolveRequestAddress(ctx context.Context, address string) (*net.UDPAddr, error) {
	return resolveRequestAddressForSource(ctx, address, network.SourceAddressAuto())
}

// resolveRequestAddressForSource preserves UDP4 destination selection while
// routing hostnames exclusively through network.LookupHost and constraining
// resolved candidates to src's address family via network.FilterAddrsForSource.
// UDP uses the first matching IPv4-first candidate. Numeric destinations take
// no DNS lookup.
func resolveRequestAddressForSource(ctx context.Context, address string, src network.SourceAddress) (*net.UDPAddr, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	host, service, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	port, err := network.LookupPort(ctx, "udp", service)
	if err != nil {
		return nil, err
	}
	if host == "" {
		return &net.UDPAddr{Port: port}, nil
	}
	if strings.IndexByte(host, 0) >= 0 {
		return nil, fmt.Errorf("radius: invalid server host %q", host)
	}
	addrs, err := network.LookupHost(ctx, host)
	if err != nil {
		return nil, err
	}
	candidates, err := network.FilterAddrsForSource(host, "udp4", src.Addr(), addrs)
	if err != nil {
		return nil, err
	}
	return &net.UDPAddr{IP: candidates[0].AsSlice(), Port: port}, nil
}

// retryableSend marks a failed UDP send that accepted no bytes and left
// the socket ready to use. Deadline setup and cleanup errors never qualify.
type retryableSend struct{ error }

func (e retryableSend) Unwrap() error { return e.error }

func transientSendFailure(err error) bool {
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	errno, ok := errors.AsType[syscall.Errno](err)
	if !ok {
		return false
	}
	return slices.Contains([]syscall.Errno{
		syscall.ENETUNREACH, syscall.ENETDOWN, syscall.EHOSTUNREACH, syscall.EHOSTDOWN,
		syscall.ENOBUFS, syscall.EINTR, syscall.EAGAIN, syscall.ECONNREFUSED, syscall.ETIMEDOUT,
	}, errno)
}

// sendRequest checks cancellation again at the actual serialized socket write.
// Every writer installs its own finite deadline and clears it while still under
// c.mu, so a queued request cannot inherit another request's socket deadline.
// The observer runs only after a real write attempt and outside that mutex.
func (c *Client) sendRequest(ctx context.Context, sock *clientSocket, data []byte, address *net.UDPAddr, observe func(RequestWrite), waiter *responseWaiter) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return errors.New("radius: client closed")
	}
	if err := ctx.Err(); err != nil {
		c.mu.Unlock()
		return err
	}
	deadline := time.Now().Add(c.config.Timeout)
	if bound, ok := ctx.Deadline(); ok {
		if bound.Before(deadline) {
			deadline = bound
		}
	}
	if err := sock.conn.SetWriteDeadline(deadline); err != nil {
		c.mu.Unlock()
		return err
	}
	written, writeErr := sock.writeToUDP(data, address)
	if writeErr == nil {
		if written != len(data) {
			writeErr = io.ErrShortWrite
		}
	}
	clearErr := sock.conn.SetWriteDeadline(time.Time{})
	// dispatchResponse takes the same lock. Even an immediate answer sees
	// the waiter, and a failed first send cannot trigger discard reports.
	sendSucceeded := writeErr == nil && clearErr == nil
	if sendSucceeded {
		unpublished := waiter != nil && waiter.sent.IsZero()
		if unpublished {
			c.publishWaiterLocked(waiter)
		}
	}
	c.mu.Unlock()
	if observe != nil {
		observe(RequestWrite{server: address.String(), bytes: written, failure: writeErr})
	}
	if clearErr != nil {
		return errors.Join(writeErr, clearErr)
	}
	if written != 0 {
		return writeErr
	}
	if transientSendFailure(writeErr) {
		return retryableSend{writeErr}
	}
	return writeErr
}
