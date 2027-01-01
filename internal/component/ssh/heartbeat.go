// Design: docs/architecture/ssh/README.md -- the router's end of the heartbeat of commit monitored
// Detail: heartbeat_admit.go -- monitoredSession, which judges whether a session can be monitored
// Related: ssh.go -- Server.Start, which installs the announcement handler
// Related: ../cli/sshclient/heartbeat_wire.go -- the two requests and their payloads

package ssh

import (
	"context"
	"errors"
	"fmt"
	"net"

	"charm.land/ssh"
	gossh "golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/config/confirm"
)

// errHeartbeatRefused is a failure in reply to a heartbeat. The client announced
// that it answers them, so a failure is no answer.
var errHeartbeatRefused = errors.New("the client answered the heartbeat with a failure")

// connectionClientKey is the key of the connection's announcedClient in its
// ssh.Context.
type connectionClientKey struct{}

// announcedClient is what the Ze client of one connection said of itself. A nil
// announcedClient is a client that announced nothing.
type announcedClient interface{ announcedClient() }

// heartbeatClient answers heartbeats. operator is what its user asked for.
type heartbeatClient struct {
	operator sshclient.OperatorHeartbeat
	sender   *heartbeatSender
}

// outOfRangeClient announced a value that this router does not accept.
type outOfRangeClient struct {
	reason *sshclient.HeartbeatRangeError
}

func (*heartbeatClient) announcedClient()  {}
func (*outOfRangeClient) announcedClient() {}

// withClientAnnouncement has the server answer the announcement of a Ze client.
func withClientAnnouncement(srv *ssh.Server) error {
	if srv.RequestHandlers == nil {
		srv.RequestHandlers = make(map[string]ssh.RequestHandler)
	}
	srv.RequestHandlers[sshclient.ClientRequestName] = keepAnnouncement
	return nil
}

// keepAnnouncement keeps the first announcement of a connection, and answers
// whether it kept this one. The library replies with that answer. It runs on the
// goroutine that serves the connection's requests one by one, so nothing else
// writes the key.
func keepAnnouncement(ctx ssh.Context, _ *ssh.Server, request *gossh.Request) (kept bool, payload []byte) {
	if ctx.Value(connectionClientKey{}) != nil {
		return false, nil
	}
	operator, err := sshclient.ParseOperatorHeartbeat(request.Payload)
	if outOfRange, ok := errors.AsType[*sshclient.HeartbeatRangeError](err); ok {
		ctx.SetValue(connectionClientKey{}, &outOfRangeClient{reason: outOfRange})
		return true, nil
	}
	if err != nil {
		// A payload that is no announcement. The client reads the failure and goes
		// on, and a monitored commit is refused as for one that said nothing.
		return false, nil
	}
	conn, ok := ctx.Value(ssh.ContextKeyConn).(gossh.Conn)
	if !ok {
		panic("BUG: ssh: a global request arrived on a connection that the library did not store")
	}
	sender := &heartbeatSender{conn: conn, closed: ctx.Done(), requests: make(chan heartbeatRequest)}
	// One worker for the life of the connection: it ends when ctx does, and a
	// request that it waits on ends with the connection.
	go sender.run()
	ctx.SetValue(connectionClientKey{}, &heartbeatClient{operator: operator, sender: sender})
	return true, nil
}

// heartbeatSender sends the heartbeats of one connection, one at a time. Every
// session of the connection shares it, because the answers of an SSH connection
// carry no name: two requests in flight could not be told apart.
//
// The SSH library waits for an answer with no way to stop, so the worker does
// that wait and a caller can leave. The worker takes the next heartbeat only when
// the one before it was answered or the connection closed. An answer that comes
// after its caller left goes to that caller's own channel, which nobody reads.
// Safe for concurrent use.
type heartbeatSender struct {
	conn gossh.Conn
	// closed is closed when the connection ends.
	closed <-chan struct{}
	// requests has no buffer, so a heartbeat is handed over only when the worker
	// is free to send it.
	requests chan heartbeatRequest
}

type heartbeatRequest struct {
	message sshclient.HeartbeatMessage
	// result MUST have room for one value: the worker never waits for a caller.
	result chan<- heartbeatResult
}

type heartbeatResult struct {
	answer sshclient.HeartbeatAnswer
	err    error
}

func (s *heartbeatSender) run() {
	for {
		select {
		case <-s.closed:
			return
		case request := <-s.requests:
			answer, err := s.send(request.message)
			request.result <- heartbeatResult{answer: answer, err: err}
		}
	}
}

// send puts one heartbeat on the connection and waits for the reply.
func (s *heartbeatSender) send(message sshclient.HeartbeatMessage) (sshclient.HeartbeatAnswer, error) {
	success, payload, err := s.conn.SendRequest(sshclient.HeartbeatRequestName, true, message.Payload())
	if err != nil {
		// The library fails a request only when the connection can carry no more.
		return sshclient.HeartbeatAnswer{}, fmt.Errorf("%w: %w", net.ErrClosed, err)
	}
	if !success {
		return sshclient.HeartbeatAnswer{}, errHeartbeatRefused
	}
	answer, err := sshclient.ParseHeartbeatAnswer(payload)
	if err != nil {
		return sshclient.HeartbeatAnswer{}, fmt.Errorf("the client answered the heartbeat with data that Ze cannot read: %w", err)
	}
	return answer, nil
}

// exchange sends message when no earlier heartbeat waits for its answer, and
// waits for the answer to it.
func (s *heartbeatSender) exchange(ctx context.Context, message sshclient.HeartbeatMessage) (sshclient.HeartbeatAnswer, error) {
	if err := ctx.Err(); err != nil {
		return sshclient.HeartbeatAnswer{}, err
	}
	result := make(chan heartbeatResult, 1)
	select {
	case s.requests <- heartbeatRequest{message: message, result: result}:
	case <-s.closed:
		return sshclient.HeartbeatAnswer{}, net.ErrClosed
	case <-ctx.Done():
		return sshclient.HeartbeatAnswer{}, ctx.Err()
	}
	// The worker has it, and answers even when the connection closes.
	select {
	case got := <-result:
		return got.answer, got.err
	case <-ctx.Done():
		return sshclient.HeartbeatAnswer{}, ctx.Err()
	}
}

// monitoredHeartbeat is the confirm.Heartbeat of one monitored commit: the
// connection's sender, with the values agreed for that commit.
type monitoredHeartbeat struct {
	sender *heartbeatSender
	timing sshclient.HeartbeatTiming
}

var _ confirm.Heartbeat = (*monitoredHeartbeat)(nil)

// Exchange implements confirm.Heartbeat.
func (h *monitoredHeartbeat) Exchange(ctx context.Context, apply uint64) (confirm.HeartbeatAnswer, error) {
	message, err := sshclient.NewHeartbeatMessage(h.timing, apply)
	if err != nil {
		return confirm.HeartbeatAnswer{}, err
	}
	answer, err := h.sender.exchange(ctx, message)
	if err != nil {
		return confirm.HeartbeatAnswer{}, err
	}
	return confirm.HeartbeatAnswer{Apply: answer.Apply, LoggedIn: answer.LoginWorked}, nil
}
