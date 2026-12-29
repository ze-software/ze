// Design: docs/architecture/config/change-file-structural-ops.md -- what a change was typed against.
// Related: editor_draft.go -- the recorders of a setting, a creation and a copy ask here.
// Related: editor_leaflist.go -- the recorders of a leaf-list member ask here.
// Related: editor_commands.go -- the recorders of a deletion ask here.
// Related: editor_implicit_create.go -- the recorder of a creation nobody typed asks here.
// Related: editor_commit_stale.go -- the commit compares the marks with the configuration.

package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
)

// openedConfig is the committed text the view was built from
// (Editor.originalContent), read. content is the identity the other two belong
// to, so a stored value for another text is never used. The zero value holds
// none.
type openedConfig struct {
	content string
	digest  config.TextDigest
	tree    *config.Tree
}

// openedText answers the committed text the view was built from. A load asks
// for it at each of its steps, so it is read once for each text. The caller
// MUST NOT change the tree.
func (e *Editor) openedText() (openedConfig, error) {
	if e.opened.tree != nil && e.opened.content == e.originalContent {
		return e.opened, nil
	}
	tree, _, err := parseEditingConfig(e.originalContent, e.schema)
	if err != nil {
		return openedConfig{}, fmt.Errorf("read the configuration this session opened: %w", err)
	}
	e.opened = openedConfig{
		content: e.originalContent,
		digest:  config.DigestText([]byte(e.originalContent)),
		tree:    tree,
	}
	return e.opened, nil
}

// openedValue answers the previous value of a change to the leaf at path: what
// the committed text behind the view holds there, empty when it holds nothing.
// A value that somebody committed since is not in that text, so the commit
// (entryStaleConflicts) asks about it. ops are the session's operations, and the
// value is read at the path its renames started from, as the commit reads it.
func (e *Editor) openedValue(ops []config.StructuralOp, path []string) (string, error) {
	opened, err := e.openedText()
	if err != nil {
		return "", err
	}
	original, err := committedPathOf(e.schema, ops, path)
	if err != nil {
		return "", err
	}
	return getValueAtPath(opened.tree, e.schema, original), nil
}

// deletionBase answers the base of the deletion of an entry, a container or a
// list: the committed text the operator looked at, wherever the node came from.
func (e *Editor) deletionBase() (config.ChangeBase, error) {
	opened, err := e.openedText()
	if err != nil {
		return config.ChangeBase{}, err
	}
	return config.BaseOnText(opened.digest), nil
}

// settingBase answers the base of a line that sets or deletes the leaf key
// under path, or one member of it, when the line has no previous value. A line
// typed over one this session already has there keeps what that one had.
// shown, unsaved and ops are those of changeBase.
func (e *Editor) settingBase(path []string, key, member string, shown int, unsaved *config.MetaTree, ops []config.StructuralOp) (config.ChangeBase, error) {
	for _, meta := range []*config.MetaTree{e.meta, unsaved} {
		if meta == nil {
			continue
		}
		parent := walkMetaReadOnly(meta, e.schema, path)
		if parent == nil {
			continue
		}
		lines := parent.GetAllEntries(key)
		for i := range lines {
			if lines[i].SessionKey() != e.session.ID {
				continue
			}
			if lines[i].Member == member && lines[i].Previous == "" {
				return lines[i].Base, nil
			}
		}
	}
	return e.changeBase(append(slices.Clone(path), key), shown, unsaved, ops)
}

// changeBase answers what a change at path was typed against. It judges the
// list entries around path, path itself not included, from the innermost out:
//
//   - The committed text behind the view holds the entry, at the name it had
//     before this session's renames: the digest of that text.
//   - The view shows the entry, that text lacks it, and nothing this session
//     recorded makes it, but some change is in it: the list of the entry. Only
//     another session's pending change made it, or nothing makes it any more.
//   - The same, and no change of anybody is left in the entry: it is what this
//     session left behind when it deleted what it had set there. It is its own.
//   - Otherwise this session makes the entry, with this change or an earlier
//     one, and the entry around it is judged.
//
// With no entry left nothing is recorded. The answer stands in the line only
// where the line has no previous value.
//
// shown is shownEntries of the same path, or of one below it. The caller MUST
// take it before its edit touches the view: the probe of a path creates it there
// during a load. unsaved and ops are the session's change file as it was before
// this change.
func (e *Editor) changeBase(path []string, shown int, unsaved *config.MetaTree, ops []config.StructuralOp) (config.ChangeBase, error) {
	canonical, err := config.CanonicalEditPath(e.schema, path)
	if err != nil {
		return config.ChangeBase{}, fmt.Errorf("entries around a change: %w", err)
	}
	ends := entryEnds(e.schema, canonical)
	if len(ends) == 0 {
		return config.ChangeBase{}, nil
	}
	opened, err := e.openedText()
	if err != nil {
		return config.ChangeBase{}, err
	}
	for i, end := range slices.Backward(ends) {
		// The entries around a committed one are committed too.
		base, err := e.entryBase(&opened, canonical[:end], i < shown, unsaved, ops)
		if err != nil {
			return config.ChangeBase{}, err
		}
		if !base.IsZero() {
			return base, nil
		}
	}
	return config.ChangeBase{}, nil
}

