// Design: docs/architecture/config/syntax.md -- environment service config extraction
// Related: constants.go -- configTrue used for boolean checks
// Related: source_access.go -- SourceAccessMembers used for allow-from and deny-from extraction

package config

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/pkg/fleet"
)

var (
	errEnvironmentMcpAuthModeSecretList       = errors.New("environment.mcp: auth-mode=secret-list requires at least one identity")
	errEnvironmentMcpIdentityEntryMissingName = errors.New("environment.mcp: identity entry missing name")
	errEnvironmentMcpAuthModeOauthRequires    = errors.New("environment.mcp: auth-mode=oauth requires oauth.authorization-server")
	errEnvironmentMcpAuthModeOauthRequires2   = errors.New("environment.mcp: auth-mode=oauth requires oauth.audience")
	errEnvironmentMcpTlsCertSetWithout        = errors.New("environment.mcp.tls: cert set without key")
	errEnvironmentMcpTlsKeySetWithout         = errors.New("environment.mcp.tls: key set without cert")
)

// loaderLogger is the config loader subsystem logger (lazy initialization).
var loaderLogger = slogutil.LazyLoggerWithDesc("config.loader", "Configuration loader and section extraction")

const loopbackIP = "127.0.0.1"

// codeDoctorServiceNotStarted is spelled here because cmd/ze/hub, which
// registers the code and the check that declares it, imports this package.
const codeDoctorServiceNotStarted = "doctor-service-not-started"

// fixListenerWithoutDefault clears a listener the schema gives no default: an
// entry that writes both leaves needs none. The missing default is itself a
// defect of the build, because each service's module declares one.
const fixListenerWithoutDefault = "write both ip and port on a server entry of this list, or install a complete ze build"

// The endpoint a REST or gRPC transport binds when nothing names one. Both are
// loopback: REST has no TLS and refuses any other address, and gRPC refuses one
// without authentication and TLS, so a wider default would leave an enabled
// transport down. An operator who wants gRPC on the network writes the address.
//
// A transport the config describes takes them from the schema, where
// ze-rest-conf.yang and ze-grpc-conf.yang refine the same values. The constants
// serve the listen variables, which are registered before any schema exists and
// can start a transport no config block describes
// (TestAPIDefaultsAgreeWithTheModel).
const (
	APIDefaultHost     = loopbackIP
	APIDefaultRESTPort = "8081"
	APIDefaultGRPCPort = "50051"

	APIDefaultRESTListen = APIDefaultHost + ":" + APIDefaultRESTPort
	APIDefaultGRPCListen = APIDefaultHost + ":" + APIDefaultGRPCPort
)

// MCP auth-mode YANG enumeration values. These are the raw string forms
// parsed from YANG; typed enum lives in internal/component/mcp/auth.go.
// enumeration: gated by TestMCPAuthModesMatchTheModel
const (
	mcpAuthSecret     = "secret"
	mcpAuthSecretList = "secret-list"
	mcpAuthOAuth      = "oauth"
)

// ServerEndpoint is one parsed "ip:port" pair from a YANG `list server {}`
// under any environment.<service> block. Shared by web, mcp, and looking-glass
// extraction helpers. Transport-level flags (auth, cors) live on the
// surrounding config struct, not on the endpoint, because they apply to every
// listener of the same service. The looking glass is the exception: each of
// its entries chooses HTTPS or HTTP, and LGServerEndpoint carries that choice.
type ServerEndpoint struct {
	Host string // Listen host (e.g. 0.0.0.0)
	Port string // Listen port
	// Instance is the leaf network-instance of the entry, as written, and empty
	// when the entry has none. ExtractServerEntries fills it. The text of Listen
	// has no instance: a service that opens a socket in the one the entry names
	// MUST read Endpoint.
	Instance string
}

// Listen returns host:port in the form net.Listen and net.SplitHostPort read:
// an IPv6 host is bracketed ("[::1]:9339", "[fe80::1%eth0]:9339"). Joined
// without brackets, "::1:9339" parses as no address at all, so every reader
// that classifies or binds it (the management-listener guard, gNMI Serve, the
// listeners themselves) took a loopback IPv6 listener for a non-loopback one
// or failed to bind it. A host that already carries its brackets is kept
// as written.
func (e ServerEndpoint) Listen() string {
	var tb textbuf.Buffer
	if strings.HasPrefix(e.Host, "[") {
		return tb.Str(e.Host).Byte(':').Str(e.Port).String()
	}
	return tb.HostPort(e.Host, e.Port).String()
}

// CompleteServerEndpoint answers the endpoint an entry of the ze:listener list
// at listPath (for example "environment/web/server") binds. An empty host or
// port takes the default the schema declares for that leaf, which the service's
// module states with a refine of zt:listener. It is an error when the schema
// declares none, or holds no such list because the build leaves the service out:
// an endpoint with an empty port would bind an ephemeral one.
func CompleteServerEndpoint(listPath, host, port string) (ServerEndpoint, error) {
	if host != "" && port != "" {
		return ServerEndpoint{Host: host, Port: port}, nil
	}
	schema, err := YANGSchema()
	if err != nil {
		return ServerEndpoint{}, fmt.Errorf("load the YANG schema: %w", err)
	}
	if host == "" {
		if host, err = SchemaDefaultString(schema, listPath+"/ip"); err != nil {
			return ServerEndpoint{}, err
		}
	}
	if port == "" {
		if port, err = SchemaDefaultString(schema, listPath+"/port"); err != nil {
			return ServerEndpoint{}, err
		}
	}
	return ServerEndpoint{Host: host, Port: port}, nil
}

// ExtractServerEntries reads the `server` list under a service container, in
// the order written, completing each entry with the schema defaults of the list
// at listPath. A present but empty leaf counts as omitted. An entry no default
// can complete is logged and left out, so nothing binds it.
func ExtractServerEntries(svc *Tree, listPath string) []ServerEndpoint {
	entries := svc.GetListOrdered("server")
	out := make([]ServerEndpoint, 0, len(entries))
	for _, entry := range entries {
		if ep, usable := completeServerEntry(entry.Key, entry.Value, listPath); usable {
			out = append(out, ep)
		}
	}
	return out
}

// completeServerEntry completes one entry of the list at listPath, and answers
// false after logging why when no schema default can.
func completeServerEntry(key string, entry *Tree, listPath string) (ServerEndpoint, bool) {
	host, _ := entry.Get("ip")
	port, _ := entry.Get("port")
	ep, err := CompleteServerEndpoint(listPath, host, port)
	if err != nil {
		loaderLogger().Error("listener entry has no usable endpoint; not started",
			"code", codeDoctorServiceNotStarted, "list", listPath, "entry", key, "error", err, "fix", fixListenerWithoutDefault)
		return ServerEndpoint{}, false
	}
	ep.Instance, _ = entry.Get(listenerInstanceLeaf)
	return ep, true
}

// extractServerList is ExtractServerEntries for a service that listens on the
// schema's default endpoint when the list is empty. It then answers that one
// endpoint, which an empty list has no entry to carry.
func extractServerList(svc *Tree, listPath string) []ServerEndpoint {
	if len(svc.GetListOrdered("server")) > 0 {
		return ExtractServerEntries(svc, listPath)
	}
	ep, err := CompleteServerEndpoint(listPath, "", "")
	// refuse-by-default: guards PlanLGEndpoints -- no endpoint plans no listener, and the ERROR line names the fix
	if err != nil {
		loaderLogger().Error("service has no default endpoint; not started",
			"code", codeDoctorServiceNotStarted, "list", listPath, "error", err, "fix", fixListenerWithoutDefault)
		return nil
	}
	return []ServerEndpoint{ep}
}

// WebListenConfig holds parsed environment.web settings.
// Servers is non-empty when ExtractWebConfig returns ok=true, unless the schema
// declares no default for environment/web/server.
type WebListenConfig struct {
	Servers  []ServerEndpoint // One entry per YANG `server <name> {}` block (defaults synthesized if empty)
	Insecure bool             // Disable authentication (forces every entry to 127.0.0.1)
	// Certificate names an entry in the PKI store to serve on the HTTPS
	// listener. Empty selects the self-signed certificate. A non-empty name
	// that does not resolve is a startup/reload error, never a fallback.
	Certificate string
	AllowFrom   []string // Source-access allow-from members (nil = absent)
	DenyFrom    []string // Source-access deny-from members (nil = absent)
}

// ExtractWebSettings returns the environment.web settings whenever the block
// exists, whether or not it asks for a listener.
//
// ok=true means "the operator wrote a web block".
func ExtractWebSettings(tree *Tree) (WebListenConfig, bool) {
	cfg, _, present := extractWebBlock(tree)
	if !present {
		return WebListenConfig{}, false
	}
	return cfg, true
}

// ExtractWebConfig returns the environment.web config if enabled.
// Every YANG list entry is returned in insertion order; callers that only
// want the first endpoint take `cfg.Servers[0]`.
//
// ok=true means "config asks for a web listener".
func ExtractWebConfig(tree *Tree) (WebListenConfig, bool) {
	cfg, enabled, present := extractWebBlock(tree)
	if !present || !enabled {
		return WebListenConfig{}, false
	}
	return cfg, true
}

