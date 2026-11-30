//go:build linux

// Design: docs/architecture/l2tp/subscriber-session-model.md
// RFC 1661 Section 3.4 and RFC 2516 Section 5.5: an LCP restart retains
// the PPPoE transport; only final teardown sends PADT.
package pppoe

import (
	"context"
	"net/netip"
	"os"
	"os/exec"
	"testing"
	"time"

	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/core/metrics"
)

var pppoeLifetimeMetrics = metrics.NewPrometheusRegistry()

// Subscriber metrics are bound once per process without a reset API. Isolate
// metric-reading scenarios from package test order and other registries.
func isolatedPPPoELifetime(t *testing.T) bool {
	t.Helper()
	const key = "ZE_PPPOE_SUBSCRIBER_LIFETIME_TEST"
	if os.Getenv(key) == t.Name() {
		return true
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$", "-test.count=1", "-test.timeout=30s")
	cmd.Env = append(os.Environ(), key+"="+t.Name())
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "isolated subscriber lifecycle:\n%s", output)
	return false
}

func pppoeActiveSubscribers(t *testing.T) float64 {
	t.Helper()
	subscriber.BindMetrics(pppoeLifetimeMetrics)
	gauge := pppoeLifetimeMetrics.GaugeVec("ze_subscriber_sessions", "Number of active subscriber sessions.", []string{"access_type"}).With(string(subscriber.AccessPPPoE))
	var sample dto.Metric
	writer, ok := gauge.(interface{ Write(*dto.Metric) error })
	require.True(t, ok, "gauge %T cannot write a dto.Metric", gauge)
	require.NoError(t, writer.Write(&sample))
	return sample.GetGauge().GetValue()
}

