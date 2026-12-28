// Design: docs/architecture/config/change-file-structural-ops.md -- a recorded line takes exactly the change it holds
// Overview: editor_overridden.go -- who takes the changes, and when

package cli

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/config"
)

// errChangeWithoutLine says that one change could not be printed or read alone.
var errChangeWithoutLine = errors.New("a pending change has no line of its own")

// changeKey says which change it is. Two changes with one key are the same: the
// text of a line cannot say it, because a secret is encoded anew at each print.
type changeKey struct {
	account   string // The user, and where the user connected from.
	start     string // Of the session.
	operation string // The line of an operation without its start. Empty for a setting.

	path, member, value, previous string
}

// timeless is the key without the start of the session. A resume that stopped
// between its two files leaves one change under two starts.
func (k changeKey) timeless() changeKey {
	k.start = ""
	return k
}

// fileChange is one change of a change file or of the saved draft: entry for a
// setting, and op for an operation. The other one is nil.
type fileChange struct {
	key   changeKey
	entry *config.SessionEntry
	op    *config.StructuralOp
	like  *config.Tree // Where the change was read. It can be nil.
}

// owner answers the session that made the change.
func (c *fileChange) owner() string {
	if c.op != nil {
		return c.op.SessionKey()
	}
	return c.entry.Entry.SessionKey()
}

// pendingOf answers changes in the form of the review. The creation that the
// editor added for a rename or a copy is there only when nothing else is.
func (e *Editor) pendingOf(changes []fileChange) []config.PendingChange {
	var pending, added []config.PendingChange
	for i := range changes {
		if changes[i].op == nil {
			pending = append(pending, config.PendingChangeFromSessionEntry(*changes[i].entry))
			continue
		}
		change := changes[i].op.PendingChange(e.schema)
		if changes[i].op.Implied {
			added = append(added, change)
			continue
		}
		pending = append(pending, change)
	}
	if len(pending) == 0 {
		return added
	}
	return pending
}

func changeAccount(user, source string) string { return user + "@" + source }

func settingKey(entry *config.SessionEntry) changeKey {
	change := &entry.Entry
	return changeKey{
		account: changeAccount(change.User, change.Source), start: change.Time.UTC().Format(time.RFC3339),
		path: entry.Path.String(), member: change.Member, value: change.Value, previous: change.Previous,
	}
}

func (e *Editor) operationKey(op *config.StructuralOp) changeKey {
	timeless := *op
	timeless.Time = time.Time{}
	return changeKey{
		account: changeAccount(op.User, op.Source), start: op.Time.UTC().Format(time.RFC3339),
		operation: e.operationLine(&timeless),
	}
}

func (e *Editor) operationLine(op *config.StructuralOp) string {
	text := config.SerializeChangeFile(config.NewTree(), config.NewMetaTree(), []config.StructuralOp{*op}, e.schema)
	return strings.TrimSuffix(text, "\n")
}

// changesOf answers the changes of user in one file. tree is what the file holds
// beside them, and can be nil.
func (e *Editor) changesOf(tree *config.Tree, meta *config.MetaTree, ops []config.StructuralOp, user string) []fileChange {
	var changes []fileChange
	for _, session := range meta.AllSessions() {
		if sessionUser(session) != user {
			continue
		}
		entries := meta.SessionEntries(e.schema, session)
		for i := range entries {
			changes = append(changes, fileChange{key: settingKey(&entries[i]), entry: &entries[i], like: tree})
		}
	}
	for i := range ops {
		if ops[i].User != user {
			continue
		}
		op := ops[i]
		changes = append(changes, fileChange{key: e.operationKey(&op), op: &op, like: tree})
	}
	return changes
}

// changeLine prints one change as the change file does. The printer can add
// lines around it that have no owner, for a member of a list for example, so the
// line of the change is the one that names its user.
func (e *Editor) changeLine(change *fileChange) (string, error) {
	if change.op != nil {
		return e.operationLine(change.op), nil
	}
	path := change.entry.Path
	if len(path) == 0 {
		return "", errSessionEntryHasNoPath
	}
	last := len(path) - 1
	tree, meta := config.NewTree(), config.NewMetaTree()
	// A delete is printed only below an entry that is there.
	if _, err := walkOrCreateTreeLike(tree, change.like, e.schema, path[:last]); err != nil {
		return "", err
	}
	if err := e.applySessionEntryToTree(tree, path[:last], path[last], change.entry.Entry); err != nil {
		return "", err
	}
	walkOrCreateMeta(meta, e.schema, path[:last]).SetEntry(path[last], change.entry.Entry)
	owner := "#" + change.entry.Entry.User + " "
	for line := range strings.Lines(config.SerializeChangeFile(tree, meta, nil, e.schema)) {
		if strings.HasPrefix(line, owner) {
			return strings.TrimSuffix(line, "\n"), nil
		}
	}
	return "", errChangeWithoutLine
}