// extractWebBlock parses environment.web in full and reports both whether the
// block exists (present) and whether it asks for a listener (enabled). It
// applies no gate of its own; each caller above decides what its own ok value
// means, and neither inherits the other's meaning.
//
// The split exists because cmd/ze/hub/main.go starts the web server from the
// --web flag, ze.web.listen, or ze.web.enabled as well as from this block. A
// single `enabled` gate therefore discarded `certificate` for every listener
// the config file did not start, silently serving a self-signed certificate to
// an operator who had named their own.
func extractWebBlock(tree *Tree) (WebListenConfig, bool, bool) {
	if tree == nil {
		return WebListenConfig{}, false, false
	}
	envBlock := tree.GetContainer("environment")
	if envBlock == nil {
		return WebListenConfig{}, false, false
	}
	web := envBlock.GetContainer("web")
	if web == nil {
		return WebListenConfig{}, false, false
	}

	// Service must be explicitly enabled (default false) for config to START a
	// web listener. Reported, not enforced here: the settings below are parsed
	// either way, so an address supplied by a flag or env var still gets the
	// operator's certificate.
	enabledLeaf, _ := web.Get("enabled")
	enabled := enabledLeaf == configTrue

	cfg := WebListenConfig{Servers: extractServerList(web, "environment/web/server")}

	if v, ok := web.Get("insecure"); ok && v == configTrue {
		cfg.Insecure = true
	}

	if v, ok := web.Get("certificate"); ok {
		cfg.Certificate = v
	}

	cfg.AllowFrom = SourceAccessMembers(web, sourceAccessAllowLeaf)
	cfg.DenyFrom = SourceAccessMembers(web, sourceAccessDenyLeaf)

	if v, ok := web.Get("ui-mode"); ok && v != "" && env.Get("ze.web.ui-mode") == "" {
		_ = env.Set("ze.web.ui-mode", v)
	}

	// Insecure forces every entry to 127.0.0.1 binding.
	if cfg.Insecure {
		for i := range cfg.Servers {
			if cfg.Servers[i].Host != loopbackIP {
				loaderLogger().Error("environment.web: insecure forces host to 127.0.0.1", "host", cfg.Servers[i].Host)
				cfg.Servers[i].Host = loopbackIP
			}
		}
	}

	return cfg, enabled, true
}

// HasWebConfig returns true if the parsed config tree has an enabled environment.web block.
func HasWebConfig(tree *Tree) bool {
	_, ok := ExtractWebConfig(tree)
	return ok
}

// MCPIdentity is one entry in the secret-list identity table.
// Secret is sensitive; callers MUST NOT log it.
type MCPIdentity struct {
	Name   string
	Secret string
	Scopes []string
}

// MCPOAuthConfig holds OAuth 2.1 resource-server settings.
type MCPOAuthConfig struct {
	AuthorizationServer string
	Audience            string
	RequiredScopes      []string
	SourceAddress       string
	SourceListener      string
}

// MCPTLSConfig holds TLS cert/key paths. Empty cert means plaintext HTTP.
type MCPTLSConfig struct {
	Cert string // PEM certificate file path
	Key  string // PEM private-key file path
}

// MCPListenConfig holds parsed environment.mcp settings.
// Servers is guaranteed non-empty when ExtractMCPConfig returns ok=true.
//
// With BindRemote=false (default) the loopback clamp applies and every
// Server entry is forced to 127.0.0.1. With BindRemote=true the
// operator-configured ip is preserved.
type MCPListenConfig struct {
	Servers            []ServerEndpoint
	ListenerCandidates []ListenerCandidate // Entry names paired with post-clamp binding IPs.
	BindRemote         bool
	AuthMode           string // Raw YANG value ("", "secret", "secret-list", "oauth"); typed in mcp package
	Secret             string // Single-secret path; used when AuthMode=="secret"
	Identities         []MCPIdentity
	OAuth              MCPOAuthConfig
	TLS                MCPTLSConfig
	AllowFrom          []string // Source-access allow-from members (nil = absent)
	DenyFrom           []string // Source-access deny-from members (nil = absent)
}

// anyEndpointNonLoopback reports whether at least one endpoint binds to a
// non-loopback address. Every service's AnyListenerNonLoopback delegates here,
// and the answer for each endpoint comes from network.ListenAddrIsLoopback, the
// one definition of "reachable from off-box" the hub's boot guard reads too.
// It fails closed: a host that is not a literal loopback IP counts as
// non-loopback.
func anyEndpointNonLoopback(servers []ServerEndpoint) bool {
	for _, s := range servers {
		if !network.ListenAddrIsLoopback(s.Host) {
			return true
		}
	}
	return false
}

// AnyListenerNonLoopback reports whether at least one Server entry binds to
// a non-loopback address, by the same loopback definition the exposure rule
// (MCPExposure) applies.
func (c MCPListenConfig) AnyListenerNonLoopback() bool {
	return anyEndpointNonLoopback(c.Servers)
}

// MCPAuthFix and MCPTLSFix are the commands that close each MCP exposure. The
// boot guard (cmd/ze/hub mgmt_guard.go), the listener migration, `ze config
// validate` and `ze doctor` all print them through MCPExposure, so every
// surface names the same fix. The auth fix also names the two ways that need no
// configuration, because `--mcp` and ze.mcp.listen start MCP without any block.
const (
	MCPAuthFix = "set environment mcp auth-mode secret and set environment mcp secret <secret>, " +
		"or start ze with --mcp-secret <secret> or ZE_MCP_SECRET=<secret>"
	MCPTLSFix = "set environment mcp tls cert <cert.pem> and set environment mcp tls key <key.pem>"
)

// MCPAuthModeAuthenticates reports whether an effective MCP auth-mode gates
// every request: secret, secret-list and oauth do. "" names no credential, so
// it does not, and neither does an unknown mode, which Validate refuses.
func MCPAuthModeAuthenticates(mode string) bool {
	switch mode {
	case mcpAuthSecret, mcpAuthSecretList, mcpAuthOAuth:
		return true
	default:
		return false
	}
}

// MCPExposure is the input of the one exposure rule (network.Exposure) for an
// MCP listener: every MCP listener MUST authenticate, on loopback too, and a
// non-loopback one MUST also serve TLS. TLS is required whatever the auth mode,
// because every mode (secret, secret-list, oauth) sends a credential on each
// request. authenticated is whether the
// effective auth mode gates every request; tlsSet is whether both TLS files
// are configured.
func MCPExposure(addrs []string, authenticated, tlsSet bool) network.Exposure {
	return network.Exposure{
		Service:       "MCP",
		Addrs:         addrs,
		Authenticated: authenticated,
		AuthFix:       MCPAuthFix,
		RequireTLS:    true,
		TLSConfigured: tlsSet,
		TLSFix:        MCPTLSFix,
	}
}

// Validate returns a non-nil error when the config combination is internally
// inconsistent. Intended to be called by `ze config verify` so the operator
// sees precise messages BEFORE the daemon tries to start. Exposure (a
// listener without authentication, or a non-loopback one without TLS) is
// ExposureRefusals' answer, not Validate's: the boot guard applies that rule to
// the address the daemon actually binds, which a flag or an environment variable
// can supply. A caller MUST pass the settings ForTarget or MCPEffectiveSettings
// answers, because ze can take the secret from outside the configuration.
//
// Enforces the exact-or-reject rule (`ai/rules/protocol.md`): silent fallback
// to a less-secure mode is never acceptable.
//
// It words a missing credential for the ze that is starting. A configuration
// check MUST call SettingsRefusal, which words it for the ze it judges.
func (c MCPListenConfig) Validate() error {
	return c.validate(mcpStartAdvice)
}

// The two MCP settings that ask for a credential nothing names.
//
//nolint:gosec // G101: the text names the settings, no credential
const (
	mcpBindRemoteNeedsAuth   = "environment.mcp: bind-remote requires auth-mode secret, secret-list or oauth"
	mcpSecretModeNeedsSecret = "environment.mcp: auth-mode=secret requires secret, in the configuration or in ZE_MCP_SECRET"
)

// mcpCredentialAdvice completes the refusal of a configuration that names no MCP
// credential: what the judge knows of the sources outside the configuration, and
// the fix that works there.
type mcpCredentialAdvice struct {
	note string // reason, after "MCP serves nobody who did not log in"
	fix  string
}

// refuse answers the operator error for problem.
func (a mcpCredentialAdvice) refuse(problem string) error {
	return opererr.New(problem, "MCP serves nobody who did not log in; "+a.note, a.fix)
}

// mcpStartAdvice is the advice of a ze that knows its own start: the daemon, at
// boot and at each commit.
var mcpStartAdvice = mcpCredentialAdvice{
	note: "this ze was started with no --mcp-secret and no ZE_MCP_SECRET",
	fix:  MCPAuthFix,
}

