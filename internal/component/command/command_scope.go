// Design: docs/architecture/api/commands.md — per-command declarations: default selector
// Related: value_kind.go — the kinds a default selector's word is judged by
// Related: view_child.go — the command paths a plugin's declarations record
// Related: column_order.go — declarationRegistry, the store the selector registry uses

package command

import (
	"errors"
	"slices"
	"strings"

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
// narrower than the key's type: `show rib` takes as its prefix-text key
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
// of the first choice, in the order given, whose kind accepts it: `show rib
// 10.1.1.1` runs as `| limit longest-match 10.1.1.1` and `show rib
// 10.0.0.0/8` as `| limit exact 10.0.0.0/8`. A word no choice accepts is
// refused, and the refusal's fix types the word for the key a redirect the
// command's owner registers beside the selector (RegisterLeftoverRedirect), or
// a protocol provider's, takes it as, when the key's type accepts the word
// (writeChoiceFix, tail_judgment.go; writeRedirectFix, leftover_redirect.go).
// No value kind's Belongs is read for it.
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

// EmptyDefaultSelectorsForTest empties the default-selector registry for one
// test and answers the function that restores what it held, which the test
// MUST call when it ends, typically through t.Cleanup. It gives back the
// selectors init() declared (RegisterDefaultSelector,
// RegisterDeclaredCommandDeclarations), so a later test of a binary that
// links their package (plugin/all) still reads them, as
// EmptyPipeFiltersForTest does for the pipe filters. Not safe for concurrent
// use with another test that empties the registry.
func EmptyDefaultSelectorsForTest() (restore func()) {
	return defaultSelectorRegistry.emptyForTest()
}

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

// PluginCommandDeclaration is what a caller outside this repository declares
// about one of its commands beside its answer shape: its default selector and,
// beside it, its leftover-word redirect (none is a command with no redirect),
// the owner-keyed form of RegisterLeftoverRedirect. Every declared command
// carries one, so the command's path is recorded for the
// view-named-like-a-child check. Instance says the command answers in a network
// instance (RegisterInstanceCommand).
type PluginCommandDeclaration struct {
	Command          string
	Instance         bool
	DefaultSelector  DefaultSelector
	LeftoverRedirect []RedirectEntry
}

// PluginCommandDeclarationsFromDecls converts Stage 1 command entries into
// what RegisterPluginCommandDeclarations writes. rpc.ValidateCommandDeclarations
// has judged the members before this point.
func PluginCommandDeclarationsFromDecls(commands []rpc.CommandDecl) []PluginCommandDeclaration {
	declared := make([]PluginCommandDeclaration, 0, len(commands))
	for i := range commands {
		c := &commands[i]
		declaration := PluginCommandDeclaration{
			Command:          c.Name,
			Instance:         c.Instance,
			DefaultSelector:  declaredSelector(c),
			LeftoverRedirect: RedirectEntriesFromDecls(c.LeftoverRedirect),
		}
		declared = append(declared, declaration)
	}
	return declared
}

// declaredSelector converts the default selector one Stage 1 command entry
// declares into the selector an in-process owner registers for the same
// meaning: SelectByFirstAccepting for its choices, in their order, SelectFirst
// for first, and SelectByKey for one key. It answers the zero DefaultSelector
// for an entry that declares none, which neither registration route stores
// (RegisterPluginCommandDeclarations, RegisterDeclaredCommandDeclarations).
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

// RedirectEntriesFromDecls converts the leftover-word redirect one Stage 1
// entry declares (a command's leftover-redirect, or a protocol provider's
// redirect) into the entries an in-process owner registers for the same
// meaning, one entry for each declared one, in the order declared: the first
// entry that takes a word decides its fix (readRedirect), so the order is part
// of the declaration. rpc.ValidateCommandDeclarations has judged the bounds
// before this point; the shape is ValidateLeftoverRedirect's to judge.
func RedirectEntriesFromDecls(decls []rpc.RedirectEntryDecl) []RedirectEntry {
	// refuse-by-default: guards RegisterPluginCommandDeclarations -- no redirect declared answers nil, the value it reads as a command with no redirect, so it registers none
	if len(decls) == 0 {
		return nil
	}
	entries := make([]RedirectEntry, 0, len(decls))
	for _, decl := range decls {
		entries = append(entries, RedirectEntry(decl))
	}
	return entries
}

// RegisterPluginCommandDeclarations records the commands of a caller outside
// this repository and declares their default selectors and leftover-word
// redirects, under the owner's name. It reports a bad declaration rather than
// panicking: a redirect ValidateLeftoverRedirect refuses (judged for every
// command before anything is recorded), a command whose parent registers a
// view named like its last word (the view is unreachable but through the
// pipe), and a selector or a redirect a path already holds with another value,
// or with an equal one another plugin declared. A command that declares no
// selector or no redirect stores none. Nothing survives a refusal: the first
// error withdraws what this call wrote.
//
// The caller MUST serialize two owners' registrations, as plugin startup does
// (startupRegistrationMu), and MUST call UnregisterPluginCommandDeclarations
// when the owner stops or its startup is rolled back.
func RegisterPluginCommandDeclarations(owner string, declared []PluginCommandDeclaration) error {
	for i := range declared {
		if err := ValidateLeftoverRedirect(declared[i].LeftoverRedirect); err != nil {
			return err
		}
	}
	for i := range declared {
		declaration := &declared[i]
		if refusal := registerCommandPathFor(owner, declaration.Command); refusal != nil {
			UnregisterPluginCommandDeclarations(owner)
			return refusal
		}
		if declaration.Instance {
			if err := instanceCommandRegistry.declareFor(owner, declaration.Command, instanceAnswerOne); err != nil {
				UnregisterPluginCommandDeclarations(owner)
				return err
			}
		}
		// A selector is read by exact path and never inherited, so a command
		// that declares none needs no floor: it stores nothing.
		if declaration.DefaultSelector.kind != selectorUnspecified {
			if err := defaultSelectorRegistry.declareFor(owner, declaration.Command, declaration.DefaultSelector); err != nil {
				UnregisterPluginCommandDeclarations(owner)
				return err
			}
		}
		if len(declaration.LeftoverRedirect) == 0 {
			continue
		}
		redirect := slices.Clone(declaration.LeftoverRedirect)
		if err := leftoverRedirectRegistry.declareFor(owner, declaration.Command, redirect); err != nil {
			UnregisterPluginCommandDeclarations(owner)
			return err
		}
	}
	return nil
}

// RegisterDeclaredCommandDeclarations records, from init(), the default
// selectors and leftover-word redirects a compiled-in plugin's own command
// declarations name: the commandDecls() list the plugin also sends at Stage 1,
// converted by the one conversion Stage 1 uses
// (PluginCommandDeclarationsFromDecls). It is the init() sibling of
// RegisterPluginCommandDeclarations, as RegisterDeclaredShapes is of
// RegisterPluginShapes and RegisterDeclaredPipes of RegisterPluginPipeFilters.
//
// It stores through declare, as RegisterDefaultSelector and
// RegisterLeftoverRedirect do, so the plugin's Stage 1 restatement is the
// equal value declareFor accepts with no record under the plugin's name, and
// UnregisterPluginCommandDeclarations on the plugin's stop or rollback leaves
// this declaration in place. A command that declares no selector stores none.
//
// The command paths themselves are not recorded here: the dispatcher records
// every command it serves (RegisterCommandPath), the builtin proxies of the
// plugin's commands included, once every init() has declared its views.
//
// A malformed selector or redirect is refused before anything is stored. Only
// a Ze defect reaches that error, so the caller panics on it; two packages
// declaring two different values for one path panic with BUG in declare.
func RegisterDeclaredCommandDeclarations(commands []rpc.CommandDecl) error {
	declared := PluginCommandDeclarationsFromDecls(commands)
	for i := range declared {
		if err := ValidateLeftoverRedirect(declared[i].LeftoverRedirect); err != nil {
			return err
		}
		if declared[i].DefaultSelector.kind == selectorUnspecified {
			continue
		}
		if refusal := selectorRefusal(declared[i].DefaultSelector); refusal != "" {
			return errors.New(declared[i].Command + ": " + refusal)
		}
	}
	for i := range declared {
		declaration := &declared[i]
		paths := []string{declaration.Command}
		if declaration.Instance {
			RegisterInstanceCommand(declaration.Command)
		}
		if declaration.DefaultSelector.kind != selectorUnspecified {
			defaultSelectorRegistry.declare(paths, declaration.DefaultSelector)
		}
		if len(declaration.LeftoverRedirect) > 0 {
			leftoverRedirectRegistry.declare(paths, slices.Clone(declaration.LeftoverRedirect))
		}
	}
	return nil
}

// UnregisterPluginCommandDeclarations takes back every command path, default
// selector, instance answer and leftover-word redirect the owner declared. It MUST be called on
// every path that takes back the owner's answer shapes. It reports nothing.
//
// Safe for concurrent use.
func UnregisterPluginCommandDeclarations(owner string) {
	defaultSelectorRegistry.withdraw(owner)
	leftoverRedirectRegistry.withdraw(owner)
	instanceCommandRegistry.withdraw(owner)
	unregisterPluginCommandPaths(owner)
}

// limitKeyKinds answers the value kinds of command's `| limit` keys.
func limitKeyKinds(command string) map[string]string {
	set, found := lookupPipeFilters(command)
	// refuse-by-default: guards selectorStage -- no pipe filters means no typed key, so judgeByKind and refuseByKind refuse every word typed as a key's value.
	if !found {
		return nil
	}
	return set.byName[pipeNameLimit].KeyKinds
}
