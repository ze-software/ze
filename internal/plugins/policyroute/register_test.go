package policyroute

import (
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

func TestPolicyRegistration(t *testing.T) {
	reg := registry.Lookup("policy-routes")
	if reg == nil {
		t.Fatal("policy-routes plugin not registered")
	}
	if reg.Name != "policy-routes" {
		t.Errorf("name = %q, want policy-routes", reg.Name)
	}
	if reg.RunEngine == nil {
		t.Error("RunEngine is nil")
	}
	// Policy routing owns only the route list under the shared policy root,
	// so a policy block holding only filter instances does not load it.
	if len(reg.ConfigRoots) != 1 || reg.ConfigRoots[0] != "policy/route" {
		t.Errorf("ConfigRoots = %v, want [policy/route]", reg.ConfigRoots)
	}
	// Policy routing reads only the policy root for typed group definitions,
	// never the firewall root.
	if len(reg.ConfigReads) != 1 || reg.ConfigReads[0] != configRootPolicy {
		t.Errorf("ConfigReads = %v, want [%s]", reg.ConfigReads, configRootPolicy)
	}
}

// VALIDATES: policy/route[*] is registered as a service block so startup
// validation isolates an invalid policy route entry instead of failing boot.
// PREVENTS: a bad policy group reference under one policy route from failing
// daemon startup or excluding unrelated policy routes.
func TestPolicyRouteServiceBlockRegistered(t *testing.T) {
	concretePath, service, matched := config.MatchServiceBlock("policy/route[pbr]/rule[r1]/when/source-address")
	if !matched {
		t.Fatal("policy/route[pbr]/rule[r1]/when/source-address did not match any service block")
	}
	if concretePath != "policy/route[pbr]" {
		t.Errorf("concretePath = %q, want policy/route[pbr]", concretePath)
	}
	if service != "policy route pbr" {
		t.Errorf("service = %q, want %q", service, "policy route pbr")
	}
}
