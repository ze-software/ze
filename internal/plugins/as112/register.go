// Design: docs/architecture/dns/as112.md -- as112 plugin registration, OnConfigure
// RFC: standards/rfc/short/rfc7534.md Section 2.3, standards/rfc/short/rfc7535.md Section 2 -- the four fixed anycast addresses

package as112

import (
	"log/slog"
	"net"
	"net/netip"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/dnsserver"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/slogutil"
	as112events "github.com/ze-software/ze/internal/plugins/as112/events"
	as112yang "github.com/ze-software/ze/internal/plugins/as112/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

// The four fixed AS112 anycast host addresses (RFC 7534 Section 2.3, RFC
// 7535 Section 2) -- Go constants, never operator-typed (spec Task section).
// Host prefix lengths (/32, /128), NOT the /24,/48 covering prefixes BGP
// announces (spec-as112-0 umbrella finding H3; spec-as112-3 owns those).
const (
	anycastV4DirectDelegationAddr = "192.175.48.1"
	anycastV4DNAMERedirectionAddr = "192.31.196.1"
	anycastV6DirectDelegationAddr = "2620:4f:8000::1"
	anycastV6DNAMERedirectionAddr = "2001:4:112::1"

	anycastV4DirectDelegationHost = "192.175.48.1/32"
	anycastV4DNAMERedirectionHost = "192.31.196.1/32"
	anycastV6DirectDelegationHost = "2620:4f:8000::1/128"
	anycastV6DNAMERedirectionHost = "2001:4:112::1/128"

	as112Port = 53

	// as112Owner is the registry owner name spec-as112-1's API keys
	// registrations by.
	as112Owner = "as112"

	// pluginName is the plugin registry name, which the doctor checks below
	// also name as the dependency they read.
	pluginName = "as112"

	cmdShowAS112 = "show as112"
)

// hostAddresses returns the /32,/128 CIDR strings to register with
// spec-as112-1's iface registry, filtered by address-family (AC-10).
func hostAddresses(family string) []string {
	var addrs []string
	if family != addressFamilyIPv6Only {
		addrs = append(addrs, anycastV4DirectDelegationHost, anycastV4DNAMERedirectionHost)
	}
	if family != addressFamilyIPv4Only {
		addrs = append(addrs, anycastV6DirectDelegationHost, anycastV6DNAMERedirectionHost)
	}
	return addrs
}

// serverEndpoints returns the UDP+TCP bind targets: the fixed anycast
// addresses filtered by family, plus loopback for local diagnostics (spec
// Data Flow step 3), all on port 53.
func serverEndpoints(family string) []dnsserver.Endpoint {
	var addrs []string
	if family != addressFamilyIPv6Only {
		addrs = append(addrs, anycastV4DirectDelegationAddr, anycastV4DNAMERedirectionAddr, "127.0.0.1")
	}
	if family != addressFamilyIPv4Only {
		addrs = append(addrs, anycastV6DirectDelegationAddr, anycastV6DNAMERedirectionAddr, "::1")
	}
	endpoints := make([]dnsserver.Endpoint, 0, len(addrs))
	for _, a := range addrs {
		endpoints = append(endpoints, dnsserver.Endpoint{IP: netip.MustParseAddr(a), Port: as112Port})
	}
	return endpoints
}

// applyAddressRegistration registers or unregisters as112's fixed host
// addresses against spec-as112-1's iface registry based on cfg.Enabled.
// registerFn/unregisterFn are injected (production: iface.RegisterOwnedAddresses/
// iface.UnregisterOwnedAddresses) so this logic is testable without the real
// iface package's global state.
func applyAddressRegistration(cfg as112Config, registerFn func(ifaceName, owner string, addrs []string) error, unregisterFn func(owner string)) error {
	if !cfg.Enabled {
		unregisterFn(as112Owner)
		return nil
	}
	return registerFn("lo", as112Owner, hostAddresses(cfg.AddressFamily))
}

// computeSerial produces the 32-bit SOA serial for a config generation.
// as112 has no operator-configurable serial-mode (unlike geodns): every
// generation uses auto-epoch semantics (R-2: "reuse geodns's already-solved
// serial-mode design", the auto-epoch case specifically, since as112 never
// exposes the other two modes as config).
func computeSerial(prevSerial uint32, now time.Time) uint32 {
	s := uint32(now.Unix())
	if s <= prevSerial {
		s = prevSerial + 1
	}
	return s
}

var loggerPtr atomic.Pointer[slog.Logger]

func as112Sends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: as112events.Namespace + ":" + redistevents.EventType},
	}
}

