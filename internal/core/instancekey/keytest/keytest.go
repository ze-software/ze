// Design: docs/architecture/module-tiers.md -- test-only helper packages
// Related: ../instancekey.go -- Key, which these helpers make

// Package keytest makes the keys of running plugins that a test names. A
// failure is a defect of the test, so the helpers panic and return no error.
//
// It is for tests only, and nothing in a shipped program imports it.
package keytest

import "github.com/ze-software/ze/internal/core/instancekey"

// Default is the key of the plugin name in the default network instance. It
// panics on an empty name.
func Default(name string) instancekey.Key {
	return key(instancekey.Default(), name)
}

// Defaults is Default for each of names, in their order.
func Defaults(names ...string) []instancekey.Key {
	keys := make([]instancekey.Key, 0, len(names))
	for _, name := range names {
		keys = append(keys, Default(name))
	}
	return keys
}

// Named is the key of the plugin name in the named network instance. It panics
// on an empty name, on an empty instance and on the name of the default one.
func Named(instance, name string) instancekey.Key {
	scope, err := instancekey.Named(instance)
	if err != nil {
		panic("BUG: keytest: " + err.Error())
	}
	return key(scope, name)
}

func key(scope instancekey.Scope, name string) instancekey.Key {
	made, err := instancekey.New(scope, name)
	if err != nil {
		panic("BUG: keytest: " + err.Error())
	}
	return made
}