// entryBase answers what the one entry at the canonical address entry says about
// a change typed in it or on it, by the rules of changeBase, and nothing when
// this session makes the entry. shown says that the view showed the entry, and
// can hold changes of other sessions.
func (e *Editor) entryBase(opened *openedConfig, entry []string, shown bool, unsaved *config.MetaTree, ops []config.StructuralOp) (config.ChangeBase, error) {
	// The commit replays this session's renames only, so a name that another
	// session of the account gave is not one of this session's.
	var renames []config.StructuralOp
	for i := range ops {
		if ops[i].Type == config.StructuralOpRename && ops[i].SessionKey() == e.session.ID {
			renames = append(renames, ops[i])
		}
	}
	committed, err := committedPathOf(e.schema, renames, entry)
	if err != nil {
		return config.ChangeBase{}, err
	}
	if walkPath(opened.tree, e.schema, committed) != nil {
		return config.BaseOnText(opened.digest), nil
	}
	if !shown {
		return config.ChangeBase{}, nil // The view had no such entry: this change makes it.
	}
	mine := changeMaker{session: e.session.ID, metas: []*config.MetaTree{e.meta, unsaved}, ops: ops}
	own, err := e.sessionMakes(entry, opened.tree, &mine)
	if err != nil {
		return config.ChangeBase{}, err
	}
	if own {
		return config.ChangeBase{}, nil
	}
	touched, err := e.touchedInView(entry, committed, unsaved, ops)
	if err != nil {
		return config.ChangeBase{}, err
	}
	if !touched {
		return config.ChangeBase{}, nil
	}
	return config.BaseOnPending(e.schema, entry)
}

// touchedInView reports whether a pending change of any session that is behind the
// view, or in the change file of this one, sets or creates something in entry, or
// renames it. before is its name without the renames of this session, which is the
// one that others use. A deletion leaves nothing, a move only orders the list, and nobody asked for an implied
// creation.
func (e *Editor) touchedInView(entry, before []string, unsaved *config.MetaTree, ops []config.StructuralOp) (bool, error) {
	entries := allSessionEntries(e.schema, e.meta)
	if unsaved != nil {
		entries = append(entries, allSessionEntries(e.schema, unsaved)...)
	}
	asked := slices.DeleteFunc(slices.Concat(ops, e.shownHeld), func(op config.StructuralOp) bool { return op.Implied })
	names := []string{config.FormatEditPath(entry), config.FormatEditPath(before)}
	for _, change := range e.changesFrom(entries, asked) {
		if change.Kind == config.PendingChangeDelete {
			continue
		}
		if change.Kind == config.PendingChangeInsert {
			continue // A move puts nothing in the entry.
		}
		for _, path := range change.ConflictPaths() {
			for _, name := range names {
				touches, err := e.changeTouches(&change, path, name)
				if err != nil {
					return false, err
				}
				if touches {
					return true, nil
				}
			}
		}
	}
	return false, nil
}

// changeTouches reports whether change, at path, is in the entry name. A rename
// or a copy of something around it brings the entry along.
func (e *Editor) changeTouches(change *config.PendingChange, path, name string) (bool, error) {
	if isEntryMove(change.Kind) {
		return pathOverlaps(e.schema, path, name)
	}
	return config.EditPathHasPrefix(e.schema, path, name)
}

