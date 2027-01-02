// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- IKE engine component registration
// Related: engine_end.go -- what the drain and the bye say about the end of the engine
// Related: cookie.go -- the COOKIE challenge that gates the half-open slot in tryResponderSAInit
// Related: notify_error.go -- the unprotected sender answering a datagram that matched no SA
package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/transport"
	"github.com/ze-software/ze/internal/component/ike/wire"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/ikeprobe"
	"github.com/ze-software/ze/internal/core/ipsecinventory"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

// ikeBackendLeafPath is the YANG path of this component's declared data-plane
// selector leaf. vppPlugin is the registration name of the VPP component
// (internal/component/vpp), and backendVPP is the backend leaf value selecting
// VPP IPsec (internal/component/ike/dataplane/register_vpp.go).
const (
	ikeBackendLeafPath = "/vpn/ipsec/backend"
	vppPlugin          = "vpp"
	backendVPP         = "vpp"
)

func ikeSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: Namespace + ":sa-up"},
		{Message: Namespace + ":sa-down"},
		{Message: Namespace + ":child-up"},
		{Message: Namespace + ":child-down"},
		{Message: Namespace + ":child-rekey"},
		{Message: ipsecName + ":" + redistevents.EventType},
	}
}

// peersWithoutLocalAddress counts the peers configured with local-address auto, so
// the engine has to take one from the configured `interface`. It bounds nothing: the
// population is the peer map, which the config parser already built. Held unstated peers
// are not counted because they are not started.
func peersWithoutLocalAddress(cfg *ipsec.IPsecConfig) int {
	count := 0
	for name := range cfg.Peers {
		if usesAutoLocal(cfg.Peers[name]) {
			count++
		}
	}
	return count
}

// peersNeedInterfaceAddress reports whether ANY peer depends on the configured interface
// for its local address. It is the condition that turns a failed interface read from a
// warning into a refusal: a configuration whose every peer carries its own local-address
// is unaffected by the interface, so refusing it would be refusing a working config.
func peersNeedInterfaceAddress(cfg *ipsec.IPsecConfig) bool {
	return peersWithoutLocalAddress(cfg) > 0
}

// applyPhase names which delivery is applying a configuration. The two differ in what a
// failure the start cannot fall back from does: a peer set the configured interface
// cannot bind, an operator SPD entry the dataplane refuses (installSPDPoliciesAtStart)
// and an SPD catch-all the dataplane refuses (assertUnmatched). A reload REFUSES each,
// so the transaction rolls back and the running tunnels are untouched. Startup applies
// the configuration anyway and says so, because there is no previous configuration to
// fall back to and no running tunnel to protect: refusing there would leave the box with
// no IPsec at all, and no transport, over an interface an operator can bring up after
// the daemon starts.
type applyPhase int

const (
	applyStartup applyPhase = iota
	applyReload
)

// unbindablePeers reports the configuration a reload MUST refuse: the interface some
// peers take their local address from supplied none, so those peers are unbindable. A nil
// return means the configuration can be applied.
//
// It is given the interface lookup's RESULT and does not perform its own. A second lookup
// can answer differently from the caller's, and the peers would then be applied with the
// empty LocalAddress this refusal exists to catch.
//
// A configuration whose every peer carries its own local-address is unaffected by the
// interface, so it draws nil: refusing it would refuse a config that works.
//
// ifErr separates the two failures. A lookup that never ran is reported as itself,
// because naming "no IPv4 address" there sends the operator to the interface
// configuration for a fault that is not in it.
func unbindablePeers(cfg *ipsec.IPsecConfig, ifErr error) error {
	if !peersNeedInterfaceAddress(cfg) {
		return nil
	}
	if ifErr != nil {
		return fmt.Errorf("ike config: cannot read addresses of interface %q (%w), and %d peer(s) use local-address auto",
			cfg.Interface, ifErr, peersWithoutLocalAddress(cfg))
	}
	return fmt.Errorf("ike config: interface %q has no IPv4 address, and %d peer(s) use local-address auto",
		cfg.Interface, peersWithoutLocalAddress(cfg))
}

// ikeConfigStaging carries a reload's configuration from the VERIFY phase that parsed it
// to the APPLY phase that commits it, and refuses an apply that has nothing staged.
//
// The plugin protocol splits a reload in two, and the apply request carries diff sections
// rather than the configuration, so an engine that does not stash what verify parsed has
// nothing to apply. `stage` and `commit` both run on the SDK's dispatch goroutine, which
// serves one callback at a time, so the field needs no lock.
//
// commit CONSUMES the staged value, which is what makes a second apply refuse rather than
// re-apply a configuration the coordinator already committed. A verify whose transaction
// is then abandoned leaves a value here, and the next verify overwrites it: verify always
// precedes the apply of its own transaction.
//
// apply MUST be non-nil. It is the engine's whole apply path, and a zero-valued staging
// would answer every reload with a nil-pointer panic rather than a refusal.
type ikeConfigStaging struct {
	pending     *ipsec.IPsecConfig
	previous    *ipsec.IPsecConfig
	current     *ipsec.IPsecConfig
	hasActive   bool
	appliedInTx bool
	apply       func(*ipsec.IPsecConfig) error
}

// recordApplied records the startup configuration installed by OnConfigure so a
// later reload rollback restores it rather than clearing the engine to empty.
func (s *ikeConfigStaging) recordApplied(cfg *ipsec.IPsecConfig) {
	s.current = cfg
	s.hasActive = true
	s.previous = nil
	s.appliedInTx = false
}

// stage records the configuration the verify phase accepted. The caller MUST have
// validated it first: stage performs no checks of its own.
func (s *ikeConfigStaging) stage(cfg *ipsec.IPsecConfig) {
	s.pending = cfg
	s.appliedInTx = false
}

// commit applies the staged configuration and clears it. It MUST be called after stage,
// within the same transaction, and it returns errIKEApplyWithoutVerify when it is not.
func (s *ikeConfigStaging) commit() error {
	cfg := s.pending
	s.pending = nil
	if cfg == nil {
		// Fail closed. runVerify and runApply select their participants with the SAME
		// predicate (filterDiffs, config/transaction/orchestrator.go), so an apply that
		// reaches this engine without a verify having staged its config is a protocol
		// violation rather than a normal state. Reporting success here would tell the
		// operator the commit landed while the engine kept the previous configuration,
		// which is this spec's own defect in miniature: a successful commit, a
		// `sighup reload complete`, and no change on the wire. The ddos-local plugin
		// refuses the same case for the same reason (errApplyWithoutVerify,
		// internal/plugins/ddos/local/register.go).
		return errIKEApplyWithoutVerify
	}
	prev := s.current
	hadActive := s.hasActive
	if err := s.apply(cfg); err != nil {
		return err
	}
	if hadActive {
		s.previous = prev
	} else {
		s.previous = nil
	}
	s.current = cfg
	s.hasActive = true
	s.appliedInTx = true
	return nil
}

// rollback restores the configuration that was active before the current
// transaction's commit. If the transaction never applied a configuration in this
// engine (for example, verify failed or another participant failed verify),
// rollback clears any staged candidate and leaves the running generation intact.
func (s *ikeConfigStaging) rollback() error {
	s.pending = nil
	if !s.appliedInTx {
		return nil
	}
	restore := s.previous
	if restore == nil {
		restore = ipsec.EmptyConfig()
	}
	if err := s.apply(restore); err != nil {
		return err
	}
	s.current = restore
	s.previous = nil
	s.appliedInTx = false
	return nil
}

// errIKEApplyWithoutVerify rejects a config-apply that arrives with no configuration
// staged by config-verify. The reload transaction drives both phases over one participant
// set, so this state cannot be reached by a conforming coordinator, and reporting success
// for it would leave the engine running the previous configuration while the operator is
// told the commit landed.
var errIKEApplyWithoutVerify = errors.New("ike config apply: no verified config staged (config-apply arrived without config-verify); refusing to report success over the previous config")

// ErrEngineNotRunning is returned by SA teardown functions when no IKEv2 engine
// is active, so callers can distinguish a stopped engine from zero active peers
// or an unknown peer name.
var ErrEngineNotRunning = errors.New("ipsec engine not running")

var (
	loggerPtr      atomic.Pointer[slog.Logger]
	eventBusPtr    atomic.Pointer[ze.EventBus]
	activeTablePtr atomic.Pointer[SATable]
	ikeIssueQueue  atomic.Pointer[issuequeue.Queue]

	peersMu          sync.RWMutex
	activePeersMap   map[string]*PeerSession
	activePeersOwner *SATable

	reEstablishFn atomic.Pointer[func()]
)

func ActiveTable() *SATable                           { return activeTablePtr.Load() }
func SetActiveTableForTest(t *SATable)                { activeTablePtr.Store(t) }
func SetActivePeersForTest(m map[string]*PeerSession) { setActivePeers(m) }

