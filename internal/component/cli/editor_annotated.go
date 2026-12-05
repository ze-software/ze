// Design: docs/architecture/config/yang-config-design.md — annotated config display
// Overview: editor.go — config editor core
// Related: editor_session.go — session identity for concurrent editing

package cli

import (
	"errors"
	"io/fs"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// annotatedView returns config content annotated with the enabled metadata columns.
// When setFormat is true, produces flat set commands; otherwise hierarchical tree.
// At a sub-path, the metadata tree is walked to match the context path.
func (e *Editor) annotatedView(path []string, columns config.ShowColumns, setFormat bool, form config.Form) string {
	return e.annotatedViewOf(e.tree, path, columns, setFormat, form)
}

// annotatedViewOf is annotatedView over an explicitly supplied tree, so callers can
// annotate a derived tree (e.g. one pruned by config.PruneUnchanged for compare)
// rather than the editor's working tree.
//
// The metadata tree is NOT pruned in step: SerializeAnnotated* walks the config tree
// and looks metadata up per node, so nodes absent from a pruned tree are simply never
// consulted.
func (e *Editor) annotatedViewOf(tree *config.Tree, path []string, columns config.ShowColumns, setFormat bool, form config.Form) string {
	return e.annotatedViewOfPrepared(config.MaskSecrets(tree, e.schema), path, columns, setFormat, form)
}

// annotatedViewOfPrepared reads a tree whose values are already suitable for
// the caller. The metadata lookup uses the node, independent of its value.
// form is the caller's surface: config.FormScreen for a show an operator reads,
// config.FormFile for a side of a compare, which never prints a short form.
func (e *Editor) annotatedViewOfPrepared(tree *config.Tree, path []string, columns config.ShowColumns, setFormat bool, form config.Form) string {
	meta := e.meta
	schema := e.schema
	if meta == nil {
		meta = config.NewMetaTree()
	}

	// Walk to sub-path if needed
	if len(path) > 0 && e.treeValid {
		subtree, schemaNode := e.walkPathWithSchemaFrom(tree, path)
		if subtree != nil && schemaNode != nil {
			// Walk meta tree in parallel
			meta = e.walkMetaPath(meta, path)
			// Use SerializeAnnotatedTree/Set with a schema wrapper
			return e.annotatedAtNode(subtree, meta, schemaNode, columns, setFormat, form)
		}
		if parent, listName, listNode, ok := e.walkBareListFrom(tree, path); ok {
			if parent == nil {
				return ""
			}
			ordered := parent.GetListOrdered(listName)
			if len(ordered) == 0 {
				return ""
			}
			onlyList := parent.ListSubtree(listName)
			parentMeta := meta
			if len(path) > 1 {
				parentMeta = e.walkMetaPath(meta, path[:len(path)-1])
			}
			cp := singleChildProvider{name: listName, node: listNode}
			if setFormat {
				return config.SerializeAnnotatedSubtreeSet(onlyList, parentMeta, cp, columns)
			}
			return form.SerializeAnnotatedSubtree(onlyList, parentMeta, cp, columns)
		}
	}

	if setFormat {
		return config.SerializeAnnotatedSet(tree, meta, schema, columns)
	}
	return form.SerializeAnnotatedTree(tree, meta, schema, columns)
}

// singleChildProvider exposes one named schema child for bare-list annotated rendering.
type singleChildProvider struct {
	name string
	node config.Node
}

// Kind makes the provider a schema node config.Form.SerializeSubtree accepts:
// it stands for the container that holds the one list.
func (singleChildProvider) Kind() config.NodeKind { return config.NodeContainer }

func (s singleChildProvider) Children() []string { return []string{s.name} }

func (s singleChildProvider) Get(name string) config.Node {
	if name == s.name {
		return s.node
	}
	return nil
}

// annotatedAtNode renders annotated output at a specific schema node (for sub-paths).
func (e *Editor) annotatedAtNode(tree *config.Tree, meta *config.MetaTree, node config.Node, columns config.ShowColumns, setFormat bool, form config.Form) string {
	cp, ok := node.(interface {
		Children() []string
		Get(string) config.Node
	})
	if !ok {
		return ""
	}

	if setFormat {
		return config.SerializeAnnotatedSubtreeSet(tree, meta, cp, columns)
	}
	return form.SerializeAnnotatedSubtree(tree, meta, cp, columns)
}

// walkMetaPath walks the metadata tree along the same path as the config tree.
// Tracks the config tree in parallel so #N positional indexes resolve at the correct depth.
// Returns the sub-MetaTree at the end, or an empty MetaTree if the path doesn't resolve.
func (e *Editor) walkMetaPath(meta *config.MetaTree, path []string) *config.MetaTree {
	if meta == nil || e.schema == nil || e.tree == nil || len(path) == 0 {
		return config.NewMetaTree()
	}

	current := meta
	currentTree := e.tree
	var currentSchema schemaGetter = e.schema

	i := 0
	for i < len(path) {
		name := path[i]
		schemaNode := currentSchema.Get(name)
		if schemaNode == nil {
			return config.NewMetaTree()
		}

		switch n := schemaNode.(type) {
		case *config.ContainerNode:
			child := current.GetContainer(name)
			if child == nil {
				return config.NewMetaTree()
			}
			current = child
			currentTree = currentTree.GetContainer(name)
			if currentTree == nil {
				return config.NewMetaTree()
			}
			currentSchema = n
			i++
		case *config.ListNode:
			// Lists: container(name) -> list(key)
			listMeta := current.GetContainer(name)
			if listMeta == nil {
				return config.NewMetaTree()
			}
			addr, addrErr := config.ListPathStep(name, n, path[i+1:])
			if addrErr != nil {
				return config.NewMetaTree()
			}
			if addr.Tokens > 0 {
				// Keyed list entry, addressed by the codec -- resolve #N positional indexes using current tree depth
				key := addr.Key
				entry := listMeta.GetListEntry(key)
				if entry == nil {
					if resolved := resolveMetaListKey(currentTree, name, key, listMeta); resolved != nil {
						entry = resolved
					}
				}
				if entry == nil {
					return config.NewMetaTree()
				}
				current = entry
				// Advance config tree into the list entry
				if entries := currentTree.GetList(name); entries != nil {
					if ct := entries[key]; ct != nil {
						currentTree = ct
					} else if resolved := resolveListKey(currentTree, name, key); resolved != nil {
						currentTree = resolved
					}
				}
				currentSchema = n
				i += 1 + addr.Tokens
			} else {
				// Anonymous list entry
				entry := listMeta.GetListEntry(config.KeyDefault)
				if entry == nil {
					return config.NewMetaTree()
				}
				current = entry
				if entries := currentTree.GetList(name); entries != nil {
					if ct := entries[config.KeyDefault]; ct != nil {
						currentTree = ct
					}
				}
				currentSchema = n
				i++
			}
		case *config.FlexNode:
			child := current.GetContainer(name)
			if child == nil {
				return config.NewMetaTree()
			}
			current = child
			currentTree = currentTree.GetContainer(name)
			if currentTree == nil {
				return config.NewMetaTree()
			}
			currentSchema = n
			i++
		case *config.LeafNode, *config.FreeformNode,
			*config.MultiLeafNode, *config.BracketLeafListNode, *config.ValueOrArrayNode,
			*config.InlineListNode:
			return config.NewMetaTree()
		}
	}

	return current
}

// resolveMetaListKey resolves a #N positional index to the actual list entry
// in the MetaTree. Uses the config tree to map positional indexes to actual keys,
// then looks up that key in the MetaTree.
func resolveMetaListKey(tree *config.Tree, listName, key string, listMeta *config.MetaTree) *config.MetaTree {
	if tree == nil || !strings.HasPrefix(key, "#") {
		return nil
	}
	idx, err := strconv.Atoi(key[1:])
	if err != nil || idx < 1 {
		return nil
	}
	ordered := tree.GetListOrdered(listName)
	if idx > len(ordered) {
		return nil
	}
	actualKey := ordered[idx-1].Key
	return listMeta.GetListEntry(actualKey)
}

// newShowColumnDefaults returns a fresh map of show column defaults (all disabled).
func newShowColumnDefaults() map[string]bool {
	return map[string]bool{
		"author":  false,
		"date":    false,
		"source":  false,
		"changes": false,
	}
}

// showColumnEnabled returns whether a show column is enabled.
func (e *Editor) showColumnEnabled(column string) bool {
	if e.showColumns == nil {
		return false
	}
	return e.showColumns[column]
}

// setShowColumn enables or disables a show column preference.
// Only valid column names (author, date, source, changes) are accepted.
func (e *Editor) setShowColumn(column string, enabled bool) {
	if e.showColumns == nil {
		e.showColumns = newShowColumnDefaults()
	}
	if _, ok := e.showColumns[column]; !ok {
		return // reject unknown column names
	}
	e.showColumns[column] = enabled
}

// diffGutterEnabled returns whether the diff gutter (+/-) markers are shown.
func (e *Editor) diffGutterEnabled() bool {
	return e.diffGutter
}

// setDiffGutter enables or disables the diff gutter (+/-) markers.
func (e *Editor) setDiffGutter(enabled bool) {
	e.diffGutter = enabled
}

// contentWithoutUser returns the config as it would be without the specified user's changes.
// Clones the working tree, then reverts each leaf that the user changed to its Previous value.
// Leaves with no Previous value (new additions by the user) are deleted.
// Returns serialized tree content, or empty string if no metadata or no changes by that user.
func (e *Editor) contentWithoutUser(username string) string {
	if e.meta == nil || e.tree == nil || e.schema == nil || !e.treeValid {
		return ""
	}

	clone := e.tree.Clone()
	e.revertUserChanges(clone, e.meta, username, nil)
	return config.Serialize(clone, e.schema)
}

// revertUserChanges walks the MetaTree and reverts leaves changed by the specified user.
// MetaTree containers hold both YANG containers and list-level wrappers.
// MetaTree lists hold individual list entry sub-trees. path is the schema path
// of tree, list keys included, so a previous value goes back through storeLeaf
// and a bracket leaf-list keeps its members.
func (e *Editor) revertUserChanges(tree *config.Tree, meta *config.MetaTree, username string, path []string) {
	// Revert leaf entries at this level.
	for name, entries := range meta.AllEntries() {
		for _, entry := range entries {
			if entry.User != username {
				continue
			}
			if entry.Previous == "" {
				tree.Delete(name)
			} else {
				e.storeLeaf(tree, path, name, entry.Previous)
			}
		}
	}

	// Recurse into containers (YANG containers and list-level wrappers).
	for name, sub := range meta.Containers() {
		// Try as YANG container first.
		if child := tree.GetContainer(name); child != nil {
			e.revertUserChanges(child, sub, username, slices.Concat(path, []string{name}))
			continue
		}
		// Try as list-level wrapper: meta stores list containers with list entries inside.
		for key, entrySub := range sub.Lists() {
			if listEntries := tree.GetList(name); listEntries != nil {
				if entryTree := listEntries[key]; entryTree != nil {
					e.revertUserChanges(entryTree, entrySub, username, slices.Concat(path, []string{name, key}))
				}
			}
		}
	}

	// Recurse into list entries (when traversing inside a list-level wrapper).
	for key, sub := range meta.Lists() {
		// At this level, the tree should already be the list-level tree,
		// and key is the list entry identifier. This path is used when
		// recursion enters a list container directly.
		if listMap := tree.GetList(key); listMap != nil {
			for entryKey, entryTree := range listMap {
				if entrySub := sub.GetListEntry(entryKey); entrySub != nil {
					e.revertUserChanges(entryTree, entrySub, username, slices.Concat(path, []string{key, entryKey}))
				}
			}
		}
	}
}

// savedDraftContent returns the content of the saved draft file on disk.
// Returns empty string when no store is attached or no draft exists.
func (e *Editor) savedDraftContent() string {
	if e.store == nil {
		return ""
	}
	var tb textbuf.Buffer
	draftPath := tb.Str(e.originalPath).Str(".draft").String()
	data, err := e.store.ReadFile(draftPath)
	// refuse-by-default: guards cmdShowDisplayWithSource -- absent draft returns empty string so show saved prints noSavedDraft; non-NotExist errors log at WARN
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			draftLogger.Warn("failed to read saved draft",
				"code", diagnostic.CodeDoctorStoreIntegrity, "path", draftPath, "error", err)
		}
		return ""
	}
	return string(data)
}
