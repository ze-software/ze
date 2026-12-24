// Design: docs/architecture/iface/management.md -- Which routers Ze uses
// Related: rtproto.go -- the protocol IDs

package rtproto

// RA is RTPROT_RA of the kernel, the protocol of a default route that it learned from a Router
// Advertisement.
const RA Proto = 9

// DemotedRAMetric is the metric Ze gives the IPv6 default routes of the kernel on an interface
// whose default route Ze writes itself (net.ipv6.conf.<if>.ra_defrtr_metric). It is one below
// the unreachable default that ends the table of each network instance
// (iprule.UnreachableDefaultMetric), so every route an operator would write wins over it.
const DemotedRAMetric uint32 = 4278198271

// IsDemotedRA reports whether a route of protocol at metric is the copy that the kernel keeps
// beside a default route of Ze. It says that the router is one. A reader that counts default
// routes MUST leave it out, because that of Ze is there for the same router.
func IsDemotedRA(protocol int, metric uint32) bool {
	return Proto(protocol) == RA && metric == DemotedRAMetric
}
