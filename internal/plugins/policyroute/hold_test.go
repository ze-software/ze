// Design: docs/architecture/policyroute/policy-routing.md -- the move of an interface between network instances
// Related: hold_state.go -- hold, release, lift and toHold
// Related: installer_test.go -- fakeKernel
// Related: queued_test.go -- restoringFirewall

package policyroute

import (
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/opererr"
)

// redPlace is the network instance of these tests.
var redPlace = place{Instance: "red", Table: 1001}

const (
	dropped  = "drop"
	ordinary = "ordinary"
)

// scriptedFirewall answers its next reconciles as told: refuse writes nothing, lose writes
// and answers an error, queue writes nothing. Without a word the kernel takes the table.
type scriptedFirewall struct {
	restoringFirewall
	next []string
}

func (f *scriptedFirewall) state() *policyState {
	s := f.restoringFirewall.state()
	take := s.reconcile
	s.reconcile = func() error {
		word := ""
		if len(f.next) > 0 {
			word, f.next = f.next[0], f.next[1:]
		}
		switch word {
		case "refuse":
			return errRefusedByTest
		case "lose":
			return errors.Join(take(), errRefusedByTest)
		case "queue":
			return errTablesQueued
		default:
			return take()
		}
	}
	return s
}

// path answers where the kernel sends a TCP packet that arrives on device: "drop", "table
// N", "via <next hop>", or "ordinary" when no policy takes it anywhere.
func (k *fakeKernel) path(device string) string {
	if k.table == nil {
		return ordinary
	}
	for _, term := range k.table.Chains[0].Terms {
		if !takesFrom(term.Matches, device) {
			continue
		}
		if k.leavesOut(&term, device) {
			continue
		}
		for _, action := range term.Actions {
			if jump, ok := action.(firewall.Jump); ok {
				at := slices.IndexFunc(k.table.Chains, func(c firewall.Chain) bool { return c.Name == jump.Target })
				last := k.table.Chains[at].Terms[len(k.table.Chains[at].Terms)-1]
				action = last.Actions[0]
			}
			switch action := action.(type) {
			case firewall.Accept:
				return ordinary
			case firewall.Drop:
				return dropped
			case firewall.SetMark:
				return k.markLeads(action.Value)
			}
		}
	}
	return ordinary
}

// leavesOut reports whether term jumps to a chain that returns every packet of device.
func (k *fakeKernel) leavesOut(term *firewall.Term, device string) bool {
	for _, action := range term.Actions {
		jump, jumps := action.(firewall.Jump)
		if !jumps {
			continue
		}
		at := slices.IndexFunc(k.table.Chains, func(c firewall.Chain) bool { return c.Name == jump.Target })
		for _, inner := range k.table.Chains[at].Terms {
			if _, returns := inner.Actions[0].(firewall.Return); !returns {
				continue
			}
			if slices.Contains(inner.Matches, firewall.Match(firewall.MatchInputInterface{Name: device})) {
				return true
			}
		}
	}
	return false
}

// takesFrom answers for a packet with no mark that every other match takes.
func takesFrom(matches []firewall.Match, device string) bool {
	for _, match := range matches {
		switch match := match.(type) {
		case firewall.MatchMark:
			return false
		case firewall.MatchInputInterface:
			if match.Name != device && (!match.Wildcard || !strings.HasPrefix(device, match.Name)) {
				return false
			}
		}
	}
	return true
}

func (k *fakeKernel) markLeads(mark uint32) string {
	for _, rule := range k.rules {
		if rule.Mark != mark {
			continue
		}
		for _, route := range k.routes {
			if route.Table == rule.Table {
				return "via " + route.NextHop.String()
			}
		}
		if rule.Table >= autoTableBase && rule.Table <= autoTableMax {
			return ordinary
		}
		return "table " + strconv.Itoa(int(rule.Table))
	}
	return ordinary
}

// put moves device to at, which deletes the next-hop routes over it as the kernel does.
func (k *fakeKernel) put(device string, at place) {
	k.where[device] = linkPlace{place: at, Up: true}
	k.routes = slices.DeleteFunc(k.routes, func(r autoRouteSpec) bool { return r.Member == device })
}

// movingKernel has the device of red and eth5, eth6 and eth7. Only eth5 changes its place.
func movingKernel(eth5 place) *fakeKernel {
	k := newFakeKernel("10.5.0.9")
	k.router = map[string][]netip.Addr{"red": {netip.MustParseAddr("10.5.0.1")}}
	k.where = map[string]linkPlace{"red": {place: redPlace, Up: true, Own: true}}
	for _, device := range []string{"eth5", "eth6", "eth7"} {
		k.put(device, place{})
	}
	k.put("eth5", eth5)
	return k
}

