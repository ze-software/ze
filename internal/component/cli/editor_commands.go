// Design: docs/architecture/config/yang-config-design.md — config editor write operations
// Overview: editor.go — editor state and lifecycle
// Related: editor_change_base.go — what a recorded deletion was typed against
package cli

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/suggest"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	errTreeOrSchemaNotAvailable        = errors.New("tree or schema not available")
	errPathNotFound                    = errors.New("path not found")
	errEmptyPath                       = errors.New("empty path")
	errSchemaNotAvailable              = errors.New("schema not available")
	errNewKeyMustDiffer                = errors.New("new key must differ from current key")
	errSaveNotAllowedWithActiveSession = errors.New("Save() not allowed with active session; use CommitSession()")
	errNoSessionSet                    = errors.New("no session set")
	errSessionEntryHasNoPath           = errors.New("commit apply: session entry has no path")
)

// saveEditState saves the current working content to the .edit file.
func (e *Editor) saveEditState() error {
	if !e.dirty.Load() {
		return nil // Nothing to save
	}

	var tb textbuf.Buffer
	editPath := tb.Str(e.originalPath).Str(".edit").String()
	if err := e.writeFile(editPath, []byte(e.workingContent)); err != nil {
		return fmt.Errorf("failed to write edit file: %w", err)
	}
	return nil
}

// deleteEditFile removes the .edit file if it exists.
// MUST NOT be called while a WriteGuard is held: e.store.Remove re-acquires the
// store mutex and self-deadlocks. Use deleteEditFileGuard inside a guarded section.
func (e *Editor) deleteEditFile() {
	var tb textbuf.Buffer
	editPath := tb.Str(e.originalPath).Str(".edit").String()
	_ = e.removeFile(editPath) // Ignore error if doesn't exist
}

// deleteEditFileGuard removes the .edit file through an already-held write guard.
// CommitSession calls this while holding the store lock; routing the removal
// through the guard avoids the self-deadlock that e.store.Remove would cause.
func (e *Editor) deleteEditFileGuard(guard storage.WriteGuard) {
	var tb textbuf.Buffer
	editPath := tb.Str(e.originalPath).Str(".edit").String()
	guard.Remove(editPath) //nolint:errcheck // Best effort; ignore error if it doesn't exist
}

// walkOrCreate navigates the tree, creating containers along the way.
// Supports anonymous list entries (KeyDefault) for interactive editing.
// See walkOrCreateIn in editor_draft.go for the write-through variant
// that requires explicit list keys (used with full set-command paths).
func (e *Editor) walkOrCreate(path []string) (*config.Tree, error) {
	if e.tree == nil || e.schema == nil {
		return nil, errTreeOrSchemaNotAvailable
	}
	if len(path) == 0 {
		return e.tree, nil
	}
	// A refused ancestor key MUST leave even its parent containers untouched.
	// The probe runs the same creator checks as the actual walk below.
	if _, err := e.walkOrCreateIn(e.probeTree(), path); err != nil {
		return nil, err
	}

	currentTree := e.tree
	var currentSchema schemaGetter = e.schema

	i := 0
	for i < len(path) {
		name := path[i]
		schemaNode := currentSchema.Get(name)
		if schemaNode == nil {
			return nil, fmt.Errorf("unknown path element: %s", name)
		}

		switch n := schemaNode.(type) {
		case *config.ContainerNode:
			currentTree = currentTree.GetOrCreateContainer(name)
			currentSchema = n
			i++
		case *config.ListNode:
			// The codec reads the entry address (anonymous when the next
			// element is absent or a child of the list) and creates the
			// entry with its key leaves written.
			addr, err := config.ListPathStep(name, n, path[i+1:])
			if err != nil {
				return nil, err
			}
			currentTree, err = config.EnsureListEntry(currentTree, path[:i+1], n, addr)
			if err != nil {
				return nil, err
			}
			currentSchema = n
			i += 1 + addr.Tokens
		case *config.FlexNode:
			currentTree = currentTree.GetOrCreateContainer(name)
			currentSchema = n
			i++
		case *config.InlineListNode:
			// Inline lists use the same key navigation as regular lists.
			var key string
			var step int
			if i+1 >= len(path) || n.Get(path[i+1]) != nil {
				key = config.KeyDefault
				step = 1
			} else {
				key = path[i+1]
				step = 2
			}
			entries := currentTree.GetList(name)
			if entries == nil || entries[key] == nil {
				entry := config.NewTree()
				currentTree.AddListEntry(name, key, entry)
				currentTree = entry
			} else {
				currentTree = entries[key]
			}
			currentSchema = n
			i += step
		case *config.FreeformNode:
			if i+1 != len(path) {
				return nil, fmt.Errorf("freeform entry path continues past %s", name)
			}
			return currentTree.GetOrCreateContainer(name), nil
		case *config.LeafNode,
			*config.MultiLeafNode, *config.BracketLeafListNode, *config.ValueOrArrayNode:
			return nil, fmt.Errorf("cannot navigate into %s (leaf node)", name)
		}
	}

	return currentTree, nil
}

// CreateEntry creates an empty list entry at the given path.
// The path must end at a list entry (e.g., ["bgp", "peer", "london"]).
// If the entry already exists, this is a no-op.
func (e *Editor) CreateEntry(path []string) error {
	if e.session != nil {
		return e.writeThroughCreate(path)
	}
	if e.deltaTracking {
		return e.deltaCreate(path)
	}
	_, err := e.walkOrCreate(path)
	if err != nil {
		return err
	}
	e.dirty.Store(true)
	return nil
}

// SetValue sets a leaf value at the given path in the tree.
// Plain leaf-lists (ValueOrArrayNode) get JunOS add-member semantics: each
// set appends one member (idempotently); it never replaces the list. The
// member lands in the multi-value store — the store every serializer reads —
// not the scalar map, where it would be silently dropped.
// A path or key the schema does not hold is refused before anything is written.
// An ancestor key refusal carries the whole set command from the root, including
// the leaf and its displayed value, for callers that have no editor position.
func (e *Editor) SetValue(path []string, key, value string) error {
	err := e.setValue(path, key, value)
	refusal, ok := valueRefusal(err)
	if !ok || len(refusal.Segments()) > len(path) {
		return err
	}
	args := slices.Concat(path, []string{key})
	displayed := config.DisplayValueAtPath(e.schema, args, value)
	args = append(args, displayed)
	if displayed != value {
		return FramedKeyRefusal(err, cmdSet, nil, args, nil, len(args)-1)
	}
	return FramedKeyRefusal(err, cmdSet, nil, args, nil)
}

// setValue performs the write; SetValue frames any ancestor-key refusal for
// the direct REST, gRPC and gNMI clients before they receive it.
func (e *Editor) setValue(path []string, key, value string) error {
	if err := e.refuseUnknownSetting(path, key); err != nil {
		return err
	}
	if e.isValueOrArrayLeaf(path, key) {
		return e.setLeafListMember(path, key, value)
	}
	value = e.normalizeLeafValue(path, key, value)
	if node := e.bracketLeafList(path, key); node != nil {
		// One spelling for the list, the mirror's, so the metadata entry and
		// every replay of it read back the same members, a quoted one included.
		value = config.LeafListAssignment(node, config.SplitLeafListMembers(value))
	}
	value, stored, err := e.decodeSecretValue(path, key, value)
	if err != nil {
		return err
	}
	if e.session != nil {
		return e.writeThroughSet(path, key, value, stored)
	}
	if e.deltaTracking {
		return e.deltaSet(path, key, value, stored)
	}
	target, err := e.walkOrCreate(path)
	if err != nil {
		return err
	}
	e.storeLeaf(target, path, key, value)
	keepStoredSecret(target, key, stored)
	e.dirty.Store(true)
	return nil
}

