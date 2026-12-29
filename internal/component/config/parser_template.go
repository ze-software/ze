// Design: docs/architecture/config/tokenizer.md -- template placeholders
// Overview: parser.go -- config parser core
// Related: tokenizer_placeholder.go -- how a placeholder is read and what it stands for
// Related: template_text.go -- the check and the render of a whole template

package config

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config/secret"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/passhash"
)

// Every method here answers as if it were absent while the parser holds no
// template option (Parser.placeholders is nil), which is every parse of a
// configuration: the accepted text and each refusal are then those of the
// parser alone.

// nameErrorf is errorf for a token read where a statement name must stand. A
// token that carries a placeholder gets the refusal that says so.
func (p *Parser) nameErrorf(tok token, format string, args ...any) error {
	if tok.written != "" {
		return placeholderNameRefusal(tok.place())
	}
	return p.errorf(tok, format, args...)
}

func placeholderNameRefusal(at textPlace) error {
	return newPlacedError(at, opererr.New(
		"a placeholder is where the name of a statement must be",
		"a placeholder gives a value or the key of a list entry, and never the name of a statement",
		"write the name of the statement, and put the placeholder in its value"))
}

// refuseTemplateUnknown answers the refusal of a statement of a template whose
// name the schema does not hold in section, "" for the top level. It answers
// nil for a configuration, whose own refusals name the word and the closest
// valid one. A refusal of a template MUST NOT name it: when a clear secret
// that holds a ';' is written with no quotes, its tail is read as that name.
//
// The caller MUST have consumed that name last (consumedOn).
func (p *Parser) refuseTemplateUnknown(line int, section string) error {
	if p.placeholders == nil {
		return nil
	}
	where := "at the top level"
	if section != "" {
		where = "in " + section
	}
	at := p.consumedOn(line)
	return &LineError{line: at.line, col: at.col, cause: &unknownNodeError{cause: opererr.New(
		"the word that starts this statement is not a setting that this hub knows "+where,
		"Ze checks a template with the settings of the hub itself. It does not print the word, because the end of a secret written without quotes can be read as the name of a statement",
		"correct the name, or put quotes around a value before it that holds a space, a ';' or a brace. A device that needs a setting this hub does not know needs a direct configuration on the hub")}}
}

// consumedOn answers the place of the token consumed last when it is on line,
// and line alone when it is not.
func (p *Parser) consumedOn(line int) textPlace {
	if p.tok.consumed.line != line {
		return textPlace{line: line}
	}
	return p.tok.consumed
}

// deactivationReason answers why the tree did not deactivate a member. The
// tree's own words quote the member, so a template gets the one reason that a
// parse can meet, without it.
func (p *Parser) deactivationReason(err error) string {
	if p.placeholders == nil {
		return err.Error()
	}
	return "the list keeps repeated members, so Ze cannot tell which copy this line deactivates\n  write the member once, or deactivate the whole list"
}

// listKeyError answers err, the refusal of the address of an entry of list
// name, and for a template a refusal that quotes no key.
func (p *Parser) listKeyError(name string, err error) error {
	if p.placeholders == nil {
		return err
	}
	return errors.New("invalid key for " + name + ": the key leaves inside the entry must agree with the key the entry is written under, and none can be empty or hold a space")
}

// mergeRefusal answers err, the refusal to merge a second block of name into
// the first one, and for a template a refusal that quotes no member.
func (p *Parser) mergeRefusal(line int, name string, err error) error {
	if p.placeholders == nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return newLineError(line, opererr.New(
		"the blocks of "+name+" repeat a deactivated member of a list",
		"the list keeps repeated members, so Ze cannot tell which copy is deactivated",
		"write the list once, in one block of "+name))
}

// checkingTemplate reports whether the parse checks a template, whose
// placeholders have no value yet.
func (p *Parser) checkingTemplate() bool {
	return p.placeholders != nil && p.placeholders.values == nil
}

