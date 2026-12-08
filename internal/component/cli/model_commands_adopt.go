// Design: docs/architecture/config/yang-config-design.md -- adopting the pending changes of an earlier session
// Overview: model_commands.go -- command dispatch
// Related: editor_adopt.go -- AdoptableSessions, AdoptEarlierSession
// Related: model_commands_session.go -- who and disconnect, the sibling session commands

package cli

import (
	"errors"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var errUsageAdopt = errors.New("usage: adopt all | adopt <session-id>")

// writeAdoptableChanges writes one line per pending change, with the value of
// a secret leaf masked (Editor.PendingChangeSummary).
func (m *Model) writeAdoptableChanges(b *textbuf.Buffer, changes []config.PendingChange) {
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

// cmdAdopt takes over the pending changes of an earlier session of this
// account and origin, or of every such session with `adopt all`, oldest
// first, so that a later session's assignment to a leaf replaces an earlier
// one. The editor refuses any other id (Editor.AdoptEarlierSession). The
// answer lists what was adopted, secrets masked. Who may run it is the
// profile's `edit` section under the set permission (ConfigPermission):
// adopting puts changes into this session's candidate, as typing them does.
func (m *Model) cmdAdopt(args []string) (commandResult, error) {
	if len(args) != 1 {
		return commandResult{}, errUsageAdopt
	}
	targets := []string{args[0]}
	if args[0] == cmdAll {
		targets = m.editor.AdoptableSessions()
		if len(targets) == 0 {
			return commandResult{}, errAdoptNoEarlierSession(m.editor.session.UserAtOrigin())
		}
	}

	var output, status textbuf.Buffer
	total := 0
	for _, sid := range targets {
		changes := m.editor.PendingChanges(sid)
		if err := m.editor.AdoptEarlierSession(sid); err != nil {
			return commandResult{}, err
		}
		total += len(changes)
		output.Str("Adopted from ").Str(sid).Str(":\n")
		m.writeAdoptableChanges(&output, changes)
	}
	status.Str("Adopted ")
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

// OfferAdoption shows, when the session opens, the pending changes that
// earlier sessions of this account and origin left behind, secrets masked,
// with the commands that take them over or drop them. Doing nothing declines:
// the changes stay pending and `who` keeps listing them. A user whose profile
// refuses `adopt` is offered nothing, and a model with no editing session has
// nothing to offer.
//
// The owner MUST call it after SetConfigAuthorizer and SetStartMode and
// before the program runs: the offer goes to the viewport of the mode the
// session opens in.
func (m *Model) OfferAdoption() {
	if !m.hasEditor() {
		return
	}
	sessions := m.editor.AdoptableSessions()
	if len(sessions) == 0 {
		return
	}
	if err := m.authorizeConfigVerb(cmdAdopt); err != nil {
		return
	}
	var b textbuf.Buffer
	for _, sid := range sessions {
		changes := m.editor.PendingChanges(sid)
		b.Str("Your earlier session ").Str(sid).Str(" left ")
		writePendingChangeCount(&b, len(changes))
		b.Str(":\n")
		m.writeAdoptableChanges(&b, changes)
		b.Str("  to take them over, run: ").Str(cmdAdopt).Byte(' ').Str(sid).Byte('\n')
		b.Str("  to drop them, run: ").Str(cmdDisconnect).Byte(' ').Str(sid).Byte('\n')
	}
	b.Str("To take over every earlier session at once, run: ").Str(cmdAdopt).Byte(' ').Str(cmdAll).Byte('\n')
	m.setViewportText(b.String())
}
