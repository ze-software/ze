// Design: docs/architecture/fleet-config.md -- hub-side managed config server (dedicated listener)
// Related: managed.go -- ManagedConfigService (per-client config fetch + version hashing)
//
// ManagedServer is a dedicated TLS listener that serves managed fleet clients. It is
// independent of the plugin PluginAcceptor (which only routes engine-spawned plugin
// processes to ExpectPlugin waiters): a managed client connects inbound at any time
// and has no waiter, so it needs its own accept path. It reuses the ipc auth and rpc
// (MuxConn) transport primitives -- no new auth or wire protocol -- so "No New Server"
// (fleet-config.md) holds in spirit: only a listener bound to the managed server block.
// The client half it serves lives in internal/component/managed/client.go.

package hub

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/config/storage"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	pluginipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/zefs"
)

var managedLogger = slogutil.LazyLoggerWithDesc("daemon.managed.server", "Managed-mode fleet hub server")

const managedAuthTimeout = 10 * time.Second

// managedMaxHandshakes bounds concurrent unauthenticated handshakes so a flood
// of unauthenticated connections cannot exhaust goroutines or memory while
// authenticated sessions remain bounded by declared client entries (up to
// 4,096) and duplicate refusal. Mirrors the plugin acceptor's handshake cap.
const managedMaxHandshakes = 32

// managedReadMax is the maximum inbound wire line size on an authenticated
// managed connection: base64-encoded fleet.HeldConfigMax (1 MiB raw) plus
// 64 KiB of JSON and RPC framing overhead (~1.4 MiB).
const managedReadMax = ((fleet.HeldConfigMax+2)/3)*4 + 64*1024

// ManagedPushTimeout bounds a single config-changed round-trip so a client that
// accepts the notification but never replies cannot stall the notify worker
// indefinitely. A healthy client replies immediately (it acks before fetching).
// A managed client bounds every round-trip that keeps its notification loop
// busy below it (the client's heldUploadTimeout and configAckTimeout), except
// its config-fetch: configFetchTimeout (30 seconds) carries a 16 MiB answer, so
// a config-changed sent while a long fetch runs can fail here; the worker then
// closes the connection, and the client fetches again when it reconnects.
const ManagedPushTimeout = 10 * time.Second

// managedNotifyWorkers is the size of the config-changed push pool. More than one so a
// single slow/stalled client (blocking up to ManagedPushTimeout) does not delay pushes
// to other clients.
const managedNotifyWorkers = 4

// managedHeardWindow is how recently a connected device must have sent a
// message on its session to count as healthy ahead of silent devices in the
// notice queue.
const managedHeardWindow = 90 * time.Second

// ManagedListener is one hub server block that accepts managed clients: the
// address it listens on and the clients it admits there. A client is admitted
// only on the address of the block that declares it, so a secret configured
// for one listener opens no other.
type ManagedListener struct {
	Block        string                       // Configuration block, for operator errors.
	Certificate  string                       // Certificate reference on this block.
	Addr         string                       // Listen address of the server block.
	Clients      map[string]string            // Client name -> secret, admitted on Addr only.
	ClientLabels map[string]map[string]string // Label assignments by client name.
}

// ManagedServerConfig configures the dedicated managed-config TLS server.
type ManagedServerConfig struct {
	Listeners  []ManagedListener // One per server block that declares client entries.
	ReadConfig ConfigReader      // Reads a client's config by name (over the hub blob store).
	// ReadBaseVersion optionally resolves historical raw config bytes for
	// (name, version) so HandleConfigFetch can compute line diffs. When nil
	// and Store is non-nil, NewManagedServer installs NewStoreBaseVersionReader(Store).
	ReadBaseVersion func(name, version string) ([]byte, bool, error)
	Metrics         metrics.Registry // Optional; nil installs no-op counters.

	// Store is the hub's store, which keeps the copy each holding client
	// sends of its configuration (HeldRecord, under KeyConfigHeld). It is
	// borrowed: the caller MUST keep it open until Stop returned. nil keeps
	// no copy: every config-held is refused and no config-fetch answer names
	// a held version.
	Store storage.Storage

	// Certificate names the pki store certificate the listener serves
	// (plugin/hub/server/certificate). An empty name serves a leaf that
	// Authority issues, which a client validates against the daemon root it
	// holds in a pki ca block.
	Certificate string

	// TLSMaterialResolver resolves a certificate NAME into serving PEM material
	// (leaf plus any intermediates, and the private key). It exists because the
	// pki component imports this package, so this package cannot import pki:
	// the hub injects pki.ServerTLSMaterial here. Same shape as
	// dnsserver.Options.TLSMaterialResolver, which the DoT/DoH listeners use.
	//
	// nil means no store reference is supported. A Certificate name given
	// anyway is an error, never a silent fallback.
	TLSMaterialResolver func(name string) (certPEM, keyPEM []byte, err error)

	// Authority is the daemon's certificate authority, used to issue the
	// listener's leaf when Certificate names nothing. Injected for the same
	// reason as TLSMaterialResolver: pki imports this package.
	//
	// nil with no Certificate name is an error, never a self-signed fallback.
	// A leaf nothing issued is one a client can neither validate nor rotate.
	Authority plugin.Authority

	// AuthorityError is the daemon's retained boot refusal. An unnamed
	// listener stays down with this cause while the registry remains available
	// for a reload that selects a named certificate.
	AuthorityError error

	// LoadAuthority opens the durable authority on demand when no Authority was injected.
	LoadAuthority func() (plugin.Authority, error)

	// Clock decides when an ISSUED leaf is reissued. nil installs
	// clock.RealClock{}, and a test passes a fake clock to move the leaf's
	// expiry rather than wait for it. A named certificate reads no clock: the
	// operator owns that material and Ze never replaces it.
	Clock clock.Clock

	// Acceptor is the hub server block the plugin acceptor binds
	// (Servers[0], hubAcceptorServer). A managed address that collides with it
	// is the collision the local hub-managed-listener check reports from the
	// config, so Start logs it under that code and does not record it as
	// unbound. The zero value names port 0, which collides with nothing.
	Acceptor plugin.HubServerConfig

	// History configures hub-side fleet metric sampling interval, retention,
	// and per-device/hub byte budgets. The zero value uses
	// plugin.DefaultHubHistoryConfig().
	History plugin.HubHistoryConfig

	// Alarms configures hub-side fleet alarm grace delays, resource thresholds,
	// software-behind threshold, and episode history retention. The zero value
	// uses plugin.DefaultHubAlarmsConfig().
	Alarms plugin.HubAlarmsConfig

	// Audit configures hub-side fleet audit log retention ceiling. The zero
	// value uses plugin.DefaultHubAuditConfig().
	Audit plugin.HubAuditConfig

	// Tasks configures hub-side fleet task finished retention ceiling. The zero
	// value uses plugin.DefaultHubTasksConfig().
	Tasks plugin.HubTasksConfig

	// SourceAccess is the initial bus hub source-access policy installed on
	// every managed listener before accept begins. nil leaves listeners open
	// until SetSourceAccess installs a policy.
	SourceAccess *sourceaccess.Policy
}

// managedLeafCommonName names the managed listener in the subject of the leaf
// it serves when no pki certificate is configured. It is not a hostname and is
// never matched against one; the SANs are.
const managedLeafCommonName = "ze-managed-hub"

// managedLoopbackHost is where a co-located client reaches the managed
// listener, so every issued leaf carries it whatever else is bound.
const managedLoopbackHost = "127.0.0.1"

var openManagedPolicy = sync.OnceValue(func() *sourceaccess.Policy {
	pol, err := sourceaccess.Build("bus hub", nil, nil, policygroup.Lookup{})
	if err != nil {
		panic("BUG: managed server: open source access policy failed: " + err.Error())
	}
	return pol
})

// ManagedServer authenticates managed fleet clients (per-client secret), answers
// config-fetch/config-ack/config-held/ping and registered fleet reports over MuxConn,
// and pushes config-changed to connected clients. It owns its listeners and one goroutine
// per connection.
type ManagedServer struct {
	svc *ManagedConfigService
	// listens is ManagedServerConfig.Listeners, each with its own copy of the
	// startup declarations. Reload takes its own prepared declarations.
	listens []ManagedListener
	// devices holds one entry across all declarations of a name. Its session
	// pointer is also the destination for config-changed. Guarded by mu.
	recordIO             *managedRecordIO
	chains               *managedChainStore
	history              *ManagedHistoryStore
	alarms               *ManagedAlarmStore
	audit                *ManagedAuditStore
	tasks                *ManagedTaskStore
	changes              *ManagedChangeCollector
	detachConfigObserver func()
	devices              map[string]*managedDevice
	now                  func() time.Time

	// source is installed once the reload is accepted. Each new handshake reads it.
	source         *managedCertSource
	certConfig     ManagedServerConfig // Only the authority, clock and material resolver.
	initialCertErr error
	// acceptor is ManagedServerConfig.Acceptor.
	acceptor plugin.HubServerConfig

	// doctor is what this server records for the managed runtime checks.
	doctor managedDoctorState

	mu sync.Mutex
	// pending names the connected clients whose config changed and who have
	// not been told yet. pendingOrder keeps the FIFO order of each client's
	// first unsent write. It holds connected names only, so declared clients
	// bound it and a change is never dropped for want of room. Guarded by mu.
	pending      map[string]struct{}
	pendingOrder []string
	// pushing names the clients a notifyWorker is pushing to right now. A
	// client in it is left in pending for later, so a client that does not
	// answer holds one worker and never the whole pool. Guarded by mu.
	pushing map[string]struct{}

	// handshakes bounds the connections that have not authenticated
	// (managedMaxHandshakes). handshakeWarnedAt, guarded by mu, is when a full one
	// last logged its line.
	handshakes        *sourceaccess.LoginSlots
	handshakeWarnedAt time.Time
	registryChangeSeq atomic.Uint64

	// notifyWake tells a notifyWorker that pending is not empty. One token is
	// enough: a worker that takes a name and leaves others puts the token back.
	notifyWake chan struct{}
	// pushTaskWake wakes pushTaskWorker when pushTaskQueue is non-empty.
	pushTaskWake chan struct{}
	// pushDrainMu admits one reader of pushTaskQueue at a time, so events reach
	// the task model in the order they were queued. A divergence decision holds
	// it too, which places the decision after every write queued before it.
	// Lock order: pushDrainMu, then mu, then the task model lock.
	pushDrainMu      sync.Mutex
	pushTaskQueue    []*pushTaskEvent
	writerMarks      map[string][]*managedWriterMark
	nextWriterMarkID uint64
	pendingNotices   map[string]*managedWriteNotice
	pushAnswers      map[string]*managedPushAnswer
	// pushTimeout is ManagedPushTimeout. A test shortens it.
	pushTimeout time.Duration

	// Metrics handles (no-op unless a registry was supplied). Set once at construction,
	// so they are read without a lock.
	mDeclared          metrics.Gauge      // ze_managed_clients_declared
	mConnected         metrics.Gauge      // ze_managed_clients_connected
	mHandshakesPending metrics.Gauge      // ze_managed_handshakes_pending
	mFetch             metrics.CounterVec // ze_managed_config_fetch_total{result}
	mPushed            metrics.Counter    // ze_managed_config_changed_pushed_total
	mRecordWrites      metrics.CounterVec // ze_managed_device_records_written_total{result}
	mHeld              metrics.CounterVec // ze_managed_config_held_total{result}
	mChainMismatches   metrics.Counter    // ze_managed_chain_mismatches_total
	mChainResyncs      metrics.CounterVec // ze_managed_chain_resyncs_total{method,result}

	lifecycleMu          sync.Mutex // Serializes applying socket changes with shutdown.
	listeners            []*managedBound
	sourceAccess         atomic.Pointer[sourceaccess.Policy]
	ctx                  context.Context
	cancel               context.CancelFunc
	stopCh               chan struct{}
	wg                   sync.WaitGroup
	stopOnce             sync.Once
	setQueries           *historySetQueryLimiter
	relay                *managedHubRelay
	relayRefusals        *relayRefusalRecorder
	onSetQueryFigureDone func(figure string)
	beforeSampleIngest   func(name string)
	afterSampleIngest    func(name string)
}

