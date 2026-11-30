// Design: docs/architecture/traffic/cos-dynamic.md -- explicit synthetic fixture births
//go:build ze_l2tp

package cos

import (
	"fmt"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/core/subscriberid"
)

// Existing synthetic fixtures each declare one original owner by these labels.
// This deterministic fixture constructor is not used by production admission.
// Distinct-birth/equal-label regressions provide their explicit values directly.
func fixtureCoSBirth(tunnelID, sessionID uint16) subscriberid.L2TPBirth {
	birth, err := subscriberid.ParseL2TPBirth(fmt.Sprintf("l2tp-000000000000000100000000%04x%04x", tunnelID, sessionID))
	if err != nil {
		panic(err)
	}
	return birth
}

// fixtureCoSID is the canonical subscriber ID of the synthetic L2TP session:
// the text of its packed Birth, as the L2TP reactor issues it.
func fixtureCoSID(tunnelID, sessionID uint16) string {
	return fixtureCoSBirth(tunnelID, sessionID).String()
}

func fixtureCoSKey(tunnelID, sessionID uint16) sessionKey {
	return sessionKey{id: fixtureCoSID(tunnelID, sessionID)}
}

// l2tpFixtureID names an L2TP fixture session: the ID the payload carries,
// else its Birth's text, else the synthetic session its labels declare.
func l2tpFixtureID(id string, birth subscriberid.L2TPBirth, tunnelID, sessionID uint16) string {
	if id != "" {
		return id
	}
	if birth.IsValid() {
		return birth.String()
	}
	return fixtureCoSID(tunnelID, sessionID)
}

// l2tpCoSUp builds the subscriber session-up the L2TP bridge publishes for an
// L2TP session (subscriberBridge.onSessionUp). CoS reads the subscriber
// namespace alone, so an L2TP fixture session reaches it this way.
func l2tpCoSUp(p l2tpevents.SessionUpPayload) *subevents.SessionUpPayload {
	return &subevents.SessionUpPayload{Session: subscriber.Session{
		ID: l2tpFixtureID(p.SubscriberID, p.Birth, p.TunnelID, p.SessionID), L2TPBirth: p.Birth,
		AccessType: subscriber.AccessL2TP, State: subscriber.StateActive,
		TunnelID: p.TunnelID, SessionID: p.SessionID,
		PppInterface: p.Interface, AccessInterface: p.AccessInterface,
	}}
}

// l2tpCoSDown builds the subscriber session-down the L2TP bridge publishes
// (subscriberBridge.onSessionDown).
func l2tpCoSDown(p l2tpevents.SessionDownPayload) *subevents.SessionDownPayload {
	return &subevents.SessionDownPayload{
		Session: subscriber.Session{
			ID: l2tpFixtureID(p.SubscriberID, p.Birth, p.TunnelID, p.SessionID), L2TPBirth: p.Birth,
			AccessType: subscriber.AccessL2TP, State: subscriber.StateTerminating,
			TunnelID: p.TunnelID, SessionID: p.SessionID, Username: p.Username,
		},
		Reason: "session-down",
	}
}

// cosChangeFixture names the L2TP fixture session a CoA-Request changed by its
// labels; l2tpCoSChange turns it into the subscriber event the CoA listener
// publishes (applySubscriberCoA), which names the session by canonical ID.
type cosChangeFixture struct {
	Birth           subscriberid.L2TPBirth
	SubscriberID    string
	TunnelID        uint16
	SessionID       uint16
	AccessInterface string
	ProfileName     string
}

func l2tpCoSChange(f cosChangeFixture) *subevents.SessionCoSChangePayload {
	return &subevents.SessionCoSChangePayload{
		SessionID:       l2tpFixtureID(f.SubscriberID, f.Birth, f.TunnelID, f.SessionID),
		AccessInterface: f.AccessInterface,
		ProfileName:     f.ProfileName,
	}
}
