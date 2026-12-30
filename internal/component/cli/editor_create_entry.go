// Design: docs/architecture/config/change-file-structural-ops.md -- owned entry creation.
// Related: editor_draft.go -- recording and replay.
// Related: editor_draft_rebuild.go -- runs the plan of each session on the draft.
// Related: editor_commit.go -- conflicts and recoverable discard.

package cli

import (
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
)

// creationPlan keeps recorded intent separate from its replay. Moves of entries
// created by this session become creations at their final addresses. The original
// records remain untouched: discarding a rename can still restore its creation.
type creationPlan struct {
	ops            []config.StructuralOp
	createdRenames []createdRename
	// positions are the entries that a copy or a rename of a created one made. A
	// rebuild of the draft places them (plannedOperations).
	positions []string
}

type createdRename struct {
	index int
	op    config.StructuralOp
}

// sourceFilled reports whether entry, which a creation of the session makes, holds more
// than what the session put in it, so that a copy of it has to read it (staysCopy).
// remade says that the session removed an entry of that name before the creation: what
// the configuration holds there is then not in the entry.
type sourceFilled func(entry string, remade bool) (bool, error)

// filledIn answers the sourceFilled of a commit, which publishes one session alone:
// more is in the entry when committed holds it.
func filledIn(schema *config.Schema, committed *config.Tree) sourceFilled {
	return func(entry string, remade bool) (bool, error) {
		if remade {
			return false, nil
		}
		tokens, err := config.ParseEditPath(entry)
		if err != nil {
			return false, err
		}
		return walkPath(committed, schema, tokens) != nil, nil
	}
}

