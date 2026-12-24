// Design: docs/architecture/api/process-protocol.md -- an OPEN validator that starts while sessions are up is given their OPENs.
// Related: register_process_replacement.go -- processReplaced, which repeats the OPENs before it attaches the sessions.
// Related: session_open_validation.go -- the first request, which a session's OPEN makes.
// RFC: standards/rfc/short/rfc9234.md -- the Role a peer states in its OPEN only
package reactor

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// askedOpen is one request to validate a session's OPEN: the pair the plugins
// were given, and the forward generation they were given it with. It never
// changes once a session holds it.
type askedOpen struct {
	generation    uint64
	local, remote *message.Open
}

// setAskedOpen stores the request the plugins are about to be given for s, or
// nil when they refused it. The caller MUST NOT hold s.mu.
func (s *Session) setAskedOpen(asked *askedOpen) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.askedOpen = asked
}

// openRepeatMax is the longest that repeatOpens spends on all sessions.
const openRepeatMax = 30 * time.Second

// openRepeatWait answers how long the OPENs of all sessions may take together:
// openRepeatMax, and half of what ctx has left at now, so that the attach which
// follows has the other half.
func openRepeatWait(ctx context.Context, now time.Time) time.Duration {
	if deadline, ok := ctx.Deadline(); ok {
		return min(openRepeatMax, deadline.Sub(now)/2)
	}
	return openRepeatMax
}

// repeatOpens gives proc, which validates OPENs and started while sessions were
// up, the OPEN pair of each of them. A peer sends its OPEN once, so nothing else
// can tell proc what it said. proc's filters answer no route before the caller
// calls proc.AdmitOpenPolicy.
//
// A refusal is reported and ends no session: the session is up, and a plugin
// that starts is not a reason to lose it. No answer is an error, which fails the
// start of proc. The caller MUST hold neither r.mu nor a peer's mu.
func (r *Reactor) repeatOpens(ctx context.Context, proc *process.Process) error {
	if !proc.OpenPolicyHeld() {
		return nil
	}
	r.mu.RLock()
	peers := slices.Collect(maps.Values(r.peers))
	r.mu.RUnlock()

	ctx, cancel := context.WithTimeout(ctx, openRepeatWait(ctx, r.clock.Now()))
	defer cancel()
	for _, peer := range peers {
		open, ok := peer.validatedOpen()
		if !ok {
			continue
		}
		answer, err := bgpserver.RepeatValidateOpen(ctx, proc, open)
		if err != nil {
			return fmt.Errorf("plugin %s was not told the OPENs of the running sessions: %w", proc.Name(), err)
		}
		if !answer.Accept {
			peer.reportRepeatedOpenRefused(proc.Name(), answer)
		}
	}
	return nil
}

// validatedOpen returns the OPEN pair of the peer's running session under the
// generation the plugins were first given it with. It answers false when no
// session runs, when the plugins refused its OPEN, or when they were not asked
// yet. In the last case the request that comes reads the running processes after
// this answer, and a process is running before repeatOpens is called for it, so
// that request reaches it. A pair whose first request still waits for an answer
// is returned too: a process can be given one OPEN by both requests.
func (p *Peer) validatedOpen() (bgpserver.RepeatedOpen, bool) {
	p.mu.RLock()
	session := p.session
	peerID, group := openPeerID(p.settings), p.settings.GroupName
	p.mu.RUnlock()
	if session == nil {
		return bgpserver.RepeatedOpen{}, false
	}
	if session.State() == fsm.StateIdle {
		return bgpserver.RepeatedOpen{}, false
	}
	session.mu.RLock()
	asked := session.askedOpen
	session.mu.RUnlock()
	if asked == nil {
		return bgpserver.RepeatedOpen{}, false
	}
	return bgpserver.RepeatedOpen{
		Peer:       peerID,
		Group:      group,
		Generation: asked.generation,
		Local:      asked.local,
		Remote:     asked.remote,
	}, true
}

// reportRepeatedOpenRefused tells the operator that a plugin which started while
// the session was up refuses its OPEN. The session stays up.
func (p *Peer) reportRepeatedOpenRefused(plugin string, answer *rpc.ValidateOpenOutput) {
	fix := peerShowFix(p.addrString)
	report.RaiseErrorFixOnce(reportSourceBGP, bgpserver.CodeDoctorBGPRepeatedOpenRefused,
		fitSendRefusalSubject(p.addrString+" "+plugin),
		report.FitMessage("Plugin "+plugin+" started while the session of peer "+p.addrString+" was up, and refuses its OPEN: "+answer.Reason+
			". The session stays up, but the peer's next session will be refused. Correct the configuration of the peer that the plugin checks"),
		fix, time.Minute)
	peerLogger().Warn("a plugin that started while the session was up refuses its OPEN: the session stays up, the next one will be refused",
		"code", bgpserver.CodeDoctorBGPRepeatedOpenRefused, "fix", fix,
		"plugin", plugin, "peer", p.addrString, "reason", answer.Reason)
}