// VALIDATES: an LCP restart before SessionUp ends the network lifetime and the
// same SID carries a reauthenticated one; an established session's LCP
// renegotiation keeps its subscriber, authorization and addresses, and a peer
// Terminate-Request then ends that active lifetime through LCPDown while the
// SID survives.
// PREVENTS: dropping assignments received before SessionUp, overwriting the
// other family, treating LCPDown as informational, retaining authorization,
// withdrawing an established subscriber on renegotiation, and decrementing
// active subscribers for a lifetime that never became active.
func TestPPPoESubscriberNetworkLifetime(t *testing.T) {
	if !isolatedPPPoELifetime(t) {
		return
	}
	for _, activateFirst := range []bool{true, false} {
		name := "active"
		if !activateFirst {
			name = "configuring"
		}
		t.Run(name, func(t *testing.T) {
			const ifIndex = 431
			bus := newRecordBus()
			sub := newTestSubsystem(t, bus, ifIndex)
			server := sub.servers[ifIndex]
			peerMAC := [EthALen]byte{2, 0, 0, 0, 4, 31}
			sid, transportFD := newPADTSessionWithIdentity(t, server, peerMAC, "ppp43")
			transport := server.sessions.Lookup(sid)
			transport.IfName = "eth0"
			id := pppoeSessionID(ifIndex, sid)
			t.Cleanup(func() { subscriber.DefaultRegistry.Remove(id) })
			t.Cleanup(func() { l2tp.ClearSessionMetadata(subscriber.SessionID(subscriber.AccessPPPoE, uint64(ifIndex), sid)) })
			var discovery [][]byte
			server.sendFrameFn = func(frame []byte) { discovery = append(discovery, append([]byte(nil), frame...)) }
			var up []subscriber.Session
			var down []subscriber.Session
			subevents.SessionUp.Subscribe(bus, func(p *subevents.SessionUpPayload) {
				registered, ok := subscriber.DefaultRegistry.Get(id)
				require.True(t, ok, "registry insertion must precede session-up publication")
				require.Equal(t, p.Session, registered)
				up = append(up, p.Session)
			})
			subevents.SessionDown.Subscribe(bus, func(p *subevents.SessionDownPayload) {
				_, ok := subscriber.DefaultRegistry.Get(id)
				require.False(t, ok, "registry removal must precede withdrawal publication")
				down = append(down, p.Session)
			})
			baseline := pppoeActiveSubscribers(t)
			owner := fixtureCurrentStart(t, server, transport, &fixtureCurrentStartConfig{method: ppp.AuthMethodCHAPMD5, dual: true})
			owner.authenticate(t, &fixtureCurrentAuthConfig{username: "old-user"})
			key := pendingAuthFor(owner.control)
			sub.pendingAuth.Store(key, pendingAuthInfo{username: "pending-user", authMethod: "chap-md5"})
			l2tp.StoreSessionMetadata(subscriber.SessionID(subscriber.AccessPPPoE, uint64(ifIndex), sid), &l2tp.AuthMetadata{FilterID: "rate:20mbit/5mbit", FramedPool: "old-pool"})
			first := ppp.EventSessionIPAssigned{
				TunnelID: ifIndex, SessionID: sid, Family: ppp.AddressFamilyIPv4, Username: "old-user",
				Peer:       netip.MustParseAddr("192.0.2.43"),
				DNSPrimary: netip.MustParseAddr("192.0.2.53"), DNSSecondary: netip.MustParseAddr("192.0.2.54"),
			}
			firstV6 := ppp.EventSessionIPAssigned{TunnelID: ifIndex, SessionID: sid, Family: ppp.AddressFamilyIPv6, Username: "old-user", InterfaceID: [8]byte{2, 0, 0, 0, 0, 0, 0, 43}}
			owner.allocate(t, first)
			first = owner.assigned(t, first)
			sub.handlePPPEvent(first)
			configured, ok := subscriber.DefaultRegistry.Get(id)
			require.True(t, ok, "IPCP assignment before SessionUp must be retained")
			require.Equal(t, subscriber.StateConfiguring, configured.State)
			require.Equal(t, first.Peer, configured.IPv4Addr)
			require.Equal(t, first.DNSPrimary, configured.DNSPrimary)
			require.Equal(t, first.DNSSecondary, configured.DNSSecondary)
			require.Equal(t, "old-user", configured.Username)
			require.Equal(t, baseline, pppoeActiveSubscribers(t))
			// finish ends the session as the peer's teardown does and checks
			// that the withdrawal carries last, the final lifetime's IPv4.
			finish := func(last ppp.EventSessionIPAssigned, downs int) {
				t.Helper()
				sub.handlePPPEvent(owner.down(t))
				require.Nil(t, server.sessions.Lookup(sid))
				_, ok := subscriber.DefaultRegistry.Get(id)
				require.False(t, ok)
				require.Nil(t, l2tp.LoadSessionMetadata(subscriber.SessionID(subscriber.AccessPPPoE, uint64(ifIndex), sid)))
				require.Len(t, down, downs)
				require.Equal(t, last.Peer, down[downs-1].IPv4Addr)
				require.Equal(t, baseline, pppoeActiveSubscribers(t))
				_, err := unix.Write(transportFD, []byte("PPP after SessionDown"))
				require.ErrorIs(t, err, unix.EBADF, "final teardown must close the transport")
				require.Len(t, discovery, 1)
				packet, err := ParseDiscovery(discovery[0])
				require.NoError(t, err)
				require.Equal(t, CodePADT, packet.Code)
				require.Equal(t, sid, packet.SID)
				require.Equal(t, peerMAC, packet.DstMAC)
			}
			if activateFirst {
				firstV6 = owner.assigned(t, firstV6)
				sub.handlePPPEvent(firstV6)
				sub.handlePPPEvent(owner.up(t))
				require.Len(t, up, 1)
				assertPPPoELifetimeAddresses(t, &up[0], first, firstV6)
				require.Equal(t, uint64(20_000_000), up[0].DownloadRate)
				require.Equal(t, uint64(5_000_000), up[0].UploadRate)
				require.Equal(t, baseline+1, pppoeActiveSubscribers(t))

				// An established session's LCP renegotiation keeps the
				// subscriber, its authorization and its addresses; its network
				// ends only with the session.
				registered, ok := subscriber.DefaultRegistry.Get(id)
				require.True(t, ok)
				owner.renegotiate(t, sub.handlePPPEvent, []ppp.EventSessionIPAssigned{first, firstV6})
				renegotiated, ok := subscriber.DefaultRegistry.Get(id)
				require.True(t, ok, "an LCP renegotiation must keep the subscriber")
				assertPPPoELifetimeAddresses(t, &renegotiated, first, firstV6)
				require.Equal(t, "old-user", renegotiated.Username)
				require.Equal(t, registered.ActivatedAt, renegotiated.ActivatedAt)
				require.Equal(t, uint64(20_000_000), renegotiated.DownloadRate)
				require.Len(t, up, 1, "an LCP renegotiation must not publish a second session-up")
				require.Empty(t, down, "an LCP renegotiation must not withdraw the subscriber")
				require.Equal(t, baseline+1, pppoeActiveSubscribers(t))
				require.NotNil(t, l2tp.LoadSessionMetadata(subscriber.SessionID(subscriber.AccessPPPoE, uint64(ifIndex), sid)), "an LCP renegotiation must keep the authorization")
				require.Same(t, transport, server.sessions.Lookup(sid))
				require.Empty(t, discovery, "an LCP renegotiation must not send PADT")

				// A peer Terminate-Request ends the established network
				// lifetime: the LCP-down of an active lifetime withdraws the
				// subscriber and keeps the PPPoE session.
				sub.handlePPPEvent(owner.terminate(t))
				_, ok = subscriber.DefaultRegistry.Get(id)
				require.False(t, ok, "LCPDown must withdraw the old subscriber")
				require.Nil(t, l2tp.LoadSessionMetadata(subscriber.SessionID(subscriber.AccessPPPoE, uint64(ifIndex), sid)), "old authorization must not survive the ended network lifetime")
				_, pending := sub.pendingAuth.Load(key)
				require.False(t, pending, "the ended lifetime must release its pending authorization")
				require.Len(t, down, 1)
				tidDown, sidDown := down[0].PPPKey()
				require.Equal(t, uint16(ifIndex), tidDown)
				require.Equal(t, sid, sidDown)
				require.Equal(t, first.Peer, down[0].IPv4Addr)
				require.Equal(t, baseline, pppoeActiveSubscribers(t), "active withdrawal must return active subscribers to the baseline")
				require.Same(t, transport, server.sessions.Lookup(sid), "LCP-down must retain the SID")
				_, err := unix.Write(transportFD, []byte("LCP Terminate-Ack"))
				require.NoError(t, err, "LCP-down must leave the transport writable")
				require.Empty(t, discovery, "network withdrawal must not send PADT")
				owner.read(t, ppp.ProtoLCP, ppp.LCPTerminateAck)
				finish(first, 1)
				return
			}

			sub.handlePPPEvent(owner.restart(t))
			_, ok = subscriber.DefaultRegistry.Get(id)
			require.False(t, ok, "LCPDown must withdraw the old subscriber")
			require.Nil(t, l2tp.LoadSessionMetadata(subscriber.SessionID(subscriber.AccessPPPoE, uint64(ifIndex), sid)), "old authorization must not survive replacement authentication")
			_, pending := sub.pendingAuth.Load(key)
			require.False(t, pending, "incomplete lifetime must release its pending authorization")
			require.Len(t, down, 1)
			tidDown, sidDown := down[0].PPPKey()
			require.Equal(t, uint16(ifIndex), tidDown)
			require.Equal(t, sid, sidDown)
			require.Equal(t, first.Peer, down[0].IPv4Addr)
			require.Equal(t, baseline, pppoeActiveSubscribers(t), "configuring withdrawal must not decrement active subscribers")
			require.Same(t, transport, server.sessions.Lookup(sid), "LCP restart must retain the SID")
			_, err := unix.Write(transportFD, []byte("LCP Configure-Request"))
			require.NoError(t, err, "LCP restart must leave the transport writable")
			require.Empty(t, discovery, "network withdrawal must not send PADT")

			// Reuse the same SID and interface with fresh authorization and
			// reversed NCP completion order.
			sub.pendingAuth.Store(key, pendingAuthInfo{username: "pending-replacement", authMethod: "pap"})
			l2tp.StoreSessionMetadata(subscriber.SessionID(subscriber.AccessPPPoE, uint64(ifIndex), sid), &l2tp.AuthMetadata{FilterID: "rate:30mbit/7mbit", FramedPool: "new-pool"})
			second := first
			second.Username = "new-user"
			second.Peer = netip.MustParseAddr("192.0.2.44")
			second.DNSPrimary = netip.MustParseAddr("198.51.100.53")
			second.DNSSecondary = netip.MustParseAddr("198.51.100.54")
			secondV6 := firstV6
			secondV6.Username = "new-user"
			secondV6.InterfaceID = [8]byte{2, 0, 0, 0, 0, 0, 0, 44}
			owner.reopen(t)
			owner.authenticate(t, &fixtureCurrentAuthConfig{username: "new-user"})
			owner.allocate(t, second)
			secondV6 = owner.assigned(t, secondV6)
			sub.handlePPPEvent(secondV6)
			configured, ok = subscriber.DefaultRegistry.Get(id)
			require.True(t, ok)
			require.Equal(t, subscriber.StateConfiguring, configured.State)
			require.Equal(t, secondV6.InterfaceID, configured.IPv6InterfaceID)
			second = owner.assigned(t, second)
			sub.handlePPPEvent(second)
			sub.handlePPPEvent(owner.up(t))
			latest := up[len(up)-1]
			assertPPPoELifetimeAddresses(t, &latest, second, secondV6)
			require.Equal(t, "new-user", latest.Username)
			require.Equal(t, "pap", latest.AuthMethod)
			require.Equal(t, uint64(30_000_000), latest.DownloadRate)
			require.Equal(t, uint64(7_000_000), latest.UploadRate)
			require.Equal(t, baseline+1, pppoeActiveSubscribers(t))

			finish(second, 2)
		})
	}
}

