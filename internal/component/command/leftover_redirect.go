// Design: docs/architecture/api/commands.md — per-command declarations: the leftover-word redirect
// Related: command_scope.go — RegisterPluginCommandDeclarations, which records a plugin's redirect
// Related: protocol_provider.go — a protocol provider's redirect, judged by the same shape check

package command

import (
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// RedirectEntry is one entry of a leftover-word redirect: the `| limit` key a
// word left over after a command is the value of, the value kind that
// recognizes the word, and the sentence the refusal's why gives. Kind empty
// judges the word by the key's own declared type. Key empty names no key: a
// word the kind takes is a mistyped form of the command's own selector, and the
// refusal's fix shows the selector's forms. An entry names a key, a kind or
// both. It is a pure value, so a plugin outside this process declares the same
// entry at Stage 1.
type RedirectEntry struct {
	Key  string
	Kind string
	Why  string
}

// leftoverRedirectRegistry holds each command's own redirect by exact path: a
// redirect belongs to one command, beside its default selector, and is never
// inherited by a child.
var leftoverRedirectRegistry = newDeclarationRegistry("leftover-word redirect",
	func(entries []RedirectEntry) bool { return len(entries) == 0 })

// RegisterLeftoverRedirect declares, from init(), the ordered redirect of each
// command path: the entries a word left over after the command is judged
// against, the first that takes the word deciding the key of the refusal's fix.
// A malformed redirect (ValidateLeftoverRedirect) and two packages declaring two
// different redirects for one command are Ze defects and panic with BUG.
// Whether each key is one of the command's `| limit` keys and each kind is
// registered is judged by the registry walk test, because init() order lets the
// redirect register before the command's pipe filters and the kinds.
func RegisterLeftoverRedirect(commands []string, entries ...RedirectEntry) {
	if err := ValidateLeftoverRedirect(entries); err != nil {
		panic("BUG: command.RegisterLeftoverRedirect: " + err.Error())
	}
	leftoverRedirectRegistry.declare(commands, slices.Clone(entries))
}

// LeftoverRedirectForCommand answers the redirect declared on exactly command,
// in its order, and false when it declares none.
//
// Safe for concurrent use.
func LeftoverRedirectForCommand(command string) ([]RedirectEntry, bool) {
	entries, found := leftoverRedirectRegistry.get(command)
	if !found {
		return nil, false
	}
	if len(entries) == 0 {
		return nil, false
	}
	return slices.Clone(entries), true
}

// ValidateLeftoverRedirect judges the shape of one redirect on its own, the
// command's or a protocol provider's: every entry names a key or a kind, each
// key and kind is a lowercase token, and no key is named twice. It answers nil
// for a well-formed redirect and for an empty one. The in-tree registrations,
// RegisterPluginCommandDeclarations and ValidateProtocolProvider all call it,
// so a compiled-in owner and a plugin outside this process are refused with
// the same words.
func ValidateLeftoverRedirect(entries []RedirectEntry) error {
	seen := make(map[string]bool, len(entries))
	for i := range entries {
		entry := &entries[i]
		position := strconv.Itoa(i + 1)
		if entry.Key == "" {
			if entry.Kind == "" {
				return redirectEntryRefusal(position, "names neither a key nor a kind",
					"an entry takes a word as the value of a key, recognized by a kind, and one with neither can take no word")
			}
		}
		if entry.Key != "" {
			if !validPipeFilterKey(entry.Key) {
				return redirectEntryRefusal(position, "names the key "+strconv.Quote(entry.Key)+", which is not a lowercase token",
					"a key is a `| limit` key, spelled as one: lowercase letters, digits and hyphens, at most 64 bytes")
			}
			if seen[entry.Key] {
				return redirectEntryRefusal(position, "names the key "+entry.Key+" a second time",
					"the first entry naming a key decides it, so a later one could never be reached")
			}
			seen[entry.Key] = true
		}
		if entry.Kind != "" {
			if !validPipeFilterKey(entry.Kind) {
				return redirectEntryRefusal(position, "names the kind "+strconv.Quote(entry.Kind)+", which is not a lowercase token",
					"a kind is named as a value kind registers: lowercase letters, digits and hyphens, at most 64 bytes")
			}
		}
	}
	return nil
}

// redirectOutcome is what one redirect answers for a word left over after a
// command.
type redirectOutcome uint8

const (
	// redirectUnspecified is the zero value, never answered.
	redirectUnspecified redirectOutcome = iota
	// redirectPassed: no entry of the redirect took the word.
	redirectPassed
	// redirectKeyed: an entry took the word as the value of its key.
	redirectKeyed
	// redirectKeyless: an entry naming no key took the word, a mistyped form
	// of the selector's own choices, so the search stops at this redirect and
	// the fix shows the selector's forms.
	redirectKeyless
)

// redirectTaking is the `| limit <key> <value>` a redirect entry took a word
// as, with the sentence the refusal's why gives.
type redirectTaking struct {
	key, value, why string
}

// readRedirect judges word against entries, in their order, and answers what
// the first entry that takes it decides. An entry takes the word when its kind,
// looked up by name (LookupValueKind), accepts it, or, with no kind, when its
// key's declared type does; an entry naming a key then takes it only when line,
// the operation set the line reads, declares that key and the key's type
// accepts the value, so the fix it names passes the judgment the pipe form
// typed in full gets. The value answered is the canonical one.
//
// Each kind's check is bounded by the word's length, and the dispatcher bounds
// that, so the walk is bounded by the redirect's length.
func readRedirect(line *lineOperations, entries []RedirectEntry, word string) (redirectTaking, redirectOutcome) {
	limit := line.set.byName[pipeNameLimit]
	for i := range entries {
		entry := &entries[i]
		value := word
		if entry.Kind != "" {
			kind, registered := LookupValueKind(entry.Kind)
			// refuse-by-default: guards readRedirect -- an entry whose kind no package in this build registered takes no word, and the registry walk test refuses the declaration.
			if !registered {
				continue
			}
			canonical, verdict, _ := kind.Check(word)
			if verdict != ValueAccepted {
				continue
			}
			if entry.Key == "" {
				return redirectTaking{}, redirectKeyless
			}
			value = canonical
		}
		if !slices.Contains(limit.Keys, entry.Key) {
			continue
		}
		canonical, accepted := judgeByKind(limit.KeyKinds, entry.Key, value)
		if !accepted {
			continue
		}
		return redirectTaking{key: entry.Key, value: canonical, why: entry.Why}, redirectKeyed
	}
	return redirectTaking{}, redirectPassed
}

// writeRedirectStage writes ` | limit <key> <value>` for taking.
func writeRedirectStage(tb *textbuf.Buffer, taking redirectTaking) {
	tb.Str(" | ").Str(pipeNameLimit).Byte(' ').Str(taking.key).Byte(' ')
	WriteInvocationValue(tb, taking.value)
}

// writeRedirectWhy adds sentence, an entry's why, to a refusal's why.
func writeRedirectWhy(why *textbuf.Buffer, sentence string) {
	if sentence == "" {
		return
	}
	why.Str("; ").Str(sentence)
}

// writeRedirectFix writes, for word, the one word left over after path on a
// line that selected no protocol provider, the `| limit` stage of the fix read
// from the registered redirects in the one order of the leftover-word redirect
// (docs/architecture/api/commands.md, "Every route validates"): the command's
// own redirect (LeftoverRedirectForCommand), then each protocol provider's,
// protocols sorted (providerRedirects). The first redirect of the command that
// takes the word decides; an entry naming no key stops the search there,
// written false, so the caller writes the selector's usage. With one provider
// taking the word, the fix selects that protocol before the stage; with
// several, why names the line of each, protocols sorted, nothing is written to
// fix, and several is true: the caller's one fix is the command's help, since a
// refusal holds one fix line (docs/architecture/cli/error-surface.md, "The
// operator error"), so no protocol is preferred.
func writeRedirectFix(fix, why *textbuf.Buffer, path, word string) (written, several bool) {
	own := operationsForProtocol(path, "")
	entries, _ := LeftoverRedirectForCommand(path)
	taking, outcome := readRedirect(&own, entries, word)
	switch outcome {
	case redirectKeyed:
		writeRedirectWhy(why, taking.why)
		writeRedirectStage(fix, taking)
		return true, false
	case redirectKeyless:
		return false, false
	case redirectPassed, redirectUnspecified:
	}
	candidates := providerRedirects(path, word)
	if len(candidates) == 0 {
		return false, false
	}
	if len(candidates) == 1 {
		writeRedirectWhy(why, candidates[0].taking.why)
		writeProtocolSelection(fix, path, candidates[0].protocol)
		writeRedirectStage(fix, candidates[0].taking)
		return true, false
	}
	head := fix.String()
	why.Str("; the protocol providers of ").Str(path).
		Str(" each take the word as the value of a key, on the line that selects the protocol: ")
	for i, candidate := range candidates {
		if i > 0 {
			why.Str(", then ")
		}
		var line textbuf.Buffer
		line.Str(head)
		writeProtocolSelection(&line, path, candidate.protocol)
		writeRedirectStage(&line, candidate.taking)
		why.Str(redact.Command(line.String()))
	}
	return false, true
}

// providerTaking is what one protocol provider's redirect took a word as.
type providerTaking struct {
	protocol string
	taking   redirectTaking
}

// providerRedirects answers, protocols sorted (ProtocolProviders), what each
// protocol provider of path takes word as through its own redirect, read on the
// line that selects it (operationsForProtocol). A provider with no redirect, or
// whose redirect takes the word with an entry naming no key, gives no line.
func providerRedirects(path, word string) []providerTaking {
	var candidates []providerTaking
	providers := ProtocolProviders()
	for i := range providers {
		provider := &providers[i]
		if provider.Command != path {
			continue
		}
		if len(provider.Redirect) == 0 {
			continue
		}
		line := operationsForProtocol(path, provider.Protocol)
		taking, outcome := readRedirect(&line, provider.Redirect, word)
		if outcome != redirectKeyed {
			continue
		}
		candidates = append(candidates, providerTaking{protocol: provider.Protocol, taking: taking})
	}
	return candidates
}

// providerLeftover answers the protocol the first of line's two leftover words
// selects on path, a command its owner opened to providers: the line
// `<command> <p> <word>`, whose second word is a word left over after the
// selector's one word.
func providerLeftover(path string, line leftoverLine) (string, bool) {
	if len(line.leftover) != 2 {
		return "", false
	}
	// refuse-by-default: guards judgeTailWords -- on a command no owner opened to providers no word selects a protocol, and two words get the ordinary leftover refusal.
	if !isProviderPath(path) {
		return "", false
	}
	return typedProtocol(path, line.leftover[0])
}

// providerWordRefusal refuses the word typed after `<command> <p>`, where the
// one word after the command selected protocol: a second word after the
// command is never run, whatever it names (the 2026-12-09 rows of
// docs/architecture/api/commands.md). Its fix is the line of protocol, read in
// the one order of the leftover-word redirect: a view of the line's merged set
// (the command's own or protocol's) as `<command> <p> | <view>`; else the
// command's own selector choices, the protocol choice excepted; then the
// command's own redirect; then protocol's; each as
// `<command> <p> | limit <key> <value>`. An entry naming no key, and a word
// nothing takes, get the selector's usage after `<command> <p>`. The why gives
// the reason each of the command's own selector choices refused the word,
// then the sentence of the redirect entry that took it; a word a selector
// choice takes gets the sentence the first redirect entry naming that
// choice's key states, the command's own redirect read before the
// protocol's.
func providerWordRefusal(path string, line leftoverLine, selector DefaultSelector, protocol string) *opererr.Error {
	word := line.leftover[1]
	operations := operationsForProtocol(path, protocol)
	var typed, problem, why, fix textbuf.Buffer
	writeTypedLine(&typed, line)
	problem.Quoted(redact.Command(typed.String())).Str(" holds the word ")
	writeLeftoverWords(&problem, line, line.leftoverAt[1:])
	problem.Str(" after the protocol ").Str(protocol).Str(", which ").Str(path).Str(" does not take")
	why.Str(path).Str(" takes one word after it, the value of its default selector, here the protocol ").
		Str(protocol).Str(", and never runs a second word")
	writeLineWords(&fix, line.head)
	for _, kept := range line.kept {
		fix.Byte(' ')
		WriteInvocationValue(&fix, kept)
	}
	writeProtocolSelection(&fix, path, protocol)
	if view, named := mergedViewNamed(&operations, path, word); named {
		why.Str("; ").Str(view).Str(" is a view of ").Str(path).Byte(' ').Str(protocol).Str(", typed after a pipe")
		var viewFix textbuf.Buffer
		viewFix.Str(redact.Command(fix.String())).Str(" | ").Str(view)
		return opererr.New(problem.String(), why.String(), viewFix.String())
	}
	own, _ := LeftoverRedirectForCommand(path)
	choices := choicesExcept(selector.Choices(), providerSelectorKey)
	stage, refused, accepted := choiceStage(path, choices, word)
	if accepted {
		// A choice's stage is `limit <key> <value>`: the why gives the
		// sentence the redirects state for that key, so the operator reads
		// why the fix names it (`10.1.1.1` is an address, selected with
		// `| limit longest-match`).
		if sentence, named := keyWhy(stage[1], own, operations.provider.Redirect); named {
			writeRedirectWhy(&why, sentence)
		}
		writePipeStage(&fix, stage)
		return opererr.New(problem.String(), why.String(), redact.Command(fix.String()))
	}
	// The why says why each selector choice refused the word before the
	// redirect names the key that takes it, as leftoverRefusal does on a line
	// that selected no provider: `fe80` is told an IPv6 start needs a colon
	// beside being read as a peer.
	for _, refusal := range refused {
		writeRedirectWhy(&why, refusal.Why())
	}
search:
	for _, entries := range [][]RedirectEntry{own, operations.provider.Redirect} {
		taking, outcome := readRedirect(&operations, entries, word)
		switch outcome {
		case redirectKeyed:
			writeRedirectWhy(&why, taking.why)
			writeRedirectStage(&fix, taking)
			return opererr.New(problem.String(), why.String(), redact.Command(fix.String()))
		case redirectKeyless:
			break search
		case redirectPassed, redirectUnspecified:
		}
	}
	if len(choices) > 0 {
		writeLimitUsage(&fix, path, choices[0].Key)
	}
	return opererr.New(problem.String(), why.String(), redact.Command(fix.String()))
}

// mergedViewNamed answers the view word names on a line that reads line, the
// command's set merged with the selected provider's: one of its operations
// that takes no argument, or one of path's own pipe aliases.
func mergedViewNamed(line *lineOperations, path, word string) (string, bool) {
	name := strings.ToLower(word)
	if filter, declared := line.set.byName[name]; declared {
		if filter.Argument == ArgNone {
			return filter.Name, true
		}
	}
	set, held := aliasRegistry.lookup(path)
	if !held {
		return "", false
	}
	if _, alias := set.byName[name]; alias {
		return name, true
	}
	return "", false
}

// keyWhy answers the sentence of the first entry naming key, read through
// each list of redirect entries in turn, and false when no entry names it or
// the one that does states no sentence.
func keyWhy(key string, redirects ...[]RedirectEntry) (string, bool) {
	for _, entries := range redirects {
		for _, entry := range entries {
			if entry.Key != key {
				continue
			}
			if entry.Why == "" {
				return "", false
			}
			return entry.Why, true
		}
	}
	return "", false
}

// choicesExcept answers choices without the one whose key is key.
func choicesExcept(choices []SelectorChoice, key string) []SelectorChoice {
	kept := make([]SelectorChoice, 0, len(choices))
	for _, choice := range choices {
		if choice.Key == key {
			continue
		}
		kept = append(kept, choice)
	}
	return kept
}

// writeTypedLine writes every word of line as the operator typed it, the head
// then the tail, each cut to echoMax (echoValue), for a refusal's problem to
// quote.
func writeTypedLine(tb *textbuf.Buffer, line leftoverLine) {
	for _, word := range slices.Concat(line.head, line.tail) {
		if tb.Len() > 0 {
			tb.Byte(' ')
		}
		tb.Str(echoValue(word))
	}
}

// redirectEntryRefusal is the refusal of the redirect entry at position.
func redirectEntryRefusal(position, fault, why string) error {
	var problem, fix textbuf.Buffer
	problem.Str("leftover-word redirect entry ").Str(position).Str(" ").Str(fault)
	fix.Str("correct entry ").Str(position).Str(" of the leftover-word redirect")
	return opererr.New(problem.String(), why, fix.String())
}
