// Design: docs/architecture/l2tp/bng-5-pppoe.md -- operator PPPoE session teardown
// Related: subscriber_end.go -- shared endAdmission and waitAdmission teardown path

package pppoe

import (
	"context"
	"net/netip"
	"sort"
	"strconv"
	"strings"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ClearResult describes one cleared PPPoE admission.
type ClearResult struct {
	SID       uint16
	Interface string
	Username  string
	Address   string
	Cause     l2tpevents.TerminateCause
	Reason    string
}

type clearCandidate struct {
	server   *InterfaceServer
	session  *Session
	username string
	address  string
	ifName   string
	sid      uint16
}

func normalizeClearAudit(cause l2tpevents.TerminateCause, reason string) (l2tpevents.TerminateCause, string) {
	if cause == l2tpevents.TerminateCauseUnspecified {
		cause = l2tpevents.TerminateCauseAdminReset
	}
	if reason == "" {
		reason = "operator clear"
	}
	return cause, reason
}

func (s *Subsystem) snapshotServers() []*InterfaceServer {
	s.mu.Lock()
	defer s.mu.Unlock()
	servers := make([]*InterfaceServer, 0, len(s.servers))
	for _, srv := range s.servers {
		servers = append(servers, srv)
	}
	sort.Slice(servers, func(i, j int) bool {
		return servers[i].ifName < servers[j].ifName
	})
	return servers
}

func (st *SessionTable) liveSessionBySID(sid uint16) (*Session, string, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	sess := st.sessions[sid]
	if sess == nil {
		return nil, "", false
	}
	if sess.State == StateTeardown {
		return nil, "", false
	}
	return sess, sess.SubscriberID, true
}

func clearFixList(matches []clearCandidate) (why, fix string) {
	cmds := make([]string, 0, len(matches))
	for _, m := range matches {
		cmds = append(cmds, "clear pppoe session id "+textbuf.StringUint16(m.sid)+" interface "+m.ifName)
	}
	return "More than one live PPPoE session matched. Select one with: " + strings.Join(cmds, "; "), cmds[0]
}

// ClearSessionByID terminates one live PPPoE admission by local session ID and
// optional access interface, reusing endAdmission and waitAdmission so PADT and
// accounting termination follow data-plane cleanup.
func (s *Subsystem) ClearSessionByID(ctx context.Context, sid uint16, iface string, cause l2tpevents.TerminateCause, reason string) (ClearResult, error) {
	if sid == 0 {
		return ClearResult{}, opererr.New(
			"pppoe: invalid session ID "+textbuf.StringUint16(sid),
			"RFC 2516 reserves 0 and 65535; choose an active SID between 1 and 65534.",
			"show pppoe session",
		)
	}
	if sid == reservedSID {
		return ClearResult{}, opererr.New(
			"pppoe: invalid session ID "+textbuf.StringUint16(sid),
			"RFC 2516 reserves 0 and 65535; choose an active SID between 1 and 65534.",
			"show pppoe session",
		)
	}
	cause, reason = normalizeClearAudit(cause, reason)
	servers := s.snapshotServers()
	var matches []clearCandidate
	ifaceFound := iface == ""
	for _, srv := range servers {
		if iface != "" && srv.ifName != iface {
			continue
		}
		ifaceFound = true
		sess, subID, ok := srv.sessions.liveSessionBySID(sid)
		if !ok {
			continue
		}
		cand := clearCandidate{server: srv, session: sess, ifName: srv.ifName, sid: sid}
		if reg, exists := subscriber.DefaultRegistry.Get(subID); exists {
			cand.username = reg.Username
			if reg.IPv4Addr.IsValid() {
				cand.address = reg.IPv4Addr.String()
			} else if reg.IPv6Prefix.IsValid() {
				cand.address = reg.IPv6Prefix.Addr().String()
			}
		}
		matches = append(matches, cand)
	}
	if !ifaceFound {
		return ClearResult{}, opererr.New(
			"pppoe: no configured access interface named "+strconv.Quote(iface),
			"The requested access interface is not served by the running PPPoE subsystem.",
			"show pppoe interfaces",
		)
	}
	if len(matches) == 0 {
		return ClearResult{}, opererr.New(
			"pppoe: no active session with sid="+textbuf.StringUint16(sid),
			"No live PPPoE session matches this session ID.",
			"show pppoe session",
		)
	}
	if len(matches) > 1 {
		why, fix := clearFixList(matches)
		return ClearResult{}, opererr.New(
			"pppoe: multiple sessions share sid="+textbuf.StringUint16(sid),
			why,
			fix,
		)
	}
	return s.executeClear(ctx, matches[0], cause, reason)
}

// ClearSessionByUser terminates the single live PPPoE admission whose subscriber
// registry Username matches username byte for byte.
func (s *Subsystem) ClearSessionByUser(ctx context.Context, username string, cause l2tpevents.TerminateCause, reason string) (ClearResult, error) {
	if username == "" {
		return ClearResult{}, opererr.New(
			"pppoe: user name is empty",
			"A user name is required to select a PPPoE session.",
			"show pppoe session",
		)
	}
	cause, reason = normalizeClearAudit(cause, reason)
	var matches []clearCandidate
	sessions := subscriber.DefaultRegistry.ByAccessType(subscriber.AccessPPPoE)
	for i := range sessions {
		reg := &sessions[i]
		if reg.Username != username {
			continue
		}
		srv, sess, found := s.admittedSubscriber(reg)
		if !found {
			continue
		}
		addr := ""
		if reg.IPv4Addr.IsValid() {
			addr = reg.IPv4Addr.String()
		}
		matches = append(matches, clearCandidate{
			server: srv, session: sess, username: reg.Username, address: addr,
			ifName: srv.ifName, sid: reg.PPPoESID,
		})
	}
	if len(matches) == 0 {
		return ClearResult{}, opererr.New(
			"pppoe: no active session for user "+strconv.Quote(username),
			"No live PPPoE session matches this user name.",
			"show pppoe session",
		)
	}
	if len(matches) > 1 {
		sort.Slice(matches, func(i, j int) bool {
			if matches[i].ifName != matches[j].ifName {
				return matches[i].ifName < matches[j].ifName
			}
			return matches[i].sid < matches[j].sid
		})
		why, fix := clearFixList(matches)
		return ClearResult{}, opererr.New(
			"pppoe: multiple sessions match user "+strconv.Quote(username),
			why,
			fix,
		)
	}
	return s.executeClear(ctx, matches[0], cause, reason)
}

// ClearSessionByAddress terminates the single live PPPoE admission holding the
// assigned IPv4 or delegated IPv6 prefix address.
func (s *Subsystem) ClearSessionByAddress(ctx context.Context, addr netip.Addr, cause l2tpevents.TerminateCause, reason string) (ClearResult, error) {
	addr = addr.Unmap()
	if !addr.IsValid() {
		return ClearResult{}, opererr.New(
			"pppoe: session address is invalid",
			"Provide a valid subscriber IP address.",
			"show pppoe session",
		)
	}
	cause, reason = normalizeClearAudit(cause, reason)
	var matches []clearCandidate
	sessions := subscriber.DefaultRegistry.ByAccessType(subscriber.AccessPPPoE)
	for i := range sessions {
		reg := &sessions[i]
		matched := reg.IPv4Addr == addr || (reg.IPv6Prefix.IsValid() && reg.IPv6Prefix.Addr() == addr)
		if !matched {
			continue
		}
		srv, sess, found := s.admittedSubscriber(reg)
		if !found {
			continue
		}
		matches = append(matches, clearCandidate{
			server: srv, session: sess, username: reg.Username, address: addr.String(),
			ifName: srv.ifName, sid: reg.PPPoESID,
		})
	}
	if len(matches) == 0 {
		return ClearResult{}, opererr.New(
			"pppoe: no active session holds address "+addr.String(),
			"No live PPPoE session matches this assigned address.",
			"show pppoe session",
		)
	}
	if len(matches) > 1 {
		sort.Slice(matches, func(i, j int) bool {
			if matches[i].ifName != matches[j].ifName {
				return matches[i].ifName < matches[j].ifName
			}
			return matches[i].sid < matches[j].sid
		})
		why, fix := clearFixList(matches)
		return ClearResult{}, opererr.New(
			"pppoe: multiple sessions match address "+addr.String(),
			why,
			fix,
		)
	}
	return s.executeClear(ctx, matches[0], cause, reason)
}

func (s *Subsystem) executeClear(ctx context.Context, target clearCandidate, cause l2tpevents.TerminateCause, reason string) (ClearResult, error) {
	s.logger.Info("pppoe: operator clearing session",
		detailSubscriberID, target.session.SubscriberID,
		"pppoe-session", target.sid,
		"interface", target.ifName,
		"reason", reason,
		"cause", cause)
	owner := target.server.sessions.admissionControl(target.session)
	if !owner.transferred {
		// Relayed and pre-PPP admissions hold no running local PPP worker to
		// emit EventSessionDown; drive handleSessionDown directly so PADT,
		// relay cancellation, and transport cleanup complete before waitAdmission.
		target.server.sessions.recordEndCause(target.session, cause)
		target.server.handleSessionDown(target.session)
	} else if !s.endAdmission(target.server, target.session, cause) {
		return ClearResult{}, opererr.Wrap(errDisconnectNotStarted,
			"pppoe: session cannot be cleared",
			"The session holds no active PPP worker to stop.",
			"show pppoe session")
	}
	if err := s.waitAdmission(ctx, target.server, target.session); err != nil {
		return ClearResult{}, opererr.Wrap(err,
			"pppoe: session clear did not finish cleanly",
			"Timed out or canceled waiting for PPPoE session teardown.",
			"show pppoe session")
	}
	return ClearResult{
		SID:       target.sid,
		Interface: target.ifName,
		Username:  target.username,
		Address:   target.address,
		Cause:     cause,
		Reason:    reason,
	}, nil
}
