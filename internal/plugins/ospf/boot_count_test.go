// Design: docs/architecture/ospf/ospf-12-auth.md -- the durable boot count is got outside the start gates.
// Related: boot_count.go -- bootCounter, the code these tests drive.
// Related: rfc7474_state_store_gate_test.go -- the refusals, the order across restarts and the wrap.
//
// VALIDATES: OSPF starts, activates and reloads without waiting for the disk write of its
// boot count; an interface with a cryptographic key chain sends nothing until the count is
// saved and then sends with it; an engine that signs nothing cryptographic never asks.
// PREVENTS: a slow disk that fails the OSPF start and stops ze, and a packet signed with a
// boot count of zero because the real one has not arrived.
package ospf

import (
	"context"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	ospfiface "github.com/ze-software/ze/internal/plugins/ospf/iface"
	ospfpacket "github.com/ze-software/ze/internal/plugins/ospf/packet"
	ospfredistribute "github.com/ze-software/ze/internal/plugins/ospf/redistribute"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/zefs"
)

// bootCountHelloInterval is the Hello interval of every config below.
const bootCountHelloInterval = time.Second

// keyedConfig is a config whose broadcast eth0 signs with an extended-sequence chain, and
// plainConfig the same one with no authentication.
const (
	keyedConfig = `{"ospf":{"router-id":"10.0.0.1",` +
		`"areas":{"area":{"0":{"area-id":"0","authentication":{"key-chain":"kc1"}}}},` +
		`"key-chains":{"kc1":{"name":"kc1","extended-sequence":true,"key":{"1":{"key-id":"1","algorithm":"hmac-sha-256","secret":"key"}}}},` +
		`"interfaces":{"interface":{"eth0":{"area":"0","network-type":"broadcast","hello-interval":1}}}}}`
	plainConfig = `{"ospf":{"router-id":"10.0.0.1",` +
		`"areas":{"area":{"0":{"area-id":"0"}}},` +
		`"interfaces":{"interface":{"eth0":{"area":"0","network-type":"broadcast","hello-interval":1}}}}}`
)

// slowStateClient holds every boot count write until the test grants it, and does not
// look at the context meanwhile: a disk write in the daemon cannot be cut short. A grant
// answers with the error it carries, or saves the count when it carries none. Closing
// grants lets every later write through.
type slowStateClient struct {
	*fakeGRStore
	grants chan error
	// readTakes is how long a read of the boot count runs. Its answer is the context's
	// error when that ended meanwhile, as the SDK answers. Set before the engine starts.
	readTakes time.Duration
	// putsWait, when set, holds every other write until it is closed, as a write in the
	// daemon waits for the one in progress. Set before the engine starts.
	putsWait chan struct{}

	countMu sync.Mutex
	writes  int
	reads   int
}

func newSlowStateClient(t *testing.T) *slowStateClient {
	t.Helper()
	client := &slowStateClient{fakeGRStore: newFakeGRStore(), grants: make(chan error)}
	// Runs after the deferred engine shutdown, which therefore proves that a stop does
	// not wait for the write either.
	t.Cleanup(func() { close(client.grants) })
	return client
}

func (c *slowStateClient) StateGet(ctx context.Context, key string) ([]byte, bool, error) {
	if key == zefs.KeyOSPFAuthBootCount.Key() {
		c.countMu.Lock()
		c.reads++
		c.countMu.Unlock()
		time.Sleep(c.readTakes)
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
	}
	return c.fakeGRStore.StateGet(ctx, key)
}

func (c *slowStateClient) StateIncrement(ctx context.Context, key string) (uint32, error) {
	c.countMu.Lock()
	c.writes++
	c.countMu.Unlock()
	if err := <-c.grants; err != nil {
		return 0, err
	}
	return c.fakeGRStore.StateIncrement(ctx, key)
}

func (c *slowStateClient) StatePut(ctx context.Context, key string, data []byte) error {
	if c.putsWait != nil {
		<-c.putsWait
	}
	return c.fakeGRStore.StatePut(ctx, key, data)
}

// asked answers how many times OSPF read and wrote the boot count.
func (c *slowStateClient) asked() (reads, writes int) {
	c.countMu.Lock()
	defer c.countMu.Unlock()
	return c.reads, c.writes
}

// requireWrites fails unless OSPF asked for exactly want boot counts.
func (c *slowStateClient) requireWrites(t *testing.T, want int) {
	t.Helper()
	if _, writes := c.asked(); writes != want {
		t.Fatalf("OSPF asked for %d boot counts, want %d", writes, want)
	}
}