// awaitsValue reports whether text holds a placeholder that has no value yet,
// so that no check can judge it. The render judges the whole value. The text
// `{{` alone says nothing: a template can spell it as a value (readString).
func (p *Parser) awaitsValue(text string) bool {
	return p.checkingTemplate() && strings.Contains(text, placeholderAwaited)
}

// shownValue answers value as a refusal may print it. The refusal of a template
// names the line and the leaf and never a value: a template that is not yet
// accepted can hold a secret at any place.
func (p *Parser) shownValue(value string) string {
	if p.placeholders == nil {
		return value
	}
	return SecretDataPlaceholder
}

// templateJudge answers leaf as a value of a template is judged against it: a
// copy that masks the value in a refusal, for the reason shownValue gives.
func (p *Parser) templateJudge(leaf *LeafNode) *LeafNode {
	if p.placeholders == nil {
		return leaf
	}
	masked := *leaf
	masked.Sensitive = true
	return &masked
}

// checkLeaf is ValidateLeafValue for a value this parser read.
func (p *Parser) checkLeaf(leaf *LeafNode, path []string, value string) error {
	if p.awaitsValue(value) {
		// refuse-by-default: guards ValidateLeafValue -- the value is not known while a template is checked, and the render of each device judges it
		return nil
	}
	return ValidateLeafValue(p.templateJudge(leaf), path, value)
}

// checkMembers is validateMembers for the members this parser read.
func (p *Parser) checkMembers(member *LeafNode, path, items []string) error {
	if p.placeholders == nil {
		return validateMembers(member, path, items)
	}
	known := slices.DeleteFunc(slices.Clone(items), p.awaitsValue)
	return validateMembers(p.templateJudge(member), path, known)
}

// checkInlineChild is validateInlineListChildValue for a value this parser read.
// A leaf-list child does not come here: its members go through checkMembers.
func (p *Parser) checkInlineChild(list *ListNode, childName, value string) error {
	if p.placeholders == nil {
		return validateInlineListChildValue(list, childName, value)
	}
	switch child := list.Get(childName).(type) {
	case *LeafNode:
		return p.checkLeaf(child, []string{childName}, value)
	case *MultiLeafNode:
		return p.checkLeaf(child.memberLeaf(), []string{childName}, value)
	case *FlexNode, *ContainerNode:
		// refuse-by-default: guards validateInlineListChildValue -- a flex node and a presence container carry no restriction to judge a value against
		return nil
	}
	return errors.New(childName + " holds no value of its own")
}

// checkListKey is ValidateListKey for the key token tok of the list name.
func (p *Parser) checkListKey(node *ListNode, name string, tok token) error {
	if p.awaitsValue(tok.value) {
		// refuse-by-default: guards ValidateListKey -- the key is not known while a template is checked, and the render of each device judges it
		return nil
	}
	err := ValidateListKey(node, []string{name}, tok.value)
	if p.placeholders == nil {
		return err
	}
	if err != nil {
		return errors.New("the key is not one that the list accepts")
	}
	if tok.written == "" {
		return nil
	}
	// The printer writes a bare key, and the parser reads this one at the
	// start of a row as the mark of a deactivated entry. A key that is the
	// name of a child of the list needs no guard: the printer writes such an
	// entry as a block, where the key reads back (collectPositionalRows).
	if tok.value == InactiveLeafName+":" {
		return errors.New("the value of the placeholder is the mark of a deactivated entry, so it cannot be a key")
	}
	return nil
}

// memberText answers the text of a leaf-list member. A value put in the list
// cannot deactivate a member: Ze reads `inactive:` before a member as its mark,
// so a value that brings the mark with it is refused.
func memberText(tok token) (string, error) {
	const mark = InactiveLeafName + ":"
	if tok.written == "" {
		return tok.value, nil
	}
	if !strings.HasPrefix(tok.value, mark) {
		return tok.value, nil
	}
	if strings.HasPrefix(tok.written, mark) {
		return tok.value, nil
	}
	return "", newPlacedError(tok.place(), opererr.New(
		"the value of a placeholder in a list of values starts with "+mark,
		"Ze reads "+mark+" before a value of a list as the mark of a deactivated value",
		"change the device label that the placeholder names"))
}

