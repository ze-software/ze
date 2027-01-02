// Design: docs/architecture/firewall/README.md -- when the rules are loaded again for another device
// Related: device_worker.go -- deviceWorker
// Related: binding_test.go -- fakeInterfaces, keepingBackend, ruleOn, fastPathOn
// Related: engine_failed_apply_test.go -- startConfigEngine

package firewall

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// countedLoads is a backend that counts what it is asked to load, and can refuse it.
type countedLoads struct {
	keepingBackend
	loads   int
	refusal error
}

func (b *countedLoads) Apply(desired []Table) error {
	b.loads++
	if b.refusal != nil {
		return b.refusal
	}
	return b.keepingBackend.Apply(desired)
}

// startLooking runs tables on a machine whose uplink is enp3s0. The worker has no goroutine
// here: the test makes each look itself.
func startLooking(t *testing.T, tables ...Table) (*deviceWorker, *countedLoads, *fakeInterfaces) {
	t.Helper()
	fake := installInterfaces(t)
	backend := &countedLoads{}
	installBackend(t, backendKernel, backend)
	StoreLastApplied(nil)
	t.Cleanup(func() {
		StoreLastApplied(nil)
		clearReapplyFailure()
	})
	fake.devices["uplink"] = "enp3s0"
	_, err := ApplyTables("device-worker-test", tables)
	require.NoError(t, err)
	backend.loads = 0
	return &deviceWorker{ending: make(chan struct{})}, backend, fake
}

// uplinkDevice answers the device that a running rule on uplink has now.
func uplinkDevice() string {
	for _, table := range LastApplied() {
		if device, bound := table.Binding["uplink"]; bound {
			return device.Name
		}
	}
	return "no running table names uplink"
}

// VALIDATES: a look writes nothing while each interface has its device, and loads the rules once
// for another one (AC-7). A table that does not name the interface equals the one that runs, so
// the backend leaves it and its counters alone.
// PREVENTS: counters that start again every 5 seconds, and a card whose rules stay on the name
// that it had.
// MUTATION: a look that compares the running tables with themselves turns it red.
func TestFirewallLooksAtDevicesAgain(t *testing.T) {
	worker, backend, fake := startLooking(t, ruleOn("ze_web", "uplink"), ruleOn("ze_lan", "bridge"))
	worker.look()
	worker.tick()
	assert.Zero(t, backend.loads, "each interface has the device that it had")

	fake.refused["uplink"] = noCard("uplink")
	worker.look()
	assert.Equal(t, 1, backend.loads, "the card went")
	assert.Empty(t, uplinkDevice())

	before := CloneTables(LastApplied())
	delete(fake.refused, "uplink")
	fake.devices["uplink"] = "enp9s0"
	worker.tick()
	assert.Equal(t, 2, backend.loads, "the card came back under another name, and only a tick says so")
	assert.Equal(t, "enp9s0", uplinkDevice())
	require.Len(t, backend.holds, 2)
	for i := range before {
		assert.Equal(t, before[i].Name == "ze_lan", before[i].Equal(backend.holds[i]), before[i].Name)
	}
	worker.look()
	worker.tick()
	assert.Equal(t, 2, backend.loads)
}

// VALIDATES: AC-18 -- the loss of a PPPoE session gives the backend tables that equal the
// running ones, so it writes nothing, and the return of the session is written once.
// PREVENTS: counters that start again at each loss of a session.
func TestLookLoadsOnceForASessionThatReturns(t *testing.T) {
	worker, backend, fake := startLooking(t, fastPathOn("uplink", "isp"))
	fake.links["enp3s0"] = 2
	fake.links["isp"] = 7
	worker.look()
	require.Equal(t, 1, backend.loads, "both devices are there now")

	up := LastApplied()[0]
	delete(fake.links, "isp")
	worker.look()
	worker.tick()
	assert.Equal(t, 2, backend.loads, "the loss is noted once")
	down := LastApplied()[0]
	assert.True(t, up.Equal(down), "the kernel took isp out by itself")

	fake.links["isp"] = 8
	worker.look()
	worker.look()
	assert.Equal(t, 3, backend.loads)
	running := LastApplied()[0]
	assert.False(t, down.Equal(running))
	assert.Equal(t, []string{"enp3s0", "isp"}, running.OnDevices().Flowtables[0].Devices)
}

