// Design: docs/research/l2tpv2-ze-integration.md -- cancellable bounded RADIUS requests
// Related: client.go -- request encoding/retry; client_observed.go -- actual write outcome
package radius

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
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

// writeRequest checks cancellation again at the actual serialized socket write.
// Every writer installs its own finite deadline and clears it while still under
// c.mu, so a queued request cannot inherit another request's socket deadline.
// The observer runs only after a real write attempt and outside that mutex.
func (c *Client) writeRequest(ctx context.Context, sock *clientSocket, data []byte, address *net.UDPAddr, observe func(RequestWrite)) error {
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
	written, writeErr := sock.conn.WriteToUDP(data, address)
	if writeErr == nil {
		if written != len(data) {
			writeErr = io.ErrShortWrite
		}
	}
	clearErr := sock.conn.SetWriteDeadline(time.Time{})
	c.mu.Unlock()
	if observe != nil {
		observe(RequestWrite{server: address.String(), bytes: written, failure: writeErr})
	}
	return errors.Join(writeErr, clearErr)
}
