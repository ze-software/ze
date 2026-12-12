// Design: docs/architecture/config/yang-config-design.md — YANG schema handling
// Related: validator_reference.go — the per-value checks of the reference kinds
// Related: reference_path.go — schema navigation of a leafref path
// Related: validator_default.go — which defaults are in use
// RFC: standards/rfc/short/rfc7950.md -- Sections 9.9, 9.9.3 and 9.13, require-instance

package yang

import (
	"errors"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang/model"

	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// referenceChoicesMax bounds how many configured instances a refusal lists.
const referenceChoicesMax = 10

// dataNode is one node of the config data tree during a reference walk: the
// schema nodes it instantiates (several for a section that several modules
// contribute to, one elsewhere, none for the root), its children, the map key
// of a list entry, and, for a node the walk descended through, its number in
// the walk, which keys the instance index. A node a path step reached has the
// number zero, and is never a start node.
type dataNode struct {
	entries []Cursor
	data    map[string]any
	key     string
	id      int
}

// referenceKey names one reference type of one leaf.
type referenceKey struct {
	leaf     *model.Node
	yangType *model.Type
}

// instancesKey names the instances a predicate-free leafref path reaches from
// one start node: the start node's number in the walk, and the leaf and type
// whose path it is. Every field is a value of its own, so no two starts or
// paths can spell the same key, whatever their list keys hold.
type instancesKey struct {
	start    int
	leaf     *model.Node
	yangType *model.Type
}

// listIndexKey names the index of one key leaf over one list's entries: the
// list's data map, by identity, and the key leaf's name. The map is the data
// tree's own, which the caller of ValidateReferences holds for the whole walk,
// so its address names one list for the walk.
type listIndexKey struct {
	list uintptr
	name string
}

// referenceTarget is a leafref type resolved once per walk: the leaf it
// refers to and its parsed path, or why it does not resolve.
type referenceTarget struct {
	target Cursor
	path   *model.Leafref
	err    error
}

// referenceWalk is the state of one ValidateReferences call. It caches what
// does not change between the values it checks, so the walk is linear in the
// size of the data: which schema subtrees hold a reference, each leafref
// type's target, the instances a predicate-free path reaches from one data
// node, and, for a list a key predicate selects in, its entries by key value.
// It is used by one goroutine for one call.
type referenceWalk struct {
	completion bool // only completion needs Names when a source supplies Check
	leftOut    func([]string) error
	v          *Validator
	errs       []ValidationError
	holds      map[*model.Node]bool
	targets    map[referenceKey]referenceTarget
	instances  map[instancesKey]map[string]string   // canonical value -> value as configured
	lists      map[listIndexKey]map[string][]string // key value -> map keys of the entries holding it
	sourceKeys map[sourceKey]referenceKeys          // sibling keys selected once per source and list
	sources    map[sourceKey]ReferenceAnswer        // what a ze:reference source accepts, its names sorted
	nodes      int                                  // the data nodes the walk has numbered
}

// newReferenceWalk answers an empty walk over v's schema.
func newReferenceWalk(v *Validator) *referenceWalk {
	return &referenceWalk{
		v:          v,
		holds:      make(map[*model.Node]bool),
		targets:    make(map[referenceKey]referenceTarget),
		instances:  make(map[instancesKey]map[string]string),
		lists:      make(map[listIndexKey]map[string][]string),
		sources:    make(map[sourceKey]ReferenceAnswer),
		sourceKeys: make(map[sourceKey]referenceKeys),
	}
}

// nodeID numbers the next data node the walk descends through, from one.
func (w *referenceWalk) nodeID() int {
	w.nodes++
	return w.nodes
}

// ValidateReferences checks, over the whole config data tree, that every
// leafref and instance-identifier value whose require-instance is true
// refers to an instance that exists.
//
// RFC 7950 Section 9.9.3: "If "require-instance" is "true", it means that
// the instance being referred to MUST exist for the data to be valid."
//
// root holds one entry per top-level section, as Tree.ToPluginMap answers
// it: the entry order of each list travels beside it (configorder), which a
// positional instance-identifier predicate counts in. Every section is walked
// against every conf module that defines it, because a reference may cross
// sections.
//
// The errors are answered sorted by path, so `ze config validate` and the
// editor list the failures of one config in one order: the walk reads Go
// maps, whose order changes from run to run. The sort is stable, so the
// values of one leaf-list keep their configured order.
func (v *Validator) ValidateReferences(root map[string]any) []ValidationError {
	return v.ValidateReferencesWithLeftOut(root, nil)
}

// ValidateReferencesWithLeftOut passes definitions excluded during earlier
// start passes to each source. A nil lookup means no definitions were excluded.
func (v *Validator) ValidateReferencesWithLeftOut(root map[string]any, leftOut func([]string) error) []ValidationError {
	w := newReferenceWalk(v)
	w.leftOut = leftOut
	frames := []dataNode{{data: root, id: w.nodeID()}}
	for section, value := range root {
		for _, entry := range v.topLevel(Cursor{}, section) {
			w.walk(section, entry, value, frames)
		}
	}
	slices.SortStableFunc(w.errs, func(a, b ValidationError) int {
		return strings.Compare(a.Path, b.Path)
	})
	return w.errs
}

// holdsReference reports whether the schema subtree at e holds a leafref, an
// instance-identifier or a ze:reference leaf, so the walk enters no subtree
// that cannot refuse.
// The recursion is bounded by the schema depth, which Ze builds from its own
// modules.
func (w *referenceWalk) holdsReference(e Cursor) bool {
	if held, ok := w.holds[e.Node()]; ok {
		return held
	}
	held := false
	if isLeafNode(e) {
		held = IsReferenceLeaf(e.Node())
	} else {
		for child := range e.Children() {
			if w.holdsReference(child) {
				held = true
				break
			}
		}
	}
	w.holds[e.Node()] = held
	return held
}

// typeHoldsReference reports whether a type is, or has a union member that
// is, a leafref or an instance-identifier. The recursion is bounded by the
// union nesting the module declares.
func typeHoldsReference(t *model.Type) bool {
	if t == nil {
		return false
	}
	// a predicate over the reference kinds and the union that can hold them
	//exhaustive:ignore
	switch t.Kind {
	case model.TypeLeafref, model.TypeInstanceIdentifier:
		return true
	case model.TypeUnion:
		return slices.ContainsFunc(t.Union, typeHoldsReference)
	}
	return false
}

// walk walks one data node. frames holds the data nodes from the root down
// to the parent of value. The recursion is bounded by the schema depth: a
// data node exists only where its schema node does.
func (w *referenceWalk) walk(path string, entry Cursor, value any, frames []dataNode) {
	if !w.holdsReference(entry) {
		return
	}
	if isLeafNode(entry) {
		w.walkLeaf(path, entry, value, frames)
		return
	}
	children, ok := value.(map[string]any)
	if !ok {
		return
	}
	if !entry.Node().IsList() {
		node := dataNode{entries: []Cursor{entry}, data: children, id: w.nodeID()}
		w.walkChildren(path, node, append(slices.Clip(frames), node))
		return
	}
	var tb textbuf.Buffer
	keys := listKeys(entry)
	for key, raw := range children {
		entryData, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		entryPath := tb.Reset().Str(path).Byte('[').Str(key).Byte(']').String()
		node := dataNode{entries: []Cursor{entry}, data: entryData, key: key, id: w.nodeID()}
		inner := append(slices.Clip(frames), node)
		if len(keys) == 1 {
			w.checkMapKey(entryPath, entry, keys[0], key, inner)
		}
		w.walkChildren(entryPath, node, inner)
	}
}

// walkLeaf checks every value a leaf or leaf-list holds.
func (w *referenceWalk) walkLeaf(path string, entry Cursor, value any, frames []dataNode) {
	items := leafValuesOf(entry, value)
	if entry.Node().IsLeafList() && len(items) == 0 {
		for _, source := range ReferenceSources(entry.Node()) {
			answer, err := w.sourceInstances(entry, source, frames)
			if err == nil {
				err = answer.EmptyList
			}
			if err != nil {
				w.appendError(path, entry, sourceRefusal(path, source, "", err))
			}
		}
	}
	for _, item := range items {
		if err := w.checkValue(path, entry, item, frames); err != nil {
			w.appendError(path, entry, err)
		}
	}
}

// checkValue checks one value of a reference leaf: against the names its
// ze:reference source lists, when it carries one, and against the instance
// rule of its type.
func (w *referenceWalk) checkValue(path string, leaf Cursor, value string, frames []dataNode) error {
	if source := w.v.ReferenceForValue(leaf, value); source != "" {
		if err := w.checkSourceInstance(path, leaf, source, value, frames); err != nil {
			return err
		}
	}
	return w.checkInstance(path, leaf, leaf.Node().Type, value, frames)
}

// checkMapKey checks the key of a single-key list entry that the tree keeps
// only as the entry's map key.
func (w *referenceWalk) checkMapKey(path string, list Cursor, keyName, key string, frames []dataNode) {
	if _, stored := frames[len(frames)-1].data[keyName]; stored {
		return
	}
	keyLeaf := list.DataChild(keyName)
	if !keyLeaf.Valid() {
		return
	}
	if err := w.checkValue(path, keyLeaf, key, frames); err != nil {
		w.appendError(path, keyLeaf, err)
	}
}

// walkChildren walks the children of node, whose config path is path and
// whose frame closes frames.
func (w *referenceWalk) walkChildren(path string, node dataNode, frames []dataNode) {
	var tb textbuf.Buffer
	for name, child := range node.data {
		childEntry := childOf(node.entries, name)
		if !childEntry.Valid() {
			continue // a node the schema does not describe is the parser's to refuse
		}
		w.walk(tb.Reset().Str(path).Byte('/').Str(name).String(), childEntry, child, frames)
	}
}

// appendError records the owner before the walk discards the leaf cursor.
// The path alone can end at a map key under a shared parent.
func (w *referenceWalk) appendError(path string, leaf Cursor, err error) {
	failure := ValidationError{Path: path, Type: ErrTypeReference}
	if valErr, ok := errors.AsType[*ValidationError](err); ok {
		failure = *valErr
	} else {
		failure.Message = err.Error()
	}
	failure.ExternalEndpoint = w.v.schema.moduleEndpoints[leaf.Node().Module]
	w.errs = append(w.errs, failure)
}

// checkInstance checks the require-instance constraint of one value.
//
// RFC 7950 Section 9.12: a union value "is validated consecutively against
// each member type, in the order they are specified in the "type"
// statement, until a match is found". The member that matches is the one
// whose instance rule applies.
func (w *referenceWalk) checkInstance(path string, leaf Cursor, yangType *model.Type, value string, frames []dataNode) error {
	// only the kinds with an instance rule, and the union that can hold them
	//exhaustive:ignore
	switch yangType.Kind {
	case model.TypeLeafref:
		return w.checkLeafrefInstance(path, leaf, yangType, value, frames)
	case model.TypeInstanceIdentifier:
		return w.checkInstanceIdentifierInstance(path, leaf, yangType, value, frames)
	case model.TypeUnion:
		if member := w.v.MatchingType(leaf, yangType, value); member != nil {
			return w.checkInstance(path, leaf, member, value, frames)
		}
	}
	return nil
}

// leafrefTarget answers the target of a leafref type of leaf, resolved once
// per walk.
func (w *referenceWalk) leafrefTarget(leaf Cursor, yangType *model.Type) referenceTarget {
	key := referenceKey{leaf: leaf.Node(), yangType: yangType}
	if resolved, ok := w.targets[key]; ok {
		return resolved
	}
	target, err := w.v.schema.leafrefTarget(leaf, yangType.Leafref)
	resolved := referenceTarget{target: target, path: yangType.Leafref, err: err}
	w.targets[key] = resolved
	return resolved
}

// RFC 7950 Section 9.9: "If the "require-instance" property (Section 9.9.3)
// is "true", there MUST exist a node in the data tree, or a node with a
// default value in use (see Sections 7.6.1 and 7.7.2), of the referred
// schema tree leaf or leaf-list node with the same value as the leafref
// value in a valid data tree."
//
// checkLeafrefInstance checks that a leafref value equals an instance of the
// referred leaf, or that leaf's default where the default is in use.
func (w *referenceWalk) checkLeafrefInstance(path string, leaf Cursor, yangType *model.Type, value string, frames []dataNode) error {
	if !yangType.RequireInstance {
		return nil
	}
	resolved := w.leafrefTarget(leaf, yangType)
	if resolved.err != nil {
		return missingReferenceError(path, yangType, value, resolved.err.Error())
	}
	instances := w.instancesAt(leaf, resolved, yangType, frames)
	if _, ok := instances[canonicalValue(resolved.target.Node().Type, value)]; ok {
		return nil
	}
	return missingReferenceError(path, yangType, value, absentLeafrefMessage(resolved.target, yangType, value, instances))
}

// instancesAt answers the instances a leafref path reaches from the leaf
// whose parent closes frames, keyed by canonical value. A path with no
// predicate reaches the same instances from the same start node, so its
// answer is computed once per start node and reused for every value read
// from there: the reason the walk stays linear in the referred list.
func (w *referenceWalk) instancesAt(leaf Cursor, resolved referenceTarget, yangType *model.Type, frames []dataNode) map[string]string {
	start := pathStartNodes(resolved.path.Up, frames)
	if len(start) == 0 {
		return nil
	}
	if hasPredicate(resolved.path) {
		return instanceSet(resolved.target.Node().Type, w.pathValues(start, resolved.path.Steps, frames))
	}
	key := instancesKey{start: start[0].id, leaf: leaf.Node(), yangType: yangType}
	if set, ok := w.instances[key]; ok {
		return set
	}
	set := instanceSet(resolved.target.Node().Type, w.pathValues(start, resolved.path.Steps, frames))
	w.instances[key] = set
	return set
}

// hasPredicate reports whether any step of a path carries a key predicate,
// whose current() makes the instances depend on the referring leaf.
func hasPredicate(path *model.Leafref) bool {
	return slices.ContainsFunc(path.Steps, func(step model.PathStep) bool { return len(step.Keys) != 0 })
}

// instanceSet indexes values by their canonical form under yangType.
func instanceSet(yangType *model.Type, values []string) map[string]string {
	set := make(map[string]string, len(values))
	for _, value := range values {
		set[canonicalValue(yangType, value)] = value
	}
	return set
}

// absentLeafrefMessage says which value is missing where, and what to
// configure: one of the instances that exist, or, when there is none, the
// node that would hold value.
func absentLeafrefMessage(target Cursor, yangType *model.Type, value string, instances map[string]string) string {
	var tb textbuf.Buffer
	tb.Str("no ").Str(target.Node().Name).Str(" ").Quoted(value).Str(" exists at ").Quoted(yangType.Leafref.Text)
	if len(instances) == 0 {
		tb.Str(", and none is configured: ")
		parent := dataParent(target)
		if parent.Node().IsList() && slices.Contains(listKeys(parent), target.Node().Name) {
			tb.Str("add ").Str(parent.Node().Name).Byte(' ').Str(value).Str(" under ").Str(schemaLocation(dataParent(parent)))
		} else {
			tb.Str("set ").Str(target.Node().Name).Byte(' ').Str(value).Str(" under ").Str(schemaLocation(parent))
		}
		return tb.Str(" first, or correct the value").String()
	}
	writeChoices(&tb, slices.Sorted(maps.Values(instances)))
	return tb.String()
}

// schemaLocation answers the config path of a schema node, its data
// ancestors joined by "/", or "the top level" for none.
func schemaLocation(e Cursor) string {
	var names []string
	for node := e; node.Node() != nil; node = dataParent(node) {
		names = append(names, node.Node().Name)
	}
	if len(names) == 0 {
		return "the top level"
	}
	slices.Reverse(names)
	return strings.Join(names, "/")
}

// pathStartNodes answers the data nodes a path's first step is read under:
// the root for an absolute path, and for a relative one the node up levels
// above the referring leaf, whose parent closes frames.
func pathStartNodes(up int, frames []dataNode) []dataNode {
	if up == 0 {
		return frames[:1]
	}
	at := len(frames) - up
	if at < 0 {
		return nil
	}
	return frames[at : at+1]
}

// pathValues evaluates steps from start and answers the values of the leaf
// the last step names. A predicate's current() is the referring leaf, whose
// parent closes frames.
func (w *referenceWalk) pathValues(start []dataNode, steps []model.PathStep, frames []dataNode) []string {
	nodes := start
	for index, step := range steps {
		if index == len(steps)-1 {
			return leafValues(nodes, step.Name)
		}
		nodes = w.stepNodes(nodes, step.Name, step.Keys, frames)
	}
	return nil
}

// stepNodes answers the data nodes called name under nodes, keeping the list
// entries every key predicate selects. Under the root, name is a section,
// whose schema nodes are every module contributing to it. An absent
// non-presence container is answered as an empty node, because the defaults
// of the leaves below it are in use (RFC 7950 Section 7.6.1).
func (w *referenceWalk) stepNodes(nodes []dataNode, name model.PathName, keys []model.PathKey, frames []dataNode) []dataNode {
	var next []dataNode
	for _, node := range nodes {
		entries := w.v.childEntries(node, name)
		if len(entries) == 0 {
			continue
		}
		raw, present := node.data[name.Name.Local]
		if !present {
			if absentContainerInUse(entries[0], node.data) {
				next = append(next, dataNode{entries: entries})
			}
			continue
		}
		data, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		next = append(next, w.childNodes(entries, data, keys, frames)...)
	}
	return next
}

// childEntries answers the schema nodes of node's child called name. At the
// root, it checks name's own module first and then scans all modules' roots so
// a node augmented into another module's top-level choice still resolves in its
// augmenting module's namespace (RFC 7950 Section 4.2.8).
func (v *Validator) childEntries(node dataNode, name model.PathName) []Cursor {
	parents := node.entries
	if parents == nil {
		if child := childOf([]Cursor{v.schema.ModuleRoot(name.Name.Module)}, name.Name.Local); child.Valid() && child.Node().Module == name.Name.Module {
			return []Cursor{child}
		}
		for _, module := range v.schema.names {
			if child := childOf([]Cursor{v.schema.ModuleRoot(module)}, name.Name.Local); child.Valid() && child.Node().Module == name.Name.Module {
				return []Cursor{child}
			}
		}
		return nil
	}
	if child := childOf(parents, name.Name.Local); child.Valid() && child.Node().Module == name.Name.Module {
		return []Cursor{child}
	}
	return nil
}

// childNodes answers the data nodes a container or a list holds, filtered by
// the key predicates. A list with predicates is read through the index of
// one predicated key leaf (keyIndex), the one naming the fewest entries, and
// each entry it names is kept when it satisfies every predicate. The work of
// one step is then the entries the index names, never the whole list, for a
// list of one key or of several: the reason a predicated path stays linear
// in the referred list.
func (w *referenceWalk) childNodes(entries []Cursor, data map[string]any, keys []model.PathKey, frames []dataNode) []dataNode {
	if !entries[0].Node().IsList() {
		return []dataNode{{entries: entries, data: data}}
	}
	if len(keys) == 0 {
		return listEntryNodes(entries, data)
	}
	wanted := make([][]string, len(keys))
	for i, key := range keys {
		name := key.Name.Name.Local
		for _, value := range w.keyValues(key, frames) {
			// RFC 7950 Section 9.1
			wanted[i] = append(wanted[i], canonicalKey(entries, name, value))
		}
	}
	selected, mapKeys := -1, 0
	for i, key := range keys {
		index := w.keyIndex(entries, data, key.Name.Name.Local)
		named := 0
		for _, value := range wanted[i] {
			named += len(index[value])
		}
		if selected < 0 || named < mapKeys {
			selected, mapKeys = i, named
		}
	}
	index := w.keyIndex(entries, data, keys[selected].Name.Name.Local)
	values := slices.Compact(slices.Sorted(slices.Values(wanted[selected])))
	var out []dataNode
	for _, value := range values {
		for _, mapKey := range index[value] {
			entryData, ok := data[mapKey].(map[string]any)
			if !ok {
				continue
			}
			node := dataNode{entries: entries, data: entryData, key: mapKey}
			if keysMatch(node, keys, wanted) {
				out = append(out, node)
			}
		}
	}
	return out
}

// listEntryNodes answers every entry of a list, for a step with no predicate.
func listEntryNodes(entries []Cursor, data map[string]any) []dataNode {
	out := make([]dataNode, 0, len(data))
	for key, raw := range data {
		entryData, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, dataNode{entries: entries, data: entryData, key: key})
	}
	return out
}

