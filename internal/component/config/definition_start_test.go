// Design: docs/architecture/config/yang-config-design.md -- startup validation
// Related: definition_blocks_test.go -- fixtures for the real reference walk

package config_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/test/yangtest"
)

const badMemberConfig = `policy {
	address-group bad { cidr [ 10.0.0.1/24 ]; }
	address-group good { cidr [ 192.0.2.1 ]; }
}
fixture {
	svc { allow [ @bad ]; }
	other { allow [ @good ]; }
}`

func fixtureStartPath(t *testing.T) string {
	t.Helper()
	config.RegisterFixtureBlocks(t)
	t.Cleanup(yangtest.UseModule(t, "ze-fixture-conf.yang", `module ze-fixture-conf {
		namespace "urn:ze:fixture";
		prefix f;
		import ze-policy-conf { prefix policy; }
		container fixture {
			container svc { leaf-list allow { type policy:address-member; } }
			container other { leaf-list allow { type policy:address-member; } }
			container unscoped { leaf-list allow { type policy:address-member; } }
			list client {
				key "name";
				leaf name { type string; }
				leaf-list allow { type policy:address-member; }
			}
		}
	}`))
	return filepath.Join(t.TempDir(), "fixture.conf")
}

// VALIDATES: the service refusal names the offending reference and the fix.
// PREVENTS: startup mistaking an excluded definition for a misspelled name.
func TestLeftOutDefinitionRefusal(t *testing.T) {
	path := fixtureStartPath(t)
	result, err := config.LoadConfigForStart(badMemberConfig, path, nil)
	require.NoError(t, err)
	require.Len(t, result.ExcludedBlocks, 2)
	refusal := result.ExcludedBlocks[1].Cause
	require.ErrorContains(t, refusal, "fixture/svc/allow")
	require.ErrorContains(t, refusal, "@bad")
	require.ErrorContains(t, refusal, "left out")
	require.ErrorContains(t, refusal, "has host bits set")
	require.ErrorContains(t, refusal, "then set policy address-group bad cidr 10.0.0.0/24")
	require.NotContains(t, refusal.Error(), "no address group")

	unscoped := strings.Replace(badMemberConfig, "svc {", "unscoped {", 1)
	_, err = config.ReadConfigForStart(unscoped, path, nil)
	require.ErrorIs(t, err, config.ErrCustomValidation)
	require.ErrorContains(t, err, "has host bits set")
	require.ErrorContains(t, err, "then set policy address-group bad cidr 10.0.0.0/24")
}

// VALIDATES: the referring service identifies the definition and its operator error.
// PREVENTS: a startup report directing the operator to correct the service.
func TestReferrerRecordNamesDefinition(t *testing.T) {
	path := fixtureStartPath(t)
	result, err := config.ReadConfigForStart(badMemberConfig, path, nil)
	require.NoError(t, err)
	require.Len(t, result.ExcludedBlocks, 2)
	definition, service := result.ExcludedBlocks[0], result.ExcludedBlocks[1]
	require.True(t, definition.Definition)
	require.Equal(t, "bad", definition.Key)
	require.Equal(t, "address group bad", definition.Service)
	require.Equal(t, "policy/address-group[bad]", definition.Path)
	require.False(t, service.Definition)
	require.Equal(t, "fixture/svc", service.Path)
	require.Equal(t, "fixture service", service.Service)
	require.NotNil(t, service.LeftOut)
	require.Equal(t, definition, *service.LeftOut)
	var cause *opererr.Error
	require.ErrorAs(t, service.LeftOut.Cause, &cause)
	require.Equal(t, `policy address-group bad cidr "10.0.0.1/24" has host bits set`, cause.Problem())
	require.Equal(t, "This prefix matches network 10.0.0.0/24; write its network address explicitly.", cause.Why())
	require.Equal(t, "delete policy address-group bad cidr 10.0.0.1/24, then set policy address-group bad cidr 10.0.0.0/24", cause.Fix())
}