// VALIDATES: AC-18 before Linux v6.16 -- a flowtable device that went and came back with the
// index that it had is written again.
// PREVENTS: a fast path that stays without its device, because the two bindings look the same.
func TestLookWritesADeviceThatIsBackWithItsIndex(t *testing.T) {
	worker, _, fake := startLooking(t, fastPathOn("isp"))
	fake.links["isp"] = 7
	worker.look()
	delete(fake.links, "isp")
	worker.look()
	gone := LastApplied()[0]
	fake.links["isp"] = 7
	worker.look()
	back := LastApplied()[0]
	assert.False(t, gone.Equal(back))
	assert.Equal(t, []string{"isp"}, back.OnDevices().Flowtables[0].Devices)
}

// VALIDATES: AC-20 -- after a refusal the rules of before run, and the finding names the
// interface and what its rules do. Ze tries again after 30 seconds and not before, at once when a
// device changes again, and the finding goes when a load succeeds.
// PREVENTS: a load every 5 seconds that the dataplane refuses, and a finding about a restart that
// never was.
func TestRefusedLoadIsAFindingAndIsTriedAgain(t *testing.T) {
	worker, backend, fake := startLooking(t, ruleOn("ze_web", "uplink"))
	backend.refusal = errors.New("no buffer space available")
	fake.devices["uplink"] = "enp9s0"
	worker.look()
	require.Equal(t, 1, backend.loads)
	assert.Equal(t, "enp3s0", uplinkDevice())
	found := warningsByCode(codeDoctorFirewallReapply)
	require.Len(t, found, 1)
	assert.Equal(t, "uplink", found[0].Subject)
	assert.Contains(t, found[0].Message, "interface uplink changed")
	assert.Contains(t, found[0].Message, "still act on the device from before")
	assert.Contains(t, found[0].Message, "no buffer space available")
	assert.NotContains(t, found[0].Message, "restarted")
	assert.NotEmpty(t, found[0].Fix)

	worker.look()
	for range refusedLoadTicks - 1 {
		worker.tick()
	}
	assert.Equal(t, 1, backend.loads, "30 seconds have not passed")
	worker.tick()
	assert.Equal(t, 2, backend.loads)

	fake.devices["uplink"] = "enp10s0"
	worker.look()
	assert.Equal(t, 3, backend.loads, "another device is tried at once")
	worker.look()
	assert.Equal(t, 3, backend.loads)

	backend.refusal = nil
	for range refusedLoadTicks {
		worker.tick()
	}
	assert.Equal(t, 4, backend.loads)
	assert.Equal(t, "enp10s0", uplinkDevice())
	assert.Empty(t, warningsByCode(codeDoctorFirewallReapply))
}

// VALIDATES: the finding of a refused load goes when the interface has its first device again,
// because then nothing is left to load.
// PREVENTS: a finding that stays until the next commit although every rule is right.
func TestRefusalEndsWithTheDeviceOfBefore(t *testing.T) {
	worker, backend, fake := startLooking(t, ruleOn("ze_web", "uplink"))
	backend.refusal = errors.New("no buffer space available")
	fake.devices["uplink"] = "enp9s0"
	worker.look()
	require.Len(t, warningsByCode(codeDoctorFirewallReapply), 1)
	fake.devices["uplink"] = "enp3s0"
	worker.look()
	assert.Empty(t, warningsByCode(codeDoctorFirewallReapply))
	assert.Equal(t, 1, backend.loads)
}

// VALIDATES: after a load whose answer was lost, and after one that lost the rules, the rules are
// loaded also when the interface has its first device again, because the dataplane can hold those
// for the other one. Lost rules do not wait for 30 seconds. A plain refusal in between settles
// nothing, and the finding stays until a load succeeds.
// PREVENTS: a drop that stays on enp9s0 while uplink is enp3s0, with no finding.
// MUTATION: owesLoad that answers false turns both red.
func TestUnsettledLoadIsTriedAgainWithTheDeviceOfBefore(t *testing.T) {
	for _, tc := range []struct {
		name    string
		failure error
		ticks   int // Until the next try for the same device.
	}{
		{"no answer", ErrApplyUnconfirmed, refusedLoadTicks},
		{"lost", sdk.RunningConfigLost(errTestRefusal, "", ""), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			worker, backend, fake := startLooking(t, ruleOn("ze_web", "uplink"))
			again := func() {
				for range tc.ticks {
					worker.tick()
				}
			}
			backend.refusal = tc.failure
			fake.devices["uplink"] = "enp9s0"
			worker.look()
			require.Equal(t, 1, backend.loads)

			fake.devices["uplink"] = "enp3s0"
			worker.look()
			assert.Equal(t, 2, backend.loads, "the dataplane can have the rules for enp9s0")
			for range tc.ticks - 1 {
				worker.tick()
			}
			assert.Equal(t, 2, backend.loads)
			worker.tick()
			assert.Equal(t, 3, backend.loads)

			backend.refusal = errTestRefusal
			again()
			assert.Equal(t, 4, backend.loads)
			require.Len(t, warningsByCode(codeDoctorFirewallReapply), 1)

			backend.refusal = nil
			again()
			assert.Equal(t, 5, backend.loads, "the refusal kept what nobody knew")
			assert.Empty(t, warningsByCode(codeDoctorFirewallReapply))
			again()
			assert.Equal(t, 5, backend.loads)
		})
	}
}

