// Design: docs/architecture/aaa-tacacs.md -- RADIUS servers that do not answer
// Related: client.go -- askChosen, which walks the order and records each result
// Related: ../aaa/server_monitor.go -- the up and down state and the check worker
// RFC: standards/rfc/short/rfc2865.md -- Access-Request contents (Section 4.1), State (Section 5.24), keep-alives (Section 2.6)

package radius

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/core/clock"
)

// silentWait is the longest a server may leave a request without an answer
// before the end of the caller's time counts as its silence. It bounds the
// configured timeout, which can be as long as the caller's own limit.
const silentWait = 10 * time.Second

// errServerSilent reports that a server answered none of the transmissions of a
// request.
var errServerSilent = errors.New("the server did not answer")

// Three ways to give no usable answer have words of their own. Each is also an
// errServerSilent: the login waited as long.
var (
	errReplyMalformed  error = silenceError{"the answers of the server are malformed RADIUS packets; correct the server, or the proxy that changes them"}
	errReplyUnverified error = silenceError{"no answer of the server passed verification; check its shared secret"}
	errLookupTimeout   error = silenceError{"the host name of the server did not resolve in time"}
)

type silenceError struct{ text string }

func (e silenceError) Error() string { return e.text }

func (e silenceError) Unwrap() error { return errServerSilent }

// defaultNASIdentifier names this device for a client that was given no name.
const defaultNASIdentifier = "ze"

// acctSliceBudgetKey carries the per-server slice duration assigned by askChosen
// for Accounting-Request failover so requestEnded keeps its original signature.
type acctSliceBudgetKey struct{}

// waitedError is the error of a request that ended after the server had its
// time to answer. It keeps the text of its error and adds silence to its causes.
type waitedError struct {
	error
	silence error
}

func (e waitedError) Unwrap() []error { return []error{e.error, e.silence} }

// requestEnded is the error of a request whose context ended. started is when
// Ze began to wait for the server, and silence is what the server did until
// then. A caller that gave up, or whose time ended at once, says nothing about
// the server. A long schedule can exceed the time of one login, and the server
// would otherwise never be marked down.
func (c *Client) requestEnded(ctx context.Context, err error, started time.Time, silence error) error {
	if started.IsZero() {
		return err // local backoff before the first send is no wait for a reply
	}
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return err
	}
	threshold := min(c.config.Timeout, silentWait)
	if sliceBudget, ok := ctx.Value(acctSliceBudgetKey{}).(time.Duration); ok && sliceBudget > 0 {
		if half := sliceBudget / 2; half < threshold {
			threshold = half
		}
	}
	if time.Since(started) < threshold {
		return err
	}
	return waitedError{error: err, silence: silence}
}

// lookupFailed is the error of a request whose server address gave err when it
// was looked up. A lookup that timed out cost the login its wait, so it counts
// as a silence of the server. A name that does not exist fails at once.
func (c *Client) lookupFailed(ctx context.Context, err error, started time.Time) error {
	var netErr net.Error
	if !errors.As(err, &netErr) {
		return err
	}
	if !netErr.Timeout() {
		return err
	}
	if ctx.Err() != nil {
		return c.requestEnded(ctx, err, started, errLookupTimeout)
	}
	return waitedError{error: err, silence: errLookupTimeout}
}

// noteDiscard records why dispatchResponse discarded an answer to this waiter.
// Only the words of the cause depend on it.
func (w *responseWaiter) noteDiscard(verdict responseIntegrity) {
	if verdict == responseIntegrityMalformed {
		w.malformed.Store(true)
		return
	}
	w.unverified.Store(true)
}

// silence says what srv did with a request that got no usable answer. A
// malformed answer is named first: it passed the Response Authenticator, so the
// server sent it. Ze discards an unsigned answer before that check, and an
// unverified one failed it, so either can come from a host without the secret.
func (w *responseWaiter) silence(srv Server) error {
	if w.malformed.Load() {
		return errReplyMalformed
	}
	if w.unsignedDiscarded.Load() {
		return unsignedResponseError(srv)
	}
	if w.unverified.Load() {
		return errReplyUnverified
	}
	return errServerSilent
}

