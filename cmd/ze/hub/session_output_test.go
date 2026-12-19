// Design: docs/architecture/cli/error-surface.md -- what a failed command says besides its error
// Related: session_editor.go -- sessionOutput, failedAnswerText

package hub

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
)

// TestAFailedCommandGivesTheSessionItsWarningsAndItsAnswer: a session model is
// given what a failed command said besides its error. Method: the executor of
// the `ze start --cli` console runs over a dispatcher that answers each kind of
// failure beside data. The SSH session's executor is checked in
// service_ssh_test.go.
//
// VALIDATES: the warnings arrive with every failure. The data arrives when the
// command kept it as an answer, or wrote its refusal whole, and only then.
// PREVENTS: the report of `request data repair` missing from a session, and a
// refused artifact operation showing the operator an HTTP status as its answer.
func TestAFailedCommandGivesTheSessionItsWarningsAndItsAnswer(t *testing.T) {
	failed := func() *plugin.Response {
		return &plugin.Response{
			Status: plugin.StatusError, Error: "the command failed",
			Data: plugin.Map{"recovered": 1}, Warnings: []string{"one entry is missing"},
		}
	}
	kept := failed()
	kept.KeepAnswerBesideError()

	cases := []struct {
		name     string
		response *plugin.Response
		failure  error
		text     string
	}{
		{"an answer the command kept", kept, nil, `{"recovered":1}`},
		{"a refusal the command wrote whole", failed(), plugin.NewRefusalError("error: the command failed\n"), `{"recovered":1}`},
		{"data that is not an answer", failed(), nil, ""},
		{"data beside a plain error", failed(), errors.New("the command failed"), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dispatch := plugin.CommandDispatcher(func(context.Context, plugin.CallerIdentity, string) (*plugin.Response, error) {
				return tc.response, tc.failure
			})
			output, err := attachedCLIExecutor(dispatch)("show fixture")
			require.EqualError(t, err, "the command failed")
			assert.Equal(t, tc.text, output.Text)
			assert.Equal(t, "one entry is missing", output.Warning)
		})
	}
}