func ActivePeers() map[string]*PeerSession {
	peersMu.RLock()
	defer peersMu.RUnlock()
	if activePeersMap == nil {
		return nil
	}
	out := make(map[string]*PeerSession, len(activePeersMap))
	maps.Copy(out, activePeersMap)
	return out
}

// peerInfoMap returns a snapshot of peer info for all active sessions.
func peerInfoMap() map[string]PeerInfo {
	peersMu.RLock()
	defer peersMu.RUnlock()
	if activePeersMap == nil {
		return nil
	}
	out := make(map[string]PeerInfo, len(activePeersMap))
	for name, ps := range activePeersMap {
		out[name] = ps.Info()
	}
	return out
}

func setActivePeers(m map[string]*PeerSession) {
	setActivePeersFor(nil, m)
}

func setActivePeersFor(owner *SATable, m map[string]*PeerSession) {
	peersMu.Lock()
	activePeersMap = m
	activePeersOwner = owner
	dataplaneChanged()
	peersMu.Unlock()
}

func clearActivePeers(owner *SATable) {
	if owner == nil {
		return
	}
	peersMu.Lock()
	if activePeersOwner == owner {
		activePeersMap = nil
		activePeersOwner = nil
		dataplaneChanged()
	}
	peersMu.Unlock()
}

// TerminateAllSAs stops every active peer session and triggers re-establishment.
// Returns ErrEngineNotRunning when no IKEv2 engine is active.
func TerminateAllSAs() (int, error) {
	peersMu.Lock()
	if activePeersMap == nil {
		peersMu.Unlock()
		return 0, ErrEngineNotRunning
	}
	snapshot := make(map[string]*PeerSession, len(activePeersMap))
	maps.Copy(snapshot, activePeersMap)
	peersMu.Unlock()

	table := ActiveTable()
	bus := getEventBus()
	log := getLogger()
	count := 0
	for name, ps := range snapshot {
		// Delete from the active map BEFORE stopping (like TerminatePeerSA), so the
		// shared dispatch goroutine cannot accept a fresh IKE_SA_INIT for this peer that
		// would escape the cleanup below and leak.
		peersMu.Lock()
		delete(activePeersMap, name)
		dataplaneChanged()
		peersMu.Unlock()
		// StopGraceful: the owner loop sends an authenticated INFORMATIONAL Delete on
		// its way out (RFC 7296 Section 1.4) so the peer tears down at once instead of
		// waiting for the DPD timeout -- the operator-visible half of the fix.
		ps.StopGraceful()
		// getSA (mutex-guarded): a responder's ps.sa is written by the dispatch
		// goroutine, not joined by Stop() (Finding 3).
		if sa := ps.getSA(); sa != nil && table != nil {
			table.Remove(sa.InitiatorSPI, sa.ResponderSPI)
			emitSADown(bus, sa, log)
		}
		ps.cleanupPendingSA(table, dataplane.Get(), bus, log)
		count++
	}

	if fn := reEstablishFn.Load(); fn != nil {
		(*fn)()
	}
	return count, nil
}

// TerminatePeerSA stops one active peer session by name and triggers
// re-establishment. Returns ErrEngineNotRunning when no IKEv2 engine is active.
func TerminatePeerSA(name string) (bool, error) {
	peersMu.Lock()
	if activePeersMap == nil {
		peersMu.Unlock()
		return false, ErrEngineNotRunning
	}
	ps, ok := activePeersMap[name]
	if !ok {
		peersMu.Unlock()
		return false, nil
	}
	delete(activePeersMap, name)
	dataplaneChanged()
	peersMu.Unlock()

	ps.StopGraceful()
	table := ActiveTable()
	bus := getEventBus()
	log := getLogger()
	// getSA (mutex-guarded): a responder's ps.sa is written by the dispatch goroutine,
	// not joined by Stop() (Finding 3).
	if sa := ps.getSA(); sa != nil && table != nil {
		table.Remove(sa.InitiatorSPI, sa.ResponderSPI)
		emitSADown(bus, sa, log)
	}
	ps.cleanupPendingSA(table, dataplane.Get(), bus, log)

	if fn := reEstablishFn.Load(); fn != nil {
		(*fn)()
	}
	return true, nil
}

func setLogger(l *slog.Logger)   { loggerPtr.Store(l) }
func getLogger() *slog.Logger    { return loggerPtr.Load() }
func setEventBus(eb ze.EventBus) { eventBusPtr.Store(&eb) }

func getEventBus() ze.EventBus {
	p := eventBusPtr.Load()
	if p == nil {
		return nil
	}
	return *p
}

const ikePluginName = "ike"

