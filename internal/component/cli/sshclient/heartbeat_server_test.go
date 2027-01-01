// Design: docs/architecture/ssh/README.md -- the router's end of the heartbeat, as the client tests need it
// Related: heartbeat_client_test.go -- the tests that use this server
// Related: heartbeat_settings_test.go -- the tests that use this server

package sshclient

import (
	"errors"
	"net"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/core/env"
)

const (
	heartbeatTestUser     = "operator"
	heartbeatTestPassword = "heartbeat-pass"
	heartbeatTestWait     = 20 * time.Second

	eventAnnounce = "announce"
	eventSession  = "session"
)

// heartbeatTestServer is a real SSH server of the x/crypto library that takes
// many connections. Set the exported-looking hooks before start; each one counts
// from 1.
type heartbeatTestServer struct {
	// signer answers the host key of a connection. Nil uses one key for all.
	signer func(connection int) ssh.Signer
	// password judges a login whose user and password are right. Nil accepts.
	password func(login int) error
	// drop closes a connection before the SSH handshake. Nil drops none.
	drop func(connection int) bool
	// oldDaemon answers the announcement with a failure, and silent never
	// answers it.
	oldDaemon bool
	silent    bool

	creds Credentials
	conns chan *heartbeatTestConn
	wg    sync.WaitGroup

	mu          sync.Mutex
	connections int
	logins      int
	open        []net.Conn
}

// heartbeatTestConn is one connection that logged in.
type heartbeatTestConn struct {
	server *ssh.ServerConn
	closed chan struct{}

	mu           sync.Mutex
	events       []string
	announcement []byte
}

// heartbeatTestEnvironment leaves the client with no settings of its own, and
// answers the folder of its configuration, which does not exist.
func heartbeatTestEnvironment(t *testing.T) (home, configDir string) {
	t.Helper()
	home = hostKeyTestEnvironment(t)
	configDir = filepath.Join(home, "configuration")
	t.Setenv("ze.config.dir", configDir)
	env.ClearCLI()
	env.ResetCache()
	t.Cleanup(env.ClearCLI)
	return home, configDir
}

func (s *heartbeatTestServer) start(t *testing.T) {
	t.Helper()
	if s.signer == nil {
		key := hostKeyTestSigner(t)
		s.signer = func(int) ssh.Signer { return key }
	}
	s.conns = make(chan *heartbeatTestConn, 64)
	var listen net.ListenConfig
	listener, err := listen.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	host, port, err := net.SplitHostPort(listener.Addr().String())
	require.NoError(t, err)
	s.creds = Credentials{Host: host, Port: port, Username: heartbeatTestUser, Auth: heartbeatTestPassword}
	s.wg.Go(func() { s.accept(listener) })
	t.Cleanup(func() {
		_ = listener.Close()
		s.mu.Lock()
		for _, conn := range s.open {
			_ = conn.Close()
		}
		s.mu.Unlock()
		s.wg.Wait()
	})
}

func (s *heartbeatTestServer) accept(listener net.Listener) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		s.connections++
		number := s.connections
		s.open = append(s.open, conn)
		s.mu.Unlock()
		if s.drop != nil && s.drop(number) {
			_ = conn.Close()
			continue
		}
		s.wg.Go(func() { s.serve(conn, s.signer(number)) })
	}
}

func (s *heartbeatTestServer) serve(raw net.Conn, signer ssh.Signer) {
	defer raw.Close() //nolint:errcheck // test transport
	config := &ssh.ServerConfig{PasswordCallback: func(meta ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
		s.mu.Lock()
		s.logins++
		login := s.logins
		s.mu.Unlock()
		if meta.User() != heartbeatTestUser || string(password) != heartbeatTestPassword {
			return nil, errors.New("the client sent another login than the one it holds")
		}
		if s.password == nil {
			return &ssh.Permissions{}, nil
		}
		return &ssh.Permissions{}, s.password(login)
	}}
	config.AddHostKey(signer)
	server, channels, requests, err := ssh.NewServerConn(raw, config)
	if err != nil {
		return
	}
	conn := &heartbeatTestConn{server: server, closed: make(chan struct{})}
	defer close(conn.closed)
	s.wg.Go(func() { s.answerRequests(conn, requests) })
	s.conns <- conn
	for proposed := range channels {
		conn.record(eventSession)
		channel, channelRequests, err := proposed.Accept()
		if err != nil {
			return
		}
		s.wg.Go(func() { serveHeartbeatTestSession(channel, channelRequests) })
	}
}

