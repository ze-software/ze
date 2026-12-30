// Design: docs/architecture/config/syntax.md — Tree data structure
// Related: parser.go — config parser core
// Related: serialize.go — Tree serialization to config text
// Related: meta.go — MetaTree mirrors Tree navigation for metadata
// Related: prune.go — inactive node pruning

package config

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// EmptyLeafList spells a present list with no members in a scalar mirror or
// a draft assignment. The empty string in a draft means delete the leaf.
const EmptyLeafList = "[ ]"

// leafListMirror records how the scalar follows the member store.
// Zero means the leaf has no mirror.
type leafListMirror uint8

const (
	mirrorMembers leafListMirror = iota + 1
	mirrorKeepEmpty
)

// Tree represents parsed configuration data.
//
// Safe for concurrent use: mu protects every map and slice below. Every
// public method acquires the appropriate lock; walkers in the same package
// that touch the internal fields directly MUST hold t.mu before reading or
// writing them. Each Tree (including sub-containers and list entries) owns
// its own mutex, so recursion into a child never re-acquires the parent's
// lock.
type Tree struct {
	mu             sync.RWMutex
	inactive       bool // Container/list-entry level deactivation (set by parent via SetInactive)
	values         map[string]string
	valuesOrder    []string            // Preserves insertion order for value keys
	multiValues    map[string][]string // For multiple inline values (e.g., multiple mup entries)
	inactiveValues map[string]bool     // Leaf-level deactivation; sibling to values, not encoded in the value string
	// inactiveMembers records per-member leaf-list deactivation, keyed by
	// leaf name then member value. Sibling to multiValues -- the member value
	// stays clean in multiValues (never carries an "inactive:" prefix), and the
	// effective-config accessors (GetSlice/GetMultiValues/ToMap) exclude any
	// member marked here. Serialize/diff/reactor read the raw slice + this map
	// via GetMultiValuesState. Deactivation is keyed by value, so it is only
	// unambiguous when the value is unique: a set (the default) never repeats a
	// value, and an ordered ze:ordered sequence that DOES repeat one (AS_PATH
	// prepends, MPLS labels) refuses deactivation of that value in
	// DeactivateMultiValue rather than silently marking every copy inactive.
	inactiveMembers map[string]map[string]bool
	// mirrored names every leaf-list whose values[name] is the derived mirror
	// of its multiValues members, written by syncMultiValueToValueLocked: the
	// ACTIVE members, spelled by JoinLeafListMembers, or EmptyLeafList when
	// the source requires a present list with no members. It covers every leaf-list
	// stored as members, bracket (BracketLeafListNode) or not
	// (ValueOrArrayNode). The members are authoritative; the mirror exists for
	// Get(). A leaf-list held in both stores MUST change both on every write,
	// so setLocked reads a value set whole as the active view
	// (setActiveMembersLocked), and no reader sees a stale member list.
	// A name with members but no mirror (AppendValue: freeform entries, the
	// plugin-map singleton view) is not in this set, because its values are not
	// space-joined members and splitting them would corrupt them.
	mirrored map[string]leafListMirror
	// configuredSystemLog records `system { log { ... } }` as written in the
	// configuration file before ApplyConfigPathOverrides overlays env/CLI vars.
	configuredSystemLog *slogutil.SystemLogConfig
	// storedSecrets keeps, for a ze:sensitive leaf the parser read in the $9$
	// form, the exact text it read; values holds the decoded key. A printer
	// writes this text back while it still decodes to the value held
	// (StoredSecret), the Junos model: secret.Encode draws a random salt, so
	// re-encoding on every print would rewrite every key on every fmt. A
	// write to the leaf leaves the entry stale rather than clearing it, and
	// the decode check is what makes a stale entry harmless.
	storedSecrets map[string]string
	// comments holds the operator's `#` comments of the block this tree is
	// the body of, and leafComments those of each leaf statement in it
	// (tree_comments.go). They carry no configuration: ToMap, the diff and
	// every set printer ignore them. leafComments is nil until a leaf has one.
	comments     blockComments
	leafComments map[leafCommentKey]*statementComments
	containers   map[string]*Tree
	lists        map[string]map[string]*Tree
	listOrder    map[string][]string // Preserves insertion order for list keys
	// listWritten records, for each list entry AddListEntry stored under a
	// generated key, the key the operator wrote: list name, then storage key,
	// then written key. A list holds one entry per storage key, so the second
	// entry written under a key gets a storage key of its own, and this record
	// is the only place that says which key the file held. A storage key with
	// no record here is the key as written. ListEntryKey is the reader: no
	// reader may take the written key from the spelling of a storage key.
	listWritten map[string]map[string]string
}

// NewTree creates an empty config tree.
func NewTree() *Tree {
	return &Tree{
		values:          make(map[string]string),
		multiValues:     make(map[string][]string),
		inactiveValues:  make(map[string]bool),
		inactiveMembers: make(map[string]map[string]bool),
		mirrored:        make(map[string]leafListMirror),
		storedSecrets:   make(map[string]string),
		containers:      make(map[string]*Tree),
		lists:           make(map[string]map[string]*Tree),
		listOrder:       make(map[string][]string),
		listWritten:     make(map[string]map[string]string),
	}
}

// SetStoredSecret records the $9$ text the parser read for the ze:sensitive
// leaf name, beside the decoded value Set stores (see Tree.storedSecrets).
func (t *Tree) SetStoredSecret(name, encoded string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.storedSecrets[name] = encoded
}

// StoredSecret answers the $9$ text recorded for the leaf name, and false
// when the leaf was not read in the $9$ form. The caller MUST check that the
// text still decodes to the leaf's value before printing it.
func (t *Tree) StoredSecret(name string) (string, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	encoded, ok := t.storedSecrets[name]
	return encoded, ok
}

// SetInactive marks this tree node (container or list entry) as deactivated.
func (t *Tree) SetInactive(v bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.inactive = v
}

// IsInactive reports whether this tree node is deactivated.
func (t *Tree) IsInactive() bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.inactive
}

// SetLeafInactive records (or clears) leaf-level deactivation for name.
// The leaf value in t.values is left untouched -- inactivity lives in
// a sibling map so that the value round-trips through deactivate/activate
// without encoding tricks. Idempotent. Pre-marking a name that has no
// value yet is permitted (parser may set the flag before parsing the
// value into t.values; ordering is not enforced).
func (t *Tree) SetLeafInactive(name string, inactive bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if inactive {
		t.inactiveValues[name] = true
	} else {
		delete(t.inactiveValues, name)
	}
}

// IsLeafInactive reports whether the leaf at name is deactivated.
func (t *Tree) IsLeafInactive(name string) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.inactiveValues[name]
}

// ClearLeafInactive removes the deactivation marker for name.
// Equivalent to SetLeafInactive(name, false); kept as a separate verb
// for symmetry with Tree.Delete-style APIs and reader call sites.
func (t *Tree) ClearLeafInactive(name string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.inactiveValues, name)
}

// removeValue deletes every leaf-level trace of name: the scalar value, its
// leaf-list members, the insertion-order entry, and the deactivation state that is
// sibling to both. Mirrors the field set pruneInactiveLeaves clears -- any leaf
// removal that misses one of these leaves the tree internally inconsistent
// (e.g. a valuesOrder entry with no value, which Values() would still report).
//
// Unexported because leaf state is package-internal: callers outside config
// remove nodes by kind (RemoveContainer, RemoveList, RemoveListEntry,
// RemoveMultiValueMember) or by path (RemovePath).
func (t *Tree) removeValue(name string) {
	t.removeValuePresent(name)
}

func (t *Tree) hasValuePresent(name string) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	_, hasValue := t.values[name]
	_, hasMulti := t.multiValues[name]
	_, hasInactive := t.inactiveValues[name]
	_, hasInactiveMembers := t.inactiveMembers[name]
	_, hasStoredSecret := t.storedSecrets[name]
	return hasValue || hasMulti || hasInactive || hasInactiveMembers || hasStoredSecret
}

func (t *Tree) removeValuePresent(name string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, hasValue := t.values[name]
	_, hasMulti := t.multiValues[name]
	_, hasInactive := t.inactiveValues[name]
	_, hasInactiveMembers := t.inactiveMembers[name]
	_, hasStoredSecret := t.storedSecrets[name]
	existed := hasValue || hasMulti || hasInactive || hasInactiveMembers || hasStoredSecret
	if !existed {
		return false
	}
	delete(t.values, name)
	delete(t.multiValues, name)
	delete(t.mirrored, name)
	delete(t.inactiveValues, name)
	delete(t.inactiveMembers, name)
	delete(t.storedSecrets, name)
	t.dropLeafCommentsLocked(name)
	if len(t.valuesOrder) > 0 {
		filtered := t.valuesOrder[:0]
		for _, n := range t.valuesOrder {
			if n != name {
				filtered = append(filtered, n)
			}
		}
		t.valuesOrder = filtered
	}
	return true
}

