// RFC: standards/rfc/short/rfc9568.md -- VRRPv3 (RFCs field, default version)
// RFC: standards/rfc/short/rfc3768.md -- VRRPv2 (RFCs field, opt-in version)
//
// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- plugin registration and engine entry point
//
// Registration is the plugin's whole coupling to ze: an init() that hands the
// registry a Registration, plus generated blank imports. Delete this directory,
// run `make generate`, and every vrrp surface (config schema, commands, doctor
// codes, metrics, events) disappears with it (ai/rules/plugins.md).
package vrrp

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/slogutil"
	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/vrrp/fsm"
	"github.com/ze-software/ze/internal/plugins/vrrp/transport"
	vrrpyang "github.com/ze-software/ze/internal/plugins/vrrp/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

// pluginName is the registered plugin name. The log subsystem uses the dotted
// form ("vrrp" has no sub-part, so the two coincide here).
const pluginName = "vrrp"

// trackInterfaceValidator is the ze:validate name the `track interface name`
// leaf carries in ze-vrrp-conf.yang. It names a COMPLETION, not a rule.
const trackInterfaceValidator = "vrrp-track-interface"

func init() {
	// The proxy ARP refusal matches a sysctl key written against the kernel
	// device name as well as the logical one (validateNoProxyARP, proxyarp.go).
	kernelDeviceOf = iface.ResolveDevice
	registerVRRP()
}

func vrrpSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: Namespace + ":" + EventStateChange},
	}
}

func registerVRRP() {
	_ = events.RegisterNamespace(Namespace, EventStateChange)
	registerVRRPDiagnosticCodes()
	registerVRRPDoctor()
	// A SUGGESTION, so it refuses nothing: RegisterSuggestion declares a
	// validator with a nil ValidateFn (ai/patterns/config-option.md step 5b),
	// and every name zt:node-name admits stays valid. That is the point. A
	// tracked interface need not appear anywhere in the interface tree, because
	// the resolver falls back to the kernel device of that name (osDeviceFor,
	// internal/component/iface/resolve.go), and a device that has not
	// enumerated yet must still be configurable.
	configyang.RegisterSuggestion(trackInterfaceValidator, trackableDevices, nil)
	// A runtime `set sysctl` never passes config verify, so the proxy ARP
	// refusal (validateNoProxyARP) is repeated there against the running
	// groups (refuseLiveProxyARP, proxyarp.go).
	if _, err := sysctlreg.RegisterWriteGuard(pluginName, refuseLiveProxyARP); err != nil {
		panic("BUG: vrrp: sysctl write guard registration failed: " + err.Error())
	}

	command.RegisterChildBoundary(cmdShowVRRP)

	reg := registry.Registration{
		Name:        pluginName,
		Description: "Virtual Router Redundancy Protocol (RFC 9568 / RFC 3768): first-hop gateway redundancy",
		Features:    "yang",
		YANG:        vrrpyang.ZeVrrpConf,
		// The vrrp config lives under interface units, so this plugin consumes
		// the iface component's root and walks only the vrrp-bearing path of it
		// (umbrella A-2). Auto-loading with `interface` means the plugin loads
		// on any interface config; with no groups the engine stays idle (AC-6).
		// sysctl is READ, never owned, only to refuse proxy ARP on a VRRP
		// interface (validateNoProxyARP, proxyarp.go). As a read root it reaches
		// `ze config validate`, the daemon's commit and SIGHUP reload alike
		// (joinConfigReads, plugin/server/startup.go), and a config that holds
		// only sysctl does not load this plugin.
		ConfigRoots:  []string{configRoot},
		ConfigReads:  []string{sysctlRoot},
		Dependencies: []string{"interface"},
		// StartAfter, never a load: vrrp registers its filter tables with the
		// firewall component (which loads the OS default backend on demand), and
		// vrrp/vpp registers vppcomp.RegisterStartupFeature("vrrp", ...) when VPP
		// runs; both start before vrrp without loading it (./le plugin coupling check).
		StartAfter: []string{"firewall", "vpp"},
		// The macvlan devices and the virtual addresses go through the daemon's
		// interface registries (livePlatform, liveDeps), and the accept, backup
		// and owner filters through its firewall registry. A process of its own
		// fills copies of them that the daemon never reads.
		RunsInProcessOnly:       true,
		RFCs:                    []string{"9568", "3768"},
		Sends:                   vrrpSends(),
		RunEngine:               runVRRPEngine,
		Commands:                commandDecls(),
		Pipes:                   pipeDecls(),
		InProcessConfigVerifier: verifyVRRPConfigSections,
		// One slogutil.Logger call shared by the plugin and its transport, not
		// one per package: each call registers a new level for the subsystem,
		// and `request log level vrrp` would then reach only the logger made
		// last.
		ConfigureEngineLogger: func(loggerName string) {
			l := slogutil.Logger(loggerName)
			setLogger(l)
			transport.SetLogger(l)
		},
		ConfigureMetrics: func(reg metrics.Registry) {
			setMetricsRegistry(reg)
			// The transport owns its own metric series (adverts, packet errors,
			// sockets); wire the same registry into it, mirroring the SetLogger
			// pair above. Without this the ze_vrrp_* transport series stay on the
			// no-op registry and never reach Prometheus (spec-vrrp-4 AC-12).
			sharedTransport.SetMetrics(reg)
			// ze_task_panics_total{component="vrrp"}: the receive and
			// advertisement tasks' panic boundaries.
			transport.SetPanicMetrics(reg)
			advertPanics().guard.SetMetricsRegistry(reg)
		},
		ConfigureEventBus: func(eb ze.EventBus) {
			setEventBus(eb)
		},
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: vrrp: registration failed: " + err.Error())
	}
}

