// Design: docs/architecture/cli/command-verbs.md -- everything is a selector the operator types
// Related: command.go -- Dispatcher.dispatchPlugin, the unmatched-input path that asks here first

package dispatch

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// IncompleteCommandError refuses input that stops at a prefix of registered
// commands. The prefix names no target, and a command that acts on a set
// never reads a missing selector as everything (ai/rules/cli.md), so the
// refusal lists the whole commands the operator can type instead.
type IncompleteCommandError struct {
	Prefix string   // the input as typed, lowercased and trimmed
	Forms  []string // every registered command below Prefix, sorted
}

// Error names the problem, why it is refused, and the commands that fix it,
// one per line.
func (e *IncompleteCommandError) Error() string {
	var tb textbuf.Buffer
	tb.Str(`"`).Str(e.Prefix).Str(`" is not a whole command: it does not say what to act on, and Ze never acts on everything unless you type it. Type one of:`)
	for _, form := range e.Forms {
		tb.Str("\n  ").Str(form)
	}
	return tb.String()
}

// incompleteCommand answers the refusal for input that is a strict prefix of
// at least one visible registered command, builtin or plugin, and nil for
// input that prefixes nothing visible, which stays an unknown command. The
// forms are read from the registries, so a new command appears here with no
// edit to this file.
//
// A hidden command, builtin or plugin, is kept out of completion and help, so
// the refusal does not reveal it either: a prefix whose only commands below it
// are hidden names no command an operator can type, and stays an unknown
// command: a protocol provider's grouping that holds only the provider's
// hidden command is one.
func (d *Dispatcher) incompleteCommand(lowerInput string) error {
	prefix := strings.TrimSpace(lowerInput)
	if prefix == "" {
		return nil
	}
	below := prefix + " "
	var forms []string
	for key, builtin := range d.commands {
		if builtin.Hidden {
			continue
		}
		if strings.HasPrefix(key, below) {
			forms = append(forms, key)
		}
	}
	for _, registered := range d.registry.All() {
		if registered.Hidden {
			continue
		}
		if strings.HasPrefix(registered.LowerName, below) {
			forms = append(forms, registered.LowerName)
		}
	}
	if len(forms) == 0 {
		return nil
	}
	slices.Sort(forms)
	return &IncompleteCommandError{Prefix: prefix, Forms: slices.Compact(forms)}
}

// missingSelectorError is the guard's refusal of a command that requires a
// selector and was given none. It is an operator error: its problem is the
// command that requires a selector (selectorProblem), its why says what a
// selector is (writeSelectorPurpose), `* for every peer` on a clear that acts
// on a set, so the everything form is named rather than implied
// (ai/rules/cli.md), and its fix is the line that supplies one, with the
// selector at the position Dispatch reads it from (writeSelectedPath).
//
// With one spare token or none, the operator left the selector out. With
// several, the operator typed values without their keywords, so no lone token
// could be adopted as the selector (adoptablePositional): saying only that a
// selector is required would read as false to someone who typed one, so the
// why says first why none was taken, and the fix is the keyword form (one
// value as the selector, the other after the keyword of the command's one
// other leaf) when the two values read that way in one order only
// (selectorKeywordReading). Any other fix writes `<selector>`, never a word
// the operator typed: the dispatcher's tail judgment takes no bare word as the
// selector by position (command.CommandResolution.GuardedLeaf), so a line with
// more bare words than the command's open leaves take is answered here, and a
// guessed selector in the fix would run the command on a word the operator did
// not give it. A value meant for a keyword-only leaf beside the selector, on a
// line whose words read one way only, is refused first by the tail judgment,
// naming that keyword (command.leftoverRefusal), whichever order the words
// were typed in; words that read both ways (`clear bgp rib out ipv4/unicast
// ipv6/unicast`) reach this guard. line is every word typed after the command, and
// missing is the validator's cause for the absent selector, nil when the
// validator refused nothing about it.
func missingSelectorError(matchedCmd *Command, line, args []string, missing *command.MissingArgumentError) error {
	var why, fix textbuf.Buffer
	if len(args) < 2 {
		writeSelectorPurpose(&why, matchedCmd, missing)
		writeSelectedPath(&fix, matchedCmd, "<selector>")
		return opererr.New(selectorProblem(matchedCmd), why.String(), fix.String())
	}
	keywords := make([]string, 0, len(matchedCmd.ArgDefs))
	for i := range matchedCmd.ArgDefs {
		if name := matchedCmd.ArgDefs[i].Name(); name != SelectorLeaf {
			keywords = append(keywords, name)
		}
	}
	why.Str(strings.Join(args, " ")).Str(" are ").Int(int64(len(args))).
		Str(" values typed without a keyword, so none is taken as the selector")
	if selector, value, found := selectorKeywordReading(matchedCmd, keywords, line, args); found {
		why.Str(". ")
		writeSelectorPurpose(&why, matchedCmd, missing)
		writeSelectedPath(&fix, matchedCmd, selector)
		fix.Str(" ").Str(keywords[0]).Str(" ").Str(value)
		return opererr.New(selectorProblem(matchedCmd), why.String(), fix.String())
	}
	if len(keywords) > 0 {
		why.Str(", and each other value is typed after its keyword: ").Str(strings.Join(keywords, ", "))
	}
	why.Str(". ")
	writeSelectorPurpose(&why, matchedCmd, missing)
	writeSelectedPath(&fix, matchedCmd, "<selector>")
	return opererr.New(selectorProblem(matchedCmd), why.String(), fix.String())
}

