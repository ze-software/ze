// Design: docs/architecture/config/syntax.md — entries written under one key, in the set form
// Related: tree.go — AddListEntry and ListEntryKey, the record this file reads and writes
// Related: setparser.go — the set parser walk that reads the record line
// Related: serialize_set.go — the set-form writers that print the record line

package config

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The set form addresses every list entry by its storage key, so each line
// names one entry and a text of set lines reads back entry by entry. A repeat
// (an entry written under a key its list already held, Tree.AddListEntry) is
// stored under a generated key, and its record line says which key it was
// written under:
//
//	set bgp peer "edge#1" !list-key edge
//
// The word is configvalue.ListKeyField, the field a lowered map carries the
// same record in (Tree.ToPluginMap). No YANG node name starts with `!`, so the
// line never reads as a child of the entry. The writers print the record line
// before every other line of the repeat, and the parser files the entry under
// the generated key with the key as written recorded beside it. Without the
// record a line naming the written key reaches the first entry written under
// it, and the two entries read back as one.

// listRepeat answers the entry of list name stored under storageKey when that
// entry is a repeat: stored under a generated key, with the key it was written
// under recorded. ok is false for an entry stored under its own key, and for a
// key the list does not hold.
func (t *Tree) listRepeat(name, storageKey string) (entry *Tree, ok bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	entry = t.lists[name][storageKey]
	if entry == nil {
		return nil, false
	}
	if t.listEntryKeyLocked(name, storageKey) == storageKey {
		return nil, false
	}
	return entry, true
}

// recordListRepeat files the entry of list name stored under storageKey as
// written under written, and returns it. An entry the list does not hold is
// created after the ones it holds. It is AddListEntry for a reader that is
// told the storage key, where AddListEntry generates it.
//
// The caller MUST pass a storageKey AddListEntry generates for written
// (isGeneratedListKey).
func (t *Tree) recordListRepeat(name, storageKey, written string) *Tree {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.lists[name] == nil {
		t.lists[name] = make(map[string]*Tree)
	}
	entry := t.lists[name][storageKey]
	if entry == nil {
		entry = NewTree()
		t.lists[name][storageKey] = entry
		t.listOrder[name] = append(t.listOrder[name], storageKey)
	}
	t.setListEntryKeyLocked(name, storageKey, written)
	return entry
}

// EnsureListRepeat returns the entry of list name stored under storageKey,
// filed as written under written, creating it when the list does not hold it.
// It serves a tree that mirrors a repeat another tree holds: a session's
// change tree holds only what the session changed, so the entry written first
// under the key is not in it, and AddListEntry would store the repeat under
// the written key itself. The set-form writers then open the entry with its
// record line, and the text reads back to the same repeat.
//
// The caller MUST pass the storage key and the written key the mirrored tree
// holds for the entry (Tree.ListEntryKey).
//
// Safe for concurrent use.
func (t *Tree) EnsureListRepeat(name, storageKey, written string) *Tree {
	return t.recordListRepeat(name, storageKey, written)
}

// isGeneratedListKey reports whether storageKey is a key AddListEntry
// generates for a repeat of written: written, `#`, then a whole number from 1
// with no leading zero. It judges what a record line declares, never a key an
// operator wrote: a written key with that ending carries no record.
func isGeneratedListKey(storageKey, written string) bool {
	number, found := strings.CutPrefix(storageKey, written+"#")
	if !found {
		return false
	}
	if number == "" {
		return false
	}
	if number[0] == '0' {
		return false
	}
	for i := range len(number) {
		if number[i] < '0' {
			return false
		}
		if number[i] > '9' {
			return false
		}
	}
	return true
}

// writeListKeyRecord writes the record line of the entry at entryPath, the
// set-form path that ends with its storage address, when the entry is a
// repeat: writtenTokens is the address of the key it was written under
// (ListKeyTokens). An entry stored under its own key gets no line.
func writeListKeyRecord(b *textbuf.Buffer, entryPath, storageKey, written string, writtenTokens []string) {
	if storageKey == written {
		return
	}
	b.Str("set ").Str(entryPath).Byte(' ').Str(configvalue.ListKeyField).Byte(' ')
	writeListAddress(b, writtenTokens)
	b.Byte('\n')
}