func init() {
	d := slogutil.DiscardLogger()
	loggerPtr.Store(d)
	RegisterHealthCheck()
	registerIPsecRedistSources()
	ipsecinventory.Register(inventorySnapshot)
	ikeprobe.Register(probePeer)

	reg := registry.Registration{
		Name:        ikePluginName,
		Description: "IKEv2 engine for native IPsec VPN",
		ConfigRoots: []string{configRootVPN},
		// The engine reads `pki` for the certificates and keys a peer cites and `policy`
		// for named address groups, and owns neither. A read root never auto-loads the
		// plugin (registry.PluginsForConfigPaths): a config with PKI or policy and no
		// `vpn` has nothing for IPsec to protect, and an engine started for it would
		// build an SPD (applyConfig) on a box that configured no IPsec.
		ConfigReads: []string{configRootPKI, policy.RootName},
		// The IPv6 tunnel-source guard fills the firewall (kernelGuard.publish), as copp
		// does. firewall is ungated, so every build with ike carries it: a hard edge.
		Dependencies:         []string{"firewall"},
		OptionalDependencies: []string{vppPlugin},
		ConfigNeeds: []registry.ConfigNeed{{
			Path:      []string{configRootVPN, ipsecName, "backend"},
			Value:     backendVPP,
			Providers: []string{vppPlugin},
		}},
		DataPlaneSelector: &registry.DataPlaneSelector{
			LeafPath:           ikeBackendLeafPath,
			Roots:              []string{configRootVPN},
			RegisteredBackends: dataplane.RegisteredBackends,
		},
		Sends:     ikeSends(),
		RunEngine: runEngine,
		// The daemon's show and clear commands, the web page and the health check read
		// the engine's SA table in memory (ActiveTable), the tunnel-source guard fills
		// the daemon's firewall registry, and the event bus that carries SA events and
		// routes is set in the daemon only. An engine in a process of its own installs
		// live tunnels that none of them sees.
		RunsInProcessOnly: true,
		// The SAME chain the runtime OnConfigVerify below runs, reached OFFLINE by
		// ze config validate and by the web and hub commit paths
		// (config.VerifyPluginConfig, internal/component/config/plugin_verify.go).
		//
		// Without this field the registry skips the plugin outright, so every IPsec
		// semantic refusal -- an undefined ike-group, an unresolvable certificate, an
		// EAP-TLS peer with no trust anchor, a traffic selector no backend can program --
		// was invisible to ze config validate and only surfaced at commit. An operator's
		// pre-commit check passed a config the daemon then refused.
		//
		// validateIPsecSections satisfies the InProcessConfigVerifier contract: it is
		// side-effect free, and it resolves certificate names against the CANDIDATE pki
		// section rather than the live store (config.go).
		InProcessConfigVerifier: validateIPsecSections,
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		ConfigureEventBus: func(eb ze.EventBus) {
			setEventBus(eb)
		},
		DoctorChecks: []registry.DoctorCheckDef{{
			Name:         "ipsec-interface",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        730,
			Dependencies: []string{doctorDepConfigLoaded, "interface"},
			Platforms:    []string{doctorPlatformAny},
			Codes:        []string{codeDoctorIPsecIface},
			Check:        checkIPsecInterface,
		}, {
			// RFC 7296 Section 2.23 makes receiving UDP-encapsulated ESP a MUST. The
			// kernel does it only while the NAT-T socket carries UDP_ENCAP, and a
			// failure there is invisible: the tunnel establishes and carries nothing.
			Name:         "ipsec-udp-encap",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        731,
			Dependencies: []string{doctorDepConfigLoaded},
			Platforms:    []string{doctorPlatformAny},
			Codes:        []string{codeDoctorIPsecUDPEncap},
			Check:        checkIPsecUDPEncap,
		}, {
			// RFC 7296 Section 3.6's hash-and-url is an outbound network dependency:
			// ze publishes its certificate at an operator-named http URL and the peer
			// fetches it. A URL the peer cannot reach fails on the PEER's side, so
			// nothing in ze's own logs explains it (ai/rules/repo-maintenance.md).
			Name:         "ipsec-cert-url",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        732,
			Dependencies: []string{doctorDepConfigLoaded},
			Platforms:    []string{doctorPlatformAny},
			Codes:        []string{codeDoctorIPsecCertURL, codeDoctorIPsecCertURLDenied},
			Check:        checkIPsecCertURL,
		}, {
			// RFC 7296 Section 2.6's COOKIE challenge is gated on a count whose
			// ceiling is the number of responding peers. A threshold above that
			// ceiling is never met, so the defense is off and nothing says so.
			Name:         "ipsec-cookie-threshold",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        733,
			Dependencies: []string{doctorDepConfigLoaded},
			Platforms:    []string{doctorPlatformAny},
			Codes:        []string{codeDoctorIPsecCookieThreshold},
			Check:        checkIPsecCookieThreshold,
		}, {
			// RFC 7296 Section 3.15.4: a full remote-access pool refuses the next client
			// with INTERNAL_ADDRESS_FAILURE. Utilization is engine runtime state, read
			// from the running SA table as ipsec-udp-encap reads its socket state.
			Name:         "ipsec-virtual-ip-pool",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        734,
			Dependencies: []string{doctorDepConfigLoaded},
			Platforms:    []string{doctorPlatformAny},
			Codes:        []string{codeDoctorIPsecVirtualIPPool},
			Check:        checkIPsecVirtualIPPool,
		}, {
			// A peer whose `interface` has no IPv4 address is not started, and nothing
			// else says why its tunnel is down (a CPE booted before its WAN is up).
			Name:         "ipsec-interface-address",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        735,
			Dependencies: []string{doctorDepConfigLoaded},
			Platforms:    []string{doctorPlatformAny},
			Codes:        []string{codeDoctorIPsecInterfaceAddress},
			Check:        checkIPsecInterfaceAddress,
		}, {
			// RFC 4301 Section 4.4.1: a direct SPD write is outside the guard; Linux
			// admits it from every CAP_NET_ADMIN holder in Ze's network namespace.
			Name:         "ipsec-spd-writers",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        737,
			Dependencies: []string{doctorDepConfigLoaded},
			Platforms:    []string{doctorPlatformAny},
			Codes:        []string{codeDoctorIPsecSPDWriter, codeDoctorIPsecSPDWriterUnknown},
			Check:        checkIPsecSPDWriters,
		}, {
			// RFC 4301 Section 8.1: net.ipv4.ip_no_pmtu_disc makes the kernel clear the
			// outer DF bit of every IPv4 state, so a df-bit copy peer gets clear in
			// silence (doctor_pmtu_disc.go).
			Name:         "ipsec-no-pmtu-disc",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        738,
			Dependencies: []string{doctorDepConfigLoaded},
			Platforms:    []string{doctorPlatformAny},
			Codes:        []string{codeDoctorIPsecNoPMTUDisc},
			Check:        checkIPsecNoPMTUDisc,
		}, {
			// RFC 7296 Section 2.4: a handshake drops a message that fails its integrity
			// check and keeps waiting, logging it at debug only, so a tunnel held up by
			// forgeries or a damaging path shows no cause (doctor_unauthenticated_input.go).
			Name:         "ipsec-unauthenticated-input",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        739,
			Dependencies: []string{doctorDepConfigLoaded},
			Platforms:    []string{doctorPlatformAny},
			Codes:        []string{codeDoctorIPsecUnauthenticatedInput},
			Check:        checkIPsecUnauthenticatedInput,
		}, {
			// RFC 7296 Section 3.1: an authenticated response that does not parse draws no
			// answer, so the peer's defect shows only in a WARN line
			// (doctor_peer_malformed.go).
			Name:         "ipsec-peer-malformed-message",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        740,
			Dependencies: []string{doctorDepConfigLoaded},
			Platforms:    []string{doctorPlatformAny},
			Codes:        []string{codeDoctorIPsecPeerMalformedMessage},
			Check:        checkIPsecPeerMalformedMessage,
		}, {
			// RFC 4301 Section 4.4.1: the discard catch-all in force only because
			// `unmatched` is unset drops the router's own clear traffic. A commit that
			// enters the state is refused, but a start is never verified
			// (doctor_implicit_discard.go).
			Name:         "ipsec-implicit-discard",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        741,
			Dependencies: []string{doctorDepConfigLoaded},
			Platforms:    []string{doctorPlatformAny},
			Codes:        []string{codeDoctorIPsecImplicitDiscard},
			Check:        checkIPsecImplicitDiscard,
		}, {
			// RFC 5216 Section 5.3 requires EAP-TLS peers and authenticators to authorize
			// the remote certificate identity. Commit and validate refuse unconstrained
			// eap-tls peers, but a daemon started from an unvalidated config file needs
			// doctor to surface them (doctor_eap_tls_identity.go).
			Name:         "ipsec-eap-tls-identity",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        742,
			Dependencies: []string{doctorDepConfigLoaded},
			Platforms:    []string{doctorPlatformAny},
			Codes:        []string{codeDoctorIPsecEAPTLSIdentity},
			Check:        checkIPsecEAPTLSIdentity,
		}, {
			// The traffic of a tunnel whose networks no selector names has no entry that drops
			// it while the tunnel is down. A commit says so once, and the start never does
			// (tunnel_hold_commit.go).
			Name:         "ipsec-tunnel-unnamed",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        743,
			Dependencies: []string{doctorDepConfigLoaded},
			Platforms:    []string{doctorPlatformAny},
			Codes:        []string{codeDoctorIPsecTunnelUnnamed},
			Check:        checkIPsecTunnelUnnamed,
		}},
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: ike: registration failed: " + err.Error())
	}
	if err := config.RegisterServiceBlock("vpn/ipsec", "IPsec VPN"); err != nil {
		panic("BUG: ike: service block registration: " + err.Error())
	}
	if err := config.RegisterScopedTreeValidator("ike-ipsec-policy-groups", "vpn/ipsec", validateIPsecConfigTree); err != nil {
		panic("BUG: ike: scoped tree validator registration: " + err.Error())
	}
}

