// Related: owner.go -- OwnersOf
// Related: change.go -- DeclarationsLeft
//
// VALIDATES: a directory belongs to the declarations naming the nearest path at
// or above it, and to those naming a path below it only when none does; a
// declaration naming a directory that holds every plugin or component owns none
// of them; and the declarations a commit leaves are the carried ones over the
// parent's.
// PREVENTS: a wide declaration (`internal/core`) taking a directory a narrower
// one names, a `bgp` spec told to write `daemon` because the plugins page names
// the whole BGP plugin directory, and a verdict that reads a declaration the
// commit drops.

package feature

import (
	"slices"
	"testing"

	lepath "github.com/ze-software/ze/internal/le/le/path"
)

func TestSubsystemOwnerIsTheNearestDeclaration(t *testing.T) {
	declarations := []Declaration{
		{Source: "features/wide.md", Components: []string{"internal/component", "internal/core"}},
		{Source: "features/iface.md", Components: []string{"internal/component/iface/", "internal/plugins/iface"}},
		{Source: "features/also-iface.md", Components: []string{"internal/plugins/iface"}},
		{Source: "features/rate.md", Components: []string{"internal/component/iface/rate.go"}},
		{Source: "features/umbrella.md", Kind: KindUmbrella, Parts: []string{"iface"}},
		{Source: "features/bgp.md", Components: []string{"internal/component/bgp"}},
		{Source: "features/plugins.md", Components: []string{"internal/component/bgp/plugins/"}},
		{Source: "features/nlri.md", Components: []string{"internal/component/bgp/plugins/nlri"}},
	}
	cases := []struct {
		name, directory string
		want            []string
	}{
		{"named itself", "internal/component/iface", []string{"features/iface.md"}},
		{"the nearest above", "internal/component/iface/yang", []string{"features/iface.md"}},
		{"only a wide one above", "internal/core/clock", []string{"features/wide.md"}},
		{"two naming one path", "internal/plugins/iface/netlink", []string{"features/iface.md", "features/also-iface.md"}},
		{"only paths below", "internal", []string{"features/wide.md", "features/iface.md", "features/also-iface.md", "features/rate.md",
			"features/bgp.md", "features/plugins.md", "features/nlri.md"}},
		{"none", "docs", nil},
		{"a component below the component directory", "internal/component/ifaces", nil},
		{"the component directory itself", "internal/component", []string{"features/wide.md"}},
		{"a BGP plugin below the BGP plugin directory", "internal/component/bgp/plugins/gr", []string{"features/bgp.md"}},
		{"a directory of that plugin", "internal/component/bgp/plugins/gr/yang", []string{"features/bgp.md"}},
		{"a BGP plugin with a declaration of its own", "internal/component/bgp/plugins/nlri/evpn", []string{"features/nlri.md"}},
		{"the BGP plugin directory itself", "internal/component/bgp/plugins", []string{"features/plugins.md"}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var got []string
			for _, owner := range OwnersOf(declarations, test.directory) {
				got = append(got, owner.Source)
			}
			if !slices.Equal(got, test.want) {
				t.Fatalf("owners of %s = %v, want %v", test.directory, got, test.want)
			}
		})
	}
}

// TestGracefulRestartBelongsToBGP asks the same question over the declarations
// of this checkout, where features/plugins.md is a `daemon` declaration that
// names the whole BGP plugin directory. It reads the component and not the
// file, so graceful restart may gain a declaration of its own.
func TestGracefulRestartBelongsToBGP(t *testing.T) {
	const gracefulRestart = "internal/component/bgp/plugins/gr"
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	declarations, problems, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 0 {
		t.Logf("declarations that do not parse own nothing here: %v", problems)
	}
	owners := OwnersOf(declarations, gracefulRestart)
	if len(owners) == 0 {
		t.Fatalf("no declaration owns %s", gracefulRestart)
	}
	for _, owner := range owners {
		if owner.Subsystem != "bgp" {
			t.Errorf("%s owns %s for the component %s, want bgp", owner.Source, gracefulRestart, owner.Subsystem)
		}
	}
}

func TestDeclarationsLeftReadsWhatTheCommitLeaves(t *testing.T) {
	change := changeOf(map[string]string{
		"features/kept.md":        declarationOf("partial", "internal/kept", "-"),
		"features/changed.md":     declarationOf("partial", "internal/before", "-"),
		"features/removed.md":     declarationOf("partial", "internal/removed", "-"),
		"features/broken.md":      "# Broken\n",
		"features/README.md":      "# Feature Declarations\n",
		"features/runs/kept.json": "{}\n",
	}, map[string]string{
		"features/changed.md": declarationOf("partial", "internal/after", "-"),
		"features/added.md":   declarationOf("partial", "internal/added", "-"),
	}, "features/removed.md")
	declarations, err := DeclarationsLeft(change)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for i := range declarations {
		got = append(got, declarations[i].ID+" "+declarations[i].Components[0])
	}
	want := []string{"added internal/added", "changed internal/after", "kept internal/kept"}
	if !slices.Equal(got, want) {
		t.Fatalf("declarations left = %v, want %v", got, want)
	}
}