func (s *heartbeatTestServer) answerRequests(conn *heartbeatTestConn, requests <-chan *ssh.Request) {
	for request := range requests {
		if request.Type != ClientRequestName {
			_ = request.Reply(false, nil)
			continue
		}
		conn.record(eventAnnounce)
		conn.mu.Lock()
		conn.announcement = slices.Clone(request.Payload)
		conn.mu.Unlock()
		if s.silent {
			continue
		}
		_ = request.Reply(!s.oldDaemon, nil)
	}
}

// serveHeartbeatTestSession accepts the ze-cli subsystem and one command, and
// refuses a terminal.
func serveHeartbeatTestSession(channel ssh.Channel, requests <-chan *ssh.Request) {
	for request := range requests {
		switch request.Type {
		case "env", "subsystem":
			_ = request.Reply(true, nil)
		case "exec":
			_ = request.Reply(true, nil)
			_, _ = channel.Write([]byte("done\n"))
			_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{}))
			_ = channel.Close()
		default: // The test has no terminal to give.
			_ = request.Reply(false, nil)
		}
	}
}

func (s *heartbeatTestServer) counts() (connections, logins int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.connections, s.logins
}

// next answers the next connection that logged in.
func (s *heartbeatTestServer) next(t *testing.T) *heartbeatTestConn {
	t.Helper()
	select {
	case conn := <-s.conns:
		return conn
	case <-time.After(heartbeatTestWait):
		t.Fatal("no connection logged in")
		return nil
	}
}

// openSession opens a ze-cli session to the server, and answers both ends.
func (s *heartbeatTestServer) openSession(t *testing.T) (*CLIChannel, *ssh.Client, *heartbeatTestConn) {
	t.Helper()
	channel, client, err := OpenCLISubsystem(t.Context(), s.creds)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = client.Close()
		heartbeatTestEnded(t, channel.Heartbeat().done, "the client left a goroutine after the connection closed")
	})
	return channel, client, s.next(t)
}

func (c *heartbeatTestConn) record(event string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events = append(c.events, event)
}

func (c *heartbeatTestConn) seen() (events []string, announcement []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.events), slices.Clone(c.announcement)
}

// beat sends one heartbeat and answers what the client said.
func (c *heartbeatTestConn) beat(t *testing.T, message HeartbeatMessage) HeartbeatAnswer {
	t.Helper()
	ok, payload, err := c.server.SendRequest(HeartbeatRequestName, true, message.Payload())
	require.NoError(t, err)
	require.True(t, ok, "the client answered a heartbeat with a failure")
	answer, err := ParseHeartbeatAnswer(payload)
	require.NoError(t, err)
	require.Equal(t, message.Apply(), answer.Apply)
	return answer
}

// beatUntil sends heartbeats until done is true, and answers the last answer.
func (c *heartbeatTestConn) beatUntil(t *testing.T, message HeartbeatMessage, done func(HeartbeatAnswer) bool) HeartbeatAnswer {
	t.Helper()
	var answer HeartbeatAnswer
	heartbeatTestPoll(t, func() bool {
		answer = c.beat(t, message)
		return done(answer)
	})
	return answer
}

func loginWorked(answer HeartbeatAnswer) bool { return answer.LoginWorked }

func heartbeatTestMessage(t *testing.T, interval, lossLimit uint8, apply uint64) HeartbeatMessage {
	t.Helper()
	timing, err := NewHeartbeatTiming(interval, lossLimit)
	require.NoError(t, err)
	message, err := NewHeartbeatMessage(timing, apply)
	require.NoError(t, err)
	return message
}

// heartbeatTestPoll asks done again until it is true.
func heartbeatTestPoll(t *testing.T, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(heartbeatTestWait)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatal("the awaited state did not arrive")
		}
		<-time.After(5 * time.Millisecond)
	}
}

// heartbeatTestEnded waits for ended, and fails with problem when it stays open.
func heartbeatTestEnded(t *testing.T, ended <-chan struct{}, problem string) {
	t.Helper()
	select {
	case <-ended:
	case <-time.After(heartbeatTestWait):
		t.Error(problem)
	}
}
