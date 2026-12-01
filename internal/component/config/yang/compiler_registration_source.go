// Design: docs/architecture/config/yang-config-design.md -- registered module sources.

package yang

import (
	"errors"

	gyang "github.com/openconfig/goyang/pkg/yang"
)

// SourceModuleName answers the name a module's text declares (its first
// statement, `module <name>`), or an error when the text declares no module.
func SourceModuleName(text string) (string, error) {
	statements, err := gyang.Parse(text, "module text")
	if err != nil {
		return "", err
	}
	if len(statements) == 0 {
		return "", errors.New("the YANG text declares no module")
	}
	if statements[0].Keyword != "module" {
		return "", errors.New("the YANG text declares no module")
	}
	return statements[0].Argument, nil
}
