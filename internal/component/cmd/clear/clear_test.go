package clear

import (
	"testing"

	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"

	_ "github.com/ze-software/ze/internal/component/iface/cmd"
	_ "github.com/ze-software/ze/internal/component/ike/cmd"
	_ "github.com/ze-software/ze/internal/component/resolve/cmd"
)

func TestAllClearCommandsHaveRegisteredRPC(t *testing.T) {
	want := map[string]string{
		"ze-resolve:clear-dns-cache":           "internal/component/resolve/cmd",
		"ze-resolve:clear-peeringdb-cache-all": "internal/component/resolve/cmd",
		"ze-resolve:clear-peeringdb-cache-asn": "internal/component/resolve/cmd",
		"ze-resolve:clear-irr-cache-all":       "internal/component/resolve/cmd",
		"ze-resolve:clear-irr-cache-as-set":    "internal/component/resolve/cmd",
		"ze-resolve:clear-cymru-cache-all":     "internal/component/resolve/cmd",
		"ze-resolve:clear-cymru-cache-address": "internal/component/resolve/cmd",
		"ze-iface:clear-interface-counters":    "internal/component/iface/cmd",
		"ze-ike:clear-vpn-ipsec-sa":            "internal/component/ike/cmd",
	}

	rpcs := plugindispatch.AllBuiltinRPCs()
	registered := make(map[string]bool, len(rpcs))
	for _, r := range rpcs {
		registered[r.WireMethod] = true
	}

	for method, owner := range want {
		if !registered[method] {
			t.Errorf("WireMethod %q (owner: %s) has no registered RPC handler", method, owner)
		}
	}

	for method := range want {
		count := 0
		for _, r := range rpcs {
			if r.WireMethod == method {
				count++
			}
		}
		if count > 1 {
			t.Errorf("WireMethod %q registered %d times, want exactly 1", method, count)
		}
	}
}
