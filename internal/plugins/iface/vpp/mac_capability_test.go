// Design: docs/research/vpp-deployment-reference.md -- VPP MAC address change capability and refusal tests
// Related: mac_capability.go -- parseEUI48MAC, macChangeRefusal, and VerifyMACChange
// Related: query.go -- vppBackendImpl.SetMACAddress

package ifacevpp

import (
	"errors"
	"strings"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/opererr"
)

// macTestChannel is an api.Channel fake answering SwInterfaceDump with one
// interface's details and SwInterfaceSetMacAddress with either a ReceiveReply
// error or a non-zero reply.Retval.
type macTestChannel struct {
	details  interfaces.SwInterfaceDetails
	replyErr error
	retval   int32
	requests []api.Message
}

var _ api.Channel = (*macTestChannel)(nil)

func (c *macTestChannel) SendRequest(msg api.Message) api.RequestCtx {
	c.requests = append(c.requests, msg)
	return &macTestReqCtx{ch: c}
}

func (c *macTestChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	c.requests = append(c.requests, msg)
	return &macTestMultiCtx{details: c.details}
}

func (c *macTestChannel) SubscribeNotification(_ chan api.Message, _ api.Message) (api.SubscriptionCtx, error) {
	return nil, errors.New("SubscribeNotification not implemented")
}

func (c *macTestChannel) SetReplyTimeout(time.Duration) {}

func (c *macTestChannel) CheckCompatiblity(...api.Message) error { return nil }

func (c *macTestChannel) Close() {}

type macTestReqCtx struct{ ch *macTestChannel }

func (r *macTestReqCtx) ReceiveReply(msg api.Message) error {
	if r.ch.replyErr != nil {
		return r.ch.replyErr
	}
	if reply, ok := msg.(*interfaces.SwInterfaceSetMacAddressReply); ok {
		reply.Retval = r.ch.retval
	}
	return nil
}

type macTestMultiCtx struct {
	details interfaces.SwInterfaceDetails
	sent    bool
}

func (m *macTestMultiCtx) ReceiveReply(msg api.Message) (bool, error) {
	if m.sent {
		return true, nil
	}
	if dst, ok := msg.(*interfaces.SwInterfaceDetails); ok {
		*dst = m.details
	}
	m.sent = true
	return false, nil
}

func newMACTestBackend(ifaceName, devClass string, replyErr error, retval int32) (*vppBackendImpl, *macTestChannel) {
	details := interfaces.SwInterfaceDetails{
		SwIfIndex:        7,
		SupSwIfIndex:     7,
		InterfaceName:    ifaceName,
		InterfaceDevType: devClass,
		L2Address:        [6]byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x01},
	}
	ch := &macTestChannel{details: details, replyErr: replyErr, retval: retval}
	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
	b.populate.Do(func() {})
	b.names.Add(ifaceName, uint32(details.SwIfIndex), ifaceName)
	return b, ch
}