// managedListenerKey identifies a configured bind request. Multiple port-zero
// requests for the same host each receive a distinct socket from the kernel.
type managedListenerKey struct {
	addr       string
	block      string
	occurrence int
}

// managedBound is one bound listener and the clients its server block admits.
type managedBound struct {
	key      managedListenerKey
	listener net.Listener
	clients  map[string]string
}

// NewManagedServer builds a managed server. ReadConfig is required.
//
// The listener serves the named pki store certificate when cfg.Certificate is
// set. With no name it serves a leaf cfg.Authority issued from the daemon's
// root. A managed client verifies either one the same way, by validating the
// chain against a CA it holds: the public CA that issued the named certificate,
// or the daemon root the operator exported into the client's pki ca block. The
// root outlives a restart, so a reissued leaf needs no client change.
func NewManagedServer(cfg ManagedServerConfig) (*ManagedServer, error) { //nolint:gocritic // hugeParam: cold startup constructor; value copy isolates local defaults from caller and preserves exported signature
	if cfg.ReadConfig == nil {
		return nil, errors.New("managed server: ReadConfig is required")
	}
	if cfg.LoadAuthority != nil {
		cfg.LoadAuthority = cachedManagedAuthority(cfg.LoadAuthority)
	}
	var source *managedCertSource
	var certErr error
	if len(cfg.Listeners) > 0 {
		source, certErr = managedCertificate(&cfg, nil)
	}
	if errors.Is(certErr, errManagedAuthorityLoad) {
		return nil, managedAuthorityFailure(certErr)
	}
	if certErr != nil && (cfg.Certificate == "" && cfg.Authority == nil && cfg.AuthorityError == nil && cfg.LoadAuthority == nil || cfg.Certificate != "" && cfg.TLSMaterialResolver == nil) {
		return nil, certErr
	}
	listens := cloneManagedListeners(cfg.Listeners)
	devices := make(map[string]*managedDevice)
	for _, listen := range listens {
		for name := range listen.Clients {
			devices[name] = &managedDevice{
				Name:     name,
				declared: true, labels: listen.ClientLabels[name],
			}
		}
	}
	reg := cfg.Metrics
	if reg == nil {
		reg = metrics.NopRegistry{}
	} else {
		managedPanics().guard.SetMetricsRegistry(reg)
		pluginipc.SetHubAccessMetrics(reg)
	}
	if cfg.Clock == nil {
		cfg.Clock = clock.RealClock{}
	}
	historyCfg := normalizeHistoryConfig(cfg.History)
	if err := plugin.ValidateHubHistoryConfig(historyCfg, len(devices)); err != nil {
		return nil, err
	}
	alarmsCfg := normalizeAlarmsConfig(cfg.Alarms)
	if err := plugin.ValidateHubAlarmsConfig(alarmsCfg); err != nil {
		return nil, err
	}
	auditCfg := normalizeAuditConfig(cfg.Audit)
	if err := plugin.ValidateHubAuditConfig(auditCfg); err != nil {
		return nil, err
	}
	readBaseVersion := cfg.ReadBaseVersion
	if readBaseVersion == nil && cfg.Store != nil {
		readBaseVersion = NewStoreBaseVersionReader(cfg.Store)
	}
	chains := newManagedChainStore(cfg.Store)
	svc := newManagedConfigService(cfg.ReadConfig)
	svc.readBaseVersion = readBaseVersion
	svc.chainStore = chains
	svc.records = newHeldRecords(cfg.Store)
	srv := &ManagedServer{
		svc:            svc,
		listens:        listens,
		devices:        devices,
		recordIO:       newManagedRecordIO(cfg.Store),
		chains:         chains,
		now:            cfg.Clock.Now,
		source:         source,
		initialCertErr: certErr,
		certConfig:     ManagedServerConfig{Certificate: cfg.Certificate, Authority: cfg.Authority, AuthorityError: cfg.AuthorityError, LoadAuthority: cfg.LoadAuthority, TLSMaterialResolver: cfg.TLSMaterialResolver, Clock: cfg.Clock},
		acceptor:       cfg.Acceptor,
		pending:        make(map[string]struct{}),
		pushing:        make(map[string]struct{}),
		handshakes:     sourceaccess.NewLoginSlots(managedMaxHandshakes),
		notifyWake:     make(chan struct{}, 1),
		pushTaskWake:   make(chan struct{}, 1),
		writerMarks:    make(map[string][]*managedWriterMark),
		pendingNotices: make(map[string]*managedWriteNotice),
		pushAnswers:    make(map[string]*managedPushAnswer),
		pushTimeout:    ManagedPushTimeout,
		stopCh:         make(chan struct{}),
		setQueries:     newHistorySetQueryLimiter(),
		relay:          newManagedHubRelay(),
		mDeclared: reg.Gauge("ze_managed_clients_declared",
			"Number of managed fleet clients declared in the running hub configuration."),
		mConnected: reg.Gauge("ze_managed_clients_connected",
			"Number of managed fleet clients currently connected to the hub."),
		mHandshakesPending: reg.Gauge("ze_managed_handshakes_pending",
			"Number of unauthenticated managed client handshakes currently in progress."),
		mFetch: reg.CounterVec("ze_managed_config_fetch_total",
			"Managed config-fetch requests served, by result (served|current|no-config|error).", []string{managedMetricResult}),
		mPushed: reg.Counter("ze_managed_config_changed_pushed_total",
			"config-changed notifications pushed to connected managed clients."),
		mRecordWrites: reg.CounterVec("ze_managed_device_records_written_total",
			"Managed device history writes, by result (ok|failed).", []string{managedMetricResult}),
		mHeld: reg.CounterVec("ze_managed_config_held_total",
			"Copies of a held configuration managed clients sent, by result (stored|refused).", []string{managedMetricResult}),
		mChainMismatches: reg.Counter("ze_managed_chain_mismatches_total",
			"Managed configuration SHA-1 hash chain mismatches observed by the hub on client messages and replies."),
		mChainResyncs: reg.CounterVec("ze_managed_chain_resyncs_total",
			"Managed configuration hash chain resync outcomes observed by the hub, by method (diff|full|reanchor) and result (ok|failed).",
			[]string{managedMetricMethod, managedMetricResult}),
	}
	if cfg.SourceAccess != nil {
		srv.sourceAccess.Store(cfg.SourceAccess)
	} else {
		srv.sourceAccess.Store(openManagedPolicy())
	}
	srv.changes = NewManagedChangeCollector(ManagedChangeCollectorConfig{Now: srv.currentTime})
	srv.alarms = NewManagedAlarmStore(ManagedAlarmStoreConfig{
		Config:        alarmsCfg,
		Store:         cfg.Store,
		Clock:         cfg.Clock,
		Now:           srv.currentTime,
		OnChange:      srv.changes.RecordAlarmChange,
		ChangesActive: srv.changes.IsStarted,
	})
	if err := srv.alarms.ValidateRegistry(); err != nil {
		return nil, err
	}
	srv.history = NewManagedHistoryStore(ManagedHistoryStoreConfig{
		Config:          historyCfg,
		Store:           cfg.Store,
		Now:             srv.currentTime,
		DeclaredClients: len(devices),
		OnHealthChanged: srv.alarms.OnHistoryHealth,
	})
	auditStore, err := NewManagedAuditStore(ManagedAuditStoreConfig{
		Store:        cfg.Store,
		MaxEntries:   auditCfg.MaxEntries,
		Now:          srv.currentTime,
		KnownDevices: srv.knownDeviceNames,
	})
	if err != nil {
		return nil, err
	}
	srv.audit = auditStore
	tasksCfg := normalizeTasksConfig(cfg.Tasks)
	taskStore, err := NewManagedTaskStore(ManagedTaskStoreConfig{
		Store:         cfg.Store,
		MaxFinished:   tasksCfg.MaxFinished,
		Now:           srv.currentTime,
		OnChange:      srv.recordTaskChange,
		ChangesActive: srv.changes.IsStarted,
		HubVersion:    srv.currentHubVersionForTask,
	})
	if err != nil {
		return nil, err
	}
	srv.tasks = taskStore
	srv.relayRefusals = newRelayRefusalRecorder(cfg.Clock, srv.RecordAudit)
	svc.sampleInterval = srv.history.IntervalSeconds
	svc.onHeldCleared = srv.refreshDeviceConfigAlarm
	srv.mDeclared.Set(float64(len(devices)))
	return srv, nil
}

var errManagedAuthorityLoad = errors.New("load managed certificate authority")

// A successful load selects the daemon's signer for this server's lifetime.
// A failed load can be retried after the operator repairs the store.
func cachedManagedAuthority(load func() (plugin.Authority, error)) func() (plugin.Authority, error) {
	var mu sync.Mutex
	var authority plugin.Authority
	return func() (plugin.Authority, error) {
		mu.Lock()
		defer mu.Unlock()
		if authority != nil {
			return authority, nil
		}
		loaded, err := load()
		if err != nil {
			return nil, err
		}
		if loaded == nil {
			return nil, errors.New("the authority loader returned no signer")
		}
		authority = loaded
		return authority, nil
	}
}

// managedCertificate returns what answers the managed listener's certificate
// for each handshake, as tls.Config.GetCertificate.
//
// The CONFIGURED name is answered first and issuance is never reached when one
// is set. It FAILS CLOSED there: an unresolvable name returns an error and no
// certificate, and the caller disables the listener. Such a listener looks like
// a working deployment while the config names a real certificate, until a
// client refuses the handshake. pki.ServerTLSMaterial, the resolver injected
// here, fails closed for the same reason.
//
// A named certificate is answered UNCHANGED at every handshake. That material
// is the operator's, so Ze does not reissue it, and renewing it is the
// operator's job through the pki store.
//
// With no name the daemon's certificate authority issues the leaf, and
// ServingLeaf reissues it as it ages: a hub that runs longer than one leaf
// lives keeps presenting a valid certificate. The root is presented after the
// leaf (withAuthority). No authority is an error too: a
// self-signed leaf is one no client can validate and no operator can rotate.
func managedCertificate(cfg *ManagedServerConfig, current *managedCertSource) (*managedCertSource, error) {
	if len(cfg.Listeners) == 0 {
		return nil, errors.New("managed server: cannot resolve certificate without listeners")
	}
	if cfg.Certificate != "" {
		if cfg.TLSMaterialResolver == nil {
			var tb textbuf.Buffer
			tb.Str("managed server: certificate ").Str(cfg.Certificate).
				Str(" is configured but this hub resolves no certificate names")
			return nil, errors.New(tb.String())
		}
		certPEM, keyPEM, err := cfg.TLSMaterialResolver(cfg.Certificate)
		if err != nil {
			return nil, fmt.Errorf("certificate %s is not defined in pki: %w", cfg.Certificate, err)
		}
		pair, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			return nil, fmt.Errorf("certificate %s material does not parse: %w", cfg.Certificate, err)
		}
		return &managedCertSource{name: cfg.Certificate, get: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return &pair, nil }}, nil
	}
	if cfg.AuthorityError != nil {
		return nil, cfg.AuthorityError
	}

	addrs := make([]string, 0, len(cfg.Listeners))
	for _, listen := range cfg.Listeners {
		addrs = append(addrs, listen.Addr)
	}
	hosts := managedLeafHosts(addrs)
	if current != nil && current.name == "" && !slices.ContainsFunc(hosts, func(host string) bool { return !slices.Contains(current.hosts, host) }) {
		return current, nil
	}
	authority := cfg.Authority
	if authority == nil && cfg.LoadAuthority != nil {
		loaded, err := cfg.LoadAuthority()
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errManagedAuthorityLoad, err)
		}
		authority = loaded
	}
	if authority == nil {
		return nil, errors.New("managed server: no certificate name and no certificate authority")
	}
	leaf, err := plugin.NewServingLeaf(authority, managedLeafCommonName, hosts, cfg.Clock)
	if err != nil {
		return nil, fmt.Errorf("managed server: %w", err)
	}
	root, _ := pem.Decode(authority.CertificatePEM())
	if root == nil {
		return nil, errors.New("managed server: the certificate authority has no root certificate in PEM")
	}
	return &managedCertSource{hosts: hosts, get: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
		issued, err := leaf.Certificate(hello)
		if err != nil {
			return nil, err
		}
		return withAuthority(issued, root.Bytes), nil
	}}, nil
}

