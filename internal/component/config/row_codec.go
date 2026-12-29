// Design: docs/architecture/config/syntax.md -- compact rows with named children.
package config

import (
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

type rowCodec struct {
	parse  func(string, []string) (*Tree, error)
	format func(string, *Tree) ([]string, error)
}

// rowFieldFailure carries the nested path and file-syntax fix for a leaf,
// leaf-list, or nested list key refused inside checkRowFields so parseCodecRow
// can preserve *configyang.ValidationError / *opererr.Error chains verbatim.
type rowFieldFailure struct {
	segments []string
	fix      func(correction string) string
	cause    error
}

func (e *rowFieldFailure) Error() string {
	if len(e.segments) <= 1 {
		return e.cause.Error()
	}
	var b textbuf.Buffer
	return b.Join(e.segments[:len(e.segments)-1], " ").Str(": ").Err(e.cause).String()
}

func (e *rowFieldFailure) Unwrap() error {
	return e.cause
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

// HasRowCodec reports whether a row codec is registered under name.
func HasRowCodec(name string) bool {
	rowCodecs.RLock()
	defer rowCodecs.RUnlock()
	_, ok := rowCodecs.byName[name]
	return ok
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
		var problem, fix textbuf.Buffer
		problem.Str(name).Byte(' ').Str(key).Str(" needs the unregistered row codec ").Quoted(node.RowCodec)
		fix.Str(name).Byte(' ').Str(QuoteIfNeeded(key)).Str(" { ... }")
		return newLineError(line, opererr.New(
			problem.String(),
			"compact row syntax requires the registered codec; named-field block syntax does not",
			fix.String(),
		))
	}
	words, err := p.rowWords()
	if err != nil {
		return err
	}
	entry, err := codec.parse(key, words)
	if err != nil {
		return lineErrorf(line, "%s %s: %w", name, key, err)
	}
	if err := checkRowFields(node, entry, p, line); err != nil {
		if _, isLine := errors.AsType[*LineError](err); isLine {
			return err
		}
		if errors.Is(err, errTemplateSecretPlace) {
			return err
		}
		if failure, ok := errors.AsType[*rowFieldFailure](err); ok {
			if _, isOp := operatorRefusal(failure.cause); isOp {
				segments := make([]string, 0, len(failure.segments)+1)
				segments = append(segments, key)
				segments = append(segments, failure.segments...)
				fix := failure.fix
				if fix == nil {
					fix = fileFix(name+" "+QuoteIfNeeded(key)+" ", ";")
				}
				return p.valueRefusal(token{line: line}, failure.cause, fix, segments, "%s %s: %w", name, key, err)
			}
		}
		return lineErrorf(line, "%s %s: %w", name, key, err)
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
			return nil, newLineError(tok.line, opererr.New(
				`unclosed "[" before the end of the statement`,
				`Ze ends a statement at ";" and at the end of a line that ends with a value, so a bracketed list and its "]" must stay on one line`,
				`close the "]" on the same line as "["`,
			))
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
// schema, including augmentations, decoding $9$ secrets and normalizing
// accepted leaf and leaf-list values to match named-block parsing.
// Schema children are walked in definition order, followed by unknown keys
// in sorted order so diagnostics are deterministic. The schema bounds the
// descent. Each entry is freshly built by codec.parse and locked parent
// before child.
func checkRowFields(schema ChildProvider, entry *Tree, p *Parser, line int) error {
	if entry == nil {
		return errors.New("missing row entry")
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()

	for _, name := range schema.Children() {
		childNode := schema.Get(name)
		if err := checkRowSchemaChildLocked(entry, name, childNode, p, line); err != nil {
			return err
		}
	}
	return checkRowUnknownFieldsLocked(schema, entry)
}

func checkRowSchemaChildLocked(entry *Tree, name string, childNode Node, p *Parser, line int) error {
	if value, hasValue := entry.values[name]; hasValue {
		if _, mirrored := entry.mirrored[name]; !mirrored {
			if err := checkRowScalarLocked(entry, name, childNode, value, p, line); err != nil {
				return err
			}
		}
	}
	if members, hasMulti := entry.multiValues[name]; hasMulti {
		if err := checkRowMultiLocked(entry, name, childNode, members, p, line); err != nil {
			return err
		}
	}
	if child, hasContainer := entry.containers[name]; hasContainer {
		container, ok := childNode.(*ContainerNode)
		if !ok {
			return fmt.Errorf("unknown row container %q", name)
		}
		if err := checkRowFields(container, child, p, line); err != nil {
			return prefixRowFieldError(err, name)
		}
	}
	if entries, hasList := entry.lists[name]; hasList {
		list, ok := childNode.(*ListNode)
		if !ok {
			return fmt.Errorf("unknown row list %q", name)
		}
		for _, storage := range ListEntryKeys(entries, entry.listOrder[name]) {
			child := entries[storage]
			key := entry.listEntryKeyLocked(name, storage)
			if err := ValidateListKey(list, []string{name}, key); err != nil {
				return &rowFieldFailure{
					segments: []string{name, key},
					fix:      fileFix(name+" ", " { ... }"),
					cause:    err,
				}
			}
			if err := checkRowFields(list, child, p, line); err != nil {
				return prefixRowFieldError(err, name, key)
			}
		}
	}
	return nil
}

func checkRowScalarLocked(entry *Tree, name string, childNode Node, value string, p *Parser, line int) error {
	keepRefused := p != nil && p.keepRefusedValues
	templateMode := p != nil && p.placeholders != nil
	if templateMode {
		if err := p.refuseTemplateNodeAt(name, childNode, textPlace{line: line}); err != nil {
			return err
		}
	}
	switch n := childNode.(type) {
	case *LeafNode:
		if templateMode && LeafHoldsSecret(n) && value != "" {
			if p.placeholders.secrets != nil {
				// Compact row codecs re-parse words without original source offsets;
				// fail closed in masking mode so readTemplateText hides the template whole.
				return errTemplateSecretPlace
			}
			tok := token{value: value, line: line}
			if p.awaitsValue(value) {
				tok.written = placeholderAwaited
			}
			if err := p.refuseTemplateSecret(tok, name, n); err != nil {
				return err
			}
		}
		decoded, wasEncoded, err := DecodeSecretText(name, n, value)
		if err != nil {
			return &rowFieldFailure{segments: []string{name}, cause: err}
		}
		if wasEncoded {
			entry.storedSecrets[name] = value
		}
		value = decoded
		if n.Type == TypeEmpty {
			if value != configTrue {
				return &rowFieldFailure{
					segments: []string{name},
					cause:    fmt.Errorf("%s is a flag and takes no value, got %q", name, value),
				}
			}
			entry.values[name] = configTrue
			return nil
		}
		if p == nil || !p.awaitsValue(value) {
			refusal := ValidateLeafValue(n, []string{name}, value)
			if refusal != nil {
				if !keepRefused {
					return &rowFieldFailure{
						segments: []string{name},
						fix:      leafFix(n, name, value),
						cause:    refusal,
					}
				}
				entry.values[name] = value
				return nil
			}
		}
		entry.values[name] = NormalizeLeafNodeValue(n, value)
		return nil
	case *ContainerNode:
		if n.Presence {
			return nil
		}
		return fmt.Errorf("unknown row leaf %q", name)
	case *MultiLeafNode:
		if p == nil || !p.awaitsValue(value) {
			refusal := ValidateLeafValue(n.memberLeaf(), []string{name}, value)
			if refusal != nil {
				if !keepRefused {
					return &rowFieldFailure{
						segments: []string{name},
						fix:      fileFix(name+" ", ";"),
						cause:    refusal,
					}
				}
			}
		}
		return nil
	default:
		return fmt.Errorf("unknown row leaf %q", name)
	}
}

func checkRowMultiLocked(entry *Tree, name string, childNode Node, members []string, p *Parser, line int) error {
	keepRefused := p != nil && p.keepRefusedValues
	if p != nil && p.placeholders != nil {
		if err := p.refuseTemplateNodeAt(name, childNode, textPlace{line: line}); err != nil {
			return err
		}
	}
	hasAwaitedMember := p != nil && slices.ContainsFunc(members, p.awaitsValue)
	if multi, ok := childNode.(*MultiLeafNode); ok {
		if !hasAwaitedMember {
			joined := textbuf.Join(members, " ")
			refusal := ValidateLeafValue(multi.memberLeaf(), []string{name}, joined)
			if refusal != nil {
				if !keepRefused {
					return &rowFieldFailure{
						segments: []string{name},
						fix:      fileFix(name+" ", ";"),
						cause:    refusal,
					}
				}
			}
		}
		return nil
	}
	leaf, ok := leafListMemberLeaf(childNode)
	if !ok {
		return fmt.Errorf("unknown row leaf-list %q", name)
	}
	if !hasAwaitedMember {
		refusal := validateMembers(leaf, []string{name}, members)
		if refusal != nil {
			if !keepRefused {
				fix := fileFix(name+" ", ";")
				if _, isBracket := childNode.(*BracketLeafListNode); isBracket {
					fix = fileFix(name+" [ ", " ];")
				}
				return &rowFieldFailure{
					segments: []string{name},
					fix:      fix,
					cause:    refusal,
				}
			}
			return nil
		}
	}
	normalized := normalizeLeafListMembers(childNode, members)
	if !slices.Equal(normalized, members) {
		entry.multiValues[name] = normalized
		entry.syncMultiValueToValueLocked(name)
	}
	return nil
}

func checkRowUnknownFieldsLocked(schema ChildProvider, entry *Tree) error {
	if name, found := firstUnknownRowKey(schema, entry.values, entry.mirrored); found {
		return fmt.Errorf("unknown row leaf %q", name)
	}
	if name, found := firstUnknownRowKey(schema, entry.multiValues, nil); found {
		return fmt.Errorf("unknown row leaf-list %q", name)
	}
	if name, found := firstUnknownRowKey(schema, entry.containers, nil); found {
		return fmt.Errorf("unknown row container %q", name)
	}
	if name, found := firstUnknownRowKey(schema, entry.lists, nil); found {
		return fmt.Errorf("unknown row list %q", name)
	}
	return nil
}

func firstUnknownRowKey[V any](schema ChildProvider, fields map[string]V, skip map[string]leafListMirror) (string, bool) {
	var unknown []string
	for name := range fields {
		if _, skipped := skip[name]; skipped {
			continue
		}
		if schema.Get(name) == nil {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) == 0 {
		return "", false
	}
	slices.Sort(unknown)
	return unknown[0], true
}

func prefixRowFieldError(err error, prefix ...string) error {
	if failure, ok := errors.AsType[*rowFieldFailure](err); ok {
		failure.segments = append(slices.Clone(prefix), failure.segments...)
		return err
	}
	var b textbuf.Buffer
	return fmt.Errorf("%s: %w", b.Join(prefix, " ").String(), err)
}

// compactRow admits an entry only if the codec can express it in full and the
// rendered text tokenizes and parses back to the exact same subtree.
// A candidate being edited may lack a mandatory field, hold literal bracket
// characters, or have a sibling the codec does not yet know about. Preserve
// that entry as a named block.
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
	if err := checkRowWordsRoundTrip(words); err != nil {
		return nil, false
	}
	parsed, err := codec.parse(key, words)
	if err != nil {
		return nil, false
	}
	if err := checkRowFields(n, parsed, nil, 0); err != nil {
		return nil, false
	}
	if SubtreesEqual(entry, parsed, n) {
		return words, true
	}
	// Serialize runs encodedForPrint before calling compactRow, so entry may
	// hold $9$ text while checkRowFields decoded parsed back to plaintext and
	// recorded the same $9$ text in parsed.storedSecrets. Re-encode parsed
	// with those stored encodings and compare once more.
	if hasStoredSecret(parsed) {
		if err := encodeSecretLeaves(nil, parsed, n); err == nil && SubtreesEqual(entry, parsed, n) {
			return words, true
		}
	}
	return nil, false
}

func checkRowWordsRoundTrip(words []string) error {
	var rendered textbuf.Buffer
	writeCodecRowWords(&rendered, words)
	rendered.Byte(';')
	retok := Parser{tok: newTokenizer(rendered.String())}
	roundTripped, err := retok.rowWords()
	if err != nil {
		return err
	}
	if retok.tok.unterminated != nil {
		return retok.tok.unterminated
	}
	if tok := retok.tok.peek(); tok.kind != tokenEOF {
		return fmt.Errorf("trailing token %s after compact row", tok.kind)
	}
	if !slices.Equal(roundTripped, words) {
		return errors.New("compact row tokenization diverged from codec words")
	}
	return nil
}

// hasStoredSecret reports whether tree or any descendant holds a $9$ secret
// recorded during decoding. Recursion follows the finite tree with
// parent-before-child read locks.
func hasStoredSecret(tree *Tree) bool {
	if tree == nil {
		return false
	}
	tree.mu.RLock()
	defer tree.mu.RUnlock()
	if len(tree.storedSecrets) != 0 {
		return true
	}
	for _, child := range tree.containers {
		if hasStoredSecret(child) {
			return true
		}
	}
	for _, entries := range tree.lists {
		for _, child := range entries {
			if hasStoredSecret(child) {
				return true
			}
		}
	}
	return false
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

func writeCodecRowWords(b *textbuf.Buffer, words []string) {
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

func writeCodecRow(b *textbuf.Buffer, entry *Tree, key string, node *ListNode, prefix string, words []string, precomputed bool) {
	ok := precomputed
	if !ok {
		words, ok = node.compactRow(key, entry)
	}
	if !ok {
		// The candidate changed between selecting the form and writing it.
		// A named block is legal both on its own and inside a group.
		b.Str(" {\n")
		FormFile.serializeListEntry(b, entry, node, len(prefix)+1)
		b.Str(prefix)
		b.Byte('}')
		return
	}
	writeCodecRowWords(b, words)
}
