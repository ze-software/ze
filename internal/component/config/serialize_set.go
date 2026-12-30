// Design: docs/architecture/config/syntax.md — set-format serialization
// Detail: serialize_blame.go — blame view serialization
// Related: serialize.go — hierarchical text serialization
// Related: setparser.go — set-format parsing (inverse of this file)
// Related: meta.go — MetaTree for metadata-aware serialization
// Related: serialize_annotated.go — column-aware annotated serialization

package config

import (
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// ConfigFormat identifies the format of a configuration file.
type ConfigFormat int

const (
	// FormatHierarchical is the traditional hierarchical text format.
	FormatHierarchical ConfigFormat = iota
	// FormatSet is the flat set-command format without metadata.
	FormatSet
	// FormatSetMeta is the flat set-command format with metadata prefixes.
	FormatSetMeta
)

// DetectFormat examines the first non-empty, non-comment line to determine the config format.
//
// Rules:
//   - Any line with "#identifier" (non-space after #), @, %, ^ prefix -> FormatSetMeta
//   - Lines starting with "set " or "delete " -> FormatSet (if no metadata found)
//   - Anything else -> FormatHierarchical
//   - Empty or comments-only -> FormatSet (new files default to set format)
//
// Scans ALL lines because metadata annotations can appear after plain set lines
// (e.g., only some leaves have user/time metadata). Early return on "set" would
// misidentify mixed content as FormatSet, causing metadata lines to be skipped
// as comments and losing data.
//
// The content is already a string, so it is split directly rather than scanned.
// bufio.Scanner would add a failure this function cannot report: Scan stops on
// a line above bufio.MaxScanTokenSize (64 KiB), and stopping before the
// metadata marker returns FormatSet for a file that carries metadata, which is
// the misdetection the paragraph above describes as losing data. Splitting has
// no such limit. TrimSpace below removes the trailing carriage return that
// bufio.ScanLines used to strip.
func DetectFormat(content string) ConfigFormat {
	hasSet := false
	for raw := range strings.SplitSeq(content, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}

		// "#" or "# text" (hash alone or hash + space) is a comment -- skip it
		if line == "#" {
			continue
		}
		if strings.HasPrefix(line, "# ") {
			continue
		}

		// "#identifier" (hash + non-space) is metadata prefix
		if len(line) > 1 && line[0] == '#' && line[1] != ' ' {
			return FormatSetMeta
		}

		// @source, %timestamp, ^previous are also metadata prefixes
		if line[0] == '@' || line[0] == '%' || line[0] == '^' {
			return FormatSetMeta
		}

		// Record set/nop/delete/inactive/comment but keep scanning for metadata.
		// "inactive <path>" (no colon) is the legacy set-format deactivation line;
		// the hierarchical form is "inactive: <field>" inside a block.
		if isSetFormatLine(line) {
			hasSet = true
			continue
		}

		// Anything else is hierarchical
		return FormatHierarchical
	}

	if hasSet {
		return FormatSet
	}

	// Empty or comments-only defaults to set format (new files should not trigger migration)
	return FormatSet
}

// isSetFormatLine reports whether line begins with a set-format command keyword.
func isSetFormatLine(line string) bool {
	if strings.HasPrefix(line, "set ") {
		return true
	}
	if strings.HasPrefix(line, "nop ") {
		return true
	}
	if strings.HasPrefix(line, "delete ") {
		return true
	}
	if strings.HasPrefix(line, "inactive ") {
		return true
	}
	return strings.HasPrefix(line, "comment ")
}

// SerializeSet converts a Tree to flat set commands in YANG schema order.
// Each leaf value becomes one "set <path> <value>" line. A ze:sensitive leaf
// prints in its $9$ form (encodeSecrets), never in clear. Tree comments are
// emitted as `comment <slot> ...` statements so SetParser round-trips them.
func SerializeSet(tree *Tree, schema *Schema) string {
	var b textbuf.Buffer
	printed := encodedForPrint(tree, schema)
	writeSetRootHeadComments(&b, printed)
	serializeSetNode(&b, printed, schema.root, "")
	writeSetRootClosingComments(&b, printed)
	return b.String()
}

// setOrNop returns "nop " if the leaf is inactive, "set " otherwise.
// Caller must hold tree.mu.RLock.
func setOrNop(tree *Tree, name string) string {
	if tree.inactiveValues[name] {
		return "nop "
	}
	return "set "
}

// serializeSetNode walks the schema children in order, emitting set commands.
// prefix accumulates the path segments (e.g., "neighbor 192.0.2.1 ").
//
// Holds tree.mu.RLock for the duration of the walk so callees can read
// tree.values / tree.containers / tree.lists directly. Recursion into child
// trees acquires the child's own lock independently.
func serializeSetNode(b *textbuf.Buffer, tree *Tree, parent ChildProvider, prefix string) {
	tree.mu.RLock()
	defer tree.mu.RUnlock()
	for _, name := range parent.Children() {
		child := parent.Get(name)
		serializeSetChild(b, tree, name, child, prefix)
	}

	// Extra values not in schema
	serializeSetExtraValues(b, tree, parent.Children(), prefix)
}

// serializeSetChild dispatches serialization based on node type.
//
//nolint:cyclop // exhaustive switch over all node types is intentional
func serializeSetChild(b *textbuf.Buffer, tree *Tree, name string, node Node, prefix string) {

	switch n := node.(type) {
	case *LeafNode:
		if v, ok := tree.values[name]; ok {
			leafPath := prefix + name
			writeSetLeafLeading(b, tree, name, leafPath)
			b.Str(setOrNop(tree, name))
			b.Str(prefix)
			b.Str(name)
			if n.Type != TypeEmpty || v != configTrue {
				b.Str(" ")
				b.Str(QuoteIfNeeded(n.valueText(v)))
			}
			b.Str("\n")
			writeSetLeafTrailing(b, tree, name, leafPath)
		}

	case *MultiLeafNode:
		if v, ok := multiLeafText(tree, name); ok {
			leafPath := prefix + name
			writeSetLeafLeading(b, tree, name, leafPath)
			b.Str(setOrNop(tree, name))
			b.Str(prefix)
			b.Str(name)
			b.Str(" ")
			b.Str(v)
			b.Str("\n")
			writeSetLeafTrailing(b, tree, name, leafPath)
		}

	case *BracketLeafListNode:
		if body, ok := bracketBody(tree, name); ok {
			leafPath := prefix + name
			writeSetLeafLeading(b, tree, name, leafPath)
			b.Str(setOrNop(tree, name)).Str(prefix).Str(name).Str(" [ ").Str(body).Str(" ]\n")
			writeSetLeafTrailing(b, tree, name, leafPath)
			writeInactiveMemberLines(b, tree, name, prefix)
		}

	case *ValueOrArrayNode:
		if items, present := tree.multiValues[name]; present {
			leafPath := prefix + name
			writeSetLeafLeading(b, tree, name, leafPath)
			bare, inactive := splitInactiveMembers(items, tree.inactiveMembers[name])
			if len(inactive) > 0 || tree.inactiveValues[name] {
				emitValueOrArrayNop(b, tree, name, prefix, bare, inactive)
			} else {
				b.Str("set ")
				b.Str(prefix)
				b.Str(name)
				if len(bare) == 1 {
					b.Str(" ")
					b.Str(QuoteIfNeeded(bare[0]))
				} else {
					b.Str(" [ ")
					for i, item := range bare {
						if i > 0 {
							b.Str(" ")
						}
						b.Str(QuoteIfNeeded(item))
					}
					b.Str(" ]")
				}
				b.Str("\n")
			}
			writeSetLeafTrailing(b, tree, name, leafPath)
		}

	case *ContainerNode:
		serializeSetContainer(b, tree, name, n, prefix)

	case *ListNode:
		serializeSetList(b, tree, name, n, prefix)

	case *FreeformNode:
		serializeSetFreeform(b, tree, name, prefix)

	case *FlexNode:
		serializeSetFlex(b, tree, name, n, prefix)

	case *InlineListNode:
		serializeSetInlineList(b, tree, name, n, prefix)
	}
}

