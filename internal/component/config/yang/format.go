// Design: docs/architecture/config/yang-config-design.md -- Value refusals
// Related: refusal.go -- the pattern refusal that shows this text

package yang

import (
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// FormatNamespace renders a YANG URN in dotted display form. Other
// namespaces are returned as declared.
func FormatNamespace(namespace string) string {
	urn, found := strings.CutPrefix(namespace, "urn:")
	if found {
		return strings.ReplaceAll(urn, ":", ".")
	}
	return namespace
}

// ValueFormat is what a pattern refusal tells the operator about the form a
// value takes, in words, never as the regular expression.
//
// The zero value holds no text and no type name: a refusal built from it says
// the leaf does not accept the value, which is all a model with no words for
// the format lets Ze say.
type ValueFormat struct {
	text     string // the format in words, "" when the model gives none
	typeName string // the nearest typedef's name, "" for an inline pattern
}

// NewValueFormat builds a format from its words and the name of the typedef
// that declares the pattern. Either may be empty. It is for a caller that
// holds no linked node (a test schema, a command argument); a config leaf
// reads its format with LeafValueFormat.
func NewValueFormat(text, typeName string) ValueFormat {
	return ValueFormat{text: text, typeName: typeName}
}

// Text answers the format in words, "" when the model gives none.
func (f ValueFormat) Text() string { return f.text }

// TypeName answers the name of the typedef that declares the pattern, "" for
// a pattern written on the leaf itself.
func (f ValueFormat) TypeName() string { return f.typeName }

// Placeholder answers what an operator replaces in a fix line: "<rate>" for a
// value of typedef rate, "<value>" for an inline pattern.
func (f ValueFormat) Placeholder() string {
	if f.typeName == "" {
		return "<value>"
	}
	return "<" + f.typeName + ">"
}

// LeafValueFormat returns the nearest typedef's ze:help or first description
// sentence, then the leaf's own summary. With none of them, the type name
// remains available for the example placeholder.
func LeafValueFormat(leaf *model.Node, typ *model.Type) ValueFormat {
	var format ValueFormat
	if typ != nil && len(typ.TypedefChain) > 0 {
		definition := typ.TypedefChain[0]
		format.typeName = definition.Name.Local
		format.text = definition.Help
		if format.text == "" {
			format.text = firstSentence(definition.Description)
		}
	}
	if format.text == "" && leaf != nil {
		format.text = GetHelpExtension(leaf.Extensions)
	}
	format.text = strings.Join(strings.Fields(format.text), " ")
	return format
}

// firstSentence answers text up to its first sentence end (a full stop
// followed by white space or the end of the text), without that full stop, or
// the whole text when it holds no sentence end.
func firstSentence(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	for i := range len(text) {
		if text[i] != '.' {
			continue
		}
		if i+1 == len(text) || text[i+1] == ' ' {
			return text[:i]
		}
	}
	return text
}