// shownEntries answers how many of the list entries around path the view holds,
// counted from the outermost. An isolated view shows no other session's
// changes, so an entry it holds is committed or the session's own, and the
// answer is none. For a setting path MUST end with its leaf: the entry that
// path itself names is not counted.
func (e *Editor) shownEntries(path []string) int {
	if e.viewScope.isolatesSession() {
		return 0
	}
	shown := 0
	for _, end := range entryEnds(e.schema, path) {
		if walkPath(e.tree, e.schema, path[:end]) == nil {
			break
		}
		shown++
	}
	return shown
}

// entryEnds answers, outermost first, where the address of each list entry
// around path ends in path. The entry that path itself names is not around it.
// The walk ends at a leaf, and at an element the schema does not know, which the
// caller refuses. An entry with no key has no address.
func entryEnds(schema *config.Schema, path []string) []int {
	var (
		current schemaGetter = schema
		ends    []int
	)
	for i := 0; i < len(path); {
		node := current.Get(path[i])
		i++
		keys := 0 // The tokens of path that name the entry, 0 outside a list.
		switch n := node.(type) {
		case *config.ContainerNode:
			current = n
		case *config.FlexNode:
			current = n
		case *config.ListNode:
			keys = config.ListAddressLen(n, path[i:])
			current = n
		case *config.InlineListNode:
			if i < len(path) && n.Get(path[i]) == nil {
				keys = 1
			}
			current = n
		case nil, *config.LeafNode, *config.FreeformNode, *config.MultiLeafNode,
			*config.BracketLeafListNode, *config.ValueOrArrayNode:
			return ends
		}
		i += keys
		if keys > 0 && i < len(path) {
			ends = append(ends, i)
		}
	}
	return ends
}

// changeMaker is one session with everything it has pending: the metadata that
// holds its settings, saved and not saved, and its operations. ops can hold those
// of other sessions as well.
type changeMaker struct {
	session string
	metas   []*config.MetaTree
	ops     []config.StructuralOp
}

// sessionMakes reports whether something the session of by recorded makes entry,
// a canonical address opened does not hold:
//
//   - a creation or a copy of the entry;
//   - a setting, a member or a creation in it, unless the line itself says that
//     the entry was there already. A setting stands at the entry's present name;
//   - a rename that gave this name to an entry made here or held by opened.
//
// A creation the operator never asked for (Implied) makes nothing. ops are read
// backward from the last, so a deletion ends what was made before it. They bound
// the loop.
func (e *Editor) sessionMakes(entry []string, opened *config.Tree, by *changeMaker) (bool, error) {
	for _, meta := range by.metas {
		if meta == nil {
			continue
		}
		made, err := e.settingMakes(walkMetaReadOnly(meta, e.schema, entry), entry, by.session)
		if err != nil {
			return false, err
		}
		if made {
			return true, nil
		}
	}
	moved := false
	for i := range slices.Backward(by.ops) {
		op := &by.ops[i]
		if op.SessionKey() != by.session {
			continue
		}
		switch op.Type {
		case config.StructuralOpCreateEntry, config.StructuralOpInsertMember:
			made, err := e.operationMakes(op, entry)
			if err != nil {
				return false, err
			}
			if made {
				return true, nil
			}
		case config.StructuralOpDeleteEntry, config.StructuralOpDeleteContainer, config.StructuralOpDeleteList:
			deleted, err := e.recordedAddress(op, op.OldKey)
			if err != nil {
				continue // It names no node, so it removed nothing.
			}
			gone, err := e.addressCovers(deleted, entry)
			if err != nil {
				return false, err
			}
			if gone {
				return false, nil
			}
		case config.StructuralOpRename, config.StructuralOpCopyEntry:
			source, err := e.recordedAddress(op, op.OldKey)
			if err != nil {
				return false, err
			}
			destination, err := e.recordedAddress(op, op.NewKey)
			if err != nil {
				return false, err
			}
			arrived, err := e.addressCovers(destination, entry)
			if err != nil {
				return false, err
			}
			if arrived {
				if op.Type == config.StructuralOpCopyEntry {
					if len(entry) == len(destination) {
						return true, nil
					}
				}
				moved = true // The entry is what the source held then.
				entry, err = config.RebaseEditTokens(e.schema, entry, destination, source)
				if err != nil {
					return false, err
				}
				continue
			}
			if op.Type == config.StructuralOpCopyEntry {
				continue
			}
			left, err := e.addressCovers(source, entry)
			if err != nil {
				return false, err
			}
			if left {
				return false, nil // What was made there has moved away.
			}
		case "", config.StructuralOpDeactivateMember, config.StructuralOpActivateMember,
			config.StructuralOpDeactivateLeaf, config.StructuralOpActivateLeaf,
			config.StructuralOpDeactivatePath, config.StructuralOpActivatePath,
			config.StructuralOpInsertEntry:
			// A toggle and a move make no entry.
		}
	}
	if !moved {
		return false, nil
	}
	return walkPath(opened, e.schema, entry) != nil, nil
}

