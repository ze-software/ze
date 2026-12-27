// Design: docs/architecture/core-design.md — external format translation

package migration

import (
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	migrationyang "github.com/ze-software/ze/internal/exabgp/migration/yang"
)

// exaBGPSchema links the isolated migration module and lowers it once.
var exaBGPSchema = sync.OnceValue(func() *config.Schema {
	resolved, err := yang.Link(migrationyang.CompiledModules())
	if err != nil {
		panic("BUG: invalid compiled ExaBGP YANG: " + err.Error())
	}
	schema := config.NewSchema()
	if err := config.LoadYANGModule(schema, resolved, "exabgp"); err != nil {
		panic("BUG: invalid compiled ExaBGP schema: " + err.Error())
	}
	return schema
})

// ParseExaBGPConfig parses an ExaBGP configuration string.
func ParseExaBGPConfig(input string) (*config.Tree, error) {
	tree, _, err := ParseExaBGPConfigWithWarnings(input)
	return tree, err
}

// ParseExaBGPConfigWithWarnings parses an ExaBGP configuration string and
// returns any non-fatal parser warnings alongside the parsed tree.
func ParseExaBGPConfigWithWarnings(input string) (*config.Tree, []string, error) {
	// ExaBGP uses backslash-newline for line continuation. The tokenizer's
	// auto-semicolon insertion would otherwise treat the backslash as a word
	// and insert a semicolon at the line break, prematurely terminating
	// multi-line flex entries (vpls, mup routes).
	input = strings.ReplaceAll(input, "\\\n", " ")

	schema := exaBGPSchema()
	p := config.NewParser(schema)
	tree, err := p.Parse(input)
	return tree, p.Warnings(), err
}
