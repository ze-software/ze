// Design: docs/architecture/api/commands.md -- every spelling of a command's selector is read as the one its usage shows
// Related: command.go -- Dispatch, which calls placeSelector and placePathValues on the line it read
// Related: incomplete.go -- writeSelectedPath, the same place written into a refusal's fix

package dispatch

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
// A line that gives the selector twice is refused here (refuseSelectorTwice),
// because no place is right for what it gives. Another leaf's value typed between
// two words of the path never comes here unless the line says which leaf it fills:
// command.ImplicitInvocationArg binds the selector alone, so any other such line
// names no command. The value of a leaf that a word of the path names or anchors is
// placed by placePathValues.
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
	if !leaf.Mandatory() {
		return nil
	}
	// A selector in its place needs the words that name the command alone. The
	// words after them are copied only for a line that is moved or refused.
	head, held := line.LeadingWords(match.consumed)
	// refuse-by-default: guards Dispatch -- dispatchLine reports a match longer than its line as the defect it is, and runs nothing.
	if !held {
		return nil
	}
	if _, bound := match.selectors[SelectorLeaf]; bound {
		return placeInlineSelector(line, match.cmd, leaf, head)
	}
	if match.cmd.RequiresSelector && !selectorAwaited(match.cmd, match.selectors, ctx) {
		return nil
	}
	tail := line.Words()[len(head):]
	typed, found := command.TakeLeafValue(match.cmd.Name, tail, match.cmd.ArgDefs, match.selectors, SelectorLeaf)
	// refuse-by-default: guards Dispatch -- a line that gives no one selector stays as typed, and dispatchLine refuses it.
	if !found {
		return nil
	}
	at := selectorWordIndex(head, match.cmd, leaf)
	if typed.Repeated {
		return refuseSelectorTwice(match.cmd, head, at, typed.Rest)
	}
	return placeLeafValue(line, match, leaf, head, tail, typed, at)
}

// placePathValues rewrites line, whose builtin match names, so the value of each
// mandatory leaf that a word of the path names, or that the model anchors to one,
// stands behind that word, as the command's usage shows it: `update fleet
// divergence name adopt edge-01 version V` and `... adopt name edge-01 version V`
// are both read as `update fleet divergence name edge-01 adopt version V`.
//
// Dispatch calls it for the reason it calls placeSelector: an authorization entry
// is compared with the text of the line, and an entry that names the value would
// pass a line that gives it after the command. The handler reads the value as
// matchCommandTokens binds it from that place.
//
// The leaf named by the last word of the path is one of them. Its value stands
// there unless a keyword-only pair was typed first: `delete container volume name
// instance web data` is read as `delete container volume name data instance web`.
//
// The selector is placeSelector's. An optional leaf is left where it is typed, as an
// optional selector is. A line that gives no one value for the leaf, or one the
// leaf refuses, is left as typed too: ValidateCommandArgs refuses it, or the
// handler does, which finds no value in the place it reads.
func placePathValues(line *command.DispatchLine, match *lineMatch) error {
	if !match.builtin {
		return nil
	}
	var keyTokens []string
	for i := range match.cmd.ArgDefs {
		leaf := &match.cmd.ArgDefs[i]
		if leaf.Name() == SelectorLeaf {
			continue
		}
		if !leaf.Mandatory() {
			continue
		}
		if _, bound := match.selectors[leaf.Name()]; bound {
			continue
		}
		if keyTokens == nil {
			keyTokens = strings.Fields(match.cmd.Name)
		}
		if err := placePathValue(line, match, leaf, keyTokens); err != nil {
			return err
		}
	}
	return nil
}

// placePathValue is placePathValues for leaf, which the line has not bound yet.
// keyTokens is the words of the command's path.
func placePathValue(line *command.DispatchLine, match *lineMatch, leaf *command.ArgDef, keyTokens []string) error {
	key := pathValueKey(keyTokens, match.cmd.ArgDefs, leaf)
	if key < 0 {
		return nil
	}
	head, held := line.LeadingWords(match.consumed)
	// refuse-by-default: guards Dispatch -- dispatchLine reports a match longer than its line as the defect it is, and runs nothing.
	if !held {
		return nil
	}
	tail := line.Words()[len(head):]
	typed, found := command.TakeLeafValue(match.cmd.Name, tail, match.cmd.ArgDefs, match.selectors, leaf.Name())
	// refuse-by-default: guards Dispatch -- the line gives the leaf no one value, so ValidateCommandArgs refuses it or its handler finds none.
	if !found {
		return nil
	}
	// A free text would take the second keyword as its first word, and the line would
	// run. No command declares one beside such a leaf, which
	// TestDenyEntryCoversAPathValueWhereverItIsTyped asserts of every builtin that
	// needs no explicit grant (Command.RequireExplicitAuthz).
	// refuse-by-default: guards Dispatch -- ValidateCommandArgs refuses the second keyword as a duplicate, so the line never runs.
	if typed.Repeated {
		return nil
	}
	return placeLeafValue(line, match, leaf, head, tail, typed, pathWordIndex(head, keyTokens, key))
}

