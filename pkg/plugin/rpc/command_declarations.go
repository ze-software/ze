// Design: docs/architecture/api/process-protocol.md — Stage 1 per-command declarations (default selector, key values)
// Related: types.go — CommandDecl and PipeDecl, which carry the members judged here

package rpc

import (
	"errors"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// DefaultSelectorFirst is the default-selector value that makes the one word
// typed after a command the count of `| first <n>`, in place of the value of a
// `| limit` key.
const DefaultSelectorFirst = "first"

// LimitOperation is the keyed pipe operation whose keys a default selector
// names.
const LimitOperation = "limit"

const (
	// valueKindNameLenMax bounds the name of a value kind a key declares.
	valueKindNameLenMax = 64
	// declaredEchoMax bounds a declared value quoted back in a refusal.
	declaredEchoMax = 64
)

// KeyValueDecl names the value kind of one key of a keyed pipe operation: the
// check the dispatcher runs on `| <name> <key> <value>` before the command
// runs, the words its refusal uses, and the values Tab offers.
//
// JSON: {"key":"prefix","kind":"ip-prefix"}.
type KeyValueDecl struct {
	Key  string `json:"key"`
	Kind string `json:"kind"`
}

// SelectorChoiceDecl is one choice of a default selector of several keys
// (CommandDecl.DefaultSelectorChoices): a key of the command's `| limit`
// operation that one word typed after the command may be the value of, and the
// value kind that judges whether the word is meant for it. Kind empty judges
// the word by the key's own kind (key-values). A Kind of its own is narrower
// than the key's: `show bgp rib` takes as its prefix-text key only a word that
// can begin an IP prefix (`10.0.`), while `| limit prefix` typed in full takes
// any text. The kind's answer is then judged by the key's own kind, so the
// rewritten line passes the judgment the pipe form typed in full passes.
//
// JSON: {"key":"prefix","kind":"ip-prefix-fragment"}.
type SelectorChoiceDecl struct {
	Key  string `json:"key"`
	Kind string `json:"kind,omitempty"`
}

// DeclaresDefaultSelector reports whether c declares a default selector of
// either form: one key or `first` (DefaultSelector), or several choices
// (DefaultSelectorChoices). A command that declares one reads no positional
// word: the dispatcher rewrites or refuses every word typed after it.
func (c *CommandDecl) DeclaresDefaultSelector() bool {
	if strings.TrimSpace(c.DefaultSelector) != "" {
		return true
	}
	return len(c.DefaultSelectorChoices) > 0
}

// commandLimit is what one command's `| limit` operation declares in a Stage 1
// message: its keys, and the value kind each key names.
type commandLimit struct {
	keys  map[string]bool
	kinds map[string]string
}

// ValidateCommandDeclarations judges the per-command members of a Stage 1
// message that only the message itself can answer: `key-values` on a pipe
// entry, and `default-selector`, `default-selector-choices` and
// `leftover-redirect` on a command entry.
// Whether a named value kind is registered is the engine's question, asked
// after this one.
//
// Each refusal names the member, the command or pipe and the value:
//
//   - key-values on an entry with no keys, naming a key the entry does not
//     declare, naming one key twice, naming a malformed kind, or leaving one of
//     the entry's keys without a kind;
//   - a default-selector on a command whose `| limit` operation declares no
//     keys, or naming neither one of those keys nor `first`;
//   - default-selector-choices beside a default-selector, of fewer than two
//     choices, naming a key the command's `| limit` operation does not declare
//     or one key twice, naming a key that declares no value kind, or giving a
//     malformed kind;
//   - leftover-redirect of more than RedirectEntriesMax entries, an entry
//     whose why is empty, longer than RedirectWhyLenMax or holds a control
//     character, or an entry naming a key the command's `| limit` operation
//     does not declare.
//
// A keyed `| limit` operation with no key-values at all, and a command with
// `| limit` keys and no default-selector, are not refused here yet: every
// in-tree plugin that declares keys types them first.
func ValidateCommandDeclarations(commands []CommandDecl, pipes []PipeDecl) error {
	limits := make(map[string]commandLimit, len(commands))
	for i := range pipes {
		p := &pipes[i]
		if err := validateKeyValues(p); err != nil {
			return err
		}
		if p.Argument == "" {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(p.Name), LimitOperation) {
			continue
		}
		if len(p.Keys) == 0 {
			continue
		}
		limit := commandLimit{keys: make(map[string]bool, len(p.Keys)), kinds: make(map[string]string, len(p.KeyValues))}
		for _, key := range p.Keys {
			limit.keys[strings.ToLower(key)] = true
		}
		for _, kv := range p.KeyValues {
			limit.kinds[strings.ToLower(kv.Key)] = kv.Kind
		}
		limits[declaredPath(p.Command)] = limit
	}
	for i := range commands {
		c := &commands[i]
		limit := limits[declaredPath(c.Name)]
		if err := validateDefaultSelector(c, limit); err != nil {
			return err
		}
		if err := validateLeftoverRedirect(c, limit); err != nil {
			return err
		}
	}
	return nil
}

// validateLeftoverRedirect judges what the message alone answers of the
// leftover-redirect member of one command: its bounds (ValidateRedirectBounds),
// because it is read off a connection, and each key it names among the keys
// of the command's `| limit` operation in this message, which the registry
// walk judges for an in-process owner after every init() but a Stage 1 plugin
// arrives too late for. The shape of each entry and whether each kind is
// registered are the engine's to answer, after this. The loop ends at the
// first refusal, and ValidateRedirectBounds has bounded the entries it walks.
func validateLeftoverRedirect(c *CommandDecl, limit commandLimit) error {
	if len(c.LeftoverRedirect) == 0 {
		return nil
	}
	var head textbuf.Buffer
	head.Str("command ").Quoted(declaredEcho(c.Name)).Str(" leftover-redirect ")
	if err := ValidateRedirectBounds(c.LeftoverRedirect); err != nil {
		return errors.New(head.Str(err.Error()).String())
	}
	for i := range c.LeftoverRedirect {
		entry := &c.LeftoverRedirect[i]
		if entry.Key == "" {
			continue
		}
		if limit.keys[strings.ToLower(entry.Key)] {
			continue
		}
		return errors.New(head.Str("entry ").Int(int64(i + 1)).Str(" names key ").Quoted(declaredEcho(entry.Key)).
			Str(", which the command's | limit operation does not declare; a leftover word is redirected to a key the operator can type").String())
	}
	return nil
}

// validateKeyValues judges the key-values member of one pipe entry.
func validateKeyValues(p *PipeDecl) error {
	if len(p.KeyValues) == 0 {
		return nil
	}
	if len(p.Keys) == 0 {
		var tb textbuf.Buffer
		return errors.New(tb.Str("pipe ").Quoted(declaredEcho(p.Name)).Str(" on ").Quoted(declaredEcho(p.Command)).
			Str(" declares key-values but no keys; key-values types the keys of a keyed operation").String())
	}
	declared := make(map[string]bool, len(p.Keys))
	for _, key := range p.Keys {
		declared[strings.ToLower(key)] = true
	}
	typed := make(map[string]bool, len(p.KeyValues))
	for _, kv := range p.KeyValues {
		key := strings.ToLower(kv.Key)
		var tb textbuf.Buffer
		tb.Str("pipe ").Quoted(declaredEcho(p.Name)).Str(" on ").Quoted(declaredEcho(p.Command)).Str(" key-values ")
		if !declared[key] {
			return errors.New(tb.Str("names key ").Quoted(declaredEcho(kv.Key)).Str(", which its keys do not declare").String())
		}
		if typed[key] {
			return errors.New(tb.Str("names key ").Quoted(declaredEcho(kv.Key)).Str(" twice").String())
		}
		if !validDeclaredToken(kv.Kind, valueKindNameLenMax) {
			return errors.New(tb.Str("gives key ").Str(key).Str(" the kind ").Quoted(declaredEcho(kv.Kind)).
				Str(", which is not a lowercase token [a-z][a-z0-9-]* of 1 to 64 bytes").String())
		}
		typed[key] = true
	}
	for _, key := range p.Keys {
		if !typed[strings.ToLower(key)] {
			var tb textbuf.Buffer
			return errors.New(tb.Str("pipe ").Quoted(declaredEcho(p.Name)).Str(" on ").Quoted(declaredEcho(p.Command)).
				Str(" key-values leaves key ").Quoted(declaredEcho(key)).Str(" without a kind").String())
		}
	}
	return nil
}

// validateDefaultSelector judges the default-selector and
// default-selector-choices members of one command.
func validateDefaultSelector(c *CommandDecl, limit commandLimit) error {
	if len(c.DefaultSelectorChoices) > 0 {
		return validateSelectorChoices(c, limit)
	}
	selector := strings.ToLower(strings.TrimSpace(c.DefaultSelector))
	if selector == "" {
		return nil
	}
	var tb textbuf.Buffer
	tb.Str("command ").Quoted(declaredEcho(c.Name)).Str(" default-selector ").Quoted(declaredEcho(c.DefaultSelector))
	if len(limit.keys) == 0 {
		return errors.New(tb.Str(": the command's | limit operation declares no keys, so it has no default selector").String())
	}
	if selector == DefaultSelectorFirst {
		return nil
	}
	if !limit.keys[selector] {
		return errors.New(tb.Str(" names neither a key of the command's | limit operation nor first").String())
	}
	return nil
}

// validateSelectorChoices judges the default-selector-choices member of one
// command: never beside default-selector, two or more choices, each a key of
// the command's `| limit` operation named once and typed in key-values, each
// own kind empty or a lowercase token. Whether an own kind is registered is the
// engine's to answer (internal/component/plugin/server
// validateCommandDeclarations). The loop ends at the first refusal, so it runs
// at most once per declared key, plus one, whatever the plugin sent.
func validateSelectorChoices(c *CommandDecl, limit commandLimit) error {
	var head textbuf.Buffer
	head.Str("command ").Quoted(declaredEcho(c.Name)).Str(" default-selector-choices")
	if strings.TrimSpace(c.DefaultSelector) != "" {
		return errors.New(head.Str(" beside default-selector ").Quoted(declaredEcho(c.DefaultSelector)).
			Str(": a command declares one default selector, a key, first, or two or more choices").String())
	}
	if len(limit.keys) == 0 {
		return errors.New(head.Str(": the command's | limit operation declares no keys, so it has no default selector").String())
	}
	if len(c.DefaultSelectorChoices) < 2 {
		return errors.New(head.Str(" names one key; a selector of one key is default-selector").String())
	}
	named := make(map[string]bool, len(limit.keys))
	for i := range c.DefaultSelectorChoices {
		choice := &c.DefaultSelectorChoices[i]
		key := strings.ToLower(choice.Key)
		if !limit.keys[key] {
			return errors.New(head.Str(" names key ").Quoted(declaredEcho(choice.Key)).
				Str(", which the command's | limit operation does not declare").String())
		}
		if named[key] {
			return errors.New(head.Str(" names key ").Quoted(declaredEcho(choice.Key)).Str(" twice").String())
		}
		named[key] = true
		if limit.kinds[key] == "" {
			return errors.New(head.Str(" names key ").Str(key).
				Str(", which declares no value kind in key-values; an untyped key would take every word and leave the choices after it unjudged").String())
		}
		if choice.Kind == "" {
			continue
		}
		if !validDeclaredToken(choice.Kind, valueKindNameLenMax) {
			return errors.New(head.Str(" gives key ").Str(key).Str(" the kind ").Quoted(declaredEcho(choice.Kind)).
				Str(", which is not a lowercase token [a-z][a-z0-9-]* of 1 to 64 bytes").String())
		}
	}
	return nil
}

// declaredPath is the one spelling a declared command path is compared under.
func declaredPath(path string) string {
	return strings.ToLower(strings.Join(strings.Fields(path), " "))
}

// validDeclaredToken reports whether token is a lowercase token
// [a-z][a-z0-9-]* of 1 to lenMax bytes.
func validDeclaredToken(token string, lenMax int) bool {
	if token == "" {
		return false
	}
	if len(token) > lenMax {
		return false
	}
	for i := range len(token) {
		ch := token[i]
		if ch >= 'a' && ch <= 'z' {
			continue
		}
		if i > 0 && ch >= '0' && ch <= '9' {
			continue
		}
		if i > 0 && ch == '-' {
			continue
		}
		return false
	}
	return true
}

// declaredEcho bounds a declared value quoted back in a refusal, so a plugin
// cannot write an unbounded string into the daemon log.
func declaredEcho(value string) string {
	if len(value) <= declaredEchoMax {
		return value
	}
	return value[:declaredEchoMax] + "..."
}