// validate is Validate with the advice of the caller.
func (c MCPListenConfig) validate(advice mcpCredentialAdvice) error {
	switch c.AuthMode {
	case "", mcpAuthSecret, mcpAuthSecretList, mcpAuthOAuth:
	default:
		return fmt.Errorf("environment.mcp: auth-mode: unknown value %q", c.AuthMode)
	}

	if c.BindRemote {
		if c.AuthMode == "" {
			return advice.refuse(mcpBindRemoteNeedsAuth)
		}
	}

	switch c.AuthMode {
	case mcpAuthSecret:
		if c.Secret == "" {
			return advice.refuse(mcpSecretModeNeedsSecret)
		}
	case mcpAuthSecretList:
		if len(c.Identities) == 0 {
			return errEnvironmentMcpAuthModeSecretList
		}
		seenNames := make(map[string]bool, len(c.Identities))
		seenSecrets := make(map[string]bool, len(c.Identities))
		for _, id := range c.Identities {
			if id.Name == "" {
				return errEnvironmentMcpIdentityEntryMissingName
			}
			if id.Secret == "" {
				return fmt.Errorf("environment.mcp.identity %q: secret is required", id.Name)
			}
			if seenNames[id.Name] {
				return fmt.Errorf("environment.mcp.identity %q: duplicate name", id.Name)
			}
			// Duplicate secrets across identities silently collapse at match
			// time (first-match wins) -- the operator's intent for the
			// second identity's scopes becomes unreachable. Reject early so
			// the misconfiguration is visible.
			if seenSecrets[id.Secret] {
				return fmt.Errorf("environment.mcp.identity %q: secret is shared with another identity", id.Name)
			}
			seenNames[id.Name] = true
			seenSecrets[id.Secret] = true
		}
	case mcpAuthOAuth:
		if c.OAuth.AuthorizationServer == "" {
			return errEnvironmentMcpAuthModeOauthRequires
		}
		if c.OAuth.Audience == "" {
			return errEnvironmentMcpAuthModeOauthRequires2
		}
		if err := validateMCPOAuthURL(c.OAuth.AuthorizationServer); err != nil {
			return fmt.Errorf("environment.mcp.oauth.authorization-server: %w", err)
		}
		if strings.Contains(c.OAuth.AuthorizationServer, "?") {
			return errors.New("environment.mcp.oauth.authorization-server: query is forbidden")
		}
		if err := validateMCPOAuthURL(c.OAuth.Audience); err != nil {
			return fmt.Errorf("environment.mcp.oauth.audience: %w", err)
		}
	}
	if c.TLS.Cert != "" {
		if c.TLS.Key == "" {
			return errEnvironmentMcpTlsCertSetWithout
		}
	}
	if c.TLS.Key != "" {
		if c.TLS.Cert == "" {
			return errEnvironmentMcpTlsKeySetWithout
		}
	}

	return nil
}

// validateMCPOAuthURL mirrors the resource server's HTTPS boundary at offline
// validation. Errors never repeat a URL that could contain a credential.
func validateMCPOAuthURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("invalid URL")
	}
	if u.Scheme != "https" {
		return errors.New("URL must use HTTPS")
	}
	if u.Hostname() == "" {
		return errors.New("URL is missing a host")
	}
	if u.User != nil {
		return errors.New("URL userinfo is forbidden")
	}
	if strings.Contains(raw, "#") {
		return errors.New("URL fragment is forbidden")
	}
	return nil
}

// ExtractMCPSettings returns the environment.mcp settings whenever the block
// exists, WITHOUT regard to `enabled` or to whether a listen port was given.
//
// This exists because `enabled` answers one question: "does config ask for an
// MCP listener?". Readers took `enabled` to answer a second, unrelated
// question: "do the MCP auth settings apply?". The two questions differ,
// because `ze --mcp <port>` and `ze.mcp.listen` also start the listener. One
// answer for both questions meant that an operator who wrote
//
//	environment { mcp { auth-mode secret; secret my-secret; } }
//
// and started `ze --mcp 9718` lost that credential: ExtractMCPConfig returned
// ok=false, so every caller skipped the config, and the listener served anybody.
// Today it would not open at all. Either way the daemon would discard the
// operator's explicit instruction, which
// ai/rules/protocol.md forbids.
//
// Callers that need "did config ask for a listener" must use ExtractMCPConfig.
// Callers that need "how does this listener authenticate" must use
// ExtractMCPSettings, so the answer cannot depend on which mechanism supplied
// the address.
func ExtractMCPSettings(tree *Tree) (MCPListenConfig, bool) {
	cfg, _, present := extractMCPBlock(tree)
	if !present {
		return MCPListenConfig{}, false
	}
	return cfg, true
}

// ExtractMCPConfig returns the environment.mcp config if enabled.
//
// With BindRemote=false the loopback clamp forces every server entry to
// 127.0.0.1. With BindRemote=true the operator-configured ip is preserved.
// Runtime-fatal inconsistencies (auth-mode oauth without authorization-server,
// bind-remote without auth) are reported by Validate, and a listener without
// authentication, or a non-loopback one without TLS, by ExposureRefusals; the verifier
// calls both.
// Extraction itself never rewrites to "best guess".
//
// ok=true means "config asks for an MCP listener". It deliberately does NOT
// mean "these are the auth settings" -- see ExtractMCPSettings for that half.
//
// Every server entry carries a port: extractMCPBlock seeds the list with the
// same default the YANG refine declares, so an entry that names no port is a
// complete endpoint rather than a config that starts nothing.
func ExtractMCPConfig(tree *Tree) (MCPListenConfig, bool) {
	cfg, enabled, present := extractMCPBlock(tree)
	if !present || !enabled {
		return MCPListenConfig{}, false
	}
	return cfg, true
}

// extractMCPBlock parses environment.mcp in full and reports both whether the
// block exists at all (present) and whether it asks for a listener (enabled).
// It applies no gate of its own. Each of the two callers above decides what
// its own ok value means. And neither caller can inherit the other's meaning.
func extractMCPBlock(tree *Tree) (MCPListenConfig, bool, bool) {
	envBlock := tree.GetContainer("environment")
	if envBlock == nil {
		return MCPListenConfig{}, false, false
	}
	mcp := envBlock.GetContainer("mcp")
	if mcp == nil {
		return MCPListenConfig{}, false, false
	}

	// Service must be explicitly enabled (default false) for config to START a
	// listener. Reported, not enforced here: the settings below are parsed
	// either way so an address supplied by CLI or env still authenticates.
	enabledLeaf, _ := mcp.Get("enabled")
	enabled := enabledLeaf == configTrue

	cfg := MCPListenConfig{
		Servers:            extractServerList(mcp, "environment/mcp/server"),
		ListenerCandidates: extractListenerCandidates(mcp, "environment/mcp/server"),
	}

	if bindRemote, ok := mcp.Get("bind-remote"); ok && bindRemote == configTrue {
		cfg.BindRemote = true
	}

	if mode, ok := mcp.Get("auth-mode"); ok {
		cfg.AuthMode = mode
	}

	if secret, ok := mcp.Get("secret"); ok {
		cfg.Secret = secret
	}

	// Secret set without explicit auth-mode infers secret.
	if cfg.AuthMode == "" && cfg.Secret != "" {
		cfg.AuthMode = mcpAuthSecret
	}

	cfg.Identities = extractMCPIdentities(mcp)

	if oauth := mcp.GetContainer("oauth"); oauth != nil {
		if v, ok := oauth.Get("authorization-server"); ok {
			cfg.OAuth.AuthorizationServer = v
		}
		if v, ok := oauth.Get("audience"); ok {
			cfg.OAuth.Audience = v
		}
		cfg.OAuth.RequiredScopes = extractLeafList(oauth, "required-scopes")
		if v, ok := oauth.Get("source-address"); ok {
			cfg.OAuth.SourceAddress = v
		}
		if v, ok := oauth.Get("source-listener"); ok {
			cfg.OAuth.SourceListener = v
		}
	}

	if tls := mcp.GetContainer("tls"); tls != nil {
		if v, ok := tls.Get("cert"); ok {
			cfg.TLS.Cert = v
		}
		if v, ok := tls.Get("key"); ok {
			cfg.TLS.Key = v
		}
	}

	cfg.AllowFrom = SourceAccessMembers(mcp, sourceAccessAllowLeaf)
	cfg.DenyFrom = SourceAccessMembers(mcp, sourceAccessDenyLeaf)

	// Loopback clamp applies unless bind-remote is true.
	if !cfg.BindRemote {
		for i := range cfg.Servers {
			if cfg.Servers[i].Host != loopbackIP {
				loaderLogger().Error("environment.mcp: host forced to 127.0.0.1 (bind-remote false)", "host", cfg.Servers[i].Host)
				cfg.Servers[i].Host = loopbackIP
			}
		}
		for i := range cfg.ListenerCandidates {
			cfg.ListenerCandidates[i].IP = loopbackIP
		}
	}

	// The `enabled` gate lives in ExtractMCPConfig, not here. A block that does
	// not ask for a listener is still the operator's authentication instruction
	// for a listener another mechanism starts.
	return cfg, enabled, true
}

// extractListenerCandidates returns each declared server entry's name and
// completed binding IP (without synthesizing an unnamed default entry).
func extractListenerCandidates(svc *Tree, listPath string) []ListenerCandidate {
	entries := svc.GetListOrdered("server")
	if len(entries) == 0 {
		return nil
	}
	out := make([]ListenerCandidate, 0, len(entries))
	for _, entry := range entries {
		ep, usable := completeServerEntry(entry.Key, entry.Value, listPath)
		if !usable {
			continue
		}
		out = append(out, ListenerCandidate{Name: entry.Key, IP: ep.Host})
	}
	return out
}

// extractMCPIdentities reads the environment.mcp.identity list.
// The list key is the identity name, so entry.Key is authoritative for Name
// (the `name` leaf inside the value is redundant and may not be populated
// by the parser on all code paths).
func extractMCPIdentities(mcp *Tree) []MCPIdentity {
	entries := mcp.GetListOrdered("identity")
	if len(entries) == 0 {
		return nil
	}
	out := make([]MCPIdentity, 0, len(entries))
	for _, entry := range entries {
		id := MCPIdentity{Name: entry.Key}
		if v, ok := entry.Value.Get("secret"); ok {
			id.Secret = v
		}
		id.Scopes = extractLeafList(entry.Value, "scope")
		out = append(out, id)
	}
	return out
}

