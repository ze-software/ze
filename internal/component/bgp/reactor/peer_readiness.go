// Design: docs/architecture/behavior/peer-lifecycle.md -- the wait for an import filter's data
// Overview: peer.go -- Peer struct, accessors, lifecycle API
// Related: peer_run.go -- the run loop asks before each start
// Related: session_filter_wait.go -- the connection that holds its OPEN meanwhile
// Related: peer_admin.go -- the administrative hold, which ends the wait
// Related: reactor_filter_events.go -- wakeReadiness, which the plugin's notice calls
// Related: doctor_live.go -- livePeerFindings, which reports filterWaitFinding
// Related: reactor_metrics.go -- bindPeerGauges, which owns the gauge of the wait
// Related: ../server/peer_ready.go -- PeerReady, which asks the plugins

package reactor

import (
	"context"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// filterDataAskInterval is how long a waiting peer goes without asking again
// when no plugin sent a notice. It covers a plugin that restarted, and a notice
// that was never sent.
const filterDataAskInterval = 10 * time.Second

// filterWaitReportAfter is how long a peer waits before show doctor reports it.
// A shorter wait is normal at a first start, when the lists are being fetched.
const filterWaitReportAfter = time.Minute

// filterHeld is the wait show doctor reports: when a plugin first held the peer
// back, and what it last said. The zero value means that none does. It outlives
// Peer.filterWait, which ends with each connection: a member of a listen range
// waits at most 30 seconds on one, and is still waiting when it connects again.
type filterHeld struct {
	since  time.Time
	reason string
	fix    string
	// remoteAS is the AS number the OPEN of the connection that waited gave, 0
	// when none did.
	remoteAS uint32
}

// retryEnd says what ended the wait between two connection cycles.
type retryEnd uint8

const (
	retryUnspecified retryEnd = iota
	retryStopped              // p.ctx ended
	retryElapsed
	retryAdminChanged // Disable or Enable
	retryConnected    // the neighbor connected
	retryFilterReady  // the filters that held the peer have their data
	retryAddressLost  // no interface has the local address any more
)

// peerReadinessSource answers whether a peer may start as far as its import
// filters are concerned. PeerReady asks the plugins. The other two ask nobody:
// they read what the plugins declared. EventDispatcher is the one the reactor
// uses; a test gives its own.
type peerReadinessSource interface {
	PeerReady(ctx context.Context, question *bgpserver.PeerReadyQuestion) bgpserver.PeerReadiness
	PluginPeersWait(plugin string) (peersWait, declared bool)
	FilterPeersWait(plugin, filter string) (peersWait, declared bool)
}

// awaitFilterData asks whether p may start, and parks the run loop while the
// answer is no. mayStart is false when the peer stopped or was held
// administratively down: the caller MUST read p.stopping, p.ctx and p.adminDown
// again. waited reports that the peer was held, so its next start owes no
// backoff. A peer with no filter to ask about returns at once with its state
// unchanged.
//
// Two peers start while their filters still lack data, and their session holds
// its OPEN instead (session_filter_wait.go): one whose filters need the AS
// number its OPEN gives, and one that connected to Ze, which then takes that
// connection and dials nothing (p.inboundOnly).
//
// Only the run loop calls it, and it MUST hold no lock: the question blocks on
// the plugins.
func (p *Peer) awaitFilterData() (mayStart, waited bool) {
	p.inboundOnly = false
	for {
		if p.ctx.Err() != nil {
			p.setFilterWait("")
			return false, waited
		}
		if p.adminDown.Load() {
			p.setFilterWait("")
			return false, waited
		}
		verdict, answered := p.askFilterData(p.ctx, 0)
		if !answered {
			// The question was cut short: the peer stopped, was disabled, or
			// has a new configuration to ask about.
			continue
		}
		if verdict.Answer != rpc.PeerReadyWait {
			if waited || verdict.Answer == rpc.PeerReadyStart {
				p.setFilterWait("")
			}
			if waited {
				p.setState(PeerStateConnecting)
				peerLogger().Info("peer starts after the wait for an import filter", "peer", p.settings.Address)
			}
			return true, waited
		}
		p.reportFilterWait(&verdict, nil)
		p.setState(PeerStateIdleHold)
		waited = true
		if p.parkForFilterData() {
			p.inboundOnly = true
			return true, waited
		}
	}
}

// holdsForFilterData reports whether a new connection of p must hold its OPEN
// until the import filters have their data. dial is true for a connection Ze
// opened: the run loop asked just before, so a ready answer still stands unless
// the configuration changed. A connection the peer opened can come hours after
// that answer, and always asks. No plugin is asked here. The caller MUST NOT
// hold p.mu.
func (p *Peer) holdsForFilterData(dial bool) bool {
	p.mu.RLock()
	question, templated := p.readinessQuestionLocked(0)
	ready := p.readyToDial
	p.mu.RUnlock()
	if len(question.Filters) == 0 {
		return false
	}
	if dial && ready {
		return false
	}
	source := p.readinessSource()
	if source == nil {
		return true
	}
	return slices.ContainsFunc(question.Filters, func(f bgpserver.PeerFilter) bool {
		var peersWait, declared bool
		if templated {
			peersWait, declared = source.PluginPeersWait(f.Plugin)
		} else {
			peersWait, declared = source.FilterPeersWait(f.Plugin, f.Filter)
		}
		return peersWait || !declared
	})
}

// importTemplateLocked is the import chain the configuration gives p: for a
// peer of a listen range, the one its next OPEN resolves. The caller MUST hold
// p.mu.
func (p *Peer) importTemplateLocked() filterapi.Policy {
	if p.settings.IsDynamic {
		return p.dynImportPolicy
	}
	return p.settings.ImportPolicy
}

// openedAS is the AS number the peer's OPEN gave on this connection, 0 before it
// arrived.
func (s *Session) openedAS() uint32 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.proposal == nil {
		return 0
	}
	if s.peerOpen == nil {
		return 0
	}
	return s.proposal.judgedPeerAS(s.peerOpen)
}

