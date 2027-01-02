// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- a group follows its network card
// Related: cardwatch.go -- the watch under test
// Related: groupkeeper.go -- the worker that reads it
//
// VALIDATES: spec-vrrp-follows-a-commit AC-5, AC-6 and AC-17: a group follows its network card
// with no commit, and the finding says when it has none.
// PREVENTS: a group that stays on the sockets of a card that is gone, hears no peer, and
// declares itself Active.

package vrrp

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/plugins/vrrp/fsm"
	"github.com/ze-software/ze/internal/plugins/vrrp/packet"
	"github.com/ze-software/ze/internal/plugins/vrrp/transport"
	"github.com/ze-software/ze/internal/test/sim"
)

// linkWatch is one watch that the code under test has open.
type linkWatch struct {
	names  []string
	events chan struct{}
}

// cardRig runs the worker over a kernel whose network cards a test can take and give. Each
// interface is the card enp3s0 until the test gives another one.
type cardRig struct {
	t      *testing.T
	groups *groupKeeper
	eng    *engine
	clk    *sim.FakeClock
	deps   *fakeDeps

	mu      sync.Mutex
	kernel  *fakePlatform
	card    string         // What Linux calls the card of each interface.
	index   map[string]int // The devices that are there.
	looks   int            // Questions for the card of an interface, one for each group and look.
	asked   int            // Questions of the instances whether their card is ready.
	made    int            // Macvlans that the kernel made.
	openErr error          // Answers each open of the sockets, when set.
	watches map[int]linkWatch
	opened  int
}

func newCardRig(t *testing.T) *cardRig {
	t.Helper()
	r := &cardRig{
		t:       t,
		clk:     sim.NewFakeClock(time.Unix(0, 0).UTC()),
		deps:    &fakeDeps{},
		kernel:  newFakePlatform(),
		card:    "enp3s0",
		index:   map[string]int{},
		watches: map[int]linkWatch{},
	}
	deps := r.deps.deps()
	deps.parentReady = func(device, _ string) bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.asked++
		return r.index[device] != 0
	}
	deps.watchLinks = r.watch
	r.eng = newEngine(r.clk, r.platform(), deps)
	host := newBackendHost(r.eng, BackendDeps{Logger: logger}, false)
	r.groups = newGroupKeeper(host, r.clk)
	r.eng.interrupted = r.groups.interrupted
	return r
}

// platform is the fake kernel under a lock, because the worker and the test both use it.
func (r *cardRig) platform() enginePlatform {
	plain := r.kernel.platform()
	return enginePlatform{
		openInstance: func(spec transport.InstanceSpec) (transport.InstanceKey, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			if r.openErr != nil {
				return transport.InstanceKey{}, r.openErr
			}
			return plain.openInstance(spec)
		},
		closeInstance: func(key transport.InstanceKey) error {
			r.mu.Lock()
			defer r.mu.Unlock()
			return plain.closeInstance(key)
		},
		createMacvlan: func(dev, parent, owner string, mac [6]byte) error {
			r.mu.Lock()
			defer r.mu.Unlock()
			if r.index[dev] == 0 {
				r.made++
				r.index[dev] = 1000 + r.made
			}
			r.signal("lan") // The kernel reports the card for each macvlan that comes or goes.
			return plain.createMacvlan(dev, parent, owner, mac)
		},
		deleteMacvlan: func(owner, dev string) {
			r.mu.Lock()
			defer r.mu.Unlock()
			delete(r.index, dev)
			r.signal("lan")
			plain.deleteMacvlan(owner, dev)
		},
		applyDataplane:    func(string, string, string) error { return nil },
		reassertDataplane: func(string, string, string) {},
		revertDataplane:   func(string, string, string) {},
		parentIfindex:     r.kernelIndex,
		deviceIndex:       r.kernelIndex,
		resolveDevice: func(string) (string, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.looks++
			return r.card, nil
		},
	}
}

func (r *cardRig) kernelIndex(device string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if index, there := r.index[device]; there {
		return index, nil
	}
	return 0, fmt.Errorf("get %s: %w", device, iface.ErrInterfaceNotFound)
}

func (r *cardRig) watch(names []string) (<-chan struct{}, func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := r.opened
	r.opened++
	w := linkWatch{names: names, events: make(chan struct{}, 1)}
	r.watches[id] = w
	return w.events, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.watches, id)
	}
}

