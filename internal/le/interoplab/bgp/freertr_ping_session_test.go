// Design: docs/architecture/testing/interop.md -- OSPFv3 Segment Routing against freeRouter.
// Related: prepare_freertr.go -- freeRtrShowScript, the script run here.
// Related: check_ospfv3_sr_freertr_test.go -- the session of a `show`, through the same stand-in.
package bgp

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// freeRtrConsoleStandIn returns a directory with the two commands freeRtrShowScript runs.
// nc stands for BusyBox nc: it accepts only `-e`, gives the program the connection as
// descriptors 0 and 1 (the files CONSOLE_ANSWER and CONSOLE_SENT name), and closes 3, as
// nc_bloaty.c doexec does. timeout runs its command with no bound.
func freeRtrConsoleStandIn(t *testing.T) string {
	t.Helper()
	const ncScript = `#!/bin/sh
if [ "$1 $2 $3" != "127.0.0.1 2323 -e" ]; then exit 64; fi
shift 3
exec <"$CONSOLE_ANSWER" >"$CONSOLE_SENT" 3>&-
exec "$@"
`
	const timeoutScript = `#!/bin/sh
shift
exec "$@"
`
	directory := t.TempDir()
	for name, text := range map[string]string{"nc": ncScript, "timeout": timeoutScript} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(text), os.FileMode(0o700)); err != nil {
			t.Fatal(err)
		}
	}
	return directory
}

// playFreeRtrPing is freeRouter's side of one console session that runs command, a ping.
// userExec.doPing calls need2stop before each echo, which reads all the input that waits
// and drops it, so the `exit` sent with the command never reaches the prompt. The next
// `exit` closes the session, which is the close of the answer.
func playFreeRtrPing(answerPath, sentPath, command, result string) (err error) {
	answer, err := os.OpenFile(answerPath, os.O_WRONLY, 0) //nolint:gosec // a path under the test's own directory
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, answer.Close()) }()
	sent, err := os.Open(sentPath) //nolint:gosec // a path under the test's own directory
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, sent.Close()) }()

	input := bufio.NewReader(sent)
	if err := readConsoleLine(input, command); err != nil {
		return err
	}
	if err := readConsoleLine(input, "exit"); err != nil {
		return err
	}
	if _, err := io.WriteString(answer, result); err != nil {
		return err
	}
	return readConsoleLine(input, "exit")
}

// readConsoleLine reads one line the query sent and refuses any other than want.
func readConsoleLine(input *bufio.Reader, want string) error {
	line, err := input.ReadString('\n')
	if err != nil {
		return fmt.Errorf("the query sent no %q: %w", want, err)
	}
	if line != want+"\n" {
		return fmt.Errorf("the query sent %q, want %q", line, want)
	}
	return nil
}

// VALIDATES: the session of a freeRouter `ping`, which drops the `exit` sent with it,
// still ends, with the result printed and exit status 0.
// PREVENTS: an answered ping read as a failed one, because nothing closed its session and
// `timeout` ended it (2026-12-18).
// METHOD: the real script runs against freeRtrConsoleStandIn, with playFreeRtrPing at the
// other end of two FIFOs. A script that sends `exit` once waits until the context ends it.
func TestFreeRtrPingSessionEnds(t *testing.T) {
	const command = "ping 2001:db8:cafe::2 vrf v1 source loopback0 repeat 2"
	const result = "!!\r\nresult=100.0%, recv/sent/lost/err=2/2/0/0\r\nfreertr#"
	directory := freeRtrConsoleStandIn(t)
	answerPath, sentPath := filepath.Join(directory, "answer"), filepath.Join(directory, "sent")
	for _, path := range []string{answerPath, sentPath} {
		if err := syscall.Mkfifo(path, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	played := make(chan error, 1)
	go func() { played <- playFreeRtrPing(answerPath, sentPath, command, result) }()

	argv := freeRtrShow(command)
	query := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // the argv is freeRtrShow's own
	query.Env = append(os.Environ(), "PATH="+directory+string(os.PathListSeparator)+os.Getenv("PATH"),
		"CONSOLE_ANSWER="+answerPath, "CONSOLE_SENT="+sentPath)
	output, err := query.Output()
	if err != nil {
		t.Fatalf("the session of a ping did not end: %v, after it printed %q", err, output)
	}
	if err := <-played; err != nil {
		t.Error(err)
	}
	if string(output) != result {
		t.Errorf("the query printed %q, want %q", output, result)
	}
}