func parsedConfig(t *testing.T, text string) ospfConfig {
	t.Helper()
	cfg, err := parseOSPFConfig(ospfSec(text), nil)
	if err != nil {
		t.Fatalf("parseOSPFConfig: %v", err)
	}
	if err := validateConfig(cfg); err != nil {
		t.Fatalf("validateConfig: %v", err)
	}
	return cfg
}

// newSlowStateEngine answers an OSPFv2 engine configured with text over client, and the
// backend that records what it sends. The caller MUST call shutdown on the engine once.
func newSlowStateEngine(t *testing.T, client *slowStateClient, text string) (*engine, *linkAuthBackend) {
	t.Helper()
	backend := &linkAuthBackend{}
	eng := newEngine(transport.New(backend))
	eng.state = client
	eng.setConfig(parsedConfig(t, text))
	addressedTopology(eng)
	return eng, backend
}

// requireSilent lets many Hello intervals pass and fails if anything was sent.
func requireSilent(t *testing.T, backend *linkAuthBackend) {
	t.Helper()
	time.Sleep(20 * bootCountHelloInterval)
	synctest.Wait()
	if sent := backend.snapshot(); len(sent) != 0 {
		t.Fatalf("OSPF sent %d packets on an interface with no saved boot count", len(sent))
	}
}

// requireSignedHello lets one Hello interval pass and fails unless the first packet sent
// is a Hello signed with the first sequence number of boot count 1: the boot count in the
// high-order 32 bits and the packet counter 1 in the low-order 32 bits (RFC 7474 Section 2).
func requireSignedHello(t *testing.T, eng *engine, backend *linkAuthBackend) {
	t.Helper()
	const want = uint64(1)<<32 | 1
	time.Sleep(bootCountHelloInterval)
	synctest.Wait()
	sent := backend.snapshot()
	if len(sent) == 0 {
		t.Fatal("OSPF sent nothing once its boot count was saved")
	}
	if sent[0][1] != byte(ospfpacket.PacketTypeHello) {
		t.Fatalf("first packet has type %d, want a Hello", sent[0][1])
	}
	sequence, ok := ospfpacket.Verify(sent[0], ospfpacket.AuTypeCryptographicESN,
		ospfpacket.AuthKey{KeyID: 1, Algorithm: ospfpacket.AuthHMACSHA256, Secret: []byte("key")}, eng.auth.srcByIface["eth0"])
	if !ok {
		t.Fatal("the first Hello does not authenticate with the configured key")
	}
	if sequence != want {
		t.Fatalf("the first Hello carries sequence %#x, want %#x", sequence, want)
	}
}

// requireNoTimePassed fails when a gate took time on the bubble's clock, which moves only
// while everything in the bubble waits.
func requireNoTimePassed(t *testing.T, begin time.Time, gate string) {
	t.Helper()
	if took := time.Since(begin); took != 0 {
		t.Fatalf("%s waited %s for the boot count", gate, took)
	}
}

// TestSlowBootCountDoesNotDelayTheStart: the start answers while the write is blocked,
// nothing leaves meanwhile, OSPF asks once, and the first Hello carries the saved count.
func TestSlowBootCountDoesNotDelayTheStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := newSlowStateClient(t)
		eng, backend := newSlowStateEngine(t, client, keyedConfig)
		defer eng.shutdown()
		begin := time.Now()
		if err := eng.openInterfaces(); err != nil {
			t.Fatalf("openInterfaces: %v", err)
		}
		requireNoTimePassed(t, begin, "the start")
		requireSilent(t, backend)
		client.requireWrites(t, 1)
		client.grants <- nil
		synctest.Wait()
		requireSignedHello(t, eng, backend)
		client.requireWrites(t, 1)
	})
}

// TestReloadThatAddsAKeyChainDoesNotWaitForTheBootCount: an engine that signed nothing
// gains a key chain on reload. The reload answers at once, and the interface sends nothing,
// unsigned packets included, until the count is saved.
func TestReloadThatAddsAKeyChainDoesNotWaitForTheBootCount(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := newSlowStateClient(t)
		eng, backend := newSlowStateEngine(t, client, plainConfig)
		defer eng.shutdown()
		if err := eng.openInterfaces(); err != nil {
			t.Fatalf("openInterfaces: %v", err)
		}
		synctest.Wait()
		client.requireWrites(t, 0)
		keyed := parsedConfig(t, keyedConfig)
		begin := time.Now()
		if err := eng.initializeState(keyed); err != nil {
			t.Fatalf("initializeState: %v", err)
		}
		eng.reconcile(keyed)
		requireNoTimePassed(t, begin, "the reload")
		requireSilent(t, backend)
		client.requireWrites(t, 1)
		client.grants <- nil
		synctest.Wait()
		requireSignedHello(t, eng, backend)
	})
}

