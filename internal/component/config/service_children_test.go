// Design: docs/architecture/config/yang-config-design.md -- service blocks in shared containers
// Related: service_blocks.go -- start scopes validation failures to registered blocks

package config

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
)

// VALIDATES: A refusal in any named child removes the whole set at start.
// PREVENTS: a listener surviving without its policy, or losing unrelated settings.
func TestChildrenBlockRemovesItsChildrenOnly(t *testing.T) {
	const input = `environment {
		looking-glass {
			enabled true;
			auth-mode open;
			next-hop-range 192.0.2.0/24 { name ams-ix; }
		}
	}`
	for _, path := range []string{testBlockLG, testBlockLG + "/enabled", testBlockLGRange} {
		t.Run(path, func(t *testing.T) {
			t.Cleanup(snapshotServiceBlocks())
			t.Cleanup(snapshotTreeValidators())
			children := []string{"enabled", "next-hop-range", "absent"}
			require.NoError(t, RegisterServiceChildren("/"+testBlockLG, testServiceLG, children...))
			children[0] = "auth-mode"
			refusal := errors.New("listener policy refused")
			require.NoError(t, RegisterScopedTreeValidator("probe", path, func(tree *Tree) error {
				lg := tree.GetContainerPath(testBlockLG)
				if lg == nil {
					return nil
				}
				if _, exists := lg.Get("enabled"); exists {
					return refusal
				}
				return nil
			}))

			file := filepath.Join(t.TempDir(), "children.conf")
			_, strict := LoadConfig(input, file, nil)
			require.ErrorContains(t, strict, refusal.Error())
			result, err := LoadConfigForStart(input, file, nil)
			require.NoError(t, err)
			require.Len(t, result.ExcludedBlocks, 1)
			block := result.ExcludedBlocks[0]
			require.Equal(t, testBlockLG, block.Path)
			require.Equal(t, testServiceLG, block.Service)
			require.ErrorIs(t, block.Cause, refusal)
			lg := result.Tree.GetContainerPath(testBlockLG)
			require.NotNil(t, lg)
			mode, present := lg.Get("auth-mode")
			require.True(t, present)
			require.Equal(t, "open", mode)
			_, present = lg.Get("enabled")
			require.False(t, present)
			require.Empty(t, lg.GetList("next-hop-range"))
		})
	}
}

// VALIDATES: A narrower entry wins, and only covered failures merge into the block.
// PREVENTS: a server failure stopping healthy servers or hiding a client failure.
func TestChildrenBlockEntryPrecedence(t *testing.T) {
	t.Cleanup(snapshotServiceBlocks())
	const hub = "bus/hub"
	require.NoError(t, RegisterServiceChildren(hub, "hub", "server", "allow-from", "deny-from"))
	for _, path := range []string{"server[bad]/certificate", "deny-from", "allow-from[0]"} {
		block, service, ok := MatchServiceBlock(hub + "/" + path)
		require.True(t, ok)
		require.Equal(t, hub, block)
		require.Equal(t, "hub", service)
	}
	for _, path := range []string{"client[bad]", "server-key", "allow-from-other"} {
		_, _, ok := MatchServiceBlock(hub + "/" + path)
		require.False(t, ok)
	}
	require.NoError(t, RegisterServiceBlock(testBlockHubServerWild, testServiceHubServer))
	require.NoError(t, RegisterServiceBlock(hub+"/client[*]", "client"))
	refusal := func(path string) SectionValidationError {
		return SectionValidationError{Section: "bus", Err: yang.ValidationError{
			Path: hub + "/" + path, Type: yang.ErrTypeType, Message: "refused",
		}}
	}
	failures := []SectionValidationError{refusal("server[bad]/certificate")}
	pending, ok := groupScopedFailures(nil, failures)
	require.True(t, ok)
	require.Len(t, pending, 1)
	require.Equal(t, hub+"/server[bad]", pending[0].path)
	failures = append(failures, refusal("client[bad]/certificate"), refusal("allow-from"), refusal("deny-from"))
	pending, ok = groupScopedFailures(nil, failures)
	require.True(t, ok)
	require.Len(t, pending, 2)
	require.Equal(t, hub, pending[0].path)
	require.Len(t, pending[0].causes, 3)
	require.Equal(t, hub+"/client[bad]", pending[1].path)
	require.Len(t, pending[1].causes, 1)

	tree := NewTree()
	shared := tree.GetOrCreateContainer("bus").GetOrCreateContainer("hub")
	shared.AddListEntry("server", "good", NewTree())
	shared.AddListEntry("server", "bad", NewTree())
	shared.AddListEntry("client", "other", NewTree())
	shared.SetLeafListMembers("allow-from", []string{"@missing"})
	shared.SetLeafListMembers("deny-from", []string{"@missing"})
	block := ExcludedBlock{Path: hub}
	require.True(t, pending[0].remove(tree, &block, nil))
	require.Empty(t, shared.GetList("server"))
	require.Empty(t, shared.GetSlice("allow-from"))
	require.Empty(t, shared.GetSlice("deny-from"))
	require.Contains(t, shared.GetList("client"), "other")
	require.False(t, pending[0].remove(tree, &block, nil))
}

// VALIDATES: Registration accepts only names directly beneath a fixed container.
// PREVENTS: an empty or malformed declaration dropping a whole shared container.
func TestChildrenBlockRegistration(t *testing.T) {
	t.Cleanup(snapshotServiceBlocks())
	const path = "probe/shared"
	require.Error(t, RegisterServiceChildren(path, "service"))
	for _, child := range []string{"", " ", "a/b", "server[*]", "server[name]", "*", "a b"} {
		require.Error(t, RegisterServiceChildren(path, "service", child), child)
	}
	require.Error(t, RegisterServiceChildren(path, "service", "same", "same"))
	require.Error(t, RegisterServiceChildren("probe[*]", "service", "child"))
	require.Error(t, RegisterServiceChildren("probe[*]/shared", "service", "child"))
	require.NoError(t, RegisterServiceChildren(path, "service", "child"))
	require.Error(t, RegisterServiceBlock(path, "other"))
}
