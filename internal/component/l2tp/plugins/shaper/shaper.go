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
	coreshaper "github.com/ze-software/ze/internal/core/shaper"
	"github.com/ze-software/ze/pkg/ze"
)

var errNoTrafficBackendLoadedConfigureTraffic = errors.New("no traffic backend loaded; configure traffic-control or wait for it to start")

type shaperPlugin struct {
	cfgPtr atomic.Pointer[shaperConfig]
	// sessions maps a canonical subscriber ID to its sessionState. The ID is
	// the one key both transports always carry: the L2TP tunnel and session
	// labels are reused, and a PPPoE session has none.
	sessions   sync.Map
	mutationMu sync.Mutex
	// confirmed holds, for each canonical subscriber ID, the last state a backend
	// accepted. An entry leaves it when its session ends, and when the backend
	// refuses the limit that the session is owed. heldQoS reads it, because the
	// backend can have been replaced since.
	confirmed   map[string]confirmedQoS
	ratePending rateChange
	rateLast    rateChange
	rateNow     func() time.Time // nil uses the system clock; tests can advance a private clock.

	busMu sync.Mutex
	bus   ze.EventBus
	unsub func()
}

// confirmedQoS is the state of one subscriber session with the backend that accepted it.
type confirmedQoS struct {
	qos     traffic.InterfaceQoS
	backend traffic.Backend
	ifIndex uint32
}

// sessionState is one subscriber session with the limit the shaper owes it. The
// dataplane holds that limit only while heldQoS answers one for subscriber ID.
// The access type and the L2TP tunnel and session labels are display values for
// `show l2tp shaper`; they never select a session.
type sessionState struct {
	iface        string
	ifIndex      uint32
	accessType   subscriber.AccessType
	tunnelID     uint16
	sessionID    uint16
	mode         coreshaper.Mode
	downloadRate uint64
	uploadRate   uint64
	appliedAt    time.Time
}