// verifyVRRPConfigSections is the side-effect-free verifier the engine calls at
// `ze config validate` and commit time.
func verifyVRRPConfigSections(sections []rpc.ConfigSection) error {
	_, _, err := parseAndVerify(rpcConfigSections(sections))
	return err
}

func rpcConfigSections(sections []rpc.ConfigSection) []configSection {
	out := make([]configSection, len(sections))
	for i, s := range sections {
		out[i] = configSection{Root: s.Root, Data: s.Data}
	}
	return out
}

func sdkConfigSections(sections []sdk.ConfigSection) []configSection {
	out := make([]configSection, len(sections))
	for i, s := range sections {
		out[i] = configSection{Root: s.Root, Data: s.Data}
	}
	return out
}

// runVRRPEngine is the in-process entry point.
//
// The plugin MUST run in the daemon, for the reason the registration gives.
// Config validation, the process start and `ze plugin vrrp` all refuse a
// separate process from RunsInProcessOnly, so this guard answers only a caller
// that runs the engine over a plain connection itself.
func runVRRPEngine(conn net.Conn) int {
	log := logger()
	p := sdk.NewWithConn(pluginName, conn)
	defer func() { _ = p.Close() }()

	if !p.IsInternal() {
		log.Error("vrrp: this plugin must run in-process; configure it as `internal vrrp`",
			"reason", "it drives the interface component's macvlan and address-owner registries, which are same-process state")
		return 1
	}

	// The wait for a device ends when Ze stops or opens a commit, and the keeper knows
	// both. The engine makes no device before the keeper exists.
	var groups *groupKeeper
	interrupted := func() error { return groups.interrupted() }
	platform := livePlatform()
	platform.createMacvlan = liveMacvlans(interrupted).create
	eng := newEngine(clock.RealClock{}, platform, liveDeps())
	eng.interrupted = interrupted
	host := newBackendHost(eng, BackendDeps{
		Logger:             logger,
		RecordTransition:   recordTransition,
		ClearMetrics:       clearMetrics,
		PublishStateChange: publishStateChange,
		RetryGroups:        func() { groups.retry() },
	}, true)
	groups = newGroupKeeper(host, eng.clk)

	// Report-bus queue and liveEngine publication stay behind Stage 1
	// completion so a Stage 1 abort launches no goroutine and never clobbers a
	// live instance. On shutdown after initialization, stop the active backend
	// (clearing liveEngine), CAS-clear the queue pointer, drain issues.Stop(),
	// then close p.
	var (
		initialized bool
		issues      *issuequeue.Queue
		rxStop      chan struct{}
		// The advertisement dispatcher, the filter retry worker and the group worker.
		rxWg sync.WaitGroup
	)
	defer func() {
		groups.halt()
		if rxStop != nil {
			close(rxStop)
			rxWg.Wait()
		}
		if !initialized {
			return
		}
		host.stop()
		if issues != nil {
			issueQueuePtr.CompareAndSwap(issues, nil)
			issues.Stop()
		}
	}()

	registerGroupHandlers(p, groups, func() {
		if !initialized {
			initialized = true
			issues = issuequeue.Start(p)
			setIssueQueue(issues)
		}
	})

	p.OnStarted(func(context.Context) error {
		if rxStop == nil {
			rxStop = make(chan struct{})
			stop := rxStop
			rxWg.Go(func() {
				rxLoopUntil(stop, eng, sharedTransport.Receive())
			})
			rxWg.Go(func() { filterRetryLoop(stop, eng.clk) })
			rxWg.Go(groups.run)
		}
		return nil
	})

	p.OnExecuteCommand(func(_ string, command string, _ []string, _ string, pipe []sdk.PipeOperation) (string, any, error) {
		return handleCommand(host, command, pipe)
	})

	p.OnDoctorCheck(func(name string) ([]rpc.DoctorCheckDiagnostic, error) {
		if name == groupWaitingCheckName {
			return groupWaitingFindings(groups.status()), nil
		}
		return eng.answerDoctorCheck(name)
	})

	ctx, cancel := sdk.SignalContext()
	defer cancel()

	if err := p.Run(ctx, sdkRegistration()); err != nil {
		log.Error("vrrp: plugin failed", "error", err)
		return 1
	}
	return 0
}

