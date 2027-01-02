package infra_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/sourceaccess"

	// plugin/all links the modules of environment, policy and network.
	_ "github.com/ze-software/ze/internal/component/plugin/all"
)

var errNetworkJudged = errors.New("refused by the network check")

// judgedConfigs is the two configs that the network check was given.
type judgedConfigs struct{ previous, candidate map[string]any }

// recordNetworkCheck registers a check of the network block alone, which refuses every
// commit. It answers where the check writes the configs it was given.
func recordNetworkCheck(t *testing.T) *judgedConfigs {
	t.Helper()
	judged := &judgedConfigs{}
	t.Cleanup(sourceaccess.ReplaceCommitChecksForTest(sourceaccess.CommitCheck{
		Name:  "network",
		Roots: []string{"network"},
		Judge: func(_ sourceaccess.CommitOrigin, before, after map[string]any) error {
			judged.previous, judged.candidate = before, after
			return errNetworkJudged
		},
	}))
	return judged
}

// instancesOf answers the names in network { instance } of a lowered config.
func instancesOf(root map[string]any) []string {
	network, _ := root["network"].(map[string]any)
	instances, _ := network["instance"].(map[string]any)
	names := make([]string, 0, len(instances))
	for name := range instances {
		names = append(names, name)
	}
	return names
}

const (
	activeRed   = "network {\n\tinstance red {\n\t\ttable 1001;\n\t\tinterface [ eth0 ];\n\t}\n}\n"
	inactiveRed = "network {\n\tinactive: instance red {\n\t\ttable 1001;\n\t\tinterface [ eth0 ];\n\t}\n}\n"
)

// VALIDATES: spec-vrf-3-linux-instances AC-21 -- a commit that activates an instance shows
// a registered check a running config without it, and a new config with it.
// PREVENTS: an operator who prepares an instance as inactive, activates it with a plain
// commit, and is cut off because the check saw no change.
// MUTATION: remove the PruneInactive call of config.LockoutMap.
func TestCommitCheckSeesAnActivatedInstance(t *testing.T) {
	judged := recordNetworkCheck(t)
	origin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceWeb, "alice", "198.51.100.7:50000", false, true)

	require.ErrorIs(t, config.CheckCommitLockoutContent(origin, nil, inactiveRed, activeRed), errNetworkJudged)
	assert.Empty(t, instancesOf(judged.previous))
	assert.Equal(t, []string{"red"}, instancesOf(judged.candidate))

	require.ErrorIs(t, config.CheckCommitLockoutContent(origin, nil, activeRed, inactiveRed), errNetworkJudged)
	assert.Equal(t, []string{"red"}, instancesOf(judged.previous))
	assert.Empty(t, instancesOf(judged.candidate))
}

// VALIDATES: AC-21 -- only the blocks of a registered check lose their inactive parts. The
// source lists read the same map as before, and the tree itself is not changed.
// PREVENTS: a second reading of the source lists that this feature changes by accident.
// MUTATION: return active in place of lowered from config.LockoutMap, or prune tree in
// place of its clone.
func TestLockoutMapKeepsTheOtherBlocks(t *testing.T) {
	recordNetworkCheck(t)
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	tree, err := config.NewParser(schema).Parse(inactiveRed +
		"policy {\n\tinactive: address-group ops {\n\t\tcidr [ 198.51.100.0/24 ];\n\t}\n}\n")
	require.NoError(t, err)
	before := tree.ToMap()

	lowered := config.LockoutMap(tree, schema)
	assert.Empty(t, instancesOf(lowered))
	assert.Equal(t, before["policy"], lowered["policy"])
	assert.NotEmpty(t, lowered["policy"])
	assert.Equal(t, before, tree.ToMap())
	assert.Nil(t, config.LockoutMap(nil, schema))

	t.Cleanup(sourceaccess.ReplaceCommitChecksForTest())
	assert.Equal(t, before, config.LockoutMap(tree, schema), "with no check the map is Tree.ToMap")
}

// VALIDATES: AC-21 -- a caller whose schema has the source lists and lacks the block of a
// registered check is judged with the full schema.
// PREVENTS: a check that permits an instance because the parser skipped the unknown block.
// MUTATION: drop the CommitCheckRoots part of schemaHasLockoutRoots.
func TestCommitCheckBlockMissingFromTheCallersSchema(t *testing.T) {
	judged := recordNetworkCheck(t)
	full, err := config.YANGSchema()
	require.NoError(t, err)
	partial := config.NewSchema()
	for _, root := range []string{"environment", "policy"} {
		partial.Define(root, full.Get(root))
	}
	origin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceWeb, "alice", "198.51.100.7:50000", false, true)

	require.ErrorIs(t, config.CheckCommitLockoutContent(origin, partial, "", activeRed), errNetworkJudged)
	assert.Equal(t, []string{"red"}, instancesOf(judged.candidate))
}
