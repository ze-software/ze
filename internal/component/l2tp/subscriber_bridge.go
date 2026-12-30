// Design: docs/architecture/l2tp/subscriber-session-model.md -- L2TP subscriber event bridge
// Related: reactor_kernel.go -- emits L2TP session events

package l2tp

import (
	"log/slog"
	"net/netip"
	"slices"
	"time"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/ze"
)

type subscriberBridge struct {
	registry *subscriber.Registry
	bus      ze.EventBus
	logger   *slog.Logger
	unsubs   []func()
}

func newSubscriberBridge(registry *subscriber.Registry, bus ze.EventBus, logger *slog.Logger) *subscriberBridge {
	b := &subscriberBridge{
		registry: registry,
		bus:      bus,
		logger:   logger,
	}
	b.subscribe()
	return b
}

func (b *subscriberBridge) subscribe() {
	b.unsubs = append(b.unsubs,
		l2tpevents.SessionUp.Subscribe(b.bus, b.onSessionUp),
		l2tpevents.SessionDown.Subscribe(b.bus, b.onSessionDown),
		l2tpevents.SessionIPAssigned.Subscribe(b.bus, b.onSessionIPAssigned),
		l2tpevents.SessionIPReleased.Subscribe(b.bus, b.onSessionIPReleased),
		subevents.SessionAuthResult.Subscribe(b.bus, b.onAuthResult),
	)
}

func (b *subscriberBridge) stop() {
	for _, unsub := range b.unsubs {
		unsub()
	}
	b.unsubs = nil
}

// stopSubscriberNotices releases the subscriptions after the reactors and PPP
// drivers finish publishing their last session-down notices.
func (s *Subsystem) stopSubscriberNotices() {
	if s.subBridge != nil {
		s.subBridge.stop()
		s.subBridge = nil
	}
	if s.routeSubscriber != nil {
		s.routeSubscriber.Stop()
		s.routeSubscriber = nil
	}
}

func (b *subscriberBridge) onSessionUp(p *l2tpevents.SessionUpPayload) {
	if !p.Birth.IsValid() {
		reportSessionBirthRefusal(b.logger, "subscriber session-up", p.TunnelID, p.SessionID)
		return
	}
	if err := subscriber.RequireID(b.logger, p.SubscriberID); err != nil {
		return
	}
	id := p.SubscriberID
	sess, _ := b.registry.Get(id)
	wasActive := sess.State == subscriber.StateActive
	sess.ID = id
	sess.L2TPBirth = p.Birth
	sess.AccessType = subscriber.AccessL2TP
	sess.State = subscriber.StateActive
	sess.TunnelID = p.TunnelID
	sess.SessionID = p.SessionID
	sess.PppInterface = p.Interface
	sess.PppIfIndex = p.IfIndex
	sess.AccessInterface = p.AccessInterface
	// ActivatedAt is the first activation: an entry already active keeps
	// its own, so the published session and the registry agree on it.
	if !wasActive {
		sess.ActivatedAt = time.Now()
	}
	if meta := LoadSessionMetadata(id); meta != nil {
		sess.PoolName = meta.FramedPool
	}
	b.registry.Add(&sess)
	if !wasActive {
		subscriber.RecordSessionUp(subscriber.AccessL2TP)
	}

	if _, err := subevents.SessionUp.Emit(b.bus, &subevents.SessionUpPayload{
		Session: sess,
	}); err != nil {
		b.logger.Warn("l2tp: subscriber session-up emit failed", "error", err)
	}
}

// onSessionDown removes the subscriber entry and re-publishes the down on the
// subscriber namespace.
//
// The event is published even when the registry holds no session: an address
// can be allocated before its NCP completes, and the pool releases it on this
// event. One ended network lifetime publishes one subscriber session-down:
// when an LCP-down already published it and LCP has not opened since
// (NetworkWithdrawn), the registry holds nothing and no address can have been
// requested for the subscriber, so the removal's down is not published again.
func (b *subscriberBridge) onSessionDown(p *l2tpevents.SessionDownPayload) {
	if !p.Birth.IsValid() {
		reportSessionBirthRefusal(b.logger, "subscriber session-down", p.TunnelID, p.SessionID)
		return
	}
	if err := subscriber.RequireID(b.logger, p.SubscriberID); err != nil {
		return
	}
	id := p.SubscriberID
	sess, ok := b.registry.Get(id)
	if !ok {
		if p.NetworkWithdrawn {
			return // the LCP-down published this network lifetime's session-down
		}
		sess = subscriber.Session{
			ID:         id,
			L2TPBirth:  p.Birth,
			AccessType: subscriber.AccessL2TP,
			TunnelID:   p.TunnelID,
			SessionID:  p.SessionID,
			Username:   p.Username,
		}
	}
	wasActive := sess.State == subscriber.StateActive
	sess.State = subscriber.StateTerminating
	b.registry.Remove(id)
	if wasActive {
		subscriber.RecordSessionDown(subscriber.AccessL2TP)
	}

	if _, err := subevents.SessionDown.Emit(b.bus, &subevents.SessionDownPayload{
		Session: sess,
		Reason:  "session-down",
		// The reactor named the cause; accounting reports it on the Stop.
		Cause:           p.Cause,
		NetworkLifetime: p.NetworkLifetime,
	}); err != nil {
		b.logger.Warn("l2tp: subscriber session-down emit failed", "error", err)
	}
}