func sdkRegistration() *sdk.Registration {
	return &sdk.Registration{
		WantsConfig:  []string{configRoot},
		VerifyBudget: 1,
		ApplyBudget:  1,
		Commands:     commandDecls(),
		Pipes:        pipeDecls(),
		Sends:        vrrpSends(),
		DoctorChecks: []rpc.DoctorCheckDecl{checksumMismatchCheckDecl(), filterWaitingCheckDecl(), groupWaitingCheckDecl()},
	}
}

// registerVRRPDiagnosticCodes publishes this plugin's doctor codes so
// `ze show diagnostic <code>` resolves them.
func registerVRRPDiagnosticCodes() {
	for _, m := range vrrpDiagnosticCodes {
		_ = diagnostic.Register(m)
	}
}

// registerVRRPDoctor registers the config-sanity check (checkVRRPConfigSanity in
// doctor.go). Registration is confined to this registration file
// (ai/patterns/registration.md).
func registerVRRPDoctor() {
	check := diagnostic.DoctorCheck{
		Name:         "vrrp-config-sanity",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        741, // after the transport's vrrp raw-socket check
		Component:    pluginName,
		Dependencies: []string{"config-tree"},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeVRRPConfigInvalid},
		Check:        checkVRRPConfigSanity,
	}
	if err := diagnostic.RegisterDoctorCheck(check); err != nil {
		panic("BUG: vrrp: doctor config-sanity registration: " + err.Error())
	}
}

// macString renders a virtual MAC for the iface macvlan spec.
func macString(mac [6]byte) string {
	return textbuf.StringMAC(mac[:])
}

// vipCIDRs renders the virtual addresses for the address-owner registry, each
// masked to the parent subnet that contains it. A non-owner VIP MUST carry the
// subnet's connected route, not a host route: the kernel only answers ARP/ND for
// it from the virtual-MAC device when that device owns the subnet route (proven
// in docs/architecture/vrrp/vrrp-macvlan-vmac-dataplane.md -- a /32 leaves the
// parent as the sole subnet device and it answers with its real MAC).
func (s GroupSpec) vipCIDRs(vips []netip.Addr) []string {
	out := make([]string, 0, len(vips))
	for _, v := range vips {
		out = append(out, netip.PrefixFrom(v, s.vipMaskBits(v)).String())
	}
	return out
}