// selectorKeywordReading answers which of args, two values typed without a
// keyword on matchedCmd, is its selector and which the value of its one other
// leaf (keywords holds that leaf's name alone), when the two read one way
// only: the line does not already give that leaf after its keyword, and in
// exactly one order the leaf's value check accepts its value and the
// selector's check accepts the selector. Neither order is taken by position:
// the guard takes no word as the selector by its place in the line, so
// `ipv4/unicast *` reads as the selector `*` and the family `ipv4/unicast`,
// and `ipv4/unicast ipv6/unicast`, either of which may be the selector, reads
// no way. Without one reading, the keyword form would type the leaf twice, a
// value the leaf refuses, or a selector the operator may not have meant, and
// the fix would not run what the operator typed (`clear bgp rib out * family
// ipv4/unicast extra` is no `family extra`). Two equal values read the same
// either way, so they are one reading.
func selectorKeywordReading(matchedCmd *Command, keywords, line, args []string) (selector, value string, found bool) {
	if len(keywords) != 1 {
		return "", "", false
	}
	if len(args) != 2 {
		return "", "", false
	}
	if keywordTyped(line, args, keywords[0]) {
		return "", "", false
	}
	var leaf *command.ArgDef
	for i := range matchedCmd.ArgDefs {
		if matchedCmd.ArgDefs[i].Name() == keywords[0] {
			leaf = &matchedCmd.ArgDefs[i]
		}
	}
	// refuse-by-default: guards missingSelectorError -- keywords names a leaf of matchedCmd, so a miss leaves no keyword form to write.
	if leaf == nil {
		return "", "", false
	}
	straight := readsAsSelectorAndValue(matchedCmd, leaf, args[0], args[1])
	swapped := readsAsSelectorAndValue(matchedCmd, leaf, args[1], args[0])
	if straight && swapped {
		if args[0] != args[1] {
			return "", "", false
		}
	}
	if straight {
		return args[0], args[1], true
	}
	if swapped {
		return args[1], args[0], true
	}
	return "", "", false
}

// readsAsSelectorAndValue reports whether selector and value read as
// matchedCmd's selector and the value of its leaf: leaf's value check accepts
// value, and the selector leaf's check accepts selector. A command that
// declares no selector leaf checks no selector, so any word may be one.
func readsAsSelectorAndValue(matchedCmd *Command, leaf *command.ArgDef, selector, value string) bool {
	if command.ValidateArgString(value, leaf) != nil {
		return false
	}
	def := selectorDef(matchedCmd)
	if def == nil {
		return true
	}
	return command.ValidateArgString(selector, def) == nil
}

// keywordTyped reports whether line holds keyword as a keyword: more often
// than among values, the words the validator left unplaced, which are values
// even when spelled like it.
func keywordTyped(line, values []string, keyword string) bool {
	typed := 0
	for _, word := range line {
		if strings.EqualFold(word, keyword) {
			typed++
		}
	}
	for _, word := range values {
		if strings.EqualFold(word, keyword) {
			typed--
		}
	}
	return typed > 0
}

