// Design: docs/architecture/le-tooling.md -- the duplicate YANG declaration check
// Overview: duplicates.go -- the check that compares the same form on disk
// Related: statement.go -- the parser and the rendering this file offers
//
// canonical.go offers the canonical form to a check that holds the text of a
// module, such as one version of it in git, and not a file of the checkout.

package yangduplicates

import (
	goyang "github.com/openconfig/goyang/pkg/yang"
)

// Statement is one parsed YANG statement in canonical form: two spellings of
// one declaration answer equal text. Only Parse constructs it.
type Statement struct {
	owner     module
	statement *goyang.Statement
	omit      omission
}

// Parse answers the modules and submodules the text of one YANG source
// declares, in source order. relative names the source in a parse error. omit
// reports the statements to leave out at every depth, by keyword: an extension
// is given with the name of its module, as ze-extensions:help is. A text that
// declares nothing answers no statement.
func Parse(text, relative string, omit func(keyword string) bool) ([]Statement, error) {
	modules, err := parseModules(text, relative)
	if err != nil {
		return nil, err
	}
	statements := make([]Statement, 0, len(modules))
	for _, one := range modules {
		statements = append(statements, Statement{owner: one, statement: one.statement, omit: omit})
	}
	return statements, nil
}

// Module answers the name of the module that holds the statement. For a
// submodule it is the module the submodule belongs to.
func (s Statement) Module() string { return s.owner.name }

// Keyword answers the keyword, an extension named by its module.
func (s Statement) Keyword() string { return s.owner.keyword(s.statement) }

// Head answers the keyword and the argument.
func (s Statement) Head() string { return s.owner.head(s.statement) }

// Text answers the statement and everything in it that was not left out.
func (s Statement) Text() string { return s.owner.render(s.statement, s.omit) }

// Substatements answers what the statement directly holds and was not left
// out, in the order Text renders it.
func (s Statement) Substatements() []Statement {
	sorted, ordered := s.owner.parts(s.statement, s.omit, s.omit)
	held := make([]Statement, 0, len(sorted)+len(ordered))
	for _, one := range append(sorted, ordered...) {
		held = append(held, Statement{owner: s.owner, statement: one.statement, omit: s.omit})
	}
	return held
}
