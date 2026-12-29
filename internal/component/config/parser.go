// Design: docs/architecture/config/syntax.md — config parsing and loading
// Detail: parser_list.go — list and multi-leaf parsing
// Detail: parser_freeform.go — freeform, flex, and inline parsing
// Detail: tokenizer.go — lexical tokenizer for config input
// Related: tree.go — Tree data structure
// Related: setparser.go — set-style config parsing
// Related: reader.go — config file loading and handler routing

package config

import (
	"errors"
	"fmt"
	"slices"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// KeyDefault is the key used for anonymous list entries (e.g., "api { ... }").
const KeyDefault = "default"

// Parser parses ExaBGP-style configuration.
type Parser struct {
	schema   *Schema
	tok      *tokenizer
	warnings []string
	// stmtTree is the container or list entry the statement just parsed
	// landed in, recorded by the parse that stored it so commentScope.end
	// attaches the statement's comments there. A leaf statement leaves it nil.
	stmtTree *Tree
	// path holds the keywords from the top level down to the node being
	// parsed, list keys left out, so an unknown keyword's refusal can ask
	// KeywordHint whether a compiled-out plugin owns it there. parseNode
	// pushes and pops it; ParseAt seeds it with the context.
	path []string
	// fullPath holds the full operator path including list entry keys (e.g.
	// ["network", "instance", "red", "bgp"]), so defaultOnlyInstanceKeyRefusal
	// can name the exact instance and fix path.
	fullPath []string
	// inactiveDepth is the len(path) of the statement an `inactive:` prefix
	// marks while that statement parses, and 0 outside one. The marker lands
	// on the entry only after its body parsed (applyInactive), so the
	// duplicate-key check of a list entry reads this to know the entry it
	// stores is deactivated: an active `hop x` then `inactive: hop x` is two
	// entries, as the reverse order is. A statement's len(path) is at least 1,
	// so 0 never matches one.
	inactiveDepth int
	// collecting is enabled only by ParseDiagnostics. Refused scalar
	// statements are collected at their terminator; no invalid tree escapes.
	collecting bool
	refusals   []error
	// skipUnknownRoots enables skips at the top level and at projected
	// ancestors. Only the first pass uses it.
	skipUnknownRoots bool
	// recording is enabled only by RecordStatements. statements then holds,
	// for each block a comment scope parsed, where its statements sit in the
	// text (parser_record.go). It is nil until a recording parse stores one.
	recording  bool
	statements map[*Tree][]StatementPosition
	// keepRefusedValues is enabled only by KeepRefusedValues: a value its
	// check refuses is stored as written (parser_record.go, refusesValue).
	keepRefusedValues bool
	// placeholders is the template option, handed to the tokenizer. Only
	// parseTemplate sets it (template_text.go); it is nil for every parse of a
	// configuration, and each brace of `{{` is then a delimiter.
	placeholders *placeholderOption
}

// NewParser creates a new parser with the given schema.
func NewParser(schema *Schema) *Parser {
	return &Parser{schema: schema}
}

// SkipUnknownRoots makes Parse skip statements outside the projected schema
// at the top level and at ancestors of a selected first-pass subtree.
//
// Each selected subtree and each ParseAt fragment still refuses unknown fields.
// The tree a skipping parse answers holds a part of the file, and the comments
// of the skipped statements are dropped: it MUST NOT be serialized, saved,
// diffed or handed to a validator as the operator's config.
func (p *Parser) SkipUnknownRoots() {
	p.skipUnknownRoots = true
}

// Parse parses the input string into a config tree.
func (p *Parser) Parse(input string) (*Tree, error) {
	p.tok = newTokenizer(input)
	p.tok.placeholders = p.placeholders
	p.warnings = nil
	p.stmtTree = nil
	p.statements = nil
	p.path = nil
	p.fullPath = nil
	tree, err := p.refuseUnterminated(p.parseRoot())
	return tree, namedRefusal(err)
}

// refuseUnterminated answers the tokenizer's unterminated-quote refusal in
// place of the parse result. It wins over a parse error too: the string ran to
// the end of the input, so any later refusal (a bad value, an EOF in a block)
// describes text the quote swallowed, not what the operator wrote.
func (p *Parser) refuseUnterminated(tree *Tree, err error) (*Tree, error) {
	if p.tok.unterminated != nil {
		return nil, p.tok.unterminated
	}
	// The same holds for a placeholder a template cannot hold: a later
	// refusal describes the text the placeholder left in its token.
	if p.tok.placeholderRefusal != nil {
		return nil, p.tok.placeholderRefusal
	}
	return tree, err
}

// Warnings returns any warnings generated during parsing.
func (p *Parser) Warnings() []string {
	return p.warnings
}

func (p *Parser) warn(line int, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	var b textbuf.Buffer
	p.warnings = append(p.warnings, b.Reset().Str("line ").Int(int64(line)).Str(": ").Str(msg).String())
}

// ParseAt parses input as the body of the node contextPath names, so a
// fragment loaded at an editor context ("load terminal relative" at bgp peer
// peer1) is checked against that node's children. The answer is rooted AT the
// context. An empty contextPath is Parse.
func (p *Parser) ParseAt(input string, contextPath []string) (*Tree, error) {
	if len(contextPath) == 0 {
		return p.Parse(input)
	}
	if p.schema.LookupTokenPath(contextPath) == nil {
		var b textbuf.Buffer
		return nil, errors.New(b.Str("unknown context path: ").Join(contextPath, " ").String())
	}
	skip := p.skipUnknownRoots
	p.skipUnknownRoots = false
	defer func() { p.skipUnknownRoots = skip }()
	p.tok = newTokenizer(input)
	p.warnings = nil
	p.stmtTree = nil
	p.statements = nil
	context := slices.Clip(slices.Clone(contextPath))
	schemaPath, _ := p.schema.schemaKeywords(context)
	p.path = slices.Clone(schemaPath)
	p.fullPath = slices.Clone(context)
	block, _ := p.schema.LookupTokenPath(context).(ChildProvider) // nil: a leaf holds no keys
	// A fragment never skips, even when its schema comes from the first pass.
	tree, err := p.refuseUnterminated(p.parseBody("unknown keyword", func(name string) string {
		return KeywordHint(schemaPath, name, block)
	}, func(name string) Node {
		return p.schema.LookupTokenPath(append(context, name))
	}, false))
	if err != nil {
		return nil, namedRefusal(prependSyntaxPath(err, contextPath...))
	}
	return tree, nil
}

// parseRoot parses the top level of the config. An unknown top-level keyword
// that a compiled-out plugin owns is refused naming the build tag that carries
// it (KeywordHint), unless the parser skips unknown roots (SkipUnknownRoots).
func (p *Parser) parseRoot() (*Tree, error) {
	topLevelHint := func(name string) string { return KeywordHint(nil, name, p.schema) }
	return p.parseBody("unknown top-level keyword", topLevelHint, p.schema.Get, p.skipUnknownRoots)
}

// parseBody parses statements until EOF, resolving each keyword through
// lookup: the schema root for a whole file, a context node for ParseAt. hint
// answers what a refusal of an unknown keyword adds after its name
// (KeywordHint).
// With skipUnknown, a statement whose keyword lookup does not answer is
// consumed whole and left out of the tree (skipStatement) instead of refused.
func (p *Parser) parseBody(unknown string, hint func(name string) string, lookup func(name string) Node, skipUnknown bool) (*Tree, error) {
	tree := NewTree()
	comments := p.newCommentScope(tree)

	for {
		tok := comments.begin()
		if tok.kind == tokenEOF {
			break
		}

		// A '}' here closes no block: the file holds one '}' more than it
		// opens '{'. Named as the operator wrote it, not by its token kind,
		// in the words ExaBGP 6.0 uses for the same refusal.
		if tok.kind == tokenRBrace {
			return nil, newPlacedError(tok.place(), opererr.New(
				"this '}' closes no section",
				"every '}' ends a block that a '{' before it opened, and no block is open at this point",
				"delete this '}'"))
		}
		if tok.kind != tokenWord {
			return nil, p.nameErrorf(tok, "expected keyword, got %s", tok.kind)
		}

		name := tok.value
		p.tok.next() // consume name

		// Handle "inactive: <name> ..." sugar at the top level. Mirrors
		// the same sugar inside container blocks (parseContainer) and list
		// entries (parseListFieldBlock); without it, top-level leaves and
		// containers cannot be deactivated through the file syntax.
		markInactive := false
		if name == InactiveLeafName+":" {
			markInactive = true
			tok = p.tok.peek()
			if tok.kind != tokenWord {
				return nil, p.nameErrorf(tok, "expected name after inactive:, got %s", tok.kind)
			}
			name = tok.value
			p.tok.next()
		}

		node := lookup(name)
		if node == nil {
			if skipUnknown {
				if err := p.skipStatement(name, tok.line); err != nil {
					return nil, err
				}
				comments.drop()
				continue
			}
			if err := p.refuseTemplateUnknown(tok.line, ""); err != nil {
				return nil, err
			}
			if err := defaultOnlyInstanceKeyRefusal(p.schema, tok.line, "", p.fullPath, name); err != nil {
				return nil, err
			}
			return nil, unknownNodeLinef(tok.line, "%s: %s%s", unknown, name, hint(name))
		}

		if markInactive {
			member, err := p.parseNodeInactive(tree, name, node, tok.line)
			if err != nil {
				return nil, err
			}
			comments.end(tree, name, member)
			continue
		}

		if err := p.parseNode(tree, name, node); err != nil {
			return nil, err
		}
		comments.end(tree, name, "")
	}

	return tree, nil
}

// skipStatement consumes the rest of the statement that opened with the
// keyword name on line, which the schema does not hold, and stores nothing.
// The statement ends as the grammar ends any statement: at its terminator when
// it opened no block, at the '}' that closes its first '{' when it did. Braces
// are counted on tokens, and the tokenizer answers a quoted string as one
// token, so a brace inside quotes neither opens nor closes a block.
//
// A '}' that closes nothing is left for parseBody, which refuses it. A block
// still open at the end of the file is refused naming the line of its '{', and
// so is a statement the end of the file cuts before its terminator: a skipped
// statement is not parsed, and it is still a whole statement.
//
// The loop ends: each turn consumes one token or returns, and the tokenizer
// answers EOF once the input is read.
func (p *Parser) skipStatement(name string, line int) error {
	depth := 0
	openLine := 0
	for {
		tok := p.tok.peek()
		if tok.kind == tokenEOF {
			return unfinishedSkip(name, line, depth, openLine)
		}
		if tok.kind == tokenRBrace {
			if depth == 0 {
				return nil
			}
			p.tok.next()
			depth--
			if depth == 0 {
				return nil
			}
			continue
		}
		p.tok.next()
		if tok.kind == tokenLBrace {
			if depth == 0 {
				openLine = tok.line
			}
			depth++
			continue
		}
		if tok.kind == tokenSemicolon {
			if depth == 0 {
				return nil
			}
		}
	}
}

// unfinishedSkip is the refusal of a skipped statement the end of the file
// cut: inside a block when depth counts one still open, whose '{' sits on
// openLine, else before the terminator of the statement that began on line.
func unfinishedSkip(name string, line, depth, openLine int) error {
	if depth > 0 {
		return newLineError(openLine, opererr.New(
			"the block of "+name+" opened on this line never closes",
			"every '{' needs a '}' after it, and the file ends with this block still open",
			"add the '}' that closes "+name))
	}
	return newLineError(line, opererr.New(
		"the statement "+name+" on this line never ends",
		"a statement ends with ';', a newline after its value, or the '}' of its block, and the file ends before any of them",
		"finish the "+name+" statement, or delete it"))
}

// parseNodeInactive parses one statement that carried the "inactive:"
// prefix. Leaf-lists support member-level deactivation --
// `inactive: <leaf-list> <member>` is the hierarchical spelling of the set
// format's `nop <leaf-list> <member>`: it deactivates <member>, adding it
// deactivated when the list does not hold it yet (the form the serializer
// writes for deactivated members); a bracket leaf-list takes this form
// whenever no '[' follows its name. Every other shape parses normally and
// the whole node is marked inactive.
// Shared by parseRoot, parseContainer, and parseListFieldBlock.
//
// member answers the leaf-list member a member-level statement named, so the
// statement's comments belong to that line; it is empty for a whole-node one.
func (p *Parser) parseNodeInactive(tree *Tree, name string, node Node, line int) (member string, err error) {
	defer func() { err = p.collectValueRefusal(err, node) }()
	if err := p.refuseTemplateNode(name, node, line); err != nil {
		return "", err
	}
	// These two arms read the leaf outside parseNode, so they name it on the
	// way back to the root themselves.
	if vn, ok := node.(*ValueOrArrayNode); ok {
		member, err := p.parseInactiveValueOrArray(tree, name, vn, line)
		return member, prependSyntaxPath(err, name)
	}
	if bn, ok := node.(*BracketLeafListNode); ok {
		if tok := p.tok.peek(); tok.kind != tokenLBracket {
			member, err := p.parseInactiveBracketMember(tree, name, bn)
			return member, prependSyntaxPath(err, name)
		}
	}
	// parseNode pushes name, so the statement parses at len(p.path)+1. A
	// nested `inactive:` statement sets its own depth and restores this one.
	outer := p.inactiveDepth
	p.inactiveDepth = len(p.path) + 1
	err = p.parseNode(tree, name, node)
	p.inactiveDepth = outer
	if err != nil {
		return "", err
	}
	applyInactive(tree, name, node, p, line)
	return "", nil
}

// parsingInactiveStatement reports whether the statement being parsed carries
// an `inactive:` prefix whose marker applyInactive has not set yet.
func (p *Parser) parsingInactiveStatement() bool {
	return p.inactiveDepth == len(p.path)
}

// parseInactiveValueOrArray handles `inactive: <leaf-list> ...` statements.
// A single bare value is one member, as `nop <leaf-list> <member>` is in set
// format (owner decision 2026-10-11): an active member is deactivated, a
// deactivated one stays so, and a value the list does not hold is added
// deactivated. The bracket form and multiple values keep the whole-leaf
// semantics: the items replace the leaf content and the leaf itself is
// marked inactive.
func (p *Parser) parseInactiveValueOrArray(tree *Tree, name string, node *ValueOrArrayNode, line int) (member string, err error) {
	// The name is not on p.path here, so the statement sits at len(p.path). Its
	// depth says that it carries the prefix (parsingInactiveStatement).
	outer := p.inactiveDepth
	p.inactiveDepth = len(p.path)
	items, bracket, tok, err := p.collectValueOrArrayItems(name)
	p.inactiveDepth = outer
	if err != nil {
		return "", err
	}
	if !bracket && len(items) == 1 {
		member = NormalizeLeafListMember(node, items[0])
		present, inactive := tree.MultiValueMemberState(name, member)
		if inactive {
			return member, nil
		}
		if !present {
			if err := p.storeValueOrArray(tree, name, node, items, tok); err != nil {
				return "", err
			}
		}
		if err := tree.DeactivateMultiValue(name, member); err != nil {
			return "", p.errorf(tok, "deactivate member %s %s: %s", name, p.shownValue(member), p.deactivationReason(err))
		}
		return member, nil
	}
	if err := p.storeValueOrArray(tree, name, node, items, tok); err != nil {
		return "", err
	}
	applyInactive(tree, name, node, p, line)
	return "", nil
}

// parseInactiveBracketMember handles `inactive: <leaf-list> <member>;` for a
// bracket leaf-list, the statement the serializer writes after the list for
// each deactivated member. Like `nop <leaf-list> <member>` in set format, it
// adds a member the list does not hold, deactivated (owner decision
// 2026-10-11). `inactive: <leaf-list> [ ... ];` is the whole leaf and does not
// come here.
func (p *Parser) parseInactiveBracketMember(tree *Tree, name string, node *BracketLeafListNode) (string, error) {
	tok := p.tok.peek()
	if tok.kind != tokenWord && tok.kind != tokenString {
		return "", p.errorf(tok, "expected '[' or a member after inactive: %s, got %s", name, tok.kind)
	}
	raw, err := memberText(tok)
	if err != nil {
		return "", err
	}
	p.tok.next()
	if end := p.tok.peek(); end.kind != tokenSemicolon {
		return "", p.errorf(end, "expected ';' after inactive: %s %s, got %s", name, p.shownValue(raw), end.kind)
	}
	p.tok.next()
	member := NormalizeLeafListMember(node, raw)
	present, inactive := tree.MultiValueMemberState(name, member)
	if inactive {
		return member, nil
	}
	if !present {
		refusal := p.checkLeaf(node.memberLeaf(), []string{name}, raw)
		if p.refusesValue(refusal) {
			end := token{kind: tokenSemicolon, line: tok.line, col: tok.col}
			return "", p.valueRefusal(end, refusal, fileFix("inactive: "+name+" ", ";"), nil, "invalid value for %s: %v", name, refusal)
		}
		if refusal != nil {
			member = raw
		}
		if node.rejectsEmpty {
			tree.KeepEmptyList(name)
		}
		tree.AddMultiValueMember(name, member)
	}
	if err := tree.DeactivateMultiValue(name, member); err != nil {
		return "", p.errorf(tok, "deactivate member %s %s: %s", name, p.shownValue(member), p.deactivationReason(err))
	}
	return member, nil
}

// applyInactive records the inactive flag on the just-parsed node. Shared
// by parseRoot, parseContainer, and parseListFieldBlock so that container,
// list-entry, and leaf cases follow one rule. FlexNode and InlineListNode
// are dual-natured; the helper checks where the parser actually deposited
// the data (values, multiValues, containers, lists) and marks accordingly.
func applyInactive(tree *Tree, name string, node Node, p *Parser, line int) {
	switch node := node.(type) {
	case *LeafNode, *MultiLeafNode, *BracketLeafListNode, *ValueOrArrayNode:
		tree.SetLeafInactive(name, true)
		return
	case *ContainerNode:
		// A presence name can hold both a value and a block. Mark the
		// statement just parsed, rather than whichever form existed first.
		if node.Presence {
			if block := tree.GetContainer(name); block != nil {
				if p.stmtTree == block {
					block.SetInactive(true)
					return
				}
			}
			if _, present := tree.Get(name); present {
				tree.SetLeafInactive(name, true)
				return
			}
		}
	case *FlexNode:
		// Flex can hold a container, named list entries, and scalar/multi
		// values under the same name. Mark the exact form this statement
		// materialized (recorded in p.stmtTree for block/list forms) before
		// falling back to scalar/multi values.
		if sub := tree.GetContainer(name); sub != nil {
			if p.stmtTree == sub {
				sub.SetInactive(true)
				return
			}
		}
		if ordered := tree.GetListOrdered(name); len(ordered) > 0 {
			last := ordered[len(ordered)-1].Value
			if last != nil && p.stmtTree == last {
				last.SetInactive(true)
				return
			}
		}
		if _, ok := tree.Get(name); ok {
			tree.SetLeafInactive(name, true)
			return
		}
		if mv := tree.GetMultiValues(name); len(mv) > 0 {
			tree.SetLeafInactive(name, true)
			return
		}
		if sub := tree.GetContainer(name); sub != nil {
			sub.SetInactive(true)
			return
		}
	}
	if sub := tree.GetContainer(name); sub != nil {
		sub.SetInactive(true)
		return
	}
	if entries := tree.GetList(name); entries != nil {
		order := tree.listOrder[name]
		if len(order) > 0 {
			lastKey := order[len(order)-1]
			if entry, ok := entries[lastKey]; ok {
				entry.SetInactive(true)
				return
			}
		}
	}
	p.warn(line, "inactive: prefix ignored on %s (no node materialized)", name)
}

// parseNode dispatches parsing based on schema node type.
// Every known node type is handled explicitly; unknown types return an error.
func (p *Parser) parseNode(tree *Tree, name string, node Node) error {
	if err := p.refuseTemplateNode(name, node, p.tok.line); err != nil {
		return err
	}
	start := len(p.refusals)
	placeholders := p.tok.placeholdersUsed
	p.path = append(p.path, name)
	p.fullPath = append(p.fullPath, name)
	err := p.parseNodeValue(tree, name, node)
	err = p.refuseRawPlaceholders(node, name, placeholders, err)
	p.fullPath = p.fullPath[:len(p.fullPath)-1]
	p.path = p.path[:len(p.path)-1]
	p.prefixRefusals(start, name)
	return p.collectValueRefusal(prependSyntaxPath(err, name), node)
}

func (p *Parser) parseNodeValue(tree *Tree, name string, node Node) error {
	if n, ok := node.(*LeafNode); ok {
		return p.parseLeaf(tree, name, n)
	}
	if n, ok := node.(*MultiLeafNode); ok {
		return p.parseMultiLeaf(tree, name, n)
	}
	if n, ok := node.(*BracketLeafListNode); ok {
		return p.parseBracketLeafList(tree, name, n)
	}
	if n, ok := node.(*ValueOrArrayNode); ok {
		return p.parseValueOrArray(tree, name, n)
	}
	if n, ok := node.(*ContainerNode); ok {
		return p.parseContainer(tree, name, n)
	}
	if n, ok := node.(*ListNode); ok {
		return p.parseList(tree, name, n)
	}
	if _, ok := node.(*FreeformNode); ok {
		return p.parseFreeform(tree, name)
	}
	if n, ok := node.(*FlexNode); ok {
		return p.parseFlex(tree, name, n)
	}
	if n, ok := node.(*InlineListNode); ok {
		return p.parseInlineList(tree, name, n)
	}
	return fmt.Errorf("unknown node type for %s", name)
}

// parseLeaf parses a leaf value: `name value;`.
// Sensitive leaves accept $9$-encoded values and decode them to plaintext.
func (p *Parser) parseLeaf(tree *Tree, name string, node *LeafNode) error {
	// "type empty" leaves are presence flags. The canonical form is a bare
	// "no-default-route;"; "no-default-route true;" is also accepted so
	// serialized value-form output round-trips and the pre-TypeEmpty value
	// form stays valid. Presence always records true.
	//
	// RFC 7950 Section 9.11.2 gives an empty leaf no lexical value at all, so
	// any other word is refused rather than ignored: "disable false;" used to
	// store presence and disable the interface it meant to keep enabled.
	if node.Type == TypeEmpty {
		tok := p.tok.peek()
		if tok.kind == tokenWord || tok.kind == tokenString {
			if tok.value != configTrue {
				return p.errorf(tok, "%s is a flag and takes no value, got %q: the line would set the flag whatever the word says\n  write %q to set it, or delete the line to clear it",
					name, p.shownValue(tok.value), name+";")
			}
			p.tok.next() // the round-trip presence value
			tok = p.tok.peek()
		}
		if tok.kind != tokenSemicolon {
			return p.errorf(tok, "expected ';' after %s, got %s", name, tok.kind)
		}
		p.tok.next()
		tree.Set(name, configTrue)
		return nil
	}

	tok := p.tok.peek()

	var value string
	if tok.kind != tokenWord && tok.kind != tokenString {
		if len(node.Enums) > 0 {
			missing := configyang.MissingEnumValue([]string{name}, name, enumValues(node.Enums, node.EnumHelp))
			return p.valueRefusal(token{line: tok.line, col: tok.col}, missing, fileFix(name+" ", ";"), nil, "")
		}
		return p.errorf(tok, "expected value for %s, got %s", name, tok.kind)
	}

	value = tok.value
	p.tok.next()
	if err := p.refuseTemplateSecret(tok, name, node); err != nil {
		return err
	}

	// Decode a $9$-encoded value on a sensitive leaf, keeping the text read
	// beside it (decodeSecretLeaf, shared with the set parsers).
	decoded, err := decodeSecretLeaf(tree, name, node, value)
	if err != nil {
		return p.errorf(tok, "%v", err)
	}
	value = decoded

	// Validate value type and YANG restrictions (works on decoded plaintext too).
	refusal := p.checkLeaf(node, []string{name}, value)
	if p.refusesValue(refusal) {
		return p.valueRefusal(tok, refusal, leafFix(node, name, value), nil, "invalid value for %s: %v", name, refusal)
	}

	// Rewrite the accepted value into the one spelling the tree stores
	// (enable to true, an asdot AS number to its decimal value, a bare host
	// address on a prefix leaf to /32 or /128). A refused value a parser
	// keeps (KeepRefusedValues) is stored as written.
	if refusal == nil {
		value = NormalizeLeafNodeValue(node, value)
	}

	// Expect semicolon
	tok = p.tok.peek()
	if tok.kind != tokenSemicolon {
		return p.errorf(tok, "expected ';' after %s value, got %s", name, tok.kind)
	}
	p.tok.next()

	tree.Set(name, value)
	return nil
}

// parseContainer parses a container block: `name { ... }`.
// YANG presence containers also accept: flag `name;`, value `name word;`,
// and parenthesized `name ( ... );` forms.
func (p *Parser) parseContainer(tree *Tree, name string, node *ContainerNode) error {
	tok := p.tok.peek()
	if tok.kind == tokenLBracket {
		return &syntaxRefusal{cause: p.errorf(tok, "%s is a container, not a leaf-list; use its named fields\n  write: %s", name, containerValueFix(node, name))}
	}

	// YANG presence containers accept flag (;), value (word;), paren (...), and block ({})
	if node.Presence && tok.kind == tokenSemicolon {
		// Flag mode: "route-refresh;" → true
		p.tok.next()
		tree.Set(name, configTrue)
		return nil
	}
	if node.Presence && (tok.kind == tokenWord || tok.kind == tokenString) {
		// Value mode: "route-refresh true;" → store value
		value := tok.value
		p.tok.next()
		tok = p.tok.peek()
		if tok.kind != tokenSemicolon {
			return p.errorf(tok, "expected ';' after %s value, got %s", name, tok.kind)
		}
		p.tok.next()
		tree.Set(name, value)
		return nil
	}
	if node.Presence && tok.kind == tokenLParen {
		// Parenthesized mode: "bgp-prefix-sid-srv6 ( l3-service 2001:1:: );"
		return p.parsePresenceParenthesized(tree, name)
	}

	if tok.kind != tokenLBrace {
		if node.Presence {
			return p.errorf(tok, "expected ';', value, or '{' after %s, got %s", name, tok.kind)
		}
		// Automatic brace insertion (ABI): if the next token is a known child name,
		// parse it inline without braces -- same principle as the tokenizer's ASI.
		if tok.kind == tokenWord {
			if childNode := node.Get(tok.value); childNode != nil {
				childName := tok.value
				p.tok.next() // consume child name
				child := NewTree()
				if err := p.parseNode(child, childName, childNode); err != nil {
					return err
				}
				if err := tree.MergeContainer(name, child, node); err != nil {
					if p.placeholders != nil {
						return p.mergeRefusal(tok.line, name, err)
					}
					return p.errorf(tok, "%v", err)
				}
				p.stmtTree = tree.GetContainer(name)
				return nil
			}
			if p.skipUnknownRoots && node.firstPassBranch {
				return p.skipStatement(tok.value, tok.line)
			}
		}
		// A value on a non-presence container is the shape a leaf left behind when
		// it became a container (add-path `limit 10;`), so the refusal names the
		// fields the container takes instead.
		if tok.kind == tokenWord {
			return p.containerGivenValue(tok, name, node)
		}
		if tok.kind == tokenString {
			return p.containerGivenValue(tok, name, node)
		}
		return p.errorf(tok, "expected '{' after %s, got %s", name, tok.kind)
	}
	p.tok.next()

	child := NewTree()
	comments := p.newCommentScope(child)

	for {
		tok = comments.begin()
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

		// Handle "inactive: <field> { ... }" sugar.
		// The tokenizer reads "inactive:" as a single word.
		markInactive := false
		if fieldName == InactiveLeafName+":" {
			markInactive = true
			// The real field name is the next token.
			tok = p.tok.peek()
			if tok.kind != tokenWord {
				return p.nameErrorf(tok, "expected field name after inactive:, got %s", tok.kind)
			}
			fieldName = tok.value
			p.tok.next()
		}

		fieldNode := node.Get(fieldName)
		if fieldNode == nil {
			if p.skipUnknownRoots && node.firstPassBranch {
				if err := p.skipStatement(fieldName, tok.line); err != nil {
					return err
				}
				comments.drop()
				continue
			}
			// Check if container allows unknown fields (ze:allow-unknown-fields)
			if node.AllowUnknown {
				// Parse unknown field as string leaf: "key value;"
				if err := p.parseUnknownField(child, fieldName); err != nil {
					return err
				}
				comments.end(child, fieldName, "")
				continue
			}
			if err := nodeOfAnotherOS(node, name, fieldName, tok.line); err != nil {
				return err
			}
			if err := p.refuseTemplateUnknown(tok.line, name); err != nil {
				return err
			}
			if err := defaultOnlyInstanceKeyRefusal(p.schema, tok.line, name, p.fullPath, fieldName); err != nil {
				return err
			}
			hint, moved := node.relocatedHint(fieldName)
			if !moved {
				hint = node.retiredHint(fieldName)
			}
			if hint == "" {
				hint = node.misplacedHint(fieldName)
			}
			if hint == "" {
				hint = KeywordHint(p.path, fieldName, node)
			}
			return unknownNodeLinef(tok.line, "unknown field in %s: %s%s", name, fieldName, hint)
		}

		if markInactive {
			member, err := p.parseNodeInactive(child, fieldName, fieldNode, tok.line)
			if err != nil {
				return err
			}
			comments.end(child, fieldName, member)
			continue
		}

		if err := p.parseNode(child, fieldName, fieldNode); err != nil {
			return err
		}
		comments.end(child, fieldName, "")
	}

	if err := tree.MergeContainer(name, child, node); err != nil {
		return p.mergeRefusal(tok.line, name, err)
	}
	p.stmtTree = tree.GetContainer(name)
	return nil
}

// leafValueFix answers the line that replaces an enumeration leaf written
// without a usable value, or "" when the leaf is not an enumeration. Three
// capabilities (route-refresh, extended-message, link-local-nexthop) were
// presence containers until 2026-10-11 and accepted true and false: their old
// bare, block and true spellings meant enable, and false meant disable, so the
// fix names that word when the enumeration offers it. Any other value gets the
// leaf with its words as a choice, because Ze cannot know which one was meant.
func leafValueFix(node *LeafNode, name, given string) string {
	if len(node.Enums) == 0 {
		return ""
	}
	var b textbuf.Buffer
	b.Str(name).Byte(' ')
	if word := legacyEnumWord(node, given); word == "" {
		b.Byte('<').Str(textbuf.Join(node.Enums, "|")).Byte('>')
	} else {
		b.Str(word)
	}
	b.Byte(';')
	return b.String()
}

// legacyEnumWord answers the value an old spelling of a capability meant:
// enable for a bare, block or true spelling, disable for false, when the
// enumeration offers it; "" for any other value.
func legacyEnumWord(node *LeafNode, given string) string {
	switch {
	case (given == "" || given == configTrue) && slices.Contains(node.Enums, "enable"):
		return "enable"
	case given == configFalse && slices.Contains(node.Enums, "disable"):
		return "disable"
	}
	return ""
}

// fileFix answers the fix line of a file statement: before, the correction,
// then after ("route-refresh ", "require", ";").
func fileFix(before, after string) func(correction string) string {
	return func(correction string) string { return before + correction + after }
}

// leafFix answers the fix line of a refused enumeration leaf in a file: the
// value an old capability spelling meant (legacyEnumWord), else the
// refusal's own correction, the close value or the accepted values.
func leafFix(node *LeafNode, name, given string) func(correction string) string {
	if word := legacyEnumWord(node, given); word != "" {
		return func(string) string { return name + " " + word + ";" }
	}
	return fileFix(name+" ", ";")
}

// parseUnknownField parses an unknown field as a string value.
// Used for containers with ze:allow-unknown-fields extension.
// Syntax: "key value;" where value is the next word/string token.
func (p *Parser) parseUnknownField(tree *Tree, name string) error {
	tok := p.tok.peek()

	// Expect a value (word or string)
	if tok.kind != tokenWord && tok.kind != tokenString {
		return p.errorf(tok, "expected value for %s, got %s", p.shownValue(name), tok.kind)
	}
	value := tok.value
	p.tok.next()

	// Expect semicolon
	tok = p.tok.peek()
	if tok.kind != tokenSemicolon {
		return p.errorf(tok, "expected ';' after %s value, got %s", p.shownValue(name), tok.kind)
	}
	p.tok.next()

	tree.Set(name, value)
	return nil
}

// parsePresenceParenthesized handles parenthesized content for presence containers.
// Syntax: "name ( content ... );" — collects content and stores as value string.
func (p *Parser) parsePresenceParenthesized(tree *Tree, name string) error {
	parenVals, err := p.collectParenthesized()
	if err != nil {
		return err
	}
	// Optional semicolon after parenthesized content
	tok := p.tok.peek()
	if tok.kind == tokenSemicolon {
		p.tok.next()
	}

	tree.Set(name, textbuf.Join(parenVals, " "))
	return nil
}

// errorf creates the refusal of the token tok (LineError).
func (p *Parser) errorf(tok token, format string, args ...any) error {
	return newPlacedError(tok.place(), fmt.Errorf(format, args...))
}
