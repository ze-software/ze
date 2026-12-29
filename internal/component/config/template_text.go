// Design: docs/architecture/config/tokenizer.md -- template placeholders
// Related: tokenizer_placeholder.go -- how a placeholder is read and what it stands for
// Related: parser_template.go -- the rules the parser applies to a template only
// Related: tree_validators_located.go -- TreeFailure, a refusal with the block it is about

package config

import (
	"errors"
	"slices"
	"strings"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/fleet"
)

// TemplateSourceOctetsMax is the largest text of one configuration template.
const TemplateSourceOctetsMax = 64 << 10

// TemplateRefusal is the refusal of a template: its text cannot be accepted, or
// it cannot be rendered for one device. It names the line of the template where
// one line is at fault (Line), and the leaf where it is about one. It holds no
// value and no unknown word of the text, because a template that is not accepted
// can hold a clear secret at any place.
//
// It is an operator error, and it does not carry the parser's LineError: the
// line is a line of the template, and a surface that asks SplitLine for the
// line of a refusal would show it as a line of the configuration file.
//
// Only CheckTemplateSource and RenderTemplate build one.
type TemplateRefusal struct {
	refusal *opererr.Error
	line    int
	column  int
	label   string
}

// Column answers the column of the refused word on the line that Line answers,
// counted in bytes from 1. named is false when Line names no line, and when the
// refusal is about the line and no one word of it.
func (r *TemplateRefusal) Column() (column int, named bool) { return r.column, r.column > 0 }

// inLeaf answers the refusal with the leaf that holds the template before its
// problem. path is the words an operator types to reach the leaf.
func (r *TemplateRefusal) inLeaf(path []string) *TemplateRefusal {
	placed := *r
	placed.refusal = opererr.New(strings.Join(path, " ")+": "+r.refusal.Problem(), r.refusal.Why(), r.refusal.Fix())
	return &placed
}

// Error renders the refusal as every operator error renders.
func (r *TemplateRefusal) Error() string { return r.refusal.Error() }

// Unwrap answers the operator error, for its problem, its reason and its fix.
func (r *TemplateRefusal) Unwrap() error { return r.refusal }

// Line answers the line of the template that is refused. named is false when
// the refusal is about the whole text, or when only its words name the line.
func (r *TemplateRefusal) Line() (line int, named bool) { return r.line, r.line > 0 }

// MissingLabel answers the key of the label that the template names and the
// device does not have. missing is false for every other refusal.
func (r *TemplateRefusal) MissingLabel() (key string, missing bool) {
	return r.label, r.label != ""
}

// CheckTemplateSource checks the text of a template with no device in hand. It
// refuses text the schema refuses as a configuration, an unknown placeholder, a
// placeholder in the name of a statement, a leaf no template can carry
// (refuseTemplateNode, refuseTemplateSecret), and a text that gives a device
// nothing to run: no statement at the top level, or only deactivated ones. A
// value that holds a placeholder is not judged: only RenderTemplate knows it.
// The error is a *TemplateRefusal.
func validateTemplateSourceBounds(source string) error {
	if source == "" {
		return emptyTemplateRefusal()
	}
	if len(source) > TemplateSourceOctetsMax {
		var problem textbuf.Buffer
		problem.Str("the template has ").Int(int64(len(source))).Str(" bytes, and the limit is ").
			Int(TemplateSourceOctetsMax)
		return wholeTemplateRefusal(
			problem.String(),
			"the hub renders the template again for each device that uses it",
			"make the template shorter, or give a device that needs a longer text a direct configuration on the hub")
	}
	if before, _, found := strings.Cut(source, placeholderAwaited); found {
		at := textPlace{line: 1 + strings.Count(before, "\n"), col: len(before) - strings.LastIndexByte(before, '\n')}
		return templateRefusalOf(newPlacedError(at, opererr.New(
			"the text holds a NUL byte",
			"a YANG string cannot hold one (RFC 7950 Section 9.4), and Ze marks a placeholder with it while it checks a template",
			"remove the NUL byte from this line of the template")), false)
	}
	return nil
}

