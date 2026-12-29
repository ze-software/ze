// Design: docs/architecture/config/change-file-structural-ops.md -- a discard that could not change the saved draft.
// Related: editor_commit.go -- the discards of a session.
// Related: editor_take_out.go -- writeDiscard, which stores what a discard left.
// Related: editor_saved_draft.go -- the one reader and the one writer of the shared draft.

package cli

import (
	"errors"

	"github.com/ze-software/ze/internal/core/opererr"
)

// discardSavedFailure retains the cause while giving every editing surface
// the same storage check and retry instructions before intent is consumed. A
// draft that cannot be read brings its own way out.
func (e *Editor) discardSavedFailure(cause error) error {
	if errors.Is(cause, errDraftUnreadable) {
		return cause
	}
	return opererr.Wrap(cause,
		"Your saved configuration changes could not be discarded.",
		"The running configuration is unchanged. Keep the pending files; repair the reported storage or configuration error, then retry Discard all in the browser or discard all in the editor",
		e.sessionCommands().Check)
}
