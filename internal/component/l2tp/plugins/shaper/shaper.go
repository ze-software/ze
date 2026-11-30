// Design: docs/research/l2tpv2-ze-integration.md -- l2tp-shaper event handlers
// Related: doctor.go -- the warnings a refused apply or restore raises

package l2tpshaper

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/component/traffic"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/ze"
)

var errNoTrafficBackendLoadedConfigureTraffic = errors.New("no traffic backend loaded; configure traffic-control or wait for it to start")

type shaperPlugin struct {
	cfgPtr atomic.Pointer[shaperConfig]
	// sessions maps a canonical subscriber ID to its sessionState. The ID is
	// the one key both transports always carry: the L2TP tunnel and session
	// labels are reused, and a PPPoE session has none.
	sessions    sync.Map
	mutationMu  sync.Mutex
	confirmed   map[string]traffic.InterfaceQoS
	ratePending rateChange
	rateLast    rateChange
	rateNow     func() time.Time // nil uses the system clock; tests can advance a private clock.

	busMu sync.Mutex
	bus   ze.EventBus
	unsub func()
}

// sessionState is one shaped subscriber session. The access type and the
// L2TP tunnel and session labels are display values for `show l2tp shaper`;
// they never select a session.
type sessionState struct {
	iface        string
	accessType   subscriber.AccessType
	tunnelID     uint16
	sessionID    uint16
	downloadRate uint64
	uploadRate   uint64
	appliedAt    time.Time
}

var shaperInstance = &shaperPlugin{}

// defaultClassName is the default traffic class for an HTB-shaped session.
const defaultClassName = "default"

// setEventBus subscribes the shaper to the subscriber namespace alone. Both
// transports publish it (the L2TP bridge re-emits its session events there),
// so one session table serves L2TP and PPPoE.
func (s *shaperPlugin) setEventBus(eb ze.EventBus) {
	s.busMu.Lock()
	defer s.busMu.Unlock()
	if s.unsub != nil {
		s.unsub()
	}
	s.bus = eb

	unsubUp := subevents.SessionUp.Subscribe(eb, s.onSessionUp)
	unsubDown := subevents.SessionDown.Subscribe(eb, s.onSessionDown)
	unsubRate := subevents.SessionRateChange.Subscribe(eb, s.onSessionRateChange)
	s.unsub = func() {
		unsubUp()
		unsubDown()
		unsubRate()
	}
}

// onSessionUp shapes a subscriber session of either transport. A subscriber
// terminates on a pppN in both, so both get the same pair of mechanisms: the
// qdisc for the download direction and the ingress policer for the upload
// direction.
func (s *shaperPlugin) onSessionUp(payload *subevents.SessionUpPayload) {
	sess := &payload.Session
	if err := subscriber.RequireID(logger(), sess.ID); err != nil {
		return
	}
	if sess.PppInterface == "" {
		// Both transports fill PppInterface from the PPP unit they created
		// (l2tp subscriberBridge.onSessionUp, pppoe onSessionUp), so an empty
		// one is a producer defect: report it as one rather than as a config
		// problem the operator could fix.
		const problem = "A subscriber session came up with no PPP interface"
		const why = "the shaper has no interface to apply the rate to, so the session is not shaped"
		const fix = "ze show errors"
		logger().Warn("l2tp-shaper: "+problem+"; "+why,
			"code", report.CodeInternalDefect, "subscriber", sess.ID, "fix", fix)
		report.RaiseErrorFix(Name, report.CodeInternalDefect, sess.ID, problem+": "+why, fix)
		return
	}
	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()
	cfg := s.cfgPtr.Load()
	if cfg == nil {
		return
	}

	state := sessionState{
		iface:        sess.PppInterface,
		accessType:   sess.AccessType,
		tunnelID:     sess.TunnelID,
		sessionID:    sess.SessionID,
		downloadRate: cfg.DefaultRate,
		uploadRate:   cfg.uploadRateOrDefault(),
		appliedAt:    time.Now(),
	}
	s.invalidateRateInterface(sess.PppInterface)

	// RFC 2865 Section 5.11: Filter-Id from RADIUS overrides default rate.
	// Both transports store the Access-Accept profile under the canonical ID.
	if meta := l2tp.LoadSessionMetadata(sess.ID); meta != nil && meta.FilterID != "" {
		if down, up, ok := traffic.ParseFilterIDRate(meta.FilterID); ok {
			state.downloadRate = down
			state.uploadRate = up
			logger().Info("l2tp-shaper: using RADIUS Filter-Id rate",
				"subscriber", sess.ID, "filter-id", meta.FilterID, "download-bps", down, "upload-bps", up)
		} else {
			logger().Debug("l2tp-shaper: Filter-Id present but not a rate; using default",
				"subscriber", sess.ID, "filter-id", meta.FilterID)
		}
	}

	if err := s.applyTC(sess.PppInterface, cfg.QdiscType, state.downloadRate, state.uploadRate); err != nil {
		// The session is not stored, so no rate change can reach it: its
		// session-down clears the warning (onSessionDown).
		reportNotApplied(sess.ID, sess.PppInterface, notAppliedAtSessionUp, notAppliedUpWhy, err)
		return
	}
	clearNotApplied(sess.ID)

	s.sessions.Store(sess.ID, state)
	logger().Info("l2tp-shaper: applied shaping",
		"subscriber", sess.ID, "interface", sess.PppInterface,
		"download-bps", state.downloadRate, "upload-bps", state.uploadRate)
}

