// Design: docs/architecture/testing/interop.md -- scenario discovery and selector contract
//
// Package suites registers the static carrier metadata for every interop lab
// without importing the lab runners or Ze product packages, so tools such as
// internal/le/rfc can map checker paths to suite actions without pulling in
// plugin/all.
package suites

import "github.com/ze-software/ze/internal/le/interoplab"

const (
	// BGPSuite names the BGP interop suite.
	BGPSuite = "bgp"
	// BGPScenarioRoot holds one directory per BGP scenario.
	BGPScenarioRoot = "test/interop/scenarios"
	// BGPSelectorVariable selects one BGP scenario.
	BGPSelectorVariable = "INTEROP_SCENARIO"

	// IPsecSuite names the IPsec interop suite.
	IPsecSuite = "ipsec"
	// IPsecScenarioRoot holds one directory per IPsec scenario.
	IPsecScenarioRoot = "test/interop-ipsec/scenarios"
	// IPsecSelectorVariable selects one IPsec scenario.
	IPsecSelectorVariable = "IPSEC_INTEROP_SCENARIO"

	// L2TPSuite names the L2TP interop suite.
	L2TPSuite = "l2tp"
	// L2TPScenarioRoot holds one directory per L2TP scenario.
	L2TPScenarioRoot = "test/interop-l2tp/scenarios"
	// L2TPSelectorVariable selects one L2TP scenario.
	L2TPSelectorVariable = "ZE_L2TP_INTEROP_SCENARIO"

	// PPPoESuite names the PPPoE interop suite.
	PPPoESuite = "pppoe"
	// PPPoEScenarioRoot holds one directory per PPPoE scenario.
	PPPoEScenarioRoot = "test/interop-pppoe/scenarios"
	// PPPoESelectorVariable selects one PPPoE scenario.
	PPPoESelectorVariable = "ZE_PPPOE_INTEROP_SCENARIO"

	// RADIUSSuite names the RADIUS admin interop suite.
	RADIUSSuite = "radius"
	// RADIUSScenarioRoot holds one directory per RADIUS admin scenario.
	RADIUSScenarioRoot = "test/interop-radius/scenarios"
	// RADIUSSelectorVariable selects one RADIUS admin scenario.
	RADIUSSelectorVariable = "RADIUS_INTEROP_SCENARIO"

	// RADIUSSubscriberSuite names the RADIUS subscriber interop suite.
	RADIUSSubscriberSuite = "radius-subscriber"
	// RADIUSSubscriberScenarioRoot holds one directory per RADIUS subscriber scenario.
	RADIUSSubscriberScenarioRoot = "test/interop-radius-subscriber/scenarios"
	// RADIUSSubscriberSelectorVariable selects one RADIUS subscriber scenario.
	RADIUSSubscriberSelectorVariable = "RADIUS_SUBSCRIBER_INTEROP_SCENARIO"

	// RSVPTESuite names the RSVP-TE interop suite.
	RSVPTESuite = "rsvpte"
	// RSVPTEScenarioRoot holds one directory per RSVP-TE scenario.
	RSVPTEScenarioRoot = "test/interop-rsvpte/scenarios"
	// RSVPTESelectorVariable selects one RSVP-TE scenario.
	RSVPTESelectorVariable = "RSVPTE_INTEROP_SCENARIO"

	// TopologySuite names the multi-node topology interop suite.
	TopologySuite = "topology"
	// TopologyScenarioRoot holds one directory per topology scenario.
	TopologyScenarioRoot = "test/interop-topology/scenarios"
	// TopologySelectorVariable selects one topology scenario.
	TopologySelectorVariable = "TOPOLOGY_INTEROP_SCENARIO"
)

// Static carrier metadata for every interop lab. Each lab's register_catalog.go
// copies these fields when registering its runner catalog, and
// interoplab.RegisterCatalog panics if they disagree.
var (
	BGP = interoplab.SuiteMeta{
		Suite:            BGPSuite,
		Package:          "internal/le/interoplab/bgp/",
		ScenarioRoot:     BGPScenarioRoot,
		SelectorVariable: BGPSelectorVariable,
		Action:           "test integration/interop",
	}
	IPsec = interoplab.SuiteMeta{
		Suite:            IPsecSuite,
		Package:          "internal/le/interoplab/ipsec/",
		ScenarioRoot:     IPsecScenarioRoot,
		SelectorVariable: IPsecSelectorVariable,
		Action:           "test integration/interop-ipsec",
	}
	L2TP = interoplab.SuiteMeta{
		Suite:            L2TPSuite,
		Package:          "internal/le/interoplab/l2tp/",
		ScenarioRoot:     L2TPScenarioRoot,
		SelectorVariable: L2TPSelectorVariable,
		Action:           "test deployment/docker-l2tp-ppp",
	}
	PPPoE = interoplab.SuiteMeta{
		Suite:            PPPoESuite,
		Package:          "internal/le/interoplab/pppoe/",
		ScenarioRoot:     PPPoEScenarioRoot,
		SelectorVariable: PPPoESelectorVariable,
		Action:           "test deployment/docker-pppoe-accel",
	}
	RADIUS = interoplab.SuiteMeta{
		Suite:            RADIUSSuite,
		Package:          "internal/le/interoplab/radius/",
		ScenarioRoot:     RADIUSScenarioRoot,
		SelectorVariable: RADIUSSelectorVariable,
		Action:           "test integration/interop-radius",
	}
	RADIUSSubscriber = interoplab.SuiteMeta{
		Suite:            RADIUSSubscriberSuite,
		Package:          "internal/le/interoplab/radiussubscriber/",
		ScenarioRoot:     RADIUSSubscriberScenarioRoot,
		SelectorVariable: RADIUSSubscriberSelectorVariable,
		Action:           "test integration/interop-radius-subscriber",
	}
	RSVPTE = interoplab.SuiteMeta{
		Suite:            RSVPTESuite,
		Package:          "internal/le/interoplab/rsvpte/",
		ScenarioRoot:     RSVPTEScenarioRoot,
		SelectorVariable: RSVPTESelectorVariable,
		Action:           "test integration/interop-rsvpte",
	}
	Topology = interoplab.SuiteMeta{
		Suite:            TopologySuite,
		Package:          "internal/le/interoplab/topology/",
		ScenarioRoot:     TopologyScenarioRoot,
		SelectorVariable: TopologySelectorVariable,
		Action:           "test integration/interop-topology",
	}
)
