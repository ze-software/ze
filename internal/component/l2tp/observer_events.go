// Design: docs/architecture/l2tp/l2tp-9-observer.md -- original-generation delivery admission
// Related: observer.go -- bounded rings and login contributors

package l2tp

import (
	"time"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/subscriberid"
	"github.com/ze-software/ze/pkg/ze"
)

type observerAdmission uint8

const (
	observerUnspecified observerAdmission = iota
	observerOpen
	observerRetained
	observerClosed
)

func validateObserverConfig(cfg observerConfig) error {
	if !cfg.Generation.IsValid() {
		return opererr.New("L2TP session monitoring could not start", "The original observation scope is absent", "ze doctor")
	}
	if cfg.MaxSessions < 0 {
		return opererr.New("L2TP session monitoring could not start", "Monitoring buffer sizes cannot be negative", "ze doctor")
	}
	if cfg.MaxLogins < 0 {
		return opererr.New("L2TP session monitoring could not start", "Monitoring buffer sizes cannot be negative", "ze doctor")
	}
	if cfg.EventRingSize < 0 {
		return opererr.New("L2TP session monitoring could not start", "Monitoring buffer sizes cannot be negative", "ze doctor")
	}
	if cfg.BucketCount < 0 {
		return opererr.New("L2TP session monitoring could not start", "Monitoring buffer sizes cannot be negative", "ze doctor")
	}
	if cfg.MaxSessions > 0 {
		if cfg.EventRingSize == 0 {
			return opererr.New("L2TP session monitoring could not start", "Enabled monitoring buffers require a positive ring size", "ze doctor")
		}
	}
	if cfg.MaxLogins > 0 {
		if cfg.BucketCount == 0 {
			return opererr.New("L2TP session monitoring could not start", "Enabled monitoring buffers require a positive ring size", "ze doctor")
		}
	}
	return nil
}

