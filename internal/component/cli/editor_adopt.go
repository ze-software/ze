// Design: docs/architecture/config/yang-config-design.md -- adopting the pending changes of an earlier session
// Related: editor_draft.go -- AdoptSession, the rewrite of one session's records
// Related: editor_session.go -- OrphanedSessions, the account and origin match
// Related: model_commands_session.go -- cmdAdopt, the operator command

package cli

import (
	"slices"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// errAdoptNotEarlierSession refuses an id that is not an earlier session of
// this account over the same access with pending changes: another account's
// session, this session itself, or an id no session holds. A mistyped id
// therefore never reads as an adoption that happened.
func errAdoptNotEarlierSession(sessionID, userAtOrigin string) error {
	var problem, why textbuf.Buffer
	problem.Str("no earlier session ").Str(sessionID).Str(" of ").Str(userAtOrigin).
		Str(" holds pending changes, so there is nothing to adopt")
	why.Str("adopt takes over the pending changes of an earlier session of your own account (").
		Str(userAtOrigin).Str("), named by its id exactly as who lists it")
	return opererr.New(problem.String(), why.String(), cmdWho)
}

// errAdoptNoEarlierSession refuses `adopt all` when no earlier session of this
// account and origin holds pending changes, so it never reads as done.
func errAdoptNoEarlierSession(userAtOrigin string) error {
	var problem textbuf.Buffer
	problem.Str("no earlier session of ").Str(userAtOrigin).
		Str(" holds pending changes, so there is nothing to adopt")
	return opererr.New(problem.String(),
		"adopt takes over the pending changes an earlier session of your own account left behind",
		cmdWho)
}

// AdoptableSessions answers the ids of the other sessions of this account and
// origin that hold pending changes, oldest first. They are what a session that
// was lost (an SSH drop) leaves behind, and what `adopt` takes over.
//
// The editor does not know whether such a session is still open: the daemon
// learns of a dropped connection only when SSH notices, which can be long
// after the operator reconnected. The operator decides, as for `disconnect`.
// An editor with no session answers none.
func (e *Editor) AdoptableSessions() []string {
	if e.session == nil {
		return nil
	}
	return e.session.OrphanedSessions(e.ActiveSessions())
}

// AdoptEarlierSession moves every pending change of sessionID to this session,
// so that this session's `show | changes` and `commit now` include it. It
// refuses an id AdoptableSessions does not answer. A store failure is
// returned, never reported as an adoption.
func (e *Editor) AdoptEarlierSession(sessionID string) error {
	if e.session == nil {
		return errNoSessionSet
	}
	if !slices.Contains(e.AdoptableSessions(), sessionID) {
		return errAdoptNotEarlierSession(sessionID, e.session.UserAtOrigin())
	}
	return e.AdoptSession(sessionID)
}
