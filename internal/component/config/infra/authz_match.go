// Design: docs/architecture/api/commands.md -- where the dispatcher writes a command's selector in the line it authorizes
// Related: authz.go -- unknownMatchEntries, which asks whether a profile entry can match a command

package infra

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
)

// selectorLeaf names the leaf whose value the dispatcher writes in the place the
// command's usage shows before it authorizes the line (placeSelector,
// internal/component/plugin/server/selector_keyword.go).
const selectorLeaf = "selector"

// formWord is one word of the line a command is authorized as.
type formWord struct {
	// keyword is the word itself, in lower case, and empty for a value.
	keyword string
	// selector is true for the value of a mandatory selector leaf: the line
	// holds it here and nowhere else. Any other value can stand here or after
	// the command.
	selector bool
	// followers is, for a selector, every word a command has after a selector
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
			if !form[i].selector {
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
	placed := false
	for i := range node.ArgDefs {
		if node.ArgDefs[i].Name() == selectorLeaf && node.ArgDefs[i].Mandatory() {
			placed = true
		}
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
		form = append(form, formWord{selector: placed && token.Text == selectorLeaf})
	}
	return form
}

// entryReaches reports whether a line of the command form describes can begin
// with the words of a prefix entry.
//
// An entry that names a command behind the selector's words and leaves the
// selector out (`request peer pause`) reaches none: the line always holds the
// selector there. A peer named like a command word is the one line it begins, and
// an administrator who means that peer can read the warning.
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
		if form[i].selector {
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

// entryWords splits a prefix entry at each single space outside quotes, as the
// line it is compared with is written: one space between two words, and quotes
// around a word that holds a space.
func entryWords(match string) []string {
	var words []string
	start, quoted := 0, false
	for i := 0; i < len(match); i++ {
		switch match[i] {
		case '\\':
			if quoted {
				i++
			}
		case '"':
			quoted = !quoted
		case ' ':
			if !quoted {
				words = append(words, match[start:i])
				start = i + 1
			}
		}
	}
	return append(words, match[start:])
}