func init() {
	loggerPtr.Store(slogutil.DiscardLogger())
	// Register the redistribute source at init so `import as112` resolves during
	// `ze config validate`, which imports plugins but does not start engines.
	registerAS112Sources()

	reg := registry.Registration{
		Name:        pluginName,
		Description: "AS112 anycast DNS node: authoritative sink for misdirected RFC 1918 / link-local reverse-DNS queries (RFC 7534, RFC 7535)",
		Features:    "yang",
		YANG:        as112yang.ZeAs112Conf,
		ConfigRoots: []string{configRootService},
		ConfigReads: []string{policy.RootName},
		// StartAfter, never a load: as112 answers the BGP redistribute
		// orchestrator's late-join replay request, and a build or config without
		// BGP simply never asks (./le plugin coupling check).
		StartAfter:              []string{"redistribute-orchestrator"},
		InProcessConfigVerifier: verifyAS112Config,
		Sends:                   as112Sends(),
		RunEngine:               runAS112Plugin,
		// runAS112Plugin owns the anycast addresses through
		// iface.RegisterOwnedAddresses, a registry the daemon holds.
		RunsInProcessOnly: true,
	}
	reg.ConfigureEngineLogger = func(loggerName string) {
		if l := slogutil.Logger(loggerName); l != nil {
			loggerPtr.Store(l)
		}
	}
	reg.ConfigureMetrics = func(r metrics.Registry) {
		setMetricsRegistry(r)
		// The reply write happens inside the shared harness, which owns its own
		// write-failure counter; without this the harness counts against a no-op
		// registry and the failure never reaches the host's metrics endpoint.
		dnsserver.SetMetricsRegistry(r)
	}
	// The redistribute producer emits covering-prefix route-change batches on the
	// in-process EventBus; the hub injects the bus here before RunEngine.
	reg.ConfigureEventBus = func(eb ze.EventBus) {
		setEventBus(eb)
	}
	reg.DoctorChecks = []registry.DoctorCheckDef{
		{
			Name:         "as112-listen-capability",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        723,
			Dependencies: []string{pluginName},
			Platforms:    []string{"any"},
			Codes:        []string{codeDoctorAS112PortUnavailable},
			Check:        checkAS112ListenCapability,
		},
		{
			Name:         "as112-tls-cert",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        724,
			Dependencies: []string{pluginName},
			Platforms:    []string{"any"},
			Codes: []string{
				diagnostic.CodeDoctorTLSMissing, diagnostic.CodeDoctorTLSExpired,
				diagnostic.CodeDoctorTLSInvalid, diagnostic.CodeDoctorTLSReference,
			},
			Check: checkAS112TLSCert,
		},
	}

	// Finding L3: as112's ipv4-anycast/ipv6-anycast schema anchors
	// (yang/ze-as112-conf.yang) are `config false` lists a real operator
	// config commit never populates, so config.CollectListeners alone would
	// never contribute an endpoint for them. Each list refines its ip and port
	// to one representative address of the family. Registering here (own
	// package, not the shared listener_defaults.go, per
	// plugin-self-containment) that the service listens although the list is
	// empty makes config.CollectListenersWithDefaults answer that endpoint,
	// so ze doctor probes it. Names are schema-path-derived by
	// config.DiscoverListenerServices, not chosen freely -- verified
	// empirically against the built schema, not hand-traced (see spec
	// Mistake Log).
	config.RegisterListenerWhenListEmpty("service-as112-ipv4-anycast-listener")
	config.RegisterListenerWhenListEmpty("service-as112-ipv6-anycast-listener")

	// as112 serves DNS through dnsserver.Manager, whose bind
	// (internal/core/dnsserver/manager.go) takes BOTH a udp PacketConn and a tcp
	// Listener for every endpoint. The zt:listener shape says TCP alone, so
	// without this ze doctor probed TCP/53 and passed while UDP/53 -- the
	// transport nearly every resolver uses -- was held by something else.
	config.RegisterListenerProtocols("service-as112-ipv4-anycast-listener", config.ProtocolUDP, config.ProtocolTCP)
	config.RegisterListenerProtocols("service-as112-ipv6-anycast-listener", config.ProtocolUDP, config.ProtocolTCP)
	// The listeners bind with IP_FREEBIND (newServerManager, server.go), so an
	// anycast address the host does not hold yet still binds, and ze doctor
	// must not report it as unavailable.
	config.RegisterListenerFreebind("service-as112-ipv4-anycast-listener")
	config.RegisterListenerFreebind("service-as112-ipv6-anycast-listener")

	if err := config.RegisterServiceBlock("service/as112", "AS112 DNS service"); err != nil {
		panic("BUG: as112: service block registration: " + err.Error())
	}
	for _, family := range []string{"ipv4-anycast", "ipv6-anycast"} {
		if err := config.RegisterServiceBlock("service/as112/"+family+"-listener[*]", "AS112 "+family+" listener"); err != nil {
			panic("BUG: as112: listener block registration: " + err.Error())
		}
		config.RegisterListenerDefaultInstanceOnly("service-as112-"+family+"-listener",
			"it answers on UDP, and Ze opens its UDP listeners in the main router only")
	}

	command.RegisterShape([]string{cmdShowAS112}, command.ShapeDoc)
	command.RegisterAddressFields([]string{cmdShowAS112})
	plugindispatch.RegisterRPCs(plugindispatch.RPCRegistration{
		WireMethod: "ze-as112:show-as112",
		Handler:    handleShowAS112,
	})
	plugindispatch.RegisterRPCs(plugindispatch.RPCRegistration{
		WireMethod: "ze-as112:health",
		Handler:    handleAS112Health,
	})

	if err := registry.Register(reg); err != nil {
		panic("BUG: as112: registration failed: " + err.Error())
	}
}

