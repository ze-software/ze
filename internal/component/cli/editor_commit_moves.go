// Design: docs/architecture/config/change-file-structural-ops.md -- what a commit asks about a moved list entry.
// Related: editor_commit_stale.go -- askOwnChanges, which runs askMoves.
// Related: editor_commit_unfitting.go -- unfittingNow, which asks moveConflict about a move that does not fit.
// Related: editor_commit_pending.go -- colleaguesWith, who has an entry pending.
// Related: editor_insert_entry.go -- runWaitingMoves, which finds that a move does not fit.

package cli

import (
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// unfitMove says why a move that waited does not fit. typed is the line of the
// session behind it: the insert, or the copy whose entry was to stand behind its
// source. now is the move with the names that later renames gave its entries.
type unfitMove struct {
	cause      error
	typed, now config.StructuralOp
	// deleted says that the session deleted the moved entry afterward.
	deleted bool
	// lost says why the reference has no place, when the session deleted it after a
	// move of its own that did not fit. It is nil for every other reference.
	lost *unfitMove
}

func (m *unfitMove) Error() string { return m.cause.Error() }
func (m *unfitMove) Unwrap() error { return m.cause }

// pendingNames answers the users who have entry pending, for a sentence, and an
// empty text when nobody has.
type pendingNames func(entry []string) (string, error)

// goneEntry is an entry that a move needs and the configuration lacks.
type goneEntry struct {
	name string   // As typed.
	at   []string // Its address now.
}

// entryName is key as an operator types it in the list of op.
func entryName(schema *config.Schema, op *config.StructuralOp, key string) string {
	list := append(slices.Clone(op.ParentPath), op.ListName)
	node, ok := schema.LookupTokenPath(list).(*config.ListNode)
	if !ok {
		return config.QuoteIfNeeded(key)
	}
	return config.EditTokens(config.ListKeyTokens(node, key)).String()
}

// goneEntries answers which entries of move tree lacks, and whether the moved one
// is among them. When the list itself is not there, it is the outermost entry
// around it that is gone, and the moved one with it.
func (e *Editor) goneEntries(tree *config.Tree, move *unfitMove) (gone []goneEntry, moved bool, err error) {
	at, err := structuralEntryTokens(e.schema, move.now, move.now.OldKey)
	if err != nil {
		return nil, false, err
	}
	for _, end := range entryEnds(e.schema, at) {
		if end < len(at) && walkPath(tree, e.schema, at[:end]) == nil {
			return []goneEntry{{name: at[:end].String(), at: at[:end]}}, true, nil
		}
	}
	if !move.deleted && walkPath(tree, e.schema, at) == nil {
		moved = true
		gone = append(gone, goneEntry{name: movedName(e.schema, &move.typed), at: at})
	}
	reference, err := structuralEntryTokens(e.schema, move.now, move.now.NewKey)
	if err != nil {
		return nil, false, err
	}
	if walkPath(tree, e.schema, reference) == nil {
		gone = append(gone, goneEntry{name: referenceName(e.schema, &move.typed), at: reference})
	}
	return gone, moved, nil
}

// movedName is the entry that typed places, and referenceName the one it is placed
// beside. A copy stands behind its source.
func movedName(schema *config.Schema, typed *config.StructuralOp) string {
	if typed.Type == config.StructuralOpCopyEntry {
		return entryName(schema, typed, typed.NewKey)
	}
	return entryName(schema, typed, typed.OldKey)
}

func referenceName(schema *config.Schema, typed *config.StructuralOp) string {
	if typed.Type == config.StructuralOpCopyEntry {
		return entryName(schema, typed, typed.OldKey)
	}
	return entryName(schema, typed, typed.NewKey)
}

// moveConflict says why the move of unfit does not fit, in the words that the
// commit, the forced commit and the notice of a save share. Force does not pass
// it, so its fix is the discard. merge is what the commit applies, and unfit is of
// a run of it.
func (e *Editor) moveConflict(unfit *unfitOperation, merge *commitMerge, pending pendingNames) (Conflict, error) {
	move, found := errors.AsType[*unfitMove](unfit.cause)
	if !found {
		move = &unfitMove{cause: unfit.cause, typed: unfit.op, now: unfit.op}
	}
	schema, typed := e.schema, &move.typed
	conflict := Conflict{
		Path: typed.SourcePath(schema), Type: ConflictStale,
		MyValue: typed.PendingChange(schema).Summary(schema),
	}
	var problem textbuf.Buffer
	copied := typed.Type == config.StructuralOpCopyEntry
	if copied {
		conflict.Path = typed.DestinationPath(schema)
		problem.Str(movedName(schema, typed)).Str(" has no place: you copied it from ").Str(referenceName(schema, typed)).Str(", ")
	} else {
		problem.Str(conflict.MyValue).Str(" cannot be applied: ")
	}

	root := move
	for root.lost != nil {
		root = root.lost
		placed := &root.typed
		if placed.Type == config.StructuralOpCopyEntry {
			problem.Str("you copied ").Str(movedName(schema, placed)).Str(" from ").Str(referenceName(schema, placed))
		} else {
			problem.Str("you placed ").Str(movedName(schema, placed)).Byte(' ').Str(placed.Position).
				Byte(' ').Str(referenceName(schema, placed))
		}
		problem.Str(" and then deleted it, ")
	}
	if copied || root != move {
		problem.Str("and ")
	}
	gone, movedGone, err := e.goneEntries(unfit.tree, root)
	if err != nil {
		return Conflict{}, err
	}
	conflict.OtherValue = goneText(gone, merge.tree, schema, unfit.cause)
	problem.Str(conflict.OtherValue)

	var fix textbuf.Buffer
	for i := range gone {
		users, err := pending(gone[i].at)
		if err != nil {
			return Conflict{}, err
		}
		if users == "" {
			continue
		}
		problem.Str(". ").Str(gone[i].name).Str(" is a pending change of ").Str(users)
		fix.Str("commit again when ").Str(gone[i].name).Str(" is committed, or ")
	}
	conflict.Problem = problem.String()
	entry, err := structuralEntryTokens(schema, move.now, move.now.OldKey)
	if err != nil {
		return Conflict{}, err
	}
	made, err := e.madeFrom(merge.ops, typed, conflict.Path, entry)
	if err != nil {
		return Conflict{}, err
	}
	fix.Str(e.sessionCommands().dropOne(conflict.Path)).Str(e.moveDropped(move, movedGone && root == move, made))
	conflict.Fix = fix.String()
	return conflict, nil
}

// goneText says which entries are not there. committed is the configuration without
// the changes of the session: an entry it holds was removed by those. cause is what
// the replay said, for a move that has both of its entries.
func goneText(gone []goneEntry, committed *config.Tree, schema *config.Schema, cause error) string {
	if len(gone) == 0 {
		return cause.Error()
	}
	var text textbuf.Buffer
	for i := range gone {
		if i > 0 {
			text.Str(", and ")
		}
		if walkPath(committed, schema, gone[i].at) != nil {
			text.Str("another change of yours removes ").Str(gone[i].name)
			continue
		}
		text.Str(gone[i].name).Str(" is not in the configuration")
	}
	return text.String()
}

// moveDropped says what the discard of move takes, and what to type then. gone
// says that the moved entry is not in the configuration, and made is the answer of
// madeFrom.
func (e *Editor) moveDropped(move *unfitMove, gone bool, made string) string {
	var text textbuf.Buffer
	name := movedName(e.schema, &move.typed)
	if move.typed.Type == config.StructuralOpCopyEntry {
		return text.Str(" drops ").Str(name).Str(made).Str("; then make it again").String()
	}
	if gone {
		return text.Str(" drops the insert and your other changes to ").Str(name).Str(made).String()
	}
	if move.typed.Base.IsZero() {
		return text.Str(" drops the insert and ").Str(name).Str(", which you made").Str(made).
			Str("; then make it again and insert it beside another entry").String()
	}
	return text.Str(" drops the insert and your other changes to ").Str(name).Str(made).
		Str("; then insert it beside another entry").String()
}

// madeFrom names what the discard of path takes beside entry, the moved one at its
// present address: each entry of its list that the session copied or renamed out of
// it, with all that it set there. The answer goes behind the name of the moved
// entry, and is empty when there is none. ops is what the discard looks at, and op
// one operation of that list. It asks takeOperations, which the discard runs too.
func (e *Editor) madeFrom(ops []config.StructuralOp, op *config.StructuralOp, path string, entry config.EditTokens) (string, error) {
	dropped, err := e.takeOperations(ops, e.session.ID, e.takeOutPath(path))
	if err != nil {
		return "", err
	}
	var told []config.EditPath
	for _, name := range []string{path, entry.String()} {
		address, err := config.ResolveEditPath(e.schema, name)
		if err != nil {
			return "", err
		}
		told = append(told, address)
	}
	var names []string
	for i := range ops {
		maker := &ops[i]
		if !movesEntry(*maker) {
			continue
		}
		if maker.ListName != op.ListName {
			continue
		}
		if !slices.Equal(maker.ParentPath, op.ParentPath) {
			continue
		}
		made, err := config.ResolveEditPath(e.schema, maker.DestinationPath(e.schema))
		if err != nil {
			return "", err
		}
		if !slices.ContainsFunc(dropped.names, made.Equal) {
			continue
		}
		if slices.ContainsFunc(told, made.Equal) {
			continue
		}
		told = append(told, made)
		names = append(names, entryName(e.schema, maker, maker.NewKey))
	}
	if len(names) == 0 {
		return "", nil
	}
	var text textbuf.Buffer
	return text.Str(", and also ").Str(namesOf(names, func(name string) string { return name })).
		Str(", which you made from it").String(), nil
}

// movedEntry is one entry that the session moved and that still stands, with the
// places in the operations of its first and its last move. name is its address
// after the last operation.
type movedEntry struct {
	first, last int
	name        config.EditTokens
}

// askMoves asks about each moved entry whose place in the committed configuration
// is not the one that the operator saw. One entry is one question, however often it
// was moved: its first move was typed over the place that counts, and a forced
// commit applies its last one.
func (c *ownChanges) askMoves() error {
	moved, err := c.movedEntries()
	if err != nil {
		return err
	}
	for i := range moved {
		if err := c.askMove(&moved[i]); err != nil {
			return err
		}
	}
	return nil
}

func (c *ownChanges) movedEntries() ([]movedEntry, error) {
	var moved []movedEntry
	for i := range c.ops {
		if !isMove(c.ops[i]) {
			continue
		}
		name, end, err := c.follow(i, c.ops[i].OldKey)
		if err != nil {
			return nil, err
		}
		if end < len(c.ops) {
			continue // Deleted later, so no place is left to write.
		}
		known := slices.IndexFunc(moved, func(there movedEntry) bool { return slices.Equal(there.name, name) })
		if known >= 0 {
			moved[known].last = i
			continue
		}
		moved = append(moved, movedEntry{first: i, last: i, name: name})
	}
	return moved, nil
}

// follow answers what became of the entry key, one of the two that the move at index
// names: its address after the later renames, and the index of the operation that
// deletes it, with the address it has there. The index is that of no operation,
// len(c.ops), when the entry still stands.
func (c *ownChanges) follow(index int, key string) (entry config.EditTokens, end int, err error) {
	e := c.editor
	entry, err = structuralEntryTokens(e.schema, c.ops[index], key)
	if err != nil {
		return nil, 0, err
	}
	for i := index + 1; i < len(c.ops); i++ {
		op := &c.ops[i]
		if op.Type == config.StructuralOpRename {
			source, err := structuralEntryTokens(e.schema, *op, op.OldKey)
			if err != nil {
				return nil, 0, err
			}
			destination, err := structuralEntryTokens(e.schema, *op, op.NewKey)
			if err != nil {
				return nil, 0, err
			}
			entry, err = config.RebaseEditTokens(e.schema, entry, source, destination)
			if err != nil {
				return nil, 0, err
			}
			continue
		}
		if !deletesNode(*op) {
			continue
		}
		if refuseUnaddressable(e.schema, op) != nil {
			continue // Logged, and it removes nothing.
		}
		deleted, err := e.recordedAddress(op, op.OldKey)
		if err != nil {
			return nil, 0, err
		}
		covers, err := e.addressCovers(deleted, entry)
		if err != nil {
			return nil, 0, err
		}
		if covers {
			return entry, i, nil
		}
	}
	return entry, len(c.ops), nil
}

// entryPlace is the keys on each side of an entry of a list, in order.
type entryPlace struct {
	before, after []string
}

// placeOf answers where tree has entry, and nil when it lacks it.
func placeOf(tree *config.Tree, schema *config.Schema, entry *config.ListEntryTarget) *entryPlace {
	parent := walkPath(tree, schema, entry.ParentPath)
	// refuse-by-default: guards askMove -- a tree without the list lacks the entry, which askMove asks about or leaves to moveConflict
	if parent == nil {
		return nil
	}
	place, found := &entryPlace{}, false
	for _, other := range parent.GetListOrdered(entry.ListName) {
		if other.Key == entry.Address.Key {
			found = true
			continue
		}
		if found {
			place.after = append(place.after, other.Key)
			continue
		}
		place.before = append(place.before, other.Key)
	}
	// refuse-by-default: guards askMove -- a tree without the entry has no place for it, which askMove asks about or leaves to moveConflict
	if !found {
		return nil
	}
	return place
}

// neighbor answers the entry directly before this one, and false when it stands
// first.
func (p *entryPlace) neighbor() (string, bool) {
	if len(p.before) == 0 {
		return "", false
	}
	return p.before[len(p.before)-1], true
}

// beside answers the entry on the side of this one that position names, before or
// after, and false when none stands there.
func (p *entryPlace) beside(position string) (string, bool) {
	if position == config.InsertAfter {
		return p.neighbor()
	}
	if len(p.after) == 0 {
		return "", false
	}
	return p.after[0], true
}

// askMove compares the place of entry in the text its first move was typed against
// with its place now.
func (c *ownChanges) askMove(entry *movedEntry) error {
	schema := c.editor.schema
	first, last := &c.ops[entry.first], &c.ops[entry.last]
	typed, err := structuralEntryTokens(schema, *first, first.OldKey)
	if err != nil {
		return err
	}
	if c.asksUnfitting(typed, entry.name) {
		return nil
	}
	lost, err := c.losesPlace(entry)
	if err != nil {
		return err
	}
	if lost {
		return c.askLostPlace(entry)
	}
	at, err := committedPathOf(schema, c.ops[:entry.first], typed)
	if err != nil {
		return err
	}
	away, err := c.renamedAway(typed, at, entry.first)
	if err != nil {
		return err
	}
	if away {
		// The entry that was moved is a new one of this session. The committed one
		// has another name now, and keeps the place that another commit gave it.
		return nil
	}
	committed, err := c.listEntry(at)
	if err != nil {
		return err
	}
	now := placeOf(c.view.committed, schema, &committed)
	if now == nil {
		return nil // The session made it, or the move does not fit (moveConflict).
	}
	stands, err := c.standsAsAsked(entry, now)
	if err != nil {
		return err
	}
	if stands {
		return nil // The move changes nothing, whoever put the entry there.
	}

	problem, noticed, err := c.placeProblem(entry, typed, &committed, now)
	if err != nil {
		return err
	}
	if problem == "" {
		return nil
	}
	var why, dropped textbuf.Buffer
	path := first.SourcePath(schema)
	made, err := c.editor.madeFrom(c.ops, first, path, entry.name)
	if err != nil {
		return err
	}
	c.asked.own = append(c.asked.own, ownQuestion{
		conflict: Conflict{
			Path: path, Type: ConflictStale,
			Problem: why.Str(last.PendingChange(schema).Summary(schema)).Str(": ").Str(problem).String(),
		},
		forced: "applies your insert", discard: path,
		dropped: dropped.Str("keeps the committed order and drops your other changes to ").
			Str(entryName(schema, first, first.OldKey)).Str(made).String(),
		noticed: noticed,
	})
	return nil
}

// losesPlace reports whether nobody can tell where the last move puts entry. That
// is so when the session deleted the reference after the move, and the configuration
// lacks the reference by now: the place that its stand-in keeps is then the end of
// the list (entryOrder.standIn), and not the one the screen showed. It is no loss
// when an operation of the session gave the reference its place, and when the commit
// gives entry the order that the screen showed all the same.
//
// The text that the deletion was typed over tells the screen. It lacks a reference
// that was a colleague's pending entry, whose deletion the commit asks about by
// itself.
func (c *ownChanges) losesPlace(entry *movedEntry) (bool, error) {
	schema := c.editor.schema
	reference, end, err := c.follow(entry.last, c.ops[entry.last].NewKey)
	if err != nil {
		return false, err
	}
	if end == len(c.ops) {
		return false, nil
	}
	order, err := newEntryOrder(schema, c.view.committed, c.ops[:end])
	if err != nil {
		return false, err
	}
	if walkPath(order.tree, schema, reference) != nil {
		return false, nil // The stand-in takes the place it has there.
	}

	digest, marked := c.ops[end].Base.Text()
	// refuse-by-default: guards askMove -- an older build recorded the deletion without a mark, so nothing tells the screen, and the commit is refused
	if !marked {
		return true, nil
	}
	older := c.textOf(digest)
	if older == nil {
		return true, nil
	}
	_, at, err := c.referenceOf(entry)
	if err != nil {
		return false, err
	}
	if walkPath(older, schema, at) == nil {
		return false, nil
	}
	seen, err := c.placeAfter(older, entry.name)
	if err != nil {
		return false, err
	}
	if seen == nil {
		return true, nil
	}
	got, err := c.placeAfter(c.view.committed, entry.name)
	if err != nil {
		return false, err
	}
	if got == nil {
		return true, nil
	}
	return len(crossed(seen.after, got.before, ""))+len(crossed(seen.before, got.after, "")) != 0, nil
}

// referenceOf answers the entry that the last move of entry names beside it: its
// address when that move was typed, and the one before the renames of the session.
func (c *ownChanges) referenceOf(entry *movedEntry) (typed, committed []string, err error) {
	last := &c.ops[entry.last]
	typed, err = structuralEntryTokens(c.editor.schema, *last, last.NewKey)
	if err != nil {
		return nil, nil, err
	}
	committed, err = committedPathOf(c.editor.schema, c.ops[:entry.last], typed)
	return typed, committed, err
}

// placeAfter answers where entry, an address after the last operation, stands once
// the operations of the session ran on text, and nil when it is not there.
func (c *ownChanges) placeAfter(text *config.Tree, entry []string) (*entryPlace, error) {
	order, err := newEntryOrder(c.editor.schema, text, c.ops)
	if err != nil {
		return nil, err
	}
	for i := range order.waiting {
		move := order.waiting[i].placed()
		if err := order.run(&move); err != nil {
			continue // It finds nothing on this text, so it gives no place.
		}
	}
	target, err := c.listEntry(entry)
	if err != nil {
		return nil, err
	}
	return placeOf(order.tree, c.editor.schema, &target), nil
}

// askLostPlace asks about entry when losesPlace holds. The commit cannot apply the
// move, so force does not pass the question, as with a reference that is only gone
// (moveConflict).
func (c *ownChanges) askLostPlace(entry *movedEntry) error {
	e, first, last := c.editor, &c.ops[entry.first], &c.ops[entry.last]
	path := first.SourcePath(e.schema)
	made, err := e.madeFrom(c.ops, first, path, entry.name)
	if err != nil {
		return err
	}
	var gone, problem, fix textbuf.Buffer
	conflict := Conflict{Path: path, Type: ConflictStale, MyValue: last.PendingChange(e.schema).Summary(e.schema)}
	conflict.OtherValue = gone.Str(entryName(e.schema, last, last.NewKey)).
		Str(" is not in the configuration, and you deleted it after the insert, so its place is not known").String()
	conflict.Problem = problem.Str(conflict.MyValue).Str(" cannot be applied: ").Str(conflict.OtherValue).String()
	conflict.Fix = fix.Str(e.sessionCommands().dropOne(path)).
		Str(e.moveDropped(&unfitMove{typed: *first}, false, made)).String()
	c.asked.unfitting = append(c.asked.unfitting, conflict)
	return nil
}

// standsAsAsked reports whether the committed entry, at now, is already where its
// last move puts it: directly on that side of the reference. The commit then keeps
// its place, unless the session gave the reference another one before that move, or
// took the committed reference away and made another.
func (c *ownChanges) standsAsAsked(entry *movedEntry, now *entryPlace) (bool, error) {
	reference, at, err := c.referenceOf(entry)
	if err != nil {
		return false, err
	}
	target, err := c.listEntry(at)
	if err != nil {
		return false, err
	}
	key, found := now.beside(c.ops[entry.last].Position)
	if !found {
		return false, nil
	}
	if key != target.Address.Key {
		return false, nil
	}
	away, err := c.tookAwayBefore(reference, at, entry.last)
	if err != nil {
		return false, err
	}
	if away {
		return false, nil
	}
	for i := range entry.last {
		if !isMove(c.ops[i]) {
			continue
		}
		moved, err := structuralEntryTokens(c.editor.schema, c.ops[i], c.ops[i].OldKey)
		if err != nil {
			return false, err
		}
		before, err := committedPathOf(c.editor.schema, c.ops[:i], moved)
		if err != nil {
			return false, err
		}
		if slices.Equal(before, at) {
			return false, nil
		}
	}
	return true, nil
}

// tookAwayBefore reports whether one of the first until operations took the
// committed entry at committed away, so that typed names another one.
func (c *ownChanges) tookAwayBefore(typed, committed []string, until int) (bool, error) {
	for i := range until {
		if !deletesNode(c.ops[i]) {
			continue
		}
		if refuseUnaddressable(c.editor.schema, &c.ops[i]) != nil {
			continue // Logged, and it removes nothing.
		}
		covers, _, err := c.sourceCovers(i, committed)
		if err != nil {
			return false, err
		}
		if covers {
			return true, nil
		}
	}
	return c.renamedAway(typed, committed, until)
}

// asksUnfitting reports whether the commit asks about one of names already,
// because a change of it does not fit. That question comes first.
func (c *ownChanges) asksUnfitting(names ...[]string) bool {
	return slices.ContainsFunc(c.asked.unfitting, func(conflict Conflict) bool {
		path, err := canonicalTokens(c.editor.schema, conflict.Path)
		// refuse-by-default: guards askMove -- a path that names no entry is not one of names, and the place is compared
		if err != nil {
			return false
		}
		return slices.ContainsFunc(names, func(name []string) bool { return slices.Equal(name, path) })
	})
}

func (c *ownChanges) listEntry(path []string) (config.ListEntryTarget, error) {
	target, ok, err := config.WalkListEntryPath(c.editor.schema, path)
	if err != nil {
		return config.ListEntryTarget{}, err
	}
	if !ok {
		return config.ListEntryTarget{}, errPathNotFound
	}
	return target, nil
}

// placeProblem says what is wrong with the place now of entry, and nothing when it
// is the one the operator saw. noticed says that a save tells about it.
func (c *ownChanges) placeProblem(entry *movedEntry, typed []string, committed *config.ListEntryTarget, now *entryPlace) (problem string, noticed bool, err error) {
	schema := c.editor.schema
	first, last := &c.ops[entry.first], &c.ops[entry.last]
	name := func(key string) string { return entryName(schema, last, key) }
	moved := name(last.OldKey)
	var text textbuf.Buffer

	digest, onText := first.Base.Text()
	if !onText {
		there, err := c.editor.saysEntryWasThere(first.Base, typed)
		if err != nil {
			return "", false, err
		}
		if there {
			return text.Str(moved).Str(" was a pending change when you moved it. It is committed now and stands ").
				Str(now.text(name)).Str(". Ze cannot tell whether that is the place you saw").String(), false, nil
		}
		return createdSince(moved), false, nil
	}
	if digest == c.current {
		return "", false, nil // The configuration is the one it was typed over.
	}
	older := c.textOf(digest)
	if older == nil {
		return text.Str("Ze cannot tell whether ").Str(moved).Str(" was moved since you typed this, " +
			"because the configuration you typed it against is not stored any more").String(), false, nil
	}
	was := placeOf(older, schema, committed)
	if was == nil {
		return createdSince(moved), false, nil
	}

	_, at, err := c.referenceOf(entry)
	if err != nil {
		return "", false, err
	}
	beside, err := c.listEntry(at)
	if err != nil {
		return "", false, err
	}
	return changedPlace(moved, beside.Address.Key, was, now, name), true, nil
}

func createdSince(moved string) string {
	var text textbuf.Buffer
	return text.Str("another commit created ").Str(moved).Str(" after you made it").String()
}

// text says where the entry stands, behind the verb.
func (p *entryPlace) text(name func(string) string) string {
	neighbor, behind := p.neighbor()
	if !behind {
		return "first"
	}
	var text textbuf.Buffer
	return text.Str("after ").Str(name(neighbor)).String()
}

// changedPlace says how the place of moved changed from was to now, and nothing
// when it did not: the entry directly before it is the same, and no entry that both
// hold went to its other side. The place of reference does not count, unless it is
// the entry directly before: the insert names it wherever it stands.
func changedPlace(moved, reference string, was, now *entryPlace, name func(string) string) string {
	var text textbuf.Buffer
	neighbors := func(place *entryPlace) []string { return place.before[max(len(place.before)-1, 0):] }
	if !slices.Equal(neighbors(was), neighbors(now)) {
		text.Str(moved).Str(" stood ").Str(was.text(name)).Str(" and now stands ").Str(now.text(name))
		for _, gone := range neighbors(was) {
			if !slices.Contains(now.before, gone) && !slices.Contains(now.after, gone) {
				text.Str(". ").Str(name(gone)).Str(" is no longer in the configuration")
			}
		}
		return text.String()
	}

	ahead := crossed(was.after, now.before, reference)
	behind := crossed(was.before, now.after, reference)
	if len(ahead)+len(behind) == 0 {
		return ""
	}
	text.Str(moved).Str(" still stands ").Str(now.text(name)).Str(", but ")
	if len(ahead) != 0 {
		text.Str(namesOf(ahead, name)).Str(" stood after ").Str(moved).Str(" and now ").Str(standVerb(ahead)).Str(" before it")
	}
	if len(behind) != 0 {
		if len(ahead) != 0 {
			text.Str(", and ")
		}
		text.Str(namesOf(behind, name)).Str(" stood before ").Str(moved).Str(" and now ").Str(standVerb(behind)).Str(" after it")
	}
	return text.String()
}

// crossed answers the keys that both from and to hold, without reference.
func crossed(from, to []string, reference string) []string {
	there := make(map[string]bool, len(to))
	for _, key := range to {
		there[key] = true
	}
	var both []string
	for _, key := range from {
		if there[key] && key != reference {
			both = append(both, key)
		}
	}
	return both
}

func standVerb(keys []string) string {
	if len(keys) == 1 {
		return "stands"
	}
	return "stand"
}

// namesOf lists keys for a sentence, the first three of them by name.
func namesOf(keys []string, name func(string) string) string {
	const shown = 3
	var text textbuf.Buffer
	for i, key := range keys {
		if i == shown {
			return text.Str(" and ").Int(int64(len(keys) - shown)).Str(" more").String()
		}
		if i > 0 {
			if i == len(keys)-1 {
				text.Str(" and ")
			} else {
				text.Str(", ")
			}
		}
		text.Str(name(key))
	}
	return text.String()
}
