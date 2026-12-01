// Design: docs/architecture/config/yang-config-design.md -- text compiler inputs.

package compiler

import "github.com/ze-software/ze/internal/component/config/yang/model"

// AddModuleSources loads the exact retained sources of the specified modules.
func (l *Loader) AddModuleSources(modules ...*model.Module) error {
	type sourceInput struct{ file, text string }
	loaded := make(map[sourceInput]bool)
	for _, module := range modules {
		for _, source := range module.Sources {
			input := sourceInput{source.File, source.Text}
			if loaded[input] {
				continue
			}
			if err := l.AddModuleFromText(source.File, source.Text); err != nil {
				return err
			}
			loaded[input] = true
		}
	}
	return nil
}

// StageLoad measures parsing the source texts of the caller's selected set.
func StageLoad(modules []*model.Module) (*Loader, error) {
	loader := NewLoader()
	if err := loader.AddModuleSources(modules...); err != nil {
		return nil, err
	}
	return loader, nil
}
