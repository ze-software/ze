package runner

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAwaitBackgroundReady proves the ready= barrier holds until its text
// appears and fails with a named reason when the budget ends first.
//
// VALIDATES: the wait returns true once a write carries the text, even when the
// text arrives after the wait began; on an expired context it records
// FailTypeBackgroundNeverReady and names the command, the text and the output.
// PREVENTS: a barrier that returns before the text, or a timeout that reads as a
// later protocol stall instead of naming the process that never became ready.
func TestAwaitBackgroundReady(t *testing.T) {
	cmd := &RunCommand{Mode: modeBackground, Seq: 1, Exec: "le test fixture x", Ready: "COLLECTOR: listening"}

	t.Run("text_arrives_late", func(t *testing.T) {
		sw := newSyncWriterPattern(cmd.Ready)
		_, err := sw.Write([]byte("starting\n"))
		require.NoError(t, err)
		written := make(chan struct{})
		go func() {
			defer close(written)
			<-time.After(50 * time.Millisecond)
			_, _ = sw.Write([]byte("COLLECTOR: listening on 1790\n"))
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		rec := &Record{}
		assert.True(t, awaitBackgroundReady(ctx, rec, cmd, sw))
		assert.NoError(t, rec.Error)
		<-written
	})

	t.Run("budget_ends_first", func(t *testing.T) {
		sw := newSyncWriterPattern(cmd.Ready)
		_, err := sw.Write([]byte("bind: address already in use\n"))
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		rec := &Record{}
		assert.False(t, awaitBackgroundReady(ctx, rec, cmd, sw))
		assert.Equal(t, FailTypeBackgroundNeverReady, rec.FailureType)
		require.Error(t, rec.Error)
		assert.Contains(t, rec.Error.Error(), `ready="COLLECTOR: listening"`)
		assert.Contains(t, rec.Error.Error(), "address already in use")
		assert.Contains(t, rec.Error.Error(), "le test fixture x")
	})
}

// TestStopAwaitsText drives cmd=stop:await= through the runner's own step loop:
// a background process prints its last line after the steps before the stop have
// run, and the stop must not end it first.
//
// VALIDATES: the stop signals only once the text is on the process's stdout or
// stderr, a text printed before the stop step counts, and a process that exits,
// or a budget that ends, without the text fails the test naming both.
// PREVENTS: a stop that cuts a stream between two polls, so an assertion on the
// stream's last line passes or fails with the timing of the host.
// MUTATION: delete the awaitBeforeStop call in runOrchestrated and the two
// "printed late" cases lose the line, while the two failure cases pass.
func TestStopAwaitsText(t *testing.T) {
	tests := []struct {
		name    string
		exec    string
		timeout string
		cmd     RunCommand // what is asserted on the background process
		wantErr []string   // nil when the test passes
	}{
		{
			name: "printed late on stdout", timeout: "20s",
			exec: `sh -c 'echo row-7; sleep 0.5; echo row-8; exec sleep 60'`,
			cmd:  RunCommand{ExpectStdout: []string{"row-7", "row-8"}},
		},
		{
			name: "printed late on stderr", timeout: "20s",
			exec: `sh -c 'sleep 0.5; echo row-8 >&2; exec sleep 60'`,
			cmd:  RunCommand{ExpectStderrHas: []string{"row-8"}},
		},
		{
			name: "printed before the stop", timeout: "20s",
			exec: `sh -c 'echo row-8; exec sleep 60'`,
			cmd:  RunCommand{Ready: "row-8", ExpectStdout: []string{"row-8"}},
		},
		{
			name: "exits without the text", timeout: "20s",
			exec:    `sh -c 'echo row-7; exit 3'`,
			wantErr: []string{`background process "stream"`, `await="row-8"`, "the process exited first", "exit status 3", "row-7"},
		},
		{
			name: "budget ends without the text", timeout: "1s",
			exec:    `sh -c 'echo row-7; exec sleep 60'`,
			wantErr: []string{`background process "stream"`, `await="row-8"`, "the test budget ended first", "row-7"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start := tt.cmd
			start.Mode, start.Seq, start.Name, start.Exec = modeBackground, 1, "stream", tt.exec
			r, rec := lastHelperRecord(t, "stop-awaits", tt.timeout, &start)
			rec.RunCommands = append(rec.RunCommands,
				RunCommand{Mode: modeStop, Seq: 2, Name: "stream", Signal: signalTerm, Await: "row-8"})

			passed := r.runTest(t.Context(), rec, &RunOptions{})
			if tt.wantErr == nil {
				require.True(t, passed, "%v", rec.Error)
				return
			}
			require.False(t, passed)
			assert.Equal(t, FailTypeStopTextNeverPrinted, rec.FailureType)
			for _, want := range tt.wantErr {
				require.ErrorContains(t, rec.Error, want)
			}
		})
	}
}

// TestStopAwaitTextFollowsTheHandle proves a process is watched for the text of
// the stop that ends it, and never for that of a later holder of its name.
//
// VALIDATES: the first cmd=stop of the name decides, a second cmd=background of
// the name takes the handle over, and an unnamed process is watched for nothing.
// PREVENTS: a watcher built for the wrong process, whose stop then waits for a
// text only the other one prints.
func TestStopAwaitTextFollowsTheHandle(t *testing.T) {
	stop := func(name, await string) *RunCommand {
		return &RunCommand{Mode: modeStop, Name: name, Await: await}
	}
	background := &RunCommand{Mode: modeBackground, Name: "a"}

	assert.Equal(t, "first", stopAwaitText([]*RunCommand{stop("b", "other"), stop("a", "first"), stop("a", "second")}, "a"))
	assert.Empty(t, stopAwaitText([]*RunCommand{stop("a", ""), background, stop("a", "second")}, "a"))
	assert.Empty(t, stopAwaitText([]*RunCommand{background, stop("a", "second")}, "a"))
	assert.Empty(t, stopAwaitText([]*RunCommand{stop("b", "other")}, "a"))
	assert.Empty(t, stopAwaitText([]*RunCommand{stop("", "unnamed")}, ""))
}
