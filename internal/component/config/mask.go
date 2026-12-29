// Design: docs/architecture/ssh/fixit-bcrypt-hash-credential.md -- mask secret leaves on display
// Related: password_hash.go -- CheckBcryptLeaves walk pattern; joinDotPath
// Related: schema.go -- SecretDataPlaceholder, LeafNode.Bcrypt, SensitiveKeys

package config

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
)

// LeafHoldsSecret reports whether the schema marks this leaf as holding a
// secret. It is the ONE answer to that question. Every display mask and every
// write guard reads it, so the two halves of the placeholder pair cannot
// disagree: a path that renders SecretDataPlaceholder is always paired with a
// path that refuses to store it.
//
// YANG marks a leaf ze:sensitive (a password or a key, $9$-encoded on disk and
// decoded into the tree by the parser) or ze:bcrypt (a one-way hash). Both hold
// a secret. A nil node holds none, because nothing was resolved.
//
// ze:ephemeral is NOT read here. That extension answers "is this value
// persisted", not "is this value a secret". A leaf that holds a cleartext
// secret says so with ze:sensitive, plaintext-password included.
func LeafHoldsSecret(leaf *LeafNode) bool {
	return leaf != nil && (leaf.Sensitive || leaf.Bcrypt)
}

// leafHidesLine reports whether a record of a typed line, or a refusal, hides
// everything written at this leaf: a secret, or a template, whose text can hold
// secrets and can be too wrong for MaskTemplateSource to find them.
func leafHidesLine(leaf *LeafNode) bool {
	return leaf != nil && (leaf.ConfigTemplate || LeafHoldsSecret(leaf))
}

// secretAtPath reports whether the schema marks the leaf named by a path of CLI
// tokens as one whose value is hidden whole. It is the path-shaped reading of
// leafHidesLine, for the command that holds an operator's path and value and no
// tree at all.
//
// It FAILS CLOSED on the two answers it cannot give. A nil schema resolves
// nothing, and a path that names no node resolves nothing, so neither can be
// told from a path that resolves to a credential. Editor.DisplayTreeAtPath
// failed OPEN in that same position and published the tree it was asked to
// mask, which is the fourth time this defect class reopened.
//
// A node that is not a LeafNode answers false, and that is the SCHEMA
// answering rather than a failure: ze:sensitive, ze:bcrypt and
// ze:config-template are fields of LeafNode, so no other node kind can carry
// the marking, and maskWalk makes the same judgement over a tree. A leaf-list
// that could hold a secret would need the marking on its own node kind first,
// and this function then has to read it.
func secretAtPath(schema *Schema, path []string) bool {
	node := schema.LookupTokenPath(path)
	if node == nil {
		return true
	}
	leaf, isLeaf := node.(*LeafNode)
	if !isLeaf {
		return false
	}
	return leafHidesLine(leaf)
}

// DisplayValueAtPath answers the text a command may echo back for the value the
// operator supplied at path. A secret reads as SecretDataPlaceholder, and a
// template reads with only its secrets hidden (MaskTemplateSource).
//
// This is the shape no tree mask fits. MaskSecrets, MaskSecretsInPlace and
// Editor.DisplayTreeAtPath each clean a tree, and an acknowledgement is written
// from the operator's own tokens before any tree is read: `set %s %s` in
// cmdSetImpl, the status line of the SSH CLI's set, the dry-run line, the
// resume offer of the session editor and the answer of its `resume session`.
//
// An empty value stays empty, so an unset leaf echoes no placeholder.
func DisplayValueAtPath(schema *Schema, path []string, value string) string {
	if leaf, isLeaf := schema.LookupTokenPath(path).(*LeafNode); isLeaf && leaf.ConfigTemplate {
		return MaskTemplateSource(value, schema, DisplayStrip)
	}
	if value == "" || !secretAtPath(schema, path) {
		return value
	}

	return SecretDataPlaceholder
}

// DisplayCommand masks configuration assignments using the same schema as
// DisplayValueAtPath. It recognizes set, config set and ze config set, the same
// three forms of delete, and their peer-scoped display forms
// (configStatement.display). The config forms may carry a config-file argument
// before the tree path. Unknown paths and unavailable schemas fail closed.
// Only a display copy is changed; execution retains the original arguments.
func DisplayCommand(input string) string {
	return DisplayCommandAtPath(input, nil)
}

// DisplayCommandAtPath masks an editor command at its relative configuration
// address. Leading top/run words reset that address without changing the text
// the operator recalls. Unknown addresses retain DisplayCommand's closed mask.
//
// A line that starts with another command and holds a set or delete word is read
// by maskStatedSecrets. Without that word, or with a misspelled one (`sett`),
// only redact.Command masks the line, so a secret after a path is shown.
func DisplayCommandAtPath(input string, contextPath []string) string {
	if _, isConfig := parseConfigStatementPrefix(input, contextPath); !isConfig && !holdsStatementVerb(input) {
		// Other commands never consult the YANG schema; avoid acquiring the
		// global DefaultLoader lock and cloning plugin registrations on every
		// operational RPC dispatched through command accounting.
		return redact.Command(input)
	}
	schema, err := YANGSchema()
	if err != nil {
		// An unavailable schema is deliberately passed to the closed mask;
		// operational commands still use the credential-keyword producer.
		schema = nil
	}
	return DisplayCommandWithSchema(input, contextPath, schema)
}

