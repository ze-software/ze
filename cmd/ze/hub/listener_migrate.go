// Design: docs/architecture/web-interface.md -- Graceful listener migration on config reload
// Related: main_reload.go -- doReload calls listenerMigrator.reloadListeners
// Related: listener_follow.go -- the VRF devices of the listeners, and the refusal of an absent one
// Related: source_access.go -- builds and composes per-surface source access policies

package hub

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/api"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selfcert"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// The migrator's name for each management surface. The boot classification
// (markMgmtAuth), the reloaders (registerMgmtAuthReloaders), the change set and
// the handle lookup all key on these, so one spelling per surface is what keeps
// a surface inside the reload guard.
const (
	svcWeb  = "web"
	svcLG   = "lg"
	svcMCP  = "mcp"
	svcREST = "rest"
	svcGRPC = "grpc"
	svcSSH  = "ssh"
)

// Reconfigurable is implemented by any server that supports live listener migration.
//
// A listener is named by its network instance and its address, because two
// instances can hold the same address. A server that cannot open a listener in
// the instance of an endpoint MUST refuse the whole list, with an error that
// names the address and the instance: it MUST NOT open the address in another
// instance. A server that can open it MUST refuse the whole list when the VRF
// device of the instance does not exist (vrffollow.NoDeviceError), unless ctx is
// one of vrffollow.WithWait.
type Reconfigurable interface {
	Addresses() []vrfnet.Endpoint
	Reconfigure(ctx context.Context, endpoints []vrfnet.Endpoint) error
}

// tlsUpdatable is implemented by any server that can replace its serving
// certificate without rebinding. Declared here, alongside Reconfigurable and for
// the same reason: always-on hub code must be able to rotate the web server's
// certificate without importing the compile-out-able web package
// (//go:build ze_web).
type tlsUpdatable interface {
	UpdateTLSCertificate(certPEM, keyPEM []byte) error
	// selfSignedSource answers where this listener's self-signed pair is kept,
	// and the address its SAN hint names: the inputs listenerTLSMaterial needs
	// for a config that names no certificate. A nil store means the listener
	// runs without one, and listenerTLSMaterial then refuses the empty name.
	selfSignedSource() (certStore selfcert.CertStore, listenAddr string)
}

// instanceTLSUpdatable extends tlsUpdatable for hub services (web and looking
// glass) that serve per-instance self-signed certificates when listeners span
// named network instances and no named PKI certificate is configured (AC-21).
type instanceTLSUpdatable interface {
	tlsUpdatable
	UpdateInstanceTLSCertificates(defaultCertPEM, defaultKeyPEM []byte, byInstance map[string]selfcert.PEMPair) error
	selfSignedStoreFor(scope networkinstance.Scope) selfcert.CertStore
}

// nextHopRangesUpdatable is implemented by a server that can replace, whole
// and without rebinding, the names an operator gave to ranges of next-hop
// addresses. Declared here for the reason tlsUpdatable is: always-on hub code
// hands the reloaded list to the looking glass without importing the
// compile-out-able lg package (//go:build ze_lg). The list crosses the seam as
// a standard-library type, keyed by the range, so one range has one name.
type nextHopRangesUpdatable interface {
	// UpdateNextHopRanges installs ranges and answers the call that puts the
	// list it replaced back, for a reload that is rolled back after it.
	UpdateNextHopRanges(ranges map[netip.Prefix]string) (restore func(), err error)
}

// lgTransportUpdatable is implemented by the looking glass, whose listeners each
// serve HTTPS or HTTP and can change it on reload without rebinding. It extends
// tlsUpdatable: the certificate is installed first, then the protocol of each
// listener. Declared here for the reason tlsUpdatable is, and the protocols
// cross the seam as a standard-library map keyed by listen address.
type lgTransportUpdatable interface {
	tlsUpdatable
	// ListenerTLS answers, per bound address, whether it serves TLS now.
	ListenerTLS() map[string]bool
	// UpdateListenerTLS switches each bound listener it names, true for TLS,
	// and records the protocol of an address that is bound later: Reconfigure
	// binds an address with its record and refuses one that has none. It
	// refuses TLS on a server that holds no certificate.
	UpdateListenerTLS(tlsByAddr map[string]bool) error
}

// authReporter is implemented by a server whose request gate follows live
// accepted authentication state. The migrator uses it for exposure checks
// without installing candidate credential material in the server.
type authReporter interface {
	Authenticated() bool
}

// authIntent is the authentication mode a reloaded config asks one management
// service to serve after final acceptance. Candidate credential material never
// crosses the listener-migration seam.
type authIntent struct {
	authenticated bool
}

// authReloader resolves one service's authIntent from a reloaded config tree.
// It is registered by the boot code that owns that service's flag, environment,
// and config precedence, so the precedence has exactly one implementation.
//
// ok reports whether the reloaded config describes the service at all. A false
// ok with a nil error means the config is silent, and the service keeps the
// authentication it is serving: removing a config block must never strip the
// credentials off a server that is still listening. A non-nil error means the
// authentication could not be determined, and the reload fails closed.
type authReloader func(tree *zeconfig.Tree) (intent authIntent, ok bool, err error)

// serviceChange describes a single service's listener migration.
type serviceChange struct {
	name    string
	server  Reconfigurable
	oldAddr []vrfnet.Endpoint
	newAddr []vrfnet.Endpoint
	add     []vrfnet.Endpoint
	remove  []vrfnet.Endpoint
	// tree is the config that asks for newAddr. A refusal names the entry of it.
	tree *zeconfig.Tree
}

// endpointTexts answers the operator text of each endpoint, which a log line
// shows. The text of an endpoint in the default network instance is its address.
func endpointTexts(endpoints []vrfnet.Endpoint) []string {
	if len(endpoints) == 0 {
		return nil
	}
	texts := make([]string, 0, len(endpoints))
	for _, endpoint := range endpoints {
		texts = append(texts, endpoint.String())
	}
	return texts
}

// storePresence is whether the daemon runs with the database store, as the
// listener migrator knows it.
type storePresence uint8

const (
	// storeUnspecified: nobody told the migrator. Only a migrator built outside
	// the daemon's start path is in this state.
	storeUnspecified storePresence = iota
	storePresent
	storeAbsent
)