// awaitSessionFilterData blocks until the import filters of p have their data,
// for a session that holds its OPEN, and reports whether they do. remoteAS is
// the AS number the peer's OPEN gave, 0 before it arrived. False means that ctx,
// which is the session's, ended.
//
// A true answer lets the session send its OPEN, and no more. A commit or the
// plugin can withdraw it, so filterRecheckWorker asks once more before the
// session is Established.
//
// The caller MUST hold no lock.
func (p *Peer) awaitSessionFilterData(ctx context.Context, session *Session, remoteAS uint32) bool {
	for {
		if ctx.Err() != nil {
			return false
		}
		if p.adminDown.Load() {
			// Disable tears the peer's session down next. Its NOTIFICATION needs
			// the connection, which the caller closes once this returns. A second
			// connection that Disable did not find yet ends here.
			p.shutDownHeldCandidate(session)
			<-ctx.Done()
			return false
		}
		// Read before the question: a notice that arrives while the plugins
		// answer then leads to one more question.
		notice := p.readinessNotice.Load()
		verdict, answered := p.askFilterData(ctx, remoteAS)
		if !answered {
			continue
		}
		if verdict.Answer == rpc.PeerReadyStart {
			p.clearSessionFilterWait(session)
			return true
		}
		p.reportFilterWait(&verdict, session)
		select {
		case <-ctx.Done():
			return false
		case <-*notice:
		case <-p.clock.After(filterDataAskInterval):
		}
	}
}

