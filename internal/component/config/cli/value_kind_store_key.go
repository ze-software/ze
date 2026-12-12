// Design: docs/architecture/api/commands.md — per-command declarations: value kinds of `| limit` keys
// Related: register.go — registers the kind and names it on `show config cat | limit id`
// Related: cmd_list.go — dataCatWithStore, the handler that reads the accepted key

package cli

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// valueKindConfigStoreKey is the value kind of `show config cat | limit id`: a
// name the config store can read, a config name (`ze.conf`) or a store key
// under meta/ or file/.
const valueKindConfigStoreKey = "config-store-key"

// configStoreKeyKind is the kind registered under valueKindConfigStoreKey. It
// is judged by form alone, with the store's own rule (storage.ValidConfigName),
// so it accepts every name a store read accepts, spaces and any length
// included: the generic name kind would refuse a stored key holding a space,
// which `show config cat` read before the dispatcher judged it. A well-formed
// key the store does not hold is the handler's to refuse (unknownSnapshotRefusal).
var configStoreKeyKind = command.ValueKind{
	Name:    valueKindConfigStoreKey,
	Check:   checkConfigStoreKey,
	Noun:    "stored configuration key",
	Plural:  "stored configuration keys",
	Example: "ze.conf",
	Form: "A stored configuration key is a config name such as ze.conf, whose last part is not . and holds no .., " +
		"or a store key under meta/ or file/ with no empty, . or .. part; show config list prints the keys the store holds",
}

// checkConfigStoreKey accepts a name storage.ValidConfigName accepts, answered
// as typed. Bounded by the value's length; safe for concurrent use.
func checkConfigStoreKey(value string) (string, command.ValueVerdict, string) {
	if err := storage.ValidConfigName(value); err != nil {
		return "", command.ValueMalformed, ""
	}
	return value, command.ValueAccepted, ""
}