func tables() map[string]uint32 { return map[string]uint32{redPlace.Instance: redPlace.Table} }

// moveConfig has eth5 at one place, with a policy that sends it to table, and a policy on
// eth6 that never changes.
func moveConfig(eth5 place, table int) policyConfig {
	return policyConfig{instances: tables(), policies: []PolicyRoute{
		on(steering("p", table), "eth5@"+eth5.Instance),
		on(steering("q", 300), "eth6"),
	}}
}

type direction struct {
	name     string
	from, to place
}

var directions = []direction{{"join", place{}, redPlace}, {"leave", redPlace, place{}}}

// moving answers a state with the old configuration, table 100, in a reload. From here on
// every write of the kernel is checked: a packet of eth5 goes to the table of the place eth5
// is in now or is dropped, and eth6 keeps its own.
func moving(t *testing.T, d direction) (*scriptedFirewall, *policyState) {
	t.Helper()
	f := &scriptedFirewall{restoringFirewall: restoringFirewall{k: movingKernel(d.from)}}
	s := f.state()
	mustDo(t, s.apply(moveConfig(d.from, 100)))
	f.k.check = func(write string) { t.Helper(); checkPaths(t, f.k, d, write) }
	f.k.check("the start")
	s.beginReload()
	return f, s
}

func checkPaths(t *testing.T, k *fakeKernel, d direction, when string) {
	t.Helper()
	right := map[place]string{d.from: "table 100", d.to: "table 200"}[k.where["eth5"].place]
	if got := k.path("eth5"); got != right && got != dropped {
		t.Errorf("after %s eth5 goes %s, want %s or a drop", when, got, right)
	}
	if got := k.path("eth6"); got != "table 300" {
		t.Errorf("after %s eth6 goes %s, want table 300", when, got)
	}
}

// moves answers interfaces that move, each on the device of its own name.
func moves(names ...string) movingInterfaces {
	var holds []heldInterface
	for _, name := range names {
		holds = append(holds, heldInterface{Name: name, Device: name})
	}
	return movingOf(holds)
}

