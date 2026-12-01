package config

import "github.com/ze-software/ze/internal/test/yangtest"

// fixtureSchema joins handwritten fixture modules through the external module
// entry point before lowering config. Tests with a real compiled module use
// YANGSchema directly.
func fixtureSchema(sources map[string]string) (*Schema, error) {
	modules, err := yangtest.ExternalModules(sources)
	if err != nil {
		return nil, err
	}
	linked, err := JoinExternalModules(modules)
	if err != nil {
		return nil, err
	}
	return SchemaOf(linked)
}
