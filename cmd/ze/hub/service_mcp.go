// Design: ai/rules/plugins.md -- compile-out-able services (feature-gate)
// Related: main.go -- resolves MCP listen/token/config to plain values and feeds them via serviceDeps.MCP
//
// MCP (Model Context Protocol) service: built through the construction registry
// and compiled in ONLY under //go:build ze_mcp. This file (with register_mcp.go)
// is the ONLY place always-on-buildable code reaches the internal/component/mcp
// package. With ze_mcp off the factory is not registered, the hub builds no MCP
// service, and the mcp package is linked nowhere -- so the linker drops it
// (smaller binary, smaller attack surface).
//
// The MCP server handle is already Reconfigurable + Shutdown (live listener
// migration), so MCP fits the listener-service registry like web/lg. Only the
// construction helpers that name zemcp types moved here; the neutral command
// metadata source (command_meta.go) and the MCP listen/token resolution
// (main.go) stay always-on. The mcp YANG schema is gated separately by the
// generator (all_ze_mcp.go). See plan/spec-feature-gate-5-mcp.md.

//go:build ze_mcp

package hub

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	zemcp "github.com/ze-software/ze/internal/component/mcp"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/selfcert"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// errMCPNoFollower refuses a named network instance when MCP has no Follower
// and could never learn that a lost VRF device returned.
var errMCPNoFollower = errors.New("this MCP server follows no VRF device, so it can listen in the default network instance only")

type mcpSocketOpener func(ctx context.Context, device, network, address string) (net.Listener, error)

// mcpStartExtras carries optional daemon-only wiring for startMCPServer.
type mcpStartExtras struct {
	endpoints       []vrfnet.Endpoint
	follower        *vrffollow.Follower
	sourceAccess    *sourceaccess.Policy
	refusalReporter plugin.RefusedLineReporter
}

// mcpService adapts *mcpServerHandle to the Service interface.
type mcpService struct {
	*mcpServerHandle
}

func (mcpService) Name() string { return svcMCP }

// Addresses returns every bound listener with its network instance and address.
func (s mcpService) Addresses() []vrfnet.Endpoint {
	return s.mcpServerHandle.Endpoints()
}

// Reconfigure migrates the MCP listeners to endpoints. An empty slice closes
// every open listener while keeping the server alive.
func (s mcpService) Reconfigure(ctx context.Context, endpoints []vrfnet.Endpoint) error {
	return s.mcpServerHandle.ReconfigureEndpoints(ctx, endpoints)
}

var _ sourceAccessUpdatable = mcpService{}

// buildMCPService builds and starts the MCP HTTP server from deps. It returns a
// nil Service (not an error) when MCP is not configured or fails to start --
// preserving the prior best-effort, non-fatal behavior of the inline
// startMCPServer call in main.go.
func buildMCPService(deps *serviceDeps) (Service, error) {
	m := deps.MCP
	// refuse-by-default: guards buildServices -- nil MCP deps means MCP is not configured, an intentional skip
	if m == nil {
		return nil, nil //nolint:nilnil // not-configured is an intentional skip
	}
	if len(m.Addrs) == 0 && len(m.Endpoints) == 0 {
		return nil, nil //nolint:nilnil // not-configured is an intentional skip
	}
	if m.Dispatch == nil {
		return nil, nil //nolint:nilnil // not-configured is an intentional skip
	}

	mcpStreamCfg := zemcp.StreamableConfig{
		Secret:           m.Secret,
		AuditRecorder:    m.Recorder,
		LoginServiceGate: m.LoginServiceGate,
	}
	var tlsCert, tlsKey string
	if m.ConfigOK {
		mcpStreamCfg = mcpConfigToStreamable(m.Config, mcpStreamCfg)
		tlsCert = m.Config.TLS.Cert
		tlsKey = m.Config.TLS.Key
	}

	addrs := m.Addrs
	if len(addrs) == 0 && len(m.Endpoints) > 0 {
		addrs = endpointAddrs(m.Endpoints)
	}
	handle := startMCPServer(addrs, m.Dispatch, mcpCommandLister(m.Commands), mcpStreamCfg, tlsCert, tlsKey, mcpStartExtras{
		endpoints:       m.Endpoints,
		follower:        deps.Follower,
		sourceAccess:    m.SourceAccess,
		refusalReporter: m.RefusalReporter,
	})
	if handle == nil {
		// startMCPServer already logged the reason; non-fatal skip.
		return nil, nil //nolint:nilnil // start failure is a logged, non-fatal skip
	}
	return mcpService{handle}, nil
}

