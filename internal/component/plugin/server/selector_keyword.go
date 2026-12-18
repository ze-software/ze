// Design: docs/architecture/api/commands.md -- every spelling of a command's selector is read as the one its usage shows
// Related: command.go -- Dispatch, which calls placeSelector on the line it read
// Related: incomplete.go -- writeSelectedPath, the same place written into a refusal's fix

package server

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// placeSelector rewrites line, whose builtin match names, so the value of that
// builtin's mandatory selector leaf stands in the place the command's usage
// shows, whichever way it was typed:
//
//   - after its keyword: `clear bgp rib in selector *` is read as `clear bgp rib
//     in *`. Every interface that builds a line from named parameters writes
//     this form for a leaf with no anchor (command.WriteInvocation);
//   - bare, after another pair or after the command it is anchored in: `clear bgp
//     rib out family ipv4/unicast edge1` is read as `clear bgp rib out edge1
//     family ipv4/unicast`, `request peer pause edge1` as `request peer edge1
//     pause`;
//   - between two words of the path that are not its place, where
//     matchCommandTokens binds it too: `clear edge1 bgp rib in` is read as `clear
//     bgp rib in edge1`.
//
// Dispatch calls it before accounting and authorization, which judge the text of
// the line. With the text left as typed, an entry that denies `clear bgp rib out
// 192.0.2.9` would pass every other spelling of that command. A selector moved
// from after the command is bound in match like one typed inside the command,
// so the guard sees it and no handler reads it among its arguments.
//
// The leaf decides, not the registration's RequiresSelector: `request bgp rib
// release-routes` declares the same mandatory leaf with no guard, and binds every
// spelling above. An optional selector leaf is left alone, because the usage
// shows it after its keyword, in any order beside the other options.
//
// Two lines are refused here, because no place is right for what they give. One
// types another leaf's value between two words of the path, with nothing to say
// which leaf it fills (refuseStrayPathValue): no entry on the command's own form
// would match its text. The other gives the selector twice (refuseSelectorTwice).
//
// The line is left as typed when its selector is already in place, and when the
// line names no selector, which dispatchLine refuses. A command with the
// guard is left as typed too when the caller gave the peer out of band
// (CommandContext.Peer), because it then acts on that peer and reads the typed
// words as arguments. One without the guard acts on the value typed.
func placeSelector(ctx *CommandContext, line *command.DispatchLine, match *lineMatch) error {
	if !match.builtin {
		return nil
	}
	leaf := selectorDef(match.cmd)
	// refuse-by-default: guards Dispatch -- a command that declares no selector leaf has no selector to place, so its line is already in its own form.
	if leaf == nil {
		return nil
	}
	// A selector in its place needs the words that name the command alone. The
	// words after them are copied only for a line that is moved or refused.
	head, held := line.LeadingWords(match.consumed)
	// refuse-by-default: guards Dispatch -- dispatchLine reports a match longer than its line as the defect it is, and runs nothing.
	if !held {
		return nil
	}
	values := pathValues(head, match.cmd)
	for i := range values {
		if values[i].stray() {
			return refuseStrayPathValue(match.cmd, leaf, head, line.Words()[len(head):], values)
		}
	}
	if !leaf.Mandatory() {
		return nil
	}
	if _, bound := match.selectors[selectorLeaf]; bound {
		return placeInlineSelector(line, match.cmd, leaf, head, values)
	}
	if match.cmd.RequiresSelector && !selectorAwaited(match.cmd, match.selectors, ctx) {
		return nil
	}
	tail := line.Words()[len(head):]
	typed, found := command.TakeLeafValue(match.cmd.Name, tail, match.cmd.ArgDefs, match.selectors, selectorLeaf)
	// refuse-by-default: guards Dispatch -- a line that gives no one selector stays as typed, and dispatchLine refuses it.
	if !found {
		return nil
	}
	at := selectorWordIndex(head, match.cmd, leaf)
	if typed.Repeated {
		return refuseSelectorTwice(match.cmd, head, at, typed.Rest)
	}
	if typed.Keyed {
		// A value the leaf refuses stays as typed, so ValidateArgs names it.
		if command.ValidateArgString(typed.Value, leaf) != nil {
			return nil
		}
	} else {
		if at == len(head) && typed.At == 0 {
			return nil
		}
		// ValidateCommandArgs alone says which leaf a bare word fills.
		validated, err := command.ValidateCommandArgs(match.cmd.Name, tail, match.cmd.ArgDefs, match.selectors)
		// refuse-by-default: guards Dispatch -- a line the validator refuses never runs, because dispatchLine validates the same words and answers the refusal.
		if err != nil {
			return nil //nolint:nilerr // dispatchLine validates the same words and answers this refusal after authorization
		}
		// refuse-by-default: guards Dispatch -- the bare word fills another leaf, so the line gives no selector and dispatchLine refuses it.
		if _, adopted := validated.Positional(selectorLeaf); !adopted {
			return nil
		}
	}
	placed, err := line.WithCommandWords(slices.Concat(head[:at], []string{typed.Value}, head[at:], typed.Rest))
	if err != nil {
		return err
	}
	selectors := maps.Clone(match.selectors)
	if selectors == nil {
		selectors = make(map[string]string, 1)
	}
	selectors[selectorLeaf] = typed.Value
	*line = placed
	match.selectors = selectors
	match.consumed++
	return nil
}

