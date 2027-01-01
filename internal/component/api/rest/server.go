// Design: docs/architecture/api/architecture.md -- REST API transport
// Related: auth.go -- the per-request credential gate and the reload seam that replaces it
// Related: metrics.go -- source access refusal metrics and default policy
//
// Package rest provides an HTTP server that exposes the shared API engine
// as a RESTful JSON API. All logic lives in the engine; this package is a
// thin adapter handling HTTP routing, JSON marshaling, auth, and CORS.
package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var errSessionIdRequired = errors.New("session ID required")

var logger = slogutil.LoggerWithDesc("api.rest", "REST management API server")

// maxRequestBody limits the size of request bodies (1 MB).
const maxRequestBody = 1 << 20

// fieldStatus is the key of the one-word outcome the config session endpoints
// return in their JSON body.
const fieldStatus = "status"

// ConvenienceCommands lists the dispatch command strings used by REST
// convenience routes. Used by parity tests to detect drift from the
// live command registry.
var ConvenienceCommands = []string{
	"show bgp peer",
	"show version",
	"show status",
	"request reload",
}

// RESTConfig holds REST server configuration.
// ListenAddrs must contain at least one entry; every entry becomes a
// separate listener on the same *http.Server. Shutdown closes all of them.
type RESTConfig struct {
	ListenAddrs    []string                   // e.g. []string{"127.0.0.1:8081", "127.0.0.1:18081"}
	Authentication api.AuthenticationProvider // Live accepted request-authentication generation.
	CORSOrigin     string
	AuditRecorder  audit.Recorder
	// SourceAccess is the source-address policy enforced at TCP accept.
	// Nil admits every source.
	SourceAccess *sourceaccess.Policy
}

// OpenAPIProvider returns the OpenAPI spec bytes.
// Called lazily on the first /openapi.json request so it captures all commands.
type OpenAPIProvider func() []byte

// RESTServer is the REST API HTTP server.
// ListenAndServe binds every address in RESTConfig.ListenAddrs before any
// serve goroutine starts; if ANY bind fails the already-bound listeners are
// closed and ListenAndServe returns the error.
// Caller MUST call Shutdown when done.
type RESTServer struct {
	engine         *api.APIEngine
	sessions       *api.ConfigSessionManager
	openAPI        OpenAPIProvider
	authentication api.AuthenticationProvider
	corsOrigin     string
	auditRecorder  audit.Recorder
	// requestCancel ends the BaseContext shared by every accepted request.
	// Shutdown cancels it before joining handlers, including monitor streams.
	requestCancel context.CancelFunc

	srv *http.Server
	// configured holds the addresses passed in by the caller, in original order.
	configured []string
	// bound holds the actual listen addresses once ListenAndServe has bound
	// them. Populated under mu.
	bound        []string
	listeners    map[string]*sourceaccess.Listener // bound addr -> listener
	sourceAccess atomic.Pointer[sourceaccess.Policy]
	accessCounts sourceaccess.Counters
	mu           sync.RWMutex
	ready        atomic.Bool
	stopped      bool // set by Shutdown; Reconfigure checks this
}

// NewRESTServer creates a REST API server.
// openAPI is called lazily to generate the OpenAPI spec.
// Requires at least one entry in cfg.ListenAddrs, and a credential to check:
// REST serves nobody who did not log in, on loopback too.
func NewRESTServer(cfg RESTConfig, engine *api.APIEngine, sessions *api.ConfigSessionManager, openAPI OpenAPIProvider) (*RESTServer, error) {
	if engine == nil {
		return nil, errors.New("engine is required")
	}
	if len(cfg.ListenAddrs) == 0 {
		return nil, errors.New("at least one listen address is required")
	}
	if slices.Contains(cfg.ListenAddrs, "") {
		return nil, errors.New("listen address must not be empty")
	}

	for _, addr := range cfg.ListenAddrs {
		if !api.IsLoopbackAddr(addr) {
			return nil, fmt.Errorf("REST listen address %q must be loopback; REST has no TLS transport, use 127.0.0.1/::1 or terminate TLS upstream", addr)
		}
	}

	if err := api.RequireCredential("REST API", cfg.Authentication); err != nil {
		return nil, err
	}
	s := &RESTServer{
		engine:         engine,
		sessions:       sessions,
		openAPI:        openAPI,
		authentication: cfg.Authentication,
		corsOrigin:     cfg.CORSOrigin,
		auditRecorder:  cfg.AuditRecorder,
		configured:     append([]string(nil), cfg.ListenAddrs...),
		listeners:      make(map[string]*sourceaccess.Listener),
	}
	s.accessCounts.Report = countRESTSourceRefusal
	s.sourceAccess.Store(normalizeRESTSourceAccess(cfg.SourceAccess))

	mux := http.NewServeMux()
	s.registerRoutes(mux)

	requestCtx, requestCancel := context.WithCancel(context.Background())
	s.requestCancel = requestCancel
	s.srv = &http.Server{
		// Addr is informational; multi-listener serving uses Serve(ln).
		Addr:              cfg.ListenAddrs[0],
		Handler:           mux,
		BaseContext:       func(net.Listener) context.Context { return requestCtx },
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	return s, nil
}

// ListenAndServe binds every configured address and starts serving.
// Bind is all-or-nothing: any bind failure rolls back the already-bound
// listeners and returns the error without entering the serve loop.
func (s *RESTServer) ListenAndServe(ctx context.Context) error {
	listeners, err := s.listen(ctx)
	if err != nil {
		return err
	}
	return s.serve(listeners)
}

// Start binds every configured address before returning, then serves in a
// background goroutine. Bind errors are returned synchronously so daemon
// startup can fail closed when an explicit API listener is unavailable.
func (s *RESTServer) Start(ctx context.Context) (<-chan error, error) {
	listeners, err := s.listen(ctx)
	if err != nil {
		return nil, err
	}
	errCh := make(chan error, 1)
	go func() {
		defer close(errCh)
		if serveErr := s.serve(listeners); serveErr != nil {
			errCh <- serveErr
		}
	}()
	return errCh, nil
}

// currentSourceAccess returns the active source-address policy, defaulting to
// an unrestricted policy if none was stored.
func (s *RESTServer) currentSourceAccess() *sourceaccess.Policy {
	if p := s.sourceAccess.Load(); p != nil {
		return p
	}
	p := normalizeRESTSourceAccess(nil)
	s.sourceAccess.Store(p)
	return p
}

// SetSourceAccess replaces the source-address policy on every bound REST
// listener without rebinding or closing established connections. A nil policy
// admits every source. Safe for concurrent use.
func (s *RESTServer) SetSourceAccess(p *sourceaccess.Policy) {
	policy := normalizeRESTSourceAccess(p)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sourceAccess.Store(policy)
	for _, ln := range s.listeners {
		ln.SetPolicy(policy)
	}
}

func (s *RESTServer) listen(ctx context.Context) ([]net.Listener, error) {
	var lc net.ListenConfig

	lnSlice := make([]net.Listener, 0, len(s.configured))
	lnMap := make(map[string]*sourceaccess.Listener, len(s.configured))
	bound := make([]string, 0, len(s.configured))
	for _, addr := range s.configured {
		raw, err := lc.Listen(ctx, "tcp", addr)
		if err != nil {
			for _, prev := range lnSlice {
				if closeErr := prev.Close(); closeErr != nil {
					logger.Warn("REST API: close partial listener", "error", closeErr)
				}
			}
			return nil, fmt.Errorf("listen %s: %w", addr, err)
		}
		ln := sourceaccess.NewListener(raw, s.currentSourceAccess(), &s.accessCounts)
		resolvedAddr := ln.Addr().String()
		lnSlice = append(lnSlice, ln)
		lnMap[resolvedAddr] = ln
		bound = append(bound, resolvedAddr)
	}

	s.mu.Lock()
	policy := s.currentSourceAccess()
	for _, ln := range lnMap {
		ln.SetPolicy(policy)
	}
	s.bound = bound
	s.listeners = lnMap
	s.mu.Unlock()
	s.ready.Store(true)

	for _, addr := range bound {
		logger.Info("REST API server listening", "addr", addr)
	}
	return lnSlice, nil
}

func (s *RESTServer) serve(listeners []net.Listener) error {
	errCh := make(chan error, len(listeners))
	var wg sync.WaitGroup
	for _, ln := range listeners {
		wg.Add(1)
		go func(ln net.Listener) {
			defer wg.Done()
			if serveErr := s.srv.Serve(ln); serveErr != nil &&
				!errors.Is(serveErr, http.ErrServerClosed) &&
				!isRESTClosedConnError(serveErr) {
				errCh <- serveErr
			}
		}(ln)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			return err
		}
	}
	return nil
}