func (b *subscriberBridge) onAuthResult(p *subevents.SessionAuthResultPayload) {
	if p.SessionID == "" || !p.Accept {
		return
	}
	sess, ok := b.registry.Get(p.SessionID)
	if !ok {
		return
	}
	if p.Username != "" {
		sess.Username = p.Username
	}
	b.registry.Add(&sess)
}

func (b *subscriberBridge) onSessionIPAssigned(p *l2tpevents.SessionIPAssignedPayload) {
	if !p.Birth.IsValid() {
		reportSessionBirthRefusal(b.logger, "subscriber address assignment", p.TunnelID, p.SessionID)
		return
	}
	if err := subscriber.RequireID(b.logger, p.SubscriberID); err != nil {
		return
	}
	var addr netip.Addr
	if p.PeerAddr != "" {
		var err error
		addr, err = netip.ParseAddr(p.PeerAddr)
		if err != nil || !addr.Is4() {
			b.logger.Warn("l2tp: invalid assigned subscriber IPv4 address", "address", p.PeerAddr, "error", err)
			return
		}
	}
	if !addr.IsValid() && p.InterfaceID == [8]byte{} {
		b.logger.Warn("l2tp: IP-assigned event has no address or interface identifier")
		return
	}
	id := p.SubscriberID
	sess, ok := b.registry.Get(id)
	if !ok {
		sess = subscriber.Session{
			ID: id, AccessType: subscriber.AccessL2TP,
			L2TPBirth: p.Birth,
			State:     subscriber.StateConfiguring,
			TunnelID:  p.TunnelID, SessionID: p.SessionID,
		}
	}
	sess.Username = p.Username
	sess.PppInterface = p.PppInterface
	if addr.Is4() {
		sess.IPv4Addr = addr
		sess.DNSPrimary = p.DNSPrimary
		sess.DNSSecondary = p.DNSSecondary
	}
	if p.InterfaceID != [8]byte{} {
		sess.IPv6InterfaceID = p.InterfaceID
	}
	b.registry.Add(&sess)

	if _, err := subevents.SessionIPAssigned.Emit(b.bus, &subevents.SessionIPAssignedPayload{
		Session:      sess,
		Address:      addr,
		FramedRoutes: slices.Clone(p.FramedRoutes),
		// Accounting measures from PPP's baseline and reports the L2TP
		// Calling Number as Calling-Station-Id, both carried unchanged.
		NetworkLifetime:  p.NetworkLifetime,
		BaselineCounters: p.BaselineCounters,
		CallingStationID: p.CallingStationID,
	}); err != nil {
		b.logger.Warn("l2tp: subscriber session-ip-assigned emit failed", "error", err)
	}
}

// onSessionIPReleased clears the released family from the registry entry and
// re-publishes the release on the subscriber namespace, where the route
// observer removes that family's routes. The next assignment of the family
// sets the fields again. An entry the registry no longer holds is not
// recreated: the release still reaches the observer under the session's ID.
func (b *subscriberBridge) onSessionIPReleased(p *l2tpevents.SessionIPReleasedPayload) {
	if !p.Birth.IsValid() {
		reportSessionBirthRefusal(b.logger, "subscriber family release", p.TunnelID, p.SessionID)
		return
	}
	if err := subscriber.RequireID(b.logger, p.SubscriberID); err != nil {
		return
	}
	id := p.SubscriberID
	sess, ok := b.registry.Get(id)
	if !ok {
		sess = subscriber.Session{
			ID: id, AccessType: subscriber.AccessL2TP,
			L2TPBirth: p.Birth,
			TunnelID:  p.TunnelID, SessionID: p.SessionID,
		}
	}
	subevents.ClearReleasedFamily(&sess, p.Family)
	if ok {
		b.registry.Add(&sess)
	}
	if _, err := subevents.SessionIPReleased.Emit(b.bus, &subevents.SessionIPReleasedPayload{
		Session:         sess,
		Family:          p.Family,
		NetworkLifetime: p.NetworkLifetime,
	}); err != nil {
		b.logger.Warn("l2tp: subscriber session-ip-released emit failed",
			"code", diagnostic.CodeDoctorInternalDefect, "fix", "ze show doctor", "error", err)
	}
}
