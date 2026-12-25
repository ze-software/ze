// Design: docs/architecture/plugin/plugin-system.md -- which copy of a running plugin a lookup means

// Package instancekey holds the pair that finds a running plugin: the network
// instance it serves and its name. Two copies of one plugin have one name, so
// the name alone finds neither.
//
// The zero Scope and the zero Key say that nobody stated the instance. They
// are never the default instance: Validate refuses them, and every lookup by
// Scope or Key MUST call it first.
//
// The package imports nothing of Ze but the error package, so every tier may
// import it. Its types are values, safe for concurrent use.
package instancekey

import (
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
)

// defaultName is networkinstance.DefaultName, which this leaf cannot import.
// TestDefaultInstanceHasOneName checks that the two are equal.
const defaultName = "default"

// defectFix is the fix of a refusal that only a defect of Ze can cause.
const defectFix = "Contact your Ze maintainer for a corrected build."

// ErrUnstated refuses a Scope or a Key whose network instance nobody stated.
// Only a Ze defect makes one. It is one value for every refusal, so a refused
// lookup allocates nothing.
var ErrUnstated error = opererr.New(
	"the network instance of a plugin is not stated",
	"a plugin can run once in each network instance, so Ze cannot tell which copy is meant and does not guess",
	defectFix)

var errNoPluginName error = opererr.New(
	"the name of a plugin is not stated",
	"Ze finds a running plugin by its network instance and its name, and the name is empty",
	defectFix)

var errDefaultAsNamed error = opererr.New(
	"the default network instance was given as a named one",
	"code that means the default instance states it with instancekey.Default, so that a search finds it",
	defectFix)

var errEmptyField error = opererr.New(
	"the field network-instance is present and empty",
	"an absent field means the default network instance, and an empty one names no instance",
	"leave the field out for the default network instance, or write the name of an instance in it")

// Scope is the default network instance or a named one. It holds no routing
// table, because a commit can change the table of an instance and the key of a
// running plugin must not change with it.
type Scope struct {
	// instance is empty when nobody stated the instance, and defaultName for
	// the default one.
	instance string
}

// Default is the scope of the default network instance. A caller writes it only
// where it means that instance, never because it does not know its own.
func Default() Scope { return Scope{instance: defaultName} }

// Named is the scope of the named network instance with this name. It refuses an
// empty name with ErrUnstated, and the name of the default instance. It does not
// check that the router has the instance: networkinstance.Registry holds them.
func Named(instance string) (Scope, error) {
	if instance == "" {
		return Scope{}, ErrUnstated
	}
	if instance == defaultName {
		return Scope{}, errDefaultAsNamed
	}
	return Scope{instance: instance}, nil
}

// FromWire reads the field network-instance of a message. nil is an absent
// field, which means the default instance. A field that is present and empty is
// refused. The default instance may also be written by its name.
//
// This is the one place where an instance that is not written means the default
// one. A message type therefore holds the field as a *string: a plain string
// cannot tell an absent field from an empty one.
func FromWire(field *string) (Scope, error) {
	if field == nil {
		return Default(), nil
	}
	if *field == "" {
		return Scope{}, errEmptyField
	}
	return Scope{instance: *field}, nil
}

// Wire is the field network-instance for s, the inverse of FromWire: nil, an
// absent field, for the default instance. It refuses a scope nobody stated. A
// named instance costs one allocation, so a caller on a hot path keeps the
// answer.
func (s Scope) Wire() (*string, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	if s.IsDefault() {
		return nil, nil //nolint:nilnil // nil is the absent field, which FromWire reads as the default instance
	}
	name := s.instance
	return &name, nil
}

// Validate answers ErrUnstated for the zero Scope and nil for any other.
func (s Scope) Validate() error {
	if s.instance == "" {
		return ErrUnstated
	}
	return nil
}

// IsDefault reports whether s is the default network instance. It is false for
// a scope nobody stated, which is no named instance either: see Validate.
func (s Scope) IsDefault() bool { return s.instance == defaultName }

// Name is the name of the network instance, "default" for the default one. It
// is empty only for a scope that Validate refuses.
func (s Scope) Name() string { return s.instance }

// Key finds one running plugin: the network instance it serves and its name. It
// is comparable, and as the key of a map it allocates nothing. The two parts
// stay two values, because the name of an endpoint may hold any separator.
type Key struct {
	scope Scope
	name  string
}

// New makes the pair of a scope and the name of a plugin. It refuses a scope
// nobody stated with ErrUnstated, and an empty name.
func New(scope Scope, name string) (Key, error) {
	if err := scope.Validate(); err != nil {
		return Key{}, err
	}
	if name == "" {
		return Key{}, errNoPluginName
	}
	return Key{scope: scope, name: name}, nil
}

// Validate answers ErrUnstated for the zero Key and nil for any other. Only New
// makes another one, and it refuses an empty name.
func (k Key) Validate() error { return k.scope.Validate() }

// Scope is the network instance that the plugin serves.
func (k Key) Scope() Scope { return k.scope }

// Name is the name of the plugin, with no instance in it.
func (k Key) Name() string { return k.name }

// Compare orders the keys of a list, for slices.SortFunc: the plugins of the
// default instance first, then those of the named ones in the order of the
// names of the instances. The plugins of one instance are in the order of
// their names.
func (k Key) Compare(other Key) int {
	if k.scope == other.scope {
		return strings.Compare(k.name, other.name)
	}
	if k.scope.IsDefault() {
		return -1
	}
	if other.scope.IsDefault() {
		return 1
	}
	return strings.Compare(k.scope.instance, other.scope.instance)
}
