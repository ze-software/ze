// Design: docs/architecture/config/syntax.md — list and multi-leaf parsing
// Overview: parser.go — config parser core
// Related: parser_freeform.go — freeform, flex, and inline parsing

package config

import (
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// parseList parses a YANG list in three forms:
//   - Block of inline entries:  name { key1; key2 val; }
//   - Single inline entry:     name key val;
//   - Named block entry:       name key { field val; }
//   - Anonymous block entry:   name { field val; }  (key defaults to KeyDefault)
//
// Disambiguation when seeing `name {`: if the first word inside is a known
// child field → anonymous entry; otherwise → block of inline entries.
func (p *Parser) parseList(tree *Tree, name string, node *ListNode) error {
	tok := p.tok.peek()

	// Direct `{` — either anonymous entry or block of inline entries
	if tok.kind == tokenLBrace {
		p.tok.next() // consume {

		// Peek at first word to decide
		inner := p.tok.peek()
		if inner.kind == tokenRBrace {
			// Empty block — anonymous entry
			p.tok.next()
			return p.addParsedListEntry(tree, name, node, KeyDefault, NewTree(), tok.line)
		}

		// If the first word is an inactive: prefix or a known child field -> anonymous entry.
		// Quoted tokens are always entry keys (never keywords), so they enter parseListInlineBlock.
		if inner.kind == tokenWord {
			if inner.value == InactiveLeafName+":" {
				return p.parseListFieldBlock(tree, name, node, KeyDefault, inner.line)
			}
			if node.Get(inner.value) != nil {
				return p.parseListFieldBlock(tree, name, node, KeyDefault, inner.line)
			}
		}

		// Otherwise → block of inline entries (each line = key [positional values...] ;)
		return p.parseListInlineBlock(tree, name, node)
	}

	// Word — this is the key
	if tok.kind == tokenWord || tok.kind == tokenString {
		key := tok.value
		keyLine := tok.line
		keyTok := tok
		p.tok.next()

		if err := p.checkListKey(node, name, tok); err != nil {
			return p.listKeyRefusal(tok, name, key, err)
		}
		mark := p.tok.placeholdersUsed

		tok = p.tok.peek()

		// key { ... } — named block entry with child fields
		if tok.kind == tokenLBrace {
			p.tok.next() // consume {
			return p.parseListFieldBlock(tree, name, node, key, tok.line)
		}

		// key [values...] ; — single inline entry with positional values
		err := p.parseListInlineEntry(tree, name, node, key, keyLine)
		return p.refuseRowPlaceholders(node, name, keyTok, mark, err)
	}

	return p.errorf(tok, "expected key or '{' for %s, got %s", name, tok.kind)
}

// parseListFieldBlock parses the inside of { ... } as named fields for a single list entry.
// The opening { has already been consumed.
func (p *Parser) parseListFieldBlock(tree *Tree, name string, node *ListNode, key string, keyLine int) error {
	start := len(p.refusals)
	defer p.prefixRefusals(start, key)
	p.fullPath = append(p.fullPath, key)
	defer func() { p.fullPath = p.fullPath[:len(p.fullPath)-1] }()
	entry := NewTree()
	comments := p.newCommentScope(entry)

	for {
		tok := comments.begin()
		if tok.kind == tokenRBrace {
			p.tok.next()
			break
		}
		if tok.kind == tokenEOF {
			return p.errorf(tok, "unexpected EOF in %s block", name)
		}
		if tok.kind != tokenWord {
			return p.nameErrorf(tok, "expected keyword in %s block, got %s", name, tok.kind)
		}

		fieldName := tok.value
		p.tok.next()

		// Handle "inactive: <field> { ... }" sugar (same as in parseContainer).
		markInactive := false
		if fieldName == InactiveLeafName+":" {
			markInactive = true
			tok = p.tok.peek()
			if tok.kind != tokenWord {
				return p.nameErrorf(tok, "expected field name after inactive:, got %s", tok.kind)
			}
			fieldName = tok.value
			p.tok.next()
		}

		fieldNode := node.Get(fieldName)
		if fieldNode == nil {
			if err := nodeOfAnotherOS(node, name, fieldName, tok.line); err != nil {
				return err
			}
			if err := p.refuseTemplateUnknown(tok.line, name); err != nil {
				return err
			}
			if err := defaultOnlyInstanceKeyRefusal(p.schema, tok.line, name, p.fullPath, fieldName); err != nil {
				return err
			}
			hint := node.retiredHint(fieldName)
			if hint == "" {
				hint = node.misplacedHint(fieldName)
			}
			if hint == "" {
				hint = KeywordHint(p.path, fieldName, node)
			}
			return unknownNodeLinef(tok.line, "unknown field in %s: %s%s", name, fieldName, hint)
		}

		if markInactive {
			member, err := p.parseNodeInactive(entry, fieldName, fieldNode, tok.line)
			if err != nil {
				return prependSyntaxPath(err, p.shownValue(key))
			}
			comments.end(entry, fieldName, member)
			continue
		}

		if err := p.parseNode(entry, fieldName, fieldNode); err != nil {
			return prependSyntaxPath(err, p.shownValue(key))
		}
		comments.end(entry, fieldName, "")
	}

	return p.addParsedListEntry(tree, name, node, key, entry, keyLine)
}

// parseListInlineBlock parses a { ... } block containing multiple inline entries.
// Each line: key [positional_values...] ;
// The opening { has already been consumed.
func (p *Parser) parseListInlineBlock(tree *Tree, name string, node *ListNode) error {
	for {
		tok := p.tok.peek()
		if tok.kind == tokenRBrace {
			p.tok.next()
			return nil
		}
		if tok.kind == tokenEOF {
			return p.errorf(tok, "unexpected EOF in %s block", name)
		}
		if tok.kind != tokenWord && tok.kind != tokenString {
			return p.errorf(tok, "expected entry key in %s, got %s", name, tok.kind)
		}

		key := tok.value
		p.tok.next()

		if err := p.checkListKey(node, name, tok); err != nil {
			return p.listKeyRefusal(tok, name, key, err)
		}

		// Disambiguate: key { ... } = named block entry, key [values] ; = inline entry.
		if p.tok.peek().kind == tokenLBrace {
			p.tok.next() // consume {
			if err := p.parseListFieldBlock(tree, name, node, key, tok.line); err != nil {
				return err
			}
			continue
		}

		mark := p.tok.placeholdersUsed
		err := p.parseListInlineEntry(tree, name, node, key, tok.line)
		if err := p.refuseRowPlaceholders(node, name, tok, mark, err); err != nil {
			return err
		}
	}
}

// parseListInlineEntry parses a single inline list entry after the key is consumed.
// Assigns values positionally to children in YANG definition order until ;.
// The last child absorbs all remaining tokens, supporting variable-length content
// like a description. A registered row codec owns the entire tail instead.
//
// How those tokens are STORED depends on the KIND of the last child, and the two
// cases are decided by the schema rather than by whether brackets were written:
//   - A leaf-list (BracketLeafListNode, ValueOrArrayNode) takes them as MEMBERS,
//     through the same store the block form uses, so `nth 2 [ 3491 ];` and
//     `nth 2 { asn [ 3491 ]; }` produce one tree.
//   - Every other kind takes the space-joined text, brackets included.
func (p *Parser) parseListInlineEntry(tree *Tree, name string, node *ListNode, key string, keyLine int) error {
	if node.RowCodec != "" {
		return p.parseCodecRow(tree, name, node, key, keyLine)
	}
	entry := NewTree()
	children := node.Children()

	// Threshold: tokens beyond this index are collected into the last child.
	// For N children, first N-1 get one token each; last child gets all remaining.
	lastIdx := len(children) - 1
	childIdx := 0
	var lastParts []string
	var wroteList bool
	// endTok holds the first token of the last child's value until the statement
	// ends, then the `;` with the column of that token. The members of a
	// leaf-list hold no column, so it stays empty for one.
	var endTok token

	lastIsLeafList := lastIdx >= 0 && isInlineLeafListChild(node.Get(children[lastIdx]))

	for {
		tok := p.tok.peek()
		if tok.kind == tokenSemicolon {
			endTok = tok.atValue(endTok)
			p.tok.next()
			break
		}

		// Handle bracket content: [ val1 val2 ... ]
		if tok.kind == tokenLBracket {
			if lastIdx >= 0 {
				if err := p.refuseInlineSlot(tok, name, key, node, children[lastIdx]); err != nil {
					return err
				}
			}
			mark := p.tok.placeholdersUsed
			arrayVals, err := p.collectArray()
			if err != nil {
				return err
			}
			if lastIdx < 0 {
				continue
			}
			if err := p.refuseInlineArray(tok, mark, name, node.Get(children[lastIdx])); err != nil {
				return err
			}
			if lastIsLeafList {
				wroteList = true
				lastParts = append(lastParts, arrayVals...)
			} else {
				if len(lastParts) == 0 {
					endTok = tok
				}
				var tb textbuf.Buffer
				lastParts = append(lastParts, tb.Str("[ ").Join(arrayVals, " ").Str(" ]").String())
			}
			if childIdx < lastIdx {
				childIdx = lastIdx // Jump to last child collection
			}
			continue
		}

		if tok.kind != tokenWord && tok.kind != tokenString {
			return p.errorf(tok, "expected value or ';' in %s entry, got %s", name, tok.kind)
		}
		text := tok.value
		if slot := min(childIdx, lastIdx); slot >= 0 {
			if err := p.refuseInlineSlot(tok, name, key, node, children[slot]); err != nil {
				return err
			}
			var err error
			if text, err = p.inlineSlotText(tok, name, node, children[slot]); err != nil {
				return err
			}
		}

		switch {
		case childIdx < lastIdx && isInlineLeafListChild(node.Get(children[childIdx])):
			// A leaf-list before the last child takes its one value as a
			// MEMBER, through the store the block form uses: a plain Set
			// stored it where no printer reads a leaf-list, so `ze config fmt`
			// dropped it (FuzzFormatRoundTrip, `pppoe { interface 0 0 }`).
			if err := p.setInlineLastChild(entry, name, node, children[childIdx], []string{text}, tok); err != nil {
				return prependSyntaxPath(err, p.shownValue(key))
			}
			childIdx++
		case childIdx < lastIdx:
			// Positional assignment for children before the last. A $9$
			// key decodes here as it does in the block form (parseLeaf).
			leaf, _ := node.Get(children[childIdx]).(*LeafNode)
			value, err := decodeSecretLeaf(entry, children[childIdx], leaf, text)
			if err != nil {
				return p.errorf(tok, "%v", err)
			}
			refusal := p.checkInlineChild(node, children[childIdx], value)
			if p.refusesValue(refusal) {
				return p.valueRefusal(tok, refusal, fileFix(children[childIdx]+" ", ";"), []string{p.shownValue(key), children[childIdx]},
					"invalid value for %s.%s: %v", name, children[childIdx], refusal)
			}
			if refusal == nil {
				value = NormalizeLeafNodeValue(leaf, value)
			}
			entry.Set(children[childIdx], value)
			childIdx++
		case lastIdx >= 0:
			// Collect into last child
			if len(lastParts) == 0 && !lastIsLeafList {
				endTok = tok
			}
			lastParts = append(lastParts, text)
		}
		p.tok.next()
	}

	// Brackets write the last child even when they enclose no members.
	wroteChild := wroteList || len(lastParts) > 0
	if wroteChild {
		if err := p.setInlineLastChild(entry, name, node, children[lastIdx], lastParts, endTok); err != nil {
			return prependSyntaxPath(err, p.shownValue(key))
		}
	}

	return p.addParsedListEntry(tree, name, node, key, entry, keyLine)
}

// refuseInlineSlot refuses a value of a one-line list entry that lands on a
// child holding no value of its own: a container (presence aside), a list,
// an inline list or a freeform block. The tree would store the text under the
// child's name where no printer looks, so `ze config fmt` dropped it and the
// formatted config lowered to another map (FuzzFormatRoundTrip). tok is the
// value token, or the `[` of a bracket list. A value for a list that holds a
// secret can be that secret (positionalLeaf), so it is masked.
func (p *Parser) refuseInlineSlot(tok token, name, key string, node *ListNode, slot string) error {
	if inlineSlotTakesValue(node.Get(slot)) {
		return nil
	}
	shown := p.shownValue(tok.value)
	if holdsSecretLeaf(node) {
		shown = SecretDataPlaceholder
	}
	return p.errorf(tok, "%s %s: the one-line entry gives %q to %s, which holds no value of its own\n  write the entry as a block: %s %s { %s { ... } }",
		name, p.shownValue(key), shown, slot, name, p.shownValue(key), slot)
}

// inlineSlotTakesValue reports whether a list child stores the text a one-line
// entry assigns it where the serializer reads it back (tree.values): every
// leaf kind, a flex node's value form and a presence container's value form.
func inlineSlotTakesValue(child Node) bool {
	switch n := child.(type) {
	case *LeafNode, *MultiLeafNode, *BracketLeafListNode, *ValueOrArrayNode, *FlexNode:
		return true
	case *ContainerNode:
		return n.Presence
	}
	return false
}

// isInlineLeafListChild reports whether a list child holds MEMBERS rather than
// one string, so an inline entry's tokens must reach it through the leaf-list
// store instead of being joined.
//
// MultiLeafNode is deliberately absent. It is spelled `name word word;` and
// parseMultiLeaf replaces the whole value with SetSlice, so it is a single-valued
// leaf that happens to be written in several words. BracketLeafListNode and
// ValueOrArrayNode are the two kinds whose block-form parse ends in
// AppendSlice/AppendSequence, which is what makes GetSlice answer.
func isInlineLeafListChild(child Node) bool {
	switch child.(type) {
	case *BracketLeafListNode, *ValueOrArrayNode:
		return true
	}
	return false
}

// setInlineLastChild writes the tokens an inline list entry collected for its
// last child. A leaf-list child takes them as members through the same store the
// block form uses; every other kind takes the space-joined string.
func (p *Parser) setInlineLastChild(entry *Tree, name string, node *ListNode, childName string, parts []string, tok token) error {
	if err := p.refuseTemplateNodeAt(childName, node.Get(childName), tok.place()); err != nil {
		return err
	}
	// The two stores leave the leaf's name to parseNode, which this path
	// does not cross, so it is named here.
	switch child := node.Get(childName).(type) {
	case *BracketLeafListNode:
		member := positionalLeaf(node, child.memberLeaf())
		return prependSyntaxPath(p.storeBracketMembers(entry, childName, child, member, parts, tok), childName)
	case *ValueOrArrayNode:
		member := positionalLeaf(node, child.memberLeaf())
		return prependSyntaxPath(p.storeValueOrArrayMembers(entry, childName, child, member, parts, tok), childName)
	}

	// A $9$ key decodes here as it does in the block form (parseLeaf), which
	// is what `user { alice $9$...; }` reads back through.
	leaf, _ := node.Get(childName).(*LeafNode)
	joined := textbuf.Join(parts, " ")
	if err := p.refuseTemplateSecret(token{value: joined, line: tok.line, col: tok.col}, childName, leaf); err != nil {
		return err
	}
	value, err := decodeSecretLeaf(entry, childName, leaf, joined)
	if err != nil {
		return p.errorf(tok, "%v", err)
	}
	refusal := p.checkInlineChild(node, childName, value)
	if p.refusesValue(refusal) {
		return p.valueRefusal(tok, refusal, fileFix(childName+" ", ";"), []string{childName}, "invalid value for %s.%s: %v", name, childName, refusal)
	}
	if refusal == nil {
		value = NormalizeLeafNodeValue(leaf, value)
	}
	entry.Set(childName, value)
	return nil
}

// addParsedListEntry stores an entry the parser read under its first word.
// A list whose YANG key names several leaves stores it under the canonical
// address (list_key.go), built from the first word and the body's key
// leaves, so the duplicate check below compares whole keys: two entries for
// one peer on two interfaces are two entries, and `vrf default` written or
// omitted is one.
func (p *Parser) addParsedListEntry(tree *Tree, name string, node *ListNode, key string, entry *Tree, line int) error {
	if node != nil && key != KeyDefault {
		canonical, err := canonicalParsedListKey(name, node, key, entry)
		if err != nil {
			return p.errorf(token{line: line}, "%v", p.listKeyError(name, err))
		}
		key = canonical
	}
	if entries := tree.GetList(name); entries != nil {
		// An `inactive:` entry is marked only after it is stored.
		incomingInactive := entry.IsInactive() || p.parsingInactiveStatement()
		allowDuplicate := allowsDuplicateParsedListEntries(node, key)
		for existingKey, existing := range entries {
			if tree.ListEntryKey(name, existingKey) != key {
				continue
			}
			if allowDuplicate || incomingInactive || existing.IsInactive() {
				continue
			}
			return p.errorf(token{line: line}, "duplicate list key for %s: %s", name, p.shownValue(key))
		}
	}
	tree.AddListEntry(name, key, entry)
	p.stmtTree = entry
	return nil
}

// allowsDuplicateParsedListEntries reports whether list node keeps a second
// active entry written under key: a list the schema declares a sequence
// (ze:ordered) or the anonymous entries of a keyless list with a display key.
// The set parser asks the same question of a repeat it reads (list_repeat.go).
func allowsDuplicateParsedListEntries(node *ListNode, key string) bool {
	if node == nil {
		return false
	}
	if node.Ordered {
		return true
	}
	return key == KeyDefault && node.KeyName == "" && node.DisplayKey != ""
}

// listKeyRefusal answers the refusal of key, the entry key of list name read
// at tok. The refusal names the key after the list (the list's caller names
// the list itself), and its fix is the entry line with the key replaced. A
// key refused by its type alone, on a list with no key leaf, keeps its text.
func (p *Parser) listKeyRefusal(tok token, name, key string, err error) error {
	return p.valueRefusal(tok, err, fileFix(name+" ", " { ... }"), []string{p.shownValue(key)}, "invalid key for %s: %v", name, err)
}

// parseMultiLeaf parses multiple words until semicolon: `name word word;`.
//
// The words are stored with SetSlice, so GetSlice answers them with their token
// boundaries: a quoted word that holds a space stays one word. Get answers the
// joined mirror, which quotes such a word, so it reads back the same. SetSlice
// replaces, so the leaf stays single-valued and a repeated statement wins.
func (p *Parser) parseMultiLeaf(tree *Tree, name string, node *MultiLeafNode) error {
	var words []string
	var firstTok, endTok token

	for {
		tok := p.tok.peek()
		if tok.kind == tokenSemicolon {
			endTok = tok
			p.tok.next()
			break
		}
		if tok.kind != tokenWord && tok.kind != tokenString {
			return p.errorf(tok, "expected value or ';' for %s, got %s", name, tok.kind)
		}

		if len(words) == 0 {
			firstTok = tok
		}
		words = append(words, tok.value)
		p.tok.next()
	}

	// SetSlice with no words would delete the leaf, so a statement that names
	// no value would read as one that was never written.
	if len(words) == 0 {
		return p.errorf(endTok, "expected value for %s, got ';'", name)
	}
	joined := textbuf.Join(words, " ")
	if err := p.checkLeaf(node.memberLeaf(), []string{name}, joined); p.refusesValue(err) {
		return p.valueRefusal(endTok.atValue(firstTok), err, fileFix(name+" ", ";"), nil, "invalid value for %s: %v", name, err)
	}
	tree.SetSlice(name, words)
	return nil
}

// parseBracketLeafList parses a bracketed leaf-list: `name [ item item ... ];`.
func (p *Parser) parseBracketLeafList(tree *Tree, name string, node *BracketLeafListNode) error {
	tok := p.tok.peek()
	if tok.kind != tokenLBracket {
		return p.errorf(tok, "expected '[' after %s, got %s", name, tok.kind)
	}
	p.tok.next() // consume [

	var items []string

	for {
		tok = p.tok.peek()
		if tok.kind == tokenRBracket {
			p.tok.next() // consume ]
			break
		}
		if tok.kind != tokenWord && tok.kind != tokenString {
			return p.unclosedList(tok, name, items)
		}

		item, err := memberText(tok)
		if err != nil {
			return err
		}
		items = append(items, item)
		p.tok.next()
	}

	// Expect semicolon
	tok = p.tok.peek()
	if tok.kind != tokenSemicolon {
		return p.errorf(tok, "expected ';' after %s array, got %s", name, tok.kind)
	}
	p.tok.next()

	// A refusal names the member, and the items hold no column.
	return p.storeBracketLeafList(tree, name, node, items, tok.atValue(token{}))
}

// storeBracketLeafList validates collected bracket leaf-list items and stores
// them. It is the one store for this node kind: the statement form above and an
// inline list entry whose last child is a bracket leaf-list both end here, so the
// two syntaxes cannot disagree about what a bracket means.
//
// It stores the members AND the joined scalar mirror, exactly like the sibling
// leaf-list path (storeValueOrArray). AppendSlice (not SetSlice) so a leaf-list
// spelled as repeated `name value;` statements accumulates per YANG (RFC 7950
// sec 7.7) instead of the last statement silently winning; a single bracket
// statement on an empty leaf-list is unchanged. AppendSlice re-syncs the scalar
// mirror to the active members, so Get() keeps returning the joined form and
// stays consistent with GetSlice; without a slice store, GetSlice returns nil
// and ToMap emits the joined text as one string, so every consumer sees
// `[ a b ]` as the single value "a b" -- which is why a unit could not carry
// two addresses. An ordered SEQUENCE (ze:ordered) preserves duplicates.
func (p *Parser) storeBracketLeafList(tree *Tree, name string, node *BracketLeafListNode, items []string, tok token) error {
	return p.storeBracketMembers(tree, name, node, node.memberLeaf(), items, tok)
}

// storeBracketMembers is storeBracketLeafList with the restrictions each item is
// judged against given by the caller: the node's own, or positionalLeaf's.
func (p *Parser) storeBracketMembers(tree *Tree, name string, node *BracketLeafListNode, member *LeafNode, items []string, tok token) error {
	refusal := p.checkMembers(member, []string{name}, items)
	if p.refusesValue(refusal) {
		return p.valueRefusal(tok, refusal, fileFix(name+" [ ", " ];"), nil, "invalid value for %s: %v", name, refusal)
	}
	// A refused member a parser keeps (KeepRefusedValues) leaves the members
	// as written.
	if refusal == nil {
		items = normalizeLeafListMembers(node, items)
	}

	if node.rejectsEmpty {
		tree.KeepEmptyList(name)
	}
	if node.Ordered {
		tree.AppendSequence(name, items)
	} else {
		tree.AppendSlice(name, items)
	}
	return nil
}

// parseValueOrArray parses either "value;" or "[ item item ... ];".
// Stores result as a slice via SetSlice for GetSlice() access.
// Also stores as space-separated string via Set for Get() access.
func (p *Parser) parseValueOrArray(tree *Tree, name string, node *ValueOrArrayNode) error {
	items, _, tok, err := p.collectValueOrArrayItems(name)
	if err != nil {
		return err
	}
	return p.storeValueOrArray(tree, name, node, items, tok)
}

// collectValueOrArrayItems reads the value part of a plain leaf-list
// statement: "value;", "value value ...;" or "[ item item ... ];".
// Returns the raw items, whether the bracket form was used, and the
// terminating token (for error positions), which has the line and no column:
// the items hold none, so a refusal of one cannot name it.
func (p *Parser) collectValueOrArrayItems(name string) (items []string, bracket bool, tok token, err error) {
	tok = p.tok.peek()

	// Check if it's an array (starts with [)
	if tok.kind == tokenLBracket {
		bracket = true
		p.tok.next() // consume [

		for {
			tok = p.tok.peek()
			if tok.kind == tokenRBracket {
				p.tok.next() // consume ]
				break
			}
			if tok.kind != tokenWord && tok.kind != tokenString {
				return nil, bracket, tok, p.unclosedList(tok, name, items)
			}

			item, err := memberText(tok)
			if err != nil {
				return nil, bracket, tok, err
			}
			items = append(items, item)
			p.tok.next()
		}

		// Expect semicolon
		tok = p.tok.peek()
		if tok.kind != tokenSemicolon {
			return nil, bracket, tok, p.errorf(tok, "expected ';' after %s, got %s", name, tok.kind)
		}
		p.tok.next()
	} else {
		// Parse as single value or multiple space-separated values
		for {
			tok = p.tok.peek()
			if tok.kind == tokenSemicolon {
				p.tok.next() // consume ;
				break
			}
			if tok.kind != tokenWord && tok.kind != tokenString {
				return nil, bracket, tok, p.errorf(tok, "expected value or ';' in %s, got %s", name, tok.kind)
			}

			item, err := memberText(tok)
			if err != nil {
				return nil, bracket, tok, err
			}
			items = append(items, item)
			p.tok.next()
		}
	}
	return items, bracket, tok.atValue(token{}), nil
}

// storeValueOrArray validates collected leaf-list items against the schema
// and stores them (slice for GetSlice, joined string for Get). An inline
// "inactive:" member prefix (the compact deactivation form operators may write
// directly in a bracket list, e.g. `filters [ inactive:no-self-as ... ]`) is
// normalized here into the out-of-band per-member marker: the stored member
// value is clean and validated clean, so no value ever carries the prefix.
func (p *Parser) storeValueOrArray(tree *Tree, name string, node *ValueOrArrayNode, items []string, tok token) error {
	return p.storeValueOrArrayMembers(tree, name, node, node.memberLeaf(), items, tok)
}

// storeValueOrArrayMembers is storeValueOrArray with the restrictions each item
// is judged against given by the caller: the node's own, or positionalLeaf's.
func (p *Parser) storeValueOrArrayMembers(tree *Tree, name string, node *ValueOrArrayNode, judge *LeafNode, items []string, tok token) error {
	clean, deactivated := stripInactiveMemberPrefix(items)

	// Each member is judged against the leaf-list's enumeration, type and
	// patterns, the refusal naming the member it refused.
	refusal := p.checkMembers(judge, []string{name}, clean)
	if p.refusesValue(refusal) {
		return p.valueRefusal(tok, refusal, fileFix(name+" ", ";"), nil, "invalid value for %s: %v", name, refusal)
	}
	// Each member in its stored spelling (a bare host as its prefix), so the
	// dedup and the deactivations below match the stored members. A refused
	// member a parser keeps (KeepRefusedValues) leaves the members as written.
	if refusal == nil {
		clean = normalizeLeafListMembers(node, clean)
		deactivated = normalizeLeafListMembers(node, deactivated)
	}

	// Store clean members; AppendSlice (not SetSlice) so repeated `name value;`
	// statements accumulate per YANG (RFC 7950 sec 7.7) instead of the last one
	// silently winning; a single statement on an empty leaf-list is unchanged.
	// AppendSlice re-syncs the scalar mirror to the active members (excluding any
	// member deactivated by an earlier statement); the loop below then deactivates
	// this statement's inactive: members, each re-syncing again. An ordered
	// SEQUENCE (ze:ordered: AS_PATH, MPLS labels) preserves duplicates -- collapsing
	// `as-path [ 65001 65001 ]` to one AS drops a load-bearing prepend.
	if node.rejectsEmpty {
		tree.KeepEmptyList(name)
	}
	if node.Ordered {
		tree.AppendSequence(name, clean)
	} else {
		tree.AppendSlice(name, clean)
	}
	for _, member := range deactivated {
		// An ordered sequence refuses deactivation of a REPEATED value (value-keyed
		// deactivation would blank every copy); surface that as a parse error rather
		// than silently drop the prepend. A set tolerates a repeated inactive: prefix
		// on the same value -- the marker is idempotent and the value is unique there.
		if err := tree.DeactivateMultiValue(name, member); err != nil && node.Ordered {
			reason := p.deactivationReason(err)
			if LeafHoldsSecret(judge) {
				reason = MaskSecretInMessage(reason, member)
			}
			return p.errorf(tok, "invalid value for %s: %s", name, reason)
		}
	}
	return nil
}

// stripInactiveMemberPrefix splits leaf-list items into their clean values (any
// leading "inactive:" removed) and the subset that carried the prefix. It is the
// parse-boundary inverse of the serializer's inactive-member rendering: the
// prefix is an accepted input form but is never stored on a value.
func stripInactiveMemberPrefix(items []string) (clean, deactivated []string) {
	clean = make([]string, len(items))
	for i, item := range items {
		// Require a non-empty remainder: a bare "inactive:" token (e.g. a stray
		// space in `[ inactive: X ]`) is kept literal, not turned into an empty
		// member, so validation rejects it instead of a silent empty ref.
		if rest, ok := strings.CutPrefix(item, "inactive:"); ok && rest != "" {
			clean[i] = rest
			deactivated = append(deactivated, rest)
		} else {
			clean[i] = item
		}
	}
	return clean, deactivated
}

// validateInlineListChildValue judges the value a one-line list entry gives
// childName, each member of a leaf-list child on its own.
//
// The value was given by position, so the restrictions are positionalLeaf's.
func validateInlineListChildValue(list *ListNode, childName, value string) error {
	path := []string{childName}
	child := list.Get(childName)
	switch n := child.(type) {
	case *LeafNode:
		return ValidateLeafValue(positionalLeaf(list, n), path, value)
	case *MultiLeafNode:
		return ValidateLeafValue(positionalLeaf(list, n.memberLeaf()), path, value)
	case *BracketLeafListNode:
		return validateMembers(positionalLeaf(list, n.memberLeaf()), path, inlineValueItems(value))
	case *ValueOrArrayNode:
		return validateMembers(positionalLeaf(list, n.memberLeaf()), path, inlineValueItems(value))
	}
	return nil
}

// positionalLeaf answers the restrictions a value given by position is judged
// against: those of leaf, the child of list it landed on. When any leaf of list
// holds a secret, a value at the wrong position can be that secret, so the copy
// answered is marked as a secret leaf and its refusal masks the value. The copy
// serves the check alone: the value is decoded and stored as leaf says.
func positionalLeaf(list *ListNode, leaf *LeafNode) *LeafNode {
	if !holdsSecretLeaf(list) {
		return leaf
	}
	masked := *leaf
	masked.Sensitive = true
	return &masked
}

// validateMembers judges each member of a leaf-list against member, the
// restrictions of one member, and answers the first refusal.
func validateMembers(member *LeafNode, path, items []string) error {
	for _, item := range items {
		if err := ValidateLeafValue(member, path, item); err != nil {
			return err
		}
	}
	return nil
}

func inlineValueItems(value string) []string {
	trimmed := strings.TrimSpace(value)
	if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
		trimmed = strings.TrimSpace(trimmed[1 : len(trimmed)-1])
	}
	return SplitLeafListMembers(trimmed)
}
