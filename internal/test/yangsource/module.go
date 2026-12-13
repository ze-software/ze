// Design: docs/architecture/config/yang-config-design.md -- linked YANG module source oracle for declaration tests

// Package yangsource gives declaration assertions the source retained by a
// linked module. It uses the text parser as an oracle for source syntax.
package yangsource

import (
	"testing"

	gyang "github.com/openconfig/goyang/pkg/yang"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
)

// Module reads the written declarations of a module the test already linked.
func Module(t testing.TB, schema *configyang.Resolved, name string) *gyang.Module {
	t.Helper()
	module, held := schema.Module(name)
	if !held {
		t.Fatalf("the linked schema does not hold %s", name)
	}
	if len(module.Sources) == 0 {
		t.Fatalf("the linked schema holds no text for %s", name)
	}
	source := module.Sources[0]
	parsed := gyang.NewModules()
	if err := parsed.Parse(source.Text, source.File); err != nil {
		t.Fatalf("parse source for %s: %v", name, err)
	}
	declared := parsed.Modules[name]
	if declared == nil {
		t.Fatalf("%s declares no module %s", source.File, name)
	}
	return declared
}
