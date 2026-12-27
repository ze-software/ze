// Design: docs/architecture/bfd.md -- NTP VRF device following, waiting reports, and immediate poll wake
// Related: vrf_follow.go, query.go, ntp.go, register_server_zone.go

package ntp

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/beevik/ntp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/network"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

type vrfTestLinkBus struct {
	mu       sync.Mutex
	handlers map[string][]func(any)
}

func newVRFTestLinkBus() *vrfTestLinkBus {
	return &vrfTestLinkBus{handlers: make(map[string][]func(any))}
}

func (b *vrfTestLinkBus) Emit(_, _ string, _ any) (int, error) { return 0, nil }

func (b *vrfTestLinkBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	if namespace != ifaceevents.Namespace {
		return func() {}
	}
	b.mu.Lock()
	b.handlers[eventType] = append(b.handlers[eventType], handler)
	b.mu.Unlock()
	return func() {}
}

func (b *vrfTestLinkBus) publish(eventType, name string) {
	b.mu.Lock()
	hs := append([]func(any){}, b.handlers[eventType]...)
	b.mu.Unlock()
	payload := `{"name":"` + name + `","unit":0,"type":"vrf"}`
	for _, h := range hs {
		h(payload)
	}
}

// VALIDATES: parseNTPConfig normalizes omitted network-instance to "default" and
// extracts named network-instance values; verifyNTPConfig accepts named instances.
// PREVENTS: NTP server network-instance configuration being dropped at parse or verify.
func TestNTPConfigNetworkInstance(t *testing.T) {
	raw := `{"environment":{"ntp":{"enabled":"true","server":{
		"t1":{"address":"192.0.2.10","source-address":"auto"},
		"t2":{"address":"192.0.2.11","source-address":"192.0.2.1","network-instance":"mgmt"}
	}}}}`

	cfg, err := parseNTPConfig(raw)
	require.NoError(t, err)
	assert.Equal(t, ni.DefaultName, cfg.serverInstance("192.0.2.10"))
	assert.Equal(t, "mgmt", cfg.serverInstance("192.0.2.11"))

	err = verifyNTPConfig([]sdk.ConfigSection{{Root: configRootEnvironment, Data: raw}})
	require.NoError(t, err)
}

// VALIDATES: RegisterSourceAddress and register_server_zone both scope NTP
// server source-address and link-local zone validation to each entry's
// configured network-instance.
// PREVENTS: a VRF-scoped NTP server being refused for using an address/zone in
// its own VRF or silently accepted when using an address/zone in another VRF.
func TestNTPInterfaceUseNetworkInstanceScoping(t *testing.T) {
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "mgmt", TableID: 1001, Interfaces: []string{"eth0"}}})
	require.NoError(t, err)

	cases := []struct {
		name            string
		networkInstance string
		targetAddress   string
		sourceAddress   string
		refused         bool
	}{
		{name: "mgmt source ip in mgmt", networkInstance: "mgmt", targetAddress: "192.0.2.10", sourceAddress: "192.0.2.1", refused: false},
		{name: "default source ip in mgmt", networkInstance: "mgmt", targetAddress: "192.0.2.10", sourceAddress: "192.0.2.2", refused: true},
		{name: "auto source in mgmt", networkInstance: "mgmt", targetAddress: "192.0.2.10", sourceAddress: "auto", refused: false},
		{name: "mgmt source ip in default", networkInstance: "default", targetAddress: "192.0.2.10", sourceAddress: "192.0.2.1", refused: true},
		{name: "mgmt link-local zone in mgmt", networkInstance: "mgmt", targetAddress: "fe80::1%eth0", sourceAddress: "auto", refused: false},
		{name: "default link-local zone in mgmt", networkInstance: "mgmt", targetAddress: "fe80::1%eth1", sourceAddress: "auto", refused: true},
		{name: "mgmt link-local zone in default", networkInstance: "default", targetAddress: "fe80::1%eth0", sourceAddress: "auto", refused: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var root map[string]any
			require.NoError(t, json.Unmarshal([]byte(`{
				"environment": {"ntp": {"enabled": "true", "server": {"srv1": {
					"address": "`+tc.targetAddress+`",
					"source-address": "`+tc.sourceAddress+`",
					"network-instance": "`+tc.networkInstance+`"
				}}}},
				"interface": {"ethernet": {
					"eth0": {"unit": {"0": {"ipv4": {"address": "192.0.2.1/24"}}}},
					"eth1": {"unit": {"0": {"ipv4": {"address": "192.0.2.2/24"}}}}
				}}}`), &root))

			err := ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
			if !tc.refused {
				require.NoError(t, err)
				return
			}
			_, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want operator refusal, got %v", err)
		})
	}
}

