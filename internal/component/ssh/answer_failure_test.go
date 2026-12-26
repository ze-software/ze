// Design: docs/architecture/api/ipc_protocol.md -- SSH exec channel, a failed command's warnings and verdict.

package ssh

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestAFailedCommandKeepsItsWarningsOverTheExecChannel: a command that states
// warnings and an error has both written on the session's stderr. Method: the
// warnings and the error `request data repair` answers when the salvage leaves
// entries out and its history stays broken, then the same response beside a Go
// error. Each is read over a real SSH connection by the client `ze cli` uses and by a
// plain SSH client.
//
// VALIDATES: the framed client reads every warning line, and the error as the
// command's failure; a plain client reads the warnings, then the error line,
// on stderr and nothing on stdout.
// PREVENTS: the exec channel printing the error alone, so the operator never
// learns which entries the salvage lacks. With no warning written by
// writeExecFailure, Answer.Warnings is empty and both cases go red.
func TestAFailedCommandKeepsItsWarningsOverTheExecChannel(t *testing.T) {
	const line = "request data repair path /srv/salvage"
	warnings := []string{
		"2 entries did not read and are not in the salvage",
		"1 history keys were dropped from the salvage",
	}
	refusal := opererr.New("1 history errors remain in the salvage at /srv/salvage",
		"the recovered keys were written, but unresolved history cannot be called repaired; the live store is unchanged",
		"ze data --path /srv/salvage check")
	cases := []struct {
		name  string
		goErr error
	}{
		{name: "the response states the error"},
		{name: "a Go error beside the response", goErr: refusal},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := answerServer(t, func(string) (*plugin.Response, error) {
				response := plugin.OperatorErrorResponse(refusal)
				response.Warnings = warnings
				return response, tc.goErr
			})

			var body strings.Builder
			answer, err := sshclient.ExecCommandStream(answerCredentials(t, srv), line, &body)
			require.EqualError(t, err, refusal.Error())
			assert.Equal(t, strings.Join(warnings, "\n"), answer.Warnings, "the warnings beside the error were dropped")
			assert.Equal(t, rpc.VerdictError, answer.Verdict)
			assert.Empty(t, body.String())

			stdout, stderr, runErr := runRawSSHExec(t, srv, line)
			require.Error(t, runErr)
			assert.Empty(t, stdout, "a warning reached the stream a script parses")
			assert.Equal(t, strings.Join(warnings, "\n")+"\nerror: "+refusal.Error()+"\n", stderr)
		})
	}
}

// TestADeniedCommandShowsNoWarningOverTheExecChannel is the negative of the
// test above. Method: the daemon's authorization refusal beside a response
// that warns, read by a plain SSH client.
//
// VALIDATES: a caller the daemon denied the command reads the refusal alone,
// as in the web terminal.
// PREVENTS: a warning telling a denied caller what the answer was about.
func TestADeniedCommandShowsNoWarningOverTheExecChannel(t *testing.T) {
	srv := answerServer(t, func(string) (*plugin.Response, error) {
		return &plugin.Response{
			Status: plugin.StatusError, Error: plugin.UnauthorizedMessage,
			Warnings: []string{"private cleanup diagnostic"},
		}, plugindispatch.ErrUnauthorized
	})
	stdout, stderr, err := runRawSSHExec(t, srv, "show cleanup")
	require.Error(t, err)
	assert.Empty(t, stdout)
	assert.Equal(t, "error: "+plugin.UnauthorizedMessage+"\n", stderr)
}

// TestACommandWhosePluginIsDownIsAFailedCommandOverTheExecChannel: the frame
// states a command the daemon knows and could not complete as a failed
// command, and only a text that names no command as not understood. Method:
// the refusal of a command whose configured plugin is down, that refusal
// joined with the failure of the part the daemon does itself (`clear bgp rib
// out`), and an unknown-command refusal as the control, each read by the
// framed client.
//
// VALIDATES: Answer.NotUnderstood is false for the first two and true for the
// control, and all three keep the refusal's text and the error verdict.
// PREVENTS: a client told that the daemon never attempted a command it did
// attempt. ErrConfiguredPluginNotRunning wraps ErrUnknownCommand, so a frame
// chosen on ErrUnknownCommand alone makes the first two cases red.
func TestACommandWhosePluginIsDownIsAFailedCommandOverTheExecChannel(t *testing.T) {
	down := opererr.Wrap(plugindispatch.ErrConfiguredPluginNotRunning,
		`the command "clear bgp rib out" is not available: plugin "bgp-rib" serves it and is not running`,
		"only the running plugin answers it", "ze request plugin restart bgp-rib")
	unknown := opererr.Wrap(plugindispatch.ErrUnknownCommand,
		`unknown command "shwo bgp"`, "no registered command takes these words", "show command catalog")
	cases := []struct {
		name          string
		line          string
		err           error
		notUnderstood bool
	}{
		{"the configured plugin is down", "clear bgp rib out *", down, false},
		{"the daemon's own part failed as well", "clear bgp rib out *",
			errors.Join(down, errors.New("the reactor stopped")), false},
		{"the text names no command", "shwo bgp", unknown, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := answerServer(t, func(string) (*plugin.Response, error) { return nil, tc.err })

			var body strings.Builder
			answer, err := sshclient.ExecCommandStream(answerCredentials(t, srv), tc.line, &body)
			require.EqualError(t, err, tc.err.Error())
			assert.Equal(t, tc.notUnderstood, answer.NotUnderstood)
			assert.Equal(t, rpc.VerdictError, answer.Verdict)
			assert.Zero(t, answer.Count)
			assert.Empty(t, body.String())
		})
	}
}