// planCreations plans the operations of one session. A move is in no plan:
// entryOrder gives the entries of its list their places once the plan ran.
//
// filled can be nil where the plan is read for its renames alone.
func planCreations(schema *config.Schema, ops []config.StructuralOp, filled sourceFilled) (creationPlan, error) {
	if !slices.ContainsFunc(ops, func(op config.StructuralOp) bool {
		return op.Type == config.StructuralOpCreateEntry
	}) {
		return creationPlan{ops: withoutMoves(ops)}, nil
	}
	if !slices.ContainsFunc(ops, func(op config.StructuralOp) bool {
		return op.Type == config.StructuralOpRename || op.Type == config.StructuralOpCopyEntry
	}) {
		return creationPlan{ops: withoutMoves(ops)}, nil
	}
	plan := creationPlan{ops: make([]config.StructuralOp, 0, len(ops))}
	for index := range ops {
		op := &ops[index]
		if op.Type == config.StructuralOpInsertEntry {
			continue
		}
		if op.Type != config.StructuralOpRename && op.Type != config.StructuralOpCopyEntry {
			plan.ops = append(plan.ops, *op)
			continue
		}
		source, err := structuralEntryPath(schema, *op, op.OldKey)
		if err != nil {
			return creationPlan{}, err
		}
		destination, err := structuralEntryPath(schema, *op, op.NewKey)
		if err != nil {
			return creationPlan{}, err
		}
		if op.Type == config.StructuralOpRename {
			for i, path := range plan.positions {
				plan.positions[i], err = config.RebaseEditPath(schema, path, source, destination)
				if err != nil {
					return creationPlan{}, err
				}
			}
		}
		// Operations up to the last one that took the source away, or an
		// ancestor, acted on an earlier entry of that name. They keep their
		// address and their place: moved along, a deletion would spare the entry
		// it was recorded for, and a rename would run after a deletion of its
		// destination.
		creation, current := -1, 0
		for i := range plan.ops {
			previous := &plan.ops[i]
			if previous.Type == config.StructuralOpCreateEntry && previous.SourcePath(schema) == source {
				creation = i
			}
			away := previous.Type == config.StructuralOpRename && previous.OldKey != previous.NewKey
			if !away && !deletesNode(*previous) {
				continue
			}
			removed, err := config.EditPathHasPrefix(schema, source, previous.SourcePath(schema))
			if err != nil {
				continue // A deletion the schema cannot address removes no node.
			}
			if removed {
				creation, current = -1, i+1
			}
		}
		if op.Type == config.StructuralOpCopyEntry {
			stays := false
			if creation >= 0 {
				stays, err = staysCopy(schema, ops[index+1:], source, current > 0, filled)
				if err != nil {
					return creationPlan{}, err
				}
			}
			created := creation >= 0 && !stays
			copyOp, before := *op, len(plan.ops)
			if creation < 0 {
				copyOp, before, err = copyBeforeRenames(schema, plan.ops, *op)
				if err != nil {
					return creationPlan{}, err
				}
			}
			// The copy reads what the operations inside its source left, when it
			// stands behind them.
			behind := !created && before == len(plan.ops)
			// Replay the complete copied program at copy time, after any
			// earlier deletion of the destination. Positioning is separate.
			// A deleted and recreated source retains only its latest program.
			start := max(creation, current)
			var copied []config.StructuralOp
			for i := start; i < len(plan.ops); i++ {
				previous := &plan.ops[i]
				if stays && i == creation {
					continue // The copy makes its entry.
				}
				// Member operations are snapshotted when the copy is recorded;
				// later source edits may rebase or remove their original records.
				if isMemberOp(*previous) {
					continue
				}
				if previous.Type == config.StructuralOpCopyEntry && previous.SourcePath(schema) == source {
					continue // Another copy of the source is nothing in it.
				}
				within, err := config.EditPathHasPrefix(schema, previous.SourcePath(schema), source)
				if err != nil {
					return creationPlan{}, err
				}
				if !within {
					continue
				}
				rebased, err := rebaseCreationOperation(schema, *previous, source, destination)
				if err != nil {
					return creationPlan{}, err
				}
				if deletesNode(rebased) {
					copied, err = withoutDeleted(schema, copied, rebased.SourcePath(schema))
					if err != nil {
						return creationPlan{}, err
					}
				}
				if behind && movesEntry(rebased) {
					again, err := movesBehind(schema, previous.SourcePath(schema), source, ops[index+1:])
					if err != nil {
						return creationPlan{}, err
					}
					if !again {
						// The copy has the result. A deletion that made room for it is
						// in the copy too, and would remove it there.
						copied, err = withoutDeletionOf(schema, copied, rebased.DestinationPath(schema))
						if err != nil {
							return creationPlan{}, err
						}
						continue
					}
				}
				copied = append(copied, rebased)
			}
			if created {
				plan.positions = append(plan.positions, destination)
			} else {
				plan.ops = slices.Insert(plan.ops, before, copyOp)
			}
			plan.ops = append(plan.ops, copied...)
			continue
		}
		// Replay the rebased source program at rename time, after earlier
		// destination deletions. Preserve every descendant deletion and toggle;
		// the destination's position is restored only after replay finishes.
		var moved []config.StructuralOp
		kept := plan.ops[:0]
		for i := range plan.ops {
			previous := &plan.ops[i]
			if i < current {
				kept = append(kept, *previous)
				continue
			}
			if previous.Type == config.StructuralOpCopyEntry && previous.SourcePath(schema) == source {
				kept = append(kept, *previous) // It reads the entry under the name it has here.
				continue
			}
			within, err := config.EditPathHasPrefix(schema, previous.SourcePath(schema), source)
			if err != nil {
				return creationPlan{}, err
			}
			if within {
				rebased, err := rebaseCreationOperation(schema, *previous, source, destination)
				if err != nil {
					return creationPlan{}, err
				}
				moved = append(moved, rebased)
			} else {
				kept = append(kept, *previous)
			}
		}
		plan.ops = kept
		if creation >= 0 {
			plan.createdRenames = append(plan.createdRenames, createdRename{index: index, op: *op})
			plan.positions = append(plan.positions, destination)
		} else {
			// Recorded history remains intact, but replay and stale checks
			// need the original committed source and the final destination.
			// Descendant operations have already moved to that destination.
			merged := false
			for i := range plan.ops {
				previous := &plan.ops[i]
				if i < current {
					continue // That rename made the entry a later deletion removed.
				}
				if previous.Type != config.StructuralOpRename || previous.SessionKey() != op.SessionKey() {
					continue
				}
				previousDestination, err := structuralEntryPath(schema, *previous, previous.NewKey)
				if err != nil {
					return creationPlan{}, err
				}
				if previousDestination != source {
					continue
				}
				if !usesAddress(schema, plan.ops[i+1:], destination) {
					previous.NewKey = op.NewKey
					merged = true
				}
				break
			}
			if !merged {
				plan.ops = append(plan.ops, *op)
			}
		}
		plan.ops = append(plan.ops, moved...)
	}
	return plan, nil
}