// Shutdown cancels active request contexts, closes every listener and joins
// active requests before returning.
// An expired grace context remains an error, but MUST NOT release the caller's
// borrowed resources while a request still uses them. The caller MUST retain
// those resources until Shutdown returns.
func (s *RESTServer) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	s.stopped = true
	s.mu.Unlock()
	s.requestCancel()
	if err := s.srv.Shutdown(ctx); err != nil {
		return errors.Join(err, s.srv.Shutdown(context.Background()))
	}
	return nil
}

// Reconfigure migrates listeners to a new set of endpoints.
// Bind-before-close: new listeners start serving before old ones are removed.
// An empty slice closes every open listener while keeping the server alive so
// a later commit or rollback can reopen it. It opens listeners in the default
// network instance only, and refuses an endpoint of a named one.
func (s *RESTServer) Reconfigure(ctx context.Context, endpoints []vrfnet.Endpoint) error {
	var newAddrs []string
	if len(endpoints) > 0 {
		var err error
		newAddrs, err = network.DefaultInstanceAddresses("environment api-server rest", endpoints)
		if err != nil {
			return err
		}
	}
	for _, addr := range newAddrs {
		if !api.IsLoopbackAddr(addr) {
			return fmt.Errorf("REST listen address %q must be loopback", addr)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.stopped {
		return errors.New("REST server has been shut down")
	}

	_, toAdd, toRemove := restListenerDiff(s.bound, newAddrs)
	if len(toAdd) == 0 && len(toRemove) == 0 {
		return nil
	}

	var lc net.ListenConfig
	policy := s.currentSourceAccess()
	newLns := make([]*sourceaccess.Listener, 0, len(toAdd))
	resolved := make(map[string]string, len(toAdd))
	for _, addr := range toAdd {
		raw, err := lc.Listen(ctx, "tcp", addr)
		if err != nil {
			for _, prev := range newLns {
				if closeErr := prev.Close(); closeErr != nil {
					logger.Warn("REST API: close partial listener", "error", closeErr)
				}
			}
			return fmt.Errorf("REST reconfigure bind %s: %w", addr, err)
		}
		ln := sourceaccess.NewListener(raw, policy, &s.accessCounts)
		newLns = append(newLns, ln)
		resolved[addr] = ln.Addr().String()
	}

	for _, ln := range newLns {
		resolvedAddr := ln.Addr().String()
		s.listeners[resolvedAddr] = ln
		logger.Info("REST API listener added", "addr", resolvedAddr)
		go func(ln net.Listener) {
			if serveErr := s.srv.Serve(ln); serveErr != nil &&
				!errors.Is(serveErr, http.ErrServerClosed) &&
				!isRESTClosedConnError(serveErr) {
				logger.Error("REST API serve error", "error", serveErr)
			}
		}(ln)
	}

	for _, addr := range toRemove {
		if ln, ok := s.listeners[addr]; ok {
			logger.Info("REST API listener removed", "addr", addr)
			if closeErr := ln.Close(); closeErr != nil {
				logger.Warn("REST API close listener", "addr", addr, "error", closeErr)
			}
			delete(s.listeners, addr)
		}
	}

	bound := make([]string, 0, len(newAddrs))
	for _, a := range newAddrs {
		if r, ok := resolved[a]; ok {
			bound = append(bound, r)
		} else if _, ok := s.listeners[a]; ok {
			bound = append(bound, a)
		}
	}
	s.bound = bound
	s.configured = append([]string(nil), newAddrs...)
	return nil
}

func restListenerDiff(oldAddrs, newAddrs []string) (keep, add, remove []string) {
	oldSet := make(map[string]struct{}, len(oldAddrs))
	for _, a := range oldAddrs {
		oldSet[a] = struct{}{}
	}
	newSet := make(map[string]struct{}, len(newAddrs))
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

func isRESTClosedConnError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "use of closed network connection")
}

// Addresses returns every bound listener in configured order.
// Before ListenAndServe binds, Addresses returns the configured addresses. Each
// one is in the default network instance.
func (s *RESTServer) Addresses() []vrfnet.Endpoint {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if len(s.bound) > 0 {
		return network.DefaultInstanceEndpoints(s.bound)
	}
	return network.DefaultInstanceEndpoints(s.configured)
}

// Address returns the first bound listen address. Retained for callers that
// only want the primary endpoint.
func (s *RESTServer) Address() string {
	addrs := s.Addresses()
	if len(addrs) == 0 {
		return ""
	}
	return addrs[0].Address()
}

// Ready returns true when the server is listening.
func (s *RESTServer) Ready() bool { return s.ready.Load() }

// registerRoutes wires all REST API routes.
func (s *RESTServer) registerRoutes(mux *http.ServeMux) {
	// Generic command execution.
	mux.HandleFunc("GET /api/v1/commands", s.withAuth(s.handleListCommands))
	mux.HandleFunc("GET /api/v1/commands/", s.withAuth(s.handleDescribeCommand))
	mux.HandleFunc("POST /api/v1/execute", s.withAuth(s.handleExecute))
	mux.HandleFunc("GET /api/v1/execute/stream", s.withAuth(s.handleStream))

	// Convenience routes (map to Execute).
	// Commands listed in ConvenienceCommands for parity testing.
	mux.HandleFunc("GET /api/v1/peers", s.withAuth(s.handleConvenience("show bgp peer")))
	mux.HandleFunc("GET /api/v1/peers/", s.withAuth(s.handlePeerByName))
	mux.HandleFunc("DELETE /api/v1/peers/", s.withAuth(s.handlePeerAction("teardown")))
	mux.HandleFunc("POST /api/v1/peers/", s.withAuth(s.handlePeerRefresh))
	mux.HandleFunc("GET /api/v1/rib/", s.withAuth(s.handleRIB))
	mux.HandleFunc("GET /api/v1/system/version", s.withAuth(s.handleConvenience("show version")))
	mux.HandleFunc("GET /api/v1/system/status", s.withAuth(s.handleConvenience("show status")))
	mux.HandleFunc("POST /api/v1/system/reload", s.withAuth(s.handleConvenience("request reload")))

	// Config session routes.
	mux.HandleFunc("GET /api/v1/config/running", s.withAuth(s.handleConfigRunning))
	mux.HandleFunc("POST /api/v1/config/sessions", s.withAuth(s.handleConfigEnter))
	mux.HandleFunc("PUT /api/v1/config/sessions/", s.withAuth(s.handleConfigSet))
	mux.HandleFunc("DELETE /api/v1/config/sessions/", s.withAuth(s.handleConfigDeleteOrDiscard))
	mux.HandleFunc("GET /api/v1/config/sessions/", s.withAuth(s.handleConfigDiff))
	mux.HandleFunc("POST /api/v1/config/sessions/", s.withAuth(s.handleConfigCommit))

	// Documentation follows the same auth policy as the API it describes.
	mux.HandleFunc("GET /api/v1/openapi.json", s.withAuth(s.handleOpenAPI))
	mux.HandleFunc("GET /api/v1/docs", s.withAuth(s.handleDocs))
	mux.HandleFunc("GET /api/v1/docs/swagger-ui.css", s.withAuth(s.handleSwaggerCSS))
	mux.HandleFunc("GET /api/v1/docs/swagger-ui-bundle.js", s.withAuth(s.handleSwaggerJS))
	// swagger-ui's licence travels with it, and the bundle's first line names
	// its companion file, which resolves beside the bundle.
	mux.HandleFunc("GET /api/v1/docs/swagger-ui.LICENSE", s.withAuth(licenceHandler(swaggerUILicence)))
	mux.HandleFunc("GET /api/v1/docs/swagger-ui.NOTICE", s.withAuth(licenceHandler(swaggerUINotice)))
	mux.HandleFunc("GET /api/v1/docs/swagger-ui-bundle.js.LICENSE.txt", s.withAuth(licenceHandler(swaggerUIBundleLicence)))

	// CORS preflight (no auth required).
	mux.HandleFunc("OPTIONS /api/", s.handlePreflight)
}

func (s *RESTServer) handleListCommands(w http.ResponseWriter, r *http.Request) {
	prefix := r.URL.Query().Get("prefix")
	cmds, err := s.engine.ListCommands(fromRESTListCommandsRequest(prefix))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "command metadata unavailable: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cmds)
}

func (s *RESTServer) handleDescribeCommand(w http.ResponseWriter, r *http.Request) {
	path := strings.ReplaceAll(strings.TrimPrefix(r.URL.Path, "/api/v1/commands/"), "/", " ")
	if path == "" {
		writeError(w, http.StatusBadRequest, "command path required")
		return
	}
	cmd, err := s.engine.DescribeCommand(fromRESTDescribeCommandRequest(path))
	if errors.Is(err, api.ErrNotFound) {
		writeError(w, http.StatusNotFound, s.commandNotFound(path).Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "command metadata unavailable: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cmd)
}

// commandNotFound is the 404 of GET /api/v1/commands/{path} for a path no
// registered command has, built by api.APIEngine.CommandNotFound in REST
// terms. path is the command as asked, its words joined by spaces. The fix
// lists the commands that start with the first word asked when there are
// any, and every command otherwise.
func (s *RESTServer) commandNotFound(path string) *opererr.Error {
	const listAll = "GET /api/v1/commands"
	return s.engine.CommandNotFound(path,
		"GET /api/v1/commands/{path} describes one command this router registers, its words separated by slashes",
		listAll,
		func(word string) string { return listAll + "?prefix=" + url.QueryEscape(word) })
}

func (s *RESTServer) handleExecute(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Command string         `json:"command"`
		Params  map[string]any `json:"params"`
		// Pipe is the optional ordered pipe list (command.PipeListParameter),
		// read strictly by command.DecodePipeList.
		Pipe json.RawMessage `json:"pipe"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.Command == "" {
		writeError(w, http.StatusBadRequest, "command is required")
		return
	}

	domainReq, buildErr := fromRESTExecuteRequest(s.callerIdentity(r), body.Command, body.Params)
	if buildErr != nil {
		writeError(w, http.StatusBadRequest, buildErr.Error())
		return
	}
	pipe, pipeErr := command.DecodePipeList(body.Pipe)
	if pipeErr != nil {
		writeError(w, http.StatusBadRequest, pipeErr.Error())
		return
	}
	domainReq.Pipe = pipe

	result, execErr := s.engine.Execute(r.Context(), domainReq)
	if errors.Is(execErr, api.ErrUnauthorized) {
		writeError(w, http.StatusForbidden, result.Error)
		return
	}
	writeExecResult(w, result)
}

func (s *RESTServer) handleConvenience(command string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		result, execErr := s.engine.Execute(r.Context(), &api.ExecuteRequest{Caller: s.callerIdentity(r), Command: command})
		if errors.Is(execErr, api.ErrUnauthorized) {
			writeError(w, http.StatusForbidden, result.Error)
			return
		}
		writeExecResult(w, result)
	}
}

func (s *RESTServer) handlePeerByName(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/api/v1/peers/")
	if name == "" {
		writeError(w, http.StatusBadRequest, "peer name required")
		return
	}
	if err := validatePathSegment("peer", name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// `show bgp peer` answers the peer rows, a list, and every row carries its
	// detail fields. Configured peer names select via `| limit name` (matching
	// each row's "name"), while remote IP addresses select via `| limit ip`
	// (matching each row's "address").
	var tb textbuf.Buffer
	if _, err := netip.ParseAddr(name); err == nil {
		tb.Str("show bgp peer | limit ip ")
	} else {
		tb.Str("show bgp peer | limit name ")
	}
	command.WriteInvocationValue(&tb, name)
	result, execErr := s.engine.Execute(r.Context(), &api.ExecuteRequest{Caller: s.callerIdentity(r), Command: tb.String()})
	if errors.Is(execErr, api.ErrUnauthorized) {
		writeError(w, http.StatusForbidden, result.Error)
		return
	}
	writeExecResult(w, result)
}

func (s *RESTServer) handlePeerAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/api/v1/peers/")
		if name == "" {
			writeError(w, http.StatusBadRequest, "peer name required")
			return
		}
		if err := validatePathSegment("peer", name); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		// The name is written as the dispatcher's tokenizer reads a value, so a
		// pipe or a quote in it stays part of the selector and opens no
		// operation after the command.
		var tb textbuf.Buffer
		tb.Str("request peer ")
		command.WriteInvocationValue(&tb, name)
		tb.Byte(' ').Str(action)
		result, execErr := s.engine.Execute(r.Context(), &api.ExecuteRequest{Caller: s.callerIdentity(r), Command: tb.String()})
		if errors.Is(execErr, api.ErrUnauthorized) {
			writeError(w, http.StatusForbidden, result.Error)
			return
		}
		writeExecResult(w, result)
	}
}

// handlePeerRefresh serves POST /api/v1/peers/{name}/refresh/{family} and
// sends `request peer <name> refresh family <family>`.
//
// The family is part of the route because a ROUTE-REFRESH carries exactly one
// AFI/SAFI (RFC 2918 Section 3, RFC 7313 Section 3), and the refresh command
// declares its family leaf mandatory. A family, such as ipv4/unicast, holds a
// slash, so it is the whole rest of the path after `refresh/`, and the peer
// name is the one segment before it. Any other path under POST
// /api/v1/peers/, the family-less /api/v1/peers/{name}/refresh included, is
// not a route: it answers 404 with peerRouteNotFound, whose fix is the
// refresh route for the peer asked. A peer segment that is empty or holds
// whitespace answers 400 with refreshPeerError, and an unregistered family
// answers 400 with refreshFamilyError, both before any command is sent.
func (s *RESTServer) handlePeerRefresh(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/peers/")
	name, rest, hasSegments := strings.Cut(path, "/")
	if !hasSegments {
		writeError(w, http.StatusNotFound, peerRouteNotFound(r.URL.Path, name).Error())
		return
	}
	familyName, isRefresh := strings.CutPrefix(rest, "refresh/")
	if !isRefresh {
		writeError(w, http.StatusNotFound, peerRouteNotFound(r.URL.Path, name).Error())
		return
	}
	if name == "" {
		writeError(w, http.StatusBadRequest, refreshPeerError("the refresh route names no peer", familyName).Error())
		return
	}
	if strings.ContainsAny(name, pathSegmentWhitespace) {
		problem := strconv.Quote(name) + " is not a peer name: it holds whitespace"
		writeError(w, http.StatusBadRequest, refreshPeerError(problem, familyName).Error())
		return
	}
	// The registry the refresh handler looks the family up in judges it here
	// first, so an unknown family is refused before any command is sent.
	if _, registered := family.LookupFamily(familyName); !registered {
		writeError(w, http.StatusBadRequest, refreshFamilyError(name, familyName).Error())
		return
	}
	var tb textbuf.Buffer
	tb.Str("request peer ")
	command.WriteInvocationValue(&tb, name)
	tb.Str(" refresh family ")
	command.WriteInvocationValue(&tb, familyName)
	result, execErr := s.engine.Execute(r.Context(), &api.ExecuteRequest{Caller: s.callerIdentity(r), Command: tb.String()})
	if errors.Is(execErr, api.ErrUnauthorized) {
		writeError(w, http.StatusForbidden, result.Error)
		return
	}
	writeExecResult(w, result)
}

// refreshPeerError is the refusal of a refresh route whose peer segment names
// no peer: empty, as in /api/v1/peers/%2Frefresh/{family}, or holding
// whitespace, which no peer name holds. problem says which of the two the
// caller met; whether a peer of a well-formed name is configured is the
// refresh command's to judge. The why names the route that lists the
// configured peer names, and the fix is the refresh route with the {name}
// placeholder and the family asked, or the family family.SuggestedFamilyName
// offers when the one asked is not registered.
func refreshPeerError(problem, familyName string) *opererr.Error {
	why := "a ROUTE-REFRESH is sent to one peer, named by the segment after /api/v1/peers/, and a peer name holds no whitespace; GET /api/v1/peers lists the configured peer names"
	if _, registered := family.LookupFamily(familyName); registered {
		return opererr.New(problem, why, refreshRoute("", familyName))
	}
	suggested, ok := family.SuggestedFamilyName(family.RegisteredFamilyNames())
	if !ok {
		return opererr.New(problem, why+"; this build registers no address family", fixNoBGP)
	}
	return opererr.New(problem, why, refreshRoute("", suggested))
}

// refreshFamilyError is the refusal of a refresh route whose last segment
// names no registered address family: empty, or a name the family registry
// does not hold. The why lists the registered families, and the fix is the
// same route with the family family.SuggestedFamilyName offers.
func refreshFamilyError(peer, familyName string) *opererr.Error {
	problem := `"` + familyName + `" is not an address family this router knows`
	if familyName == "" {
		problem = "the refresh route names no address family"
	}
	families := family.RegisteredFamilyNames()
	suggested, ok := family.SuggestedFamilyName(families)
	if !ok {
		return opererr.New(problem,
			"a ROUTE-REFRESH asks the peer to re-send one address family, and this build registers none, so it has no BGP session to refresh",
			fixNoBGP)
	}
	slices.Sort(families)
	return opererr.New(problem,
		"a ROUTE-REFRESH asks the peer to re-send one address family, named after /refresh/; the families this router knows are "+strings.Join(families, ", "),
		refreshRoute(peer, suggested))
}

// fixNoBGP is the fix of a refresh refusal in a build that registers no
// address family: no route of this build can send a ROUTE-REFRESH.
const fixNoBGP = "install a Ze build that includes BGP"

// refreshRoute is the refresh route for one peer and one family, as an
// operator sends it. An empty peer, from a path that named none, is written
// as the {name} placeholder of the published route.
func refreshRoute(peer, familyName string) string {
	peerSegment := "{name}"
	if peer != "" {
		peerSegment = url.PathEscape(peer)
	}
	return "POST /api/v1/peers/" + peerSegment + "/refresh/" + familyName
}

// peerRouteNotFound is the 404 of a POST under /api/v1/peers/ that is not the
// refresh route: the peer name with nothing after it, a word after the name
// other than refresh/, or the family-less /refresh. requestPath is the path
// asked, and peer the segment after /api/v1/peers/. The why names the one
// route served under that prefix, and the fix is that route for the peer
// asked, with the family family.SuggestedFamilyName offers.
func peerRouteNotFound(requestPath, peer string) *opererr.Error {
	problem := "POST " + requestPath + " is not a route"
	why := "under POST /api/v1/peers/ this server serves only /api/v1/peers/{name}/refresh/{family}, which sends a ROUTE-REFRESH for one address family"
	suggested, ok := family.SuggestedFamilyName(family.RegisteredFamilyNames())
	if !ok {
		return opererr.New(problem, why+", and this build registers no address family", fixNoBGP)
	}
	return opererr.New(problem, why, refreshRoute(peer, suggested))
}

// configSessionsPrefix is the path every per-session config route starts
// with; the session id is the segment after it.
const configSessionsPrefix = "/api/v1/config/sessions/"

// configSessionRouteNotFound is the 404 of a GET or a POST under
// /api/v1/config/sessions/ whose path does not end in the one action that
// method serves there: /diff for GET, /commit for POST. purpose says what
// that action does. The fix is the served route for the session id the path
// names first, or the {id} placeholder of the published route when that
// segment is no session id (empty, or holding whitespace).
func configSessionRouteNotFound(method, requestPath, action, purpose string) *opererr.Error {
	id, _, _ := strings.Cut(strings.TrimPrefix(requestPath, configSessionsPrefix), "/")
	idSegment := "{id}"
	if validateSessionID(id) == nil {
		idSegment = url.PathEscape(id)
	}
	return opererr.New(
		method+" "+requestPath+" is not a route",
		"under "+method+" "+configSessionsPrefix+" this server serves only "+configSessionsPrefix+"{id}/"+action+", which "+purpose,
		method+" "+configSessionsPrefix+idSegment+"/"+action)
}

func (s *RESTServer) handleRIB(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/rib/")
	if path == "" {
		writeError(w, http.StatusBadRequest, "address family required")
		return
	}
	// Canonical line: `| limit` operations precede the view (`| sent-received`
	// preserves the documented routes-received-and-sent answer; `| best`
	// selects best paths).
	family := path
	view := " | sent-received"
	if trimmed, isBest := strings.CutSuffix(path, "/best"); isBest {
		family = trimmed
		view = " | best"
	}
	if err := validatePathSegment("family", family); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var tb textbuf.Buffer
	tb.Str("show rib | limit protocol bgp | limit family ")
	command.WriteInvocationValue(&tb, family)
	tb.Str(view)
	result, execErr := s.engine.Execute(r.Context(), &api.ExecuteRequest{Caller: s.callerIdentity(r), Command: tb.String()})
	if errors.Is(execErr, api.ErrUnauthorized) {
		writeError(w, http.StatusForbidden, result.Error)
		return
	}
	writeExecResult(w, result)
}

func (s *RESTServer) handleConfigRunning(w http.ResponseWriter, r *http.Request) {
	result, execErr := s.engine.Execute(r.Context(), &api.ExecuteRequest{Caller: s.callerIdentity(r), Command: "show config running"})
	if errors.Is(execErr, api.ErrUnauthorized) {
		writeError(w, http.StatusForbidden, result.Error)
		return
	}
	writeExecResult(w, result)
}

func (s *RESTServer) handleConfigEnter(w http.ResponseWriter, r *http.Request) {
	if s.sessions == nil {
		writeError(w, http.StatusServiceUnavailable, "config sessions not available")
		return
	}
	caller := s.callerIdentity(r)
	if !s.requireWriteAccess(w, caller, plugin.ConfigAuthEdit) {
		return
	}
	id, err := s.sessions.Enter(caller.Username)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"session-id": id})
}

func (s *RESTServer) handleConfigSet(w http.ResponseWriter, r *http.Request) {
	if s.sessions == nil {
		writeError(w, http.StatusServiceUnavailable, "config sessions not available")
		return
	}
	id := strings.TrimPrefix(r.URL.Path, configSessionsPrefix)
	if err := validateSessionID(id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var req struct {
		Path  json.RawMessage `json:"path"`
		Value string          `json:"value"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	caller := s.callerIdentity(r)
	if !s.requireWriteAccess(w, caller, plugin.ConfigAuthSet) {
		return
	}
	pathWords, pathErr := parseRESTConfigPath(req.Path, req.Value)
	if pathErr != nil {
		writeError(w, http.StatusBadRequest, pathErr.Error())
		return
	}
	username := caller.Username
	if err := s.sessions.SetSegments(username, id, pathWords, req.Value); err != nil {
		writeSessionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{fieldStatus: "ok"})
}

// exampleRESTConfigSetBody is the example word-list payload shown in REST
// config-session path refusals.
const exampleRESTConfigSetBody = `{"path":["bgp","router-id"],"value":"10.0.0.1"}`

// parseRESTConfigPath parses the JSON path field of a PUT config session body.
// A JSON string is refused with the word-list form in the fix. Empty words are
// refused so every word names one level or list key.
func parseRESTConfigPath(raw json.RawMessage, value string) ([]string, error) {
	trimmed := strings.TrimLeftFunc(string(raw), unicode.IsSpace)
	if trimmed == "" {
		return nil, opererr.New(
			"path is required",
			"a path is a list of words naming each configuration level and list key",
			exampleRESTConfigSetBody,
		)
	}
	if trimmed == "null" {
		return nil, opererr.New(
			"path is required",
			"a path is a list of words naming each configuration level and list key",
			exampleRESTConfigSetBody,
		)
	}
	if trimmed[0] == '"' {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return nil, fmt.Errorf("decode path: %w", err)
		}
		return nil, dottedRESTPathError(text, value)
	}
	var words []string
	if err := json.Unmarshal(raw, &words); err != nil {
		return nil, opererr.New(
			"path must be a JSON array of strings",
			"a path is a list of words, because a key such as 192.0.2.53 holds dots",
			exampleRESTConfigSetBody,
		)
	}
	if len(words) == 0 {
		return nil, opererr.New(
			"path must not be empty",
			"a path is a list of words naming each configuration level and list key",
			exampleRESTConfigSetBody,
		)
	}
	if slices.Contains(words, "") {
		return nil, opererr.New(
			"path contains an empty word",
			"a path is a list of words naming each level and list key, so no word may be empty",
			"remove the empty word from the path list",
		)
	}
	return words, nil
}

// dottedRESTPathError builds the refusal when a REST PUT body sends path as a
// single JSON string instead of a JSON array of words.
func dottedRESTPathError(raw, value string) *opererr.Error {
	fixBody := struct {
		Path  []string `json:"path"`
		Value string   `json:"value"`
	}{
		Path:  strings.Split(raw, "."),
		Value: value,
	}
	fix := exampleRESTConfigSetBody
	if encoded, err := json.Marshal(fixBody); err == nil {
		fix = string(encoded)
	}
	return opererr.New(
		"path "+strconv.Quote(raw)+" is one text",
		"a path is a list of words, because a key such as 192.0.2.53 holds dots",
		fix,
	)
}

func (s *RESTServer) handleConfigDeleteOrDiscard(w http.ResponseWriter, r *http.Request) {
	if s.sessions == nil {
		writeError(w, http.StatusServiceUnavailable, "config sessions not available")
		return
	}
	// Split the raw escaped path before percent-decoding each word so %2F
	// inside a list key stays inside that word.
	rawPath := strings.TrimPrefix(r.URL.EscapedPath(), configSessionsPrefix)
	rawID, rawRest, hasPath := strings.Cut(rawPath, "/")
	id, idErr := url.PathUnescape(rawID)
	if idErr != nil {
		writeError(w, http.StatusBadRequest, opererr.New(
			"invalid session ID: "+strconv.Quote(rawID),
			"the session ID in the URL path could not be percent-decoded",
			"pass the exact session-id returned by POST /api/v1/config/sessions",
		).Error())
		return
	}
	if err := validateSessionID(id); err != nil {
		writeError(w, http.StatusBadRequest, opererr.New(
			err.Error(),
			"a config session request requires a valid session ID",
			"pass the exact session-id returned by POST /api/v1/config/sessions",
		).Error())
		return
	}
	caller := s.callerIdentity(r)
	discardRequest := !hasPath // safe: validateSessionID(id) rejected the empty-id case above; trailing "/" reaches delete and is refused below
	authCommand := plugin.ConfigAuthDelete
	if discardRequest {
		authCommand = plugin.ConfigAuthDiscard
	}
	if !s.requireWriteAccess(w, caller, authCommand) {
		return
	}
	username := caller.Username
	if discardRequest {
		detail, _ := s.sessions.Diff(fromRESTConfigDiffRequest(username, id))
		if err := s.sessions.Discard(fromRESTConfigDiscardRequest(username, id)); err != nil {
			writeSessionError(w, err)
			return
		}
		s.recordAudit(audit.Entry{
			Actor:      username,
			RemoteAddr: caller.RemoteAddr,
			Surface:    audit.REST,
			Action:     audit.ActionConfigDiscard,
			Detail:     detail,
			Outcome:    audit.OutcomeSuccess,
		})
		writeJSON(w, http.StatusOK, map[string]string{fieldStatus: "discarded"})
		return
	}
	words, pathErr := decodeRESTDeletePath(id, rawRest)
	if pathErr != nil {
		writeError(w, http.StatusBadRequest, pathErr.Error())
		return
	}
	if err := s.sessions.DeleteSegments(username, id, words); err != nil {
		writeSessionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{fieldStatus: "ok"})
}

// decodeRESTDeletePath splits the escaped delete path into words before
// percent-decoding each word, refusing empty words (including a trailing slash)
// and a single dotted word.
func decodeRESTDeletePath(sessionID, rawRest string) ([]string, *opererr.Error) {
	rawWords := strings.Split(rawRest, "/")
	words := make([]string, len(rawWords))
	for i, raw := range rawWords {
		decoded, err := url.PathUnescape(raw)
		if err != nil {
			return nil, opererr.New(
				"path word "+strconv.Quote(raw)+" has invalid percent-encoding",
				"each URL segment of a delete path is percent-decoded on its own, with reserved characters such as / encoded as %2F",
				"DELETE "+configSessionsPrefix+sessionID+"/<path>",
			)
		}
		if decoded == "" {
			return nil, opererr.New(
				"delete path contains an empty word",
				"each URL segment names one configuration level or list key, so empty or trailing segments are refused",
				"DELETE "+configSessionsPrefix+sessionID+"/<path>",
			)
		}
		words[i] = decoded
	}
	if len(words) == 1 && strings.Contains(words[0], ".") {
		return nil, opererr.New(
			"path "+strconv.Quote(words[0])+" is one text",
			"a path is a list of words separated by slashes, because a key such as 192.0.2.53 holds dots",
			"DELETE "+configSessionsPrefix+sessionID+"/"+strings.ReplaceAll(words[0], ".", "/"),
		)
	}
	return words, nil
}

func (s *RESTServer) handleConfigDiff(w http.ResponseWriter, r *http.Request) {
	if s.sessions == nil {
		writeError(w, http.StatusServiceUnavailable, "config sessions not available")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, configSessionsPrefix)
	id, hasDiff := strings.CutSuffix(path, "/diff")
	if id == "" || !hasDiff {
		writeError(w, http.StatusNotFound, configSessionRouteNotFound(http.MethodGet, r.URL.Path, "diff",
			"shows the changes a config session holds that are not committed yet").Error())
		return
	}
	if err := validateSessionID(id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	diff, err := s.sessions.Diff(fromRESTConfigDiffRequest(s.callerIdentity(r).Username, id))
	if err != nil {
		writeSessionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"diff": diff})
}

func (s *RESTServer) handleConfigCommit(w http.ResponseWriter, r *http.Request) {
	if s.sessions == nil {
		writeError(w, http.StatusServiceUnavailable, "config sessions not available")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, configSessionsPrefix)
	if id, hasVerify := strings.CutSuffix(path, "/verify"); hasVerify {
		s.handleConfigVerify(w, r, id)
		return
	}
	id, hasCommit := strings.CutSuffix(path, "/commit")
	if id == "" || !hasCommit {
		writeError(w, http.StatusNotFound, configSessionRouteNotFound(http.MethodPost, r.URL.Path, "commit",
			"applies the changes a config session holds").Error())
		return
	}
	if err := validateSessionID(id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	caller := s.callerIdentity(r)
	if !s.requireWriteAccess(w, caller, plugin.ConfigAuthCommit) {
		return
	}
	var body struct {
		Confirmed bool `json:"confirmed"`
		Force     bool `json:"force"`
	}
	if err := readOptionalJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.Confirmed {
		writeError(w, http.StatusBadRequest, opererr.New(
			"confirmed commit is not supported over REST",
			"REST config sessions do not open an automatic rollback window; setting confirmed=true without rollback could lock out management access",
			"run 'commit confirmed <seconds>' over SSH or the web editor, or pass force=true for non-lockout risk warnings",
		).Error())
		return
	}
	detail, _ := s.sessions.Diff(fromRESTConfigDiffRequest(caller.Username, id))
	commitReq := fromRESTConfigCommitRequest(caller.Username, id)
	commitReq.Origin = sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceREST, r.RemoteAddr, false, false).
		WithLocalAddr(sourceaccess.HTTPLocalAddr(r.Context())).
		WithNetworkInstance(sourceaccess.HTTPNetworkInstance(r.Context())).
		WithForce(body.Force)
	if err := s.sessions.Commit(commitReq); err != nil {
		writeSessionError(w, err)
		return
	}
	s.recordAudit(audit.Entry{
		Actor:      caller.Username,
		RemoteAddr: caller.RemoteAddr,
		Surface:    audit.REST,
		Action:     audit.ActionConfigCommit,
		Detail:     detail,
		Outcome:    audit.OutcomeSuccess,
	})
	writeJSON(w, http.StatusOK, map[string]string{fieldStatus: "committed"})
}

func (s *RESTServer) handleConfigVerify(w http.ResponseWriter, r *http.Request, id string) {
	if id == "" {
		writeError(w, http.StatusNotFound, configSessionRouteNotFound(http.MethodPost, r.URL.Path, "verify",
			"verifies the changes a config session holds without applying them").Error())
		return
	}
	if err := validateSessionID(id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	caller := s.callerIdentity(r)
	if !s.requireWriteAccess(w, caller, plugin.ConfigAuthCommit) {
		return
	}
	verifyReq := fromRESTConfigVerifyRequest(caller.Username, id)
	verifyReq.Origin = sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceREST, r.RemoteAddr, false, false).
		WithLocalAddr(sourceaccess.HTTPLocalAddr(r.Context())).
		WithNetworkInstance(sourceaccess.HTTPNetworkInstance(r.Context()))
	res, err := s.sessions.Verify(verifyReq)
	if err != nil {
		writeSessionError(w, err)
		return
	}
	warnings := res.Warnings
	if warnings == nil {
		warnings = []rpc.VerifyWarning{}
	}
	writeJSON(w, http.StatusOK, struct {
		Valid    bool                `json:"valid"`
		Warnings []rpc.VerifyWarning `json:"warnings"`
	}{
		Valid:    res.Valid,
		Warnings: warnings,
	})
}

func readOptionalJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBody+1))
	if err != nil {
		return fmt.Errorf("read body: %w", err)
	}
	if len(data) > maxRequestBody {
		return fmt.Errorf("request body exceeds %d bytes", maxRequestBody)
	}
	if strings.TrimSpace(string(data)) == "" {
		return nil
	}
	return json.Unmarshal(data, dst)
}