// pruneInactiveLeaves removes every leaf entry whose name appears in
// inactiveValues from values, multiValues, valuesOrder, and the marker
// map itself. Called by pruneNode -- callers outside the prune walker
// should use PruneInactive instead.
func (t *Tree) pruneInactiveLeaves() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.inactiveValues) == 0 {
		return
	}
	for name := range t.inactiveValues {
		delete(t.values, name)
		delete(t.multiValues, name)
		delete(t.mirrored, name)
		delete(t.inactiveMembers, name)
		delete(t.storedSecrets, name)
		t.dropLeafCommentsLocked(name)
	}
	if len(t.valuesOrder) > 0 {
		filtered := t.valuesOrder[:0]
		for _, n := range t.valuesOrder {
			if !t.inactiveValues[n] {
				filtered = append(filtered, n)
			}
		}
		t.valuesOrder = filtered
	}
	clear(t.inactiveValues)
}

// Get returns a leaf value.
func (t *Tree) Get(name string) (string, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	v, ok := t.values[name]
	return v, ok
}

// Set sets a leaf value.
func (t *Tree) Set(name, value string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.setLocked(name, value)
}

// setLocked is the lock-free core of Set. Caller MUST hold t.mu.Lock().
//
// When name is a mirrored leaf-list (see Tree.mirrored), value is the list
// spelled as the mirror spells it (JoinLeafListMembers), so it is read back
// with SplitLeafListMembers and stored as the active view
// (setActiveMembersLocked): a quoted member stays one member, and a
// deactivated member, which the mirror never names, is kept. Without this the
// member store keeps the old list and ToMap and GetSlice answer it.
func (t *Tree) setLocked(name, value string) {
	if _, mirrored := t.mirrored[name]; mirrored {
		t.setActiveMembersLocked(name, SplitLeafListMembers(value))
		return
	}
	t.storeValueLocked(name, value)
}

// SetLeafListMembers writes a leaf-list whole from its active view, the list
// an operator writes and the mirror spells: items become the members, in
// order, and a deactivated member items does not name is kept deactivated,
// after them. A member items names keeps the marker it had, so writing the
// view back never activates what the operator deactivated. Unlike SetSlice it
// works whether or not name was stored before, so a first write leaves the
// members and the mirror both.
func (t *Tree) SetLeafListMembers(name string, items []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.setActiveMembersLocked(name, items)
}

// setActiveMembersLocked is the core of SetLeafListMembers. Caller MUST hold
// t.mu.Lock().
func (t *Tree) setActiveMembersLocked(name string, items []string) {
	members := slices.Clone(items)
	inactive := t.inactiveMembers[name]
	for _, old := range t.multiValues[name] {
		if inactive[old] && !slices.Contains(items, old) {
			members = append(members, old)
		}
	}
	for member := range inactive {
		if !slices.Contains(members, member) {
			delete(inactive, member)
		}
	}
	if len(inactive) == 0 {
		delete(t.inactiveMembers, name)
	}
	t.multiValues[name] = members
	t.syncMultiValueToValueLocked(name)
}

// SetMemberStates replaces a leaf-list with exactly states, members and
// deactivation markers both, as GetMultiValuesState answered them on another
// tree. Empty states remove the leaf-list unless marked by KeepEmptyList.
func (t *Tree) SetMemberStates(name string, states []MemberState) {
	t.mu.Lock()
	defer t.mu.Unlock()
	members := make([]string, len(states))
	delete(t.inactiveMembers, name)
	for i, state := range states {
		members[i] = state.Value
		if !state.Inactive {
			continue
		}
		if t.inactiveMembers[name] == nil {
			t.inactiveMembers[name] = make(map[string]bool)
		}
		t.inactiveMembers[name][state.Value] = true
	}
	t.multiValues[name] = members
	t.syncMultiValueToValueLocked(name)
}

// storeValueLocked writes values[name] and records its insertion order.
// Caller MUST hold t.mu.Lock().
func (t *Tree) storeValueLocked(name, value string) {
	if _, exists := t.values[name]; !exists {
		t.valuesOrder = append(t.valuesOrder, name)
	}
	t.values[name] = value
}

// AppendValue appends a value to the multi-values list (for Flex nodes with multiple entries).
func (t *Tree) AppendValue(name, value string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.multiValues[name] = append(t.multiValues[name], value)
}

// GetMultiValues returns the active (non-deactivated) members of a multi-value
// field in order. Deactivated members are excluded -- "deactivated" means "not
// in effect", consistent with the whole-leaf path. Callers needing every member
// plus its deactivation state (serialize, diff, reactor filter chain) must use
// GetMultiValuesState.
func (t *Tree) GetMultiValues(name string) []string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.activeMembersLocked(name)
}

// ReplaceFlexValue replaces a Flex leaf's stored scalar and any earlier
// multi-value occurrences with value, preserving the leaf's whole-leaf
// deactivation marker and comments.
func (t *Tree) ReplaceFlexValue(name, value string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.multiValues, name)
	delete(t.mirrored, name)
	delete(t.inactiveMembers, name)
	delete(t.storedSecrets, name)
	if _, exists := t.values[name]; !exists {
		t.valuesOrder = append(t.valuesOrder, name)
	}
	t.values[name] = value
}

// SetSlice replaces a whole leaf-list with items, preserving token
// boundaries, and re-syncs the scalar mirror so Get and the serializers agree
// with GetSlice. Replacing the whole leaf-list clears any stale per-member
// deactivation markers for the name. An empty slice removes the leaf-list
// unless KeepEmptyList marks it for validation.
func (t *Tree) SetSlice(name string, items []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.multiValues[name] = slices.Clone(items)
	delete(t.inactiveMembers, name)
	t.syncMultiValueToValueLocked(name)
}

// AppendSlice adds leaf-list members to any already stored under name,
// preserving insertion order and existing per-member deactivation markers, and
// skipping values already present (leaf-lists are sets). It is the accumulating
// counterpart to SetSlice: YANG models a leaf-list's repeated statements as
// additive (RFC 7950 sec 7.7), so the brace parser appends across `name value;`
// statements instead of the last one winning. The scalar mirror (values[name])
// is re-synced to the ACTIVE members, so it stays consistent with GetSlice even
// when an earlier statement deactivated a member (the caller must NOT also Set
// the mirror from the full list, which would leak the deactivated member).
func (t *Tree) AppendSlice(name string, items []string) {
	t.appendMembersLocked(name, items, true)
}

// AppendSequence adds members to an ordered-SEQUENCE leaf-list, preserving order
// AND duplicates. Unlike AppendSlice it never deduplicates, because the leaf-list
// models a sequence whose repeated values are load-bearing -- AS_PATH prepends
// (RFC 4271 Section 5.1.2) and MPLS label stacks (RFC 8277) -- not a set. Such
// nodes carry the ze:ordered YANG extension; the parser routes them here instead
// of AppendSlice. Without this, `as-path [ 65001 65001 65001 ]` would collapse to
// a single 65001 and silently drop the prepends.
func (t *Tree) AppendSequence(name string, items []string) {
	t.appendMembersLocked(name, items, false)
}

// appendMembersLocked is the shared body of AppendSlice (dedup=true, set
// semantics) and AppendSequence (dedup=false, ordered-sequence semantics).
func (t *Tree) appendMembersLocked(name string, items []string, dedup bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	members := t.multiValues[name]
	if dedup {
		seen := make(map[string]struct{}, len(members)+len(items))
		for _, v := range members {
			seen[v] = struct{}{}
		}
		for _, v := range items {
			if _, dup := seen[v]; dup {
				continue
			}
			seen[v] = struct{}{}
			members = append(members, v)
		}
	} else {
		members = append(members, items...)
	}
	t.multiValues[name] = members
	t.syncMultiValueToValueLocked(name)
}

// GetSlice returns the active (non-deactivated) members of a leaf-list as a
// string slice in order. Returns nil if the key is not set or every member is
// deactivated. See GetMultiValues for the deactivation contract.
func (t *Tree) GetSlice(name string) []string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.activeMembersLocked(name)
}

// MemberState is one leaf-list member together with its deactivation state,
// returned by GetMultiValuesState for consumers that need the full ordered
// member list (serialize, diff, the reactor filter chain).
type MemberState struct {
	Value    string
	Inactive bool
}

// GetMultiValuesState returns every member of a leaf-list in order, each tagged
// with whether it is deactivated. Unlike GetSlice/GetMultiValues it does NOT
// drop deactivated members -- it is the structural view. An absent list
// returns nil. A retained empty list returns a non-nil slice of length zero.
func (t *Tree) GetMultiValuesState(name string) []MemberState {
	t.mu.RLock()
	defer t.mu.RUnlock()
	items, held := t.multiValues[name]
	// refuse-by-default: guards setBracketLine -- an absent list has no prior member state to preserve
	if !held {
		return nil
	}
	im := t.inactiveMembers[name]
	out := make([]MemberState, len(items))
	for i, v := range items {
		out[i] = MemberState{Value: v, Inactive: im[v]}
	}
	return out
}