// keyIndex answers the entries of a list by the value of its key leaf name in
// canonical form (canonicalKey), each value naming the map keys of the entries
// holding it (listEntryKey). It
// is built on the first predicate that selects by name in this list and
// reused for every later one, so the list is read once per key leaf.
func (w *referenceWalk) keyIndex(entries []Cursor, data map[string]any, name string) map[string][]string {
	key := listIndexKey{list: reflect.ValueOf(data).Pointer(), name: name}
	if index, ok := w.lists[key]; ok {
		return index
	}
	index := make(map[string][]string, len(data))
	for mapKey, raw := range data {
		entryData, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		value, ok := listEntryKey(dataNode{entries: entries, data: entryData, key: mapKey}, name)
		if !ok {
			continue
		}
		// RFC 7950 Section 9.1
		value = canonicalKey(entries, name, value)
		index[value] = append(index[value], mapKey)
	}
	w.lists[key] = index
	return index
}

// keyValues answers the values a predicate's current() path reads.
func (w *referenceWalk) keyValues(key model.PathKey, frames []dataNode) []string {
	nodes := pathStartNodes(key.Up, frames)
	for index, name := range key.Nodes {
		if index == len(key.Nodes)-1 {
			return leafValues(nodes, name)
		}
		nodes = w.stepNodes(nodes, name, nil, frames)
	}
	return nil
}