func (s *RESTServer) recordAudit(entry audit.Entry) {
	if s.auditRecorder == nil {
		return
	}
	if err := s.auditRecorder.Record(entry); err != nil {
		logger.Warn("REST audit record failed", "code", "doctor-audit-record-failed", "action", entry.Action, "actor", entry.Actor, "error", err)
	}
}

func (s *RESTServer) recordAuthFailure(r *http.Request, actor string) {
	s.recordAudit(audit.Entry{
		Actor:      actor,
		RemoteAddr: r.RemoteAddr,
		Surface:    audit.REST,
		Action:     audit.ActionAuthFail,
		Outcome:    audit.OutcomeDenied,
	})
}

// attemptedBearerUser answers the username a failed request offered in its
// `Bearer <username>:<secret>` Authorization header, for the actor of the
// auth-fail audit row. It answers "" when the header offers no username (no
// Bearer scheme, or no `:` separator, as in the shared-token form): the empty
// actor, omitted from the row's JSON, records that no user was named. It
// cannot be mistaken for an account, because the API authenticator
// (buildAPIAuthentication in cmd/ze/hub) refuses an empty username.
func attemptedBearerUser(header string) string {
	raw, ok := strings.CutPrefix(header, "Bearer ")
	// refuse-by-default: guards RESTServer.recordAuthFailure -- an empty actor is the audit row's "no username offered", omitted from its JSON
	if !ok {
		return ""
	}
	username, _, ok := strings.Cut(raw, ":")
	// refuse-by-default: guards RESTServer.recordAuthFailure -- an empty actor is the audit row's "no username offered", omitted from its JSON
	if !ok {
		return ""
	}
	return username
}

