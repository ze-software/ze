// Test entry points for isolated policy-chain judgements without a live peer.
package reactor

import (
	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
)

func (r *Reactor) runEgressPolicyChain(policy filterapi.Policy, address string, peerAS, localAS uint32, internal bool, session *policyview.Session, update *wireu.WireUpdate) egressStepResult {
	return r.runEgressPolicyChainForPeer(nil, policy, address, peerAS, localAS, internal, session, update)
}

func (r *Reactor) runEgressPolicyChainASN4(policy filterapi.Policy, address string, peerAS, localAS uint32, internal bool, session *policyview.Session, update *wireu.WireUpdate, asn4 bool) egressStepResult {
	return r.runEgressPolicyChainASN4ForPeer(nil, policy, address, peerAS, localAS, internal, session, update, asn4, nil)
}
