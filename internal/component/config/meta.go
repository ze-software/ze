// Design: docs/architecture/config/syntax.md — metadata tracking for concurrent config editing
// Related: serialize_set.go — set-format serialization (emits metadata prefixes)
// Related: tree.go — Tree data structure (MetaTree mirrors its navigation)
// Related: serialize_annotated.go — column-aware annotated serialization

package config

import (
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// MetaEntry records who changed a config leaf and when.
//
// Serialized prefixes: #user @source %time ^previous
//   - # username (e.g., "thomas")
//   - @ connection source (e.g., "local", "192.168.1.5")
//   - % session start time (ISO 8601, same for all edits in a session)
//   - ^ previous value (before this change), or the Base of a change with none
type MetaEntry struct {
	User     string    // Username only (e.g., "thomas"). Serialized as #user.
	Source   string    // Connection origin (e.g., "local", "192.168.1.5"). Serialized as @source.
	Time     time.Time // Session start time. Serialized as %ISO8601. Same for all edits in a session.
	Previous string    // Value from config.conf before this session's change.
	Value    string    // The value this session set (for contested leaves in draft).

	// Base says what the change was typed against when it has no previous value.
	// It is written only while Previous is empty. Zero says that nothing is
	// recorded, which every reader accepts.
	Base ChangeBase

	// Member marks a leaf-list member operation (add-member when Value is the
	// member, delete-member when Value is empty). Empty for scalar leaves.
	// Not serialized as its own token: it is derived from the line shape
	// (`set <path> <member>` / `delete <path> <member>` on a leaf-list node).
	Member string
}

// SessionKey returns the grouping key for concurrent editing.
// Concatenates user + source + session-start-time to produce a stable key
// that is unique per editing session but shared across all edits within it.
func (e MetaEntry) SessionKey() string {
	var tb textbuf.Buffer
	tb.Str(e.User)
	if e.Source != "" {
		tb.Byte('@').Str(e.Source)
	}
	if !e.Time.IsZero() {
		tb.Byte('%').Str(e.Time.UTC().Format(time.RFC3339))
	}
	return tb.String()
}

// SessionEntry pairs a YANG path with its metadata entry,
// returned by SessionEntries for filtering by session.
type SessionEntry struct {
	Path  EditTokens
	Entry MetaEntry
}

// MetaTree mirrors Tree's container/list structure to store per-leaf metadata.
// Navigation uses the same path segments as Tree (containers for YANG containers,
// list entries keyed by their identifier).
// Each leaf can have multiple entries (one per session) for contested leaves.
//
// Safe for concurrent use: mu guards every map below. Each MetaTree owns its
// own mutex; recursion into a child node locks the child separately.
type MetaTree struct {
	mu         sync.RWMutex
	entries    map[string][]MetaEntry
	containers map[string]*MetaTree
	lists      map[string]*MetaTree
	// baselines holds a change file's new-config and mixed-config lines, on
	// the root only (SetBaseline). They are not entries: only their own
	// methods, Clone and RemoveSession see them.
	baselines baselineList
}

// NewMetaTree creates an empty metadata tree.
func NewMetaTree() *MetaTree {
	return &MetaTree{
		entries:    make(map[string][]MetaEntry),
		containers: make(map[string]*MetaTree),
		lists:      make(map[string]*MetaTree),
	}
}

// SetEntry stores metadata for a leaf at the given name.
// If an entry from the same session for the same leaf-list member exists,
// it is replaced (scalar leaves have Member == "", so scalar entries keep
// plain replace-by-session semantics). Entries from different sessions, and
// entries for different members of the same leaf-list, are preserved.
func (mt *MetaTree) SetEntry(name string, entry MetaEntry) {
	mt.mu.Lock()
	defer mt.mu.Unlock()

	existing := mt.entries[name]
	var updated []MetaEntry
	replaced := false
	for _, e := range existing {
		if e.SessionKey() == entry.SessionKey() && e.Member == entry.Member {
			// Replace same-session, same-member entry (including sessionless overwrites).
			updated = append(updated, entry)
			replaced = true
		} else {
			updated = append(updated, e)
		}
	}
	if !replaced {
		updated = append(updated, entry)
	}
	mt.entries[name] = updated
}

// GetEntry retrieves metadata for a leaf (returns the last entry).
func (mt *MetaTree) GetEntry(name string) (MetaEntry, bool) {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	entries := mt.entries[name]
	if len(entries) == 0 {
		return MetaEntry{}, false
	}
	return entries[len(entries)-1], true
}

// RemoveEntry removes all metadata entries for a leaf, regardless of session.
func (mt *MetaTree) RemoveEntry(name string) {
	mt.mu.Lock()
	defer mt.mu.Unlock()
	delete(mt.entries, name)
}

// RemoveSessionEntry removes entries for a specific session from a leaf.
// Preserves entries from other sessions. If no entries remain, the key is deleted.
func (mt *MetaTree) RemoveSessionEntry(name, sessionID string) {
	mt.mu.Lock()
	defer mt.mu.Unlock()

	entries := mt.entries[name]
	var kept []MetaEntry
	for _, e := range entries {
		if e.SessionKey() != sessionID {
			kept = append(kept, e)
		}
	}
	if len(kept) == 0 {
		delete(mt.entries, name)
	} else {
		mt.entries[name] = kept
	}
}

// RemoveSessionMemberEntries removes the leaf-list member entries (Member
// set) of one session from a leaf that drop selects, and answers them in their
// stored order. The session's whole-leaf entry and every other session's
// entries stay. A whole-leaf set calls it, because the list it writes replaces
// what those member entries added or deleted. If no entries remain, the key is
// deleted.
func (mt *MetaTree) RemoveSessionMemberEntries(name, sessionID string, drop func(MetaEntry) bool) []MetaEntry {
	mt.mu.Lock()
	defer mt.mu.Unlock()

	var kept, removed []MetaEntry
	for _, e := range mt.entries[name] {
		if e.SessionKey() == sessionID && e.Member != "" && drop(e) {
			removed = append(removed, e)
			continue
		}
		kept = append(kept, e)
	}
	if len(kept) == 0 {
		delete(mt.entries, name)
	} else {
		mt.entries[name] = kept
	}
	return removed
}

// GetAllEntries returns all metadata entries for a leaf.
// Multiple entries exist when different sessions have pending changes at the same path.
func (mt *MetaTree) GetAllEntries(name string) []MetaEntry {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	entries := mt.entries[name]
	if len(entries) == 0 {
		return nil
	}
	out := make([]MetaEntry, len(entries))
	copy(out, entries)
	return out
}

// Entries returns the primary (last) entry for each leaf name.
func (mt *MetaTree) Entries() map[string]MetaEntry {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	result := make(map[string]MetaEntry, len(mt.entries))
	for name, entries := range mt.entries {
		if len(entries) > 0 {
			result[name] = entries[len(entries)-1]
		}
	}
	return result
}

// AllEntries returns a snapshot of all entries keyed by leaf name.
// The returned slices are copies; callers may mutate them without affecting the tree.
func (mt *MetaTree) AllEntries() map[string][]MetaEntry {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	result := make(map[string][]MetaEntry, len(mt.entries))
	for name, entries := range mt.entries {
		out := make([]MetaEntry, len(entries))
		copy(out, entries)
		result[name] = out
	}
	return result
}

// Containers returns a snapshot of all container sub-trees.
func (mt *MetaTree) Containers() map[string]*MetaTree {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	out := make(map[string]*MetaTree, len(mt.containers))
	maps.Copy(out, mt.containers)
	return out
}

// Lists returns a snapshot of all list entry sub-trees.
func (mt *MetaTree) Lists() map[string]*MetaTree {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	out := make(map[string]*MetaTree, len(mt.lists))
	maps.Copy(out, mt.lists)
	return out
}

// GetContainer returns the sub-tree for a YANG container, or nil if not found.
// Use this for read-only navigation (e.g., conflict checks) to avoid
// mutating the tree during reads.
func (mt *MetaTree) GetContainer(name string) *MetaTree {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return mt.containers[name]
}

// GetListEntry returns the sub-tree for a YANG list entry, or nil if not found.
// Use this for read-only navigation to avoid creating empty entries.
func (mt *MetaTree) GetListEntry(key string) *MetaTree {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return mt.lists[key]
}

// GetOrCreateContainer returns the sub-tree for a YANG container,
// creating it if it doesn't exist.
func (mt *MetaTree) GetOrCreateContainer(name string) *MetaTree {
	mt.mu.Lock()
	defer mt.mu.Unlock()
	if child, ok := mt.containers[name]; ok {
		return child
	}
	child := NewMetaTree()
	mt.containers[name] = child
	return child
}

// GetOrCreateListEntry returns the sub-tree for a YANG list entry,
// creating it if it doesn't exist. List entries are keyed by their
// identifier (e.g., neighbor address).
func (mt *MetaTree) GetOrCreateListEntry(key string) *MetaTree {
	mt.mu.Lock()
	defer mt.mu.Unlock()
	if child, ok := mt.lists[key]; ok {
		return child
	}
	child := NewMetaTree()
	mt.lists[key] = child
	return child
}

// DeleteMetaListEntry removes a list-entry subtree from a named list container.
func (mt *MetaTree) DeleteMetaListEntry(listName, key string) {
	mt.mu.RLock()
	listContainer := mt.containers[listName]
	mt.mu.RUnlock()
	if listContainer == nil {
		return
	}
	listContainer.mu.Lock()
	delete(listContainer.lists, key)
	listContainer.mu.Unlock()
}

// DeleteMetaContainer removes a container subtree by name.
func (mt *MetaTree) DeleteMetaContainer(name string) {
	mt.mu.Lock()
	delete(mt.containers, name)
	mt.mu.Unlock()
}

// RenameListEntry renames a list-entry subtree under the named list container.
// Returns an error if the target key already exists.
func (mt *MetaTree) RenameListEntry(listName, oldKey, newKey string) error {
	mt.mu.RLock()
	listContainer := mt.containers[listName]
	mt.mu.RUnlock()
	if listContainer == nil {
		return nil
	}

	listContainer.mu.Lock()
	defer listContainer.mu.Unlock()

	entry, ok := listContainer.lists[oldKey]
	if !ok {
		return nil
	}
	if _, exists := listContainer.lists[newKey]; exists {
		return errListEntryExists(newKey, listName)
	}
	listContainer.lists[newKey] = entry
	delete(listContainer.lists, oldKey)
	return nil
}

// CopyListEntry clones a list-entry subtree under the named list container to
// a new key, for a copy that carries a session's pending edits to the
// destination. A missing source is not an error: the source then carries no
// metadata and the copy carries none either. An existing destination is
// refused, as Tree.CopyListEntry refuses it.
//
// Every copied entry's Previous is cleared. Previous is the committed value the
// stale-conflict check compares against, and the committed config holds
// nothing at a destination the copy creates; keeping the source's Previous
// would report every copied set as stale at commit.
func (mt *MetaTree) CopyListEntry(listName, sourceKey, targetKey string) error {
	mt.mu.RLock()
	listContainer := mt.containers[listName]
	mt.mu.RUnlock()
	if listContainer == nil {
		return nil
	}

	listContainer.mu.Lock()
	defer listContainer.mu.Unlock()

	source, ok := listContainer.lists[sourceKey]
	if !ok {
		return nil
	}
	if _, exists := listContainer.lists[targetKey]; exists {
		return errListEntryExists(targetKey, listName)
	}
	target := source.Clone()
	target.clearPrevious()
	listContainer.lists[targetKey] = target
	return nil
}

// clearPrevious empties Previous and Base on every entry of a tree that
// CopyListEntry just cloned and nothing else holds yet: both speak about the
// address the source was typed at. The recursion is bounded by the YANG schema
// depth the tree mirrors.
func (mt *MetaTree) clearPrevious() {
	for _, entries := range mt.entries {
		for i := range entries {
			entries[i].Previous = ""
			entries[i].Base = ChangeBase{}
		}
	}
	for _, child := range mt.containers {
		child.clearPrevious()
	}
	for _, child := range mt.lists {
		child.clearPrevious()
	}
}

// Clone returns a deep copy of the metadata tree.
func (mt *MetaTree) Clone() *MetaTree {
	if mt == nil {
		return nil
	}

	mt.mu.RLock()
	defer mt.mu.RUnlock()

	clone := NewMetaTree()
	clone.baselines = slices.Clone(mt.baselines)
	for name, entries := range mt.entries {
		copied := make([]MetaEntry, len(entries))
		copy(copied, entries)
		clone.entries[name] = copied
	}
	for name, child := range mt.containers {
		clone.containers[name] = child.Clone()
	}
	for key, child := range mt.lists {
		clone.lists[key] = child.Clone()
	}
	return clone
}

// SessionEntries collects all entries matching the given session ID,
// walking the entire tree recursively. Each result includes the
// accumulated YANG path to the leaf.
func (mt *MetaTree) SessionEntries(schema *Schema, sessionID string) []SessionEntry {
	return mt.sessionEntries(schema, sessionID, nil)
}

// SessionEntriesOrdered collects the same metadata as SessionEntries, visiting
// list entries in tree's recorded order. Metadata absent from tree, including
// deletion records, is retained after the entries tree holds.
// The caller MUST prevent mutations of tree until this call returns.
func (mt *MetaTree) SessionEntriesOrdered(schema *Schema, sessionID string, tree *Tree) []SessionEntry {
	return mt.sessionEntries(schema, sessionID, tree)
}

func (mt *MetaTree) sessionEntries(schema *Schema, sessionID string, tree *Tree) []SessionEntry {
	var result []SessionEntry
	var provider ChildProvider
	if schema != nil {
		provider = schema
	}
	mt.collectSession(provider, nil, sessionID, nil, &result, tree, "")
	return result
}

// collectSession recursively walks the metadata tree, bounded by the schema's
// nesting depth. tree supplies order; listName identifies a list wrapper in the
// metadata, whose corresponding entries live directly in tree.
// Acquires mt.mu.RLock for its own node; child recursion locks independently.
func (mt *MetaTree) collectSession(provider ChildProvider, list *ListNode, sessionID string, prefix []string, result *[]SessionEntry, tree *Tree, listName string) {
	mt.mu.RLock()
	defer mt.mu.RUnlock()

	for name, entries := range mt.entries {
		for _, entry := range entries {
			if entry.SessionKey() == sessionID {
				path := make(EditTokens, len(prefix)+1)
				copy(path, prefix)
				path[len(prefix)] = name
				*result = append(*result, SessionEntry{Path: path, Entry: entry})
			}
		}
	}
	containerTree := tree
	if tree != nil && listName != "" {
		containerTree = tree.GetContainer(listName)
	}
	for name, child := range mt.containers {
		var childProvider ChildProvider
		var childList *ListNode
		if provider != nil {
			node := provider.Get(name)
			childProvider, _ = node.(ChildProvider)
			childList, _ = node.(*ListNode)
		}
		child.collectSession(childProvider, childList, sessionID, append(prefix, name), result, containerTree, name)
	}
	if len(mt.lists) == 0 {
		return
	}
	if tree == nil {
		for key, child := range mt.lists {
			child.collectSessionEntry(provider, list, sessionID, prefix, result, key, nil)
		}
		return
	}

	// ListEntryKeys also retains entries added through Tree's live list map.
	// Metadata-only keys follow them, so a deleted last leaf never disappears.
	tree.mu.RLock()
	entries := tree.lists[listName]
	keys := ListEntryKeys(entries, tree.listOrder[listName])
	recorded := len(keys)
	for key := range mt.lists {
		if _, exists := entries[key]; !exists {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys[recorded:])
	tree.mu.RUnlock()
	for _, key := range keys {
		if child := mt.lists[key]; child != nil {
			child.collectSessionEntry(provider, list, sessionID, prefix, result, key, entries[key])
		}
	}
}

// collectSessionEntry keeps multi-leaf keys as their schema-defined token path.
func (mt *MetaTree) collectSessionEntry(provider ChildProvider, list *ListNode, sessionID string, prefix []string, result *[]SessionEntry, key string, tree *Tree) {
	var childPrefix []string
	if list != nil && list.HasMultiLeafKey() {
		childPrefix = slices.Concat(prefix, ListKeyTokens(list, key))
	} else {
		childPrefix = slices.Concat(prefix, []string{key})
	}
	mt.collectSession(provider, nil, sessionID, childPrefix, result, tree, "")
}

// RemoveSession removes all entries matching the given session ID
// from the entire tree, and the session's baseline (SetBaseline). Preserves
// entries and baselines from other sessions.
func (mt *MetaTree) RemoveSession(sessionID string) {
	mt.DropBaseline(sessionID)
	mt.mu.Lock()
	for name, entries := range mt.entries {
		var kept []MetaEntry
		for _, e := range entries {
			if e.SessionKey() != sessionID {
				kept = append(kept, e)
			}
		}
		if len(kept) == 0 {
			delete(mt.entries, name)
		} else {
			mt.entries[name] = kept
		}
	}

	// Snapshot children so recursion does not hold mt.mu while calling
	// into the child (the child acquires its own lock).
	containers := make([]*MetaTree, 0, len(mt.containers))
	for _, child := range mt.containers {
		containers = append(containers, child)
	}
	lists := make([]*MetaTree, 0, len(mt.lists))
	for _, child := range mt.lists {
		lists = append(lists, child)
	}
	mt.mu.Unlock()

	for _, child := range containers {
		child.RemoveSession(sessionID)
	}
	for _, child := range lists {
		child.RemoveSession(sessionID)
	}
}

// AllSessions returns all unique session IDs in the tree.
func (mt *MetaTree) AllSessions() []string {
	seen := make(map[string]bool)
	mt.collectSessions(seen)

	sessions := make([]string, 0, len(seen))
	for s := range seen {
		sessions = append(sessions, s)
	}
	slices.Sort(sessions)
	return sessions
}

// collectSessions recursively gathers unique session IDs.
func (mt *MetaTree) collectSessions(seen map[string]bool) {
	mt.mu.RLock()
	defer mt.mu.RUnlock()

	for _, entries := range mt.entries {
		for _, entry := range entries {
			if entry.Source == "" {
				continue
			}
			if key := entry.SessionKey(); key != "" {
				seen[key] = true
			}
		}
	}

	for _, child := range mt.containers {
		child.collectSessions(seen)
	}

	for _, child := range mt.lists {
		child.collectSessions(seen)
	}
}

// HasSession returns true if any entry in the tree belongs to the given session.
func (mt *MetaTree) HasSession(sessionID string) bool {
	mt.mu.RLock()
	defer mt.mu.RUnlock()

	for _, entries := range mt.entries {
		for _, entry := range entries {
			if entry.SessionKey() == sessionID {
				return true
			}
		}
	}

	for _, child := range mt.containers {
		if child.HasSession(sessionID) {
			return true
		}
	}

	for _, child := range mt.lists {
		if child.HasSession(sessionID) {
			return true
		}
	}

	return false
}