// writeInactiveMemberLines writes one `nop <path> <member>` line for each
// deactivated member of a bracket leaf-list, after the line that sets the whole
// list, so a set-format load reads the members back deactivated. `nop <path>
// <member>` is how this format spells a deactivated member of a plain
// leaf-list too (emitValueOrArrayNop), so the format has one spelling for it.
// Caller holds tree.mu.RLock.
func writeInactiveMemberLines(b *textbuf.Buffer, tree *Tree, name, prefix string) {
	leafPath := prefix + name
	for _, member := range tree.multiValues[name] {
		if tree.inactiveMembers[name][member] {
			writeSetMemberLeading(b, tree, name, member, leafPath)
			b.Str("nop ").Str(prefix).Str(name).Byte(' ').Str(QuoteIfNeeded(member)).Byte('\n')
			writeSetMemberTrailing(b, tree, name, member, leafPath)
		}
	}
}

// writeStoredLeafListLines writes the lines of a leaf-list on which a session
// changed single members beside a whole list. Each change is one line, in the
// order it was stored, with its own value: the reader applies them in that
// order, so a member delete saved before the list was set again does not take
// the member out of the new list. The committed line comes first. body is the
// text of the members the list has now, and cmd is the verb of its lines.
// Caller holds tree.mu.RLock and meta.mu.RLock.
func writeStoredLeafListLines(b *textbuf.Buffer, node Node, cmd, name, prefix, body string, entries []MetaEntry) {
	if body == "" {
		body = EmptyLeafList // A line with no value deletes the list.
	}
	replaced, committed := false, false
	for i := range entries {
		if entries[i].Member != "" {
			continue
		}
		if entries[i].Source == "" {
			committed = true
			continue
		}
		replaced = true
	}
	if !replaced && !committed {
		b.Str(cmd).Str(prefix).Str(name).Byte(' ').Str(bracketValue(body)).Byte('\n')
	}
	for i := range entries {
		if entries[i].Member != "" {
			continue
		}
		if entries[i].Source != "" {
			continue
		}
		line := entries[i]
		if !replaced || line.Value == "" {
			// The value an annotation holds can be older than the list.
			line.Value = body
		}
		writeLeafListChangeLine(b, node, cmd, name, prefix, line)
	}
	for i := range entries {
		if entries[i].Member == "" && entries[i].Source == "" {
			continue
		}
		writeLeafListChangeLine(b, node, cmd, name, prefix, entries[i])
	}
}

// writeLeafListChangeLine writes one change of a leaf-list: a whole list, the
// delete of it, or one member set or deleted. The set parser reads
// `delete <path> <member>` back as a member delete (walkAndRecordDeleteMeta).
func writeLeafListChangeLine(b *textbuf.Buffer, node Node, cmd, name, prefix string, entry MetaEntry) {
	if entry.Value == "" {
		writeDeleteMetaLine(b, name, prefix, entry)
		return
	}
	writeMetaPrefix(b, entry)
	if entry.Member != "" {
		b.Str("set ").Str(prefix).Str(name).Byte(' ').Str(QuoteIfNeeded(entry.Member)).Byte('\n')
		return
	}
	if _, plain := node.(*ValueOrArrayNode); plain && entry.Source != "" {
		cmd = cmdReplaceMembers + " "
	}
	b.Str(cmd).Str(prefix).Str(name).Byte(' ').Str(bracketValue(entry.Value)).Byte('\n')
}

// leafListPrinted reports whether tree holds anything of the leaf-list name to
// print a line for. writeDeleteMetaLines prints the changes of the others.
// Caller holds tree.mu.RLock.
func leafListPrinted(tree *Tree, name string) bool {
	if len(tree.multiValues[name]) > 0 {
		return true
	}
	_, set := tree.values[name]
	return set
}

// bracketValue spells a bracket leaf-list value, its members as
// JoinLeafListMembers spells them, inside brackets. A metadata entry holds
// that spelling, so a contested entry's line reads back as members too.
func bracketValue(members string) string {
	if members == EmptyLeafList {
		return members
	}
	var b textbuf.Buffer
	return b.Str("[ ").Str(members).Str(" ]").String()
}

// splitInactiveMembers separates leaf-list items into the full ordered member
// list (bare) and the subset that is deactivated. Deactivation is read from the
// out-of-band inactiveSet (a Tree.inactiveMembers[name] map); the member values
// in items are always clean and never carry an "inactive:" prefix. This is the
// single split point shared by every serializer/diff renderer.
func splitInactiveMembers(items []string, inactiveSet map[string]bool) (bare, inactive []string) {
	bare = make([]string, len(items))
	for i, item := range items {
		bare[i] = item
		if inactiveSet[item] {
			inactive = append(inactive, item)
		}
	}
	return bare, inactive
}

// emitValueOrArrayNop writes whole-leaf inactivity as one bracket nop, with
// separate member nops for independent member intent. An active leaf keeps
// its individual set/nop lines.
func emitValueOrArrayNop(b *textbuf.Buffer, tree *Tree, name, prefix string, bare, inactive []string) {
	if tree.inactiveValues[name] {
		writeWholeLeafListNop(b, name, prefix, bare)
		writeInactiveMemberLines(b, tree, name, prefix)
		return
	}
	inactiveSet := make(map[string]bool, len(inactive))
	for _, m := range inactive {
		inactiveSet[m] = true
	}
	leafPath := prefix + name
	for _, member := range bare {
		if inactiveSet[member] {
			writeSetMemberLeading(b, tree, name, member, leafPath)
			b.Str("nop ")
		} else {
			b.Str("set ")
		}
		b.Str(prefix)
		b.Str(name)
		b.Str(" ")
		b.Str(QuoteIfNeeded(member))
		b.Str("\n")
		if inactiveSet[member] {
			writeSetMemberTrailing(b, tree, name, member, leafPath)
		}
	}
}

// writeWholeLeafListNop distinguishes the whole leaf from a member nop. The
// full sequence is written, including repeats and independently inactive members.
func writeWholeLeafListNop(b *textbuf.Buffer, name, prefix string, members []string) {
	b.Str("nop ").Str(prefix).Str(name).Byte(' ').Str(bracketValue(JoinLeafListMembers(members))).Byte('\n')
}

// emitMetaValueOrArrayNop preserves the leaf annotation on a whole bracket nop
// or on each member line, with independent member inactivity kept separate.
func emitMetaValueOrArrayNop(b *textbuf.Buffer, meta *MetaTree, tree *Tree, name, prefix string, bare, inactive []string) {
	inactiveSet := make(map[string]bool, len(inactive))
	for _, m := range inactive {
		inactiveSet[m] = true
	}
	var entry MetaEntry
	hasEntry := false
	if meta != nil {
		if entries := meta.entries[name]; len(entries) == 1 {
			entry = entries[0]
			hasEntry = true
		}
	}
	if tree.inactiveValues[name] {
		if hasEntry {
			writeMetaPrefix(b, entry)
		}
		writeWholeLeafListNop(b, name, prefix, bare)
		writeInactiveMemberLines(b, tree, name, prefix)
		return
	}

	leafPath := prefix + name
	for _, member := range bare {
		if inactiveSet[member] {
			writeSetMemberLeading(b, tree, name, member, leafPath)
		}
		if hasEntry {
			writeMetaPrefix(b, entry)
		}
		if inactiveSet[member] {
			b.Str("nop ")
		} else {
			b.Str("set ")
		}
		b.Str(prefix)
		b.Str(name)
		b.Str(" ")
		b.Str(QuoteIfNeeded(member))
		b.Str("\n")
		if inactiveSet[member] {
			writeSetMemberTrailing(b, tree, name, member, leafPath)
		}
	}
}

// emitStructuralNop emits `nop <path>` for a container or list entry
// that is deactivated (Option A: structural marker before children).
func emitStructuralNop(b *textbuf.Buffer, sub *Tree, path string) {
	if sub == nil || !sub.IsInactive() {
		return
	}
	b.Str("nop ")
	b.Str(path)
	b.Str("\n")
}

