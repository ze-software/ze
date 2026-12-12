// Design: docs/architecture/config/yang-config-design.md — the ze:reference extension
// Related: validator_instance.go — the reference walk that checks and completes a ze:reference leaf
// Related: reference_instances.go — the names one ze:reference leaf may hold, for completion

package yang

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang/model"

	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ReferenceSource answers what a ze:reference leaf may hold at one position
// of the config data tree. root is the whole data tree as Tree.ToPluginMap
// lowers it, and at is the data path of the referring leaf
// (referenceDataPath): section, container and list names, each list entry's
// map key after the name of its list, and the leaf's own name last.
//
// A source MUST NOT modify root, and MUST be safe for concurrent use: editor
// completion of several sessions and a commit can ask it at once. The walk
// asks it once per parent data node, so a source that builds an index of the
// tree builds it once for every value under that node.
type ReferenceSource func(root map[string]any, at []string) ReferenceAnswer

// ReferenceAnswer is a source's answer for one leaf position.
type ReferenceAnswer struct {
	// EmptyList refuses a present leaf-list with no values. A nil error
	// allows the empty list. An absent leaf-list is never checked.
	EmptyList error
	// Names are the values completion offers. Their order does not matter,
	// and duplicates are dropped. With no Check, commit accepts exactly these.
	Names []string
	// Check, when set, is commit's judge of one value in place of membership
	// in Names, and its error is the refusal the operator reads. It is for an
	// owner that accepts spellings it does not offer (a qualified alias of a
	// listed name) or names it resolves only after the config loads (an
	// external plugin's filter). It MUST accept every name in Names, so
	// completion never offers a value commit refuses.
	Check func(value string) error
}

// referenceSources holds the sources RegisterReferenceSource added, by name.
// Written during init(), read-only after -- no mutex needed.
var referenceSources = map[string]ContextReferenceSource{}

// RegisterReferenceSource adds the source a `ze:reference "<name>"` leaf
// reads. Called during init() by the component that owns the names, so the
// config package imports no component. Completion offers exactly the names the
// source answers, and commit (Validator.ValidateReferences) refuses any value
// the answer does not accept, so one source decides both.
func RegisterReferenceSource(name string, source ReferenceSource) {
	if source == nil {
		panic("BUG: ze:reference source " + name + " was registered as nil")
	}
	RegisterContextReferenceSource(name, func(root map[string]any, at []string, ctx ReferenceContext) ReferenceAnswer {
		if ctx.SchemaOnly {
			return ReferenceAnswer{}
		}
		return source(root, at)
	})
}

// RegisterContextReferenceSource registers a source that needs the leaf's
// own metadata, its other values or the definitions left out at start.
func RegisterContextReferenceSource(name string, source ContextReferenceSource) {
	if name == "" {
		panic("BUG: a ze:reference source was registered with an empty name")
	}
	if source == nil {
		panic("BUG: ze:reference source " + name + " was registered as nil")
	}
	if _, taken := referenceSources[name]; taken {
		panic("BUG: ze:reference source " + name + " was registered twice")
	}
	referenceSources[name] = source
}

// GetReferenceExtension reads the ze:reference argument of a YANG entry, the
// name of the source its value must be one of. It answers the empty string
// for an entry with no ze:reference.
func GetReferenceExtension(entry *model.Node) string {
	if entry == nil {
		return ""
	}
	return referenceExtension(entry.Extensions)
}

func referenceExtension(extensions []model.Extension) string {
	return extensionArgument(extensions, "reference")
}

// CheckAllReferenceSourcesRegistered reports every ze:reference argument in
// the schema that names no registered source. Such a leaf refuses every value
// at commit, because no list exists to accept one.
func CheckAllReferenceSourcesRegistered(schema *Resolved) error {
	missing := make(map[string]bool)
	for _, moduleName := range schema.ModuleNames() {
		collectMissingReferenceSources(schema.ModuleRoot(moduleName), missing)
	}
	if len(missing) == 0 {
		return nil
	}
	names := make([]string, 0, len(missing))
	for name := range missing {
		names = append(names, name)
	}
	slices.Sort(names)
	return fmt.Errorf("ze:reference names sources no component registered: %s", textbuf.Join(names, ", "))
}

