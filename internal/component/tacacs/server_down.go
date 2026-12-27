// Design: docs/architecture/aaa-tacacs.md -- TACACS+ servers that do not answer
// Related: authenticator.go -- AuthenticateWith, which passes a login's choice of servers
// Related: authorizer.go -- serverChoice, which makes the choice for a command
// Related: client.go -- sendReceive, which records each result, and exchange, which a check shares
// Related: ../aaa/server_monitor.go -- the up and down state and the check worker
// RFC: standards/rfc/short/rfc8907.md -- authentication START (Section 5.1), ERROR (Section 4.4)

package tacacs

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// newServerMonitor builds the up and down state of the client's usable servers.
// Servers with no usable source-address are never contacted and never checked
// in the background.
func (c *TacacsClient) newServerMonitor() *aaa.ServerMonitor {
	addresses := make([]string, 0, len(c.config.Servers))
	for _, srv := range c.config.Servers {
		if _, err := parseServerSource(srv); err != nil {
			continue
		}
		addresses = append(addresses, srv.Address)
	}
	return aaa.NewServerMonitor(aaa.ServerMonitorConfig{
		Protocol: backendName,
		Purpose:  aaa.PurposeLogin,
		Servers:  addresses,
		Check:    c.checkServer,
		Cause:    downCause,
		AllDown: "logins go to the next login method, and to the servers when there is no other; " +
			"command authorization uses the local profiles, unless strict-fallback is true",
		Logger: c.logger,
		Clock:  c.config.Clock,
	})
}

// orderServers answers the servers one request asks, in order, and the ones it
// leaves out because they are down.
func (c *TacacsClient) orderServers(choice aaa.ServerChoice) (order, skipped []TacacsServer) {
	return aaa.OrderServers(c.servers, c.config.Servers, func(srv TacacsServer) string { return srv.Address }, choice)
}

// noteExchange records what one request learned about the server at address.
// started is when the exchange began, on the monitor's clock, and err is what it
// answered.
//
// Only silenceError marks the server down. An ERROR reply and a refusal with
// invalid display text are answers: they arrive at once and show that the
// server is there. A reply Ze cannot use, such as a wrong shared secret or a
// grant with invalid display text, also arrives at once, so it leaves the state
// as it is.
func (c *TacacsClient) noteExchange(address string, started time.Time, err error) {
	if err == nil {
		c.servers.NoteAnswered(address)
		return
	}
	if errors.Is(err, errServerFailure) {
		c.servers.NoteAnswered(address)
		return
	}
	if textErr, ok := errors.AsType[replyTextError](err); ok {
		if isRefusalStatus(textErr.kind, textErr.status) {
			c.servers.NoteAnswered(address)
		}
		return
	}
	if _, silent := errors.AsType[silenceError](err); silent {
		c.servers.NoteUnanswered(address, started, downCause(err))
	}
}

// StopServerChecks ends the checks of servers that are down, and their
// warnings. The client still sends requests, in the order the state had. A
// caller that replaced the client but still owes it a request calls this first
// and Close last. Idempotent and safe for concurrent use.
func (c *TacacsClient) StopServerChecks() { c.servers.Close() }

// downCause words why a server is down for the log, the report and show aaa
// servers. No error of an exchange carries the shared secret. It is empty for a
// reply that Ze refused for another reason, which the monitor words.
func downCause(err error) string {
	failure := serverFailure{err: err}
	switch failure.class() {
	case failureRefused:
		return aaa.CauseRefused
	case failureTimeout:
		return aaa.CauseNoAnswer
	case failureBadSecret:
		return "its answer does not decode with the configured key: check the shared secret"
	case failureSource:
		var cause textbuf.Buffer
		cause.Str("its source-address is not usable (").Str(slogutil.BoundText(err.Error())).Str(")")
		return cause.String()
	case failureDown, failureOther:
	}
	// refuse-by-default: guards ServerMonitor.checkCause -- an empty cause has the monitor keep its own wording for a reply Ze refused.
	if _, silent := errors.AsType[silenceError](err); !silent {
		return ""
	}
	if errors.Is(err, io.EOF) {
		return "it closed the connection without an answer"
	}
	var cause textbuf.Buffer
	cause.Str("the connection to it failed (").Str(slogutil.BoundText(err.Error())).Str(")")
	return cause.String()
}

// checkServer asks a server that is down whether it answers again, with the
// login of a user no operator has. PASS, FAIL (including a refusal whose
// display text is not printable ASCII) and ERROR all count as an answer. A
// reply that does not decode with the configured key does not: no login could
// use such a server.
//
// The check has a connection of its own. It takes no part in the one exchange at
// a time of sendReceive, so a login never waits for a check. ctx ends it.
func (c *TacacsClient) checkServer(ctx context.Context, address string) error {
	index := slices.IndexFunc(c.config.Servers, func(srv TacacsServer) bool { return srv.Address == address })
	if index < 0 {
		return fmt.Errorf("tacacs: no server %s to check", address)
	}
	start := NewPAPAuthenStart(aaa.ServerCheckUser, rand.Text(), defaultService, "")
	defer clear(start.Data)

	buf := c.bufs.Get()
	defer c.releaseBuffer(buf)
	bodyLen, err := start.MarshalBinaryInto(buf[hdrLen:])
	if err != nil {
		return fmt.Errorf("%w: %w", errRequestInvalid, err)
	}
	sessionID, err := randomSessionID()
	if err != nil {
		return fmt.Errorf("generate session ID: %w", err)
	}

	conn, err := c.dialContext(ctx, c.config.Servers[index])
	if err != nil {
		return fmt.Errorf("connect %s: %w", address, err)
	}
	// Closing the connection is what ends a read that waits for the server. When
	// ctx ends, the second close of the two fails, and that says nothing.
	closeConn := func() {
		// refuse-by-default: guards checkServer -- the check's result is already settled or ctx ended it; a close error on its private connection changes no server state.
		if closeErr := conn.Close(); closeErr != nil {
			c.logger.Debug("TACACS+ close check connection", "server", address, "error", closeErr)
		}
	}
	stop := context.AfterFunc(ctx, closeConn)
	defer closeConn()
	defer stop()

	_, _, err = c.exchange(conn, buf, c.config.Servers[index], &Packet{
		Header: PacketHeader{
			Version:   start.Version(),
			Type:      typeAuthentication,
			SeqNo:     1,
			SessionID: sessionID,
		},
		Body: buf[hdrLen : hdrLen+bodyLen],
	})
	if err == nil {
		return nil
	}
	if errors.Is(err, errServerFailure) {
		return nil
	}
	if textErr, ok := errors.AsType[replyTextError](err); ok {
		if isRefusalStatus(textErr.kind, textErr.status) {
			return nil
		}
	}
	// The end of ctx closed the connection, so err names that and not the wait.
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("check %s: %w", address, ctxErr)
	}
	return err
}