// keysMatch reports whether a list entry satisfies every key predicate: its
// key equals one of the values wanted[i], which predicate keys[i]'s current()
// path reads, each in canonical form (canonicalKey).
func keysMatch(node dataNode, keys []model.PathKey, wanted [][]string) bool {
	for i, key := range keys {
		name := key.Name.Name.Local
		actual, ok := listEntryKey(node, name)
		if !ok {
			return false
		}
		// RFC 7950 Section 9.1
		if !slices.Contains(wanted[i], canonicalKey(node.entries, name, actual)) {
			return false
		}
	}
	return true
}

// listEntryKey answers the value of key leaf name of a list entry: the leaf
// when the entry stores it, else its share of the entry's map key, which for
// a list with several keys is the canonical address "<first> <key2> <value2>
// ..." (docs/architecture/config/syntax.md).
func listEntryKey(node dataNode, name string) (string, bool) {
	if str, ok := node.data[name].(string); ok {
		return str, true
	}
	keys := listKeys(node.entries[0])
	fields := strings.Fields(node.key)
	if len(keys) == 0 {
		return "", false
	}
	if len(fields) == 0 {
		return "", false
	}
	if keys[0] == name {
		if len(keys) == 1 {
			return node.key, true
		}
		return fields[0], true
	}
	for i := 1; i+1 < len(fields); i += 2 {
		if fields[i] == name {
			return fields[i+1], true
		}
	}
	return "", false
}

