package redistribute

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
)

type stubChain struct {
	action ribpolicy.Action
	sets   ribpolicy.Sets
}

func (s stubChain) Evaluate(ribpolicy.Route) ribpolicy.Verdict {
	return ribpolicy.Verdict{Action: s.action, Sets: s.sets}
}

func TestExtractInstanceImportRulesValidation(t *testing.T) {
	tables := map[string]uint32{
		"red":  1001,
		"blue": 1002,
	}

	t.Run("accepts default importing from named with bare ipv4 and chained ipv6", func(t *testing.T) {
		rules, err := ExtractInstanceImportRules("default", networkinstance.DefaultTableID, map[string]any{
			"from": map[string]any{
				"red": map[string]any{
					"ipv4": "true",
					"ipv6": map[string]any{
						"filters": []string{"FILTER-V6"},
						"final":   "deny",
					},
				},
			},
		}, tables)
		require.NoError(t, err)
		require.Len(t, rules, 1)
		assert.Equal(t, networkinstance.DefaultTableID, rules[0].TargetTable)
		assert.Equal(t, uint32(1001), rules[0].SourceTable)
		assert.True(t, rules[0].IPv4.Enabled)
		assert.Empty(t, rules[0].IPv4.Final)
		assert.True(t, rules[0].IPv6.Enabled)
		assert.Equal(t, []string{"FILTER-V6"}, rules[0].IPv6.Filters)
		assert.Equal(t, "deny", rules[0].IPv6.Final)
	})

	t.Run("refuses self-import in default and named instance", func(t *testing.T) {
		_, err := ExtractInstanceImportRules("default", networkinstance.DefaultTableID, map[string]any{
			"from": map[string]any{"default": map[string]any{"ipv4": "true"}},
		}, tables)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "cannot import routes from itself")

		_, err = ExtractInstanceImportRules("red", 1001, map[string]any{
			"from": map[string]any{"red": map[string]any{"ipv4": "true"}},
		}, tables)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "cannot import routes from itself")
	})

	t.Run("refuses unknown source instance", func(t *testing.T) {
		_, err := ExtractInstanceImportRules("red", 1001, map[string]any{
			"from": map[string]any{"missing": map[string]any{"ipv4": "true"}},
		}, tables)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unknown network instance missing")
	})

	t.Run("refuses entry with neither ipv4 nor ipv6", func(t *testing.T) {
		_, err := ExtractInstanceImportRules("red", 1001, map[string]any{
			"from": map[string]any{"default": map[string]any{}},
		}, tables)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "no address family")
	})

	t.Run("refuses filters without final", func(t *testing.T) {
		_, err := ExtractInstanceImportRules("red", 1001, map[string]any{
			"from": map[string]any{
				"default": map[string]any{
					"ipv4": map[string]any{"filters": []string{"F1"}},
				},
			},
		}, tables)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "names filters and no final")
	})
}

func TestEvaluatorAcceptInstanceImport(t *testing.T) {
	ev := NewEvaluatorWithImports(nil, []InstanceImportRule{
		{
			TargetInstance: "red",
			TargetTable:    1001,
			SourceInstance: "default",
			SourceTable:    networkinstance.DefaultTableID,
			IPv4: InstanceImportFamily{
				Enabled: true,
				Filters: []string{"F1"},
				Final:   "deny",
				Chain:   stubChain{action: ribpolicy.ActionAccept, sets: ribpolicy.Sets{HasTag: true, Tag: 77}},
			},
			IPv6: InstanceImportFamily{
				Enabled: false,
			},
		},
	})

	v4Route := ribpolicy.Route{Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("10.0.0.0/24")}
	v6Route := ribpolicy.Route{Family: family.IPv6Unicast, Prefix: netip.MustParsePrefix("2001:db8::/32")}

	sets, ok := ev.AcceptInstanceImport(networkinstance.DefaultTableID, 1001, v4Route)
	require.True(t, ok)
	assert.True(t, sets.HasTag)
	assert.Equal(t, uint32(77), sets.Tag)

	_, ok = ev.AcceptInstanceImport(networkinstance.DefaultTableID, 1001, v6Route)
	assert.False(t, ok, "disabled ipv6 must not accept")

	_, ok = ev.AcceptInstanceImport(1002, 1001, v4Route)
	assert.False(t, ok, "unconfigured source table must not accept")
}