// observeEvent admits the entire delivery under the existing state lock.
// Callers MUST supply original generation and Birth; effects MUST remain inside
// this admission so Stop or a foreign delivery cannot slip between them.
func (o *Observer) observeEvent(generation l2tpevents.ObservationGeneration, ev ObserverEvent, login string) {
	if o == nil {
		return
	}
	if !generation.IsValid() {
		return
	}
	if !ev.Birth.IsValid() {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.admission == observerUnspecified {
		return
	}
	if o.admission == observerClosed {
		return
	}
	if generation != o.generation {
		return
	}
	ring := o.sessions[ev.Birth]
	entry := o.logins[login]
	if o.admission == observerRetained {
		if ring == nil {
			// A full event pool can leave a useful selected quality contributor
			// without a ring. Its first Down MUST still finish that same phase.
			if ev.Type != ObserverEventSessionDown {
				return
			}
			if entry == nil {
				return
			}
			if entry.contributor != ev.Birth {
				return
			}
			if entry.downConsumed {
				return
			}
		}
	}
	if ev.Type == ObserverEventSessionDown {
		if ring != nil {
			ring.append(ev)
			o.releaseSessionLocked(ev.Birth)
		}
		if login == "" {
			return
		}
		if entry != nil {
			if entry.contributor != ev.Birth {
				return
			}
			if entry.downConsumed {
				return
			}
			o.promoteEntry(entry)
		} else {
			var tracked bool
			if entry, tracked = o.touchLogin(login, ev.Timestamp, ev.Birth); !tracked {
				return
			}
		}
		entry.downConsumed = true
		o.stopEchoesLocked(entry, ev.Timestamp)
		entry.state = BucketStateDown
		entry.current.State = BucketStateDown
		return
	}
	o.recordEventLocked(ev)
	if login == "" {
		return
	}
	// Down was handled above; only assignment and echo change quality here.
	//exhaustive:ignore
	switch ev.Type {
	case ObserverEventSessionIPAssigned:
		entry, tracked := o.touchLogin(login, ev.Timestamp, ev.Birth)
		if !tracked {
			return
		}
		if entry.contributor != ev.Birth {
			// This session sends no echo until its network phase completes
			// (startEchoes), and its peer can answer what the last one refused.
			o.stopEchoesLocked(entry, ev.Timestamp)
			entry.echoRefused = false
		}
		entry.contributor = ev.Birth
		entry.downConsumed = false
		entry.state = BucketStateEstablished
		entry.current.State = BucketStateEstablished
	case ObserverEventEchoRTT:
		entry, tracked := o.touchLogin(login, ev.Timestamp, ev.Birth)
		if !tracked {
			return
		}
		o.maybeCloseBucket(entry, ev.Timestamp)
		entry.current.addEcho(ev.RTT)
		if entry.echoFrom.IsZero() {
			// An answer proves that PPP sends echoes. A login evicted after its
			// session came up learns it here only.
			if current, live := o.liveLoginLocked(generation, ev.Birth, login); live {
				o.startEchoesLocked(current, ev.Timestamp)
			}
		}
	}
}

// recordEventLocked requires Observer.mu and an already admitted operation.
// Callers MUST establish its original scope; this helper MUST never look up labels.
func (o *Observer) recordEventLocked(ev ObserverEvent) {
	ring := o.sessions[ev.Birth]
	if ring == nil {
		events := o.eventPool.Get()
		if events == nil {
			return
		}
		ring = newEventRing(events)
		o.sessions[ev.Birth] = ring
	}
	ring.append(ev)
}

// recordDisconnect is optional CQM history for an already captured original.
// The capture MUST validate its row first; this lane MUST never admit a closed
// observer or change login quality, and is not a command-audit receipt.
func (o *Observer) recordDisconnect(generation l2tpevents.ObservationGeneration, birth subscriberid.L2TPBirth, tid, sid uint16, actor, reason string, cause uint32) {
	if o == nil {
		return
	}
	if !generation.IsValid() {
		return
	}
	if !birth.IsValid() {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if generation != o.generation {
		return
	}
	if o.admission == observerUnspecified {
		return
	}
	if o.admission == observerClosed {
		return
	}
	o.recordEventLocked(ObserverEvent{
		Birth: birth, Timestamp: time.Now(), Type: ObserverEventDisconnectRequested,
		TunnelID: tid, SessionID: sid, Actor: actor, Reason: reason, Cause: cause,
	})
}

func (s *Subsystem) wireObserverSubscriptions(bus ze.EventBus) {
	obs := s.observer
	if obs == nil {
		return
	}
	if bus == nil {
		return
	}
	obs.addUnsub(l2tpevents.SessionUp.Subscribe(bus, func(p *l2tpevents.SessionUpPayload) {
		obs.observeEvent(p.Generation, ObserverEvent{
			Birth: p.Birth, Timestamp: time.Now(), Type: ObserverEventSessionUp,
			TunnelID: p.TunnelID, SessionID: p.SessionID,
		}, "")
	}))
	obs.addUnsub(l2tpevents.SessionDown.Subscribe(bus, func(p *l2tpevents.SessionDownPayload) {
		obs.observeEvent(p.Generation, ObserverEvent{
			Birth: p.Birth, Timestamp: time.Now(), Type: ObserverEventSessionDown,
			TunnelID: p.TunnelID, SessionID: p.SessionID,
		}, p.Username)
	}))
	obs.addUnsub(l2tpevents.SessionIPAssigned.Subscribe(bus, func(p *l2tpevents.SessionIPAssignedPayload) {
		obs.observeEvent(p.Generation, ObserverEvent{
			Birth: p.Birth, Timestamp: time.Now(), Type: ObserverEventSessionIPAssigned,
			TunnelID: p.TunnelID, SessionID: p.SessionID,
		}, p.Username)
	}))
	obs.addUnsub(l2tpevents.EchoRTT.Subscribe(bus, func(p *l2tpevents.EchoRTTPayload) {
		obs.observeEvent(p.Generation, ObserverEvent{
			Birth: p.Birth, Timestamp: time.Now(), Type: ObserverEventEchoRTT,
			TunnelID: p.TunnelID, SessionID: p.SessionID, RTT: p.RTT,
		}, p.Username)
	}))
}