// leafValues answers the values of leaf name under each of nodes: the
// configured value, the list key it is part of, or its default where the
// default is in use (defaultInUse), in the canonical form of the module
// notation.
func leafValues(nodes []dataNode, step model.PathName) []string {
	name := step.Name.Local
	var values []string
	for _, node := range nodes {
		if node.entries == nil {
			continue // Ze's data root holds sections, never a leaf
		}
		target := childOf(node.entries, name)
		switch {
		case !target.Valid(), target.Node().Module != step.Name.Module:
			continue
		}
		if raw, ok := node.data[name]; ok {
			if target.Node().IsLeafList() {
				values = append(values, leafListItems(raw)...)
			} else if str, ok := raw.(string); ok {
				values = append(values, str)
			}
			continue
		}
		if node.key != "" && slices.Contains(listKeys(node.entries[0]), name) {
			if key, ok := listEntryKey(node, name); ok {
				values = append(values, key)
			}
			continue
		}
		if defaultInUse(target, node.data) {
			values = append(values, canonicalDefaults(target)...)
		}
	}
	return values
}

// canonicalValue answers the form two values of a type are compared in. An
// integer compares by number, so "+1", "01" and "1" agree, and a decimal64 by
// its canonical form (canonicalDecimal64), so "1.50" and "1.5" agree. Every
// other kind compares as the tree stores it: a boolean and an enumeration
// have one lexical form per value (RFC 7950 Sections 9.5.2 and 9.6.2: "The
// canonical form is the same as the lexical representation."). A value that
// does not parse is answered as written, so it equals only itself.
func canonicalValue(yangType *model.Type, value string) string {
	if yangType == nil {
		return value
	}
	var tb textbuf.Buffer
	// only the integer and decimal64 kinds have a lexical form wider than their value
	//exhaustive:ignore
	switch yangType.Kind {
	case model.TypeInt8, model.TypeInt16, model.TypeInt32, model.TypeInt64:
		if n, err := strconv.ParseInt(value, 10, 64); err == nil {
			return tb.Int(n).String()
		}
	case model.TypeUint8, model.TypeUint16, model.TypeUint32, model.TypeUint64:
		if n, err := strconv.ParseUint(strings.TrimPrefix(value, "+"), 10, 64); err == nil {
			return tb.Uint(n).String()
		}
	case model.TypeDecimal64:
		if canonical, ok := canonicalDecimal64(value); ok {
			return canonical
		}
	}
	return value
}