// onSessionDown restores the interface's original queueing state and forgets
// the session. A late transaction must never re-create shaping after that
// lifetime ended, so the interface's confirmed state and tokens go with it.
func (s *shaperPlugin) onSessionDown(payload *subevents.SessionDownPayload) {
	id := payload.Session.ID
	if err := subscriber.RequireID(logger(), id); err != nil {
		return
	}
	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()
	// Cleared before the lookup: a session whose session-up apply failed was
	// never stored, and its warning ends with it.
	clearNotApplied(id)
	val, loaded := s.sessions.LoadAndDelete(id)
	if !loaded {
		logger().Debug("l2tp-shaper: session-down for a session the shaper did not shape", "subscriber", id)
		return
	}
	state, ok := val.(sessionState)
	if !ok {
		return
	}
	delete(s.confirmed, state.iface)
	s.invalidateRateInterface(state.iface)
	if restorer, ok := traffic.GetBackend().(traffic.OriginalStateRestorer); ok {
		if err := restorer.RestoreOriginal(context.Background(), state.iface); err != nil {
			reportNotRestored(id, state.iface, err)
		} else {
			clearNotRestored(state.iface)
		}
	}
	logger().Debug("l2tp-shaper: session removed from state", "subscriber", id, "interface", state.iface)
}

func (s *shaperPlugin) onSessionRateChange(payload *subevents.SessionRateChangePayload) {
	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()
	val, ok := s.sessions.Load(payload.SessionID)
	if !ok {
		// No problem an operator can meet. The only in-tree producer is the
		// RADIUS CoA listener (l2tpauthradius applySubscriberCoA and the L2TP
		// walk of handleCoA), which emits the event only after confirmCoA's
		// "request l2tp shaper rate" transaction committed, and prepareRate
		// refuses a subscriber the shaper never shaped, answering the server
		// CoA-NAK. A miss here is a session that ended after that commit: there
		// is nothing left to shape.
		logger().Debug("l2tp-shaper: rate-change for a session that is no longer shaped", "subscriber", payload.SessionID)
		return
	}
	state, ok2 := val.(sessionState)
	if !ok2 {
		return
	}

	cfg := s.cfgPtr.Load()
	qdiscType := traffic.QdiscTBF
	if cfg != nil {
		qdiscType = cfg.QdiscType
	}

	// A payload that names no upload rate is a download-only change. Keeping the
	// session's existing rate is the only reading that does not silently
	// unenforce a direction the operator already authorized.
	uploadRate := payload.UploadRate
	if uploadRate == 0 {
		uploadRate = state.uploadRate
	}
	// CoA emits its notification after the synchronous owner command applied
	// this pair. Other event producers retain the existing change behavior.
	if state.downloadRate == payload.DownloadRate && state.uploadRate == uploadRate {
		if _, confirmed := s.confirmed[state.iface]; confirmed {
			return
		}
	}

	if err := s.applyTC(state.iface, qdiscType, payload.DownloadRate, uploadRate); err != nil {
		reportNotApplied(payload.SessionID, state.iface, notAppliedAtRate, notAppliedRateWhy, err)
		return
	}
	clearNotApplied(payload.SessionID)

	state.downloadRate = payload.DownloadRate
	state.uploadRate = uploadRate
	state.appliedAt = time.Now()
	s.sessions.Store(payload.SessionID, state)

	logger().Info("l2tp-shaper: updated shaping",
		"subscriber", payload.SessionID, "interface", state.iface,
		"download-bps", payload.DownloadRate, "upload-bps", uploadRate)
}

