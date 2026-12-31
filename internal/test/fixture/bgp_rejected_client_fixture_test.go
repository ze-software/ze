// Design: docs/functional-tests.md -- service clients that read what a daemon serves

package fixture

import (
	"net"
	"os"
	"slices"
	"testing"
)

// VALIDATES: client/bgp-rejected passes on one Cease, Connection Rejected and a
// close alone.
// PREVENTS: an OPEN, another Cease subcode, a second message, a silent close or
// a connection left open read as the refusal of RFC 4486 Section 4.
func TestJudgeBGPRejected(t *testing.T) {
	otherSubcode := slices.Clone(connectionRejected)
	otherSubcode[20] = 0x07
	open := slices.Clone(connectionRejected)
	open[18] = 0x01
	cases := []struct {
		name    string
		answer  []byte
		readErr error
		want    string
	}{
		{"the notification, then closed", connectionRejected, nil, ""},
		{"closed in silence", nil, nil, "closed with no NOTIFICATION"},
		{"held open in silence", nil, os.ErrDeadlineExceeded, "was not closed"},
		{"an OPEN", open, nil, "it read "},
		{"another subcode", otherSubcode, nil, "it read "},
		{"cut short", connectionRejected[:20], nil, "it read "},
		{"one octet more", append(slices.Clone(connectionRejected), 0xFF), nil, "it read "},
		{"the notification, held open", connectionRejected, os.ErrDeadlineExceeded, "was not closed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := judgeBGPRejected(c.answer, c.readErr)
			if c.want != "" {
				wantSourceError(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// VALIDATES: the client reads what a real listener sends, to its close.
// PREVENTS: a verdict taken from the first octets while more follow.
func TestBGPRejectedReadsToTheClose(t *testing.T) {
	cases := []struct {
		name string
		sent []byte
		want string
	}{
		{"rejected", connectionRejected, ""},
		{"rejected twice", slices.Concat(connectionRejected, connectionRejected), "was not rejected by"},
		{"silent", nil, "was not rejected by"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			served := make(chan error, 1)
			go func() {
				conn, err := listener.Accept()
				if err != nil {
					served <- err
					return
				}
				_, _ = conn.Write(c.sent) //nolint:errcheck // the client judges what arrived
				served <- conn.Close()
			}()
			err = bgpRejected(t.Context(), []string{"127.0.0.1", listener.Addr().String()})
			if closeErr := listener.Close(); closeErr != nil {
				t.Error(closeErr)
			}
			if serveErr := <-served; serveErr != nil {
				t.Error(serveErr)
			}
			if c.want != "" {
				wantSourceError(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