// VALIDATES: strict loads refuse the file and startup keeps the healthy sibling.
// PREVENTS: a malformed token ending startup, or a broken reference admitting traffic.
func TestStartLeavesOutBadGroup(t *testing.T) {
	path := fixtureStartPath(t)
	for _, member := range []string{"10.0.0.1/24", "banana", "10.0.0.0/33", `"10.0.0.0 /8"`, `""`} {
		input := strings.Replace(badMemberConfig, "10.0.0.1/24", member, 1)
		_, err := config.ReadConfig(input, path, nil)
		require.ErrorIs(t, err, config.ErrCustomValidation, member)
		result, err := config.LoadConfigForStart(input, path, nil)
		require.NoError(t, err, member)
		require.Len(t, result.ExcludedBlocks, 2, member)
		definition, service := result.ExcludedBlocks[0], result.ExcludedBlocks[1]
		require.ErrorContains(t, definition.Cause, "policy address-group bad cidr")
		require.ErrorContains(t, definition.Cause, member)
		require.NotNil(t, service.LeftOut)
		require.Equal(t, definition, *service.LeftOut)
		require.Nil(t, result.Tree.GetContainerPath("fixture/svc"))
		require.NotNil(t, result.Tree.GetContainerPath("fixture/other"))
		require.Equal(t, []string{"good"}, result.Tree.GetContainer("policy").ListKeys("address-group"))
	}
}

// VALIDATES: a malformed name is removed before a member's path is interpreted.
// PREVENTS: a bracket in the name selecting a different, valid definition.
func TestStartLeavesOutMalformedNames(t *testing.T) {
	path := fixtureStartPath(t)
	const input = `policy {
		address-group good { cidr [ 192.0.2.1 ]; }
		address-group "good]/x" { cidr [ banana ]; }
		address-group "good]/x]/y" { cidr [ banana ]; }
		address-group "-empty" { }
	}
	fixture { other { allow [ @good ]; } }`
	result, err := config.ReadConfigForStart(input, path, nil)
	require.NoError(t, err)
	var names []string
	for _, block := range result.ExcludedBlocks {
		require.True(t, block.Definition)
		require.ErrorContains(t, block.Cause, "rename policy address-group")
		names = append(names, block.Key)
	}
	require.ElementsMatch(t, []string{"good]/x", "good]/x]/y", "-empty"}, names)
	require.Equal(t, []string{"good"}, result.Tree.GetContainer("policy").ListKeys("address-group"))
	require.NotNil(t, result.Tree.GetContainerPath("fixture/other"))
}

// VALIDATES: each service retains its own refusal across one shared start.
// PREVENTS: the last failed definition replacing the earlier definitions' fixes.
func TestStartLeavesOutSeveralDefinitions(t *testing.T) {
	path := fixtureStartPath(t)
	const input = `policy {
		address-group typo { cidr [ banana ]; }
		address-group long { cidr [ 10.0.0.0/33 ]; }
		address-group sp { cidr [ "10.0.0.0 /8" ]; }
		address-group blank { cidr [ "" ]; }
		address-group good { cidr [ 192.0.2.1 ]; }
	}
	fixture {
		client one { allow [ @typo ]; }
		client two { allow [ @long ]; }
		client three { allow [ @sp ]; }
		client four { allow [ @blank ]; }
		client five { allow [ @good ]; }
	}`
	result, err := config.ReadConfigForStart(input, path, nil)
	require.NoError(t, err)
	require.Len(t, result.ExcludedBlocks, 8)
	names := map[string]string{"one": "typo", "two": "long", "three": "sp", "four": "blank"}
	members := map[string]string{"typo": "banana", "long": "10.0.0.0/33", "sp": `"10.0.0.0 /8"`, "blank": `""`}
	for _, block := range result.ExcludedBlocks {
		if block.Definition {
			var cause *opererr.Error
			require.ErrorAs(t, block.Cause, &cause)
			require.Contains(t, cause.Problem(), "policy address-group "+block.Key+" cidr")
			require.Contains(t, cause.Problem(), members[block.Key])
			require.Contains(t, cause.Why(), "@group")
			require.Contains(t, cause.Fix(), "delete policy address-group "+block.Key+" cidr ")
			continue
		}
		client := strings.TrimPrefix(block.Service, "fixture client ")
		require.Contains(t, names, client)
		require.NotNil(t, block.LeftOut)
		require.Equal(t, names[client], block.LeftOut.Key)
		require.ErrorContains(t, block.Cause, members[names[client]])
		delete(names, client)
	}
	require.Empty(t, names)
	require.Equal(t, []string{"five"}, result.Tree.GetContainer("fixture").ListKeys("client"))
}