// movesBehind reports whether a rename among later takes the operation at path, which is
// inside source, behind the copy of source that stands in front of later. The rename
// branch of planCreations does so with the operations inside the entry it renames. The
// copy then reads its source without that operation.
func movesBehind(schema *config.Schema, path, source string, later []config.StructuralOp) (bool, error) {
	var deleted []string
	for i := range later {
		op := &later[i]
		from := op.SourcePath(schema)
		if deletesNode(*op) {
			deleted = append(deleted, from)
			continue
		}
		if op.Type != config.StructuralOpRename {
			continue
		}
		inside, err := config.EditPathHasPrefix(schema, path, from)
		if err != nil {
			return false, err
		}
		if !inside {
			continue
		}
		// A deletion keeps what stands before it where it is.
		replaced := false
		for _, gone := range deleted {
			covers, err := config.EditPathHasPrefix(schema, from, gone)
			if err != nil {
				continue // It names no node, so it removes nothing.
			}
			replaced = replaced || covers
		}
		if replaced {
			continue
		}
		around, err := config.EditPathHasPrefix(schema, source, from)
		if err != nil {
			return false, err
		}
		behind := path != from // A rename or a copy of that very entry stays where it is.
		if !around {
			return behind, nil
		}
		if from == source {
			return behind, nil
		}
		// It takes the copy along, and the order of the two stays.
		to := op.DestinationPath(schema)
		path, err = config.RebaseEditPath(schema, path, from, to)
		if err != nil {
			return false, err
		}
		source, err = config.RebaseEditPath(schema, source, from, to)
		if err != nil {
			return false, err
		}
	}
	return false, nil
}

// withoutDeleted answers ops without those at or below address, which the next
// operation deletes.
func withoutDeleted(schema *config.Schema, ops []config.StructuralOp, address string) ([]config.StructuralOp, error) {
	left := make([]config.StructuralOp, 0, len(ops)+1)
	for i := range ops {
		below, err := config.EditPathHasPrefix(schema, ops[i].SourcePath(schema), address)
		if err != nil {
			return nil, err
		}
		if !below {
			left = append(left, ops[i])
		}
	}
	return left, nil
}

// withoutDeletionOf answers ops without the deletions that cover address.
func withoutDeletionOf(schema *config.Schema, ops []config.StructuralOp, address string) ([]config.StructuralOp, error) {
	left := make([]config.StructuralOp, 0, len(ops)+1)
	for i := range ops {
		if deletesNode(ops[i]) {
			covers, err := config.EditPathHasPrefix(schema, address, ops[i].SourcePath(schema))
			if err != nil {
				return nil, err
			}
			if covers {
				continue
			}
		}
		left = append(left, ops[i])
	}
	return left, nil
}