// TestReloadThatRemovesTheKeyChainStartsTheHeldInterface: an interface that waits for a
// count no longer needs it once a reload removes its key chain, so it starts although the
// count never arrives.
func TestReloadThatRemovesTheKeyChainStartsTheHeldInterface(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := newSlowStateClient(t)
		eng, backend := newSlowStateEngine(t, client, keyedConfig)
		defer eng.shutdown()
		if err := eng.openInterfaces(); err != nil {
			t.Fatalf("openInterfaces: %v", err)
		}
		requireSilent(t, backend)
		eng.reconcile(parsedConfig(t, plainConfig))
		time.Sleep(bootCountHelloInterval)
		synctest.Wait()
		sent := backend.snapshot()
		if len(sent) == 0 {
			t.Fatal("the interface stayed silent after its key chain was removed")
		}
		if got := sent[0][15]; got != byte(ospfpacket.AuTypeNull) {
			t.Fatalf("the first Hello carries AuType %d, want 0", got)
		}
	})
}

// TestReloadThatReplacesAHeldInterfaceStartsItOnce: the reload that removes the key chain
// also replaces the waiting interface, which then starts once and not once more from the
// waiting list. Two starts would send two Hellos per interval.
func TestReloadThatReplacesAHeldInterfaceStartsItOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := newSlowStateClient(t)
		eng, backend := newSlowStateEngine(t, client, keyedConfig)
		defer eng.shutdown()
		if err := eng.openInterfaces(); err != nil {
			t.Fatalf("openInterfaces: %v", err)
		}
		eng.reconcile(parsedConfig(t, strings.Replace(plainConfig, `"hello-interval":1`, `"hello-interval":1,"priority":5`, 1)))
		time.Sleep(bootCountHelloInterval)
		synctest.Wait()
		if sent := backend.snapshot(); len(sent) != 1 {
			t.Fatalf("the interface sent %d packets in one Hello interval, want 1", len(sent))
		}
	})
}

// TestLinkDownWhileWaitingKeepsTheInterfaceDown: a count that arrives while the link is
// down does not start the stopped interface, and the link-up then starts it signed.
func TestLinkDownWhileWaitingKeepsTheInterfaceDown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := newSlowStateClient(t)
		eng, backend := newSlowStateEngine(t, client, keyedConfig)
		defer eng.shutdown()
		if err := eng.openInterfaces(); err != nil {
			t.Fatalf("openInterfaces: %v", err)
		}
		links, ok := eng.transport.(*transport.Transport)
		if !ok {
			t.Fatalf("the engine runs over %T, want the OSPFv2 transport", eng.transport)
		}
		if err := links.HandleLinkDown("eth0"); err != nil {
			t.Fatalf("HandleLinkDown: %v", err)
		}
		client.grants <- nil
		synctest.Wait()
		eng.mu.Lock()
		state := eng.interfaces["eth0"].State()
		eng.mu.Unlock()
		if state != ospfiface.StateDown {
			t.Fatalf("the interface is in state %s with its link down, want Down", state)
		}
		if err := links.HandleLinkUp("eth0"); err != nil {
			t.Fatalf("HandleLinkUp: %v", err)
		}
		requireSignedHello(t, eng, backend)
	})
}

