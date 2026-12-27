// Design: docs/architecture/config/syntax.md — filter chain config parsing
// Overview: peers.go — peer configuration extraction

package bgpconfig

import (
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/reactor/loopdetect"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
)

// extractFilterPolicies reads both directions from one original configuration layer.
func extractFilterPolicies(tree *config.Tree, path string) (policy.Chain, policy.Chain, error) {
	importChain, err := policy.ExtractChain(tree, "import", path)
	if err != nil {
		return policy.Chain{}, policy.Chain{}, err
	}
	exportChain, err := policy.ExtractChain(tree, "export", path)
	return importChain, exportChain, err
}

// validateFilterPolicies visits the bounded BGP/group/peer hierarchy across
// every BGP block (default and named network instances) before resolving
// defaults, including layers that have no peer or dynamic template.
func validateFilterPolicies(tree *config.Tree) error {
	for _, block := range config.BGPBlocks(tree) {
		base := doctorComponentBGP
		if block.Instance != "" {
			base = block.OperatorPath
		}
		if err := validatePolicyLayer(block.Tree, base); err != nil {
			return err
		}
		for _, group := range block.Tree.GetListOrdered("group") {
			path := base + "/group/" + group.Key
			if err := validatePolicyLayer(group.Value, path); err != nil {
				return err
			}
			for _, peer := range group.Value.GetListOrdered("peer") {
				if err := validatePolicyLayer(peer.Value, path+"/peer/"+peer.Key); err != nil {
					return err
				}
			}
		}
		for _, peer := range block.Tree.GetListOrdered("peer") {
			if err := validatePolicyLayer(peer.Value, base+"/peer/"+peer.Key); err != nil {
				return err
			}
		}
	}
	return nil
}

func validatePolicyLayer(tree *config.Tree, path string) error {
	for _, direction := range []string{"import", "export"} {
		if _, err := policy.ParseChainFinal(tree, direction, path); err != nil {
			return err
		}
	}
	return nil
}

// canonicalizeFilterRefs rewrites each chain ref to the form runtime dispatch
// consumes and binds a configured loop-detection instance to the engine's
// loop step, answering the refs and their parallel bindings (nil when none is
// bound) for filterapi.Policy.WithBoundFilters.
//
// A configured loop-detection instance receives the loop step's ownership
// and the owner-qualified name loopdetect.BindLoopDetection gives it; a matching prefix alone
// never grants it. Built-in next-hop:* steps keep their exact name with
// inProcess false because they compile directly into policychain.Chain.
// A ref naming a compiled-in plugin alone becomes that plugin's filter named
// default (defaultFilterRef).
// Every other ref is rewritten by policy.CanonicalName, which accepts the
// plugin, filter-type and plain forms, and keeps RPC dispatch.
// Deactivation state (policy.Ref.Inactive) is carried structurally and
// preserved across the rewrite; the name itself is always clean.
func canonicalizeFilterRefs(chain []policy.Ref, reg *policy.Registry) ([]policy.Ref, []bool) {
	if len(chain) == 0 {
		return chain, nil
	}
	out := make([]policy.Ref, len(chain))
	var bound []bool
	typesMap := registry.FilterTypesMap()
	for i, ref := range chain {
		out[i] = ref
		if _, builtin := policychain.BuiltinNextHopMode(ref.Name); builtin {
			continue
		}
		if reg != nil {
			if entry, ok := reg.Lookup(filterInstanceName(ref.Name)); ok {
				if named, inProcess := loopdetect.BindLoopDetection(ref, entry.Type); inProcess {
					out[i] = named
					if bound == nil {
						bound = make([]bool, len(chain))
					}
					bound[i] = true
					continue
				}
			}
		}
		if alone, ok := defaultFilterRef(reg, ref.Name); ok {
			out[i].Name = alone
			continue
		}
		out[i].Name = policy.CanonicalName(ref.Name, reg, typesMap)
	}
	return out, bound
}