// vipMaskBits picks the prefix length to install a VIP with. The rule is subnet
// prefix for a normal VIP, host route otherwise:
//
//   - A VIP equal to one of the unit's real addresses is the RFC address owner's
//     address: it already lives on the PARENT with the parent's subnet prefix, so
//     installing it on the macvlan with the subnet prefix too would add a second,
//     competing connected route for the subnet. Install it as a host route. The
//     macvlan then answers ARP and Neighbor Solicitations for it with the virtual
//     MAC. The parent answers too, because the address is local to it whatever
//     arp_ignore says, and the owner filter (ownerfilter.go) drops the parent's
//     physical-MAC answers on their way out.
//   - Otherwise use the LONGEST parent subnet that contains the VIP, so the
//     macvlan owns that subnet's connected route.
//   - A VIP contained by no parent subnet (a misconfiguration -- a VRRP VIP
//     should sit in the parent's subnet) gets a host route, NEVER a non-containing
//     parent prefix's length, which would install a bogus connected route for a
//     subnet the VIP is not in.
func (s GroupSpec) vipMaskBits(v netip.Addr) int {
	if slices.Contains(s.realAddresses, v) {
		return v.BitLen()
	}
	best := -1
	for _, p := range s.realPrefixes {
		if p.Addr().Is4() != v.Is4() {
			continue
		}
		if p.Contains(v) && p.Bits() > best {
			best = p.Bits()
		}
	}
	if best < 0 {
		return v.BitLen()
	}
	return best
}

// parseAndVerify extracts the selected backend and group specs from a config
// delivery and applies every cross-leaf and backend-specific rule. Pure: safe
// to call at verify time.
func parseAndVerify(sections []configSection) (string, []GroupSpec, error) {
	backend := extractBackend(sections)
	specs, err := extractGroupSpecs(sections)
	if err != nil {
		return "", nil, err
	}
	if backend == BackendKernel {
		if err := validateNoProxyARP(sections); err != nil {
			return "", nil, err
		}
	}
	if err := validateGroups(specs); err != nil {
		return "", nil, err
	}
	if err := validateForBackend(backend, specs); err != nil {
		return "", nil, err
	}
	return backend, specs, nil
}

// sharedTransport is the process-wide transport. One per plugin: it owns the
// per-instance sockets and the single delivery channel the rx loop drains.
var sharedTransport = transport.New(transport.NewBackend())

// livePlatform wires the engine to the real transport and iface component.
func livePlatform() enginePlatform {
	return enginePlatform{
		openInstance:  sharedTransport.OpenInstance,
		closeInstance: sharedTransport.CloseInstance,
		createMacvlan: liveMacvlans(nil).create,
		deleteMacvlan: func(owner, dev string) {
			iface.UnregisterOwnedMacvlan(owner, dev)
		},
		applyDataplane:    applyDataplaneSysctls,
		reassertDataplane: reassertDataplaneSysctls,
		revertDataplane:   revertDataplaneSysctls,
		parentIfindex:     kernelIndex,
		deviceIndex:       kernelIndex,
		// The one answer to a hardware selector (iface/dispatch.go). Every
		// by-name dispatch op takes it too, so VRRP's macvlan parent and its
		// per-device sysctls land on the device the operator selected rather
		// than on whatever wears the logical name.
		resolveDevice:   iface.ResolveDevice,
		counterSnapshot: sharedTransport.CounterSnapshot,
		resetCounters:   sharedTransport.ResetCounters,
	}
}

// kernelIndex reads the index of a device from the kernel, and no cache answers for it. A
// device that is not there gives an error that wraps iface.ErrInterfaceNotFound.
func kernelIndex(device string) (int, error) {
	b, err := iface.ResolveForBackend("kernel", device)
	if err != nil {
		return 0, err
	}
	return b.KernelIndex()
}

// liveMacvlans creates devices through the interface component and the kernel.
// interrupted ends a wait early, and nil never does.
func liveMacvlans(interrupted func() error) macvlanCreator {
	return macvlanCreator{
		register:    iface.RegisterOwnedMacvlan,
		unregister:  iface.UnregisterOwnedMacvlan,
		present:     kernelDevicePresent,
		interrupted: interrupted,
		timeout:     macvlanCreateTimeout,
	}
}

