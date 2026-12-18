// Design: docs/architecture/api/commands.md -- command-owned pipe operations
//
// Related: rib_pipeline.go -- scopeKeywords, the table held here
//
// scope_operations_agreement_test.go holds this package's scope table to the
// pipe operations the RIB commands declare.
//
// A scope is a pipe operation (D-9): the operations are declared once, as the
// views of the bgp provider of show rib (ribProviderViews,
// internal/component/bgp/plugins/cmd/rib/show_rib_provider.go), beside the
// operations show rib declares for every provider
// (internal/component/sysrib/show_rib_pipes.go), and this package's table maps
// each scope word to the table it reads. The
// table cannot be derived from the declaration, because it carries what the
// declaration does not -- which scope a word means. So what the two owe each
// other is AGREEMENT, and that is what this test reads, from the registry
// rather than from a copy of the words.

package rib

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	// The RIB command plugin registers the bgp provider of show rib, its views
	// included, from init().
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/rib"
	"github.com/ze-software/ze/internal/component/command"

	// The system RIB declares show rib's own pipe operations from init().
	_ "github.com/ze-software/ze/internal/component/sysrib"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
)

// declaredOperationNames answers the names of the pipe operations a line of
// path that selects protocol can hold, sorted: the operations path declares
// and the views protocol's provider adds. It FAILS when either set is empty
// rather than answering a part: a test comparing a Go table against nothing
// passes over every drift there is.
func declaredOperationNames(t *testing.T, path, protocol string) []string {
	t.Helper()
	shared := command.PipeFiltersForCommand(path)
	require.NotEmpty(t, shared, "%s declares no pipe operation", path)
	provider, registered := command.ProtocolProviderFor(path, protocol)
	require.True(t, registered, "%s has no provider for the protocol %s", path, protocol)
	require.NotEmpty(t, provider.Views, "the %s provider of %s declares no view", protocol, path)
	names := make([]string, 0, len(shared)+len(provider.Views))
	for _, filter := range slices.Concat(shared, provider.Views) {
		names = append(names, filter.Name)
	}
	slices.Sort(names)
	return names
}

// TestRIBScopeKeywordsMatchTheDeclaredOperations proves scopeKeywords resolves
// every scope operation a `show rib bgp` line can hold, and holds no other
// word.
//
// The scope operations are derived from the declared operations of that line
// by excluding the non-scope filters, terminals, views, and depth controls,
// and compared bidirectionally against `scopeKeywords`.
//
// PREVENTS: a scope word an operator can type that the pipeline does not
// recognize, which is refused as an unknown keyword or answers about routes
// the operator did not ask for; and a word the table knows that `show rib bgp`
// does not offer.
func TestRIBScopeKeywordsMatchTheDeclaredOperations(t *testing.T) {
	nonScope := map[string]bool{
		// show rib's own views, which choose rows by a fact of the row and
		// name no direction.
		ribrows.ViewHidden: true,
		ribrows.ViewECMP:   true,
		pipeOpBest:         true,
		bestTerminalReason: true,
		"adj-rib-in":       true,
		"pre-policy":       true,
		pipeOpStatus:       true,
		pipeOpSummary:      true,
		pipeOpDepth:        true,
		pipeOpRecursive:    true,
		filterCIDROnly:     true,
	}

	routes := declaredOperationNames(t, providerCommand, providerProtocol)
	declared := slices.DeleteFunc(slices.Clone(routes), func(name string) bool {
		return isShowFilter(name) || isShowTerminal(name) || nonScope[name]
	})
	require.NotEmpty(t, declared, "show rib bgp declares no scope operations")

	offered := make([]string, 0, len(scopeKeywords))
	for keyword := range scopeKeywords {
		offered = append(offered, keyword)
	}
	slices.Sort(offered)

	require.Equal(t, declared, offered)

	// Every declared word resolves to a scope the pipeline reads, so the table
	// maps rather than merely covering the set.
	resolved := []string{scopeSent, scopeReceived, scopeSentReceived, scopeCandidates}
	for _, value := range declared {
		require.Contains(t, resolved, scopeKeywords[value],
			"show rib bgp declares scope %q and scopeKeywords resolves it to something the pipeline does not read", value)
	}
}