// listenerMigrator coordinates listener reconfiguration across services on
// config reload. It detects cross-service address conflicts and sequences
// migrations to minimize downtime.
type listenerMigrator struct {
	web    Reconfigurable
	webTLS tlsUpdatable
	lg     Reconfigurable
	// lgTransport is the running looking glass as the holder of its listeners'
	// protocols and certificate. It is set whenever a looking glass runs,
	// whatever it serves: a reload can switch a listener between HTTP and
	// HTTPS. Nil while no looking glass runs.
	lgTransport lgTransportUpdatable
	// lgNextHopRanges is the running looking glass as the holder of the named
	// next-hop ranges. Nil while no looking glass runs.
	lgNextHopRanges nextHopRangesUpdatable
	// lgAuthRunning and lgAuthBase record the immutable boot auth-mode and
	// secret of a running looking glass so checkLGAuthReload refuses changes
	// before candidate PKI load and plugin apply (AC-12).
	lgAuthRunning bool
	lgAuthBase    zeconfig.LGListenConfig
	// gnmiRunning and gnmiAuthBase record the immutable boot auth-mode, secret,
	// and TLS file paths of a running gNMI server using only zeconfig types so
	// always-on hub code never imports internal/component/gnmi.
	gnmiRunning  bool
	gnmiAuthBase zeconfig.GNMIListenConfig
	// daemonStore is whether the daemon runs with the database store, told once
	// at start (setDaemonStore). The reload gate reads it to judge the
	// looking-glass entries of a config while no looking glass runs, which is
	// the state a start leaves when it could serve none of them.
	daemonStore storePresence
	mcp         Reconfigurable
	rest        Reconfigurable
	grpc        Reconfigurable
	logger      *slog.Logger

	// ssh is set from hub Stage 2 management startup (setupHubManagement), which runs
	// during plugin startup on another goroutine than the reload workers, so
	// it is guarded by sshMu. Read it through sshHandle.
	sshMu sync.Mutex
	ssh   Reconfigurable

	// managed is the hub's managed-config server, published once startup opens
	// it and cleared before Stop. Reload prepares against it at the certificate
	// gate and applies after candidate promotion.
	managed atomic.Pointer[managedhub.ManagedServer]

	// authAtBoot records, per service name, whether the boot guard
	// (mgmt_guard.go) classified that surface as gating every request. It is
	// the reload guard's source for a service whose authentication is fixed at
	// construction. A service absent from the map is one the boot guard never
	// classified -- the looking glass, an intentionally public surface -- and
	// the reload guard leaves it alone exactly as the boot guard does.
	//
	// A service that implements authReporter answers from its live accepted
	// request gate. Other services keep the boot classification.
	authAtBoot map[string]bool

	authReporters map[string]authReporter

	// authReloaders resolves each service's configured authentication from a
	// reloaded config tree.
	authReloaders map[string]authReloader

	// Source-access live swap handles and listener-migration handles for
	// build-tag-gated services (gNMI, Prometheus), plus the plugin hub acceptor
	// and the active compiled policy bundle for rollback.
	gnmi               sourceAccessUpdatable
	gnmiReconf         Reconfigurable
	prometheus         sourceAccessUpdatable
	promReconf         Reconfigurable
	pluginHub          pluginHubSourceAccessTarget
	sshExcluded        bool
	sourceAccessMu     sync.Mutex
	activeSourceAccess *hubSourceAccessPolicies

	// resolveInputs holds the boot CLI flags and ephemeral SSH address used by
	// resolveServiceListeners on every reload. noticeOut receives operator
	// notices when a commit closes a listener (defaults to os.Stderr).
	resolveInputs listenerResolveInputs
	noticeOut     io.Writer
}

// setResolveInputs records the boot CLI flags used to resolve listeners on reload.
func (m *listenerMigrator) setResolveInputs(in listenerResolveInputs) {
	m.sourceAccessMu.Lock()
	in.EphemeralSSHAddr = m.resolveInputs.EphemeralSSHAddr
	m.resolveInputs = in
	m.sourceAccessMu.Unlock()
	setLockoutResolveInputs(in)
}

// setEphemeralSSHAddr records the bound address of an ephemeral SSH server so
// reloads keep that listener open while no SSH block is configured.
func (m *listenerMigrator) setEphemeralSSHAddr(addr string) {
	m.sourceAccessMu.Lock()
	m.resolveInputs.EphemeralSSHAddr = addr
	m.sourceAccessMu.Unlock()
	setLockoutEphemeralSSHAddr(addr)
}

func (m *listenerMigrator) resolveInputsForReload() listenerResolveInputs {
	m.sourceAccessMu.Lock()
	in := m.resolveInputs
	m.sourceAccessMu.Unlock()
	if in.Logger == nil {
		in.Logger = m.log()
	}
	return in
}

func (m *listenerMigrator) noticeWriter() io.Writer {
	if m.noticeOut != nil {
		return m.noticeOut
	}
	return os.Stderr
}

func (m *listenerMigrator) reportClosedListeners(service string, removed []vrfnet.Endpoint) {
	for _, ep := range removed {
		addr := ep.String()
		m.log().Info("closed listener", "service", service, "listener", addr)
		var line textbuf.Buffer
		line.Str("closed ").Str(service).Str(" listener ").Str(addr).Byte('\n')
		_, _ = m.noticeWriter().Write(line.Bytes()) //nolint:errcheck // best-effort operator notice
	}
}

// setManaged publishes the hub's managed-config server for live reloads.
func (m *listenerMigrator) setManaged(srv *managedhub.ManagedServer) {
	m.managed.Store(srv)
}

// managedServer returns the hub's running managed-config server, or nil.
func (m *listenerMigrator) managedServer() *managedhub.ManagedServer {
	return m.managed.Load()
}

// setGNMI records the running gNMI server handle for live source-access swaps
// and listener migration.
func (m *listenerMigrator) setGNMI(srv gnmiServer) {
	u, _ := srv.(sourceAccessUpdatable)
	r, _ := srv.(Reconfigurable)
	m.sourceAccessMu.Lock()
	m.gnmi = u
	m.gnmiReconf = r
	m.sourceAccessMu.Unlock()
}

// setGNMIReconfigurable records a Reconfigurable gNMI server directly (used by
// tests that do not construct a full gnmiServer).
func (m *listenerMigrator) setGNMIReconfigurable(r Reconfigurable) {
	u, _ := r.(sourceAccessUpdatable)
	m.sourceAccessMu.Lock()
	m.gnmiReconf = r
	if u != nil {
		m.gnmi = u
	}
	m.sourceAccessMu.Unlock()
}

func (m *listenerMigrator) gnmiHandle() Reconfigurable {
	m.sourceAccessMu.Lock()
	defer m.sourceAccessMu.Unlock()
	return m.gnmiReconf
}

// setPrometheus records the running Prometheus exporter closer for live
// source-access swaps and listener migration.
func (m *listenerMigrator) setPrometheus(closer any) {
	u, _ := closer.(sourceAccessUpdatable)
	r, _ := closer.(Reconfigurable)
	m.sourceAccessMu.Lock()
	m.prometheus = u
	m.promReconf = r
	m.sourceAccessMu.Unlock()
}

func (m *listenerMigrator) prometheusHandle() Reconfigurable {
	m.sourceAccessMu.Lock()
	r := m.promReconf
	m.sourceAccessMu.Unlock()
	if r != nil {
		return r
	}
	return activeTelemetryReconfigurable()
}

// setPluginHub records the plugin manager that owns the hub plugin acceptor so
// reloads rebuild and swap its source access policy without rebinding.
func (m *listenerMigrator) setPluginHub(target pluginHubSourceAccessTarget) {
	m.sourceAccessMu.Lock()
	m.pluginHub = target
	m.sourceAccessMu.Unlock()
}

// setSSHExcluded records whether LoadConfigForStart dropped environment/ssh so
// the BGP infrastructure hook keeps SSH (and ze.ssh.ephemeral) down.
func (m *listenerMigrator) setSSHExcluded(excluded bool) {
	m.sourceAccessMu.Lock()
	m.sshExcluded = excluded
	m.sourceAccessMu.Unlock()
}

func (m *listenerMigrator) isSSHExcluded() bool {
	m.sourceAccessMu.Lock()
	defer m.sourceAccessMu.Unlock()
	return m.sshExcluded
}

// setActiveSourceAccess records the initial compiled source access policies
// active at daemon start so a rolled-back reload can restore them.
func (m *listenerMigrator) setActiveSourceAccess(policies *hubSourceAccessPolicies) {
	m.sourceAccessMu.Lock()
	m.activeSourceAccess = policies
	m.sourceAccessMu.Unlock()
}

// pluginHubListenHost returns the plugin acceptor listen host for rebuilding
// the hub acceptor policy on reload.
func (m *listenerMigrator) pluginHubListenHost() string {
	m.sourceAccessMu.Lock()
	target := m.pluginHub
	m.sourceAccessMu.Unlock()
	// refuse-by-default: guards buildHubSourceAccessPolicies -- an unset hub target yields no extra listen-host exception beyond 127.0.0.1/32 and ::1/128
	if target == nil {
		return ""
	}
	return target.SourceAccessListenHost()
}

