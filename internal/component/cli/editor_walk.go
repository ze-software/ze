// Design: docs/architecture/config/yang-config-design.md — schema-aware tree/meta walking
// Overview: editor_draft.go — write-through draft protocol (uses walking for navigation)
// Related: editor_commit.go — commit, discard and discard session (uses walking for value lookup)

package cli

import (
	"fmt"

	"github.com/ze-software/ze/internal/component/config"
)

// walkOrCreateIn is like walkOrCreate but operates on an arbitrary tree (not e.tree).
func (e *Editor) walkOrCreateIn(tree *config.Tree, path []string) (*config.Tree, error) {
	return walkOrCreateTree(tree, e.schema, path)
}

// walkOrCreateChange is walkOrCreateIn for the session's change tree, which
// holds only what the session changed. A path that names a repeat the working
// tree holds (an entry stored under a generated key, config.Tree.AddListEntry)
// files the entry in the change tree as that repeat: under the same storage
// key, with the key it was written under recorded. The change file then opens
// the entry with its record line (config.SerializeChangeFile), so the file
// reads back, and a list whose key type refuses the generated key's spelling
// takes the edit as any other list does.
func (e *Editor) walkOrCreateChange(changeTree *config.Tree, path []string) (*config.Tree, error) {
	return walkOrCreateTreeLike(changeTree, e.tree, e.schema, path)
}

// walkOrCreateTree is shared by editor writes and structural creation replay.
// Both MUST resolve the same schema token path, including multi-key list entries.
func walkOrCreateTree(tree *config.Tree, schema *config.Schema, path []string) (*config.Tree, error) {
	return walkOrCreateTreeLike(tree, nil, schema, path)
}

// repeatIn answers the key the entry of list name stored under storageKey in
// like was written under, when like holds that entry as a repeat. ok is false
// for a nil like, for a key like does not hold, and for an entry stored under
// the key it was written under.
func repeatIn(like *config.Tree, name, storageKey string) (written string, ok bool) {
	if like == nil {
		return "", false
	}
	if like.GetList(name)[storageKey] == nil {
		return "", false
	}
	written = like.ListEntryKey(name, storageKey)
	if written == storageKey {
		return "", false
	}
	return written, true
}

// walkOrCreateTreeLike walks path in tree, creating what is absent. like is
// the tree whose repeats tree mirrors, walked beside it through containers
// and list entries, or nil when tree mirrors none: a list entry like holds as
// a repeat is filed in tree as that repeat, and every other entry is created
// by the one creator, which judges a typed key.
func walkOrCreateTreeLike(tree, like *config.Tree, schema *config.Schema, path []string) (*config.Tree, error) {
	if tree == nil {
		return nil, errTreeOrSchemaNotAvailable
	}
	if schema == nil {
		return nil, errTreeOrSchemaNotAvailable
	}
	if len(path) == 0 {
		return tree, nil
	}

	currentTree := tree
	var currentSchema schemaGetter = schema

	i := 0
	for i < len(path) {
		name := path[i]
		// Only a container and a list entry carry like down; every other
		// step leaves it, so a later list is never read in the wrong tree.
		above := like
		like = nil
		schemaNode := currentSchema.Get(name)
		if schemaNode == nil {
			return nil, fmt.Errorf("unknown path element: %s", name)
		}

		if container, ok := schemaNode.(*config.ContainerNode); ok {
			child := currentTree.GetOrCreateContainer(name)
			currentTree = child
			currentSchema = container
			if above != nil {
				like = above.GetContainer(name)
			}
			i++
			continue
		}

		if listNode, ok := schemaNode.(*config.ListNode); ok {
			// The codec reads the entry address (anonymous when the next
			// element is absent or a child of the list) and creates the
			// entry with its key leaves written.
			addr, err := config.ListPathStep(name, listNode, path[i+1:])
			if err != nil {
				return nil, err
			}
			if written, isRepeat := repeatIn(above, name, addr.Key); isRepeat {
				currentTree = currentTree.EnsureListRepeat(name, addr.Key, written)
			} else {
				currentTree, err = config.EnsureListEntry(currentTree, path[:i+1], listNode, addr)
				if err != nil {
					return nil, err
				}
			}
			if above != nil {
				like = above.GetList(name)[addr.Key]
			}
			currentSchema = listNode
			i += 1 + addr.Tokens
			continue
		}

		if flexNode, ok := schemaNode.(*config.FlexNode); ok {
			child := currentTree.GetOrCreateContainer(name)
			currentTree = child
			currentSchema = flexNode
			i++
			continue
		}
		if _, ok := schemaNode.(*config.FreeformNode); ok {
			if i+1 != len(path) {
				return nil, fmt.Errorf("freeform entry path continues past %s", name)
			}
			return currentTree.GetOrCreateContainer(name), nil
		}

		if ilNode, ok := schemaNode.(*config.InlineListNode); ok {
			// Inline lists use the same key navigation as regular lists.
			var key string
			var step int
			if i+1 >= len(path) || ilNode.Get(path[i+1]) != nil {
				key = config.KeyDefault
				step = 1
			} else {
				key = path[i+1]
				step = 2
			}
			entries := currentTree.GetList(name)
			if entries == nil {
				entries = make(map[string]*config.Tree)
			}
			entry := entries[key]
			if entry == nil {
				entry = config.NewTree()
				currentTree.AddListEntry(name, key, entry)
			}
			currentTree = entry
			currentSchema = ilNode
			i += step
			continue
		}

		return nil, fmt.Errorf("unexpected schema node type at %s", name)
	}

	return currentTree, nil
}