// TestEngineWithNoCryptographicKeyNeverAsksForABootCount: no authentication, a simple
// password, OSPFv3 with a cryptographic chain in its config, and a chain whose interfaces
// never send (loopback, passive and disabled) make no read and no write of the boot count,
// whether the engine starts or reloads.
func TestEngineWithNoCryptographicKeyNeverAsksForABootCount(t *testing.T) {
	simple := strings.Replace(strings.Replace(keyedConfig, "hmac-sha-256", "simple", 1), `"extended-sequence":true,`, "", 1)
	neverSends := strings.Replace(keyedConfig, `"eth0":{`,
		`"lo0":{"area":"0","network-type":"loopback"},"eth1":{"area":"0","enabled":false},"eth0":{"passive":true,`, 1)
	for name, tc := range map[string]struct {
		config string
		codec  Codec
		af     addressFamily
	}{
		"no-authentication": {plainConfig, v4Codec{}, afIPv4Unicast},
		"simple-password":   {simple, v4Codec{}, afIPv4Unicast},
		"ospfv3":            {keyedConfig, v6Codec{}, afIPv6Unicast},
		"no-sender":         {neverSends, v4Codec{}, afIPv4Unicast},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				client := newSlowStateClient(t)
				// An engine stops its interfaces by closing its transport, so it needs one.
				eng := newEngineWithCodecAF(transport.New(&linkAuthBackend{}), tc.codec, tc.af)
				defer eng.shutdown()
				eng.state = client
				cfg := parsedConfig(t, tc.config)
				eng.setConfig(cfg)
				if err := eng.openInterfaces(); err != nil {
					t.Fatalf("openInterfaces: %v", err)
				}
				if err := eng.initializeState(cfg); err != nil {
					t.Fatalf("initializeState: %v", err)
				}
				eng.reconcile(cfg)
				synctest.Wait()
				reads, writes := client.asked()
				if reads != 0 {
					t.Errorf("the engine read the boot count %d times, want 0", reads)
				}
				if writes != 0 {
					t.Errorf("the engine asked for %d boot counts, want 0", writes)
				}
			})
		})
	}
}

// bootCountReports records the raises and the clears of the pending boot count. Safe for
// concurrent use.
type bootCountReports struct {
	mu     sync.Mutex
	raised []sdk.Issue
	clears []string
}

func (r *bootCountReports) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.raised = append(r.raised, issue)
	return nil
}

func (r *bootCountReports) ClearIssue(_ context.Context, code, subject string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.clears = append(r.clears, code+" "+subject)
	return nil
}

// raises answers a copy of the warnings raised up to now, in order.
func (r *bootCountReports) raises() []sdk.Issue {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.raised)
}

// requireOnlyRaise checks that exactly one warning was raised and none cleared, and that
// it names the interface and holds each of words.
func (r *bootCountReports) requireOnlyRaise(t *testing.T, words ...string) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.raised) != 1 {
		t.Fatalf("raised %d warnings, want 1: %+v", len(r.raised), r.raised)
	}
	if len(r.clears) != 0 {
		t.Fatalf("cleared %v while OSPF still waits", r.clears)
	}
	issue := r.raised[0]
	if issue.Code != codeOSPFBootCountPending {
		t.Errorf("code = %q, want %q", issue.Code, codeOSPFBootCountPending)
	}
	if issue.Severity != rpc.ReportWarning {
		t.Errorf("severity = %v, want a warning", issue.Severity)
	}
	if issue.Fix != "ze doctor" {
		t.Errorf("fix = %q, want the command alone", issue.Fix)
	}
	for _, want := range append(words, "eth0") {
		if !strings.Contains(issue.Message, want) {
			t.Errorf("the warning does not say %q:\n%s", want, issue.Message)
		}
	}
}

// requireCleared checks that the one warning was cleared once.
func (r *bootCountReports) requireCleared(t *testing.T) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	want := codeOSPFBootCountPending + " OSPFv2 instance 0"
	if len(r.clears) != 1 {
		t.Fatalf("clears = %v, want one", r.clears)
	}
	if r.clears[0] != want {
		t.Fatalf("cleared %q, want %q", r.clears[0], want)
	}
}

// TestSlowBootCountIsReportedAndCleared: the operator is told after bootCountReportAfter,
// not before, and the warning goes away when the count is saved.
func TestSlowBootCountIsReportedAndCleared(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reports := &bootCountReports{}
		useIssuePublisher(t, reports)
		client := newSlowStateClient(t)
		eng, _ := newSlowStateEngine(t, client, keyedConfig)
		defer eng.shutdown()
		if err := eng.openInterfaces(); err != nil {
			t.Fatalf("openInterfaces: %v", err)
		}
		time.Sleep(bootCountReportAfter - time.Nanosecond)
		synctest.Wait()
		if early := len(reports.raises()); early != 0 {
			t.Fatalf("raised %d warnings before %s", early, bootCountReportAfter)
		}
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		reports.requireOnlyRaise(t, "disk", "by itself")
		client.grants <- nil
		synctest.Wait()
		reports.requireCleared(t)
	})
}

