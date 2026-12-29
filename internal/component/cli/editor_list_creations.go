// Design: docs/architecture/config/change-file-structural-ops.md -- the creation records of a list that holds a move
// Related: editor_insert_entry.go -- the move that needs them, and the order source that reads them.
// Related: editor_implicit_create.go -- the record itself, and the rule for one entry.
// Related: editor_load.go -- loadStage keeps what is known of a list between the steps of a load.

package cli

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// listRecords is what one look at a list found out about its entries. A load
// keeps it between its steps (loadStage.lists), so that a step judges only the
// entries made since.
type listRecords struct {
	// produced are the keys that the operations of the session leave in the list.
	produced map[string]bool
	// unclaimed are the shown entries that they do not leave there and that the
	// session changed nothing in: a colleague's. It can still change one.
	unclaimed map[string]bool
	// through is the last entry of the list that was judged, empty before the first
	// look ends, and seen the number of operations there were then.
	through string
	seen    int
}

// creationAt is a creation record and the index in the operations it goes to.
type creationAt struct {
	op config.StructuralOp
	at int
}

// recordListCreations gives each entry of the list that only `set` of this
// session made its creation record. The records stand in the order the view
// shows the entries, also between those that operations made, because that is the
// order the replay makes them in.
//
// It runs the operations once for all entries, and in a load once for all steps.
func (e *Editor) recordListCreations(guard storage.WriteGuard, changeMeta *config.MetaTree, ops []config.StructuralOp, parentPath []string, listName string) ([]config.StructuralOp, error) {
	parent := walkPath(e.tree, e.schema, parentPath)
	if parent == nil {
		return ops, nil // The list went with what was around it, so it has no entry.
	}
	entries := parent.GetListOrdered(listName)
	if len(entries) == 0 {
		return ops, nil
	}
	keys := make([]string, len(entries))
	for i := range entries {
		keys[i] = entries[i].Key
	}
	next := config.StructuralOp{
		User:       e.session.User,
		Source:     e.session.Origin,
		Time:       e.session.StartTime,
		ParentPath: parentPath,
		ListName:   listName,
	}
	list, err := config.CanonicalEditPath(e.schema, append(slices.Clone(parentPath), listName))
	if err != nil {
		return nil, err
	}
	address := config.FormatEditPath(list)

	known, from := e.knownRecords(address, keys)
	if known == nil {
		known, err = e.producedEntries(guard, ops, next)
		if err != nil {
			return nil, err
		}
	}
	missing, err := e.missingRecords(known, from, keys, changeMeta, ops, next)
	if err != nil {
		return nil, err
	}
	if len(missing) != 0 {
		ops, err = e.insertRecords(keys, missing, changeMeta, ops, next)
		if err != nil {
			return nil, err
		}
	}
	if e.loadStage != nil {
		known.through, known.seen = keys[len(keys)-1], len(ops)
		e.loadStage.keepRecords(address, known, ops)
	}
	return ops, nil
}

// knownRecords answers what an earlier step of the load found out about the list
// at address, and the index in keys of the first entry made since, or nil.
func (e *Editor) knownRecords(address string, keys []string) (*listRecords, int) {
	if e.loadStage == nil {
		return nil, 0
	}
	known := e.loadStage.lists[address]
	if known == nil {
		return nil, 0
	}
	for i := range slices.Backward(keys) {
		if keys[i] == known.through {
			return known, i + 1
		}
	}
	return nil, 0
}

// missingRecords answers the address of each entry in keys that needs a creation
// record, by its key. Those before from were judged earlier, so of them it looks
// at the unclaimed ones alone. known takes what it finds out.
func (e *Editor) missingRecords(known *listRecords, from int, keys []string, changeMeta *config.MetaTree, ops []config.StructuralOp, next config.StructuralOp) (map[string]config.EditTokens, error) {
	missing := map[string]config.EditTokens{}
	since := ops[min(known.seen, len(ops)):]
	if len(known.unclaimed) == 0 {
		keys = keys[from:]
		from = 0
	}
	for i, key := range keys {
		if known.produced[key] {
			continue
		}
		if i < from && !known.unclaimed[key] {
			continue
		}
		tokens, err := structuralEntryTokens(e.schema, next, key)
		if err != nil {
			return nil, err
		}
		// A first look ran every operation, so what they do not leave is not there.
		if known.through != "" && e.createdIn(since, tokens) {
			known.produced[key] = true
			continue
		}
		entry, err := config.ResolveEditPath(e.schema, tokens.String())
		if err != nil {
			return nil, err
		}
		claimed, err := e.sessionChangesUnder(entry, tokens, changeMeta, since)
		if err != nil {
			return nil, err
		}
		if !claimed {
			known.unclaimed[key] = true
			continue
		}
		delete(known.unclaimed, key)
		known.produced[key] = true // By the record it gets now.
		missing[key] = tokens
	}
	return missing, nil
}

// createdIn reports whether ops hold a creation by this session of the entry at
// tokens itself. The caller MUST pass no operation that removes or renames.
func (e *Editor) createdIn(ops []config.StructuralOp, tokens config.EditTokens) bool {
	last := len(tokens) - 1
	return slices.ContainsFunc(ops, func(op config.StructuralOp) bool {
		if op.Type != config.StructuralOpCreateEntry {
			return false
		}
		if op.ListName != tokens[last] {
			return false
		}
		return slices.Equal(op.ParentPath, tokens[:last]) && op.SessionKey() == e.session.ID
	})
}

