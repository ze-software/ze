package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestYANGSchemaRelatedTools_BGPPeer verifies that the BGP peer YANG list
// carries the day-one workbench tool descriptors specified in
// spec-web-2-operator-workbench (Day-One BGP Related Tools table).
//
// VALIDATES: YANG `ze:related` extraction wires through to ListNode.Related;
// the standalone bgp/peer list ships peer-detail/capabilities/statistics/
// flush/teardown with row placement and the correct command templates.
// PREVENTS: A schema-build regression silently dropping all per-row tools
// from the workbench, leaving peer rows with no operator actions.
func TestYANGSchemaRelatedTools_BGPPeer(t *testing.T) {
	schema, err := YANGSchema()
	require.NoError(t, err, "YANGSchema build must succeed with ze:related annotations")

	bgpNode := schema.root.Get("bgp")
	require.NotNil(t, bgpNode, "schema must contain bgp container")
	bgp, ok := bgpNode.(*ContainerNode)
	require.True(t, ok, "bgp must be a ContainerNode, got %T", bgpNode)

	// Global BGP tools live on the bgp container.
	globalIDs := relatedIDs(bgp.Related)
	for _, want := range []string{"bgp-health", "bgp-warnings", "bgp-errors"} {
		assert.Contains(t, globalIDs, want, "bgp container missing global tool %q", want)
	}

	peerNode := bgp.Get("peer")
	require.NotNil(t, peerNode, "bgp container must hold standalone peer list")
	peerList, ok := peerNode.(*ListNode)
	require.True(t, ok, "bgp/peer must be a ListNode, got %T", peerNode)

	rowIDs := relatedIDs(peerList.Related)
	for _, want := range []string{"peer-detail", "peer-capabilities", "peer-statistics", "peer-flush", "peer-teardown"} {
		assert.Contains(t, rowIDs, want, "bgp/peer missing row tool %q", want)
	}

	// Inspection uses the peer's configured name on both lists.
	inspectCommands := map[string]string{
		"peer-detail":       "show bgp peer | limit name ${key}",
		"peer-capabilities": "show bgp peer | limit name ${key} | capabilities",
		"peer-statistics":   "show bgp peer | limit name ${key} | statistics",
	}
	for _, tool := range peerList.Related {
		if want, ok := inspectCommands[tool.ID]; ok {
			assert.Equal(t, want, tool.Command, "bgp/peer %s", tool.ID)
		}
		if tool.ID == "peer-detail" {
			assert.Equal(t, RelatedPlacementRow, tool.Placement)
			assert.Equal(t, RelatedPresentationDrawer, tool.Presentation)
			assert.Equal(t, RelatedClassInspect, tool.Class)
		}
		if tool.ID == "peer-teardown" {
			assert.NotEmpty(t, tool.Confirm, "peer-teardown must require confirmation (D8)")
			assert.Equal(t, RelatedClassDanger, tool.Class)
		}
	}

	// An inherited remote IP must not replace the grouped peer's name.
	groupsNode := bgp.Get("group")
	require.NotNil(t, groupsNode, "bgp must have a group list")
	groupList, ok := groupsNode.(*ListNode)
	require.True(t, ok, "bgp/group must be a ListNode")
	groupPeerNode := groupList.Get("peer")
	require.NotNil(t, groupPeerNode, "bgp/group must hold a peer list")
	groupPeer, ok := groupPeerNode.(*ListNode)
	require.True(t, ok, "bgp/group/peer must be a ListNode")

	groupRowIDs := relatedIDs(groupPeer.Related)
	for _, want := range []string{"peer-detail", "peer-capabilities", "peer-statistics", "peer-flush", "peer-teardown"} {
		assert.Contains(t, groupRowIDs, want, "bgp/group/peer missing row tool %q", want)
	}
	for _, tool := range groupPeer.Related {
		if want, ok := inspectCommands[tool.ID]; ok {
			assert.Equal(t, want, tool.Command, "bgp/group/peer %s", tool.ID)
		}
	}
}

func relatedIDs(tools []*RelatedTool) []string {
	ids := make([]string, 0, len(tools))
	for _, t := range tools {
		ids = append(ids, t.ID)
	}
	return ids
}

// TestYANGSchemaRelatedTools_System validates spec-fleet-ui-9 AC-37: the system
// container holds system-version and system-health global inspect tools without
// placeholders.
func TestYANGSchemaRelatedTools_System(t *testing.T) {
	schema, err := YANGSchema()
	require.NoError(t, err, "YANGSchema build must succeed with system ze:related annotations")

	sysNode := schema.root.Get("system")
	require.NotNil(t, sysNode, "schema must contain system container")
	sys, ok := sysNode.(*ContainerNode)
	require.True(t, ok, "system must be a ContainerNode, got %T", sysNode)

	byID := make(map[string]*RelatedTool, len(sys.Related))
	for _, tool := range sys.Related {
		byID[tool.ID] = tool
	}

	want := []struct {
		id      string
		label   string
		command string
	}{
		{id: "system-version", label: "Version", command: "show version"},
		{id: "system-health", label: "Health", command: "show health"},
	}
	for _, w := range want {
		tool := byID[w.id]
		require.NotNil(t, tool, "system container missing global tool %q", w.id)
		assert.Equal(t, w.label, tool.Label, w.id)
		assert.Equal(t, w.command, tool.Command, w.id)
		assert.Equal(t, RelatedPlacementGlobal, tool.Placement, w.id)
		assert.Equal(t, RelatedClassInspect, tool.Class, w.id)
		assert.NotContains(t, tool.Command, "${", w.id)
	}
}