// TestFailedBootCountIsReportedAndTriedAgain: a save that fails is reported at once with
// its cause, OSPF tries again after bootCountRetryMin, and then sends.
func TestFailedBootCountIsReportedAndTriedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reports := &bootCountReports{}
		useIssuePublisher(t, reports)
		client := newSlowStateClient(t)
		eng, backend := newSlowStateEngine(t, client, keyedConfig)
		defer eng.shutdown()
		if err := eng.openInterfaces(); err != nil {
			t.Fatalf("openInterfaces: %v", err)
		}
		client.grants <- &rpc.StateError{Status: rpc.StatePersistFailed, Message: "no space left on device"}
		synctest.Wait()
		reports.requireOnlyRaise(t, "no space left on device")
		client.requireWrites(t, 1)
		time.Sleep(bootCountRetryMin)
		synctest.Wait()
		client.requireWrites(t, 2)
		client.grants <- nil
		synctest.Wait()
		reports.requireCleared(t)
		requireSignedHello(t, eng, backend)
	})
}

// TestReloadSettlesThePendingBootCountWarning: while the save keeps failing, a reload that
// takes away the last key chain takes the warning back, a later failure raises none, and a
// reload that adds the key chain again raises it with the name of the interface that waits.
func TestReloadSettlesThePendingBootCountWarning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reports := &bootCountReports{}
		useIssuePublisher(t, reports)
		client := newSlowStateClient(t)
		eng, _ := newSlowStateEngine(t, client, keyedConfig)
		defer eng.shutdown()
		if err := eng.openInterfaces(); err != nil {
			t.Fatalf("openInterfaces: %v", err)
		}
		full := &rpc.StateError{Status: rpc.StatePersistFailed, Message: "no space left on device"}
		client.grants <- full
		synctest.Wait()
		reports.requireOnlyRaise(t, "nothing on eth0, so")

		eng.reconcile(parsedConfig(t, plainConfig))
		synctest.Wait()
		reports.requireCleared(t)
		client.grants <- full
		synctest.Wait()
		if raised := reports.raises(); len(raised) != 1 {
			t.Fatalf("raised %d warnings, want the first one alone while no interface waits: %+v", len(raised), raised)
		}

		keyed := parsedConfig(t, keyedConfig)
		if err := eng.initializeState(keyed); err != nil {
			t.Fatalf("initializeState: %v", err)
		}
		eng.reconcile(keyed)
		synctest.Wait()
		raised := reports.raises()
		if len(raised) != 2 {
			t.Fatalf("raised %d warnings, want a second one once eth0 waits again: %+v", len(raised), raised)
		}
		if message := raised[1].Message; !strings.Contains(message, "nothing on eth0, so") {
			t.Fatalf("the warning does not name eth0 alone:\n%s", message)
		}
	})
}

// TestSlowReadIsNotReportedAsAFailedSave: a read of the saved count that outlasts
// bootCountCheckTimeout refuses nothing, and the warning says that the read was late, not
// that a save failed. OSPF then sends with the count the worker saves.
func TestSlowReadIsNotReportedAsAFailedSave(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reports := &bootCountReports{}
		useIssuePublisher(t, reports)
		client := newSlowStateClient(t)
		client.readTakes = 2 * bootCountCheckTimeout
		eng, backend := newSlowStateEngine(t, client, keyedConfig)
		defer eng.shutdown()
		if err := eng.openInterfaces(); err != nil {
			t.Fatalf("openInterfaces: %v", err)
		}
		synctest.Wait()
		reports.requireOnlyRaise(t, "could not read the saved count within "+bootCountCheckTimeout.String(), "by itself")
		if message := reports.raises()[0].Message; strings.Contains(message, "could not save") {
			t.Fatalf("the warning reports a failed save, and none failed:\n%s", message)
		}
		client.requireWrites(t, 1)
		client.grants <- nil
		synctest.Wait()
		reports.requireCleared(t)
		requireSignedHello(t, eng, backend)
	})
}

// TestStopClearsThePendingBootCountWarning: an engine a reload removes while it waits
// leaves no warning behind, and a count that arrives later starts nothing.
func TestStopClearsThePendingBootCountWarning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reports := &bootCountReports{}
		useIssuePublisher(t, reports)
		client := newSlowStateClient(t)
		eng, backend := newSlowStateEngine(t, client, keyedConfig)
		if err := eng.openInterfaces(); err != nil {
			t.Fatalf("openInterfaces: %v", err)
		}
		time.Sleep(bootCountReportAfter)
		synctest.Wait()
		eng.shutdown()
		synctest.Wait()
		reports.requireCleared(t)
		client.grants <- nil
		requireSilent(t, backend)
	})
}

