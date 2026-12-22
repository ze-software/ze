// Design: docs/architecture/api/process-protocol.md -- Peer readiness
// Overview: server.go -- filterRegistration and runningFilterProcessIn, which resolve a filter reference
// Related: startup.go -- onRegistration, which records what a plugin declared
// Related: restart.go -- releasePluginRegistrationsWithOpenPolicy, which forgets an ad-hoc session

package server

import (
	"context"
	"errors"
	"slices"
	"sync"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// filterDeclarationRecord keeps the filters each plugin declared at its latest
// Stage 1, under the prefix a chain reference names it by. It outlives the
// process: while a plugin is stopped or restarting nothing else says whether
// the peers of its filters wait. A name is replaced by the plugin's next
// Stage 1 and holds one entry, so the configured names bound it; an ad-hoc
// session, whose name is never used again, is forgotten when it ends. Its zero
// value is empty and ready. Safe for concurrent use.
type filterDeclarationRecord struct {
	mu      sync.RWMutex
	filters map[string][]plugin.FilterRegistration
}

// record keeps filters as what prefix last declared. The caller MUST NOT
// change the slice afterwards.
func (r *filterDeclarationRecord) record(prefix string, filters []plugin.FilterRegistration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(filters) == 0 {
		delete(r.filters, prefix)
		return
	}
	if r.filters == nil {
		r.filters = make(map[string][]plugin.FilterRegistration)
	}
	r.filters[prefix] = filters
}

// forget drops what prefix declared.
func (r *filterDeclarationRecord) forget(prefix string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.filters, prefix)
}

// find answers the declaration that serves filterName, nil when prefix
// declared none.
func (r *filterDeclarationRecord) find(prefix, filterName string) *plugin.FilterRegistration {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return findFilterRegistration(r.filters[prefix], filterName)
}

// filterReferencePrefix answers the prefix a chain reference names proc by:
// its compiled registration, or its endpoint name for a foreign external
// program (filterProcessIn).
func filterReferencePrefix(proc *process.Process) string {
	if name := proc.RegistrationName(); name != "" {
		return name
	}
	return proc.Name()
}

// FilterPeersWait answers whether the declaration serving filterName holds
// back the peers that import through it (rpc.FilterDecl.PeersWait). It reads
// the running plugin, then what the plugin declared before it stopped, then
// what a compiled-in plugin registered. declared is false when none of the
// three knows the filter: the caller MUST then treat the peer as waiting,
// because nothing says it need not.
func (s *Server) FilterPeersWait(pluginName, filterName string) (peersWait, declared bool) {
	if f := s.filterRegistration(pluginName, filterName); f != nil {
		return f.PeersWait, true
	}
	if f := s.filterDeclarations.find(pluginName, filterName); f != nil {
		return f.PeersWait, true
	}
	return compiledFilterPeersWait(pluginName, filterName)
}

// PluginPeersWait answers whether any filter of pluginName holds its peers back,
// for a caller that cannot name the filter yet. It reads what the plugin
// declared at its latest Stage 1 and what a compiled-in plugin registered.
// declared is false when neither names a filter of the plugin: the caller MUST
// then treat the peer as waiting, as for FilterPeersWait, which it MUST ask once
// it can name the filter.
func (s *Server) PluginPeersWait(pluginName string) (peersWait, declared bool) {
	peersWait, declared = s.filterDeclarations.anyPeersWait(pluginName)
	if reg := registry.LookupWithoutYANG(pluginName); reg != nil {
		declared = declared || len(reg.Filters) > 0
		peersWait = peersWait || slices.ContainsFunc(reg.Filters, func(f rpc.FilterDecl) bool { return f.PeersWait })
	}
	return peersWait, declared
}

// anyPeersWait reports whether prefix declared a filter that holds its peers
// back, and whether it declared any filter.
func (r *filterDeclarationRecord) anyPeersWait(prefix string) (peersWait, declared bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	filters := r.filters[prefix]
	return slices.ContainsFunc(filters, func(f plugin.FilterRegistration) bool { return f.PeersWait }), len(filters) > 0
}

