// Design: docs/architecture/firewall/README.md -- the names that an operator reads for a bound table
// Related: cmd_show.go -- the show handlers, which read LastApplied

//go:build linux

package firewallnft

import (
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/google/nftables"
	"github.com/mdlayher/netlink"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/plugin"
)

func boundShowTable() firewall.Table {
	return firewall.Table{
		Name: "ze_web", Family: firewall.FamilyInet, ConfiguredNames: true,
		Binding: map[string]firewall.BoundDevice{"uplink": {Name: "enp3s0"}},
		Sets:    []firewall.Set{{Name: "pgi_lan", Type: firewall.SetTypeIfname, GroupName: "lan", Elements: []firewall.SetElement{{Value: "uplink"}}}},
		Chains: []firewall.Chain{{
			Name: "input", IsBase: true, Type: firewall.ChainFilter, Hook: firewall.HookInput, Policy: firewall.PolicyAccept,
			Terms: []firewall.Term{
				{Name: "no-telnet", Matches: []firewall.Match{firewall.MatchInputInterface{Name: "uplink"}}, Actions: []firewall.Action{firewall.Drop{}}},
				{Name: "lan-in", Matches: []firewall.Match{firewall.MatchInSet{SetName: "pgi_lan", MatchField: firewall.SetFieldInputIface}}, Actions: []firewall.Action{firewall.Accept{}}},
			},
		}},
	}
}

// VALIDATES: AC-12 -- the ruleset, the group and the trace of a bound table give the name of
// the configuration, and the trace on that name finds the rule.
// PREVENTS: an operator who wrote uplink and reads enp3s0.
func TestShowPrintsConfiguredNames(t *testing.T) {
	previous := rulesetBackend
	rulesetBackend = func() (firewall.Backend, string) { return &stubRulesetBackend{}, backendName }
	t.Cleanup(func() { rulesetBackend = previous })
	firewall.StoreLastApplied([]firewall.Table{boundShowTable()})
	t.Cleanup(func() { firewall.StoreLastApplied(nil) })

	ruleset, err := handleShowFirewallRuleset(nil, commandtest.Args())
	require.NoError(t, err)
	group, err := handleShowFirewallGroup(nil, groupLimitName("lan"))
	require.NoError(t, err)
	trace, refusal := firewall.EvaluatePacket(firewall.LastApplied(), firewall.TraceQuery{Table: "web", Chain: "input", InInterface: "uplink"})
	require.Nil(t, refusal)
	assert.Equal(t, "no-telnet", trace.MatchedTerm)

	for name, answer := range map[string]any{"ruleset": ruleset.Data, "group": group.Data} {
		text, err := json.Marshal(answer)
		require.NoError(t, err, name)
		assert.Contains(t, string(text), "uplink", name)
		assert.NotContains(t, string(text), "enp3s0", name)
	}
	assert.Equal(t, plugin.StatusDone, ruleset.Status)
}

// sentBatch answers the netlink messages that write table, as one text.
func sentBatch(t *testing.T, table *firewall.Table) string {
	t.Helper()
	var sent strings.Builder
	conn, err := nftables.New(nftables.WithTestDial(func(messages []netlink.Message) ([]netlink.Message, error) {
		if len(messages) == 0 {
			return nil, io.EOF
		}
		for _, message := range messages {
			sent.Write(message.Data)
		}
		return nil, nil
	}))
	require.NoError(t, err)
	batch := nftBatch{conn: conn}
	require.NoError(t, batch.applyTable(table))
	require.NoError(t, conn.Flush())
	return sent.String()
}

// VALIDATES: the batch for the kernel holds the device and not the name of the configuration,
// also in the set of an interface group, and an absent card is "/" in a rule.
func TestBatchHoldsTheDeviceOfAnInterface(t *testing.T) {
	sent := func(device string) string {
		t.Helper()
		table := boundShowTable()
		table.Binding = map[string]firewall.BoundDevice{"uplink": {Name: device}}
		return sentBatch(t, &table)
	}
	present := sent("enp3s0")
	assert.Equal(t, 2, strings.Count(present, "enp3s0\x00"), "one rule and one element")
	assert.NotContains(t, present, "uplink")
	absent := sent("")
	assert.Contains(t, absent, "/\x00\x00\x00")
	assert.NotContains(t, absent, "uplink")
}