// askFilterData puts one question to the plugins of p's import chain. remoteAS
// is the AS number the peer's OPEN gave, 0 when there was none. answered is
// false when the question was interrupted, and the verdict then says nothing.
// The run loop and every connection of the peer can ask at once.
//
// The question is built and tied to the configuration it is about in one p.mu
// hold, and a configuration change ends that configuration's questions in the
// hold that writes it. So an answer that arrives after a change is dropped.
func (p *Peer) askFilterData(ctx context.Context, remoteAS uint32) (verdict bgpserver.PeerReadiness, answered bool) {
	question, templated, config := p.openReadinessQuestion(remoteAS)
	if len(question.Filters) == 0 {
		return bgpserver.PeerReadiness{Answer: rpc.PeerReadyStart}, true
	}
	if p.adminDown.Load() {
		// Disable ran after the caller read the flag, and can have found no
		// question to interrupt.
		return bgpserver.PeerReadiness{}, false
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(config, cancel)()
	verdict = p.filterVerdict(ctx, &question, templated)

	p.mu.Lock()
	defer p.mu.Unlock()
	if ctx.Err() != nil {
		return verdict, false
	}
	// Read itself, because the cancel it leads to runs on its own goroutine.
	if config.Err() != nil {
		return verdict, false
	}
	p.readyToDial = verdict.Answer == rpc.PeerReadyStart
	return verdict, true
}

// openReadinessQuestion builds the question about p, and answers with it the
// configuration it is about. The caller MUST NOT hold p.mu.
func (p *Peer) openReadinessQuestion(remoteAS uint32) (question bgpserver.PeerReadyQuestion, templated bool, config context.Context) {
	p.mu.Lock()
	defer p.mu.Unlock()
	question, templated = p.readinessQuestionLocked(remoteAS)
	return question, templated, p.readinessConfigLocked()
}

// currentReadinessConfig answers a context that lasts as long as the present
// configuration of p: a commit and a Disable end it (interruptReadinessLocked).
// The caller MUST NOT hold p.mu.
func (p *Peer) currentReadinessConfig() context.Context {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.readinessConfigLocked()
}

// readinessConfigLocked is currentReadinessConfig for a caller that MUST hold
// p.mu for writing.
func (p *Peer) readinessConfigLocked() context.Context {
	if p.readinessConfig == nil {
		p.readinessConfig, p.readinessInterrupt = context.WithCancel(context.Background())
	}
	return p.readinessConfig
}

// readinessQuestionLocked builds the question about p. remoteAS is the AS number
// its OPEN gave, 0 when there was none. templated reports that the filter names
// still hold that number as a variable, so only their plugins can be judged. The
// caller MUST hold p.mu.
//
// A chain that is neither compiled nor a template names no filter here: it runs
// none, and rejects every route.
func (p *Peer) readinessQuestionLocked(remoteAS uint32) (question bgpserver.PeerReadyQuestion, templated bool) {
	policy, askedAS := p.settings.ImportPolicy, p.settings.PeerAS
	if p.settings.IsDynamic {
		// The next OPEN decides the AS number and the chain, whatever the last
		// session resolved.
		policy, askedAS = p.dynImportPolicy, remoteAS
		if remoteAS != 0 && policy.Templated() {
			facts := p.settings.SessionFacts(remoteAS)
			facts.PeerOwner = p.sourceOwner
			facts.ConnectionID = connectionIDOf(p.session)
			policy = resolveDynamicPolicy(policy, facts, p.settings.LocalAS, p.settings.Address.String(), "import")
		}
	} else if askedAS == 0 {
		askedAS = remoteAS
	}
	question = bgpserver.PeerReadyQuestion{
		Peer:     p.settings.Name,
		Group:    p.settings.GroupName,
		Address:  p.settings.Address,
		RemoteAS: askedAS,
	}
	if policy.Library() == nil && !policy.Templated() {
		return question, false
	}
	for _, member := range policy.ExternalFilters() {
		question.Filters = append(question.Filters, bgpserver.PeerFilter{Plugin: member.Plugin, Filter: member.Filter})
	}
	return question, policy.Templated()
}

// readinessSource answers what the plugins are asked through, nil for a peer
// that belongs to no running reactor: StartWithContext sets it before any peer
// starts.
func (p *Peer) readinessSource() peerReadinessSource {
	if p.reactor == nil {
		return nil
	}
	return p.reactor.readiness
}

// filterVerdict asks the reactor's source. A template asks no plugin, because Ze
// cannot name the filter yet. The peer waits when one of its plugins declared no
// filter, and otherwise needs its AS number when one of them holds peers back.
func (p *Peer) filterVerdict(ctx context.Context, question *bgpserver.PeerReadyQuestion, templated bool) bgpserver.PeerReadiness {
	source := p.readinessSource()
	if source == nil {
		return bgpserver.PeerReadiness{
			Answer: rpc.PeerReadyWait,
			Reason: "Ze has no plugin server to ask about the import filters of this peer",
			Fix:    exampleShowDoctor,
		}
	}
	if !templated {
		return source.PeerReady(ctx, question)
	}
	verdict := bgpserver.PeerReadiness{Answer: rpc.PeerReadyStart}
	for _, f := range question.Filters {
		peersWait, declared := source.PluginPeersWait(f.Plugin)
		if !declared {
			return bgpserver.HoldForUndeclaredPlugin(f.Plugin)
		}
		if peersWait {
			verdict.Answer = rpc.PeerReadyNeedsAS
		}
	}
	return verdict
}

// filterWaitDetail is the reason-detail of a waiting peer.
func filterWaitDetail(verdict *bgpserver.PeerReadiness) string {
	reason, fix := verdict.Reason, verdict.Fix
	if verdict.Answer == rpc.PeerReadyNeedsAS {
		reason = "an import filter needs the AS number of this peer, which its OPEN message gives"
		fix = "wait for the peer to send its OPEN, or configure this neighbor as a peer with its remote AS number"
	}
	var b textbuf.Buffer
	return b.Str(reason).Str("; fix: ").Str(fix).String()
}

// reportFilterWait records why the peer waits, and logs it when it is news.
// session is the connection that waits, nil for the run loop. Only the peer's
// published session speaks for the peer: a second connection that waits beside
// an Established one does not put the peer in this state.
//
// A needs-as answer is no wait for show doctor to report: no filter lacks data,
// and the neighbor owes its OPEN.
func (p *Peer) reportFilterWait(verdict *bgpserver.PeerReadiness, session *Session) {
	why := filterWaitDetail(verdict)
	var remoteAS uint32
	if session != nil {
		remoteAS = session.openedAS()
	}
	p.mu.Lock()
	news := p.session == session && p.filterWait != why
	if news {
		p.setFilterWaitLocked(why)
	}
	// Disable sets the flag under p.mu, so a report it raced records nothing.
	if p.session == session && verdict.Answer == rpc.PeerReadyWait && !p.adminDown.Load() {
		if p.filterHeld.since.IsZero() {
			p.filterHeld.since = p.clock.Now()
		}
		p.filterHeld.reason, p.filterHeld.fix = verdict.Reason, verdict.Fix
		if remoteAS != 0 {
			p.filterHeld.remoteAS = remoteAS
		}
	}
	p.mu.Unlock()
	if news {
		peerLogger().Info("peer waits for the data of an import filter",
			"peer", p.settings.Address, "plugin", verdict.Plugin, "why", why)
	}
}

// filterWaitFinding is the show doctor row of a peer that has waited longer than
// filterWaitReportAfter, ok false for any other. settings are the peer's. The
// caller MUST NOT hold p.mu.
func (p *Peer) filterWaitFinding(settings *PeerSettings) (row diagnostic.Diagnostic, ok bool) {
	p.mu.RLock()
	held := p.filterHeld
	p.mu.RUnlock()
	if held.since.IsZero() {
		return diagnostic.Diagnostic{}, false
	}
	if p.clock.Now().Sub(held.since) <= filterWaitReportAfter {
		return diagnostic.Diagnostic{}, false
	}
	var message textbuf.Buffer
	message.Str("BGP peer ").Str(p.addrString)
	if settings.Name != "" {
		message.Str(" (").Str(settings.Name).Byte(')')
	}
	message.Str(" has waited since ").Str(held.since.UTC().Format(time.RFC3339)).
		Str(" for the data of an import filter, and Ze brings up no session with it until then: ").Str(held.reason)
	return liveDiagnostic(codeDoctorBGPPeerAwaitsFilterData, diagnostic.SeverityWarning, message.String(), held.fix), true
}

// clearSessionFilterWait records that the published session waits no longer.
func (p *Peer) clearSessionFilterWait(session *Session) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.session == session {
		p.setFilterWaitLocked("")
		p.filterHeld = filterHeld{}
	}
}

