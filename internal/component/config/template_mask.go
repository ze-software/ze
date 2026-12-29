// Design: docs/architecture/ssh/fixit-bcrypt-hash-credential.md -- the secrets inside a template
// Related: template_text.go -- the check and the render of a template
// Related: parser_template.go -- refuseTemplateSecret, which finds each secret
// Related: mask.go -- the display masks and the commit guard that call this file

package config

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config/secret"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// MaskTemplateSource answers the text of a template as a display may print it:
// source with SecretDataPlaceholder in place of each secret, and every other
// byte as written. A placeholder in place of a word without quotes gets quotes,
// because it holds spaces.
//
// It hides the value of each leaf that LeafHoldsSecret marks, and every other
// $9$ text and password hash, in a comment too. DisplayEncode keeps the $9$ text,
// which is the published form of a secret on gNMI and in `ze config dump`, and
// hides a hash and a clear value. Every other mode hides all of them. A clear
// secret in a comment, or in a leaf that is not marked, looks like any other
// word, and is shown.
//
// A source that it cannot read is hidden whole, because no secret in it can be
// found. An empty source stays empty.
func MaskTemplateSource(source string, schema *Schema, mode DisplayMode) string {
	if source == "" {
		return ""
	}
	return readTemplateText(source, schema).masked(mode)
}

// MaskTemplateSources masks, in place, each leaf of tree that schema marks
// ze:config-template (MaskTemplateSource). The caller MUST own tree: a mask on
// the live or the committed tree would destroy the secrets.
//
// Nil-safe: does nothing when tree or schema is nil.
func MaskTemplateSources(tree *Tree, schema *Schema, mode DisplayMode) {
	if !holdsTemplateSource(tree, schema) {
		return
	}
	walkLeaves(tree, schema.root, "", func(holder *Tree, name, _ string, leaf *LeafNode) {
		if !leaf.ConfigTemplate {
			return
		}
		if source, set := holder.Get(name); set && source != "" {
			holder.Set(name, MaskTemplateSource(source, schema, mode))
		}
	})
}

// VisitTemplateSources calls visit for each leaf that schema marks
// ze:config-template in m, a configuration lowered by Tree.ToMap or
// Tree.ToRunningMap. holder[name] is the value of the leaf, and visit can write
// it. path is the place of the leaf from m, as DiffMaps spells it.
//
// It is for a surface that holds a map and no tree, and it reads the place of a
// leaf, not its name: a leaf that is no template can have the same name. The
// caller MUST hold a schema, because without one no template is found and each
// secret inside one would be shown. The resolved bgp block has no place in the
// schema, so a template below bgp would not be found there: the schema build
// refuses one (schemaBuilder.yangToNodeOfAnyOS).
func VisitTemplateSources(m map[string]any, schema *Schema, visit func(holder map[string]any, name, path string)) {
	if schema == nil {
		panic("BUG: config.VisitTemplateSources called without a schema")
	}
	if len(schema.templateLeafNames()) == 0 {
		return
	}
	visitTemplateLeaves(m, schema.root, "", visit)
}

// visitTemplateLeaves is VisitTemplateSources below one node. It descends the
// node kinds walkLeaves descends. The recursion is bounded by the depth of the
// schema.
func visitTemplateLeaves(m map[string]any, node Node, prefix string, visit func(holder map[string]any, name, path string)) {
	parent, hasChildren := node.(ChildProvider)
	if !hasChildren {
		return
	}
	for _, name := range parent.Children() {
		value, held := m[name]
		if !held {
			continue
		}
		path := joinPath(prefix, name)
		child := parent.Get(name)
		if leaf, isLeaf := child.(*LeafNode); isLeaf {
			if leaf.ConfigTemplate {
				visit(m, name, path)
			}
			continue
		}
		block, isBlock := value.(map[string]any)
		if !isBlock {
			continue
		}
		switch child.(type) {
		case *ContainerNode, *FlexNode:
			visitTemplateLeaves(block, child, path, visit)
		case *ListNode, *InlineListNode:
			for key, entry := range block {
				if fields, isEntry := entry.(map[string]any); isEntry {
					visitTemplateLeaves(fields, child, joinPath(path, key), visit)
				}
			}
		}
	}
}