func runEngine(conn net.Conn) int {
	log := getLogger()
	log.Debug("ike engine starting")

	p := sdk.NewWithConn("ike", conn)
	defer closeSDK(p)

	// No SPD entry is installed here. Ze's SPD, the operator's entries and the
	// catch-all, appears on the first configuration apply (applyConfig, apply.go). It
	// holds no entry for IKE: each IKE socket carries its own bypass from the moment it
	// opens (dataplane.BypassIKESocket). Once initialized, the deferred shutdown below runs
	// on EVERY exit of runEngine. What the daemon said before (state.end) decides what it does
	// with the SPD: it releases it, catch-all last, or leaves it in force for the next engine
	// (rulesAtEnd, engine_end.go). After a release Ze holds no SPD entry and no SA. The one
	// exception is a removal that failed: the catch-all then stays
	// beneath the entries left, and releaseSPD names them at Warn.
	//
	// The backend closes in the same defer, and AFTER that: CloseBackend clears
	// the active backend, so a release ordered after it would have no dataplane to talk
	// to and would silently release nothing.
	table := NewSATable()
	state := &ikeEngineState{
		issueRaiser:  p,
		table:        table,
		peers:        make(map[string]*PeerSession),
		log:          log,
		installedSPD: map[string]ipsec.SPDPolicy{},
	}

	var (
		initMu         sync.Mutex
		initialized    atomic.Bool
		issues         *issuequeue.Queue
		metricsStop    chan struct{}
		metricsWG      sync.WaitGroup
		reEstablishPtr *func()
	)

	// Keep the SDK available through policy cleanup where the connection survives.
	// A daemon disconnect already closed it; coded logs retain failed report attempts.
	// Teardown runs only when Stage 2 initialization ran, so a Stage 1 abort leaves
	// pre-existing process globals, dataplane backends, and sinks untouched.
	defer func() {
		if !initialized.Load() {
			return
		}
		dataplane.RegisterESPFormReaderStopped(nil)
		if metricsStop != nil {
			close(metricsStop)
			metricsWG.Wait()
		}
		if reEstablishPtr != nil {
			reEstablishFn.CompareAndSwap(reEstablishPtr, nil)
		}
		state.shutdown(log)
		clearActivePeers(table)
		activeTablePtr.CompareAndSwap(table, nil)
		if state.loadedBackend != "" {
			if err := dataplane.CloseBackend(); err != nil {
				log.Warn("ike: dataplane close error", "error", err)
			}
			state.loadedBackend = ""
		}
		transport.RegisterNATKeepaliveSink(nil)
		dataplane.RegisterVPPRecoveryCatchAllSink(nil)
		dataplane.RegisterXFRMRollbackFailed(nil)
		if issues != nil {
			ikeIssueQueue.CompareAndSwap(issues, nil)
			issues.Stop()
		}
	}()

	ensureInitialized := func(wantName string) {
		if initialized.Load() {
			return
		}
		initMu.Lock()
		defer initMu.Unlock()
		if initialized.Load() {
			return
		}

		if err := loadBackend(wantName, awaitRulesSignFn(wantName, dataplane.RulesSignWait)); err != nil {
			log.Warn("ike: dataplane load failed, SA installation disabled", "backend", wantName, "error", err)
		} else {
			state.loadedBackend = wantName
			dataplane.AttachEventBus(getEventBus())
		}

		activeTablePtr.Store(table)
		setActivePeersFor(table, state.peers)

		// Start the plugin-owned non-blocking report queue before the engine runs
		// and stop it AFTER engine shutdown and dataplane close (before p.Close),
		// so transient events from runtime and shutdown paths drain over p without
		// blocking hot goroutines.
		issues = issuequeue.Start(p)
		ikeIssueQueue.Store(issues)

		// Wire non-blocking dataplane and transport report sinks onto issues;
		// deferred teardown unregisters them after peers stop and before issues.Stop().
		dataplane.RegisterXFRMRollbackFailed(xfrmRollbackFailedSink(issues, log))
		dataplane.RegisterVPPRecoveryCatchAllSink(state.vppRecovered)
		transport.RegisterNATKeepaliveSink(newNATKeepaliveSink(issues, log))

		// The dual-form receiver's reader stops reach the daemon's report bus through this
		// plugin's own report-issue request (espFormReaderStoppedSink).
		dataplane.RegisterESPFormReaderStopped(espFormReaderStoppedSink(p, log))

		if reg := registry.GetMetricsRegistry(); reg != nil {
			state.metrics = RegisterMetrics(reg)
		}

		// The address worker: interface address events re-plan the peers onto the address the
		// interface has now (followAddress, dynamic_wan.go), and the `respond` peers' names
		// are refreshed. Started before the first apply, which kicks it; stopped first by
		// shutdown, before any peer stops.
		state.worker = startAddressWorker(state, getEventBus())

		// Operator `clear` re-initiates against the configuration and the sockets the LAST
		// apply published, which is why it reads reCtx rather than closing over a socket
		// variable. It passes no previous configuration: every session it bounced is
		// already out of the peers map, so the reconcile sees each name as absent and
		// starts it fresh (TestTerminateAllSAsReinitiates).
		reEstablish := func() {
			rc := state.reCtx.Load()
			if rc == nil || rc.cfg == nil {
				return
			}
			reconcilePeersWith(rc.cfg, state.peers, state.table, rc.sockets, getEventBus(), log)
		}
		reEstablishPtr = &reEstablish
		reEstablishFn.Store(reEstablishPtr)

		if state.metrics != nil {
			stopCh := make(chan struct{})
			metricsStop = stopCh
			metricsWG.Go(func() {
				ticker := time.NewTicker(5 * time.Second)
				defer ticker.Stop()
				for {
					select {
					case <-stopCh:
						return
					case <-ticker.C:
						state.metrics.Update()
					}
				}
			})
		}

		initialized.Store(true)
	}

	staging := &ikeConfigStaging{apply: func(cfg *ipsec.IPsecConfig) error {
		wantName := reloadTargetBackend(cfg, state.loadedBackendName())
		ensureInitialized(wantName)
		err := state.applyReloadWithBackendSwitch(cfg, wantName)
		if state.loadedBackendName() != "" {
			dataplane.AttachEventBus(getEventBus())
		}
		return err
	}}

	// Reject a structurally valid but self-inconsistent config before it is
	// applied: a peer naming an undefined ike-group or esp-group, a certificate
	// reference the PKI store cannot resolve, an EAP-TLS peer with no trust
	// anchor, or a malformed remote-access pool.
	//
	// The staging parse is parseVPNSections and MUST stay so. parseIPsecSections,
	// which OnConfigure below uses, calls pki.Load on any `pki` section it is handed,
	// and that swaps the PROCESS-WIDE store: a verify that adopted a candidate's
	// certificates would leave a REJECTED config's PKI installed in a running daemon.
	// pki.ParseJSON's own comment states that contract, and validateIPsecSections
	// already honors it by resolving names against a throwaway candidate set.
	//
	// One precondition is NOT enforced in code and belongs to whoever changes the
	// registration below. Both parsers answer a delivery carrying NO `vpn` section
	// with an EMPTY config and a nil error, which staged and committed would stop
	// every peer on the box. That cannot happen while the runtime root set is
	// WantsConfig ["vpn"] alone with ConfigReads ["pki", "policy"]: the server
	// delivers every root in ConfigRoots + ConfigReads whenever any of them changes,
	// and a removed `vpn` root still arrives as `vpn` carrying "{}".
	p.OnConfigVerifyWithContext(func(sections []sdk.ConfigSection, _ *rpc.VerifyOrigin) ([]rpc.VerifyWarning, error) {
		if err := verifyIPsecCommit(state, staging, sections); err != nil {
			return nil, err
		}
		cfg, err := parseVPNSections(sections)
		if err != nil {
			return nil, fmt.Errorf("ike config: %w", err)
		}
		return tunnelWarnings(cfg), nil
	})

	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		cfg, err := parseIPsecSections(sections)
		if err != nil {
			return fmt.Errorf("ike config: %w", err)
		}
		wantName := ikeDataplaneNameFor(cfg)
		ensureInitialized(wantName)
		// applyStartup: the interface branch inside applyConfig (apply.go) states why the
		// two deliveries answer an unbindable peer set differently. It logs that
		// condition and applies the configuration. This phase returns an error for a
		// failure a running daemon could not have, and for a discard catch-all that did
		// not install (installUnmatched, unmatched.go), which would otherwise fail open.
		if err := state.applyConfig(cfg, applyStartup); err != nil {
			return err
		}
		staging.recordApplied(cfg)
		return nil
	})

	// The reload half. Without this handler the SDK answers config-apply OK and calls
	// nothing (sdk_callbacks.go, OnConfigApply), so every reload verified the operator's
	// edit, reported success, and left the engine running the configuration it started
	// with. reconcilePeers was reachable from startup and from operator `clear` alone.
	//
	// The diff sections are not read. The engine reconciles the whole peer set against
	// what is running (reconcilePeers), so the WHOLE configuration is what it needs, and
	// a diff would be a second description of a change the reconciler already computes.
	//
	// No ApplyBudget is declared beside WantsConfig below, so the orchestrator's
	// 30-second default bounds this (computeTieredDeadline, config/transaction). The
	// work is one Stop plus one start for each peer whose configuration changed, and a
	// Stop returns as soon as the session goroutine reaches its stopCh.
	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		return staging.commit()
	})

	p.OnConfigRollback(func(_ string) error {
		err := staging.rollback()
		if err == nil {
			state.endTransaction()
			return nil
		}
		if !state.isDeletionOpen() {
			state.endTransaction()
		}
		return err
	})

	// Every plugin has applied the commit. Before that, another one could refuse it, and the
	// interface that the commit leaves would be without rules until the rollback.
	p.OnConfigCommitted(func(_ string) error {
		state.endTransaction()
		return nil
	})

	// The startup half of the reconcile, held back until every plugin in every
	// phase has completed its handshake and both registries are frozen. That is
	// the earliest moment an external plugin can hold a subscription, so it is
	// the earliest moment the first sa-up has a reader.
	//
	// It runs on the same event loop as every other callback, so the ikeEngineState
	// members it reads need no lock, for the reason applyConfig (apply.go)
	// states. Nothing here waits on peer activity, which is the one thing
	// sendPostStartupToAll cannot be asked to do (plugin/server/poststartup.go).
	p.OnAllPluginsReady(func() error {
		// applyMu: the address worker may be re-planning the startup configuration
		// onto an address that just appeared (adoptPlan), or taking the rules of an
		// earlier ze over (retryPolicyInterface).
		state.applyMu.Lock()
		defer state.applyMu.Unlock()
		state.allPluginsReady()
		return nil
	})

	// The engine drains nothing. The drain and the bye are where the daemon says how this engine
	// ends, which decides whether its rules stay (rulesAtEnd). The bye `removed` comes once the
	// transaction that deletes `vpn ipsec` is committed.
	p.OnDrain(func(_ context.Context, input rpc.DrainInput) error {
		state.end.heardDrain(&input)
		return nil
	})
	p.OnBye(func(reason string) error {
		state.end.heardBye(reason)
		return nil
	})

	// The engine's runtime doctor checks read state that lives in the daemon (the
	// dataplane loaded above and its dual-form receiver), so they are declared in the
	// Stage 1 registration below and answered here: the process an operator's own
	// `ze doctor` runs in holds none of it (engineDoctorChecks, doctor_runtime.go).
	p.OnDoctorCheck(state.answerDoctorCheck)
	p.OnDriftCheck(answerDriftCheck)

	ctx, cancel := sdk.SignalContext()
	defer cancel()

	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig:     []string{configRootVPN},
		DoctorChecks:    engineDoctorCheckDecls(),
		Sends:           ikeSends(),
		DriftSubsystems: []string{driftSubsystemIPsec},
		DrainBudget:     1,
	}); err != nil {
		log.Error("ike engine failed", "error", err)
		return 1
	}

	// The shutdown is the deferred cleanup above, so this clean return and every error
	// exit run the same steps in the same order.
	return 0
}

