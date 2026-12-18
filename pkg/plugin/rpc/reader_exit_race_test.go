//go:build race

// Design: docs/architecture/api/process-protocol.md -- panic containment in the connection readers
// Related: panic_guard.go -- readerPanicTasks, built before the first reader starts

package rpc

import (
	"context"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// readerExitChild marks the process that plays the refusing plugin.
const readerExitChild = "RPC_READER_EXIT_CHILD"

// readerExitSettle is how long the child leaves its readers to start before it
// writes os.Stderr. It is a sleep on purpose: a channel or a lock would order
// the two goroutines and hide the race under test. A reader that has not run by
// then makes the child miss the race, never report a false one.
const readerExitSettle = 200 * time.Millisecond

// TestReaderDoesNotRaceWithProcessExit runs what a plugin process does when it
// refuses to start: it opens the connection, closes it, and writes os.Stderr as
// crashlog.Flush does on the way out, with nothing that waits for the readers.
// The child is a process of its own because the guard is built once for each
// process, and an earlier test of this package has already built it here.
//
// VALIDATES: the connection readers read no process-wide variable that the end
// of the process writes, so the race detector stays silent in the child.
// PREVENTS: the DATA RACE that `ze plugin l2tp-auth-radius` and `ze plugin
// vrrp` printed on exit: MuxConn.readLoop built the panic guard, whose logger
// reads os.Stderr, while main wrote it.
func TestReaderDoesNotRaceWithProcessExit(t *testing.T) {
	if os.Getenv(readerExitChild) == "1" {
		engineSide, pluginSide := net.Pipe()
		defer func() { _ = engineSide.Close() }()
		mux := NewMuxConn(NewConn(pluginSide, pluginSide))
		if err := mux.Close(); err != nil {
			t.Fatalf("close the plugin connection: %v", err)
		}
		time.Sleep(readerExitSettle)
		stderr := os.Stderr
		os.Stderr = stderr
		return
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestReaderDoesNotRaceWithProcessExit$", "-test.v") //nolint:gosec // the test binary itself
	child.Env = append(os.Environ(), readerExitChild+"=1")
	output, err := child.CombinedOutput()
	if strings.Contains(string(output), "DATA RACE") {
		t.Fatalf("a reader races with the end of its process:\n%s", output)
	}
	if err != nil {
		t.Fatalf("the child failed: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "--- PASS: TestReaderDoesNotRaceWithProcessExit") {
		t.Fatalf("the child did not run the refusing plugin's path:\n%s", output)
	}
}
