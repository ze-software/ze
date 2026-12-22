// Design: docs/architecture/doctor-and-health-checks.md -- doctor codes owned by fib-p4
// Related: doctor_refused.go -- the fib-p4-refused-routes check and its code

package fibp4

import "github.com/ze-software/ze/internal/core/diagnostic"

// init registers the explanation of the code the fib-p4-refused-routes check
// reports, so `ze show diagnostic` describes it.
func init() {
	if err := diagnostic.Register(routeRefusedCodeMeta); err != nil {
		panic("BUG: fib-p4: doctor code registration refused: " + err.Error())
	}
}
