// Design: docs/architecture/config/yang-config-design.md -- modules compiled at build time.
// Related: loader.go -- the text input stage of compilation.

package yang

import (
	"cmp"
	"slices"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// Resolve checks the loader's sources and returns their linked schema.
func (l *Loader) Resolve() (*Resolved, error) {
	_, linked, err := l.Compile()
	return linked, err
}

// Compile checks the loader's sources and returns the immutable declarations
// and the linked schema they produce for lowering and validation.
func (l *Loader) Compile() ([]*model.Module, *Resolved, error) {
	raw, err := l.resolveRaw()
	if err != nil {
		return nil, nil, err
	}
	modules, err := emitRaw(raw)
	if err != nil {
		return nil, nil, err
	}
	linked, err := linkDeclarations(modules)
	if err != nil {
		return nil, nil, err
	}
	if err := linked.CheckReferences(); err != nil {
		return nil, nil, err
	}
	linked.loadedSources = raw.loadedSources()
	return modules, linked, nil
}

// loadedSources retains exact compiler inputs during the C2 plugin join.
// Selected model module provenance alone does not include older revisions and
// unincluded submodules, whose names the current loader also reserves.
func (r *rawResolved) loadedSources() []model.Source {
	var sources []model.Source
	for module, text := range r.set().texts {
		sources = append(sources, model.Source{
			Name: module.Name, Revision: module.Current(),
			File: emitOrigin(module).Location.File, Text: text,
		})
	}
	slices.SortFunc(sources, func(a, b model.Source) int {
		if order := cmp.Compare(a.Name, b.Name); order != 0 {
			return order
		}
		return cmp.Compare(a.Revision, b.Revision)
	})
	return sources
}
