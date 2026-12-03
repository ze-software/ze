package filter_community

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi/filterapitest"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// tagSection is a bgp delivery defining community "t" as value and tagging
// peer p's egress with it. The bgp-level chain names the members the
// settings need (spec-filter-wire-6-stage-filters AC-11).
func tagSection(value string) []sdk.ConfigSection {
	return []sdk.ConfigSection{{Root: configRootBGP, Data: `{"bgp":{"filter":{"import":{"filters":["bgp-filter-community:ingress"]},"export":{"filters":["bgp-filter-community:egress"]}},
		"community":{"standard":{"t":{"value":["` + value + `"]}}},
		"peer":{"p":{"connection":{"remote":{"ip":"192.0.2.1"}},
			"filter":{"egress":{"community":{"tag":["t"]}}}}}}}`}}
}

// installedTagWire is the wire value of community "t" a filter call reads,
// and whether peer p carries a filter config.
func installedTagWire(t *testing.T) (wire []byte, peerTagged bool) {
	t.Helper()
	mu.RLock()
	defer mu.RUnlock()
	_, peerTagged = peerConfigs["p"]
	def, ok := definitions["t"]
	if !ok || len(def.wireValues) != 1 {
		return nil, peerTagged
	}
	return def.wireValues[0], peerTagged
}

// VALIDATES: spec-plugin-reload-applies-or-refuses AC-1 to AC-4 for
// bgp-filter-community: a reload's verify installs nothing, apply installs the
// edited definition with the peer configs and agreements of the same config,
// rollback restores the boot config, and a candidate naming an undefined
// community is refused at verify and leaves the running one.
// PREVENTS: the silent reload: only the blackhole agreements took part in the
// transaction, so a tag edit answered OK and kept the startup definitions.
// Not parallel: the installed config is package state.
func TestConfigTxAppliesReloadedCommunities(t *testing.T) {
	withCleanConfig(t)
	boot, err := parseStandardWire("65001:1")
	require.NoError(t, err)
	edited, err := parseStandardWire("65001:2")
	require.NoError(t, err)

	tx := newCommunityConfigTx(acceptingNotifier())
	require.NoError(t, tx.Configure(tagSection("65001:1")))

	require.NoError(t, tx.Verify(tagSection("65001:2")))
	wire, _ := installedTagWire(t)
	assert.Equal(t, boot, wire, "verify installed the candidate")

	require.NoError(t, tx.Apply())
	wire, tagged := installedTagWire(t)
	assert.Equal(t, edited, wire, "apply did not install the edited definition")
	assert.True(t, tagged, "apply dropped peer p's filter config")

	require.NoError(t, tx.Rollback())
	wire, _ = installedTagWire(t)
	assert.Equal(t, boot, wire, "rollback did not restore the boot definition")

	undefined := []sdk.ConfigSection{{Root: configRootBGP, Data: `{"bgp":{"filter":{"import":{"filters":["bgp-filter-community:ingress"]},"export":{"filters":["bgp-filter-community:egress"]}},"peer":{"p":{
		"connection":{"remote":{"ip":"192.0.2.1"}},"filter":{"egress":{"community":{"tag":["missing"]}}}}}}}`}}
	err = tx.Verify(undefined)
	require.Error(t, err, "a tag naming an undefined community is refused at verify")
	require.NotErrorIs(t, err, errCommunityMemberMissing, "refused for the undefined name, not for the chain")
	wire, _ = installedTagWire(t)
	assert.Equal(t, boot, wire, "a refused verify changed the running config")
}

// VALIDATES: AC-2 for bgp-filter-community: a reload that removes every
// definition and filter returns the plugin to its unconfigured behavior.
// Not parallel: the installed config is package state.
func TestConfigTxRemovedCommunitiesUnconfigure(t *testing.T) {
	withCleanConfig(t)
	tx := newCommunityConfigTx(acceptingNotifier())
	require.NoError(t, tx.Configure(tagSection("65001:1")))

	require.NoError(t, tx.Verify([]sdk.ConfigSection{{Root: configRootBGP, Data: `{"bgp":{}}`}}))
	require.NoError(t, tx.Apply())
	wire, tagged := installedTagWire(t)
	assert.Nil(t, wire, "the removed definition is still installed")
	assert.False(t, tagged, "the removed peer filter is still installed")
}