// recordedChange reads the change that a line holds.
func (e *Editor) recordedChange(line config.OverriddenChange) (fileChange, error) {
	_, meta, ops, err := config.ParseCandidateChangeFile(line.Line(), e.schema)
	if err != nil {
		return fileChange{}, newUnreadText([]byte(line.Line()), err)
	}
	changes := e.changesOf(nil, meta, ops, sessionUser(line.Owner()))
	if len(changes) != 1 {
		return fileChange{}, errChangeWithoutLine
	}
	return changes[0], nil
}

// recordedKeys answers which of the changes in there the lines hold. A change
// with the exact session goes first. The same change under another start counts
// only when there is none, after a resume that stopped halfway.
func (e *Editor) recordedKeys(lines []config.OverriddenChange, there []fileChange) []changeKey {
	var keys []changeKey
	for i := range lines {
		want, err := e.recordedChange(lines[i])
		if err != nil {
			// The repeat of an entry has a name that is read only beside the entry
			// it repeats, so its line is compared as text.
			at := slices.IndexFunc(there, func(change fileChange) bool {
				text, err := e.changeLine(&change)
				return err == nil && text == lines[i].Line()
			})
			if at >= 0 {
				keys = append(keys, there[at].key)
			}
			continue
		}
		key := want.key
		if !slices.ContainsFunc(there, func(change fileChange) bool { return change.key == key }) {
			at := slices.IndexFunc(there, func(change fileChange) bool { return change.key.timeless() == key.timeless() })
			if at >= 0 {
				key = there[at].key
			}
		}
		keys = append(keys, key)
	}
	return keys
}

// dropChanges removes the changes that keys name from meta, and answers ops
// without them. Each key takes one operation, because equal operations are
// separate ones. The caller MUST rebuild the settings that went.
func (e *Editor) dropChanges(keys []changeKey, tree *config.Tree, meta *config.MetaTree, ops []config.StructuralOp) (kept []config.StructuralOp, dropped []fileChange) {
	if len(keys) == 0 {
		return ops, nil
	}
	left := make(map[changeKey]int, len(keys))
	for _, key := range keys {
		left[key]++
	}
	for _, session := range meta.AllSessions() {
		entries := meta.SessionEntries(e.schema, session)
		for i := range entries {
			key := settingKey(&entries[i])
			if left[key] == 0 {
				continue
			}
			e.dropSetting(meta, &entries[i])
			dropped = append(dropped, fileChange{key: key, entry: &entries[i], like: tree})
		}
	}
	for i := range ops {
		op := ops[i]
		key := e.operationKey(&op)
		if left[key] == 0 {
			kept = append(kept, op)
			continue
		}
		left[key]--
		dropped = append(dropped, fileChange{key: key, op: &op, like: tree})
	}
	return kept, dropped
}

// rebuildDropped computes the leaves of a change file again that dropped, what
// dropChanges took out of it, had a change of.
func (e *Editor) rebuildDropped(tree *config.Tree, meta *config.MetaTree, dropped []fileChange) error {
	for i := range dropped {
		if dropped[i].entry == nil {
			continue
		}
		if err := e.rebuildLeaf(tree, meta, dropped[i].entry.Path); err != nil {
			return err
		}
	}
	return nil
}

// sameSetting reports whether two changes are of one setting, whatever they set.
func sameSetting(one, other *fileChange) bool {
	if one.entry == nil {
		return false
	}
	if other.entry == nil {
		return false
	}
	return one.key.path == other.key.path && one.key.member == other.key.member
}

// missingChanges answers the changes of before that after does not have. Equal
// ones are counted.
func missingChanges(before, after []fileChange) []fileChange {
	left := make(map[changeKey]int, len(after))
	for i := range after {
		left[after[i].key]++
	}
	var missing []fileChange
	for i := range before {
		if left[before[i].key] != 0 {
			left[before[i].key]--
			continue
		}
		missing = append(missing, before[i])
	}
	return missing
}

// changePaths answers the paths of changes as their owner typed them, each once.
// The creation that the editor added for a rename or a copy is named only when
// there is nothing else to name. A path holds no value, so no secret either.
func (e *Editor) changePaths(changes []fileChange) []string {
	var paths, added []string
	for i := range changes {
		if changes[i].op == nil {
			paths = append(paths, changes[i].key.path)
			continue
		}
		change := changes[i].op.PendingChange(e.schema)
		path := change.Path
		if change.OldPath != "" {
			path = change.OldPath
		}
		if changes[i].op.Implied {
			added = append(added, path)
			continue
		}
		paths = append(paths, path)
	}
	if len(paths) == 0 {
		paths = added
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}
