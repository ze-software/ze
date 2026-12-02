package config

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/config/yang/coreyang"
	"github.com/ze-software/ze/internal/test/yangtest"
)

// otherOSTestYANG holds one list that only plan9 carries, so every host Ze
// builds on prunes it. Its timer container declares a default.
const otherOSTestYANG = `module ze-test-otheros-conf {
    namespace "urn:ze:test:otheros";
    prefix to;
    import ze-extensions { prefix ze; }
    container otheros-test {
        list dialer {
            key "name";
            ze:os "plan9";
            leaf name { type string; }
            container timer {
                leaf interval { type uint16; default 10; }
            }
        }
    }
}`

// TestLookupDeclaredReachesANodeOfAnotherOS proves that a node the build
// prunes for its ze:os stays refused by Lookup and by the parser, and that
// LookupDeclared still answers its declared defaults.
// Method: a test module whose list is restricted to plan9, looked up both
// ways, its container's defaults applied, and a config naming it parsed.
func TestLookupDeclaredReachesANodeOfAnotherOS(t *testing.T) {
	restore := yangtest.UseModule(t, "ze-test-otheros-conf.yang", otherOSTestYANG)
	t.Cleanup(restore)
	schema, err := YANGSchema()
	if err != nil {
		t.Fatal(err)
	}
	const path = "otheros-test/dialer/timer"
	if _, err := schema.Lookup(path); err == nil {
		t.Fatalf("Lookup(%s) answered a node the build pruned for plan9", path)
	}
	node, err := schema.LookupDeclared(path)
	if err != nil {
		t.Fatalf("LookupDeclared(%s): %v", path, err)
	}
	timer, ok := node.(*ContainerNode)
	if !ok {
		t.Fatalf("LookupDeclared(%s) is %T, want a container", path, node)
	}
	values := map[string]any{}
	ApplyDefaults(values, timer)
	if values["interval"] != "10" {
		t.Fatalf("defaults = %v, want interval 10 from the YANG default", values)
	}
	if _, err := schema.LookupDeclared("otheros-test/dialer/no-such-node"); err == nil ||
		!strings.Contains(err.Error(), "unknown path element: no-such-node") {
		t.Fatalf("unknown child err = %v, want unknown path element", err)
	}

	_, err = NewParser(schema).Parse("otheros-test {\n  dialer d0 {\n  }\n}\n")
	var otherOS *NodeOfAnotherOSError
	if !errors.As(err, &otherOS) {
		t.Fatalf("parse err = %v, want NodeOfAnotherOSError", err)
	}
	if otherOS.OS != "plan9" {
		t.Fatalf("refusal names OS %q, want plan9", otherOS.OS)
	}
}

// TestLoadYANGModuleMarksOtherOSRoots proves that loading a module whose root
// carries ze:os for another OS populates schema.root.otherOS, so loading a
// second module that defines the same root name is refused.
//
// VALIDATES: LoadYANGModule calls builder.markOtherOSNodes(schema).
// PREVENTS: a second module silently redefining a root pruned for another OS.
func TestLoadYANGModuleMarksOtherOSRoots(t *testing.T) {
	const modA = `module mod-otheros-a-conf {
		yang-version 1.1;
		namespace "urn:ze:test:mod-otheros-a";
		prefix oa;
		import ze-extensions { prefix ze; }
		container shared-root {
			ze:os "otheros";
			leaf item { type string; }
		}
	}`
	const modB = `module mod-otheros-b-conf {
		yang-version 1.1;
		namespace "urn:ze:test:mod-otheros-b";
		prefix ob;
		container shared-root {
			leaf other { type string; }
		}
	}`
	loader := compiler.NewLoader()
	if err := loader.AddModuleSources(coreyang.ZeTypes, coreyang.ZeExtensions); err != nil {
		t.Fatalf("AddModuleSources: %v", err)
	}
	if err := loader.AddModuleFromText("mod-a.yang", modA); err != nil {
		t.Fatalf("AddModuleFromText(modA): %v", err)
	}
	if err := loader.AddModuleFromText("mod-b.yang", modB); err != nil {
		t.Fatalf("AddModuleFromText(modB): %v", err)
	}
	resolved, err := loader.Resolve()
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	schema := NewSchema()
	if err := LoadYANGModule(schema, resolved, "mod-otheros-a-conf"); err != nil {
		t.Fatalf("LoadYANGModule(modA): %v", err)
	}
	if _, recorded := schema.root.otherOS["shared-root"]; !recorded {
		t.Fatal("LoadYANGModule did not record otherOS root \"shared-root\" on schema.root")
	}

	err = LoadYANGModule(schema, resolved, "mod-otheros-b-conf")
	if err == nil {
		t.Fatal("LoadYANGModule(modB) accepted a root already declared for another OS")
	}
	if !strings.Contains(err.Error(), `defines config root "shared-root"`) {
		t.Fatalf("unexpected refusal: %v", err)
	}
}