// decodeSecretValue answers the key a client's value spells for the leaf key
// under path, as every config parser stores it: a $9$ text on a ze:sensitive
// leaf is decoded, and stored answers that text so the writers print it back
// byte for byte (keepStoredSecret); stored is empty for any other value. A
// client of SetValue (gNMI Set, a REST or gRPC config session, the web
// editor) may send the $9$ form it read back, and the daemon must never hand
// that text to a peer as the key.
func (e *Editor) decodeSecretValue(path []string, key, value string) (decoded, stored string, err error) {
	var leaf *config.LeafNode
	if e.schema != nil {
		if parentSchema := e.walkSchema(path); parentSchema != nil {
			leaf, _ = parentSchema.Get(key).(*config.LeafNode) // No LeafNode holds no secret.
		}
	}
	decoded, wasEncoded, err := config.DecodeSecretText(key, leaf, value)
	if err != nil {
		return "", "", err
	}
	if wasEncoded {
		return decoded, value, nil
	}
	return decoded, "", nil
}

// keepStoredSecret records stored as the $9$ text of the leaf key of target,
// which SetValue just wrote decoded; an empty stored is a value that was not
// sent in the $9$ form, and records nothing.
func keepStoredSecret(target *config.Tree, key, stored string) {
	if stored != "" {
		target.SetStoredSecret(key, stored)
	}
}

// storeLeaf writes value whole at key in target. A bracket leaf-list is the one
// value this editor writes for that kind, but the tree holds it as members plus
// a scalar mirror, so it goes in through SetLeafListMembers: Set alone would
// leave a first write with no members, and GetSlice and ToMap would then
// answer the joined text as one value. The value is the active view, so a
// member the operator deactivated and the value does not name is kept,
// deactivated. Every path that writes a whole leaf value from a session entry,
// a committed value or a recorded previous value goes through here.
// Flex values use a separate multi-value store on file replay; replacement
// clears those old members while keeping the leaf's comments and inactive state.
func (e *Editor) storeLeaf(target *config.Tree, path []string, key, value string) {
	if e.schema != nil {
		if parent := e.walkSchema(path); parent != nil {
			node := parent.Get(key)
			switch node.(type) {
			case *config.BracketLeafListNode, *config.ValueOrArrayNode, *config.MultiLeafNode:
				if config.RejectsEmptyList(node) {
					target.KeepEmptyList(key)
				}
				target.SetLeafListMembers(key, config.SplitLeafListMembers(value))
				return
			case *config.FlexNode:
				target.ReplaceFlexValue(key, value)
				return
			}
		}
	}
	target.Set(key, value)
}

// normalizeLeafValue rewrites the value into the one spelling the tree stores.
// The file parser and `set` already do this, through
// config.NormalizeLeafValue. Without it this editor is the one write path that
// stores an AS number as the operator spelled it. Every reader of local-as and
// peer-as downstream then reads a form it does not parse.
//
// A path with no schema leaf keeps the value as typed. The value is validated
// already, and there is no type here to normalize against.
func (e *Editor) normalizeLeafValue(path []string, key, value string) string {
	if e.schema == nil {
		return value
	}
	parentSchema := e.walkSchema(path)
	if parentSchema == nil {
		return value
	}
	leaf, ok := parentSchema.Get(key).(*config.LeafNode)
	if !ok {
		return value
	}
	return config.NormalizeLeafNodeValue(leaf, value)
}

// isValueOrArrayLeaf reports whether key under path is a plain leaf-list
// (ValueOrArrayNode). Bracket and multi-word leaf kinds keep scalar
// semantics.
func (e *Editor) isValueOrArrayLeaf(path []string, key string) bool {
	if e.schema == nil {
		return false
	}
	parentSchema := e.walkSchema(path)
	if parentSchema == nil {
		return false
	}
	_, ok := parentSchema.Get(key).(*config.ValueOrArrayNode)
	return ok
}

// normalizeLeafListMember answers member in the spelling the tree stores for
// the leaf-list key under path (config.NormalizeLeafListMember), so a set, a
// delete, an insert or a (de)activation that names a bare host finds its
// stored /32 or /128 member. A path with no schema keeps the member as typed.
func (e *Editor) normalizeLeafListMember(path []string, key, member string) string {
	if e.schema == nil {
		return member
	}
	parentSchema := e.walkSchema(path)
	if parentSchema == nil {
		return member
	}
	return config.NormalizeLeafListMember(parentSchema.Get(key), member)
}

// setLeafListMember adds one member to a leaf-list (add-member semantics).
func (e *Editor) setLeafListMember(path []string, key, member string) error {
	member = e.normalizeLeafListMember(path, key, member)
	// A blank member cannot be the Member field of a draft entry, where
	// the empty string identifies the whole leaf.
	if member == "" && e.rejectsEmptyList(path, key) {
		var members []string
		if target := walkPath(e.tree, e.schema, path); target != nil {
			members = target.GetMultiValues(key)
		}
		if !slices.Contains(members, member) {
			members = append(members, member)
		}
		return e.setWholeLeafList(path, key, members)
	}
	if e.session != nil {
		return e.writeThroughSetMember(path, key, member)
	}
	if e.deltaTracking {
		return e.deltaSetMember(path, key, member)
	}
	target, err := e.walkOrCreate(path)
	if err != nil {
		return err
	}
	target.AddMultiValueMember(key, member)
	e.dirty.Store(true)
	return nil
}

// deleteLeafListValue removes one member from a leaf-list (the inverse of
// add-member set). Returns an error if the member is not present.
func (e *Editor) deleteLeafListValue(path []string, leafListName, value string) error {
	value = e.normalizeLeafListMember(path, leafListName, value)
	if e.session != nil {
		if e.deleteRewritesWholeLeaf(path, leafListName, value) {
			return e.rewriteWholeLeaf(path, leafListName, func(t *config.Tree) error {
				t.RemoveMultiValueMember(leafListName, value)
				return nil
			})
		}
		return e.writeThroughDeleteMember(path, leafListName, value)
	}
	if e.deltaTracking {
		return e.deltaDeleteMember(path, leafListName, value)
	}
	target := walkPath(e.tree, e.schema, path)
	if target == nil {
		return errPathNotFound
	}
	e.keepMemberList(target, path, leafListName, value)
	if !target.RemoveMultiValueMember(leafListName, value) {
		return fmt.Errorf("%q not found in %s", value, leafListName)
	}
	e.dirty.Store(true)
	return nil
}

// keepMemberList restores the schema rule on a tree built by member edits.
// A failed or replayed delete of a missing member must not create a list.
func (e *Editor) keepMemberList(target *config.Tree, path []string, key, member string) {
	if !target.HasMultiValueMember(key, member) {
		return
	}
	if e.rejectsEmptyList(path, key) {
		target.KeepEmptyList(key)
	}
}

func (e *Editor) rejectsEmptyList(path []string, key string) bool {
	if e.schema == nil {
		return false
	}
	parent := e.walkSchema(path)
	return parent != nil && config.RejectsEmptyList(parent.Get(key))
}

// deleteRewritesWholeLeaf keeps a whole assignment when editing a replacement
// or emptying a restriction. A member delete alone cannot recreate a list
// added and emptied in one session. Inactive members need a member delete
// because whole assignments preserve them.
func (e *Editor) deleteRewritesWholeLeaf(path []string, key, member string) bool {
	target := walkPath(e.tree, e.schema, path)
	if target == nil {
		return false
	}
	present, inactive := target.MultiValueMemberState(key, member)
	if !present {
		return false
	}
	if inactive {
		return false
	}
	if e.sessionSetsWholeLeaf(path, key) {
		return true
	}
	return e.rejectsEmptyList(path, key) && len(target.GetMultiValuesState(key)) == 1
}

// DeleteValue removes a leaf value at the given path in the tree.
func (e *Editor) DeleteValue(path []string, key string) error {
	if e.session != nil {
		return e.writeThroughDelete(path, key)
	}
	if e.deltaTracking {
		return e.deltaDelete(path, key)
	}
	target := e.WalkPath(path)
	if target == nil {
		return errPathNotFound
	}
	target.Delete(key)
	e.dirty.Store(true)
	return nil
}