// macvlanCreator creates a virtual-MAC macvlan through iface's owned-device
// registry and returns only once the kernel holds the device. Its functions are
// fields so a test can model a registry that creates the device late.
type macvlanCreator struct {
	register func(owner string, spec iface.MacvlanSpec) error
	// unregister takes the registration back when the device did not come. Without
	// it the interface component makes a device later that no group uses. nil leaves
	// the registration in place.
	unregister func(owner, dev string)
	present    func(dev string) bool
	// interrupted answers why the wait has to end early. nil never ends it.
	interrupted func() error
	timeout     time.Duration
}

// create registers the device and waits for it. The engine opens a transport
// that resolves the device BY NAME right after this returns.
func (c macvlanCreator) create(dev, parent, owner string, mac [6]byte) error {
	if err := c.register(owner, iface.MacvlanSpec{
		Name:   dev,
		Parent: parent,
		MAC:    macString(mac),
		// Private, not bridge: in bridge mode the parent wins the ARP-flux
		// race for the VIP and answers with its real MAC, so hosts never
		// learn the virtual MAC (proven in docs/architecture/vrrp/vrrp-macvlan-vmac-dataplane.md QEMU probes).
		// Private isolation, together with the dataplane sysctls applied
		// after this, makes the virtual-MAC device the sole ARP/ND responder.
		Mode: iface.MacvlanModePrivate,
	}); err != nil {
		return err
	}
	// RegisterOwnedMacvlan only records DESIRED state and pokes a
	// coalescing channel (iface/device_owner.go:59-89 ->
	// registryReconcileCh, iface/register.go:353); the device is created
	// later by reconcileOwnedDevices (iface/config_apply.go:1006). The
	// caller opens a transport that resolves this device BY NAME next, so
	// returning at registration time hands it a name the kernel does not
	// have yet and every instance dies with "resolve macvlan <dev>: no such
	// network interface". The instance, and so every gratuitous ARP or
	// Neighbor Advertisement it sends, exists only after this wait.
	// RFC 9568 Section 8.1.2: "At system boot, when initializing interfaces for VRRP operation, gratuitous ARP messages MUST be delayed until both the IPv4 address and the Virtual Router MAC address are configured."
	// RFC 9568 Section 8.2.2: "At system boot, when initializing interfaces for VRRP operation, all ND Router Advertisements, ND Neighbor Advertisements, and ND Neighbor Solicitation messages MUST be delayed until both the IPv6 address and the Virtual Router MAC address are configured."
	var ended error
	err := waitDevicePresent(func(dev string) bool {
		// The device comes first: a group that takes over a device that is there waits
		// for nothing, and the group before it has already left.
		if c.present(dev) {
			return true
		}
		if c.interrupted != nil {
			ended = c.interrupted()
		}
		return ended != nil
	}, dev, c.timeout)
	if err == nil {
		err = ended
	}
	if err != nil {
		if c.unregister != nil {
			c.unregister(owner, dev)
		}
	}
	return err
}

// kernelDevicePresent reports whether the kernel holds a device named dev.
//
// It probes with net.InterfaceByName deliberately: that is the exact call the
// transport's resolve makes (its failure surfaced as "route ip+net: no such
// network interface"), so a success here guarantees the caller's resolve sees
// the device too. iface.Resolve would be the wrong probe -- it caches by
// logical name (iface/resolve.go:84-97), and a hit there says nothing about
// whether this kernel device is present.
func kernelDevicePresent(dev string) bool {
	_, err := net.InterfaceByName(dev)
	return err == nil
}

// macvlanCreateTimeout bounds the wait for iface's reconcile pass to create a
// registered macvlan. The pass is a channel wakeup plus a netlink round trip,
// so it lands in milliseconds; this ceiling exists only so a reconcile that
// never runs (a wedged worker, a backend that rejects the device) surfaces as a
// named error, and the other groups get their turn.
const macvlanCreateTimeout = 10 * time.Second