// mcpCommandLister wraps the neutral always-on command metadata source as a
// zemcp.CommandLister, converting each commandMeta into a zemcp.CommandInfo.
// This is the ONLY conversion from the neutral type to zemcp types; it lives in
// the gated file so always-on API code can adapt the same source without
// pinning the mcp package into the binary.
func mcpCommandLister(src func() ([]commandMeta, error)) zemcp.CommandLister {
	return func() ([]zemcp.CommandInfo, error) {
		metas, err := src()
		if err != nil {
			return nil, err
		}
		if metas == nil {
			return nil, nil
		}
		infos := make([]zemcp.CommandInfo, len(metas))
		for i, m := range metas {
			infos[i] = zemcp.CommandInfo{
				Name:          m.Name,
				ShortHelp:     m.ShortHelp,
				Description:   m.Description,
				ReadOnly:      m.ReadOnly,
				TaskSupport:   parseTaskSupportLevel(m.TaskSupport),
				TakesSelector: m.TakesSelector,
			}
			if len(m.Params) > 0 {
				params := make([]zemcp.ParamInfo, len(m.Params))
				for j, p := range m.Params {
					params[j] = zemcp.ParamInfo{
						Name:           p.Name,
						Type:           p.Type,
						ShortHelp:      p.ShortHelp,
						Description:    p.Description,
						Required:       p.Required,
						Anchor:         p.Anchor,
						Flag:           p.Flag,
						PositionalOnly: p.PositionalOnly,
					}
				}
				infos[i].Params = params
			}
			if m.UIResource != nil {
				infos[i].UIResource = &zemcp.UIResourceInfo{
					Path:        m.UIResource.Path,
					Permissions: m.UIResource.Permissions,
					CSP:         m.UIResource.CSP,
				}
			}
		}
		return infos, nil
	}
}

// mcpConfigToStreamable converts the YANG-derived MCPListenConfig into the
// StreamableConfig that NewStreamable consumes. Fields already populated on
// base (from env vars or CLI flags) are preserved; config-file values only
// fill in blanks.
//
// YANG auth-mode strings are parsed via zemcp.ParseAuthMode. An unknown value is
// refused by MCPListenConfig.Validate before this runs; here it stays
// unspecified, which NewStreamable serves only over a secret and refuses without
// one, so it never opens the listener to a caller who did not log in.
func mcpConfigToStreamable(cfg zeconfig.MCPListenConfig, base zemcp.StreamableConfig) zemcp.StreamableConfig {
	if base.AuthMode == zemcp.AuthUnspecified {
		mode, _ := zemcp.ParseAuthMode(cfg.AuthMode)
		base.AuthMode = mode
	}
	if base.Secret == "" {
		base.Secret = cfg.Secret
	}
	if len(base.SecretList) == 0 && len(cfg.Identities) > 0 {
		entries := make([]zemcp.SecretListEntry, len(cfg.Identities))
		for i, id := range cfg.Identities {
			entries[i] = zemcp.SecretListEntry{Name: id.Name, Secret: id.Secret, Scopes: id.Scopes}
		}
		base.SecretList = entries
	}
	if base.OAuth.AuthorizationServer == "" {
		base.OAuth.AuthorizationServer = cfg.OAuth.AuthorizationServer
	}
	if base.OAuth.Audience == "" {
		base.OAuth.Audience = cfg.OAuth.Audience
	}
	if len(base.OAuth.RequiredScopes) == 0 {
		base.OAuth.RequiredScopes = cfg.OAuth.RequiredScopes
	}
	if base.OAuth.SourceAddress == "" && (cfg.OAuth.SourceAddress != "" || cfg.OAuth.SourceListener != "") {
		target := cfg.OAuth.AuthorizationServer
		if u, err := url.Parse(target); err == nil && u.Hostname() != "" {
			target = u.Hostname()
		}
		src, err := zeconfig.ResolveListenerSource(
			"environment mcp oauth",
			cfg.OAuth.SourceAddress,
			cfg.OAuth.SourceListener,
			target,
			zeconfig.ListenerSourceSpec{ServicePath: "environment mcp"},
			cfg.ListenerCandidates,
		)
		if err != nil {
			opErr, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				opErr = opererr.New(
					"MCP OAuth source-address is not usable",
					err.Error(),
					"set environment mcp oauth source-address auto",
				)
			}
			fmt.Fprintln(os.Stderr, opErr.Error())
		} else {
			base.OAuth.SourceAddress = src.String()
		}
	}
	return base
}

