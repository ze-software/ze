// Design: docs/architecture/cli/command-namespacing.md -- the instance a read of the router answers for
// Overview: registry.go -- the Registry a Ref is taken from

package networkinstance

import (
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Ref names the network instance a read answers for. The zero Ref is the
// default instance, whose routes are in the main table. A Ref of a named
// instance comes from a Registry alone, so a reader never gets a name that no
// instance has, and never reads the main table in place of an unknown one.
type Ref struct {
	// name is empty for the default instance, and table is then 0.
	name  string
	table uint32
}

// Ref answers the instance with this name. An empty name and DefaultName are
// the default instance. It refuses a name the Registry does not hold, and the
// refusal lists no other name, because the caller may have no right to them.
func (r *Registry) Ref(name string) (Ref, error) {
	if name == "" {
		return Ref{}, nil
	}
	if name == DefaultName {
		return Ref{}, nil
	}
	if r != nil {
		for i := range r.named {
			if r.named[i].Name == name {
				return Ref{name: name, table: r.named[i].TableID}, nil
			}
		}
	}
	var problem textbuf.Buffer
	problem.Str("no network instance is named ").Quoted(name)
	return Ref{}, opererr.New(problem.String(),
		"the running configuration has no instance of that name", "show network instance")
}

// NamedRefs answers the named instances, sorted by name. The default instance
// is not among them. The caller owns the result.
func (r *Registry) NamedRefs() []Ref {
	if r == nil {
		return nil
	}
	refs := make([]Ref, 0, len(r.named))
	for i := range r.named {
		refs = append(refs, Ref{name: r.named[i].Name, table: r.named[i].TableID})
	}
	return refs
}

// IsDefault reports whether r is the default instance.
func (r Ref) IsDefault() bool { return r.name == "" }

// Name is the name of the instance, DefaultName for the default one.
func (r Ref) Name() string {
	if r.name == "" {
		return DefaultName
	}
	return r.name
}

// Device is the VRF device of a named instance, which has the name of the
// instance. It is empty for the default instance, which has none: vrfnet reads
// an empty device the same way.
func (r Ref) Device() string { return r.name }

// TableID is the kernel table that holds the routes of the instance.
func (r Ref) TableID() uint32 {
	if r.name == "" {
		return DefaultTableID
	}
	return r.table
}
