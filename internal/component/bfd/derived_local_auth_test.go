// Design: docs/architecture/bfd.md -- one session per neighbor, whatever asks for it
// Related: rfc5882_auth_join_test.go -- the same refusal, over the host's own links
//
// VALIDATES: pluginService.EnsureSession refuses a second client whose
// authentication differs when the interface backend reports an address, in the
// peer's prefix, other than the one the first client pinned. Method: a backend
// answering one fixed link table, the seven-profile section of
// rfc5882_auth_join_test.go, and one client that pins 192.0.2.2 beside one that
// names no local address, in both orders.
// PREVENTS: the 2026-12-17 nightly red, where a device another suite left
// (zept0, 192.0.2.251/24) gave the second client a session of its own, on an
// authentication the first client's session does not run.
package bfd

import (
	"errors"
	"net/netip"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/ze-software/ze/internal/component/bfd/engine"
	ifcomp "github.com/ze-software/ze/internal/component/iface"
)

// linkTableBackend answers ListInterfaces with one link and leaves every other
// Backend method to the embedded nil interface: connectedLinks calls no other.
type linkTableBackend struct {
	ifcomp.Backend
	link ifcomp.InterfaceInfo
}

func (b *linkTableBackend) ListInterfaces() ([]ifcomp.InterfaceInfo, error) {
	return []ifcomp.InterfaceInfo{b.link}, nil
}

func (*linkTableBackend) Close() error { return nil }

// linkTableBackends numbers the registrations, because a backend name can be
// registered once per process and a test can run more than once in one.
var linkTableBackends atomic.Int64

// loadLinkTable makes the active interface backend report one link holding
// addresses, each in a /24, until the test ends.
func loadLinkTable(t *testing.T, device string, addresses ...string) {
	t.Helper()
	link := ifcomp.InterfaceInfo{Name: device, OsName: device, Index: 7}
	for _, addr := range addresses {
		link.Addresses = append(link.Addresses, ifcomp.AddrInfo{Address: addr, PrefixLength: 24})
	}
	name := "bfd-link-table-" + strconv.FormatInt(linkTableBackends.Add(1), 10)
	if err := ifcomp.RegisterBackend(name, func() (ifcomp.Backend, error) {
		return &linkTableBackend{link: link}, nil
	}); err != nil {
		t.Fatalf("RegisterBackend: %v", err)
	}
	if err := ifcomp.LoadBackend(name); err != nil {
		t.Fatalf("LoadBackend: %v", err)
	}
	t.Cleanup(func() {
		if err := ifcomp.CloseBackend(); err != nil {
			t.Errorf("CloseBackend: %v", err)
		}
	})
}

func TestAuthJoinRefusedWhenAnotherLocalIsDerived(t *testing.T) {
	tables := []struct {
		name, device string
		addresses    []string
	}{
		{name: "pinned address on no link", device: "zept0", addresses: []string{"192.0.2.251"}},
		{name: "two addresses on the link", device: "eth0", addresses: []string{"192.0.2.3", bgpLocalAddr.String()}},
	}
	for _, table := range tables {
		for _, order := range []string{"pinned first", "derived first"} {
			t.Run(table.name+"/"+order, func(t *testing.T) {
				loadLinkTable(t, table.device, table.addresses...)
				svc, loop, _ := authJoinFixture(t)

				first, second := bgpPeerSessionRequest("secure"), bgpPeerSessionRequest("open")
				if order == "pinned first" {
					second.Local = netip.Addr{}
				} else {
					first.Local = netip.Addr{}
				}
				if _, err := svc.EnsureSession(first); err != nil {
					t.Fatalf("EnsureSession(secure): %v", err)
				}
				if _, err := svc.EnsureSession(second); !errors.Is(err, engine.ErrAuthMismatch) {
					t.Fatalf("EnsureSession(open) error = %v, want engine.ErrAuthMismatch", err)
				}

				// The same second client under the session's own
				// authentication is the positive: it joins.
				second.Profile = "secure-twin"
				if _, err := svc.EnsureSession(second); err != nil {
					t.Fatalf("EnsureSession(secure-twin): %v, want the shared session", err)
				}
				snap := loop.Snapshot()
				if len(snap) != 1 {
					t.Fatalf("loop holds %d sessions, want 1", len(snap))
				}
				if snap[0].Refcount != 2 {
					t.Errorf("refcount = %d, want 2", snap[0].Refcount)
				}
			})
		}
	}
}