// withAuthority returns issued with the authority's root appended to the
// chain it presents. A client that already holds the root ignores it. A
// client told to trust on first use (ze init --hub-trust-first-use) has
// nothing else to learn the root from. issued is not modified: ServingLeaf
// answers the same certificate to every handshake until it reissues.
func withAuthority(issued *tls.Certificate, root []byte) *tls.Certificate {
	presented := *issued
	presented.Certificate = make([][]byte, 0, len(issued.Certificate)+1)
	presented.Certificate = append(presented.Certificate, issued.Certificate...)
	presented.Certificate = append(presented.Certificate, root)
	return &presented
}

// managedLeafHosts returns the SANs the issued leaf needs: the loopback every
// co-located client reaches, plus the host of each listen address that names
// one. An unspecified address (0.0.0.0 or ::) names no host a peer can verify,
// so it contributes nothing and the loopback stands for it.
func managedLeafHosts(addrs []string) []string {
	hosts := make([]string, 0, len(addrs)+1)
	hosts = append(hosts, managedLoopbackHost)
	for _, addr := range addrs {
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			continue
		}
		if host == "" {
			continue
		}
		if host == managedLoopbackHost {
			continue
		}
		if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
			continue
		}
		hosts = append(hosts, host)
	}
	return hosts
}

// Addrs returns the bound listener addresses (useful when a port-0 was requested,
// and for tests to discover the ephemeral port).
func (s *ManagedServer) Addrs() []net.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]net.Addr, 0, len(s.listeners))
	for _, bound := range s.listeners {
		out = append(out, bound.listener.Addr())
	}
	return out
}

// Start loads device history and binds each available address. A server with no
// bound address still publishes its registry and can accept a repairing reload.
// Each open store has one Fleet history writer. A caller replacing that server
// MUST wait for its Stop to return before starting the successor on the same store.
func (s *ManagedServer) Start(ctx context.Context) error {
	if err := s.loadDeviceRecords(); err != nil {
		return err
	}
	if s.chains != nil {
		s.chains.loadAll()
	}
	if s.history != nil {
		if err := s.history.LoadFromStore(); err != nil {
			if s.recordIO != nil && s.recordIO.subscription != nil {
				s.recordIO.subscription.Unsubscribe()
			}
			return err
		}
	}
	if s.alarms != nil {
		if err := s.alarms.LoadFromStore(); err != nil {
			if s.recordIO != nil && s.recordIO.subscription != nil {
				s.recordIO.subscription.Unsubscribe()
			}
			return err
		}
		if err := s.reconcileStartupAlarms(); err != nil {
			if s.recordIO != nil && s.recordIO.subscription != nil {
				s.recordIO.subscription.Unsubscribe()
			}
			return err
		}
		s.alarms.Tick(s.currentTime())
	}
	if s.audit != nil {
		if err := s.audit.LoadFromStore(); err != nil {
			if s.recordIO != nil {
				if s.recordIO.subscription != nil {
					s.recordIO.subscription.Unsubscribe()
				}
			}
			return err
		}
	}
	if s.tasks != nil {
		if err := s.tasks.LoadFromStore(); err != nil {
			if s.recordIO != nil {
				if s.recordIO.subscription != nil {
					s.recordIO.subscription.Unsubscribe()
				}
			}
			return err
		}
	}
	if s.recordIO != nil {
		s.detachConfigObserver = s.recordIO.store.SetWriteObserver(s.observeClientConfigWrite)
	}
	s.ctx, s.cancel = context.WithCancel(ctx)
	if s.audit != nil {
		// Use a non-canceled child context so Stop's s.audit.Stop() drains every
		// final device.disconnect entry enqueued while s.wg.Wait() finishes.
		s.audit.Start(context.WithoutCancel(s.ctx))
	}
	if s.tasks != nil {
		s.tasks.Start(context.WithoutCancel(s.ctx))
		s.wg.Go(s.pushTaskWorker)
	}
	s.ApplyManagedListeners(&ManagedListenerPlan{listens: s.listens, source: s.source, bindErr: s.initialCertErr, certificate: s.certConfig.Certificate})
	s.listens = nil
	if s.recordIO != nil {
		s.wg.Go(s.recordWriter) // long-lived: drains device history until cancellation
	}
	if s.history != nil {
		s.wg.Go(func() { s.history.runCheckpointLoop(s.ctx) }) // long-lived: checkpoints metric history and drains deletes
	}
	if s.alarms != nil {
		s.wg.Go(func() { s.alarms.RunLoop(s.ctx) }) // long-lived: evaluates offline deadlines and flushes alarm shards
	}
	for workerID := range managedNotifyWorkers {
		id := workerID
		s.wg.Go(func() { s.notifyWorker(id) }) // long-lived pool: drains config-changed pushes
	}
	s.wg.Go(s.closeOnDone) // long-lived: closes listeners on shutdown
	if bound := len(s.Addrs()); bound > 0 {
		managedLogger().Info("managed config server listening", "listeners", bound)
		if s.source != nil && s.source.name == "" {
			managedLogger().Info("managed config server: no certificate configured, so it serves a leaf issued by " +
				"this daemon's certificate authority. Export the root and name it in each client's pki ca block")
		}
	}
	publishManagedDoctor(s)
	return nil
}

// bindFailed logs one address Start could not bind and records it for doctor.
// A collision with the plugin acceptor is the condition the local
// hub-managed-listener check reports from the config, under its own code, so
// it is logged under that code and not recorded as unbound: one fault, one
// row. Any other failure is recorded with the kernel's error text.
func (s *ManagedServer) bindFailed(addr string, err error) {
	if s.collidesWithAcceptor(addr) {
		managedLogger().Error("managed listener disabled: the plugin acceptor already binds this address",
			"code", managedCodeCollision, "addr", addr, "error", err)
		return
	}
	s.doctor.recordUnbound(addr, err)
	managedLogger().Error("managed listener disabled: address unavailable",
		"code", CodeDoctorManagedListenerUnbound, "addr", addr, "error", err)
}

// collidesWithAcceptor reports whether addr asks for the socket the plugin
// acceptor holds, judged by plugin.HubAddressesCollide, the predicate the
// local collision check uses.
func (s *ManagedServer) collidesWithAcceptor(addr string) bool {
	host, portText, err := net.SplitHostPort(addr)
	// refuse-by-default: guards ManagedServer.bindFailed -- unparseable listen address cannot match the plugin acceptor, so bindFailed reports it as unbound.
	if err != nil {
		return false // Not host:port, so not the acceptor's address; the bind error says why.
	}
	port, err := strconv.ParseUint(portText, 10, 16)
	// refuse-by-default: guards ManagedServer.bindFailed -- non-numeric port cannot match the plugin acceptor, so bindFailed reports it as unbound.
	if err != nil {
		return false // Not a port the acceptor could hold; the bind error says why.
	}
	return plugin.HubAddressesCollide(s.acceptor, plugin.HubServerConfig{Host: host, Port: uint16(port)})
}

func (s *ManagedServer) acceptLoop(bound *managedBound) {
	var retry network.AcceptRetry
	for {
		conn, err := bound.listener.Accept()
		if err != nil {
			if s.ctx.Err() != nil {
				return // The server stopped.
			}
			if errors.Is(err, net.ErrClosed) {
				return // Reload removed the block.
			}
			managedLogger().Debug("managed accept error", "error", err)
			if !retry.Wait(s.ctx.Done()) {
				return // The server stopped during the pause.
			}
			continue
		}
		retry.Accepted()
		s.wg.Go(func() {
			s.handleConn(conn, bound)
		})
	}
}

// beginHandshake takes a handshake slot for conn, and waits for one when it has to
// (sourceaccess.LoginSlots). The caller calls release when the authentication of
// conn ends, and may call it again.
func (s *ManagedServer) beginHandshake(conn net.Conn) (release func(), ok bool) {
	leave, ok := s.handshakes.Enter(s.ctx, conn, func() { s.reportHandshakesFull(conn) })
	if !ok {
		return nil, false
	}
	s.mHandshakesPending.Inc()
	return sync.OnceFunc(func() {
		leave()
		s.mHandshakesPending.Dec()
	}), true
}

// handshakeWarnInterval is the least time between two lines about full handshake
// slots. Anybody who can reach the listener can fill them.
const handshakeWarnInterval = time.Minute

// reportHandshakesFull records for doctor that conn found every slot held.
func (s *ManagedServer) reportHandshakesFull(conn net.Conn) {
	holders := s.handshakes.Sources()
	now := s.now()
	s.doctor.recordHandshakeSaturated(now, holders)
	s.mu.Lock()
	due := s.handshakeWarnedAt.IsZero() || now.Sub(s.handshakeWarnedAt) >= handshakeWarnInterval
	if due {
		s.handshakeWarnedAt = now
	}
	s.mu.Unlock()
	if !due {
		return
	}
	managedLogger().Warn("managed handshake cap reached; a silent connection makes way or the new one waits",
		"code", CodeDoctorManagedHandshakeSaturated, "cap", managedMaxHandshakes,
		"remote", conn.RemoteAddr().String(), "holders", len(holders))
}