// serializeSetContainer handles container nodes, including presence containers.
func serializeSetContainer(b *textbuf.Buffer, tree *Tree, name string, node *ContainerNode, prefix string) {
	var tb textbuf.Buffer
	blockPath := tb.Reset().Str(prefix).Str(name).String()
	if node.Presence {
		child := tree.containers[name]
		writeBlock := func() {
			writeSetBlockBefore(b, child, blockPath)
			// nop names the value flag; inactive names the block carrier.
			if child.IsInactive() {
				b.Str(cmdInactive).Byte(' ').Str(prefix).Str(name).Byte('\n')
			}
			childPrefix := tb.Reset().Str(prefix).Str(name).Byte(' ').String()
			serializeSetNode(b, child, node, childPrefix)
			writeSetBlockAfter(b, child, blockPath)
		}
		// An inactive line read after the value line deactivates the whole
		// presence name (walkAndMarkInactive), so a deactivated block is
		// written before the value line, where its marker names the block
		// alone.
		blockFirst := child != nil && child.IsInactive()
		if blockFirst {
			writeBlock()
		}
		if v, ok := tree.values[name]; ok {
			writeSetLeafLeading(b, tree, name, blockPath)
			b.Str(setOrNop(tree, name))
			b.Str(prefix)
			b.Str(name)
			if v != configTrue {
				b.Str(" ")
				b.Str(QuoteIfNeeded(v))
			}
			b.Str("\n")
			writeSetLeafTrailing(b, tree, name, blockPath)
		}
		if child != nil && !blockFirst {
			writeBlock()
		}
		return
	}

	if child := tree.containers[name]; child != nil {
		writeSetBlockBefore(b, child, blockPath)
		emitStructuralNop(b, child, blockPath)
		childPrefix := tb.Reset().Str(prefix).Str(name).Byte(' ').String()
		serializeSetNode(b, child, node, childPrefix)
		writeSetBlockAfter(b, child, blockPath)
	}
}

// serializeSetList handles list nodes with keyed entries.
func serializeSetList(b *textbuf.Buffer, tree *Tree, name string, node *ListNode, prefix string) {
	var tb textbuf.Buffer
	entries := tree.lists[name]
	if entries == nil {
		return
	}

	keys := ListEntryKeys(entries, tree.listOrder[name])

	for _, key := range keys {
		entry := entries[key]
		if entry == nil {
			continue
		}
		// The address is the storage key, so the lines of a repeat reach it
		// and not the first entry written under its key; the record line,
		// before every other line of the repeat, names that key.
		addressTokens, view := setFormEntry(node, key)
		tb.Reset().Str(prefix).Str(name).Byte(' ')
		writeListAddress(&tb, addressTokens)
		entryPath := tb.String()
		written := tree.listEntryKeyLocked(name, key)
		writeListKeyRecord(b, entryPath, key, written, ListKeyTokens(node, written))
		writeSetBlockBefore(b, entry, entryPath)
		start := b.Len()
		emitStructuralNop(b, entry, entryPath)
		emitAddressLine(b, entry, addressTokens, entryPath)
		entryPrefix := tb.Reset().Str(entryPath).Byte(' ').String()
		serializeSetNode(b, entry, view, entryPrefix)
		// An entry without emitted children still has to exist after replay.
		if b.Len() == start {
			b.Str("set ").Str(entryPath).Byte('\n')
		}
		writeSetBlockAfter(b, entry, entryPath)
	}
}