// TestWrapDoesNotHoldTheKeyStore: while the boot count of a wrapped interface is being
// saved, the signer refuses that interface at once, another interface keeps signing and
// received packets are still verified.
func TestWrapDoesNotHoldTheKeyStore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := newSlowStateClient(t)
		eng := newEngine(nil)
		defer eng.shutdown()
		eng.state = client
		cfg := extendedSequenceCfg()
		cfg.KeyChains[0].Keys[0].Secret = "k" // the key rfc7474Packet signs with
		cfg.Interfaces = append(cfg.Interfaces, cfg.Interfaces[0])
		cfg.Interfaces[1].Name = "eth1"
		eng.setConfig(cfg)
		if err := eng.initializeState(cfg); err != nil {
			t.Fatalf("initializeState: %v", err)
		}
		client.grants <- nil
		synctest.Wait()
		eng.auth.sendSeq["eth0"] = ^uint32(0)
		for range 2 {
			if signed := eng.signPacket("eth0", encodeHello(t)); signed != nil {
				t.Fatal("the wrapped interface signed before the new boot count was saved")
			}
			synctest.Wait()
		}
		client.requireWrites(t, 2)
		if signed := eng.signPacket("eth1", encodeHello(t)); signed == nil {
			t.Fatal("an interface that did not wrap cannot sign while another one waits")
		}
		received := rfc7474Packet(t, ospfpacket.PacketTypeHello, 1, 9)
		if reason, accepted := eng.auth.verify("eth0", ridOf("10.0.0.2"), [4]byte{}, received); !accepted {
			t.Fatalf("a received packet was refused as %q while the boot count was being saved", reason)
		}
	})
}

// TestUnplannedGraceLSAsWaitForTheBootCount: with unplanned-restart support and a key
// chain, neither the Grace-LSA nor a Hello leaves before the count is saved, the engine is
// in its restart meanwhile, and the Grace-LSA then leaves before the first Hello. It
// announces the part of the grace period that is left.
func TestUnplannedGraceLSAsWaitForTheBootCount(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := newSlowStateClient(t)
		backend := &coldStartBackend{}
		eng := newEngine(transport.New(backend))
		defer eng.shutdown()
		eng.state = client
		eng.setConfig(parsedConfig(t, keyedConfig))
		gr := grTestConfig()
		gr.RestarterSupport = grSupportPlannedAndUnplanned
		eng.gr.configure(gr)
		addressedTopology(eng)
		if err := eng.openInterfaces(); err != nil {
			t.Fatalf("openInterfaces: %v", err)
		}
		if !eng.gr.inRestart() {
			t.Fatal("the engine is not in its restart while it waits, so it would originate and withdraw")
		}
		waited := 20 * bootCountHelloInterval
		time.Sleep(waited)
		synctest.Wait()
		if sent, failed := backend.snapshot(); len(sent)+len(failed) != 0 {
			t.Fatalf("OSPF sent %d packets with no saved boot count", len(sent)+len(failed))
		}
		client.grants <- nil
		synctest.Wait()
		left := uint32(gr.RestartInterval) - uint32(waited/time.Second)
		if got := rfc3623OriginatedGrace(t, eng, "eth0").GracePeriod; got != left {
			t.Fatalf("the Grace-LSA announces %d s, want the %d s left of the restart", got, left)
		}
		time.Sleep(bootCountHelloInterval)
		synctest.Wait()
		sent, failed := backend.snapshot()
		if len(failed) != 0 {
			t.Fatalf("a sent packet does not decode: %v", failed)
		}
		if len(sent) < 2 {
			t.Fatalf("OSPF sent %d packets, want the Grace-LSA and a Hello", len(sent))
		}
		if !carriesGraceLSA(sent[0].packet) {
			t.Fatalf("the first packet has type %d, want the Grace-LSA", sent[0].packet.Header.Type)
		}
		if got := sent[1].packet.Header.Type; got != ospfpacket.PacketTypeHello {
			t.Fatalf("the second packet has type %d, want a Hello", got)
		}
	})
}

