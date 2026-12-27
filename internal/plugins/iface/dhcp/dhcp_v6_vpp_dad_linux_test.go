// Design: docs/features/interfaces.md -- DHCPv6 client lifecycle
// Related: dhcp_v6_linux.go -- v6Worker.openOnce Linux control-plane binding
// Related: dhcp_v6_attach_linux.go -- v6Worker.checkDAD and v6Worker.decline

//go:build linux

package ifacedhcp

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv6"
	"github.com/insomniacslk/dhcp/dhcpv6/nclient6"
	"github.com/insomniacslk/dhcp/iana"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/test/sim"
)

const (
	vppDADFakeBackendName = "dhcp-v6-vpp-dad-test"
	vppDADNativeOSName    = "host-wan0"
	vppDADControlTAPName  = "tap-wan0"
	vppDADNativeIndex     = 42
	vppDADControlIndex    = 77
)

var (
	vppDADBackendCurrent atomic.Pointer[vppDADFakeBackend]
	vppDADBackendOnce    sync.Once
	vppDADBackendErr     error
	vppDADNameSeq        atomic.Int32
)

// vppDADFakeBackend simulates the VPP iface backend with a distinct Linux
// control-plane LCP TAP device (LinuxControlBackend) and live DAD reporting.
type vppDADFakeBackend struct {
	iface.Backend
	mu        sync.Mutex
	logical   string
	now       func() time.Duration
	addrsAt   func(at time.Duration) []iface.AddrInfo
	installed []string
	removed   []string
}

func (b *vppDADFakeBackend) Close() error { return nil }

func (b *vppDADFakeBackend) GetLink(name string) (*iface.InterfaceInfo, error) {
	if name != b.logical {
		return nil, fmt.Errorf("vpp dad fake: no interface %q", name)
	}
	return &iface.InterfaceInfo{
		Name:   name,
		OsName: vppDADNativeOSName,
		Index:  vppDADNativeIndex,
		State:  iface.LinkStateUp,
	}, nil
}

func (b *vppDADFakeBackend) GetInterface(name string) (*iface.InterfaceInfo, error) {
	if name != b.logical {
		return nil, fmt.Errorf("vpp dad fake: no interface %q", name)
	}
	b.mu.Lock()
	addrsAt := b.addrsAt
	b.mu.Unlock()
	info := &iface.InterfaceInfo{
		Name:          name,
		OsName:        vppDADNativeOSName,
		Index:         vppDADNativeIndex,
		State:         iface.LinkStateUp,
		AddressesRead: true,
		DADReported:   true,
	}
	if addrsAt != nil {
		info.Addresses = addrsAt(b.now())
	}
	return info, nil
}

func (b *vppDADFakeBackend) LinuxControlDevice(index int) (iface.LinuxControlDevice, error) {
	if index != vppDADNativeIndex {
		return iface.LinuxControlDevice{}, fmt.Errorf("vpp dad fake: no LCP TAP for index %d", index)
	}
	return iface.LinuxControlDevice{
		Name:  vppDADControlTAPName,
		Index: vppDADControlIndex,
	}, nil
}

func (b *vppDADFakeBackend) ReplaceAddressWithLifetime(dev, cidr string, _, _ int) error {
	b.mu.Lock()
	b.installed = append(b.installed, dev+" "+cidr)
	b.mu.Unlock()
	return nil
}

func (b *vppDADFakeBackend) RemoveAddress(dev, cidr string) error {
	b.mu.Lock()
	b.removed = append(b.removed, dev+" "+cidr)
	b.mu.Unlock()
	return nil
}

func (b *vppDADFakeBackend) installedCount(dev, cidr string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	want := dev + " " + cidr
	n := 0
	for _, entry := range b.installed {
		if entry == want {
			n++
		}
	}
	return n
}

func (b *vppDADFakeBackend) removedCount(dev, cidr string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	want := dev + " " + cidr
	n := 0
	for _, entry := range b.removed {
		if entry == want {
			n++
		}
	}
	return n
}

type vppDADRig struct {
	t       *testing.T
	clk     *sim.FakeClock
	start   time.Time
	backend *vppDADFakeBackend
	client  *DHCPClient
	links   chan iface.LinkEvent
	mu      sync.Mutex
	dialed  []string
	sent    []v6Sent
	serve   func(req *dhcpv6.Message) []*dhcpv6.Message
	stopped bool
}