// DeleteContainer removes a container at the given path in the tree.
func (e *Editor) DeleteContainer(path []string, name string) error {
	if e.session != nil {
		return e.writeThroughDeleteContainer(path, name)
	}
	if e.deltaTracking {
		return e.deltaDeleteNamed(path, name, config.StructuralOpDeleteContainer, (*config.Tree).DeleteContainer)
	}
	var target *config.Tree
	if len(path) == 0 {
		target = e.tree
	} else {
		target = e.WalkPath(path)
	}
	if target == nil {
		return errPathNotFound
	}
	target.DeleteContainer(name)
	e.dirty.Store(true)
	return nil
}

// DeleteByPath deletes the element at the given absolute path using schema awareness.
// It determines whether the target is a leaf, container, or list entry and calls
// the appropriate delete method.
func (e *Editor) DeleteByPath(fullPath []string) error {
	if len(fullPath) == 0 {
		return errEmptyPath
	}
	if e.schema == nil {
		return errSchemaNotAvailable
	}

	// A path that ends at a list entry's address deletes that entry. The
	// codec's target walk reads the address, so a multi-leaf key's full
	// address (`fe80::b interface zbl0`) names one entry, and a key leaf
	// given twice is refused.
	entryTarget, isEntry, err := config.WalkListEntryPath(e.schema, fullPath)
	if err != nil {
		return err
	}
	if isEntry && entryTarget.End == len(fullPath) {
		return e.DeleteListEntry(entryTarget.ParentPath, entryTarget.ListName, entryTarget.Address.Key)
	}

	// Leaf-list member: path ends `<leaf-list> <member>` — delete one member,
	// of a plain or a bracket leaf-list alike, active or deactivated.
	if len(fullPath) >= 2 {
		memberParent := fullPath[:len(fullPath)-2]
		leafName := fullPath[len(fullPath)-2]
		if e.isValueOrArrayLeaf(memberParent, leafName) {
			return e.deleteLeafListValue(memberParent, leafName, fullPath[len(fullPath)-1])
		}
		if e.bracketLeafList(memberParent, leafName) != nil {
			return e.deleteLeafListValue(memberParent, leafName, fullPath[len(fullPath)-1])
		}
	}

	// Every delete below records the path as given: a path the schema cannot
	// resolve (a value typed after a single-value leaf, an unknown name) would
	// sit in the change file where no review, discard or commit can address it.
	if err := e.refuseUnresolvableDelete(fullPath); err != nil {
		return err
	}

	// Not a list entry: resolve the target node from schema so session mode
	// preserves container deletes as structural ops instead of misrecording them
	// as leaf deletes.
	target := fullPath[len(fullPath)-1]
	parentPath := fullPath[:len(fullPath)-1]
	parentSchema := e.walkSchema(parentPath)
	if parentSchema != nil {
		switch parentSchema.Get(target).(type) {
		case *config.LeafNode, *config.FreeformNode,
			*config.MultiLeafNode, *config.BracketLeafListNode, *config.ValueOrArrayNode:
			return e.DeleteValue(parentPath, target)
		case *config.ContainerNode, *config.FlexNode:
			return e.DeleteContainer(parentPath, target)
		case *config.ListNode, *config.InlineListNode:
			return e.DeleteList(parentPath, target)
		}
	}

	if err := e.DeleteValue(parentPath, target); err != nil {
		if errC := e.DeleteContainer(parentPath, target); errC != nil {
			return fmt.Errorf("not found: %s", textbuf.Join(fullPath, " "))
		}
	}
	return nil
}

// walkSchema walks the schema tree along the given path, returning the schema node
// at the end of the path (or nil if any element is not found or not navigable).
func (e *Editor) walkSchema(path []string) schemaGetter {
	var current schemaGetter = e.schema
	for i := 0; i < len(path); i++ {
		name := path[i]
		node := current.Get(name)
		if node == nil {
			return nil
		}
		switch n := node.(type) {
		case *config.ContainerNode:
			current = n
		case *config.ListNode:
			current = n
			i += config.ListAddressLen(n, path[i+1:])
		case *config.FlexNode:
			current = n
		case *config.InlineListNode:
			current = n
			if i+1 < len(path) && n.Get(path[i+1]) == nil {
				i++
			}
		case *config.FreeformNode:
			if i+1 != len(path) {
				return nil
			}
			return freeformSettings{}
		case *config.LeafNode,
			*config.MultiLeafNode, *config.BracketLeafListNode, *config.ValueOrArrayNode:
			return nil // Can't navigate into leaf nodes
		}
	}
	return current
}

// freeformSettings lets the editor apply a parsed freeform entry through its
// ordinary per-leaf transaction and metadata machinery. The enclosing schema
// explicitly permits any entry name at this level.
type freeformSettings struct{}

func (freeformSettings) Get(string) config.Node { return config.Leaf(config.TypeString) }

// refuseUnknownSetting refuses a SetValue whose path or key the schema does not
// hold, or whose last word is a list or a plain container. Every surface
// reaches SetValue (the SSH editor validates first; web, REST, gRPC, gNMI and
// load do not), and a name the schema lacks would be written to the change file
// that no parser can then read back, so every later edit and commit of that
// user would refuse. A presence container, a one-line list entry
// (InlineListNode), a flex container, and a freeform block keep accepting
// values. An editor with no schema has nothing to check against and accepts the
// name, as it always has. A freeform block takes any word, so nothing under one
// is refused.
func (e *Editor) refuseUnknownSetting(path []string, key string) error {
	if e.schema == nil {
		return nil
	}
	var current schemaGetter = e.schema
	words := append(slices.Clip(path), key)
	for i := 0; i < len(words); i++ {
		name := words[i]
		node := current.Get(name)
		if node == nil {
			return unknownSettingError(words[:i], name, current)
		}
		if i == len(words)-1 {
			switch n := node.(type) {
			case *config.ListNode:
				return listTakesNoValueError(words, n)
			case *config.ContainerNode:
				if !n.Presence {
					return containerTakesNoValueError(words)
				}
			}
			return nil
		}
		switch n := node.(type) {
		case *config.ContainerNode:
			current = n
		case *config.ListNode:
			current = n
			i += config.ListAddressLen(n, words[i+1:len(words)-1])
		case *config.FlexNode:
			current = n
		case *config.InlineListNode:
			current = n
			if i+1 < len(words)-1 && n.Get(words[i+1]) == nil {
				i++
			}
		case *config.FreeformNode:
			return nil // A freeform block takes any word.
		case *config.LeafNode, *config.MultiLeafNode, *config.BracketLeafListNode, *config.ValueOrArrayNode:
			return unknownSettingError(words[:i+1], words[i+1], nil)
		}
	}
	return nil
}

// unknownSettingError is the refusal for name under parent, a level of the
// configuration that does not define it. It names the place and the word,
// says why the change cannot be kept, and gives the closest valid command or
// the names the level accepts.
func unknownSettingError(parent []string, name string, level schemaGetter) error {
	return unknownNameError(cmdSet, "a commit could never apply it", parent, name, level)
}

// listTakesNoValueError refuses a set whose last word is a list.
func listTakesNoValueError(words []string, list *config.ListNode) error {
	pathText := textbuf.Join(words, " ")
	keyLabel := list.FirstKeyLeafName()
	if keyLabel == "" {
		return opererr.New(
			pathText+" is a list, so it takes no value",
			"each entry is a block, and a value is set on a setting of the entry",
			"set "+pathText+" <setting> <value>",
		)
	}
	return opererr.New(
		pathText+" is a list, so it takes no value",
		"each entry has a key, and a value is set on a setting of the entry",
		"set "+pathText+" <"+keyLabel+"> <setting> <value>",
	)
}

