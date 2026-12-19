// Design: docs/architecture/config/syntax.md -- compact rows with named children.
package config

import (
	"fmt"
	"sync"

	"github.com/ze-software/ze/internal/core/textbuf"
)

type rowCodec struct {
	parse  func(string, []string) (*Tree, error)
	format func(string, *Tree) ([]string, error)
}

var rowCodecs = struct {
	sync.RWMutex
	byName map[string]rowCodec
}{byName: make(map[string]rowCodec)}

// RegisterRowCodec binds the compact spelling of a keyed list to its YANG
// children. The owner MUST register once at startup. The callbacks MUST be
// deterministic, safe for concurrent use and leave their inputs unchanged.
// The key is the written key, never the storage key of a repeat. Each string
// is one decoded word. Standalone "[" and "]" are reserved for delimiters.
// Parse returns a fresh entry. Format returns an error for a partial edit
// that needs a block with named fields.
func RegisterRowCodec(name string, parse func(string, []string) (*Tree, error), format func(string, *Tree) ([]string, error)) {
	if name == "" {
		panic("BUG: config: missing row codec name")
	}
	if parse == nil {
		panic("BUG: config: missing row parser for " + name)
	}
	if format == nil {
		panic("BUG: config: missing row printer for " + name)
	}
	rowCodecs.Lock()
	defer rowCodecs.Unlock()
	if _, exists := rowCodecs.byName[name]; exists {
		panic("BUG: config: duplicate row codec " + name)
	}
	rowCodecs.byName[name] = rowCodec{parse: parse, format: format}
}

func (n *ListNode) lookupRowCodec() (rowCodec, bool) {
	rowCodecs.RLock()
	defer rowCodecs.RUnlock()
	codec, ok := rowCodecs.byName[n.RowCodec]
	return codec, ok
}

func (p *Parser) parseCodecRow(tree *Tree, name string, node *ListNode, key string, line int) error {
	codec, ok := node.lookupRowCodec()
	if !ok {
		return lineErrorf(line, "%s %s needs the unregistered row codec %q, write the entry as a block with named fields", name, key, node.RowCodec)
	}
	words, err := p.rowWords()
	if err != nil {
		return err
	}
	entry, err := codec.parse(key, words)
	if err != nil {
		return lineErrorf(line, "%s %s: %v", name, key, err)
	}
	if err := checkRowFields(node, entry); err != nil {
		return lineErrorf(line, "%s %s: %v", name, key, err)
	}
	return p.addParsedListEntry(tree, name, node, key, entry, line)
}

// rowWords consumes one statement, keeping the token boundaries and nested
// brackets that joining the words into one scalar would lose.
func (p *Parser) rowWords() ([]string, error) {
	var words []string
	depth := 0
	for {
		tok := p.tok.next()
		switch tok.kind {
		case tokenWord:
		case tokenString:
			switch tok.value {
			case "[", "]":
				return nil, p.errorf(tok, "quoted bracket %q in a row, write delimiters without quotes", tok.value)
			}
		case tokenLBracket:
			depth++
		case tokenRBracket:
			if depth == 0 {
				return nil, p.errorf(tok, "unexpected ']' in a row, remove the unmatched bracket")
			}
			depth--
		case tokenSemicolon:
			if depth == 0 {
				return words, nil
			}
			// The tokenizer also ends lines inside a multi-line array.
			continue
		case tokenEOF, tokenLBrace, tokenRBrace, tokenLParen, tokenRParen:
			if depth > 0 {
				return nil, p.errorf(tok, "expected ']' before %s", tok.kind)
			}
			return nil, p.errorf(tok, "expected a row value or ';', got %s", tok.kind)
		}
		words = append(words, tok.value)
	}
}