func closeSDK(p *sdk.Plugin) {
	// refuse-by-default: guards runEngine -- deferred SDK close during engine shutdown cannot be acted on after the plugin loop exits
	if err := p.Close(); err != nil {
		getLogger().Debug("ike: sdk close", "error", err)
	}
}

const (
	fixShowIPsecDataplaneSA     = "ze show vpn ipsec dataplane sa"
	fixShowIPsecDataplanePolicy = "ze show vpn ipsec dataplane policy"
	fixShowIPsecSA              = "ze show vpn ipsec"
	keepaliveRaiseWindow        = time.Minute
	maxTrackedKeepaliveRuns     = 256
)

// fitReportField cuts s to at most maxBytes UTF-8 octets on a rune boundary
// so report-issue RPC fields never exceed rpc.ValidateReportIssue limits.
func fitReportField(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// xfrmRollbackFailedSink answers the non-blocking callback runEngine registers
// with dataplane so XFRM install rollback failures enqueue onto the plugin's
// issuequeue.Queue without blocking InstallSA on daemon RPC.
func xfrmRollbackFailedSink(q *issuequeue.Queue, log *slog.Logger) dataplane.XFRMRollbackFailedSink {
	return func(ev dataplane.XFRMRollbackFailed) slog.Attr {
		var subj textbuf.Buffer
		subj.Str("spi-").Uint(uint64(ev.SPI))

		var msg textbuf.Buffer
		msg.Str("Ze could not remove stranded XFRM state SPI ").Uint(uint64(ev.SPI))
		if ev.Src.IsValid() && ev.Dst.IsValid() {
			msg.Str(" (").Str(ev.Src.String()).Str(" -> ").Str(ev.Dst.String()).Byte(')')
		}
		msg.Str(" after dual-form ESP setup failed: ").Err(ev.RollbackErr)
		if ev.InstallErr != nil {
			msg.Str(" (install error: ").Err(ev.InstallErr).Byte(')')
		}
		msg.Str(". A stranded kernel state can block later Child SA installs using the same SPI.")

		subject := fitReportField(subj.String(), rpc.ReportSubjectMax)
		message := fitReportField(msg.String(), rpc.ReportMessageMax)
		err := q.RaiseError(dataplane.CodeDoctorIPsecXFRMRollbackFailed, subject, message, fixShowIPsecDataplaneSA, func(sendErr error) {
			log.Warn("ike: could not record XFRM install rollback failure on the report bus; only the log keeps it",
				"code", dataplane.CodeDoctorIPsecXFRMRollbackFailed, "spi", ev.SPI, "error", sendErr,
				"fix", fixShowIPsecDataplaneSA)
		})
		return issuequeue.Outcome(err)
	}
}

// newNATKeepaliveSink answers the non-blocking callback runEngine registers
// with transport so periodic NAT-T keepalive failures enqueue once per failure
// run onto q (retrying via issuequeue.RunRaises if the daemon refused the raise)
// and clear their tracking state on recovery.
func newNATKeepaliveSink(q *issuequeue.Queue, log *slog.Logger) transport.NATKeepaliveSink {
	var (
		mu     sync.Mutex
		active = make(map[string]*issuequeue.RunRaises)
	)
	return func(ev transport.NATKeepaliveEvent) slog.Attr {
		subject := "unknown-remote"
		if ev.Remote != nil {
			subject = ev.Remote.String()
		}
		subject = fitReportField(subject, rpc.ReportSubjectMax)
		switch ev.Kind {
		case transport.NATKeepaliveEventUnspecified:
			return slog.Attr{}
		case transport.NATKeepaliveEventRecovered:
			mu.Lock()
			delete(active, subject)
			mu.Unlock()
			return slog.Attr{}
		case transport.NATKeepaliveEventFailed:
			now := time.Now()
			mu.Lock()
			runs, exists := active[subject]
			if !exists {
				if len(active) >= maxTrackedKeepaliveRuns {
					clear(active)
				}
				runs = &issuequeue.RunRaises{}
				active[subject] = runs
			} else if !runs.RetryDue(now, keepaliveRaiseWindow) {
				mu.Unlock()
				return slog.Attr{}
			}
			refused := runs.Offer(now)
			mu.Unlock()

			var msg textbuf.Buffer
			msg.Str("IPsec NAT-T keepalive send to ").Str(subject).Str(" failed: ").Err(ev.Err).
				Str(". Intermediate NAT mappings may expire and drop inbound IKE and ESP traffic until the peer renegotiates.")

			message := fitReportField(msg.String(), rpc.ReportMessageMax)
			err := q.RaiseError(transport.CodeDoctorIPsecNATKeepaliveFailed, subject, message, fixShowIPsecSA, func(sendErr error) {
				refused(sendErr)
				log.Warn("ike: could not record NAT-T keepalive send failure on the report bus; only the log keeps it",
					"code", transport.CodeDoctorIPsecNATKeepaliveFailed, "remote", subject, "error", sendErr,
					"fix", fixShowIPsecSA)
			})
			if err != nil {
				refused(err)
			}
			return issuequeue.Outcome(err)
		}
		return slog.Attr{}
	}
}

// inboundRateLimiter is a simple token-bucket rate limiter for inbound IKE packets.
type inboundRateLimiter struct {
	mu       sync.Mutex
	tokens   int
	max      int
	lastFill time.Time
	rate     int // tokens per second
}

func newInboundRateLimiter(perSecond, burst int) *inboundRateLimiter {
	return &inboundRateLimiter{
		tokens:   burst,
		max:      burst,
		rate:     perSecond,
		lastFill: time.Now(),
	}
}

func (l *inboundRateLimiter) allow() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	elapsed := now.Sub(l.lastFill)
	if elapsed >= time.Second {
		l.tokens = l.max
		l.lastFill = now
	} else {
		fill := int(elapsed.Seconds() * float64(l.rate))
		l.tokens = min(l.tokens+fill, l.max)
		if fill > 0 {
			l.lastFill = now
		}
	}
	if l.tokens <= 0 {
		return false
	}
	l.tokens--
	return true
}

// dispatchNATTInbound reads packets from the NAT-T transport (port 4500) and
// dispatches IKE packets after stripping the non-ESP marker.
// RFC 3948 Section 2.2: 4 zero bytes prefix distinguishes IKE from ESP.
func dispatchNATTInbound(tr *transport.UDPTransport, table *SATable, log *slog.Logger) {
	admission := newInboundAdmission()
	// RFC 7296 Section 2.21.4 rate-limits SENDING in answer to unprotected messages.
	// It is a separate budget from the inbound processing limiter above.
	// A flood of forged out-of-SA datagrams therefore cannot spend the allowance that
	// keeps real sessions alive (notify_error.go).
	notifyLimiter := newOutboundNotifyLimiter(unprotectedNotifyRate, unprotectedNotifyBurst)

	for pkt := range tr.Recv() {
		if transport.IsNATKeepalive(pkt.Data) {
			continue
		}

		ikeData, isIKE := transport.StripNonESPMarker(pkt.Data)
		if !isIKE {
			continue
		}

		if len(ikeData) < 28 {
			continue
		}
		if ikeData[17]>>4 != 2 {
			continue
		}

		var iSPI, rSPI [8]byte
		copy(iSPI[:], ikeData[0:8])
		copy(rSPI[:], ikeData[8:16])

		if iSPI == [8]byte{} {
			continue
		}
		if !admission.admits(table, iSPI, rSPI, ikeData[19]&wire.FlagResponse != 0) {
			continue
		}

		nattPkt := transport.Packet{
			Data:       ikeData,
			RemoteAddr: pkt.RemoteAddr,
			LocalAddr:  pkt.LocalAddr,
			// The marker is stripped, the arrival socket is not. RFC 7296
			// Section 2.11 answers on the socket the request reached.
			NATT: pkt.NATT,
		}

		// The inbound task's panic boundary (panic_guard.go).
		deliverDatagram(nattPkt, iSPI, rSPI, true, table, tr, notifyLimiter, log)
	}
}

// inboundQueueDepth bounds the per-session owner-loop inbound queue. Control-plane
// exchanges are one-at-a-time per SA, so a small buffer absorbs the establish
// hand-off window (SA marked established before maintainSA starts consuming)
// without letting a stalled owner back up the shared dispatch goroutine.
const inboundQueueDepth = 16