// MaskTemplateValue answers the value of a template leaf, read from a map, with
// every secret in it hidden (MaskTemplateSource, DisplayStrip). A value that is
// no text cannot be searched, so it is hidden whole.
func MaskTemplateValue(value any, schema *Schema) any {
	source, isText := value.(string)
	if !isText {
		return SecretDataPlaceholder
	}
	return MaskTemplateSource(source, schema, DisplayStrip)
}

// MaskTemplatePair answers the changed value of a template leaf with every
// secret hidden on both sides. The caller MUST compare the stored texts first:
// two masked texts can be equal while a secret in them changed, and
// SecretChanged says so.
func MaskTemplatePair(pair DiffPair, schema *Schema) DiffPair {
	before, beforeIsText := pair.Old.(string)
	after, afterIsText := pair.New.(string)
	return DiffPair{
		Old: MaskTemplateValue(pair.Old, schema),
		New: MaskTemplateValue(pair.New, schema),
		// A side that is no text is hidden whole, so its change is hidden too.
		SecretChanged: !beforeIsText || !afterIsText || templateSecretChanged(before, after, schema),
	}
}

// RejectMaskedTemplateSources refuses a tree with a template that was copied
// from a display: its text holds a placeholder where the secret was. It is the
// part of RejectMaskedSecretLeaves for the secrets inside a template, and only
// the places that accept an edit ask it (RejectMaskedEdit).
//
// A load MUST NOT ask it, because this refusal is about the whole configuration.
// The check of the template (CheckTemplateSources) refuses a placeholder in a
// secret leaf at its own block, and accepts one in a comment or another leaf.
//
// Nil-safe: returns nil when tree or schema is nil.
func RejectMaskedTemplateSources(tree *Tree, schema *Schema) error {
	if !holdsTemplateSource(tree, schema) {
		return nil
	}
	var masked []string
	walkLeaves(tree, schema.root, "", func(holder *Tree, name, path string, leaf *LeafNode) {
		if !leaf.ConfigTemplate {
			return
		}
		source, _ := holder.Get(name) // a leaf that is not set holds no placeholder
		if line, held := readTemplateText(source, schema).placeholderLine(); held {
			var place textbuf.Buffer
			masked = append(masked, place.Str(path).Str(" (line ").Int(int64(line)).Str(" of the template)").String())
		}
	})
	if len(masked) == 0 {
		return nil
	}
	slices.Sort(masked)
	return opererr.New(
		"a template holds the text that Ze prints in place of a secret: "+strings.Join(masked, ", "),
		"the template was copied from a display that hides secrets, and to store it would lose each hidden secret",
		"write the secret again on that line, as the text that `ze secret encode` prints or, for a login password, the hash that `ze passwd` prints. The edit-authorized raw config download shows the stored text. Where the line is a comment or holds no secret, remove the placeholder")
}

// holdsTemplateSource reports whether tree can hold a template. It is true for
// a tree that holds another leaf of the same name, which costs a walk only.
func holdsTemplateSource(tree *Tree, schema *Schema) bool {
	if tree == nil {
		return false
	}
	if schema == nil {
		return false
	}
	names := schema.templateLeafNames()
	return len(names) > 0 && holdsValueNamed(tree, names)
}

// templateText is the text of a template with the place of each secret in it.
type templateText struct {
	source  string
	secrets map[int]templateSecret // by the offset of the token in source
	// located says that secrets holds every secret of source. Without it, any
	// part of source can be a secret.
	located bool
}

// readTemplateText finds the secrets of source. The refusal of a source that
// does not parse is not reported here: the check of the template reports it.
func readTemplateText(source string, schema *Schema) templateText {
	unread := templateText{source: source}
	if schema == nil {
		return unread
	}
	found := &templateSecrets{at: make(map[int]templateSecret)}
	tree, err := parseTemplate(source, schema, &placeholderOption{secrets: found})
	if err != nil {
		return unread
	}
	if !found.holdEverySecret(tree, schema) {
		return unread
	}
	return templateText{source: source, secrets: found.at, located: true}
}