func CheckTemplateSource(source string, schema *Schema) error {
	if err := validateTemplateSourceBounds(source); err != nil {
		return err
	}
	tree, err := parseTemplate(source, schema, &placeholderOption{})
	if err != nil {
		return err
	}
	if pruneTreeEmpty(tree) {
		return emptyTemplateRefusal()
	}
	// A device receives a deactivated statement and runs nothing of it.
	PruneInactive(tree, schema)
	if pruneTreeEmpty(tree) {
		return wholeTemplateRefusal(
			"every statement of the template is deactivated",
			"a device that uses it would run a configuration with nothing in it",
			"remove 'inactive:' from the statements that the device needs")
	}
	return nil
}

// emptyTemplateRefusal refuses a template that holds no statement.
func emptyTemplateRefusal() *TemplateRefusal {
	return wholeTemplateRefusal(
		"the template is empty",
		"a device that uses it would get a configuration with nothing in it",
		"write the configuration of the device in the template")
}

// RenderTemplate answers the configuration that the template source gives the
// device that values describes, in the file form. The same source, schema and
// values give the same bytes. The error is a *TemplateRefusal, and it is about
// this one device when CheckTemplateSource accepts source with schema.
func RenderTemplate(source string, schema *Schema, values TemplateValues) (string, error) {
	if err := validateTemplateSourceBounds(source); err != nil {
		return "", err
	}
	tree, err := parseTemplate(source, schema, &placeholderOption{values: &values})
	if err != nil {
		return "", err
	}
	// A stamp says which release wrote a file, and a template that was copied
	// from a saved file brings one. The hub writes this text for the device, so
	// no stamp goes with it (ScanStampRelease reads line 1).
	text := Serialize(withoutSchemaStamp(tree), schema)
	// A stamp under a blank first line is a comment of the first statement and
	// not of the head, and the printer puts that comment on line 1. Each turn
	// removes one line.
	for strings.HasPrefix(text, schemaStampPrefix) {
		_, text, _ = strings.Cut(text, "\n")
	}
	if len(text) > fleet.HeldConfigMax {
		var problem textbuf.Buffer
		problem.Str("the configuration that the template gives this device has ").Int(int64(len(text))).
			Str(" bytes, and the limit is ").Int(fleet.HeldConfigMax)
		return "", wholeTemplateRefusal(
			problem.String(),
			"a device cannot send a longer configuration back to the hub",
			"make the template shorter, or the values of the device labels it names")
	}
	return text, nil
}

// CheckTemplateSources checks each leaf of tree that schema marks
// ze:config-template. A failure is at the nearest list entry that holds the
// leaf, such as "bus/hub/template[edge]", else at its container, and its error
// names the leaf as an operator types it, "bus hub template edge source". It
// judges a deactivated template too: a caller that wants those left out prunes
// tree first.
func CheckTemplateSources(tree *Tree, schema *Schema) []TreeFailure {
	check := templateSourceCheck{schema: schema}
	check.block(tree, schema, templateBlock{})
	return check.failures
}

// templateSourceCheck is one walk of CheckTemplateSources.
type templateSourceCheck struct {
	schema   *Schema
	failures []TreeFailure
}

// templateBlock is the place of one block of the walk.
type templateBlock struct {
	path  string   // the block, such as "bus/hub/template[edge]"
	entry string   // the nearest list entry, empty outside any
	words []string // the block as an operator types it
}

// child answers the block name of b, with the words that reach it from b.
func (b templateBlock) child(name string, words ...string) templateBlock {
	return templateBlock{path: AppendPath(b.path, name), entry: b.entry, words: slices.Concat(b.words, words)}
}

// block checks tree, the block at the place at whose schema node is node. The
// recursion is bounded by the depth of the schema.
func (c *templateSourceCheck) block(tree *Tree, node ChildProvider, at templateBlock) {
	for _, name := range node.Children() {
		switch child := node.Get(name).(type) {
		case *LeafNode:
			if child.ConfigTemplate {
				c.leaf(tree, name, at)
			}
		case *ContainerNode:
			if sub := tree.GetContainer(name); sub != nil {
				c.block(sub, child, at.child(name, name))
			}
		case *FlexNode:
			if sub := tree.GetContainer(name); sub != nil {
				c.block(sub, child, at.child(name, name))
			}
		case *ListNode:
			c.listEntries(tree, name, child, at)
		case *InlineListNode:
			c.listEntries(tree, name, child, at)
		}
	}
}

