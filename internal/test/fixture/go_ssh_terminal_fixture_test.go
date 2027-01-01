package fixture

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

// goSSHSeen is what the server of a test learned about its one client.
type goSSHSeen struct {
	// announced holds the global requests that the client sent by itself.
	announced []string
	// known is the client's answer to a global request that it cannot know.
	known bool
	size  goSSHTerminalSize
	line  string
}

// serveGoSSHTerminal serves one connection: it asks the client a question that no
// SSH client knows, then runs one shell that reads a line, writes it back and ends.
func serveGoSSHTerminal(listener net.Listener, config *ssh.ServerConfig) (goSSHSeen, error) {
	var seen goSSHSeen
	raw, err := listener.Accept()
	if err != nil {
		return seen, err
	}
	defer raw.Close() //nolint:errcheck // test teardown
	conn, channels, requests, err := ssh.NewServerConn(raw, config)
	if err != nil {
		return seen, err
	}
	announced := make(chan []string, 1)
	go collectGoSSHRequests(requests, announced)

	seen.known, _, err = conn.SendRequest("question@example.com", true, nil)
	if err != nil {
		return seen, fmt.Errorf("the client did not answer the question: %w", err)
	}
	opened, isOpen := <-channels
	if !isOpen {
		return seen, errors.New("the client opened no session")
	}
	channel, channelRequests, err := opened.Accept()
	if err != nil {
		return seen, err
	}
	if seen.size, err = awaitGoSSHShell(channelRequests); err != nil {
		return seen, err
	}
	if seen.line, err = bufio.NewReader(channel).ReadString('\r'); err != nil {
		return seen, fmt.Errorf("read the line typed: %w", err)
	}
	if _, err := io.WriteString(channel, "read "+seen.line); err != nil {
		return seen, err
	}
	if _, err := channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0})); err != nil {
		return seen, err
	}
	if err := channel.Close(); err != nil {
		return seen, err
	}
	// The client closes the connection when its shell has ended.
	seen.announced = <-announced
	return seen, nil
}

// collectGoSSHRequests answers the names of the global requests of a connection,
// once the connection has ended.
func collectGoSSHRequests(requests <-chan *ssh.Request, announced chan<- []string) {
	var names []string
	for request := range requests {
		names = append(names, request.Type)
		if request.WantReply {
			_ = request.Reply(false, nil) //nolint:errcheck // the connection may have ended, which ends this loop
		}
	}
	announced <- names
}

// awaitGoSSHShell accepts the requests of a session until the client asks for its
// shell, and answers the terminal that it asked for before.
func awaitGoSSHShell(requests <-chan *ssh.Request) (goSSHTerminalSize, error) {
	var size goSSHTerminalSize
	for request := range requests {
		if request.Type == "pty-req" {
			var terminal struct {
				Term                         string
				Columns, Rows, Width, Height uint32
				Modes                        string
			}
			if err := ssh.Unmarshal(request.Payload, &terminal); err != nil {
				return size, err
			}
			size = goSSHTerminalSize{rows: int(terminal.Rows), cols: int(terminal.Columns)}
		}
		if err := request.Reply(true, nil); err != nil {
			return size, err
		}
		if request.Type == "shell" {
			go ssh.DiscardRequests(requests)
			return size, nil
		}
	}
	return size, errors.New("the client asked for no shell")
}

// TestGoSSHTerminal logs in on a server of the test and types one line.
//
// VALIDATES: the client announces nothing, answers a global request that it does not
// know with a failure and stays connected, asks for a terminal of the size it has,
// carries both directions, and ends with the shell.
// PREVENTS: a .ci that means to test a client that is not Ze's, with a client that
// answers as Ze's does, or that ends at the first request it does not know.
func TestGoSSHTerminal(t *testing.T) {
	_, hostKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(hostKey)
	if err != nil {
		t.Fatal(err)
	}
	config := &ssh.ServerConfig{PasswordCallback: func(conn ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
		if conn.User() != "alice" {
			return nil, fmt.Errorf("user %q", conn.User())
		}
		if string(password) != "testpass" {
			return nil, errors.New("wrong password")
		}
		return &ssh.Permissions{}, nil
	}}
	config.AddHostKey(signer)
	listener, err := new(net.ListenConfig).Listen(t.Context(), protocolTCP, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close() //nolint:errcheck // test teardown

	type served struct {
		seen goSSHSeen
		err  error
	}
	done := make(chan served, 1)
	go func() {
		seen, err := serveGoSSHTerminal(listener, config)
		done <- served{seen: seen, err: err}
	}()

	var screen bytes.Buffer
	size := goSSHTerminalSize{rows: 30, cols: 160}
	// The session copies its two output streams at the same time. A bare Buffer
	// reads from both by itself, which races. Here only a write reaches it, and the
	// server writes on one stream alone.
	output := struct{ io.Writer }{&screen}
	if err := goSSHSession(t.Context(), listener.Addr().String(), "alice", size, strings.NewReader("show version\r"), output); err != nil {
		t.Fatal(err)
	}
	got := <-done
	if got.err != nil {
		t.Fatal(got.err)
	}
	if len(got.seen.announced) != 0 {
		t.Errorf("the client announced %q, want nothing", got.seen.announced)
	}
	if got.seen.known {
		t.Error("the client accepted a global request that it cannot know")
	}
	if got.seen.size != size {
		t.Errorf("the client asked for a terminal of %+v, want %+v", got.seen.size, size)
	}
	if got.seen.line != "show version\r" {
		t.Errorf("the shell read %q", got.seen.line)
	}
	if screen.String() != "read show version\r" {
		t.Errorf("the client showed %q", screen.String())
	}
}

// TestGoSSHTerminalArguments holds the arguments that the fixture needs.
//
// VALIDATES: the address and the user are both needed.
// PREVENTS: a login as nobody that a test reads as a refusal of the daemon.
func TestGoSSHTerminalArguments(t *testing.T) {
	for _, args := range [][]string{nil, {"127.0.0.1:22"}, {"127.0.0.1:22", "alice", "more"}} {
		err := goSSHTerminal(t.Context(), args)
		if err == nil {
			t.Fatalf("%q passed", args)
		}
		if !strings.Contains(err.Error(), "usage: "+goSSHTerminalName) {
			t.Errorf("%q: %v, want the usage", args, err)
		}
	}
}
