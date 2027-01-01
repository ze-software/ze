// Design: docs/architecture/hub-architecture.md -- Host-level system config application
// Design: docs/architecture/resolve.md -- hub DNS resolver wiring and reload
// Design: docs/architecture/diagnostics/production-diagnostics.md -- background drift monitor interval and metrics
// Related: main.go -- orchestration, main_servers.go -- server setup

package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/archive"
	archivecmd "github.com/ze-software/ze/internal/component/config/archive/cmd"
	configstorage "github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/config/system"
	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/component/host/trend"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/component/resolve"
	"github.com/ze-software/ze/internal/component/resolve/cymru"
	resolveDNS "github.com/ze-software/ze/internal/component/resolve/dns"
	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/component/resolve/peeringdb"
	zestorage "github.com/ze-software/ze/internal/component/storage"
	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/dnssource"
	"github.com/ze-software/ze/internal/core/drift"
	coreenv "github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/identity"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/pkg/ze"
)

// monitorStdinEOF blocks until stdin is closed (EOF or error), then sends
// a requested stop to sigCh to trigger reactor shutdown. It is no signal, so
// waitLoop announces nothing for it (requestedStop).
func monitorStdinEOF(sigCh chan<- os.Signal) {
	b := make([]byte, 1)
	if _, err := os.Stdin.Read(b); err != nil {
		fmt.Fprintf(os.Stderr, "\nUpstream pipe closed (%v), shutting down...\n", err)
	} else {
		fmt.Fprintln(os.Stderr, "\nUpstream pipe closed, shutting down...")
	}
	select {
	case sigCh <- requestedStop{}:
	default:
	}
}

var (
	activeResolversMu sync.RWMutex
	activeResolvers   *resolve.Resolvers
)

// newResolvers creates the shared Resolvers with one DNS instance plus IRR,
// PeeringDB, and Cymru clients derived from tree. The DNS instance asks the
// router's selection (system.ProcessResolvers), every server in order, and
// follows it on every lease change and reload until the returned unwatch is
// called. IRR, PeeringDB, and Cymru clients follow accepted commits via
// reloadResolvers without restarting the daemon; when a service is not
// configured in tree, no client is built for it. The caller MUST call unwatch
// before closing the resolvers.
func newResolvers(tree *zeconfig.Tree, sc *system.SystemConfig) (resolvers *resolve.Resolvers, unwatch func()) {
	cfg := resolveDNS.ResolverConfig{
		Timeout:          sc.DNSTimeout,
		CacheSize:        sc.DNSCacheSize,
		CacheTTL:         sc.DNSCacheTTL,
		DNSSECValidation: sc.DNSSECValidation,
	}

	dnsResolver := resolveDNS.NewResolver(cfg)
	var applied atomic.Uint64
	unwatchDNS := system.ProcessResolvers().WatchWithInstances(func(snapshot *dnssource.Snapshot, instances []string) {
		// Watch delivers in order; the sequence check is the subscriber's
		// half of the Snapshot contract all the same.
		if snapshot.Sequence < applied.Load() {
			return
		}
		applied.Store(snapshot.Sequence)
		servers := make([]resolveDNS.Server, len(snapshot.Router.Servers))
		for i, addr := range snapshot.Router.Servers {
			src := network.SourceAddressAuto()
			if i < len(snapshot.Router.ServerSources) && snapshot.Router.ServerSources[i] != "" {
				parsed, err := network.ParseSourceAddress(snapshot.Router.ServerSources[i])
				if err != nil {
					slogutil.Logger("daemon").Warn("router DNS server source-address is invalid",
						"code", codeDoctorServiceNotStarted,
						"server", addr.String(), "source", snapshot.Router.ServerSources[i], "err", err)
					src = network.SourceAddress{}
				} else {
					src = parsed
				}
			}
			serverAddr := addr.String()
			if i < len(snapshot.Router.ServerPorts) && snapshot.Router.ServerPorts[i] != 0 {
				serverAddr = netip.AddrPortFrom(addr, snapshot.Router.ServerPorts[i]).String()
			}
			networkInstance := ""
			if i < len(instances) {
				networkInstance = instances[i]
			}
			servers[i] = resolveDNS.Server{
				Address:         serverAddr,
				Source:          src,
				NetworkInstance: networkInstance,
			}
		}
		dnsResolver.SetServerEntries(servers)
		if len(servers) > 0 {
			slogutil.WakePendingSyslogDNS()
		}
	})

	res := &resolve.Resolvers{
		DNS: dnsResolver,
	}
	applyResolversFromTree(res, tree)

	activeResolversMu.Lock()
	activeResolvers = res
	activeResolversMu.Unlock()

	unwatch = func() {
		activeResolversMu.Lock()
		if activeResolvers == res {
			activeResolvers = nil
		}
		activeResolversMu.Unlock()
		unwatchDNS()
	}
	return res, unwatch
}

// reloadResolvers updates the hub's IRR, PeeringDB, and Cymru clients from
// parsedTree on an accepted config commit or reload so daemon commands and web
// decorators follow the running configuration without restarting.
func reloadResolvers(parsedTree *zeconfig.Tree) {
	activeResolversMu.RLock()
	res := activeResolvers
	activeResolversMu.RUnlock()
	if res == nil {
		return
	}
	applyResolversFromTree(res, parsedTree)
}