// staysCopy reports whether the copy of source, an entry that the session created, is
// replayed as a copy, and not as a second creation. A second creation gives the copy
// what its session changed, and nothing of what filled reports, which the screen can
// have shown in the copy too.
//
// later are the operations behind the copy. A rename of the source among them says that
// nobody else had anything in it then (validateRenameLiveConflict), so what is there now
// came after the copy.
func staysCopy(schema *config.Schema, later []config.StructuralOp, source string, remade bool, filled sourceFilled) (bool, error) {
	if filled == nil {
		return false, nil
	}
	for i := range later {
		if later[i].Type != config.StructuralOpRename {
			continue
		}
		renamed, err := config.EditPathHasPrefix(schema, source, later[i].SourcePath(schema))
		if err != nil {
			return false, err
		}
		if renamed {
			return false, nil
		}
	}
	return filled(source, remade)
}

// usesAddress reports whether one of ops reads, makes or removes the entry at
// address, or a node above or below it. A rename to address must stay behind
// such an operation: in front of it, it meets the entry that the operation
// removes or moves away.
func usesAddress(schema *config.Schema, ops []config.StructuralOp, address string) bool {
	for i := range ops {
		for _, path := range []string{ops[i].SourcePath(schema), ops[i].DestinationPath(schema)} {
			overlaps, err := pathOverlaps(schema, path, address)
			if err != nil {
				continue // An operation the schema cannot address changes no node.
			}
			if overlaps {
				return true
			}
		}
	}
	return false
}

// creationReplayPlan is planCreations without the renames that change no name.
func creationReplayPlan(schema *config.Schema, ops []config.StructuralOp, filled sourceFilled) (creationPlan, error) {
	plan, err := planCreations(schema, ops, filled)
	if err != nil {
		return creationPlan{}, err
	}
	identity := func(op config.StructuralOp) bool {
		return op.Type == config.StructuralOpRename && op.OldKey == op.NewKey
	}
	first := slices.IndexFunc(plan.ops, identity)
	if first < 0 {
		return plan, nil
	}
	replay := make([]config.StructuralOp, 0, len(plan.ops)-1)
	replay = append(replay, plan.ops[:first]...)
	for i := first + 1; i < len(plan.ops); i++ {
		op := &plan.ops[i]
		if !identity(*op) {
			replay = append(replay, *op)
		}
	}
	plan.ops = replay
	return plan, nil
}

// copyBeforeRenames lowers an intermediate-name reader to the original source
// before its producing moves. Its descendant snapshot is replayed separately,
// so later source changes cannot alter the copy-time effects.
func copyBeforeRenames(schema *config.Schema, ops []config.StructuralOp, op config.StructuralOp) (config.StructuralOp, int, error) {
	source, err := structuralEntryTokens(schema, op, op.OldKey)
	if err != nil {
		return op, 0, err
	}
	destination, err := structuralEntryTokens(schema, op, op.NewKey)
	if err != nil {
		return op, 0, err
	}
	before := len(ops)
	for i := range slices.Backward(ops) {
		if ops[i].Type != config.StructuralOpRename {
			continue
		}
		from, err := structuralEntryTokens(schema, ops[i], ops[i].NewKey)
		if err != nil {
			return op, 0, err
		}
		to, err := structuralEntryTokens(schema, ops[i], ops[i].OldKey)
		if err != nil {
			return op, 0, err
		}
		rebasedSource, err := config.RebaseEditTokens(schema, source, from, to)
		if err != nil {
			return op, 0, err
		}
		rebasedDestination, err := config.RebaseEditTokens(schema, destination, from, to)
		if err != nil {
			return op, 0, err
		}
		if !slices.Equal(source, rebasedSource) || !slices.Equal(destination, rebasedDestination) {
			source, destination = rebasedSource, rebasedDestination
			before = i
		}
	}
	if before == len(ops) {
		return op, before, nil
	}
	sourceEntry, ok, err := config.WalkListEntryPath(schema, source)
	if err != nil {
		return op, 0, err
	}
	if !ok {
		return op, 0, fmt.Errorf("copy source is not an entry: %s", source)
	}
	targetEntry, ok, err := config.WalkListEntryPath(schema, destination)
	if err != nil {
		return op, 0, err
	}
	if !ok || sourceEntry.ListName != targetEntry.ListName || !slices.Equal(sourceEntry.ParentPath, targetEntry.ParentPath) {
		return op, 0, fmt.Errorf("copy endpoints do not share a list: %s to %s", source, destination)
	}
	op.ParentPath = sourceEntry.ParentPath
	op.ListName = sourceEntry.ListName
	op.OldKey = sourceEntry.Address.Key
	op.NewKey = targetEntry.Address.Key
	return op, before, nil
}