// configConflictResponse is the HTTP 409 Conflict JSON body for stale API
// config session commit refusals.
type configConflictResponse struct {
	Status    string                   `json:"status"`
	Error     string                   `json:"error"`
	Conflicts []api.ConfigConflictItem `json:"conflicts"`
}

// refusalWithOwnFix answers text as an operator error when its last line is
// already a fix. A config validation refusal lists each failure indented under
// its heading, with the failure's own fix as an indented "  fix: set ..."
// line, so the final fix line loses its indentation and becomes the refusal's
// fix; every other byte, the earlier failures and their fixes included, is
// kept. Text whose last line is not a fix answers false.
func refusalWithOwnFix(text string) (*opererr.Error, bool) {
	cut := strings.LastIndexByte(text, '\n')
	if cut < 0 {
		return nil, false
	}
	last := strings.TrimLeft(text[cut+1:], " \t")
	if !strings.HasPrefix(last, "fix: ") {
		return nil, false
	}
	refusal, incomplete := opererr.FromRendered(text[:cut+1] + last)
	return refusal, incomplete == nil
}

// writeSessionError writes an HTTP error for config session errors.
// ConfigConflictError becomes 409 Conflict, ErrSessionForbidden becomes 403,
// and other errors become 400.
func writeSessionError(w http.ResponseWriter, err error) {
	if conflictErr, ok := errors.AsType[*api.ConfigConflictError](err); ok {
		writeJSON(w, http.StatusConflict, configConflictResponse{
			Status: api.StatusError,
			Error: opererr.New(
				conflictErr.Problem(),
				"the committed configuration changed since this REST session started, so applying the session delta would overwrite another commit",
				"discard this session (DELETE /api/v1/config/sessions/{id}), read GET /api/v1/config/running, open a new session (POST /api/v1/config/sessions), and reapply your change",
			).Error(),
			Conflicts: conflictErr.Items(),
		})
		return
	}
	if errors.Is(err, api.ErrSessionForbidden) {
		if refusal, carriesFix := refusalWithOwnFix(err.Error()); carriesFix {
			writeError(w, http.StatusForbidden, refusal.Error())
			return
		}
		writeError(w, http.StatusForbidden, opererr.New(
			err.Error(),
			"the caller does not own or cannot access this configuration session",
			"ze show sessions",
		).Error())
		return
	}
	if refusal, carriesFix := refusalWithOwnFix(err.Error()); carriesFix {
		writeError(w, http.StatusBadRequest, refusal.Error())
		return
	}
	writeError(w, http.StatusBadRequest, opererr.New(
		err.Error(),
		"the configuration session request could not be completed",
		"ze show sessions",
	).Error())
}

