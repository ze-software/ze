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

// addRed makes the instance red as Ze leaves one in the kernel: the VRF device, the rule
// of the local table behind the l3mdev rule, and an unreachable default route for each
// family. Without that route a lookup in red goes on to the local table of the default
// instance, and finds the loopback addresses there.
func addRed(t *testing.T) netlink.Link {
	t.Helper()
	const table = 1000
	red := vrftest.AddDevice(t, "red", table, OwnedAliasPrefix+"test")
	for family, everywhere := range map[int]string{unix.AF_INET: "0.0.0.0/0", unix.AF_INET6: "::/0"} {
		if err := (iprule.Local{Family: family, WithInstance: true}).Add(); err != nil {
			t.Fatal(err)
		}
		if err := (iprule.Local{Family: family}).Delete(); err != nil {
			t.Fatal(err)
		}
		_, destination, err := net.ParseCIDR(everywhere)
		if err != nil {
			t.Fatal(err)
		}
		// It is the only default route of the table, so any metric will do.
		if err := netlink.RouteAdd(&netlink.Route{
			Dst: destination, Type: unix.RTN_UNREACHABLE, Protocol: unix.RTPROT_STATIC, Priority: 4096, Table: table,
		}); err != nil {
			t.Fatalf("unreachable default route %s: %v", everywhere, err)
		}
	}
	return red
}

// answerWith makes listener answer each connection with word until the test ends. One
// goroutine serves the listener, and the cleanup closes the listener and waits for it.
func answerWith(t *testing.T, listener net.Listener, word string) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for { // Ends when the cleanup closes the listener.
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_, _ = io.WriteString(conn, word)
			_ = conn.Close()
		}
	}()
	t.Cleanup(func() {
		if err := listener.Close(); err != nil {
			t.Errorf("close the listener %q: %v", word, err)
		}
		<-done
	})
}

// wordFrom dials address in the instance with this device, and answers the word that the
// listener there sent.
func wordFrom(t *testing.T, device, network, address string) (string, error) {
	t.Helper()
	const wait = 5 * time.Second
	ctx, cancel := context.WithTimeout(t.Context(), wait)
	defer cancel()
	conn, err := Dial(ctx, device, network, address)
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetDeadline(time.Now().Add(wait)); err != nil {
		return "", err
	}
	word, err := io.ReadAll(conn)
	return string(word), err
}

// VALIDATES: a listener on every address of the default instance and one with the same port
// on every address of a named instance are open together, whichever is opened first, and
// each gets the connections of its own instance only. Both instances hold the same
// addresses, so only the instance can tell the two apart. The third form is the socket
// that takes IPv4 and IPv6, which Go opens for the network "tcp".
// PREVENTS: a management service that cannot be opened in a VRF beside the one of the
// default instance, or that answers there in its place.
//
// MUTATION: take the Control of the device out of Listen, and the second listener of each
// case is refused because the address is in use.
func TestWildcardInBothInstances(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	const address4, address6 = "192.0.2.1", "2001:db8::1"
	addresses := []string{address4 + "/24", address6 + "/64"}
	vrftest.AddDummy(t, "member", addRed(t), addresses...)
	vrftest.AddDummy(t, "outside", nil, addresses...)

	for _, order := range []struct {
		name    string
		devices []string
	}{
		{"main first", []string{"", "red"}},
		{"red first", []string{"red", ""}},
	} {
		t.Run(order.name, func(t *testing.T) {
			for _, form := range []struct {
				network, wildcard string
				dialed            []string
			}{
				{"tcp4", "0.0.0.0", []string{address4}},
				{"tcp6", "::", []string{address6}},
				{"tcp", "::", []string{address4, address6}},
			} {
				t.Run(form.network+" "+form.wildcard, func(t *testing.T) {
					port := "0" // The kernel chooses for the first, and the second takes the same.
					for _, device := range order.devices {
						listener, err := Listen(t.Context(), device, form.network, net.JoinHostPort(form.wildcard, port))
						if err != nil {
							t.Fatalf("listen in %q on port %s: %v", device, port, err)
						}
						answerWith(t, listener, "from "+device)
						if _, port, err = net.SplitHostPort(listener.Addr().String()); err != nil {
							t.Fatal(err)
						}
					}
					for _, device := range order.devices {
						for _, address := range form.dialed {
							got, err := wordFrom(t, device, "tcp", net.JoinHostPort(address, port))
							if err != nil || got != "from "+device {
								t.Errorf("dial %s in %q reached %q, error %v", address, device, got, err)
							}
						}
					}
				})
			}
		})
	}
}

// VALIDATES: nobody reaches a listener on a loopback address in an instance to which Ze gave
// none: the kernel refuses the listener, or the dial of it in that instance. The log says
// which of the two, with the error. The default instance reaches its own loopback address,
// and red opens a listener on every address, so neither a missing family nor a missing
// device can pass for the answer.
// PREVENTS: a design that refuses loopback listeners in an instance while they work there.
//
// MUTATION: give the device 127.0.0.1/8 and ::1/128 with vrftest.AddAddress after addRed, and
// both the listen and the dial succeed.
func TestNoLoopbackInInstance(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	addRed(t)

	for _, tc := range []struct{ network, loopback, wildcard string }{
		{"tcp4", "127.0.0.1", "0.0.0.0"},
		{"tcp6", "::1", "::"},
	} {
		t.Run(tc.loopback, func(t *testing.T) {
			outside, err := Listen(t.Context(), "", tc.network, net.JoinHostPort(tc.loopback, "0"))
			if err != nil {
				t.Fatalf("listen in the default instance: %v", err)
			}
			answerWith(t, outside, "from main")
			if got, err := wordFrom(t, "", tc.network, outside.Addr().String()); err != nil || got != "from main" {
				t.Fatalf("dial in the default instance reached %q, error %v", got, err)
			}
			everywhere, err := Listen(t.Context(), "red", tc.network, net.JoinHostPort(tc.wildcard, "0"))
			if err != nil {
				t.Fatalf("listen in red on every address: %v", err)
			}
			if err := everywhere.Close(); err != nil {
				t.Fatal(err)
			}

			inside, err := Listen(t.Context(), "red", tc.network, net.JoinHostPort(tc.loopback, "0"))
			if err != nil {
				t.Logf("ANSWER: the LISTEN on %s in red is refused: %v", tc.loopback, err)
				return
			}
			t.Cleanup(func() {
				if err := inside.Close(); err != nil {
					t.Errorf("close: %v", err)
				}
			})
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			// The kernel completes a connection before anybody accepts it, so a dial that
			// succeeds is the whole answer.
			conn, err := Dial(ctx, "red", tc.network, inside.Addr().String())
			if err != nil {
				t.Logf("ANSWER: the listen on %s in red succeeds, and the DIAL is refused: %v", tc.loopback, err)
				return
			}
			t.Errorf("red has no loopback address, and a dial in it reached the listener on %s", inside.Addr())
			if err := conn.Close(); err != nil {
				t.Errorf("close: %v", err)
			}
		})
	}
}