// containerTakesNoValueError refuses a set whose last word is a plain
// (non-presence) container.
func containerTakesNoValueError(words []string) error {
	pathText := textbuf.Join(words, " ")
	return opererr.New(
		pathText+" is a container, so it takes no value",
		"a container holds settings, and a value is set on one of them",
		"set "+pathText+" <setting> <value>",
	)
}

// unknownNameError is the refusal of verb for name under parent, a level of
// the configuration that does not define it. consequence says what keeping the
// command would mean. A `set` suggestion shows what follows the name; any
// other verb names the node alone.
func unknownNameError(verb, consequence string, parent []string, name string, level schemaGetter) error {
	var b textbuf.Buffer
	b.Str(verb).Str(" refused: ")
	if len(parent) == 0 {
		b.Str("the configuration")
	} else {
		b.Join(parent, " ")
	}
	b.Str(" has no setting named ").Str(name).Str(".\n")
	b.Str("The configuration schema does not define it, so ").Str(consequence).Str(".\n")
	lister, ok := level.(interface{ Children() []string })
	if !ok {
		b.Str("Nothing can be set under ").Join(parent, " ").Str(": it is a single value.")
		return errors.New(b.String())
	}
	known := lister.Children()
	if closest := suggest.Command(name, known); closest != "" {
		b.Str("Did you mean:\n  ").Str(verb).Byte(' ')
		if len(parent) != 0 {
			b.Join(parent, " ").Byte(' ')
		}
		b.Str(closest)
		if verb == cmdSet {
			switch level.Get(closest).(type) {
			case *config.LeafNode, *config.MultiLeafNode, *config.BracketLeafListNode, *config.ValueOrArrayNode:
				b.Str(" <value>")
			default:
				b.Str(" ...") // A block: its own settings follow the name.
			}
		}
		return errors.New(b.String())
	}
	b.Str("The names it accepts are: ").Join(known, ", ").Byte('.')
	return errors.New(b.String())
}

// refuseUnresolvableDelete refuses a delete path the schema cannot resolve,
// before any mutator runs. The resolver is the one review, discard and commit
// read recorded paths with (config.CanonicalEditPath), so a path it accepts
// here stays addressable there. The refusal names the deepest level the path
// reaches and the word that level does not hold.
func (e *Editor) refuseUnresolvableDelete(fullPath []string) error {
	_, resolveErr := config.CanonicalEditPath(e.schema, fullPath)
	if resolveErr == nil {
		return nil
	}
	reached := 0
	var level config.Node
	for reached < len(fullPath) {
		node := e.schema.LookupTokenPath(fullPath[:reached+1])
		if node == nil {
			break
		}
		level = node
		reached++
	}
	if reached == len(fullPath) {
		// The schema walk reaches the end, so the resolver refused the
		// address itself (a list key it cannot read): its reason is the answer.
		return fmt.Errorf("delete refused: %s: %w", textbuf.Join(fullPath, " "), resolveErr)
	}
	parent, name := fullPath[:reached], fullPath[reached]
	if level == nil {
		return unknownNameError(cmdDelete, deleteNothingNamed, parent, name, e.schema)
	}
	holder, isLevel := level.(config.ChildProvider)
	if !isLevel {
		var b textbuf.Buffer
		b.Str("delete refused: ").Join(parent, " ").Str(" is a single value, so nothing named ").
			Str(name).Str(" lies under it.\n")
		b.Str("To delete the value, name the setting without it:\n  delete ").Join(parent, " ")
		return errors.New(b.String())
	}
	return unknownNameError(cmdDelete, deleteNothingNamed, parent, name, holder)
}

// deleteNothingNamed is what a delete of a name the schema lacks would mean.
const deleteNothingNamed = "there is nothing by that name to delete"

// ListEntryCreateTarget reports whether fullPath addresses a keyed list entry
// to create directly (`set <list> <key>` or a multi-leaf-key address), and
// returns its target and address tokens. A path ending at a keyless list, or
// at a list's own key leaf keyword with no value (`set ospf redistribute source`),
// returns ok=false so callers refuse it as a missing key rather than creating
// an entry named after the key leaf. An invalid multi-leaf address returns an error.
func (e *Editor) ListEntryCreateTarget(fullPath []string) (entry config.ListEntryTarget, address []string, ok bool, err error) {
	entry, endsAtEntry, err := config.WalkListEntryPath(e.schema, fullPath)
	if err != nil {
		return entry, nil, false, err
	}
	if !endsAtEntry {
		return entry, nil, false, nil
	}
	if entry.End != len(fullPath) {
		return entry, nil, false, nil
	}
	if entry.Node.KeyName == "" {
		return entry, nil, false, nil
	}
	if e.isListKeyLeafPath(fullPath) {
		return entry, nil, false, nil
	}
	return entry, fullPath[len(entry.ParentPath)+1:], true, nil
}

// IsListKeyLeafPath reports whether the last two path elements are a list name
// and its first key leaf keyword. Uses the config schema which flattens choice/case.
func (e *Editor) IsListKeyLeafPath(path []string) bool {
	return e.isListKeyLeafPath(path)
}

// isListKeyLeafPath checks if the last two path elements are a list name
// and its first key leaf keyword. Uses the config schema which flattens choice/case.
func (e *Editor) isListKeyLeafPath(path []string) bool {
	if e.schema == nil || len(path) < 2 {
		return false
	}
	keyLeafName := path[len(path)-1]
	listName := path[len(path)-2]

	// Walk the schema to the parent of the list, skipping list keys.
	var current schemaGetter = e.schema
	for i := 0; i < len(path)-2; i++ {
		name := path[i]
		node := current.Get(name)
		if node == nil {
			return false
		}
		switch n := node.(type) {
		case *config.ContainerNode:
			current = n
		case *config.ListNode:
			current = n
			i += config.ListAddressLen(n, path[i+1:len(path)-2])
		case *config.FlexNode:
			current = n
		default:
			return false
		}
	}

	node := current.Get(listName)
	listNode, ok := node.(*config.ListNode)
	if !ok {
		return false
	}
	// The entry is written under its FIRST key leaf: `set <list> peer X`
	// creates entry X. The other key leaves of a multi-leaf key are
	// addressed as pairs after it, never named on their own here.
	return listNode.FirstKeyLeafName() == keyLeafName
}

// EnsureListEntry creates the list entry an address names if it does not
// already exist; address is the entry's address as path tokens (the first
// key value, then `name value` for each other key leaf it names).
func (e *Editor) EnsureListEntry(parentPath []string, listName string, address []string) error {
	return e.ensureListEntry(parentPath, listName, address)
}

// ensureListEntry creates the list entry an address names if it does not
// already exist; address is the entry's address as path tokens (the first
// key value, then `name value` for each other key leaf it names). Validates
// the first value against the list's YANG key type and each pair against
// its own leaf, and creates the entry through the codec's one creator, so
// its key leaves are written.
func (e *Editor) ensureListEntry(parentPath []string, listName string, address []string) error {
	if len(address) == 0 {
		return fmt.Errorf("missing key for %s", listName)
	}
	addr := config.ListAddress{Key: address[0], First: address[0], Tokens: 1}
	listPath := append(append([]string{}, parentPath...), listName)
	var listNode *config.ListNode
	if e.schema != nil {
		listNode = e.resolveListNode(parentPath, listName)
		if listNode != nil {
			// A repeat is stored under a generated key, which a typed key
			// leaf refuses as typed. The address names an entry the tree
			// holds, so there is nothing to create, as for any entry that
			// exists (walkOrCreateChange reaches it the same way).
			if e.holdsRepeat(parentPath, listName, listNode, address) {
				return nil
			}
			if err := config.ValidateListKey(listNode, listPath, address[0]); err != nil {
				return fmt.Errorf("invalid %s key %q: %w", listName, address[0], err)
			}
			parsed, err := config.ParseListAddress(listName, listNode, address)
			if err != nil {
				return err
			}
			addr = parsed
		}
	}
	if addr.Tokens != len(address) {
		return fmt.Errorf("invalid key for %s: %s is not a key leaf of %s", listName, address[addr.Tokens], listName)
	}
	fullPath := make([]string, 0, len(parentPath)+1+len(address))
	fullPath = append(fullPath, parentPath...)
	fullPath = append(fullPath, listName)
	fullPath = append(fullPath, address...)
	if e.session != nil {
		return e.writeThroughCreate(fullPath)
	}
	if e.deltaTracking {
		return e.deltaCreate(fullPath)
	}
	target, err := e.walkOrCreate(parentPath)
	if err != nil {
		return err
	}
	if target.GetList(listName)[addr.Key] != nil {
		return nil
	}
	if _, err := config.EnsureListEntry(target, listPath, listNode, addr); err != nil {
		return err
	}
	e.dirty.Store(true)
	return nil
}