// activeMembersLocked returns a copy of the active (non-deactivated) members of
// a leaf-list in order. Caller MUST hold t.mu (read or write).
func (t *Tree) activeMembersLocked(name string) []string {
	items := t.multiValues[name]
	if len(items) == 0 {
		return slices.Clone(items)
	}
	im := t.inactiveMembers[name]
	if len(im) == 0 {
		out := make([]string, len(items))
		copy(out, items)
		return out
	}
	out := make([]string, 0, len(items))
	for _, v := range items {
		if !im[v] {
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Clone creates a deep copy of the Tree.
// Used by migrations to safely transform config without affecting original.
func (t *Tree) Clone() *Tree {
	if t == nil {
		return nil
	}

	t.mu.RLock()
	defer t.mu.RUnlock()

	clone := NewTree()
	clone.inactive = t.inactive

	// Clone values
	maps.Copy(clone.values, t.values)

	// Clone multiValues
	for k, v := range t.multiValues {
		copied := make([]string, len(v))
		copy(copied, v)
		clone.multiValues[k] = copied
	}

	maps.Copy(clone.mirrored, t.mirrored)
	maps.Copy(clone.storedSecrets, t.storedSecrets)
	t.cloneCommentsLocked(clone)

	// Clone inactiveValues (leaf-level deactivation markers)
	maps.Copy(clone.inactiveValues, t.inactiveValues)

	// Clone inactiveMembers (per-member leaf-list deactivation markers)
	for name, members := range t.inactiveMembers {
		copied := make(map[string]bool, len(members))
		maps.Copy(copied, members)
		clone.inactiveMembers[name] = copied
	}

	// Clone containers (deep). v.Clone() takes v.mu.RLock(); a different
	// mutex from t.mu, so no reentrancy risk.
	for k, v := range t.containers {
		clone.containers[k] = v.Clone()
	}

	// Clone lists (deep)
	for listName, entries := range t.lists {
		clone.lists[listName] = make(map[string]*Tree)
		for entryKey, entryTree := range entries {
			clone.lists[listName][entryKey] = entryTree.Clone()
		}
	}

	// Clone listOrder
	for k, v := range t.listOrder {
		copied := make([]string, len(v))
		copy(copied, v)
		clone.listOrder[k] = copied
	}

	// Clone listWritten
	for listName, written := range t.listWritten {
		clone.listWritten[listName] = maps.Clone(written)
	}

	// Clone valuesOrder
	if len(t.valuesOrder) > 0 {
		clone.valuesOrder = make([]string, len(t.valuesOrder))
		copy(clone.valuesOrder, t.valuesOrder)
	}

	return clone
}

// GetFlex returns a value from either leaf values or the first multiValue.
// Used for Flex nodes that can be parsed as either Set() or AppendValue().
func (t *Tree) GetFlex(name string) (string, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if v, ok := t.values[name]; ok {
		return v, true
	}
	if mv := t.multiValues[name]; len(mv) > 0 {
		return mv[0], true
	}
	return "", false
}

// GetContainer returns a nested container.
func (t *Tree) GetContainer(name string) *Tree {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.containers[name]
}

// GetContainerPath resolves a PathSep-separated container path (e.g.
// "traffic/usage"), walking one container level per segment. Returns nil if any
// segment is absent. A single-segment path is equivalent to GetContainer.
func (t *Tree) GetContainerPath(path string) *Tree {
	cur := t
	for _, seg := range SplitPath(path) {
		if cur == nil {
			return nil
		}
		cur = cur.GetContainer(seg)
	}
	return cur
}

// SetContainer sets a nested container.
func (t *Tree) SetContainer(name string, child *Tree) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.containers[name] = child
}

// ContainerNames returns the names of all nested containers.
func (t *Tree) ContainerNames() []string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	names := make([]string, 0, len(t.containers))
	for k := range t.containers {
		names = append(names, k)
	}
	slices.Sort(names)
	return names
}

// ListNames returns the names of all nested lists, sorted. A reader that must
// visit every kind under a container of per-kind lists (`interface ethernet`,
// `interface dummy`, ...) derives the kinds from the tree rather than naming
// them.
func (t *Tree) ListNames() []string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	names := make([]string, 0, len(t.lists))
	for k := range t.lists {
		names = append(names, k)
	}
	slices.Sort(names)
	return names
}

// CollectContainerPaths returns all container paths present in the tree,
// recursively walking nested containers, plus the path of each list a
// container holds (the list itself, never its entries), so a plugin can own a
// list under a shared root and auto-load only when that list is configured
// (policy routing's `policy/route` beside the filter lists under `policy`).
// Paths use the config package's PathSep ("/"), matching ExtractConfigSubtree
// and the plugin auto-loader.
// Example: tree with fib { kernel { } } and policy { route R { } } returns
// ["fib", "fib/kernel", "policy", "policy/route"].
// Plugin ConfigRoots MUST use the same separator for auto-load matching.
func CollectContainerPaths(t *Tree) []string {
	var paths []string
	collectPaths(t, "", &paths)
	return paths
}

func collectPaths(t *Tree, prefix string, paths *[]string) {
	for _, name := range t.ContainerNames() {
		path := name
		if prefix != "" {
			path = AppendPath(prefix, name)
		}
		*paths = append(*paths, path)
		child := t.GetContainer(name)
		if child != nil {
			collectPaths(child, path, paths)
		}
	}
	for _, name := range t.ListNames() {
		if len(t.GetList(name)) == 0 {
			continue
		}
		path := name
		if prefix != "" {
			path = AppendPath(prefix, name)
		}
		*paths = append(*paths, path)
	}
}

// RemoveContainer removes a nested container and returns it.
// Returns nil if the container doesn't exist.
func (t *Tree) RemoveContainer(name string) *Tree {
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.containers[name]
	delete(t.containers, name)
	return c
}

// MergeContainer merges a container into existing one (or creates if not exists).
// This handles the case of multiple same-named blocks in config (e.g., multiple announce blocks).
//
// Called during config parsing/migration. Holds t.mu across the whole
// operation so a concurrent RemoveContainer/SetContainer cannot orphan
// `existing` mid-merge; recursive merges into sub-containers acquire the
// sub-container's own lock in parent-then-child order. `child` is the
// caller's (not yet shared) tree and is not locked.
//
// schema is the container's schema node, which tells a leaf-list that is an
// ordered sequence (its repeats kept) from a set (one copy of each member).
// A caller with no schema passes nil, and every leaf-list then keeps its
// repeats: without the schema a set cannot be told from a sequence, and
// keeping a repeat loses nothing while dropping one can drop a prepend.
//
// It answers an error when the merge would deactivate a member an ordered
// sequence repeats, the one state DeactivateMultiValue refuses: the marker is
// keyed by value, so it would deactivate every copy, and the file would not
// load again. The tree is then partly merged, and the caller MUST discard it.
func (t *Tree) MergeContainer(name string, child *Tree, schema ChildProvider) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	existing := t.containers[name]
	if existing == nil {
		t.containers[name] = child
		return nil
	}
	return existing.mergeFrom(child, schema)
}