// lookupPeerSession returns the running session for a peer name, or nil.
func lookupPeerSession(name string) *PeerSession {
	peersMu.RLock()
	defer peersMu.RUnlock()
	// refuse-by-default: guards routeInbound -- before runEngine initializes activePeersMap no peer session exists, so nil routes the packet inline.
	if activePeersMap == nil {
		return nil
	}
	return activePeersMap[name]
}

// routeInbound delivers a received packet to the correct handler. For the SA that
// maintainSA currently owns it hands the packet to that owner loop (single-owner
// model, spec-ipsec-13) via a non-blocking send; every other SA -- an initial or a
// PARALLEL half-open handshake (spec-fixit-ipsec-clear-reestablish) -- is handled
// inline on the dispatch goroutine. If the owner queue is full the packet is dropped
// and the peer will retransmit.
func routeInbound(sa *SA, pkt transport.Packet, table *SATable, tr *transport.UDPTransport, log *slog.Logger) {
	// Key the owner-loop hand-off on SA identity, not the peer name: `ps.ownedSA` is
	// an atomic.Pointer the session goroutine keeps pointed at the exact SA maintainSA
	// owns (updated on an IKE-SA rekey swap too), so reading it here on the shared
	// dispatch goroutine does not race owner-side sa.State writes, and a parallel
	// half-open SA of the same peer is NOT misdelivered to the established SA's owner
	// loop (which would decrypt it under the wrong keys). RFC 7296 Section 2.4.
	if ps := lookupPeerSession(sa.PeerName); ps != nil && ps.inbound != nil && ps.ownedSA.Load() == sa {
		select {
		case ps.inbound <- pkt:
		default:
			// A blocking send would stall every peer on this goroutine, so a full
			// queue drops the packet. RFC 7296 Section 2.1 makes that survivable in
			// both directions, but only because both are retransmitted.
			//
			// A dropped REQUEST costs latency, because the peer repeats it. A
			// dropped RESPONSE costs latency only where this side repeats its own
			// request. serviceRekeyRetransmit does that for a rekey, and
			// retransmitDPD does it for a liveness probe. A self-initiated request
			// that nothing repeats puts its answer at risk here.
			log.Warn("ike: owner inbound queue full, dropping packet", "peer", sa.PeerName)
		}
		return
	}
	handleInbound(sa, pkt, table, tr, log)
}

// matchResponderPeer finds a running `respond` peer whose remote address equals the
// packet source, or nil. Used to accept an unsolicited IKE_SA_INIT. Called on the
// dispatch goroutine; reads immutable session config under the peers lock.
//
// A remote-address written as a literal is compared as itself. One written as a DNS name
// is compared against every address that name last resolved to (respondNames), and this
// function NEVER resolves: an unauthenticated datagram must not make Ze query DNS, so the
// address worker resolves on apply and on its refresh timer instead (respond_names.go).
func matchResponderPeer(remoteAddr *net.UDPAddr) *PeerSession {
	if remoteAddr == nil {
		return nil
	}
	src := remoteAddr.IP.String()
	srcAddr, _ := netip.AddrFromSlice(remoteAddr.IP)
	srcAddr = srcAddr.Unmap()
	peersMu.RLock()
	defer peersMu.RUnlock()
	// refuse-by-default: guards dispatchInbound -- before runEngine initializes activePeersMap no respond peer exists, so nil declines unsolicited IKE_SA_INIT.
	if activePeersMap == nil {
		return nil
	}
	for _, ps := range activePeersMap {
		if ps.peerCfg.ConnectionType != ipsec.ConnectionRespond {
			continue
		}
		if ps.peerCfg.RemoteAddress == "" {
			continue
		}
		if ps.peerCfg.RemoteAddress == src {
			return ps
		}
		if respondNames.matches(ps.peerName, ps.peerCfg.RemoteAddress, srcAddr) {
			return ps
		}
	}
	return nil
}

// tryResponderSAInit accepts an unsolicited IKE_SA_INIT request (no SATable entry)
// from a configured `respond` peer, or from the gateway of an `initiate` peer's
// established IKE SA reauthenticating it (matchReauthenticatingPeer): it creates the
// responder SA, inserts it, and
// hands the packet to the handshake handler. Returns true when the packet was
// consumed (accepted or deliberately dropped as an unconfigured/duplicate attempt).
// RFC 7296 Section 1.2, Section 2.6.
func tryResponderSAInit(pkt transport.Packet, iSPI, rSPI [8]byte, table *SATable, tr *transport.UDPTransport, log *slog.Logger) bool {
	// Must be a fresh initiation. A retransmit of one Ze holds never reaches here.
	if !opensIKESA(pkt.Data, rSPI) {
		return false
	}
	ps := matchResponderPeer(pkt.RemoteAddr)
	if ps == nil {
		// RFC 7296 Section 2.8.3
		ps = matchReauthenticatingPeer(pkt.RemoteAddr, log)
	}
	if ps == nil {
		log.Debug("ike: unsolicited IKE_SA_INIT from unconfigured source", "src", pkt.RemoteAddr)
		return false
	}
	// RFC 7296 Section 2.6, and the whole reason this block sits HERE rather than after
	// the CAS below: a responder "commits no state to an SA until it knows the initiator
	// can receive packets at the address from which it claims to be sending them".
	//
	// The CAS below takes this peer's ONLY half-open slot, and reapStaleHandshake frees
	// it only after responderHandshakeTimeout. Before this gate existed, one spoofed
	// datagram bearing a configured peer's source address denied that peer's IKE for 30
	// seconds, and a datagram every 30 seconds denied it indefinitely. The inbound token
	// bucket does not help: it is global and generous, and the attack needs one packet
	// per 30 seconds. Moving this block after the CAS reopens exactly that defect.
	if cookieRequired(ps) {
		cookie, nonce, scanned := scanSAInitPreState(pkt.Data)
		if !scanned || len(nonce) == 0 || !verifyCookie(cookie, iSPI, nonce, cookieRemoteIP(pkt.RemoteAddr), time.Now()) {
			if len(cookie) > 0 {
				countCookieVerifyFailure(ps.peerName)
			}
			// RFC 7296 Section 2.6 MUST: a cookie that does not match is IGNORED, not
			// rejected -- "process the message as if no cookie had been included;
			// usually this means sending a response containing a new cookie". A
			// pressured responder processes a cookie-less initiation by challenging
			// it, so that is what happens here. No SA, no CAS, no table entry.
			//
			// Do NOT "harden" this into a rejection. It would break conformance with
			// the paragraph above, and TestCkeMismatchedCookieIsIgnoredNotRejected
			// exists to catch it.
			fresh := mintCookie(iSPI, nonce, cookieRemoteIP(pkt.RemoteAddr), time.Now())
			if fresh == nil {
				log.Warn("ike: cannot mint a COOKIE, dropping the initiation", "peer", ps.peerName, "src", pkt.RemoteAddr)
				return true
			}
			log.Debug("ike: challenging inbound IKE_SA_INIT with a COOKIE", "peer", ps.peerName, "src", pkt.RemoteAddr)
			sendCookieChallenge(tr, pkt.LocalAddr, pkt.RemoteAddr, iSPI, fresh, ps.peerName, log)
			return true
		}
	}
	// One in-flight HALF-OPEN handshake per responder peer (AC-6). A genuine
	// retransmit finds the SA already in the SATable and never reaches this path.
	// RFC 7296 Section 2.4: the busy gate is NOT held across an established SA's
	// lifetime, so a fresh IKE_SA_INIT that arrives while a tunnel is up passes the
	// CAS and is accepted in PARALLEL; the established SA is never touched by this
	// unauthenticated message and is superseded only once the new SA authenticates
	// (finishResponderEstablish). This is the AC-3 / AC-7 accept-in-parallel path.
	if !ps.responderBusy.CompareAndSwap(false, true) {
		log.Debug("ike: responder busy, dropping concurrent IKE_SA_INIT", "peer", ps.peerName)
		return true
	}
	// One load: the local address and the sockets of the pair the session holds now,
	// which a re-pointed MOBIKE session moved with the interface (PeerSession.sockets).
	placed := ps.currentSockets()
	sa, err := newResponderSA(ps.peerName, placed.cyclePeer(ps.peerCfg), ps.ikeGroup, ps.getESPGroup(), iSPI)
	if err == nil {
		// The peering's EAP-TLS resumption state, so the ticket keys this
		// authenticator issues under outlive the SA (eapTLSServerConfig).
		sa.Resumption = ps.resumption
		// RFC 3948 Section 5.1: the SA's Child SAs are compared with every other peer's.
		sa.innerSelectors = ps.innerSelectors
		// Both sockets, before the IKE_SA_INIT is processed. detectResponderNAT runs
		// inside that processing and can float the SA at once (RFC 7296 Section 2.23).
		sa.bindSockets(placed.ike, placed.natt)
		// The pair this handshake runs on, before anything reads it: the initiator's
		// source, which matched the remote-address or an address its name resolved to,
		// and, for a peer that names no local-address, the address the request reached.
		// A remote-address written as a name then reaches the NAT_DETECTION payloads and
		// the Child SA as an address (cycleRemoteAddress, cycle_addr.go).
		sa.cycleRemote = append(net.IP(nil), pkt.RemoteAddr.IP...)
		// Before Insert publishes the SA: a repeat is known by these octets, and the other
		// receive loop can compare them at once (SATable.lookupSAInitRequest).
		sa.InitiatorSAInitMsg = append([]byte(nil), pkt.Data...)
		if usesAutoLocal(sa.PeerCfg) && pkt.LocalAddr != nil && !pkt.LocalAddr.IP.IsUnspecified() {
			sa.cycleLocal = append(net.IP(nil), pkt.LocalAddr.IP...)
		}
	}
	if err != nil {
		log.Warn("ike: create responder SA failed", "peer", ps.peerName, "error", err)
		ps.responderBusy.Store(false)
		return true
	}
	if !table.Insert(sa) {
		log.Debug("ike: responder SA insert conflict", "peer", ps.peerName)
		ps.responderBusy.Store(false)
		return true
	}
	switch {
	case ps.ownedSA.Load() != nil:
		// An established SA already owns the loop: the new handshake coexists in the
		// second slot and drives inline on the dispatch goroutine (routeInbound keys
		// on SA identity, so it is not delivered to the old SA's owner loop).
		ps.setPendingSA(sa)
		log.Info("ike: accepting parallel inbound IKE_SA_INIT alongside established SA", "peer", ps.peerName, "src", pkt.RemoteAddr)
	case ps.peerCfg.ConnectionType == ipsec.ConnectionInitiate:
		// matchReauthenticatingPeer admitted this as a reauthentication of an SA that
		// ended since. An `initiate` session's primary slot belongs to runInitiator, and
		// with no SA left there is nothing to reauthenticate, so the initiation is refused
		// as it would have been a moment later: Ze reconnects on its own schedule.
		table.Remove(sa.InitiatorSPI, sa.ResponderSPI)
		sa.forgetKeys()
		ps.responderBusy.Store(false)
		log.Info("ike: dropping the gateway's reauthentication, the IKE SA it reauthenticates has ended", "peer", ps.peerName, "src", pkt.RemoteAddr)
		return true
	default:
		ps.setSA(sa)
		log.Info("ike: accepting inbound IKE_SA_INIT", "peer", ps.peerName, "src", pkt.RemoteAddr)
	}
	routeInbound(sa, pkt, table, tr, log)
	return true
}