// VALIDATES: the text of a failed load says what the rules do then.
// PREVENTS: an operator who reads that the rules of before filter when the dataplane lost them.
func TestRefusedLoadSaysWhatTheRulesDo(t *testing.T) {
	cause := errors.New("the kernel said no")
	for _, tc := range []struct {
		err  error
		want string
	}{
		{cause, "refused the rules when Ze loaded them again, so they still act on the device from before"},
		{errors.Join(ErrApplyUnconfirmed, cause), "gave no answer"},
		{sdk.RunningConfigLost(cause, "", ""), "lost its firewall rules"},
	} {
		problem := refusedLoadProblem(backendKernel, []string{"isp", "uplink"}, heldAfter(tc.err), tc.err)
		assert.Contains(t, problem, "interface isp, uplink changed")
		assert.Contains(t, problem, tc.want)
		assert.Contains(t, problem, cause.Error())
	}
}

// VALIDATES: AC-14 -- a second card with the MAC address of uplink raises the finding at a look,
// with no load and no commit, and the finding goes when that card does.
// PREVENTS: an operator who learns of the second card at the next commit.
func TestLookReportsWhatItCannotTell(t *testing.T) {
	worker, backend, fake := startLooking(t, ruleOn("ze_web", "uplink"))
	fake.refused["uplink"] = errManyCards
	worker.look()
	require.Contains(t, deviceWarnings(), "uplink")
	raised := deviceWarnings()["uplink"].Updated
	worker.tick()
	assert.Equal(t, raised, deviceWarnings()["uplink"].Updated, "it is said once while it lasts")
	delete(fake.refused, "uplink")
	worker.look()
	assert.Empty(t, deviceWarnings())
	assert.Zero(t, backend.loads)
	assert.Equal(t, "enp3s0", uplinkDevice())
}

// VALIDATES: the worker asks nothing while tables are queued: the pass that ends the queue binds.
func TestNoLookWhileTablesAreQueued(t *testing.T) {
	worker, backend, fake := startLooking(t, ruleOn("ze_web", "uplink"))
	fake.devices["uplink"] = "enp9s0"
	clear(fake.asked)
	setLastQueuedReason(QueuedNotConnected)
	t.Cleanup(func() { setLastQueuedReason(QueuedNone) })
	worker.look()
	assert.Empty(t, fake.asked)
	assert.Zero(t, backend.loads)
	setLastQueuedReason(QueuedNone)
	worker.look()
	assert.Equal(t, 1, backend.loads)
}

// VALIDATES: a queue that ends with a refusal, by the dataplane or by the verifier, lets the
// worker look again.
// PREVENTS: a worker that never looks again after VPP refused the tables that waited for it.
func TestLookAfterTheQueueEndedWithARefusal(t *testing.T) {
	for _, refuser := range []string{"dataplane", "verifier"} {
		t.Run(refuser, func(t *testing.T) {
			worker, backend, fake := startLooking(t, ruleOn("ze_web", "uplink"))
			var verdict error
			require.NoError(t, RegisterVerifier(backendKernel, func([]Table) error { return verdict }))
			backend.refusal = ErrBackendNotReady
			require.NoError(t, ApplyAll())
			require.Equal(t, QueuedNotConnected, LastQueuedReason())

			if refuser == "verifier" {
				verdict = errTestRefusal
			} else {
				backend.refusal = errTestRefusal
			}
			require.ErrorIs(t, ApplyAll(), errTestRefusal)
			verdict, backend.refusal = nil, nil
			fake.devices["uplink"] = "enp9s0"
			worker.look()
			assert.Equal(t, "enp9s0", uplinkDevice())
		})
	}
}

// settlingLoads is a dataplane that can restart.
type settlingLoads struct {
	countedLoads
	settled bool
}

func (b *settlingLoads) InterfacesSettled() bool { return b.settled }

