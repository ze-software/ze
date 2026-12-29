// Design: docs/architecture/config/change-file-structural-ops.md -- the insert-entry line, its mark, and the order it gives a list
// Related: editor_commands.go -- InsertListEntry, the plain and session move.
// Related: editor_draft.go -- applyStructuralOpsAroundEntries, the commit's replay.
// Related: editor_draft_rebuild.go -- rebuildDraft, the replay of a draft and of the screen.
// Related: editor_list_creations.go -- recordListCreations, the records of the entries `set` made.

package cli

import (
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// writeThroughInsertEntry records a move of a list entry as one insert-entry
// operation in the change file, and moves the entry in the view. The move is
// proved on a copy first, so one that does not fit writes nothing.
//
// The replay runs a move on the entries that operations made. An entry of the
// list that only `set` made therefore gets its creation record first.
func (e *Editor) writeThroughInsertEntry(parentPath []string, listName, key, position, ref string) error {
	probe := walkPath(e.tree.Clone(), e.schema, parentPath)
	if probe == nil {
		return errPathNotFound
	}
	if err := probe.InsertListEntry(listName, key, position, ref); err != nil {
		return err
	}

	guard, err := e.draftLock()
	if err != nil {
		return err
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock on all paths
	guard.SetModifier(e.session.ID)

	op := config.StructuralOp{
		Type:       config.StructuralOpInsertEntry,
		User:       e.session.User,
		Source:     e.session.Origin,
		Time:       e.session.StartTime,
		ParentPath: parentPath,
		ListName:   listName,
		OldKey:     key,
		Position:   position,
		NewKey:     ref,
	}
	changePath := ChangePath(e.originalPath, e.session.User)
	changeTree, changeMeta, changeOps, err := e.openChangeFile(guard, changePath)
	if err != nil {
		return err
	}
	changeOps, err = e.recordListCreations(guard, changeMeta, changeOps, parentPath, listName)
	if err != nil {
		return fmt.Errorf("creations in the ordered list: %w", err)
	}
	// Only its error counts here, as in writeThroughDelete.
	if _, err := e.readCommittedTree(guard); err != nil {
		return err
	}
	op.Base, err = e.moveBase(op, changeMeta, changeOps)
	if err != nil {
		return err
	}
	changeOps = append(changeOps, op)
	if err := e.writeChangeFile(guard, changePath, changeTree, changeMeta, changeOps); err != nil {
		return err
	}

	if err := applyStructuralOps(e.tree, e.schema, []config.StructuralOp{op}); err != nil {
		return err
	}
	e.dirty.Store(true)
	e.draftSaved = false
	return nil
}

// moveBase answers what a move was typed against, judged for the moved entry
// alone: the committed text behind the view when that holds the entry, its list
// when only another session's pending change made it, and nothing when this
// session made it. The reference has no mark: the commit takes it where it is.
func (e *Editor) moveBase(op config.StructuralOp, unsaved *config.MetaTree, ops []config.StructuralOp) (config.ChangeBase, error) {
	entry, err := structuralEntryTokens(e.schema, op, op.OldKey)
	if err != nil {
		return config.ChangeBase{}, err
	}
	opened, err := e.openedText()
	if err != nil {
		return config.ChangeBase{}, err
	}
	return e.entryBase(&opened, entry, !e.viewScope.isolatesSession(), unsaved, ops)
}

// recordNamedCreations records the entries that `set` made and next, a rename or
// a copy, needs: its source, and every entry of its list once the list holds a
// move.
func (e *Editor) recordNamedCreations(guard storage.WriteGuard, changeMeta *config.MetaTree, ops []config.StructuralOp, next config.StructuralOp) ([]config.StructuralOp, error) {
	moved, err := e.holdsMove(ops, next.ParentPath, next.ListName)
	if err != nil {
		return nil, err
	}
	if moved {
		return e.recordListCreations(guard, changeMeta, ops, next.ParentPath, next.ListName)
	}
	return e.recordImplicitCreation(guard, changeMeta, ops, next)
}

// recordBeforeCreation records the entries that `set` made in the list of made,
// the entry a change is about to make, when that list holds a move: the new
// entry goes behind them. made is the answer of entryToMake, nil for no entry.
func (e *Editor) recordBeforeCreation(guard storage.WriteGuard, changeMeta *config.MetaTree, ops []config.StructuralOp, made []string) ([]config.StructuralOp, error) {
	if made == nil {
		return ops, nil
	}
	target, ok, err := config.WalkListEntryPath(e.schema, made)
	if err != nil {
		return nil, err
	}
	// refuse-by-default: guards writeThroughSet -- an entry with no key has no address, so no recorded move is in its list
	if !ok {
		return ops, nil
	}
	moved, err := e.holdsMove(ops, target.ParentPath, target.ListName)
	if err != nil {
		return nil, err
	}
	if !moved {
		return ops, nil
	}
	return e.recordListCreations(guard, changeMeta, ops, target.ParentPath, target.ListName)
}

// entryToMake answers the address of the outermost list entry around path that
// the view lacks, or nil. The entry that path itself names is not around it. The
// caller MUST take it before its edit touches the view, as with shownEntries.
func (e *Editor) entryToMake(path []string) []string {
	for _, end := range entryEnds(e.schema, path) {
		if walkPath(e.tree, e.schema, path[:end]) == nil {
			return slices.Clone(path[:end])
		}
	}
	return nil
}

// holdsMove reports whether this session recorded a move in the list, at the
// address the list has now. A load asks at every entry it makes, so it reads the
// addresses in the operations and runs none of them.
func (e *Editor) holdsMove(ops []config.StructuralOp, parentPath []string, listName string) (bool, error) {
	if !slices.ContainsFunc(ops, isMove) {
		return false, nil
	}
	order := entryOrder{schema: e.schema}
	for i := range ops {
		op := &ops[i]
		if !isMove(*op) && !movesEntry(*op) {
			continue
		}
		if op.SessionKey() != e.session.ID {
			continue
		}
		if isMove(*op) {
			if _, _, err := order.noteList(*op); err != nil {
				return false, err
			}
			continue
		}
		if err := order.follow(op); err != nil {
			return false, err
		}
	}
	list, err := config.CanonicalEditPath(e.schema, append(slices.Clone(parentPath), listName))
	if err != nil {
		return false, err
	}
	return slices.Contains(order.lists, config.FormatEditPath(list)), nil
}

func isMove(op config.StructuralOp) bool {
	return op.Type == config.StructuralOpInsertEntry
}

func withoutMoves(ops []config.StructuralOp) []config.StructuralOp {
	if !slices.ContainsFunc(ops, isMove) {
		return ops
	}
	return slices.DeleteFunc(slices.Clone(ops), isMove)
}

// entryOrder is where the entries of the lists that hold a move stand. A replay
// plans the other operations, and that changes when they run. So the order comes
// from a second run, on a copy of the committed tree, of the operations as they
// were typed. A nil entryOrder is the answer for operations without a move.
type entryOrder struct {
	schema *config.Schema
	// tree is the committed tree after that run. Only its order is read.
	tree *config.Tree
	// lists are the lists that hold a move, and placed the entries that a move,
	// a creation or a copy put where they stand, both at their last address.
	lists, placed []string
	// waiting are the moves that name an entry no operation made, and every later
	// one in the same list, at the last address of the entries. A saved leaf of
	// another session can still make the entry, so runWaitingMoves runs them.
	waiting []config.StructuralOp
}

// newEntryOrder runs the operations in ops that make, name, remove or move an
// entry, once and in the order of ops, on a copy of committed. An operation
// whose target is missing at its turn does nothing: the replay judges it.
func newEntryOrder(schema *config.Schema, committed *config.Tree, ops []config.StructuralOp) (*entryOrder, error) {
	if !slices.ContainsFunc(ops, isMove) {
		return nil, nil //nolint:nilnil // No move, no order to give; the methods take nil.
	}
	order := &entryOrder{schema: schema, tree: committed.Clone()}
	for i := range ops {
		op := &ops[i]
		if isMove(*op) {
			if err := order.move(*op); err != nil {
				return nil, err
			}
			continue
		}
		if op.Type == config.StructuralOpCreateEntry {
			order.create(op)
			continue
		}
		if movesEntry(*op) {
			if err := order.renameOrCopy(op); err != nil {
				return nil, err
			}
			continue
		}
		if !deletesNode(*op) {
			continue // A toggle or a member operation changes no order.
		}
		if err := order.run(op); err != nil {
			continue // It found nothing to remove.
		}
	}
	return order, nil
}

func (o *entryOrder) run(op *config.StructuralOp) error {
	return applyStructuralOps(o.tree, o.schema, []config.StructuralOp{*op})
}

// noteList notes that the list of op, a move, holds one, and answers the address
// of the moved entry and that of the list.
func (o *entryOrder) noteList(op config.StructuralOp) (entry, list string, err error) {
	entry, err = structuralEntryPath(o.schema, op, op.OldKey)
	if err != nil {
		return "", "", err
	}
	list, err = o.listOf(entry)
	if err != nil {
		return "", "", err
	}
	if !slices.Contains(o.lists, list) {
		o.lists = append(o.lists, list)
	}
	return entry, list, nil
}

func (o *entryOrder) move(op config.StructuralOp) error {
	entry, list, err := o.noteList(op)
	if err != nil {
		return err
	}
	for i := range o.waiting {
		held, err := structuralEntryPath(o.schema, o.waiting[i], o.waiting[i].OldKey)
		if err != nil {
			return err
		}
		heldList, err := o.listOf(held)
		if err != nil {
			return err
		}
		if heldList == list {
			o.waiting = append(o.waiting, op)
			return nil
		}
	}
	if err := o.run(&op); err != nil {
		o.waiting = append(o.waiting, op)
		return nil //nolint:nilerr // An entry it names is missing; runWaitingMoves judges the move.
	}
	o.placed = append(o.placed, entry)
	return nil
}

// create runs a creation and notes every entry on its path that it made.
func (o *entryOrder) create(op *config.StructuralOp) {
	path := append(slices.Clone(op.ParentPath), op.ListName)
	var made []string
	for _, end := range entryEnds(o.schema, append(path, "")) {
		if walkPath(o.tree, o.schema, path[:end]) == nil {
			made = append(made, config.FormatEditPath(path[:end]))
		}
	}
	if err := o.run(op); err != nil {
		return
	}
	o.placed = append(o.placed, made...)
}

// renameOrCopy runs a rename or a copy, and lets every address noted so far
// follow it. They do so too when its source is missing here, because a leaf of
// another session can make that entry, and the replay then renames or copies it.
func (o *entryOrder) renameOrCopy(op *config.StructuralOp) error {
	source, err := structuralEntryTokens(o.schema, *op, op.OldKey)
	if err != nil {
		return err
	}
	missing := walkPath(o.tree, o.schema, source) == nil
	if err := o.run(op); err != nil && !missing {
		return nil //nolint:nilerr // Its new name is taken, so the replay leaves it out too.
	}
	if op.Type == config.StructuralOpCopyEntry && !missing {
		destination, err := structuralEntryPath(o.schema, *op, op.NewKey)
		if err != nil {
			return err
		}
		o.placed = append(o.placed, destination)
	}
	return o.follow(op)
}

// follow takes the addresses noted so far through op, a rename or a copy: a
// rename changes those at or under its source, and a copy adds each of them once
// more, under its new name. It reads no tree.
func (o *entryOrder) follow(op *config.StructuralOp) error {
	source, err := structuralEntryTokens(o.schema, *op, op.OldKey)
	if err != nil {
		return err
	}
	destination, err := structuralEntryTokens(o.schema, *op, op.NewKey)
	if err != nil {
		return err
	}
	if op.Type == config.StructuralOpCopyEntry {
		return o.copied(source, destination)
	}
	for _, addresses := range [][]string{o.lists, o.placed} {
		for i := range addresses {
			addresses[i], err = config.RebaseEditPath(o.schema, addresses[i], source.String(), destination.String())
			if err != nil {
				return err
			}
		}
	}
	for i := range o.waiting {
		if err := o.rebaseWaiting(&o.waiting[i], source, destination); err != nil {
			return err
		}
	}
	return nil
}

// copied notes for the copy what is noted for its source. The copy has the lists
// of the source in the order they had then, so a list below it holds a move when
// that of the source did. A waiting move of the entry source itself is about the
// list around both, so it gets no second one.
func (o *entryOrder) copied(source, destination config.EditTokens) error {
	from, to := source.String(), destination.String()
	for _, addresses := range []*[]string{&o.lists, &o.placed} {
		for _, address := range slices.Clone(*addresses) {
			added, err := config.RebaseEditPath(o.schema, address, from, to)
			if err != nil {
				return err
			}
			if !slices.Contains(*addresses, added) {
				*addresses = append(*addresses, added)
			}
		}
	}
	waiting := slices.Clone(o.waiting)
	for i := range waiting {
		op := &waiting[i]
		list := append(slices.Clone(op.ParentPath), op.ListName)
		within, err := config.EditPathHasPrefix(o.schema, list.String(), from)
		if err != nil {
			return err
		}
		if !within {
			continue
		}
		if err := o.rebaseWaiting(op, source, destination); err != nil {
			return err
		}
		o.waiting = append(o.waiting, *op)
	}
	return nil
}

func (o *entryOrder) rebaseWaiting(op *config.StructuralOp, source, destination config.EditTokens) error {
	last := func(key string) (config.ListEntryTarget, error) {
		entry, err := structuralEntryTokens(o.schema, *op, key)
		if err != nil {
			return config.ListEntryTarget{}, err
		}
		entry, err = config.RebaseEditTokens(o.schema, entry, source, destination)
		if err != nil {
			return config.ListEntryTarget{}, err
		}
		target, ok, err := config.WalkListEntryPath(o.schema, entry)
		if err != nil {
			return config.ListEntryTarget{}, err
		}
		if !ok {
			return config.ListEntryTarget{}, fmt.Errorf("a renamed entry has no address: %s", entry)
		}
		return target, nil
	}
	moved, err := last(op.OldKey)
	if err != nil {
		return err
	}
	reference, err := last(op.NewKey)
	if err != nil {
		return err
	}
	op.ParentPath, op.OldKey, op.NewKey = moved.ParentPath, moved.Address.Key, reference.Address.Key
	return nil
}

// listOf answers the address of the list of entry.
func (o *entryOrder) listOf(entry string) (string, error) {
	tokens, err := config.ParseEditPath(entry)
	if err != nil {
		return "", err
	}
	target, ok, err := config.WalkListEntryPath(o.schema, tokens)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("the address names no list entry: %s", entry)
	}
	list, err := config.CanonicalEditPath(o.schema, append(slices.Clone(target.ParentPath), target.ListName))
	if err != nil {
		return "", err
	}
	return config.FormatEditPath(list), nil
}

// outside answers the entries that stand in a list without a move, whose places
// the tree of the operator gives (positionCreatedEntries).
func (o *entryOrder) outside(entries []string) []string {
	if o == nil {
		return entries
	}
	return slices.DeleteFunc(slices.Clone(entries), o.orders)
}

// orders reports whether entry stands in a list that holds a move.
func (o *entryOrder) orders(entry string) bool {
	list, err := o.listOf(entry)
	// refuse-by-default: guards placeMoved -- positionCreatedEntries, which gets every entry this answers false for, reports the same address as an error
	if err != nil {
		return false
	}
	return slices.Contains(o.lists, list)
}

// placeMoved puts the entries that operations placed, in the lists that hold a
// move, where order has them in tree. Every other operation and every leaf MUST
// be in tree. The caller MUST call runWaitingMoves after it.
func (e *Editor) placeMoved(tree *config.Tree, order *entryOrder) error {
	if order == nil {
		return nil
	}
	placed := slices.DeleteFunc(slices.Clone(order.placed), func(entry string) bool { return !order.orders(entry) })
	return e.positionCreatedEntries(tree, order.tree, placed)
}

// placeUnrecorded gives the entries that settings alone made, in the lists that
// hold a move, their order among each other and among the created entries at the
// end of their list. The order source does not know them. It MUST be called after
// placeMoved and before runWaitingMoves.
//
// Such an entry was typed at the end of its list, and it stays behind every
// committed entry: a place beside one of those would be wrong, because the trees
// that give the order can be older than the move that took it elsewhere.
func (b *draftBuilder) placeUnrecorded(order *entryOrder) error {
	if order == nil {
		return nil
	}
	for _, address := range order.lists {
		list, err := config.ParseEditPath(address)
		if err != nil {
			return err
		}
		last := len(list) - 1
		if err := b.placeUnrecordedIn(order, list[:last], list[last]); err != nil {
			return err
		}
	}
	return nil
}

// placeUnrecordedIn is placeUnrecorded for one list. The entries of the acting
// session take their order from what it shows, and those of the others from the
// draft before the rebuild, as in a list without a move.
func (b *draftBuilder) placeUnrecordedIn(order *entryOrder, parentPath []string, listName string) error {
	schema := b.editor.schema
	target := walkPath(b.tree, schema, parentPath)
	if target == nil {
		return nil // An operation removed what is around the list.
	}
	var known map[string]*config.Tree
	if parent := walkPath(order.tree, schema, parentPath); parent != nil {
		known = parent.GetList(listName)
	}
	entries := target.GetListOrdered(listName)
	entryOf := config.StructuralOp{ParentPath: parentPath, ListName: listName}
	start := len(entries) // Where the entries begin that pending changes made.
	var own, others []string
	for start > 0 {
		key := entries[start-1].Key
		entry, err := structuralEntryPath(schema, entryOf, key)
		if err != nil {
			return err
		}
		mine, theirs := b.own[entry], b.others[entry]
		placed := known[key] != nil
		if placed && !mine && !theirs {
			break
		}
		switch {
		case placed: // An operation gave it its place.
		case mine:
			own = append(own, key)
		case theirs:
			others = append(others, key)
		}
		start--
	}
	if len(own)+len(others) == 0 {
		return nil
	}

	end := config.NewTree() // Holds the end of the list alone, so nothing before it counts.
	for _, entry := range entries[start:] {
		end.AddListEntry(listName, entry.Key, entry.Value)
	}
	take := func(places *config.Tree, keys []string) {
		if places == nil {
			return
		}
		if parent := walkPath(places, schema, parentPath); parent != nil {
			end.RepositionListEntries(listName, keys, parent)
		}
	}
	take(b.from.saved.tree, own)
	take(b.from.candidate, own)
	take(b.from.saved.tree, others)

	ordered, moved := config.NewTree(), make([]string, 0, len(entries)-start)
	for _, entry := range entries[:start] {
		ordered.AddListEntry(listName, entry.Key, entry.Value)
	}
	for _, entry := range end.GetListOrdered(listName) {
		ordered.AddListEntry(listName, entry.Key, entry.Value)
		moved = append(moved, entry.Key)
	}
	target.RepositionListEntries(listName, moved, ordered)
	return nil
}

// runWaitingMoves runs the moves that waited for a leaf of another session, once
// every entry of their list has its place in tree. unfit gets each that still
// does not fit, and its error ends the run.
func (e *Editor) runWaitingMoves(tree *config.Tree, order *entryOrder, unfit func(op *config.StructuralOp, err error) error) error {
	if order == nil {
		return nil
	}
	for i := range order.waiting {
		op := &order.waiting[i]
		err := applyStructuralOps(tree, e.schema, []config.StructuralOp{*op})
		if err == nil {
			continue
		}
		if err := unfit(op, err); err != nil {
			return err
		}
	}
	return nil
}
