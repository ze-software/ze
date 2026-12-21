package runner

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestParseAndAdd_StopDirective drives the full .ci parse pipeline (parseLine ->
// parseCmd -> parseCmdExec/parseCmdStop), not just the leaf parsers, so it proves
// the naming + stop grammar is reachable exactly as a real test/runner/*.ci file
// exercises it: a named cmd=background and a cmd=stop referencing it land in
// Record.RunCommands with the right modes, name, and signal.
//
// VALIDATES: the .ci grammar wiring for spec-fixit-runner-kill-background (the
// parse half of the stop-background.ci wiring row).
// PREVENTS: a regression where cmd=stop parses in isolation but is dropped or
// mis-dispatched by parseCmd/parseLine and never reaches the executor.
func TestParseAndAdd_StopDirective(t *testing.T) {
	ResetNickCounter()

	tmpDir := t.TempDir()
	ciFile := filepath.Join(tmpDir, "stop.ci")
	ciContent := "option=timeout:value=20s\n" +
		"cmd=background:seq=1:exec=sh holder.sh:name=holder\n" +
		"cmd=foreground:seq=2:exec=sh wait-start.sh\n" +
		"cmd=stop:seq=3:name=holder:signal=kill\n" +
		"cmd=foreground:seq=4:exec=sh assert-gone.sh\n"
	require.NoError(t, os.WriteFile(ciFile, []byte(ciContent), 0o600))

	et := NewEncodingTests(tmpDir)
	rec, err := et.parseAndAdd(ciFile)
	require.NoError(t, err)
	require.Len(t, rec.RunCommands, 4)

	// The order in RunCommands follows the file; the executor sorts by seq.
	bg := rec.RunCommands[0]
	assert.Equal(t, "background", bg.Mode)
	assert.Equal(t, "holder", bg.Name)
	assert.Equal(t, "sh holder.sh", bg.Exec)

	stop := rec.RunCommands[2]
	assert.Equal(t, modeStop, stop.Mode)
	assert.Equal(t, 3, stop.Seq)
	assert.Equal(t, "holder", stop.Name)
	assert.Equal(t, signalKill, stop.Signal)
	assert.Empty(t, stop.Exec, "a stop directive runs no binary")
}

// TestParseAndAdd_StopUnknownSignalRejected confirms the fail-closed guard fires
// through the full pipeline too: a bad signal= aborts parseAndAdd rather than
// producing a silently-defaulted stop step.
func TestParseAndAdd_StopUnknownSignalRejected(t *testing.T) {
	ResetNickCounter()

	tmpDir := t.TempDir()
	ciFile := filepath.Join(tmpDir, "stop-bad.ci")
	ciContent := "option=timeout:value=20s\n" +
		"cmd=stop:seq=1:name=holder:signal=hup\n"
	require.NoError(t, os.WriteFile(ciFile, []byte(ciContent), 0o600))

	et := NewEncodingTests(tmpDir)
	_, err := et.parseAndAdd(ciFile)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid signal=")
}

// TestParseCmdExecName verifies parseCmdExec extracts the optional name= handle a
// cmd=background line assigns, in any marker order, without truncating the exec value.
//
// VALIDATES: the naming half of the grammar (spec Phase 2) -- a background process
// can be named at start so a later cmd=stop can reference it.
// PREVENTS: name= silently swallowing the exec value (or vice versa) when the two
// markers sit adjacent, which would either lose the command or lose its handle.
func TestParseCmdExecName(t *testing.T) {
	tests := []struct {
		name string
		line string
		want RunCommand
	}{
		{
			name: "name_after_exec",
			line: "cmd=background:seq=1:exec=sleep 60:name=sleeper",
			want: RunCommand{Mode: "background", Seq: 1, Exec: "sleep 60", Name: "sleeper"},
		},
		{
			name: "name_with_stdin",
			line: "cmd=background:seq=2:exec=ze -:stdin=cfg:name=responder",
			want: RunCommand{Mode: "background", Seq: 2, Exec: "ze -", Stdin: "cfg", Name: "responder"},
		},
		{
			name: "exec_with_colon_and_name",
			line: "cmd=background:seq=1:exec=le chaos run --web :8000:name=chaos",
			want: RunCommand{Mode: "background", Seq: 1, Exec: "le chaos run --web :8000", Name: "chaos"},
		},
		{
			name: "no_name_is_empty",
			line: "cmd=background:seq=1:exec=sleep 60",
			want: RunCommand{Mode: "background", Seq: 1, Exec: "sleep 60", Name: ""},
		},
		{
			// Order-independence: name= placed BEFORE exec= must not swallow the
			// exec value (the name= end-marker set includes exec=).
			name: "name_before_exec",
			line: "cmd=background:seq=1:name=sleeper:exec=sleep 60",
			want: RunCommand{Mode: "background", Seq: 1, Exec: "sleep 60", Name: "sleeper"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseCmdExec("background", tt.line)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestParseStopBackgroundDirective verifies parseCmdStop parses cmd=stop lines and
// FAILS CLOSED on malformed ones (AC-2 at the parse boundary): a missing/empty
// name=, a bad seq=, or an unknown signal= is a hard parse error, never a silent
// default that would let a stop step no-op.
//
// VALIDATES: spec Phase 1 (wiring) + the fail-closed guard -- the directive parses,
// defaults signal to kill, accepts explicit kill/term, and rejects everything else.
// PREVENTS: a typo'd stop directive being accepted and silently doing nothing,
// leaving the test green while the process it meant to kill keeps running.
func TestParseStopBackgroundDirective(t *testing.T) {
	tests := []struct {
		name    string
		line    string
		want    RunCommand
		wantErr string
	}{
		{
			name: "default_signal_is_kill",
			line: "cmd=stop:seq=3:name=responder",
			want: RunCommand{Mode: "stop", Seq: 3, Name: "responder", Signal: "kill"},
		},
		{
			name: "explicit_kill",
			line: "cmd=stop:seq=3:name=responder:signal=kill",
			want: RunCommand{Mode: "stop", Seq: 3, Name: "responder", Signal: "kill"},
		},
		{
			name: "explicit_term",
			line: "cmd=stop:seq=4:name=daemon:signal=term",
			want: RunCommand{Mode: "stop", Seq: 4, Name: "daemon", Signal: "term"},
		},
		{
			name: "signal_before_name",
			line: "cmd=stop:seq=2:signal=term:name=sleeper",
			want: RunCommand{Mode: "stop", Seq: 2, Name: "sleeper", Signal: "term"},
		},
		{
			name:    "missing_name",
			line:    "cmd=stop:seq=3",
			wantErr: "missing name=",
		},
		{
			name:    "empty_name",
			line:    "cmd=stop:seq=3:name=",
			wantErr: "missing name=",
		},
		{
			name:    "missing_seq",
			line:    "cmd=stop:name=responder",
			wantErr: "missing seq=",
		},
		{
			name:    "invalid_seq_zero",
			line:    "cmd=stop:seq=0:name=responder",
			wantErr: "invalid seq=",
		},
		{
			name:    "invalid_signal",
			line:    "cmd=stop:seq=3:name=responder:signal=hup",
			wantErr: "invalid signal=",
		},
		{
			// The text holds a colon and quotes, and is kept whole.
			name: "await_last",
			line: `cmd=stop:seq=3:name=stream:signal=term:await="sequence":8`,
			want: RunCommand{Mode: "stop", Seq: 3, Name: "stream", Signal: "term", Await: `"sequence":8`},
		},
		{
			name: "await_before_name",
			line: "cmd=stop:seq=3:await=last row:name=stream",
			want: RunCommand{Mode: "stop", Seq: 3, Name: "stream", Signal: "kill", Await: "last row"},
		},
		{
			name:    "empty_await",
			line:    "cmd=stop:seq=3:name=stream:await=",
			wantErr: "cmd=stop empty await=",
		},
		{
			name:    "unknown_key",
			line:    "cmd=stop:seq=3:name=stream:ready=up",
			wantErr: "(accepts await, name, seq, signal)",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseCmdStop(tt.line)
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestCmdUnknownKeyRefused drives the refusal from the whole parse pipeline, so
// it proves an author writing the key in a .ci file is stopped rather than only
// that the leaf parser can say no.
//
// VALIDATES: AC-7 of spec-fixit-ci-runner-cannot-test-stdin. A cmd= line that
// carries a key the parser does not read is refused, and the message names the
// key and lists the accepted set.
// PREVENTS: the marker parser answering a directive it does not understand.
// `:env=ZE_FWD_WRITE_DEADLINE=10s` on a cmd= line was swallowed into timeout=
// for a year: the file declared a timeout it never got and an environment
// variable that never reached the child, and every assertion still passed.
func TestCmdUnknownKeyRefused(t *testing.T) {
	ResetNickCounter()

	tmpDir := t.TempDir()
	ciFile := filepath.Join(tmpDir, "unknown-key.ci")
	ciContent := "option=timeout:value=20s\n" +
		"cmd=foreground:seq=1:exec=sh run.sh:timeout=15s:env=ZE_FWD_WRITE_DEADLINE=10s\n"
	require.NoError(t, os.WriteFile(ciFile, []byte(ciContent), 0o600))

	et := NewEncodingTests(tmpDir)
	_, err := et.parseAndAdd(ciFile)
	require.Error(t, err, "a cmd= line carrying a key the parser does not read must fail the file")
	assert.Contains(t, err.Error(), `cmd=foreground: unknown key "env"`,
		"the refusal names the directive the author wrote and the key it could not read")
	assert.Contains(t, err.Error(), "(accepts exec, exit, name, ready, seq, stdin, timeout)",
		"the refusal lists what the runner accepts, so the author does not have to find the parser")
	assert.Contains(t, err.Error(), "line 2", "the refusal names the line")
}

// TestCmdUnknownKeyNotSwallowedIntoExec is the discriminating half. Remove the
// checkMarkerKeys call and this test still sees a parsed record, with the
// unknown key sitting inside the value before it, which is the defect: an
// assertion about a value nobody set.
//
// VALIDATES: AC-7's mechanism, that the value before an unknown key never
// extends over it.
func TestCmdUnknownKeyNotSwallowedIntoExec(t *testing.T) {
	line := "cmd=foreground:seq=1:exec=sh run.sh:oops=1"

	_, err := parseCmdExec(modeForeground, line)
	require.Error(t, err, "the unknown key is refused rather than folded into exec=")
	assert.Contains(t, err.Error(), `unknown key "oops"`)

	// The value that would have swallowed it, proving the refusal is what stops
	// the corruption rather than a bound that happens to end early.
	got, ok := markerValue(line, markerExec, cmdExecKeys)
	assert.True(t, ok)
	assert.Equal(t, "sh run.sh:oops=1", got,
		"marker parsing extends a value to the next KNOWN key, which is why an unknown one must be refused")
}

// TestCmdKeysAreOneDeclaration proves the accepted set the refusal prints is the
// set the parser reads, rather than a second list beside it.
//
// VALIDATES: ai/rules/principles.md, one declaration. Each key in cmdExecKeys
// is parsed into a field, so a key that is listed but dead, or read but
// unlisted, fails here rather than in a .ci nobody re-reads.
func TestCmdKeysAreOneDeclaration(t *testing.T) {
	// Two lines, because ready= is background-only and exit= is checked only on
	// an awaited foreground command (checkExitAssertable): no one line can be
	// valid with both. Together they write every key.
	line := "cmd=background:seq=7:exec=sh run.sh:stdin=block:timeout=15s:name=holder:ready=up"
	exitLine := "cmd=foreground:seq=8:exec=sh run.sh:exit=3"

	rc, err := parseCmdExec(modeBackground, line)
	require.NoError(t, err)
	assert.Equal(t, 7, rc.Seq)
	assert.Equal(t, "sh run.sh", rc.Exec)
	assert.Equal(t, "block", rc.Stdin)
	assert.Equal(t, "15s", rc.Timeout)
	assert.Equal(t, "holder", rc.Name)
	assert.Equal(t, "up", rc.Ready)
	rc, err = parseCmdExec(modeForeground, exitLine)
	require.NoError(t, err)
	require.NoError(t, checkExitAssertable(&rc))
	require.NotNil(t, rc.ExitCode)
	assert.Equal(t, 3, *rc.ExitCode)

	// Every key the two lines above wrote is in the declared list, and together
	// they write every key in it. A key added to cmdExecKeys with no field
	// behind it is caught by the count.
	assert.Len(t, cmdExecKeys, 7, "cmdExecKeys grew or shrank: give the new key a field and a case above")
}

// TestParseCmdExecReady proves ready= parses where it can fire and is refused
// where it never could.
//
// VALIDATES: a cmd=background line carries its ready text whole, including a
// colon and spaces, in any key position; a foreground line, a ze-peer line and
// an empty value are parse errors.
// PREVENTS: a barrier that is accepted and then never waited for, which reads
// as protection while the race it names stays open.
func TestParseCmdExecReady(t *testing.T) {
	good := []struct {
		name string
		line string
		want string
	}{
		{"after_exec", "cmd=background:seq=1:exec=le test fixture plugin/c $PORT2:ready=BMP-COLLECTOR: listening on", "BMP-COLLECTOR: listening on"},
		{"before_exec", "cmd=background:seq=1:ready=up now:exec=sleep 60", "up now"},
		{"with_name", "cmd=background:seq=1:exec=sleep 60:ready=up:name=holder", "up"},
	}
	for _, tt := range good {
		t.Run(tt.name, func(t *testing.T) {
			rc, err := parseCmdExec(modeBackground, tt.line)
			require.NoError(t, err)
			assert.Equal(t, tt.want, rc.Ready)
		})
	}

	bad := []struct {
		name string
		mode string
		line string
		want string
	}{
		{"foreground", modeForeground, "cmd=foreground:seq=1:exec=sleep 1:ready=up", "only valid on cmd=background"},
		{"empty", modeBackground, "cmd=background:seq=1:exec=sleep 60:ready=", "empty ready="},
		{"ze_peer", modeBackground, "cmd=background:seq=1:exec=le test peer --port $PORT:ready=listening", "not valid on le test peer"},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseCmdExec(tt.mode, tt.line)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}