// declaredRepeat is a repeat a record line declared, kept until the text is
// read: whether the list admits it depends on which of the entries written
// under the key are deactivated, and a later line can deactivate either.
type declaredRepeat struct {
	tree    *Tree    // the tree that holds the list
	name    string   // the list
	storage string   // the generated key the repeat is stored under
	written string   // the key it was written under
	path    []string // the setting path of the list, ending with its name
	address []string // the storage address, as the record line wrote it
	lineNum int
	// admits reports whether the list takes incoming beside existing when
	// both are active, as the hierarchical parser decides it.
	admits func(existing, incoming *Tree) bool
}

// refusal answers the refusal of a repeat the list does not admit, or nil. A
// list holds a second entry under a key when either is deactivated, or when
// the list's own rule admits it (admits): the rule the hierarchical parser
// applies (addParsedListEntry, addParsedInlineListEntry).
func (r declaredRepeat) refusal() error {
	entries := r.tree.GetList(r.name)
	repeat := entries[r.storage]
	// refuse-by-default: guards refuseUnadmittedRepeats -- a later delete line removed the repeat, so no second entry is left to judge
	if repeat == nil {
		return nil
	}
	if repeat.IsInactive() {
		return nil
	}
	for key, other := range entries {
		if key == r.storage {
			continue
		}
		if r.tree.ListEntryKey(r.name, key) != r.written {
			continue
		}
		if other.IsInactive() {
			continue
		}
		if r.admits(other, repeat) {
			continue
		}
		var fix textbuf.Buffer
		fix.Str(cmdInactive).Byte(' ')
		writeListAddress(&fix, r.path)
		fix.Byte(' ')
		writeListAddress(&fix, r.address)
		return lineErrorf(r.lineNum, "duplicate list key for %s: %s is written twice and both entries are active\n"+
			"a list holds a second entry under a key only while one of the two is deactivated\nfix: %s",
			r.name, r.written, fix.String())
	}
	return nil
}

// refuseUnadmittedRepeats judges every repeat the text declared, once the
// whole text is read, and forgets them. Parse and ParseWithMeta call it; a
// caller that feeds lines one at a time judges nothing.
func (p *SetParser) refuseUnadmittedRepeats() error {
	declared := p.repeats
	p.repeats = nil
	for _, repeat := range declared {
		if err := repeat.refusal(); err != nil {
			return err
		}
	}
	return nil
}

// listKeyRecord reads the record line of a repeat in a keyed list: after the
// list name, the storage address, the word !list-key, then the address the
// entry was written under. handled is false when tokens hold no record, and
// the caller reads the line as any other.
//
// The storage address is not judged against the key leaf: it is a generated
// key, and the record is what makes it one. The written address is judged as
// typed, except the anonymous key, which no operator types.
func (p *SetParser) listKeyRecord(tree *Tree, list *ListNode, name string, tokens []string, lineNum int) (handled bool, err error) {
	at := 1
	for at+1 < len(tokens) && list.isNonFirstKeyLeaf(tokens[at]) {
		at += 2
	}
	if at >= len(tokens) {
		return false, nil
	}
	if tokens[at] != configvalue.ListKeyField {
		return false, nil
	}
	storage := textbuf.Join(tokens[:at], " ")
	writtenTokens := tokens[at+1:]
	if len(writtenTokens) == 0 {
		return true, lineErrorf(lineNum, "%s %s: %s is followed by no key; it names the key the entry was written under\nfix: %s",
			name, storage, configvalue.ListKeyField, recordLineFix(p.lineAt(tokens), tokens[:at]))
	}
	written := ListAddress{Key: KeyDefault, First: KeyDefault, Tokens: 1}
	if len(writtenTokens) != 1 || writtenTokens[0] != KeyDefault {
		if refusal := ValidateListKey(list, p.lineAt(tokens), writtenTokens[0]); refusal != nil {
			return true, p.keyLineRefusal(lineNum, name, writtenTokens, refusal)
		}
		written, err = ParseListAddress(name, list, writtenTokens)
		if err != nil {
			return true, p.addressLineRefusal(lineNum, writtenTokens, err)
		}
	}
	if written.Tokens != len(writtenTokens) {
		return true, lineErrorf(lineNum, "%s %s: %s is followed by more than one key\n"+
			"a record line names the one key the entry was written under\nfix: %s",
			name, storage, configvalue.ListKeyField, recordLineFix(p.lineAt(tokens), tokens[:at]))
	}
	place := recordPlace{path: p.lineAt(tokens), address: tokens[:at], written: ListKeyTokens(list, written.Key)}
	if err := refuseListKeyRecord(tree, place, name, storage, written.Key, lineNum); err != nil {
		return true, err
	}
	entry := tree.recordListRepeat(name, storage, written.Key)
	for _, pair := range written.Pairs {
		entry.Set(pair.Leaf, pair.Value)
	}
	p.repeats = append(p.repeats, declaredRepeat{
		tree: tree, name: name, storage: storage, written: written.Key,
		path: p.lineAt(tokens), address: tokens[:at], lineNum: lineNum,
		admits: func(_, _ *Tree) bool { return allowsDuplicateParsedListEntries(list, written.Key) },
	})
	return true, nil
}