// refuseTemplateNode refuses a statement that no template can hold: a node the
// printer leaves out of a configuration, and a leaf that is itself a template.
// The caller MUST have consumed name last (consumedOn). One that has read past
// the name calls refuseTemplateNodeAt.
func (p *Parser) refuseTemplateNode(name string, node Node, line int) error {
	return p.refuseTemplateNodeAt(name, node, p.consumedOn(line))
}

// refuseTemplateNodeAt is refuseTemplateNode for a statement that starts at at.
func (p *Parser) refuseTemplateNodeAt(name string, node Node, at textPlace) error {
	if p.placeholders == nil {
		return nil
	}
	if leaf, isLeaf := node.(*LeafNode); isLeaf && leaf.ConfigTemplate {
		return newPlacedError(at, opererr.New(
			name+" holds a template, and a template cannot hold another one",
			"the placeholders of the inner template would be read for this device and not for the devices it is written for",
			"remove "+name+" from the template, and give the device that needs it a direct configuration on the hub"))
	}
	if !isEphemeralNode(node) {
		return nil
	}
	fix := "remove " + name + ", and write the statements that it stands for"
	if stored, isPlaintext := strings.CutPrefix(name, plaintextPrefix); isPlaintext {
		fix = "write " + stored + " with the hash that `ze passwd` prints"
	}
	return newPlacedError(at, opererr.New(
		name+" cannot stand in a template",
		"Ze reads it once and never writes it to a configuration, so the device would not receive it",
		fix))
}

// isEphemeralNode reports whether the schema marks node ze:ephemeral.
func isEphemeralNode(node Node) bool {
	switch n := node.(type) {
	case *LeafNode:
		return n.Ephemeral
	case *BracketLeafListNode:
		return n.Ephemeral
	case *ValueOrArrayNode:
		return n.Ephemeral
	case *ContainerNode:
		return n.Ephemeral
	case *ListNode:
		return n.Ephemeral
	}
	return false
}

// refuseTemplateSecret refuses a secret that a template cannot carry. A
// ze:sensitive leaf holds its $9$ form: Ze encodes a clear value with a random
// salt, so each render would give the device another configuration. A ze:bcrypt
// leaf holds its hash. Neither takes a placeholder. No refusal here quotes the
// value. A parse that collects the secrets of the template (template_mask.go)
// records the value here and does not judge it.
func (p *Parser) refuseTemplateSecret(tok token, name string, leaf *LeafNode) error {
	if p.placeholders == nil {
		return nil
	}
	if !LeafHoldsSecret(leaf) {
		return nil
	}
	if p.placeholders.secrets != nil {
		return p.placeholders.secrets.record(tok, leaf)
	}
	fix := "write the text that `ze secret encode` prints for the value"
	if leaf.Bcrypt {
		fix = "write the hash that `ze passwd` prints for the password"
	}
	if tok.written != "" {
		return newPlacedError(tok.place(), opererr.New(
			name+" is a secret, and it holds a placeholder",
			"a secret is stored encoded or hashed, so Ze cannot put a value inside it",
			fix))
	}
	if leaf.Bcrypt {
		if passhash.Check(tok.value) == nil {
			return nil
		}
		return newPlacedError(tok.place(), opererr.New(
			name+" does not hold a password hash",
			"a clear password in a template would be sent as it is to each device that uses the template",
			fix))
	}
	if !secret.IsEncoded(tok.value) {
		return newPlacedError(tok.place(), opererr.New(
			name+" holds a secret in clear",
			"Ze encodes a clear secret in another way each time, so the device would get a new configuration at each read",
			fix))
	}
	if _, err := secret.Decode(tok.value); err != nil {
		return newPlacedError(tok.place(), opererr.New(
			name+" holds a $9$ text that cannot be decoded",
			"the text was cut or changed after it was encoded",
			fix))
	}
	return nil
}