// listAt is one list of a tree: the node that holds it, and its name.
type listAt struct {
	parent *config.Tree
	name   string
}

// listEntries are some entries of one list, whose node is at parentPath.
type listEntries struct {
	parentPath []string
	keys       []string
}

// entriesByList sorts entries, addresses of list entries, by the list of tree that
// they are in. It leaves out those whose list went with what was around it.
func (e *Editor) entriesByList(tree *config.Tree, entries []string) (map[listAt]*listEntries, error) {
	lists := map[listAt]*listEntries{}
	for _, path := range entries {
		tokens, err := config.ParseEditPath(path)
		if err != nil {
			return nil, err
		}
		entry, ok, err := config.WalkListEntryPath(e.schema, tokens)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("draft position does not name an entry: %s", path)
		}
		parent := walkPath(tree, e.schema, entry.ParentPath)
		if parent == nil {
			continue
		}
		list := listAt{parent: parent, name: entry.ListName}
		if lists[list] == nil {
			lists[list] = &listEntries{parentPath: entry.ParentPath}
		}
		lists[list].keys = append(lists[list].keys, entry.Address.Key)
	}
	return lists, nil
}

// positionCreatedEntries gives each entry that positions names the place it has
// in order, and moves no other entry. A rebuild of the draft and placeMoved call
// it once every operation and leaf is applied, when both the final keys and
// their payloads exist. A nil order places nothing. The caller MUST keep order
// unchanged until this returns.
//
// made are the entries that pending changes made, those of positions among them,
// also under a name that the configuration has. An entry of tree that is not in made
// and that order lacks was committed after order was computed, or is a new name or a
// copy of a committed entry. The placed entries stand behind it, as every new entry
// does. made is nil when order has every entry of the configuration.
func (e *Editor) positionCreatedEntries(tree, order *config.Tree, positions, made []string) error {
	if order == nil {
		return nil
	}
	lists, err := e.entriesByList(tree, positions)
	if err != nil {
		return err
	}
	pending, err := e.entriesByList(tree, made)
	if err != nil {
		return err
	}
	for list, placed := range lists {
		places := walkPath(order, e.schema, placed.parentPath)
		if places == nil {
			continue // A later operation deleted the destination's ancestor.
		}
		if inList := pending[list]; inList != nil {
			places = withUnseen(list, places, inList.keys)
		}
		list.parent.RepositionListEntries(list.name, placed.keys, places)
	}
	return nil
}

// withUnseen answers places, a node that holds an order for list, with each entry
// that list has and places lacks put directly behind the one it follows in list.
// Those in made are passed over: a pending change made them, so their place beside
// the committed entries is not known here.
func withUnseen(list listAt, places *config.Tree, made []string) *config.Tree {
	pending := make(map[string]bool, len(made))
	for _, key := range made {
		pending[key] = true
	}
	ordered := config.NewTree() // The unseen entries that no seen one precedes go first.
	behind := map[string][]string{}
	known, before, unseen := places.GetList(list.name), "", false
	entries := list.parent.GetList(list.name)
	for _, entry := range list.parent.GetListOrdered(list.name) {
		if pending[entry.Key] {
			continue
		}
		if known[entry.Key] != nil {
			before = entry.Key
			continue
		}
		unseen = true
		if before == "" {
			ordered.AddListEntry(list.name, entry.Key, entry.Value)
			continue
		}
		behind[before] = append(behind[before], entry.Key)
	}
	if !unseen {
		return places
	}
	for _, entry := range places.GetListOrdered(list.name) {
		ordered.AddListEntry(list.name, entry.Key, entry.Value)
		for _, key := range behind[entry.Key] {
			ordered.AddListEntry(list.name, key, entries[key])
		}
	}
	return ordered
}

