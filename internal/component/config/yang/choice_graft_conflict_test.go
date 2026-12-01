package yang

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

const choiceOwnerSource = `module ze-choice-owner-conf {
    yang-version 1.1;
    namespace "urn:ze:choice-owner";
    prefix owner;
    container service {
        choice transport {
            case local {
                choice endpoint {
                    case primary {
                        leaf shared { type string; }
                    }
                    case secondary {
                        leaf secondary-marker { type string; }
                    }
                }
            }
        }
    }
}`

const choiceAugmentSource = `module acme-choice {
    yang-version 1.1;
    namespace "urn:acme:choice";
    prefix extra;
    import ze-choice-owner-conf { prefix owner; }
    augment "/owner:service/owner:transport/owner:local/owner:endpoint/owner:secondary" {
        leaf extra { type string; }
    }
}`

// TestConfigGraftRefusesDuplicateEffectiveChild proves that the cases of a
// config choice share a data-child namespace even across a module graft.
// VALIDATES: one definition per config path during source compilation and
// external join, and a distinct child is still visible in the target case.
// PREVENTS: lowering or lookup silently selecting one of two config leaves.
func TestConfigGraftRefusesDuplicateEffectiveChild(t *testing.T) {
	const owner = "ze-choice-owner-conf"
	const augment = "acme-choice"
	compile := func(t *testing.T, extraSource string) (*Resolved, error) {
		t.Helper()
		loader := newFixtureCompiler()
		if err := loader.AddModuleFromText(owner+".yang", choiceOwnerSource); err != nil {
			t.Fatalf("add owner: %v", err)
		}
		if extraSource != "" {
			if err := loader.AddModuleFromText(augment+".yang", extraSource); err != nil {
				t.Fatalf("add augment: %v", err)
			}
		}
		_, linked, err := loader.Compile()
		return linked, err
	}
	base, err := compile(t, "")
	if err != nil {
		t.Fatalf("compile owner alone: %v", err)
	}
	join := func(t *testing.T, source string) (*Resolved, error) {
		t.Helper()
		externals, err := compileExternalFixture(base, []ExternalModule{
			acmeModule(augment, "urn:acme:choice", source),
		})
		if err != nil {
			t.Fatalf("compile external graft for join: %v", err)
		}
		return Join(base, externals, joinValidators())
	}
	for _, route := range []struct {
		name string
		link func(*testing.T, string) (*Resolved, error)
	}{
		{name: "compile", link: compile},
		{name: "external join", link: join},
	} {
		t.Run(route.name+"/distinct child", func(t *testing.T) {
			schema, err := route.link(t, choiceAugmentSource)
			if err != nil {
				t.Fatalf("link a distinct child: %v", err)
			}
			service := schema.ModuleRoot(owner).Child("service")
			endpoint := service.Child("transport").Child("local").Child("endpoint")
			shared := endpoint.Child("primary").Child("shared")
			extra := endpoint.Child("secondary").Child("extra")
			if !shared.Valid() || shared.Node().Module != owner || !service.DataChild("shared").SameNode(shared) {
				t.Fatal("owner's shared leaf was lost from primary or from service's data children")
			}
			if !extra.Valid() || extra.Node().Module != augment || !service.DataChild("extra").SameNode(extra) {
				t.Fatal("augment's extra leaf is missing from secondary or from service's data children")
			}
		})
		t.Run(route.name+"/duplicate effective child", func(t *testing.T) {
			source := strings.Replace(choiceAugmentSource, "leaf extra", "leaf shared", 1)
			schema, err := route.link(t, source)
			if err == nil || schema != nil {
				t.Fatalf("linked duplicate effective child: schema returned %t, error %v", schema != nil, err)
			}
			var conflict *LinkConflict
			if !errors.As(err, &conflict) || conflict.Module != augment || conflict.Child != "shared" {
				t.Fatalf("expected a link conflict for %s's shared leaf: %v", augment, err)
			}
			for _, want := range []string{
				`module "acme-choice"`,
				`duplicate effective child "shared"`,
				`"/ze-choice-owner-conf:service"`,
				`from module "ze-choice-owner-conf"`,
			} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("refusal lacks %q: %v", want, err)
				}
			}
		})
	}
}

// TestConfigGraftRefusesLeafWithExistingActionName covers an action at the
// same projected config path as a leaf added under a case.
// VALIDATES: The config projection reserves the owning action's name.
// PREVENTS: An augment silently replacing an action in the config schema.
func TestConfigGraftRefusesLeafWithExistingActionName(t *testing.T) {
	const owner = `module ze-action-owner-conf {
    yang-version 1.1;
    namespace "urn:ze:action-owner";
    prefix owner;
    container service {
        action shared {
            input {
                leaf value { type string; }
            }
        }
        choice mode {
            case config {
                leaf mode-marker { type string; }
            }
        }
    }
}`
	const augment = `module acme-action {
    yang-version 1.1;
    namespace "urn:acme:action";
    prefix extra;
    import ze-action-owner-conf { prefix owner; }
    augment "/owner:service/owner:mode/owner:config" {
        leaf shared { type string; }
    }
}`
	loader := newFixtureCompiler()
	if err := loader.AddModuleFromText("ze-action-owner-conf.yang", owner); err != nil {
		t.Fatalf("add action owner: %v", err)
	}
	base, err := loader.Resolve()
	if err != nil {
		t.Fatalf("link action owner alone: %v", err)
	}
	action := base.ModuleRoot("ze-action-owner-conf").Child("service").Child("shared")
	if !action.Valid() || action.Node().Kind != model.NodeAction {
		t.Fatal("owner's service must contain the shared action")
	}
	externals, err := compileExternalFixture(base, []ExternalModule{
		acmeModule("acme-action", "urn:acme:action", augment),
	})
	if err != nil {
		t.Fatalf("compile external graft for join: %v", err)
	}
	joined, err := Join(base, externals, joinValidators())
	requireJoinRefusal(t, joined, err,
		`module "acme-action"`, `duplicate effective child "shared"`,
		`"/ze-action-owner-conf:service"`, `from module "ze-action-owner-conf"`)
}