func applyResolversFromTree(res *resolve.Resolvers, tree *zeconfig.Tree) {
	var irrServer, irrSource, irrInstance, pdbURL, pdbSource, asnLookupZone string
	if tree != nil {
		if block := tree.GetContainerPath("system/irr"); block != nil {
			irrServer, _ = block.Get("server")
			irrSource, _ = block.Get("source-address")
			rawNI, _ := block.Get("network-instance")
			irrInstance = network.NormalizeDevice(rawNI)
		}
		if block := tree.GetContainerPath("system/peeringdb"); block != nil {
			pdbURL, _ = block.Get("url")
			pdbSource, _ = block.Get("source-address")
		}
		if block := tree.GetContainerPath("system/asn-lookup"); block != nil {
			asnLookupZone, _ = block.Get("zone")
		}
	}

	curIRR, curIRRServer, curIRRSource := res.IRRClient()
	if irrServer != "" && usableResolverSource(irrSource, irrServer) {
		if curIRR == nil || curIRRServer != irrServer || curIRRSource != irrSource || curIRR.NetworkInstance() != irrInstance {
			if client, err := irr.NewIRR(irrServer); err == nil {
				client.SetSourceAddress(irrSource)
				client.SetNetworkInstance(irrInstance)
				res.SetIRR(client, irrServer, irrSource)
			} else {
				res.SetIRR(nil, irrServer, irrSource)
			}
		}
	} else {
		res.SetIRR(nil, irrServer, irrSource)
	}

	curPDB, curPDBURL, curPDBSource := res.PeeringDBClient()
	if pdbURL != "" && usableResolverSource(pdbSource, resolverURLHost(pdbURL)) {
		if curPDB == nil || curPDBURL != pdbURL || curPDBSource != pdbSource {
			if client, err := peeringdb.NewPeeringDB(pdbURL); err == nil {
				client.SetSourceAddress(pdbSource)
				res.SetPeeringDB(client, pdbURL, pdbSource)
			} else {
				res.SetPeeringDB(nil, pdbURL, pdbSource)
			}
		}
	} else {
		res.SetPeeringDB(nil, pdbURL, pdbSource)
	}

	curCymru, curCymruZone := res.CymruClient()
	if asnLookupZone != "" && res.DNS != nil {
		if curCymru == nil || curCymruZone != asnLookupZone {
			// Cymru asks through ResolveTXTWithin, so a caller's deadline (the
			// looking glass's per-page budget, the origin pipe's timeout) ends the
			// DNS exchange, and a server failure is an error rather than an AS with
			// no name.
			if client, err := cymru.New(asnLookupZone, res.DNS.ResolveTXTWithin, nil); err == nil {
				res.SetCymru(client, asnLookupZone)
			} else {
				res.SetCymru(nil, "")
			}
		}
	} else {
		res.SetCymru(nil, "")
	}
}

func usableResolverSource(rawSource, target string) bool {
	if strings.TrimSpace(rawSource) == "" {
		return false
	}
	src, err := network.ParseSourceAddress(rawSource)
	if err != nil {
		return false
	}
	if src.IsListener() {
		return false
	}
	return network.CheckSourceFamily(src, target) == nil
}

const (
	resolverSchemeHTTP  = "http"
	resolverSchemeHTTPS = "https"
)

func resolverURLHost(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != resolverSchemeHTTP && scheme != resolverSchemeHTTPS {
		return ""
	}
	return parsed.Hostname()
}

// cymruOriginAdapter bridges live resolve.Resolvers to command.OriginResolver
// and command.OriginAvailabilityChecker so | origin follows live commits of
// system asn-lookup zone and refuses cleanly when no zone is configured.
type cymruOriginAdapter struct {
	resolvers *resolve.Resolvers
}

func (a cymruOriginAdapter) CheckOrigin() error {
	if a.resolvers != nil {
		if client, _ := a.resolvers.CymruClient(); client != nil {
			return nil
		}
	}
	return opererr.New(
		"origin: system asn-lookup zone is not set",
		"Ze contacts no AS name lookup service that the configuration does not name",
		"set system asn-lookup zone "+cymru.KnownZone,
	)
}

func (a cymruOriginAdapter) LookupOrigin(ctx context.Context, ip string) (command.OriginResult, error) {
	if a.resolvers == nil {
		return command.OriginResult{}, a.CheckOrigin()
	}
	client, _ := a.resolvers.CymruClient()
	if client == nil {
		return command.OriginResult{}, a.CheckOrigin()
	}
	o, err := client.LookupOrigin(ctx, ip)
	return command.OriginResult{ASN: o.ASN, Prefix: o.Prefix, Name: o.Name}, err
}

// applyConsole configures serial console devices via termios.
// Best-effort: logs warnings on failure or getty conflict, never blocks startup.
func applyConsole(sc *system.SystemConfig) {
	if len(sc.ConsoleDevices) == 0 {
		return
	}
	result := system.ApplyConsole(sc.ConsoleDevices)
	for _, applied := range result.Applied {
		slogutil.Logger("console").Info("serial console configured", "device", applied)
	}
	for _, skip := range result.Skipped {
		slogutil.Logger("console").Warn("serial console skipped", "device", skip.Device, "reason", skip.Reason)
	}
	for _, ce := range result.Errors {
		slogutil.Logger("console").Warn("serial console failed", "device", ce.Device, "error", ce.Err)
	}
}

// applyHostTuning extracts tuning config and applies it. Errors are
// logged as warnings (tuning is best-effort, never blocks startup).
func applyHostTuning(sc *system.SystemConfig) {
	cfg := sc.Tuning.ToHostTuningConfig()
	if cfg.CPUGovernor == "" && len(cfg.IRQAffinity) == 0 && len(cfg.Ethtool) == 0 {
		return
	}
	result := host.ApplyTuning(cfg)
	for _, applied := range result.Applied {
		slogutil.Logger("host").Info("tuning applied", "op", applied)
	}
	for _, te := range result.Errors {
		slogutil.Logger("host").Warn("tuning failed", "op", te.Operation, "subject", te.Subject, "error", te.Err)
	}
}

