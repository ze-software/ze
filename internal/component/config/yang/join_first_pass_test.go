package yang

import (
	"slices"
	"testing"
)

// joinEarlyModule is a compiled-in module that defines `bus`, marked with
// ze:first-pass so ze reads it before any external plugin runs.
const joinEarlyModule = `module ze-join-early-conf {
    namespace "urn:ze:join:early";
    prefix early;
    import ze-extensions { prefix ze; }
    container bus {
        ze:first-pass;
        leaf note {
            type string;
        }
    }
}`

// joinEarlyPKIModule adds the nested selection to the isolated join fixtures.
const joinEarlyPKIModule = `module ze-join-pki-conf {
    namespace "urn:ze:join:pki";
    prefix pki;
    import ze-extensions { prefix ze; }
    container pki {
        container local-ca {
            ze:first-pass;
            leaf type { type string; }
        }
    }
}`

// joinEarlyEnvModule is a second compiled-in module marking `environment` with
// ze:first-pass, proving FirstPassRoots collects and sorts roots across modules.
const joinEarlyEnvModule = `module ze-join-env-conf {
    namespace "urn:ze:join:env";
    prefix env;
    import ze-extensions { prefix ze; }
    container environment {
        ze:first-pass;
        leaf level {
            type string;
        }
    }
}`

// joinCompiledWithFirstPassRoot answers the compiled-in fixture of the join
// tests with joinEarlyModule beside it.
func joinCompiledWithFirstPassRoot(t *testing.T) *Resolved {
	t.Helper()
	loader := newFixtureCompiler()
	if err := loader.AddCoreSources(); err != nil {
		t.Fatalf("LoadEmbedded: %v", err)
	}
	if err := loader.AddModuleFromText("ze-join-base-conf.yang", joinBaseModule); err != nil {
		t.Fatalf("add base module: %v", err)
	}
	if err := loader.AddModuleFromText("ze-join-early-conf.yang", joinEarlyModule); err != nil {
		t.Fatalf("add early module: %v", err)
	}
	if err := loader.AddModuleFromText("ze-join-pki-conf.yang", joinEarlyPKIModule); err != nil {
		t.Fatalf("add PKI module: %v", err)
	}
	compiled, err := loader.Resolve()
	if err != nil {
		t.Fatalf("resolve the compiled-in fixture: %v", err)
	}
	return compiled
}

// TestFirstPassRootsDerivedFromExtension verifies that FirstPassRoots derives
// top-level roots from ze:first-pass annotations across resolved -conf modules
// rather than a hardcoded literal list.
//
// VALIDATES: Resolved.FirstPassRoots and FirstPassRoots return sorted,
// deduplicated root names annotated with ze:first-pass and never expose shared
// slice backing storage.
// PREVENTS: hardcoded first-pass root literals drifting from the YANG modules.
func TestFirstPassRootsDerivedFromExtension(t *testing.T) {
	loader := newFixtureCompiler()
	if err := loader.AddRegisteredSources(); err != nil {
		t.Fatalf("load shipped fixture sources: %v", err)
	}
	if err := loader.AddModuleFromText("ze-join-early-conf.yang", joinEarlyModule); err != nil {
		t.Fatalf("add bus root: %v", err)
	}
	if err := loader.AddModuleFromText("ze-join-env-conf.yang", joinEarlyEnvModule); err != nil {
		t.Fatalf("add environment root: %v", err)
	}
	modules, _, err := loader.Compile()
	if err != nil {
		t.Fatalf("compile first-pass fixture: %v", err)
	}
	t.Cleanup(UseDefaultSchemaFixture(modules, nil))

	roots := FirstPassRoots()
	if !slices.Equal(roots, []string{"bus", "environment"}) {
		t.Fatalf("first-pass roots are %v, want [bus environment]", roots)
	}
	roots[0] = "changed"
	if FirstPassRoots()[0] != "bus" {
		t.Fatal("a caller changed the first-pass roots through the slice it was handed")
	}
}