// handleConn authenticates one managed client against clients, the entries of
// the server block whose listener accepted it, releases its handshake slot as
// soon as authentication finishes, and serves its RPCs until it disconnects. A
// panic while it does so is contained here: the deferred cleanup below has
// already closed the connection and released the client's name when the
// boundary runs, and the server keeps serving every other client.
func (s *ManagedServer) handleConn(conn net.Conn, bound *managedBound) {
	releaseHandshake, admitted := s.beginHandshake(conn)
	if !admitted {
		conn.Close() //nolint:errcheck,gosec // no slot came, or the server stops
		return
	}
	defer releaseHandshake()

	defer managedPanics().client.Contain(
		func() taskguard.Context {
			return taskguard.Context{Unit: "managed client connection from " + conn.RemoteAddr().String()}
		},
		func(*taskguard.Panic) {
			conn.Close() //nolint:errcheck,gosec // closes a connection the panic hit before the MuxConn owned it
		},
	)

	authCtx, cancel := context.WithTimeout(s.ctx, managedAuthTimeout)
	defer cancel()

	// Per-client secret only: no shared-secret fallback (empty sharedSecret), so an
	// unknown name cannot connect: AuthenticateWithLookup refuses an empty
	// expected token. The secret is looked up among THIS listener's clients, so
	// a client another server block declares is unknown here. The name is taken
	// ONLY from the authenticated session, never from a later request payload
	// (config isolation: a client can only fetch its own config).
	var verifiedSecret string
	lookup := func(name string) (string, bool) {
		s.mu.Lock()
		defer s.mu.Unlock()
		secret, ok := bound.clients[name]
		verifiedSecret = secret
		return secret, ok
	}
	listenerAddr := bound.listener.Addr().String()
	name, err := pluginipc.AuthenticateWithLookup(authCtx, conn, "", lookup)
	releaseHandshake()
	if err != nil {
		s.authRefused(conn.RemoteAddr().String(), listenerAddr, err, lookup)
		return // AuthenticateWithLookup already closed conn on failure.
	}

	// The accept loop binds TCP listeners. Record the host without its
	// ephemeral port so a later handshake from the same device can be joined.
	remote, err := netip.ParseAddrPort(conn.RemoteAddr().String())
	if err != nil {
		s.authRefused(conn.RemoteAddr().String(), listenerAddr, err, lookup)
		conn.Close() //nolint:errcheck,gosec // cannot identify the remote endpoint
		return
	}
	rc := rpc.NewConnWithMaxRead(conn, conn, managedReadMax)
	rc.SetLabel("managed device " + name) // Before the mux starts the reader, which reads the label.
	mc := rpc.NewMuxConn(rc)
	defer mc.Close() //nolint:errcheck // cleanup
	if regErr := s.admitOnListener(name, remote.Addr(), mc, bound, verifiedSecret); regErr != nil {
		if errors.Is(regErr, ErrDuplicateClient) {
			s.recordDeclaredRejection(name, ManagedRejectNameConnected, regErr.Error())
			managedLogger().Warn("managed client rejected", "code", CodeDoctorManagedClientRejected,
				"name", name, "error", regErr)
		} else {
			s.authRefused(conn.RemoteAddr().String(), listenerAddr, regErr, lookup)
		}
		return
	}
	s.doctor.clearAddress(remote.Addr().Unmap().String())
	defer s.disconnectDevice(name, mc)
	stopRelayEvents := s.attachRelayEvents(mc)
	defer stopRelayEvents()
	s.mConnected.Inc()
	defer s.mConnected.Dec()

	managedLogger().Info("managed client connected", "name", name)
	s.serve(name, mc)
	if readErr := rc.Err(); errors.Is(readErr, rpc.ErrMessageTooLong) {
		s.recordDeclaredRejection(name, ManagedRejectOversize, readErr.Error())
		managedLogger().Warn("managed client sent oversize line; closing connection",
			"code", CodeDoctorManagedClientRejected, "name", name, "error", readErr)
	}
	managedLogger().Info("managed client disconnected", "name", name)
}

// managedSession is what the hub remembers of one client connection between
// its requests. serve owns it and handles one request at a time, so it needs
// no lock, and it ends with the connection.
type managedSession struct {
	// fetched is the version the client named in its last config-fetch on
	// this connection, the configuration it runs; empty before its first
	// fetch.
	fetched string
	// pendingVersion, pendingChain, and pendingMode record the target offered
	// by the most recent non-current config-fetch reply so handleConfigAck can
	// verify and persist the hub's SHA-1 chain head.
	pendingVersion string
	pendingChain   string
	pendingMode    string
	// lastDiffReason records why the previous diff attempt was unavailable or
	// fell back, so a subsequent full-replay failure can report both causes.
	lastDiffReason string
	// lastReport records the hub time of the last accepted report per RPC
	// method on this connection so handleReport can enforce MinInterval.
	lastReport map[string]time.Time
}

func (ms *managedSession) clearPending() {
	ms.pendingVersion = ""
	ms.pendingChain = ""
	ms.pendingMode = ""
	ms.lastDiffReason = ""
}

// serve reads inbound RPCs from a connected client until disconnect or shutdown.
func (s *ManagedServer) serve(name string, mc *rpc.MuxConn) {
	var session managedSession
	for {
		select {
		case req, ok := <-mc.Requests():
			if !ok {
				return
			}
			s.handleRequest(name, mc, req, &session)
		case <-mc.Done():
			return
		case <-s.ctx.Done():
			return
		}
	}
}

// handleRequest answers one request of client name on mc. session is that
// connection's memory, which only serve's loop passes.
func (s *ManagedServer) handleRequest(name string, mc *rpc.MuxConn, req *rpc.Request, session *managedSession) {
	s.recordSessionHeard(name, mc)
	switch req.Method {
	case fleet.VerbConfigFetch:
		var fr fleet.ConfigFetchRequest
		if len(req.Params) > 0 {
			if err := json.Unmarshal(req.Params, &fr); err != nil {
				_ = mc.SendError(s.ctx, req.ID, "bad config-fetch payload")
				return
			}
		}
		if !deviceIdentifiersFit(fr.Version, fr.ChainHash) {
			_ = mc.SendError(s.ctx, req.ID, "bad config-fetch payload: version or chain-hash is longer than 64 bytes")
			return
		}
		if err := s.checkActiveSession(name, mc, "config-fetch"); err != nil {
			s.mFetch.With("error").Inc()
			_ = mc.SendError(s.ctx, req.ID, err.Error())
			return
		}
		session.fetched = fr.Version
		resp, diffReason, err := s.svc.handleConfigFetchWithReason(name, fr)
		if fenceErr := s.recordFetch(name, mc, fr.Version, resp, err); fenceErr != nil {
			s.mFetch.With("error").Inc()
			_ = mc.SendError(s.ctx, req.ID, fenceErr.Error())
			return
		}
		// What the device states of the relay does not depend on whether the hub
		// can read its configuration, so it is recorded before that answer.
		if fenceErr := s.recordRelayState(name, mc, "config-fetch", fr.Relay); fenceErr != nil {
			s.mFetch.With("error").Inc()
			_ = mc.SendError(s.ctx, req.ID, fenceErr.Error())
			return
		}
		if err != nil {
			s.mFetch.With("error").Inc()
			var tb textbuf.Buffer
			tb.Str("config-fetch: ").Err(err)
			s.recordDevicePushAnswer(name, PushAnswerEvent{
				Device:     name,
				IsFetchErr: true,
				Reason:     tb.String(),
				At:         s.currentTime().UTC(),
			})
			_ = mc.SendError(s.ctx, req.ID, tb.String())
			return
		}
		s.applyFetchOutcome(name, fr, resp, diffReason, session)
		if err := mc.SendResult(s.ctx, req.ID, resp); err != nil {
			s.noteConfigFetchDeliveryFailure(name, mc, err)
		}

	case fleet.VerbConfigAck:
		if len(req.Params) == 0 {
			_ = mc.SendError(s.ctx, req.ID, "bad config-ack payload")
			return
		}
		var ack fleet.ConfigAck
		if err := json.Unmarshal(req.Params, &ack); err != nil {
			_ = mc.SendError(s.ctx, req.ID, "bad config-ack payload")
			return
		}
		if !deviceIdentifiersFit(ack.Version, ack.ChainHash, ack.RejectKind) {
			_ = mc.SendError(s.ctx, req.ID, "bad config-ack payload: version, chain-hash or reject-kind is longer than 64 bytes")
			return
		}
		expectedChain, err := s.handleConfigAck(name, mc, ack, session)
		if err != nil {
			_ = mc.SendError(s.ctx, req.ID, err.Error())
			return
		}
		_ = mc.SendResult(s.ctx, req.ID, fleet.ManagedReply{ChainHash: expectedChain})

	case fleet.VerbConfigHeld:
		s.handleConfigHeld(name, mc, req)

	case fleet.VerbFleetAuditReceipts:
		s.handleFleetAuditReceipts(name, mc, req)

	case fleet.VerbPing:
		var pr fleet.PingRequest
		if len(req.Params) > 0 {
			if err := json.Unmarshal(req.Params, &pr); err != nil {
				_ = mc.SendError(s.ctx, req.ID, "bad ping payload")
				return
			}
		}
		if err := s.checkActiveSession(name, mc, "ping"); err != nil {
			_ = mc.SendError(s.ctx, req.ID, err.Error())
			return
		}
		// A ping that states nothing is one of a device that cannot relay, and
		// says nothing new: its fetch already said so.
		if pr.Relay != nil {
			if err := s.recordRelayState(name, mc, "ping", pr.Relay); err != nil {
				_ = mc.SendError(s.ctx, req.ID, err.Error())
				return
			}
		}
		expected, hasExpected := s.svc.ExpectedChainHash(name)
		if pr.ChainHash != "" && hasExpected {
			// Re-check session fencing after ExpectedChainHash storage I/O before
			// mutating mismatch counters or clearing open resync failures.
			if err := s.checkActiveSession(name, mc, "ping"); err != nil {
				_ = mc.SendError(s.ctx, req.ID, err.Error())
				return
			}
			if pr.ChainHash == expected {
				s.clearChainResyncFailure(name)
			} else {
				s.incChainMismatches()
			}
		}
		_ = mc.SendResult(s.ctx, req.ID, fleet.ManagedReply{ChainHash: expected})

	default:
		if recv, ok := lookupManagedReportReceiver(req.Method); ok {
			s.handleReport(name, mc, req, session, recv)
			return
		}
		// Unknown methods are answered with an error, for forward compatibility.
		var tb textbuf.Buffer
		tb.Str("unknown method: ").Str(req.Method)
		_ = mc.SendError(s.ctx, req.ID, tb.String())
	}
}

// managedIdentifierMax bounds a version, a chain hash or a reject kind a device
// names. The longest one a Ze device sends is the 40-character chain hash. A
// longer one is refused and not cut: a cut identifier names something else.
const managedIdentifierMax = 64

// deviceIdentifiersFit reports whether every value is at most managedIdentifierMax
// bytes, so the hub can keep it in the device record, the tasks and the audit.
func deviceIdentifiersFit(values ...string) bool {
	for _, value := range values {
		if len(value) > managedIdentifierMax {
			return false
		}
	}
	return true
}

// managedConfigFetchFix is the executable YANG command operators run to inspect
// a managed client whose config-fetch reply could not be delivered.
const managedConfigFetchFix = "ze show fleet devices"

// configFetchSessionEnded reports whether the managed hub is stopping or the
// client's MuxConn is already closed.
func (s *ManagedServer) configFetchSessionEnded(mc *rpc.MuxConn, err error) bool {
	if s.ctx != nil {
		if s.ctx.Err() != nil {
			return true
		}
	}
	if mc != nil {
		select {
		case <-mc.Done():
			return true
		default:
		}
	}
	return isClosedConnErr(err)
}

// noteConfigFetchDeliveryFailure records a failed config-fetch SendResult to
// managed client name. When the hub is stopping or the client connection is
// already closed, it logs at Debug because serve tears down the session; when
// the client connection is still live, it warns under
// CodeDoctorManagedConfigFetchUndelivered and raises a rate-limited report-bus
// event without exposing any client secret.
func (s *ManagedServer) noteConfigFetchDeliveryFailure(name string, mc *rpc.MuxConn, err error) {
	clientName := name
	if clientName == "" {
		clientName = "unknown-managed-client"
	}
	if s.configFetchSessionEnded(mc, err) {
		// refuse-by-default: guards ManagedServer.serve -- hub stopping or managed client connection already closed; serve tears down the client session
		managedLogger().Debug("send config-fetch result skipped on closed or stopping session",
			"name", clientName, "error", err)
		return
	}
	var msg textbuf.Buffer
	msg.Str("hub could not deliver config-fetch reply to live managed client ").Str(clientName).
		Str(": ").Err(err).
		Str("; the client keeps its previous configuration until it retries or reconnects")
	managedLogger().Warn("hub could not deliver config-fetch reply to live managed client; the client keeps its previous configuration until it retries or reconnects",
		"code", CodeDoctorManagedConfigFetchUndelivered,
		"name", clientName,
		"error", err,
		"fix", managedConfigFetchFix)
	report.RaiseErrorFixOnce(managedReportSource, CodeDoctorManagedConfigFetchUndelivered,
		fitSubject(clientName), report.FitMessage(msg.String()),
		busFix(managedConfigFetchFix, fixShowErrors), rpc.ReportRaiseWindow)
}

