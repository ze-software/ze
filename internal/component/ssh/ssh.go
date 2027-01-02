// Design: docs/architecture/system-architecture.md -- SSH server subsystem
// Design: docs/architecture/api/commands.md -- the exec channel sends the typed line and renders the residual chain
// Detail: session.go -- per-session unified CLI model creation
// Detail: heartbeat.go -- the Ze client's announcement, and the heartbeats of commit monitored
// Detail: idle_timeout.go -- SSH idle timeout resolution and ze.ssh.idle-timeout override
// Detail: model_lifetime.go -- sealed per-run model join and per-channel closer ownership
// Related: metrics.go -- source access refusal metrics and default policy

package ssh

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/ssh"
	"charm.land/wish/v2"
	"charm.land/wish/v2/activeterm"
	"charm.land/wish/v2/bubbletea"
	gossh "golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/authlimit"
	"github.com/ze-software/ze/internal/core/paths"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
)

var (
	errHostKeyPathCannotBeResolved       = errors.New("host-key path cannot be resolved: set host-key in config or run from a standard install location")
	errSshServerAlreadyStarted           = errors.New("SSH server already started")
	errSSHServerNotRunning               = errors.New("SSH server is not running, so its listeners cannot move: restart ze to start it on the new addresses")
	errHostCertificateFileDoesNotContain = errors.New("host-certificate file does not contain an SSH certificate")
	errSessionModelOwnerMissing          = errors.New("interactive SSH session owner missing: reconnect to the daemon")
	errModelDrainOverdue                 = errors.New("an SSH editor session's storage write did not finish in time: check the disk holding the configuration store")
)

// modelDrainLimitDefault bounds how long Stop waits for model cleanup. It only
// ever matters to storage that has stopped answering: a healthy history write
// takes milliseconds. It spends from the same teardown margin as every other stop
// bound, in series with them and after the drain (cmd/ze/hub/main.go), and the
// systemd unit SIGKILLs ze and its plugins once that margin is gone. So it takes a
// sixth of the margin, which leaves the rest of teardown room to finish
// (TestModelDrainLimitLeavesRoomInTheTeardownMargin adds it up).
const modelDrainLimitDefault = rpc.DrainTeardownMarginSeconds * time.Second / 6

// subsystemTimeoutDefault bounds short-lived RPC SSH subsystems such as
// ze-config-upload. Long-lived session subsystems (RegisterSessionSubsystem) do
// not use this timeout.
const subsystemTimeoutDefault = 45 * time.Second

type sessionAuthorizerKey struct{}

func setSessionAuthorizer(ctx ssh.Context, authorizer aaa.Authorizer) {
	if authorizer != nil {
		ctx.SetValue(sessionAuthorizerKey{}, authorizer)
	}
}

func getSessionAuthorizer(sess ssh.Session) plugin.Authorizer {
	authorizer, _ := sess.Context().Value(sessionAuthorizerKey{}).(plugin.Authorizer)
	return authorizer
}

// Default configuration values.
const (
	defaultListen            = "127.0.0.1:2222"
	defaultMaxSessions       = 8
	defaultIdleTimeout       = 600 // seconds
	defaultHostKeyFile       = "ssh_host_ecdsa_key"
	legacyDefaultHostKeyFile = "ssh_host_ed25519_key"
)

var (
	// preferredSSHKeyExchanges keeps post-quantum hybrid KEX first, orders
	// ECDSA P-384 and P-521 ahead of 256-bit classical fallbacks, and drops
	// legacy SHA-1 key exchange (diffie-hellman-group14-sha1).
	preferredSSHKeyExchanges = []string{
		gossh.KeyExchangeMLKEM768X25519,
		gossh.KeyExchangeECDHP384,
		gossh.KeyExchangeECDHP521,
		gossh.KeyExchangeCurve25519,
		gossh.KeyExchangeECDHP256,
		gossh.KeyExchangeDH14SHA256,
		gossh.KeyExchangeDH16SHA512,
	}

	// preferredSSHPublicKeyAuthAlgos lists accepted client user-key signature
	// algorithms, placing post-quantum ML-DSA and ECDSA P-384/P-521 first and
	// dropping legacy SHA-1 ssh-rsa.
	preferredSSHPublicKeyAuthAlgos = []string{
		gossh.KeyAlgoMLDSA87,
		gossh.KeyAlgoMLDSA65,
		gossh.KeyAlgoMLDSA44,
		gossh.KeyAlgoECDSA384,
		gossh.KeyAlgoECDSA521,
		gossh.KeyAlgoED25519,
		gossh.KeyAlgoSKED25519,
		gossh.KeyAlgoSKECDSA256,
		gossh.KeyAlgoECDSA256,
		gossh.KeyAlgoRSASHA512,
		gossh.KeyAlgoRSASHA256,
	}
)

// CommandExecutor executes an operational command and carries the response
// completion action to the SSH writer.
//
// input is the line as typed, pipe chain included. Every caller renders the
// residual chain itself (the exec channel here, the session model through
// cli.Model's executor), so a factory MUST dispatch it as a caller that
// renders (plugin.CallerIdentity.RendersResidualChain): the dispatcher then
// hands the command its declared operations and answers data, and the caller
// MUST apply the residual chain to that answer.
type CommandExecutor func(input string) (*plugin.RenderedResponse, error)

// CommandExecutorFactory creates a per-session CommandExecutor.
// authorizer is bound to the authentication result for this SSH connection.
// sessionCtx MUST be the non-nil owning session context, never a placeholder.
type CommandExecutorFactory func(sessionCtx context.Context, username, remoteAddr string, authorizer plugin.Authorizer) CommandExecutor

// StreamRequest is one streaming line an exec channel hands the daemon: the
// line as typed, its pipe chain included, and who presents its events. The
// daemon partitions the chain and applies it (the hub's executor, through
// pluginserver.GetStreamingHandlerRendered); the channel applies none of it.
type StreamRequest struct {
	Line string
	// Rendering is command.StreamRenderingTerminal, or
	// command.StreamRenderingClientPresentation when the session set the
	// rendering key (sshclient.EnvCLIRender). It is never the zero value.
	Rendering command.StreamRendering
}

// StreamingExecutor executes a streaming command, writing output line-by-line
// to the writer until the context is canceled or a write error occurs.
// Used by the monitor command to stream live BGP events over SSH.
type StreamingExecutor func(ctx context.Context, w io.Writer, request StreamRequest) error

// StreamingExecutorFactory creates a StreamingExecutor.
// The identity and authorizer are the same values used by normal commands.
type StreamingExecutorFactory func(username, remoteAddr string, authorizer plugin.Authorizer) StreamingExecutor

// MonitorSessionFactory creates the monitor factory of one interactive
// session: the monitors it starts are read, accounted, authorized and run
// under this identity and authorizer, the same values the session's normal
// commands and the exec stream use.
type MonitorSessionFactory func(username, remoteAddr string, authorizer plugin.Authorizer) contract.MonitorFactory

// SessionRequest selects the configuration and initial mode of a terminal.
// An empty selection keeps the daemon's normal SSH login behavior.
// AIForward, DialAI, and AIWarning carry optional SSH-forwarded AI metadata;
// malformed ZE_AI_* values populate AIWarning without refusing login.
type SessionRequest struct {
	ConfigName string
	Mode       string
	AIForward  AIForwardMeta
	DialAI     func(ctx context.Context, network, addr string) (net.Conn, error)
	AIWarning  string
	// Monitored is what `commit monitored` watches: the connection of this
	// session. It is nil on a server with no RouterHeartbeat. The factory MUST give
	// it only to an editor of the configuration that the daemon runs.
	Monitored confirm.MonitoredSession
}