// put gives the kernel the device with index, and zero takes it away with the macvlans on it.
// The event of it reaches each watch of one of names.
func (r *cardRig) put(device string, index int, names ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if index == 0 {
		delete(r.index, device)
		for dev, parent := range r.kernel.parents {
			if parent == device {
				delete(r.index, dev)
			}
		}
	} else {
		r.index[device] = index
	}
	r.signal(names...)
}

// signal wakes each watch of one of names. The caller MUST hold mu.
func (r *cardRig) signal(names ...string) {
	for _, w := range r.watches {
		if !slices.ContainsFunc(names, func(name string) bool { return slices.Contains(w.names, name) }) {
			continue
		}
		select {
		case w.events <- struct{}{}:
		default: // One signal is enough, as in watchLinks.
		}
	}
}

func (r *cardRig) lookCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.looks
}

// looksAre waits for look number want, and fails when there is one more. The clock stands.
func (r *cardRig) looksAre(what string, want int) {
	r.t.Helper()
	deadline := time.Now().Add(keeperDeadline)
	for r.lookCount() < want {
		if time.Now().After(deadline) {
			r.t.Fatalf("%s: looks = %d, want %d", what, r.lookCount(), want)
		}
		time.Sleep(time.Millisecond)
	}
	if got := r.lookCount(); got != want {
		r.t.Fatalf("%s: looks = %d, want %d", what, got, want)
	}
}

func (r *cardRig) madeCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.made
}

func (r *cardRig) askedCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.asked
}

// eventWaits reports whether the watch of name has an event that nobody took.
func (r *cardRig) eventWaits(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, w := range r.watches {
		if slices.Contains(w.names, name) {
			return len(w.events) > 0
		}
	}
	return false
}

func stateOf(in *instance) fsm.State {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.machine.Snapshot().State
}

func (r *cardRig) watching(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, w := range r.watches {
		if slices.Contains(w.names, name) {
			return true
		}
	}
	return false
}

// openDevices answers the macvlans that the open sockets are on.
func (r *cardRig) openDevices() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.kernel.live))
	for _, device := range r.kernel.live {
		out = append(out, device)
	}
	slices.Sort(out)
	return out
}

// start starts specs as the config of the start of Ze, and then the worker.
func (r *cardRig) start(specs ...GroupSpec) {
	r.t.Helper()
	r.groups.startGroups(groupConfig{backend: BackendKernel, specs: specs})
	r.run()
}

func (r *cardRig) run() {
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.groups.run()
	}()
	r.t.Cleanup(func() {
		r.groups.halt()
		<-done
		r.eng.stopAll()
	})
}

// await waits until holds. The clock goes on meanwhile, so a rest of the worker ends.
func (r *cardRig) await(what string, holds func() bool) {
	r.t.Helper()
	deadline := time.Now().Add(keeperDeadline)
	for !holds() {
		if time.Now().After(deadline) {
			r.t.Fatalf("%s did not happen: sockets on %v, findings %v", what, r.openDevices(), r.findings())
		}
		time.Sleep(time.Millisecond)
		r.clk.Add(10 * time.Millisecond)
	}
}

// slowLook fires the tick of the worker that needs no event.
func (r *cardRig) slowLook() {
	r.t.Helper()
	if !r.clk.AwaitTickers(1, keeperDeadline) {
		r.t.Fatal("the worker has no slow look")
	}
	r.clk.FireTickers()
}

func (r *cardRig) findings() []string {
	found := groupWaitingFindings(r.groups.status())
	out := make([]string, len(found))
	for i := range found {
		out[i] = found[i].Message
	}
	return out
}

func (r *cardRig) noFinding() bool { return len(r.findings()) == 0 }

func (r *cardRig) onlyInstance() *instance {
	r.t.Helper()
	running := r.eng.runningInstances()
	if len(running) != 1 {
		r.t.Fatalf("running groups = %d, want 1", len(running))
	}
	for _, in := range running {
		return in
	}
	return nil
}