// extractLeafList reads a YANG leaf-list into a []string preserving insertion
// order. Returns nil when the leaf-list is absent or empty so callers can
// compare against nil for the default case.
func extractLeafList(t *Tree, name string) []string {
	values := t.GetSlice(name)
	if len(values) == 0 {
		return nil
	}
	return values
}

// LGListenConfig holds parsed environment.looking-glass settings.
// Servers is guaranteed non-empty when ExtractLGConfig returns ok=true.
type LGListenConfig struct {
	// Servers is one entry per YANG `server <name> {}` block, each with its own
	// transport. A block that names no server yields the default endpoint,
	// 0.0.0.0:8443 with the tls leaf unset.
	Servers []LGServerEndpoint
	// AuthMode is the raw YANG or env authentication mode ("open", "secret",
	// "user"). Empty is refused when the looking glass is active (D-1).
	AuthMode string
	// Secret is the shared secret used only when AuthMode is "secret".
	Secret string
	// Certificate names an entry in the PKI store to serve on every endpoint
	// that serves HTTPS. Empty selects the self-signed certificate. A non-empty
	// name that does not resolve is a startup/reload error, never a fallback.
	Certificate string
	AllowFrom   []string // Source-access allow-from members (nil = absent)
	DenyFrom    []string // Source-access deny-from members (nil = absent)
}

// ModeRefusals validates the looking-glass authentication mode and companion
// secret leaf of an active looking glass.
func (c LGListenConfig) ModeRefusals() []*opererr.Error {
	switch c.AuthMode {
	case "":
		return []*opererr.Error{opererr.New(
			"looking glass auth-mode is not configured",
			"an enabled looking glass requires an explicit authentication mode (open, secret, or user); there is no default",
			"set environment looking-glass auth-mode open|secret|user (or set ze.looking-glass.auth-mode)",
		)}
	case LGAuthModeOpen, LGAuthModeUser:
		if c.Secret != "" {
			return []*opererr.Error{opererr.New(
				"looking glass secret is set while auth-mode is "+c.AuthMode,
				"a shared secret is ignored outside auth-mode secret and must not be left configured",
				"delete environment looking-glass secret (or unset ze.looking-glass.secret), or set environment looking-glass auth-mode secret",
			)}
		}
		return nil
	case LGAuthModeSecret:
		if c.Secret == "" {
			return []*opererr.Error{opererr.New(
				"looking glass auth-mode secret requires a non-empty secret",
				"auth-mode secret authenticates requests against the shared secret leaf or ze.looking-glass.secret",
				"set environment looking-glass secret <secret> (or set ze.looking-glass.secret)",
			)}
		}
		return nil
	default:
		return []*opererr.Error{opererr.New(
			"looking glass auth-mode "+QuoteIfNeeded(c.AuthMode)+" is not valid",
			"looking glass auth-mode must be open, secret, or user",
			"set environment looking-glass auth-mode open|secret|user (or set ze.looking-glass.auth-mode)",
		)}
	}
}

// Validate returns the joined mode/companion-leaf refusals of an active looking
// glass, or nil when valid.
func (c LGListenConfig) Validate() error {
	refusals := c.ModeRefusals()
	if len(refusals) == 0 {
		return nil
	}
	errs := make([]error, 0, len(refusals))
	for _, r := range refusals {
		errs = append(errs, r)
	}
	return errors.Join(errs...)
}

// Endpoints returns the listen endpoints of the block, in list order, without
// their transport.
func (c LGListenConfig) Endpoints() []ServerEndpoint {
	out := make([]ServerEndpoint, 0, len(c.Servers))
	for _, server := range c.Servers {
		out = append(out, server.ServerEndpoint)
	}
	return out
}

// LGServerEndpoint is one environment.looking-glass `server` entry: where it
// listens, and what its tls leaf says.
type LGServerEndpoint struct {
	ServerEndpoint
	TLS LGServerTLS
}

// LGServerTLS is what one looking-glass `server` entry says about the protocol
// its endpoint serves. The three written states are kept apart because a
// daemon with no database store treats them differently: an entry that left
// the leaf unset serves HTTP with a warning there, and an entry whose operator
// wrote `tls true` is refused (docs/architecture/pki/tls-listeners.md).
type LGServerTLS uint8

const (
	// LGServerTLSUnspecified is the zero value. No extractor returns it.
	LGServerTLSUnspecified LGServerTLS = iota
	// LGServerTLSInherited says the entry has no tls leaf, so the YANG default,
	// true, applies.
	LGServerTLSInherited
	// LGServerTLSRequired says the operator wrote `tls true`.
	LGServerTLSRequired
	// LGServerTLSOff says the operator wrote `tls false`: the endpoint serves
	// plain HTTP.
	LGServerTLSOff
)

// extractLGServerList reads the `server` list of the looking-glass block with
// the tls leaf of each entry, in list order. extractServerList synthesizes the
// default endpoint for an empty list: that one has no entry, so no tls leaf, and
// is read as inherited.
//
// The raw tree carries no YANG defaults, so an absent tls leaf is the default,
// true, and is kept apart from a written true (LGServerTLSInherited).
func extractLGServerList(lg *Tree) []LGServerEndpoint {
	const listPath = "environment/looking-glass/server"
	entries := lg.GetListOrdered("server")
	if len(entries) == 0 {
		endpoints := extractServerList(lg, listPath)
		out := make([]LGServerEndpoint, 0, len(endpoints))
		for _, endpoint := range endpoints {
			out = append(out, LGServerEndpoint{ServerEndpoint: endpoint, TLS: LGServerTLSInherited})
		}
		return out
	}
	out := make([]LGServerEndpoint, 0, len(entries))
	for _, entry := range entries {
		endpoint, usable := completeServerEntry(entry.Key, entry.Value, listPath)
		if !usable {
			continue
		}
		server := LGServerEndpoint{ServerEndpoint: endpoint, TLS: LGServerTLSInherited}
		if v, ok := entry.Value.Get("tls"); ok {
			server.TLS = lgServerTLSWritten(v)
		}
		out = append(out, server)
	}
	return out
}

// lgServerTLSWritten reads a tls leaf the operator wrote. The schema admits
// true and false only. A value that is neither is read as a demand for TLS,
// never as plain HTTP: the caller has no error to return, and of the two
// answers that one cannot publish in the clear what the operator did not ask
// to.
func lgServerTLSWritten(value string) LGServerTLS {
	if value == configFalse {
		return LGServerTLSOff
	}
	return LGServerTLSRequired
}

// ExtractLGSettings returns the settings of an environment.looking-glass
// block, whatever supplied the listen address.
//
// ok=true means "the block exists". It deliberately does NOT mean "config
// starts a looking glass" -- see ExtractLGConfig for that half. The split
// matters because ze.looking-glass.enabled starts the server without any
// `enabled true` leaf. Gating the settings on that leaf discarded the
// operator's server entries and `token`, so a block that asked for a bearer
// token produced an open looking glass
// (ai/rules/protocol.md; same defect as environment.mcp).
func ExtractLGSettings(tree *Tree) (LGListenConfig, bool) {
	cfg, _, present := extractLGBlock(tree)
	if !present {
		return LGListenConfig{}, false
	}
	return cfg, true
}

// ExtractLGConfig returns the environment.looking-glass config if enabled.
//
// ok=true means "config asks for a looking-glass listener".
func ExtractLGConfig(tree *Tree) (LGListenConfig, bool) {
	cfg, enabled, present := extractLGBlock(tree)
	if !present || !enabled {
		return LGListenConfig{}, false
	}
	return cfg, true
}

// extractLGBlock parses environment.looking-glass in full and reports both
// whether the block exists (present) and whether it asks for a listener
// (enabled). It applies no gate of its own; each caller above decides what its
// own ok value means, and neither inherits the other's meaning.
func extractLGBlock(tree *Tree) (LGListenConfig, bool, bool) {
	if tree == nil {
		return LGListenConfig{}, false, false
	}
	envBlock := tree.GetContainer("environment")
	if envBlock == nil {
		return LGListenConfig{}, false, false
	}
	lg := envBlock.GetContainer("looking-glass")
	if lg == nil {
		return LGListenConfig{}, false, false
	}

	// Service must be explicitly enabled (default false) for config to START a
	// looking glass. Reported, not enforced here: the settings below are parsed
	// either way, so a looking glass an env var starts still gets the operator's
	// server entries, auth-mode, secret, and certificate.
	enabledLeaf, _ := lg.Get("enabled")
	enabled := enabledLeaf == configTrue

	cfg := LGListenConfig{Servers: extractLGServerList(lg)}

	if v, ok := lg.Get("auth-mode"); ok {
		cfg.AuthMode = v
	}

	if v, ok := lg.Get("secret"); ok {
		cfg.Secret = v
	}

	if v, ok := lg.Get("certificate"); ok {
		cfg.Certificate = v
	}

	cfg.AllowFrom = SourceAccessMembers(lg, sourceAccessAllowLeaf)
	cfg.DenyFrom = SourceAccessMembers(lg, sourceAccessDenyLeaf)

	return cfg, enabled, true
}

// gNMI auth-mode YANG enumeration values.
// enumeration: yang ze-hub-conf/environment/gnmi/auth-mode
const (
	GNMIAuthModeUser   = "user"
	GNMIAuthModeSecret = "secret"
)

