// Design: docs/architecture/api/commands.md -- where the dispatcher writes a command's values in the line it authorizes
// Related: authz.go -- unknownMatchEntries, which asks whether a profile entry can match a command

package infra

import (
	"regexp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// formWord is one word of the line a command is authorized as.
type formWord struct {
	// keyword is the word itself, in lower case, and empty for a value.
	keyword string
	// leaf is the name of the value's leaf, and empty for a word of the path.
	leaf string
	// placed is true for the value of a mandatory leaf. The dispatcher writes it
	// here before it authorizes the line (placeSelector and placePathValues,
	// internal/component/plugin/server/selector_keyword.go), so the line holds it
	// here and nowhere else. An optional value can stand here or after the command.
	placed bool
	// followers is, for a placed value, every word a command has after a value
	// written behind the same words: `pause`, `teardown` and the others for
	// `request peer <selector>`.
	followers map[string]bool
}

// commandForms answers, for each command of tree, the words its line begins with
// when it is authorized: the words of its path, with each value that stands
// between them. command.Usage says where each value stands.
func commandForms(tree *command.Node) [][]formWord {
	forms := appendCommandForms(nil, tree, nil)
	followers := make(map[string]map[string]bool)
	for _, form := range forms {
		for i := range form {
			if !form[i].placed {
				continue
			}
			var front strings.Builder
			for _, word := range form[:i] {
				front.WriteString(word.keyword)
				front.WriteByte(' ')
			}
			words := followers[front.String()]
			if words == nil {
				words = make(map[string]bool)
				followers[front.String()] = words
			}
			form[i].followers = words
			// A form ends with a word of the path, so one follows every value.
			words[form[i+1].keyword] = true
		}
	}
	return forms
}

// appendCommandForms appends the form of each command below node, whose words are
// path. The recursion follows the command tree this process built from its own
// modules; no operator chooses its depth.
func appendCommandForms(forms [][]formWord, node *command.Node, path []string) [][]formWord {
	for name, child := range node.Children {
		if child == nil {
			continue
		}
		childPath := append(slices.Clone(path), name)
		if child.WireMethod != "" {
			forms = append(forms, commandForm(childPath, child))
		}
		forms = appendCommandForms(forms, child, childPath)
	}
	return forms
}

// commandForm answers the form of the command node at path. It ends with the
// last word of the path: whatever follows is an argument, and every entry that
// holds the whole form reaches the command.
func commandForm(path []string, node *command.Node) []formWord {
	placed := make(map[string]bool, len(node.ArgDefs))
	for i := range node.ArgDefs {
		placed[node.ArgDefs[i].Name()] = node.ArgDefs[i].Mandatory()
	}
	form := make([]formWord, 0, len(path)+1)
	keywords := 0
	for _, token := range command.Usage(path, node) {
		if keywords == len(path) {
			break
		}
		if token.Kind == command.UsageKeyword {
			form = append(form, formWord{keyword: strings.ToLower(token.Text)})
			keywords++
			continue
		}
		form = append(form, formWord{leaf: token.Text, placed: placed[token.Text]})
	}
	return form
}

// unknownMatchEntry is one prefix entry of a profile that begins no line Ze is known
// to authorize, so the rule it states decides nothing.
type unknownMatchEntry struct {
	profile string
	section string
	number  uint32
	action  authz.Action
	match   string
	// form is the line of the command the entry names when it leaves out a value
	// that stands between the command's words: `request peer <selector> pause` for
	// an entry `request peer pause`. It is empty when the entry names none.
	form string
	// fix is what to write, or to run, to repair the entry.
	fix string
}

// newUnknownMatchEntry answers entry, which no form of forms is reached by, with the
// command it names and what repairs it.
func newUnknownMatchEntry(profile, section string, entry *authz.Entry, forms [][]formWord) unknownMatchEntry {
	unknown := unknownMatchEntry{profile: profile, section: section, number: entry.Number, action: entry.Action, match: entry.Match}
	words := authz.PrefixWords(strings.ToLower(entry.Match))
	for _, form := range forms {
		line, further, named := lineOfEntry(words, form)
		if !named {
			continue
		}
		text := lineText(line)
		// Commands that share the words of the entry can name the value
		// differently, and the tree is walked in no fixed order.
		if unknown.form != "" && unknown.form <= text {
			continue
		}
		unknown.form, unknown.fix = text, matchFix(line, entry.Action)
		if further {
			// The words after the command can hold the value left out, as in
			// `request config artifact set artifact <id>`, so no one expression
			// is the right one.
			unknown.fix = commandHelpFix(form)
		}
	}
	if unknown.form == "" {
		unknown.fix = unknownWordFix(words[0], forms)
	}
	return unknown
}

// refusal answers the problem the entry is, why it decides nothing, and its fix.
func (u *unknownMatchEntry) refusal() *opererr.Error {
	decides := " refuses nothing"
	if u.action == authz.Allow {
		decides = " grants nothing"
	}
	var problem, why textbuf.Buffer
	problem.Str("authorization entry ").Uint(uint64(u.number)).Str(" of profile ").Str(u.profile).Str(decides).
		Str(": no command line begins with ").Quoted(u.match)
	if u.form == "" {
		return opererr.New(problem.String(), "Ze knows no command that begins with these words", u.fix)
	}
	why.Str("the command is written ").Str(u.form).Str(", and Ze compares an entry with the value in that place")
	return opererr.New(problem.String(), why.String(), u.fix)
}

// writtenAsLine reports whether a command line can begin with a prefix entry
// written as match is. One that is not, or is empty, is compared with no line.
func writtenAsLine(match string) bool {
	line, readable := authz.LinePrefix(match)
	return readable && line == match
}

// lineOfEntry answers the words of the line a prefix entry names when it leaves out
// at least one value that stands between the words of the command form describes. A
// value the entry holds is answered as the word it is. named is false when the entry
// names another command, or leaves nothing out. further is true when the entry goes
// on past the words of the command.
func lineOfEntry(entry []string, form []formWord) (line []formWord, further, named bool) {
	at := 0
	for i := range form {
		if at == len(entry) {
			break
		}
		if form[i].keyword != "" {
			if entry[at] != form[i].keyword {
				return nil, false, false
			}
			line = append(line, form[i])
			at++
			continue
		}
		if entry[at] == "" {
			return nil, false, false
		}
		// A form ends with a word of the path, so one follows every value.
		if entry[at] != form[i+1].keyword {
			line = append(line, formWord{keyword: entry[at]})
			at++
			continue
		}
		if form[i].placed {
			line = append(line, form[i])
			named = true
		}
	}
	return line, at < len(entry), named
}

// commandHelpFix answers the command that shows how the command form describes is
// written, its values included.
func commandHelpFix(form []formWord) string {
	var path textbuf.Buffer
	for i, word := range form {
		if word.keyword == "" {
			continue
		}
		if i > 0 {
			path.Byte(' ')
		}
		path.Str(word.keyword)
	}
	var fix textbuf.Buffer
	return fix.Str("ze show command help ").Quoted(path.String()).String()
}

// lineText writes line as the usage of a command writes it, `<leaf>` for a value.
func lineText(line []formWord) string {
	var text textbuf.Buffer
	for i, word := range line {
		if i > 0 {
			text.Byte(' ')
		}
		if word.keyword == "" {
			text.Byte('<').Str(word.leaf).Byte('>')
			continue
		}
		text.Str(word.keyword)
	}
	return text.String()
}

// matchFix answers the match that covers line for every value of the leaves it
// names. A value that holds a space is written in quotes in the line. A deny entry
// covers it. An allow entry does not, so that it never grants more than one value in
// that place.
func matchFix(line []formWord, action authz.Action) string {
	value := ".+"
	if action == authz.Allow {
		value = `[^ "]+`
	}
	var pattern textbuf.Buffer
	pattern.Byte('^')
	for i, word := range line {
		if i > 0 {
			pattern.Byte(' ')
		}
		if word.keyword == "" {
			pattern.Str(value)
			continue
		}
		pattern.Str(regexp.QuoteMeta(word.keyword))
	}
	pattern.Str("( |$)")
	var fix textbuf.Buffer
	fix.Str("match ").Str(configtext.QuoteToken(pattern.String())).Str(" with regex true, or one entry for each value")
	return fix.String()
}

// unknownWordFix answers the command that lists what an entry that begins with word
// can name: the commands that start with it, or every command when none does.
func unknownWordFix(word string, forms [][]formWord) string {
	for _, form := range forms {
		if form[0].keyword != word {
			continue
		}
		var fix textbuf.Buffer
		return fix.Str("ze show command help ").Quoted(word).String()
	}
	return "ze show command catalog"
}

// entryReaches reports whether a line of the command form describes can begin
// with the words of a prefix entry (authz.PrefixWords).
//
// An entry that names a command behind a placed value and leaves the value out
// (`request peer pause`, `create interface name address`) reaches none: the line always
// holds the value there. A peer named like a command word is the one line it
// begins, and an administrator who means that peer can read the warning.
func entryReaches(entry []string, form []formWord) bool {
	at := 0
	for i := range form {
		if at == len(entry) {
			return true
		}
		word := entry[at]
		if form[i].keyword != "" {
			if word != form[i].keyword {
				return false
			}
			at++
			continue
		}
		if word == "" {
			return false
		}
		if form[i].placed {
			if form[i].followers[word] {
				return false
			}
			at++
			continue
		}
		// The value is typed here or after the command. The dispatcher never
		// takes the next word of the path as a value.
		if word != form[i+1].keyword {
			at++
		}
	}
	// A line holds one space between two words, so two spaces, or one at the end
	// of the entry, begin no line.
	return !slices.Contains(entry[at:], "")
}