// TestVRRPRebuildsOnAReplacedCard proves that a running group moves to the card that took the
// place of its own, and hears a peer there, with no commit.
//
// VALIDATES: AC-5, for a unit without and with a VLAN. The VLAN device comes after the card.
// MUTATION: drop the case of cardMoved from groupKeeper.run, and no finding comes, because the
// clock of the test fires no slow look. Drop it after the finding, and the sockets stay on the old
// device. Drop the VLAN from groupCards, and the second case does.
func TestVRRPRebuildsOnAReplacedCard(t *testing.T) {
	for _, tc := range []struct {
		name   string
		vlan   uint16
		device string // The device of the unit.
		event  string // The name that its event reaches.
	}{
		{"no VLAN", 0, "enp3s0", "lan"},
		{"a VLAN", 100, "enp3s0.100", "lan.100"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec := groupOn("lan", "gateway", 10)
			spec.VLANID = tc.vlan
			r := newCardRig(t)
			r.put("enp3s0", 2)
			r.put(tc.device, 3)
			r.start(spec)
			if got := r.openDevices(); !slices.Equal(got, []string{"zv4-3-10"}) {
				t.Fatalf("sockets on %v, want zv4-3-10", got)
			}
			r.await("the watch", func() bool { return r.watching(tc.event) })

			r.put(tc.device, 0, tc.event)
			r.await("the finding", func() bool { return !r.noFinding() })
			r.put(tc.device, 9, tc.event)
			r.await("the move to the new card", func() bool {
				return slices.Equal(r.openDevices(), []string{"zv4-9-10"}) && r.noFinding()
			})

			adv := packet.Advertisement{
				Version: packet.VersionV3, Family: packet.V4, VRID: 10, Priority: 254,
				AdverIntervalMS: 1000, VIPs: spec.VIPs,
			}
			var buf [packet.MaxLenV3v4]byte
			n := adv.WriteTo(buf[:], 0)
			src := netip.MustParseAddr("192.0.2.9")
			packet.FillChecksum(buf[:], 0, n, src, packet.MulticastV4, packet.ChecksumRFC9568)
			in := r.onlyInstance()
			heard := func() time.Time {
				in.mu.Lock()
				defer in.mu.Unlock()
				return in.machine.Snapshot().LastAdvertAt
			}
			r.await("the election on the new card", func() bool {
				in.mu.Lock()
				defer in.mu.Unlock()
				return in.machine.Snapshot().State != fsm.StateInitialize
			})
			r.eng.dispatchRx(transport.RxItem{
				Key:     transport.InstanceKey{Interface: tc.device, VRID: 10, Family: packet.V4},
				Meta:    packet.RxMeta{TTL: 255, Family: packet.V4, Src: src, Dst: packet.MulticastV4},
				Payload: buf[:n],
			})
			r.await("the advertisement of the peer", func() bool { return !heard().IsZero() })
		})
	}
}

// TestVRRPGroupWaitsForItsCard proves that a group with no network card starts with the event
// of the card, and that a lost event only delays it to the next slow look.
//
// VALIDATES: AC-6, and that a card that is missing for days costs no retry.
// MUTATION: answer false from cardMissing, and the worker arms a timer. Drop the first look
// of groupKeeper.run, and the card that came before the watch is never seen. Drop the case of
// the slow tick, and the card without an event is not.
func TestVRRPGroupWaitsForItsCard(t *testing.T) {
	t.Run("the card comes later", func(t *testing.T) {
		r := newCardRig(t)
		r.start(groupOn("lan", "gateway", 10))
		r.await("the watch", func() bool { return r.watching("lan") })
		want := "VRRP group gateway (VRID 10) on lan unit 0 does not run: lan has no network card. Ze starts it when the card is there."
		if got := r.findings(); !slices.Equal(got, []string{want}) {
			t.Fatalf("findings = %q, want %q", got, want)
		}
		if r.groups.owesRetry() {
			t.Error("the worker retries the group, want that it waits for the card")
		}
		if at, armed := r.clk.NextTimer(); armed {
			t.Errorf("a timer is armed for %v, want none", at)
		}

		r.put("enp3s0", 2, "lan")
		r.await("the start", func() bool { return slices.Equal(r.openDevices(), []string{"zv4-2-10"}) && r.noFinding() })
	})

	t.Run("the card came before the watch", func(t *testing.T) {
		r := newCardRig(t)
		r.groups.startGroups(groupConfig{backend: BackendKernel, specs: []GroupSpec{groupOn("lan", "gateway", 10)}})
		r.put("enp3s0", 2)
		r.run()
		r.await("the start", func() bool { return slices.Equal(r.openDevices(), []string{"zv4-2-10"}) })
	})

	t.Run("no event comes", func(t *testing.T) {
		r := newCardRig(t)
		r.start(groupOn("lan", "gateway", 10))
		r.await("the watch", func() bool { return r.watching("lan") })
		r.put("enp3s0", 2)
		r.slowLook()
		r.await("the start", func() bool { return slices.Equal(r.openDevices(), []string{"zv4-2-10"}) && r.noFinding() })

		// The group runs now, and its card is replaced without an event too.
		r.put("enp3s0", 0)
		r.put("enp3s0", 9)
		r.slowLook()
		r.await("the move", func() bool { return slices.Equal(r.openDevices(), []string{"zv4-9-10"}) })
	})

	t.Run("a read that failed is tried again", func(t *testing.T) {
		k, p := newKernelKeeper(t)
		p.ifindexErr = errors.New("netlink receive: interrupted system call")
		k.startGroups(groupConfig{backend: BackendKernel, specs: []GroupSpec{groupOn("lan", "gateway", 10)}})
		if !k.owesRetry() {
			t.Error("the worker waits for an event that nothing promises")
		}
	})
}