func assertPPPoELifetimeAddresses(t *testing.T, sess *subscriber.Session, v4, v6 ppp.EventSessionIPAssigned) {
	t.Helper()
	require.Equal(t, subscriber.StateActive, sess.State)
	require.Equal(t, v4.Peer, sess.IPv4Addr)
	require.Equal(t, v4.DNSPrimary, sess.DNSPrimary)
	require.Equal(t, v4.DNSSecondary, sess.DNSSecondary)
	require.Equal(t, v6.InterfaceID, sess.IPv6InterfaceID)
}

// PREVENTS: invalid or unowned assignments manufacturing subscriber state.
func TestPPPoESubscriberRejectsUnusableAssignments(t *testing.T) {
	const ifIndex = 441
	bus := newRecordBus()
	sub := newTestSubsystem(t, bus, ifIndex)
	sid, _ := newPADTSession(t, sub.servers[ifIndex], [EthALen]byte{2, 0, 0, 0, 4, 41})
	publications := 0
	subevents.SessionIPAssigned.Subscribe(bus, func(*subevents.SessionIPAssignedPayload) { publications++ })
	for _, event := range []ppp.EventSessionIPAssigned{
		{TunnelID: ifIndex, SessionID: sid, Family: ppp.AddressFamilyIPv4},
		{TunnelID: ifIndex, SessionID: sid, Family: ppp.AddressFamilyIPv6},
		{TunnelID: ifIndex, SessionID: sid, Family: ppp.AddressFamilyIPv4, Peer: netip.MustParseAddr("2001:db8::99")},
		{TunnelID: ifIndex, SessionID: sid + 1, Family: ppp.AddressFamilyIPv4, Peer: netip.MustParseAddr("192.0.2.99")},
		{TunnelID: ifIndex + 1, SessionID: sid, Family: ppp.AddressFamilyIPv4, Peer: netip.MustParseAddr("192.0.2.99")},
	} {
		id := pppoeSessionID(int(event.TunnelID), event.SessionID)
		t.Cleanup(func() { subscriber.DefaultRegistry.Remove(id) })
		// Invalid values are injected into a genuine outstanding assignment.
		// Foreign labels use a genuinely different admission, because wire
		// TunnelID alone is no longer a subscriber authority.
		emitter := sub.servers[ifIndex]
		session := emitter.sessions.Lookup(sid)
		if event.TunnelID != ifIndex || event.SessionID != sid {
			emitter = &InterfaceServer{ifIndex: int(event.TunnelID), sessions: newSessionTable("foreign", 1)}
			session = &Session{SID: event.SessionID, State: StateSession, Opened: fixtureOpened(t, "foreign")}
			if err := emitter.sessions.Add(session); err != nil {
				t.Fatal(err)
			}
		}
		owner := fixtureCurrentStart(t, emitter, session, &fixtureCurrentStartConfig{method: ppp.AuthMethodNone, dual: true})
		owner.authenticate(t, &fixtureCurrentAuthConfig{username: ""})
		valid := ppp.EventSessionIPAssigned{Family: ppp.AddressFamilyIPv4, Peer: netip.MustParseAddr("192.0.2.99")}
		owner.allocate(t, valid)
		actual := owner.assigned(t, valid)
		actual.TunnelID = event.TunnelID
		actual.SessionID = event.SessionID
		actual.Family = event.Family
		actual.Peer = event.Peer
		actual.InterfaceID = event.InterfaceID
		sub.handlePPPEvent(actual)
		_, ok := subscriber.DefaultRegistry.Get(id)
		require.False(t, ok, "unusable assignment must not create a subscriber")
	}
	require.Equal(t, 0, publications)
}