// stageSourceAccessForMigration installs the composed (prior AND candidate)
// policies across running management surfaces before listener migration so
// listeners never briefly open beyond the intersection of old and new lists,
// and returns a restore function that reverts to prior on reload failure.
func (m *listenerMigrator) stageSourceAccessForMigration(candidate *hubSourceAccessPolicies) func() {
	return m.stageSourceAccessForMigrationMode(candidate, false)
}

// stageSourceAccessForMigrationExcludingSSH stages source-access policies for
// every non-SSH surface when SSH was already migrated at the Zone 2 -> 3
// management boundary.
func (m *listenerMigrator) stageSourceAccessForMigrationExcludingSSH(candidate *hubSourceAccessPolicies) func() {
	return m.stageSourceAccessForMigrationMode(candidate, true)
}

func (m *listenerMigrator) stageSourceAccessForMigrationMode(candidate *hubSourceAccessPolicies, excludeSSH bool) func() {
	if candidate == nil {
		return func() {}
	}
	m.sourceAccessMu.Lock()
	prior := m.activeSourceAccess
	m.sourceAccessMu.Unlock()
	composed := composeHubSourceAccessPolicies(prior, candidate)
	m.installSourceAccessPoliciesMode(composed, excludeSSH)
	return func() {
		if prior != nil {
			m.installSourceAccessPoliciesMode(prior, excludeSSH)
		}
	}
}

// activeSSHSourceAccess returns the currently active SSH source-access policy.
func (m *listenerMigrator) activeSSHSourceAccess() *sourceaccess.Policy {
	m.sourceAccessMu.Lock()
	defer m.sourceAccessMu.Unlock()
	if m.activeSourceAccess == nil {
		return nil
	}
	return m.activeSourceAccess.ssh
}

// sshSourceAccessChanged reports whether candidate's SSH allow/deny policy
// differs from the active SSH policy.
func (m *listenerMigrator) sshSourceAccessChanged(candidate *sourceaccess.Policy) bool {
	if candidate == nil {
		return false
	}
	return !sourceAccessPolicyEqual(m.activeSSHSourceAccess(), candidate)
}

func sourceAccessPolicyEqual(a, b *sourceaccess.Policy) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil {
		return false
	}
	if b == nil {
		return false
	}
	ra, oka := a.Regions()
	rb, okb := b.Regions()
	if oka != okb {
		return false
	}
	return reflect.DeepEqual(ra, rb)
}

// applySourceAccess commits candidate source access policies atomically to
// every running surface without rebinding or closing established sessions.
func (m *listenerMigrator) applySourceAccess(candidate *hubSourceAccessPolicies) {
	if candidate == nil {
		return
	}
	m.sourceAccessMu.Lock()
	m.activeSourceAccess = candidate
	m.sourceAccessMu.Unlock()
	m.installSourceAccessPoliciesMode(candidate, false)
}

func (m *listenerMigrator) installSourceAccessPoliciesMode(policies *hubSourceAccessPolicies, excludeSSH bool) {
	if policies == nil {
		return
	}
	if !excludeSSH {
		applySourceAccessPolicy(m.sshHandle(), policies.ssh)
	}
	applySourceAccessPolicy(m.web, policies.web)
	applySourceAccessPolicy(m.rest, policies.rest)
	applySourceAccessPolicy(m.grpc, policies.grpc)
	applySourceAccessPolicy(m.mcp, policies.mcp)
	applySourceAccessPolicy(m.lg, policies.lg)

	m.sourceAccessMu.Lock()
	gnmiTarget := m.gnmi
	promTarget := m.prometheus
	pluginTarget := m.pluginHub
	m.sourceAccessMu.Unlock()

	if gnmiTarget != nil && policies.gnmi != nil {
		gnmiTarget.SetSourceAccess(policies.gnmi)
	}
	if promTarget == nil {
		promTarget = activeTelemetrySourceAccess()
	}
	if promTarget != nil && policies.prometheus != nil {
		promTarget.SetSourceAccess(policies.prometheus)
	}
	if pluginTarget != nil && policies.pluginHub != nil {
		pluginTarget.SetSourceAccess(policies.pluginHub)
	}
	if managedSrv := m.managedServer(); managedSrv != nil && policies.managed != nil {
		managedSrv.SetSourceAccess(policies.managed)
	}
}

func applySourceAccessPolicy(target any, policy *sourceaccess.Policy) {
	if target == nil {
		return
	}
	if policy == nil {
		return
	}
	if updatable, ok := target.(sourceAccessUpdatable); ok {
		updatable.SetSourceAccess(policy)
	}
}

// markAuthenticated records that the boot guard classified the named service as
// gating every request. Recording the positive matters as much as the negative:
// a service the reload guard has no record for is outside the guard's scope,
// not inside it and authenticated.
func (m *listenerMigrator) markAuthenticated(name string) { m.markAuth(name, true) }

// markUnauthenticated records that the named service was built without
// authentication, so reloadListeners refuses any migration that would move it
// to a non-loopback address (AC-7 of the management-listener guard).
func (m *listenerMigrator) markUnauthenticated(name string) { m.markAuth(name, false) }

func (m *listenerMigrator) markAuth(name string, authenticated bool) {
	if m.authAtBoot == nil {
		m.authAtBoot = make(map[string]bool)
	}
	m.authAtBoot[name] = authenticated
}

// hasService reports whether a server handle was built for the named surface.
// It is what resolveAuthIntents asks before resolving one: a surface with no
// handle is a server the daemon never started, and producing an intent for it
// makes checkAuthRebuildable refuse a whole reload over a config edit no
// running server has to follow.
func (m *listenerMigrator) hasService(name string) bool {
	switch name {
	case svcWeb:
		return m.web != nil
	case svcLG:
		return m.lg != nil
	case svcMCP:
		return m.mcp != nil
	case svcREST:
		return m.rest != nil
	case svcGRPC:
		return m.grpc != nil
	case svcSSH:
		return m.sshHandle() != nil
	case svcGNMI:
		return m.gnmiHandle() != nil
	case svcPrometheus:
		return m.prometheusHandle() != nil
	default:
		return false
	}
}

// setAuthReloader registers how the named service's configured authentication
// is resolved from a reloaded config tree.
func (m *listenerMigrator) setAuthReloader(name string, r authReloader) {
	if m.authReloaders == nil {
		m.authReloaders = make(map[string]authReloader)
	}
	m.authReloaders[name] = r
}

// registerAuthReporter records a server whose live request gate can report its
// current accepted authentication mode.
func (m *listenerMigrator) registerAuthReporter(name string, srv Reconfigurable) {
	reporter, ok := srv.(authReporter)
	if !ok {
		delete(m.authReporters, name)
		return
	}
	if m.authReporters == nil {
		m.authReporters = make(map[string]authReporter)
	}
	m.authReporters[name] = reporter
}

// runningAuth reports whether the named service gates every request right now,
// and whether the guard has any record of it. A server that can rebuild its
// authentication is asked directly; every other service answers from the boot
// guard's record.
//
// A false known means the service is outside the exposure guard's scope, not
// that it is unauthenticated. The looking glass is the case: it is an
// intentionally public surface that the boot guard never declares, and the
// reload guard must not start refusing its migrations.
func (m *listenerMigrator) runningAuth(name string) (authenticated, known bool) {
	if reporter, ok := m.authReporters[name]; ok && reporter != nil {
		return reporter.Authenticated(), true
	}
	v, ok := m.authAtBoot[name]
	return v, ok
}