// DisplayCommandWithSchema uses the owning editor's schema rather than the
// process-wide schema. A nil schema masks configuration assignments closed.
func DisplayCommandWithSchema(input string, contextPath []string, schema *Schema) string {
	statement, isConfig := parseConfigStatementPrefix(input, contextPath)
	if isConfig {
		return statement.display(input, schema)
	}
	holdsVerb := holdsStatementVerb(input)
	if schema != nil {
		// Without a verb no one-line entry is stated: in `show ... user alice | json`
		// the word after the key is no value, and recall must keep it.
		return maskStatedSecrets(input, contextPath, schema, holdsVerb)
	}
	if holdsVerb {
		return redact.Placeholder
	}
	return redact.Command(input)
}

// The two verbs a configuration statement starts with.
// enumeration: exempt (these are the two words the configuration grammar starts a statement with, chosen here so its secret is masked, not the CLI verb vocabulary)
const (
	verbSet    = "set"
	verbDelete = "delete"
)

// holdsStatementVerb reports whether set or delete is a word of input, wherever
// it stands: after another command, a line break or a quote.
func holdsStatementVerb(input string) bool {
	for word := range strings.FieldsFuncSeq(input, func(r rune) bool {
		return r >= utf8.RuneSelf || !isNameByte(byte(r))
	}) {
		switch strings.ToLower(word) {
		case verbSet, verbDelete:
			return true
		}
	}
	return false
}

// configStatement is a set or delete line read up to its verb.
type configStatement struct {
	tokens      *tokenizer // stands after the verb
	contextPath []string   // the editor address the path is relative to
	hasFile     bool       // a config form, whose path a file argument may precede
	isDelete    bool
}

// display answers the statement as a record may hold it. It resolves the path
// word by word, and what follows the last word the schema answers for decides:
//
//   - After a leaf that leafHidesLine names, everything is masked. A delete needs no
//     value, so one that ends on the leaf is shown whole.
//   - After any other leaf, its one value is shown. The rest of the line belongs
//     to no path, so it is masked unless harmlessTail accepts it.
//   - A path that ends on a container or a list entry is shown: secretAtPath
//     says why such a node holds no secret. A block, a line break or a comment
//     after it is masked.
//   - A path the schema does not resolve is masked closed, the positional values
//     of a one-line list entry included.
//
// The bare delete verb also starts operational commands (`delete bgp peer`),
// which no config path describes. An unresolved one is masked after an entry
// that holds a secret leaf, and is otherwise shown.
//
// maskStatedSecrets reads every text shown here, so a secret inside a value or
// an operational command is still found by the names before it.
func (s configStatement) display(input string, schema *Schema) string {
	if !s.tokens.readWhole() {
		return redact.Placeholder // a comment before the verb is text of any kind
	}
	verbEnd := s.tokens.pos
	closed := input[:verbEnd] + " " + redact.Placeholder
	if schema == nil {
		return closed
	}
	if strings.TrimSpace(input[verbEnd:]) == "" {
		return input
	}
	show := func(text string) string {
		return maskStatedSecrets(text, s.contextPath, schema, true)
	}
	hideAfter := func(end int) string {
		return strings.TrimSuffix(show(input[:end]), " "+redact.Placeholder) + " " + redact.Placeholder
	}

	node, end, resolved := s.resolvePath(schema)
	bareDelete := s.isDelete && !s.hasFile
	if node == nil && bareDelete {
		return show(input)
	}
	if !s.tokens.readWhole() {
		return closed
	}
	if leaf, isLeaf := node.(*LeafNode); isLeaf && leafHidesLine(leaf) {
		if s.isDelete && strings.TrimSpace(input[end:]) == "" {
			return input
		}
		// RFC 8907 Section 10.5.1: "TACACS+ servers and clients MUST
		// treat shared secrets as sensitive data to be managed securely,
		// as would be expected for other sensitive data such as identity
		// credential information."
		return hideAfter(end)
	}
	if _, hasChildren := node.(ChildProvider); node != nil && !hasChildren {
		end = valueEnd(s.tokens, end)
	}
	if s.harmlessTail(input[end:]) {
		return show(input[:end]) + input[end:] // a flag is no field of a one-line entry
	}
	switch {
	case resolved:
		return hideAfter(end)
	case !bareDelete:
		return closed
	case holdsSecretLeaf(node):
		return hideAfter(end)
	}
	return show(input)
}