// downCause words why a server is down for the log, the report and show aaa
// servers. It is empty for an error that is no silence of the server.
func downCause(err error) string {
	if errors.Is(err, ErrUnsignedResponse) {
		return "its answers carry no Message-Authenticator: check its require-message-authenticator setting and its shared secret"
	}
	if errors.Is(err, errReplyMalformed) {
		return "its answers are malformed RADIUS packets: correct the server, or the proxy that changes them"
	}
	if errors.Is(err, errReplyUnverified) {
		return "its answers do not pass verification: check its shared secret and its require-message-authenticator setting"
	}
	if errors.Is(err, errLookupTimeout) {
		return "its host name did not resolve in time"
	}
	if errors.Is(err, errServerSilent) {
		return aaa.CauseNoAnswer
	}
	return ""
}

// newServerMonitor builds the up and down state of the client's usable servers.
// A server without a usable source address is excluded so Ze never sends a
// background check to it or reports it as silent.
func (c *Client) newServerMonitor() *aaa.ServerMonitor {
	addresses := make([]string, 0, len(c.config.Servers))
	for _, srv := range c.config.Servers {
		if srv.SourceErr != nil {
			continue
		}
		addresses = append(addresses, srv.Address)
	}
	allDown := "each request still asks the servers, because it has no other method"
	if c.config.Purpose == aaa.PurposeLogin {
		allDown = "logins go to the next login method, and to the servers when there is no other"
	}
	return aaa.NewServerMonitor(aaa.ServerMonitorConfig{
		Protocol: aaaName,
		Purpose:  c.config.Purpose,
		Servers:  addresses,
		Check:    c.checkServer,
		Cause:    downCause,
		AllDown:  allDown,
		Logger:   c.logger,
		Clock:    c.config.Clock,
	})
}

// route answers the servers pkt asks, in order, and the ones it leaves out
// because they are down.
//
// issuer is the address of the server whose State attribute pkt carries, or
// empty. RFC 2865 Section 5.24: "This Attribute is available to be sent by the
// server to the client in an Access-Challenge and MUST be sent unmodified from
// the client to the server in the new Access-Request reply to that challenge, if
// any." So such a request goes to that server only, even while it is down.
//
// An Accounting-Request on an authentication client follows the configured
// order and ignores down state. A dedicated accounting client
// (MonitorAccounting / EnableAccountingMonitor) orders healthy servers first
// and tries down accounting servers last without ever skipping them.
func (c *Client) route(pkt *Packet, choice aaa.ServerChoice, issuer string) (order, skipped []Server) {
	if pkt.Code != CodeAccessRequest {
		if pkt.Code == CodeAccountingReq && c.monitorAccounting.Load() {
			return aaa.OrderServers(c.servers, c.config.Servers, func(srv Server) string { return srv.Address }, aaa.AnyServer)
		}
		return c.config.Servers, nil
	}
	if issuer != "" {
		index := slices.IndexFunc(c.config.Servers, func(srv Server) bool { return srv.Address == issuer })
		if index >= 0 {
			return c.config.Servers[index : index+1], nil
		}
	}
	return aaa.OrderServers(c.servers, c.config.Servers, func(srv Server) string { return srv.Address }, choice)
}

// noteResult records what an Access-Request learned about server. started is
// when the request began, on the monitor's clock, and err is what exchange
// answered.
//
// Only an error that cost the login its wait marks the server down: no answer at
// all, or answers Ze had to discard. A reply under the wrong shared secret is
// one of those, because it cannot be told from a forged one. Every other error
// leaves the state as it is.
func (c *Client) noteResult(server string, started time.Time, err error) {
	if err == nil {
		c.servers.NoteAnswered(server)
		return
	}
	if cause := downCause(err); cause != "" {
		c.servers.NoteUnanswered(server, started, cause)
	}
}