// dispatchInbound reads packets from the transport and dispatches to the
// correct SA by SPI pair.
func dispatchInbound(tr *transport.UDPTransport, table *SATable, log *slog.Logger) {
	admission := newInboundAdmission()
	// A separate SEND budget, for the reason given in dispatchNATTInbound.
	notifyLimiter := newOutboundNotifyLimiter(unprotectedNotifyRate, unprotectedNotifyBurst)

	for pkt := range tr.Recv() {
		if len(pkt.Data) < 28 {
			continue
		}
		// RFC 7296 Section 3.1: major version in upper nibble of byte 17.
		if pkt.Data[17]>>4 != 2 {
			continue
		}

		var iSPI, rSPI [8]byte
		copy(iSPI[:], pkt.Data[0:8])
		copy(rSPI[:], pkt.Data[8:16])

		// RFC 7296 Section 2.6: initiator SPI MUST NOT be zero.
		if iSPI == [8]byte{} {
			continue
		}
		if !admission.admits(table, iSPI, rSPI, pkt.Data[19]&wire.FlagResponse != 0) {
			continue
		}

		// The inbound task's panic boundary (panic_guard.go). This socket carries
		// no non-ESP marker.
		deliverDatagram(pkt, iSPI, rSPI, false, table, tr, notifyLimiter, log)
	}
}

// resolveInterfaceAddrFn is the lookup the apply path takes (applyConfig, apply.go), so a
// test can move the address ze listens at without a second interface on the box
// (apply_test.go). Production never replaces it.
var resolveInterfaceAddrFn = resolveInterfaceAddr

// resolveInterfaceAddr returns the first IPv4 address of the logical interface, resolved
// through the shared iface resolver so the IKE bind and listen address honors the os-name
// and mac-match selectors instead of assuming the name is the kernel device.
//
// The error distinguishes two failures that both yield an empty address. The
// interface lookup itself can fail, and the interface can carry no IPv4 address.
// They need different operator action, so the caller MUST report the error and
// never assume the second cause. An empty address with a nil error means the
// interface is present and has no IPv4 address.
func resolveInterfaceAddr(name string) (string, error) {
	// EnsureBackend FIRST. iface.Addresses fails with "iface: no backend loaded" unless
	// something has loaded one, and a peer configured with `interface eth0` and no
	// `interfaces` block loads none. OnConfigure only WARNs on that error, so
	// peer.LocalAddress stayed empty and createFirstChildSA (child.go) then rejected
	// net.ParseIP("") on every retry. The tunnel installed no Child SA at all, and the
	// interop lab showed strongSwan's XFRM SA present beside none of ze's, for as long
	// as an `except (AssertionError, Exception)` in the scenario reported that as a pass.
	//
	// This is the guard ospf (plugins/ospf/interface_addr.go) and static already apply
	// before their own iface.Addresses lookups. IKE was the caller without it.
	_ = iface.EnsureBackend()
	addrs, err := iface.Addresses(name)
	if err != nil {
		return "", err
	}
	for _, a := range addrs {
		if a.Family == "ipv4" {
			return a.Address, nil
		}
	}
	return "", nil
}

type ikeIssueKey struct {
	code    string
	subject string
}

const (
	ikeIssueCoalesceWindow = time.Minute
	maxTrackedIKEIssues    = 256
)

var ikeIssueCoalescer = struct {
	mu     sync.Mutex
	lastAt map[ikeIssueKey]time.Time
}{
	lastAt: map[ikeIssueKey]time.Time{},
}

func raiseIKEIssueCoalesced(code, subject, message, fix string, onSendFailed func(error)) slog.Attr {
	subject = fitReportField(subject, rpc.ReportSubjectMax)
	message = fitReportField(message, rpc.ReportMessageMax)
	now := time.Now()
	key := ikeIssueKey{code: code, subject: subject}

	ikeIssueCoalescer.mu.Lock()
	if last, ok := ikeIssueCoalescer.lastAt[key]; ok && now.Sub(last) < ikeIssueCoalesceWindow {
		ikeIssueCoalescer.mu.Unlock()
		return slog.String("report", "coalesced")
	}
	if len(ikeIssueCoalescer.lastAt) >= maxTrackedIKEIssues {
		clear(ikeIssueCoalescer.lastAt)
	}
	ikeIssueCoalescer.lastAt[key] = now
	ikeIssueCoalescer.mu.Unlock()

	err := ikeIssueQueue.Load().RaiseError(code, subject, message, fix, func(sendErr error) {
		ikeIssueCoalescer.mu.Lock()
		if ikeIssueCoalescer.lastAt[key].Equal(now) {
			delete(ikeIssueCoalescer.lastAt, key)
		}
		ikeIssueCoalescer.mu.Unlock()
		onSendFailed(sendErr)
	})
	if err != nil {
		ikeIssueCoalescer.mu.Lock()
		if ikeIssueCoalescer.lastAt[key].Equal(now) {
			delete(ikeIssueCoalescer.lastAt, key)
		}
		ikeIssueCoalescer.mu.Unlock()
	}
	return issuequeue.Outcome(err)
}

func ikeIssuePeerName(peer string) string {
	if peer == "" {
		return "unknown-peer"
	}
	return peer
}

func raiseChildRemoveIssue(peer, direction string, spi uint32, err error, log *slog.Logger) slog.Attr {
	p := ikeIssuePeerName(peer)
	var subj textbuf.Buffer
	subj.Str(p).Byte(':').Str(direction)

	var msg textbuf.Buffer
	msg.Str("IPsec failed to remove ").Str(direction).Str(" Child SA SPI ").Uint(uint64(spi)).
		Str(" for peer ").Str(p).Str(": ").Err(err).
		Str(". A stranded XFRM state remains in the kernel SAD.")

	return raiseIKEIssueCoalesced(codeDoctorIPsecChildRemoveFailed, subj.String(), msg.String(), fixShowIPsecDataplaneSA, func(sendErr error) {
		log.Warn("ike: could not record Child SA removal failure on the report bus; only the log keeps it",
			"code", codeDoctorIPsecChildRemoveFailed, "peer", p, "direction", direction, "spi", spi,
			"error", sendErr, "fix", fixShowIPsecDataplaneSA)
	})
}

