// Design: docs/plugin-development/metrics.md -- the received routes of a BGP peer that the BGP RIB refused
// Related: rib_refused_routes.go -- refusedForRoom, which counts each refused route here
// Related: config_tx.go -- the configuration that names the peers
// Related: rib_vrf_runtime.go -- newConfigTx and handleConfigComplete, the two steps of a reload

package rib

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/core/metrics"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// metricTargetBGPPeer is the target of the subject, and the label that says which
// peer. bgp-adj-rib-in counts its own refused routes under the same one. It is not
// "peer": the states of a target are ze_<target>_state, and the reactor still
// registers a metric of its own as ze_peer_state.
const metricTargetBGPPeer = "bgp_peer"

const (
	refusedRoutesNumber    = "routes_total"
	refusedRoutesDirection = "in"
	refusedRoutesResult    = "refused"
)

// The states of the subject.
const (
	ribRoutesPresent metrics.State = iota
	ribRoutesUnreadable
)

// dynamicPeerPrefix starts the name of every member of a dynamic group, and of no
// configured peer (bgp/config validatePeerName refuses it).
const dynamicPeerPrefix = "dyn-"

// ribRoutesSubject is what the BGP RIB keeps of each configured peer. The group
// stands for all the members of a dynamic group, because the configuration names
// no member.
var ribRoutesSubject = metrics.MustDeclareSubject(metrics.SubjectDeclaration{
	Target: metricTargetBGPPeer,
	About:  "rib",
	Labels: []string{metricTargetBGPPeer, metricLabelNetworkInstance},
	States: []string{
		ribRoutesPresent:    "present",
		ribRoutesUnreadable: "unreadable",
	},
	Numbers: []metrics.NumberDeclaration{{
		Type: refusedRoutesNumber,
		Kind: metrics.NumberCounter,
		Details: []metrics.DetailDeclaration{
			{Label: "direction", Options: []string{refusedRoutesDirection}},
			{Label: "result", Options: []string{refusedRoutesResult}},
		},
	}},
	Owner: pluginName,
})

// metricPeerNames answers the names that the metrics have in one `bgp` block: its
// peers and its dynamic groups, sorted. A dynamic group and a peer can have one
// name, and then share the series.
func metricPeerNames(bgpCfg map[string]any) []string {
	var names []string
	configjson.ForEachPeer(bgpCfg, func(name string, _, _ map[string]any, _ configjson.PeerOrigin) {
		if name != "" {
			names = append(names, name)
		}
	})
	slices.Sort(names)
	return slices.Compact(names)
}

// metricPeerName answers the name that the metrics have for a session, from the
// name and the group that its UPDATE states.
func metricPeerName(name, group string) string {
	if strings.HasPrefix(name, dynamicPeerPrefix) {
		return group
	}
	return name
}

// metricPeerObjects returns the objects of the subject for every instance of cfg.
func metricPeerObjects(cfg *ribPluginConfig) []metrics.ObjectUse {
	var objects []metrics.ObjectUse
	add := func(instance string, names []string) {
		for _, name := range names {
			objects = append(objects, metrics.ObjectUse{Name: metrics.ObjectName{name, instance}, Use: metrics.UseOn})
		}
	}
	add(ni.DefaultName, cfg.defaultCfg.metricPeers)
	for name := range cfg.instances {
		add(name, cfg.instances[name].cfg.metricPeers)
	}
	return objects
}

// extendMetricPeers adds the peers of a configuration that this plugin applied. It
// takes none away, because another plugin can still refuse the commit. The caller
// MUST call settleMetricPeers when the start or the reload has ended.
func extendMetricPeers(cfg *ribPluginConfig) {
	objects := metricPeerObjects(cfg)
	ribRoutesSubject.Extend(objects)
	markRIBRoutesPresent(objects)
}

// settleMetricPeers makes the peers of the metrics those of the configuration that
// runs: the one applied last, or the one that a rollback put back.
func (rp *ribPlugin) settleMetricPeers() {
	rp.mu.RLock()
	running := rp.runningCfg
	rp.mu.RUnlock()
	var objects []metrics.ObjectUse
	if running != nil {
		objects = metricPeerObjects(running)
	}
	ribRoutesSubject.Reconcile(objects)
	markRIBRoutesPresent(objects)
}

// markRIBRoutesPresent says that the counts can be trusted, which holds for as long
// as this plugin runs. The process manager says otherwise when it dies.
func markRIBRoutesPresent(objects []metrics.ObjectUse) {
	for i := range objects {
		ribRoutesSubject.SetState(objects[i].Name, ribRoutesPresent)
	}
}

// countRefusedRoute counts one received route of the peer name that the tables
// refused. A peer that the configuration does not have, such as one that BMP
// reports, has no object, and nothing is counted for it.
func (r *RIBManager) countRefusedRoute(name string) {
	object := metrics.ObjectName{name, r.metricInstance()}
	refused, _ := ribRoutesSubject.CounterOf(object, refusedRoutesNumber, refusedRoutesDirection, refusedRoutesResult)
	refused.Inc()
}