// masked answers the text with its secrets hidden as mode says.
func (t templateText) masked(mode DisplayMode) string {
	if !t.located {
		return SecretDataPlaceholder
	}
	var shown textbuf.Buffer
	copied := 0
	words := newTokenizer(t.source)
	words.placeholders = &placeholderOption{}
	for tok := words.next(); tok.kind != tokenEOF; tok = words.next() {
		if tok.kind != tokenWord && tok.kind != tokenString {
			continue
		}
		shown.Str(hideEncodedWords(t.source[copied:tok.start], mode))
		written := t.source[tok.start:tok.end]
		if held, isSecret := t.secrets[tok.start]; isSecret && held.hiddenIn(mode) {
			shown.Str(hiddenToken(written))
		} else {
			shown.Str(hideEncodedToken(written, mode))
		}
		copied = tok.end
	}
	return shown.Str(hideEncodedWords(t.source[copied:], mode)).String()
}

// placeholderLine answers the first line of the text that holds what a display
// prints in place of a secret. No operator writes SecretDataPlaceholder, and
// masked puts it in comments and in other leaves too, so it counts at any place.
// redact.Placeholder can be a value of its own, so it counts in a secret leaf,
// and at any place of a text whose secrets are not located.
func (t templateText) placeholderLine() (line int, held bool) {
	if before, _, found := strings.Cut(t.source, SecretDataPlaceholder); found {
		return 1 + strings.Count(before, "\n"), true
	}
	if !t.located {
		before, _, found := strings.Cut(t.source, redact.Placeholder)
		return 1 + strings.Count(before, "\n"), found
	}
	first := len(t.source)
	for offset, held := range t.secrets {
		if strings.Contains(held.value, SecretDataPlaceholder) || strings.Contains(held.value, redact.Placeholder) {
			first = min(first, offset)
		}
	}
	return 1 + strings.Count(t.source[:first], "\n"), first < len(t.source)
}

// templateSecretChanged reports whether a display that hides the secrets of
// base and work, two texts of one template, hides a change between them. A text
// that is empty on one side is an addition or a removal, which a display shows.
// When the secrets of only one text can be located, nobody can say whether one
// of them changed, so the answer is that one may have.
func templateSecretChanged(base, work string, schema *Schema) bool {
	if base == work {
		return false
	}
	if base == "" {
		return false
	}
	if work == "" {
		return false
	}
	before, after := readTemplateText(base, schema), readTemplateText(work, schema)
	if before.located != after.located {
		return true
	}
	if before.masked(DisplayStrip) == after.masked(DisplayStrip) {
		return true
	}
	// Preserve source offset order: every secret in the shorter template must
	// match as an ordered subsequence of the longer template, so swapping two
	// secrets is detected even if another secret line is added or removed.
	fewer, more := before.values(), after.values()
	if len(fewer) > len(more) {
		fewer, more = more, fewer
	}
	j := 0
	for _, value := range fewer {
		for j < len(more) && more[j] != value {
			j++
		}
		if j == len(more) {
			return true
		}
		j++
	}
	return false
}

// values answers the value of each located secret ordered by source offset.
func (t templateText) values() []string {
	offsets := slices.Sorted(maps.Keys(t.secrets))
	values := make([]string, 0, len(offsets))
	for _, off := range offsets {
		values = append(values, t.secrets[off].value)
	}
	return values
}

// hiddenToken answers the placeholder in place of the token written, between
// the quotes of the token. It keeps the number of lines, so a line number of
// the stored text is right for the masked one.
func hiddenToken(written string) string {
	quote := byte('"')
	if written[0] == '\'' {
		quote = written[0]
	}
	var hidden textbuf.Buffer
	return hidden.Byte(quote).Str(SecretDataPlaceholder).Repeat("\n", strings.Count(written, "\n")).Byte(quote).String()
}

// hideEncodedToken is hideEncodedWords for one token, which stays one token.
func hideEncodedToken(written string, mode DisplayMode) string {
	shown := hideEncodedWords(written, mode)
	if shown == written {
		return written
	}
	switch written[0] {
	case '"', '\'':
		return shown
	}
	return QuoteIfNeeded(shown)
}

// templateWordEnds are the characters that end a word for hideEncodedWords. None
// can be part of a $9$ text or of a password hash.
const templateWordEnds = " \t\r\n\"'`\\;{}[]()"