// handleConfigAck records what client name's config-ack says and returns the
// hub's expected SHA-1 chain head for the reply. ok:true clears its refusal
// and its held record and persists the hub chain head only when ack.ChainHash
// matches the confirmed pending target (or current anchor after hold/adopt). A
// holding refusal clears any open resync-failed state because config-diverged
// owns holding clients. A non-holding refusal splits by ack.RejectKind: verify
// (or empty) opens config-rejected and clears resync-failed, while commit and
// resync record a ManagedResyncFailure for config-resync-failed and doctor
// without opening config-rejected.
func (s *ManagedServer) handleConfigAck(name string, mc *rpc.MuxConn, ack fleet.ConfigAck, session *managedSession) (string, error) {
	if err := s.checkActiveSession(name, mc, "config-ack"); err != nil {
		return "", err
	}
	if session == nil {
		session = &managedSession{}
	}
	ackAt := s.currentTime().UTC()
	// A Ze device cuts its text before it sends it. Another one may not, and the
	// hub keeps this one in the last answer of the device, a task and the log. The
	// registry and doctor cut ack.Error to their own bound.
	ackText := fleet.BoundAckError(ack.Error)
	if ack.Version == "" && !ack.OK {
		s.recordDevicePushAnswer(name, PushAnswerEvent{
			Device:     name,
			Uncompared: true,
			Reason:     ackText,
			At:         ackAt,
		})
	}
	if ack.OK {
		if err := s.recordAck(name, mc, ack, ManagedAckApplied); err != nil {
			return "", err
		}
		s.doctor.clearRejected(name)
		// Re-check session fencing before clearing held storage outside s.mu.
		if err := s.checkActiveSession(name, mc, "config-ack"); err != nil {
			return "", err
		}
		if err := s.svc.records.clear(name); err != nil {
			managedLogger().Warn("the hub could not remove the held copy of a managed client that applied its config",
				"code", diagnostic.CodeDoctorStoreIntegrity, "name", name, "error", err)
		}
		s.applyAckChainState(name, ack, session)
		if err := s.checkActiveSession(name, mc, "config-ack"); err == nil {
			s.refreshDeviceConfigAlarm(name)
		}
		var ackMeta map[string]string
		if s.tasks != nil {
			if taskID := s.tasks.ActiveTaskIDForDevice(name); taskID != "" {
				ackMeta = map[string]string{"task": taskID}
			}
		}
		s.recordAudit(FleetAuditEntry{
			Type:     FleetAuditConfigAck,
			Device:   name,
			Actor:    fleetAuditActorHub,
			Surface:  fleetAuditSurfaceSession,
			Outcome:  FleetAuditOutcomeSuccess,
			Version:  ack.Version,
			Metadata: ackMeta,
		})
		s.recordDevicePushAnswer(name, PushAnswerEvent{
			Device:  name,
			OK:      true,
			Version: ack.Version,
			At:      ackAt,
		})
		managedLogger().Info("managed client applied config", "name", name, "version", ack.Version)
		expected, _ := s.svc.ExpectedChainHash(name)
		return expected, nil
	}
	if ack.Holding {
		s.clearChainResyncFailure(name)
	}
	if s.holdShownFromCopy(name, ack, session.fetched) {
		if err := s.recordAck(name, mc, ack, ManagedAckHolding); err != nil {
			return "", err
		}
		s.doctor.clearRejected(name)
		s.refreshDeviceConfigAlarm(name)
		s.recordConfigRejectAudit(name, ack)
		if ack.Version != "" {
			s.recordDevicePushAnswer(name, PushAnswerEvent{
				Device:  name,
				Holding: true,
				Version: ack.Version,
				Reason:  ackText,
				At:      ackAt,
			})
		}
		managedLogger().Info("managed client holds a configuration of its own, and the hub keeps a copy of it",
			"name", name, "version", ack.Version)
		expected, _ := s.svc.ExpectedChainHash(name)
		return expected, nil
	}
	if err := s.recordAck(name, mc, ack, ManagedAckRefused); err != nil {
		return "", err
	}
	s.recordConfigRejectAudit(name, ack)
	if ack.Version != "" {
		s.recordDevicePushAnswer(name, PushAnswerEvent{
			Device:  name,
			Holding: ack.Holding,
			Version: ack.Version,
			Reason:  ackText,
			At:      ackAt,
		})
	}
	if !ack.Holding && isResyncRejectKind(ack.RejectKind) {
		s.doctor.clearRejected(name)
		s.recordAckResyncFailure(name, ack, session, ackText)
		s.refreshDeviceConfigAlarm(name)
		expected, _ := s.svc.ExpectedChainHash(name)
		return expected, nil
	}
	s.clearChainResyncFailure(name)
	s.recordDeclaredRejection(name, ManagedRejectConfigRejected, ack.Error)
	s.refreshDeviceConfigAlarm(name)
	managedLogger().Warn("managed client rejected config", "code", CodeDoctorManagedClientRejected,
		"name", name, "error", ackText)
	expected, _ := s.svc.ExpectedChainHash(name)
	return expected, nil
}

func (s *ManagedServer) applyAckChainState(name string, ack fleet.ConfigAck, session *managedSession) {
	if ack.ChainHash == "" {
		session.clearPending()
		s.clearChainResyncFailure(name)
		return
	}
	if session.pendingVersion != "" {
		if ack.Version == session.pendingVersion && ack.ChainHash == session.pendingChain && fleet.ValidChainHash(ack.ChainHash) {
			_ = s.chains.put(name, fleet.ChainState{Version: ack.Version, Chain: ack.ChainHash})
			s.incChainResync(resyncMetricMethod(session.pendingMode), "ok")
			session.clearPending()
			s.clearChainResyncFailure(name)
			return
		}
		s.incChainMismatches()
		s.recordAckResyncFailure(name, ack, session, "applied chain hash mismatch")
		return
	}
	if !fleet.ValidChainHash(ack.ChainHash) {
		s.incChainMismatches()
		return
	}
	if s.svc == nil {
		return
	}
	if s.svc.readConfig == nil {
		return
	}
	data, err := s.svc.readConfig(name)
	if err != nil {
		return
	}
	if fleet.VersionHash(data) != ack.Version {
		s.incChainMismatches()
		return
	}
	anchor := fleet.FoldFull(data)
	existing, hasExisting := s.chains.get(name)
	matchesCurrent := ack.ChainHash == anchor || (hasExisting && existing.Version == ack.Version && ack.ChainHash == existing.Chain)
	if !matchesCurrent {
		s.incChainMismatches()
		return
	}
	_ = s.chains.put(name, fleet.ChainState{Version: ack.Version, Chain: ack.ChainHash})
	s.incChainResync("reanchor", "ok")
	s.clearChainResyncFailure(name)
}

func (s *ManagedServer) recordAckResyncFailure(name string, ack fleet.ConfigAck, session *managedSession, fullReason string) {
	expectedChain := session.pendingChain
	if expectedChain == "" {
		expectedChain, _ = s.svc.ExpectedChainHash(name)
	}
	diffReason := session.lastDiffReason
	if diffReason == "" && session.pendingMode == fleet.FetchModeDiff {
		diffReason = fullReason
	}
	failure := ManagedResyncFailure{
		FailedAt:      s.currentTime().UTC(),
		DiffReason:    fleet.BoundAckError(diffReason),
		FullReason:    fleet.BoundAckError(fullReason),
		ClientChain:   ack.ChainHash,
		ExpectedChain: expectedChain,
	}
	if s.chains != nil {
		s.chains.recordResyncFailure(name, failure)
	}
	if s.alarms != nil {
		s.alarms.OnChainResyncState(name, &failure)
	}
	s.incChainResync(resyncMetricMethod(session.pendingMode), "failed")
	managedLogger().Warn("managed client configuration hash chain resync failed",
		"code", CodeDoctorManagedChainDrift, "name", name, "reject-kind", ack.RejectKind,
		"client-chain", ack.ChainHash, "expected-chain", expectedChain, "error", failure.FullReason,
		"fix", managedChainDoctorFix)
}

func (s *ManagedServer) clearChainResyncFailure(name string) {
	cleared := false
	if s.chains != nil {
		cleared = s.chains.clearResyncFailure(name)
	}
	if cleared && s.alarms != nil {
		s.alarms.OnChainResyncState(name, nil)
	}
}

func (s *ManagedServer) incChainMismatches() {
	if s.mChainMismatches != nil {
		s.mChainMismatches.Inc()
	}
}

func (s *ManagedServer) incChainResync(method, result string) {
	if s.mChainResyncs != nil {
		s.mChainResyncs.With(method, result).Inc()
	}
}

func isResyncRejectKind(kind string) bool {
	if kind == fleet.RejectKindCommit {
		return true
	}
	return kind == fleet.RejectKindResync
}

func resyncMetricMethod(mode string) string {
	if mode == fleet.FetchModeDiff {
		return fleet.FetchModeDiff
	}
	return fleet.FetchModeFull
}

// holdShownFromCopy reports whether a refusing ack is a hold the hub shows
// from the copy it keeps: the client says it holds, and the record is a copy
// of fetched, the version the client named in its last config-fetch, the one
// it runs. A record of an older version is not the hold the client reports:
// its newer copy was refused or too large to send, so the hub keeps no copy
// of what it runs, and the ack is recorded as a refusal. A record that cannot
// be read is logged and answers false, so the hold is recorded as a refusal
// rather than shown nowhere.
func (s *ManagedServer) holdShownFromCopy(name string, ack fleet.ConfigAck, fetched string) bool {
	if !ack.Holding {
		return false
	}
	held, err := s.svc.records.version(name)
	// refuse-by-default: guards ManagedServer.handleConfigAck -- unreadable held record fails closed so the hold is recorded as a refusal rather than hidden.
	if err != nil {
		managedLogger().Warn("the hub could not read the held copy of a managed client that holds",
			"code", diagnostic.CodeDoctorStoreIntegrity, "name", name, "error", err)
		return false
	}
	return held != "" && held == fetched
}

// NotifyConfigChanged marks the named client as owed a config-changed push. It
// is non-blocking and safe to call from the storage write path: the round-trip
// runs on a notifyWorker. The mark is kept until a worker takes it, so a burst
// of writes never loses one, and several writes for one client before a worker
// reaches it become one push. A client that is not connected is not marked: it
// fetches the latest config when it connects.
func (s *ManagedServer) recordSessionHeard(name string, mc *rpc.MuxConn) {
	now := s.currentTime().UTC()
	s.mu.Lock()
	device := s.devices[name]
	if device != nil {
		if mc == nil || device.conn == mc {
			device.lastHeardAt = now
		}
	}
	s.mu.Unlock()
}

func (s *ManagedServer) removePendingLocked(name string) {
	if _, ok := s.pending[name]; !ok {
		return
	}
	delete(s.pending, name)
	for i, queued := range s.pendingOrder {
		if queued == name {
			s.pendingOrder = slices.Delete(s.pendingOrder, i, i+1)
			return
		}
	}
}