// insertRecords answers ops with the record of each entry in missing. keys are the
// entries of the list in the order of the view.
func (e *Editor) insertRecords(keys []string, missing map[string]config.EditTokens, changeMeta *config.MetaTree, ops []config.StructuralOp, next config.StructuralOp) ([]config.StructuralOp, error) {
	first := slices.IndexFunc(keys, func(key string) bool { return missing[key] != nil })
	records := make([]creationAt, 0, len(missing)) // Those of the last entries first.
	before := len(ops)                             // The record of the entry in hand stands at this index or lower.
	for _, key := range slices.Backward(keys[first:]) {
		next.OldKey = key
		tokens := missing[key]
		if tokens == nil {
			made, err := e.madeAt(ops, next)
			if err != nil {
				return nil, err
			}
			if made >= 0 {
				before = min(before, made)
			}
			continue
		}
		creation, at, err := e.creationRecord(changeMeta, ops, next, tokens)
		if err != nil {
			return nil, err
		}
		before = min(before, at)
		records = append(records, creationAt{op: *creation, at: before})
	}

	merged, done := make([]config.StructuralOp, 0, len(ops)+len(records)), 0
	for i := range slices.Backward(records) {
		record := &records[i]
		merged = append(merged, ops[done:record.at]...)
		merged = append(merged, record.op)
		done = record.at
	}
	return append(merged, ops[done:]...), nil
}

// producedEntries runs this session's entry operations once, on a copy of the
// committed configuration and on one of the text behind the view, and answers the
// entries of the list of next that either run leaves. It is recordedOpsProduce
// for a whole list, with the same rule: an entry that only a creation below it
// brought into being has no record.
func (e *Editor) producedEntries(guard storage.WriteGuard, ops []config.StructuralOp, next config.StructuralOp) (*listRecords, error) {
	committed, err := e.readCommittedTree(guard)
	if err != nil {
		return nil, err
	}
	opened, err := e.openedText()
	if err != nil {
		return nil, err
	}
	known := &listRecords{produced: map[string]bool{}, unclaimed: map[string]bool{}, seen: 0}
	for _, base := range []*config.Tree{committed, opened.tree} {
		if err := e.addProduced(known.produced, base.Clone(), ops, next); err != nil {
			return nil, err
		}
	}
	return known, nil
}

// addProduced is producedEntries for one tree, which it changes.
func (e *Editor) addProduced(produced map[string]bool, working *config.Tree, ops []config.StructuralOp, next config.StructuralOp) error {
	parentOf := func() *config.Tree { return walkPath(working, e.schema, next.ParentPath) }
	count := func() int {
		if parent := parentOf(); parent != nil {
			return len(parent.GetList(next.ListName))
		}
		return 0
	}
	below := map[string]bool{} // The addresses of entries that a creation below them made.
	for i := range ops {
		op := &ops[i]
		creates := op.Type == config.StructuralOpCreateEntry
		if !creates && !movesEntry(*op) && !deletesNode(*op) {
			continue
		}
		if op.SessionKey() != e.session.ID {
			continue
		}
		before := count()
		if err := applyStructuralOps(working, e.schema, ops[i:i+1]); err != nil {
			continue // Conflict checks judge it. Here it produces nothing.
		}
		if !creates {
			delete(below, op.SourcePath(e.schema))
			if movesEntry(*op) {
				delete(below, op.DestinationPath(e.schema))
			}
			if count() == 0 {
				clear(below) // What was around the list went.
			}
			continue
		}
		source := op.SourcePath(e.schema)
		delete(below, source)
		if count() == before {
			continue
		}
		entries := parentOf().GetListOrdered(next.ListName)
		made, err := structuralEntryPath(e.schema, next, entries[len(entries)-1].Key)
		if err != nil {
			return err
		}
		if made != source {
			below[made] = true
		}
	}
	parent := parentOf()
	if parent == nil {
		return nil
	}
	for key := range parent.GetList(next.ListName) {
		if len(below) != 0 {
			entry, err := structuralEntryPath(e.schema, next, key)
			if err != nil {
				return err
			}
			if below[entry] {
				continue
			}
		}
		produced[key] = true
	}
	return nil
}

// madeAt answers the index of the operation of this session that made the entry
// next names in OldKey, followed back through its renames, or -1.
func (e *Editor) madeAt(ops []config.StructuralOp, next config.StructuralOp) (int, error) {
	entry, err := structuralEntryPath(e.schema, next, next.OldKey)
	if err != nil {
		return -1, err
	}
	made := -1
	for i := range slices.Backward(ops) {
		op := &ops[i]
		if op.SessionKey() != e.session.ID {
			continue
		}
		if op.Type == config.StructuralOpCreateEntry {
			if op.SourcePath(e.schema) == entry {
				made = i
			}
			continue
		}
		if movesEntry(*op) {
			destination, err := structuralEntryPath(e.schema, *op, op.NewKey)
			if err != nil {
				return -1, err
			}
			arrived, err := config.EditPathHasPrefix(e.schema, entry, destination)
			if err != nil {
				return -1, err
			}
			if arrived {
				if op.Type == config.StructuralOpCopyEntry {
					return i, nil
				}
				source, err := structuralEntryPath(e.schema, *op, op.OldKey)
				if err != nil {
					return -1, err
				}
				entry, err = config.RebaseEditPath(e.schema, entry, destination, source)
				if err != nil {
					return -1, err
				}
				continue
			}
		}
		if op.Type != config.StructuralOpRename && !deletesNode(*op) {
			continue
		}
		removed, err := config.EditPathHasPrefix(e.schema, entry, op.SourcePath(e.schema))
		if err != nil {
			continue // It names no node, so it removed nothing.
		}
		if removed {
			return made, nil // What was made before went away here.
		}
	}
	return made, nil
}
