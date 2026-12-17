package cli

import (
	"context"
	"testing"

	coreenv "github.com/ze-software/ze/internal/core/env"
)

// useDefaultFormat sets the configured default format for one test, so the
// stage a formatless chain gets is known (command.DefaultFormatStage).
func useDefaultFormat(t *testing.T, format string) {
	t.Helper()
	t.Setenv("ze.cli.format", format)
	coreenv.ResetCache()
	t.Cleanup(coreenv.ResetCache)
}

// TestPipedEngineDispatchSendsADaemonOnlyView asks whether an engine step
// hands the daemon a view that only the daemon knows: an operation a plugin
// declared at Stage 1, which reaches the daemon's registries and never the
// registries of the plugin process the step runs in. `show rib | best` is that
// line in the field: the system RIB plugin declares `best` on `show rib`.
//
// Method: a command path no package of this process declares a pipe
// operation on, and a send that records the line and answers the text a
// rendered chain answers, one JSON string. `<path> | best` names no format, so
// it must reach the daemon with the default format stage appended, and the
// step must read the text the string carries.
//
// Red before the fix: the step partitioned the chain in its own process,
// found no operation set for the path, refused `best` as an unknown pipe
// operator and never asked the daemon.
func TestPipedEngineDispatchSendsADaemonOnlyView(t *testing.T) {
	useDefaultFormat(t, "table")
	const line = "show test engine-steps-daemon-only | best"
	const text = "PREFIX       BEST\n10.0.0.0/24  true\n"
	const answer = `"PREFIX       BEST\n10.0.0.0/24  true\n"`
	var sent []string
	dispatch := pipedEngineDispatch(func(_ context.Context, line string) (string, []byte, error) {
		sent = append(sent, line)
		return "done", []byte(answer), nil
	})
	status, output, err := dispatch(context.Background(), line)
	if err != nil {
		t.Fatalf("dispatch failed: %v", err)
	}
	if want := line + " | table"; len(sent) != 1 || sent[0] != want {
		t.Fatalf("daemon received %q, want %q", sent, want)
	}
	if status != "done" {
		t.Fatalf("status = %q, want the daemon's done", status)
	}
	if output != text {
		t.Fatalf("step read %q, want the text the daemon rendered %q", output, text)
	}
}

// TestPipedEngineDispatchAppendsTheDefaultFormat asks whether a chain naming
// no format reaches the daemon with the format `ze cli -c` renders it in, and
// a chain naming one reaches it unchanged.
//
// Method: the configured default set to text, then table; a formatless chain
// must be sent with that stage appended, and `| json` and `| text` lines as
// typed, whatever the default.
//
// Red before the fix: a formatless chain was sent as typed, so the step read
// the daemon's JSON document, whose keys (`peers-established`) satisfied
// `matches=established` before the session was up
// (test/plugin/update-text-sr-policy-attributes.ci).
func TestPipedEngineDispatchAppendsTheDefaultFormat(t *testing.T) {
	const command = "show test engine-steps-format | limit peer peer1"
	cases := []struct {
		configured string
		line       string
		want       string
	}{
		{configured: "text", line: command, want: command + " | text"},
		{configured: "table", line: command, want: command + " | table"},
		{configured: "table", line: command + " | json", want: command + " | json"},
		{configured: "table", line: command + " | text", want: command + " | text"},
	}
	for _, tc := range cases {
		useDefaultFormat(t, tc.configured)
		var sent []string
		dispatch := pipedEngineDispatch(func(_ context.Context, line string) (string, []byte, error) {
			sent = append(sent, line)
			return "done", []byte(`{"peer":[]}`), nil
		})
		if _, _, err := dispatch(context.Background(), tc.line); err != nil {
			t.Fatalf("%q: dispatch failed: %v", tc.line, err)
		}
		if len(sent) != 1 || sent[0] != tc.want {
			t.Fatalf("%q with default %s: daemon received %q, want %q", tc.line, tc.configured, sent, tc.want)
		}
	}
}