// VALIDATES: the worker asks nothing while VPP is away or makes its interfaces again.
// PREVENTS: one finding for each interface at each restart of VPP, and rules loaded for
// interfaces that are about to come back.
func TestNoLookBeforeTheInterfacesAreRestored(t *testing.T) {
	worker, _, fake := startLooking(t, ruleOn("ze_web", "uplink"))
	backend := &settlingLoads{}
	installBackend(t, backendVPP, backend)
	_, err := ApplyTables("device-worker-test", []Table{ruleOn("ze_web", "uplink")})
	require.NoError(t, err)
	backend.loads = 0
	clear(fake.asked)
	fake.refused["uplink"] = errors.New("no answer")
	worker.look()
	assert.Empty(t, fake.asked)
	assert.Empty(t, deviceWarnings())

	delete(fake.refused, "uplink")
	fake.devices["uplink"] = "GigabitEthernet0/8/0"
	backend.settled = true
	worker.look()
	assert.Equal(t, 1, backend.loads)
}

// changingCard is a card that changes its name while another goroutine asks for it.
type changingCard struct {
	mu     sync.Mutex
	device string
	hold   func() // Runs before each answer. nil is no wait.
}

func (c *changingCard) holdAnswers(hold func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hold = hold
}

func (c *changingCard) answer() string {
	c.mu.Lock()
	hold := c.hold
	c.mu.Unlock()
	if hold != nil {
		hold()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.device
}

func (c *changingCard) is(device string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.device = device
}

// installCard makes one card, enp3s0 first, the device of every interface. installInterfaces
// has the cleanup.
func installCard(t *testing.T) *changingCard {
	t.Helper()
	installInterfaces(t)
	card := &changingCard{device: "enp3s0"}
	interfaceLookup = deviceLookup{
		resolve:   func(_, _ string) (string, error) { return card.answer(), nil },
		linkIndex: func(device string) (int, error) { return 0, noCard(device) },
		now:       time.Now,
	}
	return card
}

// setLookRest gives the workers that start in this test another rest after the look of an event.
func setLookRest(t *testing.T, rest time.Duration) {
	t.Helper()
	previous := deviceLookRest
	deviceLookRest = rest
	t.Cleanup(func() { deviceLookRest = previous })
}

// setLookInterval gives the workers that start in this test another tick.
func setLookInterval(t *testing.T, interval time.Duration) {
	t.Helper()
	previous := deviceLookInterval
	deviceLookInterval = interval
	t.Cleanup(func() { deviceLookInterval = previous })
}

// loadedFor waits until the rule on uplink has device. The bound is long because each caller
// has no other event that could bring it.
func loadedFor(t *testing.T, device string) {
	t.Helper()
	require.Eventually(t, func() bool { return uplinkDevice() == device },
		20*time.Second, 5*time.Millisecond, "the rules on uplink never had %s", device)
}

// lookBus is an event bus with the handlers of the worker alone.
type lookBus struct{ handlers map[string]func(any) }

func (b *lookBus) Emit(_, eventType string, payload any) (int, error) {
	if handler, ok := b.handlers[eventType]; ok {
		handler(payload)
	}
	return 0, nil
}

func (b *lookBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	if namespace == ifaceevents.Namespace {
		b.handlers[eventType] = handler
	}
	return func() { delete(b.handlers, eventType) }
}

// VALIDATES: each event of an interface that can change a device wakes the worker, a tick does
// with no event, and the worker takes its handlers back and ends when the engine stops it.
// PREVENTS: a worker that only the tick wakes, and one that outlives its engine.
func TestDeviceWorkerWakes(t *testing.T) {
	start := func(t *testing.T) *changingCard {
		t.Helper()
		card := installCard(t)
		installBackend(t, backendKernel, &keepingBackend{})
		StoreLastApplied(nil)
		t.Cleanup(func() { StoreLastApplied(nil) })
		_, err := ApplyTables("device-worker-test", []Table{ruleOn("ze_web", "uplink")})
		require.NoError(t, err)
		return card
	}
	t.Run("events", func(t *testing.T) {
		setLookInterval(t, time.Hour)
		setLookRest(t, 20*time.Millisecond)
		card := start(t)
		bus := &lookBus{handlers: map[string]func(any){}}
		worker := startDeviceWorker(bus)
		t.Cleanup(worker.wait)
		for event, device := range map[string]string{
			ifaceevents.EventCreated: "enp9s0", ifaceevents.EventUp: "enp10s0", ifaceevents.EventDown: "enp11s0",
		} {
			card.is(device)
			_, err := bus.Emit(ifaceevents.Namespace, event, "")
			require.NoError(t, err)
			loadedFor(t, device)
		}
		worker.stop()
		worker.wait()
		assert.Empty(t, bus.handlers)
	})
	t.Run("rest", func(t *testing.T) {
		setLookInterval(t, time.Hour)
		setLookRest(t, time.Hour)
		card := start(t)
		worker := startDeviceWorker(nil)
		t.Cleanup(worker.wait)
		card.is("enp9s0")
		worker.lookSoon()
		loadedFor(t, "enp9s0")
		card.is("enp10s0")
		worker.lookSoon()
		time.Sleep(50 * time.Millisecond) // A worker with no rest loads within this time.
		assert.Equal(t, "enp9s0", uplinkDevice(), "the second event waits for the end of the rest")
		worker.lookAfterCommit() // Red when the end of a commit shares the slot of the events.
		loadedFor(t, "enp10s0")
	})
	t.Run("tick", func(t *testing.T) {
		setLookInterval(t, time.Millisecond)
		card := start(t)
		worker := startDeviceWorker(nil)
		t.Cleanup(worker.wait)
		card.is("enp9s0")
		loadedFor(t, "enp9s0")
	})
}

// uplinkConfig is a firewall with one table and a rule on uplink.
func uplinkConfig(backend, table string) string {
	return `{"firewall":{"backend":"` + backend + `","table":{"` + table +
		`":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept",` +
		`"term":{"no-telnet":{"when":{"input-interface":"uplink"},"then":{"drop":{}}}}}}}}}}`
}

// endCommit tells the engine that the commit of commitConfig ended.
func endCommit(call func(string, any) error, accepted bool) error {
	return call("ze-plugin-callback:config-complete", rpc.ConfigCompleteInput{
		TransactionID: "refused-commit", Accepted: accepted, DeadlineMS: time.Now().Add(time.Minute).UnixMilli(),
	})
}

// VALIDATES: an engine that stops while a look waits for the interfaces flushes its tables at
// once, and the look loads nothing after it.
// PREVENTS: tables that stay in the kernel, because the daemon stop has 3 seconds for every
// plugin and a read of the interfaces can take longer.
// MUTATION: devices.wait() in place of devices.stop() before the flush turns it red.
func TestStopDoesNotWaitForALook(t *testing.T) {
	const name = "stop-during-look"
	setLookInterval(t, time.Hour)
	card := installCard(t)
	backend := installScripted(t, name)[0]
	asked, release := make(chan struct{}), make(chan struct{})
	tell := sync.OnceFunc(func() { close(asked) })
	free := sync.OnceFunc(func() { close(release) })
	flushed := 0
	t.Run("engine", func(t *testing.T) {
		call := startConfigEngine(t, uplinkConfig(name, "kept"))
		t.Cleanup(free)
		card.is("enp9s0")
		card.holdAnswers(func() {
			tell()
			<-release
		})
		require.NoError(t, endCommit(call, true))
		select {
		case <-asked:
		case <-time.After(20 * time.Second):
			t.Fatal("the worker did not look")
		}
		require.NoError(t, call("ze-plugin-callback:bye", rpc.ByeInput{Reason: "shutdown"}))
		require.Eventually(t, func() bool {
			holds, attempts := backend.state()
			flushed = attempts
			return len(holds) == 0
		}, 10*time.Second, 5*time.Millisecond, "the flush waits for the look")
	})
	holds, attempts := backend.state()
	assert.Empty(t, holds)
	assert.Equal(t, flushed, attempts)
}

// VALIDATES: AC-1 at a commit in which the firewall applies before the interfaces, and AC-21: the
// end of the commit, accepted or refused, loads the rules for the device that the interfaces
// have then. No tick and no event comes in this test.
// PREVENTS: a rule that follows the card of a refused configuration, or misses the card of a new
// entry, until the next tick.
// MUTATION: taking commitEnded out of the Complete handler turns both cases red.
func TestEndOfACommitLoadsTheRules(t *testing.T) {
	const name = "end-of-commit"
	for _, tc := range []struct {
		name            string
		accepted        bool
		atApply, ending string
	}{
		{"accepted", true, "enp3s0", "enp9s0"},
		{"refused", false, "enp9s0", "enp3s0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setLookInterval(t, time.Hour)
			card := installCard(t)
			installScripted(t, name)
			call := startConfigEngine(t, uplinkConfig(name, "kept"))
			require.Equal(t, "enp3s0", uplinkDevice())

			card.is(tc.atApply)
			require.NoError(t, commitConfig(t, call, uplinkConfig(name, "new")))
			if !tc.accepted {
				require.NoError(t, rollBack(call))
			}
			require.Equal(t, tc.atApply, uplinkDevice(), "the interfaces change after the firewall")

			card.is(tc.ending)
			require.NoError(t, endCommit(call, tc.accepted))
			loadedFor(t, tc.ending)
		})
	}
}