// noteEntries adds every list entry of tree to entries. A rename keeps the entry,
// and a copy or a creation makes another one, so after a replay entries tells
// which of them the configuration had before it. The schema bounds the recursion.
func noteEntries(tree *config.Tree, entries map[*config.Tree]bool) {
	for _, name := range tree.ContainerNames() {
		noteEntries(tree.GetContainer(name), entries)
	}
	for _, name := range tree.ListNames() {
		for _, entry := range tree.GetList(name) {
			entries[entry] = true
			noteEntries(entry, entries)
		}
	}
}

// orderMadeEntries gives the entries that a commit made at the end of a list the
// order the operator saw. The replay runs the operations before the settings, so
// without it an entry that a setting made stands behind one that a later copy made.
//
// committed are the entries of the configuration (noteEntries), and they stay in
// front. The view also shows what colleagues moved, deleted and did not commit, so
// a place beside a committed entry there is not the one this commit publishes. A
// list that holds a move is left to placeMoved: order names them.
func (e *Editor) orderMadeEntries(tree *config.Tree, committed map[*config.Tree]bool, order *entryOrder) error {
	if e.tree == nil {
		return nil
	}
	moved := map[listAt]bool{}
	if order != nil {
		for _, address := range order.lists {
			list, err := config.ParseEditPath(address)
			if err != nil {
				return err
			}
			last := len(list) - 1
			moved[listAt{parent: walkPath(tree, e.schema, list[:last]), name: list[last]}] = true
		}
	}
	orderMadeIn(tree, e.tree, committed, moved)
	return nil
}

// orderMadeIn is orderMadeEntries for tree and everything below it. shown is the
// same node of the view. The schema bounds the recursion.
func orderMadeIn(tree, shown *config.Tree, committed map[*config.Tree]bool, moved map[listAt]bool) {
	for _, name := range tree.ContainerNames() {
		if container := shown.GetContainer(name); container != nil {
			orderMadeIn(tree.GetContainer(name), container, committed, moved)
		}
	}
	for _, name := range tree.ListNames() {
		view := shown.GetList(name)
		entries := tree.GetListOrdered(name)
		for _, entry := range entries {
			if below := view[entry.Key]; below != nil {
				orderMadeIn(entry.Value, below, committed, moved)
			}
		}
		if moved[listAt{parent: tree, name: name}] {
			continue
		}
		made, places := map[string]bool{}, config.NewTree()
		for _, entry := range slices.Backward(entries) {
			if committed[entry.Value] {
				places.AddListEntry(name, entry.Key, entry.Value) // The made ones follow it.
				break
			}
			made[entry.Key] = true
		}
		if len(made) < 2 {
			continue
		}
		keys := make([]string, 0, len(made))
		for _, entry := range shown.GetListOrdered(name) {
			if made[entry.Key] {
				places.AddListEntry(name, entry.Key, entry.Value)
				keys = append(keys, entry.Key)
			}
		}
		tree.RepositionListEntries(name, keys, places)
	}
}

func structuralEntryTokens(schema *config.Schema, op config.StructuralOp, key string) (config.EditTokens, error) {
	path := append(slices.Clone(op.ParentPath), op.ListName)
	node, ok := schema.LookupTokenPath(path).(*config.ListNode)
	if !ok {
		return nil, fmt.Errorf("entry operation does not name a list: %s", config.FormatEditPath(path))
	}
	path = append(path, config.ListKeyTokens(node, key)...)
	return config.CanonicalEditPath(schema, path)
}

func structuralEntryPath(schema *config.Schema, op config.StructuralOp, key string) (string, error) {
	path, err := structuralEntryTokens(schema, op, key)
	return path.String(), err
}

