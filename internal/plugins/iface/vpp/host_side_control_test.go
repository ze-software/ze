// Design: docs/architecture/iface/logical-name-resolution.md -- VPP LinuxControlBackend placement states
// Related: host_side.go -- LinuxControlDevice
// Related: host_side_state.go -- ownLinuxDevice, noLinuxDeviceError

package ifacevpp

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/opererr"
)

var _ iface.LinuxControlBackend = (*vppBackendImpl)(nil)

// requireNoLinuxDeviceError verifies that err is a structured *opererr.Error
// wrapping errNoLinuxDevice whose Problem names wantSubject and whose Fix
// points the operator at both "vpp lcp enabled true" and "ze show doctor".
func requireNoLinuxDeviceError(t *testing.T, err error, wantSubject string) {
	t.Helper()
	if err == nil {
		t.Fatalf("got nil error, want *opererr.Error naming %q", wantSubject)
	}
	if !errors.Is(err, errNoLinuxDevice) {
		t.Errorf("err = %v, want errors.Is(err, errNoLinuxDevice)", err)
	}
	var opErr *opererr.Error
	if !errors.As(err, &opErr) {
		t.Fatalf("err type = %T, want *opererr.Error", err)
	}
	if !strings.Contains(opErr.Problem(), wantSubject) {
		t.Errorf("Problem = %q, want it to name %q", opErr.Problem(), wantSubject)
	}
	if opErr.Why() == "" {
		t.Errorf("Why is empty on %+v", opErr)
	}
	if !strings.Contains(opErr.Fix(), "vpp lcp enabled true") {
		t.Errorf("Fix = %q, want it to mention \"vpp lcp enabled true\"", opErr.Fix())
	}
	if !strings.Contains(opErr.Fix(), "ze show doctor") {
		t.Errorf("Fix = %q, want it to mention \"ze show doctor\"", opErr.Fix())
	}
}

