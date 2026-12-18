package fixture

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFixture06FrameCheckAcceptsEveryContractCase(t *testing.T) {
	t.Parallel()
	streamedBody := strings.Repeat("{}\n", 257)
	// The failed case's message is the whole operator error the daemon writes
	// on the terminator: pki lookupCert refuses with opererr.New, whose Error()
	// is the problem, why and fix lines, and writeExecFailure frames that text
	// as it is. Its 132 bytes decode to 130 characters, which the checker
	// tells apart.
	failedMessage := "pki: certificate Жé not found\n" +
		"the configured PKI store holds no CA or device certificate with that name\n" +
		"fix: show pki certificates"
	// The unknown case's message is the whole operator error too: the SSH exec
	// channel frames what unknownCommandRefusal (internal/component/plugin/server)
	// answers for a line whose first word starts no command.
	unknownMessage := "unknown command \"shwo bgp peers\"\n" +
		"no registered command takes these words: no command starts with the word \"shwo\": unknown command\n" +
		"fix: show command catalog"
	tests := []struct {
		name  string
		frame string
		body  string
	}{
		{name: "document", frame: "top doc 0: 0:\nend 1 0 0:\n", body: "version\n"},
		{name: "streamed", frame: "top map 8:commands 0:\nend 257 0 0:\n", body: streamedBody},
		{name: "unknown", frame: fmt.Sprintf("nay 0: %d:%s\n", len(unknownMessage), unknownMessage)},
		{name: "failed", frame: fmt.Sprintf("top doc 0: 0:\nend 0 0 %d:%s\n", len(failedMessage), failedMessage)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			framePath := filepath.Join(dir, "frame")
			if err := os.WriteFile(framePath, []byte(test.frame), 0o600); err != nil {
				t.Fatal(err)
			}
			args := []string{test.name, framePath}
			if test.body != "" || test.name == "unknown" {
				bodyPath := filepath.Join(dir, "body")
				if err := os.WriteFile(bodyPath, []byte(test.body), 0o600); err != nil {
					t.Fatal(err)
				}
				args = append(args, bodyPath)
			}
			if err := fixture06FrameCheck(context.Background(), args); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestFixture06FrameCheckRejectsCRLF(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	framePath := filepath.Join(dir, "frame")
	if err := os.WriteFile(framePath, []byte("top doc 0: 0:\r\nend 1 0 0:\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fixture06FrameCheck(context.Background(), []string{"document", framePath}); err == nil {
		t.Fatal("CRLF frame accepted")
	}
}
