// Design: docs/guide/config-editor.md -- load merge and replace
// Related: editor_commands.go -- the set, delete and toggle primitives a load applies
// Related: ../config/parser.go -- ParseAt, which parses a fragment at a context

package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ParseLoad parses load input for contextPath. At the root it takes either
// format a config file holds, hierarchical or set lines. At a context it takes
// a hierarchical body, checked against the context node's children
// (config.Parser.ParseAt); set lines name paths from the root, so a relative
// load refuses them rather than guess where they land.
func (e *Editor) ParseLoad(content string, contextPath []string) (*config.Tree, error) {
	if len(contextPath) == 0 {
		tree, _, err := parseConfigWithFormat(content, e.schema)
		if err != nil {
			return nil, loadParseRefusal(err)
		}
		return tree, nil
	}
	if config.DetectFormat(content) != config.FormatHierarchical {
		return nil, opererr.New("load: a relative load takes a hierarchical body",
			"Set lines name paths from the root; load them with absolute positioning.",
			"load terminal absolute merge")
	}
	tree, err := config.NewParser(e.schema).ParseAt(content, contextPath)
	if err != nil {
		return nil, loadParseRefusal(err)
	}
	return tree, nil
}

// loadParseRefusal adds the load context at its producer. Only the parser's
// own unary line and value wrappers are projected; an unknown or joined cause
// remains whole evidence of a complete refusal.
func loadParseRefusal(err error) *opererr.Error {
	var prefix textbuf.Buffer
	prefix.Str("load: ")
	inner := err
	if line, known := inner.(*config.LineError); known { //nolint:errorlint // Read this parser-owned wrapper, never the first child of a join.
		prefix.Str("line ").Int(int64(line.Line())).Str(": ")
		inner = line.Unwrap()
	}
	if value, known := inner.(*configyang.ValidationError); known { //nolint:errorlint // This exact value wrapper owns its displayed line and native refusal.
		if value.LineNumber > 0 {
			prefix.Str("line ").Int(int64(value.LineNumber)).Str(": ")
		}
		inner = value.Unwrap()
	}
	if native, known := inner.(*opererr.Error); known { //nolint:errorlint // A direct native cause carries every rendered refusal part.
		return opererr.Wrap(native.Unwrap(), prefix.Str(native.Problem()).String(), native.Why(), native.Fix())
	}
	return opererr.Wrap(err, "load: the configuration input could not be parsed",
		"The input was refused before any load was applied. Correct its syntax before loading it again.",
		"load terminal absolute replace")
}

// LoadMerge merges loaded, a parsed tree rooted at contextPath, into the
// configuration. Every leaf, leaf-list member, container, list entry and
// inactive marker it carries that the configuration does not already hold is
// applied through the editor's own primitives, so a session load records the
// same per-leaf change entries a typed `set` does and a file-mode load edits
// the same tree. Nothing outside contextPath changes.
// Not safe for concurrent use: the caller holds the editor.
func (e *Editor) LoadMerge(contextPath []string, loaded *config.Tree) error {
	return e.load(contextPath, loaded, false)
}

// LoadReplace makes the node at contextPath hold exactly loaded: what
// LoadMerge applies, plus a delete for every leaf, member, container, list and
// list entry the node holds and loaded omits, plus the moves that give each
// `ordered-by user` list the order of loaded. At the root the operator supplies
// the whole configuration, so the lines of the old one this build does not know
// go with the rest of it, and no commit warns of them.
// Not safe for concurrent use: the caller holds the editor.
func (e *Editor) LoadReplace(contextPath []string, loaded *config.Tree) error {
	if err := e.load(contextPath, loaded, true); err != nil {
		return err
	}
	if len(contextPath) == 0 {
		e.unknownLines = nil
	}
	return nil
}

