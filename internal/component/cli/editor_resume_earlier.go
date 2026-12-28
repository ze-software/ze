// Design: docs/architecture/config/yang-config-design.md -- resuming the pending changes of an earlier session
// Related: editor_resume.go -- ResumeSessionChanges, the one resume
// Related: editor_session.go -- OrphanedSessions, the account and origin match
// Related: model_commands_resume.go -- cmdResumeSession, the operator command

package cli

import (
	"slices"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// errResumeNotEarlierSession refuses an id that is not an earlier session of
// this account over the same access with pending changes: another account's
// session, this session itself, or an id no session holds. A mistyped id
// therefore never reads as a resume that happened.
func errResumeNotEarlierSession(sessionID, userAtOrigin string) error {
	var problem, why textbuf.Buffer
	problem.Str("no earlier session ").Str(sessionID).Str(" of ").Str(userAtOrigin).
		Str(" holds pending changes, so there is nothing to resume")
	why.Str("resume session takes over the pending changes of an earlier session of your own account (").
		Str(userAtOrigin).Str("), named by its id exactly as show sessions lists it")
	return opererr.New(problem.String(), why.String(), showSessionsCommand)
}

// errResumeNoEarlierSession refuses `resume session all` when no earlier
// session of this account and origin holds pending changes, so it never reads
// as done.
func errResumeNoEarlierSession(userAtOrigin string) error {
	var problem textbuf.Buffer
	problem.Str("no earlier session of ").Str(userAtOrigin).
		Str(" holds pending changes, so there is nothing to resume")
	return opererr.New(problem.String(),
		"resume session takes over the pending changes an earlier session of your own account left behind",
		showSessionsCommand)
}

// errResumeLockFailed reports a resume that could not lock the configuration,
// so it moved nothing: the changes stay pending under sessionID. cause is the
// storage error, kept as evidence.
func errResumeLockFailed(sessionID string, cause error) error {
	var problem textbuf.Buffer
	problem.Str("the pending changes of session ").Str(sessionID).
		Str(" could not be resumed, because the configuration could not be locked")
	return opererr.Wrap(cause, problem.String(),
		"nothing moved: the changes stay pending under that session, and resume session takes them over once storage answers",
		"run show doctor")
}

// ResumableSessions answers the ids of the other sessions of this account and
// origin that hold pending changes, oldest first. They are what a session that
// was lost (an SSH drop) leaves behind, and what `resume session` takes over.
//
// The editor does not know whether such a session is still open: the daemon
// learns of a dropped connection only when SSH notices, which can be long
// after the operator reconnected. The operator decides, as for
// `discard session`. An editor with no session answers none.
//
// The saved draft is read again, because another login can have saved since the
// screen was last refreshed. The resume itself refuses one that cannot be read.
func (e *Editor) ResumableSessions() []string {
	if e.session == nil {
		return nil
	}
	pending := e.ActiveSessions()
	if e.store != nil {
		saved, err := e.readSavedDraft(e.store)
		if err == nil {
			for _, session := range saved.sessions() {
				if saved.stateOf(session) == noteHappened {
					continue // Its changes are published, and only wait for their cleanup.
				}
				if saved.holds(session) { // A baseline line alone is no change.
					pending = append(pending, session)
				}
			}
			slices.Sort(pending)
			pending = slices.Compact(pending)
		}
	}
	return e.session.OrphanedSessions(pending)
}

// ResumeEarlierSession moves every pending change of each session named to this
// session, so that this session's `show | changes` and `commit now` include it.
// It refuses an id ResumableSessions does not answer, and then moves nothing. A
// store failure is returned, never reported as a resume.
func (e *Editor) ResumeEarlierSession(sessionIDs ...string) error {
	if e.session == nil {
		return errNoSessionSet
	}
	resumable := e.ResumableSessions()
	for _, sessionID := range sessionIDs {
		if !slices.Contains(resumable, sessionID) {
			return errResumeNotEarlierSession(sessionID, e.session.UserAtOrigin())
		}
	}
	return e.ResumeSessionChanges(sessionIDs...)
}