// newListenerMigrator creates a migrator with no services attached. Each service
// registers itself later through its setter method as it starts.
//
// It takes no web argument on purpose. Each setter both assigns the reference
// and registers any live authentication reporter.
func newListenerMigrator() *listenerMigrator {
	return &listenerMigrator{
		logger: slogutil.Logger("daemon.reload"),
	}
}

// log returns the migrator's logger, falling back to the subsystem logger when
// the field is unset.
//
// The zero-value migrator is reachable: tests build &listenerMigrator{} directly
// rather than through newListenerMigrator, and every logging path here used to
// be one no such test entered. A nil *slog.Logger panics on first use, so a log
// line added to a path a test DOES enter turns a diagnostic into a crash. The
// fallback makes the zero value say the same thing as the constructed one
// instead of being a different object that happens to work until it is logged
// at (ai/rules/principles.md).
func (m *listenerMigrator) log() *slog.Logger {
	if m.logger == nil {
		return slogutil.Logger("daemon.reload")
	}
	return m.logger
}

// setWeb updates the web server reference.
func (m *listenerMigrator) setWeb(web Reconfigurable) {
	m.web = web
	m.registerAuthReporter(svcWeb, web)
}

// setWebTLS updates the web server's certificate-rotation reference. Takes
// tlsUpdatable (not *web.WebServer) so always-on code never imports the web
// package, the same reason setLG takes Reconfigurable.
func (m *listenerMigrator) setWebTLS(s tlsUpdatable) { m.webTLS = s }

// updateWebCertificate resolves the certificate the reloaded config describes
// for the web server and installs it on the running server, without rebinding
// its listeners. Called on reload AFTER the new store is installed, so a commit
// that rotates the certificate's material takes effect on the next handshake
// (AC-9).
//
// The certificate is the one a restart with the same config would serve:
// listenerTLSMaterial decides it, as it does at start. A set certName installs
// the named chain. An empty certName installs the self-signed pair, so a commit
// that removes environment.web.certificate stops the listener presenting the
// chain the config dropped. A name that does not resolve is an ERROR that fails
// the reload, never a silent downgrade to the self-signed certificate (R-5).
//
// With no handle no web server is running, and there is nothing to install.
func (m *listenerMigrator) updateWebCertificate(certName string) error {
	var endpoints []vrfnet.Endpoint
	if m.web != nil {
		endpoints = m.web.Addresses()
	}
	return m.updateWebCertificateForEndpoints(certName, endpoints)
}

func (m *listenerMigrator) updateWebCertificateForEndpoints(certName string, endpoints []vrfnet.Endpoint) error {
	if m.webTLS == nil {
		return nil
	}
	return installListenerCertificates(m.webTLS, "web", certName, endpoints)
}

// installListenerCertificate resolves certName through listenerTLSMaterial
// against the listener's own self-signed source and installs the result on that
// listener. Unresolvable material installs nothing: the listener keeps what it
// was serving and the error fails the reload. surface names the listener in
// that error.
func installListenerCertificate(listener tlsUpdatable, surface, certName string) error {
	certStore, listenAddr := listener.selfSignedSource()
	certPEM, keyPEM, err := listenerTLSMaterial(certName, certStore, listenAddr)
	if err != nil {
		return listenerCertificateError(surface, certName, err)
	}
	if err := listener.UpdateTLSCertificate(certPEM, keyPEM); err != nil {
		return listenerCertificateError(surface, certName, err)
	}
	return nil
}

// installListenerCertificates resolves TLS material across endpoints (using
// per-instance self-signed stores when listener implements instanceTLSUpdatable
// and no named certificate is configured) and installs it without rebinding.
func installListenerCertificates(listener tlsUpdatable, surface, certName string, endpoints []vrfnet.Endpoint) error {
	inst, supportsInstances := listener.(instanceTLSUpdatable)
	if !supportsInstances {
		return installListenerCertificate(listener, surface, certName)
	}
	_, fallbackHint := listener.selfSignedSource()
	mat, err := listenerInstanceTLSMaterial(certName, inst.selfSignedStoreFor, endpoints, fallbackHint)
	if err != nil {
		return listenerCertificateError(surface, certName, err)
	}
	if mat.byInstance != nil {
		if err := inst.UpdateInstanceTLSCertificates(mat.defaultPair.CertPEM, mat.defaultPair.KeyPEM, mat.byInstance); err != nil {
			return listenerCertificateError(surface, certName, err)
		}
		return nil
	}
	if err := listener.UpdateTLSCertificate(mat.defaultPair.CertPEM, mat.defaultPair.KeyPEM); err != nil {
		return listenerCertificateError(surface, certName, err)
	}
	return nil
}

// listenerCertificateError names the listener and the certificate a failed
// install was for. An empty name is the self-signed certificate, which has no
// name an operator could recognize.
func listenerCertificateError(surface, certName string, err error) error {
	if certName == "" {
		return fmt.Errorf("%s tls self-signed certificate: %w", surface, err)
	}
	return fmt.Errorf("%s tls certificate %q: %w", surface, certName, err)
}

// setLG updates the looking glass server reference.
// The looking glass is deliberately NOT registered in authReporters or
// classified by checkServiceExposure: `auth-mode open` may migrate to another
// public address on reload, while immutable auth settings are guarded by
// checkLGAuthReload and credential-mode TLS exposure by checkLGTransport.
func (m *listenerMigrator) setLG(s Reconfigurable) {
	m.lg = s
}

// setLGAuthBase records the running looking glass's immutable boot auth-mode
// and secret for checkLGAuthReload (AC-12).
func (m *listenerMigrator) setLGAuthBase(authMode, secret string) {
	m.lgAuthRunning = true
	m.lgAuthBase = zeconfig.LGListenConfig{
		AuthMode: authMode,
		Secret:   secret,
	}
}

// setGNMIAuthBase records the running gNMI server's immutable boot settings
// for checkGNMIAuthReload (AC-12), using only always-on zeconfig types.
// Toggling `enabled` is applied live by listenerMigrator (AC-24), so the
// trailing boot-enabled arguments are ignored.
func (m *listenerMigrator) setGNMIAuthBase(cfg zeconfig.GNMIListenConfig, _, _ bool) {
	m.gnmiRunning = true
	m.gnmiAuthBase = zeconfig.GNMIListenConfig{
		AuthMode: cfg.EffectiveAuthMode(),
		Secret:   cfg.Secret,
		TLS:      cfg.TLS,
	}
}

// setLGTransport updates the looking glass's protocol and certificate
// reference. Takes lgTransportUpdatable (not *lg.LGServer) so always-on code
// never imports the lg package, the same reason setLG takes Reconfigurable.
func (m *listenerMigrator) setLGTransport(s lgTransportUpdatable) { m.lgTransport = s }

// setLGNextHopRanges updates the looking glass's named-range reference. Takes
// nextHopRangesUpdatable (not *lg.LGServer) for the reason setLGTransport takes
// lgTransportUpdatable.
func (m *listenerMigrator) setLGNextHopRanges(s nextHopRangesUpdatable) { m.lgNextHopRanges = s }

// updateLGNextHopRanges hands the named next-hop ranges of the reloaded config
// to the running looking glass, which replaces its list whole: a page read
// after this call shows the new names, on the listener that was already
// serving. Callers MUST pass what zeconfig.ExtractLGNextHopRanges answered for
// the reloaded tree; nil clears the list, which is what a config that names no
// range asks for.
//
// With no handle no looking glass is running, so no page shows a name and
// there is nothing to replace. That is not a setting dropped in silence: a
// looking glass that starts later reads the same list at its start.
//
// restore puts back the list this call replaced. It is never nil when err is
// nil, and the reload calls it when a later step fails, so a reload that is
// rolled back leaves the names of the configuration that stays in force.
func (m *listenerMigrator) updateLGNextHopRanges(ranges map[netip.Prefix]string) (restore func(), err error) {
	if m.lgNextHopRanges == nil {
		return func() {}, nil
	}
	restore, err = m.lgNextHopRanges.UpdateNextHopRanges(ranges)
	if err != nil {
		return nil, fmt.Errorf("looking glass next-hop ranges: %w", err)
	}
	return restore, nil
}

