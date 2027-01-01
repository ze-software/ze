// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: listener.go -- TCP admission

package sourceaccess

import (
	"errors"
	"net"
	"testing"
)

type pending struct {
	net.Conn
	peer   net.Addr
	closed bool
}

func (c *pending) RemoteAddr() net.Addr { return c.peer }
func (c *pending) Close() error {
	c.closed = true
	return nil
}

type arrivals struct {
	net.Listener
	queue []*pending
}

func (a *arrivals) Accept() (net.Conn, error) {
	if len(a.queue) == 0 {
		return nil, net.ErrClosed
	}
	c := a.queue[0]
	a.queue = a.queue[1:]
	return c, nil
}

func client(src string) *pending {
	return &pending{peer: &net.TCPAddr{IP: net.ParseIP(src)}}
}

// socketOf answers the socket that Accept wrapped to count it.
func socketOf(conn net.Conn) net.Conn {
	placed, ok := conn.(*placedConn)
	if !ok {
		return nil
	}
	return placed.Conn
}

// VALIDATES: a refusal closes the socket before returning the next client.
func TestListenerClosesRefusedAndReturnsNext(t *testing.T) {
	first, second := client(host), client(other)
	var c Counters
	l := NewListener(&arrivals{queue: []*pending{first, second}}, build(t, nil, []string{host}), &c)
	got, err := l.Accept()
	if err != nil || socketOf(got) != second || second.closed || !first.closed || c.Denied() != 1 {
		t.Fatalf("Accept = %v, %v, closed %t/%t, denied %d", got, err, first.closed, second.closed, c.Denied())
	}
}

// PREVENTS: an unreadable source bypassing a deny list or hiding a listener error.
func TestListenerRefusesUnreadableSource(t *testing.T) {
	var missing *net.TCPAddr
	clients := []*pending{{}, {peer: missing}, {peer: &net.UnixAddr{}}, client("invalid")}
	var c Counters
	l := NewListener(&arrivals{queue: clients}, build(t, nil, []string{host}), &c)
	if got, err := l.Accept(); got != nil || !errors.Is(err, net.ErrClosed) {
		t.Fatalf("Accept = %v, %v", got, err)
	}
	for i, conn := range clients {
		if !conn.closed {
			t.Errorf("client %d still open", i)
		}
	}
	if c.NotAllowed() != 4 {
		t.Fatalf("unreadable refusals = %d", c.NotAllowed())
	}
}

// VALIDATES: changing a live policy affects new connections and leaves sessions intact.
func TestListenerSwapsPolicyWithoutRebind(t *testing.T) {
	session, blocked, next := client(host), client(host), client(other)
	l := NewListener(&arrivals{queue: []*pending{session, blocked, next}}, build(t, []string{host}, nil), new(Counters))
	if got, err := l.Accept(); err != nil || socketOf(got) != session {
		t.Fatalf("first Accept = %v, %v", got, err)
	}
	l.SetPolicy(build(t, []string{other}, nil))
	if got, err := l.Accept(); err != nil || socketOf(got) != next || session.closed || !blocked.closed || next.closed {
		t.Fatalf("after swap Accept = %v, %v, closed %t/%t/%t", got, err, session.closed, blocked.closed, next.closed)
	}
}
