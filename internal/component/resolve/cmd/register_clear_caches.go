// Design: docs/architecture/resolve.md -- Clearing a resolver cache
// Related: clear_caches.go -- the handlers registered here

package cmd

import (
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-resolve:clear-peeringdb-cache-all", Handler: handleClearPeeringDBCacheAll},
		plugindispatch.RPCRegistration{WireMethod: "ze-resolve:clear-peeringdb-cache-asn", Handler: handleClearPeeringDBCacheASN},
		plugindispatch.RPCRegistration{WireMethod: "ze-resolve:clear-irr-cache-all", Handler: handleClearIRRCacheAll},
		plugindispatch.RPCRegistration{WireMethod: "ze-resolve:clear-irr-cache-as-set", Handler: handleClearIRRCacheASSet},
		plugindispatch.RPCRegistration{WireMethod: "ze-resolve:clear-cymru-cache-all", Handler: handleClearCymruCacheAll},
		plugindispatch.RPCRegistration{WireMethod: "ze-resolve:clear-cymru-cache-address", Handler: handleClearCymruCacheAddress},
	)
}