// mergeFrom merges the contents of `other` into t. Acquires t.mu itself;
// caller MUST NOT hold t.mu on t, but MAY hold t's ancestor's lock --
// this is how MergeContainer drives the recursive descent.
//
// Lock order invariant: parent first, child second. Every caller of
// mergeFrom must respect this order. There is no code path that takes
// a child mutex before its parent; if one is added, deadlock is possible.
// `other` is assumed caller-owned and unshared.
func (t *Tree) mergeFrom(other *Tree, schema ChildProvider) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if err := t.checkMergedRepeatsLocked(other, schema); err != nil {
		return err
	}
	t.orderMergedValuesLocked(other)
	maps.Copy(t.values, other.values)
	for k := range other.values {
		if other.inactiveValues[k] {
			t.inactiveValues[k] = true
		} else {
			delete(t.inactiveValues, k)
		}
	}
	for k, inactive := range other.inactiveValues {
		if inactive {
			t.inactiveValues[k] = true
		}
	}
	maps.Copy(t.storedSecrets, other.storedSecrets)
	t.mergeCommentsLocked(other)
	// The second block's leaf-list statements accumulate onto the first's, as
	// repeated statements in one block do (RFC 7950 Section 7.7): a set keeps
	// one copy of each member, an ordered sequence keeps its repeats, and a
	// member deactivated in either block stays deactivated.
	for k, v := range other.multiValues {
		if keepsRepeats(schema, k) {
			t.multiValues[k] = append(t.multiValues[k], v...)
		} else {
			for _, member := range v {
				if !slices.Contains(t.multiValues[k], member) {
					t.multiValues[k] = append(t.multiValues[k], member)
				}
			}
		}
		for member := range other.inactiveMembers[k] {
			if t.inactiveMembers[k] == nil {
				t.inactiveMembers[k] = make(map[string]bool)
			}
			t.inactiveMembers[k][member] = true
		}
	}
	// A mirrored leaf-list on either side now holds the appended members, and
	// the copied value is other's mirror alone: re-derive it from the members.
	maps.Copy(t.mirrored, other.mirrored)
	for k := range t.mirrored {
		t.syncMultiValueToValueLocked(k)
	}
	for k, v := range other.containers {
		if existing := t.containers[k]; existing != nil {
			// existing.mu is a different lock from t.mu; recurse in
			// parent-then-child order (we still hold t.mu here).
			if err := existing.mergeFrom(v, childSchema(schema, k)); err != nil {
				return err
			}
			if v.IsInactive() {
				existing.SetInactive(true)
			}
		} else {
			t.containers[k] = v
		}
	}
	for k, v := range other.lists {
		if t.lists[k] == nil {
			t.lists[k] = v
			t.listOrder[k] = other.listOrder[k]
			delete(t.listWritten, k)
			for key, written := range other.listWritten[k] {
				t.setListEntryKeyLocked(k, key, written)
			}
			continue
		}
		sequence := keepsRepeatedEntries(schema, k)
		for _, key := range other.listOrder[k] {
			written := other.listEntryKeyLocked(k, key)
			if sequence {
				// A sequence keeps an entry written under a key it already
				// holds, as its parser does: the second block's entries
				// follow the first's, and none replaces another.
				t.addListEntryLocked(k, written, v[key])
				continue
			}
			replaced, exists := t.lists[k][key]
			if exists && t.listEntryKeyLocked(k, key) != written {
				// One storage key, two written keys: one entry is a repeat
				// under a generated key, the other was written with that
				// spelling (`hop "x#1"` beside the second `hop x`). They are
				// two entries, so neither replaces the other.
				t.addListEntryLocked(k, written, v[key])
				continue
			}
			if exists && schema != nil {
				if il, isInline := schema.Get(k).(*InlineListNode); isInline {
					if allowsDuplicateInlineListEntry(il, replaced, v[key]) {
						t.addListEntryLocked(k, written, v[key])
						continue
					}
				}
			}
			if !exists {
				t.listOrder[k] = append(t.listOrder[k], key)
			}
			if exists {
				v[key].keepBlockCommentsOf(replaced)
			}
			t.lists[k][key] = v[key]
			// The entry now stored under key is other's, written as other wrote it.
			t.setListEntryKeyLocked(k, key, written)
		}
	}
	return nil
}

// orderMergedValuesLocked records, in t's insertion order, each value name
// other orders that t does not hold yet, so Values reports the values a merge
// brings: Values answers the recorded order alone once it holds a name, and a
// value copied into the map without it was a statement of the second block
// (`family { ipv6 unicast; }` after `family { ipv4 unicast; }`) no reader
// that enumerates the block ever saw. It MUST run before the values are
// copied. A tree that holds values and records no order is left as it is:
// Values lists the whole map for it, the merged values included. Caller holds
// t.mu, and holds the only reference to other.
func (t *Tree) orderMergedValuesLocked(other *Tree) {
	if len(t.valuesOrder) == 0 && len(t.values) > 0 {
		return
	}
	for _, name := range other.valuesOrder {
		if _, held := t.values[name]; held {
			continue
		}
		if _, set := other.values[name]; set {
			t.valuesOrder = append(t.valuesOrder, name)
		}
	}
}

// checkMergedRepeatsLocked answers an error when merging other into t would
// leave a deactivated member that the merged list holds more than once: a
// repeat the ordered sequence keeps, with a marker from either side. Caller
// holds t.mu.
func (t *Tree) checkMergedRepeatsLocked(other *Tree, schema ChildProvider) error {
	for k, v := range other.multiValues {
		if !keepsRepeats(schema, k) {
			continue
		}
		merged := slices.Concat(t.multiValues[k], v)
		for _, marks := range []map[string]bool{t.inactiveMembers[k], other.inactiveMembers[k]} {
			for member := range marks {
				if n := multiValueOccurrences(merged, member); n > 1 {
					return fmt.Errorf("%s: deactivated member %q is listed %d times once the repeated blocks are merged; "+
						"%s is an ordered list that keeps repeated members, so ze cannot tell which copy is deactivated. "+
						"Fix: write the %s list once, in one block, or remove the line \"inactive: %s %s;\"",
						k, member, n, k, k, k, member)
				}
			}
		}
	}
	return nil
}

// keepsRepeats reports whether a merge keeps repeated members of the
// leaf-list name under schema: an ordered sequence (ze:ordered) does, a set
// does not. With no schema, or a schema that does not name the leaf-list, the
// answer is unknown and repeats are kept, so a merge never drops a member it
// cannot prove redundant.
func keepsRepeats(schema ChildProvider, name string) bool {
	if schema == nil {
		return true
	}
	switch n := schema.Get(name).(type) {
	case *BracketLeafListNode:
		return n.Ordered
	case *ValueOrArrayNode:
		return n.Ordered
	}
	return true
}

// keepsRepeatedEntries reports whether a merge keeps every entry of the list
// name under schema: a list or a flex block the schema declares a sequence
// (ze:ordered) keeps an entry written under a key it already holds. Any other
// list holds one entry per key, so with no schema, or a schema that declares
// no sequence there, the merged entry replaces the one stored under its key.
func keepsRepeatedEntries(schema ChildProvider, name string) bool {
	if schema == nil {
		return false
	}
	switch n := schema.Get(name).(type) {
	case *ListNode:
		return n.Ordered
	case *FlexNode:
		return n.Ordered
	case *InlineListNode:
		return n.Ordered
	}
	return false
}

// childSchema answers the schema node of the container name under schema, or
// nil when there is none.
func childSchema(schema ChildProvider, name string) ChildProvider {
	if schema == nil {
		return nil
	}
	child, ok := schema.Get(name).(ChildProvider)
	if !ok {
		return nil
	}
	return child
}

// GetList returns a list: its entries by storage key. A storage key is the key
// as written, except for an entry AddListEntry stored under a generated key;
// ListEntryKey answers the key as written for either.
func (t *Tree) GetList(name string) map[string]*Tree {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.lists[name]
}

// AddListEntry adds an entry to a list, after the entries it already holds.
// For a list whose YANG key names several leaves, key is the entry's
// canonical address (list_key.go), so two entries differing in any key leaf
// are two keys.
//
// A list holds one entry per storage key. When key is already taken (an
// ADD-PATH route written twice under one prefix, an inactive entry beside an
// active one), the entry is stored under a generated key, `key#N` with the
// first free N, and the tree records that it was written as key. The storage
// key is the entry's address in this tree: the key of GetList's map, of
// GetListOrdered and of every path that reaches the entry. The hierarchical
// printer writes the key as written, never a generated key. The set form
// addresses every entry by its storage key, and for an entry stored under a
// generated key it writes a `!list-key` record line naming the key as written
// (list_repeat.go). The storage key's spelling says nothing: ListEntryKey
// answers the key as written. A caller that copies an entry from another tree
// MUST pass that tree's ListEntryKey, not its storage key.
func (t *Tree) AddListEntry(name, key string, entry *Tree) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.addListEntryLocked(name, key, entry)
}

// addListEntryLocked is AddListEntry for a caller that holds t.mu.
func (t *Tree) addListEntryLocked(name, key string, entry *Tree) {
	if t.lists[name] == nil {
		t.lists[name] = make(map[string]*Tree)
	}

	storageKey := key
	if _, taken := t.lists[name][key]; taken {
		// The loop ends at the first free N: a list of n entries leaves one
		// free among 1..n+1.
		for i := 1; ; i++ {
			var bk textbuf.Buffer
			storageKey = bk.Reset().Str(key).Byte('#').Int(int64(i)).String()
			if _, taken := t.lists[name][storageKey]; !taken {
				break
			}
		}
	}

	t.setListEntryKeyLocked(name, storageKey, key)
	t.listOrder[name] = append(t.listOrder[name], storageKey)
	t.lists[name][storageKey] = entry
}

// ListEntryKey returns the key the operator wrote for the entry of list name
// stored under storageKey: storageKey itself, unless AddListEntry generated it
// for a repeat of a key the list already held. Every printer writes this key,
// and every reader that compares an entry's key with a value (a family, a
// prefix, KeyDefault) compares this one.
func (t *Tree) ListEntryKey(name, storageKey string) string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.listEntryKeyLocked(name, storageKey)
}

// listEntryKeyLocked is ListEntryKey for a caller that holds t.mu, or that
// holds the only reference to t: a tree under construction or a merge source
// no other goroutine can reach (TreeFromPluginMap, mergeFrom's other).
func (t *Tree) listEntryKeyLocked(name, storageKey string) string {
	if written, generated := t.listWritten[name][storageKey]; generated {
		return written
	}
	return storageKey
}

