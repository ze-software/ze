// Design: docs/architecture/api/architecture.md -- service block and metrics registration for the REST transport
// Related: metrics.go -- registerRESTMetrics registers the source access refusal counter

package rest

import "github.com/ze-software/ze/internal/component/config"

func init() {
	if err := config.RegisterServiceBlock("environment/api-server/rest", "REST API"); err != nil {
		panic("BUG: api-rest: service block registration: " + err.Error())
	}
	registerRESTMetrics()
}
