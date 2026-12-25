// Design: docs/guide/redistribution.md -- the IS-IS export chain over redistributed routes
// Related: consumer.go -- InjectRoute, which judges every route with c.exportVerdict
// Related: ../export_chain.go -- compiles `isis filter export` and calls c.SetExportChain

package isisredistribute

import (
	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
)

// exportPolicy is the compiled `isis filter export` chain of one Consumer.
type exportPolicy struct {
	chain ribpolicy.Chain
}

// SetExportChain installs chain as this consumer's IS-IS export chain. A nil
// chain clears it. Safe for concurrent use with InjectRoute. A route already in
// an LSP is not judged again by this call: the caller MUST call c.Rejudge after.
func (c *Consumer) SetExportChain(chain ribpolicy.Chain) {
	if chain == nil {
		c.exportChain.Store(nil)
		return
	}
	c.exportChain.Store(&exportPolicy{chain: chain})
}

// ExportChain answers the export chain SetExportChain installed last on this
// consumer, nil when none is. Safe for concurrent use.
func (c *Consumer) ExportChain() ribpolicy.Chain {
	policy := c.exportChain.Load()
	if policy == nil {
		return nil
	}
	return policy.chain
}

// exportVerdict judges entry against this consumer's export chain, answering
// the prefix metric to advertise and whether the chain accepts the route. The
// metric starts from the one the redistribute import chain set (entry.HasMetric),
// or DefaultRedistMetric when it set none, and an accepting export chain's metric
// set replaces it. FRR's isis_redist_update does the same with its one
// route-map: route_set_metric overwrites the redistribute default.
func (c *Consumer) exportVerdict(entry *configredist.RouteEntry) (metric uint32, accepted bool) {
	metric = DefaultRedistMetric
	if entry.HasMetric {
		metric = entry.Metric
	}
	policy := c.exportChain.Load()
	if policy == nil {
		return metric, true
	}
	verdict := policy.chain.Evaluate(entry.Route)
	if verdict.Action != ribpolicy.ActionAccept {
		return 0, false
	}
	if verdict.Sets.HasMetric {
		return verdict.Sets.Metric, true
	}
	return metric, true
}