// walkOrCreateMeta walks the MetaTree path using schema to distinguish containers
// from list entries. List names map to containers; list keys map to list entries.
// This matches the setparser pattern (GetOrCreateContainer for list name,
// GetOrCreateListEntry for key) and the serializer's metaListEntry reader.
func walkOrCreateMeta(meta *config.MetaTree, schema *config.Schema, path []string) *config.MetaTree {
	current := meta
	var currentSchema schemaGetter = schema

	i := 0
	for i < len(path) {
		name := path[i]
		schemaNode := currentSchema.Get(name)
		if schemaNode == nil {
			// Unknown path element: treat as container (best-effort fallback).
			current = current.GetOrCreateContainer(name)
			i++
			continue
		}

		switch n := schemaNode.(type) {
		case *config.ContainerNode:
			current = current.GetOrCreateContainer(name)
			currentSchema = n
			i++
		case *config.ListNode:
			// List name -> container, then the entry address -> list entry,
			// read by the codec as walkOrCreateIn reads it (KeyDefault for an
			// anonymous entry). Every caller walks the tree with
			// walkOrCreateIn first, which refuses an address the codec
			// refuses, so the error branch keeps the first word only so as
			// never to lose metadata.
			listContainer := current.GetOrCreateContainer(name)
			addr, err := config.ListPathStep(name, n, path[i+1:])
			if err != nil {
				addr = config.ListAddress{Key: path[i+1], Tokens: 1}
			}
			current = listContainer.GetOrCreateListEntry(addr.Key)
			currentSchema = n
			i += 1 + addr.Tokens
		case *config.FlexNode:
			current = current.GetOrCreateContainer(name)
			currentSchema = n
			i++
		case *config.InlineListNode:
			// Anonymous inline lists use KeyDefault to match walkOrCreateIn.
			listContainer := current.GetOrCreateContainer(name)
			if i+1 < len(path) && n.Get(path[i+1]) == nil {
				current = listContainer.GetOrCreateListEntry(path[i+1])
				currentSchema = n
				i += 2
			} else {
				current = listContainer.GetOrCreateListEntry(config.KeyDefault)
				currentSchema = n
				i++
			}
		case *config.LeafNode, *config.FreeformNode,
			*config.MultiLeafNode, *config.BracketLeafListNode, *config.ValueOrArrayNode:
			// Leaf-like nodes should not appear mid-path. Use container as
			// best-effort so we don't lose metadata.
			current = current.GetOrCreateContainer(name)
			i++
		}
	}
	return current
}

// walkMetaReadOnly navigates MetaTree using schema for read-only access.
// Returns nil if any segment is missing (does not create nodes).
func walkMetaReadOnly(meta *config.MetaTree, schema *config.Schema, path []string) *config.MetaTree {
	current := meta
	var currentSchema schemaGetter = schema

	i := 0
	for i < len(path) {
		name := path[i]
		schemaNode := currentSchema.Get(name)
		if schemaNode == nil {
			return nil
		}

		switch n := schemaNode.(type) {
		case *config.ContainerNode:
			child := current.GetContainer(name)
			if child == nil {
				return nil
			}
			current = child
			currentSchema = n
			i++
		case *config.ListNode:
			listContainer := current.GetContainer(name)
			if listContainer == nil {
				return nil
			}
			// The entry address, KeyDefault for an anonymous entry, read
			// as walkOrCreateMeta reads it.
			addr, err := config.ListPathStep(name, n, path[i+1:])
			if err != nil {
				return nil
			}
			entry := listContainer.GetListEntry(addr.Key)
			if entry == nil {
				return nil
			}
			current = entry
			currentSchema = n
			i += 1 + addr.Tokens
		case *config.FlexNode:
			child := current.GetContainer(name)
			if child == nil {
				return nil
			}
			current = child
			currentSchema = n
			i++
		case *config.InlineListNode:
			listContainer := current.GetContainer(name)
			if listContainer == nil {
				return nil
			}
			if i+1 < len(path) && n.Get(path[i+1]) == nil {
				entry := listContainer.GetListEntry(path[i+1])
				if entry == nil {
					return nil
				}
				current = entry
				currentSchema = n
				i += 2
			} else {
				// Anonymous inline list: use KeyDefault to match walkOrCreateMeta.
				entry := listContainer.GetListEntry(config.KeyDefault)
				if entry == nil {
					return nil
				}
				current = entry
				currentSchema = n
				i++
			}
		case *config.FreeformNode:
			// The entries of a freeform block are its only level, as in walkPath.
			if i+1 != len(path) {
				return nil
			}
			return current.GetContainer(name)
		case *config.LeafNode, *config.MultiLeafNode, *config.BracketLeafListNode, *config.ValueOrArrayNode:
			return nil // Leaf-like nodes cannot be navigated into.
		}
	}
	return current
}