// load applies loaded all or nothing. It snapshots the tree, the metadata and
// the dirty state first; a session load then stages every change-file write in
// memory under one lock (loadStaged) and writes the file once at the end. Any
// failure, a refused entry or an I/O error, restores the snapshot, so the
// candidate is exactly what it was and the error says so.
func (e *Editor) load(contextPath []string, loaded *config.Tree, replace bool) error {
	if loaded == nil {
		return fmt.Errorf("load: no configuration to load")
	}
	if !e.treeValid {
		return fmt.Errorf("load: the configuration did not parse, so there is no tree to load into")
	}
	tree := e.tree.Clone()
	var meta *config.MetaTree
	if e.meta != nil {
		meta = e.meta.Clone()
	}
	dirty, draftSaved := e.dirty.Load(), e.draftSaved

	err := e.loadStaged(contextPath, loaded, replace)
	if err == nil {
		return nil
	}
	e.tree, e.meta, e.draftSaved = tree, meta, draftSaved
	e.dirty.Store(dirty)
	return fmt.Errorf("load refused, candidate unchanged: %w", err)
}

// loadStaged runs loadApply. In a session it holds the write-through lock for
// the whole load and routes every step through a loadStage, which reads and
// parses the change file and the committed config once, lets every step edit
// that one parsed copy, then serializes and writes the change file once.
// Nothing reaches the disk before that single write, so a failure before it
// leaves the change file untouched.
func (e *Editor) loadStaged(contextPath []string, loaded *config.Tree, replace bool) error {
	if e.session == nil {
		return e.loadApply(contextPath, loaded, replace)
	}
	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return fmt.Errorf("write-through lock: %w", err)
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock on all paths
	guard.SetModifier(e.session.ID)
	// Before the stage exists: it refuses the writes that settling makes.
	if err := e.settleForEdit(guard); err != nil {
		return err
	}

	stage := &loadStage{guard: guard, changePath: ChangePath(e.originalPath, e.session.User)}
	e.loadStage = stage
	err = e.loadApply(contextPath, loaded, replace)
	e.loadStage = nil
	if err != nil {
		return err
	}
	return stage.flush(e.schema)
}

// loadApply checks the context against the schema before the first edit, so
// a refused context writes nothing, then walks loaded against the current tree.
func (e *Editor) loadApply(contextPath []string, loaded *config.Tree, replace bool) error {
	path := slices.Clip(slices.Clone(contextPath))
	if len(path) == 0 {
		return e.loadTree(path, e.tree, loaded, replace)
	}
	var tb textbuf.Buffer
	node := e.schema.LookupTokenPath(path)
	if node == nil {
		return fmt.Errorf("load: unknown context path: %s", tb.Join(path, " ").String())
	}
	// A load lands in a container or a list entry; every other kind is refused below.
	//exhaustive:ignore
	switch node.Kind() {
	case config.NodeContainer, config.NodeList:
	default:
		return fmt.Errorf("load: context %s is not a container or list entry", tb.Join(path, " ").String())
	}
	current := e.WalkPath(path)
	if current == nil && node.Kind() == config.NodeList {
		if err := e.CreateEntry(path); err != nil {
			return fmt.Errorf("load: create %s: %w", tb.Join(path, " ").String(), err)
		}
	}
	return e.loadTree(path, current, loaded, replace)
}