// RFC 7950 Section 9.1: "In particular, any XPath expression evaluations are
// done using the canonical form if the data type has a canonical form."
//
// sameValue reports whether a and b are one value of yangType, equal in
// canonical form (canonicalValue). A configured value and a default in use
// are both compared through it, so each answers the same lexical forms.
func sameValue(yangType *model.Type, a, b string) bool {
	return canonicalValue(yangType, a) == canonicalValue(yangType, b)
}

// RFC 7950 Section 9.1: "Note, however, that values in the data tree are
// conceptually stored in the canonical representation as defined in this
// section."
//
// canonicalKey answers value, held by or compared with key leaf name of a list
// whose schema nodes are entries, in canonical form under the key leaf's type:
// the form a list's key index and a key predicate are compared in.
func canonicalKey(entries []Cursor, name, value string) string {
	key := childOf(entries, name)
	if !key.Valid() {
		return value // not a key of this list: equals only itself, as canonicalValue answers an unparsed value
	}
	return canonicalValue(key.Node().Type, value)
}

// RFC 7950 Section 9.3.2: "The canonical form of a positive decimal64 value
// does not include the sign "+".  The decimal point is required.  Leading
// and trailing zeros are prohibited, subject to the rule that there MUST be
// at least one digit before and after the decimal point.  The value zero is
// represented as "0.0"."
//
// canonicalDecimal64 answers a decimal64 value in its canonical form, and
// false for a value outside the lexical form of Section 9.3.1, an optional
// sign, digits, and an optional point followed by digits. The type's
// fraction-digits bound is the value check's, not this one's.
func canonicalDecimal64(value string) (string, bool) {
	digits := value
	negative := false
	if digits != "" && (digits[0] == '-' || digits[0] == '+') {
		negative = digits[0] == '-'
		digits = digits[1:]
	}
	whole, fraction, point := strings.Cut(digits, ".")
	if whole == "" {
		return "", false
	}
	if point && fraction == "" {
		return "", false
	}
	if !allDigits(whole) {
		return "", false
	}
	if !allDigits(fraction) {
		return "", false
	}
	whole = strings.TrimLeft(whole, "0")
	if whole == "" {
		whole = "0"
	}
	fraction = strings.TrimRight(fraction, "0")
	if fraction == "" {
		fraction = "0"
	}
	var tb textbuf.Buffer
	if negative && (whole != "0" || fraction != "0") {
		tb.Byte('-')
	}
	return tb.Str(whole).Byte('.').Str(fraction).String(), true
}