// TestSetMACAddressRefusalIsStructuredOperErr proves apply-time VPP refusals
// and MAC syntax boundaries return structured *opererr.Error answers rather
// than bare numeric retval strings.
//
// VALIDATES: AC-3 and EUI-48 octet-length boundary checks.
// PREVENTS: opaque "retval=-9" operator errors and malformed/EUI-64 MACs
// reaching VPP.
func TestSetMACAddressRefusalIsStructuredOperErr(t *testing.T) {
	const (
		reqMAC             = "02:aa:bb:cc:dd:ee"
		devClassDPDK       = "dpdk"
		causeUnimplemented = "VPP interface or driver does not support changing MAC address"
	)

	refusalCases := []struct {
		name      string
		ifaceName string
		devClass  string
		vppErr    api.VPPApiError
		wantCause string
	}{
		{
			name:      "dpdk unimplemented",
			ifaceName: "GigabitEthernet0/8/0",
			devClass:  devClassDPDK,
			vppErr:    api.UNIMPLEMENTED,
			wantCause: causeUnimplemented,
		},
		{
			name:      "ipip tunnel unimplemented",
			ifaceName: "ipip0",
			devClass:  vppDevClassIPIP,
			vppErr:    api.UNIMPLEMENTED,
			wantCause: causeUnimplemented,
		},
		{
			name:      "invalid sw_if_index",
			ifaceName: "xe0",
			devClass:  devClassDPDK,
			vppErr:    api.INVALID_SW_IF_INDEX,
			wantCause: "interface no longer exists in VPP",
		},
		{
			name:      "other vpp api error",
			ifaceName: "xe1",
			devClass:  "virtio",
			vppErr:    api.INVALID_ARGUMENT,
			wantCause: "VPP refused the MAC address change",
		},
		{
			name:      "unknown device class omits vpp class label",
			ifaceName: "xe2",
			devClass:  "",
			vppErr:    api.UNIMPLEMENTED,
			wantCause: causeUnimplemented,
		},
	}

	deliveries := []struct {
		name     string
		asErr    bool
		asRetval bool
	}{
		{name: "via ReceiveReply error", asErr: true},
		{name: "via reply.Retval", asRetval: true},
	}

	for _, tc := range refusalCases {
		for _, del := range deliveries {
			t.Run(tc.name+"/"+del.name, func(t *testing.T) {
				var replyErr error
				var retval int32
				if del.asErr {
					replyErr = tc.vppErr
				}
				if del.asRetval {
					retval = int32(tc.vppErr)
				}
				b, _ := newMACTestBackend(tc.ifaceName, tc.devClass, replyErr, retval)

				err := b.SetMACAddress(tc.ifaceName, reqMAC)
				if err == nil {
					t.Fatal("SetMACAddress returned nil, want refusal error")
				}
				opErr, ok := errors.AsType[*opererr.Error](err)
				if !ok {
					t.Fatalf("error type = %T (%v), want *opererr.Error", err, err)
				}
				if !errors.Is(err, tc.vppErr) {
					t.Errorf("errors.Is(%v, %v) = false, want true", err, tc.vppErr)
				}
				if strings.Contains(err.Error(), "retval=") {
					t.Errorf("error %q MUST NOT contain bare retval=", err.Error())
				}
				for _, want := range []string{tc.ifaceName, reqMAC, tc.wantCause, tc.vppErr.Error()} {
					if !strings.Contains(opErr.Problem(), want) {
						t.Errorf("Problem %q missing %q", opErr.Problem(), want)
					}
				}
				if tc.devClass != "" {
					wantClass := "(VPP " + tc.devClass + ")"
					if !strings.Contains(opErr.Problem(), wantClass) {
						t.Errorf("Problem %q missing device class %q", opErr.Problem(), wantClass)
					}
				} else if strings.Contains(opErr.Problem(), "(VPP ") {
					t.Errorf("Problem %q unexpectedly carries empty VPP class label", opErr.Problem())
				}
				if opErr.Why() == "" {
					t.Error("Why() is empty")
				}
				wantFix := "ze show interface | limit name " + tc.ifaceName + " | extensive"
				if opErr.Fix() != wantFix {
					t.Errorf("Fix() = %q, want %q", opErr.Fix(), wantFix)
				}
				if !strings.HasSuffix(err.Error(), "\nfix: "+wantFix) {
					t.Errorf("rendered error %q does not end with fix line", err.Error())
				}
			})
		}
	}

	t.Run("boundary inputs", func(t *testing.T) {
		invalidCases := []struct {
			name string
			mac  string
		}{
			{name: "5-byte malformed MAC", mac: "02:00:00:00:01"},
			{name: "8-byte EUI-64 MAC", mac: "02:00:00:00:00:00:00:01"},
		}
		for _, tc := range invalidCases {
			t.Run(tc.name, func(t *testing.T) {
				b, ch := newMACTestBackend("xe0", devClassDPDK, nil, 0)
				err := b.SetMACAddress("xe0", tc.mac)
				if err == nil {
					t.Fatalf("SetMACAddress(%q) = nil, want error", tc.mac)
				}
				opErr, ok := errors.AsType[*opererr.Error](err)
				if !ok {
					t.Fatalf("error type = %T (%v), want *opererr.Error", err, err)
				}
				for _, want := range []string{"xe0", tc.mac} {
					if !strings.Contains(opErr.Problem(), want) {
						t.Errorf("Problem %q missing %q", opErr.Problem(), want)
					}
				}
				wantFix := "ze show interface | limit name xe0 | extensive"
				if opErr.Fix() != wantFix {
					t.Errorf("Fix() = %q, want %q", opErr.Fix(), wantFix)
				}
				if len(ch.requests) != 0 {
					t.Errorf("VPP requests = %d, want 0 for rejected MAC input", len(ch.requests))
				}
			})
		}

		t.Run("valid 6-byte MAC", func(t *testing.T) {
			b, ch := newMACTestBackend("xe0", devClassDPDK, nil, 0)
			if err := b.SetMACAddress("xe0", "02:00:00:00:00:01"); err != nil {
				t.Fatalf("SetMACAddress valid 6-byte MAC: %v", err)
			}
			var got *interfaces.SwInterfaceSetMacAddress
			for _, m := range ch.requests {
				if req, ok := m.(*interfaces.SwInterfaceSetMacAddress); ok {
					got = req
				}
			}
			if got == nil {
				t.Fatal("SwInterfaceSetMacAddress was not sent")
			}
			wantBytes := [6]byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x01}
			if got.MacAddress != wantBytes {
				t.Errorf("MacAddress = %v, want %v", got.MacAddress, wantBytes)
			}
		})
	})
}

