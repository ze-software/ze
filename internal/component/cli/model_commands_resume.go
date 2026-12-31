// Design: docs/architecture/config/yang-config-design.md -- resuming the pending changes of an earlier session
// Overview: model_commands.go -- command dispatch
// Related: editor_resume_earlier.go -- ResumableSessions, ResumeEarlierSession
// Related: model_commands_session.go -- show sessions and discard session, the sibling session commands

package cli

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// errUsageResume refuses a `resume` that is not `resume session all` or
// `resume session <session-id>`, and names `show sessions`, which lists the
// ids it takes.
var errUsageResume = opererr.New("usage: resume session all | resume session <session-id>",
	"resume session takes over the pending changes of an earlier session of your own account, named by its id exactly as show sessions lists it, or of every one with all",
	showSessionsCommand)

// writeResumableChanges writes one line per pending change, with the value of
// a secret leaf masked (Editor.PendingChangeSummary).
func (m *Model) writeResumableChanges(b *textbuf.Buffer, changes []config.PendingChange) {
	for _, change := range changes {
		b.Str("  ").Str(m.editor.PendingChangeSummary(change)).Byte('\n')
	}
}

// writePendingChangeCount writes "<n> pending change" or "<n> pending changes".
func writePendingChangeCount(b *textbuf.Buffer, count int) {
	b.Int(int64(count)).Str(" pending change")
	if count != 1 {
		b.Byte('s')
	}
}

// cmdResumeSession answers `resume session <id>` and `resume session all`: it
// takes over the pending changes of an earlier session of this account and
// origin, or of every such session in one step: the value that a later session
// set for a leaf replaces an earlier one. The editor refuses any other id
// (Editor.ResumeEarlierSession). The answer lists what was taken over, and then
// each value that was replaced, secrets masked. Who may run it is the profile's `edit` section under the set
// permission (ConfigPermission): resuming puts changes into this session's
// candidate, as typing them does.
func (m *Model) cmdResumeSession(args []string) (commandResult, error) {
	if len(args) != 2 {
		return commandResult{}, errUsageResume
	}
	if args[0] != cmdSession {
		return commandResult{}, errUsageResume
	}
	targets := []string{args[1]}
	if args[1] == cmdAll {
		targets = m.editor.ResumableSessions()
		if len(targets) == 0 {
			return commandResult{}, errResumeNoEarlierSession(m.editor.session.UserAtOrigin())
		}
	}

	var output, status textbuf.Buffer
	total := 0
	for _, sid := range targets {
		changes := m.editor.PendingChanges(sid) // Once resumed they are this session's.
		total += len(changes)
		output.Str("Resumed from ").Str(sid).Str(":\n")
		m.writeResumableChanges(&output, changes)
	}
	if err := m.editor.ResumeEarlierSession(targets...); err != nil {
		return commandResult{}, err
	}
	if replaced := m.editor.TakeDiscardNotice(); replaced != "" {
		output.Str(replaced).Byte('\n')
	}
	status.Str("Resumed ")
	writePendingChangeCount(&status, total)
	status.Str(" from ").Int(int64(len(targets))).Str(" earlier session")
	if len(targets) != 1 {
		status.Byte('s')
	}
	return commandResult{
		output:        output.String(),
		statusMessage: status.String(),
		revalidate:    true,
	}, nil
}

// OfferResume shows, when the session opens, the pending changes that
// earlier sessions of this account and origin left behind, secrets masked,
// with the commands that take them over or drop them. Doing nothing declines:
// the changes stay pending and `show sessions` keeps listing them. A user
// whose profile refuses `resume` is offered nothing, and a model with no
// editing session has nothing to offer.
//
// A saved draft that the session could not read is said first, whatever the
// profile allows: the configuration on screen then lacks what was saved. So is a
// commit of this account and origin that did not finish.
//
// The owner MUST call it after SetConfigAuthorizer and SetStartMode and
// before the program runs: the offer goes to the viewport of the mode the
// session opens in.
func (m *Model) OfferResume() {
	if m.editor == nil {
		if hooks, ok := m.editorBackend.(RemoteEditorHooks); ok {
			if notice := hooks.AdoptableNotice(); notice != "" {
				m.setViewportText(notice)
			}
		}
		return
	}
	var b textbuf.Buffer
	b.Str(m.editor.DraftNotice()).Str(m.editor.UnfinishedCommitNotice())
	m.writeSessionOffer(&b)
	text := b.String()
	if text == "" {
		return
	}
	m.setViewportText(text)
}

// writeSessionOffer writes the offer of each earlier session. It writes nothing
// when there is none, or when the profile refuses `resume`.
func (m *Model) writeSessionOffer(b *textbuf.Buffer) {
	sessions := m.editor.ResumableSessions()
	if len(sessions) == 0 {
		return
	}
	if err := m.authorizeConfigVerb(cmdResume); err != nil {
		return
	}
	for _, sid := range sessions {
		changes := m.editor.PendingChanges(sid)
		b.Str("Your earlier session ").Str(sid).Str(" left ")
		writePendingChangeCount(b, len(changes))
		b.Str(":\n")
		m.writeResumableChanges(b, changes)
		b.Str("  to take them over, run: ").Str(cmdResume).Byte(' ').Str(cmdSession).Byte(' ').Str(sid).Byte('\n')
		b.Str("  to drop them, run: ").Str(cmdDiscard).Byte(' ').Str(cmdSession).Byte(' ').Str(sid).Byte('\n')
	}
	b.Str("To take over every earlier session at once, run: ").
		Str(cmdResume).Byte(' ').Str(cmdSession).Byte(' ').Str(cmdAll).Byte('\n')
}