// GNMIListenConfig holds parsed environment.gnmi settings.
type GNMIListenConfig struct {
	Servers  []ServerEndpoint
	AuthMode string // Raw YANG/env value ("", "user", "secret"); empty defaults to "user"
	Secret   string // Shared secret; used only when AuthMode == "secret"
	TLS      struct {
		Cert string
		Key  string
	}
	AllowFrom []string // Source-access allow-from members (nil = absent)
	DenyFrom  []string // Source-access deny-from members (nil = absent)
}

// EffectiveAuthMode returns the effective gNMI authentication mode, defaulting
// an empty leaf to "user" (behaves like SSH; C-4).
func (c GNMIListenConfig) EffectiveAuthMode() string {
	if c.AuthMode == "" {
		return GNMIAuthModeUser
	}
	return c.AuthMode
}

// GNMIAuthModeAuthenticates reports whether an effective gNMI auth-mode
// authenticates every RPC. "user" and "secret" authenticate; an
// unrecognized mode does not (fail-closed).
func GNMIAuthModeAuthenticates(mode string) bool {
	switch mode {
	case "", GNMIAuthModeUser, GNMIAuthModeSecret:
		return true
	default:
		return false
	}
}

// AnyListenerNonLoopback reports whether at least one gNMI Server entry binds
// to a non-loopback address, including the 0.0.0.0:9339 default that
// ExtractGNMIConfig synthesizes when the block names no server.
func (c GNMIListenConfig) AnyListenerNonLoopback() bool {
	return anyEndpointNonLoopback(c.Servers)
}

// GNMIAuthFix and GNMITLSFix are the commands that close each gNMI exposure.
// The boot guard (cmd/ze/hub gnmi_infra.go), gNMI's own Serve refusal, `ze
// config validate` and `ze doctor` all print them through GNMIExposure, so the
// four surfaces name the same fix.
const (
	GNMIAuthFix = "set environment gnmi auth-mode user or set environment gnmi auth-mode secret and set environment gnmi secret <secret>"
	GNMITLSFix  = "set environment gnmi tls cert <cert.pem> and set environment gnmi tls key <key.pem>"
)

// GNMIExposure is the input of the one exposure rule (network.Exposure) for a
// gNMI listener: every gNMI listener MUST authenticate (user or secret mode), on
// loopback too, and a non-loopback one MUST also serve TLS. authenticated is
// whether the effective mode authenticates
// every request; tlsSet is whether both TLS files are configured.
func GNMIExposure(addrs []string, authenticated, tlsSet bool) network.Exposure {
	return network.Exposure{
		Service:       "gNMI",
		Addrs:         addrs,
		Authenticated: authenticated,
		AuthFix:       GNMIAuthFix,
		RequireTLS:    true,
		TLSConfigured: tlsSet,
		TLSFix:        GNMITLSFix,
	}
}

// ModeRefusals validates gNMI's auth-mode value and companion secret leaf.
func (c GNMIListenConfig) ModeRefusals() []*opererr.Error {
	mode := c.EffectiveAuthMode()
	switch mode {
	case GNMIAuthModeUser:
		if c.Secret != "" {
			return []*opererr.Error{opererr.New(
				"gNMI secret is set while auth-mode is "+mode,
				"a shared secret is ignored outside auth-mode secret and must not be left configured",
				"delete environment gnmi secret (or unset ze.gnmi.secret), or set environment gnmi auth-mode secret",
			)}
		}
		return nil
	case GNMIAuthModeSecret:
		if c.Secret == "" {
			return []*opererr.Error{opererr.New(
				"gNMI auth-mode secret requires a non-empty secret",
				"auth-mode secret authenticates callers against the shared secret leaf or ze.gnmi.secret",
				"set environment gnmi secret <secret> (or set ze.gnmi.secret)",
			)}
		}
		return nil
	default:
		return []*opererr.Error{opererr.New(
			"gNMI auth-mode "+QuoteIfNeeded(c.AuthMode)+" is not valid",
			"gNMI auth-mode must be user or secret, because gNMI serves nobody who did not log in",
			"set environment gnmi auth-mode user|secret (or set ze.gnmi.auth-mode)",
		)}
	}
}

// Refusals answers every mode/companion-leaf refusal and every
// exposure breach the gNMI configuration asks for, one operator error per
// breach, from the same rules the daemon enforces at boot (ModeRefusals and
// GNMIExposure).
func (c GNMIListenConfig) Refusals() []*opererr.Error {
	refusals := c.ModeRefusals()
	mode := c.EffectiveAuthMode()
	if !GNMIAuthModeAuthenticates(mode) {
		return refusals
	}
	addrs := make([]string, 0, len(c.Servers))
	for _, s := range c.Servers {
		addrs = append(addrs, s.Listen())
	}
	tlsSet := c.TLS.Cert != "" && c.TLS.Key != ""
	return append(refusals, GNMIExposure(addrs, GNMIAuthModeAuthenticates(mode), tlsSet).Refusals()...)
}

// Validate returns every mode and exposure refusal Refusals finds, joined, or
// nil. Called by ValidateSemantics (which `ze doctor` reaches through
// checkSemantics) and by `ze config validate`, so a config the daemon refuses
// to boot on is refused offline as well. Fail-closed per the exact-or-reject
// rule (`ai/rules/protocol.md`).
func (c GNMIListenConfig) Validate() error {
	refusals := c.Refusals()
	if len(refusals) == 0 {
		return nil
	}
	errs := make([]error, 0, len(refusals))
	for _, r := range refusals {
		errs = append(errs, r)
	}
	return errors.Join(errs...)
}

// ExtractGNMISettings returns the authentication and transport settings of an
// environment.gnmi block, whatever supplied the listen address.
//
// ok=true means "the block exists". It deliberately does NOT mean "config
// starts gNMI" -- see ExtractGNMIConfig for that half. The split matters
// because ze.gnmi.enabled starts the server without any `enabled true` leaf
// (ze.gnmi.listen only names an address; it starts nothing on its own).
func ExtractGNMISettings(tree *Tree) (GNMIListenConfig, bool) {
	cfg, _, present := extractGNMIBlock(tree)
	if !present {
		return GNMIListenConfig{}, false
	}
	return cfg, true
}

// ExtractGNMIConfig returns the environment.gnmi config if enabled.
//
// ok=true means "config asks for a gNMI listener".
func ExtractGNMIConfig(tree *Tree) (GNMIListenConfig, bool) {
	cfg, enabled, present := extractGNMIBlock(tree)
	if !present || !enabled {
		return GNMIListenConfig{}, false
	}
	return cfg, true
}

// GNMIStarts answers whether gNMI starts: ze.gnmi.enabled is set, or the
// config block asks for a listener. It is the one answer to that question,
// read by ResolveGNMIConfig, the resolver the hub binds gNMI with, and by the
// gNMI doctor checks, so checks never judge a listener the daemon would not
// start.
func GNMIStarts(tree *Tree) bool {
	if env.IsEnabled("ze.gnmi.enabled") {
		return true
	}
	_, ok := ExtractGNMIConfig(tree)
	return ok
}

// ResolveGNMIConfig resolves the effective gNMI configuration combining the
// config tree with process environment overrides (ze.gnmi.enabled,
// ze.gnmi.listen, ze.gnmi.auth-mode, ze.gnmi.secret, ze.gnmi.tls.cert,
// ze.gnmi.tls.key).
func ResolveGNMIConfig(tree *Tree) (GNMIListenConfig, bool) {
	enabled := GNMIStarts(tree)
	cfg := GNMIListenConfig{
		AuthMode: env.Get("ze.gnmi.auth-mode"),
		Secret:   env.Get("ze.gnmi.secret"),
	}
	cfg.TLS.Cert, cfg.TLS.Key = GNMITLSPaths(tree)

	settings, hasBlock := ExtractGNMISettings(tree)
	if hasBlock {
		if cfg.AuthMode == "" {
			cfg.AuthMode = settings.AuthMode
		}
		if cfg.Secret == "" {
			cfg.Secret = settings.Secret
		}
		cfg.AllowFrom = settings.AllowFrom
		cfg.DenyFrom = settings.DenyFrom
	}

	if listen := env.Get("ze.gnmi.listen"); listen != "" {
		if endpoints, err := ParseCompoundListen(listen); err == nil && len(endpoints) > 0 {
			cfg.Servers = make([]ServerEndpoint, 0, len(endpoints))
			for _, ep := range endpoints {
				cfg.Servers = append(cfg.Servers, ServerEndpoint{Host: ep.IP, Port: itoaPort(ep.Port)})
			}
		} else {
			cfg.Servers = []ServerEndpoint{{Host: listen}}
		}
	} else if enabled {
		if hasBlock && len(settings.Servers) > 0 {
			cfg.Servers = settings.Servers
		} else {
			cfg.Servers = []ServerEndpoint{{Host: "0.0.0.0", Port: "9339"}}
		}
	}

	return cfg, enabled
}

// ResolveGNMIListener resolves the gNMI enable flag, effective listen address,
// effective auth mode, and secret from env vars and the config tree, applying
// the precedence and 0.0.0.0:9339 default the gated builder (cmd/ze/hub
// service_gnmi.go) binds with.
func ResolveGNMIListener(tree *Tree) (addr, authMode, secret string, enabled bool) {
	cfg, enabled := ResolveGNMIConfig(tree)
	if len(cfg.Servers) > 0 {
		if cfg.Servers[0].Port == "" {
			addr = cfg.Servers[0].Host
		} else {
			addr = cfg.Servers[0].Listen()
		}
	}
	return addr, cfg.EffectiveAuthMode(), cfg.Secret, enabled
}