// singleWordListKeyRecord reads a single-word-key `!list-key` record line
// (`<storage key> !list-key <key as written>`) for inline-list and Flex nodes.
func (p *SetParser) singleWordListKeyRecord(
	tree *Tree,
	name string,
	tokens []string,
	lineNum int,
	validateWritten func(string) error,
	admits func(existing, incoming *Tree) bool,
) (handled bool, err error) {
	if len(tokens) < 2 {
		return false, nil
	}
	if tokens[1] != configvalue.ListKeyField {
		return false, nil
	}
	storage := tokens[0]
	if len(tokens) != 3 {
		return true, lineErrorf(lineNum, "%s %s: %s is followed by %d words; it names the one key the entry was written under\nfix: %s",
			name, storage, configvalue.ListKeyField, len(tokens)-2, recordLineFix(p.lineAt(tokens), tokens[:1]))
	}
	written := tokens[2]
	if validateWritten != nil {
		if err := validateWritten(written); err != nil {
			return true, lineErrorf(lineNum, "invalid key for %s: %w", name, err)
		}
	}
	place := recordPlace{path: p.lineAt(tokens), address: tokens[:1], written: []string{written}}
	if err := refuseListKeyRecord(tree, place, name, storage, written, lineNum); err != nil {
		return true, err
	}
	tree.recordListRepeat(name, storage, written)
	p.repeats = append(p.repeats, declaredRepeat{
		tree: tree, name: name, storage: storage, written: written,
		path: p.lineAt(tokens), address: tokens[:1], lineNum: lineNum,
		admits: admits,
	})
	return true, nil
}

// inlineListKeyRecord is listKeyRecord for an inline list, whose address is
// one word: `<storage key> !list-key <key as written>`.
func (p *SetParser) inlineListKeyRecord(tree *Tree, il *InlineListNode, name string, tokens []string, lineNum int) (handled bool, err error) {
	return p.singleWordListKeyRecord(tree, name, tokens, lineNum,
		func(written string) error { return ValidateValue(il.KeyType, written) },
		func(existing, incoming *Tree) bool { return allowsDuplicateInlineListEntry(il, existing, incoming) },
	)
}

// flexListKeyRecord is listKeyRecord for a Flex node's named block entries,
// whose address is one word: `<storage key> !list-key <key as written>`.
// It matches parseFlexValue, which admits repeated named blocks on a FlexNode.
func (p *SetParser) flexListKeyRecord(tree *Tree, _ *FlexNode, name string, tokens []string, lineNum int) (handled bool, err error) {
	return p.singleWordListKeyRecord(tree, name, tokens, lineNum, nil,
		func(_, _ *Tree) bool { return true },
	)
}

