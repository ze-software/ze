// Design: docs/architecture/config/yang-config-design.md -- modules compiled at build time.
// Related: link.go -- the identities of a linked set.

package yang

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

type identityEdges struct {
	identity  *model.Identity
	children  []model.QualifiedName
	remaining int // Direct bases whose ancestry has yet to be visited.
}

// identityClosure indexes all selected identities and derives their transitive
// descendants. A child introduced by a newly selected module can extend a
// base already used by another module's identityref.
func (s *Resolved) identityClosure() (map[model.QualifiedName][]model.QualifiedName, error) {
	edges := make(map[model.QualifiedName]*identityEdges)
	var ordered []model.QualifiedName
	for _, name := range s.names {
		module := s.modules[name]
		for index := range module.Identities {
			identity := &module.Identities[index]
			switch {
			case identity.Name.Module != name, identity.Name.Local == "":
				return nil, identityConflict(name, identity, errors.New("empty name or wrong owning module"))
			}
			if edges[identity.Name] != nil {
				return nil, identityConflict(name, identity, errors.New("identity declared more than once"))
			}
			edges[identity.Name] = &identityEdges{identity: identity, remaining: len(identity.Bases)}
			ordered = append(ordered, identity.Name)
		}
	}
	var ready []model.QualifiedName
	for _, name := range ordered {
		identity := edges[name].identity
		if len(identity.Bases) == 0 {
			ready = append(ready, name)
		}
		for _, base := range identity.Bases {
			parents := edges[base]
			if parents == nil {
				return nil, identityConflict(name.Module, identity,
					fmt.Errorf("base %s:%s does not exist", base.Module, base.Local))
			}
			parents.children = append(parents.children, name)
		}
	}
	for index := 0; index < len(ready); index++ {
		for _, name := range edges[ready[index]].children {
			child := edges[name]
			child.remaining--
			if child.remaining == 0 {
				ready = append(ready, name)
			}
		}
	}
	for _, name := range ordered {
		edge := edges[name]
		if edge.remaining != 0 {
			return nil, identityConflict(name.Module, edge.identity, errors.New("cyclic identity ancestry"))
		}
	}
	return deriveIdentityDescendants(ready, edges), nil
}

func deriveIdentityDescendants(bases []model.QualifiedName, edges map[model.QualifiedName]*identityEdges) map[model.QualifiedName][]model.QualifiedName {
	derived := make(map[model.QualifiedName][]model.QualifiedName, len(bases))
	for index := len(bases) - 1; index >= 0; index-- {
		base := bases[index]
		children := edges[base].children
		var descendants []model.QualifiedName
		for _, child := range children {
			descendants = append(descendants, child)
			descendants = append(descendants, derived[child]...)
		}
		slices.SortFunc(descendants, func(a, b model.QualifiedName) int {
			if order := cmp.Compare(a.Local, b.Local); order != 0 {
				return order
			}
			return cmp.Compare(a.Module, b.Module)
		})
		derived[base] = slices.Compact(descendants)
	}
	return derived
}

func identityConflict(module string, identity *model.Identity, cause error) *LinkConflict {
	return &LinkConflict{
		Kind: LinkInvalidIdentity, Module: module, Location: identity.Origin.Location, Child: identity.Name.Local, Cause: cause,
	}
}