// setDaemonStore records whether the daemon runs with the database store. The
// start path MUST call it once, before the first reload.
func (m *listenerMigrator) setDaemonStore(hasStore bool) {
	m.daemonStore = storeAbsent
	if hasStore {
		m.daemonStore = storePresent
	}
}

// checkLGTransport refuses a config whose looking-glass entries this daemon
// cannot all serve, before the reload applies anything: a server entry whose
// operator wrote `tls true` on a daemon with no certificate to present there.
// A start leaves such an entry down and serves the others (service_lg.go); a
// reload is refused, and the running listeners keep what they serve. Both read
// planLGEndpoints, so they name the same entry with the same words.
//
// The store is the running looking glass's own when one runs. When none runs,
// which is also what a start leaves when it could serve no entry, it is the
// daemon's (setDaemonStore), so a reload of the config that start could not
// serve is still refused. A migrator nobody told about the store has no
// looking glass to judge for, and refuses nothing.
func (m *listenerMigrator) checkLGTransport(cfg lgListenerConfig) error {
	return m.checkLGTransportWithCertProblem(cfg, nil)
}

func (m *listenerMigrator) checkLGTransportWithCertProblem(cfg lgListenerConfig, certProblem error) error {
	hasStore := false
	switch {
	case m.lgTransport != nil:
		certStore, _ := m.lgTransport.selfSignedSource()
		hasStore = certStore != nil
	case m.daemonStore == storePresent:
		hasStore = true
	case m.daemonStore == storeAbsent:
	case m.daemonStore == storeUnspecified:
		return nil
	}
	_, err := planLGTransports(cfg.authMode, cfg.listeners, cfg.certName, certProblem, hasStore)
	return err
}

// updateLGTransport makes the running looking glass serve what the reloaded
// config describes, without rebinding a listener: the certificate its TLS
// listeners present, and HTTPS or HTTP on each address. Called on reload AFTER
// the new store is installed and BEFORE the listeners move, so a commit that
// rotates the certificate's material takes effect on the next handshake (AC-6),
// a commit that changes one entry's protocol takes effect on that listener's
// next connection, and an address the commit adds is bound with its own
// protocol: the looking glass records the protocol of an address it has not
// bound yet, and refuses to bind one it has no record for.
//
// It reads its OWN handle and its OWN name. The web listener and the looking
// glass hold separate certificates, and one migrator carries both, so a method
// that shared either would serve one listener's identity on the other (R-1).
//
// The result is the one a restart with the same config would give:
// planLGEndpoints decides each listener's protocol, as it does at start, and
// listenerTLSMaterial decides the certificate. So an entry that left tls unset
// moves to HTTP, with a warning, when a commit drops the certificate name on a
// daemon without a store, and moves back to HTTPS when a commit names one. A
// name that does not resolve is an ERROR that fails the reload, never a silent
// downgrade to the self-signed certificate (R-5), and so is an entry that
// cannot be served: a reloaded config is served whole or refused.
//
// With no handle no looking glass is running, and there is nothing to change.
func (m *listenerMigrator) updateLGTransport(cfg lgListenerConfig) error {
	if m.lgTransport == nil {
		return nil
	}
	certStore, _ := m.lgTransport.selfSignedSource()
	plan, err := planLGTransports(cfg.authMode, cfg.listeners, cfg.certName, lgCertificateProblem(cfg.certName), certStore != nil)
	if err != nil {
		return err
	}
	return m.applyLGPlan(plan, cfg.certName)
}

// restoreLGTransport returns the running looking glass to what the running
// config describes, after a reload that was rolled back. The caller MUST have
// put the running pki store back first, and calls it before it moves the
// listeners back.
//
// It differs from updateLGTransport in one way: the running config is the one
// the daemon started with, so it may hold entries that start left down. Those
// stay down, and the entries that serve take their protocol and certificate
// back. Refusing here, as a reload of that config is refused, would fail every
// rollback on a daemon that started with one such entry.
//
// With no handle no looking glass is running, and there is nothing to restore.
func (m *listenerMigrator) restoreLGTransport(cfg lgListenerConfig) error {
	if m.lgTransport == nil {
		return nil
	}
	certStore, _ := m.lgTransport.selfSignedSource()
	plan := planLGEndpoints(cfg.authMode, cfg.listeners, cfg.certName, lgCertificateProblem(cfg.certName), certStore != nil)
	return m.applyLGPlan(plan, cfg.certName)
}

// applyLGPlan installs plan on the running looking glass. The certificate is
// installed first, and only when a listener in plan will present one. A plan
// with no bindings closes the looking glass listeners on migration and installs
// no certificate.
//
// Callers MUST hold a looking-glass handle (m.lgTransport is not nil).
func (m *listenerMigrator) applyLGPlan(plan lgTransportPlan, certName string) error {
	if plan.servesTLS() {
		tlsEndpoints := make([]vrfnet.Endpoint, 0, len(plan.bindings))
		for _, binding := range plan.bindings {
			if binding.tls {
				if ep, ok := binding.ep(); ok {
					tlsEndpoints = append(tlsEndpoints, ep)
				}
			}
		}
		if err := installListenerCertificates(m.lgTransport, "looking glass", certName, tlsEndpoints); err != nil {
			return err
		}
	}
	if err := m.lgTransport.UpdateListenerTLS(plan.tlsByAddr()); err != nil {
		return fmt.Errorf("looking glass listener protocol: %w", err)
	}

	for _, addr := range plan.downgraded {
		warning := lgDowngradeWarning(addr)
		m.log().LogAttrs(context.Background(), slog.LevelWarn, warning.Problem(),
			warning.LogAttrs(slog.String("code", codeDoctorLGPlainHTTP), slog.String("address", addr))...)
	}
	return nil
}

// setMCP lives in register_mcp.go, under //go:build ze_mcp. Its only caller is
// that file's registration, so an always-on copy is a method a build without
// ze_mcp can never reach. setWeb and setLG stay here because untagged tests
// call them.

// setREST updates the REST API server reference.
func (m *listenerMigrator) setREST(s Reconfigurable) {
	m.rest = s
	m.registerAuthReporter(svcREST, s)
}

// setGRPC updates the gRPC API server reference.
// setSSH records the running SSH server, so a reload that changes the SSH
// listener list moves it (buildChanges). SSH authenticates every session, so
// the exposure guard has no record for it and never refuses its move: an SSH
// listener on a new address is never served unauthenticated. Safe for
// concurrent use.
func (m *listenerMigrator) setSSH(s Reconfigurable) {
	m.sshMu.Lock()
	m.ssh = s
	m.sshMu.Unlock()
}

// attachSSH records a built SSH server handle when it can move its listeners.
// The gated *zessh.Server always can; a handle that cannot is reported, since
// an SSH listener change would then need a restart.
func (m *listenerMigrator) attachSSH(srv sshServer) {
	r, ok := srv.(Reconfigurable)
	if !ok {
		m.log().Warn("SSH server cannot move its listeners on reload; restart ze to apply an SSH listener change")
		return
	}
	m.setSSH(r)
}

// sshHandle answers the running SSH server, or nil when none was built.
func (m *listenerMigrator) sshHandle() Reconfigurable {
	m.sshMu.Lock()
	defer m.sshMu.Unlock()
	return m.ssh
}

