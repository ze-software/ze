// Design: docs/architecture/config/yang-config-design.md -- commit, rollback, and discard lifecycle
// Related: editor_session_commands.go -- SessionCommands, the commands a fix names
// Related: editor_commit.go -- commitSession, commitSessionCandidate
// Related: editor_commit_questions.go -- collects the conflicts of a session commit
// Related: model_commands_commit.go -- the commit commands of the terminal

package cli

import (
	"errors"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ConflictsText writes the conflicts that refused a commit, below heading. It
// is the one printer of every surface. Each conflict says why it refuses, lists
// what the other side changed when the editor knows it, and ends with its fix.
// It masks nothing: the editor fills a Conflict with text it already masked.
func ConflictsText(heading string, conflicts []Conflict) string {
	var b textbuf.Buffer
	b.Str(heading)
	for i := range conflicts {
		appendConflict(&b, &conflicts[i])
	}
	return b.String()
}

func appendConflict(b *textbuf.Buffer, c *Conflict) {
	if c.Problem == "" {
		appendConflictValues(b, c)
	} else {
		b.Str("commit refused: ").Str(c.Problem).Byte('\n')
	}
	if c.Changes != "" {
		for line := range strings.SplitSeq(strings.TrimRight(c.Changes, "\n"), "\n") {
			b.Str("    ").Str(line).Byte('\n')
		}
	}
	if c.Fix != "" {
		b.Str("    fix: ").Str(c.Fix).Byte('\n')
	}
}

// appendConflictValues writes the line of a conflict that has no sentence of
// its own: the contested path with the value of each side.
func appendConflictValues(b *textbuf.Buffer, c *Conflict) {
	switch c.Type {
	case ConflictLive:
		b.Str("  LIVE ").Str(c.Path).Str(": you=").Str(c.MyValue).Str(", ").Str(c.OtherUser).Byte('=').Str(c.OtherValue).Byte('\n')
	case ConflictStale:
		b.Str("  STALE ").Str(c.Path).Str(": you=").Str(c.MyValue).Str(", committed=").Str(c.OtherValue)
		if c.PreviousValue != "" {
			b.Str(" (was ").Str(c.PreviousValue).Byte(')')
		}
		b.Byte('\n')
	default:
		panic("BUG: invalid commit conflict type")
	}
}

// RefusedConflicts answers the conflicts that err refuses a commit over. It
// answers none when err is another error, which the caller MUST then report.
func RefusedConflicts(err error) []Conflict {
	conflict, found := errors.AsType[*contract.ConflictError](err)
	// refuse-by-default: guards conflictErrorRefusal -- no conflict in err leaves err itself as the refusal
	if !found {
		return nil
	}
	return conflict.Conflicts
}

// commitConflictsText is ConflictsText under the heading of the terminal. Every
// way out is in the fix of its conflict: setting a contested value again ends
// no conflict, so nothing here says so.
func commitConflictsText(conflicts []Conflict) string {
	return ConflictsText("Commit blocked by conflicts:\n", conflicts)
}

// conflictRefusal is the terminal's answer to a commit that conflicts refused.
func conflictRefusal(conflicts []Conflict) commandResult {
	return commandResult{
		output:        commitConflictsText(conflicts),
		statusMessage: textbuf.StrIntStr("commit blocked: ", int64(len(conflicts)), " conflict(s)"),
	}
}

// conflictErrorRefusal is conflictRefusal for an error that carries conflicts,
// and err itself for any other.
func conflictErrorRefusal(err error) (commandResult, error) {
	conflicts := RefusedConflicts(err)
	if len(conflicts) == 0 {
		return commandResult{}, err
	}
	return conflictRefusal(conflicts), nil
}

// refusedStale is the result of a session commit that STALE conflicts refuse.
// The changes of unfitting no longer fit the committed configuration, so force
// does not pass them. While there is one, no fix names force, because a forced
// commit applies every change or none.
func (e *Editor) refusedStale(unfitting, contested []Conflict) *CommitResult {
	commands := e.sessionCommands()
	conflicts := slices.Concat(unfitting, contested)
	for i := range conflicts {
		if i < len(unfitting) {
			conflicts[i].Unforceable = true
		}
		conflicts[i].Fix = commands.conflictFix(&conflicts[i], conflicts[i].Path, len(unfitting) == 0)
	}
	return &CommitResult{Conflicts: conflicts}
}

// discardPathOf answers the path that `discard` takes to drop change alone, or
// with as little beside it as a path can name. A member that was set or deleted
// has no path of its own, so its whole leaf-list goes.
func discardPathOf(change config.PendingChange) string {
	if isEntryMove(change.Kind) {
		return change.NewPath
	}
	toggled := change.Kind == config.PendingChangeDeactivate || change.Kind == config.PendingChangeActivate
	if toggled && change.Member != "" {
		var path textbuf.Buffer
		return path.Str(change.Path).Byte(' ').Str(config.QuoteIfNeeded(change.Member)).String()
	}
	return change.Path
}

// conflictFix answers what ends conflict, in the commands of the session. path
// is the change of this session to drop. force says that a forced commit passes
// everything that refused this one; an Unforceable conflict never names it. A
// fix that conflict has already stays, where the session can discard a path.
func (c SessionCommands) conflictFix(conflict *Conflict, path string, force bool) string {
	if conflict.Fix != "" && c.DiscardPath != "" {
		return conflict.Fix
	}
	var fix textbuf.Buffer
	forced := force && !conflict.Unforceable
	if forced {
		fix.Str(c.CommitForce).Str(" applies your change")
		if conflict.Type == ConflictLive {
			fix.Str(" and discards theirs")
		}
		fix.Str(", or ")
	}
	fix.Str(c.dropOne(path))
	if c.DiscardPath == "" {
		return fix.Str(" drops every change of the session").String()
	}
	return fix.Str(" drops your changes there").String()
}

// unreadableFix answers what ends the question about the change file of user,
// which does not parse. A forced commit leaves that file as it is.
func (c SessionCommands) unreadableFix(user string, force bool) string {
	var fix textbuf.Buffer
	if force {
		fix.Str(c.CommitForce).Str(" applies your changes and discards none of theirs, or ")
	}
	return fix.Str(user).Str(" runs discard all, which drops what cannot be read").String()
}

// ConflictAnswers names the commands that answer a commit refused over
// conflicts, as a fix. Force is one of them only when it passes every conflict.
func (c SessionCommands) ConflictAnswers(conflicts []Conflict) string {
	if slices.ContainsFunc(conflicts, func(conflict Conflict) bool { return conflict.Unforceable }) {
		return c.DiscardAll
	}
	return c.answers()
}