// applyHostTuningFromMap extracts tuning from a map tree (reload path)
// and applies it.
func applyHostTuningFromMap(tree map[string]any) {
	tc := system.ExtractTuningFromMap(tree)
	cfg := tc.ToHostTuningConfig()
	if cfg.CPUGovernor == "" && len(cfg.IRQAffinity) == 0 && len(cfg.Ethtool) == 0 {
		return
	}
	result := host.ApplyTuning(cfg)
	for _, applied := range result.Applied {
		slogutil.Logger("host").Info("tuning applied (reload)", "op", applied)
	}
	for _, te := range result.Errors {
		slogutil.Logger("host").Warn("tuning failed (reload)", "op", te.Operation, "subject", te.Subject, "error", te.Err)
	}
}

// publishNameServers publishes the system name-server list of tree, the config
// the daemon now runs, for show mtu's default reference address. Startup calls
// it before the API server starts; a reload calls it only once the candidate
// is promoted, so a rolled-back reload leaves the accepted list published. An
// empty list is published too, so a config that drops the leaf-list clears
// it. A nil tree publishes nothing and keeps the list already published.
func publishNameServers(tree *zeconfig.Tree) {
	if tree == nil {
		return
	}
	system.PublishNameServers(system.ExtractSystemConfig(tree).NameServers)
}

// applyDriftInterval gives the background drift monitor the interval of tree,
// the config the daemon now runs. Startup calls it before the monitor starts. A
// reload calls it only once the candidate is promoted, so a rolled-back reload
// keeps the interval in force. A nil tree keeps it too.
func applyDriftInterval(tree *zeconfig.Tree) {
	if tree == nil {
		return
	}
	seconds := system.ExtractSystemConfig(tree).DiagnosticsDriftInterval
	drift.SetInterval(time.Duration(seconds) * time.Second)
}

// startDriftMonitor starts the background drift monitor at the interval of tree.
// The caller MUST call drift.Stop before the plugin server stops.
func startDriftMonitor(tree *zeconfig.Tree) {
	applyDriftInterval(tree)
	drift.Start()
}

// applyResolvConf updates the router's DNS resolver selection from the
// reloaded tree and rewrites resolv-conf-path when configured on non-appliance
// Linux hosts (reload path). A session commit that changes system name-server
// must reach the resolver without a daemon restart ("commit = apply +
// propagate"). Best-effort like the other reload-time system effects.
func applyResolvConf(parsedTree *zeconfig.Tree) {
	if parsedTree == nil {
		return
	}
	sc := system.ExtractSystemConfig(parsedTree)
	// Removing every name-server hands selection back to dynamically learned leases.
	if err := system.ProcessResolvers().Configure(sc.ResolvConfPath, sc.NameServers, sc.DNSSource); err != nil {
		slogutil.Logger("daemon").Warn("DNS resolver configuration failed (reload)", "code", "doctor-write-destination", "path", sc.ResolvConfPath, "err", err)
	}
}

// applyConsoleFromMap extracts console config from a map tree (reload path)
// and applies it.
func applyConsoleFromMap(tree map[string]any) {
	devices := system.ExtractConsoleFromMap(tree)
	if len(devices) == 0 {
		return
	}
	result := system.ApplyConsole(devices)
	for _, applied := range result.Applied {
		slogutil.Logger("console").Info("serial console configured (reload)", "device", applied)
	}
	for _, skip := range result.Skipped {
		slogutil.Logger("console").Warn("serial console skipped (reload)", "device", skip.Device, "reason", skip.Reason)
	}
	for _, ce := range result.Errors {
		slogutil.Logger("console").Warn("serial console failed (reload)", "device", ce.Device, "error", ce.Err)
	}
}

// applyConntrack validates configured conntrack helper names and sends sysctl
// values to the sysctl plugin via EventBus. Helper kernel modules are loaded
// before startup by the conntrack-helper-* kernelcap enrolments and the
// unified vendor module loader. Best-effort: logs warnings on failure, never
// blocks startup.
func applyConntrack(sc *system.SystemConfig, eb ze.EventBus) {
	cc := sc.Conntrack
	if !cc.HasConfig() {
		return
	}
	applyConntrackConfig(&cc, eb)
}

// applyConntrackFromMap extracts conntrack config from a map tree (reload path)
// and applies it.
func applyConntrackFromMap(tree map[string]any, eb ze.EventBus) {
	cc := system.ExtractConntrackFromMap(tree)
	if !cc.HasConfig() {
		return
	}
	applyConntrackConfig(&cc, eb)
}

type conntrackSysctlEvent struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Source string `json:"source"`
}

func applyConntrackConfig(cc *system.ConntrackConfig, eb ze.EventBus) {
	log := slogutil.Logger("conntrack")

	if err := cc.ValidateModules(); err != nil {
		log.Warn("conntrack module validation failed", "code", system.CodeDoctorConntrackHelperUnavailable, "error", err)
	}

	// Kernel helper modules are declared on the conntrack-helper-* kernelcap
	// enrolments and loaded by internal/component/kernelcap/loader before
	// startup. Loading a module assigns nothing: since Linux 6.0 a helper sees
	// no connection until a rule assigns it. The firewall engine owns that
	// assignment through the config transaction, on its `system/conntrack`
	// root (internal/component/firewall/conntrack_helpers.go), so verify
	// refuses what cannot apply and rollback restores the previous helpers.

	if eb == nil {
		return
	}
	keys := cc.ConntrackSysctlKeys()
	for key, value := range keys {
		payload, _ := json.Marshal(conntrackSysctlEvent{Key: key, Value: value, Source: "system-conntrack"})
		if _, err := eb.Emit(sysctlevents.Namespace, sysctlevents.EventDefault, string(payload)); err != nil {
			log.Warn("conntrack sysctl emit failed", "key", key, "error", err)
		}
	}
	if len(keys) > 0 {
		log.Info("conntrack sysctl values emitted", "keys", len(keys))
	}
}