// TestVRRPDoctorNamesARunningGroupWithoutACard proves that the finding comes when the card of
// a running group is pulled out, and that the group keeps its instance.
//
// VALIDATES: AC-17.
func TestVRRPDoctorNamesARunningGroupWithoutACard(t *testing.T) {
	r := newCardRig(t)
	r.put("enp3s0", 2)
	r.start(groupOn("lan", "gateway", 10))
	r.await("the watch", func() bool { return r.watching("lan") })
	if !r.noFinding() {
		t.Fatalf("findings = %q while the group runs, want none", r.findings())
	}
	before := r.onlyInstance()

	r.put("enp3s0", 0, "lan", "enp3s0")
	r.await("the finding", func() bool { return !r.noFinding() })
	if got := r.findings()[0]; !strings.Contains(got, "gateway (VRID 10) on lan unit 0 does not run: lan has no network card") {
		t.Errorf("finding = %q", got)
	}
	if r.onlyInstance() != before {
		t.Error("the group lost its instance, and only a configuration without it ends it")
	}

	// Linux gives a card that comes back a number that it did not have before.
	r.put("enp3s0", 5, "lan", "enp3s0")
	r.await("the end of the finding", r.noFinding)
	if got := r.openDevices(); !slices.Equal(got, []string{"zv4-5-10"}) {
		t.Errorf("sockets on %v, want zv4-5-10", got)
	}
}

// TestVRRPCardEventsLeaveAHealthyGroupAlone proves that events that change nothing neither
// touch a group nor keep the worker busy.
//
// Method: the worker looks once for the first event, and then rests. Another event comes, and
// then ten ends of a commit, which do not wait for the rest. The clock stands still, so each
// look is the one of a commit, and the event has to wait in the watch all the time. Then many
// events come, and a second passes: all of them get one look.
//
// MUTATION: never rest, and the event is gone in the first round, or in a later one when the
// commit won the race: ten rounds leave one chance in a thousand.
func TestVRRPCardEventsLeaveAHealthyGroupAlone(t *testing.T) {
	r := newCardRig(t)
	r.put("enp3s0", 2)
	r.start(groupOn("lan", "gateway", 10))
	r.await("the watch", func() bool { return r.watching("lan") })
	// The start, and the look of the worker when its watch began.
	r.looksAre("the start", 2)
	before, looks := r.onlyInstance(), 2

	r.put("enp3s0", 2, "lan")
	looks++
	r.looksAre("the first event", looks)
	// The timer of the Backup group, and the one of the rest.
	if !r.clk.AwaitTimers(2, keeperDeadline) {
		t.Fatal("the worker does not rest after the event")
	}
	r.put("enp3s0", 2, "lan")
	for range 10 {
		r.groups.retry()
		looks++
		r.looksAre("the end of a commit during the rest", looks)
		if !r.eventWaits("lan") {
			t.Fatal("the worker took the event during its rest")
		}
	}
	for range 50 {
		r.put("enp3s0", 2, "lan")
	}
	r.clk.Add(cardLookRest)
	looks++
	r.looksAre("the end of the rest", looks)

	if r.onlyInstance() != before {
		t.Error("the group was built again")
	}
	if got := r.deps.snapshot().adverts; len(got) != 0 {
		t.Errorf("advertisements = %v, want none", got)
	}
}

