// Design: ai/rules/plugins.md -- OSPF web routes self-registration
// Related: handler_ospf.go -- the neighbor and database views these routes serve
//
// Inject is never surfaced on the web (spec-ospf-ext-14 R-6): only read-only
// show commands are routed here.

package web

import "net/http"

func init() {
	ospf := func(d RouteDeps) *ospfHandlers {
		return &ospfHandlers{Renderer: d.Renderer, Dispatch: d.Dispatch}
	}
	RegisterWebRoute(WebRoute{Pattern: "GET /ospf", Wrap: WrapAuth, Build: func(d RouteDeps) http.Handler {
		return ospf(d).handleOSPFNeighbors()
	}})
	RegisterWebRoute(WebRoute{Pattern: "GET /ospf/neighbors", Wrap: WrapAuth, Build: func(d RouteDeps) http.Handler {
		return ospf(d).handleOSPFNeighbors()
	}})
	RegisterWebRoute(WebRoute{Pattern: "GET /ospf/neighbors/stream", Wrap: WrapAuth, Build: func(d RouteDeps) http.Handler {
		return ospf(d).handleOSPFNeighborsSSE()
	}})
	RegisterWebRoute(WebRoute{Pattern: "GET /ospf/database", Wrap: WrapAuth, Build: func(d RouteDeps) http.Handler {
		return ospf(d).handleOSPFDatabase()
	}})
	RegisterWebRoute(WebRoute{Pattern: "GET /ospf/database/stream", Wrap: WrapAuth, Build: func(d RouteDeps) http.Handler {
		return ospf(d).handleOSPFDatabaseSSE()
	}})
	RegisterWebRoute(WebRoute{Pattern: "GET /ospf/database/opaque", Wrap: WrapAuth, Build: func(d RouteDeps) http.Handler {
		return ospf(d).handleOSPFOpaqueDatabase()
	}})
	RegisterWebRoute(WebRoute{Pattern: "GET /ospf/database/opaque/stream", Wrap: WrapAuth, Build: func(d RouteDeps) http.Handler {
		return ospf(d).handleOSPFOpaqueDatabaseSSE()
	}})
	RegisterWebRoute(WebRoute{Pattern: "GET /ospfv3/database", Wrap: WrapAuth, Build: func(d RouteDeps) http.Handler {
		return ospf(d).handleOSPFv3Database()
	}})
	RegisterWebRoute(WebRoute{Pattern: "GET /ospfv3/database/stream", Wrap: WrapAuth, Build: func(d RouteDeps) http.Handler {
		return ospf(d).handleOSPFv3DatabaseSSE()
	}})
}