// setFilterWait records why the peer waits, or with an empty why that it no
// longer does, which also ends the wait show doctor reports. It answers whether
// the reason changed.
func (p *Peer) setFilterWait(why string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if why == "" {
		p.filterHeld = filterHeld{}
	}
	if p.filterWait == why {
		return false
	}
	p.setFilterWaitLocked(why)
	return true
}

// setFilterWaitLocked is the one writer of p.filterWait, so that the gauge
// follows it. The caller MUST hold p.mu for writing.
func (p *Peer) setFilterWaitLocked(why string) {
	p.filterWait = why
	if p.filterWaitGauge != nil {
		p.filterWaitGauge.Set(p.filterWaitGaugeValueLocked())
	}
}

// awaitRetry blocks for the wait between two connection cycles, until elapsed
// fires or something ends it early, and answers what did. The caller MUST have
// called startRetryWait, and MUST call clearRetryWait after it.
//
// A peer that a plugin still holds back goes on showing why and asking, and the
// wait ends once its filters have their data. elapsed keeps running meanwhile:
// it can be what is left of the RFC 4271 ConnectRetryTimer. Any other peer reads
// no notice here.
//
// Every peer asks about its local address when it is woken (wakeAddress), and
// the wait ends when the address is gone. The caller MUST hold no lock.
func (p *Peer) awaitRetry(elapsed <-chan time.Time) retryEnd {
	var wake <-chan struct{}
	var again <-chan time.Time
	if p.resumeFilterWait() {
		defer p.suspendFilterWait()
		p.setState(PeerStateIdleHold)
		wake, again = p.readinessWake, p.clock.After(filterDataAskInterval)
	}
	for {
		noticed := false
		select {
		case <-p.ctx.Done():
			return retryStopped
		case <-elapsed:
			return retryElapsed
		case <-p.adminWake:
			return retryAdminChanged
		case <-p.inboundNotify:
			return retryConnected
		case <-p.addressWake:
			if _, allows := p.localAddressAllowsStart(); !allows {
				return retryAddressLost
			}
			// The address is there, so the wait goes on: elapsed and again run on.
			continue
		case <-wake:
			noticed = true
		case <-again:
		}
		if p.filterDataArrived(noticed) {
			return retryFilterReady
		}
		again = p.clock.After(filterDataAskInterval)
	}
}