// GNMITLSPaths answers the certificate and key paths gNMI serves, each one
// from its environment override (ze.gnmi.tls.cert, ze.gnmi.tls.key) when set,
// otherwise from the block's TLS leaves. The leaves are settings: they apply
// whenever the block exists, whatever started gNMI, because gating them on
// `enabled` served an env-started listener in clear text over a config that
// named a certificate. Empty means that path is not configured. The hub
// builder and the gnmi-tls-material doctor check both read this, so the check
// judges exactly the pair the daemon loads.
func GNMITLSPaths(tree *Tree) (cert, key string) {
	cert = env.Get("ze.gnmi.tls.cert")
	key = env.Get("ze.gnmi.tls.key")
	if settings, ok := ExtractGNMISettings(tree); ok {
		if cert == "" {
			cert = settings.TLS.Cert
		}
		if key == "" {
			key = settings.TLS.Key
		}
	}
	return cert, key
}

// extractGNMIBlock parses environment.gnmi in full and reports both whether the
// block exists (present) and whether it asks for a listener (enabled). It
// applies no gate of its own; each caller above decides what its own ok value
// means, and neither inherits the other's meaning.
func extractGNMIBlock(tree *Tree) (GNMIListenConfig, bool, bool) {
	if tree == nil {
		return GNMIListenConfig{}, false, false
	}
	envBlock := tree.GetContainer("environment")
	if envBlock == nil {
		return GNMIListenConfig{}, false, false
	}
	gnmi := envBlock.GetContainer("gnmi")
	if gnmi == nil {
		return GNMIListenConfig{}, false, false
	}

	// Service must be explicitly enabled (default false) for config to START
	// gNMI. Reported, not enforced here: the settings below are parsed either
	// way, so an address supplied by an env var still gets the operator's
	// auth-mode, secret, and TLS paths.
	enabledLeaf, _ := gnmi.Get("enabled")
	enabled := enabledLeaf == configTrue

	cfg := GNMIListenConfig{Servers: extractServerList(gnmi, "environment/gnmi/server")}

	if v, ok := gnmi.Get("auth-mode"); ok {
		cfg.AuthMode = v
	}

	if v, ok := gnmi.Get("secret"); ok {
		cfg.Secret = v
	}

	if tls := gnmi.GetContainer("tls"); tls != nil {
		if v, ok := tls.Get("cert"); ok {
			cfg.TLS.Cert = v
		}
		if v, ok := tls.Get("key"); ok {
			cfg.TLS.Key = v
		}
	}

	cfg.AllowFrom = SourceAccessMembers(gnmi, sourceAccessAllowLeaf)
	cfg.DenyFrom = SourceAccessMembers(gnmi, sourceAccessDenyLeaf)

	return cfg, enabled, true
}

// minTokenLength is the minimum length for hub auth tokens.
const minTokenLength = 32

// ExtractHubConfig extracts bus hub transport, metric history, and alarm config
// from a parsed config tree. Returns zero-value HubConfig with no servers or
// clients if no hub block is present.
func ExtractHubConfig(tree *Tree) (plugin.HubConfig, error) {
	if tree == nil {
		return plugin.HubConfig{}, nil
	}
	busContainer := tree.GetContainer("bus")
	if busContainer == nil {
		return plugin.HubConfig{}, nil
	}
	hubContainer := busContainer.GetContainer("hub")
	if hubContainer == nil {
		return plugin.HubConfig{}, nil
	}

	labels, err := readManagedClientLabels(hubContainer)
	if err != nil {
		return plugin.HubConfig{}, err
	}
	hub := plugin.HubConfig{
		AllowFrom: SourceAccessMembers(hubContainer, sourceAccessAllowLeaf),
		DenyFrom:  SourceAccessMembers(hubContainer, sourceAccessDenyLeaf),
		History:   plugin.DefaultHubHistoryConfig(),
		Alarms:    plugin.DefaultHubAlarmsConfig(),
		Audit:     plugin.DefaultHubAuditConfig(),
		Tasks:     plugin.DefaultHubTasksConfig(),
	}

	for _, entry := range hubContainer.GetListOrdered("server") {
		srv, err := extractHubServerConfig(entry.Key, entry.Value, labels)
		if err != nil {
			return plugin.HubConfig{}, fmt.Errorf("hub server %q: %w", entry.Key, err)
		}
		hub.Servers = append(hub.Servers, srv)
	}

	if err := checkManagedCertificateAgreement(hub.Servers); err != nil {
		return plugin.HubConfig{}, err
	}

	for _, entry := range hubContainer.GetListOrdered("client") {
		cli, err := extractHubClientConfig(entry.Key, entry.Value)
		if err != nil {
			return plugin.HubConfig{}, fmt.Errorf("hub client %q: %w", entry.Key, err)
		}
		hub.Clients = append(hub.Clients, cli)
	}

	historyContainer := hubContainer.GetContainer("history")
	if historyContainer != nil {
		historyCfg, err := extractHubHistoryConfig(historyContainer)
		if err != nil {
			return plugin.HubConfig{}, err
		}
		hub.History = historyCfg
	}

	needsHistoryValidation := len(hub.Servers) > 0
	if historyContainer != nil {
		needsHistoryValidation = true
	}
	if needsHistoryValidation {
		if err := plugin.ValidateHubHistoryConfig(hub.History, countDeclaredManagedClients(hub.Servers)); err != nil {
			return plugin.HubConfig{}, err
		}
	}

	alarmsContainer := hubContainer.GetContainer("alarms")
	if alarmsContainer != nil {
		alarmsCfg, err := extractHubAlarmsConfig(alarmsContainer)
		if err != nil {
			return plugin.HubConfig{}, err
		}
		hub.Alarms = alarmsCfg
	}

	needsAlarmsValidation := len(hub.Servers) > 0
	if alarmsContainer != nil {
		needsAlarmsValidation = true
	}
	if needsAlarmsValidation {
		if err := plugin.ValidateHubAlarmsConfig(hub.Alarms); err != nil {
			return plugin.HubConfig{}, err
		}
	}

	auditContainer := hubContainer.GetContainer("audit")
	if auditContainer != nil {
		auditCfg, err := extractHubAuditConfig(auditContainer)
		if err != nil {
			return plugin.HubConfig{}, err
		}
		hub.Audit = auditCfg
	}

	needsAuditValidation := len(hub.Servers) > 0
	if auditContainer != nil {
		needsAuditValidation = true
	}
	if needsAuditValidation {
		if err := plugin.ValidateHubAuditConfig(hub.Audit); err != nil {
			return plugin.HubConfig{}, err
		}
	}

	tasksContainer := hubContainer.GetContainer("tasks")
	if tasksContainer != nil {
		tasksCfg, err := extractHubTasksConfig(tasksContainer)
		if err != nil {
			return plugin.HubConfig{}, err
		}
		hub.Tasks = tasksCfg
	}

	needsTasksValidation := len(hub.Servers) > 0
	if tasksContainer != nil {
		needsTasksValidation = true
	}
	if needsTasksValidation {
		if err := plugin.ValidateHubTasksConfig(hub.Tasks); err != nil {
			return plugin.HubConfig{}, err
		}
	}

	return hub, nil
}

func extractHubTasksConfig(tree *Tree) (plugin.HubTasksConfig, error) {
	cfg := plugin.DefaultHubTasksConfig()
	if raw, ok := tree.Get("max-finished"); ok {
		val, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			var tb textbuf.Buffer
			what := tb.Reset().Str("invalid bus hub tasks max-finished ").Str(QuoteIfNeeded(raw)).String()
			fix := tb.Reset().Str("set bus hub tasks max-finished ").Int(plugin.DefaultTasksMaxFinished).String()
			return cfg, opererr.New(what, "max-finished must be an integer between 1 and 384", fix)
		}
		if val > math.MaxInt32 {
			val = math.MaxInt32
		} else if val < math.MinInt32 {
			val = math.MinInt32
		}
		cfg.MaxFinished = int(val)
	}
	return cfg, nil
}

func extractHubAuditConfig(tree *Tree) (plugin.HubAuditConfig, error) {
	cfg := plugin.DefaultHubAuditConfig()
	if raw, ok := tree.Get("max-entries"); ok {
		val, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			var tb textbuf.Buffer
			what := tb.Reset().Str("invalid bus hub audit max-entries ").Str(QuoteIfNeeded(raw)).String()
			fix := tb.Reset().Str("set bus hub audit max-entries ").Int(plugin.DefaultAuditMaxEntries).String()
			return cfg, opererr.New(what, "max-entries must be an integer between 100 and 100000", fix)
		}
		if val > math.MaxInt32 {
			val = math.MaxInt32
		} else if val < math.MinInt32 {
			val = math.MinInt32
		}
		cfg.MaxEntries = int(val)
	}
	return cfg, nil
}