// inlineSlotText answers the text that the token tok of a one-line entry of
// list name gives to the child slot. The line assigns its values by position
// and never crosses parseNode, so the template rules of a statement are asked
// here.
func (p *Parser) inlineSlotText(tok token, name string, node *ListNode, slot string) (string, error) {
	if p.placeholders == nil {
		return tok.value, nil
	}
	child := node.Get(slot)
	if err := p.refuseTemplateNodeAt(slot, child, tok.place()); err != nil {
		return "", err
	}
	if isInlineLeafListChild(child) {
		return memberText(tok)
	}
	if leaf, isLeaf := child.(*LeafNode); isLeaf {
		return tok.value, p.refuseTemplateSecret(tok, slot, leaf)
	}
	if tok.written != "" {
		// The child keeps the words of the line as one text, so a value
		// could add a word to it.
		return "", newPlacedError(tok.place(), rowPlaceholderRefusal(name))
	}
	return tok.value, nil
}

// refuseInlineArray refuses the bracket list of a one-line entry, opened at
// tok, when it holds a placeholder read since mark (tokenizer.placeholdersUsed)
// and the child slot stores the list as one text.
func (p *Parser) refuseInlineArray(tok token, mark int, name string, child Node) error {
	if p.tok.placeholdersUsed == mark {
		return nil
	}
	if isInlineLeafListChild(child) {
		return nil
	}
	return newPlacedError(tok.place(), rowPlaceholderRefusal(name))
}

func rowPlaceholderRefusal(name string) error {
	return opererr.New(
		"a placeholder is in a one-line entry of "+name,
		"Ze reads the words of such a line together, so it cannot keep the value of a placeholder apart",
		"write the entry as a block, with the placeholder in a statement of its own: "+name+" <key> { ... }")
}

// refuseRowPlaceholders answers the refusal of a placeholder in the one-line
// entry of a list with a row codec: its key, or a word read since mark
// (tokenizer.placeholdersUsed). It answers err, the result of the parse of the
// entry, for every other list and when the entry holds no placeholder.
func (p *Parser) refuseRowPlaceholders(node *ListNode, name string, key token, mark int, err error) error {
	if node.RowCodec == "" {
		return err
	}
	if key.written != "" {
		return newPlacedError(key.place(), rowPlaceholderRefusal(name))
	}
	if p.tok.placeholdersUsed != mark {
		return newPlacedError(textPlace{line: p.tok.placeholderLine, col: p.tok.placeholderCol}, rowPlaceholderRefusal(name))
	}
	if err == nil {
		return nil
	}
	if p.placeholders == nil {
		return err
	}
	// The codec's own refusal quotes the words of the row (shownValue).
	return newPlacedError(key.place(), opererr.New(
		"this one-line entry of "+name+" is not one that Ze accepts",
		"Ze does not print the words of the line, because a template that is not accepted can hold a secret",
		"write the entry as a block, whose refusal names the statement: "+name+" <key> { ... }"))
}

// refuseRawPlaceholders refuses a placeholder read since mark
// (tokenizer.placeholdersUsed) inside a node that stores the words of its
// statement as raw text, which the printer writes back unquoted. It answers err
// for every other node, and when the statement holds no placeholder.
func (p *Parser) refuseRawPlaceholders(node Node, name string, mark int, err error) error {
	if p.tok.placeholdersUsed == mark {
		return err
	}
	switch node.(type) {
	case *FlexNode, *FreeformNode, *InlineListNode:
		return newPlacedError(textPlace{line: p.tok.placeholderLine, col: p.tok.placeholderCol}, opererr.New(
			"a placeholder is inside "+name,
			"Ze keeps the words of "+name+" as they are written, so it cannot keep the value of a placeholder apart",
			"write "+name+" without a placeholder, or give the device a direct configuration on the hub"))
	}
	return err
}
