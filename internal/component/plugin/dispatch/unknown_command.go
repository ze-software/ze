// Design: docs/architecture/api/commands.md -- the refusal of a line no registered command takes
// Related: command.go -- Dispatcher.dispatchPlugin, which answers this refusal last
// Related: incomplete.go -- incompleteCommand, the refusal of a strict prefix, asked first
// Related: system.go -- lookupCommandHelp, which answers the help this refusal's fix names

package dispatch

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// unknownCommandCatalogFix is the fix of an unknown-command refusal whose
// first word starts no visible command: the catalog lists every command with
// its summary.
const unknownCommandCatalogFix = "show command catalog"

// unknownCommandRefusal answers the refusal of input, a line no registered
// command takes: no command matches it, it is no strict prefix of a visible
// command, and it reaches no external plugin's node. It wraps
// ErrUnknownCommand, which callers branch on (the code
// command-not-available, the SSH not-understood answer).
//
// The problem echoes the words typed, and the why names the nearest
// registered prefix and the first word nothing below it takes. Both pass
// through config.DisplayCommand, as the Debug log line of dispatchPlugin does,
// so a mistyped secret is masked. The prefix and the fix are read from the
// commands completion and help offer (visibleCommandNames), so a hidden
// command is never named and a command registered later is found with no
// edit here. The fix is the help of that prefix, or the catalog when the
// first word starts no command; it names no near-miss spelling, so it never
// respells a former spelling of a command.
func (d *Dispatcher) UnknownCommandRefusal(input string) error {
	typed := strings.Fields(input)
	var problem textbuf.Buffer
	problem.Str("unknown command ").Quoted(config.DisplayCommand(strings.Join(typed, " ")))
	if len(typed) == 0 {
		return opererr.Wrap(ErrUnknownCommand, problem.String(),
			"the line holds no word, so it names no command", unknownCommandCatalogFix)
	}
	words := make([]string, len(typed))
	for i, word := range typed {
		words[i] = strings.ToLower(word)
	}
	prefix, taken := nearestCommandPrefix(d.VisibleCommandNames(), words)
	var why textbuf.Buffer
	why.Str("no registered command takes these words: ")
	if taken == 0 {
		why.Str("no command starts with the word ").Quoted(maskedWordAt(typed, 0))
		return opererr.Wrap(ErrUnknownCommand, problem.String(), why.String(), unknownCommandCatalogFix)
	}
	why.Quoted(prefix).Str(" takes no word ").Quoted(maskedWordAt(typed, taken))
	var fix textbuf.Buffer
	fix.Str(`show command help "`).Str(prefix).Byte('"')
	return opererr.Wrap(ErrUnknownCommand, problem.String(), why.String(), fix.String())
}

// nearestCommandPrefix answers the longest run of leading words that is one
// of names or a strict word prefix of one, and how many words it holds. It
// never answers every word: the run is followed by the first word nothing
// below it takes. taken is 0, and prefix empty, when no leading word starts a
// name.
func nearestCommandPrefix(names, words []string) (prefix string, taken int) {
	for n := len(words) - 1; n > 0; n-- {
		candidate := strings.Join(words[:n], " ")
		if prefixesCommand(names, candidate) {
			return candidate, n
		}
	}
	return "", 0
}

// prefixesCommand reports whether prefix is one of names or a strict word
// prefix of one.
func prefixesCommand(names []string, prefix string) bool {
	below := prefix + " "
	for _, name := range names {
		if name == prefix {
			return true
		}
		if strings.HasPrefix(name, below) {
			return true
		}
	}
	return false
}

// commandsBelow answers, sorted and once each, every name of names that
// extends prefix by at least one word.
func CommandsBelow(names []string, prefix string) []string {
	below := prefix + " "
	var forms []string
	for _, name := range names {
		if strings.HasPrefix(name, below) {
			forms = append(forms, name)
		}
	}
	slices.Sort(forms)
	return slices.Compact(forms)
}

// visibleCommandNames answers the lower-case name of every command
// completion and help offer, builtin or plugin (discoveredCommands), hidden
// ones left out, so a refusal or a help answer built from them never reveals
// a hidden command.
func (d *Dispatcher) VisibleCommandNames() []string {
	var names []string
	for row := range d.DiscoveredCommands() {
		if row.Hidden {
			continue
		}
		names = append(names, strings.ToLower(row.Value))
	}
	return names
}

// maskedWordAt answers typed[i] as config.DisplayCommand shows it at the end
// of the words before it, so a value after a credential keyword is masked as
// it is in the whole line. i MUST be an index of typed.
func maskedWordAt(typed []string, i int) string {
	shown := strings.Fields(config.DisplayCommand(strings.Join(typed[:i+1], " ")))
	// refuse-by-default: guards UnknownCommandRefusal -- a masking that left no word names nothing, so the word is shown masked rather than in clear.
	if len(shown) == 0 {
		return redact.Placeholder
	}
	return shown[len(shown)-1]
}