// SessionModelFactory creates a terminal with the authenticated authorization
// view and the requested configuration. A refused selection returns an error.
// sessionCtx MUST be the non-nil owning session context.
type SessionModelFactory func(sessionCtx context.Context, username, remoteAddr string, authorizer plugin.Authorizer, request SessionRequest) (tea.Model, error)

// PluginProtocolFunc handles a "plugin protocol" SSH session by running
// the 5-stage plugin handshake and runtime command loop over the SSH channel.
// The SSH channel provides bidirectional io.ReadCloser/io.WriteCloser transport.
// Blocks until the session ends. Called by execMiddleware.
//
// caller is the authenticated user with the authorizer bound to their login, nil
// when the login bound none. This server judges nothing itself, so the
// implementation MUST account and authorize the opening as that user before it
// reads the stream, MUST refuse a caller with no authorizer, and MUST judge every
// command of the session as theirs. ctx carries the commit origin of the session.
type PluginProtocolFunc func(ctx context.Context, caller plugin.CallerIdentity, reader io.ReadCloser, writer io.WriteCloser) error

// Config holds SSH server configuration parsed from the config file.
type Config struct {
	// Listen is the one address of a server with no Listeners, in the default network
	// instance.
	Listen string
	// Listeners is every listener of the config, each in its network instance, in config
	// order. Listen is not read when there is one.
	Listeners []vrfnet.Endpoint
	// Follower tells each listener of a named network instance of its VRF device. Without
	// it the server refuses such a listener. It MUST NOT be stopped before the server.
	Follower     *vrffollow.Follower
	HostKeyPath  string
	HostCertPath string          // optional: path to SSH host certificate (signed by CA)
	ConfigDir    string          // directory of the config file; used for host-key default
	ConfigPath   string          // path to config file; used by SSH sessions for concurrent editing
	Storage      storage.Storage // the daemon-owned credential store
	IdleTimeout  uint32
	MaxSessions  int
	Users        []authz.UserConfig
	// UsersFunc returns the credentials that are valid RIGHT NOW. When set it
	// REPLACES Users rather than adding to it, exactly as
	// authz.LocalAuthenticator.UsersFunc does: a server whose user set follows
	// the running configuration must not also answer from a snapshot, because
	// the snapshot is the stale answer that has to stop being given. The daemon
	// captured this list at construction, so a user the operator deleted and
	// reloaded went on getting a shell, with config-edit rights, by presenting
	// their configured public key until the process restarted.
	UsersFunc     func() ([]authz.UserConfig, error)
	Authenticator authz.Authenticator // pluggable auth backend (nil = use Users with bcrypt)
	Authorizer    aaa.Authorizer      // binds public-key authentication to one session
	AuditRecorder audit.Recorder      // records failed authentication attempts when set
	Executor      CommandExecutor     // injected by daemon, not from config
	// SourceAccess is the source-address policy enforced at TCP accept, before
	// sending the SSH banner. Nil admits every source.
	SourceAccess *sourceaccess.Policy
	// RouterHeartbeat answers the `system ssh heartbeat` values that the daemon
	// runs with at the time of the call. The server asks for each monitored commit,
	// so a reload needs no restart. Nil means that no session can be monitored.
	RouterHeartbeat func() (sshclient.HeartbeatTiming, error)
}

// commandReboot is the existing SSH exec control for a host reboot.
const commandReboot = "reboot"

// Server is the SSH server subsystem.
// It serves the config editor over SSH with password authentication.
// Exec commands (non-interactive) are dispatched through the executor.
// The owner MUST call Stop before releasing the models' borrowed store. Start
// and Stop serialize generations; Stop joins model cleanup even on network error.
type Server struct {
	config                     Config
	defaultedHostKey           bool
	lifecycle                  sync.Mutex // Serializes Start/Stop through the model drain.
	mu                         sync.Mutex // Protects wish/models, factories and lifecycle callbacks.
	wish                       *ssh.Server
	models                     *modelSessions
	subsystems                 map[string]SubsystemHandler        // registered before Start; immutable while serving
	sessionSubsystems          map[string]SessionSubsystemHandler // long-lived session subsystems; immutable while serving
	modelDrainLimit            time.Duration                      // how long Stop joins model cleanup
	subsystemTimeout           time.Duration                      // bounds RegisterSubsystem channels (defaults to subsystemTimeoutDefault)
	listener                   net.Listener                       // bound listener (for address resolution)
	extraListeners             []net.Listener                     // additional listeners for multi-address binding
	endpoints                  []vrfnet.Endpoint                  // where the config puts listener, then each extra listener, in order
	openSocket                 socketOpener                       // vrfnet.Listen, outside a test
	waiting                    waitingListeners                   // the listeners of endpoints that have no socket now
	sourceAccess               atomic.Pointer[sourceaccess.Policy]
	accessCounts               sourceaccess.Counters
	passwordLimiter            *authlimit.Limiter // refused password logins per remote client; public keys are never counted
	logger                     *slog.Logger
	activeSessions             atomic.Int32
	executorFactory            CommandExecutorFactory     // set after reactor starts; creates per-session executors
	streamingExecutorFactory   StreamingExecutorFactory   // set after reactor starts; for monitor commands
	interactiveExecutorFactory InteractiveExecutorFactory // set by hub; creates per-session interactive executors
	interactiveMatcher         InteractiveMatcher         // set by hub; matches registered interactive commands
	pluginProtocolFunc         PluginProtocolFunc         // set after reactor starts; for plugin debug shell
	monitorFactory             MonitorSessionFactory      // set after reactor starts; for TUI monitor mode
	lineResolver               command.CommandResolver    // the dispatcher's resolver, for the formatters (SetLineResolver)
	refusalReporter            plugin.RefusedLineReporter // reports resolved commands refused before dispatcher
	sessionModelFactory        SessionModelFactory        // set by hub; creates TUI model per session
	loginWarningsFunc          LoginWarningsFunc          // set by daemon; returns login warnings for SSH sessions
}

// maxLoggedProfiles caps the number of profile names that appear in an
// "SSH auth success" log line. Values above this are replaced with a
// "+N more" suffix so a user mapped to a pathologically long profile
// list cannot blow up the log pipeline or aggregation backend.
const maxLoggedProfiles = 8

// truncateProfiles always returns a bracket-delimited string so slog's
// rendering is consistent regardless of list length -- no shape shift
// between []string and string, which was confusing for log parsers. For
// short lists the output reads like `[admin operator]`; long lists read
// like `[p1 p2 ... p8 +3 more]`. Names that contain spaces will still be
// ambiguous in the output, but the YANG profile leaf is a `string` with
// no internal convention forbidding spaces so we preserve them as-is.
func truncateProfiles(profiles []string) string {
	n := len(profiles)
	if n == 0 {
		return "[]"
	}
	if n <= maxLoggedProfiles {
		return "[" + textbuf.Join(profiles, " ") + "]"
	}
	var b textbuf.Buffer
	return b.Reset().Str("[").Str(textbuf.Join(profiles[:maxLoggedProfiles], " ")).Str(" +").Int(int64(n - maxLoggedProfiles)).Str(" more]").String()
}