// walkPath walks an arbitrary tree using schema to navigate lists.
func walkPath(tree *config.Tree, schema *config.Schema, path []string) *config.Tree {
	if len(path) == 0 {
		return tree
	}

	current := tree
	var currentSchema schemaGetter = schema

	i := 0
	for i < len(path) {
		name := path[i]
		schemaNode := currentSchema.Get(name)
		if schemaNode == nil {
			return nil
		}

		if container, ok := schemaNode.(*config.ContainerNode); ok {
			child := current.GetContainer(name)
			if child == nil {
				return nil
			}
			current = child
			currentSchema = container
			i++
			continue
		}

		if listNode, ok := schemaNode.(*config.ListNode); ok {
			// The entry address, KeyDefault for an anonymous entry.
			addr, err := config.ListPathStep(name, listNode, path[i+1:])
			if err != nil {
				return nil
			}
			entry := current.GetList(name)[addr.Key]
			if entry == nil {
				return nil
			}
			current = entry
			currentSchema = listNode
			i += 1 + addr.Tokens
			continue
		}

		if flexNode, ok := schemaNode.(*config.FlexNode); ok {
			child := current.GetContainer(name)
			if child == nil {
				return nil
			}
			current = child
			currentSchema = flexNode
			i++
			continue
		}
		if _, ok := schemaNode.(*config.FreeformNode); ok {
			if i+1 != len(path) {
				return nil
			}
			return current.GetContainer(name)
		}

		if ilNode, ok := schemaNode.(*config.InlineListNode); ok {
			var key string
			var step int
			if i+1 >= len(path) || ilNode.Get(path[i+1]) != nil {
				key = config.KeyDefault
				step = 1
			} else {
				key = path[i+1]
				step = 2
			}
			entries := current.GetList(name)
			if entries == nil {
				return nil
			}
			entry := entries[key]
			if entry == nil {
				return nil
			}
			current = entry
			currentSchema = ilNode
			i += step
			continue
		}

		return nil
	}

	return current
}

// applySessionEntryToTree applies one session change to a tree: a leaf-list
// member add/remove when entry.Member is set, otherwise a scalar set/delete.
// Member operations are idempotent (add merges, remove no-ops when absent).
// Used by every apply loop (save, both commit paths, discard replay) so the
// node-kind handling cannot diverge between them.
func (e *Editor) applySessionEntryToTree(tree *config.Tree, parentPath []string, leafName string, entry config.MetaEntry) error {
	if entry.Member != "" {
		if entry.Value != "" {
			target, walkErr := e.walkOrCreateIn(tree, parentPath)
			if walkErr != nil {
				return walkErr
			}
			target.AddMultiValueMember(leafName, entry.Member)
			return nil
		}
		if target := walkPath(tree, e.schema, parentPath); target != nil {
			e.keepMemberList(target, parentPath, leafName, entry.Member)
			target.RemoveMultiValueMember(leafName, entry.Member)
		}
		return nil
	}
	if entry.Value != "" {
		target, walkErr := e.walkOrCreateIn(tree, parentPath)
		if walkErr != nil {
			return walkErr
		}
		e.storeLeaf(target, parentPath, leafName, entry.Value)
		return nil
	}
	if target := walkPath(tree, e.schema, parentPath); target != nil {
		target.Delete(leafName)
	}
	return nil
}

// getValueAtPath retrieves a leaf value from a tree at the given YANG path.
func getValueAtPath(tree *config.Tree, schema *config.Schema, pathParts []string) string {
	if len(pathParts) == 0 {
		return ""
	}
	leafName := pathParts[len(pathParts)-1]
	parentPath := pathParts[:len(pathParts)-1]
	target := walkPath(tree, schema, parentPath)
	if target == nil {
		return ""
	}
	val, _ := target.Get(leafName)
	return val
}