// serveUnansweredIncrements answers each plugin request like serve, except a boot count
// increment, which it leaves unanswered and counts on asked.
func (e *ospfRollbackEngine) serveUnansweredIncrements(ctx context.Context, asked chan<- struct{}) {
	for {
		select {
		case <-ctx.Done():
			return
		case req, ok := <-e.mux.Requests():
			if !ok {
				return
			}
			if req == nil {
				return
			}
			switch req.Method {
			case rpc.MethodStateIncrement:
				asked <- struct{}{}
			case rpc.MethodStateGet:
				_ = e.mux.SendResult(ctx, req.ID, rpc.StateOutput{Status: rpc.StateAbsent})
			case rpc.MethodDeclareRegistration:
				_ = e.mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion})
			default:
				_ = e.mux.SendOK(ctx, req.ID)
			}
			select {
			case e.seen <- req.Method:
			default:
			}
		}
	}
}

// TestPluginStartsAndReloadsWhileNoBootCountIsSaved drives the real plugin entry against
// an engine that never answers a boot count write. The start, the routing activation and a
// reload that adds an instance with a key chain must all be answered without an error.
// Every wait is for an answer, so the clock decides nothing: an OSPF that waits for the
// count answers each callback with its own deadline's error, or not at all.
func TestPluginStartsAndReloadsWhileNoBootCountIsSaved(t *testing.T) {
	base := strings.ReplaceAll(keyedConfig, "eth0", "ze-test-absent0")
	added := strings.Replace(base, `"interface":{`, `"interface":{"ze-test-absent1":{"area":"0","instance-id":"5"},`, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	previous, hadPrevious := configredist.LookupConsumer(redistTable, ospfredistribute.ConsumerName)
	t.Cleanup(func() {
		if hadPrevious {
			configredist.ReregisterConsumer(redistTable, previous)
		}
	})
	pluginEnd, engineEnd := net.Pipe()
	eng := &ospfRollbackEngine{mux: rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)), seen: make(chan string, 64)}
	asked := make(chan struct{}, 16)
	go eng.serveUnansweredIncrements(ctx, asked)
	done := make(chan struct{})
	go func() {
		runOSPFEngine(pluginEnd)
		close(done)
	}()
	t.Cleanup(func() {
		_ = eng.mux.Close()
		_ = engineEnd.Close()
		_ = pluginEnd.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("OSPF did not exit while a boot count write was unanswered")
		}
	})

	eng.waitFor(t, ctx, "ze-plugin-engine:declare-registration")
	eng.callback(t, ctx, "ze-plugin-callback:configure",
		rpc.ConfigureInput{Sections: []rpc.ConfigSection{{Root: Namespace, Data: base}}})
	eng.waitFor(t, ctx, "ze-plugin-engine:declare-capabilities")
	eng.callback(t, ctx, "ze-plugin-callback:share-registry", rpc.ShareRegistryInput{})
	eng.waitFor(t, ctx, "ze-plugin-engine:ready")
	requireAsked(t, ctx, asked, "the start")
	eng.callback(t, ctx, rpc.MethodRoutingActivate, struct{}{})

	eng.callback(t, ctx, "ze-plugin-callback:config-verify",
		rpc.ConfigVerifyInput{Sections: []rpc.ConfigSection{{Root: Namespace, Data: added}}})
	eng.callback(t, ctx, "ze-plugin-callback:config-apply",
		rpc.ConfigApplyInput{Sections: []rpc.ConfigDiffSection{{Root: Namespace, Changed: added}}})
	// All engines inside the single OSPF process share one bootCounter worker, so
	// adding another instance while the first increment is still unanswered reuses
	// the in-flight request rather than issuing a second increment.
	if len(asked) != 0 {
		t.Fatal("OSPF asked for a second boot count while its first request was unanswered")
	}

	answer, err := eng.mux.CallAnswer(ctx, "ze-plugin-callback:execute-command",
		rpc.ExecuteCommandInput{Serial: "1", Command: "show ospf instance"})
	if err != nil {
		t.Fatalf("show ospf instance while no boot count is saved: %v", err)
	}
	if answer == nil {
		t.Fatal("show ospf instance answered nothing")
	}
}

// requireAsked waits until OSPF has asked for one boot count.
func requireAsked(t *testing.T, ctx context.Context, asked <-chan struct{}, who string) {
	t.Helper()
	select {
	case <-asked:
	case <-ctx.Done():
		t.Fatalf("%s never asked for a boot count", who)
	}
}