// NewServer creates a new SSH server with the given configuration.
// It applies defaults for unset fields but does not start listening.
// If HostKeyPath is empty, it defaults to ssh_host_ecdsa_key in ConfigDir
// (while continuing to load an existing ssh_host_ed25519_key if present).
// If ConfigDir is also empty, it resolves from the binary location via paths.DefaultConfigDir().
// ResolveHostKeyOption auto-generates an ECDSA P-384 host key if none exists.
func NewServer(cfg Config) (*Server, error) {
	defaultedHostKey := false
	if cfg.HostKeyPath == "" {
		dir := cfg.ConfigDir
		if dir == "" {
			dir = paths.DefaultConfigDir()
		}
		if dir == "" {
			return nil, errHostKeyPathCannotBeResolved
		}
		cfg.HostKeyPath = filepath.Join(dir, defaultHostKeyFile)
		defaultedHostKey = true
	}
	if cfg.Listen == "" {
		cfg.Listen = defaultListen
	}
	if cfg.MaxSessions <= 0 {
		cfg.MaxSessions = defaultMaxSessions
	}
	logger := slog.Default().With("subsystem", componentSSH)
	cfg.IdleTimeout = resolveIdleTimeout(cfg.IdleTimeout, logger)

	srv := &Server{
		config:           cfg,
		defaultedHostKey: defaultedHostKey,
		logger:           logger,
		modelDrainLimit:  modelDrainLimitDefault,
		subsystemTimeout: subsystemTimeoutDefault,
		openSocket:       vrfnet.Listen,
		passwordLimiter:  authlimit.NewRemoteOnly(),
	}
	srv.accessCounts.Report = countSSHSourceRefusal
	srv.sourceAccess.Store(normalizeSourceAccess(cfg.SourceAccess))
	return srv, nil
}

func (s *Server) recordAuthFailure(username, remote string) {
	if s == nil || s.config.AuditRecorder == nil {
		return
	}
	if err := s.config.AuditRecorder.Record(audit.Entry{
		Actor:      username,
		RemoteAddr: remote,
		Surface:    audit.SSH,
		Action:     audit.ActionAuthFail,
		Outcome:    audit.OutcomeDenied,
	}); err != nil {
		s.logger.Warn("audit record failed", "code", "doctor-audit-record-failed", "action", audit.ActionAuthFail, "user", slogutil.BoundText(username), "error", err)
	}
}

// Name returns the subsystem identifier.
func (s *Server) Name() string {
	return componentSSH
}

// Address returns the listen address. If the server has bound to a port (e.g., port 0),
// it returns the actual bound address. When the server is running with all listeners
// closed (after Reconfigure with an empty slice), it returns "". Before Start it returns
// the configured address.
func (s *Server) Address() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener != nil {
		return s.listener.Addr().String()
	}
	if s.wish != nil && len(s.endpoints) == 0 {
		return ""
	}
	return s.config.Listen
}

// MaxSessions returns the configured maximum concurrent sessions.
func (s *Server) MaxSessions() int {
	return s.config.MaxSessions
}

// IdleTimeout returns the effective connection idle timeout, or 0 when disabled.
func (s *Server) IdleTimeout() time.Duration {
	return time.Duration(s.config.IdleTimeout) * time.Second
}

// Users returns the boot-time user list the server was constructed with. It is
// NOT what authentication answers from: that is users(), which prefers the live
// UsersFunc. Do not add an auth caller here.
func (s *Server) Users() []authz.UserConfig {
	return s.config.Users
}

// users returns the credentials this server accepts RIGHT NOW: the live list
// when UsersFunc is wired, and the construction-time snapshot when it is not.
// The precedence is the one authz.LocalAuthenticator.users() applies, so a
// caller that wires the func gets one answer from both surfaces rather than two
// user sets that can disagree.
//
// The error is the func's own. An unreadable user list is NOT an empty one: a
// caller that read it as empty would refuse every login while reporting the
// credential as wrong (ai/rules/evidence.md, "fail closed or say something").
func (s *Server) users() ([]authz.UserConfig, error) {
	if s.config.UsersFunc != nil {
		return s.config.UsersFunc()
	}
	return s.config.Users, nil
}

// ActiveSessions returns the current number of active SSH sessions.
func (s *Server) ActiveSessions() int32 {
	return s.activeSessions.Load()
}

// SetExecutorFactory sets the per-session command executor factory.
// Called after the reactor starts and the Dispatcher is available.
// New sessions created after this call will use the factory to create
// per-session executors with the authenticated username.
func (s *Server) SetExecutorFactory(f CommandExecutorFactory) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.executorFactory = f
}

// SetStreamingExecutorFactory sets the factory for streaming commands (e.g., monitor).
// Called after the reactor starts, alongside SetExecutorFactory.
func (s *Server) SetStreamingExecutorFactory(f StreamingExecutorFactory) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.streamingExecutorFactory = f
}

// SetPluginProtocolFunc sets the handler for "plugin protocol" SSH sessions.
// Called after the reactor starts to enable plugin debug shell.
func (s *Server) SetPluginProtocolFunc(f PluginProtocolFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pluginProtocolFunc = f
}

// SetMonitorFactory sets the factory for TUI monitor sessions, made per
// session under its identity (MonitorFactoryForUser). Called after the
// reactor starts, beside SetStreamingExecutorFactory, to wire streaming
// monitors into interactive SSH sessions.
func (s *Server) SetMonitorFactory(f MonitorSessionFactory) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.monitorFactory = f
}

// SetSessionModelFactory sets the factory that creates TUI models for SSH sessions.
// Called by the hub before starting the SSH server.
func (s *Server) SetSessionModelFactory(f SessionModelFactory) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessionModelFactory = f
}

// HasSessionModelFactoryForTest reports whether a session model factory is set.
func (s *Server) HasSessionModelFactoryForTest() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessionModelFactory != nil
}

// SetLoginWarnings sets the function that returns login warnings for new SSH sessions.
// Called by the daemon after the reactor starts, alongside SetExecutorFactory.
// The function is called once per session in createSessionModel.
func (s *Server) SetLoginWarnings(f LoginWarningsFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loginWarningsFunc = f
}

// ExecutorForUser returns a CommandExecutor for the authenticated session.
// Returns nil if no executor factory is set.
func (s *Server) ExecutorForUser(sessionCtx context.Context, username, remoteAddr string, authorizer plugin.Authorizer) CommandExecutor {
	s.mu.Lock()
	factory := s.executorFactory
	s.mu.Unlock()
	if factory == nil {
		if s.config.Executor != nil {
			return s.config.Executor
		}
		return nil
	}
	return factory(sessionCtx, username, remoteAddr, authorizer)
}

// streamingExecutorForUser returns a StreamingExecutor for the authenticated
// session. Returns nil if no streaming executor factory is set.
func (s *Server) streamingExecutorForUser(username, remoteAddr string, authorizer plugin.Authorizer) StreamingExecutor {
	s.mu.Lock()
	factory := s.streamingExecutorFactory
	s.mu.Unlock()
	if factory == nil {
		return nil
	}
	return factory(username, remoteAddr, authorizer)
}

// SetLineResolver sets the resolver of the dispatcher this server's lines go
// to (pluginserver.Dispatcher.LineResolver). The exec formatter and each
// session model read a line with it, so they judge it under the command the
// dispatcher runs. Called by the hub beside SetStreamingExecutorFactory.
func (s *Server) SetLineResolver(resolve command.CommandResolver) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lineResolver = resolve
}

// SetRefusalReporter installs the observer callback used when execMiddleware
// refuses a resolved command before handing off to the dispatcher or stream.
func (s *Server) SetRefusalReporter(fn plugin.RefusedLineReporter) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refusalReporter = fn
}