func rebaseCreationOperation(schema *config.Schema, op config.StructuralOp, source, destination string) (config.StructuralOp, error) {
	if op.Type == config.StructuralOpCreateEntry || op.Type == config.StructuralOpDeactivatePath || op.Type == config.StructuralOpActivatePath {
		path, err := config.RebaseEditPath(schema, op.SourcePath(schema), source, destination)
		if err != nil {
			return op, err
		}
		tokens, err := config.ParseEditPath(path)
		if err != nil {
			return op, err
		}
		op.ParentPath = tokens[:len(tokens)-1]
		op.ListName = tokens[len(tokens)-1]
		return op, nil
	}
	if op.Type == config.StructuralOpDeleteEntry {
		path, err := structuralEntryPath(schema, op, op.OldKey)
		if err != nil {
			return op, err
		}
		path, err = config.RebaseEditPath(schema, path, source, destination)
		if err != nil {
			return op, err
		}
		tokens, err := config.ParseEditPath(path)
		if err != nil {
			return op, err
		}
		target, ok, err := config.WalkListEntryPath(schema, tokens)
		if err != nil {
			return op, err
		}
		if !ok {
			return op, fmt.Errorf("rebased delete does not name an entry: %s", path)
		}
		op.ParentPath = target.ParentPath
		op.ListName = target.ListName
		op.OldKey = target.Address.Key
		return op, nil
	}
	parent, err := config.RebaseEditPath(schema, op.ParentPath.String(), source, destination)
	if err != nil {
		return op, err
	}
	op.ParentPath, err = config.ParseEditPath(parent)
	return op, err
}

// Structural checks follow entry operations on a copy of committed state, so
// a rename can consume an entry produced by an earlier copy. Explicit creation
// renames are checked separately; implicit ancestors never hide a stale source.
func structuralOpConflicts(tree *config.Tree, schema *config.Schema, ops []config.StructuralOp) ([]Conflict, error) {
	plan, err := planCreations(schema, ops, filledIn(schema, tree))
	if err != nil {
		return nil, err
	}
	var conflicts []Conflict
	working := tree.Clone()
	for i := range plan.ops {
		op := &plan.ops[i]
		before := len(conflicts)
		conflicts = appendStructuralOpConflict(conflicts, working, schema, *op)
		if len(conflicts) != before {
			continue
		}
		if op.Type == config.StructuralOpRename {
			if op.OldKey == op.NewKey {
				continue // Identity renames check their source without moving it.
			}
		}
		// Only entry-address changes affect later rename source checks. In
		// particular, creating an implicit ancestor must not invent a source.
		//exhaustive:ignore
		switch op.Type {
		case config.StructuralOpRename, config.StructuralOpCopyEntry:
			if err := applyStructuralOps(working, schema, []config.StructuralOp{*op}); err != nil {
				return nil, &unfitOperation{op: *op, cause: err, tree: working}
			}
		case config.StructuralOpDeleteEntry, config.StructuralOpDeleteContainer, config.StructuralOpDeleteList:
			if refuseUnaddressable(schema, op) != nil {
				continue // Logged. It removes nothing, and the commit refuses it.
			}
			if err := applyStructuralOps(working, schema, []config.StructuralOp{*op}); err != nil {
				return nil, &unfitOperation{op: *op, cause: err, tree: working}
			}
		}
	}
	return appendCreatedRenameConflicts(conflicts, tree, schema, ops, plan.createdRenames)
}