// setListEntryKeyLocked records that the entry of list name stored under
// storageKey was written as written, and drops the record when the two are
// one key. Caller MUST hold t.mu, or hold the only reference to t: a tree
// under construction that no other goroutine can reach yet, as
// TreeFromPluginMap's trees are until it returns.
func (t *Tree) setListEntryKeyLocked(name, storageKey, written string) {
	if storageKey == written {
		delete(t.listWritten[name], storageKey)
		return
	}
	if t.listWritten == nil {
		t.listWritten = make(map[string]map[string]string)
	}
	if t.listWritten[name] == nil {
		t.listWritten[name] = make(map[string]string)
	}
	t.listWritten[name][storageKey] = written
}

// promoteListRepeats stores under its written key every entry of list name
// that holds a generated storage key while no entry holds the written key,
// earliest entry first, until no such entry is left. Removing entries can leave such an entry:
// `inactive: hop 192.0.2.1 { }` then `hop 192.0.2.1 { }` leaves the active hop
// under a generated key once PruneInactive removed the inactive one, and a
// reader of GetList or of the lowered map would take that key for the hop.
// The caller MUST have finished removing by storage key: a promoted entry
// changes storage key.
func (t *Tree) promoteListRepeats(name string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	written := t.listWritten[name]
	if len(written) == 0 {
		return
	}
	list := t.lists[name]
	// A promotion frees the storage key it leaves, and that key can be the
	// written key of an entry this pass already visited: the repeat of a
	// written `x#1`, stored as `x#1#1`, placed before the repeat of `x` stored
	// as `x#1`. So the pass runs again until it promotes nothing. Each
	// promotion deletes one record, so at most len(written)+1 passes run.
	for promoted := true; promoted; {
		promoted = false
		for i, storageKey := range t.listOrder[name] {
			key, generated := written[storageKey]
			if !generated {
				continue
			}
			if _, taken := list[key]; taken {
				continue
			}
			entry, stored := list[storageKey]
			if !stored {
				continue
			}
			list[key] = entry
			delete(list, storageKey)
			delete(written, storageKey)
			t.listOrder[name][i] = key
			promoted = true
		}
	}
}

// ListSubtree returns a new tree that holds list name of t and nothing else:
// the same entries, not copies, under the same storage keys, in the same
// order and written as t wrote them. A caller that prints one list on its own
// uses it, so the list prints as it does inside t. The caller MUST NOT edit
// the entries through the returned tree.
func (t *Tree) ListSubtree(name string) *Tree {
	t.mu.RLock()
	defer t.mu.RUnlock()

	only := NewTree()
	if len(t.lists[name]) == 0 {
		return only
	}
	only.lists[name] = maps.Clone(t.lists[name])
	only.listOrder[name] = slices.Clone(t.listOrder[name])
	if written := t.listWritten[name]; len(written) > 0 {
		only.listWritten[name] = maps.Clone(written)
	}
	return only
}

// GetListOrdered returns list entries in insertion order. Key is the storage
// key (AddListEntry); ListEntryKey answers the key as written.
func (t *Tree) GetListOrdered(name string) []struct {
	Key   string
	Value *Tree
} {
	t.mu.RLock()
	defer t.mu.RUnlock()
	order := t.listOrder[name]
	list := t.lists[name]
	if list == nil {
		return nil
	}
	result := make([]struct {
		Key   string
		Value *Tree
	}, 0, len(order))
	for _, key := range order {
		if entry, ok := list[key]; ok {
			result = append(result, struct {
				Key   string
				Value *Tree
			}{key, entry})
		}
	}
	return result
}

// ListKeys returns the keys for a list (e.g., neighbor IPs).
func (t *Tree) ListKeys(name string) []string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	list := t.lists[name]
	if list == nil {
		return nil
	}
	keys := make([]string, 0, len(list))
	for k := range list {
		keys = append(keys, k)
	}
	return keys
}

// Values returns all value keys in insertion order (for iterating Freeform entries).
func (t *Tree) Values() []string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if len(t.valuesOrder) > 0 {
		out := make([]string, len(t.valuesOrder))
		copy(out, t.valuesOrder)
		return out
	}
	keys := make([]string, 0, len(t.values))
	for k := range t.values {
		keys = append(keys, k)
	}
	return keys
}

// MultiValueNames returns the names held in multiValues, sorted.
//
// Values() answers the keys of the scalar `values` map and nothing else, so a
// leaf the parser routed to multiValues -- every ze:syntax "flex" node written
// as `<keyword> <word>;` lands there (parser.go, the Flex branch) -- is
// reachable by name through GetFlex and invisible to a caller enumerating the
// node. That gap is how the ExaBGP migration dropped `capability { aigp
// enable; }` without a word: it read the keywords it knew and had no way to see
// the rest (plan/journal/silent-fall-through.md).
//
// Sorted rather than in insertion order, because multiValues records none.
func (t *Tree) MultiValueNames() []string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	names := make([]string, 0, len(t.multiValues))
	for k := range t.multiValues {
		names = append(names, k)
	}
	slices.Sort(names)
	return names
}

// GetOrCreateContainer returns an existing container or creates a new one.
// Used by migrations to ensure a container exists before adding to it.
func (t *Tree) GetOrCreateContainer(name string) *Tree {
	t.mu.Lock()
	defer t.mu.Unlock()
	if c := t.containers[name]; c != nil {
		return c
	}
	c := NewTree()
	t.containers[name] = c
	return c
}

// RemoveListEntry removes and returns a specific list entry.
// Returns nil if the entry doesn't exist.
func (t *Tree) RemoveListEntry(listName, key string) *Tree {
	t.mu.Lock()
	defer t.mu.Unlock()

	list := t.lists[listName]
	if list == nil {
		return nil
	}
	entry, exists := list[key]
	if !exists {
		return nil
	}
	delete(list, key)
	delete(t.listWritten[listName], key)

	// Remove from order
	newOrder := make([]string, 0, len(t.listOrder[listName]))
	for _, k := range t.listOrder[listName] {
		if k != key {
			newOrder = append(newOrder, k)
		}
	}
	t.listOrder[listName] = newOrder

	return entry
}

// RemoveList removes a nested list and its recorded entry order.
func (t *Tree) RemoveList(name string) {
	t.removeListPresent(name)
}

func (t *Tree) removeListPresent(name string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	existed := len(t.lists[name]) > 0
	delete(t.lists, name)
	delete(t.listOrder, name)
	delete(t.listWritten, name)
	return existed
}

func (t *Tree) getListEntry(name, key string) *Tree {
	t.mu.RLock()
	defer t.mu.RUnlock()
	list := t.lists[name]
	if list == nil {
		return nil
	}
	return list[key]
}

// RemovePath removes the node addressed by path from the tree and reports
// whether a matching node existed and was removed.
//
// Segments are separated by PathSep ("/"), with any leading separator trimmed.
// Each segment is either a plain name or "listName[key]". Intermediate segments
// descend through containers and list entries; the terminal segment removes a
// list entry (for "listName[key]") or a matching container, whole list, or leaf.
func (t *Tree) RemovePath(path string) bool {
	if t == nil {
		return false
	}
	trimmed := strings.TrimLeft(path, PathSep)
	if trimmed == "" {
		return false
	}
	segments := splitTreePath(trimmed)
	if len(segments) == 0 {
		return false
	}

	cur := t
	for _, seg := range segments[:len(segments)-1] {
		name, key, isList, ok := parseTreePathSegment(seg)
		if !ok {
			return false
		}
		if isList {
			cur = cur.getListEntry(name, key)
		} else {
			cur = cur.GetContainer(name)
		}
		if cur == nil {
			return false
		}
	}

	name, key, isList, ok := parseTreePathSegment(segments[len(segments)-1])
	if !ok {
		return false
	}
	if isList {
		return cur.RemoveListEntry(name, key) != nil
	}
	if cur.RemoveContainer(name) != nil {
		return true
	}
	if cur.removeListPresent(name) {
		return true
	}
	return cur.removeValuePresent(name)
}

// RemoveWildcardPath removes every node matching path from the tree and
// reports whether at least one matching node existed and was removed.
//
// Segments follow RemovePath syntax, plus "listName[*]" to descend into every
// entry of listName (or remove the entire list when terminal). Paths with no
// "[*]" segment delegate directly to RemovePath.
func (t *Tree) RemoveWildcardPath(path string) bool {
	if t == nil {
		return false
	}
	trimmed := strings.TrimLeft(path, PathSep)
	if trimmed == "" {
		return false
	}
	if !strings.Contains(trimmed, "[*]") {
		return t.RemovePath(trimmed)
	}
	segments := splitTreePath(trimmed)
	if len(segments) == 0 {
		return false
	}
	return removeWildcardSegments(t, segments)
}

