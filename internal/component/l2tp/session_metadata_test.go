package l2tp

import (
	"net"
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/internal/core/subscriberid"
)

// VALIDATES: AC-11 / A-2 -- an L2TP session on tunnel 7 session 9 and a PPPoE
// session on access index 7 with PPPoE session ID 9 hold numerically equal
// PPP label pairs, and each reads back only its own RADIUS profile
// (Framed-Pool, Filter-Id, Session-Timeout, Idle-Timeout, CoS profile) under
// its canonical subscriber ID. Clearing one leaves the other's profile.
// PREVENTS: the metadata store keyed on the (TunnelID, SessionID) pair, under
// which the second Access-Accept overwrites the first subscriber's profile and
// one teardown clears both.
func TestSessionMetadataNoCrossTransportCollision(t *testing.T) {
	const labelTunnel, labelSession = 7, 9
	birth, err := subscriberid.NewL2TPBirth()
	if err != nil {
		t.Fatal(err)
	}
	l2tpSession := subscriber.Session{ID: birth.String(), L2TPBirth: birth, AccessType: subscriber.AccessL2TP,
		TunnelID: labelTunnel, SessionID: labelSession}
	pppoeSession := subscriber.Session{ID: subscriber.SessionID(subscriber.AccessPPPoE, labelTunnel, labelSession),
		AccessType: subscriber.AccessPPPoE, AccessIfIndex: labelTunnel, PPPoESID: labelSession}
	l2tpTunnel, l2tpSID := l2tpSession.PPPKey()
	pppoeTunnel, pppoeSID := pppoeSession.PPPKey()
	if l2tpTunnel != pppoeTunnel || l2tpSID != pppoeSID {
		t.Fatalf("labels (%d, %d) and (%d, %d) differ, so the test proves no isolation", l2tpTunnel, l2tpSID, pppoeTunnel, pppoeSID)
	}

	l2tpProfile := AuthMetadata{FramedPool: "l2tp-pool", FilterID: "cos:gold", SessionTimeout: 600, IdleTimeout: 60, CoSProfile: "cos:gold"}
	pppoeProfile := AuthMetadata{FramedPool: "pppoe-pool", FilterID: "cos:bronze", SessionTimeout: 1200, IdleTimeout: 120, CoSProfile: "cos:bronze"}
	StoreSessionMetadata(l2tpSession.ID, &l2tpProfile)
	StoreSessionMetadata(pppoeSession.ID, &pppoeProfile)
	t.Cleanup(func() {
		ClearSessionMetadata(l2tpSession.ID)
		ClearSessionMetadata(pppoeSession.ID)
	})

	for _, tc := range []struct {
		access subscriber.AccessType
		id     string
		want   *AuthMetadata
	}{
		{subscriber.AccessL2TP, l2tpSession.ID, &l2tpProfile},
		{subscriber.AccessPPPoE, pppoeSession.ID, &pppoeProfile},
	} {
		got := LoadSessionMetadata(tc.id)
		if got == nil {
			t.Fatalf("%s session %q read no profile", tc.access, tc.id)
		}
		if got.FramedPool != tc.want.FramedPool {
			t.Errorf("%s Framed-Pool = %q, want %q", tc.access, got.FramedPool, tc.want.FramedPool)
		}
		if got.FilterID != tc.want.FilterID {
			t.Errorf("%s Filter-Id = %q, want %q", tc.access, got.FilterID, tc.want.FilterID)
		}
		if got.SessionTimeout != tc.want.SessionTimeout {
			t.Errorf("%s Session-Timeout = %d, want %d", tc.access, got.SessionTimeout, tc.want.SessionTimeout)
		}
		if got.IdleTimeout != tc.want.IdleTimeout {
			t.Errorf("%s Idle-Timeout = %d, want %d", tc.access, got.IdleTimeout, tc.want.IdleTimeout)
		}
		if got.CoSProfile != tc.want.CoSProfile {
			t.Errorf("%s CoS profile = %q, want %q", tc.access, got.CoSProfile, tc.want.CoSProfile)
		}
	}

	ClearSessionMetadata(pppoeSession.ID)
	if LoadSessionMetadata(pppoeSession.ID) != nil {
		t.Fatal("cleared PPPoE profile is still readable")
	}
	kept := LoadSessionMetadata(l2tpSession.ID)
	if kept == nil {
		t.Fatal("clearing the PPPoE profile removed the L2TP profile")
	}
	if kept.FramedPool != l2tpProfile.FramedPool {
		t.Fatalf("L2TP Framed-Pool after PPPoE clear = %q, want %q", kept.FramedPool, l2tpProfile.FramedPool)
	}
}