func (m *listenerMigrator) setGRPC(s Reconfigurable) {
	m.grpc = s
	m.registerAuthReporter(svcGRPC, s)
}

func noListenerRestore() error { return nil }

// resolvedAuth pairs a service with the authentication its reloaded config asks
// for.
type resolvedAuth struct {
	name   string
	intent authIntent
}

// hasSSHChange reports whether tree changes the running SSH server's listen
// addresses.
func (m *listenerMigrator) hasSSHChange(tree *zeconfig.Tree) bool {
	if tree == nil {
		return false
	}
	_, ok, err := m.buildSSHChange(tree)
	return err == nil && ok
}

func (m *listenerMigrator) buildSSHChange(tree *zeconfig.Tree) (serviceChange, bool, error) {
	sshSrv := m.sshHandle()
	if sshSrv == nil {
		return serviceChange{}, false, nil
	}
	if tree == nil {
		return serviceChange{}, false, nil
	}
	addrs, err := resolveServiceListeners(svcSSH, tree, m.resolveInputsForReload())
	if err != nil {
		return serviceChange{}, false, err
	}
	sc, changed := m.buildChange(svcSSH, sshSrv, addrs)
	sc.tree = tree
	return sc, changed, nil
}

type closedInstanceService struct {
	name   string
	server Reconfigurable
	closed []vrfnet.Endpoint
}

// closeRemovedInstanceListeners closes management and service listeners bound
// to removed or table-rebound network instances before Zone 2 deletes VRF
// devices and routing tables. Surviving and default-instance listeners remain
// open. The returned undo closure is idempotent and restores the closed
// endpoints (waiting for recreated VRF devices) onto whatever addresses each
// server currently holds.
func (m *listenerMigrator) closeRemovedInstanceListeners(ctx context.Context, removed []string) (func(context.Context) error, error) {
	if m == nil {
		return func(context.Context) error { return nil }, nil
	}
	if len(removed) == 0 {
		return func(context.Context) error { return nil }, nil
	}
	removedSet := make(map[string]bool, len(removed))
	for _, name := range removed {
		if name == "" {
			continue
		}
		if name == networkinstance.DefaultName {
			continue
		}
		removedSet[name] = true
	}
	if len(removedSet) == 0 {
		return func(context.Context) error { return nil }, nil
	}

	var applied []closedInstanceService
	for _, service := range migratedServices {
		server := service.server(m)
		if server == nil {
			continue
		}
		current := server.Addresses()
		var kept []vrfnet.Endpoint
		var closed []vrfnet.Endpoint
		for _, ep := range current {
			scope := ep.Scope()
			if !scope.IsDefault() && removedSet[scope.Name()] {
				closed = append(closed, ep)
				continue
			}
			kept = append(kept, ep)
		}
		if len(closed) == 0 {
			continue
		}
		m.log().Info("closing removed instance listeners", "service", service.name, "addrs", endpointTexts(closed))
		if err := server.Reconfigure(listenContext(ctx), kept); err != nil {
			rbErr := m.restoreClosedInstanceServices(ctx, applied)
			return func(context.Context) error { return nil }, errors.Join(fmt.Errorf("close %s listeners: %w", service.name, err), rbErr)
		}
		m.reportClosedListeners(service.name, closed)
		applied = append(applied, closedInstanceService{
			name:   service.name,
			server: server,
			closed: closed,
		})
	}
	if len(applied) == 0 {
		return func(context.Context) error { return nil }, nil
	}
	return func(rbCtx context.Context) error {
		return m.restoreClosedInstanceServices(rbCtx, applied)
	}, nil
}

