package gr

import (
	"bytes"
	"encoding/binary"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	gryang "github.com/ze-software/ze/internal/component/bgp/plugins/gr/yang"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/metrics"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func grBusSends() []rpc.MessageSendDecl {
	// The definition notice tells the reactor whose advertise-llgr-stale a reload
	// changed (newRuntimeConfigTx).
	return append([]rpc.MessageSendDecl{
		{Message: events.NamespaceCLI + ":request bgp rib source retain-routes"},
		{Message: events.NamespaceCLI + ":request bgp rib source mark-stale"},
		{Message: events.NamespaceCLI + ":request bgp rib source purge-stale"},
		{Message: events.NamespaceCLI + ":request bgp rib source release-routes"},
		{Message: events.NamespaceCLI + ":request bgp rib source delete-with-community"},
		{Message: events.NamespaceCLI + ":request bgp rib source attach-community"},
		{Message: events.NamespaceCLI + ":" + cmdRIBSourceReadvertise},
		{Message: retention.Namespace + ":" + retention.EventType},
		{Message: retention.Namespace + ":" + retention.CleanupEventType},
	}, filterapi.DefinitionSends()...)
}

func grBusReceives() []rpc.MessageReceiveDecl {
	return []rpc.MessageReceiveDecl{
		{
			Message: bgpevents.Namespace + ":" + bgpevents.EventOpen,
			Tags: []rpc.MessageTagDecl{{
				Name:   events.TagDirection,
				Values: []string{events.DirectionReceived, events.DirectionSent},
			}},
		},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventState},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventEOR},
		{Message: retention.Namespace + ":" + retention.EndedEventType},
	}
}

// grPluginName is the registration name of this plugin, and the name an
// operator writes in `use bgp-gr` or `run "ze plugin bgp-gr"`.
const grPluginName = "bgp-gr"

// configRootBGP is the configuration root this plugin reads its peers from.
const (
	configRootBGP = "bgp"
	// instanceRootBGP is the `bgp` block of a network instance, as a declared
	// root. The engine makes one section for each instance that has one.
	instanceRootBGP = ni.ConfigRoot + "/" + ni.InstanceListKey + "/" + registry.AnyEntry + "/" + configRootBGP
	// instancePlugin owns the list of network instances. It carries the need
	// that loads bgp-gr when only an instance has a `bgp` block.
	instancePlugin = "network-instance"
)

// The ordering edges among plugins, declared once for both readers: the
// registry.Registration below and the Stage 1 declaration runGRPlugin sends,
// which is the only source of a forked engine's edges (state delivery orders
// an external program by its own declaration, bgp/server
// sortByReverseDependencyTier).
var (
	// grDependencies: bgp-rib marks and purges the stale routes this plugin
	// decides on, and takes the DOWN after this plugin. policy owns the route
	// field vocabulary and the filter types this plugin fills (fieldStale,
	// grFilterDecls), so it names policy the way every filter plugin does
	// (policy.PluginName). bgp lists policy too, so a daemon running this
	// plugin always loads it.
	grDependencies = []string{"bgp-rib", policy.PluginName}
	// grOptionalDependencies and grStartAfter put this plugin's retention
	// verdict (bgp-gr/retention) ahead of the route server's and the route
	// reflector's and received-validation owners' DOWN, which consume it.
	// Order only: a graceful-restart configuration loads no optional validator.
	grOptionalDependencies = []string{"bgp-rs"}
	grStartAfter           = []string{"bgp-rr", "bgp-adj-rib-in", "bgp-rpki"}
)

// fieldStale is the route metadata key this plugin's LLGR ingress step
// writes (gr_filter.go, evaluateLLGRIngress), the stale level a uint8 holds, as a field of the
// BGP route view (spec-filter-wire-6-stage-filters D-8).
var fieldStale = policy.MustRegisterField("stale", policy.RouteView{})

// fieldAttachNoExport is the forwarding treatment this plugin's LLGR egress step
// sets toward a neighbor RFC 9494 Section 4.6 applies to (llgrEgressVerdict). It
// carries NO_EXPORT past that neighbor's send-community setting, which the forward
// path applies after the export chain.
var fieldAttachNoExport = policy.MustRegisterField("attach-no-export", policy.RouteView{})