func (s *ManagedServer) NotifyConfigChanged(name string) {
	s.mu.Lock()
	device := s.devices[name]
	connected := device != nil && device.conn != nil
	if device != nil {
		device.connectedAtWrite = connected
	}
	if connected {
		if _, queued := s.pending[name]; !queued {
			s.pending[name] = struct{}{}
			s.pendingOrder = append(s.pendingOrder, name)
		}
	}
	s.mu.Unlock()
	if connected {
		s.wakeNotifyWorker()
	}
}

// wakeNotifyWorker leaves the one wake token for a notifyWorker. A token
// already there means a worker is about to look at pending, which is enough.
func (s *ManagedServer) wakeNotifyWorker() {
	select {
	case s.notifyWake <- struct{}{}:
	default: // A wake is already waiting to be read.
	}
}

func (s *ManagedServer) takePendingForWorkerWithTime(workerID int) (string, time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.currentTime().UTC()
	chosenIdx := -1
	oldestFreeIdx := -1
	preferHeard := workerID < managedNotifyWorkers-1
	for i, name := range s.pendingOrder {
		if _, busy := s.pushing[name]; busy {
			continue // pushDone wakes a worker for it once that push ends.
		}
		if oldestFreeIdx < 0 {
			oldestFreeIdx = i
		}
		if !preferHeard {
			chosenIdx = i
			break
		}
		device := s.devices[name]
		if device == nil {
			continue
		}
		if device.lastHeardAt.IsZero() {
			continue
		}
		if now.Sub(device.lastHeardAt) <= managedHeardWindow {
			chosenIdx = i
			break
		}
	}
	if chosenIdx < 0 {
		chosenIdx = oldestFreeIdx
	}
	if chosenIdx < 0 {
		return "", time.Time{}, false
	}
	name := s.pendingOrder[chosenIdx]
	delete(s.pending, name)
	s.pendingOrder = slices.Delete(s.pendingOrder, chosenIdx, chosenIdx+1)
	s.pushing[name] = struct{}{}
	if device := s.devices[name]; device != nil {
		device.lastNoticeSentAt = now
	}
	if len(s.pendingOrder) > 0 {
		s.wakeNotifyWorker()
	}
	return name, now, true
}

func (s *ManagedServer) takePendingForWorker(workerID int) (string, bool) {
	name, _, ok := s.takePendingForWorkerWithTime(workerID)
	return name, ok
}

// pushDone ends the push takePendingForWorker started for name. It MUST be called
// after takePendingForWorker returned that name. A change written while the push was
// in flight left the client in pending, so a worker is woken for what remains.
func (s *ManagedServer) pushDone(name string) {
	s.mu.Lock()
	delete(s.pushing, name)
	remaining := len(s.pendingOrder)
	s.mu.Unlock()
	if remaining > 0 {
		s.wakeNotifyWorker()
	}
}

// notifyWorker delivers the pushes owed to connected clients, one at a time.
// A long-lived goroutine started by Start; Stop ends it through the context.
func (s *ManagedServer) notifyWorker(workerID int) {
	for {
		select {
		case <-s.notifyWake:
			s.pushPending(workerID)
		case <-s.ctx.Done():
			return
		}
	}
}

// pushPending pushes to every client owed a push that no other worker is
// busy with, until none is left. The loop ends because each turn removes one
// name from pending, which holds connected clients only.
func (s *ManagedServer) pushPending(workerID int) {
	for {
		name, takenAt, owed := s.takePendingForWorkerWithTime(workerID)
		if !owed {
			return
		}
		s.pushConfigChangedWithTime(name, takenAt)
		s.pushDone(name)
	}
}

// pushConfigChanged sends a config-changed notification to the named client if it is
// currently connected. A no-op for a client that is not connected (it will fetch the
// latest config on its next connect).
//
// A connected client that does not accept the notification is disconnected. It
// would otherwise stay connected on its previous config with nothing left to
// tell it: closing the connection makes it reconnect, and a client fetches its
// config each time it connects.
func (s *ManagedServer) pushConfigChangedWithTime(name string, takenAt time.Time) {
	s.mu.Lock()
	device := s.devices[name]
	var mc *rpc.MuxConn
	if device != nil {
		mc = device.conn
	}
	s.mu.Unlock()
	if mc == nil {
		s.enqueuePushTaskEvent(&pushTaskEvent{
			kind: pushEventNoticeOutcome,
			outcome: PushNoticeOutcomeEvent{
				Device:                 name,
				TakenAt:                takenAt,
				DisconnectedBeforeSend: true,
			},
		})
		return // A disconnected client will fetch when it reconnects.
	}
	changed, err := s.svc.BuildConfigChanged(name)
	if err != nil {
		var cause textbuf.Buffer
		cause.Str("building the notification failed: ").Err(err)
		notifyDropped(name, cause.String())
		s.enqueuePushTaskEvent(&pushTaskEvent{
			kind: pushEventNoticeOutcome,
			outcome: PushNoticeOutcomeEvent{
				Device:             name,
				TakenAt:            takenAt,
				NotifyDroppedCause: cause.String(),
			},
		})
		return
	}
	// Bound the round-trip: a client that accepts the notification but never replies
	// must not stall this worker indefinitely (mux.CallRPC returns ctx.Err() on
	// deadline). The worker pool means one stalled client does not delay others.
	pushCtx, cancel := context.WithTimeout(s.ctx, s.pushTimeout)
	defer cancel()
	raw, err := mc.CallRPC(pushCtx, fleet.VerbConfigChanged, changed)
	if err == nil {
		s.recordSessionHeard(name, mc)
		s.mPushed.Inc()
		var pushMeta map[string]string
		if s.tasks != nil {
			if taskID := s.tasks.ActiveTaskIDForDevice(name); taskID != "" {
				pushMeta = map[string]string{"task": taskID}
			}
		}
		s.recordAudit(FleetAuditEntry{
			Type:     FleetAuditConfigPush,
			Device:   name,
			Actor:    fleetAuditActorHub,
			Surface:  fleetAuditSurfaceSession,
			Outcome:  FleetAuditOutcomeSuccess,
			Version:  changed.Version,
			Metadata: pushMeta,
		})
		s.enqueuePushTaskEvent(&pushTaskEvent{
			kind: pushEventNoticeOutcome,
			outcome: PushNoticeOutcomeEvent{
				Device:        name,
				NoticeVersion: changed.Version,
				TakenAt:       takenAt,
				OK:            true,
			},
		})
		if reply, decErr := fleet.DecodeManagedReply(raw); decErr == nil {
			if reply.ChainHash != "" && changed.ChainHash != "" && reply.ChainHash != changed.ChainHash {
				s.incChainMismatches()
			}
		}
		return
	}
	if s.ctx.Err() != nil {
		s.enqueuePushTaskEvent(&pushTaskEvent{
			kind: pushEventNoticeOutcome,
			outcome: PushNoticeOutcomeEvent{
				Device:         name,
				NoticeVersion:  changed.Version,
				TakenAt:        takenAt,
				ServerStopping: true,
			},
		})
		return // The server is stopping, which is not a fault of this client.
	}
	// The error can be the device's own answer, so its text is cut like an ack's.
	sendErr := fleet.BoundAckError(strings.ToValidUTF8(err.Error(), "\uFFFD"))
	var cause textbuf.Buffer
	cause.Str("the push failed: ").Str(sendErr)
	closeErr := mc.Close()
	closeErrText := ""
	if closeErr == nil {
		cause.Str("; the hub closed its connection, so it fetches the config when it reconnects")
	} else {
		closeErrText = closeErr.Error()
		cause.Str("; the hub could not close its connection: ").Err(closeErr)
	}
	notifyDropped(name, cause.String())
	s.enqueuePushTaskEvent(&pushTaskEvent{
		kind: pushEventNoticeOutcome,
		outcome: PushNoticeOutcomeEvent{
			Device:        name,
			NoticeVersion: changed.Version,
			TakenAt:       takenAt,
			SendErr:       sendErr,
			CloseErr:      closeErrText,
		},
	})
}

// closeOnDone closes all listeners when the server context is canceled, unblocking
// the accept loops. A single long-lived goroutine started by Start.
func (s *ManagedServer) closeOnDone() {
	<-s.ctx.Done()
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	for _, bound := range s.listeners {
		bound.listener.Close() //nolint:errcheck,gosec // shutdown cleanup
	}
}

// connectedClients returns the names of currently connected managed clients. Internal
// (used by tests to observe connection state); the live count is exposed to operators
// via the ze_managed_clients_connected gauge.
func (s *ManagedServer) connectedClients() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for name, device := range s.devices {
		if device.conn != nil {
			out = append(out, name)
		}
	}
	return out
}

// Stop closes sessions, waits for serving goroutines and flushes device history.
// The caller MUST allow Stop to finish before reusing or closing the store.
func (s *ManagedServer) applyFetchOutcome(name string, fr fleet.ConfigFetchRequest, resp fleet.ConfigFetchResponse, diffReason string, session *managedSession) {
	switch resp.Status {
	case managedFetchStatusCurrent:
		s.mFetch.With(managedFetchStatusCurrent).Inc()
		session.clearPending()
		if !resp.Reanchor {
			s.clearChainResyncFailure(name)
		}
		s.recordDevicePushAnswer(name, PushAnswerEvent{
			Device:    name,
			IsCurrent: true,
			Holding:   s.deviceIsHolding(name),
			Version:   fr.Version,
			At:        s.currentTime().UTC(),
		})
	case fleet.FetchStatusNoConfig:
		s.mFetch.With(fleet.FetchStatusNoConfig).Inc()
		session.clearPending()
	default:
		s.mFetch.With("served").Inc()
		prevMode := session.pendingMode
		session.pendingVersion = resp.Version
		session.pendingChain = resp.ChainHash
		session.pendingMode = resp.Mode
		if fr.Resync == fleet.ResyncModeFull {
			if session.lastDiffReason == "" {
				if prevMode == fleet.FetchModeDiff {
					session.lastDiffReason = "diff verification or apply failed on client"
				} else {
					session.lastDiffReason = "client requested full replay"
				}
			}
		} else {
			session.lastDiffReason = diffReason
		}
		fetchMode := resp.Mode
		if fetchMode == "" {
			fetchMode = fleet.FetchModeFull
		}
		s.recordAudit(FleetAuditEntry{
			Type:            FleetAuditConfigFetch,
			Device:          name,
			Actor:           fleetAuditActorHub,
			Surface:         fleetAuditSurfaceSession,
			Outcome:         FleetAuditOutcomeSuccess,
			Version:         resp.Version,
			PreviousVersion: fr.Version,
			Metadata:        map[string]string{"mode": fetchMode},
		})
	}
}

func (s *ManagedServer) Stop() {
	s.stopOnce.Do(func() {
		if s.stopCh != nil {
			close(s.stopCh)
		}
		if s.detachConfigObserver != nil {
			s.detachConfigObserver()
		}
		if s.cancel != nil {
			s.cancel()
		}
		s.wg.Wait()
		s.stopDeviceRecords() // final disconnects may follow writer cancellation
		if s.relayRefusals != nil {
			s.relayRefusals.Stop()
		}
		if s.audit != nil {
			s.audit.Stop()
		}
		if s.tasks != nil {
			s.tasks.Stop()
		}
		if s.changes != nil {
			s.changes.Stop()
		}
		if s.history != nil {
			if err := s.history.FlushFinal(); err != nil {
				managedLogger().Warn("fleet metric history final shutdown flush failed",
					"code", CodeDoctorManagedHistoryCheckpointFailed, "error", err)
			}
		}
		if s.alarms != nil {
			if err := s.alarms.FlushFinal(); err != nil {
				managedLogger().Warn("fleet alarm final shutdown flush failed",
					"code", CodeDoctorManagedAlarmWriteFailed, "error", err)
			}
		}
		withdrawManagedDoctor(s)
	})
}