// loadTree applies the difference between current (nil when the node does not
// exist yet) and want at path. Recursion is bounded by the schema's nesting
// depth: each call descends one container or list entry of a parsed tree.
func (e *Editor) loadTree(path []string, current, want *config.Tree, replace bool) error {
	if current == nil {
		current = config.NewTree()
	}
	if replace {
		if err := e.loadDeletes(path, current, want); err != nil {
			return err
		}
	}
	if err := e.loadLeaves(path, current, want, replace); err != nil {
		return err
	}
	for _, name := range want.ContainerNames() {
		child := append(path, name) //nolint:gocritic // path is clipped, so append copies.
		if err := e.loadTree(slices.Clip(child), current.GetContainer(name), want.GetContainer(name), replace); err != nil {
			return err
		}
		if err := e.loadNodeState(child, current.GetContainer(name), want.GetContainer(name), replace); err != nil {
			return err
		}
	}
	for _, name := range want.ListNames() {
		have := current.GetList(name)
		node := e.loadedList(path, name)
		for _, loaded := range want.GetListOrdered(name) {
			key := loaded.Key
			entry := slices.Clip(slices.Concat(path, []string{name}, config.ListKeyTokens(node, key)))
			if have[key] == nil {
				if err := e.CreateEntry(entry); err != nil {
					return loadError(entry, err)
				}
			}
			if err := e.loadTree(entry, have[key], loaded.Value, replace); err != nil {
				return err
			}
			if err := e.loadNodeState(entry, have[key], loaded.Value, replace); err != nil {
				return err
			}
		}
		// A merge promises that the entries already there keep their places.
		if replace && node.UserOrdered {
			if err := e.loadOrder(path, name, node, current, want); err != nil {
				return err
			}
		}
	}
	return nil
}

// loadedList answers the schema of list name under path. A list of another node
// kind (config.InlineListNode) has a key of one word and an order that does not
// count, which is what the empty node says.
func (e *Editor) loadedList(path []string, name string) *config.ListNode {
	if parent := e.walkSchema(path); parent != nil {
		if list, ok := parent.Get(name).(*config.ListNode); ok {
			return list
		}
	}
	return &config.ListNode{}
}

// inAddress reports whether name is a key leaf that the address of the entry at
// path already gives: every one but the first. A load neither sets nor deletes
// it. The entry has it since its creation, and a line that sets it would name it
// twice. One that is spelled at its default and one that is left out are equal.
func (e *Editor) inAddress(path []string, name string) bool {
	list, ok := e.walkSchema(path).(*config.ListNode)
	if !ok {
		return false
	}
	return list.HasMultiLeafKey() && slices.Contains(list.KeyLeafNames()[1:], name)
}

// loadOrder moves the entries of list name under path to the order they have in
// want, with the function of the `insert` command, so a rollback is made of the
// changes an operator can type. It runs last, when the list holds exactly the
// entries of want: a created entry stands at its end by then.
//
// The largest group of entries that already stand in the right order among each
// other stays, and each other one goes directly behind the entry before it.
func (e *Editor) loadOrder(path []string, name string, node *config.ListNode, current, want *config.Tree) error {
	held := current.GetListOrdered(name)
	if len(held) == 0 {
		// current is the live node, except for one that this load made: that one
		// got its entries in the order of want.
		return nil
	}
	places := make(map[string]int, len(held))
	for i := range held {
		places[held[i].Key] = i
	}
	entries := want.GetListOrdered(name)
	order := make([]int, len(entries))
	for i := range entries {
		order[i] = places[entries[i].Key]
	}
	stays := longestAscending(order)
	for i := range entries {
		if stays[i] {
			continue
		}
		position, reference := config.InsertBefore, slices.Index(stays, true)
		if i > 0 {
			position, reference = config.InsertAfter, i-1
		}
		if err := e.InsertListEntry(path, name, entries[i].Key, position, entries[reference].Key); err != nil {
			return loadError(slices.Concat(path, []string{name}, config.ListKeyTokens(node, entries[i].Key)), err)
		}
	}
	return nil
}

// longestAscending marks the values of one longest ascending subsequence.
func longestAscending(values []int) []bool {
	// ends[n] is the index of the smallest value that ends an ascending
	// subsequence of n+1 values, and before the index of the value ahead of each.
	ends, before := make([]int, 0, len(values)), make([]int, len(values))
	for i, value := range values {
		length, _ := slices.BinarySearchFunc(ends, value, func(end, wanted int) int { return cmp.Compare(values[end], wanted) })
		before[i] = -1
		if length > 0 {
			before[i] = ends[length-1]
		}
		if length == len(ends) {
			ends = append(ends, i)
			continue
		}
		ends[length] = i
	}
	marked := make([]bool, len(values))
	if len(ends) == 0 {
		return marked
	}
	for i := ends[len(ends)-1]; i >= 0; i = before[i] {
		marked[i] = true
	}
	return marked
}

