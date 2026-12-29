// Design: docs/architecture/config/tokenizer.md -- template placeholders
// Overview: tokenizer.go -- lexical tokenizer for config input
// Related: parser_template.go -- what the parser does with a token that carries a placeholder
// Related: template_text.go -- the check and the render of a whole template

package config

import (
	"strings"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	placeholderOpen   = "{{"
	placeholderClose  = "}}"
	placeholderDevice = ".DeviceName"
	placeholderGroup  = ".Group"
	placeholderLabels = ".Labels."

	// placeholderEscaped is how a quoted string of a template spells the text
	// `{{`. A configuration reads the same two characters from it, because a
	// quoted string there drops the backslash too.
	placeholderEscaped = `\` + placeholderOpen

	// placeholderAwaited opens the text of a placeholder that has no value yet
	// (textOf, Parser.awaitsValue). It is a NUL byte, which no other text of a
	// template can hold (CheckTemplateSource), so an escaped `{{` is never
	// taken for a placeholder.
	placeholderAwaited = "\x00"

	// labelKeyCharsMax is the length bound of the leaf `key` of a managed
	// device's labels (ze-plugin-conf.yang), which isLabelKey repeats.
	labelKeyCharsMax = 63
)

// TemplateValues holds what the placeholders of a template stand for, for one
// device. Labels MUST NOT change while a render reads it.
type TemplateValues struct {
	DeviceName string
	Group      string
	Labels     map[string]string
}

// placeholderOption makes a tokenizer read `{{` to `}}` as a placeholder. A
// tokenizer without it, which is every reader of a configuration, reads each
// brace as the delimiter it is.
type placeholderOption struct {
	// values is what the placeholders stand for. It is nil while a template is
	// checked: no device is known then, so a token keeps its placeholders as
	// text, each after placeholderAwaited, and the parser does not judge that
	// text as a value.
	values *TemplateValues
	// secrets collects the secrets of the template for a display and for the
	// commit guard (template_mask.go). It is nil for a check and for a render.
	secrets *templateSecrets
}

// missingLabelError is the cause of a render refused because the device has no
// label that the template names.
type missingLabelError struct {
	label string
}

func (e *missingLabelError) Error() string { return "no label " + e.label }

// textOf answers what the placeholder called name puts in its token: the
// device's value, or the marked placeholder while the template is checked. The
// refusal of an unknown name does not quote it, because the text between two
// braces inside a secret can be a part of that secret.
func (o *placeholderOption) textOf(name string) (string, error) {
	label, isLabel := strings.CutPrefix(name, placeholderLabels)
	if isLabel {
		isLabel = isLabelKey(label)
	}
	if !isLabel && name != placeholderDevice && name != placeholderGroup {
		return "", opererr.New(
			"this placeholder is not one that Ze knows",
			"a template can name the device, its group and its labels, and nothing else",
			placeholderFix(name))
	}
	if o.values == nil {
		return placeholderAwaited + placeholderOpen + name + placeholderClose, nil
	}
	if isLabel {
		value, held := o.values.Labels[label]
		if !held {
			// The render knows the device and not the server blocks that list
			// it, so the server stays a name to fill in.
			return "", opererr.Wrap(&missingLabelError{label: label},
				"the template names the device label "+label+", and this device does not have it",
				"Ze has no text to put in place of the placeholder; add the label "+label+
					" to the device in the hub's configuration, or remove the placeholder from the template",
				"set bus hub server <server> client "+configtext.QuoteCommandWord(o.values.DeviceName)+
					" label "+label+" value <value>")
		}
		return value, nil
	}
	value := o.values.DeviceName
	if name == placeholderGroup {
		value = o.values.Group
	}
	if value == "" {
		return "", opererr.New(
			"the placeholder "+placeholderOpen+name+placeholderClose+" has no value",
			"a template is rendered for one named device of one group, so this is a defect of Ze and not of the template",
			"report this message to the Ze maintainers")
	}
	return value, nil
}

// placeholderFix answers the placeholder to write in place of name: the known
// one when name differs from it in case or in blank space only, else the three
// forms.
func placeholderFix(name string) string {
	meant := strings.TrimSpace(name)
	if strings.EqualFold(meant, placeholderDevice) {
		return "write " + placeholderOpen + placeholderDevice + placeholderClose
	}
	if strings.EqualFold(meant, placeholderGroup) {
		return "write " + placeholderOpen + placeholderGroup + placeholderClose
	}
	return "write {{.DeviceName}}, {{.Group}}, or the key of a device label such as {{.Labels.site}}, with no space inside the braces. " +
		"For a {{ that is not a placeholder, put the value in quotes and write " + placeholderEscaped +
		". Where the template itself is in double quotes in the hub's configuration, that is \\" + placeholderEscaped
}

// isLabelKey reports whether text can be the key of a device label: the
// pattern and the length of the leaf `key` under `label` in ze-plugin-conf.yang.
// TestTemplateLabelKeyMatchesTheSchema compares the two.
func isLabelKey(text string) bool {
	if text == "" {
		return false
	}
	if len(text) > labelKeyCharsMax {
		return false
	}
	const letters = "abcdefghijklmnopqrstuvwxyz"
	if strings.IndexByte(letters, text[0]) < 0 {
		return false
	}
	for i := range len(text) {
		if strings.IndexByte(letters+"0123456789-", text[i]) < 0 {
			return false
		}
	}
	return true
}

// atPlaceholder reports whether the tokenizer reads templates and a
// placeholder opens at its position.
func (t *tokenizer) atPlaceholder() bool {
	return t.placeholders != nil && strings.HasPrefix(t.input[t.pos:], placeholderOpen)
}

// atEscapedPlaceholder reports whether the tokenizer reads templates and the
// spelling of a literal `{{` is at its position. Only readString asks: outside
// quotes a brace cannot stand in a value at all.
func (t *tokenizer) atEscapedPlaceholder() bool {
	return t.placeholders != nil && strings.HasPrefix(t.input[t.pos:], placeholderEscaped)
}

// readTemplateWord reads an unquoted word of a template. A placeholder is a
// part of the word that holds it, so `edge-{{.Labels.site}}/24` is one token.
// A word that carries one is a tokenString, the kind the parser never reads as
// a keyword, so no value of a device can name a statement. The caller MUST be
// at a placeholder or at the first byte of a word.
//
// The loop ends: each turn moves past at least one byte or stops.
func (t *tokenizer) readTemplateWord(startLine, startCol int) token {
	var value, written []byte
	carries := false
	for t.pos < len(t.input) {
		if t.atPlaceholder() {
			text, asWritten := t.readPlaceholder()
			value = append(value, text...)
			written = append(written, asWritten...)
			carries = true
			continue
		}
		start := t.pos
		end := start + configtext.WordEnd(t.input[start:])
		if end == start {
			break
		}
		for t.pos < end {
			t.advance()
		}
		value = append(value, t.input[start:end]...)
		written = append(written, t.input[start:end]...)
	}
	if carries {
		return token{kind: tokenString, value: string(value), written: string(written), line: startLine, col: startCol}
	}
	return token{kind: tokenWord, value: string(value), line: startLine, col: startCol}
}

// readPlaceholder reads the placeholder at the tokenizer's position and
// answers the text it stands for and the text the template holds. A refused
// placeholder answers its own text for both and records the refusal
// (placeholderRefusal), which the parser answers in place of its result.
func (t *tokenizer) readPlaceholder() (text, written string) {
	at := textPlace{line: t.line, col: t.col}
	name, closed := placeholderName(t.input[t.pos:])
	written = placeholderOpen
	if closed {
		written = placeholderOpen + name + placeholderClose
	}
	for range len(written) {
		t.advance()
	}
	if !closed {
		t.refusePlaceholder(at, opererr.New(
			"this placeholder has no closing }}",
			"a placeholder is {{, a name and }}, on one line and with no quote or brace between them",
			placeholderFix("")))
		return written, written
	}
	text, err := t.placeholders.textOf(name)
	if err != nil {
		t.refusePlaceholder(at, err)
		return written, written
	}
	return text, written
}

// placeholderName answers the text between the braces of the placeholder that
// opens input. closed is false when a line end, a quote or another brace comes
// before the closing `}}`.
func placeholderName(input string) (name string, closed bool) {
	body := input[len(placeholderOpen):]
	end := strings.IndexAny(body, "}{\"'\r\n")
	if end < 0 {
		return "", false
	}
	if !strings.HasPrefix(body[end:], placeholderClose) {
		return "", false
	}
	return body[:end], true
}

// refusePlaceholder keeps the first refusal of a placeholder, with its place.
func (t *tokenizer) refusePlaceholder(at textPlace, cause error) {
	if t.placeholderRefusal != nil {
		return
	}
	t.placeholderRefusal = newPlacedError(at, cause)
}