const (
	fleetAuditActorHub       = "service:managed-hub"
	fleetAuditSurfaceSession = "managed-session"
)

func normalizeAuditConfig(cfg plugin.HubAuditConfig) plugin.HubAuditConfig {
	if cfg.MaxEntries == 0 {
		cfg.MaxEntries = plugin.DefaultAuditMaxEntries
	}
	return cfg
}

func normalizeTasksConfig(cfg plugin.HubTasksConfig) plugin.HubTasksConfig {
	if cfg.MaxFinished == 0 {
		cfg.MaxFinished = plugin.DefaultTasksMaxFinished
	}
	return cfg
}

// Audit returns the server's hub fleet audit store. Safe for concurrent use.
func (s *ManagedServer) Audit() *ManagedAuditStore {
	return s.audit
}

// Tasks returns the server's hub fleet task store. Safe for concurrent use.
func (s *ManagedServer) Tasks() *ManagedTaskStore {
	return s.tasks
}

// Changes returns the server's live hub change collector. Safe for concurrent use.
func (s *ManagedServer) Changes() *ManagedChangeCollector {
	return s.changes
}

func (s *ManagedServer) recordTaskChange(ch ManagedTaskChange) {
	if s.changes == nil {
		return
	}
	switch ch.Kind {
	case ChangeTaskCreated:
		s.changes.MarkDevices(ChangeTaskCreated, ch.Devices, ch.TaskID)
	case ChangeTaskProgressed:
		s.changes.MarkDevices(ChangeTaskProgressed, ch.Devices, ch.TaskID)
	case ChangeTaskEnded:
		s.changes.MarkDevices(ChangeTaskEnded, ch.Devices, ch.TaskID)
		s.changes.RecordTaskEnded(ch.EndedTask, ch.At)
	case ChangeUnspecified, ChangeDeviceChanged, ChangeAlarmOpened, ChangeAlarmCleared, ChangeRegistryChanged:
	}
}

// ManagedChanges answers the running hub's live change collector. Safe for concurrent use.
func ManagedChanges() (*ManagedChangeCollector, error) {
	managedRegistryReaders.RLock()
	defer managedRegistryReaders.RUnlock()
	s := managedDoctorSource.Load()
	if s == nil {
		return nil, ErrManagedNotServing
	}
	if s.changes == nil {
		return nil, ErrManagedNotServing
	}
	return s.changes, nil
}

func (s *ManagedServer) deviceIsHolding(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.devices[name]
	if d == nil {
		return false
	}
	return d.AckResult == ManagedAckHolding
}

// ManagedTasks answers the running hub's fleet task store together with the
// set of device names whose configuration-changed notices wait in the hub's
// queue right now. Safe for concurrent use.
func ManagedTasks() (*ManagedTaskStore, map[string]struct{}, error) {
	managedRegistryReaders.RLock()
	defer managedRegistryReaders.RUnlock()
	s := managedDoctorSource.Load()
	if s == nil {
		return nil, nil, ErrManagedNotServing
	}
	if s.tasks == nil {
		return nil, nil, ErrManagedNotServing
	}
	s.mu.Lock()
	queued := maps.Clone(s.pending)
	s.mu.Unlock()
	return s.tasks, queued, nil
}

// ManagedRecordAudit records an audit entry on the running hub's audit store
// when serving. Safe for concurrent use.
func ManagedRecordAudit(entry FleetAuditEntry) bool {
	managedRegistryReaders.RLock()
	s := managedDoctorSource.Load()
	managedRegistryReaders.RUnlock()
	if s == nil {
		return false
	}
	return s.RecordAudit(entry)
}

// ManagedNotifyConfigChanged notifies device to fetch configuration from the
// running hub when connected.
func ManagedNotifyConfigChanged(device string) {
	managedRegistryReaders.RLock()
	s := managedDoctorSource.Load()
	managedRegistryReaders.RUnlock()
	if s == nil {
		return
	}
	s.NotifyConfigChanged(device)
}

// ManagedDeviceConnected reports whether device currently holds an active session
// on the running hub.
func ManagedDeviceConnected(device string) bool {
	managedRegistryReaders.RLock()
	s := managedDoctorSource.Load()
	managedRegistryReaders.RUnlock()
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.devices[device]
	return d != nil && d.conn != nil
}

// RecordAudit enqueues one fleet audit entry on the server's non-blocking audit
// writer. Returns false when no audit store is configured or the queue drops
// the entry. Safe for concurrent use.
func (s *ManagedServer) RecordAudit(entry FleetAuditEntry) bool {
	if s == nil {
		return false
	}
	if s.audit == nil {
		return false
	}
	return s.audit.Append(entry)
}

func (s *ManagedServer) recordAudit(entry FleetAuditEntry) {
	_ = s.RecordAudit(entry)
}

func (s *ManagedServer) knownDeviceNames() []string {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Collect(maps.Keys(s.devices))
}

// ManagedAuditQuery answers a caller-scoped, newest-first fleet audit query
// from the running hub. It refuses a q.Cursor newer than every entry scope may
// see. Safe for concurrent use.
func ManagedAuditQuery(scope FleetDeviceScope, q FleetAuditQuery) ([]FleetAuditEntry, error) {
	managedRegistryReaders.RLock()
	defer managedRegistryReaders.RUnlock()
	log, err := servingAuditLog(scope, q.Cursor)
	if err != nil {
		return nil, err
	}
	return log.Query(scope, q), nil
}

// ManagedAuditCount answers how many entries ManagedAuditQuery would return
// for the same scope and q, and refuses what it refuses. Safe for concurrent
// use.
func ManagedAuditCount(scope FleetDeviceScope, q FleetAuditQuery) (int, error) {
	managedRegistryReaders.RLock()
	defer managedRegistryReaders.RUnlock()
	log, err := servingAuditLog(scope, q.Cursor)
	if err != nil {
		return 0, err
	}
	return log.Count(scope, q), nil
}

// ManagedAuditActors answers the distinct actors of the fleet audit entries
// scope may see, sorted. Safe for concurrent use.
func ManagedAuditActors(scope FleetDeviceScope) ([]string, error) {
	managedRegistryReaders.RLock()
	defer managedRegistryReaders.RUnlock()
	log, err := servingAuditLog(scope, 0)
	if err != nil {
		return nil, err
	}
	return log.Actors(scope), nil
}

// servingAuditLog returns the audit log of the running hub once CheckCursor
// accepts cursor for scope. Zero is no cursor. The caller MUST hold managedRegistryReaders while it reads
// the log.
func servingAuditLog(scope FleetDeviceScope, cursor uint64) (*ManagedAuditStore, error) {
	s := managedDoctorSource.Load()
	if s == nil {
		return nil, ErrManagedNotServing
	}
	if s.audit == nil {
		return nil, ErrManagedNotServing
	}
	if err := s.audit.CheckCursor(scope, cursor); err != nil {
		return nil, err
	}
	return s.audit, nil
}

func (s *ManagedServer) recordConfigRejectAudit(name string, ack fleet.ConfigAck) {
	if ack.Holding {
		s.recordAudit(FleetAuditEntry{
			Type:           FleetAuditConfigReject,
			Device:         name,
			Actor:          fleetAuditActorHub,
			Surface:        fleetAuditSurfaceSession,
			Outcome:        FleetAuditOutcomeHolding,
			Version:        ack.Version,
			DiagnosticCode: "config-holding",
			Summary:        "client holds local configuration",
		})
		return
	}
	var meta map[string]string
	if kind := safeRejectKind(ack.RejectKind); kind != "" {
		meta = map[string]string{"reject-kind": kind}
	}
	s.recordAudit(FleetAuditEntry{
		Type:           FleetAuditConfigReject,
		Device:         name,
		Actor:          fleetAuditActorHub,
		Surface:        fleetAuditSurfaceSession,
		Outcome:        FleetAuditOutcomeRejected,
		Version:        ack.Version,
		DiagnosticCode: safeRejectDiagnosticCode(ack.RejectKind),
		Summary:        safeRejectSummary(ack.RejectKind),
		Metadata:       meta,
	})
}

func safeRejectKind(kind string) string {
	switch kind {
	case fleet.RejectKindVerify, fleet.RejectKindCommit, fleet.RejectKindResync:
		return kind
	default:
		return ""
	}
}

func safeRejectDiagnosticCode(kind string) string {
	switch kind {
	case fleet.RejectKindVerify:
		return "config-reject-verify"
	case fleet.RejectKindCommit:
		return "config-reject-commit"
	case fleet.RejectKindResync:
		return "config-reject-resync"
	default:
		return "config-rejected"
	}
}

func safeRejectSummary(kind string) string {
	switch kind {
	case fleet.RejectKindVerify:
		return "client rejected configuration during verification"
	case fleet.RejectKindCommit:
		return "client rejected configuration during commit"
	case fleet.RejectKindResync:
		return "client rejected configuration during hash-chain resync"
	default:
		return "client rejected configuration"
	}
}

func (s *ManagedServer) handleFleetAuditReceipts(name string, mc *rpc.MuxConn, req *rpc.Request) {
	if err := s.checkActiveSession(name, mc, fleet.VerbFleetAuditReceipts); err != nil {
		_ = mc.SendError(s.ctx, req.ID, err.Error())
		return
	}
	if len(req.Params) == 0 {
		_ = mc.SendError(s.ctx, req.ID, "bad fleet-audit-receipts payload")
		return
	}
	if len(req.Params) > fleet.FleetAuditReceiptBatchBytesMax {
		var tb textbuf.Buffer
		tb.Str("fleet-audit-receipts payload exceeds ").Int(fleet.FleetAuditReceiptBatchBytesMax).Str(" bytes")
		_ = mc.SendError(s.ctx, req.ID, tb.String())
		return
	}
	var batch fleet.AuditReceiptBatch
	dec := json.NewDecoder(bytes.NewReader(req.Params))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&batch); err != nil {
		_ = mc.SendError(s.ctx, req.ID, "bad fleet-audit-receipts payload: "+err.Error())
		return
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		_ = mc.SendError(s.ctx, req.ID, "bad fleet-audit-receipts payload: unexpected trailing data")
		return
	}
	if err := batch.Validate(); err != nil {
		_ = mc.SendError(s.ctx, req.ID, err.Error())
		return
	}
	if s.audit == nil {
		_ = mc.SendError(s.ctx, req.ID, "fleet audit log is unavailable on this hub")
		return
	}
	if err := s.checkActiveSession(name, mc, fleet.VerbFleetAuditReceipts); err != nil {
		_ = mc.SendError(s.ctx, req.ID, err.Error())
		return
	}
	ack, err := s.audit.IngestReceipts(name, batch, s.currentTime().UTC())
	if err != nil {
		_ = mc.SendError(s.ctx, req.ID, err.Error())
		return
	}
	_ = mc.SendResult(s.ctx, req.ID, ack)
}

// Alarms returns the server's hub alarm store. Safe for concurrent use.
func (s *ManagedServer) Alarms() *ManagedAlarmStore {
	return s.alarms
}

// ManagedAlarms returns the running hub's alarm store, or ErrManagedNotServing
// when no managed server is published. Safe for concurrent use.
func ManagedAlarms() (*ManagedAlarmStore, error) {
	managedRegistryReaders.RLock()
	defer managedRegistryReaders.RUnlock()
	s := managedDoctorSource.Load()
	if s == nil {
		return nil, ErrManagedNotServing
	}
	if s.alarms == nil {
		return nil, ErrManagedNotServing
	}
	return s.alarms, nil
}

