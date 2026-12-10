// Design: docs/architecture/ospf/ospf-ext-14-debug-introspection.md -- engine-arm helpers for the v6
// views and the shared debug enablement, keeping register.go thin.
// Related: register_multiaf.go -- selectInstances and afTaggedRow, the AF selection and the row
// identity every view in v3Views uses (docs/architecture/ospf/ospf-ext-15-multi-af.md).
// Related: cmd_pipes.go -- Stage 4 pipe parsing and named JSON envelopes.

package ospf

import sdk "github.com/ze-software/ze/pkg/plugin/sdk"

// debugEnableResult is the typed JSON payload of the shared enable/disable toggle.
type debugEnableResult struct {
	Action  string `json:"action"`
	Enabled bool   `json:"enabled"`
}

// v3ViewFunc answers one OSPFv3 view of command from the address-family engines selected
// by pipes (`| limit address-family <af>`, `| limit type <type>`, `| limit scope <scope>`,
// `| depth <n>`, `| recursive`). v2 is the OSPFv2 base engine, read only by the
// segment-routing fallback and by the OSPFv2 part of `show ospf database
// router-information`.
type v3ViewFunc func(set *v6EngineSet, v2 *engine, command string, pipes []sdk.PipeOperation) (any, error)

// v3Views holds the 7 surviving per-address-family OSPFv3 views, keyed by command name.
// Each answer is a named JSON object envelope whose rows lead with their instance's
// `address-family` and `instance-id`. The AF listings (`show ospf ipv6`,
// `show ospf ipv6 instance`) and Router Information view (`show ospf ipv6 database
// router-information`) sit beside v3Views in executeOSPFCommand.
//
// RFC 5838 Section 1.1: "The presence of a separate link state database per address family
// is also easier to debug and operate."
var v3Views = map[string]v3ViewFunc{
	// RFC 4552: per-interface IPsec status (bare) or full ISM/timer detail (| depth 2 / | recursive).
	cmdShowIPv6Interface: v3InterfaceView,
	// Neighbor summary (bare) or full DD/Options detail (| depth 2 / | recursive).
	cmdShowIPv6Neighbor: v3NeighborView,
	// SPF run history (bare) plus per-prefix explanations (| depth 2 / | recursive).
	cmdShowIPv6SPF: v3SPFView,
	// RFC 5838: OSPFv3-computed routes across running address families.
	cmdShowIPv6Route: v3RouteView,
	// RFC 5187: the Graceful Restart state, one record per AF instance.
	cmdShowIPv6GracefulRestart: v3GracefulRestartView,
	// RFC 8666: the Segment Routing state, one record per AF instance.
	cmdShowIPv6SegmentRouting: v3SegmentRoutingView,
	// RFC 5340 / RFC 8362: scope-aware OSPFv3 LSDB with | limit type and | limit scope.
	cmdShowIPv6Database: v3DatabaseView,
}

// taggedRows gathers the rows of each instance, in instance order, each led by its identity.
func taggedRows(instances []afInstance, rows func(*engine) []any) []any {
	out := make([]any, 0, len(instances))
	for _, inst := range instances {
		for _, row := range rows(inst.eng) {
			out = append(out, inst.tag(row))
		}
	}
	return out
}

func v3InterfaceView(set *v6EngineSet, _ *engine, cmd string, pipes []sdk.PipeOperation) (any, error) {
	filter, err := parseOSPFV3SimpleLimit(cmd, pipes)
	if err != nil {
		return nil, err
	}
	instances, err := selectV6InstancesForFilter(set, cmd, filter.addressFamily)
	if err != nil {
		return nil, err
	}
	if ospfPipeDetailRequested(pipes) {
		return ospfInterfacesEnvelope{Interfaces: taggedRows(instances, (*engine).v3InterfaceDetailSnapshot)}, nil
	}
	return ospfInterfacesEnvelope{Interfaces: taggedRows(instances, (*engine).ipsecInterfaceSnapshot)}, nil
}

func v3NeighborView(set *v6EngineSet, _ *engine, cmd string, pipes []sdk.PipeOperation) (any, error) {
	filter, err := parseOSPFV3SimpleLimit(cmd, pipes)
	if err != nil {
		return nil, err
	}
	instances, err := selectV6InstancesForFilter(set, cmd, filter.addressFamily)
	if err != nil {
		return nil, err
	}
	if ospfPipeDetailRequested(pipes) {
		return ospfNeighborsEnvelope{Neighbors: taggedRows(instances, (*engine).v3NeighborDetailSnapshot)}, nil
	}
	return ospfNeighborsEnvelope{Neighbors: taggedRows(instances, (*engine).neighborSnapshot)}, nil
}