// resolvePath reads the path words after the verb. It answers the node the
// longest resolved path names, nil when none does, and where that path ends.
// resolved is false when a word after it names nothing. It stops after a node
// with no children, whose next word is a value.
func (s configStatement) resolvePath(schema *Schema) (node Node, end int, resolved bool) {
	end = s.tokens.pos
	path := slices.Clone(s.contextPath)
	for {
		token := s.tokens.next()
		if token.kind != tokenWord && token.kind != tokenString {
			return node, end, resolved
		}
		path = append(path, token.value)
		found := schema.LookupTokenPath(path)
		if found == nil && s.hasFile && len(path) > 1 {
			found = schema.LookupTokenPath(path[1:])
		}
		resolved = found != nil
		if !resolved {
			continue
		}
		node, end = found, s.tokens.pos
		if _, hasChildren := node.(ChildProvider); !hasChildren {
			return node, end, resolved
		}
	}
}

// harmlessTail reports whether what follows a statement can hold no secret:
// nothing at all, or the flags of `config set` that take no value.
func (s configStatement) harmlessTail(tail string) bool {
	words := strings.Fields(strings.Trim(tail, " \t\r\n;"))
	if len(words) == 0 {
		return true
	}
	takesFlags := s.hasFile && !s.isDelete
	return takesFlags && !slices.ContainsFunc(words, func(word string) bool {
		return word != "--dry-run" && word != "--reload"
	})
}

// readWhole reports whether every byte the tokenizer passed is in a token as
// the operator meant it. A comment is in none, and a quote with no end swallows
// the rest of the line into one word, so neither can be shown.
func (t *tokenizer) readWhole() bool {
	return t.unterminated == nil && len(t.taken) == 0
}

// valueEnd answers where the one value after a leaf ends: a word, a quoted
// string or a bracketed list of them. It answers leafEnd when no value it can
// show follows.
func valueEnd(tokens *tokenizer, leafEnd int) int {
	first := tokens.next()
	switch first.kind {
	case tokenWord, tokenString:
	case tokenLBracket:
		member := tokens.next()
		for member.kind == tokenWord || member.kind == tokenString {
			member = tokens.next()
		}
		if member.kind != tokenRBracket {
			return leafEnd
		}
	case tokenEOF, tokenLBrace, tokenRBrace, tokenRBracket, tokenLParen, tokenRParen, tokenSemicolon:
		return leafEnd
	}
	if !tokens.readWhole() {
		return leafEnd
	}
	return tokens.pos
}

// holdsSecretLeaf reports whether a leaf that leafHidesLine names sits directly
// under node.
func holdsSecretLeaf(node Node) bool {
	parent, hasChildren := node.(ChildProvider)
	if !hasChildren {
		return false
	}
	return slices.ContainsFunc(parent.Children(), func(name string) bool {
		leaf, isLeaf := parent.Get(name).(*LeafNode)
		return isLeaf && leafHidesLine(leaf)
	})
}

// parseConfigStatementPrefix reads input up to its set or delete verb. The
// second return is false for any other command. A line break between two words
// reads as a space, so it cannot hide the verb.
func parseConfigStatementPrefix(input string, contextPath []string) (configStatement, bool) {
	tokens := newTokenizer(input)
	next := func() token {
		word := tokens.next()
		for word.kind == tokenSemicolon {
			word = tokens.next()
		}
		return word
	}
	first := next()
	for strings.EqualFold(first.value, "top") || strings.EqualFold(first.value, "run") {
		contextPath = nil
		first = next()
	}
	if strings.EqualFold(first.value, "peer") {
		first = next()
		// Typed accounting omits the selector value; command transcripts retain
		// it. Neither form may hide an assignment from schema-based masking.
		switch strings.ToLower(first.value) {
		case verbSet, verbDelete, "config", "ze":
		default:
			first = next()
		}
	}
	if strings.EqualFold(first.value, "ze") {
		first = next()
	}
	hasFile := false
	if strings.EqualFold(first.value, "config") {
		hasFile = true
		contextPath = nil
		first = next()
	}
	isDelete := strings.EqualFold(first.value, verbDelete)
	if !isDelete && !strings.EqualFold(first.value, "set") {
		return configStatement{}, false
	}
	return configStatement{tokens: tokens, contextPath: contextPath, hasFile: hasFile, isDelete: isDelete}, true
}

// DisplayText masks the config secrets stated inside free text: an AI prompt,
// a tool line, any text that can hold a statement without being one.
// maskStatedSecrets is the walk, and it also reads each statement DisplayCommand
// shows.
//
// It cannot see a secret whose place the text does not state:
//
//   - a value described in prose, or put before the name of its leaf;
//   - a leaf named without its parents, or below a misspelled one;
//   - a schema name that holds a dot, because a dot separates two words;
//   - a name glued to other letters, as in the `\nkey` of an escaped string;
//   - the values of a one-line list entry with no space between them;
//   - the rest of a one-line list entry after a value spelled like one of the
//     list's own leaves, which reads as an entry that names its leaves.
//
// An unavailable schema answers a bare placeholder.
func DisplayText(text string) string {
	if strings.TrimSpace(text) == "" {
		return text
	}
	schema, err := YANGSchema()
	if err != nil {
		return redact.Placeholder
	}
	return displayTextWithSchema(text, schema)
}