// appendCreatedRenameConflicts judges each rename of an entry this session
// created against committed state as the operations recorded before it leave
// it. A destination the session itself deleted or renamed away is free. One
// that is still there belongs to somebody else. tree is not changed, and the
// recorded operations bound the loop.
func appendCreatedRenameConflicts(conflicts []Conflict, tree *config.Tree, schema *config.Schema, ops []config.StructuralOp, renames []createdRename) ([]Conflict, error) {
	if len(renames) == 0 {
		return conflicts, nil
	}
	working := tree.Clone()
	next := 0
	for i := range ops {
		op := &ops[i]
		if next < len(renames) && renames[next].index == i {
			next++
			destination, err := structuralEntryTokens(schema, *op, op.NewKey)
			if err != nil {
				return nil, err
			}
			if walkPath(working, schema, destination) != nil {
				conflicts = append(conflicts, Conflict{
					Path: destination.String(), Type: ConflictStale, MyValue: op.PendingChange(schema).Summary(schema),
					OtherValue: "rename destination already exists",
				})
			}
		}
		if op.Type != config.StructuralOpCreateEntry && !movesEntry(*op) && !deletesNode(*op) {
			continue
		}
		if err := applyStructuralOps(working, schema, ops[i:i+1]); err != nil {
			continue // Its own check reports this operation; it frees no destination.
		}
	}
	return conflicts, nil
}

// rebaseCreatedMetadata moves only the creator's saved leaf ownership. Another
// session may have acquired the old materialization after the rename was
// recorded; its metadata and values must stay at that source.
func rebaseCreatedMetadata(meta *config.MetaTree, schema *config.Schema, op config.StructuralOp) error {
	source, err := structuralEntryTokens(schema, op, op.OldKey)
	if err != nil {
		return err
	}
	destination, err := structuralEntryTokens(schema, op, op.NewKey)
	if err != nil {
		return err
	}
	for _, entry := range meta.SessionEntries(schema, op.SessionKey()) {
		path, err := config.RebaseEditTokens(schema, entry.Path, source, destination)
		if err != nil {
			return err
		}
		if slices.Equal(path, entry.Path) {
			continue
		}
		oldParent := walkMetaReadOnly(meta, schema, entry.Path[:len(entry.Path)-1])
		if oldParent == nil {
			return fmt.Errorf("saved creation metadata path missing: %s", entry.Path)
		}
		oldParent.RemoveSessionEntry(entry.Path[len(entry.Path)-1], op.SessionKey())
		newParent := walkOrCreateMeta(meta, schema, path[:len(path)-1])
		newParent.SetEntry(path[len(path)-1], entry.Entry)
	}
	return nil
}

func creationHasOwner(schema *config.Schema, path string, owners []config.PendingChange) (bool, error) {
	entry, err := config.ResolveEditPath(schema, path)
	if err != nil {
		return false, err
	}
	for _, owner := range owners {
		for _, ownedPath := range owner.ConflictPaths() {
			ownerPath, err := config.ResolveEditPath(schema, ownedPath)
			if err != nil {
				return false, fmt.Errorf("resolve pending owner %s: %w", owner.SessionID, err)
			}
			if ownerPath.HasPrefix(entry) {
				return true, nil
			}
		}
	}
	return false, nil
}

// entryCreation reports the value-less set emitted only by create-entry.
func entryCreation(change config.PendingChange) bool {
	return change.Kind == config.PendingChangeSet && change.Value == "" && change.Member == ""
}

// creationChangesConflict resolves both ownership addresses before answering,
// including different-looking paths. Unknown schema paths cannot masquerade
// as independent edits and pass through a normal or forced commit.
func creationChangesConflict(schema *config.Schema, created, other config.PendingChange) (bool, error) {
	if !entryCreation(created) {
		created, other = other, created
	}
	entry, err := config.ResolveEditPath(schema, created.Path)
	if err != nil {
		return false, err
	}
	for _, path := range other.ConflictPaths() {
		target, err := config.ResolveEditPath(schema, path)
		if err != nil {
			return false, err
		}
		switch {
		case isEntryMove(other.Kind):
			if entry.HasPrefix(target) || target.HasPrefix(entry) {
				return true, nil
			}
		case other.Kind == config.PendingChangeDelete:
			if entry.HasPrefix(target) {
				return true, nil
			}
		case other.Kind == config.PendingChangeInsert:
			// It moves the entry and makes none. Its own commit asks whether the entry is there.
		case entry.Equal(target) && (other.Kind != created.Kind || other.Value != created.Value || other.Member != ""):
			return true, nil
		}
	}
	return false, nil
}