// checkRowFields checks the provider's result against the actual linked
// schema, including augmentations. The schema bounds the descent. Each entry
// is private to the parser or read under its own lock, parent before child.
func checkRowFields(schema ChildProvider, entry *Tree) error {
	if entry == nil {
		return fmt.Errorf("missing row entry")
	}
	entry.mu.RLock()
	defer entry.mu.RUnlock()
	for name, value := range entry.values {
		if _, mirrored := entry.mirrored[name]; mirrored {
			continue
		}
		leaf, ok := schema.Get(name).(*LeafNode)
		if !ok {
			return fmt.Errorf("unknown row leaf %q", name)
		}
		if err := ValidateLeafValue(leaf, []string{name}, value); err != nil {
			return err
		}
	}
	for name, members := range entry.multiValues {
		leaf, ok := leafListMemberLeaf(schema.Get(name))
		if !ok {
			return fmt.Errorf("unknown row leaf-list %q", name)
		}
		if err := validateMembers(leaf, []string{name}, members); err != nil {
			return err
		}
	}
	for name, child := range entry.containers {
		container, ok := schema.Get(name).(*ContainerNode)
		if !ok {
			return fmt.Errorf("unknown row container %q", name)
		}
		if err := checkRowFields(container, child); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	for name, entries := range entry.lists {
		list, ok := schema.Get(name).(*ListNode)
		if !ok {
			return fmt.Errorf("unknown row list %q", name)
		}
		for storage, child := range entries {
			key := entry.listEntryKeyLocked(name, storage)
			if err := ValidateListKey(list, []string{name}, key); err != nil {
				return err
			}
			if err := checkRowFields(list, child); err != nil {
				return fmt.Errorf("%s %s: %w", name, key, err)
			}
		}
	}
	return nil
}

// compactRow admits an entry only if the codec can express it in full.
// A candidate being edited may lack a mandatory field, or have a sibling
// the codec does not yet know about. Preserve that entry as a named block.
func (n *ListNode) compactRow(key string, entry *Tree) ([]string, bool) {
	codec, ok := n.lookupRowCodec()
	if !ok {
		return nil, false
	}
	if !rowCanFold(entry) {
		return nil, false
	}
	words, err := codec.format(key, entry)
	if err != nil {
		return nil, false
	}
	parsed, err := codec.parse(key, words)
	if err != nil {
		return nil, false
	}
	if err := checkRowFields(n, parsed); err != nil {
		return nil, false
	}
	if !SubtreesEqual(entry, parsed, n) {
		return nil, false
	}
	return words, true
}

// A compact row has nowhere to write a disabled child or an inner comment.
// Recursion follows the finite tree with parent-before-child read locks.
func rowCanFold(entry *Tree) bool {
	if entry == nil {
		return false
	}
	entry.mu.RLock()
	defer entry.mu.RUnlock()
	if entry.inactive {
		return false
	}
	if entry.hasInnerCommentsLocked() {
		return false
	}
	if len(entry.inactiveValues) != 0 {
		return false
	}
	if len(entry.inactiveMembers) != 0 {
		return false
	}
	for _, child := range entry.containers {
		if !rowCanFold(child) {
			return false
		}
		if child.hasStatementComments() {
			return false
		}
	}
	for _, entries := range entry.lists {
		for _, child := range entries {
			if !rowCanFold(child) {
				return false
			}
			if child.hasStatementComments() {
				return false
			}
		}
	}
	return true
}

func writeCodecRow(b *textbuf.Buffer, entry *Tree, key string, node *ListNode) {
	words, ok := node.compactRow(key, entry)
	if !ok {
		// The candidate changed between selecting the form and writing it.
		// A named block is legal both on its own and inside a group.
		b.Str(" {\n")
		FormFile.serializeListEntry(b, entry, node, 1)
		b.Str("}")
		return
	}
	for _, word := range words {
		b.Byte(' ')
		switch word {
		case "[", "]":
			b.Str(word)
		default:
			b.Str(QuoteIfNeeded(word))
		}
	}
}
