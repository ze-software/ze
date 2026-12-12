// Design: docs/architecture/api/commands.md — per-command declarations: value kinds of `| limit` keys
// Related: register.go — registers the kind and names it on `show data cat | limit key`
// Related: storage_data.go — dataCat, the handler that reads the accepted key

package cli

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// valueKindStoreKey is the value kind of `show data cat | limit key`: a raw
// store key, such as meta/instance/name.
const valueKindStoreKey = "store-key"

// storeKeyKind is the kind registered under valueKindStoreKey. It is judged by
// form alone, with the store's own rule (storage.ValidKey), so it accepts every
// key a store read accepts, spaces, control characters and any length
// included: the generic name kind would refuse a stored key holding a space or
// longer than 255 bytes, which `show data cat` read before the dispatcher
// judged it. A well-formed key the store does not hold, or one the tree's file
// system refuses, is the handler's to refuse (the ReadKey error in catAnswer).
var storeKeyKind = command.ValueKind{
	Name:    valueKindStoreKey,
	Check:   checkStoreKey,
	Noun:    "storage key",
	Plural:  "storage keys",
	Example: "meta/instance/name",
	Form: "A storage key is valid UTF-8 text of one or more parts separated by /, such as meta/instance/name, " +
		"with no empty, . or .. part; show data list prints the keys the store holds",
}

// checkStoreKey accepts a key storage.ValidKey accepts, answered as typed.
// Bounded by the value's length; safe for concurrent use.
func checkStoreKey(value string) (string, command.ValueVerdict, string) {
	if err := storage.ValidKey(value); err != nil {
		return "", command.ValueMalformed, ""
	}
	return value, command.ValueAccepted, ""
}