func displayTextWithSchema(text string, schema *Schema) string {
	return maskStatedSecrets(text, nil, schema, true)
}

// maskStatedSecrets hides everything after the first secret a config path
// inside text introduces. Nothing marks where a secret ends in free text, so
// the rest goes with it. redact.Command masks what is left. contextPath is the
// editor address the text is relative to. byPosition also finds the secret a
// one-line list entry gives without its name.
func maskStatedSecrets(text string, contextPath []string, schema *Schema, byPosition bool) string {
	cut, found := statedSecretStart(text, contextPath, schema, byPosition)
	if !found {
		return redact.Command(text)
	}
	if strings.TrimSpace(text[cut:]) == "" {
		return redact.Command(text) // it names the leaf and gives no value
	}
	return redact.Command(text[:cut]) + " " + redact.Placeholder
}

// openNode is a schema node the text has named.
type openNode struct {
	node ChildProvider
	// rowSecret is the field of a one-line entry of this list that holds a
	// secret (rowSecretField), 0 when none does.
	rowSecret int
	fields    int  // fields of the entry read so far, its key included
	named     bool // the entry names its leaves, so its fields do not count
	depth     int  // braces open since the `{` after the list name; entries stand at 1
}

// statedSecretStart answers where the words that introduce a secret end. It
// reads each word as the possible child of every node the text named before it,
// the schema root included, and never closes one. The leaves after an address
// or a `}` are therefore still read, in whatever order and nesting the text
// gives them, and a word that names nothing (a list key, a value, prose) is
// passed over. A stated path can hide more than its secret, never less.
//
// Three things introduce a secret: the name of a leaf leafHidesLine names,
// the position of that leaf in a one-line list entry, and a credential keyword
// of redact.Command joined to its value by `=` or `:`, which redact.Command
// reads as one word.
//
// The first word after a list name is the key, whatever it spells. A leaf name
// alone in a later field says the entry names its leaves, and stops the count
// until the entry ends. A list named again starts a second count beside the
// first, because the name can be a value of the entry in progress.
func statedSecretStart(text string, contextPath []string, schema *Schema, byPosition bool) (end int, found bool) {
	open := []openNode{{node: schema}}
	for i := range contextPath {
		if node, hasChildren := schema.LookupTokenPath(contextPath[:i+1]).(ChildProvider); hasChildren {
			open = append(open, openNode{node: node})
		}
	}
	previousEnd := 0
	for _, word := range statedWords(text) {
		if word.assigned && redact.IsCredentialKeyword(word.name) {
			return word.end, true
		}
		if word.name != "" && endsField(word.name[0]) {
			for i := range open {
				open[i].readSeparator(word.name)
			}
			continue
		}
		var named []ChildProvider // opened after the loop, so none reads its own name
		for i := range open {
			child := open[i].node.Get(word.name)
			if leaf, isLeaf := child.(*LeafNode); isLeaf && leafHidesLine(leaf) {
				return word.end, true
			}
			if node, hasChildren := child.(ChildProvider); hasChildren {
				named = append(named, node)
			}
			if !byPosition {
				continue
			}
			if open[i].readField(word, child != nil) {
				return previousEnd, true
			}
		}
		for _, node := range named {
			open = openStated(open, node)
		}
		previousEnd = word.end
	}
	return 0, false
}

// readField counts word in the entry in progress and reports whether it is the
// field that holds a secret. isChild says word is the name of a child.
func (n *openNode) readField(word statedWord, isChild bool) bool {
	if n.rowSecret == 0 {
		return false
	}
	if n.named {
		return false
	}
	if n.fields > 0 {
		if isChild && word.fillsField {
			n.named = true
			return false
		}
		if !word.startsField {
			return false
		}
	}
	n.fields++
	return n.fields == n.rowSecret
}

// readSeparator follows the block of entries a `{` after the list name opens.
// An entry of that block ends at a `;`, a line break or its own `}`, and the
// count starts again there when the entry had named its leaves. A count in
// progress goes on, which only hides a later field sooner.
func (n *openNode) readSeparator(separator string) {
	switch separator {
	case "{":
		if n.depth > 0 || n.fields == 0 {
			n.depth++
		}
		return
	case "}":
		n.depth = max(n.depth-1, 0)
	}
	if n.named && n.depth == 1 {
		n.named, n.fields = false, 0
	}
}

