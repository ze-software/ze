// Design: docs/architecture/exabgp-bridge.md -- standalone MuxConn flush dispatches request peer <sel> flush.
// Related: bridge_muxconn.go -- formatFlushRequest and MuxConn wire helpers.

package bridge

import (
	"bufio"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: AC-5, standalone bridge flush formats and dispatches
// `request peer <selector> flush` through `ze-plugin-engine:dispatch-command`
// (matching bridgerun/script.go), acks the script on success, and writes the
// ExaBGP error answer when ze refuses the flush.
// PREVENTS: standalone bridge flushes sending the stale `ze-bgp:peer-flush`
// method or answering `done` when the flush barrier failed.
func TestBridgeFlushReachesRegisteredRPC(t *testing.T) {
	const (
		dispatchVerb     = "ze-plugin-engine:dispatch-command"
		flushCommandPeer = "request peer 10.0.0.1 flush"
		ackDoneLine      = "done\n"
	)

	t.Run("formats-registered-command", func(t *testing.T) {
		cases := []struct {
			id       uint64
			selector string
			wantCmd  string
		}{
			{id: 7, selector: "10.0.0.1", wantCmd: flushCommandPeer},
			{id: 8, selector: "*", wantCmd: "request peer * flush"},
		}
		for _, tc := range cases {
			line := formatFlushRequest(tc.id, tc.selector)
			if strings.Contains(line, "ze-bgp:peer-flush") {
				t.Fatalf("formatFlushRequest(%d, %q) emitted stale ze-bgp:peer-flush: %q", tc.id, tc.selector, line)
			}
			id, verb, payload, err := parseMuxLine(line)
			if err != nil {
				t.Fatalf("parseMuxLine(%q): %v", line, err)
			}
			if id != tc.id {
				t.Errorf("request id = %d, want %d", id, tc.id)
			}
			if verb != dispatchVerb {
				t.Errorf("verb = %q, want %s", verb, dispatchVerb)
			}
			var decoded struct {
				Command string `json:"command"`
			}
			if err := json.Unmarshal([]byte(payload), &decoded); err != nil {
				t.Fatalf("unmarshal payload %q: %v", payload, err)
			}
			if decoded.Command != tc.wantCmd {
				t.Errorf("command = %q, want %q", decoded.Command, tc.wantCmd)
			}
		}
	})

	runFlushRoundTrip := func(t *testing.T, flushErr string) (commands []string, scriptAnswer string) {
		t.Helper()

		zeOutR, zeOutW := io.Pipe()
		zeInR, zeInW := io.Pipe()

		b := NewBridge([]string{"echo"})
		b.running = true
		pending := newPendingResponses()

		var scriptBuf strings.Builder
		scriptOut := &syncWriter{w: &scriptBuf}
		var wg sync.WaitGroup

		scanner := bufio.NewScanner(zeInR)
		scanner.Split(rpc.ScanAnswerLines)
		zeOut := &syncWriter{w: zeOutW}

		wg.Go(func() {
			b.zebgpToPluginWithScanner(t.Context(), scanner, scriptOut, zeOut, pending)
		})

		wg.Go(func() {
			defer func() { _ = zeInW.Close() }()
			outScanner := bufio.NewScanner(zeOutR)
			for outScanner.Scan() {
				line := outScanner.Text()
				id, verb, payload, err := parseMuxLine(line)
				if err != nil {
					continue
				}
				if verb != dispatchVerb {
					t.Errorf("unexpected MuxConn verb %q in %q", verb, line)
					continue
				}
				var decoded struct {
					Command string `json:"command"`
				}
				if err := json.Unmarshal([]byte(payload), &decoded); err != nil {
					t.Errorf("unmarshal dispatch payload %q: %v", payload, err)
					continue
				}
				commands = append(commands, decoded.Command)
				errMsg := ""
				if strings.HasPrefix(decoded.Command, "request peer ") {
					errMsg = flushErr
				}
				term := strings.TrimRight(string(rpc.AppendAnswerTerminator(nil, id, 0, 0, errMsg)), "\n")
				_, _ = io.WriteString(zeInW, term+"\n")
			}
		})

		pluginInput := strings.NewReader("neighbor 10.0.0.1 announce route 192.0.2.0/24 next-hop 10.0.0.2\n")
		b.pluginToZebgp(t.Context(), pluginInput, scriptOut, zeOut, pending)
		_ = zeOutW.Close()
		wg.Wait()
		_ = zeOutR.Close()
		_ = zeInR.Close()

		return commands, scriptBuf.String()
	}

	t.Run("acks-on-flush-success", func(t *testing.T) {
		commands, answer := runFlushRoundTrip(t, "")
		if len(commands) != 2 {
			t.Fatalf("dispatched commands = %q, want 2 (route + flush)", commands)
		}
		if commands[1] != flushCommandPeer {
			t.Errorf("second command = %q, want %q", commands[1], flushCommandPeer)
		}
		if answer != ackDoneLine {
			t.Errorf("script answer = %q, want %q", answer, ackDoneLine)
		}
	})

	t.Run("writes-error-answer-on-flush-failure", func(t *testing.T) {
		const refusal = "peer 10.0.0.1 not established"
		commands, answer := runFlushRoundTrip(t, refusal)
		if len(commands) != 2 {
			t.Fatalf("dispatched commands = %q, want 2 (route + flush)", commands)
		}
		if commands[1] != flushCommandPeer {
			t.Errorf("second command = %q, want %q", commands[1], flushCommandPeer)
		}
		if strings.Contains(answer, ackDoneLine) {
			t.Errorf("script received done despite failed flush: %q", answer)
		}
		if !strings.Contains(answer, refusal) {
			t.Errorf("script answer = %q, want refusal reason %q", answer, refusal)
		}
		if !strings.HasSuffix(answer, "error\n") {
			t.Errorf("script answer = %q, want trailing error marker", answer)
		}
	})
}
