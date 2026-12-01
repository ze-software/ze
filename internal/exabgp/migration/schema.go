// Design: docs/architecture/core-design.md — external format translation

package migration

import (
	_ "embed"
	"errors"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
)

// ErrSchemaLoad is returned when the ExaBGP schema fails to load.
var ErrSchemaLoad = errors.New("failed to load ExaBGP schema")

//go:embed exabgp.yang
var exabgpYANG string

// exaBGPSchema returns a schema for parsing ExaBGP configuration files.
// Uses YANG-defined schema from exabgp.yang.
func exaBGPSchema() *config.Schema {
	loader := yang.NewLoader()
	if err := loader.LoadEmbedded(); err != nil {
		return nil
	}
	if err := loader.AddModuleFromText("exabgp.yang", exabgpYANG); err != nil {
		return nil
	}
	resolved, err := loader.Resolve()
	if err != nil {
		return nil
	}

	schema := config.NewSchema()

	// refuse-by-default: guards ParseExaBGPConfig -- a nil schema is returned as ErrSchemaLoad
	if err := config.LoadYANGModule(schema, resolved, "exabgp"); err != nil {
		return nil
	}

	return schema
}

// ParseExaBGPConfig parses an ExaBGP configuration string.
func ParseExaBGPConfig(input string) (*config.Tree, error) {
	// ExaBGP uses backslash-newline for line continuation. The tokenizer's
	// auto-semicolon insertion would otherwise treat the backslash as a word
	// and insert a semicolon at the line break, prematurely terminating
	// multi-line flex entries (vpls, mup routes).
	input = strings.ReplaceAll(input, "\\\n", " ")

	schema := exaBGPSchema()
	if schema == nil {
		return nil, ErrSchemaLoad
	}
	p := config.NewParser(schema)
	return p.Parse(input)
}