// openStated adds node to open. A count in progress is kept beside the new one,
// and a stopped one is started again. A list holds at most rowSecret counts: more
// would stand at a field another already reached, and the text sets their number.
func openStated(open []openNode, node ChildProvider) []openNode {
	counts := 0
	for i := range open {
		if open[i].node != node {
			continue
		}
		if open[i].named {
			open[i].named, open[i].fields = false, 0
		}
		if open[i].fields == 0 {
			return open
		}
		counts++
		if counts == open[i].rowSecret {
			return open
		}
	}
	return append(open, openNode{node: node, rowSecret: rowSecretField(node)})
}

// rowSecretField answers which field after a list name holds a secret when the
// entry is written on one line: the key is field 1, and the leaves follow in
// schema order (parseListInlineEntry). It answers 0 when none does. A child
// with children of its own ends the leaves a one-line entry can reach.
func rowSecretField(node ChildProvider) int {
	list, isList := node.(*ListNode)
	// refuse-by-default: guards statedSecretStart -- only a list has one-line entries, and 0 turns its field count off.
	if !isList {
		return 0
	}
	for i, name := range list.Children() {
		child := list.Get(name)
		if _, hasChildren := child.(ChildProvider); hasChildren {
			return 0
		}
		if leaf, isLeaf := child.(*LeafNode); isLeaf && leafHidesLine(leaf) {
			return i + 2
		}
	}
	return 0
}

// statedWord is one word of free text as a config path element.
type statedWord struct {
	name        string // lower case; empty for a field no schema name can spell; `{`, `}`, `;` or a line break for itself
	end         int    // where the word ends in the text, a closing quote included
	startsField bool   // the first word of its field (endsField)
	fillsField  bool   // the only word of its field, quotes aside
	assigned    bool   // `=` or `:` follows it
}

// statedWords splits text on every byte a schema name does not hold, so
// `key=x`, `a/b`, `a.b`, `"a":{"b":1}` and `KEY:` all name what the operator
// meant. The parts of an address name nothing, so splitting one is harmless.
// A field with no such name (`""`, a word in another script) is one empty word,
// so the fields of a one-line entry still count right.
func statedWords(text string) []statedWord {
	var words []statedWord
	startsField := true
	for i := 0; i < len(text); {
		if endsField(text[i]) {
			if strings.IndexByte("{};\n", text[i]) >= 0 {
				words = append(words, statedWord{name: text[i : i+1], end: i + 1})
			}
			startsField = true
			i++
			continue
		}
		if !isNameByte(text[i]) {
			next := i
			for next < len(text) && !endsField(text[next]) && !isNameByte(text[next]) {
				next++
			}
			if startsField && (next == len(text) || endsField(text[next])) {
				words = append(words, statedWord{end: next, startsField: true})
			}
			i = next
			continue
		}
		start := i
		for i < len(text) && isNameByte(text[i]) {
			i++
		}
		name := strings.ToLower(strings.Trim(text[start:i], "-_")) // `--key` names key
		for i < len(text) && strings.IndexByte("\"'`", text[i]) >= 0 {
			i++
		}
		after := strings.TrimLeft(text[i:], " \t")
		words = append(words, statedWord{
			name:        name,
			end:         i,
			startsField: startsField,
			fillsField:  startsField && (i == len(text) || endsField(text[i])),
			assigned:    strings.HasPrefix(after, "=") || strings.HasPrefix(after, ":"),
		})
		startsField = false
	}
	return words
}

// endsField reports whether c separates two fields of a one-line list entry:
// white space, or the punctuation that is no value by itself.
func endsField(c byte) bool {
	switch c {
	case '{', '}', ';', '|':
		return true
	}
	return c <= ' '
}

func isNameByte(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	return c == '-' || c == '_'
}

// DisplayMessageAtPath answers the refusal text a command may publish about the
// value it rejected at path. It is DisplayValueAtPath for the other shape a
// value reaches a terminal in: inside a sentence.
//
// A refusal names what it refused. A type refusal (ValidateValue writes
// `invalid uint16: %q`) carries the credential the operator just typed; the
// schema's value refusal masks its own value where it is built.
func DisplayMessageAtPath(schema *Schema, path []string, message, value string) string {
	if !secretAtPath(schema, path) {
		return message
	}

	return MaskSecretInMessage(message, value)
}

// MaskSecretInMessage removes value from message, wherever the message wrote
// it. The caller has already decided that value is a secret.
//
// Replacement rather than truncation keeps the rest of the sentence, so the
// operator still reads which rule the value broke.
func MaskSecretInMessage(message, value string) string {
	if value == "" {
		return message
	}

	masked := strings.ReplaceAll(message, value, SecretDataPlaceholder)

	// A message built with %q carries the ESCAPED value, so a secret holding a
	// quote, a backslash or a control character survives the replacement above:
	// `pa"ss` is written `"pa\"ss"` and the raw text appears nowhere in it.
	// strconv.Quote produces exactly what %q wrote, and the outer quotes belong
	// to the message rather than to the value, so only what sits between them is
	// replaced. A guard that covers the easy values and not the awkward ones
	// publishes the credential precisely when it is least guessable.
	if quoted := strconv.Quote(value); len(quoted) > 2 {
		masked = strings.ReplaceAll(masked, quoted[1:len(quoted)-1], SecretDataPlaceholder)
	}

	// A fix line writes the value in the quoting of the configuration, which
	// escapes fewer characters than %q. The quotes go with the value.
	return strings.ReplaceAll(masked, QuoteIfNeeded(value), SecretDataPlaceholder)
}