// TestVRRPDoesNotRunOnTheSocketsOfAnotherCard proves that the old instance stays down when a
// new card takes the name of its own before the worker looks.
//
// VALIDATES: review of spec-vrrp-follows-a-commit, code-2.
// PREVENTS: a second Active router for a part of a second: the old instance hears nobody, and
// at an interval of 100 ms it declares itself Active after a third of one.
// Method: the card goes and comes during the rest of the worker. The instance looks at the new
// card, and the test reads its state under the lock that the look held.
// MUTATION: drop misplaced from evaluateReadiness, and the state is Backup.
func TestVRRPDoesNotRunOnTheSocketsOfAnotherCard(t *testing.T) {
	spec := groupOn("lan", "gateway", 10)
	spec.AdvertIntervalMs = 100
	r := newCardRig(t)
	r.put("enp3s0", 2)
	r.start(spec)
	r.await("the watches", func() bool { return r.watching("lan") && r.watching("enp3s0") })
	old := r.onlyInstance()
	r.await("the election", func() bool { return stateOf(old) != fsm.StateInitialize })
	r.looksAre("the start", 2)
	r.put("enp3s0", 2, "lan")
	r.looksAre("the event that starts the rest", 3)
	if !r.clk.AwaitTimers(2, keeperDeadline) {
		t.Fatal("the worker does not rest after the event")
	}

	// The clock stands until the old instance looked at the new card.
	still := func(what string, holds func() bool) {
		t.Helper()
		deadline := time.Now().Add(keeperDeadline)
		for !holds() {
			if time.Now().After(deadline) {
				t.Fatalf("%s did not happen", what)
			}
			time.Sleep(time.Millisecond)
		}
	}
	r.put("enp3s0", 0, "lan", "enp3s0")
	still("the stop of the old instance", func() bool { return stateOf(old) == fsm.StateInitialize })
	asked := r.askedCount()
	r.put("enp3s0", 9, "lan", "enp3s0")
	still("the look at the new card", func() bool { return r.askedCount() > asked })
	for range 9 {
		if got := stateOf(old); got != fsm.StateInitialize {
			t.Fatalf("the old instance is %s on the sockets of a card that is gone, want Initialize", got)
		}
		r.clk.Add(100 * time.Millisecond)
	}
	r.await("the move to the new card", func() bool { return slices.Equal(r.openDevices(), []string{"zv4-9-10"}) })
	if r.onlyInstance() == old {
		t.Error("the group still has the old instance")
	}
}

// TestVRRPRebuildsOnAMacvlanMadeAgain proves that a group opens new sockets when its macvlan
// was deleted and made again under the same name.
//
// VALIDATES: review of spec-vrrp-follows-a-commit, code-3.
// PREVENTS: a deaf group after the interface component repaired the macvlan.
// MUTATION: answer false from deviceRemade, and the sockets stay on the old device.
func TestVRRPRebuildsOnAMacvlanMadeAgain(t *testing.T) {
	r := newCardRig(t)
	r.put("enp3s0", 2)
	r.start(groupOn("lan", "gateway", 10))
	r.await("the watch", func() bool { return r.watching("lan") })
	old := r.onlyInstance()

	r.put("zv4-2-10", 77, "lan") // The same name, and another kernel index.
	r.await("the new instance", func() bool {
		for _, in := range r.eng.runningInstances() {
			return in != old
		}
		return false
	})
	r.await("the end of the pass", r.noFinding)
	r.mu.Lock()
	opened, closed, overwrote := len(r.kernel.opened), len(r.kernel.closed), len(r.kernel.overwrote)
	r.mu.Unlock()
	if opened != 2 || closed != 1 || overwrote != 0 {
		t.Errorf("opened %d, closed %d, opened over a live key %d; want 2, 1, 0", opened, closed, overwrote)
	}
}

