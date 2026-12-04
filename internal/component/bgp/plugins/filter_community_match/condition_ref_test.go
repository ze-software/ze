package filter_community_match

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/policy"
)

// TestMatchConditionNamingNoCommunityMatchIsRefused proves a statement whose
// community-match condition names something that is not a community-match list
// is refused when its chain compiles, with the resolver's message naming the
// reference.
// Method: compile a one-member chain naming statement "m" whose condition names
// (a) "MISSING", which no instance holds, and (b) "m" itself, an instance of
// type statement; each compile must fail with the exact refusal.
//
// MUTATION: dropping either check in registryResolver
// (internal/component/bgp/policychain/chain.go) turns the case red.
func TestMatchConditionNamingNoCommunityMatchIsRefused(t *testing.T) {
	for name, tc := range map[string]struct{ ref, want string }{
		"undefined": {"MISSING",
			`"MISSING" is not a community-match defined under the policy root; define policy community-match MISSING, or name an existing one`},
		"another type": {"m", `"m" is a statement, not a community-match; name a community-match defined under the policy root`},
	} {
		t.Run(name, func(t *testing.T) {
			stmtCfg := map[string]any{
				"rule": map[string]any{
					"r1": map[string]any{
						"when":   map[string]any{filterTypeName: tc.ref},
						"action": "accept",
					},
				},
			}
			reg, err := policy.NewRegistry(policy.Instance{Name: "m", Type: policy.StatementFilterType, Config: stmtCfg})
			if err != nil {
				t.Fatalf("registry: %v", err)
			}
			_, err = policychain.Compile(testAttachmentBGP, reg, []policychain.Member{{Name: "m"}}, policy.FinalAccept, policychain.Bases{})
			if err == nil {
				t.Fatalf("compile accepted the community-match condition naming %q", tc.ref)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("compile error = %q, want it to hold %q", err, tc.want)
			}
		})
	}
}
