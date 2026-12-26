// Design: docs/architecture/iface/management.md -- network-instance scope

package networkinstance

import "github.com/ze-software/ze/internal/core/opererr"

// scopeDefectFix is the fix of a refusal that only a defect of Ze can cause.
const scopeDefectFix = "Contact your Ze maintainer for a corrected build."

// ErrUnstatedScope refuses a Scope whose network instance nobody stated. Only a
// Ze defect makes one. It is one value for every refusal, so a refused check
// allocates nothing.
var ErrUnstatedScope error = opererr.New(
	"the network instance is not stated",
	"Ze cannot tell which network instance is meant and does not guess",
	scopeDefectFix)

var errDefaultAsNamedScope error = opererr.New(
	"the default network instance was given as a named one",
	"code that means the default instance states it with networkinstance.DefaultScope",
	scopeDefectFix)

var errEmptyWireInstance error = opererr.New(
	"the field network-instance is present and empty",
	"an absent field means the default network instance, and an empty one names no instance",
	"leave the field out for the default network instance, or write the name of an instance in it")

// Scope is the default network instance or a named one. The zero Scope says
// that nobody stated the network instance and is never the default instance:
// Validate refuses it, and every consumer MUST call Validate first.
//
// Scope is a comparable value type, safe for concurrent use.
type Scope struct {
	// instance is empty when nobody stated the network instance, and
	// DefaultName for the default one.
	instance string
}

// DefaultScope is the scope of the default network instance. A caller writes it
// only where it means that instance, never because it does not know its own.
func DefaultScope() Scope { return Scope{instance: DefaultName} }

// NamedScope is the scope of the named network instance with this name. It
// refuses an empty name with ErrUnstatedScope, and refuses DefaultName. It does
// not check that the router has the instance: Registry holds them.
func NamedScope(instance string) (Scope, error) {
	if instance == "" {
		return Scope{}, ErrUnstatedScope
	}
	if instance == DefaultName {
		return Scope{}, errDefaultAsNamedScope
	}
	return Scope{instance: instance}, nil
}

// ScopeFromWire reads the field network-instance of a wire payload or config
// entry. nil is an absent field, which means the default instance. A field that
// is present and empty is refused. The default instance may also be written by
// its name.
func ScopeFromWire(field *string) (Scope, error) {
	if field == nil {
		return DefaultScope(), nil
	}
	if *field == "" {
		return Scope{}, errEmptyWireInstance
	}
	return Scope{instance: *field}, nil
}

// Wire is the field network-instance for s, the inverse of ScopeFromWire: nil,
// an absent field, for the default instance. It refuses a scope nobody stated.
// A named instance costs one allocation, so a caller on a hot path keeps the
// answer.
func (s Scope) Wire() (*string, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	if s.IsDefault() {
		return nil, nil //nolint:nilnil // nil is the absent field, which ScopeFromWire reads as the default instance
	}
	name := s.instance
	return &name, nil
}

// Validate answers ErrUnstatedScope for the zero Scope and nil for any other.
func (s Scope) Validate() error {
	if s.instance == "" {
		return ErrUnstatedScope
	}
	return nil
}

// IsDefault reports whether s is the default network instance. It is false for
// a scope nobody stated, which is no named instance either: see Validate.
func (s Scope) IsDefault() bool { return s.instance == DefaultName }

// Name is the name of the network instance, DefaultName for the default one. It
// is empty only for a scope that Validate refuses.
func (s Scope) Name() string { return s.instance }
