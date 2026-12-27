// Design: docs/architecture/bgp/filter-irr.md -- what a session needs before a rejected route can be asked for again
// Related: config.go -- reads both settings of a peer and of a listen range
// Related: state.go -- handleConfigure warns about them at every configure
// Related: doctor.go -- irrConfigFindings reports them from the configuration alone

package filter_irr

import (
	"slices"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The configuration levels that state what re-admission needs, as an operator
// writes them.
const (
	levelPeer  = "peer"
	levelGroup = "group"
)

// readmission is what the re-admission of a session's rejected routes depends on:
// the peer, or the listen range its members come from, must let the filter ask for
// a ROUTE-REFRESH, and must advertise Route Refresh.
type readmission struct {
	level string // levelPeer or levelGroup
	name  string
	// needed is false when no list stands behind the session, so nothing is asked.
	needed     bool
	grant      bool
	grantFix   string
	refresh    bool
	refreshFix string
}

func (p *peerIRRConfig) readmission() readmission {
	return readmission{
		level: levelPeer, name: p.PeerAddr, needed: p.enrolled(),
		grant: p.RefreshGrant, grantFix: p.RefreshFix,
		refresh: p.RouteRefresh, refreshFix: routeRefreshFix(p.PeerAddr, p.GroupName),
	}
}

func (g *groupIRRConfig) readmission() readmission {
	var fix textbuf.Buffer
	return readmission{
		level: levelGroup, name: g.Name,
		needed: slices.ContainsFunc(g.Policies, func(policy irrPolicy) bool { return !policy.optedOut() }),
		grant:  g.RefreshGrant, grantFix: g.RefreshFix,
		refresh:    g.RouteRefresh,
		refreshFix: fix.Str("set bgp group ").Str(g.Name).Str(" session capability route-refresh enable").String(),
	}
}

// readmissionOf serves the re-admission worker what the judging configurations state
// for s, the running one first (readmitSource).
func (plug *irrPlugin) readmissionOf(s session) (readmission, bool) {
	return plug.readmissionOfInInstance(&plug.irrInstanceState, s)
}

func (plug *irrPlugin) readmissionOfInInstance(inst *irrInstanceState, s session) (readmission, bool) {
	if inst == nil {
		return readmission{}, false
	}
	plug.mu.RLock()
	defer plug.mu.RUnlock()
	for _, cfg := range inst.judgingLocked() {
		if s.dynamic() {
			for i := range cfg.Groups {
				if cfg.Groups[i].Name == s.group {
					return cfg.Groups[i].readmission(), true
				}
			}
			continue
		}
		for i := range cfg.Peers {
			if cfg.Peers[i].PeerAddr == s.name {
				return cfg.Peers[i].readmission(), true
			}
		}
	}
	return readmission{}, false
}

// warn says, once per configure, why a prefix rejected before its list admits it
// stays rejected until the peer sends it again.
func (r readmission) warn() {
	if !r.needed {
		return
	}
	if !r.grant {
		logger().Warn("irr: a route this peer sends before its IRR list authorizes it stays rejected until the peer sends it again: the peer does not let bgp-filter-irr ask it for its routes",
			"code", codeIRRNoRefresh, r.level, r.name, "fix", r.grantFix)
	}
	if !r.refresh {
		logger().Warn("irr: a route this peer sends before its IRR list authorizes it stays rejected until the peer sends it again: ze does not advertise Route Refresh to this peer, so the capability is never negotiated and bgp-filter-irr cannot ask the peer for its routes",
			"code", codeIRRNoRefresh, r.level, r.name, "fix", r.refreshFix)
	}
}

// findings is what `ze doctor` reports of the same two settings.
func (r readmission) findings() []rpc.DoctorCheckDiagnostic {
	if !r.needed {
		return nil
	}
	var findings []rpc.DoctorCheckDiagnostic
	if !r.grant {
		var tb textbuf.Buffer
		r.subject(&tb).Str(" does not permit ").Str(busRefreshMessage).Str(" from ").Str(busFilterIRREndpoint).
			Str(" in its bus receive block, so prefixes rejected before ").Str(r.whose()).
			Str(" IRR list loads stay rejected until the peer re-announces them.")
		findings = append(findings, noRefreshFinding(tb.String(), r.grantFix))
	}
	if !r.refresh {
		var tb textbuf.Buffer
		r.subject(&tb).Str(" does not advertise the Route Refresh capability, so prefixes rejected before ").
			Str(r.whose()).Str(" IRR list loads cannot be re-admitted automatically.")
		findings = append(findings, noRefreshFinding(tb.String(), r.refreshFix))
	}
	return findings
}

func (r readmission) subject(tb *textbuf.Buffer) *textbuf.Buffer {
	return tb.Str("bgp-filter-irr: IRR-enrolled ").Str(r.level).Byte(' ').Str(r.name)
}

// whose is whose list the finding speaks of: each member of a group has its own.
func (r readmission) whose() string {
	if r.level == levelGroup {
		return "a member's"
	}
	return "its"
}

func noRefreshFinding(message, fix string) rpc.DoctorCheckDiagnostic {
	return rpc.DoctorCheckDiagnostic{
		Code: codeIRRNoRefresh, Severity: string(diagnostic.SeverityWarning), Message: message, Fix: fix,
	}
}