// collectMissingReferenceSources records the unregistered ze:reference
// sources under entry. The recursion is bounded by the schema depth, which Ze
// builds from its own modules.
func collectMissingReferenceSources(entry Cursor, missing map[string]bool) {
	for _, name := range ReferenceSources(entry.Node()) {
		if _, ok := referenceSources[name]; !ok {
			missing[name] = true
		}
	}
	for child := range entry.Children() {
		if child.Node().IsOperationSection() {
			continue
		}
		collectMissingReferenceSources(child, missing)
	}
}

// ReferenceSourceValues answers, sorted and once each, every value the config
// data tree root holds in a leaf or leaf-list whose ze:reference names source,
// whichever module declares the leaf. A component that owns the names asks it
// to learn whether, and how, the configuration names them, without naming the
// modules that refer to them. root is the tree as Tree.ToPluginMap lowers it.
// A node the schema does not describe is skipped: the parser refuses it.
func (v *Validator) ReferenceSourceValues(root map[string]any, source string) []string {
	found := make(map[string]bool)
	for section, value := range root {
		for _, entry := range v.topLevel(Cursor{}, section) {
			v.collectSourceValues(entry, value, source, found)
		}
	}
	values := make([]string, 0, len(found))
	for value := range found {
		values = append(values, value)
	}
	slices.Sort(values)
	return values
}

// collectSourceValues adds to found the values under the data node value,
// which entry describes, held by a leaf whose ze:reference names source. The
// recursion is bounded by the schema depth: a data node is descended only
// where its schema node exists.
func (v *Validator) collectSourceValues(entry Cursor, value any, source string, found map[string]bool) {
	if isLeafNode(entry) {
		if !slices.Contains(ReferenceSources(entry.Node()), source) {
			return
		}
		for _, item := range leafValuesOf(entry, value) {
			if v.ReferenceForValue(entry, item) == source {
				found[item] = true
			}
		}
		return
	}
	children, ok := value.(map[string]any)
	if !ok {
		return
	}
	if !entry.Node().IsList() {
		v.collectSourceChildren(entry, children, source, found)
		return
	}
	keys := listKeys(entry)
	for key, raw := range children {
		entryData, ok := raw.(map[string]any)
		if !ok {
			continue // not a list entry, so it holds no leaf to read
		}
		if len(keys) == 1 {
			v.collectSourceMapKey(entry, keys[0], key, entryData, source, found)
		}
		v.collectSourceChildren(entry, entryData, source, found)
	}
}

// collectSourceMapKey adds the key of a single-key list entry that the tree
// keeps only as the entry's map key, when that key leaf names source.
func (v *Validator) collectSourceMapKey(list Cursor, keyName, key string, entryData map[string]any, source string, found map[string]bool) {
	if _, stored := entryData[keyName]; stored {
		return // the key leaf is a child, which collectSourceChildren reads
	}
	keyLeaf := list.DataChild(keyName)
	if !keyLeaf.Valid() {
		return
	}
	if v.ReferenceForValue(keyLeaf, key) == source {
		found[key] = true
	}
}

// collectSourceChildren walks each child of a container or list entry that
// the schema below entry describes.
func (v *Validator) collectSourceChildren(entry Cursor, children map[string]any, source string, found map[string]bool) {
	for name, child := range children {
		childEntry := childOf([]Cursor{entry}, name)
		if !childEntry.Valid() {
			continue // a node the schema does not describe is the parser's to refuse
		}
		v.collectSourceValues(childEntry, child, source, found)
	}
}

// leafValuesOf answers the values a leaf or leaf-list holds in the data tree.
func leafValuesOf(leaf Cursor, value any) []string {
	if leaf.Node().IsLeafList() {
		// A present scalar is one value even when it is the empty
		// string. A present slice of length zero holds no values.
		if scalar, ok := value.(string); ok {
			return []string{scalar}
		}
		return configvalue.LeafList(value)
	}
	str, ok := value.(string)
	// refuse-by-default: guards collectSourceValues -- a leaf whose data value is not a string holds no reference name, so the source offers no name for it.
	if !ok {
		return nil
	}
	return []string{str}
}