// compiledFilterPeersWait answers FilterPeersWait from the registration of a
// compiled-in plugin that never reached Stage 1.
func compiledFilterPeersWait(pluginName, filterName string) (peersWait, declared bool) {
	reg := registry.LookupWithoutYANG(pluginName)
	if reg == nil {
		return false, false
	}
	compiled, err := registry.CompileFilterDeclarations(pluginName, reg.Filters)
	// refuse-by-default: guards FilterPeersWait -- a registration that does not compile serves no filter, and declared=false makes the peer wait
	if err != nil {
		return false, false
	}
	serving, found := registry.FindDeclaredFilter(compiled, filterName)
	if !found {
		return false, false
	}
	// CompileFilterDeclarations answers one entry per declaration, in order.
	at := slices.IndexFunc(compiled, func(d registry.DeclaredFilter) bool {
		return d.Name == serving.Name && d.PatternText == serving.PatternText
	})
	return reg.Filters[at].PeersWait, true
}

// CallPeerReady asks one plugin whether a peer may start, on the transport the
// plugin runs on. pluginName is the prefix of the chain reference. The answer
// has passed rpc.PeerReadyOutput.Check. Every other outcome is a failure whose
// problem says why there is no answer and whose fix is the command to run: no
// running plugin, no connection, no answer within rpc.PeerReadyTimeout, an
// error, and an answer that is not one. The caller MUST make the peer wait on
// any failure. It blocks for up to rpc.PeerReadyTimeout, so the caller MUST NOT
// hold a lock.
func (s *Server) CallPeerReady(ctx context.Context, pluginName string, input *rpc.PeerReadyInput) (*rpc.PeerReadyOutput, *opererr.Error) {
	pm := s.procManager.Load()
	if pm == nil {
		return nil, peerReadyFailure(pluginName, "is not running", nil)
	}
	proc, err := runningFilterProcessIn(pm, pluginName)
	if errors.Is(err, errNoFilterProcess) {
		// The restart command names the block, which an alias tells apart from the prefix.
		if stopped, stoppedErr := filterProcessIn(pm, pluginName); stoppedErr == nil {
			return nil, peerReadyFailure(stopped.Name(), "is not running", nil)
		}
		return nil, peerReadyFailure(pluginName, "is not running", nil)
	}
	if err != nil {
		return nil, peerReadyFailure(pluginName, "cannot be asked about this peer", err)
	}
	conn := proc.Conn()
	if conn == nil {
		return nil, peerReadyFailure(proc.Name(), "has no connection to Ze", nil)
	}

	callCtx, cancel := context.WithTimeout(ctx, rpc.PeerReadyTimeout)
	defer cancel()
	out, err := conn.SendPeerReady(callCtx, input)
	if errors.Is(err, context.DeadlineExceeded) {
		return nil, peerReadyFailure(proc.Name(), "did not answer in time whether this peer may start", nil)
	}
	if err != nil {
		return nil, peerReadyFailure(proc.Name(), "could not say whether this peer may start", err)
	}
	if err := out.Check(input); err != nil {
		return nil, peerReadyFailure(proc.Name(), "gave no usable answer about this peer", err)
	}
	return out, nil
}

// peerReadyCauseLenMax bounds the plugin's own error text in a failure, in
// bytes: a plugin writes it, and it reaches an operator's terminal.
const peerReadyCauseLenMax = 256

// peerReadyFailure is the operator error of a question that got no answer. The
// problem holds the cause quoted, so a control character a plugin wrote cannot
// reach the terminal.
func peerReadyFailure(endpoint, what string, cause error) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("filter plugin ").Str(endpoint).Byte(' ').Str(what)
	if cause != nil {
		text := cause.Error()
		problem.Str(": ").Quoted(text[:min(len(text), peerReadyCauseLenMax)])
	}
	return opererr.New(problem.String(),
		"a peer this plugin filters starts only once the plugin says it has the data to judge its routes",
		pluginRestartFix(endpoint))
}
