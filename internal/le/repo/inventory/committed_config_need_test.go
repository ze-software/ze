// Design: docs/architecture/plugin/feature-gates.md -- a config need an edge package adds to another plugin's registration
package repoinventory

import (
	"slices"
	"strings"
	"testing"
)

const configNeedDir = "internal/plugins/augment"

// newConfigNeedFixture is the ordinary fixture with a second package that adds
// config needs to the ordinary plugin. Its directory sorts before the owner's,
// so the walk reaches the needs before the registration. body is the whole
// source after the import of the registry as r.
func newConfigNeedFixture(t *testing.T, body string) *ordinaryFixture {
	t.Helper()
	fixture := newOrdinaryFixture(t)
	const registryFile = "internal/component/plugin/registry/registry.go"
	fixture.goFile(t, registryFile, fixture.goSources[registryFile]+`type ConfigNeed struct { Path []string; Value string; Providers []string }
func AddConfigNeed(owner string, need ConfigNeed) error { return nil }
`)
	fixture.goFile(t, "cmd/ze/main.go", `//go:build ze_le && ze_fixture
package main
import (
 _ "github.com/ze-software/ze/`+configNeedDir+`"
 _ "github.com/ze-software/ze/`+ordinaryDir+`"
)
func main() {}
`)
	fixture.goFile(t, configNeedDir+"/register.go", "package augment\nimport r \"github.com/ze-software/ze/internal/component/plugin/registry\"\n"+body)
	commitInventoryFixture(t, fixture.root)
	return fixture
}

// VALIDATES: each provider a registry.AddConfigNeed call names is an optional
// dependency of the plugin the need is added to, after the ones its own
// registration declares and once each, which is what the registry stores.
// PREVENTS: the published plugin list leaving out an optional dependency the
// built ze registers, because an edge plugin declared it for the owner.
func TestAConfigNeedAddsItsProvidersToTheOwner(t *testing.T) {
	fixture := newConfigNeedFixture(t, `const provider = "augment-provider"
func init() {
 if err := r.AddConfigNeed("ordinary", r.ConfigNeed{Path: []string{"fixture", "url"}, Value: "*", Providers: []string{provider}}); err != nil { panic(err) }
 if err := r.AddConfigNeed("ordinary", r.ConfigNeed{Path: []string{"fixture", "dns"}, Value: "*", Providers: []string{provider, "optional", "second-provider"}}); err != nil { panic(err) }
}
`)
	plugins, err := DeclaredPlugins(fixture.root)
	if err != nil {
		t.Fatal(err)
	}
	if len(plugins) != 1 {
		t.Fatalf("the fixture declares %d plugins, want the ordinary one alone: %+v", len(plugins), plugins)
	}
	want := []string{"optional", "augment-provider", "second-provider"}
	if !slices.Equal(plugins[0].OptionalDependencies, want) {
		t.Errorf("optional dependencies = %v, want %v", plugins[0].OptionalDependencies, want)
	}
}

// VALIDATES: a config need the walk cannot attribute or read, and one whose
// providers the registry refuses, is refused with its reason and no plugin list.
// PREVENTS: a need dropped in silence, or one the registry never added being
// listed, which publishes a list the built ze contradicts.
func TestAConfigNeedTheWalkCannotReadIsRefused(t *testing.T) {
	for _, row := range []struct{ name, body, want string }{
		{"an owner nothing registers", `func init() { _ = r.AddConfigNeed("absent", r.ConfigNeed{Providers: []string{"p"}}) }
`, "no reachable registration declares"},
		{"a condition", `var enabled = true
func init() { if enabled { _ = r.AddConfigNeed("ordinary", r.ConfigNeed{Providers: []string{"p"}}) } }
`, "unresolved condition or iteration"},
		{"a need changed after its declaration", `func init() {
 need := r.ConfigNeed{Providers: []string{"p"}}
 need.Providers = []string{"q"}
 _ = r.AddConfigNeed("ordinary", need)
}
`, "mutated after declaration"},
		{"a need with no provider", `func init() { _ = r.AddConfigNeed("ordinary", r.ConfigNeed{Path: []string{"fixture"}}) }
`, "names no provider"},
		{"an empty provider", `func init() { _ = r.AddConfigNeed("ordinary", r.ConfigNeed{Providers: []string{"p", ""}}) }
`, "names an empty provider"},
		{"the owner as its own provider", `func init() { _ = r.AddConfigNeed("ordinary", r.ConfigNeed{Providers: []string{"p", "ordinary"}}) }
`, "names that plugin as its own provider"},
	} {
		t.Run(row.name, func(t *testing.T) {
			fixture := newConfigNeedFixture(t, row.body)
			plugins, err := DeclaredPlugins(fixture.root)
			if err == nil {
				t.Fatalf("the walk answered %+v, want a refusal holding %q", plugins, row.want)
			}
			if !strings.Contains(err.Error(), row.want) {
				t.Errorf("refusal = %v, want it to hold %q", err, row.want)
			}
			if plugins != nil {
				t.Errorf("a refusal leaked a partial list: %+v", plugins)
			}
		})
	}
}
