// Design: docs/architecture/api/process-protocol.md -- mandatory table-id on route-metrics and inject-wire-route
// Related: types.go -- RouteMetricsInput, InjectWireRouteInput, RoutingActivateInput
// Related: network_instance.go -- wire network-instance label validation

package rpc

import (
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Route table bounds enforced on plugin RPCs carrying a mandatory table-id.
// 254 is the Linux main table (default network instance); 1000..1999 are the
// routing tables reserved for named network instances.
const (
	DefaultRouteTableID uint32 = 254
	VRFRouteTableMin    uint32 = 1000
	VRFRouteTableMax    uint32 = 1999
)

const routingActivateInstancesJSONKey = "network-instances"

// ValidateRouteTableID checks a mandatory route table-id on plugin RPCs
// (route-metrics and inject-wire-route). Only 254 (main table) and 1000..1999
// (network instance tables) are accepted. Allocates nothing when tableID is
// valid.
func ValidateRouteTableID(tableID uint32) error {
	if tableID == DefaultRouteTableID {
		return nil
	}
	if tableID >= VRFRouteTableMin && tableID <= VRFRouteTableMax {
		return nil
	}
	var problem textbuf.Buffer
	if tableID == 0 {
		problem.Str("table-id is required (got 0; valid range is 254 or 1000..1999)")
	} else {
		problem.Str("table-id ").Uint32(tableID).Str(" is outside the valid range (254 or 1000..1999)")
	}
	return opererr.New(
		problem.String(),
		"only the main table (254) and network instance tables (1000..1999) carry routing tables",
		"set table-id to 254 for the main table, or to a configured network instance table in 1000..1999",
	)
}

// ValidateRoutingActivateInstances validates an optional network-instances list
// on RoutingActivateInput. Empty means all configured instances (or default).
// Non-empty entries must each be a valid network-instance-label (1..15 bytes).
func ValidateRoutingActivateInstances(instances []string) error {
	for _, name := range instances {
		if name == "" {
			return opererr.New(
				"network-instances must not contain an empty entry",
				"each entry in network-instances must name a network instance (or omit network-instances to activate all)",
				"omit network-instances for default/all, or pass valid network instance names (1..15 bytes)",
			)
		}
		if err := validateNetworkInstanceLabel(routingActivateInstancesJSONKey, name); err != nil {
			return err
		}
	}
	return nil
}
