// Design: docs/architecture/ospf/ospf-ext-14-debug-introspection.md -- the AF-tagged SPF-explain view.
// RFC: standards/rfc/short/rfc2328.md (Section 16.4 path preference), standards/rfc/short/rfc5838.md (Section 2:
// AF identity of the OSPFv3 result).
//
// `show ospf spf | recursive` / `show ospf ipv6 spf | recursive` wrap the shared, AF-agnostic SPF
// explanation (spf/explain.go) with this engine's address family / Instance ID. Read-only:
// it reads the last computed result without a recompute (R-3).

package ospf

import ospfspf "github.com/ze-software/ze/internal/plugins/ospf/spf"

// spfExplainView is the AF-tagged SPF-explain payload.
type spfExplainView struct {
	AddressFamily string                 `json:"address-family"`
	InstanceID    uint8                  `json:"instance-id"`
	Prefixes      []ospfspf.ExplainEntry `json:"prefixes"`
}

// spfExplainViews renders the read-only per-prefix SPF explanation for this engine as a
// slice (empty when the SPF engine has not been initialized).
func (e *engine) spfExplainViews() []spfExplainView {
	if e.spf == nil {
		return []spfExplainView{}
	}
	prefixes := e.spf.ExplainSnapshot()
	if prefixes == nil {
		prefixes = []ospfspf.ExplainEntry{}
	}
	view := spfExplainView{AddressFamily: e.af.String(), Prefixes: prefixes}
	if e.dispatch != nil {
		view.InstanceID = e.dispatch.currentInstanceID()
	}
	return []spfExplainView{view}
}

// spfExplainSnapshot renders the read-only per-prefix SPF explanation, tagged with this
// engine's address family and Instance ID.
func (e *engine) spfExplainSnapshot() []any {
	views := e.spfExplainViews()
	out := make([]any, 0, len(views))
	for i := range views {
		out = append(out, views[i])
	}
	return out
}