// scopedCommunitySection builds a bgp delivery with two standalone peers (p1 at
// 192.0.2.1, p2 at 192.0.2.2) and one dynamic group (ix) so tests can move one
// peer, one dynamic group, a shared community definition, or the bgp-level
// egress default independently.
func scopedCommunitySection(tVal, p1Tag, p2Tag, ixTag, bgpTag string, p2Blackhole bool) []sdk.ConfigSection {
	p2 := `"connection":{"remote":{"ip":"192.0.2.2"}},"filter":{"egress":{"community":{"tag":["` + p2Tag + `"]}}}`
	if p2Blackhole {
		p2 += `,"blackhole":{"communities":["blackhole"]}`
	}
	bgpFilter := `"import":{"filters":["bgp-filter-community:ingress"]},"export":{"filters":["bgp-filter-community:egress"]}`
	if bgpTag != "" {
		bgpFilter += `,"egress":{"community":{"tag":["` + bgpTag + `"]}}`
	}
	return []sdk.ConfigSection{{Root: configRootBGP, Data: `{"bgp":{` +
		`"filter":{` + bgpFilter + `},` +
		`"community":{"standard":{"t":{"value":["` + tVal + `"]},"u":{"value":["65001:2"]}}},` +
		`"peer":{` +
		`"p1":{"connection":{"remote":{"ip":"192.0.2.1"}},"filter":{"egress":{"community":{"tag":["` + p1Tag + `"]}}}},` +
		`"p2":{` + p2 + `}},` +
		`"group":{"ix":{"connection":{"remote":{"ip":"dynamic","range":"198.51.100.0/24"}},` +
		`"filter":{"egress":{"community":{"tag":["` + ixTag + `"]}}}}}}}`}}
}