// selectorProblem answers the first line of every refusal of matchedCmd typed
// with no selector, the guard's and a lone missing selector's
// (selectorMissing), so the operator reads one problem wherever it is missing.
func selectorProblem(matchedCmd *Command) string {
	var tb textbuf.Buffer
	return tb.Str(matchedCmd.Name).Str(" requires a selector").String()
}

// writeSelectorPurpose writes what the selector of matchedCmd is. With the
// validator's missing cause, it is that cause's Why, so the guard and a lone
// missing selector (selectorMissing) explain it in the same words. Without
// one (the line validated, or the selector leaf is not mandatory), it is the
// selector leaf's description, or its help summary when it declares none, in
// the same form; a command whose model declares neither is told the rule the
// guard enforces, never a purpose inferred from the leaf's name.
func writeSelectorPurpose(tb *textbuf.Buffer, matchedCmd *Command, missing *command.MissingArgumentError) {
	if missing != nil {
		if missing.Leaf == SelectorLeaf {
			tb.Str(missing.Why())
			return
		}
	}
	selector := selectorDef(matchedCmd)
	if selector == nil {
		tb.Str("This command acts only on what a selector names, and Ze never reads a missing selector as everything")
		return
	}
	purpose := selector.Description()
	if purpose == "" {
		purpose = selector.ShortHelp()
	}
	if purpose == "" {
		if !selector.Mandatory() {
			tb.Str("This command acts only on what a selector names, and Ze never reads a missing selector as everything")
			return
		}
	}
	tb.Str(command.MissingArgumentWhy(SelectorLeaf, purpose))
}

// writeSelectorRefusal writes the line a list of faults names the missing
// selector of matchedCmd with (selectorMissing): the command, that it requires
// one, and the line that supplies it with what the value is.
func writeSelectorRefusal(tb *textbuf.Buffer, matchedCmd *Command) {
	tb.Str(selectorProblem(matchedCmd)).Str(": ")
	writeSelectorForm(tb, matchedCmd)
}

// writeSelectorForm writes the line that gives matchedCmd its selector, then
// what the selector leaf's ze:help says the value is, when the model declares
// that leaf with a summary.
func writeSelectorForm(tb *textbuf.Buffer, matchedCmd *Command) {
	selector := writeSelectedPath(tb, matchedCmd, "<selector>")
	if selector == nil {
		return
	}
	if help := selector.ShortHelp(); help != "" {
		tb.Str(" (").Str(help).Str(")")
	}
}

// writeSelectedPath writes matchedCmd's path with value where Dispatch reads
// the selector: after the interior key token anchoredDef binds the selector
// leaf to, as `request peer <selector> teardown`, and after the whole path
// otherwise, as `clear bgp rib out <selector>`, where Dispatch adopts the lone
// positional value. It answers the selector leaf, nil when the command
// declares none.
func writeSelectedPath(tb *textbuf.Buffer, matchedCmd *Command, value string) *command.ArgDef {
	keyTokens := strings.Fields(matchedCmd.Name)
	selector := selectorDef(matchedCmd)
	at := selectorAnchorIndex(keyTokens, matchedCmd.ArgDefs, selector)
	tb.Str(strings.Join(keyTokens[:at+1], " ")).Str(" ").Str(value)
	if rest := keyTokens[at+1:]; len(rest) > 0 {
		tb.Str(" ").Str(strings.Join(rest, " "))
	}
	return selector
}

// selectorDef answers matchedCmd's selector leaf, nil when it declares none.
func selectorDef(matchedCmd *Command) *command.ArgDef {
	for i := range matchedCmd.ArgDefs {
		if matchedCmd.ArgDefs[i].Name() == SelectorLeaf {
			return &matchedCmd.ArgDefs[i]
		}
	}
	return nil
}

// selectorAnchorIndex answers the index of the key token the selector value is
// typed after. matchCommandTokens asks anchoredDef at every key token but the
// last, from the first, and binds the value at the first one that answers the
// selector leaf, so this asks the same question in the same order. With no such
// token, the value follows the last key token.
func selectorAnchorIndex(keyTokens []string, defs []command.ArgDef, selector *command.ArgDef) int {
	last := len(keyTokens) - 1
	if selector == nil {
		return last
	}
	for i := range last {
		if AnchoredDef(keyTokens[i], defs, nil) == selector {
			return i
		}
	}
	return last
}