type vppDADLink struct {
	rig    *vppDADRig
	device string
}

func (l vppDADLink) exchange(ctx context.Context, clk clock.Clock, window time.Duration, msg *dhcpv6.Message, accept nclient6.Matcher) (*dhcpv6.Message, error) {
	decoded, err := dhcpv6.MessageFromBytes(msg.ToBytes())
	if err != nil {
		return nil, err
	}
	l.rig.mu.Lock()
	l.rig.sent = append(l.rig.sent, v6Sent{
		at:     l.rig.offset(l.rig.clk.Now()),
		device: l.device,
		msg:    decoded,
	})
	serve := l.rig.serve
	l.rig.mu.Unlock()
	if serve != nil {
		for _, answer := range serve(decoded) {
			answer.TransactionID = msg.TransactionID
			if accept(answer) {
				return answer, nil
			}
		}
	}
	closed := make(chan struct{})
	timer := clk.AfterFunc(window, func() { close(closed) })
	defer timer.Stop()
	select {
	case <-closed:
	case <-ctx.Done():
	}
	return nil, errV6NoAnswer
}

func (l vppDADLink) close() error { return nil }

func newVPPDADRig(t *testing.T) *vppDADRig {
	t.Helper()
	vppDADBackendOnce.Do(func() {
		vppDADBackendErr = iface.RegisterBackend(vppDADFakeBackendName, func() (iface.Backend, error) {
			return vppDADBackendCurrent.Load(), nil
		})
	})
	require.NoError(t, vppDADBackendErr)

	logical := fmt.Sprintf("vppwan%d", vppDADNameSeq.Add(1))
	backend := &vppDADFakeBackend{logical: logical}
	vppDADBackendCurrent.Store(backend)
	require.NoError(t, iface.LoadBackend(vppDADFakeBackendName))
	t.Cleanup(func() { _ = iface.CloseBackend() })

	logs := &logCapture{}
	prev := loggerPtr.Load()
	loggerPtr.Store(slog.New(logs))
	t.Cleanup(func() { loggerPtr.Store(prev) })

	start := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	clk := sim.NewFakeClock(start)
	bus := &recordingBus{}
	client, err := newDHCPClient(logical, "0", bus, false, true, dHCPConfig{}, clk)
	require.NoError(t, err)

	rig := &vppDADRig{
		t:       t,
		clk:     clk,
		start:   start,
		backend: backend,
		client:  client,
		links:   make(chan iface.LinkEvent),
	}
	backend.now = func() time.Duration { return rig.offset(clk.Now()) }
	client.v6Links = func(string) (<-chan iface.LinkEvent, func()) {
		return rig.links, func() {}
	}
	client.v6Dial = func(device string) (v6Link, net.HardwareAddr, error) {
		rig.mu.Lock()
		rig.dialed = append(rig.dialed, device)
		rig.mu.Unlock()
		return vppDADLink{rig: rig, device: device}, v6TestMAC, nil
	}
	client.v6Random = func() float64 { return 0 }
	t.Cleanup(func() {
		require.True(t, rig.stop(), "DHCPv6 client Stop must return promptly")
	})
	return rig
}

func (r *vppDADRig) offset(at time.Time) time.Duration { return at.Sub(r.start) }

func (r *vppDADRig) runUntil(horizon time.Duration) {
	r.t.Helper()
	for range 100000 {
		if !r.clk.AwaitTimers(1, 2*time.Second) {
			return
		}
		next, ok := r.clk.NextTimer()
		if !ok {
			continue
		}
		if r.offset(next) > horizon {
			return
		}
		r.clk.Set(next)
	}
	r.t.Fatal("runUntil: worker kept arming deadlines without reaching horizon")
}

func (r *vppDADRig) stop() bool {
	if r.stopped {
		return true
	}
	r.stopped = true
	done := make(chan struct{})
	go func() {
		r.client.Stop()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(50 * time.Millisecond):
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case <-done:
			return true
		case <-deadline:
			return false
		default:
		}
		if r.clk.AwaitTimers(1, 10*time.Millisecond) {
			if next, ok := r.clk.NextTimer(); ok {
				r.clk.Set(next)
			}
		}
	}
}

func (r *vppDADRig) dialedDevices() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.dialed)
}

func (r *vppDADRig) sentOf(kind dhcpv6.MessageType) []v6Sent {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []v6Sent
	for _, s := range r.sent {
		if s.msg.MessageType == kind {
			out = append(out, s)
		}
	}
	return out
}