// SecretKeys answers the NAME of every leaf the schema marks as holding a
// secret. It reads LeafHoldsSecret, so it names what MaskSecrets hides whole. A
// template is not among them: a surface that masks by name also asks
// MaskTemplateSources, because another leaf can have the name of a template leaf.
//
// A caller that masks a TREE walks the schema beside it and needs no name set.
// This is for map-shaped data whose paths no longer address a schema node:
// ResolveBGPTree flattens group and peer inheritance, so `peer/edge1/...` in the
// resolved map has no node at that path. `ze config diff` and `ze config dump`
// both read a name there.
//
// Nil-safe: returns an empty set when schema is nil.
func SecretKeys(schema *Schema) map[string]bool {
	keys := make(map[string]bool)
	if schema == nil {
		return keys
	}
	collectLeafNames(schema.root, LeafHoldsSecret, keys)
	return keys
}

// leafIsBcrypt reports whether the leaf holds a one-way hash. It is the narrow
// predicate MaskBcrypt keeps, and the comment on that function says why.
func leafIsBcrypt(leaf *LeafNode) bool {
	return leaf != nil && leaf.Bcrypt
}

// MaskBcrypt returns a deep clone of tree in which every ze:bcrypt leaf holding
// a non-empty value is replaced with SecretDataPlaceholder. The input tree is
// never modified, so the caller's live/committed tree keeps the real hash.
//
// It masks the bcrypt half alone, and MaskSecrets is what a display path
// usually wants. A bcrypt hash has no other display form: $9$ is reversible
// and the parser refuses it on a bcrypt leaf. A ze:sensitive value does have
// one, and `ze config dump` writes it as $9$ so the dump reloads. That dump
// calls this function first, so widening it here would replace an encoded
// secret with the placeholder and break the round trip.
//
// templates is the mode for the secrets inside a template (MaskTemplateSource).
// An omitted templates argument defaults to DisplayEncode. The caller MUST
// pass the mode of its display, and MUST NOT mask a template a second time: a
// placeholder can break the length or the pattern of a leaf, and a template
// that no longer parses is hidden whole.
//
// The persistence serializers must run against the original unmasked tree, so
// the on-disk config keeps the real hash.
//
// Nil-safe: returns tree unchanged when tree or schema is nil.
func MaskBcrypt(tree *Tree, schema *Schema, templates ...DisplayMode) *Tree {
	mode := DisplayEncode
	if len(templates) > 0 {
		mode = templates[0]
	}
	return maskClone(tree, schema, leafIsBcrypt, mode)
}

// MaskSecretsInPlace is MaskSecrets over a tree the caller already owns, with no
// second clone. Use it only when that tree is private and feeds a display
// serializer. A caller holding the live or committed tree must use MaskSecrets,
// so the stored value survives.
//
// It reads the same predicate as MaskSecrets. A narrower in-place mask beside a
// wider cloning one is two answers to one question, and the display path that
// picks the narrower one publishes what its sibling hides.
//
// Nil-safe: does nothing when tree or schema is nil.
func MaskSecretsInPlace(tree *Tree, schema *Schema) {
	if tree == nil || schema == nil {
		return
	}
	maskWalk(tree, schema.root, LeafHoldsSecret)
	MaskTemplateSources(tree, schema, DisplayStrip)
}

// MaskSecrets returns a deep clone of tree in which every secret leaf holding a
// non-empty value reads as SecretDataPlaceholder, and every template reads with
// its secrets hidden (MaskTemplateSource). The input tree is never
// modified, so the caller's working tree keeps the real value. A pending
// plaintext bcrypt input displays under its canonical credential name.
//
// Use it on any path that renders a whole tree or serializes one for display.
// An empty value stays empty, so an unset secret renders no placeholder and the
// field reads as unconfigured.
//
// Nil-safe: returns tree unchanged when tree or schema is nil.
func MaskSecrets(tree *Tree, schema *Schema) *Tree {
	return maskClone(tree, schema, LeafHoldsSecret, DisplayStrip)
}

func maskClone(tree *Tree, schema *Schema, holdsSecret func(*LeafNode) bool, templates DisplayMode) *Tree {
	if tree == nil || schema == nil {
		return tree
	}
	clone := tree.Clone()
	maskWalk(clone, schema.root, holdsSecret)
	MaskTemplateSources(clone, schema, templates)
	return clone
}