func (s *Server) reportRefusal(sess ssh.Session, line string, kind plugin.RefusalKind) {
	s.mu.Lock()
	fn := s.refusalReporter
	s.mu.Unlock()
	if fn == nil {
		return
	}
	fn(sess.Context(), plugin.CallerIdentity{
		Username:   sess.User(),
		RemoteAddr: sshRemoteAddr(sess.RemoteAddr()),
		Surface:    audit.SSH,
	}, line, kind)
}

// LineResolver answers the resolver SetLineResolver set, or nil when none was
// set: a server with no dispatcher behind it reads lines with this process's
// own resolver.
func (s *Server) LineResolver() command.CommandResolver {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lineResolver
}

// MonitorFactoryForUser returns the monitor factory of an authenticated
// interactive session, and false when no monitor factory is set: a server
// with no daemon behind it starts no monitor.
func (s *Server) MonitorFactoryForUser(username, remoteAddr string, authorizer plugin.Authorizer) (contract.MonitorFactory, bool) {
	s.mu.Lock()
	factory := s.monitorFactory
	s.mu.Unlock()
	if factory == nil {
		return nil, false
	}
	return factory(username, remoteAddr, authorizer), true
}

// LoginWarningsFunc returns the login warnings function, or nil if not set.
func (s *Server) LoginWarningsFunc() LoginWarningsFunc {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loginWarningsFunc
}

// Start launches the SSH server, with the ze.Subsystem Start shape. The SSH
// server is not a ze.Subsystem: its listener changes reach it through
// Reconfigure, the reload listener migration, not a Reload call.
// The listener is created synchronously so bind failures are reported immediately.
// Every bound listener is registered by Serve before Start returns, so an
// immediate Stop cannot race a listener WaitGroup Add or miss that listener.
// The caller MUST call Stop before releasing any model's borrowed store.
func (s *Server) Start(ctx context.Context, _ ze.EventBus, _ ze.ConfigProvider) error {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.wish != nil {
		return errSshServerAlreadyStarted
	}
	// A session the last Stop gave up on still holds its storage write, and a new
	// generation beside it could have that late write land over what it saved.
	if s.models != nil && s.models.running() {
		return errModelDrainOverdue
	}
	s.models = newModelSessions()

	// Resolve host key: from storage (blob mode) or filesystem path.
	hostKeyOpt, err := s.resolveHostKeyOption()
	if err != nil {
		return fmt.Errorf("resolve host key: %w", err)
	}

	authenticator := s.config.Authenticator
	if authenticator == nil {
		// No explicit authenticator: wrap local users as a LocalAuthenticator
		// behind WithProfileAuthorizer so a daemon with no composed AAA bundle
		// still enforces reserved-name and login-service admission checks.
		// It carries both fields and applies the same precedence, so this
		// fallback follows the running config wherever UsersFunc is wired and
		// answers from the snapshot where it is not.
		authenticator = aaa.WithProfileAuthorizer(
			&authz.LocalAuthenticator{Users: s.config.Users, UsersFunc: s.config.UsersFunc},
			s.config.Authorizer,
		)
	}

	// Always register a password auth handler.
	// When no users are configured, reject all attempts (never allow NoClientAuth).
	subsystems := s.subsystemOptions()
	opts := make([]ssh.Option, 0, 7+len(subsystems))
	opts = append(opts,
		hostKeyOpt,
		s.withCryptoServerConfig(),
		// Announce a distinctive "SSH-2.0-ze" identification banner. This is a
		// positive ze marker that the `ze init` daemon-liveness probe requires
		// to tell a live ze daemon apart from a generic SSH server (host
		// OpenSSH) or a bare TCP listener. See internal/component/cli/sshclient.
		wish.WithVersion(sshclient.ServerSoftwareVersion),
		wish.WithIdleTimeout(time.Duration(s.config.IdleTimeout)*time.Second),
		withLoginGrace,
		withClientAnnouncement,
		// Wish composes middleware from first to last: last = outermost = runs first.
		// Order: panic → maxSessions → exec → sessionClose → bubbletea → activeterm (innermost).
		// The panic boundary is outermost so a Ze defect anywhere in a session's
		// chain ends that session alone, after the inner defers released its
		// slot and closer (panic_guard.go).
		// Exec middleware intercepts non-interactive sessions before they
		// reach bubbletea/activeterm (which require a PTY). sessionClose sits
		// OUTSIDE bubbletea: the bubbletea middleware builds the model (which
		// registers the closer) and then returns without calling the next
		// handler when the session has no PTY, so an inner middleware would
		// never run and the model's transcript/history owner would leak.
		// Outside, it closes on every return, including program panic.
		wish.WithMiddleware(
			activeterm.Middleware(),
			bubbletea.MiddlewareWithProgramHandler(s.teaProgramHandler),
			s.sessionCloseMiddleware(),
			s.execMiddleware(),
			s.maxSessionsMiddleware(),
			s.panicMiddleware(),
		),
		// Each login check runs on the connection's goroutine, before any
		// session exists, under the auth boundary: a panic refuses the login.
		wish.WithPublicKeyAuth(func(ctx ssh.Context, key ssh.PublicKey) bool {
			return containAuth(ctx, "publickey", func() bool {
				result := s.authenticatePublicKeyResult(ctx.User(), key, ctx.RemoteAddr())
				s.holdLogin(ctx, loginMethodPublicKey, loginSourcePublicKey, result)
				return result.Authenticated
			})
		}),
		wish.WithPasswordAuth(func(ctx ssh.Context, pass string) bool {
			return containAuth(ctx, "password", func() bool {
				ok, result := s.authenticatePasswordResult(ctx, authenticator, ctx.User(), pass, ctx.RemoteAddr())
				s.holdLogin(ctx, loginMethodPassword, result.Source, result)
				return ok
			})
		}),
	)

	opts = append(opts, subsystems...)
	srv, err := wish.NewServer(opts...)
	if err != nil {
		return fmt.Errorf("create SSH server: %w", err)
	}

	// Bind every configured address before serving any, so Start answers all
	// or none: a set the kernel only half accepts is an error, never a server
	// that runs on part of its config. A listener whose VRF device does not exist
	// is no such error: it waits, and the others serve.
	if s.accessCounts.Report == nil {
		s.accessCounts.Report = countSSHSourceRefusal
	}
	endpoints, err := s.configuredEndpoints()
	if err != nil {
		return fmt.Errorf("the listeners of the SSH server: %w", err)
	}
	opened, err := s.openListeners(vrffollow.WithWait(ctx), endpoints)
	if err != nil {
		return err
	}

	s.wish = srv
	if err := s.serveOpened(srv, endpoints, opened); err != nil {
		s.wish = nil
		return fmt.Errorf("serve SSH server: %w", err)
	}
	s.setServed(endpoints, opened)
	return nil
}

// currentSourceAccess returns the active source-address policy, defaulting to
// an unrestricted policy if none was stored.
func (s *Server) currentSourceAccess() *sourceaccess.Policy {
	if p := s.sourceAccess.Load(); p != nil {
		return p
	}
	p := normalizeSourceAccess(nil)
	s.sourceAccess.Store(p)
	return p
}

// SetSourceAccess replaces the source-address policy on every bound SSH
// listener without rebinding or closing established sessions. A nil policy
// admits every source. Safe for concurrent use.
func (s *Server) SetSourceAccess(p *sourceaccess.Policy) {
	policy := normalizeSourceAccess(p)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sourceAccess.Store(policy)
	if al, ok := s.listener.(*sourceaccess.Listener); ok {
		al.SetPolicy(policy)
	}
	for _, ln := range s.extraListeners {
		if al, ok := ln.(*sourceaccess.Listener); ok {
			al.SetPolicy(policy)
		}
	}
}

