// Design: docs/architecture/config/change-file-structural-ops.md -- what stays when a resume joins two sessions
// Overview: editor_resume.go -- the resume and the order of its writes
// Related: editor_draft_rebuild.go -- saveLeaf, the same rule for the saves of one session
// Related: editor_saved_delete.go -- deletesNode

package cli

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
)

// resumedChange is one change of one session to one leaf.
type resumedChange struct {
	session string
	saved   bool
	// replaced says that a later session set the leaf too, so this change goes.
	// A saved one stays under a later one that is not saved yet, as it does when
	// one session types both.
	replaced bool
	entry    config.MetaEntry
}

// resumedLeaf is one leaf with every change that the sessions of a resume hold
// for it: the session that started first comes first, and what a session saved
// comes before what it did not save.
type resumedLeaf struct {
	path config.EditTokens
	// whole says that a value of the whole leaf also replaces its members.
	whole   bool
	changes []resumedChange
}

// replaces reports whether the change at later gives what the one at earlier
// set. later MUST come after earlier.
func (l *resumedLeaf) replaces(later, earlier int) bool {
	after, before := &l.changes[later], &l.changes[earlier]
	if after.entry.Member == before.entry.Member {
		return true
	}
	if after.entry.Member != "" {
		return false
	}
	if l.whole {
		return true
	}
	if before.saved {
		return false // It stands before the list in the draft, so it takes nothing from it.
	}
	// The next save would put it after the list. A member that the list does not
	// name can still be there, deactivated.
	return wholeReplaces(&after.entry, &before.entry) ||
		slices.Contains(config.SplitLeafListMembers(after.entry.Value), before.entry.Member)
}

// successor answers the last change that replaces the one at index, and whether
// its own session made one of those that do. It is -1 when the change stands.
func (l *resumedLeaf) successor(index int) (last int, own bool) {
	last = -1
	for later := index + 1; later < len(l.changes); later++ {
		if !l.replaces(later, index) {
			continue
		}
		last = later
		if l.changes[later].session == l.changes[index].session {
			own = true
		}
	}
	return last, own
}

// settle marks the changes that go.
func (l *resumedLeaf) settle() {
	for earlier := range l.changes {
		for later := earlier + 1; later < len(l.changes); later++ {
			if l.changes[later].session == l.changes[earlier].session {
				continue
			}
			if !l.replaces(later, earlier) {
				continue
			}
			if l.changes[later].saved || !l.changes[earlier].saved {
				l.changes[earlier].replaced = true
			}
		}
	}
}

// joinsSessions reports whether more than one session changed the leaf.
func (l *resumedLeaf) joinsSessions() bool {
	return l.changes[0].session != l.changes[len(l.changes)-1].session
}

// resumedLeaves answers what sessions, oldest first, hold in the draft (saved)
// and in the change file (unsaved), sorted by path and settled.
func (e *Editor) resumedLeaves(sessions []string, saved, unsaved *config.MetaTree) []resumedLeaf {
	var leaves []resumedLeaf
	seen := map[string]bool{}
	for _, meta := range []*config.MetaTree{saved, unsaved} {
		for _, session := range sessions {
			for _, entry := range meta.SessionEntries(e.schema, session) {
				last := len(entry.Path) - 1
				if last < 0 {
					continue
				}
				if seen[entry.Path.String()] {
					continue
				}
				seen[entry.Path.String()] = true
				leaves = append(leaves, resumedLeaf{
					path: entry.Path, whole: e.isValueOrArrayLeaf(entry.Path[:last], entry.Path[last]),
				})
			}
		}
	}
	slices.SortFunc(leaves, func(x, y resumedLeaf) int { return strings.Compare(x.path.String(), y.path.String()) })
	for i := range leaves {
		leaf := &leaves[i]
		ofSaved, ofUnsaved := e.leafEntries(saved, leaf.path), e.leafEntries(unsaved, leaf.path)
		for _, session := range sessions {
			leaf.take(session, ofSaved, true)
			leaf.take(session, ofUnsaved, false)
		}
		leaf.settle()
		e.foldSavedMembers(leaf)
	}
	return leaves
}

