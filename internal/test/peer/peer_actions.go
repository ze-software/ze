// Design: docs/architecture/testing/ci-format.md -- the actions of a peer block
// Overview: peer.go -- runMessageLoop calls runActions after each matched message
// Related: checker.go -- the queue that holds expectations and actions in script order

package peer

import (
	"context"
	"encoding/hex"
	"fmt"
	"net"
	"os"
)

// runActions runs the actions that follow the message just matched: close,
// notification, send and rewrite, in the order the script lists them. An action
// after a rewrite MUST NOT wait for another message: a script writes a file and
// then sends or closes, and nothing else may be on its way to the peer.
//
// ended reports that the connection is done, and result is then its outcome. The
// caller handles a signal action, which is never run here.
func (p *Peer) runActions(ctx context.Context, conn net.Conn, pending []WithdrawRoute) (result Result, ended bool) {
	// Bounded by the script: each further pass consumed at least one rewrite.
	for {
		// The script of this connection is over and the next connection owns what
		// follows, so this one ends here.
		if p.checker.sequenceEnded() {
			return p.endSequence(ctx, conn), true
		}

		// Close without NOTIFICATION, which triggers GR activation in ze.
		if p.checker.nextCloseAction() {
			p.printf("\nclosing connection (action=close)\n")
			return Result{Success: true}, true
		}

		if ok, text := p.checker.nextNotificationAction(); ok {
			p.printf("\nsending notification: %q\n", text)
			if _, err := conn.Write(notificationMsg(text)); err != nil {
				return Result{Success: false, Error: fmt.Errorf("write notification: %w", err)}, true
			}
			if p.checker.Completed() {
				return p.completedWithWithdrawals(ctx, conn, pending), true
			}
			// More sequences expected - connection will close and client should reconnect.
			return Result{Success: true}, true
		}

		// Unlike a notification, a send leaves the connection open.
		for {
			ok, hexData := p.checker.nextSendAction()
			if !ok {
				break
			}
			data, err := hex.DecodeString(hexData)
			if err != nil {
				return Result{Success: false, Error: fmt.Errorf("invalid send hex: %w", err)}, true
			}
			p.printf("\nsending %d bytes to peer\n", len(data))
			if _, err := conn.Write(data); err != nil {
				return Result{Success: false, Error: fmt.Errorf("write send: %w", err)}, true
			}
			if p.checker.Completed() {
				return p.completedWithWithdrawals(ctx, conn, pending), true
			}
		}

		// The sends just made can end this connection's script, as they do when it
		// holds only sends (runMessageLoop, before its loop).
		if p.checker.sequenceEnded() {
			return p.endSequence(ctx, conn), true
		}

		if p.checker.nextCloseAction() {
			p.printf("\nclosing connection (action=close)\n")
			return Result{Success: true}, true
		}

		rewrote, err := p.runRewrites()
		if err != nil {
			return Result{Success: false, Error: err}, true
		}
		if !rewrote {
			return Result{}, false
		}
		// A rewrite can be the last item the file queues, and then the exchange is
		// over: every arm that consumes an action answers completion the same way.
		// Without this the peer kept matching, and the daemon's shutdown
		// NOTIFICATION arrived against an empty expectation list and was reported
		// as a message mismatch
		// (test/reload/config-apply-ordering-address-swap.ci, walk-1.log of
		// 2026-09-11).
		if p.checker.Completed() {
			return p.completedWithWithdrawals(ctx, conn, pending), true
		}
	}
}

// runRewrites copies the source file of each rewrite that is next in the script to
// its destination, both in the peer's working directory (tmpfs). It reports whether
// there was one.
func (p *Peer) runRewrites() (rewrote bool, err error) {
	for {
		ok, source, dest := p.checker.nextRewriteAction()
		if !ok {
			return rewrote, nil
		}
		p.printf("\nrewriting %s -> %s\n", source, dest)
		data, err := os.ReadFile(source) //nolint:gosec // test peer, path from .ci file
		if err != nil {
			return rewrote, fmt.Errorf("rewrite read %s: %w", source, err)
		}
		if err := os.WriteFile(dest, data, 0o600); err != nil {
			return rewrote, fmt.Errorf("rewrite write %s: %w", dest, err)
		}
		rewrote = true
	}
}
