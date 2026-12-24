package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

// TestRedistributeRulesStateTheMainTable reads one rule of the top-level block in
// each of the two forms an import can have.
//
// VALIDATES: the rules of the top-level `redistribute` block belong to the main
// table, 254.
// PREVENTS: a rule with table 0, which covers no route at all.
//
// MUTATION: remove Table from the scalar rule of ExtractRedistributeRules, or
// from the rule of importChain, and it is red.
func TestRedistributeRulesStateTheMainTable(t *testing.T) {
	registerRootNeed(t)
	scalar := NewTree()
	redist, destination := NewTree(), NewTree()
	destination.Set("import", rootNeedPlainSource)
	redist.AddListEntry("destination", rootNeedPlainDestination, destination)
	scalar.SetContainer("redistribute", redist)

	for name, tree := range map[string]*Tree{
		"list":   rootNeedTree(rootNeedPlainDestination, rootNeedPlainSource, false),
		"scalar": scalar,
	} {
		t.Run(name, func(t *testing.T) {
			rules, err := ExtractRedistributeRules(tree)
			require.NoError(t, err)
			require.Len(t, rules, 1)
			assert.Equal(t, networkinstance.DefaultTableID, rules[0].Table)
		})
	}
}
