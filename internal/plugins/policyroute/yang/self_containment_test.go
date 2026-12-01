package yang

import (
	"strings"
	"testing"
)

func TestPolicyrouteCmdSchemaOwnsShowPolicyRoutes(t *testing.T) {
	for _, want := range []string{
		`ze:command "ze-policyroute:show-policy-routes"`,
		"container policy",
		"container routes",
	} {
		if !strings.Contains(ZePolicyrouteCmd.SourceText(), want) {
			t.Errorf("ze-policyroute-cmd.yang must declare %q so removing policyroute removes the surface", want)
		}
	}
}