func TestStoreAndLoadSessionMetadata(t *testing.T) {
	meta := &AuthMetadata{
		FramedIP:            netip.MustParseAddr("10.0.0.5"),
		FramedNetmask:       net.CIDRMask(32, 32),
		FramedPool:          "gold",
		SessionTimeout:      600,
		IdleTimeout:         120,
		FilterID:            "rate:20M/5M",
		AcctInterimInterval: 60,
	}
	StoreSessionMetadata(subscriber.SessionID(subscriber.AccessL2TP, uint64(1), 2), meta)
	defer ClearSessionMetadata(subscriber.SessionID(subscriber.AccessL2TP, uint64(1), 2))

	got := LoadSessionMetadata(subscriber.SessionID(subscriber.AccessL2TP, uint64(1), 2))
	if got == nil {
		t.Fatal("expected metadata, got nil")
	}
	if got.FramedIP != meta.FramedIP {
		t.Errorf("FramedIP = %v, want %v", got.FramedIP, meta.FramedIP)
	}
	if got.FramedPool != "gold" {
		t.Errorf("FramedPool = %q, want %q", got.FramedPool, "gold")
	}
	if got.SessionTimeout != 600 {
		t.Errorf("SessionTimeout = %d, want 600", got.SessionTimeout)
	}
}

func TestLoadSessionMetadataMultipleConsumers(t *testing.T) {
	StoreSessionMetadata(subscriber.SessionID(subscriber.AccessL2TP, uint64(3), 4), &AuthMetadata{FramedPool: "silver"})
	defer ClearSessionMetadata(subscriber.SessionID(subscriber.AccessL2TP, uint64(3), 4))

	got := LoadSessionMetadata(subscriber.SessionID(subscriber.AccessL2TP, uint64(3), 4))
	if got == nil {
		t.Fatal("first load should return metadata")
	}

	got2 := LoadSessionMetadata(subscriber.SessionID(subscriber.AccessL2TP, uint64(3), 4))
	if got2 == nil {
		t.Fatal("second load should also return metadata (multiple consumers)")
	}
	if got2.FramedPool != "silver" {
		t.Errorf("FramedPool = %q, want %q", got2.FramedPool, "silver")
	}
}

func TestLoadSessionMetadataNotStored(t *testing.T) {
	got := LoadSessionMetadata(subscriber.SessionID(subscriber.AccessL2TP, uint64(99), 99))
	if got != nil {
		t.Error("expected nil for unstored session")
	}
}

func TestStoreNilMetadata(t *testing.T) {
	StoreSessionMetadata(subscriber.SessionID(subscriber.AccessL2TP, uint64(5), 6), nil)
	got := LoadSessionMetadata(subscriber.SessionID(subscriber.AccessL2TP, uint64(5), 6))
	if got != nil {
		t.Error("expected nil after storing nil metadata")
	}
}

func TestClearSessionMetadata(t *testing.T) {
	StoreSessionMetadata(subscriber.SessionID(subscriber.AccessL2TP, uint64(7), 8), &AuthMetadata{SessionTimeout: 300})
	ClearSessionMetadata(subscriber.SessionID(subscriber.AccessL2TP, uint64(7), 8))
	got := LoadSessionMetadata(subscriber.SessionID(subscriber.AccessL2TP, uint64(7), 8))
	if got != nil {
		t.Error("expected nil after clear")
	}
}

// TestStoreAndLoadSessionMetadataFramedIPNegotiated verifies that the
// peer-negotiated Framed-IP-Address flag survives storage independently of a
// pinned FramedIP address.
func TestStoreAndLoadSessionMetadataFramedIPNegotiated(t *testing.T) {
	id := subscriber.SessionID(subscriber.AccessL2TP, uint64(9), 10)
	StoreSessionMetadata(id, &AuthMetadata{FramedIPNegotiated: true})
	defer ClearSessionMetadata(id)

	got := LoadSessionMetadata(id)
	if got == nil {
		t.Fatal("expected metadata, got nil")
	}
	if !got.FramedIPNegotiated {
		t.Error("FramedIPNegotiated = false, want true")
	}
	if got.FramedIP.IsValid() {
		t.Errorf("FramedIP = %v, want zero/invalid when peer-negotiated", got.FramedIP)
	}
}