// holdsRepeat reports whether address, typed after listName under
// parentPath, names a repeat the working tree holds: an entry stored under a
// generated key (config.Tree.AddListEntry, repeatIn).
func (e *Editor) holdsRepeat(parentPath []string, listName string, listNode *config.ListNode, address []string) bool {
	if e.tree == nil {
		return false
	}
	holder := e.tree
	if len(parentPath) > 0 {
		holder = walkPath(e.tree, e.schema, parentPath)
	}
	addr, err := config.ParseListAddress(listName, listNode, address)
	// refuse-by-default: guards ensureListEntry -- an address that does not parse names no repeat, and the checks after the call refuse it with their own message
	if err != nil {
		return false
	}
	if addr.Tokens != len(address) {
		return false
	}
	_, isRepeat := repeatIn(holder, listName, addr.Key)
	return isRepeat
}

// resolveListNode walks the config schema to find the ListNode for the given
// parent path and list name, skipping list keys along the way.
func (e *Editor) resolveListNode(parentPath []string, listName string) *config.ListNode {
	var current schemaGetter = e.schema
	for i := 0; i < len(parentPath); i++ {
		node := current.Get(parentPath[i])
		if node == nil {
			return nil
		}
		switch n := node.(type) {
		case *config.ContainerNode:
			current = n
		case *config.ListNode:
			current = n
			i += config.ListAddressLen(n, parentPath[i+1:])
		case *config.FlexNode:
			current = n
		default:
			return nil
		}
	}
	node := current.Get(listName)
	listNode, ok := node.(*config.ListNode)
	if !ok {
		return nil
	}
	return listNode
}

// DeleteListEntry removes a list entry at the given path in the tree.
func (e *Editor) DeleteListEntry(path []string, listName, key string) error {
	if e.session != nil {
		return e.writeThroughDeleteListEntry(path, listName, key)
	}
	if e.deltaTracking {
		return e.deltaDeleteListEntry(path, listName, key)
	}
	var target *config.Tree
	if len(path) == 0 {
		target = e.tree
	} else {
		target = e.WalkPath(path)
	}
	if target == nil {
		return errPathNotFound
	}
	target.RemoveListEntry(listName, key)
	e.dirty.Store(true)
	return nil
}