// macvlanPollInterval paces waitDevicePresent. There is no completion signal to
// subscribe to: the owned-device registry is desired-state and its reconcile
// pass reports to nobody (iface/device_owner.go:33-37 holds a bare trigger
// func), so a bounded poll is the honest way to observe the outcome. 20ms keeps
// the common case (device already there on the first or second probe) cheap; it
// costs nothing after create returns.
const macvlanPollInterval = 20 * time.Millisecond

// waitDevicePresent blocks until present reports dev, or timeout elapses.
// Production passes kernelDevicePresent.
func waitDevicePresent(present func(dev string) bool, dev string, timeout time.Duration) error {
	return waitDevicePresentEvery(present, dev, timeout, macvlanPollInterval)
}

// waitDevicePresentEvery is waitDevicePresent with an explicit poll interval. It
// probes FIRST (before any sleep), so an already-present device returns on the
// first InterfaceByName without waiting a poll cycle. The interval is a
// parameter only so a test can prove the first-probe property deterministically:
// with a huge interval a first-probe hit still returns at once, while a
// sleep-before-probe regression would block for the whole interval. Production
// always passes macvlanPollInterval.
func waitDevicePresentEvery(present func(dev string) bool, dev string, timeout, interval time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		if present(dev) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("macvlan %s did not appear within %s: iface reconcile did not create it", dev, timeout)
		}
		time.Sleep(interval)
	}
}

// liveDeps wires the instance workers to the real transport and registries.
func liveDeps() engineDeps {
	return engineDeps{
		sendAdvert: func(key transport.InstanceKey, _ uint8, _ int) error {
			return sharedTransport.SendAdvert(key)
		},
		updateAdvert:   sharedTransport.UpdateAdvert,
		announceMaster: sharedTransport.AnnounceMaster,
		installVIPs:    iface.RegisterOwnedAddresses,
		removeVIPs: func(owner string) {
			iface.UnregisterOwnedAddresses(owner)
		},
		setAcceptFilter:    setAcceptFilter,
		clearAcceptFilter:  clearAcceptFilter,
		setOwnerFilter:     setOwnerFilter,
		clearOwnerFilter:   clearOwnerFilter,
		setBackupFilter:    setBackupFilter,
		clearBackupFilter:  clearBackupFilter,
		joinSolicitedNode:  joinSolicitedNode,
		leaveSolicitedNode: leaveSolicitedNode,
		recordRxError:      sharedTransport.RecordRxError,
		emitState:          emitStateChange,
		parentReady:        parentReady,
		linkUp:             linkUp,
		watchLinks:         watchLinks,
		refreshAddresses:   sharedTransport.RefreshParentAddresses,
		advertSource:       sharedTransport.AdvertSource,
	}
}

// parentReady reports whether a unit's device can host a virtual router.
//
// Two conditions, both from the iface component's view of the kernel: the device
// is operationally up, and it holds an address of the group's family to source
// advertisements from (RFC 9568 Section 7.2 for IPv4; Section 5.1.2 requires the
// IPv6 source to be a link-local). The macvlan is deliberately NOT consulted:
// the kernel leaves its oper-state UP even when the parent dies, so it carries
// no liveness information (spec-vrrp-3 A-4, measured broken).
func parentReady(device, family string) bool {
	b, err := iface.Resolve(device)
	if err != nil {
		return false
	}
	if !strings.EqualFold(b.State, ifaceStateUp) {
		return false
	}
	addrs, err := iface.Addresses(device)
	if err != nil {
		return false
	}
	for _, a := range addrs {
		// Parse rather than trust AddrInfo.Family: the resolver's own
		// classifier only fills LinkLocal (resolve.go:228-240) and leaves
		// Family to whichever backend produced the list, so parsing keeps this
		// check independent of a convention we do not own.
		ip, perr := netip.ParseAddr(a.Address)
		if perr != nil {
			continue
		}
		if family == familyIPv4 && ip.Is4() {
			return true
		}
		// Any IPv6 address makes the parent v6-capable; the advertisement
		// source is the macvlan's link-local, which the transport resolves at
		// send time (RFC 9568 Section 5.1.2).
		if family == familyIPv6 && ip.Is6() {
			return true
		}
	}
	return false
}