var (
	hubIdentityOnce  sync.Once
	hubIdentityStore identity.Storage

	hubUpdateConfigMu        sync.RWMutex
	hubUpdateConfigAuthority updateConfigAuthority
)

type updateConfigAuthority struct {
	configFilePath  string
	readConfigBytes func() ([]byte, error)
	configDir       string
	cliPlugins      []string
}

// setIdentityStore sets the storage backend used for machine identity
// resolution. Called once at hub startup before startUpdateChecker.
func setIdentityStore(s identity.Storage) {
	hubIdentityOnce.Do(func() { hubIdentityStore = s })
}

// setUpdateConfigAuthority records the daemon's active configuration authority
// for pre-upgrade validation in startBackend. Called at hub startup before
// startUpdateChecker.
func setUpdateConfigAuthority(store configstorage.Storage, configPath, configDir string, cliPlugins []string) {
	authority := updateConfigAuthority{
		configDir:  configDir,
		cliPlugins: slices.Clone(cliPlugins),
	}
	if store == nil {
		if configPath != archiveStdinPath {
			authority.configFilePath = configPath
		}
	} else {
		switch configstorage.SourceMode(store) {
		case configstorage.ConfigSourceStored:
			authority.readConfigBytes = func() ([]byte, error) {
				return configstorage.ReadAuthorityConfig(store, configPath)
			}
		case configstorage.ConfigSourceFile:
			authority.configFilePath = configPath
		case configstorage.ConfigSourceStdin:
			// Stdin starts have no persistent configuration authority.
		case configstorage.ConfigSourceUnspecified:
			if configPath != archiveStdinPath {
				authority.configFilePath = configPath
			}
		default:
			panic("BUG: hub update config authority: unknown configuration source mode")
		}
	}
	hubUpdateConfigMu.Lock()
	hubUpdateConfigAuthority = authority
	hubUpdateConfigMu.Unlock()
}

func startUpdateChecker(sc *system.SystemConfig) system.UpdateBackend {
	cfg := system.UpdateCheckConfig{
		URL:           sc.UpdateCheckURL,
		SourceAddress: sc.UpdateCheckSourceAddress,
		Interval:      sc.UpdateCheckInterval,
		SelfUpdate:    sc.UpdateSelfUpdate,
	}
	return startBackend(cfg, "started")
}

func applyUpdateCheckerFromMap(tree map[string]any) {
	cfg := system.ExtractUpdateCheckFromMap(tree)
	stopBackend()
	startBackend(cfg, "reloaded")
}

var (
	detectPlatform   = sync.OnceValues(host.DetectPlatform)
	newUpdateBackend = system.NewBackend
)

func startBackend(cfg system.UpdateCheckConfig, action string) system.UpdateBackend {
	platform, err := detectPlatform()
	if err != nil {
		slogutil.Logger("update.check").Warn("platform detection failed", "code", codeDoctorServiceNotStarted, "error", err)
		platform = &host.PlatformInfo{Type: host.PlatformUnknown}
	}
	platformType := platform.Type

	hubUpdateConfigMu.RLock()
	authority := hubUpdateConfigAuthority
	hubUpdateConfigMu.RUnlock()

	backend, err := newUpdateBackend(platformType, cfg, system.BackendOptions{
		GokrazySocketPath: coreenv.Get("ze.gokrazy.socket"),
		IdentityStore:     hubIdentityStore,
		ConfigFilePath:    authority.configFilePath,
		ReadConfigBytes:   authority.readConfigBytes,
		ConfigDir:         authority.configDir,
		CLIPlugins:        slices.Clone(authority.cliPlugins),
	})
	if err != nil {
		slogutil.Logger("update.check").Warn("invalid config", "code", codeDoctorServiceNotStarted, "error", err)
		return nil
	}
	if platformType != host.PlatformGokrazy && cfg.URL == "" {
		status := backend.Status()
		if status.StatusText == "" && status.Message == "" {
			system.SetActiveBackend(nil)
			return nil
		}
	}

	backend.Start(context.Background())
	system.SetActiveBackend(backend)

	slogutil.Logger("update.check").Info(action,
		"backend", backend.Name(), "url", cfg.URL, "interval", cfg.Interval)
	return backend
}

func stopBackend() {
	backend := system.ActiveBackend()
	system.SetActiveBackend(nil)
	if backend != nil {
		backend.Stop()
	}
}

// preparedTelemetryExporter is the always-on view of a Prometheus exporter
// whose metrics registry is installed ahead of eng.Start and whose HTTP
// listeners open once interfaces and VRF devices are ready.
type preparedTelemetryExporter interface {
	Registry() *metrics.PrometheusRegistry
	StartListeners(ctx context.Context, endpoints []vrfnet.Endpoint, follower *vrffollow.Follower) (io.Closer, error)
}

// telemetryPrepare is installed by register_telemetry.go under //go:build
// ze_telemetry. Absent the tag it stays nil and the exporter compiles out.
var telemetryPrepare func(tree map[string]any, log *slog.Logger) (preparedTelemetryExporter, error)