// parseTaskSupportLevel converts a YANG ze:task-support string to the typed enum.
func parseTaskSupportLevel(s string) zemcp.TaskSupportLevel {
	switch s {
	case "required":
		return zemcp.TaskSupportRequired
	case "forbidden":
		return zemcp.TaskSupportForbidden
	default:
		return zemcp.TaskSupportOptional
	}
}

// mcpServerHandle bundles the running HTTP server with the Streamable handler,
// so the shutdown path can close both. http.Server.Shutdown drains the TCP
// listener. And handler.Close drains the task registry's GC goroutine.
type mcpServerHandle struct {
	Server       *http.Server
	Handler      *zemcp.Streamable
	useTLS       bool
	authMode     zemcp.AuthMode
	listeners    map[vrfnet.Endpoint]*sourceaccess.Listener
	follower     *vrffollow.Follower
	openSocket   mcpSocketOpener
	sourceAccess atomic.Pointer[sourceaccess.Policy]
	accessCounts sourceaccess.Counters
	bound        []vrfnet.Endpoint
	mu           sync.RWMutex
	stopped      bool
}

func normalizeMCPSourceAccess(p *sourceaccess.Policy) *sourceaccess.Policy {
	if p != nil {
		return p
	}
	open, err := sourceaccess.Build("environment mcp", nil, nil, policygroup.Lookup{})
	if err != nil {
		panic("BUG: mcp: default open source access policy failed: " + err.Error())
	}
	return open
}

func (h *mcpServerHandle) currentSourceAccess() *sourceaccess.Policy {
	return normalizeMCPSourceAccess(h.sourceAccess.Load())
}

// SetSourceAccess replaces the source-address access policy enforced by every
// bound MCP listener without rebinding or closing established connections.
func (h *mcpServerHandle) SetSourceAccess(p *sourceaccess.Policy) {
	if h == nil {
		return
	}
	policy := normalizeMCPSourceAccess(p)
	h.sourceAccess.Store(policy)
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, ln := range h.listeners {
		ln.SetPolicy(policy)
	}
}

// effectiveMCPAuthMode mirrors NewStreamable's mode inference so startup and
// listener reconfiguration enforce TLS against the mode the handler actually
// runs. AuthUnspecified means there is no credential to check, and NewStreamable
// then builds no handler.
func effectiveMCPAuthMode(cfg zemcp.StreamableConfig) zemcp.AuthMode {
	if cfg.AuthMode != zemcp.AuthUnspecified {
		return cfg.AuthMode
	}
	if cfg.Secret != "" {
		return zemcp.AuthSecret
	}
	return zemcp.AuthUnspecified
}