func extractHubAlarmsConfig(tree *Tree) (plugin.HubAlarmsConfig, error) {
	cfg := plugin.DefaultHubAlarmsConfig()
	if raw, ok := tree.Get("offline-delay"); ok {
		val, err := parseHubAlarmInt("offline-delay", raw,
			"offline-delay must be an integer number of seconds between 1 and 86400",
			plugin.DefaultAlarmOfflineDelaySeconds)
		if err != nil {
			return cfg, err
		}
		cfg.OfflineDelaySeconds = val
	}
	if raw, ok := tree.Get("resource-cpu-percent"); ok {
		val, err := parseHubAlarmInt("resource-cpu-percent", raw,
			"resource-cpu-percent must be an integer percentage between 1 and 100",
			plugin.DefaultAlarmResourcePercent)
		if err != nil {
			return cfg, err
		}
		cfg.ResourceCPUPercent = val
	}
	if raw, ok := tree.Get("resource-memory-percent"); ok {
		val, err := parseHubAlarmInt("resource-memory-percent", raw,
			"resource-memory-percent must be an integer percentage between 1 and 100",
			plugin.DefaultAlarmResourcePercent)
		if err != nil {
			return cfg, err
		}
		cfg.ResourceMemoryPercent = val
	}
	if raw, ok := tree.Get("resource-storage-percent"); ok {
		val, err := parseHubAlarmInt("resource-storage-percent", raw,
			"resource-storage-percent must be an integer percentage between 1 and 100",
			plugin.DefaultAlarmResourcePercent)
		if err != nil {
			return cfg, err
		}
		cfg.ResourceStoragePercent = val
	}
	if raw, ok := tree.Get("resource-duration"); ok {
		val, err := parseHubAlarmInt("resource-duration", raw,
			"resource-duration must be an integer number of seconds between 1 and 86400",
			plugin.DefaultAlarmResourceDurationSeconds)
		if err != nil {
			return cfg, err
		}
		cfg.ResourceDurationSeconds = val
	}
	if raw, ok := tree.Get("software-behind-versions"); ok {
		val, err := parseHubAlarmInt("software-behind-versions", raw,
			"software-behind-versions must be an integer between 1 and 1000",
			plugin.DefaultAlarmSoftwareBehindVersions)
		if err != nil {
			return cfg, err
		}
		cfg.SoftwareBehindVersions = val
	}
	if raw, ok := tree.Get("retention-days"); ok {
		val, err := parseHubAlarmInt("retention-days", raw,
			"retention-days must be an integer number of days between 1 and 30",
			plugin.DefaultAlarmRetentionDays)
		if err != nil {
			return cfg, err
		}
		cfg.RetentionDays = val
	}
	if raw, ok := tree.Get("max-episodes-per-device"); ok {
		val, err := parseHubAlarmInt("max-episodes-per-device", raw,
			"max-episodes-per-device must be an integer between 1 and 512",
			plugin.DefaultAlarmMaxEpisodesPerDevice)
		if err != nil {
			return cfg, err
		}
		cfg.MaxEpisodesPerDevice = val
	}
	if raw, ok := tree.Get("max-episodes-hub"); ok {
		val, err := parseHubAlarmInt("max-episodes-hub", raw,
			"max-episodes-hub must be an integer between 1 and 65536",
			plugin.DefaultAlarmMaxEpisodesHub)
		if err != nil {
			return cfg, err
		}
		cfg.MaxEpisodesHub = val
	}
	return cfg, nil
}

func parseHubAlarmInt(leaf, raw, why string, defaultVal int) (int, error) {
	val, err := strconv.ParseInt(raw, 10, 32)
	if err != nil {
		var tb textbuf.Buffer
		what := tb.Reset().Str("invalid bus hub alarms ").Str(leaf).Byte(' ').Str(QuoteIfNeeded(raw)).String()
		fix := tb.Reset().Str("set bus hub alarms ").Str(leaf).Byte(' ').Int(int64(defaultVal)).String()
		return 0, opererr.New(what, why, fix)
	}
	return int(val), nil
}

func extractHubHistoryConfig(tree *Tree) (plugin.HubHistoryConfig, error) {
	cfg := plugin.DefaultHubHistoryConfig()
	if raw, ok := tree.Get("interval"); ok {
		val, err := strconv.ParseInt(raw, 10, 32)
		if err != nil {
			return cfg, opererr.New("invalid bus hub history interval "+QuoteIfNeeded(raw),
				"interval must be an integer number of seconds between 0 and 3600",
				"set bus hub history interval 60")
		}
		cfg.IntervalSeconds = int(val)
	}
	if raw, ok := tree.Get("retention-days"); ok {
		val, err := strconv.ParseInt(raw, 10, 32)
		if err != nil {
			return cfg, opererr.New("invalid bus hub history retention-days "+QuoteIfNeeded(raw),
				"retention-days must be an integer between 1 and 7",
				"set bus hub history retention-days 7")
		}
		cfg.RetentionDays = int(val)
	}
	if raw, ok := tree.Get("device-budget-bytes"); ok {
		val, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return cfg, opererr.New("invalid bus hub history device-budget-bytes "+QuoteIfNeeded(raw),
				"device-budget-bytes must be a positive byte count within signed 64-bit range",
				"set bus hub history device-budget-bytes 1048576")
		}
		cfg.DeviceBudgetBytes = val
	}
	if raw, ok := tree.Get("hub-budget-bytes"); ok {
		val, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return cfg, opererr.New("invalid bus hub history hub-budget-bytes "+QuoteIfNeeded(raw),
				"hub-budget-bytes must be a positive byte count within signed 64-bit range",
				"set bus hub history hub-budget-bytes 2147483648")
		}
		cfg.HubBudgetBytes = val
	}
	return cfg, nil
}

func countDeclaredManagedClients(servers []plugin.HubServerConfig) int {
	seen := make(map[string]struct{})
	for i := range servers {
		for name := range servers[i].Clients {
			seen[name] = struct{}{}
		}
	}
	return len(seen)
}

// checkManagedCertificateAgreement refuses a config whose managed-client server
// blocks name different certificates. One managed server serves every such
// block, from one certificate, exactly as it merges their client secrets into
// one map. A second name would therefore be dropped, and the clients of that
// block would meet a certificate their configured fingerprint cannot match.
func checkManagedCertificateAgreement(servers []plugin.HubServerConfig) error {
	var first plugin.HubServerConfig
	seen := false
	for _, srv := range servers {
		if len(srv.Clients) == 0 {
			continue // Not a managed-client-serving block.
		}
		if !seen {
			first, seen = srv, true
			continue
		}
		if srv.Certificate != first.Certificate {
			return fmt.Errorf("hub server %q: certificate %q disagrees with server %q certificate %q "+
				"(every server block that accepts managed clients serves one certificate)",
				srv.Name, srv.Certificate, first.Name, first.Certificate)
		}
	}
	return nil
}

func extractHubServerConfig(name string, tree *Tree, labels map[string]map[string]string) (plugin.HubServerConfig, error) {
	srv := plugin.HubServerConfig{Name: name}

	if ip, ok := tree.Get("ip"); ok {
		srv.Host = ip
	}

	if portStr, ok := tree.Get("port"); ok {
		port, err := strconv.ParseUint(portStr, 10, 16)
		if err != nil {
			return srv, fmt.Errorf("invalid port %q: %w", portStr, err)
		}
		srv.Port = uint16(port)
	}

	if secret, ok := tree.Get("secret"); ok && secret != "" {
		if len(secret) < minTokenLength {
			return srv, fmt.Errorf("secret too short: minimum %d characters, got %d", minTokenLength, len(secret))
		}
		srv.Secret = secret
	}

	if cert, ok := tree.Get("certificate"); ok {
		srv.Certificate = cert
	}

	clients := tree.GetList("client")
	if len(clients) > 0 {
		srv.Clients = make(map[string]string, len(clients))
		for clientName, clientTree := range clients {
			clientSecret, ok := clientTree.Get("secret")
			if !ok || clientSecret == "" {
				return srv, fmt.Errorf("client %q: secret required", clientName)
			}
			if len(clientSecret) < minTokenLength {
				return srv, fmt.Errorf("client %q: secret too short: minimum %d characters, got %d", clientName, minTokenLength, len(clientSecret))
			}
			srv.Clients[clientName] = clientSecret
			if values := labels[clientName]; len(values) > 0 {
				if srv.ClientLabels == nil {
					srv.ClientLabels = make(map[string]map[string]string)
				}
				srv.ClientLabels[clientName] = maps.Clone(values)
			}
		}
	}

	return srv, nil
}

func managedClientConfigPath(block, client string) string {
	return "bus hub server " + QuoteIfNeeded(block) + " client " + QuoteIfNeeded(client)
}

// readManagedClientLabels joins declarations by device name. One device has
// one set of labels even when it can reach several listeners. The same read
// checks editor candidates and supplies the labels to ExtractHubConfig.
func readManagedClientLabels(hub *Tree) (map[string]map[string]string, error) {
	if hub == nil {
		return nil, nil //nolint:nilnil // no hub config declares any labels
	}
	first := make(map[string]string)
	labels := make(map[string]map[string]string)
	var excessPath string
	for _, block := range hub.GetListOrdered("server") {
		for _, client := range block.Value.GetListOrdered("client") {
			if !fleet.ValidDeviceKeyName(client.Key) {
				return nil, opererr.New("invalid managed client name "+QuoteIfNeeded(client.Key), "the device name must fit one store key segment without / or ..", "delete "+managedClientConfigPath(block.Key, client.Key)+" and declare the client with a single-segment name")
			}
			values, err := readClientLabels(block.Key, client.Key, client.Value)
			if err != nil {
				return nil, err
			}
			if firstBlock, exists := first[client.Key]; exists {
				if err := managedClientLabelAgreement(client.Key, firstBlock, block.Key, labels[client.Key], values); err != nil {
					return nil, err
				}
				continue
			}
			first[client.Key] = block.Key
			if len(values) > 0 {
				labels[client.Key] = values
			}
			if len(first) == plugin.ManagedClientsMax+1 {
				excessPath = managedClientConfigPath(block.Key, client.Key)
			}
		}
	}
	if excessPath != "" {
		return nil, opererr.New("bus hub declares "+strconv.Itoa(len(first))+" distinct managed clients",
			"the hub can manage up to "+strconv.Itoa(plugin.ManagedClientsMax)+" distinct client names",
			"delete "+excessPath)
	}
	return labels, nil
}