// TestSetMACAddressPreservesTransportErrors proves transport failures during
// SwInterfaceSetMacAddress propagate their sentinel errors intact and are
// recorded by commitView.MissingAnswer, while a VPP API refusal stays an
// answered *opererr.Error with nil MissingAnswer.
//
// VALIDATES: AC-3 / R-4 -- transport sentinels never become capability refusals.
// PREVENTS: silent timeout/disconnect misclassification during commit apply.
func TestSetMACAddressPreservesTransportErrors(t *testing.T) {
	cases := []struct {
		name         string
		vppErr       error
		wantSentinel error
	}{
		{
			name:         "timeout",
			vppErr:       core.ErrReplyTimeout,
			wantSentinel: iface.ErrBackendTimeout,
		},
		{
			name:         "not connected",
			vppErr:       core.ErrNotConnected,
			wantSentinel: iface.ErrBackendNotConnected,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vpp, b := newFakeVPPBackend(t)
			vpp.mu.Lock()
			vpp.links[5] = interfaces.SwInterfaceDetails{
				SwIfIndex:        5,
				SupSwIfIndex:     5,
				InterfaceName:    "eth0",
				InterfaceDevType: "dpdk",
				L2Address:        [6]byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x05},
			}
			vpp.mu.Unlock()
			if err := b.ensureChannel(); err != nil {
				t.Fatalf("ensureChannel: %v", err)
			}

			view := b.OpenCommitView()
			t.Cleanup(func() { _ = view.Close() })

			vpp.setFailure(func(msg api.Message) error {
				if _, ok := msg.(*interfaces.SwInterfaceSetMacAddress); ok {
					return tc.vppErr
				}
				return nil
			})

			err := view.SetMACAddress("eth0", "02:aa:bb:cc:dd:ee")
			if err == nil {
				t.Fatalf("SetMACAddress returned nil, want %v", tc.wantSentinel)
			}
			if !errors.Is(err, tc.wantSentinel) {
				t.Errorf("SetMACAddress error = %v, want errors.Is(_, %v)", err, tc.wantSentinel)
			}
			if _, isOperErr := errors.AsType[*opererr.Error](err); isOperErr {
				t.Errorf("transport error %v MUST NOT be wrapped as *opererr.Error", err)
			}
			if missing := view.MissingAnswer(); !errors.Is(missing, tc.wantSentinel) {
				t.Errorf("commitView.MissingAnswer() = %v, want errors.Is(_, %v)", missing, tc.wantSentinel)
			}
		})
	}

	t.Run("VPPApiError is an answer and does not trip MissingAnswer", func(t *testing.T) {
		vpp, b := newFakeVPPBackend(t)
		vpp.mu.Lock()
		vpp.links[5] = interfaces.SwInterfaceDetails{
			SwIfIndex:        5,
			SupSwIfIndex:     5,
			InterfaceName:    "eth0",
			InterfaceDevType: "dpdk",
			L2Address:        [6]byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x05},
		}
		vpp.mu.Unlock()
		if err := b.ensureChannel(); err != nil {
			t.Fatalf("ensureChannel: %v", err)
		}

		view := b.OpenCommitView()
		t.Cleanup(func() { _ = view.Close() })

		vpp.setFailure(func(msg api.Message) error {
			if _, ok := msg.(*interfaces.SwInterfaceSetMacAddress); ok {
				return api.UNIMPLEMENTED
			}
			return nil
		})

		err := view.SetMACAddress("eth0", "02:aa:bb:cc:dd:ee")
		if _, ok := errors.AsType[*opererr.Error](err); !ok {
			t.Fatalf("error type = %T (%v), want *opererr.Error", err, err)
		}
		if !errors.Is(err, api.UNIMPLEMENTED) {
			t.Errorf("errors.Is(%v, api.UNIMPLEMENTED) = false", err)
		}
		if missing := view.MissingAnswer(); missing != nil {
			t.Errorf("commitView.MissingAnswer() = %v, want nil for answered VPPApiError", missing)
		}
	})
}