// TestVPPLinuxControlDevicePlacementStates validates AC-4 of
// spec-dataplane-seams-2-backend-typed-index: LinuxControlDevice succeeds only
// when the settled placement is placeOwn, the pair lives in the settled
// network namespace, and both Linux device name and ifindex are valid. Every
// other placement state, missing/incomplete pair, or invalid sw_if_index
// refuses with a structured *opererr.Error naming the interface or sw_if_index
// and pointing at "vpp lcp enabled true" and "ze show doctor".
//
// VALIDATES: AC-4 -- vppBackendImpl.LinuxControlDevice placement and field gates.
// PREVENTS: control-plane callers passing a VPP sw_if_index or foreign-netns
// LCP pair into Linux netlink or socket APIs.
func TestVPPLinuxControlDevicePlacementStates(t *testing.T) {
	t.Run("placeOwn_matching_netns_succeeds", func(t *testing.T) {
		vpp, b := newPairVPP(t, vppcomp.LCPSettings{})
		prepare(t, b)
		ensure(t, b, "eth0")

		want := iface.LinuxControlDevice{Name: "eth0", Index: vpp.devices["eth0"]}
		got, err := b.LinuxControlDevice(int(pairPort))
		if err != nil {
			t.Fatalf("LinuxControlDevice(pairPort) = %v, want nil", err)
		}
		if got != want {
			t.Fatalf("LinuxControlDevice(pairPort) = %+v, want %+v", got, want)
		}

		// Verify the backend satisfies iface.LinuxControlBackend directly.
		var ctrl iface.LinuxControlBackend = b
		resolved, err := ctrl.LinuxControlDevice(int(pairPort))
		if err != nil {
			t.Fatalf("LinuxControlBackend.LinuxControlDevice(pairPort) = %v, want nil", err)
		}
		if resolved != want {
			t.Fatalf("LinuxControlBackend.LinuxControlDevice(pairPort) = %+v, want %+v", resolved, want)
		}
	})

	nonOwnPlaces := []struct {
		name  string
		place pairPlace
	}{
		{"placeUndecided", pairPlace{kind: placeUndecided}},
		{"placeNamed", pairPlace{kind: placeNamed, netns: "core"}},
		{"placeUnopened", pairPlace{kind: placeUnopened, netns: "core", reason: errors.New("permission denied")}},
		{"placeElsewhere", pairPlace{kind: placeElsewhere}},
		{"placeUnknown", pairPlace{kind: placeUnknown, reason: errors.New("peer netns unknown")}},
	}
	for _, tc := range nonOwnPlaces {
		t.Run(tc.name, func(t *testing.T) {
			_, b := newPairVPP(t, vppcomp.LCPSettings{})
			b.hostSides.setPlace(tc.place)
			b.hostSides.record(pairPort, &hostPair{
				hostName:   "eth0",
				linuxIndex: 101,
				netns:      tc.place.netns,
			})
			got, err := b.LinuxControlDevice(int(pairPort))
			if got != (iface.LinuxControlDevice{}) {
				t.Errorf("got %+v on refusal, want zero value", got)
			}
			requireNoLinuxDeviceError(t, err, "eth0")
		})
	}

	t.Run("placeOwn_absent_pair", func(t *testing.T) {
		_, b := newPairVPP(t, vppcomp.LCPSettings{})
		b.hostSides.setPlace(pairPlace{kind: placeOwn})
		_, err := b.LinuxControlDevice(int(pairPort))
		requireNoLinuxDeviceError(t, err, "eth0")
	})

	t.Run("placeOwn_unregistered_sw_if_index_names_index", func(t *testing.T) {
		_, b := newPairVPP(t, vppcomp.LCPSettings{})
		b.hostSides.setPlace(pairPlace{kind: placeOwn})
		_, err := b.LinuxControlDevice(77)
		requireNoLinuxDeviceError(t, err, "sw_if_index 77")
	})

	t.Run("placeOwn_mismatched_netns", func(t *testing.T) {
		_, b := newPairVPP(t, vppcomp.LCPSettings{})
		b.hostSides.setPlace(pairPlace{kind: placeOwn, netns: ""})
		b.hostSides.record(pairPort, &hostPair{
			hostName:   "eth0",
			linuxIndex: 101,
			netns:      "foreign-ns",
		})
		_, err := b.LinuxControlDevice(int(pairPort))
		requireNoLinuxDeviceError(t, err, "eth0")
	})

	t.Run("placeOwn_empty_hostName", func(t *testing.T) {
		_, b := newPairVPP(t, vppcomp.LCPSettings{})
		b.hostSides.setPlace(pairPlace{kind: placeOwn})
		b.hostSides.record(pairPort, &hostPair{
			hostName:   "",
			linuxIndex: 101,
		})
		_, err := b.LinuxControlDevice(int(pairPort))
		requireNoLinuxDeviceError(t, err, "eth0")
	})

	t.Run("placeOwn_non_positive_linuxIndex", func(t *testing.T) {
		for _, idx := range []int{0, -5} {
			_, b := newPairVPP(t, vppcomp.LCPSettings{})
			b.hostSides.setPlace(pairPlace{kind: placeOwn})
			b.hostSides.record(pairPort, &hostPair{
				hostName:   "eth0",
				linuxIndex: idx,
			})
			_, err := b.LinuxControlDevice(int(pairPort))
			requireNoLinuxDeviceError(t, err, "eth0")
		}
	})

	t.Run("invalid_sw_if_index_bounds", func(t *testing.T) {
		_, b := newPairVPP(t, vppcomp.LCPSettings{})
		b.hostSides.setPlace(pairPlace{kind: placeOwn})
		for _, bad := range []int{0, -1, int(allSwIfIndex)} {
			_, err := b.LinuxControlDevice(bad)
			requireNoLinuxDeviceError(t, err, formatSwIfIndex(bad))
		}
	})
}