// standaloneTelemetry manages the Prometheus exporter across the two startup
// phases: installing the registry before eng.Start, and opening HTTP listeners
// on the hub's VRF follower once Stage 1 interfaces exist.
type standaloneTelemetry struct {
	prepared preparedTelemetryExporter
	closer   io.Closer
}

func prepareStandaloneTelemetry(tree *zeconfig.Tree, excludedBlocks map[string]bool) *standaloneTelemetry {
	if excludedBlocks[blockPathPrometheus] {
		return nil
	}
	if telemetryPrepare != nil {
		prepared, err := telemetryPrepare(tree.ToMap(), slog.Default())
		// refuse-by-default: guards runYANGConfig -- invalid telemetry settings leave Prometheus unstarted while the rest of Ze runs
		if err != nil {
			slog.Default().Warn("metrics server failed to start", "code", codeDoctorServiceNotStarted, "error", err)
			return nil
		}
		if prepared == nil {
			return nil
		}
		installMetricsRegistry(prepared.Registry())
		return &standaloneTelemetry{prepared: prepared}
	}
	if metrics.StartExporter == nil {
		return nil
	}
	reg, closer := metrics.StartExporter(tree.ToMap(), slog.Default())
	if reg == nil {
		return nil
	}
	installMetricsRegistry(reg)
	return &standaloneTelemetry{closer: closer}
}

// installMetricsRegistry gives reg to the daemon-wide owners of metrics.
// reg MUST be non-nil.
func installMetricsRegistry(reg *metrics.PrometheusRegistry) {
	registry.SetMetricsRegistry(reg)
	setStreamPanicMetrics(reg)
	drift.SetMetricsRegistry(reg)
}

func (st *standaloneTelemetry) StartListeners(ctx context.Context, tree *zeconfig.Tree, follower *vrffollow.Follower, excludedBlocks map[string]bool) error {
	if st == nil {
		return nil
	}
	if st.prepared == nil {
		return nil
	}
	endpoints, err := resolveServiceListeners(svcPrometheus, tree, listenerResolveInputs{
		ExcludedBlocks: excludedBlocks,
		Logger:         slogutil.Logger("telemetry.prometheus"),
	})
	if err != nil {
		return err
	}
	if len(endpoints) == 0 {
		return nil
	}
	closer, err := st.prepared.StartListeners(ctx, endpoints, follower)
	if err != nil {
		return err
	}
	st.closer = closer
	return nil
}

const (
	archiveBlockPathPrefix = "system/archive["
	archiveStdinPath       = "-"
)

var (
	archiveSchedulerMu sync.Mutex
	// Nil means no active archive generation owns a configuration borrower.
	archiveGenerationCurrent *archiveGeneration
)

// archiveSchedulerRun owns one scheduler goroutine. Its caller MUST stop it
// before releasing or replacing the configuration store it borrows.
type archiveSchedulerRun struct {
	cancel context.CancelFunc
	done   <-chan struct{}
}

// archiveGeneration owns the active archive generation for both scheduled
// triggers and manual `ze config archive <name>` requests. Its caller MUST
// call stop before releasing or replacing the configuration store it borrows.
// Safe for concurrent use.
type archiveGeneration struct {
	mu        sync.Mutex
	closed    bool
	inFlight  sync.WaitGroup
	scheduler *archiveSchedulerRun
	snapshot  archivecmd.GenerationSnapshot
}

// acquire hands out the generation's snapshot for one manual archive request
// while holding an in-flight lease so stop joins the request before releasing
// the borrowed store. Safe for concurrent use.
func (g *archiveGeneration) acquire() (archivecmd.GenerationSnapshot, bool) {
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return archivecmd.GenerationSnapshot{}, false
	}
	g.inFlight.Add(1)
	g.mu.Unlock()

	snap := g.snapshot
	var once sync.Once
	snap.Release = func() {
		once.Do(g.inFlight.Done)
	}
	return snap, true
}

// stop closes the generation to new manual requests, cancels any running
// scheduler, and waits until every in-flight manual read and scheduled run
// completes. Safe for concurrent use.
func (g *archiveGeneration) stop() {
	g.mu.Lock()
	g.closed = true
	g.mu.Unlock()

	if g.scheduler != nil {
		g.scheduler.cancel()
	}
	g.inFlight.Wait()
	if g.scheduler != nil {
		<-g.scheduler.done
	}
}

// startArchiveScheduler launches the active archive generation for normal
// starts and clean reloads. Replacement MUST join the previous worker and
// in-flight manual readers before acquiring another store borrower; shutdown
// MUST call stopArchiveScheduler.
func startArchiveScheduler(tree *zeconfig.Tree, configPath string, store configstorage.Storage, srv *pluginserver.Server) {
	startArchiveGeneration(tree, configPath, store, srv, nil, nil)
}

