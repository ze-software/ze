//go:build linux

// Design: docs/features/interfaces.md -- Router Advertisement Linux control-plane resolution on VPP LCP
// Related: sender_linux.go -- resolveRAInterface, NewSender, and wanResolver.holdsDefault

package ifacera

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
)

const testVPPBackendName = "vpp"

type fakeVPPControlBackend struct {
	iface.Backend
	links     map[string]*iface.InterfaceInfo
	lcpDevice map[int]iface.LinuxControlDevice
}

func (b *fakeVPPControlBackend) Close() error { return nil }

func (b *fakeVPPControlBackend) GetLink(name string) (*iface.InterfaceInfo, error) {
	info, ok := b.links[name]
	if !ok {
		return nil, fmt.Errorf("%w: %s", iface.ErrInterfaceNotFound, name)
	}
	cp := *info
	return &cp, nil
}

func (b *fakeVPPControlBackend) GetInterface(name string) (*iface.InterfaceInfo, error) {
	return b.GetLink(name)
}

func (b *fakeVPPControlBackend) LinuxControlDevice(index int) (iface.LinuxControlDevice, error) {
	if dev, ok := b.lcpDevice[index]; ok {
		return dev, nil
	}
	return iface.LinuxControlDevice{}, opererr.New(
		fmt.Sprintf("interface sw_if_index %d has no Linux control device in Ze's network namespace", index),
		"VPP LCP is not enabled in Ze's network namespace for this interface",
		"set vpp lcp enabled true; ze show doctor",
	)
}

var (
	vppControlBackendInstance = &fakeVPPControlBackend{}
	vppControlBackendRegOnce  sync.Once
)

func loadFakeVPPControlBackend(t *testing.T, links map[string]*iface.InterfaceInfo, lcp map[int]iface.LinuxControlDevice) {
	t.Helper()
	vppControlBackendRegOnce.Do(func() {
		if err := iface.RegisterBackend(testVPPBackendName, func() (iface.Backend, error) {
			return vppControlBackendInstance, nil
		}); err != nil {
			t.Fatalf("register fake vpp backend: %v", err)
		}
	})
	vppControlBackendInstance.links = links
	vppControlBackendInstance.lcpDevice = lcp
	if err := iface.LoadBackend(testVPPBackendName); err != nil {
		t.Fatalf("load fake vpp backend: %v", err)
	}
	t.Cleanup(func() { _ = iface.CloseBackend() })
}

// VALIDATES: AC-4 -- RA sender resolves its control device via
// iface.ResolveLinuxControl (and wanResolver.holdsDefault resolves its WAN
// index via iface.ResolveLinuxIndex). On VPP with a placeOwn LCP TAP pair both
// use the TAP's Linux name/index; without an LCP pair NewSender refuses cleanly
// propagating the vpp lcp enabled true opererr without touching a kernel socket.
// PREVENTS: passing VPP sw_if_index into ipv6.ControlMessage / JoinGroup /
// wanDefaults.holds or VPP OsName into SO_BINDTODEVICE.
func TestRAResolveLinuxControl(t *testing.T) {
	const (
		tapName     = "lcp-tap0"
		wantLCPHint = "vpp lcp enabled true"
	)

	t.Run("vpp with placeOwn LCP uses TAP name, Linux index, and OperMAC", func(t *testing.T) {
		const ifName = "ra-vpp-lcp0"
		loadFakeVPPControlBackend(t,
			map[string]*iface.InterfaceInfo{
				ifName: {
					Name:   ifName,
					OsName: "GigabitEthernet0/8/0",
					Index:  3,
					MAC:    "02:11:22:33:44:55",
					State:  iface.LinkStateUp,
				},
			},
			map[int]iface.LinuxControlDevice{
				3: {Name: tapName, Index: 73},
			},
		)

		dev, mac, err := resolveRAInterface(ifName)
		if err != nil {
			t.Fatalf("resolveRAInterface(%q): %v", ifName, err)
		}
		if dev.Name != tapName {
			t.Fatalf("dev.Name = %q, want LCP TAP %q", dev.Name, tapName)
		}
		if dev.Index != 73 {
			t.Fatalf("dev.Index = %d, want LCP Linux index 73 (not VPP sw_if_index 3)", dev.Index)
		}
		wantMAC := []byte{0x02, 0x11, 0x22, 0x33, 0x44, 0x55}
		if !bytes.Equal(mac, wantMAC) {
			t.Fatalf("sourceMAC = %x, want %x", mac, wantMAC)
		}

		// wanResolver.holdsDefault compares against Linux index (73), not VPP sw_if_index (3).
		defaults := newWANDefaults()
		defaults.links[73] = struct{}{}
		wans := newWANResolver("lan0", slogutil.DiscardLogger())
		if !wans.holdsDefault([]string{ifName}, defaults) {
			t.Fatal("wanResolver.holdsDefault returned false when Linux TAP index 73 holds default")
		}
		delete(defaults.links, 73)
		defaults.links[3] = struct{}{}
		if wans.holdsDefault([]string{ifName}, defaults) {
			t.Fatal("wanResolver.holdsDefault matched VPP sw_if_index 3 instead of Linux TAP index 73")
		}
	})

	t.Run("vpp without LCP refuses NewSender with vpp lcp enabled true before opening socket", func(t *testing.T) {
		const ifName = "ra-vpp-nolcp0"
		loadFakeVPPControlBackend(t,
			map[string]*iface.InterfaceInfo{
				ifName: {
					Name:   ifName,
					OsName: "GigabitEthernet0/9/0",
					Index:  5,
					MAC:    "02:11:22:33:44:66",
					State:  iface.LinkStateUp,
				},
			},
			nil,
		)

		_, err := NewSender(iface.RASenderSpec{Interface: ifName}, slogutil.DiscardLogger())
		if err == nil {
			t.Fatal("NewSender succeeded on VPP without LCP, want refusal")
		}
		oe, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("error = %T (%v), want wrapped *opererr.Error", err, err)
		}
		if !strings.Contains(oe.Fix(), wantLCPHint) {
			t.Fatalf("opererr.Fix() = %q, want it to name %q", oe.Fix(), wantLCPHint)
		}
		if !strings.Contains(err.Error(), ifName) {
			t.Fatalf("error = %q, want it to name interface %q", err.Error(), ifName)
		}

		var out bytes.Buffer
		wans := newWANResolver("lan0", slog.New(slog.NewTextHandler(&out, nil)))
		defaults := newWANDefaults()
		defaults.links[5] = struct{}{}
		if wans.holdsDefault([]string{ifName}, defaults) {
			t.Fatal("wanResolver.holdsDefault matched VPP sw_if_index 5 when LCP is absent")
		}
		if !strings.Contains(out.String(), wantLCPHint) {
			t.Fatalf("wanResolver warning did not surface missing LCP fix:\n%s", out.String())
		}
	})
}