// operationMakes reports whether op, a creation or an inserted member, makes
// entry.
func (e *Editor) operationMakes(op *config.StructuralOp, entry []string) (bool, error) {
	if op.Implied {
		return false, nil
	}
	address, err := e.recordedAddress(op, "")
	if err != nil {
		return false, nil //nolint:nilerr // A record that names no node makes none; replay judges it.
	}
	inside, err := e.addressCovers(entry, address)
	if err != nil {
		return false, err
	}
	if !inside {
		return false, nil
	}
	if len(address) == len(entry) {
		return true, nil
	}
	there, err := e.saysEntryWasThere(op.Base, entry)
	return !there, err
}

// settingMakes reports whether a line of session in meta, the metadata at
// or below entry, sets something there and does not say that the entry was
// there already. A previous value says so, and a deletion makes nothing. The
// schema's depth bounds the recursion.
func (e *Editor) settingMakes(meta *config.MetaTree, entry []string, session string) (bool, error) {
	if meta == nil {
		return false, nil
	}
	for _, lines := range meta.AllEntries() {
		for i := range lines {
			if lines[i].SessionKey() != session {
				continue
			}
			if lines[i].Value == "" {
				continue
			}
			if lines[i].Previous != "" {
				continue
			}
			there, err := e.saysEntryWasThere(lines[i].Base, entry)
			if err != nil {
				return false, err
			}
			if !there {
				return true, nil
			}
		}
	}
	for _, children := range []map[string]*config.MetaTree{meta.Containers(), meta.Lists()} {
		for _, child := range children {
			made, err := e.settingMakes(child, entry, session)
			if err != nil {
				return false, err
			}
			if made {
				return true, nil
			}
		}
	}
	return false, nil
}

// saysEntryWasThere reports whether base, of a line typed in entry, says that
// entry existed when the line was typed.
//
// ^pending: names the innermost entry that did, so it speaks for that one and
// the entries around it. A digest says that an entry around the line was
// committed, and then the outermost one was. An entry further in is answered by
// the text the digest names. That text can be another than the view's by now and
// is not read here, so the line then counts as what made the entry.
func (e *Editor) saysEntryWasThere(base config.ChangeBase, entry []string) (bool, error) {
	if _, onText := base.Text(); onText {
		return len(entryEnds(e.schema, entry)) == 0, nil
	}
	list, pending := base.PendingList()
	if !pending {
		return false, nil
	}
	own, err := config.BaseOnPending(e.schema, entry)
	if err != nil {
		return false, err
	}
	name, _ := own.PendingList()
	return name == list || strings.HasPrefix(list, name+"/"), nil
}

// recordedAddress answers the canonical address op acts on. key is the entry
// key of a rename, a copy or the deletion of an entry, and unused for the rest.
func (e *Editor) recordedAddress(op *config.StructuralOp, key string) ([]string, error) {
	if movesEntry(*op) {
		return structuralEntryTokens(e.schema, *op, key)
	}
	if op.Type == config.StructuralOpDeleteEntry {
		return structuralEntryTokens(e.schema, *op, key)
	}
	return config.CanonicalEditPath(e.schema, append(slices.Clone(op.ParentPath), op.ListName))
}

// addressCovers reports whether path lies at or below ancestor. Both are
// canonical. A shorter key that starts a longer one names another entry, which
// only the resolved addresses tell.
func (e *Editor) addressCovers(ancestor, path []string) (bool, error) {
	if len(path) < len(ancestor) {
		return false, nil
	}
	if !slices.Equal(path[:len(ancestor)], ancestor) {
		return false, nil
	}
	if len(path) == len(ancestor) {
		return true, nil
	}
	below, err := config.ResolveEditPath(e.schema, config.FormatEditPath(path))
	if err != nil {
		return false, err
	}
	above, err := config.ResolveEditPath(e.schema, config.FormatEditPath(ancestor))
	if err != nil {
		return false, err
	}
	return below.HasPrefix(above), nil
}