// startArchiveGeneration installs one accepted archive generation for manual
// and scheduled triggers. When excludedBlocks includes any system/archive[*]
// exclusion from startup, both manual and scheduled backups serialize and use
// the immutable post-evolution running snapshot until a clean accepted reload
// replaces the generation.
func startArchiveGeneration(
	tree *zeconfig.Tree,
	configPath string,
	store configstorage.Storage,
	srv *pluginserver.Server,
	rawSource []byte,
	excludedBlocks []zeconfig.ExcludedBlock,
) {
	if tree == nil {
		return
	}

	archiveSchedulerMu.Lock()
	defer archiveSchedulerMu.Unlock()

	if archiveGenerationCurrent != nil {
		archiveGenerationCurrent.stop()
		archiveGenerationCurrent = nil
	}

	entries := archive.ExtractArchiveEntries(tree)
	for _, inv := range entries.Invalid {
		slogutil.Logger("archive").Warn("archive entry is invalid and skipped by scheduler",
			"archive", inv.Name,
			"error", inv.Cause,
			"code", archive.CodeDoctorArchiveScheduledFailed,
			"fix", "ze config validate")
	}

	var eventFn archive.EventEmitter
	if srv != nil {
		eventFn = func(_, _ string, content []byte) {
			srv.EmitEngineEvent("config", "archive", content) //nolint:errcheck // best-effort
		}
	}

	excludedArchives := excludedArchiveEntries(excludedBlocks)
	gen := &archiveGeneration{}
	var sched *archive.Scheduler

	if len(excludedArchives) > 0 {
		prepared, prepErr := prepareExcludedArchiveSnapshot(tree, rawSource, excludedBlocks)
		if prepErr != nil {
			slogutil.Logger("archive").Error("archive generation snapshot preparation failed",
				"error", prepErr,
				"code", archive.CodeDoctorArchiveScheduledFailed,
				"fix", "ze config validate")
			gen.closed = true
			archiveGenerationCurrent = gen
			archivecmd.SetGenerationProvider(gen.acquire)
			return
		}
		gen.snapshot = archivecmd.GenerationSnapshot{
			ConfigPath: configPath,
			Prepared:   prepared,
			Tree:       tree,
			Excluded:   excludedArchives,
		}
		if hasTimeBasedArchive(entries.Valid) {
			sched = archive.NewSnapshotScheduler(entries.Valid, configPath, prepared, tree, eventFn)
		}
	} else {
		readLive := readConfigWithStorage(store, configPath)
		gen.snapshot = archivecmd.GenerationSnapshot{
			ConfigPath: configPath,
			ReadLive:   readLive,
		}
		if hasTimeBasedArchive(entries.Valid) {
			sched = archive.NewScheduler(entries.Valid, configPath, readLive, eventFn)
		}
	}

	if sched != nil {
		parent := context.Background()
		if srv != nil {
			parent = srv.Context()
		}
		ctx, cancel := context.WithCancel(parent)
		done := make(chan struct{})
		gen.scheduler = &archiveSchedulerRun{cancel: cancel, done: done}
		go func() {
			defer close(done)
			sched.Run(ctx)
		}()
	}

	archiveGenerationCurrent = gen
	archivecmd.SetGenerationProvider(gen.acquire)
}

func hasTimeBasedArchive(configs []archive.ArchiveConfig) bool {
	for _, ac := range configs {
		if ac.Trigger == archive.TriggerDaily {
			return true
		}
		if ac.Trigger == archive.TriggerHourly {
			return true
		}
	}
	return false
}

func excludedArchiveEntries(excluded []zeconfig.ExcludedBlock) []archive.InvalidArchiveEntry {
	var result []archive.InvalidArchiveEntry
	for _, eb := range excluded {
		name, ok := excludedArchiveName(eb.Path)
		if !ok {
			continue
		}
		result = append(result, archive.InvalidArchiveEntry{
			Name:  name,
			Cause: eb.Cause,
		})
	}
	return result
}

func excludedArchiveName(path string) (string, bool) {
	trimmed := strings.TrimLeft(path, zeconfig.PathSep)
	if !strings.HasPrefix(trimmed, archiveBlockPathPrefix) {
		return "", false
	}
	if !strings.HasSuffix(trimmed, "]") {
		return "", false
	}
	name := trimmed[len(archiveBlockPathPrefix) : len(trimmed)-1]
	if name == "" {
		return "", false
	}
	if strings.ContainsAny(name, "[]/") {
		return "", false
	}
	return name, true
}

func prepareExcludedArchiveSnapshot(tree *zeconfig.Tree, rawSource []byte, excludedBlocks []zeconfig.ExcludedBlock) ([]byte, error) {
	format := zeconfig.FormatHierarchical
	if len(rawSource) > 0 {
		format = zeconfig.DetectFormat(string(rawSource))
	}
	var meta *zeconfig.MetaTree
	if format == zeconfig.FormatSetMeta {
		schema, err := zeconfig.YANGSchema()
		if err != nil {
			return nil, fmt.Errorf("load schema: %w", err)
		}
		_, parsedMeta, parseErr := zeconfig.NewSetParser(schema).ParseWithMeta(string(rawSource))
		if parseErr != nil {
			return nil, fmt.Errorf("parse metadata: %w", parseErr)
		}
		for _, eb := range excludedBlocks {
			// A block the start kept is still in tree, and so is its metadata.
			if eb.KeptEffect != "" {
				continue
			}
			pruneMetaPath(parsedMeta, eb.Path)
		}
		meta = parsedMeta
	}
	return archive.PrepareTreeContent(tree, format, meta)
}

func pruneMetaPath(meta *zeconfig.MetaTree, path string) {
	if meta == nil {
		return
	}
	trimmed := strings.TrimLeft(path, zeconfig.PathSep)
	if trimmed == "" {
		return
	}
	parts := strings.Split(trimmed, zeconfig.PathSep)
	cur := meta
	for i, part := range parts {
		isLast := i == len(parts)-1
		openIdx := strings.IndexByte(part, '[')
		if openIdx > 0 && strings.HasSuffix(part, "]") {
			listName := part[:openIdx]
			key := part[openIdx+1 : len(part)-1]
			if isLast {
				cur.DeleteMetaListEntry(listName, key)
				return
			}
			listContainer := cur.GetContainer(listName)
			if listContainer == nil {
				return
			}
			cur = listContainer.GetListEntry(key)
			if cur == nil {
				return
			}
			continue
		}
		if isLast {
			cur.DeleteMetaContainer(part)
			return
		}
		cur = cur.GetContainer(part)
		if cur == nil {
			return
		}
	}
}

