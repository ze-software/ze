// Design: docs/architecture/config/yang-config-design.md -- modules compiled at build time.
// Related: loader.go -- the text input stage of compilation.

package compiler

import (
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// Resolve checks the loader's sources and returns their linked schema.
func (l *Loader) Resolve() (*configyang.Resolved, error) {
	_, linked, err := l.Compile()
	return linked, err
}

// Compile checks the loader's sources and returns the immutable declarations
// and the linked schema they produce for lowering and validation.
func (l *Loader) Compile() ([]*model.Module, *configyang.Resolved, error) {
	return l.CompileWithBusParticipants(nil)
}

// CompileWithBusParticipants links the source declarations with the participant
// targets available to the caller before checking references.
func (l *Loader) CompileWithBusParticipants(participantTargets []string) ([]*model.Module, *configyang.Resolved, error) {
	raw, err := l.resolveRaw()
	if err != nil {
		return nil, nil, err
	}
	modules, err := emitRaw(raw)
	if err != nil {
		return nil, nil, err
	}
	linked, err := configyang.LinkWithBusParticipants(modules, participantTargets)
	if err != nil {
		return nil, nil, err
	}
	if !hasDeviations(raw) {
		if err := linked.CheckReferences(); err != nil {
			return nil, nil, err
		}
	}
	return modules, linked, nil
}