func mustDo(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantPath(t *testing.T, k *fakeKernel, device, want string) {
	t.Helper()
	if got := k.path(device); got != want {
		t.Fatalf("%s goes %s, want %s", device, got, want)
	}
}

// wakeOnce is one interface event for the worker.
func wakeOnce(s *policyState) {
	s.repair()
	s.refreshGuards()
}

// VALIDATES: spec-vrf-3-linux-instances AC-33, AC-36 -- in both directions of a move every
// packet of the policy is dropped from the hold to the install, and no write in between lets
// one go by the routes of the other place. A tick, an event with a lost route, a new router
// address and an install of the new configuration before the move each leave the hold in
// place. The policy of another interface loses no rule, number or route, and the hold is one
// update of ze_pr.
// PREVENTS: a worker or a guard that registers ze_pr without the hold, and an install that
// ends it while the interface has not moved.
// MUTATION: syncGuards registering filled.Tables without heldTables, or losing holds in its
// copy, turns "a guard sync" of "leave" red; "join" has no guard. switchTo without heldTables
// turns the look right after the hold red. move without holds in its copy turns "an install"
// red. lift without its test of reloading turns "a tick" red. toHold answering nothing turns
// "an install" red. goBack without the holds of old turns "its undo" red.
func TestHoldLastsUntilTheMove(t *testing.T) {
	for _, d := range directions {
		t.Run(d.name, func(t *testing.T) {
			f, s := moving(t, d)
			k := f.k
			rules, before := slices.Clone(k.rules), len(k.writes)
			mustDo(t, s.hold(moves("eth5")))
			wantPath(t, k, "eth5", dropped)
			if writes := k.writes[before:]; !slices.Equal(writes, []string{"ze_pr"}) || !slices.Equal(k.rules, rules) {
				t.Fatalf("the hold wrote %v, want one update of ze_pr", writes)
			}

			old := s.snapshot()
			for _, step := range []struct {
				name string
				do   func()
			}{
				{"a tick", func() { tickOnce(s) }},
				{"an event", func() { wakeOnce(s) }},
				{"a guard sync", func() {
					// The second address is for a hold that the first one lost from current.
					for _, address := range []string{"10.5.0.2", "10.5.0.3"} {
						k.router["red"] = append(k.router["red"], netip.MustParseAddr(address))
						s.refreshGuards()
						mustDo(t, s.reconcile()) // As another owner of a table asks for.
					}
				}},
				{"an install", func() { mustDo(t, s.apply(moveConfig(d.to, 200))) }},
				{"its undo", func() { mustDo(t, s.undo(old)) }},
			} {
				step.do()
				if got := k.path("eth5"); got != dropped {
					t.Fatalf("after %s eth5 goes %s, want a drop", step.name, got)
				}
			}

			k.put("eth5", d.to)
			k.check("the move")
			tickOnce(s)
			wakeOnce(s)
			wantPath(t, k, "eth5", dropped)
			mustDo(t, s.apply(moveConfig(d.to, 200)))
			wantPath(t, k, "eth5", "table 200")
			s.endReload()
			wantPath(t, k, "eth5", "table 200")
			if len(s.current.holds) != 0 {
				t.Fatalf("still held: %v", s.current.holds)
			}
		})
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-37 -- a hold that the firewall refuses, whose
// answer is lost, or that a filter restore would queue fails before anything moves. The old
// policy works, now or at the first tick after the reload, and no later reconcile installs
// the hold. A queued one names the interface, the policy, the cause and the way round.
// PREVENTS: a failed hold that stays registered and drops the packets for good, and a queued
// one that comes after the interface moved.
// MUTATION: hold without the register of the old form after a queued answer turns "queued"
// and "queued, and the restore ended" red. hold answering nil there turns both red. switchTo
// without putting the form from before back turns "answer lost" red.
func TestHoldFailsAndHoldsNothing(t *testing.T) {
	for _, test := range []struct {
		name   string
		words  []string
		queued bool
	}{
		{"refused", []string{"refuse"}, false},
		{"answer lost", []string{"lose"}, false},
		{"answer lost and not put back", []string{"lose", "refuse"}, false},
		{"queued", []string{"queue", "queue"}, true},
		{"queued, and the restore ended", []string{"queue"}, true},
		{"queued, then refused", []string{"queue", "refuse"}, true},
	} {
		for _, d := range directions {
			t.Run(test.name+" "+d.name, func(t *testing.T) {
				f, s := moving(t, d)
				f.next = test.words
				err := s.hold(moves("eth5"))
				if err == nil {
					t.Fatal("the hold succeeded")
				}
				if errors.Is(err, errTablesQueued) != test.queued {
					t.Fatalf("got %v, queued must be %t", err, test.queued)
				}
				if test.queued {
					for _, part := range []string{"eth5", "policy route p", "filter restore", "commit the change of network instance first"} {
						if !strings.Contains(wholeText(err), part) {
							t.Errorf("%q does not say %q", wholeText(err), part)
						}
					}
				}
				if s.current == nil || len(s.current.holds) != 0 {
					t.Fatal("the failed hold is still noted")
				}
				s.endReload()
				tickOnce(s)
				mustDo(t, s.reconcile()) // The end of a restore, or another owner.
				wantPath(t, f.k, "eth5", "table 100")
			})
		}
	}
}

func wholeText(err error) string {
	var refusal *opererr.Error
	if !errors.As(err, &refusal) {
		return err.Error()
	}
	return refusal.Problem() + " " + refusal.Why() + " " + refusal.Fix()
}

// VALIDATES: spec-vrf-3-linux-instances AC-35 -- an install that fails after the move, and
// one that a later step undoes, leave eth5 dropped until it is back. Then release gives the
// old policy back, and nothing stays held. An install that a filter restore queues drops the
// packets until the restore ends.
// PREVENTS: the rules of the old configuration on an interface that is still in its new
// network instance, and one of the new configuration on one that went back.
// MUTATION: switchTo putting current.result.Tables back without heldTables turns "refused"
// and "answer lost" red. goBack without both the holds of old and toHold turns "undone" red
// (TestHoldLastsUntilTheMove and TestUndoHoldsWhatIsAway have each alone). release without
// lookAgain turns every case red.
func TestInstallFailsAfterTheMove(t *testing.T) {
	for _, test := range []struct {
		name  string
		words []string
		undo  bool
	}{
		{"refused", []string{"refuse"}, false},
		{"answer lost", []string{"lose"}, false},
		{"undone", nil, true},
		{"queued and undone", []string{"queue", "queue"}, true},
	} {
		for _, d := range directions {
			t.Run(test.name+" "+d.name, func(t *testing.T) {
				f, s := moving(t, d)
				mustDo(t, s.hold(moves("eth5")))
				f.k.put("eth5", d.to)
				old := s.snapshot()
				f.next = test.words
				err := s.apply(moveConfig(d.to, 200))
				if (err == nil) != test.undo {
					t.Fatalf("the install answered %v", err)
				}
				if test.undo {
					mustDo(t, s.undo(old))
				}
				wantPath(t, f.k, "eth5", dropped)
				f.k.put("eth5", d.from)
				f.k.check("the way back")
				mustDo(t, s.release())
				wantPath(t, f.k, "eth5", "table 100")
				s.endReload()
				tickOnce(s)
				wantPath(t, f.k, "eth5", "table 100")
				if len(s.current.holds) != 0 {
					t.Fatalf("still held: %v", s.current.holds)
				}
			})
		}
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-35 -- release holds the interface that is not
// back and no other, answers an error that names it and what brings it back, and ends the
// reload, so the finding says the same at once, with no completion. When the interface is back, the end of the reload,
// an event or a tick each end the hold with no commit, and the finding goes. A failed read of
// the places and a refused update keep the hold, with the reason in the finding, until a tick
// succeeds.
// PREVENTS: the old rules on an interface that is in another network instance, and a hold
// that only a commit could end.
// MUTATION: release that lifts every hold turns the first drop red, and release without
// setReloading(false) turns its finding red. lift removed from endReload, repair or settle
// turns the case of that name red. lookAgain that takes a failed
// read for an empty answer turns "a failed read" red.
func TestHoldStaysWhileTheInterfaceIsAway(t *testing.T) {
	join := directions[0]
	for _, test := range []struct {
		name string
		end  func(f *scriptedFirewall, s *policyState)
	}{
		{"end of the reload", func(f *scriptedFirewall, s *policyState) { f.k.put("eth5", place{}); s.endReload() }},
		{"event", func(f *scriptedFirewall, s *policyState) { s.endReload(); f.k.put("eth5", place{}); wakeOnce(s) }},
		{"tick", func(f *scriptedFirewall, s *policyState) { s.endReload(); f.k.put("eth5", place{}); tickOnce(s) }},
		{"a failed read", func(f *scriptedFirewall, s *policyState) {
			f.k.put("eth5", place{})
			f.k.whereErr = errRefusedByTest
			s.endReload()
			wantPath(t, f.k, "eth5", dropped)
			wantHeld(t, s, errRefusedByTest.Error(), "delete policy route p")
			f.k.whereErr = nil
			tickOnce(s)
		}},
		{"a refused update", func(f *scriptedFirewall, s *policyState) {
			f.k.put("eth5", place{})
			f.next = []string{"refuse"}
			s.endReload()
			wantPath(t, f.k, "eth5", dropped)
			wantHeld(t, s, errRefusedByTest.Error(), "delete policy route p")
			tickOnce(s)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := &scriptedFirewall{restoringFirewall: restoringFirewall{k: movingKernel(place{})}}
			s := f.state()
			config := policyConfig{instances: tables(), policies: []PolicyRoute{on(steering("p", 100), "eth5", "eth7")}}
			mustDo(t, s.apply(config))
			mustDo(t, s.hold(moves("eth5")))
			wantPath(t, f.k, "eth7", "table 100")
			f.k.put("eth5", join.to)
			err := s.release()
			if err == nil || !strings.Contains(wholeText(err), "eth5") || !strings.Contains(wholeText(err), "ip link set dev eth5 nomaster") {
				t.Fatalf("release answered %v", err)
			}
			wantPath(t, f.k, "eth5", dropped)
			wantPath(t, f.k, "eth7", "table 100")
			wantHeld(t, s, "network instance red", "ip link set dev eth5 nomaster")
			tickOnce(s) // No completion comes after an inverse that failed.
			wantPath(t, f.k, "eth5", dropped)
			wantHeld(t, s, "network instance red", "ip link set dev eth5 nomaster")
			s.beginReload()

			test.end(f, s)
			wantPath(t, f.k, "eth5", "table 100")
			if found := s.checkHeld(); found != nil {
				t.Fatalf("the finding stays: %v", found)
			}
		})
	}
}

func wantHeld(t *testing.T, s *policyState, says, fix string) {
	t.Helper()
	found := s.checkHeld()
	if len(found) != 1 {
		t.Fatalf("got findings %v, want one", found)
	}
	for _, part := range []string{"eth5", "policy route p", says} {
		if !strings.Contains(found[0].Message, part) {
			t.Errorf("the finding %q does not say %q", found[0].Message, part)
		}
	}
	if found[0].Fix != fix || found[0].Code != codePolicyRouteHeld {
		t.Errorf("got %s with the fix %q, want %q", found[0].Code, found[0].Fix, fix)
	}
}

// VALIDATES: a next-hop route over a member that is held, or that the kernel has in another
// network instance, is not written: not by an event, not by an install, not by an undo. It
// is written when the member is back. A policy of another member that only reaches its next
// hop over the moving one drops nothing.
// PREVENTS: a repair that writes the route while the interface is in the other network
// instance, and sends the packets of every policy with that next hop there.
// MUTATION: writeLostRoutes without its test of holdsMember turns "an event" red, and
// applyAutoRoutes of installWriter without it turns "an install" red. writeLostRoutes that
// looks at the holds alone turns "by hand" red.
func TestHeldMemberGetsNoRoute(t *testing.T) {
	policy := on(steering("p", "10.5.0.9"), "eth6@red")
	policy.Rules[0].Action.Member = "eth5"
	config := policyConfig{instances: tables(), policies: []PolicyRoute{policy}}
	k := movingKernel(redPlace)
	k.put("eth6", redPlace)
	s := newFakeState(k)
	mustDo(t, s.apply(config))
	wantPath(t, k, "eth6", "via 10.5.0.9")
	old := s.snapshot()

	mustDo(t, s.hold(moves("eth5")))
	wantPath(t, k, "eth6", "via 10.5.0.9")
	k.put("eth5", place{})
	noRoute := func(step string) {
		t.Helper()
		if len(k.routes) != 0 {
			t.Fatalf("%s wrote %v over a member in another network instance", step, k.routes)
		}
	}
	wakeOnce(s)
	noRoute("an event")
	second := config
	second.policies = []PolicyRoute{policy, on(steering("q", 300), "eth7")}
	mustDo(t, s.apply(second))
	noRoute("an install")
	mustDo(t, s.undo(old))
	noRoute("an undo")
	k.put("eth5", redPlace)
	mustDo(t, s.release())
	wantPath(t, k, "eth6", "via 10.5.0.9")
	s.endReload()

	k.put("eth5", place{})
	wakeOnce(s)
	noRoute("an event after a move by hand")
}

// VALIDATES: spec-vrf-3-linux-instances AC-33 -- a hold takes the packets of the changing
// interface from a policy with a pattern or with no interface too, and of no other
// interface. A rule that only accepts, drops or sets the TCP MSS is not held, and neither is
// an interface no policy takes: nothing is written then. IPv6 multicast passes a hold, and
// the arrival rule stays in front.
// PREVENTS: a hold that drops the packets of every interface of a pattern.
// MUTATION: takes answering the match of the policy for a pattern turns the eth6 paths red.
// policySteers answering true turns "accept" red, and holdTerms without its test of steers
// turns "accept beside a table" red. holdChain without its first term turns the look at its
// first rule red.
func TestHoldIsForOneInterface(t *testing.T) {
	pattern := steering("p", 100)
	pattern.Interfaces = []InterfaceSpec{{Name: "eth", Wildcard: true}}
	all := steering("p", 100)
	all.Interfaces = nil
	for name, policy := range map[string]PolicyRoute{"pattern": pattern, "no interface": all} {
		t.Run(name, func(t *testing.T) {
			k := movingKernel(place{})
			s := newFakeState(k)
			mustDo(t, s.apply(policyConfig{policies: []PolicyRoute{policy}}))
			mustDo(t, s.hold(moves("eth5")))
			wantPath(t, k, "eth5", dropped)
			wantPath(t, k, "eth6", "table 100")
			terms, chains := k.table.Chains[0].Terms, k.table.Chains
			if jump, ok := terms[0].Actions[0].(firewall.Jump); !ok || jump.Target != arrivalChain {
				t.Errorf("the first rule is %v, want the arrival rule", terms[0])
			}
			first := chains[len(chains)-1].Terms[0]
			match, ok := first.Matches[0].(firewall.MatchDestinationAddress)
			if !ok || !slices.Equal(match.Prefixes, []netip.Prefix{allMulticastIPv6}) || first.Actions[0] != (firewall.Accept{}) {
				t.Errorf("the hold starts with %v, want IPv6 multicast accepted", first)
			}
		})
	}
	t.Run("accept", func(t *testing.T) {
		accept := on(steering("p", 100), "eth5")
		accept.Rules[0].Action = PolicyAction{Disposition: DispositionAccept}
		k := movingKernel(place{})
		s := newFakeState(k)
		mustDo(t, s.apply(policyConfig{policies: []PolicyRoute{accept, on(steering("q", 300), "eth6")}}))
		before := len(k.writes)
		mustDo(t, s.hold(moves("eth5", "eth9")))
		if len(k.writes) != before {
			t.Errorf("the hold wrote %v", k.writes[before:])
		}
	})
	t.Run("accept beside a table", func(t *testing.T) {
		policy := on(steering("p", 200, 100), "eth5")
		policy.Rules[0].Action = PolicyAction{Disposition: DispositionAccept}
		k := movingKernel(place{})
		s := newFakeState(k)
		mustDo(t, s.apply(policyConfig{policies: []PolicyRoute{policy}}))
		mustDo(t, s.hold(moves("eth5")))
		var held []string
		for _, term := range k.table.Chains[0].Terms {
			if jump, ok := term.Actions[0].(firewall.Jump); ok && jump.Target == holdChainName {
				held = append(held, term.Name)
			}
		}
		if !slices.Equal(held, []string{"p-r1-hold"}) {
			t.Errorf("the rules that drop are %v, want one in front of the rule with a table", held)
		}
	})
}

// VALIDATES: an undo that the kernel does not answer, or whose table is not registered, puts
// the hold back in front of the new rules, so the way back of the interface sends no packet
// by them. release goes back to the old configuration then. When it cannot either, the drop
// stays, the finding has the reason, and the first tick that succeeds goes back and ends it.
// PREVENTS: the rules of the new configuration on an interface that is back in its old
// network instance, with no finding.
// MUTATION: goBack without holdAgain turns the drop after the undo red. release without
// goBackOwed turns "at the release" red. lift without it turns "at a tick" red.
func TestFailedUndoKeepsTheHold(t *testing.T) {
	faults := map[string]func(f *scriptedFirewall, s *policyState) (repair func()){
		"unread": func(f *scriptedFirewall, _ *policyState) func() {
			f.k.heldErr = errRefusedByTest
			return func() { f.k.heldErr = nil }
		},
		"no kernel": func(_ *scriptedFirewall, s *policyState) func() {
			open := s.openKernel
			s.openKernel = func() (policyKernel, error) { return nil, errRefusedByTest }
			return func() { s.openKernel = open }
		},
	}
	for name, breaks := range faults {
		for _, d := range directions {
			for _, late := range []bool{false, true} {
				when := " at the release "
				if late {
					when = " at a tick "
				}
				t.Run(name+when+d.name, func(t *testing.T) {
					f, s := moving(t, d)
					mustDo(t, s.hold(moves("eth5")))
					f.k.put("eth5", d.to)
					old := s.snapshot()
					mustDo(t, s.apply(moveConfig(d.to, 200)))
					repair := breaks(f, s)
					if err := s.undo(old); !errors.Is(err, errRefusedByTest) {
						t.Fatalf("the undo answered %v", err)
					}
					wantPath(t, f.k, "eth5", dropped)
					f.k.put("eth5", d.from)
					f.k.check("the way back")
					if late {
						if err := s.release(); !errors.Is(err, errRefusedByTest) {
							t.Fatalf("release answered %v", err)
						}
						tickOnce(s)
						wantPath(t, f.k, "eth5", dropped)
						wantHeld(t, s, errRefusedByTest.Error(), "delete policy route p")
						repair()
						tickOnce(s)
					} else {
						repair()
						mustDo(t, s.release())
					}
					wantPath(t, f.k, "eth5", "table 100")
					if len(s.current.holds) != 0 || s.checkHeld() != nil {
						t.Fatalf("still held: %v", s.current.holds)
					}
				})
			}
		}
	}
}

// VALIDATES: a hold of an interface that no installed policy steers writes nothing, and a
// failed undo of the first policy on it drops its packets all the same.
// PREVENTS: a failed undo that knows only the interfaces the hold dropped.
// MUTATION: hold without changing where it asks for nothing turns this red.
func TestFailedUndoOfANewPolicy(t *testing.T) {
	k := movingKernel(place{})
	s := newFakeState(k)
	mustDo(t, s.apply(policyConfig{instances: tables(), policies: []PolicyRoute{on(steering("q", 300), "eth6")}}))
	writes := len(k.writes)
	mustDo(t, s.hold(moves("eth5")))
	if len(k.writes) != writes {
		t.Fatalf("the hold wrote %v", k.writes[writes:])
	}
	old := s.snapshot()
	k.put("eth5", redPlace)
	mustDo(t, s.apply(moveConfig(redPlace, 200)))
	k.heldErr = errRefusedByTest
	if err := s.undo(old); !errors.Is(err, errRefusedByTest) {
		t.Fatalf("the undo answered %v", err)
	}
	k.put("eth5", place{})
	wantPath(t, k, "eth5", dropped)
	k.heldErr = nil
	mustDo(t, s.release())
	wantPath(t, k, "eth5", ordinary)
}

// VALIDATES: an undo holds an interface that is still in its new place, also when no hold
// came before the install.
// PREVENTS: the old rules on an interface in the new network instance.
// MUTATION: goBack without toHold turns this red.
func TestUndoHoldsWhatIsAway(t *testing.T) {
	for _, d := range directions {
		t.Run(d.name, func(t *testing.T) {
			k := movingKernel(d.from)
			s := newFakeState(k)
			mustDo(t, s.apply(moveConfig(d.from, 100)))
			old := s.snapshot()
			k.put("eth5", d.to)
			mustDo(t, s.apply(moveConfig(d.to, 200)))
			wantPath(t, k, "eth5", "table 200")
			mustDo(t, s.undo(old))
			wantPath(t, k, "eth5", dropped)
			k.put("eth5", d.from)
			tickOnce(s)
			wantPath(t, k, "eth5", "table 100")
		})
	}
}

// VALIDATES: hold finishes an earlier install whose table the firewall refused. While it
// still refuses, hold fails, also for an interface the installed policies do not steer, so
// nothing moves over rules that Ze does not know.
// PREVENTS: a hold in front of the rules of one configuration while the kernel has another.
// MUTATION: hold without its return of holdUnsettled turns both failures red. The same test
// after the one of asked turns "eth7" red. hold without finish turns the last drop red.
func TestHoldOverAnUncertainTable(t *testing.T) {
	for _, d := range directions {
		t.Run(d.name, func(t *testing.T) {
			f, s := moving(t, d)
			f.next = []string{"refuse", "refuse"}
			if err := s.apply(moveConfig(d.from, 200)); !errors.Is(err, errTablesUncertain) {
				t.Fatalf("the install answered %v", err)
			}
			for _, name := range []string{"eth5", "eth7"} {
				f.next = []string{"refuse"}
				err := s.hold(moves(name))
				if !errors.Is(err, errTablesUncertain) || !strings.Contains(wholeText(err), "interface "+name+" cannot change") {
					t.Fatalf("the hold of %s answered %v", name, err)
				}
			}
			mustDo(t, s.hold(moves("eth5")))
			wantPath(t, f.k, "eth5", dropped)
			if s.unsettled != nil {
				t.Errorf("still unsettled: %v", s.unsettled)
			}
		})
	}
}

// VALIDATES: when the run of the plugin ends during a reload, before or after the install,
// or the engine stops before it sends release, no tick, event or start of a new run ends
// the drop, because the transaction can still move the interface. The finding comes once the
// reload is older than one can be, and the next commit ends both.
// PREVENTS: a run that ends and gives the packets back right before the interface moves, and
// a drop that nobody reports.
// MUTATION: runEnded that calls setReloading(false) and lift alone turns "the run ends" red.
// Without holdAgain it turns "the run ends after the install" red. apply without its test of
// abandoned turns the new run red. checkHeld without longestReload turns its finding red.
func TestHoldOutlivesItsReload(t *testing.T) {
	for _, test := range []struct {
		name      string
		installed bool // The install came before the end.
		runEnds   bool
	}{
		{"the run ends", false, true},
		{"the run ends after the install", true, true},
		{"the engine stops", false, false},
	} {
		for _, d := range directions {
			t.Run(test.name+" "+d.name, func(t *testing.T) {
				f, s := moving(t, d)
				mustDo(t, s.hold(moves("eth5")))
				if test.installed {
					f.k.put("eth5", d.to)
					mustDo(t, s.apply(moveConfig(d.to, 200)))
				}
				if test.runEnds {
					s.runEnded()
				}
				wantPath(t, f.k, "eth5", dropped)
				f.k.put("eth5", d.from)
				tickOnce(s)
				wakeOnce(s)
				wantPath(t, f.k, "eth5", dropped)
				if test.runEnds {
					mustDo(t, s.apply(moveConfig(d.from, 100))) // The start of a new run.
					wantPath(t, f.k, "eth5", dropped)
				}
				f.k.put("eth5", d.to)
				f.k.check("a late move")
				f.k.put("eth5", d.from)

				if found := s.checkHeld(); found != nil {
					t.Fatalf("a finding during the reload: %v", found)
				}
				s.reloadingSince = time.Now().Add(-longestReload)
				wantHeld(t, s, "did not end", "delete policy route p")

				s.beginReload()
				mustDo(t, s.apply(moveConfig(d.from, 100)))
				wantPath(t, f.k, "eth5", "table 100")
				s.endReload()
				if found := s.checkHeld(); found != nil {
					t.Fatalf("the finding stays: %v", found)
				}
			})
		}
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-24 -- a router with no named network instance
// never reads the places of its interfaces, at an install, an undo, a tick, an event or the
// end of a reload.
// PREVENTS: a list of every link at each commit of a router with thousands of sessions.
// MUTATION: toHold without its test of the instances turns this red.
func TestNoInstanceReadsNoPlace(t *testing.T) {
	k := movingKernel(redPlace)
	s := newFakeState(k)
	mustDo(t, s.apply(policyConfig{policies: []PolicyRoute{steering("p", "10.5.0.9", 100)}}))
	old := s.snapshot()
	s.beginReload()
	mustDo(t, s.apply(policyConfig{policies: []PolicyRoute{steering("p", 200)}}))
	mustDo(t, s.undo(old))
	k.routes = nil
	wakeOnce(s)
	s.endReload()
	tickOnce(s)
	if k.looks != 0 {
		t.Fatalf("the places were read %d times", k.looks)
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-35 -- at a start whose interface is not in its
// place, or whose places cannot be read, the packets are dropped until it is. A daemon that
// died during a hold leaves the drop: the first install of the next start ends it, and a
// start with no policy removes the table, the rules and the routes.
// PREVENTS: a policy on an interface that still is in the network instance of an earlier
// run, and packets that stay dropped after a restart.
// MUTATION: apply without toHold turns "out of place" red. toHold that holds nothing after a
// failed read turns "unread" red. removeLeftAtStart without the table turns "no policy" red.
func TestStartAfterAHold(t *testing.T) {
	t.Run("out of place", func(t *testing.T) {
		k := movingKernel(redPlace)
		s := newFakeState(k)
		mustDo(t, s.apply(moveConfig(place{}, 100)))
		wantPath(t, k, "eth5", dropped)
		wantPath(t, k, "eth6", "table 300")
		k.put("eth5", place{})
		tickOnce(s)
		wantPath(t, k, "eth5", "table 100")
	})
	t.Run("unread", func(t *testing.T) {
		k := movingKernel(place{})
		k.whereErr = errRefusedByTest
		s := newFakeState(k)
		mustDo(t, s.apply(moveConfig(place{}, 100)))
		wantPath(t, k, "eth5", dropped)
		k.whereErr = nil
		tickOnce(s)
		wantPath(t, k, "eth5", "table 100")
	})
	died := func(t *testing.T) *fakeKernel {
		t.Helper()
		k := movingKernel(place{})
		s := newFakeState(k)
		mustDo(t, s.apply(moveConfig(place{}, 100)))
		mustDo(t, s.hold(moves("eth5")))
		wantPath(t, k, "eth5", dropped)
		return k
	}
	t.Run("with the policy", func(t *testing.T) {
		k := died(t)
		mustDo(t, newFakeState(k).apply(moveConfig(place{}, 100)))
		wantPath(t, k, "eth5", "table 100")
	})
	t.Run("no policy", func(t *testing.T) {
		k := died(t)
		newFakeState(k).removeLeftAtStart()
		if k.table != nil || len(k.rules)+len(k.routes) != 0 {
			t.Fatalf("left: table %v, rules %v, routes %v", k.table, k.rules, k.routes)
		}
	})
}

// VALIDATES: the name of a rule that drops fits in what the kernel keeps, also in front of a
// rule with the longest name it takes, and two of them stay apart.
// PREVENTS: an interface that cannot change its network instance because of a long name.
// MUTATION: holdTermName without its cut turns the lengths red.
func TestHoldNameFits(t *testing.T) {
	long := strings.Repeat("p", longestTermName)
	first, second := holdTermName(long, 0, 2), holdTermName(long, 1, 2)
	if len(first) != longestTermName || len(second) != longestTermName || first == second {
		t.Errorf("got %d and %d bytes, equal %t", len(first), len(second), first == second)
	}
	if got := holdTermName("p-r0", 0, 1); got != "p-r0-hold" {
		t.Errorf("a short name became %q", got)
	}
}

// VALIDATES: a policy with no interface is named as every interface, and not as an interface
// of that name.
// PREVENTS: a finding for "interface every interface".
// MUTATION: subject without its test of the name turns this red.
func TestHeldSubject(t *testing.T) {
	for want, held := range map[string]heldInterface{
		"every interface": {Unread: true},
		"interface eth*":  {Name: "eth", Wildcard: true},
		"interface eth5":  {Name: "eth5"},
	} {
		if got := held.subject(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// VALIDATES: the finding names what to do by hand for each place an interface can be in.
// PREVENTS: a fix that puts an interface in a network instance whose device is missing.
// MUTATION: fix without its test of Ready turns "no device" red.
func TestHeldFix(t *testing.T) {
	for _, test := range []struct {
		name string
		held heldInterface
		want string
	}{
		{"out", heldInterface{Device: "eth5", Up: true, Ready: true}, "ip link set dev eth5 nomaster"},
		{"in and down", heldInterface{Device: "eth5", Wanted: redPlace, Ready: true}, "ip link set dev eth5 master red && ip link set dev eth5 up"},
		{"no device", heldInterface{Device: "eth5", Wanted: redPlace, Up: true}, "commit the change of network instance again"},
	} {
		if got := test.held.fix(); got != test.want {
			t.Errorf("%s: got %q, want %q", test.name, got, test.want)
		}
	}
}
