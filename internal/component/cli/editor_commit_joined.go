// Design: docs/architecture/config/change-file-structural-ops.md -- a commit asks about two sessions that a resume joined.
// Related: editor_commit_stale.go -- askOwnChanges, which asks here.
// Related: editor_resume_merge.go -- markJoined writes the lines that this reads.
// Related: editor_take_out.go -- a discard ends the lines whose changes it dropped.
// Related: editor_draft.go -- SaveDraft ends the lines that the operator settled.

package cli

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// dropJoined takes the joined settings that drop selects out of the record, and
// reports whether there were any.
func (d savedDraft) dropJoined(drop func(joined *config.JoinedSetting) bool) bool {
	before := len(d.record.Joined)
	d.record.Joined = slices.DeleteFunc(d.record.Joined, func(joined config.JoinedSetting) bool { return drop(&joined) })
	return len(d.record.Joined) != before
}

// takesAway reports whether op, a deletion or a rename, takes away what is at
// path. An operation that the schema cannot address takes nothing.
func (e *Editor) takesAway(op *config.StructuralOp, path []string) bool {
	if !deletesNode(*op) && op.Type != config.StructuralOpRename {
		return false
	}
	source, err := e.recordedAddress(op, op.OldKey)
	// refuse-by-default: guards removerOf -- an operation that names no node removes nothing, and the replay judges it
	if err != nil {
		return false
	}
	covers, err := e.addressCovers(source, path)
	// refuse-by-default: guards removerOf -- a setting with no address fails the commit itself
	if err != nil {
		return false
	}
	return covers
}

// removerOf answers the place in ops of the first operation of session that
// takes away what is at path, and -1 when there is none.
func (e *Editor) removerOf(ops []config.StructuralOp, session string, path []string) int {
	return slices.IndexFunc(ops, func(op config.StructuralOp) bool {
		return op.SessionKey() == session && e.takesAway(&op, path)
	})
}

// dropMeantSettings ends the joined lines of the current session under a name
// that fresh takes away: operations typed since the last save, and a resume saves
// every operation. Who deletes an entry after the resume and sets something in it
// again means both, as in a session that nothing was joined to.
func (e *Editor) dropMeantSettings(saved savedDraft, fresh []config.StructuralOp) {
	saved.dropJoined(func(joined *config.JoinedSetting) bool {
		return joined.Session() == e.session.ID && e.removerOf(fresh, e.session.ID, joined.Path()) >= 0
	})
}

// dropSpentSettings ends each joined line of the account of files whose session
// has the setting no more, or nothing any more that takes its entry away. It
// reports whether there were any. Without it a line would ask again about a
// deletion and a setting that one session types later.
func (e *Editor) dropSpentSettings(files *resumeFiles) bool {
	return files.saved.dropJoined(func(joined *config.JoinedSetting) bool {
		session, path := joined.Session(), joined.Path()
		if ChangePath(e.originalPath, sessionUser(session)) != files.path {
			return false
		}
		if !e.setsLeaf(files.meta, session, path) && !e.setsLeaf(files.saved.meta, session, path) {
			return true
		}
		return e.removerOf(files.ops, session, path) < 0 && e.removerOf(files.saved.record.Held, session, path) < 0
	})
}

// setsLeaf reports whether session sets the leaf at path, or a member of it.
func (e *Editor) setsLeaf(meta *config.MetaTree, session string, path []string) bool {
	last := len(path) - 1
	parent := walkMetaReadOnly(meta, e.schema, path[:last])
	// refuse-by-default: guards dropSpentSettings -- with no record of the parent the session sets nothing in it
	if parent == nil {
		return false
	}
	return slices.ContainsFunc(parent.GetAllEntries(path[last]), func(line config.MetaEntry) bool {
		return line.Value != "" && line.SessionKey() == session
	})
}

// askJoined asks about each deletion and rename that takes away an entry in which
// another session, joined by a resume, set something. The commit publishes the
// entry with those settings alone.
func (c *ownChanges) askJoined() error {
	e := c.editor
	fresh := c.stored.NewOperations(e.session.ID, c.ops)
	settings := make(map[int][]config.PendingChange)
	for _, joined := range c.stored.Joined {
		if joined.Session() != e.session.ID {
			continue
		}
		path := joined.Path()
		if e.removerOf(fresh, e.session.ID, path) >= 0 {
			continue // The operator settled it since the resume.
		}
		remover := e.removerOf(c.ops, e.session.ID, path)
		if remover < 0 {
			continue
		}
		for i := range c.entries {
			if c.entries[i].Entry.Value != "" && slices.Equal(c.entries[i].Path, path) {
				settings[remover] = append(settings[remover], config.PendingChangeFromSessionEntry(c.entries[i]))
			}
		}
	}
	for i := range c.ops {
		if len(settings[i]) == 0 {
			continue
		}
		address, err := e.recordedAddress(&c.ops[i], c.ops[i].OldKey)
		if err != nil {
			return err
		}
		entry := config.EditTokens(address)
		verb := "deletion"
		if c.ops[i].Type == config.StructuralOpRename {
			verb = "rename"
		}
		var problem textbuf.Buffer
		problem.Str("your ").Str(verb).Str(" removes ").Str(entry.String()).
			Str(", and another session you resumed set something in it")
		question, err := c.settingsQuestion(ConflictLive, entry, settings[i], problem.String())
		if err != nil {
			return err
		}
		if len(settings[i]) > 1 {
			// A discard of the entry would take the deletion or the rename as well.
			var paths []string
			for _, setting := range settings[i] {
				paths = append(paths, discardPathOf(setting))
			}
			slices.Sort(paths)
			paths = slices.Compact(paths)
			question.discard, question.also, question.dropped = paths[0], paths[1:], "drop them"
			if len(paths) == 1 {
				question.dropped = "drops them"
			}
		}
		c.asked.own = append(c.asked.own, question)
	}
	return nil
}
