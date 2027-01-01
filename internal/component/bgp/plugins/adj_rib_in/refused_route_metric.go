// Design: docs/plugin-development/metrics.md -- the received routes of a BGP peer that Adj-RIB-In refused
// Related: store_refusals.go -- recordStoreRefusalLocked, which counts each refused route here
// Related: pre_policy_config.go -- the configuration that names the peers

package adj_rib_in

import (
	"errors"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/core/metrics"
)

// metricTargetBGPPeer is the target of the subject, and the label that says which
// peer. It is not "peer": the states of a target are ze_<target>_state, and the
// reactor still registers a metric of its own as ze_peer_state.
const metricTargetBGPPeer = "bgp_peer"

const (
	refusedRoutesNumber    = "routes_total"
	refusedRoutesDirection = "in"
	refusedRoutesResult    = "refused"
)

// The states of the subject.
const (
	receivedRoutesPresent metrics.State = iota
	receivedRoutesUnreadable
)

// dynamicPeerPrefix starts the name of every member of a dynamic group, and of no
// configured peer (bgp/config validatePeerName refuses it).
const dynamicPeerPrefix = "dyn-"

// receivedRoutesSubject is what Adj-RIB-In keeps of each configured peer. The
// group stands for all the members of a dynamic group, because the configuration
// names no member.
var receivedRoutesSubject = metrics.MustDeclareSubject(metrics.SubjectDeclaration{
	Target: metricTargetBGPPeer,
	About:  "adj-rib-in",
	Labels: []string{metricTargetBGPPeer, metricLabelNetworkInstance},
	States: []string{
		receivedRoutesPresent:    "present",
		receivedRoutesUnreadable: "unreadable",
	},
	Numbers: []metrics.NumberDeclaration{{
		Type: refusedRoutesNumber,
		Kind: metrics.NumberCounter,
		Details: []metrics.DetailDeclaration{
			{Label: "direction", Options: []string{refusedRoutesDirection}},
			{Label: "result", Options: []string{refusedRoutesResult}},
		},
	}},
	Owner: adjRIBInPluginName,
})

var errBGPBlockUnreadable = errors.New("the bgp block is not a JSON object")

// metricPeers holds the names that the metrics have in each network instance: its
// configured peers and its dynamic groups, sorted. An instance with none is not in
// it. The default instance is "".
type metricPeers map[string][]string

// with returns p with the names of block, the `bgp` block of instance, in place of
// those it had. An empty block has none. It changes p, which the caller MUST own.
func (p metricPeers) with(instance, block string) (metricPeers, error) {
	var names []string
	if block != "" {
		tree, ok := configjson.ParseBGPSubtree(block)
		if !ok {
			return nil, errBGPBlockUnreadable
		}
		configjson.ForEachPeer(tree, func(name string, _, _ map[string]any, _ configjson.PeerOrigin) {
			if name != "" {
				names = append(names, name)
			}
		})
	}
	if len(names) == 0 {
		delete(p, instance)
		return p, nil
	}
	// A dynamic group and a peer can have one name, and then share the series.
	slices.Sort(names)
	if p == nil {
		p = make(metricPeers)
	}
	p[instance] = slices.Compact(names)
	return p, nil
}

// objects returns the objects of the subject for p.
func (p metricPeers) objects() []metrics.ObjectUse {
	var objects []metrics.ObjectUse
	for instance, names := range p {
		for _, name := range names {
			objects = append(objects, metrics.ObjectUse{Name: receivedRoutesObject(instance, name), Use: metrics.UseOn})
		}
	}
	return objects
}

func receivedRoutesObject(instance, name string) metrics.ObjectName {
	return metrics.ObjectName{name, metricNetworkInstanceLabel(instance)}
}

// extendMetricPeers adds the peers of a configuration that this plugin applied. It
// takes none away, because another plugin can still refuse the commit. The caller
// MUST call settleMetricPeers when the start or the reload has ended.
func (h *adjRIBHost) extendMetricPeers(peers metricPeers) {
	h.mu.Lock()
	h.metricPeers = peers
	h.mu.Unlock()
	objects := peers.objects()
	receivedRoutesSubject.Extend(objects)
	markReceivedRoutesPresent(objects)
}

// settleMetricPeers makes the peers of the metrics those of the configuration that
// runs: the one applied last, or the one that a rollback put back.
func (h *adjRIBHost) settleMetricPeers() {
	h.mu.RLock()
	peers := h.metricPeers
	h.mu.RUnlock()
	objects := peers.objects()
	receivedRoutesSubject.Reconcile(objects)
	markReceivedRoutesPresent(objects)
}

// markReceivedRoutesPresent says that the counts can be trusted, which holds for as
// long as this plugin runs. The process manager says otherwise when it dies.
func markReceivedRoutesPresent(objects []metrics.ObjectUse) {
	for i := range objects {
		receivedRoutesSubject.SetState(objects[i].Name, receivedRoutesPresent)
	}
}

// nameSourceLocked remembers which object of the metrics counts for source, from
// the identity that a received UPDATE carries. A refusal can come later, with no
// UPDATE beside it. The name goes with the owner (endSourceOwner). Caller MUST
// hold mu.
func (r *AdjRIBInManager) nameSourceLocked(source receivedPeer, name, group string) {
	if strings.HasPrefix(name, dynamicPeerPrefix) {
		name = group
	}
	if r.metricNames[source] == name {
		return
	}
	if r.metricNames == nil {
		r.metricNames = make(map[receivedPeer]string)
	}
	r.metricNames[source] = name
}

// countRefusedRouteLocked counts one route of peer that the store refused. A peer
// that the configuration does not have, such as one made by a command, has no
// object, and nothing is counted for it. Caller MUST hold mu.
func (r *AdjRIBInManager) countRefusedRouteLocked(peer receivedPeer) {
	object := receivedRoutesObject(r.networkInstance, r.metricNames[peer])
	refused, _ := receivedRoutesSubject.CounterOf(object, refusedRoutesNumber, refusedRoutesDirection, refusedRoutesResult)
	refused.Inc()
}