// allDigits reports whether text holds only the digits 0 to 9.
func allDigits(text string) bool {
	for i := range len(text) {
		if text[i] < '0' {
			return false
		}
		if text[i] > '9' {
			return false
		}
	}
	return true
}

// RFC 7950 Section 9.13: "All such leaf nodes MUST reference existing nodes
// or leaf or leaf-list nodes with their default value in use (see Sections
// 7.6.1 and 7.7.2) for the data to be valid."
//
// checkInstanceIdentifierInstance checks that the node an
// instance-identifier value names exists.
func (w *referenceWalk) checkInstanceIdentifierInstance(path string, leaf Cursor, yangType *model.Type, value string, frames []dataNode) error {
	if !yangType.RequireInstance {
		return nil
	}
	steps, ok := parseInstanceIdentifier(value)
	if !ok {
		return missingReferenceError(path, yangType, value, "not an instance-identifier: write /prefix:node[prefix:key='value']/prefix:leaf (RFC 7950 Section 14)")
	}
	schema, err := w.v.instanceSchema(leaf, steps)
	if err != nil {
		return missingReferenceError(path, yangType, value, err.Error())
	}
	exists, err := w.instanceExists(frames[0].data, schema, steps)
	if err != nil {
		return missingReferenceError(path, yangType, value, err.Error())
	}
	if exists {
		return nil
	}
	return missingReferenceError(path, yangType, value, "no node exists at "+value+": configure it first, or correct the path")
}