// writeThroughDeleteListEntry records a list-entry deletion as a structural op
// in the per-user change file and removes the entry from the in-memory tree.
// The session's assignments and member operations below the entry go with it.
func (e *Editor) writeThroughDeleteListEntry(parentPath []string, listName, key string) error {
	guard, err := e.draftLock()
	if err != nil {
		return err
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock on all paths
	guard.SetModifier(e.session.ID)

	// The parent is found before the change file is touched, so a refused
	// delete records nothing.
	target := e.sessionDeleteParent(parentPath)
	if target == nil {
		return errPathNotFound
	}

	changePath := ChangePath(e.originalPath, e.session.User)
	changeTree, changeMeta, changeOps, err := e.openChangeFile(guard, changePath)
	if err != nil {
		return err
	}

	base, err := e.deletionBase()
	if err != nil {
		return err
	}
	op := config.StructuralOp{
		Type:       config.StructuralOpDeleteEntry,
		User:       e.session.User,
		Source:     e.session.Origin,
		Time:       e.session.StartTime,
		ParentPath: parentPath,
		ListName:   listName,
		OldKey:     key,
		Base:       base,
	}
	changeOps, err = dropDeletedMemberOps(e.schema, changeOps, op)
	if err != nil {
		return err
	}
	changeOps = append(changeOps, op)

	var changeTarget *config.Tree
	if len(parentPath) == 0 {
		changeTarget = changeTree
	} else {
		changeTarget = walkPath(changeTree, e.schema, parentPath)
	}
	if changeTarget != nil {
		changeTarget.RemoveListEntry(listName, key)
	}

	e.dropDeletedAssignments(changeMeta, op)
	if err := e.restoreOtherAssignments(changeTree, changeMeta, op); err != nil {
		return err
	}

	if err := e.writeChangeFile(guard, changePath, changeTree, changeMeta, changeOps); err != nil {
		return err
	}
	target.RemoveListEntry(listName, key)
	e.dropDeletedAssignments(e.meta, op)

	e.dirty.Store(true)
	e.draftSaved = false
	return nil
}

// sessionDeleteParent answers the working-tree node a session delete removes
// a child of: the root for an empty path, or nil when the session's tree holds
// nothing at the path.
func (e *Editor) sessionDeleteParent(parentPath []string) *config.Tree {
	if len(parentPath) == 0 {
		return e.tree
	}
	return e.WalkPath(parentPath)
}

// writeThroughDeleteContainer records a container deletion as a structural op
// in the per-user change file and removes the container from the in-memory tree.
func (e *Editor) writeThroughDeleteContainer(parentPath []string, containerName string) error {
	return e.writeThroughDeleteNamed(parentPath, containerName, config.StructuralOpDeleteContainer, (*config.Tree).DeleteContainer)
}

// DeleteList removes an entire list (all entries) at the given path.
func (e *Editor) DeleteList(path []string, name string) error {
	if e.session != nil {
		return e.writeThroughDeleteNamed(path, name, config.StructuralOpDeleteList, (*config.Tree).DeleteList)
	}
	if e.deltaTracking {
		return e.deltaDeleteNamed(path, name, config.StructuralOpDeleteList, (*config.Tree).DeleteList)
	}
	var target *config.Tree
	if len(path) == 0 {
		target = e.tree
	} else {
		target = e.WalkPath(path)
	}
	if target == nil {
		return errPathNotFound
	}
	target.DeleteList(name)
	e.dirty.Store(true)
	return nil
}

// writeThroughDeleteNamed records a named-child deletion (container or list)
// as a structural op in the per-user change file and removes the child from
// the in-memory tree. The session's assignments and member operations below the
// child go with it.
func (e *Editor) writeThroughDeleteNamed(parentPath []string, name string, opType config.StructuralOpType, remove func(*config.Tree, string)) error {
	guard, err := e.draftLock()
	if err != nil {
		return err
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock on all paths
	guard.SetModifier(e.session.ID)

	// The parent is found before the change file is touched, so a refused
	// delete records nothing.
	target := e.sessionDeleteParent(parentPath)
	if target == nil {
		return errPathNotFound
	}

	changePath := ChangePath(e.originalPath, e.session.User)
	changeTree, changeMeta, changeOps, err := e.openChangeFile(guard, changePath)
	if err != nil {
		return err
	}

	base, err := e.deletionBase()
	if err != nil {
		return err
	}
	op := config.StructuralOp{
		Type:       opType,
		User:       e.session.User,
		Source:     e.session.Origin,
		Time:       e.session.StartTime,
		ParentPath: parentPath,
		ListName:   name,
		Base:       base,
	}
	changeOps, err = dropDeletedMemberOps(e.schema, changeOps, op)
	if err != nil {
		return err
	}
	changeOps = append(changeOps, op)

	var changeTarget *config.Tree
	if len(parentPath) == 0 {
		changeTarget = changeTree
	} else {
		changeTarget = walkPath(changeTree, e.schema, parentPath)
	}
	if changeTarget != nil {
		remove(changeTarget, name)
	}

	e.dropDeletedAssignments(changeMeta, op)
	if err := e.restoreOtherAssignments(changeTree, changeMeta, op); err != nil {
		return err
	}

	if err := e.writeChangeFile(guard, changePath, changeTree, changeMeta, changeOps); err != nil {
		return err
	}
	remove(target, name)
	e.dropDeletedAssignments(e.meta, op)

	e.dirty.Store(true)
	e.draftSaved = false
	return nil
}

// RenameListEntry renames a list entry key at the given path.
// The parentPath navigates to the tree containing the list; dst is the
// destination address as tokens. A rename changes only the first key value:
// the other key leaves of a multi-leaf key carry over, and a destination
// that changes one, or equals the source, is refused here, before either
// mode changes anything (listEntryDestination).
// In session mode, the rename is recorded as a structural op in the per-user
// change file and the in-memory tree/meta are updated immediately.
func (e *Editor) RenameListEntry(parentPath []string, listName, oldKey string, dst []string) error {
	newKey, err := e.listEntryDestination("rename", parentPath, listName, oldKey, dst)
	if err != nil {
		return err
	}
	if e.session != nil {
		return e.writeThroughRename(parentPath, listName, oldKey, newKey)
	}
	if e.deltaTracking {
		return e.deltaRename(parentPath, listName, oldKey, newKey)
	}
	var target *config.Tree
	if len(parentPath) == 0 {
		target = e.tree
	} else {
		target = e.WalkPath(parentPath)
	}
	if target == nil {
		return errPathNotFound
	}
	if err := target.RenameListEntry(listName, oldKey, newKey); err != nil {
		return err
	}
	e.dirty.Store(true)
	return nil
}

// CopyListEntry clones a list entry under a new key at the given path.
// The parentPath navigates to the tree containing the list. A destination that
// exists is refused in both modes: copy never overwrites.
// In session mode the copy is one copy-entry structural op in the per-user
// change file, applied before leaf edits, and the in-memory tree takes the
// copy at once. dst is the destination address as tokens; the rule of
// RenameListEntry applies: only the first key value may change.
func (e *Editor) CopyListEntry(parentPath []string, listName, srcKey string, dst []string) error {
	dstKey, err := e.listEntryDestination("copy", parentPath, listName, srcKey, dst)
	if err != nil {
		return err
	}
	if e.session != nil {
		return e.writeThroughCopy(parentPath, listName, srcKey, dstKey)
	}
	if e.deltaTracking {
		return e.deltaCopy(parentPath, listName, srcKey, dstKey)
	}
	var target *config.Tree
	if len(parentPath) == 0 {
		target = e.tree
	} else {
		target = e.WalkPath(parentPath)
	}
	if target == nil {
		return errPathNotFound
	}
	if err := target.CopyListEntry(listName, srcKey, dstKey); err != nil {
		return err
	}
	e.dirty.Store(true)
	return nil
}

// InsertListEntry moves the entry stored under key directly before or after
// the entry stored under ref, in the list listName under parentPath: position
// is config.InsertBefore or config.InsertAfter. Only the order of the list
// changes.
//
// A session records the move (writeThroughInsertEntry). A delta editor rebuilds
// the configuration from what it recorded and does not record a move, so it
// refuses one before anything changes: held in the tree alone, the move would be
// lost at the commit.
func (e *Editor) InsertListEntry(parentPath []string, listName, key, position, ref string) error {
	if e.session != nil {
		return e.writeThroughInsertEntry(parentPath, listName, key, position, ref)
	}
	if e.deltaTracking {
		return e.insertNotRecorded(parentPath, listName, key, position, ref)
	}
	target := e.tree
	if len(parentPath) > 0 {
		target = e.WalkPath(parentPath)
	}
	if target == nil {
		return errPathNotFound
	}
	if err := target.InsertListEntry(listName, key, position, ref); err != nil {
		return err
	}
	e.dirty.Store(true)
	return nil
}

// insertNotRecorded refuses a list entry move in a delta editor, which only an API
// session has (EnableDeltaTracking). The terminal and web editors do record a move,
// so the fix is the line to type there. It is written behind `top`, because nobody
// knows the position of that editor.
func (e *Editor) insertNotRecorded(parentPath []string, listName, key, position, ref string) error {
	words := func(entry string) []string { return []string{entry} }
	if node := e.resolveListNode(parentPath, listName); node != nil {
		words = func(entry string) []string { return config.ListKeyTokens(node, entry) }
	}
	fix := FixCommand{Verb: cmdInsert, Args: slices.Concat(
		parentPath, []string{listName}, words(key), []string{position}, words(ref))}
	return opererr.New(
		"insert refused: an API session cannot move an entry of "+listName+".",
		"An API session commits the changes it recorded, and it does not record a move, so the new order would be lost. "+
			"The list keeps its order. To move the entry, type the line below in the configuration editor, "+
			"in the terminal or in the browser, and commit there.",
		cmdTop+" "+FrameFix(fix, nil))
}

// listEntryDestination returns the key a rename or copy of the entry under
// oldKey moves it to, by the codec's first-value-only rule. A list the
// schema does not resolve takes a one-token destination as the key.
func (e *Editor) listEntryDestination(verb string, parentPath []string, listName, oldKey string, dst []string) (string, error) {
	if len(dst) == 0 {
		return "", fmt.Errorf("%s refused: no destination key for %s", verb, listName)
	}
	var listNode *config.ListNode
	if e.schema != nil {
		listNode = e.resolveListNode(parentPath, listName)
	}
	if listNode == nil {
		if len(dst) != 1 {
			return "", fmt.Errorf("%s refused: %s is not a list the schema knows, so its key is one word", verb, listName)
		}
		if dst[0] == oldKey {
			return "", errNewKeyMustDiffer
		}
		return dst[0], nil
	}
	// The key leaves of a repeat carried over from the key it was written
	// under, never from its generated storage key.
	holder := e.tree
	if len(parentPath) > 0 {
		holder = e.WalkPath(parentPath)
	}
	if holder == nil {
		return "", errPathNotFound
	}
	writtenKey := holder.ListEntryKey(listName, oldKey)
	return config.ListEntryDestination(verb, parentPath, listName, listNode, oldKey, writtenKey, dst)
}

// InsertLeafListValue inserts a value into a leaf-list at the specified position.
// path navigates to the container holding the leaf-list. leafListName is the
// leaf-list field name. position is first/last/before/after, ref is the
// reference value for before/after.
func (e *Editor) InsertLeafListValue(path []string, leafListName, value, position, ref string) error {
	value = e.normalizeLeafListMember(path, leafListName, value)
	ref = e.normalizeLeafListMember(path, leafListName, ref)
	if _, err := e.walkOrCreateIn(e.probeTree(), path); err != nil {
		return err
	}
	if e.session != nil {
		if e.sessionSetsWholeLeaf(path, leafListName) {
			return e.rewriteWholeLeaf(path, leafListName, func(t *config.Tree) error {
				return t.InsertMultiValue(leafListName, value, position, ref)
			})
		}
		return e.writeThroughMemberOp(path, config.StructuralOpInsertMember, leafListName, value, position, ref)
	}
	if e.deltaTracking {
		return e.deltaInsertMember(path, leafListName, value, position, ref)
	}
	var target *config.Tree
	if len(path) == 0 {
		target = e.tree
	} else {
		target = e.WalkPath(path)
	}
	if target == nil {
		return errPathNotFound
	}
	if err := target.InsertMultiValue(leafListName, value, position, ref); err != nil {
		return err
	}
	e.dirty.Store(true)
	return nil
}

// DeactivateLeafListValue marks a leaf-list member deactivated (out-of-band).
func (e *Editor) DeactivateLeafListValue(path []string, leafListName, value string) error {
	value = e.normalizeLeafListMember(path, leafListName, value)
	if _, err := e.walkOrCreateIn(e.probeTree(), path); err != nil {
		return err
	}
	if e.session != nil {
		return e.writeThroughMemberOp(path, config.StructuralOpDeactivateMember, leafListName, value, "", "")
	}
	if e.deltaTracking {
		return e.deltaMemberOp(path, config.StructuralOpDeactivateMember, leafListName, value, "", "")
	}
	var target *config.Tree
	if len(path) == 0 {
		target = e.tree
	} else {
		target = e.WalkPath(path)
	}
	if target == nil {
		return errPathNotFound
	}
	if err := target.DeactivateMultiValue(leafListName, value); err != nil {
		return err
	}
	e.dirty.Store(true)
	return nil
}

// ActivateLeafListValue clears a leaf-list member's deactivation marker.
func (e *Editor) ActivateLeafListValue(path []string, leafListName, value string) error {
	value = e.normalizeLeafListMember(path, leafListName, value)
	if _, err := e.walkOrCreateIn(e.probeTree(), path); err != nil {
		return err
	}
	if e.session != nil {
		return e.writeThroughMemberOp(path, config.StructuralOpActivateMember, leafListName, value, "", "")
	}
	if e.deltaTracking {
		return e.deltaMemberOp(path, config.StructuralOpActivateMember, leafListName, value, "", "")
	}
	var target *config.Tree
	if len(path) == 0 {
		target = e.tree
	} else {
		target = e.WalkPath(path)
	}
	if target == nil {
		return errPathNotFound
	}
	if err := target.ActivateMultiValue(leafListName, value); err != nil {
		return err
	}
	e.dirty.Store(true)
	return nil
}

// Sentinel errors returned by the leaf and path deactivation helpers.
// Callers (the CLI verb, the TUI command) use errors.Is to distinguish
// "no change" from real failures so they can decide whether to surface
// or swallow the result.
var (
	ErrLeafAlreadyInactive = errors.New("leaf already inactive")
	ErrLeafNotInactive     = errors.New("leaf is not inactive")
	ErrPathAlreadyInactive = errors.New("path already inactive")
	ErrPathNotInactive     = errors.New("path is not inactive")
	ErrPathNotFound        = errors.New("path not found")
)

// DeactivateLeaf marks a leaf inactive on the tree at parentPath. The
// leaf value (if any) is preserved verbatim; PruneInactive removes the
// entry at apply time so consumers see it as absent. Permissive on
// absent leaves -- pre-marking before set is allowed, matching the
// Tree.SetLeafInactive contract; this is what lets a leaf with a YANG
// default be deactivated without a prior explicit set.
//
// Returns ErrLeafAlreadyInactive (wrapped) when the leaf is already
// marked, so callers can use errors.Is for idempotent flows.
func (e *Editor) DeactivateLeaf(parentPath []string, leafName string) error {
	target := e.tree
	if len(parentPath) > 0 {
		target = e.WalkPath(parentPath)
	}
	if target == nil {
		return fmt.Errorf("%w: %s", ErrPathNotFound, textbuf.Join(parentPath, " "))
	}
	if target.IsLeafInactive(leafName) {
		return fmt.Errorf("%w: %q", ErrLeafAlreadyInactive, leafName)
	}
	if e.session != nil {
		return e.writeThroughToggle(config.StructuralOpDeactivateLeaf, parentPath, leafName)
	}
	if e.deltaTracking {
		return e.deltaToggle(config.StructuralOpDeactivateLeaf, parentPath, leafName)
	}
	target.SetLeafInactive(leafName, true)
	e.dirty.Store(true)
	return nil
}

// ActivateLeaf clears the inactive marker on a leaf at parentPath.
// Returns ErrLeafNotInactive (wrapped) when the leaf is already active.
func (e *Editor) ActivateLeaf(parentPath []string, leafName string) error {
	target := e.tree
	if len(parentPath) > 0 {
		target = e.WalkPath(parentPath)
	}
	if target == nil {
		return fmt.Errorf("%w: %s", ErrPathNotFound, textbuf.Join(parentPath, " "))
	}
	if !target.IsLeafInactive(leafName) {
		return fmt.Errorf("%w: %q", ErrLeafNotInactive, leafName)
	}
	if e.session != nil {
		return e.writeThroughToggle(config.StructuralOpActivateLeaf, parentPath, leafName)
	}
	if e.deltaTracking {
		return e.deltaToggle(config.StructuralOpActivateLeaf, parentPath, leafName)
	}
	target.ClearLeafInactive(leafName)
	e.dirty.Store(true)
	return nil
}

// DeactivatePath sets the inactive flag on
// the container or list entry at path. Strict on path resolution: it
// rejects non-existent paths rather than silently materializing them
// (which is what plain SetValue + walkOrCreate would do).
//
// Returns ErrPathNotFound when the path does not resolve in the tree,
// and ErrPathAlreadyInactive (wrapped) when the inactive flag is
// already set, so callers can use errors.Is for idempotent flows.
func (e *Editor) DeactivatePath(path []string) error {
	target := e.WalkPath(path)
	if target == nil {
		return fmt.Errorf("%w: %s", ErrPathNotFound, textbuf.Join(path, " "))
	}
	flagParent := presenceFlagParent(e.tree, e.schema, path)
	alreadyInactive := target.IsInactive()
	if flagParent != nil {
		if !flagParent.IsLeafInactive(path[len(path)-1]) {
			alreadyInactive = false
		}
	}
	if alreadyInactive {
		return fmt.Errorf("%w: %s", ErrPathAlreadyInactive, textbuf.Join(path, " "))
	}
	if e.session != nil {
		return e.writeThroughPathToggle(config.StructuralOpDeactivatePath, path)
	}
	if e.deltaTracking {
		return e.deltaPathToggle(config.StructuralOpDeactivatePath, path)
	}
	target.SetInactive(true)
	if flagParent != nil {
		flagParent.SetLeafInactive(path[len(path)-1], true)
	}
	e.dirty.Store(true)
	return nil
}

// ActivatePath clears the inactive flag on the container or list entry
// at path. Strict on path resolution.
//
// Returns ErrPathNotFound or ErrPathNotInactive (wrapped) for the
// idempotent / mistyped-path cases.
func (e *Editor) ActivatePath(path []string) error {
	target := e.WalkPath(path)
	if target == nil {
		return fmt.Errorf("%w: %s", ErrPathNotFound, textbuf.Join(path, " "))
	}
	flagParent := presenceFlagParent(e.tree, e.schema, path)
	alreadyActive := !target.IsInactive()
	if flagParent != nil {
		if flagParent.IsLeafInactive(path[len(path)-1]) {
			alreadyActive = false
		}
	}
	if alreadyActive {
		return fmt.Errorf("%w: %s", ErrPathNotInactive, textbuf.Join(path, " "))
	}
	if e.session != nil {
		return e.writeThroughPathToggle(config.StructuralOpActivatePath, path)
	}
	if e.deltaTracking {
		return e.deltaPathToggle(config.StructuralOpActivatePath, path)
	}
	target.SetInactive(false)
	if flagParent != nil {
		flagParent.SetLeafInactive(path[len(path)-1], false)
	}
	e.dirty.Store(true)
	return nil
}

// presenceFlagParent answers the optional value carrier beside a presence block.
// A whole-path activation MUST toggle both carriers without deleting either
// assignment or its metadata; applyToggleOp MUST preserve that rule on replay.
// DeactivatePath, ActivatePath and applyToggleOp MUST resolve the actual block
// target before querying this optional value alias.
func presenceFlagParent(tree *config.Tree, schema *config.Schema, path []string) *config.Tree {
	if len(path) == 0 {
		return nil
	}
	container, ok := schema.LookupTokenPath(path).(*config.ContainerNode)
	// refuse-by-default: guards DeactivatePath -- nil means this found target has no presence alias; DeactivatePath owns missing-target refusal.
	if !ok {
		return nil
	}
	if !container.Presence {
		return nil
	}
	parent := walkPath(tree, schema, path[:len(path)-1])
	if parent == nil {
		return nil
	}
	// refuse-by-default: guards DeactivatePath -- a present block need not have a scalar alias; DeactivatePath refuses an absent target before this lookup.
	if _, present := parent.Get(path[len(path)-1]); !present {
		return nil
	}
	return parent
}

// resolveListTarget returns the list entry a rename or copy names, read from
// the front of tokens by the codec's one target walk, which the web form and
// the web terminal call too; verb names the operation in a refusal. The
// returned End is where the source address ends, so the caller reads `to`
// and the destination from there. An entry of a keyless list, or under one,
// is refused.
func (e *Editor) resolveListTarget(verb string, tokens []string) (config.ListEntryTarget, error) {
	if e.schema == nil {
		return config.ListEntryTarget{}, errSchemaNotAvailable
	}
	return config.ResolveListEntryTarget(e.schema, verb, tokens)
}

// Save commits changes: creates backup of original, writes serialized tree.
// Returns an error when a session is active -- use CommitSession() instead.
// Returns an error when the source holds lines this build does not know, which
// the write would drop: only a forced commit writes without them (save).
// A versioned stored source MUST have its owning SetCommitWriter callback;
// Save refuses before backup or writes when the callback is absent.
//
// It returns the advisory warnings the commit produced, which today is one line
// for each weak password it hashed and one for the unknown lines a forced
// commit left out (commitContent). The save SUCCEEDED whenever
// the error is nil, warnings or not, so a caller displays them and MUST NOT
// treat one as a failure.
func (e *Editor) Save() ([]string, error) {
	return e.save(false)
}

// save is Save. dropUnknown is the operator's acceptance that the write leaves
// out the lines this build does not know.
func (e *Editor) save(dropUnknown bool) ([]string, error) {
	if e.session != nil {
		return nil, errSaveNotAllowedWithActiveSession
	}
	if e.baseline != baselineRequired {
		return nil, errCreationNeedsSession
	}

	// stdin-sourced editor ("-"): emit the working config to the stdout sink
	// instead of writing a file. Emit even when unchanged so the command stays a
	// well-formed pipeline stage; no backup, no store write, no reload.
	if e.stdoutSink != nil {
		content, warnings, err := e.commitContent(dropUnknown)
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(e.stdoutSink, content); err != nil {
			return nil, fmt.Errorf("failed to write config to stdout: %w", err)
		}
		return warnings, nil
	}

	if !e.dirty.Load() {
		return nil, nil
	}
	if err := e.checkSaveAuthority(); err != nil {
		return nil, err
	}

	content, warnings, err := e.commitContent(dropUnknown)
	if err != nil {
		return nil, err
	}

	if e.commitWriter != nil {
		if err := e.commitWriter([]byte(e.originalContent), []byte(content)); err != nil {
			return nil, err
		}
		if err := e.MarkCommittedContent(content); err != nil {
			warnings = append(warnings, err.Error())
		}
		return warnings, nil
	}
	if e.looseFile {
		current, err := e.readFile(e.originalPath)
		if err != nil {
			return nil, err
		}
		if string(current) != e.originalContent {
			return nil, fmt.Errorf("config %s changed externally; reload before committing", e.originalPath)
		}
	}

	// Create backup of original
	if err := e.createBackup(e.originalContent, nil); err != nil {
		return nil, fmt.Errorf("failed to create backup: %w", err)
	}

	// Write serialized tree (or raw text fallback) to original path
	if err := e.writeFile(e.originalPath, []byte(content)); err != nil {
		return nil, fmt.Errorf("failed to write config: %w", err)
	}

	if err := e.MarkCommittedContent(content); err != nil {
		warnings = append(warnings, err.Error())
	}

	return warnings, nil
}

// StageCandidate writes the current working config as a timestamped candidate.
// It does not update the editor's committed state; callers do that only after
// the daemon promotes the candidate.
//
// The third result carries the same advisory warnings as Save: the candidate is
// staged whatever they say.
//
// Like Save, it refuses while the source holds lines this build does not know.
func (e *Editor) StageCandidate(stamp time.Time) (string, string, []string, error) {
	return e.stageCandidate(stamp, false)
}

// stageCandidate is StageCandidate, with the acceptance save takes.
func (e *Editor) stageCandidate(stamp time.Time, dropUnknown bool) (string, string, []string, error) {
	if e.session != nil {
		return "", "", nil, errSaveNotAllowedWithActiveSession
	}
	if e.baseline != baselineRequired {
		return "", "", nil, errCreationNeedsSession
	}
	content, warnings, err := e.commitContent(dropUnknown)
	if err != nil {
		return "", "", nil, err
	}
	stampStr, err := storage.WriteCandidateVersion(e.store, e.originalPath, []byte(content), stamp)
	if err != nil {
		return "", "", nil, fmt.Errorf("failed to write candidate: %w", err)
	}
	return content, stampStr, warnings, nil
}

// MarkCommittedContent updates editor state after the daemon has promoted a
// candidate, or after a file-mode commit wrote the file. The commit has landed
// either way: the error names what the session cleanup could not do, the
// discard a forced commit owes the users it overrode among it, and the caller
// MUST report it as a warning on the success, never as a failed commit.
func (e *Editor) MarkCommittedContent(content string) error {
	cleanupErr := e.cleanupCommittedSession()
	e.markCommitted()
	e.originalContent = content
	e.workingContent = content
	e.unknownLines = nil // The committed text was written from the tree.
	if e.schema != nil {
		if tree, meta, err := parseConfigWithFormat(content, e.schema); err == nil {
			e.tree = tree
			e.meta = meta
			e.treeValid = true
		} else {
			e.treeValid = false
		}
	}
	e.dirty.Store(false)
	if e.deltaTracking {
		e.resetDeltaState()
	}
	e.deleteEditFile()
	return cleanupErr
}

// commitContent serializes the working config and returns it with the advisory
// warnings the transform produced. The warnings are the weakness verdicts on the
// passwords it just hashed: the hash is already in the tree when they are read,
// so they never stop the content being returned or written.
//
// It refuses when the source holds lines this build does not know, unless
// dropUnknown says the operator accepts to lose them. Every write of a
// non-session editor takes its content from here.
func (e *Editor) commitContent(dropUnknown bool) (string, []string, error) {
	var warnings []string
	if refusal := e.unknownLinesRefusal(); refusal != nil {
		if !dropUnknown {
			return "", nil, refusal
		}
		warnings = append(warnings, e.unknownLinesLeftOut())
	}

	// Hash any plaintext-password siblings of ze:bcrypt leaves before
	// serialization. Mirrors the commit-time hashing done in CommitSession.
	if e.treeValid && e.tree != nil && e.schema != nil {
		if err := config.RejectMaskedEdit(e.tree, e.schema); err != nil {
			return "", nil, err
		}
		hashed, err := e.applyPasswordHashing(e.tree)
		if err != nil {
			return "", nil, fmt.Errorf("hash password: %w", err)
		}
		warnings = append(warnings, config.PasswordWeaknessWarnings(hashed)...)
	}
	return e.stampedWorkingContent(), warnings, nil
}

// Discard reverts working content, tree, and metadata to original state.
func (e *Editor) Discard() error {
	e.workingContent = e.originalContent
	e.dirty.Store(false)

	// Re-parse original content into tree and metadata, as it was opened: a
	// strict parse refuses a line this build does not know, and the tree would
	// then keep the edits this discards.
	if e.schema != nil {
		tree, meta, unknown, err := parseEditingLines(e.originalContent, e.schema)
		if err == nil {
			e.tree = tree
			e.meta = meta
			e.unknownLines = unknown
			e.treeValid = true
		}
	}

	// Delete edit file on discard.
	e.deleteEditFile()
	if e.deltaTracking {
		e.resetDeltaState()
	}

	return nil
}