func (m *listenerMigrator) restoreClosedInstanceServices(ctx context.Context, applied []closedInstanceService) error {
	if len(applied) == 0 {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var errs []error
	for _, item := range slices.Backward(applied) {
		current := item.server.Addresses()
		seen := make(map[string]bool, len(current)+len(item.closed))
		merged := make([]vrfnet.Endpoint, 0, len(current)+len(item.closed))
		for _, ep := range current {
			key := ep.String()
			if seen[key] {
				continue
			}
			seen[key] = true
			merged = append(merged, ep)
		}
		added := 0
		for _, ep := range item.closed {
			key := ep.String()
			if seen[key] {
				continue
			}
			seen[key] = true
			merged = append(merged, ep)
			added++
		}
		if added == 0 {
			continue
		}
		m.log().Warn("rolling back closed instance listeners", "service", item.name, "addr", endpointTexts(item.closed), "code", pluginserver.CodeDoctorConfigReloadRefused)
		if err := item.server.Reconfigure(vrffollow.WithWait(ctx), merged); err != nil {
			errs = append(errs, fmt.Errorf("rollback %s closed listeners: %w", item.name, err))
		}
	}
	return errors.Join(errs...)
}

// reloadSSHListener migrates ONLY the SSH listener at the Zone 2 -> 3
// management boundary, returning an undo closure that restores the prior SSH
// listen addresses on rollback.
func (m *listenerMigrator) reloadSSHListener(ctx context.Context, tree *zeconfig.Tree) (func(context.Context) error, error) {
	sc, ok, err := m.buildSSHChange(tree)
	if err != nil {
		return func(context.Context) error { return nil }, err
	}
	// refuse-by-default: guards runReloadContext -- no SSH address diff means the existing SSH listener remains untouched
	if !ok {
		return func(context.Context) error { return nil }, nil
	}
	m.log().Info("reconfiguring listeners", "service", svcSSH, "add", endpointTexts(sc.add), "remove", endpointTexts(sc.remove))
	if err := sc.server.Reconfigure(listenContext(ctx), sc.newAddr); err != nil {
		return func(context.Context) error { return nil }, fmt.Errorf("reconfigure %s: %w", svcSSH, nameRefusedEntry(&sc, err))
	}
	m.reportClosedListeners(svcSSH, sc.remove)
	return func(rbCtx context.Context) error {
		m.log().Warn("rolling back listener migration", "service", svcSSH, "addr", endpointTexts(sc.oldAddr))
		// A listener that waited before the reload has no device now either.
		if err := sc.server.Reconfigure(vrffollow.WithWait(rbCtx), sc.oldAddr); err != nil {
			return fmt.Errorf("rollback %s: %w", svcSSH, err)
		}
		return nil
	}, nil
}

// reloadListeners validates candidate authentication modes, re-runs the
// exposure guard over the final (address, mode) pair, refuses an MCP block a
// commit would refuse (checkMCPWrittenExposure), and migrates listeners.
// It returns an undo for every listener that may still be on its candidate
// address. This includes a failed migration whose internal rollback was
// incomplete, so the reload transaction can retry restoration before making
// accepted credentials visible again.
func (m *listenerMigrator) reloadListeners(ctx context.Context, tree *zeconfig.Tree) (func() error, error) {
	return m.reloadListenersMode(ctx, tree, false)
}

// reloadListenersExcludingSSH migrates every non-SSH listener when SSH was
// already migrated at the Zone 2 -> 3 management boundary.
func (m *listenerMigrator) reloadListenersExcludingSSH(ctx context.Context, tree *zeconfig.Tree) (func() error, error) {
	return m.reloadListenersMode(ctx, tree, true)
}

func (m *listenerMigrator) reloadListenersMode(ctx context.Context, tree *zeconfig.Tree, excludeSSH bool) (func() error, error) {
	changes, err := m.buildChanges(tree)
	if err != nil {
		return noListenerRestore, err
	}
	if excludeSSH {
		changes = slices.DeleteFunc(changes, func(sc serviceChange) bool { return sc.name == svcSSH })
	}
	intents, err := m.resolveAuthIntents(tree)
	if err != nil {
		return noListenerRestore, err
	}
	if err := m.checkAuthRebuildable(intents); err != nil {
		return noListenerRestore, err
	}
	if err := m.checkReloadExposure(changes, intents); err != nil {
		return noListenerRestore, err
	}
	if err := m.checkMCPWrittenExposure(ctx, tree); err != nil {
		return noListenerRestore, err
	}
	if len(changes) == 0 {
		return noListenerRestore, nil
	}
	return m.migrateListeners(ctx, changes)
}

// resolveAuthIntents asks each registered reloader what the reloaded config
// wants, in a stable order, and reads nothing into the running servers.
//
// A service with no running handle, and a service the exposure guard never
// classified, are both skipped, and their reloaders are never CALLED. That is
// the load-bearing half: registerMgmtAuthReloaders registers web, mcp, rest and
// grpc unconditionally, so on a binary built without one of them a reloader
// that fails because the live API users cannot be resolved would fail every
// reload over a service that is not in the binary. Skipping the CHECK alone
// would not prevent that; skipping the call does.
//
// The handle test is also what lets markMgmtAuth classify every surface at boot
// rather than only the built ones. One `api-server` block answers for REST and
// gRPC together, so a config enabling REST alone classifies a gRPC server the
// daemon never started; dropping it here means no intent exists for it and
// checkAuthRebuildable can never refuse a reload over it (AC-5). Doing it here
// rather than in checkAuthRebuildable is what makes the boot ordering
// irrelevant, and the reloader call is skipped as well as the check.
//
// The classification test below reaches no service today, and it is a guard
// rather than dead weight. registerMgmtAuthReloaders registers web, mcp, rest
// and grpc, and markMgmtAuth classifies those same four names, so every name
// this loop visits already has a record. The looking glass never enters the
// loop at all: it gets no reloader, so its absent record is never asked for.
//
// Registering a reloader for a name markMgmtAuth does not classify makes the
// branch live again. It then skips that name, which keeps a surface outside the
// exposure guard's scope from producing an intent checkAuthRebuildable could
// refuse a whole reload over.
func (m *listenerMigrator) resolveAuthIntents(tree *zeconfig.Tree) ([]resolvedAuth, error) {
	names := make([]string, 0, len(m.authReloaders))
	for name := range m.authReloaders {
		names = append(names, name)
	}
	slices.Sort(names)

	out := make([]resolvedAuth, 0, len(names))
	for _, name := range names {
		if !m.hasService(name) {
			continue
		}
		if _, known := m.runningAuth(name); !known {
			continue
		}
		intent, ok, err := m.authReloaders[name](tree)
		if err != nil {
			// The configured authentication could not be determined. Refusing
			// is the only safe answer: treating an unresolved mode as "no
			// authentication" is the permissive no-op a guard must never make
			// (ai/rules/evidence.md).
			return nil, fmt.Errorf("resolve %s authentication: %w", name, err)
		}
		if !ok {
			// The reloaded config does not describe this service. It keeps the
			// authentication it is serving; a deleted config block must not
			// strip the credentials off a server that is still listening.
			continue
		}
		out = append(out, resolvedAuth{name: name, intent: intent})
	}
	return out, nil
}

// checkAuthRebuildable refuses the reload when a service must change its
// authentication and cannot, before anything has been applied.
//
// The refusal has to reach the operator's exit status, not just a log line.
// runReload discards the candidate config on any error and promotes it only on
// success, so returning an error here is what stops `ze config commit`
// reporting success over a web server that is still serving unauthenticated.
//
// Refusing the whole reload is deliberate, and narrower than it looks. The
// alternative -- migrate the other services and report the refusal afterwards
// -- would leave those listeners on addresses the rolled-back config no longer
// describes, and runReload's rollback has no way to move them back.
//
// It tests no handle of its own: resolveAuthIntents produces an intent only for
// a service that has one, so a surface the daemon never built never reaches
// here (AC-5).
func (m *listenerMigrator) checkAuthRebuildable(intents []resolvedAuth) error {
	for _, ra := range intents {
		if reporter, ok := m.authReporters[ra.name]; ok && reporter != nil {
			continue
		}
		running, known := m.runningAuth(ra.name)
		if !known || running == ra.intent.authenticated {
			continue
		}
		return fmt.Errorf("%s cannot change its authentication while running: it is serving %s and the config asks for %s; restart ze to apply it",
			ra.name, authWord(running), authWord(ra.intent.authenticated))
	}
	return nil
}

// authWord names an authentication state for an operator-facing message.
func authWord(authenticated bool) string {
	if authenticated {
		return "authenticated"
	}
	return "unauthenticated"
}

// checkReloadExposure evaluates final addresses against candidate modes. A
// service with no candidate auth intent keeps its running mode, which remains
// load-bearing for fixed-auth services such as web.
func (m *listenerMigrator) checkReloadExposure(changes []serviceChange, intents []resolvedAuth) error {
	candidate := make(map[string]bool, len(intents))
	for _, resolved := range intents {
		candidate[resolved.name] = resolved.intent.authenticated
	}

	checked := make(map[string]bool, len(changes))
	for _, change := range changes {
		authenticated, known := m.runningAuth(change.name)
		if value, ok := candidate[change.name]; ok {
			authenticated, known = value, true
		}
		if err := checkServiceExposure(change.name, change.newAddr, authenticated, known); err != nil {
			return err
		}
		checked[change.name] = true
	}

	for _, resolved := range intents {
		if checked[resolved.name] {
			continue
		}
		if err := checkServiceExposure(resolved.name, m.serviceAddresses(resolved.name),
			resolved.intent.authenticated, true); err != nil {
			return err
		}
	}
	return nil
}

func (m *listenerMigrator) serviceAddresses(name string) []vrfnet.Endpoint {
	switch name {
	case svcWeb:
		return m.web.Addresses()
	case svcMCP:
		return m.mcp.Addresses()
	case svcREST:
		return m.rest.Addresses()
	case svcGRPC:
		return m.grpc.Addresses()
	case svcSSH:
		return m.sshHandle().Addresses()
	case svcGNMI:
		return m.gnmiHandle().Addresses()
	case svcPrometheus:
		return m.prometheusHandle().Addresses()
	default:
		return nil
	}
}

// checkServiceExposure refuses a reload that would leave a running service
// without authentication: on a non-loopback address for every service, and on
// any address for MCP, REST and gRPC, which serve nobody who did not log in. The
// insecure web server alone may keep a loopback listener. A service with zero
// listeners serves nobody and is never refused for missing login (AC-24).
func checkServiceExposure(name string, endpoints []vrfnet.Endpoint, authenticated, known bool) error {
	if len(endpoints) == 0 {
		return nil
	}
	if !known || authenticated {
		return nil
	}
	fix := api.CredentialFix
	switch name {
	case svcWeb:
		fix = "set environment web server <name> ip 127.0.0.1"
	case svcMCP:
		fix = zeconfig.MCPAuthFix
	}
	for _, endpoint := range endpoints {
		if !network.ListenAddrIsLoopback(endpoint.Address()) {
			var problem textbuf.Buffer
			return opererr.New(
				problem.Str(name).Str(" listener ").Quoted(endpoint.String()).
					Str(" cannot serve a non-loopback address without authentication").String(),
				"a non-loopback listener with no login serves anybody who can reach the address",
				fix,
			)
		}
	}
	if name == svcWeb {
		return nil
	}
	return opererr.New(
		"this configuration leaves the running "+name+" server without a credential to check",
		"a management listener serves nobody who did not log in, on 127.0.0.1 and ::1 too",
		fix,
	)
}

// migratedService is one service whose listeners an accepted reload moves to the
// addresses of the new configuration.
type migratedService struct {
	name string
	// block is the config block of the service, as zeconfig.ExcludedBlock
	// names it in ListenerOf.
	block string
	// server answers the running server, or nil when the daemon started none.
	server func(m *listenerMigrator) Reconfigurable
}

// migratedServices is every service a reload moves, in the order it moves them.
// buildChanges moves these and no other, and migratesListenersOf answers from
// the same table, so a service that is not here is one that needs a restart.
var migratedServices = []migratedService{
	{
		name:   svcWeb,
		block:  blockPathWeb,
		server: func(m *listenerMigrator) Reconfigurable { return m.web },
	},
	{
		name:   svcLG,
		block:  blockPathLG,
		server: func(m *listenerMigrator) Reconfigurable { return m.lg },
	},
	{
		name:   svcMCP,
		block:  blockPathMCP,
		server: func(m *listenerMigrator) Reconfigurable { return m.mcp },
	},
	{
		name:   svcREST,
		block:  blockPathREST,
		server: func(m *listenerMigrator) Reconfigurable { return m.rest },
	},
	{
		name:   svcGRPC,
		block:  blockPathGRPC,
		server: func(m *listenerMigrator) Reconfigurable { return m.grpc },
	},
	{
		name:   svcSSH,
		block:  blockPathSSH,
		server: (*listenerMigrator).sshHandle,
	},
	{
		name:   svcGNMI,
		block:  blockPathGNMI,
		server: (*listenerMigrator).gnmiHandle,
	},
	{
		name:   svcPrometheus,
		block:  blockPathPrometheus,
		server: (*listenerMigrator).prometheusHandle,
	},
}

// migratesListenersOf reports whether an accepted reload moves the listeners of
// the service whose config block is block.
func migratesListenersOf(block string) bool {
	return slices.ContainsFunc(migratedServices, func(service migratedService) bool {
		return service.block == block
	})
}

// buildChanges collects the listen-address change set the reloaded tree asks
// for, over migratedServices. Disabling a service or deleting its block yields
// an empty endpoint slice so its listeners close cleanly (AC-24).
func (m *listenerMigrator) buildChanges(tree *zeconfig.Tree) ([]serviceChange, error) {
	in := m.resolveInputsForReload()
	var changes []serviceChange
	for _, service := range migratedServices {
		server := service.server(m)
		if server == nil {
			continue
		}
		addrs, err := resolveServiceListeners(service.name, tree, in)
		if err != nil {
			return nil, err
		}
		if sc, changed := m.buildChange(service.name, server, addrs); changed {
			sc.tree = tree
			changes = append(changes, sc)
		}
	}
	return changes, nil
}

// migrateListeners applies an already-guarded change set. It rolls back every
// listener applied before an in-transaction migration failure. If that
// rollback is incomplete, the returned undo retries the same accepted
// addresses at the outer reload boundary.
func (m *listenerMigrator) migrateListeners(ctx context.Context, changes []serviceChange) (func() error, error) {
	conflicts := detectConflicts(changes)

	ordered := make([]serviceChange, 0, len(changes))
	for i := range changes {
		if !conflicts[changes[i].name] {
			ordered = append(ordered, changes[i])
		}
	}
	for i := range changes {
		if conflicts[changes[i].name] {
			ordered = append(ordered, changes[i])
		}
	}

	var applied []serviceChange
	for i := range ordered {
		change := ordered[i]
		label := change.name
		if conflicts[change.name] {
			label += " (conflicting)"
			m.log().Warn("sequenced listener migration (brief gap expected)",
				"service", change.name,
				"add", endpointTexts(change.add), "remove", endpointTexts(change.remove))
		} else {
			m.log().Info("reconfiguring listeners", "service", change.name,
				"add", endpointTexts(change.add), "remove", endpointTexts(change.remove))
		}
		if err := change.server.Reconfigure(listenContext(ctx), change.newAddr); err != nil {
			err = nameRefusedEntry(&change, err)
			rollbackErr := m.rollbackAppliedListeners(ctx, applied)
			if rollbackErr != nil {
				retryRollback := func() error {
					return m.rollbackAppliedListeners(ctx, applied)
				}
				return retryRollback, withUnwind(fmt.Errorf("reconfigure %s: %w", label, err),
					unwindStep{unwindListenerRollback, rollbackErr})
			}
			return noListenerRestore, fmt.Errorf("reconfigure %s: %w", label, err)
		}
		m.reportClosedListeners(change.name, change.remove)
		applied = append(applied, change)
	}

	return func() error {
		return m.rollbackAppliedListeners(ctx, applied)
	}, nil
}

func (m *listenerMigrator) rollbackAppliedListeners(ctx context.Context, applied []serviceChange) error {
	var rollbackErrs []error
	for _, change := range slices.Backward(applied) {
		m.log().Warn("rolling back listener migration", "service", change.name, "addr", endpointTexts(change.oldAddr), "code", pluginserver.CodeDoctorConfigReloadRefused)
		// A listener that waited before the reload has no device now either.
		if err := change.server.Reconfigure(vrffollow.WithWait(ctx), change.oldAddr); err != nil {
			rollbackErrs = append(rollbackErrs, fmt.Errorf("rollback %s: %w", change.name, err))
		}
	}
	return errors.Join(rollbackErrs...)
}

func (m *listenerMigrator) buildChange(name string, srv Reconfigurable, newAddrs []vrfnet.Endpoint) (serviceChange, bool) {
	oldAddrs := srv.Addresses()
	_, add, remove := listenerDiff(oldAddrs, newAddrs)
	if len(add) == 0 && len(remove) == 0 {
		return serviceChange{}, false
	}
	return serviceChange{
		name:    name,
		server:  srv,
		oldAddr: oldAddrs,
		newAddr: newAddrs,
		add:     add,
		remove:  remove,
	}, true
}

// listenerDiff compares two sets of listeners. One address in two network
// instances is two listeners, so an entry that changes only its instance is one
// to add and one to remove.
func listenerDiff(oldAddrs, newAddrs []vrfnet.Endpoint) (keep, add, remove []vrfnet.Endpoint) {
	oldSet := make(map[vrfnet.Endpoint]struct{}, len(oldAddrs))
	for _, a := range oldAddrs {
		oldSet[a] = struct{}{}
	}
	newSet := make(map[vrfnet.Endpoint]struct{}, len(newAddrs))
	for _, a := range newAddrs {
		newSet[a] = struct{}{}
	}
	for _, a := range newAddrs {
		if _, exists := oldSet[a]; exists {
			keep = append(keep, a)
		} else {
			add = append(add, a)
		}
	}
	for _, a := range oldAddrs {
		if _, exists := newSet[a]; !exists {
			remove = append(remove, a)
		}
	}
	return keep, add, remove
}

func apiListenToAddrs(configs []zeconfig.APIListenConfig) []string {
	out := make([]string, 0, len(configs))
	for _, c := range configs {
		out = append(out, c.Listen())
	}
	return out
}

// detectConflicts returns a set of service names that have address conflicts
// with other services. A conflict occurs when an address in one service's
// "remove" set appears in another service's "add" set, in the same network
// instance: the sockets of two instances never exclude each other.
func detectConflicts(changes []serviceChange) map[string]bool {
	addSets := make(map[string]map[vrfnet.Endpoint]bool, len(changes))
	for _, c := range changes {
		s := make(map[vrfnet.Endpoint]bool, len(c.add))
		for _, a := range c.add {
			s[a] = true
		}
		addSets[c.name] = s
	}

	conflicted := make(map[string]bool)
	for _, c := range changes {
		for _, removed := range c.remove {
			for otherName, otherAdd := range addSets {
				if otherName == c.name {
					continue
				}
				if otherAdd[removed] {
					conflicted[c.name] = true
					conflicted[otherName] = true
				}
			}
		}
	}
	return conflicted
}