// walkLeaves calls visit for each leaf the schema declares in a block that tree
// holds, set or not. holder is the tree of that block, and path is the dotted
// path of the leaf from node. It descends the node kinds maskWalk descends. The
// recursion is bounded by the depth of the schema.
func walkLeaves(tree *Tree, node Node, prefix string, visit func(holder *Tree, name, path string, leaf *LeafNode)) {
	parent, hasChildren := node.(ChildProvider)
	if !hasChildren {
		return
	}
	for _, name := range parent.Children() {
		path := joinDotPath(prefix, name)
		switch child := parent.Get(name).(type) {
		case *LeafNode:
			visit(tree, name, path, child)
		case *ContainerNode, *FlexNode:
			if sub := tree.GetContainer(name); sub != nil {
				walkLeaves(sub, child, path, visit)
			}
		case *ListNode, *InlineListNode:
			for key, entry := range tree.GetList(name) {
				walkLeaves(entry, child, joinDotPath(path, key), visit)
			}
		}
	}
}

// bcryptDisplayPair identifies the two schema leaves that display as one credential.
func bcryptDisplayPair(parent ChildProvider, name string, leaf *LeafNode) (canonical, input string) {
	if leaf.Ephemeral {
		target, prefixed := strings.CutPrefix(name, plaintextPrefix)
		if prefixed {
			if hash, ok := parent.Get(target).(*LeafNode); ok && hash.Bcrypt {
				return target, name
			}
		}
	}
	if leaf.Bcrypt {
		sibling := plaintextPrefix + name
		if plain, ok := parent.Get(sibling).(*LeafNode); ok && plain.Ephemeral {
			return name, sibling
		}
	}
	return name, ""
}

// maskWalk replaces the value of every leaf holdsSecret accepts. It descends
// each node kind that can carry an addressable leaf value: a container, a flex
// node, a list and an inline list. A kind missing from that set leaves the
// secrets under it in the clear, which is what the ze:bcrypt walk did to a flex
// node before this function was one walk.
func maskWalk(tree *Tree, node Node, holdsSecret func(*LeafNode) bool) {
	cp, ok := node.(ChildProvider)
	if !ok {
		return
	}
	for _, childName := range cp.Children() {
		child := cp.Get(childName)
		if leaf, ok := child.(*LeafNode); ok {
			if !holdsSecret(leaf) {
				continue
			}
			if leaf.Ephemeral {
				canonical, input := bcryptDisplayPair(cp, childName, leaf)
				if input != "" {
					source, value := effectiveSecret(tree, canonical, input)
					if value != "" {
						tree.SetLeafInactive(canonical, tree.IsLeafInactive(source))
						tree.Set(canonical, SecretDataPlaceholder)
					}
					tree.removeValue(input)
					continue
				}
			}
			if val, present := tree.Get(childName); present && val != "" {
				tree.Set(childName, SecretDataPlaceholder)
			}
			continue
		}
		switch n := child.(type) {
		case *ContainerNode:
			if sub := tree.GetContainer(childName); sub != nil {
				maskWalk(sub, n, holdsSecret)
			}
		case *FlexNode:
			if sub := tree.GetContainer(childName); sub != nil {
				maskWalk(sub, n, holdsSecret)
			}
		case *ListNode:
			for _, entry := range tree.GetList(childName) {
				maskWalk(entry, n, holdsSecret)
			}
		case *InlineListNode:
			for _, entry := range tree.GetList(childName) {
				maskWalk(entry, n, holdsSecret)
			}
		}
	}
}

// ChangedSecretPaths reports the dotted path of every secret leaf whose value
// differs between base and work, when both sides hold a value. A display path
// uses it to say that a secret changed. It publishes neither side.
//
// A mask gives both sides the same SecretDataPlaceholder, so a diff of two
// masked texts reads as no change at all. That is the hole this closes: the
// operator must learn that the leaf moved, and neither value.
//
// A leaf that holds a value on one side alone is NOT reported. The masked text
// already carries that line as an addition or a removal.
//
// The answer is sorted, because a list projects to a map.
//
// A template is reported when its two texts differ in a secret that the display
// hides (templateSecretChanged).
//
// Nil-safe: returns nil when a tree or the schema is nil.
func ChangedSecretPaths(base, work *Tree, schema *Schema) []string {
	if schema == nil {
		return nil
	}
	return ChangedSecretPathsSubtree(base, work, schema, schema.root)
}

// ChangedSecretPathsSubtree is ChangedSecretPaths under one schema node, for a
// caller that already walked to a subtree. The paths it returns are relative to
// node. schema is the whole schema, which reads the text of a template.
func ChangedSecretPathsSubtree(base, work *Tree, schema *Schema, node Node) []string {
	if base == nil || work == nil || node == nil {
		return nil
	}
	var changed []string
	changedSecretWalk(base, work, schema, node, "", &changed)
	slices.Sort(changed)
	return changed
}