func parseArchiveConfigBytes(data []byte) (*zeconfig.Tree, error) {
	schema, schErr := zeconfig.YANGSchema()
	if schErr != nil {
		return nil, schErr
	}

	text := string(data)
	switch zeconfig.DetectFormat(text) {
	case zeconfig.FormatHierarchical:
		return zeconfig.NewParser(schema).Parse(text)
	case zeconfig.FormatSet:
		return zeconfig.NewSetParser(schema).Parse(text)
	case zeconfig.FormatSetMeta:
		tree, _, parseErr := zeconfig.NewSetParser(schema).ParseWithMeta(text)
		if parseErr != nil {
			return nil, parseErr
		}
		return tree, nil
	default:
		panic("BUG: hub archive: unknown config format")
	}
}

func stdinArchiveSourceError() *opererr.Error {
	return opererr.New(
		"stdin configuration has no rereadable source for archiving",
		"a daemon started from stdin consumes its input once at boot, so manual and scheduled archiving cannot reread it",
		"start ze from a configuration file or stored configuration",
	)
}

// readConfigWithStorage reads the authority chosen at startup. A failed stored
// read must not silently turn into a loose-file read, and stdin has no
// rereadable source.
func readConfigWithStorage(store configstorage.Storage, configPath string) func() ([]byte, *zeconfig.Tree, error) {
	if store == nil {
		if configPath == archiveStdinPath {
			return func() ([]byte, *zeconfig.Tree, error) {
				return nil, nil, stdinArchiveSourceError()
			}
		}
		return archive.ReadConfigFromPath(configPath)
	}
	return func() ([]byte, *zeconfig.Tree, error) {
		if configstorage.SourceMode(store) == configstorage.ConfigSourceStdin {
			return nil, nil, stdinArchiveSourceError()
		}
		data, err := configstorage.ReadConfigSource(store, configPath)
		if err != nil {
			return nil, nil, err
		}

		tree, parseErr := parseArchiveConfigBytes(data)
		if parseErr != nil {
			return nil, nil, parseErr
		}

		return data, tree, nil
	}
}

// stopArchiveScheduler MUST finish before the borrowed configuration store
// closes. Cancellation alone does not join an in-flight stored read, manual
// archive request, or scheduled upload.
func stopArchiveScheduler() {
	archiveSchedulerMu.Lock()
	defer archiveSchedulerMu.Unlock()

	if archiveGenerationCurrent != nil {
		archiveGenerationCurrent.stop()
		archiveGenerationCurrent = nil
	}
	archivecmd.SetGenerationProvider(nil)
}

var smartManager *zestorage.Manager

// startSmartManager extracts SMART config from the tree and starts the
// storage health manager if enabled.
func startSmartManager(tree *zeconfig.Tree) {
	cfg := extractSmartConfig(tree)
	if cfg == nil {
		return
	}
	smartManager = zestorage.NewManager(*cfg)
	smartManager.Start()
	zestorage.SetStorageManager(smartManager)
}

func stopSmartManager() {
	if smartManager != nil {
		smartManager.Stop()
	}
}

// trendMonitor is the host trend monitor the system start started; nil when
// Start refused, which the monitor's doctor check then reports.
var trendMonitor *trend.Monitor

// startTrendMonitor starts the host trend monitor on the real clock over the
// real filesystem root. It runs whatever the configuration holds, with no
// telemetry and no bgp block, and has no config: no reload step touches it,
// so a reload keeps its history. A successful start MUST be paired with
// stopTrendMonitor at daemon stop.
func startTrendMonitor() {
	monitor, err := trend.Start(clock.RealClock{}, &host.Detector{})
	if err != nil {
		slogutil.Logger("host").Warn("host trend monitor did not start",
			"code", trend.CodeNotRunning, "error", err, "fix", trend.NotRunningFix())
		return
	}
	trendMonitor = monitor
}

// stopTrendMonitor stops the monitor startTrendMonitor started, which clears
// its own warnings. It MUST run after startTrendMonitor; with no monitor it
// does nothing.
func stopTrendMonitor() {
	if trendMonitor != nil {
		trendMonitor.Stop()
		trendMonitor = nil
	}
}

func reloadSmartManager(tree *zeconfig.Tree) {
	if tree == nil {
		return
	}
	cfg := extractSmartConfig(tree)
	if cfg == nil {
		if smartManager != nil {
			smartManager.Stop()
			smartManager = nil
			zestorage.SetStorageManager(nil)
		}
		return
	}
	if smartManager != nil {
		smartManager.Reconfigure(*cfg)
	} else {
		smartManager = zestorage.NewManager(*cfg)
		smartManager.Start()
		zestorage.SetStorageManager(smartManager)
	}
}