// trackableDevices offers the kernel devices present on this host for the
// `track interface` name.
//
// The kernel is the right source rather than the interface tree: linkUp
// resolves a tracked name against the kernel in the end (osDeviceFor,
// internal/component/iface/resolve.go), so these are the names that will
// answer. It is a suggestion and refuses nothing, so a device that has not
// enumerated yet is missing from the dropdown and still valid to type.
//
// An enumeration failure offers nothing rather than guessing: an empty
// completion list is a dropdown with no entries, which is what the operator
// should see when Ze cannot read the kernel's device table.
func trackableDevices() []string {
	devices, err := net.Interfaces()
	if err != nil {
		logger().Warn("vrrp: cannot list the host's interfaces for track completion", "error", err)
		return nil
	}
	names := make([]string, 0, len(devices))
	for _, d := range devices {
		names = append(names, d.Name)
	}
	return names
}

// linkUp reports whether a tracked device is operationally up.
//
// It reads the resolver `show interface` reads, so a tracked name is whatever
// that resolver answers: a logical interface name when the interface tree
// carries one, and the kernel device name otherwise (osDeviceFor,
// internal/component/iface/resolve.go).
//
// The error is returned rather than folded into false. A device that is down
// and a name that answers no device are different facts, and the caller owes
// the operator the second one in the log (trackedDownLocked, instance.go).
func linkUp(device string) (bool, error) {
	b, err := iface.Resolve(device)
	if err != nil {
		return false, err
	}
	return strings.EqualFold(b.State, ifaceStateUp), nil
}

// watchLinks turns the iface resolver's link events for a SET of devices into
// the coarse "something changed" notifications the instance re-evaluates
// readiness and tracking on.
//
// One merged watch rather than one per device: the parent and the tracked
// interfaces are watched for the same reason, a tracked interface CAN be the
// parent, and the instance re-decides from current state on every wake-up. So
// its reader needs one select arm and cannot care which device moved.
//
// The channel is buffered and lossy on purpose: a coalesced burst of events
// reaches the same answer as replaying each one would.
//
// The caller MUST call the returned cancel when it stops reading, which is when
// its device set changes or its worker exits. Cancel stops every subscription
// and waits for the fan-in goroutines to exit, so none outlives the watch it
// belongs to (ai/rules/goroutine-lifecycle.md). The returned channel is
// deliberately NOT closed: a closed channel is permanently ready, so a reader
// still selecting on a superseded watch would spin on it.
func watchLinks(devices []string) (<-chan struct{}, func()) {
	out := make(chan struct{}, 1)
	done := make(chan struct{})
	cancels := make([]func(), 0, len(devices))
	var wg sync.WaitGroup

	for _, device := range devices {
		events, cancel := iface.Subscribe(device)
		cancels = append(cancels, cancel)
		wg.Add(1)
		go forwardLinkEvents(events, out, done, &wg)
	}

	return out, func() {
		close(done)
		for _, cancel := range cancels {
			cancel()
		}
		wg.Wait()
	}
}

// forwardLinkEvents is one watched device's fan-in: every link event on it
// becomes one pending wake-up on the shared channel. One goroutine per watched
// device for the lifetime of the watch, never one per event
// (ai/rules/goroutine-lifecycle.md). It returns when its subscription closes or
// when watchLinks' cancel closes done.
func forwardLinkEvents(events <-chan iface.LinkEvent, out chan<- struct{}, done <-chan struct{}, wg *sync.WaitGroup) {
	defer wg.Done()
	for {
		select {
		case _, ok := <-events:
			if !ok {
				return
			}
			select {
			case out <- struct{}{}:
			default: // a wake-up is already pending; one is enough
			}
		case <-done:
			return
		}
	}
}

const (
	ifaceStateUp   = "up"
	addrFamilyIPv4 = "ipv4"
	addrFamilyIPv6 = "ipv6"
)

// fsmStateNames keeps the fsm import used by emitStateChange's signature.
var _ = fsm.StateInitialize