func (c *templateSourceCheck) listEntries(tree *Tree, name string, child ChildProvider, at templateBlock) {
	for _, item := range tree.GetListOrdered(name) {
		key := tree.ListEntryKey(name, item.Key)
		var segment textbuf.Buffer
		entry := at.child(segment.Str(name).Byte('[').Str(key).Byte(']').String(), name, QuoteIfNeeded(key))
		entry.entry = entry.path
		c.block(item.Value, child, entry)
	}
}

// leaf checks the template the leaf name of tree holds, if it is set.
func (c *templateSourceCheck) leaf(tree *Tree, name string, at templateBlock) {
	source, set := tree.Get(name)
	if !set {
		return
	}
	err := CheckTemplateSource(source, c.schema)
	if err == nil {
		return
	}
	if refusal, ok := errors.AsType[*TemplateRefusal](err); ok {
		err = refusal.inLeaf(at.child(name, name).words)
	}
	block := at.path
	if at.entry != "" {
		block = at.entry
	}
	c.failures = append(c.failures, TreeFailure{BlockPath: block, Err: err})
}

// parseTemplate parses source as a template, with the values of option in
// place of its placeholders. The error is a *TemplateRefusal.
func parseTemplate(source string, schema *Schema, option *placeholderOption) (*Tree, error) {
	p := NewParser(schema)
	p.placeholders = option
	tree, err := p.Parse(source)
	if err != nil {
		return nil, templateRefusalOf(err, option.values != nil)
	}
	// Each warning of the parser is about words it left out of the tree, and
	// the device would not receive them. The warning quotes them, so it is not
	// shown.
	if len(p.Warnings()) > 0 {
		return nil, wholeTemplateRefusal(
			"a statement of the template would be lost",
			"Ze cannot keep a block inside a block of free words, or an 'inactive:' with nothing after it to deactivate",
			"remove that block or that 'inactive:' from the template")
	}
	return tree, nil
}

// wholeTemplateRefusal is a refusal that is about no one line.
func wholeTemplateRefusal(problem, why, fix string) *TemplateRefusal {
	return &TemplateRefusal{refusal: opererr.New(problem, why, fix)}
}

// templateRefusalOf answers the refusal of a template from err, the parser's.
// The parser hides every value and unknown word when it reads a template
// (Parser.shownValue, Parser.refuseTemplateUnknown), so its words are safe here.
//
// rendering says that the placeholders had values. The text passed its check
// then, so a value that the schema refuses came from the device.
func templateRefusalOf(err error, rendering bool) *TemplateRefusal {
	line, message := SplitLine(err)
	why := "Ze reads a template as a configuration, and this text does not read as one"
	fix := "correct this place in the template"
	ofValue := true
	if parts, ok := errors.AsType[*opererr.Error](err); ok {
		message, why, fix = parts.Problem(), parts.Why(), parts.Fix()
		_, ofValue = errors.AsType[*configyang.ValidationError](err)
	}
	if rendering && ofValue {
		fix = "change what the placeholder on this line stands for (a label of the device, its name or its group), or correct the line"
	}

	column := refusedColumn(err, line)
	var problem textbuf.Buffer
	if column > 0 {
		problem.Str("column ").Int(int64(column)).Str(" of ")
	}
	if line > 0 {
		problem.Str("line ").Int(int64(line)).Str(" of the template: ")
	} else {
		problem.Str("in the template, ")
	}
	refusal := &TemplateRefusal{refusal: opererr.New(problem.Str(message).String(), why, fix), line: line, column: column}
	if missing, ok := errors.AsType[*missingLabelError](err); ok {
		refusal.label = missing.label
	}
	return refusal
}