func raiseMessageBuildIssue(peer, operation string, err error, log *slog.Logger) slog.Attr {
	p := ikeIssuePeerName(peer)
	var subj textbuf.Buffer
	subj.Str(p).Byte(':').Str(operation)

	var msg textbuf.Buffer
	msg.Str("IPsec failed to build encrypted IKE ").Str(operation).Str(" message for peer ").
		Str(p).Str(": ").Err(err).
		Str(". The peer did not receive the message and may wait for liveness timeout.")

	return raiseIKEIssueCoalesced(codeDoctorIPsecMessageBuildFailed, subj.String(), msg.String(), fixShowIPsecSA, func(sendErr error) {
		log.Warn("ike: could not record IKE message build failure on the report bus; only the log keeps it",
			"code", codeDoctorIPsecMessageBuildFailed, "peer", p, "operation", operation,
			"error", sendErr, "fix", fixShowIPsecSA)
	})
}

func raiseEventEmitIssue(peer, event string, child *ChildSA, err error, log *slog.Logger) slog.Attr {
	p := ikeIssuePeerName(peer)
	var subj textbuf.Buffer
	subj.Str(p).Byte(':').Str(event)

	var msg textbuf.Buffer
	msg.Str("IPsec failed to emit ").Str(event).Str(" event for peer ").Str(p).
		Str(" (in-spi ").Uint(uint64(child.InboundSPI)).
		Str(", out-spi ").Uint(uint64(child.OutboundSPI)).
		Str("): ").Err(err).
		Str(". Bus subscribers missed this Child SA transition.")

	return raiseIKEIssueCoalesced(codeDoctorIPsecEventEmitFailed, subj.String(), msg.String(), fixShowIPsecSA, func(sendErr error) {
		log.Warn("ike: could not record Child SA lifecycle event emit failure on the report bus; only the log keeps it",
			"code", codeDoctorIPsecEventEmitFailed, "peer", p, "event", event,
			"error", sendErr, "fix", fixShowIPsecSA)
	})
}

func raiseSPDUndoIssue(policy, dir string, err error, log *slog.Logger) slog.Attr {
	var subj textbuf.Buffer
	subj.Str(policy).Byte(':').Str(dir)

	var msg textbuf.Buffer
	msg.Str("IPsec failed to remove operator SPD policy ").Str(policy).Str(" (").Str(dir).
		Str(") on shutdown: ").Err(err).
		Str(". A stranded kernel SPD entry remains.")

	return raiseIKEIssueCoalesced(codeDoctorIPsecSPDUndoIncomplete, subj.String(), msg.String(), fixShowIPsecDataplanePolicy, func(sendErr error) {
		log.Warn("ike: could not record SPD shutdown removal failure on the report bus; only the log keeps it",
			"code", codeDoctorIPsecSPDUndoIncomplete, "policy", policy, "dir", dir,
			"error", sendErr, "fix", fixShowIPsecDataplanePolicy)
	})
}

func raiseVolumeCounterReadIssue(peer string, err error, log *slog.Logger) slog.Attr {
	p := ikeIssuePeerName(peer)

	var msg textbuf.Buffer
	msg.Str("IPsec could not read Child SA volume counters for peer ").Str(p).Str(": ").Err(err).
		Str(". Volume-based rekey cannot advance until dataplane SA counter reads succeed.")

	return raiseIKEIssueCoalesced(codeDoctorIPsecVolumeCounterReadFailed, p, msg.String(), fixShowIPsecDataplaneSA, func(sendErr error) {
		log.Warn("ike: could not record Child SA volume counter read failure on the report bus; only the log keeps it",
			"code", codeDoctorIPsecVolumeCounterReadFailed, "peer", p,
			"error", sendErr, "fix", fixShowIPsecDataplaneSA)
	})
}

func raiseChildHardLifetimeExpiredIssue(peer, reason string, log *slog.Logger) slog.Attr {
	p := ikeIssuePeerName(peer)

	var msg textbuf.Buffer
	msg.Str("IPsec Child SA hard lifetime expired for peer ").Str(p).
		Str(" (reason: ").Str(reason).
		Str(") before rekey completed; tore down expired Child SA per RFC 7296 Section 2.8.")

	return raiseIKEIssueCoalesced(codeDoctorIPsecChildHardLifetimeExpired, p, msg.String(), fixShowIPsecSA, func(sendErr error) {
		log.Warn("ike: could not record Child SA hard lifetime expiry on the report bus; only the log keeps it",
			"code", codeDoctorIPsecChildHardLifetimeExpired, "peer", p, "reason", reason,
			"error", sendErr, "fix", fixShowIPsecSA)
	})
}

type ikeSendRunKey struct {
	peer string
	ispi [8]byte
	rspi [8]byte
	kind string
}

var ikeSendRuns = struct {
	mu          sync.Mutex
	active      map[ikeSendRunKey]*issuequeue.RunRaises
	activeCount atomic.Int32
	now         func() time.Time
}{
	active: map[ikeSendRunKey]*issuequeue.RunRaises{},
	now:    time.Now,
}

func recordIKESendFailure(sa *SA, kind string, remote *net.UDPAddr, sendErr error, log *slog.Logger) (first bool, outcome slog.Attr) {
	p := ikeIssuePeerName(sa.PeerName)
	key := ikeSendRunKey{peer: p, ispi: sa.InitiatorSPI, rspi: sa.ResponderSPI, kind: kind}

	ikeSendRuns.mu.Lock()
	now := ikeSendRuns.now()
	runs, exists := ikeSendRuns.active[key]
	if !exists {
		if len(ikeSendRuns.active) >= maxTrackedIKEIssues {
			clear(ikeSendRuns.active)
		}
		runs = &issuequeue.RunRaises{}
		ikeSendRuns.active[key] = runs
		ikeSendRuns.activeCount.Store(int32(len(ikeSendRuns.active)))
		first = true
	} else if !runs.RetryDue(now, ikeIssueCoalesceWindow) {
		ikeSendRuns.mu.Unlock()
		return false, slog.Attr{}
	}
	refused := runs.Offer(now)
	ikeSendRuns.mu.Unlock()

	var subj textbuf.Buffer
	subj.Str(p).Byte(':').Str(kind)

	var msg textbuf.Buffer
	if kind == sendFailureKindProbeDFClear {
		msg.Str("IPsec DF-clear path MTU probe send to peer ").Str(p)
	} else {
		msg.Str("IPsec IKE datagram send to peer ").Str(p)
	}
	if remote != nil {
		msg.Str(" (").Str(remote.String()).Byte(')')
	}
	msg.Str(" failed: ").Err(sendErr).
		Str(". DPD liveness checks, rekeys, Deletes, or probes cannot reach the peer until UDP sends recover.")

	subject := fitReportField(subj.String(), rpc.ReportSubjectMax)
	message := fitReportField(msg.String(), rpc.ReportMessageMax)
	qErr := ikeIssueQueue.Load().RaiseError(codeDoctorIPsecSendFailed, subject, message, fixShowIPsecSA, func(busErr error) {
		refused(busErr)
		log.Warn("ike: could not record IKE send failure on the report bus; only the log keeps it",
			"code", codeDoctorIPsecSendFailed, "peer", p, "kind", kind, "error", busErr,
			"fix", fixShowIPsecSA)
	})
	if qErr != nil {
		refused(qErr)
	}
	return first, issuequeue.Outcome(qErr)
}

func clearIKESendFailure(sa *SA, kind string) {
	if ikeSendRuns.activeCount.Load() == 0 {
		return
	}
	p := ikeIssuePeerName(sa.PeerName)
	key := ikeSendRunKey{peer: p, ispi: sa.InitiatorSPI, rspi: sa.ResponderSPI, kind: kind}
	ikeSendRuns.mu.Lock()
	if _, ok := ikeSendRuns.active[key]; ok {
		delete(ikeSendRuns.active, key)
		ikeSendRuns.activeCount.Store(int32(len(ikeSendRuns.active)))
	}
	ikeSendRuns.mu.Unlock()
}

func resetIKEIssueTrackersForTest() {
	ikeIssueCoalescer.mu.Lock()
	clear(ikeIssueCoalescer.lastAt)
	ikeIssueCoalescer.mu.Unlock()

	ikeSendRuns.mu.Lock()
	clear(ikeSendRuns.active)
	ikeSendRuns.activeCount.Store(0)
	ikeSendRuns.now = time.Now
	ikeSendRuns.mu.Unlock()

	certURLFetches.mu.Lock()
	clear(certURLFetches.failed)
	clear(certURLFetches.raises)
	certURLFetches.mu.Unlock()
}