// placeInlineSelector rewrites line when the selector matchCommandTokens bound
// from head, one of values, stands between two path words other than the ones its
// usage shows. The words that name the command keep their count and the bindings
// stand, so match needs no change. A selector that is not among values is a Ze
// defect and is answered as one, because the line would be authorized under a
// text that hides its selector.
func placeInlineSelector(line *command.DispatchLine, cmd *Command, leaf *command.ArgDef, head []string, values []pathValue) error {
	from := selectorPathIndex(values)
	if from < 0 {
		return errors.New("BUG: the selector bound inside the command is not one of the words that name it")
	}
	others := slices.Concat(head[:from], head[from+1:])
	at := selectorWordIndex(others, cmd, leaf)
	if at == from {
		return nil
	}
	placed, err := line.WithCommandWords(slices.Concat(others[:at], []string{head[from]}, others[at:], line.Words()[len(head):]))
	if err != nil {
		return err
	}
	*line = placed
	return nil
}

// pathValue is a value typed between two words of a command's path.
type pathValue struct {
	// at is its index in the words that name the command.
	at int
	// leaf is the leaf matchCommandTokens bound it to.
	leaf *command.ArgDef
	// named is true when the path word in front of the value names leaf, or the
	// model anchors leaf to that word. Otherwise leaf is only the one mandatory
	// string the line had not given yet (command.ImplicitInvocationArg).
	named bool
}

// stray reports whether the value fills a leaf other than the selector and the
// line does not say which.
func (v pathValue) stray() bool {
	if v.named {
		return false
	}
	return v.leaf.Name() != selectorLeaf
}

// pathValues answers the values head holds, in the order typed. head is the words
// that name cmd on a line matchCommandTokens matched, so a word that is not the
// next key token is a value, and the leaf it fills is found in the order the
// matcher looks for it: the leaf the key token in front of it names, the one
// anchored to that token, the implicit one.
func pathValues(head []string, cmd *Command) []pathValue {
	keyTokens := strings.Fields(cmd.Name)
	if len(head) <= len(keyTokens) {
		return nil
	}
	values := make([]pathValue, 0, len(head)-len(keyTokens))
	bound := make(map[string]string, len(head)-len(keyTokens))
	last := 0
	for i := 1; i < len(head); i++ {
		if last+1 < len(keyTokens) && strings.EqualFold(head[i], keyTokens[last+1]) {
			last++
			continue
		}
		value := pathValue{at: i, leaf: leafNamedBy(keyTokens[last], cmd.ArgDefs), named: true}
		if value.leaf == nil {
			value.leaf = anchoredDef(keyTokens[last], cmd.ArgDefs, bound)
		}
		if value.leaf == nil {
			value.leaf, value.named = command.ImplicitInvocationArg(keyTokens, cmd.ArgDefs, bound), false
		}
		// The matcher binds every value to a leaf, so a value with none is not
		// on a line it matched. placeInlineSelector reports a selector that is
		// missing from the answer.
		if value.leaf == nil {
			continue
		}
		bound[value.leaf.Name()] = head[i]
		values = append(values, value)
	}
	return values
}

// leafNamedBy answers the leaf of defs whose value follows keyToken because the
// token is its name, nil when there is none.
func leafNamedBy(keyToken string, defs []command.ArgDef) *command.ArgDef {
	for i := range defs {
		def := &defs[i]
		if def.Kind() == command.ArgFlag {
			continue
		}
		if def.PositionalOnly() {
			continue
		}
		if strings.EqualFold(def.Name(), keyToken) {
			return def
		}
	}
	return nil
}

