// Design: docs/architecture/api/commands.md — a compiled-in plugin's selector, recorded from init() and restated at Stage 1, is one declaration
// Related: registry_walk_test.go — the default-selector walk that counts what declaredSelectors answers

package registrywalk

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	pluginregistry "github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// restatementProbePath is the command every case declares on; no case
// registers anything, so the path needs no registration of its own.
const restatementProbePath = "show probe"

// probePlugin is one plugin registration declaring decls.
func probePlugin(name string, decls ...rpc.CommandDecl) *pluginregistry.Registration {
	return &pluginregistry.Registration{Name: name, Commands: decls}
}

// probeRegistryChoices and probePluginChoices are one selector of choices,
// in the registry's form and the plugin's Stage 1 form.
var (
	probeRegistryChoices = command.SelectByFirstAccepting(
		command.SelectorChoice{Key: "exact", Kind: "prefix-text"},
		command.SelectorChoice{Key: "protocol"},
	)
	probePluginChoices = []rpc.SelectorChoiceDecl{{Key: "exact", Kind: "prefix-text"}, {Key: "protocol"}}
)

// TestDeclaredSelectorsCountTheInitRestatementOnce judges, over fixed
// declarations, how many default selectors the walk counts on one command.
//
// VALIDATES: the default-selector walk counts a compiled-in plugin's selector
// once when its init() recorded it (command.RegisterDeclaredCommandDeclarations)
// and its Stage 1 declaration restates it, as declareFor accepts that equal
// value; and still counts two for a plugin selector that differs from the
// registry's in key, kind, order or form, for a second plugin restating the
// same selector, for two plugins with no registry declaration, and for a
// command declaring both a selector of choices and a single key.
// PREVENTS: the walk refusing `show rib`, whose one declaration reaches both
// channels, and a fix for that which stops refusing two owners or two
// different selectors.
func TestDeclaredSelectorsCountTheInitRestatementOnce(t *testing.T) {
	none := registrySelector{}
	key := registrySelector{held: command.SelectByKey("name"), unrestated: true}
	choices := registrySelector{held: probeRegistryChoices, unrestated: true}
	first := registrySelector{held: command.SelectFirst(), unrestated: true}

	cases := []struct {
		name     string
		registry registrySelector
		plugins  []*pluginregistry.Registration
		want     []string
	}{
		{
			name:     "a restated key is one declaration",
			registry: key,
			plugins:  []*pluginregistry.Registration{probePlugin("owner", rpc.CommandDecl{Name: restatementProbePath, DefaultSelector: "name"})},
			want:     []string{"registry | limit name"},
		},
		{
			name:     "a restated key in another case and spacing is one declaration",
			registry: key,
			plugins:  []*pluginregistry.Registration{probePlugin("owner", rpc.CommandDecl{Name: "Show  Probe", DefaultSelector: " NAME "})},
			want:     []string{"registry | limit name"},
		},
		{
			name:     "restated choices are one declaration",
			registry: choices,
			plugins:  []*pluginregistry.Registration{probePlugin("owner", rpc.CommandDecl{Name: restatementProbePath, DefaultSelectorChoices: probePluginChoices})},
			want:     []string{"registry | limit exact or protocol"},
		},
		{
			name:     "a restated first is one declaration",
			registry: first,
			plugins:  []*pluginregistry.Registration{probePlugin("owner", rpc.CommandDecl{Name: restatementProbePath, DefaultSelector: rpc.DefaultSelectorFirst})},
			want:     []string{"registry | first"},
		},
		{
			name:     "a plugin alone is one declaration",
			registry: none,
			plugins:  []*pluginregistry.Registration{probePlugin("owner", rpc.CommandDecl{Name: restatementProbePath, DefaultSelector: "name"})},
			want:     []string{"plugin | limit name"},
		},
		{
			name:     "a plugin declaration on another command is not read",
			registry: key,
			plugins:  []*pluginregistry.Registration{probePlugin("owner", rpc.CommandDecl{Name: "show other", DefaultSelector: "id"})},
			want:     []string{"registry | limit name"},
		},
		{
			name:     "a different key is two declarations",
			registry: key,
			plugins:  []*pluginregistry.Registration{probePlugin("owner", rpc.CommandDecl{Name: restatementProbePath, DefaultSelector: "id"})},
			want:     []string{"registry | limit name", "plugin | limit id"},
		},
		{
			name:     "a key against a first is two declarations",
			registry: first,
			plugins:  []*pluginregistry.Registration{probePlugin("owner", rpc.CommandDecl{Name: restatementProbePath, DefaultSelector: "name"})},
			want:     []string{"registry | first", "plugin | limit name"},
		},
		{
			name:     "choices in another order are two declarations",
			registry: choices,
			plugins: []*pluginregistry.Registration{probePlugin("owner", rpc.CommandDecl{
				Name:                   restatementProbePath,
				DefaultSelectorChoices: []rpc.SelectorChoiceDecl{{Key: "protocol"}, {Key: "exact", Kind: "prefix-text"}},
			})},
			want: []string{"registry | limit exact or protocol", "plugin | limit protocol or exact"},
		},
		{
			name:     "a choice judged by another kind is two declarations",
			registry: choices,
			plugins: []*pluginregistry.Registration{probePlugin("owner", rpc.CommandDecl{
				Name:                   restatementProbePath,
				DefaultSelectorChoices: []rpc.SelectorChoiceDecl{{Key: "exact", Kind: "ip-address"}, {Key: "protocol"}},
			})},
			want: []string{"registry | limit exact or protocol", "plugin | limit exact or protocol"},
		},
		{
			name:     "a second plugin restating the selector is two declarations",
			registry: key,
			plugins: []*pluginregistry.Registration{
				probePlugin("owner", rpc.CommandDecl{Name: restatementProbePath, DefaultSelector: "name"}),
				probePlugin("other", rpc.CommandDecl{Name: restatementProbePath, DefaultSelector: "name"}),
			},
			want: []string{"registry | limit name", "plugin | limit name"},
		},
		{
			name:     "two plugins with no registry declaration are two declarations",
			registry: none,
			plugins: []*pluginregistry.Registration{
				probePlugin("owner", rpc.CommandDecl{Name: restatementProbePath, DefaultSelector: "name"}),
				probePlugin("other", rpc.CommandDecl{Name: restatementProbePath, DefaultSelector: "name"}),
			},
			want: []string{"plugin | limit name", "plugin | limit name"},
		},
		{
			name:     "restated choices beside a key on one command are two declarations",
			registry: choices,
			plugins: []*pluginregistry.Registration{probePlugin("owner", rpc.CommandDecl{
				Name:                   restatementProbePath,
				DefaultSelector:        "name",
				DefaultSelectorChoices: probePluginChoices,
			})},
			want: []string{"registry | limit exact or protocol", "plugin | limit name"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			selectors := declaredSelectors(restatementProbePath, tc.registry, tc.plugins)
			got := make([]string, 0, len(selectors))
			for _, selector := range selectors {
				got = append(got, selector.String())
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("declaredSelectors answered %q, want %q", got, tc.want)
			}
		})
	}
}