// removeWildcardSegments walks segments recursively across wildcard list
// entries. Recursion depth is bounded by len(segments) from a single path.
func removeWildcardSegments(cur *Tree, segments []string) bool {
	if cur == nil {
		return false
	}
	if len(segments) == 0 {
		return false
	}
	name, key, isList, ok := parseTreePathSegment(segments[0])
	if !ok {
		return false
	}
	if len(segments) == 1 {
		if isList {
			if key == "*" {
				return cur.removeListPresent(name)
			}
			return cur.RemoveListEntry(name, key) != nil
		}
		if cur.RemoveContainer(name) != nil {
			return true
		}
		if cur.removeListPresent(name) {
			return true
		}
		return cur.removeValuePresent(name)
	}

	tail := segments[1:]
	if !isList {
		return removeWildcardSegments(cur.GetContainer(name), tail)
	}
	if key != "*" {
		return removeWildcardSegments(cur.getListEntry(name, key), tail)
	}
	entries := cur.listEntriesSnapshot(name)
	removed := false
	for _, entry := range entries {
		if removeWildcardSegments(entry, tail) {
			removed = true
		}
	}
	return removed
}

// hasWildcardPath reports whether at least one node matching path exists in t
// without mutating t, mirroring RemoveWildcardPath segment semantics.
func (t *Tree) hasWildcardPath(path string) bool {
	if t == nil {
		return false
	}
	trimmed := strings.TrimLeft(path, PathSep)
	if trimmed == "" {
		return false
	}
	segments := splitTreePath(trimmed)
	if len(segments) == 0 {
		return false
	}
	return hasWildcardSegments(t, segments)
}

func hasWildcardSegments(cur *Tree, segments []string) bool {
	if cur == nil {
		return false
	}
	if len(segments) == 0 {
		return false
	}
	name, key, isList, ok := parseTreePathSegment(segments[0])
	if !ok {
		return false
	}
	if len(segments) == 1 {
		if isList {
			if key == "*" {
				return len(cur.listEntriesSnapshot(name)) > 0
			}
			return cur.getListEntry(name, key) != nil
		}
		return cur.GetContainer(name) != nil || len(cur.listEntriesSnapshot(name)) > 0 || cur.hasValuePresent(name)
	}

	tail := segments[1:]
	if !isList {
		return hasWildcardSegments(cur.GetContainer(name), tail)
	}
	if key != "*" {
		return hasWildcardSegments(cur.getListEntry(name, key), tail)
	}
	for _, entry := range cur.listEntriesSnapshot(name) {
		if hasWildcardSegments(entry, tail) {
			return true
		}
	}
	return false
}

