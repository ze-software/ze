// Design: docs/architecture/api/commands.md -- show policy list statement and match-list inspection tests
// Related: show_policy.go -- handleShowPolicyList, collectPolicyInstances

package show

import (
	"testing"

	"github.com/ze-software/ze/internal/core/configorder"
)

// TestCollectPolicyInstancesReportsStatementsAndLists proves `show policy list`
// includes configured `statement` instances (with rule count and default
// action, defaulting to continue) alongside pure-data match lists while
// excluding policy routing (`route`) and `@`-prefixed order keys.
//
// VALIDATES: spec-policy-composable-statement-rules AC-11 (`show policy list`).
// PREVENTS: Configured statements or pure-data match lists disappearing from `show policy list`.
func TestCollectPolicyInstancesReportsStatementsAndLists(t *testing.T) {
	cfgTree := map[string]any{
		"policy": map[string]any{
			configorder.OrderKey("statement"): []string{"SAFETY-IN", "ISP1-IN"},
			"statement": map[string]any{
				"SAFETY-IN": map[string]any{
					"rule": map[string]any{
						"bogons": map[string]any{"action": "deny"},
					},
				},
				"ISP1-IN": map[string]any{
					configorder.OrderKey("rule"): []string{"default-route", "regional"},
					"rule": map[string]any{
						"default-route": map[string]any{"action": "accept"},
						"regional":      map[string]any{"action": "accept"},
					},
					"default": "deny",
				},
			},
			"prefix-list": map[string]any{
				"BOGONS": map[string]any{
					"entry": map[string]any{
						"rfc1918-a": map[string]any{"prefix": "10.0.0.0/8", "le": "32"},
						"rfc1918-b": map[string]any{"prefix": "172.16.0.0/12", "le": "32"},
					},
				},
			},
			"community-match": map[string]any{
				"UPSTREAM-TAGS": map[string]any{
					"entry": map[string]any{
						"tag1": map[string]any{"community": "65001:100"},
					},
				},
			},
			"route": map[string]any{
				"pbr-rule": map[string]any{},
			},
		},
	}

	statements, lists := collectPolicyInstances(cfgTree)
	if len(statements) != 2 {
		t.Fatalf("len(statements) = %d, want 2 (%+v)", len(statements), statements)
	}
	if statements[0] != (policyStatementSummary{Name: "SAFETY-IN", Rules: 1, Default: "continue"}) {
		t.Fatalf("statements[0] = %+v, want SAFETY-IN (1 rule, default continue)", statements[0])
	}
	if statements[1] != (policyStatementSummary{Name: "ISP1-IN", Rules: 2, Default: "deny"}) {
		t.Fatalf("statements[1] = %+v, want ISP1-IN (2 rules, default deny)", statements[1])
	}
	if len(lists) != 2 {
		t.Fatalf("len(lists) = %d, want 2 (%+v)", len(lists), lists)
	}
	if lists[0] != (policyListSummary{Type: "community-match", Name: "UPSTREAM-TAGS", Entries: 1}) {
		t.Fatalf("lists[0] = %+v", lists[0])
	}
	if lists[1] != (policyListSummary{Type: "prefix-list", Name: "BOGONS", Entries: 2}) {
		t.Fatalf("lists[1] = %+v", lists[1])
	}
}
