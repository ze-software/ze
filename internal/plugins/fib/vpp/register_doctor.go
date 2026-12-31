// Design: docs/architecture/mpls/mpls-kernel.md -- label-switching entries on the VPP data plane
// Related: doctor_label.go -- the fib-vpp-label-entries check and its code
// Related: doctor_route.go -- the fib-vpp-stale-routes check and its code
// Related: doctor_srv6.go -- the fib-vpp-srv6 check and its code
// Related: doctor_table.go -- the fib-vpp-table-id check and its code
// Related: doctor_refused.go -- the fib-vpp-refused-routes check and its code
// Related: doctor_reply_timeout.go -- the fib-vpp-route-failures check and its code
// Related: doctor_source_order.go -- the fib-vpp-source-priority and fib-vpp-linux-routes checks and their codes

package fibvpp

import "github.com/ze-software/ze/internal/core/diagnostic"

// exampleShowDoctor is the command every fib-vpp doctor diagnostic cites as
// its first example.
const exampleShowDoctor = "ze show doctor"

// init registers the explanation of each code the fib-vpp-label-entries,
// fib-vpp-stale-routes, fib-vpp-srv6, fib-vpp-table-id, fib-vpp-refused-routes,
// fib-vpp-route-failures, fib-vpp-source-priority and fib-vpp-linux-routes checks
// report, so `ze show diagnostic` describes it.
func init() {
	for _, meta := range []diagnostic.CodeMeta{
		pathMTUCodeMeta,
		staleLabelCodeMeta,
		staleRouteCodeMeta,
		srv6RefusedCodeMeta,
		srv6FormerTableCodeMeta,
		srv6FormerLocatorCodeMeta,
		tableIDCodeMeta,
		tableIDMissingCodeMeta,
		routeRefusedCodeMeta,
		routeFailedCodeMeta,
		noWriterCodeMeta,
		sourcePriorityCodeMeta,
		linuxRouteCodeMeta,
	} {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: fib-vpp: doctor code registration refused: " + err.Error())
		}
	}
}
