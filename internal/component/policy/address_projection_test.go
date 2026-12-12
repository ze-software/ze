// Design: docs/architecture/config/yang-config-design.md -- external reference projections.
// Related: register_projection.go -- the policy address projection.

package policy

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/test/yangtest"
)

const projectionModule = "acme-guard-conf"

func projectionSchema(t *testing.T) *yang.Resolved {
	t.Helper()
	modules, err := yangtest.ExternalModules(map[string]string{
		"acme-base-conf.yang": `module acme-base-conf {
			namespace "urn:acme:base";
			prefix base;
			import ze-policy-conf { prefix policy; }
			container fixture {
				leaf other { type policy:address-member; }
				list zone {
					key "label id";
					leaf label { type string; }
					leaf id { type string; }
				}
			}
		}`,
		"acme-guard-conf.yang": `module acme-guard-conf {
			namespace "urn:acme:guard";
			prefix guard;
			import acme-base-conf { prefix base; }
			import ze-policy-conf { prefix policy; }
			grouping filter {
				leaf-list match {
					type union {
						type enumeration { enum any; }
						type policy:address-member;
					}
				}
				leaf host { type policy:address-member; }
				list member {
					key "source";
					ordered-by user;
					leaf source { type policy:address-member; }
				}
			}
			augment "/base:fixture/base:zone" { uses filter; }
		}`,
	})
	require.NoError(t, err)
	schema, err := config.JoinExternalModules(modules)
	require.NoError(t, err)
	return schema
}

func projectionPlan(t *testing.T) *yang.ProjectionPlan {
	t.Helper()
	plan, err := yang.NewProjectionPlan(projectionSchema(t), []string{projectionModule}, []string{"fixture"})
	require.NoError(t, err)
	return plan
}

func projectionRoot(t *testing.T, zone map[string]any) map[string]any {
	t.Helper()
	return groupRoot(t, map[string]any{
		"other": "@unknown",
		"zone":  map[string]any{"west id edge": zone},
	})
}

// VALIDATES: An augment with no matching Stage 1 request fails at declaration.
// PREVENTS: A new branch silently missing delivery until first use.
func TestAddressProjectionMissingRoot(t *testing.T) {
	_, err := yang.NewProjectionPlan(projectionSchema(t), []string{projectionModule}, []string{"other"})
	require.ErrorContains(t, err, "zone")
	require.ErrorContains(t, err, "fixture")
	require.ErrorContains(t, err, "wants-config")
}

// VALIDATES: The declared augment sees only its own answers in schema path order.
// PREVENTS: Compacting union positions or including another endpoint's dependency.
func TestAddressProjectionMixed(t *testing.T) {
	plan := projectionPlan(t)
	require.Equal(t, []string{"policy"}, plan.Reads("fixture"))
	require.Empty(t, plan.Reads("policy"))
	root := projectionRoot(t, map[string]any{
		"match": []any{"@standby", "any", "@noc-1_a", "@quarantine", "10.0.0.0/8"},
		"host":  "none",
	})
	answer, err := plan.Project("fixture", root)
	require.NoError(t, err)
	const path = `[{"module":"acme-base-conf","name":"fixture"},
		{"module":"acme-base-conf","name":"zone","keys":[
			{"module":"acme-base-conf","name":"label","value":"west"},
			{"module":"acme-base-conf","name":"id","value":"edge"}]},
		{"module":"acme-guard-conf","name":`
	require.JSONEq(t, `[
		{"source":"policy-address-group","path":`+path+`"host"}],"values":[
			{"position":0,"token":"none","kind":"literal-none","ipv4":[],"ipv6":[],"inverted":false,"has-ipv4":false,"has-ipv6":false}]},
		{"source":"policy-address-group","path":`+path+`"match"}],"values":[
			{"position":0,"token":"@standby","kind":"empty-group","ipv4":[],"ipv6":[],"inverted":false,"has-ipv4":false,"has-ipv6":false},
			{"position":2,"token":"@noc-1_a","kind":"group","ipv4":["198.51.100.0/24","192.0.2.7/32"],"ipv6":["2001:db8:100::/48"],"inverted":false,"has-ipv4":true,"has-ipv6":true},
			{"position":3,"token":"@quarantine","kind":"group-none","ipv4":[],"ipv6":[],"inverted":false,"has-ipv4":false,"has-ipv6":false},
			{"position":4,"token":"10.0.0.0/8","kind":"literal","ipv4":["10.0.0.0/8"],"ipv6":[],"inverted":false,"has-ipv4":true,"has-ipv6":false}]}
	]`, answer)
}

// VALIDATES: A map-only key is checked with its siblings in delivered order.
// PREVENTS: A defined empty placeholder failing resolution by itself.
func TestAddressProjectionKeys(t *testing.T) {
	plan := projectionPlan(t)
	root := projectionRoot(t, map[string]any{
		"member":                       map[string]any{"@standby": map[string]any{}, "@noc-1_a": map[string]any{}},
		configorder.OrderKey("member"): []string{"@standby", "@noc-1_a"},
	})
	answer, err := plan.Project("fixture", root)
	require.NoError(t, err)
	var records []struct {
		Path []struct {
			Name string
			Keys []struct{ Value string }
		}
		Values []struct {
			Position int
			Token    string
		}
	}
	require.NoError(t, json.Unmarshal([]byte(answer), &records))
	require.Len(t, records, 2)
	for i, token := range []string{"@standby", "@noc-1_a"} {
		record := records[i]
		require.Len(t, record.Path, 4)
		require.Len(t, record.Path[2].Keys, 1)
		require.Equal(t, token, record.Path[2].Keys[0].Value)
		require.Equal(t, "source", record.Path[3].Name)
		require.Len(t, record.Values, 1)
		require.Equal(t, token, record.Values[0].Token)
		require.Equal(t, i, record.Values[0].Position)
	}
}

// VALIDATES: A deleted root clears its answers while an unrelated root has none.
// PREVENTS: Keeping stale answers after removal.
func TestAddressProjectionClear(t *testing.T) {
	plan := projectionPlan(t)
	for _, root := range []map[string]any{nil, projectionRoot(t, map[string]any{"match": "any"})} {
		answer, err := plan.Project("fixture", root)
		require.NoError(t, err)
		require.Equal(t, "[]", answer)
	}
	answer, err := plan.Project("policy", groupRoot(t, nil))
	require.NoError(t, err)
	require.Empty(t, answer)
}

// VALIDATES: Failure of a later leaf discards the whole section's answer.
// PREVENTS: Delivery with only some restrictions applied.
func TestAddressProjectionReject(t *testing.T) {
	plan := projectionPlan(t)
	for _, value := range []string{"@standby", "@missing"} {
		answer, err := plan.Project("fixture", projectionRoot(t, map[string]any{"host": "none", "match": value}))
		require.ErrorContains(t, err, "match")
		require.Empty(t, answer)
	}
}