// pathValueKey answers the index of the word of keyTokens that the value of leaf is
// typed behind, -1 when leaf takes its value after the command. It looks in the
// order the matcher does: the leaf a word names, then the one anchored to it. No
// value is bound by an anchor behind the last word.
func pathValueKey(keyTokens []string, defs []command.ArgDef, leaf *command.ArgDef) int {
	for i, token := range keyTokens {
		named := leafNamedBy(token, defs)
		if named == nil && i+1 < len(keyTokens) {
			named = AnchoredDef(token, defs, nil)
		}
		if named == leaf {
			return i
		}
	}
	return -1
}

// placeLeafValue rewrites line so typed, the value leaf takes from tail, stands at
// index at of head, the words that name the command, and binds it in match as one
// typed there. A value the leaf refuses, and a bare word that fills another leaf,
// stay as typed.
func placeLeafValue(line *command.DispatchLine, match *lineMatch, leaf *command.ArgDef, head, tail []string, typed command.LeafWord, at int) error {
	if typed.Keyed {
		// A value the leaf refuses stays as typed, so ValidateArgs names it.
		if command.ValidateArgString(typed.Value, leaf) != nil {
			return nil //nolint:nilerr // dispatchLine validates the same value and answers this refusal after authorization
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
		// refuse-by-default: guards Dispatch -- the bare word fills another leaf, so the line gives this one no value.
		if _, adopted := validated.Positional(leaf.Name()); !adopted {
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
	selectors[leaf.Name()] = typed.Value
	*line = placed
	match.selectors = selectors
	match.consumed++
	return nil
}

// placeInlineSelector rewrites line when the selector matchCommandTokens bound
// from head stands between two path words other than the ones its usage shows. The
// words that name the command keep their count and the bindings stand, so match
// needs no change. A selector that is not among the words of head is a Ze defect
// and is answered as one, because the line would be authorized under a text that
// hides its selector.
func placeInlineSelector(line *command.DispatchLine, cmd *Command, leaf *command.ArgDef, head []string) error {
	from := selectorPathIndex(head, cmd)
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

// selectorPathIndex answers the index in head of the value the selector leaf of cmd
// took, -1 when head holds none. head is the words that name cmd on a line
// matchCommandTokens matched, so a word that is not the next key token is a value.
// The leaf it fills is found in the order the matcher looks for it: the leaf the
// key token in front of it names, the one anchored to that token, the selector.
func selectorPathIndex(head []string, cmd *Command) int {
	keyTokens := strings.Fields(cmd.Name)
	bound := make(map[string]string, 1)
	last := 0
	for i := 1; i < len(head); i++ {
		if last+1 < len(keyTokens) && strings.EqualFold(head[i], keyTokens[last+1]) {
			last++
			continue
		}
		leaf := leafNamedBy(keyTokens[last], cmd.ArgDefs)
		if leaf == nil {
			leaf = AnchoredDef(keyTokens[last], cmd.ArgDefs, bound)
		}
		if leaf == nil {
			leaf = command.ImplicitInvocationArg(keyTokens, cmd.ArgDefs, bound)
		}
		// The matcher binds every value to a leaf, so a value with none is not
		// on a line it matched. placeInlineSelector reports a selector that is
		// missing.
		if leaf == nil {
			continue
		}
		if leaf.Name() == SelectorLeaf {
			return i
		}
		bound[leaf.Name()] = head[i]
	}
	return -1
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

// refuseSelectorTwice refuses a line that gives cmd's selector two values. The fix
// writes `<selector>` at index at of head, its place, and the other words of the
// line after the command, never one of the two values: Ze does not know which one
// was meant (missingSelectorError).
func refuseSelectorTwice(cmd *Command, head []string, at int, rest []string) *opererr.Error {
	var problem, why, fix textbuf.Buffer
	problem.Str("duplicate keyword ").Quoted(SelectorLeaf).Str(": ").Str(cmd.Name).Str(" is given its selector twice")
	why.Str("The command acts on one selector, and Ze does not choose between two values")
	for i := range cmd.ArgDefs {
		if !cmd.ArgDefs[i].Rest() {
			continue
		}
		text := cmd.ArgDefs[i].Name()
		why.Str(". To begin the ").Str(text).Str(" with the word ").Str(SelectorLeaf).
			Str(", type the keyword ").Str(text).Str(" in front of it")
	}
	writeFixWords(&fix, slices.Concat(head[:at], []string{"<" + SelectorLeaf + ">"}, head[at:], rest))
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
// (selectorAnchorIndex), or after all of them.
func selectorWordIndex(head []string, cmd *Command, leaf *command.ArgDef) int {
	keyTokens := strings.Fields(cmd.Name)
	return pathWordIndex(head, keyTokens, selectorAnchorIndex(keyTokens, cmd.ArgDefs, leaf))
}

// pathWordIndex answers where in head, the words that name a command, a value
// typed behind key token number key stands: after that token, or after all the
// words when it is the last one. head also holds the values matchCommandTokens
// bound inside the path, so the key tokens are found in order among them. The
// matcher never takes a word equal to the next key token as a value, so the first
// such word is that token.
func pathWordIndex(head, keyTokens []string, key int) int {
	if key == len(keyTokens)-1 {
		return len(head)
	}
	next := 0
	for i, word := range head {
		if !strings.EqualFold(word, keyTokens[next]) {
			continue
		}
		if next == key {
			return i + 1
		}
		next++
	}
	return len(head)
}