// TestJoinRefusesAnAdditionUnderAFirstPassRoot: an external module that
// augments a root carrying ze:first-pass is refused at the join.
//
// VALIDATES: the refusal names the plugin, the module, the root and the added
// leaf, and carries a fix.
// PREVENTS: a module the join accepts whose leaf no config can ever hold: the
// first pass reads first-pass roots strictly before external plugins start.
func TestJoinRefusesAnAdditionUnderAFirstPassRoot(t *testing.T) {
	module := `module acme-early {
    namespace "urn:acme:early";
    prefix acmeearly;
    import ze-join-early-conf { prefix early; }
    augment "/early:bus" {
        leaf watchdog {
            type string;
        }
    }
}`
	joined, err := joinFixture(joinCompiledWithFirstPassRoot(t), []ExternalModule{
		acmeModule("acme-early", "urn:acme:early", module),
	}, joinValidators())
	requireJoinRefusal(t, joined, err,
		`plugin "acme"`, `"acme-early"`, `config root "bus"`, "watchdog", "before it starts a plugin")
}

// TestJoinAcceptsTheSameAdditionUnderAnotherRoot: the same leaf augmented
// into a root without ze:first-pass is accepted, so the refusal above is tied
// to the extension and not to every augment.
//
// VALIDATES: an external module may augment a compiled-in container that does
// not carry ze:first-pass.
// PREVENTS: a check that refuses every augment of an external module.
func TestJoinAcceptsTheSameAdditionUnderAnotherRoot(t *testing.T) {
	module := `module acme-late {
    namespace "urn:acme:late";
    prefix acmelate;
    import ze-join-base-conf { prefix base; }
    augment "/base:service" {
        leaf watchdog {
            type string;
        }
    }
}`
	joined, err := joinFixture(joinCompiledWithFirstPassRoot(t), []ExternalModule{
		acmeModule("acme-late", "urn:acme:late", module),
	}, joinValidators())
	if err != nil {
		t.Fatalf("the join refused an augment outside the first-pass roots: %v", err)
	}
	if joined == nil {
		t.Fatal("the join answered no module set and no refusal")
	}
}

// VALIDATES: plug-in modules may add siblings to a nested first-pass subtree.
// PREVENTS: reserving all PKI configuration for a single early consumer.
func TestJoinFirstPassNestedAllowsSibling(t *testing.T) {
	module := `module acme-pki-sibling {
    namespace "urn:acme:pki:sibling";
    prefix sibling;
    import ze-extensions { prefix ze; }
    import ze-join-pki-conf { prefix pki; }
    augment "/pki:pki" { leaf watchdog { type string; ze:first-pass; } }
}`
	joined, err := joinFixture(joinCompiledWithFirstPassRoot(t), []ExternalModule{
		acmeModule("acme-pki-sibling", "urn:acme:pki:sibling", module),
	}, joinValidators())
	if err != nil {
		t.Fatalf("the join refused an augment beside the reserved subtree: %v", err)
	}
	if joined.ModuleRoot("ze-join-pki-conf").DataChild("pki").DataChild("watchdog").Node() == nil {
		t.Fatal("the joined module lost the sibling it accepted")
	}
	firstPass := joined.FirstPassPaths()
	if !slices.Equal(firstPass, []string{"bus", "pki/local-ca"}) {
		t.Fatalf("first-pass paths after join are %v, want [bus pki/local-ca]", firstPass)
	}
	firstPass[1] = "changed"
	if joined.FirstPassPaths()[1] != "pki/local-ca" {
		t.Fatal("a caller changed the first-pass paths through the slice it was handed")
	}
}

// VALIDATES: plug-in modules may not change the subtree Ze reads before fork.
// PREVENTS: an early CA declaration from having another meaning after the join.
func TestJoinFirstPassNestedRefusesChange(t *testing.T) {
	for _, tt := range []struct {
		name string
		edge string
	}{
		{name: "augmentation", edge: `augment "/pki:pki/pki:local-ca" { leaf watchdog { type string; } }`},
		{name: "deviation", edge: `deviation "/pki:pki/pki:local-ca" { deviate not-supported; }`},
		{name: "ancestor deviation", edge: `deviation "/pki:pki" { deviate not-supported; }`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			module := `module acme-pki-change {
    namespace "urn:acme:pki:change";
    prefix change;
    import ze-join-pki-conf { prefix pki; }
    ` + tt.edge + `
}`
			joined, err := joinFixture(joinCompiledWithFirstPassRoot(t), []ExternalModule{
				acmeModule("acme-pki-change", "urn:acme:pki:change", module),
			}, joinValidators())
			requireJoinRefusal(t, joined, err, `plugin "acme"`, `"acme-pki-change"`, "pki/local-ca", "before it starts a plugin")
		})
	}
}