// sendLogin sends pkt to the servers choice allows and answers the reply with
// the address of the server that gave it. issuer is that address from the reply
// before, for a request that carries its State, and empty otherwise.
func (c *Client) sendLogin(ctx context.Context, pkt *Packet, choice aaa.ServerChoice, issuer string) (*Packet, string, error) {
	return c.askChosen(ctx, pkt, choice, issuer, nil)
}

// checkServer asks a server that is down whether it answers again. It sends the
// transmissions a login sends, at the same intervals, until ctx ends: the
// monitor gives one check aaa.ServerCheckInterval, which can cut a long
// configured schedule short. Any reply that passes the checks of a login's reply
// (dispatchResponse) counts, an Access-Reject included.
//
// RFC 2865 Section 2.6 says of test requests sent to learn whether a server is
// alive: "This practice is strongly discouraged, since it adds to load and
// harms scalability without providing any additional useful information." Ze
// therefore sends one only while a server is down, where the answer is what
// returns the server to use.
func (c *Client) checkServer(ctx context.Context, address string) error {
	if c.monitorAccounting.Load() && c.config.Purpose == "" {
		return c.waitAccountingCooldown(ctx)
	}
	index := slices.IndexFunc(c.config.Servers, func(srv Server) bool { return srv.Address == address })
	if index < 0 {
		return fmt.Errorf("radius: no server %s to check", address)
	}
	srv := c.config.Servers[index]
	if srv.SourceErr != nil {
		return srv.SourceErr
	}
	auth, err := RandomAuthenticator()
	if err != nil {
		return err // RandomAuthenticator names itself in its error
	}
	// RFC 2865 Section 4.1: "An Access-Request MUST contain either a
	// User-Password or a CHAP-Password or a State." and "An Access-Request MUST
	// contain either a NAS-IP-Address attribute or a NAS-Identifier attribute
	// (or both)." Client.exchange attaches per-server NAS-IP-Address for a
	// concrete IPv4 source and keeps NAS-Identifier alone under auto.
	attrs := []Attr{
		{Type: AttrUserName, Value: []byte(aaa.ServerCheckUser)},
		{Type: AttrUserPassword, Value: []byte(rand.Text())},
		{Type: AttrNASIdentifier, Value: []byte(c.nasIdentifier())},
	}
	_, err = c.Exchange(ctx, &Packet{
		Code:          CodeAccessRequest,
		Identifier:    c.NextID(),
		Authenticator: auth,
		Attrs:         attrs,
	}, srv)
	return err
}

// waitAccountingCooldown holds an unresponsive accounting server marked down for
// aaa.ServerCheckInterval without sending Access-Request probes to its
// accounting port, then returns nil so the next Accounting-Request probes it.
func (c *Client) waitAccountingCooldown(ctx context.Context) error {
	clk := c.config.Clock
	if clk == nil {
		clk = clock.RealClock{}
	}
	fired := make(chan struct{}, 1)
	timer := clk.AfterFunc(aaa.ServerCheckInterval, func() {
		select {
		case fired <- struct{}{}:
		default:
		}
	})
	defer timer.Stop()
	select {
	case <-fired:
		return nil
	case <-c.done:
		return errors.New("radius: client closed")
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil
		}
		return ctx.Err()
	}
}

// nasIdentifier is the name the checks give this device.
func (c *Client) nasIdentifier() string {
	if c.config.NASIdentifier == "" {
		return defaultNASIdentifier
	}
	return c.config.NASIdentifier
}

// StopServerChecks ends the checks of servers that are down, and their
// warnings. The client still sends requests, in the order the state had. A
// caller that replaced the client but still owes it a request calls this first
// and Close last. Idempotent and safe for concurrent use.
func (c *Client) StopServerChecks() { c.servers.Close() }