// filterDataArrived asks once for awaitRetry. A question that was cut short says
// no: the stop, the Disable or the commit that did it also left a wakeup. noticed
// says a plugin asked for the question. Filters that need the AS number of the
// neighbor's OPEN can only be asked on a new connection, which a notice is worth
// and the interval is not.
func (p *Peer) filterDataArrived(noticed bool) bool {
	verdict, answered := p.askFilterData(p.ctx, 0)
	if !answered {
		return false
	}
	if verdict.Answer == rpc.PeerReadyStart {
		return true
	}
	if verdict.Answer == rpc.PeerReadyNeedsAS {
		return noticed
	}
	p.reportFilterWait(&verdict, nil)
	return false
}

// resumeFilterWait shows again why a plugin holds the peer back, after the
// connection that waited is gone, and reports whether one does.
func (p *Peer) resumeFilterWait() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.filterHeld.since.IsZero() {
		return false
	}
	p.setFilterWaitLocked(filterWaitDetail(&bgpserver.PeerReadiness{
		Answer: rpc.PeerReadyWait, Reason: p.filterHeld.reason, Fix: p.filterHeld.fix,
	}))
	return true
}

// suspendFilterWait ends what resumeFilterWait shows. The wait show doctor
// reports goes on: the run loop asks again next.
func (p *Peer) suspendFilterWait() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.setFilterWaitLocked("")
}

// parkForFilterData blocks until there is a reason to ask again: a plugin's
// notice, a new configuration, filterDataAskInterval, a change of the
// administrative hold, or the end of p.ctx. It answers true at once when the
// peer connected, because that connection waits by itself.
func (p *Peer) parkForFilterData() (connected bool) {
	again := p.clock.After(filterDataAskInterval)
	for {
		// Read before each wait: a connection can sit in the slot with its
		// wakeup already spent, because the backoff takes the wakeup and leaves
		// the connection for the next session.
		if p.inboundWaits() {
			return true
		}
		select {
		case <-p.ctx.Done():
			return false
		case <-p.adminWake:
			return false
		case <-p.readinessWake:
			return false
		case <-again:
			return false
		case <-p.inboundNotify:
		}
	}
}

// inboundWaits reports whether the inbound slot holds a connection that the next
// runOnce takes.
func (p *Peer) inboundWaits() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.inbound != nil && p.settings.Connection.IsPassive()
}

// interruptReadinessLocked ends every question in flight, because its answer no
// longer decides anything. The wait show doctor reports goes on: the next answer
// ends it, a Disable, or a commit that changes the import chain. The caller MUST
// hold p.mu.
func (p *Peer) interruptReadinessLocked() {
	p.readyToDial = false
	if p.readinessInterrupt != nil {
		p.readinessInterrupt()
		p.readinessConfig, p.readinessInterrupt = nil, nil
	}
}