func (s *RESTServer) handleStream(w http.ResponseWriter, r *http.Request) {
	command := r.URL.Query().Get("command")
	if command == "" {
		writeError(w, http.StatusBadRequest, "command query parameter required")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming not supported")
		return
	}
	ch, cancel, err := s.engine.Stream(r.Context(), fromRESTStreamRequest(s.callerIdentity(r), command))
	if errors.Is(err, api.ErrUnauthorized) {
		writeError(w, http.StatusForbidden, "unauthorized")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	defer cancel()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	if s.corsOrigin != "" {
		w.Header().Set("Access-Control-Allow-Origin", s.corsOrigin)
	}
	flusher.Flush()

	for {
		select {
		case event, ok := <-ch:
			if !ok {
				return
			}
			if _, fErr := fmt.Fprintf(w, "data: %s\n\n", event); fErr != nil { //nolint:errcheck // output
				return
			}
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

func (s *RESTServer) handleOpenAPI(w http.ResponseWriter, _ *http.Request) {
	if s.corsOrigin != "" {
		w.Header().Set("Access-Control-Allow-Origin", s.corsOrigin)
	}
	w.Header().Set("Content-Type", "application/json")
	if _, err := w.Write(s.openAPI()); err != nil {
		return
	}
}

func (s *RESTServer) handleDocs(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if _, err := fmt.Fprint(w, docsHTML); err != nil {
		return
	}
}

func (s *RESTServer) handleSwaggerCSS(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	if _, err := w.Write(swaggerUICSS); err != nil {
		return
	}
}

func (s *RESTServer) handleSwaggerJS(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	if _, err := w.Write(swaggerUIBundle); err != nil {
		return
	}
}

// licenceHandler serves one of swagger-ui's licence files as plain text. The
// files are static and versioned with the assets they cover, so they cache as
// the assets do.
func licenceHandler(content []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		if _, err := w.Write(content); err != nil {
			return
		}
	}
}

func (s *RESTServer) handlePreflight(w http.ResponseWriter, _ *http.Request) {
	if s.corsOrigin == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", s.corsOrigin)
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
	w.Header().Set("Access-Control-Max-Age", "86400")
	w.WriteHeader(http.StatusNoContent)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "encode error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if _, writeErr := w.Write(data); writeErr != nil {
		return
	}
}

// writeExecResult completes the command response only after its JSON payload
// has been written and flushed to the HTTP transport.
func writeExecResult(w http.ResponseWriter, result *api.ExecResult) {
	writeJSON(w, http.StatusOK, result)
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	if result != nil {
		result.TransportComplete()
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	resp := api.ExecResult{Status: api.StatusError, Error: msg}
	data, _ := json.Marshal(resp)
	if _, writeErr := w.Write(data); writeErr != nil {
		return
	}
}

// validateSessionID checks that a session ID looks like a hex string.
// Session IDs are 16-char hex strings from generateSessionID.
func validateSessionID(id string) error {
	if id == "" {
		return errSessionIdRequired
	}
	if strings.ContainsAny(id, "/ \t\n\r") {
		return fmt.Errorf("invalid session ID: %q", id)
	}
	return nil
}

// validatePathSegment rejects values containing whitespace, newlines, or tabs.
// URL path segments that become dispatcher command tokens must not contain
// spaces -- the dispatcher tokenizes by whitespace, so embedded spaces would
// split a single value into multiple tokens and corrupt the command.
// pathSegmentWhitespace is the whitespace no path segment naming a peer or a
// family may hold.
const pathSegmentWhitespace = " \t\n\r"

func validatePathSegment(field, value string) error {
	if strings.ContainsAny(value, pathSegmentWhitespace) {
		return fmt.Errorf("%s must not contain whitespace: %q", field, value)
	}
	return nil
}

func readJSON(r *http.Request, v any) error {
	body := http.MaxBytesReader(nil, r.Body, maxRequestBody)
	data, err := io.ReadAll(body)
	if err != nil {
		return fmt.Errorf("read body: %w", err)
	}
	return json.Unmarshal(data, v)
}

// docsHTML is a Swagger UI page that loads vendored assets and the OpenAPI spec.
// Assets served from /api/v1/docs/{swagger-ui.css,swagger-ui-bundle.js} to keep
// the daemon self-contained (no external CDN).
const docsHTML = `<!DOCTYPE html>
<html>
<head>
  <title>Ze API</title>
  <link rel="stylesheet" type="text/css" href="/api/v1/docs/swagger-ui.css" />
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="/api/v1/docs/swagger-ui-bundle.js"></script>
  <script>
    SwaggerUIBundle({url: "/api/v1/openapi.json", dom_id: "#swagger-ui"});
  </script>
</body>
</html>`
