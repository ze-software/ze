// Design: docs/architecture/api/commands.md — per-command declarations: default selector and retired spellings
// Related: value_kind.go — the kinds a typed placeholder is judged by
// Related: view_child.go — the command paths a plugin's declarations record
// Related: column_order.go — declarationRegistry, the store both registries use

package command

import (
	"errors"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// selectorKind is which of the two default selectors a command declares.
type selectorKind uint8

const (
	selectorUnspecified selectorKind = iota
	selectorKey
	selectorFirst
	selectorChoices
)

// DefaultSelector is what one word typed after a command stands for: the value
// of one of its `| limit` keys, the value of the first of several keys whose
// type accepts it, or the count of `| first <n>`. Build it with SelectByKey,
// SelectByFirstAccepting or SelectFirst; the zero value declares nothing.
type DefaultSelector struct {
	kind    selectorKind
	key     string
	choices []SelectorChoice
}

// SelectorChoice is one `| limit` key a word typed after a command may be the
// value of, and the value kind that judges whether the word is meant for it.
// Kind empty judges the word by the key's own type. A Kind of its own is
// narrower than the key's type: `show bgp rib` takes as its prefix-text key
// only a word that can begin an IP prefix (`10.0.`), while `| limit prefix`
// typed in full takes any text. An external plugin declares the same choice as
// rpc.SelectorChoiceDecl (declaredSelector converts it).
type SelectorChoice struct {
	Key  string
	Kind string
}

// SelectByKey is the default selector that makes the word the value of the
// command's `| limit <key>`.
func SelectByKey(key string) DefaultSelector {
	return DefaultSelector{kind: selectorKey, key: strings.ToLower(key)}
}

// SelectByFirstAccepting is the default selector that makes the word the value
// of the first choice, in the order given, whose kind accepts it: `show bgp
// rib 10.1.1.1` runs as `| limit longest-match 10.1.1.1` and `show bgp rib
// 10.0.0.0/8` as `| limit exact 10.0.0.0/8`. A word no choice accepts is
// refused, and the refusal's fix types the word for the key the first choice
// kind's Belongs names for it, when the command's `| limit` declares that key
// and the key's type accepts the word (writeChoiceFix, tail_judgment.go).
func SelectByFirstAccepting(choices ...SelectorChoice) DefaultSelector {
	held := make([]SelectorChoice, 0, len(choices))
	for _, choice := range choices {
		held = append(held, SelectorChoice{Key: strings.ToLower(choice.Key), Kind: choice.Kind})
	}
	return DefaultSelector{kind: selectorChoices, choices: held}
}

// SelectFirst is the default selector that makes the word the count of
// `| first <n>` (`show log recent 50`).
func SelectFirst() DefaultSelector {
	return DefaultSelector{kind: selectorFirst}
}

// Key answers the `| limit` key the selector names, and false for `| first`,
// for a selector of several choices (Choices) and for the zero value.
func (s DefaultSelector) Key() (string, bool) {
	if s.kind != selectorKey {
		return "", false
	}
	return s.key, true
}

// Choices answers the choices of a SelectByFirstAccepting selector, in their
// order, and nil for any other selector.
func (s DefaultSelector) Choices() []SelectorChoice {
	if s.kind != selectorChoices {
		return nil
	}
	return slices.Clone(s.choices)
}

// Keys answers every `| limit` key the selector may rewrite a word to: the one
// key of SelectByKey, the keys of SelectByFirstAccepting in order, and nil for
// `| first` and the zero value.
func (s DefaultSelector) Keys() []string {
	switch s.kind {
	case selectorKey:
		return []string{s.key}
	case selectorChoices:
		keys := make([]string, 0, len(s.choices))
		for _, choice := range s.choices {
			keys = append(keys, choice.Key)
		}
		return keys
	case selectorFirst, selectorUnspecified:
		return nil
	}
	return nil
}

// IsFirst reports whether the selector is the `| first <n>` count.
func (s DefaultSelector) IsFirst() bool { return s.kind == selectorFirst }

// String names the selector as the pipe it rewrites to, for a conflict report.
func (s DefaultSelector) String() string {
	switch s.kind {
	case selectorKey:
		return "| limit " + s.key
	case selectorChoices:
		return "| limit " + textbuf.Join(s.Keys(), " or ")
	case selectorFirst:
		return "| first"
	case selectorUnspecified:
		return "no selector"
	}
	return "no selector"
}

// defaultSelectorRegistry holds each command's default selector by exact path:
// a selector belongs to one command and is never inherited by a child.
var defaultSelectorRegistry = newDeclarationRegistry("default selector",
	func(s DefaultSelector) bool { return s.kind == selectorUnspecified })

// RegisterDefaultSelector declares, from init(), the default selector of each
// command path. Two packages declaring two different selectors for one command
// panic with BUG (declarationRegistry.declare), and so does a zero selector or
// a malformed key. Whether the key is one of the command's `| limit` keys is
// judged by the registry walk test, because init() order lets the selector
// register before the command's pipe filters.
func RegisterDefaultSelector(commands []string, selector DefaultSelector) {
	if refusal := selectorRefusal(selector); refusal != "" {
		panic("BUG: command.RegisterDefaultSelector: " + refusal)
	}
	defaultSelectorRegistry.declare(commands, selector)
}

// selectorRefusal answers why a selector cannot be declared, or "".
func selectorRefusal(selector DefaultSelector) string {
	switch selector.kind {
	case selectorKey:
		if !validPipeFilterKey(selector.key) {
			return "default selector key " + selector.key + " is not a lowercase token"
		}
		return ""
	case selectorChoices:
		return choicesRefusal(selector.choices)
	case selectorFirst:
		return ""
	case selectorUnspecified:
		return "a default selector is SelectByKey, SelectByFirstAccepting or SelectFirst, never the zero value"
	}
	return "a default selector is SelectByKey, SelectByFirstAccepting or SelectFirst"
}

// choicesRefusal answers why the choices of a SelectByFirstAccepting selector
// cannot be declared, or "": two or more choices are owed, each key a lowercase
// token named once, each own kind empty or a lowercase token. Whether a key is
// one of the command's `| limit` keys and a kind is registered is judged by the
// registry walk test, because init() order is not controlled.
func choicesRefusal(choices []SelectorChoice) string {
	if len(choices) < 2 {
		return "a default selector of choices names two or more keys; one key is SelectByKey"
	}
	seen := make(map[string]bool, len(choices))
	for _, choice := range choices {
		if !validPipeFilterKey(choice.Key) {
			return "default selector key " + choice.Key + " is not a lowercase token"
		}
		if seen[choice.Key] {
			return "default selector key " + choice.Key + " is named twice"
		}
		seen[choice.Key] = true
		if choice.Kind == "" {
			continue
		}
		if !validPipeFilterKey(choice.Kind) {
			return "default selector kind " + choice.Kind + " of key " + choice.Key + " is not a lowercase token"
		}
	}
	return ""
}

// DefaultSelectorForCommand answers the default selector declared on exactly
// command, and false when it declares none.
func DefaultSelectorForCommand(command string) (DefaultSelector, bool) {
	selector, found := defaultSelectorRegistry.get(command)
	if !found {
		return DefaultSelector{}, false
	}
	if selector.kind == selectorUnspecified {
		return DefaultSelector{}, false
	}
	return selector, true
}

// RetiredSpelling is one spelling a command no longer accepts: the words typed
// after the command (Pattern), the sentence its refusal gives (Why) and the
// line that replaces it (Replacement). The grammar is rpc.RetiredSpellingDecl's,
// which an external plugin sends.
type RetiredSpelling struct {
	Pattern     string
	Why         string
	Replacement string
}

// retiredEntry is a declared spelling with its parsed form.
type retiredEntry struct {
	spelling RetiredSpelling
	form     rpc.RetiredForm
}

// retiredSet is the retired spellings of one command.
type retiredSet struct {
	entries []retiredEntry
}

// String names the patterns, for a conflict report between two declarations.
func (s retiredSet) String() string {
	patterns := make([]string, 0, len(s.entries))
	for i := range s.entries {
		patterns = append(patterns, s.entries[i].spelling.Pattern)
	}
	return textbuf.Join(patterns, ", ")
}

// retiredSpellingRegistry holds each command's retired spellings by exact path.
var retiredSpellingRegistry = newDeclarationRegistry("retired spelling list",
	func(s retiredSet) bool { return len(s.entries) == 0 })

// RegisterRetiredSpellings declares, from init(), the retired spellings of each
// command path. A malformed pattern or replacement, a first word `*`, a
// placeholder the replacement does not place in a `| limit` value, an empty
// why or replacement, two patterns of one shape, and two packages declaring
// two different lists for one command each panic with BUG. Whether a
// placeholder's key is a typed `| limit` key of the command is judged by the
// registry walk test, because init() order is not controlled; until then a
// placeholder whose key names no registered kind matches no word.
func RegisterRetiredSpellings(commands []string, spellings ...RetiredSpelling) {
	set, err := retiredSetFrom(spellings)
	if err != nil {
		panic("BUG: command.RegisterRetiredSpellings: " + err.Error())
	}
	retiredSpellingRegistry.declare(commands, set)
}

// retiredSetFrom parses spellings into a set, refusing what no registry state
// can make right.
func retiredSetFrom(spellings []RetiredSpelling) (retiredSet, error) {
	set := retiredSet{entries: make([]retiredEntry, 0, len(spellings))}
	shapes := make(map[string]string, len(spellings))
	for _, spelling := range spellings {
		if strings.TrimSpace(spelling.Why) == "" {
			return retiredSet{}, errors.New("retired spelling " + spelling.Pattern + " has no why")
		}
		form, err := rpc.ParseRetiredSpelling(spelling.Pattern, spelling.Replacement)
		if err != nil {
			return retiredSet{}, err
		}
		if earlier, twice := shapes[form.Shape]; twice {
			return retiredSet{}, errors.New("retired spellings " + earlier + " and " + spelling.Pattern +
				" have one shape, " + form.Shape)
		}
		shapes[form.Shape] = spelling.Pattern
		set.entries = append(set.entries, retiredEntry{spelling: spelling, form: form})
	}
	return set, nil
}

// PluginCommandDeclaration is what a caller outside this repository declares
// about one of its commands beside its answer shape: its default selector and
// its retired spellings. Every declared command carries one, so the command's
// path is recorded for the view-named-like-a-child check.
type PluginCommandDeclaration struct {
	Command          string
	DefaultSelector  DefaultSelector
	RetiredSpellings []RetiredSpelling
}

// PluginCommandDeclarationsFromDecls converts Stage 1 command entries into
// what RegisterPluginCommandDeclarations writes. rpc.ValidateCommandDeclarations
// has judged the members before this point.
func PluginCommandDeclarationsFromDecls(commands []rpc.CommandDecl) []PluginCommandDeclaration {
	declared := make([]PluginCommandDeclaration, 0, len(commands))
	for i := range commands {
		c := &commands[i]
		declaration := PluginCommandDeclaration{Command: c.Name, DefaultSelector: declaredSelector(c)}
		for _, spelling := range c.RetiredSpellings {
			declaration.RetiredSpellings = append(declaration.RetiredSpellings, RetiredSpelling(spelling))
		}
		declared = append(declared, declaration)
	}
	return declared
}

// declaredSelector converts the default selector one Stage 1 command entry
// declares into the selector an in-process owner registers for the same
// meaning: SelectByFirstAccepting for its choices, in their order, SelectFirst
// for first, and SelectByKey for one key. The zero DefaultSelector it answers
// for an entry that declares none is what the selector registry holds as no
// declaration (defaultSelectorRegistry), never a selector of its own.
func declaredSelector(c *rpc.CommandDecl) DefaultSelector {
	if len(c.DefaultSelectorChoices) > 0 {
		choices := make([]SelectorChoice, 0, len(c.DefaultSelectorChoices))
		for _, choice := range c.DefaultSelectorChoices {
			choices = append(choices, SelectorChoice(choice))
		}
		return SelectByFirstAccepting(choices...)
	}
	switch selector := strings.ToLower(strings.TrimSpace(c.DefaultSelector)); selector {
	case "":
		return DefaultSelector{}
	case rpc.DefaultSelectorFirst:
		return SelectFirst()
	default:
		return SelectByKey(selector)
	}
}

// RegisterPluginCommandDeclarations records the commands of a caller outside
// this repository and declares their default selectors and retired spellings,
// under the owner's name. It reports a bad declaration rather than panicking:
// a command whose parent registers a view named like its last word (the view
// is unreachable but through the pipe), a selector or list a path already
// holds with another value, and a list no registry state can make right.
// Nothing survives a refusal: the first error withdraws what this call wrote.
//
// The caller MUST serialize two owners' registrations, as plugin startup does
// (startupRegistrationMu), and MUST call UnregisterPluginCommandDeclarations
// when the owner stops or its startup is rolled back.
func RegisterPluginCommandDeclarations(owner string, declared []PluginCommandDeclaration) error {
	for _, declaration := range declared {
		if refusal := registerCommandPathFor(owner, declaration.Command); refusal != nil {
			UnregisterPluginCommandDeclarations(owner)
			return refusal
		}
		if err := defaultSelectorRegistry.declareFor(owner, declaration.Command, declaration.DefaultSelector); err != nil {
			UnregisterPluginCommandDeclarations(owner)
			return err
		}
		set, err := retiredSetFrom(declaration.RetiredSpellings)
		if err != nil {
			UnregisterPluginCommandDeclarations(owner)
			return err
		}
		if err := retiredSpellingRegistry.declareFor(owner, declaration.Command, set); err != nil {
			UnregisterPluginCommandDeclarations(owner)
			return err
		}
	}
	return nil
}

// UnregisterPluginCommandDeclarations takes back every command path, default
// selector and retired-spelling list the owner declared. It MUST be called on
// every path that takes back the owner's answer shapes. It reports nothing.
//
// Safe for concurrent use.
func UnregisterPluginCommandDeclarations(owner string) {
	defaultSelectorRegistry.withdraw(owner)
	retiredSpellingRegistry.withdraw(owner)
	unregisterPluginCommandPaths(owner)
}

// RetiredOutcome is what MatchRetiredSpelling answers for a tail.
type RetiredOutcome struct {
	// Matched reports that one declared spelling answers the tail.
	Matched bool
	// Why is the matched spelling's sentence.
	Why string
	// Fix is the matched spelling's replacement, its typed placeholders filled
	// with the canonical values their kinds answered.
	Fix string
	// Refused holds each value kind that refused a word of a pattern whose
	// literal words matched, with the reason its check gave, sorted by kind,
	// so a refusal can say why the word is not of that kind (KindRefusal.Why):
	// the leftover-word refusal when no pattern matched, and RetiredRefusal
	// when one did, which then names only the kinds of patterns more specific
	// than the one that answered.
	Refused []KindRefusal
}

// MatchRetiredSpelling matches the words left over after command (tail) with
// the retired spellings declared on exactly command:
//
//   - a pattern matches only the whole tail, word for word;
//   - a literal word matches its text without regard to case, an any-word
//     any one word, and a typed placeholder a word only when the value its
//     replacement gives the bound `| limit` key passes that key's value kind,
//     whose canonical answer goes into the fix;
//   - among the matching patterns the most specific wins, compared word by
//     word from the left (literal, then typed placeholder, then any-word),
//     whatever order they were declared in;
//   - when two or more equally specific patterns match, none of them answers
//     and the next less specific matching pattern does, or none.
//
// No word reaches a fix unless a typed placeholder's kind accepted it.
//
// Safe for concurrent use.
func MatchRetiredSpelling(command string, tail []string) RetiredOutcome {
	set, found := retiredSpellingRegistry.get(command)
	// refuse-by-default: guards RetiredOutcome -- a command that declares no retired spelling has none to match, so Matched stays false and the caller goes on to the operation-word refusal, the default key and the leftover-word refusal.
	if !found {
		return RetiredOutcome{}
	}
	if len(set.entries) == 0 {
		return RetiredOutcome{}
	}
	if len(tail) == 0 {
		return RetiredOutcome{}
	}
	keyKinds := limitKeyKinds(command)
	// Fill stops at the first placeholder value its judge refuses, so after a
	// Fill that failed, reason holds the reason that refusal's check gave.
	var reason string
	judge := func(key, value string) (string, bool) {
		canonical, refusedBecause, accepted := judgeByKind(keyKinds, key, value)
		reason = refusedBecause
		return canonical, accepted
	}
	type candidate struct {
		rank []int
		why  string
		fix  string
	}
	var candidates []candidate
	var refused []refusedPattern
	for i := range set.entries {
		entry := &set.entries[i]
		if !entry.form.LiteralsMatch(tail) {
			continue
		}
		fix, refusedKey, ok := entry.form.Fill(tail, judge)
		if !ok {
			if kind := keyKinds[refusedKey]; kind != "" {
				refused = append(refused, refusedPattern{
					rank: patternRank(entry.form), refusal: KindRefusal{Kind: kind, Reason: reason},
				})
			}
			continue
		}
		candidates = append(candidates, candidate{rank: patternRank(entry.form), why: entry.spelling.Why, fix: fix})
	}
	slices.SortStableFunc(candidates, func(a, b candidate) int { return slices.Compare(b.rank, a.rank) })
	for i := 0; i < len(candidates); {
		j := i + 1
		for j < len(candidates) && slices.Equal(candidates[j].rank, candidates[i].rank) {
			j++
		}
		if j-i == 1 {
			return RetiredOutcome{
				Matched: true, Why: candidates[i].why, Fix: candidates[i].fix,
				Refused: refusedKindsAbove(refused, candidates[i].rank),
			}
		}
		i = j
	}
	return RetiredOutcome{Refused: refusedKindsAbove(refused, nil)}
}

// refusedPattern is a pattern whose literal words matched a tail and whose
// typed placeholder's kind refused its word, for the reason it gave.
type refusedPattern struct {
	rank    []int
	refusal KindRefusal
}

// refusedKindsAbove answers, sorted by kind and each once, the refusals of the
// refused patterns more specific than the pattern that answered (rank
// answered). Only
// such a refusal explains why the answer is not a more specific spelling: a
// kind refused at the answering pattern's own specificity, such as `roa
// <prefix>` refusing the 64500 that `roa <asn>` accepted, says nothing about
// the line. A nil answered means no pattern answered, and every refused kind
// is named. The ranks compared all have the tail's length, since a pattern
// matches only the whole tail.
func refusedKindsAbove(refused []refusedPattern, answered []int) []KindRefusal {
	var refusals []KindRefusal
	for i := range refused {
		if answered != nil {
			if slices.Compare(refused[i].rank, answered) <= 0 {
				continue
			}
		}
		if slices.Contains(refusals, refused[i].refusal) {
			continue
		}
		refusals = append(refusals, refused[i].refusal)
	}
	slices.SortFunc(refusals, compareKindRefusals)
	return refusals
}

// compareKindRefusals orders refusals by kind, then by reason, so a refusal
// that names several reads them in the same order on every run.
func compareKindRefusals(a, b KindRefusal) int {
	if order := strings.Compare(a.Kind, b.Kind); order != 0 {
		return order
	}
	return strings.Compare(a.Reason, b.Reason)
}

// patternRank is the specificity of each word of a pattern, left to right.
func patternRank(form rpc.RetiredForm) []int {
	rank := make([]int, len(form.Words))
	for i := range form.Words {
		rank[i] = form.Words[i].Kind.Specificity()
	}
	return rank
}

// limitKeyKinds answers the value kinds of command's `| limit` keys.
func limitKeyKinds(command string) map[string]string {
	set, found := lookupPipeFilters(command)
	// refuse-by-default: guards MatchRetiredSpelling -- no pipe filters means no typed key, so judgeByKind refuses every placeholder word.
	if !found {
		return nil
	}
	return set.byName[pipeNameLimit].KeyKinds
}

// RetiredRefusal is the operator error of a matched retired spelling: the
// command and the whole tail, each word bounded, the declared why followed by
// why each value kind that refused a word refused it, the reason its check
// gave or else what the kind expects (KindRefusal.Why, as the leftover-word
// refusal says it), and the filled replacement as the fix. `show bgp rpki roa
// foo` is answered by `roa *`, whose fix carries usage text, so the why says
// what a prefix is, the form `roa <prefix>` refused.
func RetiredRefusal(command string, tail []string, outcome RetiredOutcome) *opererr.Error {
	var typed textbuf.Buffer
	typed.Str(command)
	for _, word := range tail {
		typed.Byte(' ').Str(echoValue(word))
	}
	var problem textbuf.Buffer
	problem.Quoted(redact.Command(typed.String())).Str(" is a retired spelling")
	var why textbuf.Buffer
	why.Str(outcome.Why)
	for _, refused := range outcome.Refused {
		if sentence := refused.Why(); sentence != "" {
			why.Str("; ").Str(sentence)
		}
	}
	return opererr.New(problem.String(), why.String(), redact.Command(outcome.Fix))
}