// foldSavedMembers puts the members that a later session saved into a whole
// list that an earlier one has not saved. The next save writes that list after
// them, so without this it would take back what the later session did.
func (e *Editor) foldSavedMembers(leaf *resumedLeaf) {
	last := len(leaf.path) - 1
	parent, name := leaf.path[:last], leaf.path[last]
	for i := range leaf.changes {
		list := &leaf.changes[i]
		if list.replaced {
			continue
		}
		if list.saved {
			continue
		}
		if list.entry.Member != "" {
			continue
		}
		var later []config.MetaEntry
		for j := i + 1; j < len(leaf.changes); j++ {
			change := &leaf.changes[j]
			if !change.saved {
				continue
			}
			if change.session == list.session {
				continue
			}
			if change.entry.Member != "" {
				later = append(later, change.entry)
			}
		}
		if len(later) == 0 {
			continue
		}
		members := config.NewTree()
		if list.entry.Value != "" {
			e.storeLeaf(members, parent, name, list.entry.Value)
		}
		for j := range later {
			if later[j].Value != "" {
				members.AddMultiValueMember(name, later[j].Member)
				continue
			}
			e.keepMemberList(members, parent, name, later[j].Member)
			members.RemoveMultiValueMember(name, later[j].Member)
		}
		list.entry.Value = "" // With no member left, the list is deleted.
		states := members.GetMultiValuesState(name)
		if states == nil {
			continue
		}
		if schema := e.walkSchema(parent); schema != nil {
			list.entry.Value = config.LeafListAssignment(schema.Get(name), memberValues(states))
		}
	}
}

// take adds the changes of session among entries, in their stored order.
func (l *resumedLeaf) take(session string, entries []config.MetaEntry, saved bool) {
	for i := range entries {
		if entries[i].SessionKey() == session {
			l.changes = append(l.changes, resumedChange{session: session, saved: saved, entry: entries[i]})
		}
	}
}

func (e *Editor) leafEntries(meta *config.MetaTree, path config.EditTokens) []config.MetaEntry {
	last := len(path) - 1
	parent := walkMetaReadOnly(meta, e.schema, path[:last])
	if parent == nil {
		return nil
	}
	return parent.GetAllEntries(path[last])
}

// putLeaf writes into meta what stays of the changes to leaf that are saved, or
// of those that are not. The current session gets those of each session that
// moves names. They take the place of the last one there, so a value that
// somebody else saved since still comes after them.
func (e *Editor) putLeaf(meta *config.MetaTree, leaf *resumedLeaf, saved bool, sessions []string, moves func(string) bool) {
	name := leaf.path[len(leaf.path)-1]
	before := e.leafEntries(meta, leaf.path)
	last := -1
	for i := range before {
		if slices.Contains(sessions, before[i].SessionKey()) {
			last = i
		}
	}
	if last < 0 {
		return
	}
	target := walkOrCreateMeta(meta, e.schema, leaf.path[:len(leaf.path)-1])
	target.RemoveEntry(name)
	owner := e.sessionOwner()
	for i := range before {
		if !slices.Contains(sessions, before[i].SessionKey()) {
			target.SetEntry(name, before[i])
		}
		if i != last {
			continue
		}
		for j := range leaf.changes {
			change := &leaf.changes[j]
			if change.saved != saved {
				continue
			}
			if change.replaced {
				continue
			}
			entry := change.entry
			if moves(change.session) {
				entry.User, entry.Source, entry.Time = owner.User, owner.Source, owner.Time
			}
			target.SetEntry(name, entry)
		}
	}
}

// putUnsaved is putLeaf for every leaf of the change file. Its tree follows
// where two sessions met, because a line with one owner prints the value of the
// tree.
func (e *Editor) putUnsaved(files *resumeFiles, leaves []resumedLeaf, sessions []string, moves func(string) bool) error {
	for i := range leaves {
		leaf := &leaves[i]
		if !slices.ContainsFunc(leaf.changes, func(change resumedChange) bool { return !change.saved }) {
			continue
		}
		e.putLeaf(files.meta, leaf, false, sessions, moves)
		if !leaf.joinsSessions() {
			continue
		}
		if err := e.rebuildLeaf(files.tree, files.meta, leaf.path); err != nil {
			return err
		}
	}
	return nil
}