func extractSmartConfig(tree *zeconfig.Tree) *zestorage.Config {
	storageCfg := tree.GetContainer("storage")
	if storageCfg == nil {
		return nil
	}
	smartCfg := storageCfg.GetContainer("smart")
	if smartCfg == nil {
		return nil
	}
	enabled, ok := smartCfg.Get("enabled")
	if !ok || enabled != "true" {
		return nil
	}

	logger := slogutil.Logger("storage")
	cfg := zestorage.DefaultConfig()
	cfg.Enabled = true

	if v, ok := smartCfg.Get("check-interval"); ok {
		if secs, valid := parsePositiveInt(v); valid {
			cfg.CheckInterval = time.Duration(secs) * time.Second
		} else {
			logger.Warn("invalid check-interval, using default", "value", v)
		}
	}

	if tempCfg := smartCfg.GetContainer("temperature"); tempCfg != nil {
		if v, ok := tempCfg.Get("difference"); ok {
			if n, valid := parsePositiveInt(v); valid {
				cfg.Temperature.Difference = n
			} else {
				logger.Warn("invalid temperature difference, using default", "value", v)
			}
		}
		if v, ok := tempCfg.Get("informational"); ok {
			if n, valid := parsePositiveInt(v); valid {
				cfg.Temperature.Informational = n
			} else {
				logger.Warn("invalid temperature informational, using default", "value", v)
			}
		}
		if v, ok := tempCfg.Get("critical"); ok {
			if n, valid := parsePositiveInt(v); valid {
				cfg.Temperature.Critical = n
			} else {
				logger.Warn("invalid temperature critical, using default", "value", v)
			}
		}
	}

	if stCfg := smartCfg.GetContainer("self-test"); stCfg != nil {
		if shortCfg := stCfg.GetContainer("short"); shortCfg != nil {
			if v, ok := shortCfg.Get("interval"); ok {
				if d, valid := parseDuration(v); valid {
					cfg.SelfTest.Short.Interval = d
				} else {
					logger.Warn("invalid short self-test interval, using default", "value", v)
				}
			}
			if v, ok := shortCfg.Get("time"); ok {
				if zestorage.ValidSelfTestTime(v) {
					cfg.SelfTest.Short.TimeOfDay = v
				} else {
					logger.Warn("invalid short self-test time, using default", "value", v)
				}
			}
		}
		if longCfg := stCfg.GetContainer("long"); longCfg != nil {
			if v, ok := longCfg.Get("interval"); ok {
				if d, valid := parseDuration(v); valid {
					cfg.SelfTest.Long.Interval = d
				} else {
					logger.Warn("invalid long self-test interval, using default", "value", v)
				}
			}
			if v, ok := longCfg.Get("time"); ok {
				if zestorage.ValidSelfTestTime(v) {
					cfg.SelfTest.Long.TimeOfDay = v
				} else {
					logger.Warn("invalid long self-test time, using default", "value", v)
				}
			}
			if v, ok := longCfg.Get("day"); ok {
				if zestorage.ValidSelfTestDay(v) {
					cfg.SelfTest.Long.Day = v
				} else {
					logger.Warn("invalid long self-test day, using default", "value", v)
				}
			}
		}
	}

	return &cfg
}

func parsePositiveInt(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

func parseDuration(s string) (time.Duration, bool) {
	if len(s) < 2 {
		return 0, false
	}
	unit := s[len(s)-1]
	switch unit {
	case 'h', 'd', 'm', 's':
		n, ok := parsePositiveInt(s[:len(s)-1])
		if !ok {
			return 0, false
		}
		switch unit {
		case 'h':
			return time.Duration(n) * time.Hour, true
		case 'd':
			return time.Duration(n) * 24 * time.Hour, true
		case 'm':
			return time.Duration(n) * time.Minute, true
		default:
			return time.Duration(n) * time.Second, true
		}
	default:
		n, ok := parsePositiveInt(s)
		if !ok {
			return 0, false
		}
		return time.Duration(n) * time.Second, true
	}
}

// registerPluginDNSResolver publishes the hub's single DNS resolver and live
// no-server refusal hook into internal/core/network so the dialer, LookupHost,
// and the plugin resolve-dns RPC all answer from the same resolver and cache
// that `show dns cache` reports, and raise/clear doctor-dns-no-server on the
// report bus with the exact cause and fix (including the 5-line fleet-frozen
// sequence on managed devices).
//
// It sits beside resolvecmd.SetResolvers on purpose: both publish ONE instance
// to a different consumer, and separating them is how two caches appear. A
// plugin building its own resolver would double the query load upstream and
// give the two copies different views of the same TTL, which is the whole
// argument for the resolve-dns RPC.
//
// The returned cleanup restores the previous registrations and clears any
// daemon no-server report state on shutdown.
func registerPluginDNSResolver(resolvers *resolve.Resolvers, store configstorage.Storage) func() {
	procResolvers := system.ProcessResolvers()
	procResolvers.SetFleetFrozenCheck(func() bool {
		if store == nil {
			return false
		}
		frozen, err := configstorage.OwnConfigFrozen(store)
		if err != nil {
			slogutil.Logger("dns.resolv").Warn("could not check fleet freeze state for DNS refusal",
				"code", diagnostic.CodeDoctorStorageUnavailable, "err", err)
			return false
		}
		return frozen
	})
	procResolvers.SetReportNoServer(true)

	refuseFn := procResolvers.RefuseNoServerLookup
	restoreRefusal := network.RegisterNoServerRefusal(refuseFn)

	restoreClient := func() {}
	if resolvers != nil && resolvers.DNS != nil {
		dnsResolver := resolvers.DNS
		restoreClient = network.RegisterDNSClient(network.DNSClientFunc(func(ctx context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
			if len(dnsResolver.Servers()) == 0 {
				return nil, 0, "", refuseFn(name)
			}
			records, ttl, status, err := dnsResolver.ResolveWithTTLWithin(ctx, name, qtype)
			if err != nil {
				return nil, 0, "", err
			}
			return records, ttl, status.String(), nil
		}))
		if len(dnsResolver.Servers()) > 0 {
			slogutil.WakePendingSyslogDNS()
		}
	}

	var once sync.Once
	return func() {
		once.Do(func() {
			restoreClient()
			restoreRefusal()
			procResolvers.ClearNoServerState()
			procResolvers.SetReportNoServer(false)
			procResolvers.SetFleetFrozenCheck(nil)
		})
	}
}