// hideEncodedWords answers text with the placeholder in place of each password
// hash and, unless mode keeps them, of each $9$ text. Nothing says what secret
// such a word spells. Anybody can decode a $9$ text, and can try passwords
// against a hash.
func hideEncodedWords(text string, mode DisplayMode) string {
	if !strings.Contains(text, "$") {
		return text
	}
	var shown textbuf.Buffer
	for text != "" {
		end := strings.IndexAny(text, templateWordEnds)
		if end < 0 {
			end = len(text)
		}
		shown.Str(hideEncodedWord(text[:end], mode))
		if end < len(text) {
			shown.Byte(text[end])
			end++
		}
		text = text[end:]
	}
	return shown.String()
}

// hideEncodedWord is hideEncodedWords for one word. A comment can write a hash
// after other text, as in password=$2a$..., and punctuation after it.
func hideEncodedWord(word string, mode DisplayMode) string {
	for search := 0; search < len(word); {
		idx := strings.IndexByte(word[search:], '$')
		if idx < 0 {
			break
		}
		at := search + idx
		for _, punctuation := range []string{"", ",:!?>", ".,:!?>"} {
			candidate := strings.TrimRight(word[at:], punctuation)
			if redact.IsPasswordHash(candidate) {
				return word[:at] + SecretDataPlaceholder + word[at+len(candidate):]
			}
		}
		search = at + 1
	}
	if mode == DisplayEncode {
		return word
	}
	before, _, found := strings.Cut(word, secret.Prefix)
	if !found {
		return word
	}
	return before + SecretDataPlaceholder
}

// templateSecrets collects the place of each secret of a template while the
// parser reads the text. A parse that holds one judges no secret
// (refuseTemplateSecret): a display must also hide a secret that the check of
// the template refuses.
type templateSecrets struct {
	at   map[int]templateSecret // by the offset of the token in the text
	last int                    // the offset of the latest one
}

// templateSecret is the value of one secret leaf inside a template.
type templateSecret struct {
	value string // as the text spells it, quotes and escapes decoded
	// encoded says that value is the $9$ form of a leaf that takes this form.
	encoded bool
}

// hiddenIn reports whether mode hides the value. An empty value hides nothing,
// as an empty secret leaf of a configuration does.
func (s templateSecret) hiddenIn(mode DisplayMode) bool {
	if s.value == "" {
		return false
	}
	return mode != DisplayEncode || !s.encoded
}

// errTemplateSecretPlace ends the parse of a template that holds a secret with
// no one place in the text, such as a secret written in several words.
var errTemplateSecretPlace = errors.New("a secret of the template has no one place in its text")

// record keeps the place of the secret that tok gives to leaf. The last value
// of a one-line list entry comes twice: as a token, and then as the joined words
// of the line, which have no place of their own.
func (s *templateSecrets) record(tok token, leaf *LeafNode) error {
	if tok.end == 0 {
		if held, recorded := s.at[s.last]; recorded && held.value == tok.value {
			return nil
		}
		return errTemplateSecretPlace
	}
	s.last = tok.start
	s.at[tok.start] = templateSecret{
		value:   tok.value,
		encoded: reversibleSecret(leaf) && secret.IsEncoded(tok.value),
	}
	return nil
}

// holdEverySecret reports whether each secret of tree, the parse that filled s,
// has its place in s. A path of the parser that stores a secret and does not
// call refuseTemplateSecret would else print that secret.
func (s *templateSecrets) holdEverySecret(tree *Tree, schema *Schema) bool {
	recorded := make(map[string]int, len(s.at))
	for _, held := range s.at {
		recorded[held.value]++
	}
	every := true
	walkLeaves(tree, schema.root, "", func(holder *Tree, name, _ string, leaf *LeafNode) {
		if !LeafHoldsSecret(leaf) {
			return
		}
		text, encoded := holder.StoredSecret(name)
		if !encoded {
			text, _ = holder.Get(name) // empty for a leaf that is not set
		}
		if text != "" {
			if recorded[text] == 0 {
				every = false
				return
			}
			recorded[text]--
		}
	})
	return every
}