// refuseListKeyRecord refuses a record line whose storage key is not one the
// tree generates for a repeat of written, or whose entry an earlier line
// already filed under another key: the record line of a repeat comes before
// its other lines, so an entry read first without it is an entry written
// under the storage key itself. place is where the line sits, for the fix.
func refuseListKeyRecord(tree *Tree, place recordPlace, name, storage, written string, lineNum int) error {
	if !isGeneratedListKey(storage, written) {
		return lineErrorf(lineNum, "%s %s: %s names the key %s, and an entry repeating that key is stored as %s#<number>\n"+
			"the storage key and the key the entry was written under must agree\nfix: %s",
			name, storage, configvalue.ListKeyField, written, written, place.freeRepeatFix(tree, name, written))
	}
	if tree.GetList(name)[storage] == nil {
		return nil
	}
	if recorded := tree.ListEntryKey(name, storage); recorded != written {
		var at textbuf.Buffer
		writeListAddress(&at, place.path)
		at.Byte(' ')
		writeListAddress(&at, place.address)
		return lineErrorf(lineNum, "%s %s: %s names the key %s, and an earlier line wrote this entry under the key %s; "+
			"the %s line of an entry comes before its other lines\nfix: move this %s line above every other line of %s",
			name, storage, configvalue.ListKeyField, written, recorded, configvalue.ListKeyField,
			configvalue.ListKeyField, at.String())
	}
	return nil
}

// recordPlace is where a record line sits: path is the setting path of the
// list, ending with its name, address the storage address the line typed,
// and written the address of the key it names (ListKeyTokens).
type recordPlace struct {
	path    []string
	address []string
	written []string
}

// freeRepeatFix answers the record line that files a repeat of written under
// the first storage key the list leaves free for it, as Tree.AddListEntry
// would generate it.
func (r recordPlace) freeRepeatFix(tree *Tree, name, written string) string {
	entries := tree.GetList(name)
	storage := slices.Clone(r.written)
	last := storage[len(storage)-1]
	// A list of n entries leaves one generated key free among 1..n+1.
	for i := 1; i <= len(entries)+1; i++ {
		var key textbuf.Buffer
		key.Str(written).Byte('#').Int(int64(i))
		if entries[key.String()] != nil {
			continue
		}
		var suffix textbuf.Buffer
		storage[len(storage)-1] = suffix.Str(last).Byte('#').Int(int64(i)).String()
		break
	}
	var fix textbuf.Buffer
	fix.Str("set ")
	writeListAddress(&fix, r.path)
	fix.Byte(' ')
	writeListAddress(&fix, storage)
	fix.Byte(' ').Str(configvalue.ListKeyField).Byte(' ')
	writeListAddress(&fix, r.written)
	return fix.String()
}

// recordLineFix answers the fix of a record line at path, the setting path of
// the list ending with its name, for the storage address: the record line
// naming the key that address repeats when it is a generated key, and
// otherwise the line without a record, which files the entry under that
// address as written.
func recordLineFix(path, address []string) string {
	var fix textbuf.Buffer
	fix.Str("set ")
	writeListAddress(&fix, path)
	fix.Byte(' ')
	writeListAddress(&fix, address)
	last := address[len(address)-1]
	cut := strings.LastIndexByte(last, '#')
	if cut <= 0 {
		return fix.String()
	}
	if !isGeneratedListKey(last, last[:cut]) {
		return fix.String()
	}
	written := slices.Clone(address)
	written[len(written)-1] = last[:cut]
	fix.Byte(' ').Str(configvalue.ListKeyField).Byte(' ')
	writeListAddress(&fix, written)
	return fix.String()
}

// lineEntry answers the entry a line addresses in the list the line names
// before tokens: the repeat stored under the address when the tree holds one,
// as it is, and the creator's answer otherwise (EnsureListEntry). A repeat is
// returned here because its storage address is no key: the last word carries
// the generated ending, which the creator would write into a key leaf of an
// entry whose key names several leaves.
func (p *SetParser) lineEntry(tree *Tree, list *ListNode, tokens []string, addr ListAddress) (*Tree, error) {
	listPath := p.lineAt(tokens)
	if entry, ok := tree.listRepeat(lastWord(listPath), addr.Key); ok {
		return entry, nil
	}
	return EnsureListEntry(tree, listPath, list, addr)
}

// addressesRepeat reports whether tokens, the address a line types after the
// list name, names a repeat the tree holds: the one case in which a first key
// value the key leaf refuses is an address, the generated key the tree stores
// the repeat under.
func addressesRepeat(tree *Tree, list *ListNode, name string, tokens []string) bool {
	addr, err := parseListAddressForTree(tree, name, list, tokens)
	if err != nil {
		return false
	}
	_, ok := tree.listRepeat(name, addr.Key)
	return ok
}