// instanceExists walks the data tree along an instance-identifier whose
// schema nodes instanceSchema resolved. A step through an absent
// non-presence container goes on into an empty node, and a last step at an
// absent leaf or leaf-list answers whether its default is in use (RFC 7950
// Section 7.6.1). Every value is compared in canonical form (sameValue,
// canonicalKey).
func (w *referenceWalk) instanceExists(root map[string]any, schema []Cursor, steps []instanceStep) (bool, error) {
	data := root
	for i, step := range steps {
		node := schema[i]
		raw, present := data[node.Node().Name]
		last := i == len(steps)-1
		if !present {
			if !last {
				if !absentContainerInUse(node, data) {
					return false, nil
				}
				data = nil
				continue
			}
			return absentLeafInUse(node, data, step), nil
		}
		switch {
		case node.Node().IsList():
			entryData, found, err := w.selectListEntry(node, data, step)
			if err != nil {
				return false, err
			}
			if !found {
				return false, nil
			}
			data = entryData
		case node.Node().IsLeafList():
			if !step.hasValue {
				return last, nil
			}
			// RFC 7950 Section 9.1
			return slices.ContainsFunc(leafListItems(raw), func(item string) bool {
				return sameValue(node.Node().Type, item, step.value)
			}), nil
		case node.Node().IsLeaf():
			return last, nil
		default:
			children, ok := raw.(map[string]any)
			if !ok {
				return false, nil
			}
			data = children
		}
	}
	return true, nil
}