// applyTC programs both directions of one subscriber interface.
//
// The two directions need different mechanisms. Egress on a pppN carries
// traffic toward the subscriber, which is the download direction, and a qdisc
// shapes it by queueing. Ingress carries the subscriber's upload, and there is
// no queue to delay a packet into, so the enforcement available is a policer
// that drops what exceeds the rate.
//
// Every call programs both. A rate change re-enters here with the new pair, so
// nothing about the path is install-once: an authorization change that is
// accepted and never programmed is the failure this design exists to avoid.
// Callers MUST hold mutationMu across this call and their session-state update.
func (s *shaperPlugin) applyTC(ifaceName string, qdiscType traffic.QdiscType, downloadBps, uploadBps uint64) error {
	backend := traffic.GetBackend()
	if backend == nil {
		return errNoTrafficBackendLoadedConfigureTraffic
	}
	if err := traffic.ValidateRate(downloadBps); err != nil {
		return fmt.Errorf("subscriber download rate: %w", err)
	}
	if err := traffic.ValidateRate(uploadBps); err != nil {
		return fmt.Errorf("subscriber upload rate: %w", err)
	}

	qos, err := subscriberQoS(ifaceName, qdiscType, downloadBps, uploadBps)
	if err != nil {
		return err
	}
	if err := backend.Apply(context.Background(), map[string]traffic.InterfaceQoS{ifaceName: qos}); err != nil {
		return err
	}
	s.rememberQoS(qos)
	return nil
}

// subscriberQoS constructs the exact two directions the shaper owns.
func subscriberQoS(ifaceName string, qdiscType traffic.QdiscType, downloadBps, uploadBps uint64) (traffic.InterfaceQoS, error) {
	qos := traffic.InterfaceQoS{
		Interface: ifaceName,
		Qdisc: traffic.Qdisc{
			Type: qdiscType,
		},
		Ingress: traffic.NewPolicer(uploadBps),
	}

	switch qdiscType {
	case traffic.QdiscHTB:
		qos.Qdisc.DefaultClass = defaultClassName
		qos.Qdisc.Classes = []traffic.TrafficClass{
			{
				Name: defaultClassName,
				Rate: downloadBps,
				Ceil: downloadBps,
			},
		}
	case traffic.QdiscTBF:
		qos.Qdisc.RateBps = downloadBps
	case traffic.QdiscHFSC, traffic.QdiscFQ, traffic.QdiscFQCodel, traffic.QdiscSFQ,
		traffic.QdiscNetem, traffic.QdiscPrio, traffic.QdiscClsact, traffic.QdiscIngress:
		return traffic.InterfaceQoS{}, fmt.Errorf("subscriber shaper requires tbf or htb, got %s", qdiscType)
	default: // The set is open: the qdisc type comes from config.
		return traffic.InterfaceQoS{}, fmt.Errorf("subscriber shaper requires tbf or htb, got %s", qdiscType)
	}
	return qos, nil
}

// rememberQoS records only a successfully programmed state. Callers MUST hold
// mutationMu, as they do across the backend apply and the owner-state update.
// The backend just programmed both directions of the interface, which replaces
// whatever a departed session's failed restore left there, so the interface's
// not-restored warning ends here.
func (s *shaperPlugin) rememberQoS(qos traffic.InterfaceQoS) {
	if s.confirmed == nil {
		s.confirmed = make(map[string]traffic.InterfaceQoS)
	}
	s.confirmed[qos.Interface] = qos
	clearNotRestored(qos.Interface)
}

// showSessions answers `show l2tp shaper`: one row per shaped subscriber
// session of either transport. The tunnel and session labels appear for an
// L2TP session only.
func (s *shaperPlugin) showSessions() any {
	type entry struct {
		SubscriberID string `json:"subscriber-id"`
		AccessType   string `json:"access-type"`
		TunnelID     uint16 `json:"tunnel-id,omitempty"`
		SessionID    uint16 `json:"session-id,omitempty"`
		Interface    string `json:"interface"`
		DownloadRate uint64 `json:"download-rate-bps"`
		UploadRate   uint64 `json:"upload-rate-bps"`
		AppliedAt    string `json:"applied-at"`
	}

	var entries []entry
	s.sessions.Range(func(key, val any) bool {
		id, ok := key.(string)
		if !ok {
			return true
		}
		st, ok := val.(sessionState)
		if !ok {
			return true
		}
		entries = append(entries, entry{
			SubscriberID: id,
			AccessType:   string(st.accessType),
			TunnelID:     st.tunnelID,
			SessionID:    st.sessionID,
			Interface:    st.iface,
			DownloadRate: st.downloadRate,
			UploadRate:   st.uploadRate,
			AppliedAt:    st.appliedAt.UTC().Format(time.RFC3339),
		})
		return true
	})

	if entries == nil {
		entries = []entry{}
	}
	return entries
}