// ManagedAlarmList answers a caller-scoped open-alarm query from the running
// hub. Safe for concurrent use.
func ManagedAlarmList(scope FleetDeviceScope, q AlarmListQuery) (AlarmListPage, error) {
	managedRegistryReaders.RLock()
	defer managedRegistryReaders.RUnlock()
	s := managedDoctorSource.Load()
	if s == nil {
		return AlarmListPage{}, ErrManagedNotServing
	}
	if s.alarms == nil {
		return AlarmListPage{}, ErrManagedNotServing
	}
	return s.alarms.QueryOpen(scope, q)
}

// ManagedAlarmHistory answers a caller-scoped per-device alarm history query
// from the running hub. Safe for concurrent use.
func ManagedAlarmHistory(scope FleetDeviceScope, q AlarmHistoryQuery) (AlarmHistoryPage, error) {
	managedRegistryReaders.RLock()
	defer managedRegistryReaders.RUnlock()
	s := managedDoctorSource.Load()
	if s == nil {
		return AlarmHistoryPage{}, ErrManagedNotServing
	}
	if s.alarms == nil {
		return AlarmHistoryPage{}, ErrManagedNotServing
	}
	return s.alarms.QueryHistory(scope, q)
}

// reconcileStartupAlarms joins loaded startup device records, held-config keys
// (with their version details), and metric history health into s.alarms before
// any listener binds. Storage reads run outside s.mu and s.alarms.mu.
func (s *ManagedServer) reconcileStartupAlarms() error {
	held := make(map[string]string)
	if s.svc != nil && s.svc.records != nil {
		names, err := HeldClients(s.svc.records.store)
		if err != nil {
			return err
		}
		for _, name := range names {
			if diverged, detail := s.readHeldDetail(name); diverged {
				held[name] = detail
			}
		}
	}

	s.mu.Lock()
	devices := make([]ManagedDevice, 0, len(s.devices))
	for name := range s.devices {
		if dev := s.visibleDeviceLocked(name); dev != nil {
			devices = append(devices, dev.snapshotLocked())
		}
	}
	s.mu.Unlock()

	var histHealth *ManagedHistoryHealth
	if s.history != nil {
		h := s.history.HealthSnapshot(s.currentTime())
		histHealth = &h
	}
	s.alarms.ReconcileStartup(devices, held, histHealth)
	return nil
}

// readHeldDetail inspects name's held configuration key outside s.mu and
// s.alarms.mu, returning whether a held copy exists and its operator-facing
// detail string (held-version=<hash> or the decode error for unreadable keys).
func (s *ManagedServer) readHeldDetail(name string) (diverged bool, detail string) {
	if s.svc == nil {
		return false, ""
	}
	if s.svc.records == nil {
		return false, ""
	}
	if !fleet.ValidDeviceKeyName(name) {
		return false, ""
	}
	record, held, err := ReadHeldRecord(s.svc.records.store, name)
	switch {
	case err == nil && held:
		var tb textbuf.Buffer
		return true, tb.Str("held-version=").Str(record.Version()).String()
	case err != nil:
		// An unreadable held key still exists on disk and counts as
		// diverged, matching managed_registry_versions.go.
		if _, readErr := s.svc.records.store.ReadKey(HeldRecordKey(name)); readErr == nil {
			return true, boundedManagedDetail(err.Error())
		}
	}
	return false, ""
}

// observeClientConfigWrite reacts to active client config writes and held
// record writes in the hub store. It runs outside store locks and may re-enter
// storage.
func (s *ManagedServer) observeClientConfigWrite(key string) {
	if name, ok := ClientNameFromConfigKey(key); ok {
		s.MarkManagedConfigChanged(name)
		s.NotifyConfigChanged(name)
		s.refreshDeviceConfigAlarm(name)
		s.recordConfigWriteNotice(name)
		return
	}
	if name, ok := clientNameFromHeldKey(key); ok {
		s.refreshDeviceConfigAlarm(name)
	}
}

// refreshDeviceConfigAlarm reads name's held configuration state outside s.mu
// and s.alarms.mu, joins it with the device's recorded ACK status, and updates
// config-diverged and config-rejected alarms.
func (s *ManagedServer) refreshDeviceConfigAlarm(name string) {
	if s.alarms == nil {
		return
	}
	if name == "" {
		return
	}
	diverged, heldDetail := s.readHeldDetail(name)

	s.mu.Lock()
	device := s.visibleDeviceLocked(name)
	if device == nil {
		s.mu.Unlock()
		return
	}
	rejected := device.declared && device.AckResult == ManagedAckRefused && !isResyncRejectKind(device.AckRejectKind)
	rejectErr := ""
	if rejected {
		rejectErr = device.AckError
	}
	s.mu.Unlock()

	s.alarms.OnConfigState(name, diverged, heldDetail, rejected, rejectErr)
}

// History returns the server's bounded metric history store. Safe for
// concurrent use.
func (s *ManagedServer) History() *ManagedHistoryStore {
	return s.history
}

func (s *ManagedServer) recordSampleReport(name string, mc *rpc.MuxConn, report *fleet.SampleReport) error {
	if s.history == nil {
		return errors.New("fleet metric history is not enabled on this hub")
	}
	if mc == nil {
		s.history.RecordRejected()
		return errors.New("sample report requires an active authenticated session")
	}
	expectedGen := s.history.DeviceGeneration(name)
	s.mu.Lock()
	device := s.visibleDeviceLocked(name)
	if device == nil {
		s.mu.Unlock()
		s.history.RecordRejected()
		return errors.New("sample report session is no longer active")
	}
	if !device.declared {
		s.mu.Unlock()
		s.history.RecordRejected()
		return errors.New("sample report device is not declared")
	}
	if device.conn != mc {
		s.mu.Unlock()
		s.history.RecordRejected()
		return errors.New("sample report session is superseded")
	}
	receivedAt := s.currentTime().UTC()
	s.mu.Unlock()
	if s.beforeSampleIngest != nil {
		s.beforeSampleIngest(name)
	}
	var health ManagedHistoryHealth
	if s.alarms != nil {
		var err error
		health, err = s.history.IngestWithGenerationAndHealth(name, report, receivedAt, expectedGen)
		if err != nil {
			return err
		}
	} else if err := s.history.IngestWithGeneration(name, report, receivedAt, expectedGen); err != nil {
		return err
	}
	if s.afterSampleIngest != nil {
		s.afterSampleIngest(name)
	}
	if s.alarms != nil {
		var evalExternal bool
		s.mu.Lock()
		device = s.visibleDeviceLocked(name)
		if device != nil && device.declared && device.conn == mc {
			evalExternal = s.alarms.onSampleReportBuiltIn(name, *report, receivedAt)
		}
		s.mu.Unlock()
		if evalExternal {
			s.alarms.evaluateExternalKindsAt(receivedAt)
		}
		s.alarms.OnHistoryHealth(health)
	}
	return nil
}

func historyDeviceMetaFromLocked(name string, dev *managedDevice) HistoryDeviceMeta {
	version := ""
	if dev.Inventory != nil {
		version = dev.Inventory.Report.SoftwareVersion
	}
	return HistoryDeviceMeta{
		Name:      name,
		Declared:  dev.declared,
		Connected: dev.conn != nil,
		Labels:    dev.labels,
		Version:   version,
	}
}

func (s *ManagedServer) historyDeviceMetaSnapshot() map[string]HistoryDeviceMeta {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]HistoryDeviceMeta, len(s.devices))
	for name := range s.devices {
		dev := s.visibleDeviceLocked(name)
		if dev == nil {
			continue
		}
		out[name] = historyDeviceMetaFromLocked(name, dev)
	}
	return out
}

func (s *ManagedServer) historyDeviceMetaFor(name string) map[string]HistoryDeviceMeta {
	s.mu.Lock()
	defer s.mu.Unlock()
	dev := s.visibleDeviceLocked(name)
	if dev == nil {
		return nil
	}
	return map[string]HistoryDeviceMeta{
		name: historyDeviceMetaFromLocked(name, dev),
	}
}

// HistoryLatest answers a caller-scoped latest-samples query using live
// registry labels and connection state. Safe for concurrent use.
func (s *ManagedServer) HistoryLatest(scope FleetDeviceScope, filter HistoryLatestFilter) ([]HistoryLatestRow, error) {
	if s.history == nil {
		return nil, ErrManagedNotServing
	}
	var meta map[string]HistoryDeviceMeta
	if filter.Device == "" {
		meta = s.historyDeviceMetaSnapshot()
	} else {
		meta = s.historyDeviceMetaFor(filter.Device)
	}
	return s.history.QueryLatest(scope, meta, filter, s.currentTime().UTC())
}

// HistorySeries answers a caller-scoped dual-resolution series query using live
// registry labels and connection state. Safe for concurrent use.
func (s *ManagedServer) HistorySeries(scope FleetDeviceScope, query HistorySeriesQuery) ([]HistorySeriesRow, error) {
	if s.history == nil {
		return nil, ErrManagedNotServing
	}
	var meta map[string]HistoryDeviceMeta
	if query.Device == "" {
		meta = s.historyDeviceMetaSnapshot()
	} else {
		meta = s.historyDeviceMetaFor(query.Device)
	}
	return s.history.QuerySeries(scope, meta, query, s.currentTime().UTC())
}

// HistoryStorage answers a caller-scoped metric history storage status query.
// Safe for concurrent use.
func (s *ManagedServer) HistoryStorage(scope FleetDeviceScope) (HistoryStorageStatus, error) {
	if s.history == nil {
		return HistoryStorageStatus{}, ErrManagedNotServing
	}
	meta := s.historyDeviceMetaSnapshot()
	return s.history.QueryStorage(scope, meta, s.currentTime().UTC())
}

// Per-client config key convention: a managed client's config is stored on the hub
// under blob key file/active/client-<name>.conf (storage.resolveKey adds the
// file/active/ prefix). The "client-" prefix avoids collision with the hub's own
// config file. Both the ConfigReader and the config-changed write-observer use this
// single pair of derivations, so the two halves never drift.
const (
	clientConfigPrefix = "client-"
	clientConfigSuffix = ".conf"
)

// Serves reports whether name is a managed client this server accepts, which is
// a client entry in one of the hub's serving blocks. The set follows the last accepted configuration. Safe for concurrent use.
func (s *ManagedServer) Serves(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	device := s.devices[name]
	return device != nil && device.declared
}

// ClientConfigKey returns the blob key (relative; storage adds the file/active/
// namespace) for a managed client's config.
func ClientConfigKey(name string) string {
	var tb textbuf.Buffer
	tb.Str(clientConfigPrefix).Str(name).Str(clientConfigSuffix)
	return tb.String()
}

// ClientNameFromConfigKey extracts the managed client name from a written blob key,
// reported as a relative name or a resolved active configuration key. A value
// under another namespace is never a change to the client's active file.
func ClientNameFromConfigKey(key string) (string, bool) {
	base := strings.TrimPrefix(key, zefs.KeyFileActive.Prefix())
	if strings.ContainsRune(base, '/') {
		return "", false
	}
	if !strings.HasPrefix(base, clientConfigPrefix) {
		return "", false
	}
	if !strings.HasSuffix(base, clientConfigSuffix) {
		return "", false
	}
	name := base[len(clientConfigPrefix) : len(base)-len(clientConfigSuffix)]
	if name == "" {
		return "", false
	}
	return name, true
}

// Metric labels for managed server counters.
const (
	managedMetricResult = "result"
	managedMetricMethod = "method"
)
