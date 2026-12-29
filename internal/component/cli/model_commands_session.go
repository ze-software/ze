// Design: docs/architecture/config/yang-config-design.md — session visibility commands
// Overview: model_commands.go — command dispatch

package cli

import (
	"slices"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// showSessionsCommand is the line that lists the editing sessions, the fix
// line of every refusal that names a session id.
const showSessionsCommand = cmdShow + " " + cmdSessions

// errUsageShowSessions refuses words after `show sessions`: it lists every
// session and takes no path.
var errUsageShowSessions = opererr.New("usage: show sessions",
	"show sessions lists every editing session with pending changes and takes no further word",
	showSessionsCommand)

// cmdShowSessionsRequest answers `show sessions`, given the words after
// `sessions`: none is accepted, and the listing needs an editing session.
func (m *Model) cmdShowSessionsRequest(args []string) (commandResult, error) {
	if len(args) != 0 {
		return commandResult{}, errUsageShowSessions
	}
	if !m.editor.HasSession() {
		return commandResult{}, errShowSessionsRequiresAnActiveEditingSession
	}
	return m.cmdShowSessions()
}

// discardsOtherSession reports whether the arguments of `discard` are its
// `session <id>` form rather than `all` or a path.
func discardsOtherSession(args []string) bool {
	if len(args) == 0 {
		return false
	}
	return args[0] == cmdSession
}

// cmdShowBlame displays blame-annotated configuration with per-line authorship.
func (m *Model) cmdShowBlame() (commandResult, error) { //nolint:unparam // dispatch table requires (commandResult, error)
	return commandResult{output: m.editor.blameView()}, nil
}

// cmdShowChanges displays pending changes for the current session (default) or all sessions.
func (m *Model) cmdShowChanges(args []string) (commandResult, error) {
	showAll := len(args) > 0 && args[0] == cmdAll

	if showAll {
		return m.cmdShowChangesAll()
	}

	changes := m.editor.PendingChanges(m.editor.SessionID())
	if len(changes) == 0 {
		return commandResult{
			statusMessage: "No pending changes",
			refreshConfig: true,
		}, nil
	}

	var tb5 textbuf.Buffer
	tb5.Int(int64(len(changes))).Str(" pending")
	if len(changes) == 1 {
		tb5.Str(" change")
	} else {
		tb5.Str(" changes")
	}
	msg := tb5.String()

	// Show tree with diff gutter, even if changes column is disabled.
	view := m.configViewAtPath(m.contextPath)
	view.forceChanges = true
	return commandResult{
		statusMessage: msg,
		configView:    view,
	}, nil
}

// formatChangeEntry writes a single change entry with appropriate marker and command.
func formatChangeEntry(b *textbuf.Buffer, change config.PendingChange) {
	switch change.Kind {
	case config.PendingChangeDelete:
		b.Str("  - delete ").Str(change.Path)
		if change.Member != "" {
			b.Byte(' ').Str(change.Member)
			b.Str("\n")
			return
		}
		b.Str("  (was: ").Str(change.Previous).Str(")\n")
	case config.PendingChangeRename:
		b.Str("  ~ rename ").Str(change.OldPath).Str(" to ").Str(change.NewPath).Byte('\n')
	case config.PendingChangeCopy:
		b.Str("  + copy ").Str(change.OldPath).Str(" to ").Str(change.NewPath).Byte('\n')
	case config.PendingChangeInsert:
		b.Str("  ~ insert ").Str(change.Path).Byte(' ').Str(change.Value).Byte('\n')
	case config.PendingChangeDeactivate:
		b.Str("  ~ deactivate ").Str(change.Path)
		writeChangeMember(b, change.Member)
	case config.PendingChangeActivate:
		b.Str("  ~ activate ").Str(change.Path)
		writeChangeMember(b, change.Member)
	case "", config.PendingChangeSet:
		marker := byte('+')
		annotation := "(new)"
		if change.Previous != "" {
			marker = '*'
			var tb textbuf.Buffer
			annotation = tb.Str("(was: ").Str(change.Previous).Byte(')').String()
		}
		b.Str("  ").Byte(marker).Str(" set ").Str(change.Path).Byte(' ').Str(change.Value).Str("  ").Str(annotation).Byte('\n')
	default:
		panic("BUG: invalid pending change kind")
	}
}

// writeChangeMember ends a toggle line: a leaf-list member toggle names the
// member, a leaf or path toggle has none.
func writeChangeMember(b *textbuf.Buffer, member string) {
	if member != "" {
		b.Byte(' ').Str(member)
	}
	b.Byte('\n')
}

// cmdShowChangesAll displays pending changes summary grouped by session.
func (m *Model) cmdShowChangesAll() (commandResult, error) {
	sessions := m.editor.ActiveSessions()
	if len(sessions) == 0 {
		return commandResult{
			statusMessage: "No pending changes",
			refreshConfig: true,
		}, nil
	}

	total := 0
	for _, sid := range sessions {
		total += len(m.editor.PendingChanges(sid))
	}
	var tb6 textbuf.Buffer
	tb6.Int(int64(total)).Str(" pending")
	if total == 1 {
		tb6.Str(" change")
	} else {
		tb6.Str(" changes")
	}
	tb6.Str(" across ").Int(int64(len(sessions))).Str(" sessions")
	msg := tb6.String()
	return commandResult{
		statusMessage: msg,
		refreshConfig: true,
	}, nil
}

// cmdShowSessions answers `show sessions`: the active sessions with pending
// changes and their change counts. It reads and changes nothing, so it is
// ungated, as every display is.
func (m *Model) cmdShowSessions() (commandResult, error) {
	sessions := m.editor.ActiveSessions()
	if len(sessions) == 0 {
		return commandResult{output: "No active sessions."}, nil
	}

	var b textbuf.Buffer
	b.Str("Active editing sessions:\n")
	myID := m.editor.SessionID()
	for _, sid := range sessions {
		if sid == myID {
			b.Str("* ")
		} else {
			b.Str("  ")
		}
		changes := m.editor.PendingChanges(sid)
		changeWord := "changes"
		if len(changes) == 1 {
			changeWord = "change"
		}
		b.Str(sid).Str(" - ").Int(int64(len(changes))).Str(" pending ").Str(changeWord).Byte('\n')
	}
	return commandResult{output: b.String()}, nil
}

// cmdDiscardOtherSession answers `discard session <id>`, given the words after
// `session`: it drops another session's pending changes and keeps every other
// session's, the other sessions of its account included. It closes no
// connection. The editor refuses this session's own id and an id no session
// holds (Editor.DiscardPending), so the web editor, which calls it too, gets the
// same refusals. Who may run it is the profile's `edit` section under the discard
// permission (ConfigPermission).
func (m *Model) cmdDiscardOtherSession(args []string) (commandResult, error) {
	request, err := contract.ParseDiscard(slices.Concat([]string{cmdSession}, args))
	if err != nil {
		return commandResult{}, err
	}
	return m.discardOtherSession(request)
}

func (m *Model) discardOtherSession(request contract.DiscardRequest) (commandResult, error) {
	warning, err := m.editor.DiscardPending(request)
	if err != nil {
		return commandResult{}, err
	}
	m.searchCache = "" // The entries that went show in this session too.
	m.recordConfigDiscard(m.editor.TakeDiscardAudit())
	var status textbuf.Buffer
	status.Str("Discarded the pending changes of session ").Str(request.Session)
	return discardResult(status.String(), warning), nil
}