// VALIDATES: queryServerFromContext and queryWithinFromContext refuse an absent
// VRF device without falling back to the default network instance, while
// succeeding for the default instance.
// PREVENTS: NTP queries for a missing VRF silently escaping over the default router.
func TestNTPAbsentVRFDeviceRefusesWithoutDefaultFallback(t *testing.T) {
	var lc net.ListenConfig
	pc, err := lc.ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = pc.Close() })

	var hits atomic.Int32
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, sntpPacketLen)
		for {
			n, raddr, readErr := pc.ReadFrom(buf)
			if readErr != nil {
				return
			}
			hits.Add(1)
			if n < sntpPacketLen {
				continue
			}
			reply := make([]byte, sntpPacketLen)
			reply[0] = (4 << 3) | 4
			reply[1] = 2
			copy(reply[24:32], buf[40:48])
			const ntpEpochOffset = 2208988800
			nowSec := uint32(time.Now().Unix() + ntpEpochOffset)
			binary.BigEndian.PutUint32(reply[16:20], nowSec-1)
			binary.BigEndian.PutUint32(reply[32:36], nowSec)
			binary.BigEndian.PutUint32(reply[40:44], nowSec)
			_, _ = pc.WriteTo(reply, raddr)
		}
	}()
	t.Cleanup(func() {
		_ = pc.Close()
		<-done
	})

	_, err = queryServerFromContext(t.Context(), pc.LocalAddr().String(), network.SourceAddressAuto(), "vrf-absent")
	require.Error(t, err)
	assert.Zero(t, hits.Load(), "absent VRF device must never fall back to default instance")

	resp, err := queryServerFromContext(t.Context(), pc.LocalAddr().String(), network.SourceAddressAuto(), ni.DefaultName)
	require.NoError(t, err)
	assert.Equal(t, uint8(2), resp.Stratum)
	assert.Equal(t, int32(1), hits.Load())
}