// mcpModeAuthenticates reports whether the typed mode the handler runs gates
// every request, the typed twin of zeconfig.MCPAuthModeAuthenticates.
func mcpModeAuthenticates(mode zemcp.AuthMode) bool {
	switch mode {
	case zemcp.AuthSecret, zemcp.AuthSecretList, zemcp.AuthOAuth:
		return true
	case zemcp.AuthUnspecified:
		return false
	default:
		// Open caller-supplied mode: NewStreamable rejects unknown values.
		return false
	}
}

// checkMCPMigrationExposure applies the management-listener exposure rule
// (zeconfig.MCPExposure, the one the boot guard refuses start on) to the
// addresses a listener migration would bind, and answers every breach joined,
// or nil.
func checkMCPMigrationExposure(mode zemcp.AuthMode, useTLS bool, addrs []string) error {
	refusals := zeconfig.MCPExposure(addrs, mcpModeAuthenticates(mode), useTLS).Refusals()
	if len(refusals) == 0 {
		return nil
	}
	errs := make([]error, 0, len(refusals))
	for _, r := range refusals {
		errs = append(errs, r)
	}
	return errors.Join(errs...)
}

// startMCPServer creates and starts an MCP HTTP server bound to every entry
// in addrs. Returns the handle on success, nil on failure (logged,
// non-fatal). Shutdown on the returned server closes every listener; the
// caller MUST also call handler.Close() so the task registry GC goroutine
// exits.
//
// Bind is all-or-nothing: if ANY listener fails to bind, the already-bound
// listeners are closed and the function returns nil.
//
// When tlsCert or tlsKey is non-empty, the server serves HTTPS with the
// PEM-encoded certificate and key file paths supplied, or does not start.
// Setting one without the other is a config error that
// MCPListenConfig.Validate rejects at verify time; loadMCPTLSConfig refuses
// it here too, so a half-named pair never serves plain HTTP. Exposure (an
// address without authentication, or a non-loopback one without TLS) is not judged here: the
// boot guard (filterMgmtListener over mcpMgmtListener) filters it out and
// reports it before any service is built, and Reconfigure applies the same
// rule to a listener migration.
//
// Speaks the MCP 2026-07-28 Streamable HTTP profile: POST-only and stateless,
// with per-request metadata, headers and authentication, and no handshake,
// session or server-to-client stream.
func startMCPServer(addrs []string, dispatch zemcp.CommandDispatcher, commands zemcp.CommandLister, mcpCfg zemcp.StreamableConfig, tlsCert, tlsKey string, extras ...mcpStartExtras) *mcpServerHandle {
	var extra mcpStartExtras
	if len(extras) > 0 {
		extra = extras[0]
	}

	endpoints := extra.endpoints
	if len(endpoints) == 0 && len(addrs) > 0 {
		endpoints = network.DefaultInstanceEndpoints(addrs)
	}
	if len(endpoints) == 0 {
		fmt.Fprintln(os.Stderr, "warning: MCP server disabled: no listen addresses")
		return nil
	}

	useTLS := tlsCert != "" || tlsKey != ""
	mode := effectiveMCPAuthMode(mcpCfg)
	policy := normalizeMCPSourceAccess(extra.sourceAccess)

	// Caller populates auth + token fields; we fill the dispatcher + command
	// lister because they come from the reactor, not from YANG.
	mcpCfg.Dispatch = dispatch
	mcpCfg.Commands = commands
	if extra.refusalReporter != nil {
		mcpCfg.RefusalReporter = extra.refusalReporter
	}
	handler, err := zemcp.NewStreamable(mcpCfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: MCP server disabled: %v\n", err)
		return nil
	}

	srv := &http.Server{
		// Addr is informational; multi-listener serving uses Serve(ln).
		Addr:              endpoints[0].Address(),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	network.CloseUnreadOnShutdown(srv)
	if useTLS {
		tlsConf, tlsErr := loadMCPTLSConfig(tlsCert, tlsKey)
		if tlsErr != nil {
			fmt.Fprintf(os.Stderr, "warning: MCP server disabled: TLS: %v\n", tlsErr)
			handler.Close()
			return nil
		}
		srv.TLSConfig = tlsConf
	}

	handle := &mcpServerHandle{
		Server:       srv,
		Handler:      handler,
		useTLS:       useTLS,
		authMode:     mode,
		follower:     extra.follower,
		openSocket:   vrfnet.Listen,
		accessCounts: sourceaccess.Counters{Report: zemcp.CountSourceRefusal},
	}
	handle.sourceAccess.Store(policy)

	startCtx := vrffollow.WithWait(context.Background())
	lnSlice := make([]*sourceaccess.Listener, 0, len(endpoints))
	lnMap := make(map[vrfnet.Endpoint]*sourceaccess.Listener, len(endpoints))
	bound := make([]vrfnet.Endpoint, 0, len(endpoints))
	for _, ep := range endpoints {
		rawLn, err := handle.openListener(startCtx, ep)
		if err != nil {
			for _, prev := range lnSlice {
				if closeErr := prev.Close(); closeErr != nil {
					fmt.Fprintf(os.Stderr, "warning: MCP server: close partial listener: %v\n", closeErr)
				}
			}
			var problem textbuf.Buffer
			problem.Str("MCP server disabled: bind ").Str(ep.String())
			fmt.Fprintln(os.Stderr, opererr.Wrap(err,
				problem.String(),
				"the configured MCP listener could not open at start",
				"change environment mcp server <name> ip or port to an available address, or set environment mcp enabled false").Error())
			handler.Close()
			return nil
		}
		wrapped := sourceaccess.NewListener(rawLn, policy, &handle.accessCounts)
		resolvedEp := resolvedMCPEndpoint(ep, rawLn)
		lnSlice = append(lnSlice, wrapped)
		lnMap[resolvedEp] = wrapped
		bound = append(bound, resolvedEp)
	}
	handle.listeners = lnMap
	handle.bound = bound

	scheme := "http"
	if useTLS {
		scheme = "https"
	}
	for i, ln := range lnSlice {
		go serveMCP(srv, ln, useTLS)
		fmt.Fprintf(os.Stderr, "MCP server listening on %s://%s/\n", scheme, bound[i])
	}

	return handle
}

func (h *mcpServerHandle) openListener(ctx context.Context, endpoint vrfnet.Endpoint) (net.Listener, error) {
	if err := endpoint.Validate(); err != nil {
		return nil, fmt.Errorf("MCP bind: %w", err)
	}
	opener := h.openSocket
	if opener == nil {
		opener = vrfnet.Listen
	}
	if endpoint.Scope().IsDefault() {
		raw, err := opener(ctx, "", endpoint.TCPNetwork(), endpoint.Address())
		if err != nil {
			return nil, fmt.Errorf("MCP bind %s: %w", endpoint, err)
		}
		return raw, nil
	}
	if h.follower == nil {
		return nil, fmt.Errorf("MCP bind %s: %w", endpoint, errMCPNoFollower)
	}
	ln, err := vrffollow.Listen(ctx, vrffollow.ListenerInputs{
		Follower: h.follower,
		Endpoint: endpoint,
		Network:  endpoint.TCPNetwork(),
		Open:     opener,
		Waiting:  func(cause error) { h.noteWaiting(endpoint, cause) },
	})
	if errors.Is(err, vrffollow.ErrNoDevice) {
		return nil, refuseMCPAbsentDevice(endpoint, err)
	}
	if err != nil {
		return nil, fmt.Errorf("MCP bind: %w", err)
	}
	return ln, nil
}

func refuseMCPAbsentDevice(endpoint vrfnet.Endpoint, cause error) error {
	var problem textbuf.Buffer
	return opererr.Wrap(cause,
		problem.Str("MCP cannot listen on ").Str(endpoint.String()).String(),
		"the network instance has lost its device, so nothing could reach MCP there",
		networkinstance.MissingDeviceFix())
}

func (h *mcpServerHandle) noteWaiting(endpoint vrfnet.Endpoint, cause error) {
	vrffollow.ReportWaiting(vrffollow.WaitingReport{
		Logger:   slogutil.Logger("mcp"),
		Source:   "mcp",
		Service:  "MCP",
		Endpoint: endpoint,
	}, cause)
}

func resolvedMCPEndpoint(configured vrfnet.Endpoint, ln net.Listener) vrfnet.Endpoint {
	ep, err := vrfnet.NewEndpoint(configured.Scope(), ln.Addr().String())
	if err != nil {
		return configured
	}
	return ep
}

// loadMCPTLSConfig parses the cert + key file pair and returns a tls.Config
// with TLS 1.2 minimum. Cert chains are supported (stdlib X509KeyPair).
//
// Before loading, checkKeyFilePermissions (mcp_keyfile.go) resolves the key
// path one entry at a time and refuses it, for every user including root,
// unless OpenSSH's secure-path rule holds: every directory on the path and
// every symlink followed is owned by root or the user ze runs as, no such
// directory is group- or other-writable unless sticky, and the resolved key
// is a regular file with no group or other permission bit. A symlink that
// passes is followed, so Kubernetes and systemd secret mounts work.
func loadMCPTLSConfig(certFile, keyFile string) (*tls.Config, error) {
	if certFile == "" {
		return nil, opererr.New("MCP TLS key file "+keyFile+" is set without a certificate file",
			"MCP serves HTTPS only with both files, and never falls back to plain HTTP",
			"set environment mcp tls cert to the certificate of that key, then restart ze: "+privilege.RestartRemedy())
	}
	if keyFile == "" {
		return nil, opererr.New("MCP TLS certificate file "+certFile+" is set without a key file",
			"MCP serves HTTPS only with both files, and never falls back to plain HTTP",
			"set environment mcp tls key to the private key of that certificate, then restart ze: "+privilege.RestartRemedy())
	}
	if err := checkKeyFilePermissions(keyFile); err != nil {
		return nil, err
	}
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("load keypair: %w", err)
	}
	return &tls.Config{
		Certificates:     []tls.Certificate{pair},
		MinVersion:       tls.VersionTLS12,
		CurvePreferences: selfcert.DefaultCurvePreferences(),
	}, nil
}