// replacedSettings answers one text for each setting that a later session set
// or deleted too, with both values, secrets masked. Equal values are left out.
func (e *Editor) replacedSettings(leaves []resumedLeaf) ([]string, error) {
	var replaced []string
	for i := range leaves {
		leaf := &leaves[i]
		for earlier := range leaf.changes {
			later, own := leaf.successor(earlier)
			if later < 0 {
				continue
			}
			if own {
				continue // Its own session had replaced it before the resume.
			}
			text, err := e.replacedSetting(leaf.path, &leaf.changes[earlier].entry, &leaf.changes[later].entry)
			if err != nil {
				return nil, err
			}
			if text != "" {
				replaced = append(replaced, text)
			}
		}
	}
	return replaced, nil
}

func (e *Editor) replacedSetting(path config.EditTokens, before, after *config.MetaEntry) (string, error) {
	if before.Value == after.Value {
		return "", nil
	}
	change := contract.PendingChange{
		Kind: contract.PendingChangeSet, Path: path.String(), Previous: before.Value, Value: after.Value,
	}
	if after.Value == "" {
		change.Kind, change.Member = contract.PendingChangeDelete, before.Member
	}
	text, err := RenderPendingChanges(e.schema, []contract.PendingChange{change})
	if err != nil {
		return "", err
	}
	if after.Value == "" {
		return text + "  the later session deleted it", nil
	}
	if before.Value == "" {
		return text + "  the earlier session had deleted it", nil
	}
	return strings.TrimSuffix(text, "\n"), nil
}

// resumedRemoval is a name that a deletion or a rename of one session takes
// away. The two files name different sessions for it after a resume that
// stopped, and that resume judged the settings of both.
type resumedRemoval struct {
	path           config.EditPath
	drafted, filed string
}

// resumedRemovals answers the names that sessions remove. It MUST run before
// their operations are saved, because it also makes the draft follow the change
// file where an earlier resume stopped (DraftRecord.FollowOwners).
func (e *Editor) resumedRemovals(files *resumeFiles, sessions []string) []resumedRemoval {
	var removals []resumedRemoval
	add := func(op *config.StructuralOp, drafted string) {
		if !deletesNode(*op) && op.Type != config.StructuralOpRename {
			return
		}
		path, err := config.ResolveEditPath(e.schema, op.SourcePath(e.schema))
		if err != nil {
			return // It names no node, so it removes none.
		}
		removals = append(removals, resumedRemoval{path: path, drafted: drafted, filed: op.SessionKey()})
	}
	record := files.saved.record
	drafted := slices.Clone(record.Held)
	record.FollowOwners(files.ops)
	for i := range record.Held {
		if slices.Contains(sessions, record.Held[i].SessionKey()) {
			add(&record.Held[i], drafted[i].SessionKey())
		}
	}
	for _, session := range sessions {
		fresh := record.NewOperations(session, files.ops)
		for i := range fresh {
			add(&fresh[i], session)
		}
	}
	return removals
}

// markJoined puts a `# ze-joined` line in record for each setting at or below a
// name that another of the sessions removes. One session that removes an entry
// and then sets something in it means both.
func (e *Editor) markJoined(record *config.DraftRecord, leaves []resumedLeaf, removals []resumedRemoval) error {
	for i := range leaves {
		leaf := &leaves[i]
		path, err := config.ResolveEditPath(e.schema, leaf.path.String())
		if err != nil {
			return err
		}
		for j := range leaf.changes {
			if later, _ := leaf.successor(j); later >= 0 {
				continue // The change that replaces it is judged in its place.
			}
			session := leaf.changes[j].session
			if !slices.ContainsFunc(removals, func(removal resumedRemoval) bool {
				return session != removal.drafted && session != removal.filed && path.HasPrefix(removal.path)
			}) {
				continue
			}
			if err := e.addJoined(record, leaf.path); err != nil {
				return err
			}
		}
	}
	return nil
}

// addJoined adds the line of one setting for the current session, once.
func (e *Editor) addJoined(record *config.DraftRecord, path config.EditTokens) error {
	for _, setting := range record.Joined {
		if setting.Session() == e.session.ID && slices.Equal(setting.Path(), path) {
			return nil
		}
	}
	setting, err := config.NewJoinedSetting(e.session.ID, path)
	if err != nil {
		return err
	}
	record.Joined = append(record.Joined, setting)
	return nil
}