func v3SPFView(set *v6EngineSet, _ *engine, cmd string, pipes []sdk.PipeOperation) (any, error) {
	filter, err := parseOSPFV3SimpleLimit(cmd, pipes)
	if err != nil {
		return nil, err
	}
	instances, err := selectV6InstancesForFilter(set, cmd, filter.addressFamily)
	if err != nil {
		return nil, err
	}
	env := ospfSPFEnvelope{Runs: taggedRows(instances, (*engine).spfSnapshot)}
	if ospfPipeDetailRequested(pipes) {
		explains := make([]spfExplainView, 0, len(instances))
		for _, inst := range instances {
			explains = append(explains, inst.eng.spfExplainViews()...)
		}
		env.Explain = explains
	}
	return env, nil
}

func v3RouteView(set *v6EngineSet, _ *engine, cmd string, pipes []sdk.PipeOperation) (any, error) {
	filter, err := parseOSPFV3SimpleLimit(cmd, pipes)
	if err != nil {
		return nil, err
	}
	instances, err := selectV6InstancesForFilter(set, cmd, filter.addressFamily)
	if err != nil {
		return nil, err
	}
	return ospfRoutesEnvelope{Routes: taggedRows(instances, (*engine).routeSnapshot)}, nil
}

func v3GracefulRestartView(set *v6EngineSet, _ *engine, cmd string, pipes []sdk.PipeOperation) (any, error) {
	filter, err := parseOSPFV3SimpleLimit(cmd, pipes)
	if err != nil {
		return nil, err
	}
	instances, err := selectV6InstancesForFilter(set, cmd, filter.addressFamily)
	if err != nil {
		return nil, err
	}
	rows := taggedRows(instances, func(e *engine) []any { return []any{e.grSnapshot()} })
	return ospfv3GracefulRestartEnvelope{Instances: rows}, nil
}

// v3SegmentRoutingView answers the RFC 8666 Segment Routing state of each selected engine.
// With no OSPFv3 address family running and none named, it answers the IPv6 SR state of
// the OSPFv2 base engine's Router ID wrapped in the named envelope. Naming an address
// family when none runs is refused like any AF that is not running.
func v3SegmentRoutingView(set *v6EngineSet, v2 *engine, cmd string, pipes []sdk.PipeOperation) (any, error) {
	filter, err := parseOSPFV3SimpleLimit(cmd, pipes)
	if err != nil {
		return nil, err
	}
	instances, err := selectV6InstancesForFilter(set, cmd, filter.addressFamily)
	if err != nil {
		return nil, err
	}
	if len(instances) == 0 {
		if v2 == nil {
			return ospfv3SegmentRoutingEnvelope{Instances: []any{}}, nil
		}
		fallback := afTaggedRow{
			addressFamily: afIPv6Unicast,
			instanceID:    0,
			row:           v2.srSnapshot(interfaceFamilyIPv6),
		}
		return ospfv3SegmentRoutingEnvelope{Instances: []any{fallback}}, nil
	}
	rows := taggedRows(instances, func(e *engine) []any { return []any{e.srSnapshot(interfaceFamilyIPv6)} })
	return ospfv3SegmentRoutingEnvelope{Instances: rows}, nil
}

// v3DatabaseView answers `show ospf ipv6 database` with optional `| limit address-family`,
// `| limit type`, and `| limit scope` narrowing wrapped in a named JSON envelope. The bare
// view answers each LSA's scope-aware header; `| depth 2` or deeper and `| recursive` add
// the decoded body, as the sibling OSPFv3 views add their detail.
func v3DatabaseView(set *v6EngineSet, _ *engine, cmd string, pipes []sdk.PipeOperation) (any, error) {
	filter, err := parseOSPFV3DatabaseLimits(cmd, pipes)
	if err != nil {
		return nil, err
	}
	var cmdArgs []string
	if filter.addressFamily != "" {
		cmdArgs = []string{keywordAddressFamily, filter.addressFamily}
	}
	records, err := v6DatabaseDetail(set, cmd, cmdArgs, filter.lsaType, filter.scope, ospfPipeDetailRequested(pipes))
	if err != nil {
		return nil, err
	}
	return ospfv3DatabaseEnvelope{Databases: records}, nil
}

// v6DatabaseDetail renders the OSPFv3 database of each selected address-family engine, one
// record per AF led by its address family and Instance ID, optionally filtered by LS-type
// name and/or flooding scope, with each LSA body decoded when decode is set. With no OSPFv3
// address family running and none named it answers the empty record of the default
// IPv6-unicast family.
func v6DatabaseDetail(set *v6EngineSet, command string, cmdArgs []string, typeFilter, scope string, decode bool) ([]any, error) {
	instances, err := set.selectInstances(command, cmdArgs)
	if err != nil {
		return nil, err
	}
	if len(instances) == 0 {
		return []any{v3DetailDatabase{AddressFamily: afIPv6Unicast.String(), LSAs: []v3DetailLSA{}}}, nil
	}
	out := make([]any, 0, len(instances))
	for _, inst := range instances {
		records, err := inst.eng.v3DatabaseDetailSnapshot(typeFilter, scope, decode)
		if err != nil {
			return nil, err
		}
		out = append(out, records...)
	}
	return out, nil
}