// TestVRRPEventsDoNotHurryAGroupThatFails proves that the events of its own macvlan do not make
// the worker try a group again that cannot open its sockets.
//
// VALIDATES: review of spec-vrrp-follows-a-commit, code-4.
// PREVENTS: a macvlan that is made and deleted every second without end.
// Method: each macvlan that comes or goes sends an event of the card, as Linux does. In 30
// seconds the attempts are the first one and the retries after 1, 3, 7 and 15 seconds.
// MUTATION: run the pass for each event, and there is an attempt each second. Ask deviceRemade
// for a group that is not where it belongs, and the second case has one each second.
func TestVRRPEventsDoNotHurryAGroupThatFails(t *testing.T) {
	refused := errors.New("operation not permitted")
	for _, tc := range []struct {
		name string
		// fail brings the rig to a group that cannot open its sockets.
		fail func(r *cardRig, spec GroupSpec)
	}{
		{"it never ran", func(r *cardRig, spec GroupSpec) {
			r.openErr = refused
			r.start(spec)
			r.await("the watch", func() bool { return r.watching("lan") })
		}},
		{"its card came back under another name", func(r *cardRig, spec GroupSpec) {
			r.start(spec)
			r.await("the watch", func() bool { return r.watching("lan") })
			r.mu.Lock()
			r.openErr, r.card = refused, "enp9s0"
			r.mu.Unlock()
			r.put("enp3s0", 0, "enp3s0")
			r.put("enp9s0", 9, "lan")
			r.await("the first attempt", func() bool { return r.madeCount() > 1 })
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newCardRig(t)
			r.put("enp3s0", 2)
			tc.fail(r, groupOn("lan", "gateway", 10))
			before := r.madeCount()
			end := r.clk.Now().Add(30 * time.Second)
			for r.clk.Now().Before(end) {
				if !r.clk.AwaitTimers(1, keeperDeadline) {
					t.Fatal("the worker armed no timer")
				}
				r.clk.Add(100 * time.Millisecond)
				time.Sleep(time.Millisecond) // The worker takes its turn.
			}
			retries := r.madeCount() - before
			if retries > 5 {
				t.Errorf("macvlans made by retries in 30 seconds = %d, want at most 5", retries)
			}
			if retries < 2 {
				t.Errorf("macvlans made by retries in 30 seconds = %d, want the retries too", retries)
			}
		})
	}
}

// TestVRRPEventsDoNotSlowTheRetryOfADriver proves that the passes that events start on a
// registered driver do not double the delay of the retry.
//
// VALIDATES: review of spec-vrrp-follows-a-commit, code-12.
// PREVENTS: a few link events that push the next attempt for a refused group to 30 seconds.
// Method: the first retry after 1 second makes the delay 2 seconds. Three events follow, one in
// each second, and then the next attempt is at most 2 seconds away.
// MUTATION: double the delay after the pass of an event too, and it is 15 seconds away.
func TestVRRPEventsDoNotSlowTheRetryOfADriver(t *testing.T) {
	t.Cleanup(snapshotBackends())
	backendsMu.Lock()
	delete(registeredBackends, BackendVPP)
	backendsMu.Unlock()
	driver := &refusingDriver{refused: map[string]bool{"gateway": true}, running: map[string]GroupSpec{}}
	if err := RegisterBackend(BackendVPP, nil, func(BackendDeps) (Driver, error) { return driver, nil }); err != nil {
		t.Fatalf("register the driver: %v", err)
	}
	r := newCardRig(t)
	r.groups.startGroups(groupConfig{backend: BackendVPP, specs: []GroupSpec{groupOn("lan", "gateway", 10)}})
	r.run()

	second := func(timers int) {
		t.Helper()
		if !r.clk.AwaitTimers(timers, keeperDeadline) {
			t.Fatalf("fewer than %d timers are armed", timers)
		}
		// The worker arms the retry again right after the rest, and the old one still counts.
		time.Sleep(5 * time.Millisecond)
		r.clk.Add(time.Second)
	}
	second(1)
	awaitDriver(t, "the first retry", func() bool { return driver.applies() == 2 })
	for event := range 3 {
		r.put("enp3s0", 2, "lan")
		awaitDriver(t, "the pass of the event", func() bool { return driver.applies() >= 3+event })
		second(2) // The retry and the rest.
	}
	if !r.clk.AwaitTimers(1, keeperDeadline) {
		t.Fatal("the worker armed no retry")
	}
	at, armed := r.clk.NextTimer()
	if !armed {
		t.Fatal("no timer is armed")
	}
	if wait := at.Sub(r.clk.Now()); wait > 2*time.Second {
		t.Errorf("the next attempt is %v away, want at most 2s", wait)
	}
}

// TestVRRPWatchesTheInterfacesOfTheAcceptedCommit proves that the watch follows the config.
func TestVRRPWatchesTheInterfacesOfTheAcceptedCommit(t *testing.T) {
	r := newCardRig(t)
	r.put("enp3s0", 2)
	r.start(groupOn("lan", "gateway", 10))
	r.await("the watch", func() bool { return r.watching("lan") })

	r.groups.checkCommit(groupConfig{backend: BackendKernel, specs: []GroupSpec{groupOn("office", "gateway", 10)}})
	r.groups.applyCommit()
	r.groups.commitApplied("tx-1")
	r.groups.endCommit("tx-1", true)
	r.await("the watch of the new interface", func() bool { return r.watching("office") && !r.watching("lan") })
}