// loadLeaves sets each leaf and adds each leaf-list member want holds and
// current lacks, then applies the leaf inactive markers.
func (e *Editor) loadLeaves(path []string, current, want *config.Tree, replace bool) error {
	multi := want.MultiValueNames()
	for _, name := range want.Values() {
		if slices.Contains(multi, name) {
			continue // A leaf-list's members are applied below, one by one.
		}
		if e.inAddress(path, name) {
			continue
		}
		value, _ := want.Get(name)
		if have, ok := current.Get(name); ok && have == value {
			continue
		}
		if err := e.SetValue(path, name, value); err != nil {
			return loadError(append(slices.Clip(path), name), err)
		}
	}
	for _, name := range multi {
		// A merge with no members adds nothing to an existing list, but
		// must carry an explicit empty restriction into an absent leaf.
		if states := want.GetMultiValuesState(name); states != nil && len(states) == 0 {
			have := current.GetMultiValuesState(name)
			if have == nil {
				if err := e.setWholeLeafList(path, name, nil); err != nil {
					return loadError(append(slices.Clip(path), name), err)
				}
				continue
			}
			if !replace {
				continue
			}
		}
		if parent := e.walkSchema(path); parent != nil {
			switch node := parent.Get(name).(type) {
			case *config.MultiLeafNode:
				if err := e.SetValue(path, name, config.JoinLeafListMembers(want.GetSlice(name))); err != nil {
					return loadError(append(slices.Clip(path), name), err)
				}
				continue
			case *config.ValueOrArrayNode:
				if !replace {
					if !node.Ordered {
						break
					}
				}
				if err := e.loadWholeLeafList(path, name, node.Ordered, current, want, true); err != nil {
					return err
				}
				continue
			}
		}
		if node := e.bracketLeafList(path, name); node != nil {
			if err := e.loadWholeLeafList(path, name, node.Ordered, current, want, replace); err != nil {
				return err
			}
			continue
		}
		if !e.isValueOrArrayLeaf(path, name) {
			var tb textbuf.Buffer
			return fmt.Errorf("load: %s holds several values in a leaf kind load cannot apply member by member", tb.Join(path, " ").Byte(' ').Str(name).String())
		}
		have := current.GetMultiValues(name)
		for _, member := range want.GetMultiValues(name) {
			if slices.Contains(have, member) {
				continue
			}
			if err := e.SetValue(path, name, member); err != nil {
				return loadError(append(slices.Clip(path), name, member), err)
			}
		}
	}
	for _, name := range slices.Concat(want.Values(), multi) {
		if err := e.loadLeafState(path, name, current.IsLeafInactive(name), want.IsLeafInactive(name), replace); err != nil {
			return err
		}
	}
	return nil
}

// bracketLeafList answers the schema node when name under path is a
// bracket-syntax leaf-list (ze:syntax "bracket"), nil otherwise.
func (e *Editor) bracketLeafList(path []string, name string) *config.BracketLeafListNode {
	if e.schema == nil {
		return nil
	}
	parentSchema := e.walkSchema(path)
	if parentSchema == nil {
		return nil
	}
	node, _ := parentSchema.Get(name).(*config.BracketLeafListNode)
	return node
}