// Endpoints returns every bound listener with its network instance and address.
func (h *mcpServerHandle) Endpoints() []vrfnet.Endpoint {
	if h == nil {
		return nil
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]vrfnet.Endpoint, len(h.bound))
	copy(out, h.bound)
	return out
}

// Addresses returns every bound listen address without its network instance.
func (h *mcpServerHandle) Addresses() []string {
	return endpointAddrs(h.Endpoints())
}

// Shutdown gracefully stops the HTTP server and drains the Streamable's
// task registry. Idempotent through http.Server.Shutdown and
// Streamable.Close. MUST be called before process exit.
func (h *mcpServerHandle) Shutdown(ctx context.Context) error {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	h.stopped = true
	h.mu.Unlock()
	var httpErr error
	if h.Server != nil {
		httpErr = h.Server.Shutdown(ctx)
	}
	if h.Handler != nil {
		h.Handler.Close()
	}
	return httpErr
}

// Reconfigure migrates MCP listeners to a new set of default-instance
// addresses. An empty slice closes every open listener while keeping the
// server alive so a later commit or rollback can reopen it.
func (h *mcpServerHandle) Reconfigure(ctx context.Context, newAddrs []string) error {
	if slices.Contains(newAddrs, "") {
		return errors.New("MCP: listen address must not be empty")
	}
	return h.ReconfigureEndpoints(ctx, network.DefaultInstanceEndpoints(newAddrs))
}