// changedSecretWalk descends the two trees together and keeps the paths where
// they disagree. It walks the same node kinds as maskWalk, so a secret the mask
// hides cannot fall outside the report that names it.
func changedSecretWalk(base, work *Tree, schema *Schema, node Node, prefix string, changed *[]string) {
	cp, ok := node.(ChildProvider)
	if !ok {
		return
	}
	for _, childName := range cp.Children() {
		child := cp.Get(childName)
		path := joinDotPath(prefix, childName)
		if leaf, ok := child.(*LeafNode); ok {
			if !LeafHoldsSecret(leaf) {
				if leaf.ConfigTemplate {
					baseText, _ := base.Get(childName) // empty on a side that does not set it
					workText, _ := work.Get(childName)
					if templateSecretChanged(baseText, workText, schema) {
						*changed = append(*changed, path)
					}
				}
				continue
			}
			canonical, input := bcryptDisplayPair(cp, childName, leaf)
			if canonical != childName {
				continue
			}
			baseKey, baseValue := effectiveSecret(base, canonical, input)
			workKey, workValue := effectiveSecret(work, canonical, input)
			if baseValue != "" && workValue != "" && (baseKey != workKey || baseValue != workValue) {
				*changed = append(*changed, path)
			}
			continue
		}
		switch child.(type) {
		case *ContainerNode, *FlexNode:
			baseSub, workSub := base.GetContainer(childName), work.GetContainer(childName)
			if baseSub != nil && workSub != nil {
				changedSecretWalk(baseSub, workSub, schema, child, path, changed)
			}
		case *ListNode, *InlineListNode:
			workEntries := work.GetList(childName)
			for key, baseEntry := range base.GetList(childName) {
				if workEntry := workEntries[key]; workEntry != nil {
					changedSecretWalk(baseEntry, workEntry, schema, child, joinDotPath(path, key), changed)
				}
			}
		}
	}
}

// An active plaintext replacement takes precedence over a hash. A deactivated
// input can supply the displayed value only if there is no active hash.
func effectiveSecret(tree *Tree, canonical, input string) (key, value string) {
	hash, _ := tree.Get(canonical)
	if input != "" {
		pending, _ := tree.Get(input)
		if pending != "" && (hash == "" || tree.IsLeafInactive(canonical) || !tree.IsLeafInactive(input)) {
			return input, pending
		}
	}
	return canonical, hash
}

// RejectMaskedSecretLeaves returns an error if any secret leaf in tree holds
// exactly SecretDataPlaceholder or redact.Placeholder, the values tree and
// command display masks emit. It is a
// fail-closed guard for the commit, load and upload/validate entry points: a
// masked `show config` (or a `ze config dump --strip` artifact) pasted back into
// a commit would otherwise clobber the stored secret with the placeholder.
// Rejecting (rather than silently resolving the placeholder to the committed
// value) keeps the behavior explicit and the error recoverable via the
// edit-authorized raw download or plaintext-<name>.
//
// It reads LeafHoldsSecret, so it refuses the placeholder wherever a display
// path can emit one. The read half and the write half MUST answer one
// predicate: a guard narrower than the mask beside it turns the mask into a way
// to destroy what it protects.
//
// Nil-safe: returns nil when tree or schema is nil.
func RejectMaskedSecretLeaves(tree *Tree, schema *Schema) error {
	if tree == nil || schema == nil {
		return nil
	}
	var masked []string
	walkLeaves(tree, schema.root, "", func(holder *Tree, name, path string, leaf *LeafNode) {
		if !LeafHoldsSecret(leaf) {
			return
		}
		value, _ := holder.Get(name) // a leaf that is not set holds no placeholder
		switch value {
		case SecretDataPlaceholder, redact.Placeholder:
			masked = append(masked, path)
		}
	})
	if len(masked) == 0 {
		return nil
	}
	return opererr.New(
		fmt.Sprintf("config leaf %s holds a display placeholder (%q or %q).",
			strings.Join(masked, ", "), SecretDataPlaceholder, redact.Placeholder),
		"The value was masked for display and cannot be used. Restore the real value from the edit-authorized raw config download. For a login password, use plaintext-password or 'ze passwd'.",
		"set <secret-leaf-path> <real-value>",
	)
}

// RejectMaskedEdit is the whole masked-secret guard, for each place that accepts
// an edit: RejectMaskedSecretLeaves and RejectMaskedTemplateSources. The caller
// MUST give it the candidate before deactivated blocks are pruned, because a
// commit writes them to the file too. A load asks the first one only.
func RejectMaskedEdit(tree *Tree, schema *Schema) error {
	if err := RejectMaskedSecretLeaves(tree, schema); err != nil {
		return err
	}
	return RejectMaskedTemplateSources(tree, schema)
}
