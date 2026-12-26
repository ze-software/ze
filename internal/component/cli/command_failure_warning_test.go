// Design: docs/architecture/cli/error-surface.md -- what a failed command says besides its error
// Related: model_mode.go -- executeOperationalCommand, besideError
// Related: model_render.go -- setErrorBeneath

package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

// runFailedCommand runs line in a command-only session whose executor answers
// output beside failure, and answers the session once Update applied the
// result.
func runFailedCommand(t *testing.T, line string, output CommandOutput, failure error) Model {
	t.Helper()
	m := NewCommandModel(FilesystemAuthorityOperatorLocal)
	m.SetCommandExecutor(func(string) (CommandOutput, error) { return output, failure })
	updated, _ := m.Update(m.executeOperationalCommand(line)())
	next, ok := updated.(Model)
	require.True(t, ok, "Update must answer a Model")
	return next
}

// TestAFailedCommandShowsItsWarningsAboveTheError: an interactive session
// shows what a failed command said besides its error. Method: the executor of
// a session answers warnings beside an error of several lines, beside an error
// of one line, and beside a completed answer; each result goes through Update.
//
// VALIDATES: the viewport holds the warnings, then the completed answer, then
// the text of an error of several lines; row 1 holds the problem line.
// PREVENTS: the session showing the error alone, so the operator never learns
// what `request data repair` left out of the salvage. With the result's
// besideError not shown, every case goes red.
func TestAFailedCommandShowsItsWarningsAboveTheError(t *testing.T) {
	const warning = "2 entries did not read and are not in the salvage\n1 history keys were dropped from the salvage"
	refusal := opererr.New("1 history errors remain in the salvage at /srv/salvage",
		"unresolved history cannot be called repaired", "ze data --path /srv/salvage check")
	cases := []struct {
		name    string
		line    string
		output  CommandOutput
		failure error
		view    string
		row     string
	}{
		{"an error of several lines", "request data repair path /srv/salvage", CommandOutput{Warning: warning}, refusal,
			warning + "\n" + refusal.Error(), refusal.Problem()},
		{"an error of one line", "request data repair path /srv/salvage", CommandOutput{Warning: warning},
			errors.New("the repair stopped"), warning, "the repair stopped"},
		{"a completed answer", "show cleanup | json compact", CommandOutput{Text: `{"cleaned":2}`, Warning: warning},
			errors.New("the repair stopped"), warning + "\n" + `{"cleaned":2}`, "the repair stopped"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := runFailedCommand(t, tc.line, tc.output, tc.failure)
			assert.Equal(t, tc.view, strings.TrimRight(m.viewportContent, "\n"))
			require.ErrorIs(t, m.err, tc.failure)
			assert.Contains(t, m.feedbackLine(), tc.row)
		})
	}
}

// TestAFailedCommandWithNothingBesideItsError is the negative of the test
// above. Method: a failure with no warning under a chain that would count an
// empty answer, then a denied command whose response warns.
//
// VALIDATES: the viewport stays as it was when the command said nothing but
// its error, and a denied caller is not shown the warning.
// PREVENTS: `| count` over no answer read as a result, and a warning telling
// a denied caller what the answer was about.
func TestAFailedCommandWithNothingBesideItsError(t *testing.T) {
	before := NewCommandModel(FilesystemAuthorityOperatorLocal).viewportContent

	failed := runFailedCommand(t, "show cleanup | count", CommandOutput{}, errors.New("the cleanup stopped"))
	assert.Equal(t, before, failed.viewportContent)
	assert.Contains(t, failed.feedbackLine(), "the cleanup stopped")

	denied := runFailedCommand(t, "show cleanup", CommandOutput{Warning: "private cleanup diagnostic"}, plugindispatch.ErrUnauthorized)
	assert.Equal(t, before, denied.viewportContent)
	assert.NotContains(t, denied.View().Content, "private cleanup diagnostic")
	require.ErrorIs(t, denied.err, plugindispatch.ErrUnauthorized)
}