// VALIDATES: spec-bgp-export-policy-reload-readvertise AC-1, AC-5, and AC-6
// for bgp-filter-community: peer-scoped egress and blackhole edits populate
// Peers on phase "commit", dynamic-group edits populate Groups on phase
// "commit", shared community definition and global bgp-level edits leave Peers
// and Groups empty, Apply emits phase "apply", OnConfigCommitted emits phase
// "commit" once, and Rollback emits phase "rollback" and discards the pending
// commit notice.
// PREVENTS: a peer-scoped community edit reconciling unrelated peers, a global
// edit accidentally narrowing scope, or a rolled-back reload leaking a commit
// notice.
// Not parallel: the installed config is package state.
func TestFilterCommunityEmitsScopedOnCommitOnly(t *testing.T) {
	withCleanConfig(t)
	ctx := context.Background()
	const (
		egressRef    = "bgp-filter-community:egress"
		blackholeRef = "bgp-filter-community:blackhole-agreement"
	)

	notifier := &filterapitest.Notifier{}
	tx := newCommunityConfigTx(notifier)
	require.NoError(t, tx.Configure(scopedCommunitySection("65001:1", "t", "t", "t", "", false)))
	require.NoError(t, tx.Committed(ctx))
	assert.Empty(t, notifier.Events(), "boot configure must emit nothing")

	// 1. Peer-scoped egress tag edit on p1 (192.0.2.1).
	require.NoError(t, tx.Verify(scopedCommunitySection("65001:1", "u", "t", "t", "", false)))
	require.NoError(t, tx.Apply())
	require.Len(t, notifier.Events(), 1)
	assert.Equal(t, bgpevents.FilterDefinitionChanged{
		Refs:  []string{egressRef},
		Phase: bgpevents.FilterDefinitionPhaseApply,
	}, notifier.Events()[0])

	require.NoError(t, tx.Committed(ctx))
	require.Len(t, notifier.Events(), 2)
	assert.Equal(t, bgpevents.FilterDefinitionChanged{
		Refs:  []string{egressRef},
		Phase: bgpevents.FilterDefinitionPhaseCommit,
		Peers: []string{"192.0.2.1"},
	}, notifier.Events()[1])

	// Second Committed call is a no-op.
	require.NoError(t, tx.Committed(ctx))
	assert.Len(t, notifier.Events(), 2)

	// 2. Peer-scoped blackhole agreement edit on p2 (192.0.2.2).
	require.NoError(t, tx.Verify(scopedCommunitySection("65001:1", "u", "t", "t", "", true)))
	require.NoError(t, tx.Apply())
	require.NoError(t, tx.Committed(ctx))
	require.Len(t, notifier.Events(), 4)
	assert.Equal(t, bgpevents.FilterDefinitionChanged{
		Refs:  []string{blackholeRef, egressRef},
		Phase: bgpevents.FilterDefinitionPhaseApply,
	}, notifier.Events()[2])
	assert.Equal(t, bgpevents.FilterDefinitionChanged{
		Refs:  []string{blackholeRef, egressRef},
		Phase: bgpevents.FilterDefinitionPhaseCommit,
		Peers: []string{"192.0.2.2"},
	}, notifier.Events()[3])

	// 3. Dynamic-group-scoped egress tag edit on group ix.
	require.NoError(t, tx.Verify(scopedCommunitySection("65001:1", "u", "t", "u", "", true)))
	require.NoError(t, tx.Apply())
	require.NoError(t, tx.Committed(ctx))
	require.Len(t, notifier.Events(), 6)
	assert.Equal(t, bgpevents.FilterDefinitionChanged{
		Refs:   []string{egressRef},
		Phase:  bgpevents.FilterDefinitionPhaseCommit,
		Groups: []string{"ix"},
	}, notifier.Events()[5])

	// 4. Shared community definition edit leaves Peers and Groups empty.
	require.NoError(t, tx.Verify(scopedCommunitySection("65001:9", "u", "t", "u", "", true)))
	require.NoError(t, tx.Apply())
	require.NoError(t, tx.Committed(ctx))
	require.Len(t, notifier.Events(), 8)
	assert.Equal(t, bgpevents.FilterDefinitionChanged{
		Refs:  []string{egressRef},
		Phase: bgpevents.FilterDefinitionPhaseCommit,
	}, notifier.Events()[7])

	// 5. Global bgp-level egress edit leaves Peers and Groups empty.
	require.NoError(t, tx.Verify(scopedCommunitySection("65001:9", "u", "t", "u", "t", true)))
	require.NoError(t, tx.Apply())
	require.NoError(t, tx.Committed(ctx))
	require.Len(t, notifier.Events(), 10)
	assert.Equal(t, bgpevents.FilterDefinitionChanged{
		Refs:  []string{egressRef},
		Phase: bgpevents.FilterDefinitionPhaseCommit,
	}, notifier.Events()[9])

	// 6. Rolled-back peer edit emits apply then rollback and discards commit.
	require.NoError(t, tx.Verify(scopedCommunitySection("65001:9", "t", "t", "u", "t", true)))
	require.NoError(t, tx.Apply())
	require.NoError(t, tx.Rollback())
	require.NoError(t, tx.Committed(ctx))
	require.Len(t, notifier.Events(), 12)
	assert.Equal(t, bgpevents.FilterDefinitionChanged{
		Refs:  []string{egressRef},
		Phase: bgpevents.FilterDefinitionPhaseApply,
	}, notifier.Events()[10])
	assert.Equal(t, bgpevents.FilterDefinitionChanged{
		Refs:  []string{egressRef},
		Phase: bgpevents.FilterDefinitionPhaseRollback,
	}, notifier.Events()[11])
}