// closeListeners closes each listener. A close error has no caller that could
// act on it: the socket is being dropped, and the descriptor is gone either way.
func closeListeners(listeners []net.Listener) {
	for _, ln := range listeners {
		_ = ln.Close() //nolint:errcheck // Dropping the socket; nothing can act on a close error.
	}
}

// Addresses answers the configured listeners the server is serving, in
// config order, or nil when it is not running. A listener that waits for its
// VRF device is one of them. The reload listener migration compares them with
// the reloaded config (cmd/ze/hub/listener_migrate.go). Safe for concurrent use.
func (s *Server) Addresses() []vrfnet.Endpoint {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.endpoints)
}

// Reconfigure moves the running server to endpoints, all or none. It binds
// every added address before it closes any removed one, so on a bind failure
// it closes what it bound and answers the error with the previous set still
// serving; only then does it close the removed listeners. An empty slice closes
// every open listener while keeping the server alive so a later commit or
// rollback can reopen it; callers pass the default 127.0.0.1:2222 endpoint
// explicitly when SSH is enabled with an empty server list. It is the reload
// half of Start: the hub's listener migration calls it (Reconfigurable,
// cmd/ze/hub/listener_migrate.go), and rolls back the services it already
// moved when this one fails.
//
// One address in two network instances is two listeners. An endpoint that the
// server has already is left alone, also while it waits for its VRF device. A
// new one in an instance whose device does not exist is refused, unless ctx is
// one of vrffollow.WithWait: the listener then waits.
//
// An address that moves between families on one port (127.0.0.1:22 to
// 0.0.0.0:22) cannot bind while the old listener holds the port, so that
// change is refused and the old set keeps serving.
func (s *Server) Reconfigure(ctx context.Context, endpoints []vrfnet.Endpoint) error {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.wish == nil {
		return errSSHServerNotRunning
	}
	target := slices.Clone(endpoints)
	if dup, ok := firstDuplicate(target); ok {
		return fmt.Errorf("SSH listener %s is listed twice: remove one of the two entries", dup)
	}

	current := make(map[vrfnet.Endpoint]net.Listener, len(s.endpoints))
	for i, endpoint := range s.endpoints {
		current[endpoint] = s.listenerAt(i)
	}
	var added []vrfnet.Endpoint
	for _, endpoint := range target {
		if _, kept := current[endpoint]; !kept {
			added = append(added, endpoint)
		}
	}

	opened, err := s.openListeners(ctx, added)
	if err != nil {
		return err
	}
	if err := s.serveOpened(s.wish, added, opened); err != nil {
		return fmt.Errorf("serve SSH listener: %w", err)
	}

	fresh := make(map[vrfnet.Endpoint]net.Listener, len(added))
	for i, endpoint := range added {
		fresh[endpoint] = opened[i]
	}
	next := make([]net.Listener, 0, len(target))
	for _, endpoint := range target {
		if ln, kept := current[endpoint]; kept {
			next = append(next, ln)
			delete(current, endpoint)
			continue
		}
		next = append(next, fresh[endpoint])
	}

	// What remains in current is the removed set, closed only now that every
	// new address serves.
	for endpoint, ln := range current {
		if err := ln.Close(); err != nil {
			s.logger.Warn("SSH listener removed by a reload did not close cleanly", "address", endpoint.String(), "error", err)
		}
	}
	s.setServed(target, next)
	return nil
}

// firstDuplicate answers the first endpoint that appears twice.
func firstDuplicate(endpoints []vrfnet.Endpoint) (vrfnet.Endpoint, bool) {
	seen := make(map[vrfnet.Endpoint]struct{}, len(endpoints))
	for _, endpoint := range endpoints {
		if _, ok := seen[endpoint]; ok {
			return endpoint, true
		}
		seen[endpoint] = struct{}{}
	}
	return vrfnet.Endpoint{}, false
}

// listenerAt answers the listener serving s.endpoints[i]. The caller MUST
// hold s.mu.
func (s *Server) listenerAt(i int) net.Listener {
	if i == 0 {
		return s.listener
	}
	return s.extraListeners[i-1]
}

// Stop seals model admission, shuts down the network, and joins all admitted
// model cleanup before returning. The owner MUST call it before store release.
// ctx bounds network shutdown only: expiry permits forced network closure, and
// successful closure and model cleanup complete the stop. Cancellation and
// independent network/close errors remain failures and cannot drop accepted
// history. Only modelDrainLimit ends the join, for a storage call
// that has stopped answering: Stop then answers errModelDrainOverdue. A write that
// session has not begun yet fails once the store closes, with the fs.ErrClosed
// storage.store answers. The stuck write itself holds the store's lock, so closing
// the store waits for it. Start cannot open a new generation until this returns,
// nor while a session this gave up on is still running.
func (s *Server) Stop(ctx context.Context) error {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	s.mu.Lock()
	network, models := s.wish, s.models
	s.mu.Unlock()
	if network == nil {
		return nil
	}
	models.seal()
	s.logger.Info("SSH server stopping")
	err := network.Shutdown(ctx)
	// Capture the allowance before forced Close can block. A joined listener
	// failure or a deadline returned before this allowance expired must survive.
	graceExpired := false
	if err == context.DeadlineExceeded { //nolint:errorlint // Only the exact native sentinel is grace expiry; joined listener failures must survive.
		if ctx.Err() == context.DeadlineExceeded {
			graceExpired = true
		}
	}
	if err != nil {
		closeError := network.Close()
		if graceExpired {
			err = closeError
		} else {
			err = errors.Join(err, closeError)
		}
	}
	// Factories use Server getters. Never hold s.mu while joining them, and
	// never confuse the vendor's connection join with model cleanup.
	if !models.wait(s.modelDrainLimit) {
		// The hub's stop hook has no caller to hand an error to, so this line
		// is what tells the operator.
		s.logger.Error("SSH server stopped waiting for an editor session's storage write, so ze stops without it; command history or an unsaved edit may be lost, check the disk holding the configuration store",
			"limit", s.modelDrainLimit)
		err = errors.Join(err, errModelDrainOverdue)
	}
	s.mu.Lock()
	s.wish = nil
	s.listener = nil
	s.extraListeners = nil
	s.endpoints = nil
	s.mu.Unlock()
	return err
}

// loginGrace is how long a connection may take to log in, as long as OpenSSH
// gives. The idle timeout does not bound it, because one octet renews that.
const loginGrace = 2 * time.Minute

// withLoginGrace closes a connection that did not log in within loginGrace.
func withLoginGrace(srv *ssh.Server) error {
	srv.HandshakeTimeout = loginGrace
	return nil
}

// withCryptoServerConfig returns an ssh.Option configuring KEX preference order
// and public-key authentication algorithms while dropping legacy SHA-1 entries.
// It also has the library report each authentication attempt to completeLogin.
func (s *Server) withCryptoServerConfig() ssh.Option {
	return func(srv *ssh.Server) error {
		srv.ServerConfigCallback = func(ctx ssh.Context) *gossh.ServerConfig {
			cfg := &gossh.ServerConfig{
				PublicKeyAuthAlgorithms: slices.Clone(preferredSSHPublicKeyAuthAlgos),
				AuthLogCallback: func(conn gossh.ConnMetadata, method string, err error) {
					s.completeLogin(ctx, conn, method, err)
				},
			}
			cfg.KeyExchanges = slices.Clone(preferredSSHKeyExchanges)
			return cfg
		}
		return nil
	}
}