// verifyAS112Config is the offline verifier: it parses and validates the
// committed config without binding or applying anything. It is the parse the
// reload's config verify runs (parseAS112Sections, through sdk.ConfigTx), so
// the static check and the reload cannot disagree.
func verifyAS112Config(sections []sdk.ConfigSection) error {
	_, _, err := parseAS112Sections(sections)
	return err
}

// runAS112Plugin is the engine entry point. On each committed config it
// parses and validates, registers/unregisters the fixed anycast addresses
// against spec-as112-1's iface registry, computes the SOA serial for the
// generation, publishes the resolver snapshot, and reconciles the UDP+TCP
// listeners.
func runAS112Plugin(conn net.Conn) int {
	log := loggerPtr.Load()
	log.Debug("as112 plugin starting")

	p := sdk.NewWithConn("as112", conn)
	defer func() { _ = p.Close() }()

	// applyAddressRegistration below calls iface.RegisterOwnedAddresses as a
	// plain Go function, not through DirectBridge/DispatchCommand -- that
	// only reaches the engine's real iface.addressOwners registry when this
	// plugin shares process memory with it. An external as112 (operator
	// explicitly writes bus { endpoint as112 { external { ... } } }; nothing in config
	// validation forbids it) would otherwise "succeed" at every config
	// commit while silently never landing its anycast addresses on any real
	// kernel interface. Refuse to start rather than degrade silently.
	if !p.IsInternal() {
		log.Error("as112: refusing to start as an external plugin process -- the address-ownership registry (iface.RegisterOwnedAddresses) is a same-process call and would silently no-op across a process boundary; configure as112 to run internal")
		return 1
	}

	// Redistribute producer: originate the AS112 covering prefixes into BGP while
	// serving (subject to `import as112`). The DNS server's anycast listener
	// transitions notify prod.onServingChanged (runtime serving-state gate, RFC
	// 7534 Section 3.3, including a listener crash); the producer reads the live
	// PER-FAMILY serving state via mgr.servingFor. Replay subscription and
	// teardown stay behind Stage 1 completion so a Stage 1 abort performs zero
	// EventBus mutations or withdrawals.
	prod := newAS112Producer()
	mgr := newServerManager(log, prod.onServingChanged)
	prod.setServingFn(mgr.servingFor)

	var (
		initialized bool
		unsubReplay func()
	)
	defer func() {
		if !initialized {
			return
		}
		mgr.stopAll()
		if unsubReplay != nil {
			unsubReplay()
		}
		prod.withdraw()
	}()

	inst := newAS112Installer(prod, mgr, log)
	tx := sdk.NewConfigTx(defaultConfig(), parseAS112Sections, inst.install)
	registerAS112ConfigTx(p, tx, inst)
	p.OnConfigure(countAS112Error(func(sections []sdk.ConfigSection) error {
		if !initialized {
			initialized = true
			unsubReplay = prod.subscribeReplay()
		}
		return inst.configureAtBoot(tx, sections)
	}))

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{configRootService},
		Sends:        as112Sends(),
		VerifyBudget: 2,
		ApplyBudget:  5,
	}); err != nil {
		log.Error("as112 plugin failed", "error", err)
		return 1
	}

	log.Info("as112 plugin stopped")
	return 0
}
