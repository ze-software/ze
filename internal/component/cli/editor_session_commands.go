// Design: docs/architecture/config/change-file-structural-ops.md -- what a message about an unfinished commit tells the operator to type
// Related: editor_settle.go -- the messages about an unfinished commit
// Related: editor_session_cleanup.go -- sessionCleanupWarning
// Related: editor_saved_draft.go -- SetDraftClearCommand, the same for an unreadable draft

package cli

import "github.com/ze-software/ze/internal/core/textbuf"

// SessionCommands names the commands that a message of an editor tells its user
// to type. Every field but DiscardPath and Check MUST be set.
type SessionCommands struct {
	// CommitForce commits the session over an unfinished commit.
	CommitForce string
	// DiscardAll drops every change of the session.
	DiscardAll string
	// DiscardPath drops one change when its path follows. It is empty where no
	// command does that: a message then names DiscardAll.
	DiscardPath string
	// Save saves the session.
	Save string
	// Check looks for what is wrong with the store. Empty stands for the command
	// of the configuration editor.
	Check string
}

// SetSessionCommands replaces the commands of the configuration editor in the
// messages of this one, for a session that is edited by other commands. The
// caller MUST call it before the first command of the session runs.
func (e *Editor) SetSessionCommands(commands SessionCommands) {
	e.commands = &commands
}

func (e *Editor) sessionCommands() SessionCommands {
	const check = "run show doctor"
	if e.commands != nil {
		commands := *e.commands
		if commands.Check == "" {
			commands.Check = check
		}
		return commands
	}
	return SessionCommands{
		CommitForce: commitNowForce,
		DiscardAll:  cmdDiscard + " " + cmdAll,
		DiscardPath: cmdDiscard,
		Save:        cmdSave,
		Check:       check,
	}
}

// ways says what each answer to an unfinished commit does.
func (c SessionCommands) ways() string {
	var ways textbuf.Buffer
	return ways.Str(c.CommitForce).Str(" applies its changes to the configuration as it is now, and ").
		Str(c.DiscardAll).Str(" drops them").String()
}

// answers is ways as a fix.
func (c SessionCommands) answers() string {
	var answers textbuf.Buffer
	return answers.Str(c.CommitForce).Str(", or ").Str(c.DiscardAll).String()
}

// dropOne answers the command that drops the change at path, or every change
// where no command drops one.
func (c SessionCommands) dropOne(path string) string {
	if c.DiscardPath == "" {
		return c.DiscardAll
	}
	var line textbuf.Buffer
	return line.Str(c.DiscardPath).Byte(' ').Str(path).String()
}