// loadStoredHostKey reads an existing host key from storage. When the caller
// left host-key unset and ssh_host_ecdsa_key does not yet exist, it checks for
// a legacy ssh_host_ed25519_key so existing installations keep their host key
// unchanged without breaking clients' known_hosts.
func (s *Server) loadStoredHostKey(store storage.Storage, keyPath string) ([]byte, bool, error) {
	if store == nil {
		return nil, false, nil
	}
	if store.Exists(keyPath) {
		data, err := store.ReadFile(keyPath)
		if err != nil {
			return nil, false, fmt.Errorf("read host key from storage: %w", err)
		}
		return data, true, nil
	}
	if !s.defaultedHostKey {
		return nil, false, nil
	}
	legacyKeyPath := filepath.Join(filepath.Dir(keyPath), legacyDefaultHostKeyFile)
	if !store.Exists(legacyKeyPath) {
		return nil, false, nil
	}
	data, err := store.ReadFile(legacyKeyPath)
	if err != nil {
		return nil, false, fmt.Errorf("read legacy host key from storage: %w", err)
	}
	s.logger.Info("loaded existing SSH host key", "path", legacyKeyPath)
	return data, true, nil
}

// resolveHostKeyOption returns the Wish host key option.
// The key is always read from (or generated into) the storage layer and
// served from memory via WithHostKeyPEM. Never uses WithHostKeyPath, which
// would auto-generate both .key and .pub files on the physical filesystem,
// bypassing the zefs blob store.
//
// When HostCertPath is configured, the host key is wrapped with the certificate
// via gossh.NewCertSigner so clients that trust the signing CA skip TOFU.
func (s *Server) resolveHostKeyOption() (ssh.Option, error) {
	store := s.config.Storage
	keyPath := s.config.HostKeyPath

	keyPEM, found, err := s.loadStoredHostKey(store, keyPath)
	if err != nil {
		return nil, err
	}
	if !found {
		priv, genErr := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
		if genErr != nil {
			return nil, fmt.Errorf("generate host key: %w", genErr)
		}
		pkcs8Bytes, marshalErr := x509.MarshalPKCS8PrivateKey(priv)
		if marshalErr != nil {
			return nil, fmt.Errorf("marshal host key: %w", marshalErr)
		}
		keyPEM = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8Bytes})

		if store != nil {
			if writeErr := store.WriteFile(keyPath, keyPEM, 0o600); writeErr != nil {
				return nil, fmt.Errorf("store host key: %w", writeErr)
			}
		}
		s.logger.Info("generated SSH host key", "path", keyPath)
	}

	if s.config.HostCertPath == "" {
		return wish.WithHostKeyPEM(keyPEM), nil
	}

	return s.hostKeyWithCertOption(keyPEM)
}

// hostKeyWithCertOption wraps the host key PEM with a certificate to produce
// a CertSigner. Clients that trust the CA no longer see TOFU prompts.
func (s *Server) hostKeyWithCertOption(keyPEM []byte) (ssh.Option, error) {
	certPath := s.config.HostCertPath
	store := s.config.Storage

	var certBytes []byte
	if store != nil && store.Exists(certPath) {
		data, err := store.ReadFile(certPath)
		if err != nil {
			return nil, fmt.Errorf("read host certificate from storage: %w", err)
		}
		certBytes = data
	} else {
		data, err := readFileFromDisk(certPath)
		if err != nil {
			return nil, fmt.Errorf("read host certificate: %w", err)
		}
		certBytes = data
	}

	signer, err := gossh.ParsePrivateKey(keyPEM)
	if err != nil {
		return nil, fmt.Errorf("parse host key for certificate: %w", err)
	}

	pub, _, _, _, parseErr := gossh.ParseAuthorizedKey(certBytes)
	if parseErr != nil {
		return nil, fmt.Errorf("parse host certificate: %w", parseErr)
	}
	cert, ok := pub.(*gossh.Certificate)
	if !ok {
		return nil, errHostCertificateFileDoesNotContain
	}

	certSigner, err := gossh.NewCertSigner(cert, signer)
	if err != nil {
		return nil, fmt.Errorf("create certificate signer: %w", err)
	}

	s.logger.Info("loaded SSH host certificate", "path", certPath)

	return func(srv *ssh.Server) error {
		srv.AddHostKey(certSigner)
		return nil
	}, nil
}

func readFileFromDisk(path string) ([]byte, error) {
	return os.ReadFile(path) //nolint:gosec // path is from config, not user input
}

// maxSessionsMiddleware returns middleware that enforces the max sessions limit.
func (s *Server) maxSessionsMiddleware() wish.Middleware {
	return func(next ssh.Handler) ssh.Handler {
		return func(sess ssh.Session) {
			current := s.activeSessions.Add(1)
			defer s.activeSessions.Add(-1)

			if int(current) > s.config.MaxSessions {
				fmt.Fprintf(sess, "maximum sessions reached (%d), try again later\n", s.config.MaxSessions) //nolint:errcheck // best-effort message
				sess.Exit(1)                                                                                //nolint:errcheck // A refusing session may already be closed.
				return
			}
			next(sess)
		}
	}
}

