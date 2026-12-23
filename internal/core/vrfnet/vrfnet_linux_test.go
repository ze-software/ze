package vrfnet

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

// VALIDATES: spec-vrf-3-linux-instances AC-20 -- the links of named instances are the
// VRF devices with Ze's mark and their members. A VRF device without the mark, its
// members, the ports of a marked bridge and every other link are not among them.
// PREVENTS: a router with a hand-made VRF losing the addresses in it, and the ports of
// a bridge that Ze owns read as members of an instance.
func TestInstanceLinks(t *testing.T) {
	attributes := func(index, master int, alias string) netlink.LinkAttrs {
		return netlink.LinkAttrs{Index: index, MasterIndex: master, Alias: alias}
	}
	links := []netlink.Link{
		// A member comes before its device: the order of a listing means nothing.
		&netlink.Dummy{LinkAttrs: attributes(1, 10, "")},
		&netlink.Vrf{LinkAttrs: attributes(10, 0, OwnedAliasPrefix+"instance")},
		&netlink.Vrf{LinkAttrs: attributes(11, 0, "made by hand")},
		&netlink.Dummy{LinkAttrs: attributes(2, 11, "")},
		&netlink.Bridge{LinkAttrs: attributes(12, 0, OwnedAliasPrefix+"bridge")},
		&netlink.Dummy{LinkAttrs: attributes(3, 12, "")},
		&netlink.Dummy{LinkAttrs: attributes(4, 0, "")},
	}
	if got := slices.Sorted(maps.Keys(InstanceLinksIn(links))); !slices.Equal(got, []int{1, 10}) {
		t.Errorf("links of instances = %v, want 1 and 10", got)
	}
	if got := InstanceLinksIn(links[2:]); len(got) != 0 {
		t.Errorf("links of instances with no marked VRF device = %v, want none", got)
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-20 -- a router with no l3mdev rule has no
// instance, and an answer is given although its links cannot be listed. With the rule,
// links that cannot be listed are an error, and so are rules that cannot be.
// PREVENTS: a router with no instance that ends its BGP sessions because its table of
// links changes under every read, and an instance whose members are missed in silence.
func TestInstanceLinksNeedTheL3mdevRule(t *testing.T) {
	interrupted := func() ([]netlink.Link, error) { return nil, netlink.ErrDumpInterrupted }
	rules := func(l3mdev bool) func() ([]iprule.Installed, error) {
		return func() ([]iprule.Installed, error) {
			return []iprule.Installed{{Rule: *netlink.NewRule()}, {Rule: *netlink.NewRule(), L3mdev: l3mdev}}, nil
		}
	}
	if got, err := readInstanceLinks(PresenceUnknown, rules(false), interrupted); err != nil || len(got) != 0 {
		t.Errorf("with no l3mdev rule: %v, error %v, want no link and no error", got, err)
	}
	if _, err := readInstanceLinks(PresenceUnknown, rules(true), interrupted); !errors.Is(err, netlink.ErrDumpInterrupted) {
		t.Errorf("with the l3mdev rule: error %v, want the interrupted listing", err)
	}
	refused := errors.New("refused")
	noRules := func() ([]iprule.Installed, error) { return nil, refused }
	if _, err := readInstanceLinks(PresenceUnknown, noRules, interrupted); !errors.Is(err, refused) {
		t.Errorf("with no listing of rules: error %v, want it", err)
	}
}

// VALIDATES: a kernel with no support for routing rules, or with none for the family, has
// no instance, because a VRF device needs that support. The links are not listed.
// PREVENTS: BGP and the connected routes failing on a small kernel that never had one.
//
// MUTATION: take either error out of hasNoRuleSupport, or answer true for each error (see
// TestInstanceLinksNeedTheL3mdevRule).
func TestInstanceLinksWithNoRuleSupport(t *testing.T) {
	links := func() ([]netlink.Link, error) { t.Error("the links were listed"); return nil, nil }
	for _, answer := range []error{unix.EOPNOTSUPP, unix.EAFNOSUPPORT} {
		rules := func() ([]iprule.Installed, error) { return nil, fmt.Errorf("list rules: %w", answer) }
		if got, err := readInstanceLinks(PresenceUnknown, rules, links); err != nil || len(got) != 0 {
			t.Errorf("%v: %v, error %v, want no link and no error", answer, got, err)
		}
	}
}

// VALIDATES: once the process has an instance, its links are listed whatever the rules
// say. While a watcher of the links has seen none, the kernel is asked nothing.
// PREVENTS: a member of an instance taken for an interface of the default one after
// somebody deleted the l3mdev rule, and a dump of the rules for each route change.
//
// MUTATION: take the PresenceInUse case out of readInstanceLinks, or the PresenceNone one.
func TestInstanceLinksFollowThePresence(t *testing.T) {
	asked := ""
	rules := func() ([]iprule.Installed, error) { asked += "rules "; return nil, nil }
	links := func() ([]netlink.Link, error) {
		asked += "links "
		return []netlink.Link{
			&netlink.Vrf{Index: 1, Alias: OwnedAliasPrefix + "red", Table: 1001},
			&netlink.Dummy{Index: 10, MasterIndex: 1},
		}, nil
	}
	for _, tc := range []struct {
		presence Presence
		asked    string
		found    int
	}{
		{PresenceInUse, "links ", 2},
		{PresenceNone, "", 0},
		{PresenceUnknown, "rules ", 0},
		{PresenceUnspecified, "rules ", 0},
	} {
		asked = ""
		got, err := readInstanceLinks(tc.presence, rules, links)
		if err != nil {
			t.Fatal(err)
		}
		if asked != tc.asked || len(got) != tc.found {
			t.Errorf("presence %d: asked %q and found %v, want %q and %d links", tc.presence, asked, got, tc.asked, tc.found)
		}
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-16 -- Listen and Dial with a device work in
// that instance, while the same address and port is open in the default instance, and
// each listener gets the connections of its own instance only.
// PREVENTS: a service whose socket is bound after its address, which would take the
// port of the default instance.
func TestListenAndDialInInstance(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	red := vrftest.AddDevice(t, "red", 1000, OwnedAliasPrefix+"test")
	vrftest.AddDummy(t, "member", red, "192.0.2.1/24")
	vrftest.AddDummy(t, "outside", nil, "192.0.2.1/24")
	// The kernel asks the local table first, where equal addresses of two instances
	// meet. Ze moves that rule behind the l3mdev rule when an instance exists.
	for _, family := range []int{unix.AF_INET, unix.AF_INET6} {
		if err := (iprule.Local{Family: family, WithInstance: true}).Add(); err != nil {
			t.Fatal(err)
		}
		if err := (iprule.Local{Family: family}).Delete(); err != nil {
			t.Fatal(err)
		}
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	inside, err := Listen(ctx, "red", "tcp4", "192.0.2.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = inside.Close() }()
	address := inside.Addr().String()
	outside, err := Listen(ctx, "", "tcp4", address)
	if err != nil {
		t.Fatalf("the same address and port in the default instance: %v", err)
	}
	defer func() { _ = outside.Close() }()

	for device, listener := range map[string]net.Listener{"red": inside, "": outside} {
		go func() {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_, _ = io.WriteString(conn, "from "+device)
			_ = conn.Close()
		}()
		conn, err := Dial(ctx, device, "tcp4", address)
		if err != nil {
			t.Fatalf("dial in %q: %v", device, err)
		}
		if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(conn)
		if err != nil || string(got) != "from "+device {
			t.Errorf("dial in %q reached %q, error %v", device, got, err)
		}
		if err := conn.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	}
}
