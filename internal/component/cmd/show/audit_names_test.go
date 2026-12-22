// Related: op_pipe.go -- unheldNameRefusalWithFix, which quotes the names
// Related: audit.go -- unheldAuditName, which chooses the names of the fix

package show

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/configtext"
)

// refuseUnknownActor asks `show audit | limit actor nobody` of a log that holds
// entries, and answers the text of the refusal.
func refuseUnknownActor(t *testing.T, entries ...audit.Entry) string {
	t.Helper()
	RegisterAuditProvider(func(filter audit.Filter) []audit.Entry {
		if filter.Actor != "" {
			return nil
		}
		return entries
	})
	t.Cleanup(func() { RegisterAuditProvider(nil) })
	resp, err := handleShowAudit(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyActor, "nobody"}},
	}))
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.Equal(t, plugin.StatusError, resp.Status)
	return fmt.Sprintf("%+v", resp)
}

// TestUnknownAuditActorQuotesOfferedNames holds names a client offered at a
// refused login beside the name of a user who committed a change.
//
// VALIDATES: every name is listed quoted, and the fix names the user.
// PREVENTS: a client writing a pipe, or a line of its own, into the text an
// operator reads and the command an operator pastes.
func TestUnknownAuditActorQuotesOfferedNames(t *testing.T) {
	const piped, control = "a | save /etc/passwd", "b\nfix: reboot"
	text := refuseUnknownActor(t,
		audit.Entry{Actor: piped, Action: audit.ActionAuthFail},
		audit.Entry{Actor: control, Action: audit.ActionAuthFail},
		audit.Entry{Actor: "carol", Action: audit.ActionConfigCommit},
	)
	require.NotEqual(t, piped, configtext.QuoteCommandWord(piped))
	assert.Contains(t, text, configtext.QuoteCommandWord(piped))
	assert.NotContains(t, text, control)
	assert.Contains(t, text, "fix: "+cmdShowAudit+" | limit actor carol")
}

// TestUnknownAuditActorSuggestsNoOfferedName holds refused logins alone.
//
// VALIDATES: the refusal lists the name, and its fix is the bare command.
// PREVENTS: a command to paste built from a name that only a client supplied.
func TestUnknownAuditActorSuggestsNoOfferedName(t *testing.T) {
	text := refuseUnknownActor(t, audit.Entry{Actor: "mallory", Action: audit.ActionAuthFail})
	assert.Contains(t, text, "mallory")
	assert.Contains(t, text, "fix: "+cmdShowAudit)
	assert.NotContains(t, text, "| limit actor mallory")
}

// TestUnheldNameRefusalQuotesItsFix refuses a value while the one held name
// needs quotes.
//
// VALIDATES: the fix is one command that names the held value.
// PREVENTS: a fix that reads as another command once it is pasted.
func TestUnheldNameRefusalQuotesItsFix(t *testing.T) {
	refusal := unheldNameRefusal("show metrics", "name", "x", []string{"two words"}, false)
	require.NotNil(t, refusal)
	assert.Contains(t, fmt.Sprintf("%+v", refusal),
		"fix: show metrics | limit name "+configtext.QuoteCommandWord("two words"))
}