// This mid-lifetime fixture separates LCPDown discrimination from the old
// consumer's independent failure to retain assignments before SessionUp.
func TestPPPoESubscriberLCPDownWithdrawsPublishedLifetime(t *testing.T) {
	if !isolatedPPPoELifetime(t) {
		return
	}
	const ifIndex = 461
	bus := newRecordBus()
	sub := newTestSubsystem(t, bus, ifIndex)
	server := sub.servers[ifIndex]
	sid, fd := newPADTSession(t, server, [EthALen]byte{2, 0, 0, 0, 4, 61})
	id := pppoeSessionID(ifIndex, sid)
	addr := netip.MustParseAddr("192.0.2.46")
	subscriber.DefaultRegistry.Add(&subscriber.Session{
		ID: id, AccessType: subscriber.AccessPPPoE, PPPoESID: sid,
		AccessIfIndex: ifIndex, State: subscriber.StateConfiguring, IPv4Addr: addr,
	})
	t.Cleanup(func() { subscriber.DefaultRegistry.Remove(id) })
	l2tp.StoreSessionMetadata(subscriber.SessionID(subscriber.AccessPPPoE, uint64(ifIndex), sid), &l2tp.AuthMetadata{FilterID: "rate:20mbit/5mbit"})
	t.Cleanup(func() { l2tp.ClearSessionMetadata(subscriber.SessionID(subscriber.AccessPPPoE, uint64(ifIndex), sid)) })
	owner := fixtureCurrentStart(t, server, server.sessions.Lookup(sid), &fixtureCurrentStartConfig{method: ppp.AuthMethodNone, dual: true})
	owner.authenticate(t, &fixtureCurrentAuthConfig{username: ""})
	// Reach the genuine configuring NCP phase before asking LCP to restart.
	// Neither family is acknowledged, so this lifetime remains inactive.
	owner.allocate(t, ppp.EventSessionIPAssigned{Peer: addr})
	key := pendingAuthFor(owner.control)
	sub.pendingAuth.Store(key, pendingAuthInfo{username: "old-user", authMethod: "pap"})
	var down []subscriber.Session
	subevents.SessionDown.Subscribe(bus, func(p *subevents.SessionDownPayload) { down = append(down, p.Session) })
	var sent [][]byte
	server.sendFrameFn = func(frame []byte) { sent = append(sent, append([]byte(nil), frame...)) }
	baseline := pppoeActiveSubscribers(t)

	sub.handlePPPEvent(owner.restart(t))
	require.Len(t, down, 1, "LCPDown must publish the existing subscriber withdrawal")
	require.Equal(t, addr, down[0].IPv4Addr)
	_, ok := subscriber.DefaultRegistry.Get(id)
	require.False(t, ok)
	require.Nil(t, l2tp.LoadSessionMetadata(subscriber.SessionID(subscriber.AccessPPPoE, uint64(ifIndex), sid)))
	_, pending := sub.pendingAuth.Load(key)
	require.False(t, pending)
	require.Equal(t, baseline, pppoeActiveSubscribers(t), "configuring lifetime was never active")
	require.NotNil(t, server.sessions.Lookup(sid))
	_, err := unix.Write(fd, []byte("LCP Configure-Request"))
	require.NoError(t, err)
	require.Empty(t, sent, "LCPDown must leave PPPoE usable, without PADT")
}