// ReconfigureEndpoints migrates MCP listeners to a new set of scoped endpoints.
// An empty slice closes every open listener while keeping the server alive so a
// later commit or rollback can reopen it.
func (h *mcpServerHandle) ReconfigureEndpoints(ctx context.Context, endpoints []vrfnet.Endpoint) error {
	if h == nil {
		return errors.New("MCP server not running")
	}
	for _, ep := range endpoints {
		if err := ep.Validate(); err != nil {
			return fmt.Errorf("MCP reconfigure: %w", err)
		}
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if h.stopped {
		return errors.New("MCP server has been shut down")
	}

	if len(endpoints) > 0 {
		if err := checkMCPMigrationExposure(h.authMode, h.useTLS, endpointAddrs(endpoints)); err != nil {
			return fmt.Errorf("MCP reconfigure: %w", err)
		}
	}

	_, toAdd, toRemove := mcpEndpointDiff(h.bound, endpoints)
	if len(toAdd) == 0 && len(toRemove) == 0 {
		return nil
	}

	type openedMCPListener struct {
		resolved vrfnet.Endpoint
		ln       *sourceaccess.Listener
	}
	policy := h.currentSourceAccess()
	newLns := make([]*sourceaccess.Listener, 0, len(toAdd))
	opened := make([]openedMCPListener, 0, len(toAdd))
	resolved := make(map[vrfnet.Endpoint]vrfnet.Endpoint, len(toAdd))
	for _, ep := range toAdd {
		rawLn, err := h.openListener(ctx, ep)
		if err != nil {
			for _, prev := range newLns {
				if closeErr := prev.Close(); closeErr != nil {
					fmt.Fprintf(os.Stderr, "MCP: close partial listener: %v\n", closeErr)
				}
			}
			return err
		}
		wrapped := sourceaccess.NewListener(rawLn, policy, &h.accessCounts)
		resolvedEp := resolvedMCPEndpoint(ep, rawLn)
		newLns = append(newLns, wrapped)
		opened = append(opened, openedMCPListener{resolved: resolvedEp, ln: wrapped})
		resolved[ep] = resolvedEp
	}

	for _, entry := range opened {
		h.listeners[entry.resolved] = entry.ln
		go serveMCP(h.Server, entry.ln, h.useTLS)
	}

	for _, ep := range toRemove {
		if ln, ok := h.listeners[ep]; ok {
			if closeErr := ln.Close(); closeErr != nil {
				fmt.Fprintf(os.Stderr, "MCP close listener %s: %v\n", ep, closeErr)
			}
			delete(h.listeners, ep)
		}
	}

	bound := make([]vrfnet.Endpoint, 0, len(endpoints))
	for _, ep := range endpoints {
		if r, ok := resolved[ep]; ok {
			bound = append(bound, r)
		} else if _, ok := h.listeners[ep]; ok {
			bound = append(bound, ep)
		}
	}
	h.bound = bound
	return nil
}

func mcpEndpointDiff(oldEps, newEps []vrfnet.Endpoint) (keep, add, remove []vrfnet.Endpoint) {
	oldSet := make(map[vrfnet.Endpoint]struct{}, len(oldEps))
	for _, ep := range oldEps {
		oldSet[ep] = struct{}{}
	}
	newSet := make(map[vrfnet.Endpoint]struct{}, len(newEps))
	for _, ep := range newEps {
		newSet[ep] = struct{}{}
	}
	for _, ep := range newEps {
		if _, exists := oldSet[ep]; exists {
			keep = append(keep, ep)
		} else {
			add = append(add, ep)
		}
	}
	for _, ep := range oldEps {
		if _, exists := newSet[ep]; !exists {
			remove = append(remove, ep)
		}
	}
	return keep, add, remove
}

// serveMCP runs the MCP HTTP server on one listener. Started once as a
// lifecycle goroutine per configured address. When useTLS is true,
// srv.TLSConfig is already populated (loadMCPTLSConfig ran in
// startMCPServer) and tls.NewListener wraps ln.
func serveMCP(srv *http.Server, ln net.Listener, useTLS bool) {
	var err error
	if useTLS {
		err = srv.Serve(tls.NewListener(ln, srv.TLSConfig))
	} else {
		err = srv.Serve(ln)
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintf(os.Stderr, "warning: MCP server: %v\n", err)
	}
}