// loadWholeLeafList applies a whole leaf-list. The editor writes the
// kind whole (SetValue stores it as members plus the scalar mirror), so the
// load sets the list whole, then applies the member deactivation markers. A
// merge keeps the members the configuration holds, a deactivated one included,
// and appends the loaded ones it lacks; it never activates a member, as it
// never activates a leaf. A replace, and an ordered sequence whose repeats are
// meaningful, take the loaded members as they are; a replace also takes their
// markers, and drops a deactivated member the input does not hold.
func (e *Editor) loadWholeLeafList(path []string, name string, ordered bool, current, want *config.Tree, replace bool) error {
	where := append(slices.Clip(path), name)
	wantStates := want.GetMultiValuesState(name)
	members := memberValues(wantStates)
	// Compare members with members, deactivated ones included: the scalar
	// mirror names the active ones only, so an unchanged list holding a
	// deactivated member would read as changed and record a `set` the load
	// never made.
	changed := !slices.Equal(memberValues(current.GetMultiValuesState(name)), members)
	if !replace && !ordered {
		// The value is the active view: SetValue keeps the deactivated
		// members it does not name, so the merge appends to the active ones.
		merged := current.GetMultiValues(name)
		appended := false
		for _, member := range members {
			if present, _ := current.MultiValueMemberState(name, member); !present && !slices.Contains(merged, member) {
				merged = append(merged, member)
				appended = true
			}
		}
		members = merged
		changed = appended
	}
	if changed {
		if err := e.setWholeLeafList(path, name, members); err != nil {
			return loadError(where, err)
		}
	}
	return e.loadBracketMemberStates(path, name, current, wantStates, replace)
}

// setWholeLeafList preserves the input sequence as one assignment. Plain `set`
// keeps add-member semantics; an explicit load replacement owns the whole list.
func (e *Editor) setWholeLeafList(path []string, name string, members []string) error {
	parent := e.walkSchema(path)
	if parent == nil {
		return errPathNotFound
	}
	value := config.LeafListAssignment(parent.Get(name), members)
	if e.session != nil {
		return e.writeThroughSet(path, name, value, "")
	}
	if e.deltaTracking {
		return e.deltaSet(path, name, value, "")
	}
	target, err := e.walkOrCreate(path)
	if err != nil {
		return err
	}
	e.storeLeaf(target, path, name, value)
	e.dirty.Store(true)
	return nil
}

// memberValues answers the member values of states, in order.
func memberValues(states []config.MemberState) []string {
	values := make([]string, len(states))
	for i, state := range states {
		values[i] = state.Value
	}
	return values
}

// loadBracketMemberStates applies the deactivation markers of the loaded
// members, which the list value cannot carry. current is the configuration
// before the load.
func (e *Editor) loadBracketMemberStates(path []string, name string, current *config.Tree, wantStates []config.MemberState, replace bool) error {
	for _, state := range wantStates {
		_, wasInactive := current.MultiValueMemberState(name, state.Value)
		if state.Inactive && !wasInactive {
			if err := e.DeactivateLeafListValue(path, name, state.Value); err != nil {
				return loadError(append(slices.Clip(path), name, state.Value), err)
			}
		}
		if !replace || state.Inactive || !wasInactive {
			continue
		}
		if err := e.ActivateLeafListValue(path, name, state.Value); err != nil {
			return loadError(append(slices.Clip(path), name, state.Value), err)
		}
	}
	if !replace {
		return nil
	}
	for _, held := range current.GetMultiValuesState(name) {
		if !held.Inactive || slices.ContainsFunc(wantStates, func(s config.MemberState) bool { return s.Value == held.Value }) {
			continue
		}
		if err := e.deleteLeafListValue(path, name, held.Value); err != nil {
			return loadError(append(slices.Clip(path), name, held.Value), err)
		}
	}
	return nil
}

// loadLeafState deactivates a leaf loaded as inactive; a replace also
// activates a leaf loaded as active that the configuration holds inactive.
func (e *Editor) loadLeafState(path []string, name string, wasInactive, wantInactive, replace bool) error {
	if wasInactive == wantInactive {
		return nil
	}
	if wantInactive {
		return loadErrorIf(append(slices.Clip(path), name), e.DeactivateLeaf(path, name))
	}
	if !replace {
		return nil // A merge never clears a marker the input does not name.
	}
	return loadErrorIf(append(slices.Clip(path), name), e.ActivateLeaf(path, name))
}