// serializeSetFreeform handles freeform nodes (set of key-value pairs).
func serializeSetFreeform(b *textbuf.Buffer, tree *Tree, name, prefix string) {
	child := tree.containers[name]
	if child == nil {
		return
	}

	blockPath := prefix + name
	writeSetBlockBefore(b, child, blockPath)
	if child.IsInactive() {
		b.Str(cmdInactive).Byte(' ').Str(blockPath).Byte('\n')
	}

	// child is a separate Tree from the outer RLock holder; lock it
	// before reading its values map.
	child.mu.RLock()
	keys := make([]string, 0, len(child.values))
	for k := range child.values {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	for _, k := range keys {
		v := child.values[k]
		b.Str(setOrNop(child, k))
		b.Str(prefix)
		b.Str(name)
		b.Str(" ")
		b.Str(QuoteIfNeeded(k))
		if v != configTrue {
			b.Str(" ")
			b.Str(QuoteIfNeeded(v))
		}
		b.Str("\n")
	}
	child.mu.RUnlock()

	writeSetBlockAfter(b, child, blockPath)
}

// serializeSetFlex handles flex nodes (flag, value, container, or list forms).
func serializeSetFlex(b *textbuf.Buffer, tree *Tree, name string, node *FlexNode, prefix string) {
	var tb textbuf.Buffer
	leafPath := prefix + name
	child := tree.containers[name]
	writeContainer := func() {
		writeSetBlockBefore(b, child, leafPath)
		// nop names the scalar flag; inactive names the block carrier.
		if child.IsInactive() {
			b.Str(cmdInactive).Byte(' ').Str(leafPath).Byte('\n')
		}
		childPrefix := tb.Reset().Str(prefix).Str(name).Byte(' ').String()
		serializeSetNode(b, child, node, childPrefix)
		writeSetBlockAfter(b, child, leafPath)
	}
	// An inactive line after a scalar value deactivates the whole flex name
	// (walkAndMarkInactive), so an inactive container precedes any scalar value.
	blockFirst := child != nil && child.IsInactive()
	if blockFirst {
		writeContainer()
	}

	_, hasVal := tree.values[name]
	mv := tree.multiValues[name]
	if hasVal || len(mv) > 0 {
		writeSetLeafLeading(b, tree, name, leafPath)
		cmd := setOrNop(tree, name)
		if hasVal {
			v := tree.values[name]
			b.Str(cmd)
			b.Str(prefix)
			b.Str(name)
			if v != configTrue {
				b.Str(" ")
				b.Str(QuoteIfNeeded(v))
			}
			b.Str("\n")
		} else {
			for _, v := range mv {
				b.Str(cmd)
				b.Str(prefix)
				b.Str(name)
				b.Str(" ")
				b.Str(QuoteIfNeeded(v))
				b.Str("\n")
			}
		}
		writeSetLeafTrailing(b, tree, name, leafPath)
	}

	// Container form
	if child != nil {
		if !blockFirst {
			writeContainer()
		}
	}

	// List entries
	if entries := tree.lists[name]; entries != nil {
		keys := ListEntryKeys(entries, tree.listOrder[name])
		for _, key := range keys {
			entry := entries[key]
			if entry == nil {
				continue
			}
			entryPath := tb.Reset().Str(prefix).Str(name).Byte(' ').Str(QuoteIfNeeded(key)).String()
			written := tree.listEntryKeyLocked(name, key)
			writeListKeyRecord(b, entryPath, key, written, []string{written})
			writeSetBlockBefore(b, entry, entryPath)
			entryPrefix := tb.Reset().Str(entryPath).Byte(' ').String()
			serializeSetNode(b, entry, node, entryPrefix)
			// inactive creates an empty named entry or marks an existing one
			// without colliding with a scalar flex value.
			if entry.IsInactive() {
				b.Str(cmdInactive).Byte(' ').Str(entryPath).Byte('\n')
			}
			writeSetBlockAfter(b, entry, entryPath)
		}
	}
}

// serializeSetInlineList handles inline list entries.
func serializeSetInlineList(b *textbuf.Buffer, tree *Tree, name string, node *InlineListNode, prefix string) {
	var tb textbuf.Buffer
	entries := tree.lists[name]
	if entries == nil {
		return
	}

	keys := ListEntryKeys(entries, tree.listOrder[name])

	for _, key := range keys {
		entry := entries[key]
		if entry == nil {
			continue
		}
		// The address is the storage key and a repeat opens with its record
		// line, as a keyed list entry does (serializeSetList).
		entryPath := tb.Reset().Str(prefix).Str(name).Byte(' ').Str(QuoteIfNeeded(key)).String()
		written := tree.listEntryKeyLocked(name, key)
		writeListKeyRecord(b, entryPath, key, written, []string{written})
		entryPrefix := tb.Reset().Str(entryPath).Byte(' ').String()

		writeSetBlockBefore(b, entry, entryPath)
		start := b.Len()
		emitStructuralNop(b, entry, entryPath)
		serializeSetNode(b, entry, node, entryPrefix)
		if b.Len() == start {
			b.Str("set ").Str(entryPath).Byte('\n')
		}
		writeSetBlockAfter(b, entry, entryPath)
	}
}

// serializeSetExtraValues writes tree values not in the schema.
func serializeSetExtraValues(b *textbuf.Buffer, tree *Tree, children []string, prefix string) {
	schemaNames := make(map[string]bool, len(children))
	for _, name := range children {
		schemaNames[name] = true
	}

	var extraKeys []string
	for k := range tree.values {
		if !schemaNames[k] {
			extraKeys = append(extraKeys, k)
		}
	}
	slices.Sort(extraKeys)

	for _, k := range extraKeys {
		leafPath := prefix + k
		writeSetLeafLeading(b, tree, k, leafPath)
		b.Str(setOrNop(tree, k))
		b.Str(prefix)
		b.Str(k)
		b.Str(" ")
		b.Str(QuoteIfNeeded(tree.values[k]))
		b.Str("\n")
		writeSetLeafTrailing(b, tree, k, leafPath)
	}
}

// --- Metadata-aware serialization ---

// SerializeSetWithMeta converts a Tree to flat set commands with metadata prefixes.
// Each leaf value becomes one line: [#user @time %session] set <path> <value>.
// Lines without metadata in the MetaTree are emitted as bare set commands.
// A ze:sensitive leaf prints in its $9$ form (encodeSecrets), never in clear,
// and so does every session entry for one, its ^previous key included
// (encodeSecretMeta). Tree comments are emitted as `comment <slot> ...` lines
// so SetParser.ParseWithMeta round-trips them alongside metadata prefixes.
func SerializeSetWithMeta(tree *Tree, meta *MetaTree, schema *Schema) string {
	var b textbuf.Buffer
	printed := encodedForPrint(tree, schema)
	writeSetRootHeadComments(&b, printed)
	serializeSetMetaNode(&b, printed, encodeSecretMeta(printed, meta, schema), schema.root, "")
	writeSetRootClosingComments(&b, printed)
	return b.String()
}

// writeMetaPrefix writes the metadata prefix for a leaf entry.
// Format: #user @source %ISO8601 ^previous (each present only if non-empty).
// The ^ field holds e.Base when there is no previous value. A previous value
// that would read as a base is quoted, which keeps the two apart.
func writeMetaPrefix(b *textbuf.Buffer, e MetaEntry) {
	if e.User != "" {
		b.Str("#")
		b.Str(e.User)
		b.Str(" ")
	}
	if e.Source != "" {
		b.Str("@")
		b.Str(e.Source)
		b.Str(" ")
	}
	if !e.Time.IsZero() {
		b.Str("%")
		b.Str(e.Time.UTC().Format(time.RFC3339))
		b.Str(" ")
	}
	if e.Previous != "" {
		b.Str("^")
		if strings.ContainsAny(e.Previous, " \"\\\n\r\t") || looksLikeChangeBase(e.Previous) {
			b.Byte('"')
			for i := range len(e.Previous) {
				switch e.Previous[i] {
				case '\\':
					b.Str(`\\`)
				case '"':
					b.Str(`\"`)
				case '\n':
					b.Str(`\n`)
				case '\r':
					b.Str(`\r`)
				case '\t':
					b.Str(`\t`)
				default:
					b.Byte(e.Previous[i])
				}
			}
			b.Byte('"')
		} else {
			b.Str(e.Previous)
		}
		b.Str(" ")
		return
	}
	if !e.Base.IsZero() {
		b.Byte('^')
		e.Base.write(b)
		b.Byte(' ')
	}
}

// metaContainerChild returns the child MetaTree for a container, or nil.
func metaContainerChild(meta *MetaTree, name string) *MetaTree {
	if meta == nil {
		return nil
	}
	return meta.containers[name]
}

// metaListEntry returns the MetaTree for a list entry key, or nil.
// List navigation: meta.containers[listName] -> .lists[key].
func metaListEntry(meta *MetaTree, listName, key string) *MetaTree {
	if meta == nil {
		return nil
	}
	listMeta := meta.containers[listName]
	if listMeta == nil {
		return nil
	}
	return listMeta.lists[key]
}

// serializeSetMetaNode walks schema children, emitting set commands with metadata.
//
// Holds tree.mu.RLock (and meta.mu.RLock when meta is non-nil) for the
// duration of the walk so callees can read tree / meta internals directly.
// Recursion into child trees and sub-metas acquires their own locks
// independently.
func serializeSetMetaNode(b *textbuf.Buffer, tree *Tree, meta *MetaTree, parent ChildProvider, prefix string) {
	tree.mu.RLock()
	defer tree.mu.RUnlock()
	if meta != nil {
		meta.mu.RLock()
		defer meta.mu.RUnlock()
	}
	for _, name := range parent.Children() {
		child := parent.Get(name)
		serializeSetMetaChild(b, tree, meta, name, child, prefix)
	}

	serializeSetMetaExtraValues(b, tree, meta, parent.Children(), prefix)
	writeDeleteMetaLines(b, tree, meta, parent, prefix)
}

// serializeSetMetaChild dispatches metadata-aware serialization by node type.
//
//nolint:cyclop // exhaustive switch over all node types is intentional
func serializeSetMetaChild(b *textbuf.Buffer, tree *Tree, meta *MetaTree, name string, node Node, prefix string) {
	var tb textbuf.Buffer
	switch n := node.(type) {
	case *LeafNode:
		if v, ok := tree.values[name]; ok {
			leafPath := tb.Reset().Str(prefix).Str(name).String()
			writeSetLeafLeading(b, tree, name, leafPath)
			if n.Type == TypeEmpty {
				writeMetaLeafLineFormat(b, meta, name, setOrNop(tree, name), leafPath, setFlagValue(v), setFlagValue)
			} else {
				pathPfx := tb.Reset().Str(prefix).Str(name).Byte(' ').String()
				writeMetaLeafLineFormat(b, meta, name, setOrNop(tree, name), pathPfx, QuoteIfNeeded(n.valueText(v)), QuoteIfNeeded)
			}
			writeSetLeafTrailing(b, tree, name, leafPath)
		}

	case *MultiLeafNode:
		if v, ok := multiLeafText(tree, name); ok {
			leafPath := tb.Reset().Str(prefix).Str(name).String()
			writeSetLeafLeading(b, tree, name, leafPath)
			pathPfx := tb.Reset().Str(prefix).Str(name).Byte(' ').String()
			writeMetaLeafLineCmd(b, meta, name, setOrNop(tree, name), pathPfx, v)
			writeSetLeafTrailing(b, tree, name, leafPath)
		}

	case *BracketLeafListNode:
		if !leafListPrinted(tree, name) {
			return
		}
		body, _ := bracketBody(tree, name)
		leafPath := tb.Reset().Str(prefix).Str(name).String()
		writeSetLeafLeading(b, tree, name, leafPath)
		if meta != nil && hasMemberEntries(meta.entries[name]) {
			writeStoredLeafListLines(b, n, setOrNop(tree, name), name, prefix, body, meta.entries[name])
		} else {
			pathPfx := tb.Reset().Str(prefix).Str(name).Byte(' ').String()
			writeMetaLeafLineFormat(b, meta, name, setOrNop(tree, name), pathPfx, bracketValue(body), bracketValue)
		}
		writeSetLeafTrailing(b, tree, name, leafPath)
		writeInactiveMemberLines(b, tree, name, prefix)

	case *ValueOrArrayNode:
		if !leafListPrinted(tree, name) {
			return
		}
		// Direct access: caller holds tree.mu.RLock (and meta.mu.RLock when
		// meta is non-nil; see serializeSetMetaNode).
		items, present := tree.multiValues[name]
		leafPath := tb.Reset().Str(prefix).Str(name).String()
		var entries []MetaEntry
		if meta != nil {
			entries = meta.entries[name]
		}
		wholeAssignment, wholeDelete := false, false
		for i := range entries {
			if entries[i].Member != "" {
				continue
			}
			if entries[i].Source == "" {
				continue
			}
			if entries[i].Value == "" {
				wholeDelete = true
				continue
			}
			wholeAssignment = true
		}
		if (wholeAssignment || wholeDelete) && hasMemberEntries(entries) {
			writeSetLeafLeading(b, tree, name, leafPath)
			writeStoredLeafListLines(b, n, "set ", name, prefix, JoinLeafListMembers(items), entries)
			writeWholeLeafInactive(b, tree, name, prefix)
			writeSetLeafTrailing(b, tree, name, leafPath)
			writeInactiveMemberLines(b, tree, name, prefix)
			return
		}
		if wholeAssignment {
			writeSetLeafLeading(b, tree, name, leafPath)
			writeValueOrArrayAssignments(b, tree, name, prefix, entries)
			writeSetLeafTrailing(b, tree, name, leafPath)
			writeInactiveMemberLines(b, tree, name, prefix)
			return
		}
		if hasMemberEntries(entries) {
			writeSetLeafLeading(b, tree, name, leafPath)
			writeLeafListMemberLines(b, tree, name, prefix, items, tree.inactiveMembers[name], entries)
			if tree.inactiveValues[name] {
				// As for a session whole assignment, this marker changes only
				// activation. Replacing the members here would discard member
				// operations the metadata retained beside the tree's current view.
				b.Str(cmdInactive).Byte(' ').Str(prefix).Str(name).Byte('\n')
			}
			writeSetLeafTrailing(b, tree, name, leafPath)
			return
		}
		if present {
			writeSetLeafLeading(b, tree, name, leafPath)
			bare, inactive := splitInactiveMembers(items, tree.inactiveMembers[name])
			if len(inactive) > 0 || tree.inactiveValues[name] {
				emitMetaValueOrArrayNop(b, meta, tree, name, prefix, bare, inactive)
			} else {
				pathPfx := tb.Reset().Str(prefix).Str(name).Byte(' ').String()
				if len(bare) == 1 {
					writeMetaLeafLine(b, meta, name, pathPfx, QuoteIfNeeded(bare[0]))
				} else {
					writeMetaLeafLine(b, meta, name, pathPfx, bracketValue(JoinLeafListMembers(bare)))
				}
			}
			writeSetLeafTrailing(b, tree, name, leafPath)
		}

	case *ContainerNode:
		serializeSetMetaContainer(b, tree, meta, name, n, prefix)

	case *ListNode:
		serializeSetMetaList(b, tree, meta, name, n, prefix)

	case *FreeformNode:
		serializeSetMetaFreeform(b, tree, meta, name, prefix)

	case *FlexNode:
		serializeSetMetaFlex(b, tree, meta, name, n, prefix)

	case *InlineListNode:
		serializeSetMetaInlineList(b, tree, meta, name, n, prefix)
	}
}

// writeValueOrArrayAssignments distinguishes whole session assignments from
// ordinary additive set lines. The explicit verb preserves that intent in a
// change file or saved draft without changing ordinary set/bracket ownership.
// entries MUST hold no member entry (writeStoredLeafListLines).
// The caller holds the tree and metadata read locks.
func writeValueOrArrayAssignments(b *textbuf.Buffer, tree *Tree, name, prefix string, entries []MetaEntry) {
	for _, entry := range entries {
		writeMetaPrefix(b, entry)
		if entry.Source != "" {
			if entry.Value == "" {
				b.Str("delete ").Str(prefix).Str(name).Byte('\n')
				continue
			}
		}
		value := entry.Value
		if value == "" {
			value = JoinLeafListMembers(tree.multiValues[name])
		}
		if entry.Source == "" {
			b.Str("set ")
		} else {
			b.Str(cmdReplaceMembers).Byte(' ')
		}
		b.Str(prefix).Str(name).Byte(' ').Str(bracketValue(value)).Byte('\n')
	}
	writeWholeLeafInactive(b, tree, name, prefix)
}

// writeWholeLeafInactive marks a deactivated leaf-list whose members were just
// written. A whole-leaf inactive marker does not turn the replacement before it
// into a second additive assignment or overwrite its ownership. Caller holds
// tree.mu.RLock.
func writeWholeLeafInactive(b *textbuf.Buffer, tree *Tree, name, prefix string) {
	if tree.inactiveValues[name] {
		b.Str(cmdInactive).Byte(' ').Str(prefix).Str(name).Byte('\n')
	}
}

// hasMemberEntries reports whether any metadata entry is a leaf-list
// member operation (add or delete of one member).
func hasMemberEntries(entries []MetaEntry) bool {
	for i := range entries {
		if entries[i].Member != "" {
			return true
		}
	}
	return false
}

// wholeLeafEntries answers the entries of entries that set or delete the
// whole leaf, dropping member entries. It answers entries itself when none is a
// member entry, the common case, so nothing is copied.
func wholeLeafEntries(entries []MetaEntry) []MetaEntry {
	if !hasMemberEntries(entries) {
		return entries
	}
	whole := make([]MetaEntry, 0, len(entries))
	for i := range entries {
		if entries[i].Member == "" {
			whole = append(whole, entries[i])
		}
	}
	return whole
}

// memberAddEntries returns the add-intent entries for a member, one for each
// session that added it. Delete intents (Value == "") never match: they are
// emitted separately as delete lines even if the member is still present in
// the tree.
func memberAddEntries(entries []MetaEntry, member string) []MetaEntry {
	var owners []MetaEntry
	for i := range entries {
		if entries[i].Member == member && entries[i].Value != "" {
			owners = append(owners, entries[i])
		}
	}
	return owners
}

// writeLeafListMemberLines serializes a leaf-list that carries per-member
// session metadata. A tree member gets one `set <path> <member>` line for each
// session that added it, with the prefix of that session, or one bare line
// when no session did. A commit reads the changes of its session from these
// lines, so an owner without a line loses the member. Then comes one line per
// member intent not represented in the tree — `delete <path> <member>` for
// delete intents, `set <path> <member>` for add intents whose member another
// session removed. This per-member form is what makes concurrent add-member
// sessions mergeable; it round-trips through the set parser's member-merge,
// which reads the lines of several owners as one member
// (sessionMemberCopies).
// Caller must hold tree.mu.RLock and meta.mu.RLock (see serializeSetMetaNode).
func writeLeafListMemberLines(b *textbuf.Buffer, tree *Tree, name, prefix string, items []string, inactiveMembers map[string]bool, entries []MetaEntry) {
	bare, inactive := splitInactiveMembers(items, inactiveMembers)
	inactiveSet := make(map[string]bool, len(inactive))
	for _, m := range inactive {
		inactiveSet[m] = true
	}
	// A member delete whose member the list still holds was followed by a
	// re-add of that member (`delete import a`, then `insert import a`), so
	// it goes first: written after the list, it would read back as removing
	// the member the list holds.
	for i := range entries {
		e := entries[i]
		if e.Member == "" || e.Value != "" || multiValueIndex(items, e.Member) < 0 {
			continue
		}
		writeMetaPrefix(b, e)
		b.Str("delete ").Str(prefix).Str(name).Byte(' ').Str(QuoteIfNeeded(e.Member)).Byte('\n')
	}
	leafPath := prefix + name
	written := make(map[string]bool, len(bare))
	for _, member := range bare {
		verb := "set "
		if inactiveSet[member] {
			verb = "nop "
			writeSetMemberLeading(b, tree, name, member, leafPath)
		}
		owners := memberAddEntries(entries, member)
		if len(owners) == 0 {
			owners = []MetaEntry{{}} // No prefix: one bare line.
		}
		// Each further copy in an ordered list is one more line of one owner.
		if written[member] {
			owners = owners[:1]
		}
		written[member] = true
		for _, owner := range owners {
			writeMetaPrefix(b, owner)
			b.Str(verb).Str(prefix).Str(name).Byte(' ').Str(QuoteIfNeeded(member)).Byte('\n')
		}
		if inactiveSet[member] {
			writeSetMemberTrailing(b, tree, name, member, leafPath)
		}
	}
	// What is left are the intents for a member that the list does not hold.
	for i := range entries {
		e := entries[i]
		if e.Member == "" {
			continue
		}
		if multiValueIndex(items, e.Member) >= 0 {
			continue
		}
		writeMetaPrefix(b, e)
		if e.Value == "" {
			b.Str("delete ")
		} else {
			b.Str("set ")
		}
		b.Str(prefix)
		b.Str(name)
		b.Str(" ")
		b.Str(QuoteIfNeeded(e.Member))
		b.Str("\n")
	}
}

// setFlagValue keeps the canonical presence value off a flag's command line.
// A malformed non-flag value stays visible so its reader can refuse it.
func setFlagValue(value string) string {
	if value == configTrue {
		return ""
	}
	return QuoteIfNeeded(value)
}

// writeMetaLeafLine writes set/nop line(s) with optional metadata prefix.
// Delegates to writeMetaLeafLineCmd with "set ".
func writeMetaLeafLine(b *textbuf.Buffer, meta *MetaTree, name, pathPrefix, value string) {
	writeMetaLeafLineCmd(b, meta, name, "set ", pathPrefix, value)
}

// writeMetaLeafLineCmd writes cmd line(s) with optional metadata prefix.
// cmd is "set " or "nop ". pathPrefix is everything before the value
// (including trailing space). value is the formatted value (empty for flags).
// For contested leaves (multiple session entries), it emits one line per entry.
func writeMetaLeafLineCmd(b *textbuf.Buffer, meta *MetaTree, name, cmd, pathPrefix, value string) {
	writeMetaLeafLineFormat(b, meta, name, cmd, pathPrefix, value, QuoteIfNeeded)
}

// writeMetaLeafLineFormat is writeMetaLeafLineCmd with the spelling of a
// contested entry's value given: QuoteIfNeeded for a leaf, bracketValue for a
// bracket leaf-list, whose entry value is several members.
func writeMetaLeafLineFormat(b *textbuf.Buffer, meta *MetaTree, name, cmd, pathPrefix, value string, entryValue func(string) string) {
	writeLine := func(text string) {
		b.Str(cmd).Str(pathPrefix)
		// The prefix of a flag ends with its name, because a flag has no value.
		// Glued to the name, one that it holds by mistake would read as another name.
		if text != "" && !strings.HasSuffix(pathPrefix, " ") {
			b.Byte(' ')
		}
		b.Str(text).Byte('\n')
	}
	if meta != nil {
		// A member entry is not a value of the whole leaf: its caller writes it
		// as its own line (writeStoredLeafListLines).
		entries := wholeLeafEntries(meta.entries[name])
		if len(entries) > 1 {
			for _, e := range entries {
				writeMetaPrefix(b, e)
				if e.Value == "" && e.Source != "" {
					b.Str("delete ")
					b.Str(strings.TrimRight(pathPrefix, " "))
					b.Str("\n")
					continue
				}
				if e.Value == "" {
					writeLine(value)
				} else {
					writeLine(entryValue(e.Value))
				}
			}
			return
		}
		if len(entries) == 1 {
			writeMetaPrefix(b, entries[0])
		}
	}
	writeLine(value)
}

// serializeSetMetaContainer handles container nodes with metadata.
func serializeSetMetaContainer(b *textbuf.Buffer, tree *Tree, meta *MetaTree, name string, node *ContainerNode, prefix string) {
	var tb textbuf.Buffer
	blockPath := tb.Reset().Str(prefix).Str(name).String()
	if node.Presence {
		child := tree.containers[name]
		writeBlock := func() {
			writeSetBlockBefore(b, child, blockPath)
			if child.IsInactive() {
				b.Str(cmdInactive).Byte(' ').Str(prefix).Str(name).Byte('\n')
			}
			childPrefix := tb.Reset().Str(prefix).Str(name).Byte(' ').String()
			serializeSetMetaNode(b, child, metaContainerChild(meta, name), node, childPrefix)
			writeSetBlockAfter(b, child, blockPath)
		}
		// As in serializeSetContainer: a deactivated block precedes the value
		// line, so its inactive marker names the block alone.
		blockFirst := child != nil && child.IsInactive()
		if blockFirst {
			writeBlock()
		}
		if v, ok := tree.values[name]; ok {
			writeSetLeafLeading(b, tree, name, blockPath)
			if v == configTrue {
				writeMetaLeafLineFormat(b, meta, name, setOrNop(tree, name), blockPath, "", setFlagValue)
			} else {
				writeMetaLeafLineCmd(b, meta, name, setOrNop(tree, name), tb.Reset().Str(prefix).Str(name).Byte(' ').String(), QuoteIfNeeded(v))
			}
			writeSetLeafTrailing(b, tree, name, blockPath)
		}
		if child == nil {
			writeAbsentContainerDeletes(b, metaContainerChild(meta, name), node, tb.Reset().Str(prefix).Str(name).Byte(' ').String())
			return
		}
		if !blockFirst {
			writeBlock()
		}
		return
	}

	if child := tree.containers[name]; child != nil {
		writeSetBlockBefore(b, child, blockPath)
		emitStructuralNop(b, child, blockPath)
		childPrefix := tb.Reset().Str(prefix).Str(name).Byte(' ').String()
		serializeSetMetaNode(b, child, metaContainerChild(meta, name), node, childPrefix)
		writeSetBlockAfter(b, child, blockPath)
		return
	}
	writeAbsentContainerDeletes(b, metaContainerChild(meta, name), node, tb.Reset().Str(prefix).Str(name).Byte(' ').String())
}

// writeAbsentContainerDeletes emits the deletes that sessions made in a
// container which the tree does not hold: a delete of the last leaf there leaves
// none once the text is read again. A setting there is not emitted, because its
// line would make the container again.
func writeAbsentContainerDeletes(b *textbuf.Buffer, meta *MetaTree, node *ContainerNode, prefix string) {
	if meta == nil {
		return
	}
	meta.mu.RLock()
	defer meta.mu.RUnlock()
	for _, name := range node.Children() {
		if container, ok := node.Get(name).(*ContainerNode); ok {
			writeAbsentContainerDeletes(b, metaContainerChild(meta, name), container, prefix+name+" ")
		}
		for _, entry := range meta.entries[name] {
			if entry.Source == "" {
				continue // The author of a committed line, which deletes nothing.
			}
			if entry.Value == "" {
				writeDeleteMetaLine(b, name, prefix, entry)
			}
		}
	}
}

// writeDeleteMetaLine emits the line of one change that sets nothing: the delete
// of a leaf, or of one member of a leaf-list.
func writeDeleteMetaLine(b *textbuf.Buffer, name, prefix string, entry MetaEntry) {
	writeMetaPrefix(b, entry)
	b.Str("delete ").Str(prefix).Str(name)
	if entry.Member != "" {
		b.Byte(' ').Str(QuoteIfNeeded(entry.Member))
	}
	b.Byte('\n')
}

// serializeSetMetaList handles list nodes with metadata.
func serializeSetMetaList(b *textbuf.Buffer, tree *Tree, meta *MetaTree, name string, node *ListNode, prefix string) {
	var tb textbuf.Buffer
	entries := tree.lists[name]
	if entries == nil {
		return
	}

	keys := ListEntryKeys(entries, tree.listOrder[name])

	for _, key := range keys {
		entry := entries[key]
		if entry == nil {
			continue
		}
		// The address is the storage key, so the lines of a repeat reach it
		// and not the first entry written under its key; the record line,
		// before every other line of the repeat, names that key.
		addressTokens, view := setFormEntry(node, key)
		tb.Reset().Str(prefix).Str(name).Byte(' ')
		writeListAddress(&tb, addressTokens)
		entryPath := tb.String()
		written := tree.listEntryKeyLocked(name, key)
		writeListKeyRecord(b, entryPath, key, written, ListKeyTokens(node, written))
		writeSetBlockBefore(b, entry, entryPath)
		start := b.Len()
		emitStructuralNop(b, entry, entryPath)
		emitAddressLine(b, entry, addressTokens, entryPath)
		entryPrefix := tb.Reset().Str(entryPath).Byte(' ').String()
		entryMeta := metaListEntry(meta, name, key)
		serializeSetMetaNode(b, entry, entryMeta, view, entryPrefix)
		// Structural markers or children already preserve nonempty entries.
		if b.Len() == start {
			b.Str("set ").Str(entryPath).Byte('\n')
		}
		writeSetBlockAfter(b, entry, entryPath)
	}
}

// leafLineWriter is a function that writes a single leaf line with metadata.
// cmd is "set " or "nop ". pathPrefix is the path up to and including the
// trailing space before the value. value is the formatted value (may be empty
// for flag-style entries). writeMetaLeafLineCmd satisfies this signature for
// metadata-aware set serialization.
type leafLineWriter func(b *textbuf.Buffer, meta *MetaTree, name, cmd, pathPrefix, value string)

// serializeSetMetaFreeform handles freeform nodes with metadata.
func serializeSetMetaFreeform(b *textbuf.Buffer, tree *Tree, meta *MetaTree, name, prefix string) {
	writeFreeformLines(b, tree, meta, name, prefix, writeMetaLeafLineCmd)
}

// serializeSetMetaFlex handles flex nodes with metadata.
func serializeSetMetaFlex(b *textbuf.Buffer, tree *Tree, meta *MetaTree, name string, node *FlexNode, prefix string) {
	writeFlexLines(b, tree, meta, name, node, prefix)
}

// serializeSetMetaInlineList handles inline list entries with metadata.
func serializeSetMetaInlineList(b *textbuf.Buffer, tree *Tree, meta *MetaTree, name string, node *InlineListNode, prefix string) {
	writeInlineListLines(b, tree, meta, name, node, prefix)
}

// writeFreeformLines is the shared implementation for freeform serialization.
//
// The non-meta writer ignores the childMeta argument (the nil path of
// writeLine). The meta writer (writeMetaLeafLineCmd) reads childMeta.entries,
// which lives on a sub-MetaTree that the caller's meta.mu.RLock does NOT
// cover; lock it here before handing it to writeLine.
func writeFreeformLines(b *textbuf.Buffer, tree *Tree, meta *MetaTree, name, prefix string, writeLine leafLineWriter) {
	var tb textbuf.Buffer
	child := tree.containers[name]
	childMeta := metaContainerChild(meta, name)
	if child == nil {
		if childMeta == nil {
			return
		}
		childMeta.mu.RLock()
		keys := make([]string, 0, len(childMeta.entries))
		for key := range childMeta.entries {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		for _, k := range keys {
			keyPrefix := tb.Reset().Str(prefix).Str(name).Byte(' ').Str(QuoteIfNeeded(k)).String()
			writeFreeformMetaDeleteOrSet(b, childMeta.entries[k], keyPrefix)
		}
		childMeta.mu.RUnlock()
		return
	}

	blockPath := prefix + name
	writeSetBlockBefore(b, child, blockPath)
	if child.IsInactive() {
		b.Str(cmdInactive).Byte(' ').Str(blockPath).Byte('\n')
	}

	// child is a separate Tree; lock it before reading its values map.
	child.mu.RLock()
	if childMeta != nil {
		childMeta.mu.RLock()
	}

	keys := make([]string, 0, len(child.values))
	for k := range child.values {
		keys = append(keys, k)
	}
	if childMeta != nil {
		for key := range childMeta.entries {
			if _, present := child.values[key]; present {
				continue
			}
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)

	for _, k := range keys {
		v, present := child.values[k]
		keyPrefix := tb.Reset().Str(prefix).Str(name).Byte(' ').Str(QuoteIfNeeded(k)).String()
		if !present {
			writeFreeformMetaDeleteOrSet(b, childMeta.entries[k], keyPrefix)
			continue
		}
		cmd := setOrNop(child, k)
		if v == configTrue {
			writeLine(b, childMeta, k, cmd, keyPrefix, "")
		} else {
			writeLine(b, childMeta, k, cmd, tb.Reset().Str(keyPrefix).Byte(' ').String(), QuoteIfNeeded(v))
		}
	}
	if childMeta != nil {
		childMeta.mu.RUnlock()
	}
	child.mu.RUnlock()

	writeSetBlockAfter(b, child, blockPath)
}

// writeFreeformMetaDeleteOrSet emits metadata-bearing delete/set lines for a
// freeform key absent from the live tree.
func writeFreeformMetaDeleteOrSet(b *textbuf.Buffer, entries []MetaEntry, keyPrefix string) {
	for _, e := range entries {
		writeMetaPrefix(b, e)
		if e.Value == "" {
			b.Str("delete ").Str(keyPrefix).Byte('\n')
		} else {
			b.Str("set ").Str(keyPrefix).Byte(' ').Str(QuoteIfNeeded(e.Value)).Byte('\n')
		}
	}
}

// writeFlexLines is the shared implementation for metadata-aware flex node serialization.
// Container/list children use serializeSetMetaNode, which recurses through the
// standard child dispatch.
func writeFlexLines(b *textbuf.Buffer, tree *Tree, meta *MetaTree, name string, node *FlexNode, prefix string) {
	var tb textbuf.Buffer
	leafPath := prefix + name
	child := tree.containers[name]
	writeContainer := func() {
		writeSetBlockBefore(b, child, leafPath)
		if child.IsInactive() {
			b.Str(cmdInactive).Byte(' ').Str(leafPath).Byte('\n')
		}
		childPrefix := tb.Reset().Str(prefix).Str(name).Byte(' ').String()
		serializeSetMetaNode(b, child, metaContainerChild(meta, name), node, childPrefix)
		writeSetBlockAfter(b, child, leafPath)
	}
	// As in serializeSetFlex: an inactive container precedes any scalar value
	// so its inactive marker names the container alone.
	blockFirst := child != nil && child.IsInactive()
	if blockFirst {
		writeContainer()
	}

	contested := meta != nil && len(meta.entries[name]) > 1
	_, hasVal := tree.values[name]
	mv := tree.multiValues[name]
	if hasVal || len(mv) > 0 {
		writeSetLeafLeading(b, tree, name, leafPath)
		cmd := setOrNop(tree, name)
		switch {
		case contested:
			// The line writer emits every competing whole-leaf assignment.
			// Calling it per occurrence would multiply the contested records.
			// A deleted flex leaf (neither values nor multiValues) is left to
			// writeDeleteMetaLines so its records are emitted once.
			fallbackPrefix := prefix + name
			fallbackValue := ""
			if hasVal {
				if v := tree.values[name]; v != configTrue {
					fallbackPrefix += " "
					fallbackValue = QuoteIfNeeded(v)
				}
			} else if len(mv) > 0 {
				fallbackPrefix += " "
				fallbackValue = QuoteIfNeeded(mv[0])
			}
			writeMetaLeafLineCmd(b, meta, name, cmd, fallbackPrefix, fallbackValue)
		case hasVal:
			v := tree.values[name]
			if v == configTrue {
				writeMetaLeafLineCmd(b, meta, name, cmd, prefix+name, "")
			} else {
				writeMetaLeafLineCmd(b, meta, name, cmd, prefix+name+" ", QuoteIfNeeded(v))
			}
		default:
			for _, v := range mv {
				writeMetaLeafLineCmd(b, meta, name, cmd, prefix+name+" ", QuoteIfNeeded(v))
			}
		}
		writeSetLeafTrailing(b, tree, name, leafPath)
	}

	if child != nil {
		if !blockFirst {
			writeContainer()
		}
	}

	if entries := tree.lists[name]; entries != nil {
		keys := ListEntryKeys(entries, tree.listOrder[name])
		for _, key := range keys {
			entry := entries[key]
			if entry == nil {
				continue
			}
			entryPath := tb.Reset().Str(prefix).Str(name).Byte(' ').Str(QuoteIfNeeded(key)).String()
			written := tree.listEntryKeyLocked(name, key)
			writeListKeyRecord(b, entryPath, key, written, []string{written})
			writeSetBlockBefore(b, entry, entryPath)
			entryPrefix := tb.Reset().Str(entryPath).Byte(' ').String()
			entryMeta := metaListEntry(meta, name, key)
			serializeSetMetaNode(b, entry, entryMeta, node, entryPrefix)
			if entry.IsInactive() {
				b.Str(cmdInactive).Byte(' ').Str(entryPath).Byte('\n')
			}
			writeSetBlockAfter(b, entry, entryPath)
		}
	}
}

// writeInlineListLines is the shared implementation for metadata-aware inline
// list serialization.
func writeInlineListLines(b *textbuf.Buffer, tree *Tree, meta *MetaTree, name string, node *InlineListNode, prefix string) {
	var tb textbuf.Buffer
	entries := tree.lists[name]
	if entries == nil {
		return
	}

	keys := ListEntryKeys(entries, tree.listOrder[name])

	for _, key := range keys {
		entry := entries[key]
		if entry == nil {
			continue
		}
		// The address is the storage key and a repeat opens with its record
		// line, as a keyed list entry does (serializeSetList).
		entryPath := tb.Reset().Str(prefix).Str(name).Byte(' ').Str(QuoteIfNeeded(key)).String()
		written := tree.listEntryKeyLocked(name, key)
		writeListKeyRecord(b, entryPath, key, written, []string{written})
		entryPrefix := tb.Reset().Str(entryPath).Byte(' ').String()
		entryMeta := metaListEntry(meta, name, key)

		writeSetBlockBefore(b, entry, entryPath)
		start := b.Len()
		emitStructuralNop(b, entry, entryPath)
		serializeSetMetaNode(b, entry, entryMeta, node, entryPrefix)
		if b.Len() == start {
			b.Str("set ").Str(entryPath).Byte('\n')
		}
		writeSetBlockAfter(b, entry, entryPath)
	}
}

// serializeSetMetaExtraValues writes extra values with metadata.
func serializeSetMetaExtraValues(b *textbuf.Buffer, tree *Tree, meta *MetaTree, children []string, prefix string) {
	schemaNames := make(map[string]bool, len(children))
	for _, name := range children {
		schemaNames[name] = true
	}

	var extraKeys []string
	for k := range tree.values {
		if !schemaNames[k] {
			extraKeys = append(extraKeys, k)
		}
	}
	slices.Sort(extraKeys)

	for _, k := range extraKeys {
		leafPath := prefix + k
		writeSetLeafLeading(b, tree, k, leafPath)
		writeMetaLeafLineCmd(b, meta, k, setOrNop(tree, k), prefix+k+" ", QuoteIfNeeded(tree.values[k]))
		writeSetLeafTrailing(b, tree, k, leafPath)
	}
}

// writeDeleteMetaLines emits delete lines for meta entries without corresponding tree values.
// When a session deletes a leaf, metadata survives in the meta tree but the tree value is gone.
// This function serializes those entries so they round-trip through parse.
//
// It handles the current tree node. writeAbsentContainerDeletes emits the deletes
// in a container that the tree lacks. The entries of a list entry that the tree
// lacks are not emitted: a line for them would name an entry that is not there.
func writeDeleteMetaLines(b *textbuf.Buffer, tree *Tree, meta *MetaTree, parent ChildProvider, prefix string) {
	if meta == nil {
		return
	}

	var names []string
	for name := range meta.entries {
		if _, hasValue := tree.values[name]; hasValue {
			continue
		}
		// Leaf-lists with members present were already serialized by the
		// ValueOrArrayNode member path (values stays in sync with
		// multiValues, but be defensive about the invariant).
		if len(tree.multiValues[name]) > 0 {
			continue
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return
	}
	slices.Sort(names)

	for _, name := range names {
		node := parent.Get(name)
		leafList := node != nil && isMemberLeafList(node)
		for _, e := range meta.entries[name] {
			if e.Value == "" {
				writeDeleteMetaLine(b, name, prefix, e)
				continue
			}
			if leafList {
				// Its value is several members, which one quoted word would join.
				writeLeafListChangeLine(b, node, "set ", name, prefix, e)
				continue
			}
			// Session set a value, but tree lacks it (another session deleted).
			value := QuoteIfNeeded(e.Value)
			if isFlagNode(node) {
				value = setFlagValue(e.Value) // The reader refuses a value on a flag.
			}
			writeMetaPrefix(b, e)
			b.Str("set ").Str(prefix).Str(name)
			if value != "" {
				b.Byte(' ').Str(value)
			}
			b.Byte('\n')
		}
	}
}

// isFlagNode reports whether a line that sets node holds its name alone: a leaf
// of type empty, or a presence container.
func isFlagNode(node Node) bool {
	switch n := node.(type) {
	case *LeafNode:
		return n.Type == TypeEmpty
	case *ContainerNode:
		return n.Presence
	}
	return false
}

// FilterSetByPath returns only the set/nop/inactive/comment lines whose path
// matches the given prefix, segment by segment: the schema groups each list
// entry's address into one segment (setPathSegments), so the path of entry
// `fe80::b` never matches a line of entry `fe80::b interface zbl0`. Returns
// all content when path is empty.
func FilterSetByPath(content string, schema *Schema, path []string) string {
	if len(path) == 0 {
		return content
	}
	want := setPathSegments(schema, path)
	var buf textbuf.Buffer
	for line := range strings.SplitSeq(content, "\n") {
		trimmed := strings.TrimSpace(line)
		verb, rest, _ := strings.Cut(trimmed, " ")
		if !isSetFormVerb(verb) {
			continue
		}
		tokens, err := splitQuotedTokens(rest)
		if err != nil {
			continue // SerializeSet writes no unterminated quote; such a line names no path.
		}
		if verb == cmdComment {
			pathTokens, ok := commentLinePathTokens(tokens)
			if !ok {
				continue
			}
			tokens = pathTokens
		}
		got := setPathSegments(schema, tokens)
		if len(got) < len(want) {
			continue
		}
		if slices.Equal(got[:len(want)], want) {
			buf.Str(line)
			buf.Byte('\n')
		}
	}
	return buf.String()
}

// isSetFormVerb reports whether verb opens a set-form line FilterSetByPath
// keeps.
func isSetFormVerb(verb string) bool {
	if verb == cmdSet {
		return true
	}
	if verb == cmdNop {
		return true
	}
	if verb == cmdInactive {
		return true
	}
	return verb == cmdComment
}

// setPathSegments groups path tokens into segments: a list entry's address
// (a multi-leaf key's first value and pairs) is ONE segment, every other
// token one each. So `bfd single-hop-session fe80::b` is a prefix of the
// lines of entry `fe80::b` and of no line of entry `fe80::b interface zbl0`.
// A nil schema, or a token past a leaf, gives one segment per token.
func setPathSegments(schema *Schema, tokens []string) []string {
	segments := make([]string, 0, len(tokens))
	var current ChildProvider
	if schema != nil {
		current = schema
	}
	for i := 0; i < len(tokens); {
		name := tokens[i]
		segments = append(segments, name)
		i++
		if current == nil {
			continue
		}
		switch n := current.Get(name).(type) {
		case *ListNode:
			if spanned := ListAddressLen(n, tokens[i:]); spanned > 0 {
				segments = append(segments, strings.Join(tokens[i:i+spanned], " "))
				i += spanned
			}
			current = n
		case *ContainerNode:
			current = n
		case *FlexNode:
			current = n
		default:
			current = nil // A leaf, or a name the schema does not know: the rest is values.
		}
	}
	return segments
}