func newMACVerifyTestBackend(ifaceName, devClass string, l2Addr [6]byte) (*vppBackendImpl, *macTestChannel) {
	details := interfaces.SwInterfaceDetails{
		SwIfIndex:        9,
		SupSwIfIndex:     9,
		InterfaceName:    ifaceName,
		InterfaceDevType: devClass,
		L2Address:        l2Addr,
	}
	ch := &macTestChannel{details: details}
	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
	b.populate.Do(func() {})
	b.names.Add(ifaceName, uint32(details.SwIfIndex), ifaceName)
	return b, ch
}

// TestVerifyMACChangeClasses proves VerifyMACChange inspects live
// SwInterfaceDetails read-only, refuses zero-L2Address VPP interfaces with
// actionable *opererr.Error answers, accepts interfaces with non-zero L2
// addresses, skips absent or not-yet-ready backends, and rejects malformed or
// non-EUI-48 MAC inputs before issuing any VPP RPC.
//
// VALIDATES: AC-1, AC-2, and EUI-48 boundary rejection in VerifyMACChange.
// PREVENTS: unsupported VPP MAC changes reaching apply, false refusals on L2
// interfaces, and mutating RPCs during commit verify.
func TestVerifyMACChangeClasses(t *testing.T) {
	const (
		reqMAC       = "02:aa:bb:cc:dd:ee"
		noL2Reason   = "interface has no L2 hardware address"
		verifyRefWhy = "VPP refuses MAC address changes on this interface type, so the commit is rejected before any interface is modified"
	)

	assertNoSetMACRequests := func(t *testing.T, ch *macTestChannel) {
		t.Helper()
		for _, m := range ch.requests {
			if _, ok := m.(*interfaces.SwInterfaceSetMacAddress); ok {
				t.Fatalf("VerifyMACChange MUST be read-only, but sent SwInterfaceSetMacAddress")
			}
		}
	}

	t.Run("zero L2Address interfaces refused", func(t *testing.T) {
		cases := []struct {
			name       string
			ifaceName  string
			devClass   string
			configPath string
			wantFix    string
		}{
			{
				name:       "local0",
				ifaceName:  "local0",
				devClass:   "local",
				configPath: "interface ethernet local0",
				wantFix:    "delete interface ethernet local0 mac address",
			},
			{
				name:       "ipip tunnel",
				ifaceName:  "ipip0",
				devClass:   vppDevClassIPIP,
				configPath: "interface ethernet ipip0",
				wantFix:    "delete interface ethernet ipip0 mac address",
			},
			{
				name:       "wireguard tunnel",
				ifaceName:  "wg0",
				devClass:   vppDevClassWireguard,
				configPath: "interface wireguard wg0",
				wantFix:    "delete interface wireguard wg0 mac address",
			},
			{
				name:       "gre tunnel",
				ifaceName:  "gre0",
				devClass:   vppDevClassGRE,
				configPath: "interface tunnel gre0 encapsulation gre",
				wantFix:    "delete interface tunnel gre0 encapsulation gre mac address",
			},
			{
				name:       "empty configPath falls back to show interface fix",
				ifaceName:  "ipip0",
				devClass:   vppDevClassIPIP,
				configPath: "",
				wantFix:    "ze show interface | limit name ipip0 | extensive",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				b, ch := newMACVerifyTestBackend(tc.ifaceName, tc.devClass, [6]byte{})
				err := b.VerifyMACChange(tc.ifaceName, reqMAC, tc.configPath)
				if err == nil {
					t.Fatal("VerifyMACChange returned nil, want refusal error")
				}
				assertNoSetMACRequests(t, ch)

				opErr, ok := errors.AsType[*opererr.Error](err)
				if !ok {
					t.Fatalf("error type = %T (%v), want *opererr.Error", err, err)
				}
				for _, want := range []string{tc.ifaceName, "(VPP " + tc.devClass + ")", reqMAC, noL2Reason} {
					if !strings.Contains(opErr.Problem(), want) {
						t.Errorf("Problem %q missing %q", opErr.Problem(), want)
					}
				}
				if opErr.Why() != verifyRefWhy {
					t.Errorf("Why() = %q, want %q", opErr.Why(), verifyRefWhy)
				}
				if opErr.Fix() != tc.wantFix {
					t.Errorf("Fix() = %q, want %q", opErr.Fix(), tc.wantFix)
				}
				if !strings.HasSuffix(err.Error(), "\nfix: "+tc.wantFix) {
					t.Errorf("rendered error %q does not end with fix line", err.Error())
				}
			})
		}
	})

	t.Run("non-zero L2Address interfaces allowed", func(t *testing.T) {
		l2MAC := [6]byte{0x02, 0x11, 0x22, 0x33, 0x44, 0x55}
		cases := []struct {
			name      string
			ifaceName string
			devClass  string
		}{
			{name: "loopback", ifaceName: "loop0", devClass: vppDevClassLoopback},
			{name: "dpdk", ifaceName: "GigabitEthernet0/8/0", devClass: "dpdk"},
			{name: "bond", ifaceName: "BondEthernet0", devClass: iface.TypeBond},
			{name: "af-packet", ifaceName: "host-eth0", devClass: "af-packet"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				b, ch := newMACVerifyTestBackend(tc.ifaceName, tc.devClass, l2MAC)
				if err := b.VerifyMACChange(tc.ifaceName, reqMAC, "interface ethernet "+tc.ifaceName); err != nil {
					t.Fatalf("VerifyMACChange(%s) = %v, want nil", tc.ifaceName, err)
				}
				assertNoSetMACRequests(t, ch)
			})
		}
	})

	t.Run("absent interface returns nil", func(t *testing.T) {
		b, ch := newMACVerifyTestBackend("loop0", vppDevClassLoopback, [6]byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x01})
		if err := b.VerifyMACChange("missing0", reqMAC, "interface dummy missing0"); err != nil {
			t.Fatalf("VerifyMACChange(missing0) = %v, want nil", err)
		}
		assertNoSetMACRequests(t, ch)
	})

	t.Run("backend not ready returns nil", func(t *testing.T) {
		t.Cleanup(withConnector(&fakeVPP{connected: false}))
		b := &vppBackendImpl{backendState: &backendState{names: newNameMap()}}
		if err := b.VerifyMACChange("ipip0", reqMAC, "interface ethernet ipip0"); err != nil {
			t.Fatalf("VerifyMACChange when backend not ready = %v, want nil", err)
		}
	})

	t.Run("boundary MAC inputs rejected before VPP RPC", func(t *testing.T) {
		cases := []struct {
			name       string
			mac        string
			configPath string
			wantFix    string
		}{
			{
				name:       "5-byte malformed MAC with configPath",
				mac:        "02:00:00:00:01",
				configPath: "interface ethernet xe0",
				wantFix:    "delete interface ethernet xe0 mac address",
			},
			{
				name:       "8-byte EUI-64 MAC with configPath",
				mac:        "02:00:00:00:00:00:00:01",
				configPath: "interface ethernet xe0",
				wantFix:    "delete interface ethernet xe0 mac address",
			},
			{
				name:       "8-byte EUI-64 MAC without configPath",
				mac:        "02:00:00:00:00:00:00:01",
				configPath: "",
				wantFix:    "ze show interface | limit name xe0 | extensive",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				b, ch := newMACVerifyTestBackend("xe0", "dpdk", [6]byte{})
				err := b.VerifyMACChange("xe0", tc.mac, tc.configPath)
				if err == nil {
					t.Fatalf("VerifyMACChange(%q) = nil, want error", tc.mac)
				}
				opErr, ok := errors.AsType[*opererr.Error](err)
				if !ok {
					t.Fatalf("error type = %T (%v), want *opererr.Error", err, err)
				}
				if opErr.Fix() != tc.wantFix {
					t.Errorf("Fix() = %q, want %q", opErr.Fix(), tc.wantFix)
				}
				if len(ch.requests) != 0 {
					t.Errorf("VPP requests = %d, want 0 for invalid MAC", len(ch.requests))
				}
			})
		}
	})
}

