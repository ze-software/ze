// Design: docs/architecture/config/change-file-structural-ops.md -- a refusal over a saved draft or a change file shows none of its text.
// Related: editor_saved_draft.go -- readSavedDraft
// Related: editor_draft.go -- readChangeFile

package cli

import (
	"errors"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// unreadText says why the text of a saved draft or of a change file cannot be
// read. The parser quotes the names and the values of the line it refuses, and
// one of them can be a secret. So its error is not kept, only the number of the
// line. digest names the text that was refused.
type unreadText struct {
	digest config.TextDigest
	line   int // Zero when the refusal is about no line.
	// cause is config.ErrDraftNoHeader, which holds nothing of the text, or nil.
	cause error
}

func newUnreadText(data []byte, refusal error) *unreadText {
	unread := &unreadText{digest: config.DigestText(data)}
	if errors.Is(refusal, config.ErrDraftNoHeader) {
		unread.cause = config.ErrDraftNoHeader
		return unread
	}
	if at, found := errors.AsType[*config.LineError](refusal); found {
		unread.line = at.Line()
	}
	return unread
}

func (u *unreadText) Error() string {
	if u.cause != nil {
		return u.cause.Error()
	}
	const hidden = "Ze cannot read it, and does not show it, because it can hold a secret"
	if u.line == 0 {
		return hidden
	}
	var text textbuf.Buffer
	return text.Str("line ").Int(int64(u.line)).Str(": ").Str(hidden).String()
}

func (u *unreadText) Unwrap() error { return u.cause }

// DraftStillUnreadable reports whether the saved draft of configPath holds the
// very text that problem, from ResumeSession, refused. Nothing is parsed, so a
// caller can ask often. It compares the text and no time, so it sees a draft
// that another one replaced within one tick of the clock. It answers false when
// problem is about anything else, or when the store does not answer: a resume
// then says what is wrong.
func DraftStillUnreadable(store storage.Storage, configPath string, problem error) bool {
	if !IsUnreadableDraft(problem) {
		return false
	}
	refused, found := errors.AsType[*unreadText](problem)
	if !found {
		return false
	}
	data, err := store.ReadFile(DraftPath(configPath))
	// refuse-by-default: guards Editor.ResumeSession -- false makes the web editor (resumeAgain) call it, and it refuses with the error of the store
	if err != nil {
		return false
	}
	return config.DigestText(data) == refused.digest
}