// selectorPathIndex answers the index of the selector among the words that name
// the command, -1 when values does not hold it.
func selectorPathIndex(values []pathValue) int {
	for i := range values {
		if values[i].leaf.Name() == selectorLeaf {
			return values[i].at
		}
	}
	return -1
}

// refuseStrayPathValue refuses a line that names cmd with a stray value among
// values, such as `request edge1 peer ipv4/unicast refresh`. The matcher binds
// the family there, so the command would run on edge1, while an entry on
// `request peer edge1 refresh` does not match the line. The value is not moved: a
// handler that reads the words after the command would then act on other words
// than the line shows.
//
// The fix is the same command with the selector in its place and each stray value
// after the command, behind its keyword.
func refuseStrayPathValue(cmd *Command, leaf *command.ArgDef, head, tail []string, values []pathValue) *opererr.Error {
	var problem, why, fix textbuf.Buffer
	path := make([]string, 0, len(head))
	var pairs []string
	from := 0
	selector := selectorPathIndex(values)
	for i := range values {
		value := &values[i]
		if value.at == selector {
			path = append(path, head[from:value.at]...)
			from = value.at + 1
			continue
		}
		if !value.stray() {
			continue
		}
		path = append(path, head[from:value.at]...)
		from = value.at + 1
		name := value.leaf.Name()
		if len(pairs) == 0 {
			typed := head[value.at]
			if redact.IsCredentialKeyword(name) {
				typed = redact.Placeholder
			}
			problem.Quoted(typed).Str(" is typed between the words of ").Str(cmd.Name).Str(", where only its selector can stand")
			why.Str("Nothing on the line says that this value is the ").Str(name).
				Str(", and an authorization entry for the command would not match the line. Type ").
				Str(name).Str(" and its value after the command")
		}
		pairs = append(pairs, name, head[value.at])
	}
	path = append(path, head[from:]...)
	if selector >= 0 {
		path = slices.Insert(path, selectorWordIndex(path, cmd, leaf), head[selector])
	}
	writeFixWords(&fix, slices.Concat(path, pairs, tail))
	return opererr.New(problem.String(), why.String(), redact.Command(fix.String()))
}

// refuseSelectorTwice refuses a line that gives cmd's selector two values. The fix
// writes `<selector>` at index at of head, its place, and the other words of the
// line after the command, never one of the two values: Ze does not know which one
// was meant (missingSelectorError).
func refuseSelectorTwice(cmd *Command, head []string, at int, rest []string) *opererr.Error {
	var problem, why, fix textbuf.Buffer
	problem.Str("duplicate keyword ").Quoted(selectorLeaf).Str(": ").Str(cmd.Name).Str(" is given its selector twice")
	why.Str("The command acts on one selector, and Ze does not choose between two values")
	for i := range cmd.ArgDefs {
		if !cmd.ArgDefs[i].Rest() {
			continue
		}
		text := cmd.ArgDefs[i].Name()
		why.Str(". To begin the ").Str(text).Str(" with the word ").Str(selectorLeaf).
			Str(", type the keyword ").Str(text).Str(" in front of it")
	}
	writeFixWords(&fix, slices.Concat(head[:at], []string{"<" + selectorLeaf + ">"}, head[at:], rest))
	return opererr.New(problem.String(), why.String(), redact.Command(fix.String()))
}

// writeFixWords writes words as a line the dispatcher reads back as those words.
func writeFixWords(tb *textbuf.Buffer, words []string) {
	for i, word := range words {
		if i > 0 {
			tb.Byte(' ')
		}
		command.WriteInvocationValue(tb, word)
	}
}

// selectorWordIndex answers where in head, the words that name cmd, the value of
// its selector leaf is typed: after the key token the leaf is anchored to
// (selectorAnchorIndex), or after all of them. head also holds the values
// matchCommandTokens bound inside the path, so the key tokens are found in order
// among them. The matcher never takes a word equal to the next key token as a
// value, so the first such word is that token.
func selectorWordIndex(head []string, cmd *Command, leaf *command.ArgDef) int {
	keyTokens := strings.Fields(cmd.Name)
	anchor := selectorAnchorIndex(keyTokens, cmd.ArgDefs, leaf)
	if anchor == len(keyTokens)-1 {
		return len(head)
	}
	key := 0
	for i, word := range head {
		if !strings.EqualFold(word, keyTokens[key]) {
			continue
		}
		if key == anchor {
			return i + 1
		}
		key++
	}
	return len(head)
}