// TestVerifyMACChangeThroughCommitView proves commitView satisfies
// iface.MACChangeVerifier, refuses zero-L2Address interfaces without tripping
// MissingAnswer, and captures transport timeouts/disconnects in
// commitView.MissingAnswer so live commit verify fails closed.
//
// VALIDATES: A-2 and R-4 -- commitView routes VerifyMACChange through
// commitChannel and fails closed on unanswered dumps.
// PREVENTS: silently swallowing VPP timeouts or disconnects during live commit
// verify.
func TestVerifyMACChangeThroughCommitView(t *testing.T) {
	t.Run("refuses zero-L2Address interface through commitView", func(t *testing.T) {
		vpp, b := newFakeVPPBackend(t)
		vpp.mu.Lock()
		vpp.links[6] = interfaces.SwInterfaceDetails{
			SwIfIndex:        6,
			SupSwIfIndex:     6,
			InterfaceName:    "ipip0",
			InterfaceDevType: vppDevClassIPIP,
		}
		vpp.mu.Unlock()
		if err := b.ensureChannel(); err != nil {
			t.Fatalf("ensureChannel: %v", err)
		}

		view := b.OpenCommitView()
		t.Cleanup(func() { _ = view.Close() })

		verifier, ok := view.(iface.MACChangeVerifier)
		if !ok {
			t.Fatalf("commitView (%T) does not implement iface.MACChangeVerifier", view)
		}
		err := verifier.VerifyMACChange("ipip0", "02:aa:bb:cc:dd:ee", "interface ethernet ipip0")
		if err == nil {
			t.Fatal("VerifyMACChange(ipip0) = nil, want refusal")
		}
		opErr, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("error type = %T (%v), want *opererr.Error", err, err)
		}
		if opErr.Fix() != "delete interface ethernet ipip0 mac address" {
			t.Errorf("Fix() = %q, want delete fix", opErr.Fix())
		}
		if missing := view.MissingAnswer(); missing != nil {
			t.Errorf("commitView.MissingAnswer() = %v, want nil for answered refusal", missing)
		}
	})

	transportCases := []struct {
		name         string
		vppErr       error
		wantSentinel error
	}{
		{
			name:         "timeout captured in MissingAnswer",
			vppErr:       core.ErrReplyTimeout,
			wantSentinel: iface.ErrBackendTimeout,
		},
		{
			name:         "disconnect captured in MissingAnswer",
			vppErr:       core.ErrNotConnected,
			wantSentinel: iface.ErrBackendNotConnected,
		},
	}

	for _, tc := range transportCases {
		t.Run(tc.name, func(t *testing.T) {
			vpp, b := newFakeVPPBackend(t)
			vpp.mu.Lock()
			vpp.links[interface_types.InterfaceIndex(5)] = interfaces.SwInterfaceDetails{
				SwIfIndex:        5,
				SupSwIfIndex:     5,
				InterfaceName:    "eth0",
				InterfaceDevType: "dpdk",
				L2Address:        [6]byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x05},
			}
			vpp.mu.Unlock()
			if err := b.ensureChannel(); err != nil {
				t.Fatalf("ensureChannel: %v", err)
			}

			view := b.OpenCommitView()
			t.Cleanup(func() { _ = view.Close() })

			vpp.setFailure(func(msg api.Message) error {
				if _, ok := msg.(*interfaces.SwInterfaceDump); ok {
					return tc.vppErr
				}
				return nil
			})

			verifier, ok := view.(iface.MACChangeVerifier)
			if !ok {
				t.Fatalf("commitView (%T) does not implement iface.MACChangeVerifier", view)
			}
			err := verifier.VerifyMACChange("eth0", "02:aa:bb:cc:dd:ee", "interface ethernet eth0")
			if err == nil {
				t.Fatalf("VerifyMACChange returned nil, want %v", tc.wantSentinel)
			}
			if !errors.Is(err, tc.wantSentinel) {
				t.Errorf("VerifyMACChange error = %v, want errors.Is(_, %v)", err, tc.wantSentinel)
			}
			if _, isOperErr := errors.AsType[*opererr.Error](err); isOperErr {
				t.Errorf("transport error %v MUST NOT be wrapped as *opererr.Error", err)
			}
			if missing := view.MissingAnswer(); !errors.Is(missing, tc.wantSentinel) {
				t.Errorf("commitView.MissingAnswer() = %v, want errors.Is(_, %v)", missing, tc.wantSentinel)
			}
		})
	}
}