func (st sessionState) unitTarget() traffic.UnitTarget {
	return traffic.UnitTarget{IfIndex: st.ifIndex, Name: st.iface}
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
	if sess.RateOwner != "" && sess.RateOwner != rateCommand {
		logger().Debug("l2tp-shaper: session uses dedicated backend rate owner",
			"subscriber", sess.ID, "rate-owner", sess.RateOwner)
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
	if _, unitBound := traffic.GetBackend().(traffic.UnitTargetBackend); unitBound && sess.PppIfIndex == 0 {
		const problem = "A subscriber session came up with no PPP interface index"
		const why = "the shaper binds unit-aware traffic control to the created unit rather than its pppN name, so the session is not shaped"
		const fix = "ze show errors"
		logger().Warn("l2tp-shaper: "+problem+"; "+why,
			"code", report.CodeInternalDefect, "subscriber", sess.ID, "interface", sess.PppInterface, "fix", fix)
		report.RaiseErrorFix(Name, report.CodeInternalDefect, sess.ID, problem+": "+why, fix)
		return
	}
	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()
	s.invalidateRateSession(sess.ID)

	mode, downloadRate, uploadRate, hasRate, refusal := resolveSessionUpRate(s.cfgPtr.Load(), sess)
	if refusal != nil {
		reportNotApplied(sess.ID, sess.PppInterface, notAppliedAtSessionUp, refusal.Error(), refusal)
		return
	}
	if !hasRate {
		return
	}

	state := sessionState{
		iface:        sess.PppInterface,
		ifIndex:      sess.PppIfIndex,
		accessType:   sess.AccessType,
		tunnelID:     sess.TunnelID,
		sessionID:    sess.SessionID,
		mode:         mode,
		downloadRate: downloadRate,
		uploadRate:   uploadRate,
		appliedAt:    time.Now(),
	}

	// Stored before the answer of the backend: a rate it refuses is still owed, and
	// applyOwnedRates or a rate change applies it later.
	s.sessions.Store(sess.ID, state)
	if err := s.applyTC(sess.ID, state.unitTarget(), state.mode, state.downloadRate, state.uploadRate); err != nil {
		delete(s.confirmed, sess.ID)
		reportNotApplied(sess.ID, sess.PppInterface, notAppliedAtSessionUp, notAppliedOwedWhy, err)
		return
	}
	clearNotApplied(sess.ID)
	logger().Info("l2tp-shaper: applied shaping",
		"subscriber", sess.ID, "interface", sess.PppInterface,
		"mode", state.mode.String(),
		"download-bps", state.downloadRate, "upload-bps", state.uploadRate)
}

func hasDirectRADIUSRate(meta *l2tp.AuthMetadata) bool {
	if meta.DownloadRate > 0 {
		return true
	}
	return meta.UploadRate > 0
}

func resolveSessionUpRate(cfg *shaperConfig, sess *subscriber.Session) (mode coreshaper.Mode, download, upload uint64, hasRate bool, err error) {
	defPol, hasDefault := cfg.policyFor(sess.AccessType, sess.AccessInterface)
	meta := l2tp.LoadSessionMetadata(sess.ID)
	if meta != nil {
		if meta.RateRefusal != "" {
			return 0, 0, 0, false, errors.New(meta.RateRefusal)
		}
		if meta.ShaperPolicy != "" {
			pol, ok := coreshaper.Lookup(meta.ShaperPolicy)
			if !ok {
				return 0, 0, 0, false, fmt.Errorf("unknown policy shaper %q", meta.ShaperPolicy)
			}
			logger().Info("l2tp-shaper: using RADIUS shaper policy",
				"subscriber", sess.ID, "policy", meta.ShaperPolicy, "mode", pol.Mode.String(),
				"download-bps", pol.DownloadRate, "upload-bps", pol.UploadRateOrDefault())
			return pol.Mode, pol.DownloadRate, pol.UploadRateOrDefault(), true, nil
		}
		if hasDirectRADIUSRate(meta) {
			mode = coreshaper.ModeTBF
			down, up := meta.DownloadRate, meta.UploadRate
			if hasDefault {
				mode = defPol.Mode
				if down == 0 {
					down = defPol.DownloadRate
				}
				if up == 0 {
					up = defPol.UploadRateOrDefault()
				}
			}
			logger().Info("l2tp-shaper: using RADIUS subscriber rate",
				"subscriber", sess.ID, "download-bps", down, "upload-bps", up)
			return mode, down, up, true, nil
		}
		if meta.FilterID != "" {
			if down, up, ok := traffic.ParseFilterIDRate(meta.FilterID); ok {
				mode = coreshaper.ModeTBF
				if hasDefault {
					mode = defPol.Mode
				}
				logger().Info("l2tp-shaper: using RADIUS Filter-Id rate",
					"subscriber", sess.ID, "filter-id", meta.FilterID, "download-bps", down, "upload-bps", up)
				return mode, down, up, true, nil
			}
			logger().Debug("l2tp-shaper: Filter-Id present but not a rate; using default",
				"subscriber", sess.ID, "filter-id", meta.FilterID)
		}
	}
	if !hasDefault {
		return 0, 0, 0, false, nil
	}
	return defPol.Mode, defPol.DownloadRate, defPol.UploadRateOrDefault(), true, nil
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
	clearNotApplied(id)
	val, loaded := s.sessions.LoadAndDelete(id)
	if !loaded {
		logger().Debug("l2tp-shaper: session-down for a session the shaper did not know", "subscriber", id)
		return
	}
	state, ok := val.(sessionState)
	if !ok {
		return
	}
	delete(s.confirmed, id)
	s.invalidateRateSession(id)
	target := state.unitTarget()
	// Also for a session with no confirmed limit: an Apply that failed can leave one
	// direction programmed.
	switch backend := traffic.GetBackend().(type) {
	case traffic.UnitTargetBackend:
		if target.IfIndex == 0 {
			reportNotRestoredTarget(id, target, errors.New("l2tp-shaper: subscriber session has no original PPP interface index"))
		} else if err := backend.RestoreOriginalUnit(context.Background(), target); err != nil {
			reportNotRestoredTarget(id, target, err)
		} else {
			clearNotRestoredTarget(target)
		}
	case traffic.OriginalStateRestorer:
		if err := backend.RestoreOriginal(context.Background(), state.iface); err != nil {
			reportNotRestoredTarget(id, target, err)
		} else {
			clearNotRestoredTarget(target)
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
		// refuses a subscriber the shaper does not know, answering the server
		// CoA-NAK. A miss here is a session that ended after that commit: there
		// is nothing left to shape.
		logger().Debug("l2tp-shaper: rate-change for a session that is no longer shaped", "subscriber", payload.SessionID)
		return
	}
	state, ok2 := val.(sessionState)
	if !ok2 {
		return
	}

	// A payload that names no upload or download rate keeps the session's
	// existing rate for that omitted direction.
	downloadRate := payload.DownloadRate
	if downloadRate == 0 {
		downloadRate = state.downloadRate
	}
	uploadRate := payload.UploadRate
	if uploadRate == 0 {
		uploadRate = state.uploadRate
	}
	// CoA emits its notification after the synchronous owner command applied
	// this pair. Other event producers retain the existing change behavior.
	if state.downloadRate == downloadRate && state.uploadRate == uploadRate {
		if _, held := s.heldQoS(payload.SessionID); held {
			return
		}
	}

	mode := state.mode
	if !mode.Valid() {
		mode = coreshaper.ModeTBF
	}
	target := state.unitTarget()
	// The session keeps its enforcement mode: a commit since its start can have
	// changed or deleted the configured one, which is for new sessions only.
	if err := s.applyTC(payload.SessionID, target, mode, downloadRate, uploadRate); err != nil {
		why := notAppliedOwedWhy
		if _, held := s.heldQoS(payload.SessionID); held {
			// The refused apply can have removed the previous rate already.
			restoreErr := s.applyTC(payload.SessionID, target, mode, state.downloadRate, state.uploadRate)
			if restoreErr == nil {
				why = notAppliedRateWhy
			} else {
				delete(s.confirmed, payload.SessionID)
				err = fmt.Errorf("%w; put the previous rate back: %w", err, restoreErr)
			}
		}
		reportNotApplied(payload.SessionID, state.iface, notAppliedAtRate, why, err)
		return
	}
	clearNotApplied(payload.SessionID)

	state.mode = mode
	state.downloadRate = downloadRate
	state.uploadRate = uploadRate
	state.appliedAt = time.Now()
	s.sessions.Store(payload.SessionID, state)

	logger().Info("l2tp-shaper: updated shaping",
		"subscriber", payload.SessionID, "interface", state.iface,
		"download-bps", downloadRate, "upload-bps", uploadRate)
}

// applyOwnedRates applies the limit of every session again. The traffic engine
// calls it after it loaded a backend, because the Close of the one before removed
// those limits, and after it stopped, when no backend is loaded and every session
// gets its not-applied warning (traffic.RegisterBackendObserver).
//
// It takes mutationMu for one session at a time, so sessions come up and end while
// it runs. The engine waits for it, one backend Apply for each session.
func (s *shaperPlugin) applyOwnedRates() {
	// The Close of the backend before and the RestoreLeftovers of this one gave back
	// the interfaces of ended sessions, or reported them for traffic control.
	if traffic.GetBackend() != nil {
		clearEveryNotRestored()
	}
	s.sessions.Range(func(key, _ any) bool {
		if id, ok := key.(string); ok {
			s.applyOwnedRate(id)
		}
		return true
	})
}

// applyOwnedRate applies the limit of the session id again. It reports a failure as
// the session's not-applied warning, and the limit then no longer counts as
// confirmed, so that a change to the same rate applies it.
func (s *shaperPlugin) applyOwnedRate(id string) {
	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()
	// Loaded under the lock: a session that ended since MUST NOT be limited again,
	// and one whose rate changed gets the new rate.
	val, found := s.sessions.Load(id)
	if !found {
		return
	}
	state, ok := val.(sessionState)
	if !ok {
		return
	}
	if err := s.applyTC(id, state.unitTarget(), state.mode, state.downloadRate, state.uploadRate); err != nil {
		delete(s.confirmed, id)
		reportNotApplied(id, state.iface, notAppliedAtLoad, notAppliedOwedWhy, err)
		return
	}
	clearNotApplied(id)
	logger().Info("l2tp-shaper: applied shaping again on the loaded traffic backend",
		"subscriber", id, "interface", state.iface,
		"download-bps", state.downloadRate, "upload-bps", state.uploadRate)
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
func (s *shaperPlugin) applyTC(subscriberID string, target traffic.UnitTarget, mode coreshaper.Mode, downloadBps, uploadBps uint64) error {
	if downloadBps == 0 {
		if uploadBps == 0 {
			return errors.New("subscriber download or upload rate must be positive")
		}
	}
	if downloadBps > 0 {
		if err := traffic.ValidateRate(downloadBps); err != nil {
			return fmt.Errorf("subscriber download rate: %w", err)
		}
	}
	if uploadBps > 0 {
		if err := traffic.ValidateRate(uploadBps); err != nil {
			return fmt.Errorf("subscriber upload rate: %w", err)
		}
	}

	qos, err := subscriberQoS(target.Name, mode, downloadBps, uploadBps)
	if err != nil {
		return err
	}
	return s.programQoS(subscriberID, target, qos)
}

// programQoS gives the loaded backend the limits of one subscriber unit, and
// records them when the backend accepts them. Callers MUST hold mutationMu
// across this call and their session-state update.
func (s *shaperPlugin) programQoS(subscriberID string, target traffic.UnitTarget, qos traffic.InterfaceQoS) error {
	backend := traffic.GetBackend()
	if backend == nil {
		return errNoTrafficBackendLoadedConfigureTraffic
	}
	if unitBackend, ok := backend.(traffic.UnitTargetBackend); ok {
		if target.IfIndex == 0 {
			return errors.New("l2tp-shaper: subscriber session has no original PPP interface index")
		}
		if err := unitBackend.ApplyToUnit(context.Background(), target, qos); err != nil {
			return err
		}
	} else if err := backend.Apply(context.Background(), map[string]traffic.InterfaceQoS{qos.Interface: qos}); err != nil {
		return err
	}
	if s.confirmed == nil {
		s.confirmed = make(map[string]confirmedQoS)
	}
	s.confirmed[subscriberID] = confirmedQoS{qos: qos, backend: backend, ifIndex: target.IfIndex}
	// The backend programmed this exact unit, replacing any failed restore state
	// left for this same unit target.
	clearNotRestoredTarget(target)
	return nil
}

// heldQoS answers the limits that the loaded backend holds for subscriberID,
// and false when it holds none. What another backend accepted is gone since its
// Close, also while applyOwnedRates did not reach the session yet. Callers MUST
// hold mutationMu.
func (s *shaperPlugin) heldQoS(subscriberID string) (traffic.InterfaceQoS, bool) {
	last, found := s.confirmed[subscriberID]
	if !found {
		return traffic.InterfaceQoS{}, false
	}
	if last.backend != traffic.GetBackend() {
		return traffic.InterfaceQoS{}, false
	}
	return last.qos, true
}

// subscriberQoS constructs the exact directions the shaper owns under mode.
func subscriberQoS(ifaceName string, mode coreshaper.Mode, downloadBps, uploadBps uint64) (traffic.InterfaceQoS, error) {
	if downloadBps == 0 {
		if uploadBps == 0 {
			return traffic.InterfaceQoS{}, errors.New("subscriber download or upload rate must be positive")
		}
	}
	if !mode.Valid() {
		return traffic.InterfaceQoS{}, fmt.Errorf("subscriber shaper requires tbf, htb, or policer, got %s", mode)
	}
	qos := traffic.InterfaceQoS{
		Interface: ifaceName,
	}
	if uploadBps > 0 {
		qos.Ingress = traffic.NewPolicer(uploadBps)
	}
	if downloadBps == 0 {
		return qos, nil
	}

	switch mode {
	case coreshaper.ModeHTB:
		qos.Qdisc = traffic.Qdisc{
			Type:         traffic.QdiscHTB,
			DefaultClass: defaultClassName,
			Classes: []traffic.TrafficClass{
				{
					Name: defaultClassName,
					Rate: downloadBps,
					Ceil: downloadBps,
				},
			},
		}
	case coreshaper.ModeTBF:
		qos.Qdisc = traffic.Qdisc{
			Type:    traffic.QdiscTBF,
			RateBps: downloadBps,
		}
	case coreshaper.ModePolicer:
		qos.Egress = traffic.NewPolicer(downloadBps)
	case coreshaper.ModeUnspecified:
		return traffic.InterfaceQoS{}, fmt.Errorf("subscriber shaper requires tbf, htb, or policer, got %s", mode)
	default:
		return traffic.InterfaceQoS{}, fmt.Errorf("subscriber shaper requires tbf, htb, or policer, got %s", mode)
	}
	return qos, nil
}

// showSessions answers `show l2tp shaper`: one row per shaped subscriber
// session of either transport. A session whose limit the backend does not hold has
// no row: its not-applied warning reports it. The tunnel and session labels appear
// for an L2TP session only.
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

	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()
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
		if _, held := s.heldQoS(id); !held {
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