// VALIDATES: When an NTP server uses a non-default network-instance, vrffollow
// raises vrffollow.ReportWaiting with CodeListenerInstanceDevice and
// networkinstance.MissingDeviceFix while the VRF device is absent, triggers an
// immediate poll wake (clearing the waiting report) when the VRF device
// appears, and cancels an in-flight query context / re-raises waiting when
// the VRF device disappears.
// PREVENTS: stale waiting warnings, waiting a full poll interval after VRF
// creation, or leaving in-flight sockets hanging after VRF deletion.
func TestNTPVRFFollowWaitingReportAndImmediateWake(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	origInDevice := ntpQueryFromInDeviceFn
	origSetClock := setClockFn
	origSetRTC := setRTCFn
	t.Cleanup(func() {
		ntpQueryFromInDeviceFn = origInDevice
		setClockFn = origSetClock
		setRTCFn = origSetRTC
	})
	setClockFn = func(time.Time) error { return nil }
	setRTCFn = func(time.Time) error { return nil }

	var (
		linksMu sync.Mutex
		links   = map[string]int{}
	)
	setLinks := func(next map[string]int) {
		linksMu.Lock()
		links = next
		linksMu.Unlock()
	}
	readLinks := func() (map[string]int, error) {
		linksMu.Lock()
		defer linksMu.Unlock()
		out := make(map[string]int, len(links))
		maps.Copy(out, links)
		return out, nil
	}

	type queryEvent struct {
		inst   string
		ctxErr error
	}
	queries := make(chan queryEvent, 16)
	inFlightStarted := make(chan struct{}, 1)
	inFlightDone := make(chan error, 1)
	var blockOnThird atomic.Bool
	var callNum atomic.Int32

	ntpQueryFromInDeviceFn = func(ctx context.Context, _ string, _ network.SourceAddress, instance string) (*ntp.Response, error) {
		n := callNum.Add(1)
		queries <- queryEvent{inst: instance, ctxErr: ctx.Err()}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if blockOnThird.Load() && n >= 2 {
			select {
			case inFlightStarted <- struct{}{}:
			default:
			}
			<-ctx.Done()
			inFlightDone <- ctx.Err()
			return nil, ctx.Err()
		}
		return validNTPResponse(0), nil
	}

	bus := newVRFTestLinkBus()
	cfg := ntpConfig{
		Enabled:         true,
		Servers:         []string{"192.0.2.10"},
		ServerSources:   map[string]network.SourceAddress{"192.0.2.10": network.SourceAddressAuto()},
		ServerInstances: map[string]string{"192.0.2.10": "mgmt"},
		ServerNames:     map[string]string{"192.0.2.10": "srv1"},
		IntervalSec:     3600,
		MaxStepSec:      3600,
		SlewThresholdMs: 128,
	}

	w := newSyncWorker(cfg, bus)
	w.links = readLinks
	w.start()
	t.Cleanup(w.stopAndWait)

	// 1. Initial round runs while mgmt is absent: query sees canceled ctx and
	// ReportWaiting raises CodeListenerInstanceDevice with MissingDeviceFix.
	ev := <-queries
	assert.Equal(t, "mgmt", ev.inst)
	assert.ErrorIs(t, ev.ctxErr, context.Canceled)

	require.Eventually(t, func() bool {
		for _, warn := range report.Warnings() {
			if warn.Code == vrffollow.CodeListenerInstanceDevice &&
				warn.NetworkInstance == "mgmt" &&
				warn.Source == doctorComponentNTP &&
				warn.Fix == ni.MissingDeviceFix() {
				return true
			}
		}
		return false
	}, 2*time.Second, 10*time.Millisecond)

	// 2. Device mgmt is created: warning clears and worker wakes immediately
	// without waiting for the 3600s poll interval. Next query enters in-flight.
	blockOnThird.Store(true)
	setLinks(map[string]int{"mgmt": 7})
	bus.publish(ifaceevents.EventCreated, "mgmt")

	select {
	case ev2 := <-queries:
		assert.Equal(t, "mgmt", ev2.inst)
		assert.NoError(t, ev2.ctxErr)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for immediate poll wake on VRF device creation")
	}

	select {
	case <-inFlightStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight VRF query did not start")
	}

	// Waiting warning must be cleared once device is present.
	require.Eventually(t, func() bool {
		for _, warn := range report.Warnings() {
			if warn.Code == vrffollow.CodeListenerInstanceDevice && warn.NetworkInstance == "mgmt" {
				return false
			}
		}
		return true
	}, 2*time.Second, 10*time.Millisecond)

	// 3. Device mgmt disappears while query is in flight: query context is
	// canceled immediately and ReportWaiting re-raises CodeListenerInstanceDevice.
	setLinks(map[string]int{})
	bus.publish(ifaceevents.EventDown, "mgmt")

	select {
	case cancelErr := <-inFlightDone:
		assert.ErrorIs(t, cancelErr, context.Canceled)
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight query was not canceled on VRF device disappearance")
	}

	require.Eventually(t, func() bool {
		for _, warn := range report.Warnings() {
			if warn.Code == vrffollow.CodeListenerInstanceDevice &&
				warn.NetworkInstance == "mgmt" &&
				warn.Fix == ni.MissingDeviceFix() {
				return true
			}
		}
		return false
	}, 2*time.Second, 10*time.Millisecond)

	// 4. Stopping the worker clears the standing waiting warning cleanly.
	w.stopAndWait()
	for _, warn := range report.Warnings() {
		assert.NotEqual(t, vrffollow.CodeListenerInstanceDevice, warn.Code)
	}
}