// loadNodeState does for a container or list entry what loadLeafState does
// for a leaf.
func (e *Editor) loadNodeState(path []string, current, want *config.Tree, replace bool) error {
	wasInactive := current != nil && current.IsInactive()
	wantInactive := want.IsInactive()
	if wasInactive == wantInactive {
		return nil
	}
	if wantInactive {
		return loadErrorIf(path, e.DeactivatePath(path))
	}
	if !replace {
		return nil // A merge never clears a marker the input does not name.
	}
	return loadErrorIf(path, e.ActivatePath(path))
}

// loadDeletes removes what current holds at path and want omits: a leaf, a
// leaf-list member, a container, a whole list, or one list entry.
func (e *Editor) loadDeletes(path []string, current, want *config.Tree) error {
	multi := current.MultiValueNames()
	for _, name := range current.Values() {
		if slices.Contains(multi, name) {
			continue
		}
		if _, ok := want.Get(name); ok {
			continue
		}
		if e.inAddress(path, name) {
			continue
		}
		if err := e.DeleteValue(path, name); err != nil {
			return loadError(append(slices.Clip(path), name), err)
		}
	}
	for _, name := range multi {
		keep := want.GetMultiValues(name)
		whole := e.bracketLeafList(path, name) != nil || e.isValueOrArrayLeaf(path, name)
		if parent := e.walkSchema(path); parent != nil {
			if _, ok := parent.Get(name).(*config.MultiLeafNode); ok {
				whole = true
			}
		}
		if whole {
			// Written whole in this editor: loadBracketLeafList replaces it
			// when want holds members, deactivated ones included, and an
			// absent leaf-list is deleted whole.
			if want.GetMultiValuesState(name) == nil {
				if err := e.DeleteValue(path, name); err != nil {
					return loadError(append(slices.Clip(path), name), err)
				}
			}
			continue
		}
		for _, member := range current.GetMultiValues(name) {
			if slices.Contains(keep, member) {
				continue
			}
			if err := e.deleteLeafListValue(path, name, member); err != nil {
				return loadError(append(slices.Clip(path), name, member), err)
			}
		}
	}
	for _, name := range current.ContainerNames() {
		if want.GetContainer(name) != nil {
			continue
		}
		if err := e.DeleteContainer(path, name); err != nil {
			return loadError(append(slices.Clip(path), name), err)
		}
	}
	for _, name := range current.ListNames() {
		keep := want.GetList(name)
		if len(keep) == 0 {
			if err := e.DeleteList(path, name); err != nil {
				return loadError(append(slices.Clip(path), name), err)
			}
			continue
		}
		for _, key := range current.ListKeys(name) {
			if keep[key] != nil {
				continue
			}
			if err := e.DeleteListEntry(path, name, key); err != nil {
				return loadError(append(slices.Clip(path), name, key), err)
			}
		}
	}
	return nil
}

// loadError names the node a load step failed on.
func loadError(path []string, err error) error {
	var tb textbuf.Buffer
	return fmt.Errorf("load %s: %w", tb.Join(path, " ").String(), err)
}

// loadErrorIf is loadError for a step whose error may be nil.
func loadErrorIf(path []string, err error) error {
	if err == nil {
		return nil
	}
	return loadError(path, err)
}

// draftLock acquires the write-through lock, or answers the running load's
// stage, which already holds it: the store's lock is not re-entrant. It refuses
// an edit beside a commit that did not finish (settleForEdit). No lock is held
// after an error, which already says what the operator needs.
func (e *Editor) draftLock() (storage.WriteGuard, error) {
	if e.loadStage != nil {
		return e.loadStage, nil
	}
	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return nil, fmt.Errorf("write-through lock: %w", err)
	}
	if err := e.settleForEdit(guard); err != nil {
		if releaseErr := guard.Release(); releaseErr != nil {
			return nil, errors.Join(err, releaseErr)
		}
		return nil, err
	}
	return guard, nil
}