// sourceKey names the names one source answers for one leaf read under one
// data node, the parent of the leaf, by its number in the walk.
type sourceKey struct {
	name   string
	parent int
	leaf   *model.Node
}

// sourceInstances answers what the ze:reference source called name accepts
// for leaf, whose parent closes frames, asked once per parent. Its Names are
// sorted and hold each name once.
func (w *referenceWalk) sourceInstances(leaf Cursor, name string, frames []dataNode) (ReferenceAnswer, error) {
	key := sourceKey{name: name, parent: frames[len(frames)-1].id, leaf: leaf.Node()}
	if answer, ok := w.sources[key]; ok {
		return answer, nil
	}
	source, ok := referenceSources[name]
	if !ok {
		return ReferenceAnswer{}, fmt.Errorf("%s names the reference source %q, which no component in this build registers, "+
			"so no value can be accepted: build ze with the component that owns those names, or remove the leaf",
			leaf.Node().Name, name)
	}
	ctx, err := w.sourceContext(leaf, name, frames)
	if err != nil {
		return ReferenceAnswer{}, err
	}
	answer := source(frames[0].data, referenceDataPath(frames, leaf), ctx)
	answer.Names = slices.Compact(slices.Sorted(slices.Values(answer.Names)))
	w.sources[key] = answer
	return answer, nil
}

// checkSourceInstance checks that the ze:reference source of leaf accepts
// value: its Check when it has one, else membership in its Names.
func (w *referenceWalk) checkSourceInstance(path string, leaf Cursor, name, value string, frames []dataNode) error {
	answer, err := w.sourceInstances(leaf, name, frames)
	if err != nil {
		return sourceRefusal(path, name, value, err)
	}
	if answer.Check != nil {
		if err := answer.Check(value); err != nil {
			return sourceRefusal(path, name, value, err)
		}
		return nil
	}
	if slices.Contains(answer.Names, value) {
		return nil
	}
	return &ValidationError{Path: path, Type: ErrTypeReference, Message: absentSourceMessage(leaf, value, answer.Names), Expected: name, Got: value}
}

// sourceRefusal preserves a source's cause for callers that scope failures.
func sourceRefusal(path, name, value string, err error) *ValidationError {
	return &ValidationError{Path: path, Type: ErrTypeReference, Message: err.Error(), Expected: name, Got: value, sourceCause: err}
}

// absentSourceMessage says which value names nothing, and what it may name:
// one of the configured choices, or, when there is none, that one must be
// configured first. It is the shape absentLeafrefMessage gives a leafref.
func absentSourceMessage(leaf Cursor, value string, names []string) string {
	var tb textbuf.Buffer
	tb.Str("no ").Str(leaf.Node().Name).Str(" ").Quoted(value).Str(" is configured")
	if len(names) == 0 {
		return tb.Str(", and none is configured: configure the entry ").Str(leaf.Node().Name).Str(" names first, or correct the value").String()
	}
	writeChoices(&tb, names)
	return tb.String()
}

// writeChoices appends the configured choices a refusal names, sorted names
// at most referenceChoicesMax of them, and how many more exist.
func writeChoices(tb *textbuf.Buffer, names []string) {
	shown := names[:min(len(names), referenceChoicesMax)]
	tb.Str(": name one of ").Quoted(strings.Join(shown, " "))
	if len(names) > len(shown) {
		tb.Str(" (").Int(int64(len(names) - len(shown))).Str(" more configured)")
	}
}

// referenceDataPath answers the data path of leaf, whose parent closes
// frames: each node's name below the root, a list entry's map key after it,
// and the leaf's name last. It is the leafPath ReferenceInstances takes.
func referenceDataPath(frames []dataNode, leaf Cursor) []string {
	at := make([]string, 0, 2*len(frames))
	for _, node := range frames[1:] {
		at = append(at, node.entries[0].Node().Name)
		if node.entries[0].Node().IsList() {
			at = append(at, node.key)
		}
	}
	return append(at, leaf.Node().Name)
}