// leaseOwnedOnDevice probes iface.RegisterLeasedAddresses with a synthetic
// owner to observe whether cidr is currently registered as leased on device.
func leaseOwnedOnDevice(device, cidr string) bool {
	const probeOwner = "test-vpp-dad-lease-probe"
	if err := iface.RegisterLeasedAddresses(device, probeOwner, []string{cidr}); err != nil {
		return true
	}
	iface.UnregisterLeasedAddresses(probeOwner)
	return false
}

// TestVPPDHCPv6WorkerDeclinesDuplicateAndAcceptsUnique proves end-to-end
// v6Worker behavior over a VPP-like backend whose Linux control TAP differs
// from binding.OsName and whose ReadAddressState reports live DAD outcomes.
//
// VALIDATES: AC-5 / AC-6 / AC-7 -- v6Worker.openOnce dials the Linux control
// TAP (ResolveLinuxControl) rather than binding.OsName, registers leased
// addresses under binding.OsName, keeps addresses pending while Tentative is
// true, accepts a unique address when Tentative clears, and removes plus
// declines a duplicate address (on both DADFailed and gone-while-up) while
// retaining the non-conflicting address across Renew.
// PREVENTS: DHCPv6 dialing VPP's native interface name instead of its LCP TAP,
// registering leases under the TAP name instead of binding.OsName, accepting a
// tentative address prematurely, or failing to decline and unregister a
// duplicate IPv6 lease on VPP.
func TestVPPDHCPv6WorkerDeclinesDuplicateAndAcceptsUnique(t *testing.T) {
	cases := []struct {
		name         string
		uniqueIP     string
		dupIP        string
		goneConflict bool
	}{
		{
			name:         "DADFailed reports duplicate and retains unique",
			uniqueIP:     "2001:db8:1::10",
			dupIP:        "2001:db8:1::20",
			goneConflict: false,
		},
		{
			name:         "gone while up reports duplicate and retains unique",
			uniqueIP:     "2001:db8:2::10",
			dupIP:        "2001:db8:2::20",
			goneConflict: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rig := newVPPDADRig(t)
			uniqueIP := net.ParseIP(tc.uniqueIP)
			dupIP := net.ParseIP(tc.dupIP)
			uniqueCIDR := tc.uniqueIP + "/128"
			dupCIDR := tc.dupIP + "/128"

			rig.backend.addrsAt = func(at time.Duration) []iface.AddrInfo {
				if at < 500*time.Millisecond {
					return []iface.AddrInfo{
						{Address: tc.uniqueIP, PrefixLength: 128, Family: "ipv6", Tentative: true},
						{Address: tc.dupIP, PrefixLength: 128, Family: "ipv6", Tentative: true},
					}
				}
				if tc.goneConflict {
					return []iface.AddrInfo{
						{Address: tc.uniqueIP, PrefixLength: 128, Family: "ipv6"},
					}
				}
				return []iface.AddrInfo{
					{Address: tc.uniqueIP, PrefixLength: 128, Family: "ipv6"},
					{Address: tc.dupIP, PrefixLength: 128, Family: "ipv6", DADFailed: true},
				}
			}

			removedBeforeDecline := -1
			dupRegisteredAtDecline := true
			uniqueRegisteredAtDecline := false

			rig.serve = func(req *dhcpv6.Message) []*dhcpv6.Message {
				// scripted server answers only the exchanges under test
				//exhaustive:ignore
				switch req.MessageType {
				case dhcpv6.MessageTypeSolicit:
					na := testIANA(10*time.Second, 16*time.Second,
						&dhcpv6.OptIAAddress{IPv6Addr: uniqueIP, PreferredLifetime: 20 * time.Second, ValidLifetime: 30 * time.Second},
						&dhcpv6.OptIAAddress{IPv6Addr: dupIP, PreferredLifetime: 20 * time.Second, ValidLifetime: 30 * time.Second},
					)
					return []*dhcpv6.Message{testV6Answer(req, dhcpv6.MessageTypeReply, v6ServerA, na)}
				case dhcpv6.MessageTypeDecline:
					removedBeforeDecline = rig.backend.removedCount(vppDADNativeOSName, dupCIDR)
					dupRegisteredAtDecline = leaseOwnedOnDevice(vppDADNativeOSName, dupCIDR)
					uniqueRegisteredAtDecline = leaseOwnedOnDevice(vppDADNativeOSName, uniqueCIDR)
					return []*dhcpv6.Message{testV6Answer(req, dhcpv6.MessageTypeReply, v6ServerA,
						&dhcpv6.OptStatusCode{StatusCode: iana.StatusSuccess})}
				case dhcpv6.MessageTypeRenew:
					na := testIANA(10*time.Second, 16*time.Second,
						&dhcpv6.OptIAAddress{IPv6Addr: uniqueIP, PreferredLifetime: 20 * time.Second, ValidLifetime: 30 * time.Second},
					)
					return []*dhcpv6.Message{testV6Answer(req, dhcpv6.MessageTypeReply, v6ServerA, na)}
				}
				return nil
			}

			require.NoError(t, rig.client.Start())

			// While both addresses are still Tentative (at 250 ms), both must stay
			// installed and registered under binding.OsName ("host-wan0") -- never
			// under the LCP TAP -- and zero Declines may be sent.
			rig.runUntil(250 * time.Millisecond)

			require.Empty(t, rig.sentOf(dhcpv6.MessageTypeDecline), "no Decline may leave while addresses are still tentative")
			require.Equal(t, 1, rig.backend.installedCount(vppDADNativeOSName, uniqueCIDR))
			require.Equal(t, 1, rig.backend.installedCount(vppDADNativeOSName, dupCIDR))
			require.True(t, leaseOwnedOnDevice(vppDADNativeOSName, uniqueCIDR), "unique lease must be registered under binding.OsName")
			require.True(t, leaseOwnedOnDevice(vppDADNativeOSName, dupCIDR), "duplicate lease must be registered under binding.OsName before conflict")
			require.False(t, leaseOwnedOnDevice(vppDADControlTAPName, uniqueCIDR), "lease must not be registered under the LCP TAP name")

			// Advance past DAD completion (500 ms) and T1 Renew (10 s).
			rig.runUntil(seconds(11))

			dialed := rig.dialedDevices()
			require.NotEmpty(t, dialed)
			for _, dev := range dialed {
				require.Equal(t, vppDADControlTAPName, dev, "v6Worker.openOnce must dial the Linux control TAP from ResolveLinuxControl")
			}

			declines := rig.sentOf(dhcpv6.MessageTypeDecline)
			require.Len(t, declines, 1, "exactly one Decline must be sent for the duplicate address")
			require.Equal(t, 500*time.Millisecond, declines[0].at)
			require.Equal(t, vppDADControlTAPName, declines[0].device)
			require.Equal(t, 1, removedBeforeDecline, "duplicate address must be removed from backend before Decline is transmitted")
			require.False(t, dupRegisteredAtDecline, "declined address must be unregistered from RegisterLeasedAddresses before Decline is transmitted")
			require.True(t, uniqueRegisteredAtDecline, "non-conflicting address must stay registered in RegisterLeasedAddresses")

			declineNAs := declines[0].msg.Options.IANA()
			require.Len(t, declineNAs, 1)
			declineAddrs := declineNAs[0].Options.Addresses()
			require.Len(t, declineAddrs, 1)
			require.True(t, declineAddrs[0].IPv6Addr.Equal(dupIP), "Decline must carry only the duplicate address")

			require.Zero(t, rig.backend.removedCount(vppDADNativeOSName, uniqueCIDR), "unique address must never be removed")
			require.True(t, leaseOwnedOnDevice(vppDADNativeOSName, uniqueCIDR), "unique address must remain registered in RegisterLeasedAddresses")
			require.False(t, leaseOwnedOnDevice(vppDADNativeOSName, dupCIDR), "declined address must remain unregistered in RegisterLeasedAddresses")

			renews := rig.sentOf(dhcpv6.MessageTypeRenew)
			require.NotEmpty(t, renews, "unique address must survive into T1 Renew")
			require.Equal(t, seconds(10), renews[0].at)
			require.Equal(t, vppDADControlTAPName, renews[0].device)
			renewNAs := renews[0].msg.Options.IANA()
			require.Len(t, renewNAs, 1)
			renewAddrs := renewNAs[0].Options.Addresses()
			require.Len(t, renewAddrs, 1)
			require.True(t, renewAddrs[0].IPv6Addr.Equal(uniqueIP), "Renew must carry only the accepted unique address")
		})
	}
}