// execMiddleware handles non-interactive SSH exec commands (e.g., "ssh daemon stop").
// If the session has a command, it dispatches through the executor and renders the
// answer with the command's pipe chain, or with the configured default format
// (ze.cli.format) when the chain names none. A handler answering with a row
// generator is rendered record by record as the rows arrive, and a client that
// declared the answer shape also receives the frame on stderr (answer.go).
// Lifecycle aliases use that same command path. The plugin protocol channel and
// streaming commands are answered before the split because they have their own
// response writer.
// Interactive sessions (no command) pass through to the next middleware (BubbleTea).
func (s *Server) execMiddleware() wish.Middleware {
	return func(next ssh.Handler) ssh.Handler {
		return func(sess ssh.Session) {
			// The raw line, never sess.Command(): that one splits the line with a
			// shell lexer, which drops every quote, and joining its words again
			// turned `system command help name "show version"` into a call
			// naming `show`. The dispatcher's own scanner (command.ScanInvocation)
			// reads the quotes, and the pipe split below keeps a quoted `|`.
			input := strings.TrimSpace(sess.RawCommand())
			if input == "" {
				next(sess) // interactive session
				return
			}

			// The full (unredacted) command still flows to the executor below; only
			// the logged form is sanitized via loggedCommand.
			s.logger.Info("SSH exec command", "user", sess.User(), "command", loggedCommand(input), "remote", sess.RemoteAddr().String())

			// The exec channel reads its declared session keys before any
			// command runs, so an unknown or duplicate value is refused by name
			// rather than ignored (execStreamRendering, execAnswerFramed,
			// execCLIWidth). The interactive keys (ZE_CONFIG_NAME, ZE_CLI_MODE)
			// select a terminal, and a one-shot exec has none, so it still
			// ignores them.
			rendering, renderingErr := execStreamRendering(sess.Environ())
			if renderingErr != nil {
				writeExecError(sess, renderingErr)
				sess.Exit(1) //nolint:errcheck // best-effort
				return
			}
			framed, frameErr := execAnswerFramed(sess.Environ(), routeSSHExec)
			if frameErr != nil {
				writeExecError(sess, frameErr)
				sess.Exit(1) //nolint:errcheck // best-effort
				return
			}
			envWidth, widthErr := execCLIWidth(sess.Environ(), routeSSHExec)
			if widthErr != nil {
				writeExecError(sess, widthErr)
				sess.Exit(1) //nolint:errcheck // best-effort
				return
			}

			// Bare lifecycle controls share the command dispatcher. The normal
			// answer writer owns completion, including refused or failed writes.
			if canonical, recognized := contract.LifecycleCommand(input); recognized {
				input = canonical
			}
			if input == commandReboot {
				input = "request reboot"
			}
			lcInput := strings.ToLower(strings.TrimSpace(input))

			s.mu.Lock()
			factory := s.executorFactory
			streamFactory := s.streamingExecutorFactory
			pluginProto := s.pluginProtocolFunc
			s.mu.Unlock()

			// Handle plugin protocol sessions (debug shell).
			// The SSH channel becomes bidirectional plugin transport, and its
			// handler judges whether this user may open it (PluginProtocolFunc).
			if lcInput == plugin.AdHocSessionCommand {
				if pluginProto == nil {
					fmt.Fprintln(sess.Stderr(), "error: plugin protocol not available (daemon still starting)") //nolint:errcheck // best-effort
					sess.Exit(1)                                                                                //nolint:errcheck // best-effort
					return
				}
				remoteAddr := sshRemoteAddr(sess.RemoteAddr())
				execCtx := sourceaccess.WithCommitOrigin(
					sess.Context(),
					sshCommitOrigin(sess, remoteAddr, false),
				)
				caller := plugin.CallerIdentity{
					Username: sess.User(), RemoteAddr: remoteAddr,
					Authorizer: getSessionAuthorizer(sess), Surface: componentSSH,
				}
				if err := pluginProto(execCtx, caller, sess, sess); err != nil {
					fmt.Fprintf(sess.Stderr(), "error: %v\n", err) //nolint:errcheck // best-effort
					sess.Exit(1)                                   //nolint:errcheck // best-effort
				}
				return
			}

			// Interactive commands without a pipe chain run as live sessions
			// over the SSH channel with raw streams (no width-framed answer
			// envelopes on stderr). Piped lines fall through to one-shot
			// dispatch so the derived bounded record can be rendered (AC-4).
			if !hasExecPipeChain(input) && s.isInteractiveCommand(input) {
				s.runInteractiveExec(sess, input, sess.User(), sshRemoteAddr(sess.RemoteAddr()), getSessionAuthorizer(sess))
				return
			}

			// Streaming is judged on the command part, so pipe tokens can
			// neither hide a stream nor reach its handler arguments
			// (pluginserver.IsStreamingCommand). The typed line goes to the
			// daemon whole: its stream executor accounts and authorizes what
			// was typed, partitions the chain and applies it, and refuses
			// `| save` before any daemon-side destination exists. With the
			// rendering key set the daemon leaves the presentation suffix to
			// the client and still applies every operation before it.
			isStreaming := plugindispatch.IsStreamingCommand(input)
			if streamFactory != nil && isStreaming {
				streamExec := streamFactory(sess.User(), sess.RemoteAddr().String(), getSessionAuthorizer(sess))
				streamErr := streamExec(sess.Context(), sess, StreamRequest{Line: input, Rendering: rendering})
				if streamErr != nil {
					writeExecError(sess, streamErr)
					sess.Exit(1) //nolint:errcheck // best-effort
				}
				return
			}

			if streamFactory == nil && isStreaming {
				s.reportRefusal(sess, input, plugin.RefusalKindUnavailable)
				fmt.Fprintln(sess.Stderr(), "error: streaming not available (daemon still starting)") //nolint:errcheck // best-effort
				sess.Exit(1)                                                                          //nolint:errcheck // best-effort
				return
			}

			// Dispatch through command executor.
			if factory == nil {
				s.reportRefusal(sess, input, plugin.RefusalKindUnavailable)
				fmt.Fprintln(sess.Stderr(), "error: command executor not ready") //nolint:errcheck // best-effort
				sess.Exit(1)                                                     //nolint:errcheck // best-effort
				return
			}

			// The typed line goes to the dispatcher whole, and this channel
			// renders the residual chain: the executor states it renders
			// (CommandExecutor), so the dispatcher hands the command's declared
			// operations to its handler and answers data, and the formatter
			// built here from the same partition (command.ReadDispatchLine)
			// applies the rest of the chain. It renders the answer in the format
			// the chain names, or in the configured default (ze.cli.format) when
			// it names none. An exec channel holds no per-session "set cli
			// format" override, so the session format is empty.
			renderOpts := command.RenderOptions{Width: execRenderWidth(sess, envWidth), Resolve: s.LineResolver()}
			_, formatOutput, pipeErr := command.ProcessPipesDefaultFormatCheckedWithOptions(input, "", renderOpts)
			if pipeErr != "" {
				s.reportRefusal(sess, input, plugin.RefusalKindLine)
				fmt.Fprintln(sess.Stderr(), "error:", pipeErr) //nolint:errcheck // best-effort
				sess.Exit(1)                                   //nolint:errcheck // best-effort
				return
			}

			// Only a client that opted in via ZE_ANSWER_FRAME=1 receives the
			// stderr answer frame. When enabled, the frame holds one pooled
			// line buffer for the whole answer and releases it on every exit.
			var frame *answerFrame
			if framed {
				frame = newAnswerFrame(sess.Stderr())
				defer frame.release()
			}

			remoteAddr := sshRemoteAddr(sess.RemoteAddr())
			execCtx := sourceaccess.WithCommitOrigin(
				sess.Context(),
				sshCommitOrigin(sess, remoteAddr, false),
			)
			executor := factory(execCtx, sess.User(), remoteAddr, getSessionAuthorizer(sess))
			result, err := executor(input)
			if err != nil {
				if result != nil {
					if metadata, completed := result.Response.RecordAnswerMetadata(); completed {
						completion := metadata.Tail()
						switch rpc.Verdict(&completion) {
						case rpc.VerdictError, rpc.VerdictAborted, rpc.VerdictPartial:
							// A completed record outcome owns its progress and its
							// failure. Render both through the ordinary frame path.
							if _, writeErr := writeExecAnswer(sess, frame, input, formatOutput, renderOpts, result); writeErr != nil {
								writeExecError(sess, writeErr)
							}
							sess.Exit(1) //nolint:errcheck // best-effort
							result.TransportComplete()
							return
						}
					}
				}
				// A command that refused and still answered a document has it
				// written on stdout first, as the local route prints it. What
				// it warned about goes to stderr, above the error.
				documents := writeExecRefusedAnswer(sess, formatOutput, result, err)
				writeExecFailure(sess, frame, documents, execFailureWarnings(result, err), err)
				sess.Exit(1) //nolint:errcheck // best-effort
				result.TransportComplete()
				return
			}

			completion, writeErr := writeExecAnswer(sess, frame, input, formatOutput, renderOpts, result)
			if writeErr != nil {
				// No terminator is written now, which is what states a short
				// answer to a client reading the frame. The text says why, for
				// an operator reading the session.
				writeExecError(sess, writeErr)
				sess.Exit(1) //nolint:errcheck // best-effort
				result.TransportComplete()
				return
			}
			// A late failure can be known only after the rows and terminator
			// were written. Its exit status agrees with that completed frame.
			switch rpc.Verdict(&completion) {
			case rpc.VerdictDone, rpc.VerdictWarning:
			default:
				sess.Exit(1) //nolint:errcheck // best-effort
			}
			result.TransportComplete()
		}
	}
}