// absentLeafInUse reports whether an absent leaf or leaf-list stands in the
// data tree through its default: the default is in use, and for a
// leaf-list-predicate the default holds the value.
func absentLeafInUse(node Cursor, data map[string]any, step instanceStep) bool {
	if !isLeafNode(node) {
		return false
	}
	if !defaultInUse(node, data) {
		return false
	}
	defaults := canonicalDefaults(node)
	if !step.hasValue {
		return len(defaults) > 0
	}
	// RFC 7950 Section 9.1
	return slices.ContainsFunc(defaults, func(def string) bool {
		return sameValue(node.Node().Type, def, step.value)
	})
}

// selectListEntry answers the entry of list, a child of container, that an
// instance-identifier step selects: by its keys, compared in canonical form
// through the list's key index (keyIndex), or by position for a list with
// none, counted in the order the data delivers (configorder). It answers
// false for no such entry, and an error when the data carries no order to
// count a position in. Two entries whose keys are one value written two ways
// are read in map key order, so the answer does not change from run to run.
func (w *referenceWalk) selectListEntry(list Cursor, container map[string]any, step instanceStep) (map[string]any, bool, error) {
	if step.pos > 0 {
		entries, err := configorder.Entries(container, list.Node().Name, "")
		if err != nil {
			var tb textbuf.Buffer
			return nil, false, refError(tb.Str("the entry order of list ").Quoted(list.Node().Name).Str(" is not known, so position ").Int(int64(step.pos)).Str(" selects nothing: ").Str(err.Error()))
		}
		if step.pos > len(entries) {
			return nil, false, nil
		}
		return entries[step.pos-1].Map, true, nil
	}
	if len(step.keys) == 0 {
		return nil, false, nil // a keyed list step with no predicate names no one entry
	}
	entries, ok := container[list.Node().Name].(map[string]any)
	if !ok {
		return nil, false, nil
	}
	schema := []Cursor{list}
	name := localName(step.keys[0].node)
	index := w.keyIndex(schema, entries, name)
	// RFC 7950 Section 9.1
	mapKeys := slices.Sorted(slices.Values(index[canonicalKey(schema, name, step.keys[0].value)]))
	for _, mapKey := range mapKeys {
		entryData, ok := entries[mapKey].(map[string]any)
		if !ok {
			continue
		}
		if instanceKeysMatch(dataNode{entries: schema, data: entryData, key: mapKey}, step.keys) {
			return entryData, true, nil
		}
	}
	return nil, false, nil
}

// instanceKeysMatch reports whether a list entry carries every key value,
// each compared in canonical form (canonicalKey).
func instanceKeysMatch(node dataNode, keys []instanceKey) bool {
	for _, key := range keys {
		name := localName(key.node)
		actual, ok := listEntryKey(node, name)
		if !ok {
			return false
		}
		// RFC 7950 Section 9.1
		if canonicalKey(node.entries, name, actual) != canonicalKey(node.entries, name, key.value) {
			return false
		}
	}
	return true
}

// missingReferenceError is the ValidationError for a reference whose
// instance the data tree does not hold.
func missingReferenceError(path string, yangType *model.Type, value, message string) error {
	return &ValidationError{
		Path:     path,
		Type:     ErrTypeReference,
		Message:  message,
		Expected: yangType.Name,
		Got:      value,
	}
}