// listEntriesSnapshot returns a deterministic slice copy of all entry trees
// stored under list name.
func (t *Tree) listEntriesSnapshot(name string) []*Tree {
	t.mu.RLock()
	defer t.mu.RUnlock()
	list := t.lists[name]
	if len(list) == 0 {
		return nil
	}
	keys := make([]string, 0, len(list))
	for k := range list {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	entries := make([]*Tree, 0, len(keys))
	for _, k := range keys {
		entries = append(entries, list[k])
	}
	return entries
}

// SetLeafPath sets the leaf addressed by path to value when its parent
// container or list entry already exists in the tree, reporting whether the
// leaf was written. It never creates missing parent containers so setting a
// disable leaf (for example, "l2tp/enabled": "false") leaves an absent subtree
// absent.
func (t *Tree) SetLeafPath(path, value string) bool {
	if t == nil {
		return false
	}
	trimmed := strings.TrimLeft(path, PathSep)
	if trimmed == "" {
		return false
	}
	segments := splitTreePath(trimmed)
	if len(segments) == 0 {
		return false
	}

	cur := t
	for _, seg := range segments[:len(segments)-1] {
		name, key, isList, ok := parseTreePathSegment(seg)
		if !ok {
			return false
		}
		if isList {
			cur = cur.getListEntry(name, key)
		} else {
			cur = cur.GetContainer(name)
		}
		if cur == nil {
			return false
		}
	}

	leafName, _, isList, ok := parseTreePathSegment(segments[len(segments)-1])
	if !ok {
		return false
	}
	if isList {
		return false
	}
	cur.ClearLeafInactive(leafName)
	cur.Set(leafName, value)
	return true
}

// splitTreePath splits a leading-slash-trimmed tree path on PathSep, keeping
// separators inside "[...]" list keys intact (e.g. CIDR prefixes as keys).
// Returns nil if any segment is empty or brackets are unbalanced.
func splitTreePath(path string) []string {
	var segments []string
	depth := 0
	start := 0
	for i := range len(path) {
		switch path[i] {
		case '[':
			depth++
		case ']':
			if depth == 0 {
				return nil
			}
			depth--
		case '/':
			if depth == 0 {
				if i == start {
					return nil
				}
				segments = append(segments, path[start:i])
				start = i + 1
			}
		}
	}
	if depth != 0 {
		return nil
	}
	if start >= len(path) {
		return nil
	}
	segments = append(segments, path[start:])
	return segments
}

// parseTreePathSegment parses one path segment as either "name" or
// "listName[key]". Returns ok=false for empty or malformed segments.
func parseTreePathSegment(seg string) (name, key string, isList, ok bool) {
	if seg == "" {
		return "", "", false, false
	}
	openIdx := strings.IndexByte(seg, '[')
	if openIdx < 0 {
		if strings.IndexByte(seg, ']') >= 0 {
			return "", "", false, false
		}
		return seg, "", false, true
	}
	if openIdx == 0 {
		return "", "", false, false
	}
	if seg[len(seg)-1] != ']' {
		return "", "", false, false
	}
	key = seg[openIdx+1 : len(seg)-1]
	if key == "" {
		return "", "", false, false
	}
	return seg[:openIdx], key, true, true
}

// errListEntryExists refuses a rename or copy onto a list entry that exists.
// No keyword overwrites it, so the refusal names the only way through
// (spec-session-editor-file-mode-parity AC-30).
func errListEntryExists(key, listName string) error {
	return fmt.Errorf("%s already exists in %s: delete it first", key, listName)
}

// listEntryTakenLocked refuses a rename or copy onto the storage key key of
// list listName, which an entry holds. When that entry is a repeat stored
// under a generated key, nothing is written key, so the refusal names the key
// the entry was written under: "x#1 already exists" alone names an entry the
// operator cannot find in the file. Caller MUST hold t.mu.
func (t *Tree) listEntryTakenLocked(listName, key string) error {
	written := t.listEntryKeyLocked(listName, key)
	if written == key {
		return errListEntryExists(key, listName)
	}
	return fmt.Errorf("%s already exists in %s: %s is the address of a repeated %s written %s; "+
		"delete that entry first, or choose another key", key, listName, key, listName, written)
}

// RenameListEntry changes the key of a list entry, preserving its subtree and position.
// Returns an error if the old key does not exist or the new key already exists.
func (t *Tree) RenameListEntry(listName, oldKey, newKey string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	list := t.lists[listName]
	if list == nil {
		return fmt.Errorf("list %s not found", listName)
	}
	entry, exists := list[oldKey]
	if !exists {
		return fmt.Errorf("%s not found in %s", oldKey, listName)
	}
	if _, exists := list[newKey]; exists {
		return t.listEntryTakenLocked(listName, newKey)
	}

	// Move entry to new key
	list[newKey] = entry
	delete(list, oldKey)
	// The entry is now written as newKey, whatever key it was a repeat of.
	delete(t.listWritten[listName], oldKey)
	delete(t.listWritten[listName], newKey)

	// Replace old key with new key at same position in order
	for i, k := range t.listOrder[listName] {
		if k == oldKey {
			t.listOrder[listName][i] = newKey
			break
		}
	}

	return nil
}

// CopyListEntry clones a list entry under a new key, appended after the source.
// Returns an error if the source key does not exist or the target key already exists.
func (t *Tree) CopyListEntry(listName, srcKey, dstKey string) error {
	t.mu.Lock()

	list := t.lists[listName]
	if list == nil {
		t.mu.Unlock()
		return fmt.Errorf("list %s not found", listName)
	}
	entry, exists := list[srcKey]
	if !exists {
		t.mu.Unlock()
		return fmt.Errorf("%s not found in %s", srcKey, listName)
	}
	if _, exists := list[dstKey]; exists {
		err := t.listEntryTakenLocked(listName, dstKey)
		t.mu.Unlock()
		return err
	}

	// Release t.mu before entry.Clone() to avoid holding t.mu while
	// acquiring entry.mu.RLock(). Lock order: clone under entry.mu, then
	// re-acquire t.mu to mutate our own maps.
	t.mu.Unlock()
	cloned := entry.Clone()
	t.mu.Lock()
	defer t.mu.Unlock()

	// Re-check invariants after re-acquiring the lock. srcKey may have
	// been removed or rename-collapsed; dstKey may have been inserted
	// concurrently.
	list = t.lists[listName]
	if list == nil {
		return fmt.Errorf("list %s vanished during clone", listName)
	}
	if _, stillThere := list[srcKey]; !stillThere {
		return fmt.Errorf("%s removed from %s during clone", srcKey, listName)
	}
	if _, exists := list[dstKey]; exists {
		return t.listEntryTakenLocked(listName, dstKey)
	}
	list[dstKey] = cloned
	delete(t.listWritten[listName], dstKey)
	order := t.listOrder[listName]
	for i, k := range order {
		if k != srcKey {
			continue
		}
		newOrder := make([]string, 0, len(order)+1)
		newOrder = append(newOrder, order[:i+1]...)
		newOrder = append(newOrder, dstKey)
		newOrder = append(newOrder, order[i+1:]...)
		t.listOrder[listName] = newOrder
		break
	}

	return nil
}

// InsertListEntry moves the existing entry key of list listName directly before
// or after the existing entry ref: position is InsertBefore or InsertAfter, and
// both keys are storage keys. Only the recorded order changes: entry payloads,
// written keys, every other list and the relative order of the entries it does
// not name stay as they were. A refusal changes nothing.
func (t *Tree) InsertListEntry(listName, key, position, ref string) error {
	if position != InsertBefore && position != InsertAfter {
		return fmt.Errorf("invalid position %q for an entry of %s (use before, after)", position, listName)
	}
	if key == ref {
		return fmt.Errorf("%s cannot be placed beside itself in %s", key, listName)
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	list := t.lists[listName]
	if list == nil {
		return fmt.Errorf("list %s not found", listName)
	}
	if _, exists := list[key]; !exists {
		return fmt.Errorf("%s not found in %s", key, listName)
	}
	if _, exists := list[ref]; !exists {
		return fmt.Errorf("%s not found in %s", ref, listName)
	}

	order := t.listOrder[listName]
	reordered := make([]string, 0, len(order))
	for _, k := range order {
		switch k {
		case key:
		case ref:
			if position == InsertBefore {
				reordered = append(reordered, key, ref)
			} else {
				reordered = append(reordered, ref, key)
			}
		default:
			reordered = append(reordered, k)
		}
	}
	t.listOrder[listName] = reordered
	return nil
}

// RepositionListEntries restores selected keys' positions from source without
// changing entry payloads or the relative order of any unselected keys.
// Selected keys follow their nearest surviving unselected predecessor in source;
// those with no predecessor go first. Keys absent from either recorded order
// are left alone. Safe for concurrent use; callers MUST keep keys unchanged
// until this call returns.
func (t *Tree) RepositionListEntries(name string, keys []string, source *Tree) {
	if t == source {
		return
	}
	if len(keys) == 0 {
		return
	}
	source.mu.RLock()
	order := slices.Clone(source.listOrder[name])
	source.mu.RUnlock()

	t.mu.Lock()
	defer t.mu.Unlock()
	current := t.listOrder[name]
	present := make(map[string]bool, len(current))
	for _, key := range current {
		present[key] = true
	}
	selected := make(map[string]bool, len(keys))
	for _, key := range keys {
		if present[key] && t.lists[name][key] != nil {
			selected[key] = false
		}
	}
	var first []string
	after := make(map[string][]string)
	predecessor, anchored := "", false
	for _, key := range order {
		if !present[key] {
			continue
		}
		placed, moving := selected[key]
		if moving {
			if placed {
				continue
			}
			selected[key] = true
			if anchored {
				after[predecessor] = append(after[predecessor], key)
			} else {
				first = append(first, key)
			}
		} else {
			predecessor, anchored = key, true
		}
	}
	if len(first) == 0 && len(after) == 0 {
		return
	}
	reordered := make([]string, 0, len(current))
	reordered = append(reordered, first...)
	for _, key := range current {
		if selected[key] {
			continue
		}
		reordered = append(reordered, key)
		reordered = append(reordered, after[key]...)
		delete(after, key)
	}
	t.listOrder[name] = reordered
}

// Insert position constants for InsertMultiValue. InsertListEntry takes the
// before and after ones.
const (
	InsertFirst  = "first"
	InsertLast   = "last"
	InsertBefore = "before"
	InsertAfter  = "after"
)

// KeepEmptyList marks a leaf-list whose reference source refuses an empty
// list. A writer MUST call it only for such a leaf and only when writing the
// leaf or editing a member that exists. Delete still removes the entire leaf.
func (t *Tree) KeepEmptyList(name string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.mirrored[name] = mirrorKeepEmpty
	if len(t.multiValues[name]) == 0 {
		t.syncMultiValueToValueLocked(name)
	}
}

// syncMultiValueToValueLocked updates the values map to match multiValues for
// a key, mirroring only the ACTIVE members (deactivated members are excluded,
// consistent with the effective-config accessors). Caller MUST hold t.mu.Lock().
func (t *Tree) syncMultiValueToValueLocked(name string) {
	if len(t.multiValues[name]) == 0 {
		if t.mirrored[name] == mirrorKeepEmpty {
			t.multiValues[name] = []string{}
			t.storeValueLocked(name, EmptyLeafList)
			return
		}
		delete(t.multiValues, name)
		delete(t.mirrored, name)
	} else if t.mirrored[name] == 0 {
		t.mirrored[name] = mirrorMembers
	}
	active := t.activeMembersLocked(name)
	if len(active) == 0 {
		delete(t.values, name)
		return
	}
	t.storeValueLocked(name, JoinLeafListMembers(active))
}

// InsertMultiValue inserts a value into a multi-value list at the specified position.
// position must be "first", "last", "before", or "after".
// ref is the reference value for before/after (ignored for first/last).
func (t *Tree) InsertMultiValue(name, value, position, ref string) error {
	if !isValidInsertPosition(position) {
		return fmt.Errorf("invalid position %q (use first, last, before, after)", position)
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	items := t.multiValues[name]
	if multiValueIndex(items, value) >= 0 {
		return fmt.Errorf("%q already exists in %s", value, name)
	}

	switch position {
	case InsertFirst:
		t.multiValues[name] = append([]string{value}, items...)
	case InsertLast:
		t.multiValues[name] = append(items, value)
	case InsertBefore, InsertAfter:
		idx := multiValueIndex(items, ref)
		if idx < 0 {
			return fmt.Errorf("%q not found in %s", ref, name)
		}
		insertAt := idx
		if position == InsertAfter {
			insertAt = idx + 1
		}
		newItems := make([]string, 0, len(items)+1)
		newItems = append(newItems, items[:insertAt]...)
		newItems = append(newItems, value)
		newItems = append(newItems, items[insertAt:]...)
		t.multiValues[name] = newItems
	}

	t.syncMultiValueToValueLocked(name)
	return nil
}

// AddMultiValueMember appends a member to a leaf-list if not already present
// (JunOS add-member semantics: each set appends, duplicates are no-ops).
// A member already present in deactivated form also counts as present — set
// does not re-activate it (the deactivation marker is left untouched). Keeps
// the scalar values map in sync (joined copy) like InsertMultiValue.
func (t *Tree) AddMultiValueMember(name, value string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	items := t.multiValues[name]
	if multiValueIndex(items, value) >= 0 {
		return
	}
	t.multiValues[name] = append(items, value)
	t.syncMultiValueToValueLocked(name)
}

// HasMultiValueMember reports whether a leaf-list contains a member
// (in active or deactivated form).
func (t *Tree) HasMultiValueMember(name, value string) bool {
	present, _ := t.MultiValueMemberState(name, value)
	return present
}

// MultiValueMemberState reports whether a leaf-list member is present and
// whether it is deactivated. Used by commit-time apply logic to make member
// operations idempotent (desired state already reached is not an error).
func (t *Tree) MultiValueMemberState(name, value string) (present, inactive bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if multiValueIndex(t.multiValues[name], value) >= 0 {
		return true, t.inactiveMembers[name][value]
	}
	return false, false
}

// RemoveMultiValueMember removes one member from a leaf-list. Returns false if
// the member is not present. Also clears any deactivation marker for it. Keeps
// the scalar mirror in sync. KeepEmptyList retains a list with no members.
func (t *Tree) RemoveMultiValueMember(name, value string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	items := t.multiValues[name]
	idx := multiValueIndex(items, value)
	if idx < 0 {
		return false
	}
	t.multiValues[name] = append(items[:idx], items[idx+1:]...)
	if im := t.inactiveMembers[name]; im != nil {
		delete(im, value)
		if len(im) == 0 {
			delete(t.inactiveMembers, name)
		}
	}
	delete(t.leafComments, leafCommentKey{name: name, member: value})
	t.syncMultiValueToValueLocked(name)
	if _, held := t.multiValues[name]; !held {
		// The last member took the leaf statement with it.
		t.dropLeafCommentsLocked(name)
	}
	return true
}

// DeactivateMultiValue marks a leaf-list member deactivated out-of-band (the
// member value stays clean in multiValues). Returns an error if the value is
// already deactivated or not found.
func (t *Tree) DeactivateMultiValue(name, value string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if multiValueIndex(t.multiValues[name], value) < 0 {
		return fmt.Errorf("%q not found in %s", value, name)
	}
	// A repeated value cannot be deactivated unambiguously: inactiveMembers is
	// value-keyed, so marking it would deactivate EVERY copy. A set never repeats a
	// value; only an ordered ze:ordered sequence (AS_PATH, MPLS labels) can, and
	// there the operator must edit the whole list, not one ambiguous copy. Fail
	// closed so a stray inactive: on a duplicate cannot silently blank the sequence.
	if n := multiValueOccurrences(t.multiValues[name], value); n > 1 {
		return fmt.Errorf("cannot deactivate %q in %s: it appears %d times, and %s is an ordered list that keeps repeated members, "+
			"so ze cannot tell which copy to deactivate. Fix: list %q once in %s, or deactivate the whole %s leaf",
			value, name, n, name, value, name, name)
	}
	if t.inactiveMembers[name][value] {
		return fmt.Errorf("%q is already deactivated in %s", value, name)
	}
	if t.inactiveMembers[name] == nil {
		t.inactiveMembers[name] = make(map[string]bool)
	}
	t.inactiveMembers[name][value] = true
	t.syncMultiValueToValueLocked(name)
	return nil
}

// ActivateMultiValue clears the deactivation marker for a leaf-list member.
// Returns an error if the member is not currently deactivated.
func (t *Tree) ActivateMultiValue(name, value string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if !t.inactiveMembers[name][value] {
		return fmt.Errorf("inactive:%s not found in %s", value, name)
	}
	delete(t.inactiveMembers[name], value)
	if len(t.inactiveMembers[name]) == 0 {
		delete(t.inactiveMembers, name)
	}
	t.syncMultiValueToValueLocked(name)
	return nil
}

// multiValueIndex returns the index of value in items, or -1 if not found.
func multiValueIndex(items []string, value string) int {
	for i, item := range items {
		if item == value {
			return i
		}
	}
	return -1
}

// multiValueOccurrences counts how many times value appears in items. Used to
// detect a repeated member, which value-keyed deactivation cannot address
// unambiguously (see DeactivateMultiValue).
func multiValueOccurrences(items []string, value string) int {
	n := 0
	for _, item := range items {
		if item == value {
			n++
		}
	}
	return n
}

// isValidInsertPosition returns true if position is a valid insert position keyword.
func isValidInsertPosition(position string) bool {
	return position == InsertFirst || position == InsertLast || position == InsertBefore || position == InsertAfter
}

// ToMap converts the Tree to a nested map[string]any suitable for JSON serialization.
//
// This is the general-purpose lowering. gNMI Get and Subscribe, `ze config show`,
// the web config handler, the support bundle and ValidateTreeAllModules all read
// its output, so every key in it is a name the YANG schema declares. It carries
// no entry order: a Go map has none, and none of those readers could take a key
// that is not in the schema.
//
// ToPluginMap is the lowering for a plugin's config payload, and it is the one
// that carries the order.
func (t *Tree) ToMap() map[string]any {
	return t.toMap(false, false)
}

// ToPluginMap converts the Tree to the nested map[string]any that a plugin
// receives, which is ToMap plus the entry order of every list holding two or
// more entries.
//
// The order travels beside its list, under configorder.OrderKey(listName), and
// configorder.Entries is the reader. It is emitted for every such list rather
// than only for the lists YANG declares `ordered-by user`, because no lowering
// call site holds the schema and building one costs a full YANG load. A reader
// that does not want the order never looks the key up.
//
// One entry needs no order, so a single-entry list is delivered exactly as
// ToMap delivers it. That keeps the reserved key out of the payload for the
// common case, and configorder.Entries answers a one-entry list without it.
//
// A list whose recorded order does not account for every entry is delivered
// with no order either, so configorder.Entries refuses it and names it. See
// entryOrderLocked: an order this Tree did not record is one it must not
// invent.
func (t *Tree) ToPluginMap() map[string]any {
	return t.toMap(true, false)
}

// ToRunningMap lowers the internal candidate/running configuration, retaining
// inactive leaf-list intent as well as list order. Consumers MUST project with
// ActiveConfigMap before exposing it publicly; TreeFromPluginMap MUST restore
// the retained member state when rebuilding the current configuration.
func (t *Tree) ToRunningMap() map[string]any {
	return t.toMap(true, true)
}

// toMap is the one walker behind the public and running lowerings. List order
// and inactive intent are independent projection choices. A list entry is emitted under
// its map key, which for a multi-leaf-key list is the canonical address
// (`fe80::b interface zbl1`), the contract docs/architecture/config/syntax.md
// states.
func (t *Tree) toMap(withListOrder, withInactiveIntent bool) map[string]any {
	if t == nil {
		return nil
	}

	t.mu.RLock()
	defer t.mu.RUnlock()

	result := make(map[string]any)

	for k, v := range t.values {
		result[k] = v
	}

	// Emit only ACTIVE members: a deactivated leaf-list member is not part of
	// the effective config delivered to plugins (consistent with GetSlice and
	// the whole-leaf inactive path). Never leaks an "inactive:" string.
	for k := range t.multiValues {
		active := t.activeMembersLocked(k)
		switch len(active) {
		case 0:
			// A wholly deactivated leaf-list stays absent. A written
			// empty list has no stored members, active or inactive.
			if len(t.multiValues[k]) == 0 {
				result[k] = []string{}
			}
		case 1:
			_, hasScalar := t.values[k]
			useMembers := t.mirrored[k] != 0 || !hasScalar
			preserveBoundary := useMembers && strings.ContainsAny(active[0], " \t\n\r")
			if preserveBoundary {
				result[k] = active
			} else {
				result[k] = active[0]
			}
		default:
			result[k] = active
		}
	}

	// v.toMap() locks v.mu separately.
	for k, v := range t.containers {
		result[k] = v.toMap(withListOrder, withInactiveIntent)
	}

	for listName, entries := range t.lists {
		listMap := make(map[string]any)
		for key, tree := range entries {
			entryMap := tree.toMap(withListOrder, withInactiveIntent)
			// A lowered map is rebuilt into a tree (TreeFromPluginMap) by the
			// reload, the verifiers and the views, so an entry stored under a
			// generated key carries the key it was written under, beside its
			// fields. ToMap carries none: every key in it is a schema name.
			if written, generated := t.listWritten[listName][key]; generated && withListOrder && entryMap != nil {
				entryMap[configvalue.ListKeyField] = []any{written}
			}
			listMap[key] = entryMap
		}
		if len(listMap) == 0 {
			continue
		}
		result[listName] = listMap
		if withListOrder && len(listMap) > 1 {
			// A nil order is not an empty order: it means listOrder does not
			// cover this list, so emitting nothing makes configorder.Entries
			// refuse the list and name it. Emitting a partial or invented
			// order would hand the reader a first-match-wins list in an order
			// no operator wrote.
			if order := t.entryOrderLocked(listName, listMap); order != nil {
				result[configorder.OrderKey(listName)] = order
			}
		}
	}
	if withInactiveIntent {
		if records := t.runningMembersLocked(); len(records) > 0 {
			result[inactiveMembersKey] = records
		}
	}

	return result
}

// entryOrderLocked returns listName's entry keys in the order the operator
// wrote them. listMap is the lowered list, and it decides which entries are in
// the answer, so a key listOrder still names after its entry was removed is
// left out.
//
// It returns nil when the recorded order does not account for every entry in
// listMap. GetList hands out the live entry map, so a caller CAN add an entry
// without going through AddListEntry and leave listOrder short. Completing the
// answer here, by any rule, would invent an order the operator did not write
// and the reader could not tell from a real one. Nil says "no order was
// recorded", which is the one answer configorder.Entries refuses.
//
// Caller MUST hold t.mu.
func (t *Tree) entryOrderLocked(listName string, listMap map[string]any) []string {
	order := make([]string, 0, len(listMap))
	seen := make(map[string]bool, len(listMap))

	for _, key := range t.listOrder[listName] {
		if _, ok := listMap[key]; !ok || seen[key] {
			continue
		}
		seen[key] = true
		order = append(order, key)
	}
	if len(order) != len(listMap) {
		return nil
	}
	return order
}

// SetConfiguredSystemLog records the file's pre-override `system { log { ... } }`
// configuration on t so reload restart checks can compare the configured file
// against running boot outputs even when env overrides are active.
// Safe for concurrent use.
func (t *Tree) SetConfiguredSystemLog(cfg slogutil.SystemLogConfig) {
	if t == nil {
		return
	}
	copied := cfg
	t.mu.Lock()
	t.configuredSystemLog = &copied
	t.mu.Unlock()
}

// ConfiguredSystemLog returns the pre-override `system { log { ... } }`
// recorded by SetConfiguredSystemLog, or (zero, false) when none was recorded.
// Safe for concurrent use.
func (t *Tree) ConfiguredSystemLog() (slogutil.SystemLogConfig, bool) {
	if t == nil {
		return slogutil.SystemLogConfig{}, false
	}
	t.mu.RLock()
	cfg := t.configuredSystemLog
	t.mu.RUnlock()
	if cfg == nil {
		return slogutil.SystemLogConfig{}, false
	}
	return *cfg, true
}