func init() {
	registerGRDoctorCodes()
	policyview.MustRegisterMetadata(fieldStale, policyview.MetadataOctet)
	resolveLLGRReaders()

	// The engine ends the long-lived period of the families a commit takes off
	// this list (onRetentionEnded).
	retention.MustRegisterSetting(llgrRetention)

	// RFC 9494 Section 4.3: "The LLGR_STALE community MUST NOT be removed when
	// the route is further advertised."
	var llgrStaleWire [4]byte
	binary.BigEndian.PutUint32(llgrStaleWire[:], uint32(attribute.CommunityLLGRStale))
	filterapi.RegisterPreservedCommunity(llgrStaleWire)

	// RFC 9494 Section 4.6: "The NO_EXPORT community [RFC1997] MUST be attached to the stale routes."
	policyview.MustRegisterCommunityTreatment(fieldAttachNoExport, grPluginName, communityNoExport)

	// Register LLGR well-known community names (RFC 9494).
	for _, c := range []struct {
		value attribute.Community
		name  string
	}{
		{attribute.CommunityLLGRStale, "llgr-stale"},
		{attribute.CommunityNoLLGR, "no-llgr"},
	} {
		if err := attribute.RegisterCommunityName(c.value, c.name); err != nil {
			logger().Error("community registration failed", "error", err)
		}
	}

	reg := registry.Registration{
		Name:            grPluginName,
		Description:     "Graceful Restart capability and mechanism plugin",
		RFCs:            []string{"4724", "9494"},
		SupportsCapa:    true,
		Features:        "capa yang",
		ConfigRoots:     []string{configRootBGP, instanceRootBGP},
		YANG:            gryang.ZeGracefulRestart,
		CapabilityCodes: []uint8{64, 71},
		// The RFC 9494 Section 4.3 procedures, served by evaluateGRFilter and
		// inserted where a peer's config makes Ze advertise LLGR.
		Filters:          grFilterDecls(),
		FilterInsertions: grInsertions(),
		Sends:            grBusSends(),
		Receives:         grBusReceives(),
		Dependencies:     append([]string{configRootBGP}, grDependencies...),
		// Reverse dependency delivery puts GR's retention verdict before the
		// route server and the route reflector decide which source families
		// to withdraw on DOWN (rs and rr handleStateDown).
		OptionalDependencies: grOptionalDependencies,
		StartAfter:           grStartAfter,
		// A graceful-restart configuration this plugin REFUSES stops ze, and
		// an operator who mistyped an address family is told so instead of
		// getting a running router that silently carries no Graceful Restart.
		// Only a refusal does this: a failure to DELIVER the configuration
		// leaves ze running (configRefusalIsFatal,
		// internal/component/plugin/server/startup.go).
		FatalOnConfigError:      true,
		InProcessConfigVerifier: refuseUncarriedGRSections,
		DoctorChecks: []registry.DoctorCheckDef{{
			Name:         "bgp-gr-capability",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        2135,
			Dependencies: []string{"config-tree"},
			Platforms:    []string{"any"},
			Codes:        []string{codeDoctorBGPGRCapability},
			Check:        checkGRCapabilityConfig,
		}, {
			Name:         "bgp-gr-forwarding-state-always",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        2136,
			Dependencies: []string{"config-tree"},
			Platforms:    []string{"any"},
			Codes:        []string{codeDoctorBGPGRForwardingAlways},
			Check:        checkForwardingAlways,
		}},
		RunEngine: runGRPlugin,
		InProcessDecoder: func(input, output *bytes.Buffer) int {
			return RunDecodeMode(input, output)
		},
		ConfigureEngineLogger: func(loggerName string) {
			SetLogger(slogutil.Logger(loggerName))
		},
		ConfigureMetrics: func(reg metrics.Registry) {
			SetMetricsRegistry(reg)
		},
	}
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.GetYANG = GetYANG
		cfg.ConfigLogger = func(level string) {
			SetLogger(slogutil.PluginLogger(reg.Name, level))
		}
		cfg.RunCLIDecode = RunCLIDecode
		cfg.RunDecode = RunDecodeMode
		cfg.RunEngine = runGRPlugin
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: gr: registration failed: " + err.Error())
	}
	if err := registry.AddConfigNeed(instancePlugin, registry.ConfigNeed{
		Path:      []string{ni.ConfigRoot, ni.InstanceListKey, registry.AnyEntry, configRootBGP},
		Value:     registry.AnyValue,
		Providers: []string{grPluginName},
	}); err != nil {
		panic("BUG: gr: config need of the network instances: " + err.Error())
	}
}