// execRenderWidth returns the column width for an exec channel: the attached
// PTY window width when positive, otherwise the validated ZE_CLI_WIDTH value,
// otherwise 0 (unbounded horizontal width).
func execRenderWidth(sess ssh.Session, envWidth int) int {
	pty, _, hasPty := sess.Pty()
	if hasPty {
		if pty.Window.Width > 0 {
			return pty.Window.Width
		}
	}
	return envWidth
}

// Streaming command detection and argument extraction are handled by
// pluginserver.IsStreamingCommand(), then pluginserver.Dispatcher.ReadStreamLine
// and pluginserver.GetStreamingHandlerRendered().
// These use a prefix-keyed registry instead of a hardcoded prefix constant.

// teaHandler creates a per-session Bubble Tea model using the session model factory.
// Each SSH session gets a command-mode model with an executor wired.
// If an executor factory is set, it creates a per-session executor with the
// authenticated username (for authorization context). Falls back to config.Executor.
func (s *Server) teaHandler(sess ssh.Session) (tea.Model, []tea.ProgramOption) {
	owner, ok := sess.(*modelSession)
	if !ok {
		writeExecError(sess, errSessionModelOwnerMissing)
		sess.Exit(1) //nolint:errcheck // The missing owner already refuses this session.
		return nil, nil
	}
	username := sess.User()
	remoteAddr := sshRemoteAddr(sess.RemoteAddr())
	request, err := parseSessionRequest(sess.Environ())
	if err != nil {
		writeExecError(sess, err)
		_ = sess.Exit(1)
		return nil, nil
	}
	aiMeta, aiWarn := parseSessionAIForward(sess.Environ())
	request.AIWarning = aiWarn
	if aiMeta.Enabled {
		request.AIForward = aiMeta
		request.DialAI = newReverseAIChannelDialer(sess)
	}
	origin := sshCommitOrigin(sess, remoteAddr, true)
	request.Monitored = s.monitoredSession(sess.Context(), origin)
	sessCtx := sourceaccess.WithCommitOrigin(sess.Context(), origin)
	model, err := s.createSessionModel(sessCtx, username, remoteAddr, getSessionAuthorizer(sess), request)
	if err != nil {
		writeExecError(sess, err)
		_ = sess.Exit(1)
		return nil, nil
	}
	if closer, ok := model.(io.Closer); ok {
		owner.closer = closer
	}
	s.logger.Info("SSH session started", "user", username, "remote", remoteAddr)
	// The daemon owns SIGINT and SIGTERM for stop-drain and ordered teardown;
	// wish/v2/bubbletea cancels each session via sess.Context() when Server.Stop
	// runs. Without this option, Bubble Tea installs a process-wide signal
	// handler that exits active SSH TUI sessions as soon as SIGTERM arrives,
	// before the stop drain completes.
	return model, []tea.ProgramOption{tea.WithoutSignalHandler()}
}

type sessionInputCloser struct {
	pipeR *os.File
	pipeW *os.File
	inner io.Closer
}

func (c *sessionInputCloser) Close() error {
	var errs []error
	if c.pipeR != nil {
		if err := c.pipeR.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			errs = append(errs, err)
		}
	}
	if c.pipeW != nil {
		if err := c.pipeW.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			errs = append(errs, err)
		}
	}
	if c.inner != nil {
		if err := c.inner.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

type sshSessionInput struct {
	*os.File
	mu      sync.Mutex
	sink    func([]byte) error
	eofSink func() error
}

// DivertInput redirects bytes read by pumpSSHInput from the Bubble Tea pipe to
// writeFn (and EOF to eofFn) until the returned restore function is called.
// Keeping a single reader goroutine on the ssh.Session prevents keystrokes
// from being stolen during tea.Exec terminal release and restore.
func (s *sshSessionInput) DivertInput(writeFn func([]byte) error, eofFn func() error) func() {
	s.mu.Lock()
	s.sink = writeFn
	s.eofSink = eofFn
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		s.sink = nil
		s.eofSink = nil
		s.mu.Unlock()
	}
}

func (s *sshSessionInput) sinks() (func([]byte) error, func() error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sink, s.eofSink
}

func pumpSSHInput(sess io.Reader, pipeW *os.File, in *sshSessionInput) {
	defer func() {
		_ = pipeW.Close() //nolint:errcheck // closing write end signals EOF to Bubble Tea cancel reader
	}()
	buf := make([]byte, interactiveReadBufSize)
	for {
		n, readErr := sess.Read(buf)
		if n > 0 {
			sink, _ := in.sinks()
			if sink != nil {
				chunk := make([]byte, n)
				copy(chunk, buf[:n])
				_ = sink(chunk) //nolint:errcheck // target session may already be closing
			} else if _, writeErr := pipeW.Write(buf[:n]); writeErr != nil {
				return
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				_, eofSink := in.sinks()
				if eofSink != nil {
					_ = eofSink() //nolint:errcheck // target session may already be closing
				}
			}
			return
		}
	}
}

// teaProgramHandler wraps SSH session input in an os.Pipe so Bubble Tea's
// cancel reader can cancel reads cleanly via epoll across tea.Exec terminal
// release/restore without stealing keystrokes from or back to child sessions.
func (s *Server) teaProgramHandler(sess ssh.Session) *tea.Program {
	model, opts := s.teaHandler(sess)
	if model == nil {
		return nil
	}
	progOpts := append(bubbletea.MakeOptions(sess), opts...)
	pipeR, pipeW, err := os.Pipe()
	if err == nil {
		in := &sshSessionInput{File: pipeR}
		go pumpSSHInput(sess, pipeW, in)
		if owner, ok := sess.(*modelSession); ok {
			owner.closer = &sessionInputCloser{pipeR: pipeR, pipeW: pipeW, inner: owner.closer}
		}
		progOpts = append(progOpts, tea.WithInput(in))
	}
	return tea.NewProgram(model, progOpts...)
}

// sshRemoteAddr returns the string form of an address of an SSH connection, or empty when
// the session carries none.
func sshRemoteAddr(addr net.Addr) string {
	if addr == nil {
		return ""
	}
	return addr.String()
}

// sshCommitOrigin returns the origin of a commit that sess makes from remoteAddr.
func sshCommitOrigin(sess ssh.Session, remoteAddr string, supportsConfirm bool) sourceaccess.CommitOrigin {
	local := sess.LocalAddr()
	return sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, sess.User(), remoteAddr, false, supportsConfirm).
		WithLocalAddr(sshRemoteAddr(local)).
		WithNetworkInstance(sourceaccess.AddrNetworkInstance(local))
}

// sessionCloseMiddleware captures the stable generation assembled by Start
// under s.mu. It reserves before factory invocation and closes this channel's
// actual model after the inner handler, including no-PTY refusal and panic.
// The channel-local cell avoids the connection Context's shared closer slot.
func (s *Server) sessionCloseMiddleware() wish.Middleware {
	models := s.models
	return func(next ssh.Handler) ssh.Handler {
		return func(sess ssh.Session) {
			if !models.admit() {
				io.WriteString(sess.Stderr(), "error: SSH server is stopping; reconnect when the daemon is ready\n") //nolint:errcheck // Best-effort refusal.
				sess.Exit(1)                                                                                         //nolint:errcheck // No model or worker was admitted.
				return
			}
			defer models.finish()
			owner := &modelSession{Session: sess}
			defer func() {
				if owner.closer != nil {
					if err := owner.closer.Close(); err != nil {
						s.logger.Warn("SSH session close", "user", sess.User(), "error", err)
					}
				}
			}()
			next(owner)
		}
	}
}