func readClientLabels(block, client string, tree *Tree) (map[string]string, error) {
	entries := tree.GetListOrdered("label")
	if len(entries) == 0 {
		return nil, nil //nolint:nilnil // an unlabeled client is valid
	}
	values := make(map[string]string, len(entries))
	for _, entry := range entries {
		value, _ := entry.Value.Get("value")
		if !printableManagedLabel(value) {
			return nil, opererr.New("invalid value for label "+QuoteIfNeeded(entry.Key)+" on client "+QuoteIfNeeded(client),
				"a label needs a printable value",
				"set "+managedClientConfigPath(block, client)+" label "+QuoteIfNeeded(entry.Key)+" value <value>")
		}
		values[entry.Key] = value
	}
	return values, nil
}

// printableManagedLabel accepts a nonempty value made entirely of printable runes.
func printableManagedLabel(value string) bool {
	return value != "" && utf8.ValidString(value) && strings.IndexFunc(value, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}

func managedClientLabelAgreement(client, first, other string, want, got map[string]string) error {
	if maps.Equal(want, got) {
		return nil
	}
	path := managedClientConfigPath(other, client)
	disagrees := func(key, fix string) error {
		return opererr.New("label "+QuoteIfNeeded(key)+" for client "+QuoteIfNeeded(client)+" differs between hub servers "+
			QuoteIfNeeded(first)+" and "+QuoteIfNeeded(other),
			"each server that declares a device must give it the same labels", fix)
	}
	for _, key := range slices.Sorted(maps.Keys(want)) {
		if want[key] != got[key] {
			return disagrees(key, "set "+path+" label "+key+" value "+QuoteIfNeeded(want[key]))
		}
	}
	for _, key := range slices.Sorted(maps.Keys(got)) {
		if _, ok := want[key]; !ok {
			return disagrees(key, "delete "+path+" label "+key)
		}
	}
	return nil
}

// APIListenConfig holds one parsed api-server listen endpoint.
// Transport-level fields (cors-origin, tls-cert, tls-key) live on APIConfig
// because they apply to every listener of the same transport.
type APIListenConfig struct {
	Host     string // Listen host (e.g. 0.0.0.0)
	Port     string // Listen port
	Instance string // Network instance name (empty for default)
}

// Listen returns host:port, with an IPv6 host bracketed (ServerEndpoint.Listen).
func (c APIListenConfig) Listen() string {
	return ServerEndpoint{Host: c.Host, Port: c.Port}.Listen()
}

// Endpoint returns the listen address paired with its network instance.
func (c APIListenConfig) Endpoint() (vrfnet.Endpoint, error) {
	return ServerEndpoint(c).Endpoint()
}

// APIConfig holds parsed environment.api settings.
// REST and GRPC each carry a slice of listen endpoints (one entry per
// YANG `list server {}` block). When the transport container is present but
// names no server, extraction synthesizes a single default entry from the YANG
// refine defaults so downstream binders always see at least one endpoint.
//
// A non-empty REST or GRPC slice does NOT mean the transport starts: the
// address a dormant transport names is parsed too (ExtractAPISettings).
// RESTOn and GRPCOn are the only answer to "does this transport bind".
type APIConfig struct {
	Token string // Shared bearer token for both transports

	RESTOn         bool
	REST           []APIListenConfig
	RESTCORSOrigin string   // REST-only: allowed CORS origin
	RESTAllowFrom  []string // REST source-access allow-from members (nil = absent)
	RESTDenyFrom   []string // REST source-access deny-from members (nil = absent)

	GRPCOn        bool
	GRPC          []APIListenConfig
	GRPCTLSCert   string   // gRPC-only: TLS certificate path
	GRPCTLSKey    string   // gRPC-only: TLS key path
	GRPCAllowFrom []string // gRPC source-access allow-from members (nil = absent)
	GRPCDenyFrom  []string // gRPC source-access deny-from members (nil = absent)
}

// ExtractAPISettings returns the authentication and transport settings of an
// environment.api-server block, whatever supplied the listen addresses.
//
// ok=true means "the block exists". It deliberately does NOT mean "config
// starts an API listener" -- see ExtractAPIConfig for that half. RESTOn and
// GRPCOn still answer that question per transport, so a caller that binds reads
// them rather than the presence of a Server list.
//
// The split matters because ze.api-server.rest.enabled and
// ze.api-server.grpc.enabled start a transport without any `enabled true` leaf.
// Gating the settings on that leaf discarded the shared token, the addresses
// each transport named, and the gRPC TLS pair, so an env-started API server
// refused to boot naming the very token the operator had written, bound the
// default address over the loopback address the block named, and served
// management gRPC in clear with that token crossing the wire
// (ai/rules/protocol.md; the same defect as environment.mcp,
// environment.looking-glass and environment.gnmi).
func ExtractAPISettings(tree *Tree) (APIConfig, bool) {
	cfg, _, present := extractAPIBlock(tree)
	if !present {
		return APIConfig{}, false
	}
	return cfg, true
}

// ExtractAPIConfig returns the environment.api config if either REST or gRPC is enabled.
// Each transport returns every YANG list entry; if the list is empty the
// YANG refine defaults are used to synthesize one entry so the transport
// always has at least one listener to bind.
//
// ok=true means "config asks for an API listener".
func ExtractAPIConfig(tree *Tree) (APIConfig, bool) {
	cfg, enabled, present := extractAPIBlock(tree)
	if !present || !enabled {
		return APIConfig{}, false
	}
	return cfg, true
}

// extractAPIBlock parses environment.api-server in full and reports both
// whether the block exists (present) and whether it asks for a listener
// (enabled). It applies no gate of its own; each caller above decides what its
// own ok value means, and neither inherits the other's meaning.
func extractAPIBlock(tree *Tree) (APIConfig, bool, bool) {
	if tree == nil {
		return APIConfig{}, false, false
	}
	envBlock := tree.GetContainer("environment")
	if envBlock == nil {
		return APIConfig{}, false, false
	}
	apiBlock := envBlock.GetContainer("api-server")
	if apiBlock == nil {
		return APIConfig{}, false, false
	}

	var cfg APIConfig

	if token, ok := apiBlock.Get("token"); ok {
		cfg.Token = token
	}

	// Each transport must be explicitly enabled (default false) for config to
	// START it. Reported, not enforced here: the settings below are parsed
	// either way, so a transport an env var starts still gets the operator's
	// address, CORS origin and TLS pair.
	if rest := apiBlock.GetContainer("rest"); rest != nil {
		enabled, _ := rest.Get("enabled")
		cfg.RESTOn = enabled == configTrue
		cfg.REST = extractAPIServerList(rest, "environment/api-server/rest/server")
		if v, ok := rest.Get("cors-origin"); ok {
			cfg.RESTCORSOrigin = v
		}
		cfg.RESTAllowFrom = SourceAccessMembers(rest, sourceAccessAllowLeaf)
		cfg.RESTDenyFrom = SourceAccessMembers(rest, sourceAccessDenyLeaf)
	}

	if grpcBlock := apiBlock.GetContainer("grpc"); grpcBlock != nil {
		enabled, _ := grpcBlock.Get("enabled")
		cfg.GRPCOn = enabled == configTrue
		cfg.GRPC = extractAPIServerList(grpcBlock, "environment/api-server/grpc/server")
		if v, ok := grpcBlock.Get("tls-cert"); ok {
			cfg.GRPCTLSCert = v
		}
		if v, ok := grpcBlock.Get("tls-key"); ok {
			cfg.GRPCTLSKey = v
		}
		cfg.GRPCAllowFrom = SourceAccessMembers(grpcBlock, sourceAccessAllowLeaf)
		cfg.GRPCDenyFrom = SourceAccessMembers(grpcBlock, sourceAccessDenyLeaf)
	}

	return cfg, cfg.RESTOn || cfg.GRPCOn, true
}

// extractAPIServerList is extractServerList for a transport container (rest or
// grpc) of the API server.
func extractAPIServerList(transport *Tree, listPath string) []APIListenConfig {
	endpoints := extractServerList(transport, listPath)
	out := make([]APIListenConfig, 0, len(endpoints))
	for _, ep := range endpoints {
		out = append(out, APIListenConfig(ep))
	}
	return out
}

func extractHubClientConfig(name string, tree *Tree) (plugin.HubClientConfig, error) {
	cli := plugin.HubClientConfig{Name: name}

	if host, ok := tree.Get("address"); ok {
		cli.Host = host
	}

	if portStr, ok := tree.Get("port"); ok {
		port, err := strconv.ParseUint(portStr, 10, 16)
		if err != nil {
			return cli, fmt.Errorf("invalid port %q: %w", portStr, err)
		}
		cli.Port = uint16(port)
	}

	if secret, ok := tree.Get("secret"); ok && secret != "" {
		if len(secret) < minTokenLength {
			return cli, fmt.Errorf("secret too short: minimum %d characters, got %d", minTokenLength, len(secret))
		}
		cli.Secret = secret
	}

	if sa, ok := tree.Get("source-address"); ok {
		cli.SourceAddress = sa
	}

	if ca, ok := tree.Get("ca"); ok {
		cli.CA = ca
	}

	if profile, ok := tree.Get("relay-profile"); ok {
		cli.RelayProfile = profile
	}

	return cli, nil
}
