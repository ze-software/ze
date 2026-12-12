// Design: docs/architecture/api/process-protocol.md — Stage 1 per-command declarations (default selector, retired spellings, key values)
// Related: types.go — CommandDecl and PipeDecl, which carry the members judged here

package rpc

import (
	"errors"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// DefaultSelectorFirst is the default-selector value that makes the one word
// typed after a command the count of `| first <n>`, in place of the value of a
// `| limit` key.
const DefaultSelectorFirst = "first"

// LimitOperation is the keyed pipe operation whose keys a default selector and
// a typed retired-spelling placeholder name.
const LimitOperation = "limit"

const (
	// retiredSpellingsMax bounds the retired spellings one command declares.
	// The widest list in the tree (`show bgp`) holds under forty.
	retiredSpellingsMax = 64
	// retiredPatternWordsMax bounds the words of one pattern, and so the
	// words of a tail the dispatcher compares it with.
	retiredPatternWordsMax = 16
	// retiredTextLenMax bounds a why sentence and a replacement line, each of
	// which reaches an operator's terminal.
	retiredTextLenMax = 256
	// valueKindNameLenMax bounds the name of a value kind a key declares, and
	// the name of a placeholder.
	valueKindNameLenMax = 64
	// declaredEchoMax bounds a declared value quoted back in a refusal.
	declaredEchoMax = 64
)

// RetiredSpellingDecl is one spelling a command no longer accepts, as its owner
// declares it: the words typed after the command (Pattern), the sentence the
// refusal gives (Why), and the line that replaces it (Replacement).
//
// A pattern word is a literal (`peer`), a typed placeholder (`<fam>`) or an
// any-word (`*`). A placeholder is typed by the `| limit` key whose value the
// replacement places it in (`show bgp | limit family <fam>`), and a word stands
// for it only when that key's value kind accepts the filled value. An any-word
// matches exactly one word and is never copied. Angle text in the replacement
// that names no placeholder of the pattern is usage text, printed as written.
//
// JSON: {"pattern":"family <afi> <safi>","why":"...","replacement":"show bgp | limit family <afi>/<safi>"}.
type RetiredSpellingDecl struct {
	Pattern     string `json:"pattern"`
	Why         string `json:"why"`
	Replacement string `json:"replacement"`
}

// KeyValueDecl names the value kind of one key of a keyed pipe operation: the
// check the dispatcher runs on `| <name> <key> <value>` before the command
// runs, the words its refusal uses, and the values Tab offers.
//
// JSON: {"key":"prefix","kind":"ip-prefix"}.
type KeyValueDecl struct {
	Key  string `json:"key"`
	Kind string `json:"kind"`
}

// SelectorChoiceDecl is one choice of a default selector of several keys
// (CommandDecl.DefaultSelectorChoices): a key of the command's `| limit`
// operation that one word typed after the command may be the value of, and the
// value kind that judges whether the word is meant for it. Kind empty judges
// the word by the key's own kind (key-values). A Kind of its own is narrower
// than the key's: `show bgp rib` takes as its prefix-text key only a word that
// can begin an IP prefix (`10.0.`), while `| limit prefix` typed in full takes
// any text. The kind's answer is then judged by the key's own kind, so the
// rewritten line passes the judgment the pipe form typed in full passes.
//
// JSON: {"key":"prefix","kind":"ip-prefix-fragment"}.
type SelectorChoiceDecl struct {
	Key  string `json:"key"`
	Kind string `json:"kind,omitempty"`
}

// DeclaresDefaultSelector reports whether c declares a default selector of
// either form: one key or `first` (DefaultSelector), or several choices
// (DefaultSelectorChoices). A command that declares one reads no positional
// word: the dispatcher rewrites or refuses every word typed after it.
func (c *CommandDecl) DeclaresDefaultSelector() bool {
	if strings.TrimSpace(c.DefaultSelector) != "" {
		return true
	}
	return len(c.DefaultSelectorChoices) > 0
}

// PatternWordKind is what one word of a retired-spelling pattern matches.
type PatternWordKind uint8

const (
	// PatternWordUnspecified is the zero value; no parsed pattern holds it.
	PatternWordUnspecified PatternWordKind = iota
	// PatternWordLiteral matches its own text, without regard to case.
	PatternWordLiteral
	// PatternWordPlaceholder matches a word its bound key's value kind accepts.
	PatternWordPlaceholder
	// PatternWordAny matches exactly one word, whatever it is.
	PatternWordAny
)

// Specificity ranks a pattern word for the most-specific-wins rule: a literal
// beats a typed placeholder, which beats an any-word.
func (k PatternWordKind) Specificity() int {
	switch k {
	case PatternWordLiteral:
		return 3
	case PatternWordPlaceholder:
		return 2
	case PatternWordAny:
		return 1
	case PatternWordUnspecified:
		return 0
	}
	return 0
}

// PatternWord is one parsed word of a retired-spelling pattern.
type PatternWord struct {
	Kind PatternWordKind
	// Text is the lowered literal, the placeholder's name without its angle
	// brackets, or "*".
	Text string
	// Key is the `| limit` key a placeholder is bound to; empty otherwise.
	Key string
}

// valuePart is one piece of a `| limit` value template in a replacement: fixed
// text, or the name of the placeholder whose matched word goes there.
type valuePart struct {
	text        string
	placeholder string
}

// limitValue is one `| limit <key> <value>` of a replacement whose value holds
// at least one placeholder of the pattern.
type limitValue struct {
	segment int
	key     string
	parts   []valuePart
}

// RetiredForm is a parsed retired spelling: its pattern words, its shape and
// its replacement, ready to be matched against a tail and filled. Build it with
// ParseRetiredSpelling; the zero value matches nothing.
type RetiredForm struct {
	Words []PatternWord
	// Shape is the pattern with each literal as its lowered text, each typed
	// placeholder as the key it binds (`<family>`), and each any-word as `*`.
	// Two patterns of one shape are refused.
	Shape    string
	segments [][]string
	values   []limitValue
}

// ParseRetiredSpelling parses one pattern with its replacement line, refusing a
// malformed pattern, a first word that is an any-word, a placeholder named twice
// in the pattern, a malformed replacement, and a placeholder the replacement
// does not place in the value of exactly one `| limit` key.
func ParseRetiredSpelling(pattern, replacement string) (RetiredForm, error) {
	fields := strings.Fields(pattern)
	if len(fields) == 0 {
		return RetiredForm{}, errors.New("retired spelling has an empty pattern")
	}
	if len(fields) > retiredPatternWordsMax {
		var tb textbuf.Buffer
		return RetiredForm{}, errors.New(tb.Str("retired spelling ").Quoted(declaredEcho(pattern)).
			Str(" has more than ").Int(retiredPatternWordsMax).Str(" words").String())
	}
	words := make([]PatternWord, len(fields))
	named := make(map[string]int, len(fields))
	for i, field := range fields {
		word, err := parsePatternWord(field)
		if err != nil {
			var tb textbuf.Buffer
			return RetiredForm{}, errors.New(tb.Str("retired spelling ").Quoted(declaredEcho(pattern)).
				Str(": ").Str(err.Error()).String())
		}
		if word.Kind == PatternWordPlaceholder {
			if _, twice := named[word.Text]; twice {
				var tb textbuf.Buffer
				return RetiredForm{}, errors.New(tb.Str("retired spelling ").Quoted(declaredEcho(pattern)).
					Str(" names placeholder <").Str(word.Text).Str("> twice").String())
			}
			named[word.Text] = i
		}
		words[i] = word
	}
	if words[0].Kind == PatternWordAny {
		var tb textbuf.Buffer
		return RetiredForm{}, errors.New(tb.Str("retired spelling ").Quoted(declaredEcho(pattern)).
			Str(" starts with *, which would match every first word").String())
	}

	segments, err := replacementSegments(replacement)
	if err != nil {
		return RetiredForm{}, err
	}
	values, bound, err := limitValues(segments, named)
	if err != nil {
		return RetiredForm{}, err
	}
	shape := make([]string, len(words))
	for i := range words {
		switch words[i].Kind {
		case PatternWordPlaceholder:
			key, placed := bound[words[i].Text]
			if !placed {
				var tb textbuf.Buffer
				return RetiredForm{}, errors.New(tb.Str("retired spelling ").Quoted(declaredEcho(pattern)).
					Str(": placeholder <").Str(words[i].Text).
					Str("> is not placed in the value of a | limit key of its replacement").String())
			}
			words[i].Key = key
			shape[i] = "<" + key + ">"
		case PatternWordLiteral, PatternWordAny:
			shape[i] = words[i].Text
		case PatternWordUnspecified:
			panic("BUG: rpc: ParseRetiredSpelling: unparsed pattern word")
		}
	}
	return RetiredForm{Words: words, Shape: strings.Join(shape, " "), segments: segments, values: values}, nil
}

// parsePatternWord reads one pattern word.
func parsePatternWord(field string) (PatternWord, error) {
	if field == "*" {
		return PatternWord{Kind: PatternWordAny, Text: "*"}, nil
	}
	if strings.HasPrefix(field, "<") {
		name, closed := strings.CutSuffix(field[1:], ">")
		if !closed {
			return PatternWord{}, errors.New("a placeholder is written <name>")
		}
		if !validDeclaredToken(name, valueKindNameLenMax) {
			return PatternWord{}, errors.New("a placeholder name is a lowercase token [a-z][a-z0-9-]*")
		}
		return PatternWord{Kind: PatternWordPlaceholder, Text: name}, nil
	}
	if strings.ContainsAny(field, "<>*|") {
		return PatternWord{}, errors.New("a literal word holds no <, >, * or |")
	}
	if !oneLineText(field) {
		return PatternWord{}, errors.New("a literal word holds no control character")
	}
	return PatternWord{Kind: PatternWordLiteral, Text: strings.ToLower(field)}, nil
}

// replacementSegments splits a replacement line on the pipe character into the
// words of each segment, refusing an empty line or an empty segment.
func replacementSegments(replacement string) ([][]string, error) {
	pieces := strings.Split(replacement, "|")
	segments := make([][]string, len(pieces))
	for i, piece := range pieces {
		segment := strings.Fields(piece)
		if len(segment) == 0 {
			var tb textbuf.Buffer
			return nil, errors.New(tb.Str("retired spelling replacement ").Quoted(declaredEcho(replacement)).
				Str(" has an empty command or pipe segment").String())
		}
		segments[i] = segment
	}
	return segments, nil
}

// limitValues finds every `| limit <key> <value>` segment whose value names a
// placeholder of the pattern, and answers the key each placeholder is bound to.
// A placeholder placed in the values of two keys is refused: it would bind
// two keys.
func limitValues(segments [][]string, named map[string]int) ([]limitValue, map[string]string, error) {
	var values []limitValue
	bound := make(map[string]string, len(named))
	for i := 1; i < len(segments); i++ {
		segment := segments[i]
		if len(segment) != 3 {
			continue
		}
		if !strings.EqualFold(segment[0], LimitOperation) {
			continue
		}
		key := strings.ToLower(segment[1])
		parts := valueParts(segment[2], named)
		holds := false
		for _, part := range parts {
			if part.placeholder == "" {
				continue
			}
			holds = true
			if earlier, twice := bound[part.placeholder]; twice && earlier != key {
				var tb textbuf.Buffer
				return nil, nil, errors.New(tb.Str("retired spelling placeholder <").Str(part.placeholder).
					Str("> is placed in the values of two keys, ").Str(earlier).Str(" and ").Str(key).String())
			}
			bound[part.placeholder] = key
		}
		if holds {
			values = append(values, limitValue{segment: i, key: key, parts: parts})
		}
	}
	return values, bound, nil
}

// valueParts splits a value template into fixed text and the placeholders of
// the pattern it names. Angle text naming no placeholder stays fixed text.
func valueParts(template string, named map[string]int) []valuePart {
	var parts []valuePart
	rest := template
	for rest != "" {
		open := strings.IndexByte(rest, '<')
		if open < 0 {
			break
		}
		length := strings.IndexByte(rest[open:], '>')
		if length < 0 {
			break
		}
		name := rest[open+1 : open+length]
		if _, isPlaceholder := named[name]; !isPlaceholder {
			parts = append(parts, valuePart{text: rest[:open+length+1]})
			rest = rest[open+length+1:]
			continue
		}
		if open > 0 {
			parts = append(parts, valuePart{text: rest[:open]})
		}
		parts = append(parts, valuePart{placeholder: name})
		rest = rest[open+length+1:]
	}
	if rest != "" {
		parts = append(parts, valuePart{text: rest})
	}
	return parts
}

// LiteralsMatch reports whether tail has as many words as the pattern and every
// literal word of the pattern equals its word, without regard to case. It does
// not judge a placeholder: Fill does, through the key's value kind.
func (f RetiredForm) LiteralsMatch(tail []string) bool {
	if len(f.Words) == 0 {
		return false
	}
	if len(tail) != len(f.Words) {
		return false
	}
	for i := range f.Words {
		if f.Words[i].Kind != PatternWordLiteral {
			continue
		}
		if !strings.EqualFold(f.Words[i].Text, tail[i]) {
			return false
		}
	}
	return true
}

// Fill writes the replacement with the words of tail placed in it: each
// `| limit` value that holds placeholders is built from the matched words,
// judged by judge for its key, and replaced by the canonical value judge
// answers. When judge refuses a value, Fill answers that key and false, and no
// word is copied anywhere. A replacement with no placeholder is answered as
// written, its words joined by one space and its segments by " | ". The caller
// MUST have checked LiteralsMatch first, so tail holds one word per pattern
// word.
func (f RetiredForm) Fill(tail []string, judge func(key, value string) (canonical string, accepted bool)) (fix, refusedKey string, ok bool) {
	segments := make([][]string, len(f.segments))
	copy(segments, f.segments)
	for _, value := range f.values {
		var tb textbuf.Buffer
		for _, part := range value.parts {
			if part.placeholder == "" {
				tb.Str(part.text)
				continue
			}
			tb.Str(tail[f.placeholderIndex(part.placeholder)])
		}
		canonical, accepted := judge(value.key, tb.String())
		if !accepted {
			return "", value.key, false
		}
		segment := make([]string, len(segments[value.segment]))
		copy(segment, segments[value.segment])
		segment[2] = canonical
		segments[value.segment] = segment
	}
	var tb textbuf.Buffer
	for i, segment := range segments {
		if i > 0 {
			tb.Str(" | ")
		}
		tb.Str(strings.Join(segment, " "))
	}
	return tb.String(), "", true
}

// placeholderIndex answers the position of a named placeholder in the pattern.
// Fill reaches it only for a name ParseRetiredSpelling bound, so a miss is a
// defect of this file.
func (f RetiredForm) placeholderIndex(name string) int {
	for i := range f.Words {
		if f.Words[i].Kind == PatternWordPlaceholder && f.Words[i].Text == name {
			return i
		}
	}
	panic("BUG: rpc: RetiredForm.Fill: placeholder <" + name + "> is not in the pattern")
}

// commandLimit is what one command's `| limit` operation declares in a Stage 1
// message: its keys, and the value kind each key names.
type commandLimit struct {
	keys  map[string]bool
	kinds map[string]string
}

// ValidateCommandDeclarations judges the per-command members of a Stage 1
// message that only the message itself can answer: `key-values` on a pipe
// entry, and `default-selector` and `retired-spellings` on a command entry.
// Whether a named value kind is registered is the engine's question, asked
// after this one.
//
// Each refusal names the member, the command or pipe and the value:
//
//   - key-values on an entry with no keys, naming a key the entry does not
//     declare, naming one key twice, naming a malformed kind, or leaving one of
//     the entry's keys without a kind;
//   - a default-selector on a command whose `| limit` operation declares no
//     keys, or naming neither one of those keys nor `first`;
//   - more retired-spellings than the bound, an empty, overlong or multi-line
//     why or replacement, a malformed pattern or replacement, a first word `*`,
//     two patterns of one shape, a placeholder bound to a key the command's
//     `| limit` operation does not declare, and a placeholder bound to a key
//     that names no value kind.
//
// A keyed `| limit` operation with no key-values at all, and a command with
// `| limit` keys and no default-selector, are not refused here yet: every
// in-tree plugin that declares keys types them first.
func ValidateCommandDeclarations(commands []CommandDecl, pipes []PipeDecl) error {
	limits := make(map[string]commandLimit, len(commands))
	for i := range pipes {
		p := &pipes[i]
		if err := validateKeyValues(p); err != nil {
			return err
		}
		if p.Argument == "" {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(p.Name), LimitOperation) {
			continue
		}
		if len(p.Keys) == 0 {
			continue
		}
		limit := commandLimit{keys: make(map[string]bool, len(p.Keys)), kinds: make(map[string]string, len(p.KeyValues))}
		for _, key := range p.Keys {
			limit.keys[strings.ToLower(key)] = true
		}
		for _, kv := range p.KeyValues {
			limit.kinds[strings.ToLower(kv.Key)] = kv.Kind
		}
		limits[declaredPath(p.Command)] = limit
	}
	for i := range commands {
		c := &commands[i]
		limit := limits[declaredPath(c.Name)]
		if err := validateDefaultSelector(c, limit); err != nil {
			return err
		}
		if err := validateRetiredSpellings(c, limit); err != nil {
			return err
		}
	}
	return nil
}

// validateKeyValues judges the key-values member of one pipe entry.
func validateKeyValues(p *PipeDecl) error {
	if len(p.KeyValues) == 0 {
		return nil
	}
	if len(p.Keys) == 0 {
		var tb textbuf.Buffer
		return errors.New(tb.Str("pipe ").Quoted(declaredEcho(p.Name)).Str(" on ").Quoted(declaredEcho(p.Command)).
			Str(" declares key-values but no keys; key-values types the keys of a keyed operation").String())
	}
	declared := make(map[string]bool, len(p.Keys))
	for _, key := range p.Keys {
		declared[strings.ToLower(key)] = true
	}
	typed := make(map[string]bool, len(p.KeyValues))
	for _, kv := range p.KeyValues {
		key := strings.ToLower(kv.Key)
		var tb textbuf.Buffer
		tb.Str("pipe ").Quoted(declaredEcho(p.Name)).Str(" on ").Quoted(declaredEcho(p.Command)).Str(" key-values ")
		if !declared[key] {
			return errors.New(tb.Str("names key ").Quoted(declaredEcho(kv.Key)).Str(", which its keys do not declare").String())
		}
		if typed[key] {
			return errors.New(tb.Str("names key ").Quoted(declaredEcho(kv.Key)).Str(" twice").String())
		}
		if !validDeclaredToken(kv.Kind, valueKindNameLenMax) {
			return errors.New(tb.Str("gives key ").Str(key).Str(" the kind ").Quoted(declaredEcho(kv.Kind)).
				Str(", which is not a lowercase token [a-z][a-z0-9-]* of 1 to 64 bytes").String())
		}
		typed[key] = true
	}
	for _, key := range p.Keys {
		if !typed[strings.ToLower(key)] {
			var tb textbuf.Buffer
			return errors.New(tb.Str("pipe ").Quoted(declaredEcho(p.Name)).Str(" on ").Quoted(declaredEcho(p.Command)).
				Str(" key-values leaves key ").Quoted(declaredEcho(key)).Str(" without a kind").String())
		}
	}
	return nil
}

// validateDefaultSelector judges the default-selector and
// default-selector-choices members of one command.
func validateDefaultSelector(c *CommandDecl, limit commandLimit) error {
	if len(c.DefaultSelectorChoices) > 0 {
		return validateSelectorChoices(c, limit)
	}
	selector := strings.ToLower(strings.TrimSpace(c.DefaultSelector))
	if selector == "" {
		return nil
	}
	var tb textbuf.Buffer
	tb.Str("command ").Quoted(declaredEcho(c.Name)).Str(" default-selector ").Quoted(declaredEcho(c.DefaultSelector))
	if len(limit.keys) == 0 {
		return errors.New(tb.Str(": the command's | limit operation declares no keys, so it has no default selector").String())
	}
	if selector == DefaultSelectorFirst {
		return nil
	}
	if !limit.keys[selector] {
		return errors.New(tb.Str(" names neither a key of the command's | limit operation nor first").String())
	}
	return nil
}

// validateSelectorChoices judges the default-selector-choices member of one
// command: never beside default-selector, two or more choices, each a key of
// the command's `| limit` operation named once and typed in key-values, each
// own kind empty or a lowercase token. Whether an own kind is registered is the
// engine's to answer (internal/component/plugin/server
// validateCommandDeclarations). The loop ends at the first refusal, so it runs
// at most once per declared key, plus one, whatever the plugin sent.
func validateSelectorChoices(c *CommandDecl, limit commandLimit) error {
	var head textbuf.Buffer
	head.Str("command ").Quoted(declaredEcho(c.Name)).Str(" default-selector-choices")
	if strings.TrimSpace(c.DefaultSelector) != "" {
		return errors.New(head.Str(" beside default-selector ").Quoted(declaredEcho(c.DefaultSelector)).
			Str(": a command declares one default selector, a key, first, or two or more choices").String())
	}
	if len(limit.keys) == 0 {
		return errors.New(head.Str(": the command's | limit operation declares no keys, so it has no default selector").String())
	}
	if len(c.DefaultSelectorChoices) < 2 {
		return errors.New(head.Str(" names one key; a selector of one key is default-selector").String())
	}
	named := make(map[string]bool, len(limit.keys))
	for i := range c.DefaultSelectorChoices {
		choice := &c.DefaultSelectorChoices[i]
		key := strings.ToLower(choice.Key)
		if !limit.keys[key] {
			return errors.New(head.Str(" names key ").Quoted(declaredEcho(choice.Key)).
				Str(", which the command's | limit operation does not declare").String())
		}
		if named[key] {
			return errors.New(head.Str(" names key ").Quoted(declaredEcho(choice.Key)).Str(" twice").String())
		}
		named[key] = true
		if limit.kinds[key] == "" {
			return errors.New(head.Str(" names key ").Str(key).
				Str(", which declares no value kind in key-values; an untyped key would take every word and leave the choices after it unjudged").String())
		}
		if choice.Kind == "" {
			continue
		}
		if !validDeclaredToken(choice.Kind, valueKindNameLenMax) {
			return errors.New(head.Str(" gives key ").Str(key).Str(" the kind ").Quoted(declaredEcho(choice.Kind)).
				Str(", which is not a lowercase token [a-z][a-z0-9-]* of 1 to 64 bytes").String())
		}
	}
	return nil
}

// validateRetiredSpellings judges the retired-spellings member of one command.
func validateRetiredSpellings(c *CommandDecl, limit commandLimit) error {
	if len(c.RetiredSpellings) == 0 {
		return nil
	}
	if len(c.RetiredSpellings) > retiredSpellingsMax {
		var tb textbuf.Buffer
		return errors.New(tb.Str("command ").Quoted(declaredEcho(c.Name)).Str(" declares ").Int(int64(len(c.RetiredSpellings))).
			Str(" retired-spellings (max ").Int(retiredSpellingsMax).Str(")").String())
	}
	shapes := make(map[string]string, len(c.RetiredSpellings))
	for i := range c.RetiredSpellings {
		spelling := &c.RetiredSpellings[i]
		var head textbuf.Buffer
		head.Str("command ").Quoted(declaredEcho(c.Name)).Str(" retired-spellings ").Quoted(declaredEcho(spelling.Pattern))
		if err := retiredText("why", spelling.Why); err != nil {
			return errors.New(head.Str(": ").Str(err.Error()).String())
		}
		if err := retiredText("replacement", spelling.Replacement); err != nil {
			return errors.New(head.Str(": ").Str(err.Error()).String())
		}
		form, err := ParseRetiredSpelling(spelling.Pattern, spelling.Replacement)
		if err != nil {
			return errors.New(head.Str(": ").Str(err.Error()).String())
		}
		if earlier, twice := shapes[form.Shape]; twice {
			return errors.New(head.Str(" has the shape ").Quoted(form.Shape).Str(" of ").Quoted(declaredEcho(earlier)).
				Str("; two patterns of one shape cannot be told apart").String())
		}
		shapes[form.Shape] = spelling.Pattern
		for _, word := range form.Words {
			if word.Kind != PatternWordPlaceholder {
				continue
			}
			if !limit.keys[word.Key] {
				return errors.New(head.Str(": placeholder <").Str(word.Text).Str("> is bound to key ").Str(word.Key).
					Str(", which the command's | limit operation does not declare").String())
			}
			if limit.kinds[word.Key] == "" {
				return errors.New(head.Str(": placeholder <").Str(word.Text).Str("> is bound to key ").Str(word.Key).
					Str(", which declares no value kind in key-values").String())
			}
		}
	}
	return nil
}

// retiredText judges one why sentence or replacement line: present, bounded and
// on one line.
func retiredText(member, text string) error {
	if strings.TrimSpace(text) == "" {
		return errors.New(member + " is empty")
	}
	if len(text) > retiredTextLenMax {
		return errors.New(member + " is longer than 256 bytes")
	}
	if !oneLineText(text) {
		return errors.New(member + " holds a control character")
	}
	return nil
}

// declaredPath is the one spelling a declared command path is compared under.
func declaredPath(path string) string {
	return strings.ToLower(strings.Join(strings.Fields(path), " "))
}

// validDeclaredToken reports whether token is a lowercase token
// [a-z][a-z0-9-]* of 1 to lenMax bytes.
func validDeclaredToken(token string, lenMax int) bool {
	if token == "" {
		return false
	}
	if len(token) > lenMax {
		return false
	}
	for i := range len(token) {
		ch := token[i]
		if ch >= 'a' && ch <= 'z' {
			continue
		}
		if i > 0 && ch >= '0' && ch <= '9' {
			continue
		}
		if i > 0 && ch == '-' {
			continue
		}
		return false
	}
	return true
}

// oneLineText reports whether text holds no control character.
func oneLineText(text string) bool {
	for _, r := range text {
		if r < 0x20 {
			return false
		}
		if r == 0x7f {
			return false
		}
	}
	return true
}

// declaredEcho bounds a declared value quoted back in a refusal, so a plugin
// cannot write an unbounded string into the daemon log.
func declaredEcho(value string) string {
	if len(value) <= declaredEchoMax {
		return value
	}
	return value[:declaredEchoMax] + "..."
}
