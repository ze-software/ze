// Design: docs/architecture/plugin/plugin-system.md -- which copy of a running plugin a lookup means
// Related: process/manager.go -- ProcessManager, whose records these keys find

package plugin

import "github.com/ze-software/ze/internal/core/instancekey"

// DefaultKey is the key of the plugin name in the default network instance. A
// caller writes it only where it means that instance.
//
// An empty name answers the zero Key, which states no instance: a lookup by it
// finds no process, and an operation that changes something refuses it with
// instancekey.ErrUnstated.
func DefaultKey(name string) instancekey.Key {
	return KeyIn(instancekey.Default(), name)
}

// KeyIn is the key of the plugin name in the network instance scope. It serves
// a caller that holds the scope of one plugin and the name of another, such as
// a dependency that has to run in the same instance.
//
// An empty name, or a scope nobody stated, answers the zero Key, as DefaultKey
// does for an empty name.
func KeyIn(scope instancekey.Scope, name string) instancekey.Key {
	key, err := instancekey.New(scope, name)
	// refuse-by-default: guards SenderOf -- the zero Key carries the refusal to the caller, which finds nothing and changes nothing
	if err != nil {
		return instancekey.Key{}
	}
	return key
}

// ConfigKey is the key of the plugin that config starts, and the one place that
// names the default network instance for a configuration.
//
// A PluginConfig holds no instance yet: every process serves the default one.
// The field comes with the phase that starts the first copy of a plugin in a
// named instance (plan/post-release/features/
// spec-vrf-4e-1-plugin-by-instance.md, Phase 9), and this function then reads
// it. A config with no name answers the zero Key, which each change of a record
// refuses.
func ConfigKey(config *PluginConfig) instancekey.Key {
	return DefaultKey(config.Name)
}