// probeTree answers a tree a write-through step may create a path in to prove
// the path valid. Outside a load that is a clone, so a refused path leaves the
// tree as it was. Inside a load it is the tree itself: a refused step fails
// the whole load, which restores its snapshot, and a clone per step would make
// the load's cost grow with the square of its size.
func (e *Editor) probeTree() *config.Tree {
	if e.loadStage != nil {
		return e.tree
	}
	return e.tree.Clone()
}

// errLoadStage refuses a guard operation a write-through step never makes
// while a load is staged, so a step that starts making one fails the load
// rather than reaching the disk behind the stage.
var errLoadStage = errors.New("not available while a load is staged")

// loadStage is the WriteGuard every write-through step of a session load
// uses. It holds the load's real guard and the session's change file, read and
// parsed on first use; every step edits that parsed copy in place
// (Editor.openChangeFile, Editor.writeChangeFile), and flush serializes and
// writes it once. It also reads the committed config once for every step's
// Previous value. A direct write through the guard is refused, so the flush is
// the load's only disk write.
// Not safe for concurrent use: one load owns it.
type loadStage struct {
	guard      storage.WriteGuard
	changePath string

	// opened is set once tree, meta and ops hold the parsed change file.
	opened bool
	tree   *config.Tree
	meta   *config.MetaTree
	ops    []config.StructuralOp
	// written is set once a step recorded an edit, so flush has a file to write.
	written bool

	// committedRead is set once committed and committedErr hold
	// readCommittedTreeFrom's answer: a committed config that does not read
	// or parse refuses every step that asks for it, as it refuses a step
	// outside a load.
	committedRead bool
	committed     *config.Tree
	committedErr  error

	// lists holds what recordListCreations found out about each list that holds
	// a move, by the address of the list. It stands while the steps only add
	// operations that keepEntries accepts.
	lists map[string]*listRecords
}

var _ storage.WriteGuard = (*loadStage)(nil)

// keepRecords keeps known, about the list at address, for the later steps. ops are
// the operations it was judged by, with the creation records it asked for.
func (s *loadStage) keepRecords(address string, known *listRecords, ops []config.StructuralOp) {
	if s.lists == nil {
		s.lists = make(map[string]*listRecords)
	}
	s.lists[address], s.ops = known, ops
}

// keepEntries reports whether after is before with operations added behind it, none
// of which removes, renames or copies an entry. A move is no such operation: every
// entry of its list was judged right before it (writeThroughInsertEntry), and the
// ones made later still go to the end. One look at the last operation of before is
// enough: a step that drops one shifts it.
func keepEntries(before, after []config.StructuralOp) bool {
	if len(after) < len(before) {
		return false
	}
	if last := len(before) - 1; last >= 0 {
		was, is := &before[last], &after[last]
		if was.Type != is.Type {
			return false
		}
		if was.ListName != is.ListName {
			return false
		}
		if was.OldKey != is.OldKey {
			return false
		}
		if was.NewKey != is.NewKey {
			return false
		}
		if !slices.Equal(was.ParentPath, is.ParentPath) {
			return false
		}
	}
	return !slices.ContainsFunc(after[len(before):], func(op config.StructuralOp) bool {
		return deletesNode(op) || movesEntry(op)
	})
}

// changeFile answers the staged change file, reading and parsing it on the
// first call. A change path other than the session's own is refused: a load
// edits one change file.
func (s *loadStage) changeFile(e *Editor, changePath string) (*config.Tree, *config.MetaTree, []config.StructuralOp, error) {
	if changePath != s.changePath {
		return nil, nil, nil, fmt.Errorf("change file %s: %w", changePath, errLoadStage)
	}
	if !s.opened {
		tree, meta, ops, err := e.readChangeFile(s.guard, changePath)
		if err != nil {
			return nil, nil, nil, err
		}
		s.tree, s.meta, s.ops, s.opened = tree, meta, ops, true
	}
	return s.tree, s.meta, s.ops, nil
}

