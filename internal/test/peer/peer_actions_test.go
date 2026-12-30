// Design: docs/architecture/testing/ci-format.md -- the actions of a peer block
// Related: peer_actions.go -- runActions, the code under test

package peer

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestActionAfterRewriteNeedsNoMessage proves that an action written after a
// rewrite runs at once, with the file in place, while the daemon says nothing more.
//
// The method is a socket pair on which the far side plays the daemon. It sends the
// one message the script expects, then only reads. The action has to arrive, and
// the file has to exist by then.
//
// VALIDATES: a script can write a file that arms something and then send or close
//
//	(gr-queued-update-retained.ci, gr-eor-during-departure.ci).
//
// PREVENTS: a send or a close that waits for a message nobody sends, so the test
//
//	stops at a step that blames the daemon.
func TestActionAfterRewriteNeedsNoMessage(t *testing.T) {
	const refresh = "FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF00170500010001"
	cases := map[string]struct {
		action string
		want   string // the bytes the daemon reads, empty for a close
	}{
		"send":  {action: "action=send:conn=1:seq=2:hex=" + refresh, want: refresh},
		"close": {action: "action=close:conn=1:seq=2"},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			source, dest := filepath.Join(dir, "marker"), filepath.Join(dir, "written")
			if err := os.WriteFile(source, []byte("marker"), 0o600); err != nil {
				t.Fatal(err)
			}
			peer, err := New(&Config{
				Mode: ModeCheck,
				Expect: []string{
					"expect=bgp:conn=1:seq=1:hex=" + unmetEOR,
					"action=rewrite:conn=1:seq=1:source=" + source + ":dest=" + dest,
					test.action,
				},
				Output: new(bytes.Buffer),
			})
			if err != nil {
				t.Fatalf("new peer: %v", err)
			}

			local, remote := net.Pipe()
			defer remote.Close() //nolint:errcheck // test socket
			checked := make(chan error, 1)
			go func() { checked <- playSilentDaemon(remote, dest, test.want) }()

			result := peer.handleConnection(t.Context(), local)
			if err := local.Close(); err != nil {
				t.Fatalf("close the peer's side: %v", err)
			}
			if err := <-checked; err != nil {
				t.Fatal(err)
			}
			if !result.Success {
				t.Fatalf("peer failed: %v", result.Error)
			}
		})
	}
}

// playSilentDaemon opens the session, sends an End-of-RIB and then only reads. It
// requires the frame want, or the end of the connection when want is empty, and
// that the file written exists by then.
func playSilentDaemon(conn net.Conn, written, want string) error {
	defer conn.Close() //nolint:errcheck // test socket, a failed check ends the peer
	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return err
	}
	if _, err := conn.Write(minimalOpenMsg(65001)); err != nil {
		return err
	}
	reader := newMessageReader(conn)
	for range 2 { // the peer's OPEN and KEEPALIVE
		if _, _, err := reader.readMessage(); err != nil {
			return err
		}
	}
	eor, err := hex.DecodeString(unmetEOR)
	if err != nil {
		return err
	}
	if err := sendAndReadReply(conn, eor); err != nil {
		return err
	}
	header, body, err := reader.readMessage()
	if _, statErr := os.Stat(written); statErr != nil {
		return fmt.Errorf("the action ran before the rewrite: %w", statErr)
	}
	if want == "" {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return fmt.Errorf("the peer did not close after the rewrite: %w", err)
	}
	if err != nil {
		return fmt.Errorf("nothing came after the rewrite: %w", err)
	}
	if got := fmt.Sprintf("%X%X", header, body); got != want {
		return fmt.Errorf("after the rewrite the peer sent %s, want %s", got, want)
	}
	return nil
}
