// Design: docs/architecture/api/process-protocol.md — Stage 1 per-command declarations (protocol providers, leftover-word redirect)
// Related: command_declarations.go — ValidateCommandDeclarations, which judges a command's leftover-redirect
// Related: peer_ready.go — PeerReadyOutput.Check, which shares controlCharacterAt
// Related: types.go — DeclareRegistrationInput.ProtocolProviders and CommandDecl.LeftoverRedirect

package rpc

import (
	"errors"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// The bounds of a Stage 1 provider and redirect declaration. The declaration
// is read off a connection, so each list is bounded before anything reads it,
// as PipeDecl.Keys is. ze-plugin-engine.yang states the same bounds.
const (
	// ProtocolProvidersMax bounds the providers one Stage 1 message declares.
	ProtocolProvidersMax = 16
	// ProviderKeysMax bounds the `| limit` keys one provider adds, as
	// PipeDecl.Keys bounds a command's own.
	ProviderKeysMax = 16
	// ProviderViewsMax bounds the views one provider adds, as the engine
	// bounds a message's pipe entries.
	ProviderViewsMax = 32
	// ProviderFamiliesMax bounds the address families one provider answers.
	ProviderFamiliesMax = 16
	// RedirectEntriesMax bounds the entries of one leftover-word redirect, a
	// command's or a provider's.
	RedirectEntriesMax = 16
	// RedirectWhyLenMax bounds the why sentence of one redirect entry, in
	// bytes, as a command example's summary is bounded.
	RedirectWhyLenMax = 512
)

// RedirectEntryDecl is one entry of a leftover-word redirect: the `| limit`
// key a word left over after a command is the value of, the value kind that
// recognizes the word, and the sentence the refusal's why gives. Kind empty
// judges the word by the key's own kind. Key empty names no key: a word the
// kind takes is a mistyped form of the command's own selector. An entry names
// a key, a kind or both. It is the declaration an in-process owner makes with
// a command.RedirectEntry.
//
// JSON: {"key":"peer","kind":"peer-selection","why":"a peer is selected by name"}.
type RedirectEntryDecl struct {
	Key  string `json:"key,omitempty"`
	Kind string `json:"kind,omitempty"`
	Why  string `json:"why"`
}

// ProtocolProviderDecl declares that the plugin answers, for one protocol, a
// command another owner opened to protocol providers (such as `show rib`): a
// line whose `| limit protocol <protocol>` selects the provider is forwarded
// to HiddenCommand, a command of this same message whose node is hidden. The
// provider's Keys and Views join the command's own only on a line that
// selects the protocol. Protocol is a name the engine registered; a plugin
// cannot add a protocol name. It is the declaration a compiled-in plugin makes
// with command.RegisterProtocolProvider, and a compiled-in plugin sends none.
//
// JSON: {"command":"show rib","protocol":"bgp","hidden-command":"request acme rib",
// "keys":[{"key":"peer","kind":"peer-selection"}],"views":[{"name":"received","argument":"none"}],
// "families":["ipv4/unicast"],"redirect":[{"key":"peer","why":"a peer is selected by name"}]}.
type ProtocolProviderDecl struct {
	Command       string `json:"command"`
	Protocol      string `json:"protocol"`
	HiddenCommand string `json:"hidden-command"`
	// Keys are the `| limit` keys the provider adds, each with the value
	// kind that judges its value, in the order help lists them. At most
	// ProviderKeysMax.
	Keys []KeyValueDecl `json:"keys,omitempty"`
	// Views are the pipe operations the provider adds. At most
	// ProviderViewsMax.
	Views []ProviderViewDecl `json:"views,omitempty"`
	// Families are the canonical address-family names the provider answers;
	// none narrows nothing. At most ProviderFamiliesMax.
	Families []string `json:"families,omitempty"`
	// Redirect is the provider's leftover-word redirect, in its order. At most
	// RedirectEntriesMax.
	Redirect []RedirectEntryDecl `json:"redirect,omitempty"`
}

// ProviderViewDecl is one view a protocol provider adds to the command it
// answers: a pipe operation the provider's hidden command runs, declared as a
// PipeDecl operation is, without its command (the provider's) and without
// keys (a provider's keys are its Keys). Argument is one of the argument
// kinds a PipeDecl operation states.
//
// JSON: {"name":"received","description":"Routes as received.","argument":"none"}.
type ProviderViewDecl struct {
	Name           string `json:"name"`
	Description    string `json:"description,omitempty"`
	Argument       string `json:"argument"`
	ReplacesAnswer bool   `json:"replaces-answer,omitempty"`
}

// ValidateRedirectBounds judges what a redirect read off a connection owes
// before anything else reads it: at most RedirectEntriesMax entries, and each
// entry's why of 1 to RedirectWhyLenMax bytes with no control character, since
// the why reaches an operator's terminal. The shape of each entry (a key or a
// kind, each a lowercase token, no key twice) is the engine's one validator's,
// asked after this one. The refusal names the entry by its position; the
// caller names the redirect it belongs to.
func ValidateRedirectBounds(entries []RedirectEntryDecl) error {
	if len(entries) > RedirectEntriesMax {
		var tb textbuf.Buffer
		return errors.New(tb.Str("holds ").Int(int64(len(entries))).Str(" entries, above the bound of ").
			Int(RedirectEntriesMax).Str("; a redirect is read off a connection, so it is bounded").String())
	}
	for i := range entries {
		why := entries[i].Why
		var tb textbuf.Buffer
		tb.Str("entry ").Int(int64(i + 1))
		if why == "" {
			return errors.New(tb.Str(" gives no why; the why is the sentence the refusal of a leftover word explains it with").String())
		}
		if len(why) > RedirectWhyLenMax {
			return errors.New(tb.Str(" gives a why of ").Int(int64(len(why))).Str(" bytes, above the bound of ").
				Int(RedirectWhyLenMax).String())
		}
		if at, found := controlCharacterAt(why); found {
			return errors.New(tb.Str(" gives a why holding a control character at byte ").Int(int64(at)).
				Str("; the why is one line an operator's terminal prints").String())
		}
	}
	return nil
}

// controlCharacterAt answers the offset of the first control character in
// text, a byte below 0x20 or 0x7f, and false when it holds none.
func controlCharacterAt(text string) (int, bool) {
	for i := range len(text) {
		ch := text[i]
		if ch < 0x20 {
			return i, true
		}
		if ch == 0x7f {
			return i, true
		}
	}
	return 0, false
}