// record keeps a step's edited change file until flush.
func (s *loadStage) record(changePath string, tree *config.Tree, meta *config.MetaTree, ops []config.StructuralOp) error {
	if changePath != s.changePath {
		return fmt.Errorf("change file %s: %w", changePath, errLoadStage)
	}
	if !keepEntries(s.ops, ops) {
		s.lists = nil
	}
	s.tree, s.meta, s.ops, s.written = tree, meta, ops, true
	return nil
}

// committedTree answers the committed config, read once per load.
func (s *loadStage) committedTree(e *Editor) (*config.Tree, error) {
	if !s.committedRead {
		s.committed, s.committedErr = e.readCommittedTreeFrom(s.guard)
		s.committedRead = true
	}
	return s.committed, s.committedErr
}

// flush serializes and writes the staged change file, if any step edited it.
func (s *loadStage) flush(schema *config.Schema) error {
	if !s.written {
		return nil
	}
	output, err := changeFileText(s.tree, s.meta, s.ops, schema, changeEditFix)
	if err != nil {
		return err
	}
	if err := s.guard.WriteFile(s.changePath, output, 0o600); err != nil {
		return fmt.Errorf("write-through write: %w", err)
	}
	return nil
}

// ReadFile reads through the real guard: the change file and the committed
// config are served parsed by changeFile and committedTree, never as bytes.
func (s *loadStage) ReadFile(name string) ([]byte, error) {
	return s.guard.ReadFile(name)
}

// WriteFile is refused; see errLoadStage.
func (s *loadStage) WriteFile(name string, _ []byte, _ fs.FileMode) error {
	return fmt.Errorf("write %s: %w", name, errLoadStage)
}

// Has answers through the real guard.
func (s *loadStage) Has(name string) bool {
	return s.guard.Has(name)
}

// Release is a no-op: loadStaged releases the real guard after the flush.
func (s *loadStage) Release() error { return nil }

// SetModifier is a no-op: loadStaged set the modifier on the real guard.
func (s *loadStage) SetModifier(string) {}

// SetRuntimeObserver forwards publication to the guard loadStaged releases.
func (s *loadStage) SetRuntimeObserver(owner storage.RuntimeSubscription, fn storage.RuntimeObserver) {
	s.guard.SetRuntimeObserver(owner, fn)
}

// Remove is refused; see errLoadStage.
func (s *loadStage) Remove(name string) error {
	return fmt.Errorf("remove %s: %w", name, errLoadStage)
}

// List is refused; see errLoadStage.
func (s *loadStage) List(name string) ([]string, error) {
	return nil, fmt.Errorf("list %s: %w", name, errLoadStage)
}

// WriteVersion is refused; see errLoadStage.
func (s *loadStage) WriteVersion(name string, _ []byte, _ time.Time) error {
	return fmt.Errorf("write version %s: %w", name, errLoadStage)
}

// ReadKey is refused; see errLoadStage.
func (s *loadStage) ReadKey(key string) ([]byte, error) {
	return nil, fmt.Errorf("read key %s: %w", key, errLoadStage)
}

// ListKeys is refused; see errLoadStage.
func (s *loadStage) ListKeys(prefix string) ([]string, error) {
	return nil, fmt.Errorf("list keys %s: %w", prefix, errLoadStage)
}

// WriteKey is refused; see errLoadStage.
func (s *loadStage) WriteKey(key string, _ []byte) error {
	return fmt.Errorf("write key %s: %w", key, errLoadStage)
}

// RemoveKey is refused; see errLoadStage.
func (s *loadStage) RemoveKey(key string) error {
	return fmt.Errorf("remove key %s: %w", key, errLoadStage)
}
