// Design: docs/architecture/api/process-protocol.md -- OSPF state starts after the handshake.
// Related: boot_count_test.go -- what OSPF does while the daemon has not saved a boot count.
package ospf

import (
	"context"
	"encoding/binary"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/zefs"
)

// extendedSequenceCfg is a config whose eth0 signs with an extended-sequence (AuType 3)
// HMAC-SHA-256 key chain, which is what makes an engine ask for a boot count.
func extendedSequenceCfg() ospfConfig {
	cfg := authCfg(keyConfig{KeyID: 1, Algorithm: packet.AuthHMACSHA256, Secret: "key"})
	cfg.KeyChains[0].ExtendedSequence = true
	// Only an interface that sends packets makes an engine ask for a boot count.
	cfg.Interfaces[0].Enabled = true
	return cfg
}

// Construction and configuration cannot issue runtime RPCs. Initialization must
// happen once before packets, and a new engine must obtain a new durable counter.
func TestOSPFStateInitializationAfterConfigure(t *testing.T) {
	installDaemonState(t)
	synctest.Test(t, func(t *testing.T) {
		store := daemonStateClient{}
		cfg := extendedSequenceCfg()
		e := newEngine(nil)
		defer e.shutdown()
		e.state = store
		e.setConfig(cfg)
		if _, found, err := store.StateGet(context.Background(), zefs.KeyOSPFAuthBootCount.Key()); err != nil || found {
			t.Fatalf("construction/configure reached runtime state: found=%v error=%v", found, err)
		}
		if err := e.initializeState(cfg); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		assertEngineBootSequence(t, e, 1)
		if err := e.initializeState(cfg); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		assertEngineBootSequence(t, e, 1)
		next := newEngine(nil)
		defer next.shutdown()
		next.state = store
		if err := next.initializeState(cfg); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		assertEngineBootSequence(t, next, 2)
	})
}

// failedStateClient fails every write with err, and the read of the boot count with
// readErr when that is set.
type failedStateClient struct {
	*fakeGRStore
	err     error
	readErr error
}

func (s failedStateClient) StateGet(ctx context.Context, key string) ([]byte, bool, error) {
	if s.readErr != nil {
		if key == zefs.KeyOSPFAuthBootCount.Key() {
			return nil, false, s.readErr
		}
	}
	return s.fakeGRStore.StateGet(ctx, key)
}

func (s failedStateClient) StateIncrement(context.Context, string) (uint32, error) {
	return 0, s.err
}

func (s failedStateClient) StatePut(context.Context, string, []byte) error {
	return s.err
}

// No unacknowledged persistence outcome can enable packet processing or claim a
// planned graceful restart. Retrying initialization must not bypass its failure.
// Method: an engine with a cryptographic key chain over a store whose saved count cannot
// be read, is corrupt or is used up. The read shows each of them, so the start is refused.
func TestOSPFStateFailureRefusesStartupAndPrepare(t *testing.T) {
	usedUp := newFakeGRStore()
	usedUp.files[zefs.KeyOSPFAuthBootCount.Key()] = []byte{0xff, 0xff, 0xff, 0xff}
	short := newFakeGRStore()
	short.files[zefs.KeyOSPFAuthBootCount.Key()] = []byte{0, 1}
	unavailable := &rpc.StateError{Status: rpc.StateUnavailable, Message: "injected failure"}
	corrupt := &rpc.StateError{Status: rpc.StateCorrupt, Message: "injected failure"}
	exhausted := &rpc.StateError{Status: rpc.StatePersistFailed, Message: "injected failure"}
	for name, store := range map[string]failedStateClient{
		string(rpc.StateUnavailable): {fakeGRStore: newFakeGRStore(), err: unavailable, readErr: unavailable},
		string(rpc.StateCorrupt):     {fakeGRStore: newFakeGRStore(), err: corrupt, readErr: corrupt},
		"not-four-bytes":             {fakeGRStore: short, err: corrupt},
		"used-up":                    {fakeGRStore: usedUp, err: exhausted},
	} {
		t.Run(name, func(t *testing.T) {
			e := grEnableEngine(t, false, time.Now())
			defer e.shutdown()
			e.state = store
			cfg := extendedSequenceCfg()
			cfg.GracefulRestart = grTestConfig()
			e.setConfig(cfg)
			for range 2 {
				if err := e.openInterfaces(); err == nil {
					t.Fatal("failed durable state allowed packet startup")
				}
			}
			if signed := e.signPacket("eth0", encodeHello(t)); signed != nil {
				t.Fatal("an engine refused at start signed a packet")
			}
			requirePrepareRefused(t, e)
		})
	}
}

// A boot count that cannot be saved shows only in the write, so it does not refuse the
// start. It must still enable no packet and no planned graceful restart.
func TestOSPFUnsavedBootCountSignsNothingAndPreparesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := grEnableEngine(t, false, time.Now())
		defer e.shutdown()
		e.state = failedStateClient{
			fakeGRStore: newFakeGRStore(),
			err:         &rpc.StateError{Status: rpc.StatePersistFailed, Message: "injected failure"},
		}
		cfg := extendedSequenceCfg()
		cfg.GracefulRestart = grTestConfig()
		e.setConfig(cfg)
		for range 2 {
			if err := e.openInterfaces(); err != nil {
				t.Fatalf("openInterfaces: %v", err)
			}
			synctest.Wait()
			if signed := e.signPacket("eth0", encodeHello(t)); signed != nil {
				t.Fatalf("signer emitted %d bytes with no saved boot count", len(signed))
			}
		}
		requirePrepareRefused(t, e)
	})
}

// requirePrepareRefused checks that a planned restart whose fact cannot be saved is
// refused and keeps no route.
func requirePrepareRefused(t *testing.T, e *engine) {
	t.Helper()
	if got := e.grPrepare(); got.Prepared {
		t.Fatal("unacknowledged restart fact reported prepared")
	}
	if e.gr.suppressInstall() {
		t.Fatal("failed prepare retained the FIB")
	}
}

// A malformed but CRC-valid restart record must not look like an absent record.
func TestRestartFactCorruptionIsExplicit(t *testing.T) {
	store := newFakeGRStore()
	key := zefs.KeyOSPFGRFact.Key("v4")
	if err := store.StatePut(context.Background(), key, []byte("{")); err != nil {
		t.Fatal(err)
	}
	_, found, err := readRestartFact(context.Background(), store, key)
	var stateErr *rpc.StateError
	if !errors.As(err, &stateErr) || stateErr.Status != rpc.StateCorrupt || found {
		t.Fatalf("corrupt fact: found=%v error=%v", found, err)
	}
}

// A newly configured instance must initialize state during apply, after the
// handshake, with its own instance key and before its interfaces can run.
func TestOSPFReloadCreatedInstanceInitializesState(t *testing.T) {
	installDaemonState(t)
	const head = `{"ospf":{"router-id":"10.0.0.1",` +
		`"areas":{"area":{"0":{"area-id":"0","authentication":{"key-chain":"kc1"}}}},` +
		`"key-chains":{"kc1":{"name":"kc1","extended-sequence":true,"key":{"1":{"key-id":"1","algorithm":"hmac-sha-256","secret":"key"}}}},` +
		`"interfaces":{"interface":{"eth0":{"area":"0"}`
	synctest.Test(t, func(t *testing.T) {
		store := daemonStateClient{}
		mgr := newTestInstanceManager()
		defer mgr.shutdownAll()
		mgr.engines[0].state = store
		build := mgr.build
		mgr.build = func(id uint8) *engine {
			e := build(id)
			e.state = store
			return e
		}
		base, err := parseOSPFConfig(ospfSec(head+`}}}}`), nil)
		if err != nil {
			t.Fatal(err)
		}
		mgr.setConfig(base)
		if err := mgr.start(base); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		next, err := parseOSPFConfig(ospfSec(head+`,"eth1":{"area":"0","instance-id":"5"}}}}}`), nil)
		if err != nil {
			t.Fatal(err)
		}
		fact := restartFact{Restarting: true, GraceEndUnix: time.Now().Add(time.Hour).Unix(), Expected: []string{"10.0.0.2"}}
		if err := writeRestartFact(context.Background(), store, zefs.KeyOSPFGRFact.Key("v4-5"), fact); err != nil {
			t.Fatal(err)
		}
		if err := mgr.reconcile(next); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		e, found := mgr.engineFor(5)
		if !found {
			t.Fatal("reload did not create instance 5")
		}
		assertEngineBootSequence(t, e, 2)
		if !e.gr.suppressInstall() {
			t.Fatal("reload-created instance did not resume its own durable restart fact")
		}
	})
}

// An address family a reload creates reads its own restart fact before it runs. OSPFv3
// signs nothing, so no OSPFv3 engine raises the boot count.
func TestOSPFReloadCreatedAFInitializesState(t *testing.T) {
	installDaemonState(t)
	store := daemonStateClient{}
	cfg, err := parseOSPFConfig(ospfSec(`{"ospf":{"router-id":"10.0.0.1","areas":{"area":{"0":{"area-id":"0"}}}}}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	m := newV6EngineSet()
	m.state = store
	defer m.shutdownAll()
	first := []v6AFConfig{{af: afIPv6Unicast, cfg: cfg}}
	m.configure(first, false)
	requireNoBootCount(t, store, "configure")
	if err := m.start(first, false); err != nil {
		t.Fatal(err)
	}
	key := newEngineWithCodecAF(nil, v6Codec{}, afIPv4Unicast).grFactKey()
	fact := restartFact{Restarting: true, GraceEndUnix: time.Now().Add(time.Hour).Unix(), Expected: []string{"10.0.0.2"}}
	if err := writeRestartFact(context.Background(), store, key, fact); err != nil {
		t.Fatal(err)
	}
	both := []v6AFConfig{first[0], {af: afIPv4Unicast, cfg: cfg}}
	if err := m.apply(both, true); err != nil {
		t.Fatal(err)
	}
	e := m.engines[afIPv4Unicast]
	if e == nil {
		t.Fatal("reload did not create IPv4-over-OSPFv3 engine")
	}
	if !e.gr.suppressInstall() {
		t.Fatal("reload-created address family did not resume its own durable restart fact")
	}
	requireNoBootCount(t, store, "an OSPFv3 engine")
}

// requireNoBootCount checks that the daemon holds no OSPF boot count.
func requireNoBootCount(t *testing.T, store daemonStateClient, who string) {
	t.Helper()
	_, found, err := store.StateGet(context.Background(), zefs.KeyOSPFAuthBootCount.Key())
	if err != nil {
		t.Fatal(err)
	}
	if found {
		t.Fatalf("%s raised the boot count", who)
	}
}

func assertEngineBootSequence(t *testing.T, e *engine, want uint32) {
	t.Helper()
	e.auth.configure(ospfConfig{
		KeyChains:  []keyChainConfig{{Name: "state-test", ExtendedSequence: true, Keys: []keyConfig{{KeyID: 1, Algorithm: "hmac-sha-256", Secret: "state-test-secret"}}}},
		Areas:      []areaConfig{{AuthKeyChain: "state-test"}},
		Interfaces: []interfaceConfig{{Name: "state-test-iface", Authentication: authConfig{Mode: "inherit"}}},
	})
	_, _, sequence, _, ok := e.auth.signKey("state-test-iface")
	if !ok {
		t.Fatal("engine cannot authenticate its first packet")
	}
	if got := uint32(sequence >> 32); got != want {
		t.Fatalf("packet boot sequence = %d, want %d", got, want)
	}
}

// failingIncrementClient is the daemon's state store, whose boot count increments fail
// while failWith has set an error. Safe for concurrent use.
type failingIncrementClient struct {
	daemonStateClient
	mu  sync.Mutex
	err error
}

func (c *failingIncrementClient) failWith(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.err = err
}

func (c *failingIncrementClient) StateIncrement(ctx context.Context, key string) (uint32, error) {
	c.mu.Lock()
	err := c.err
	c.mu.Unlock()
	if err != nil {
		return 0, err
	}
	return c.daemonStateClient.StateIncrement(ctx, key)
}

// signOnceSaved signs a packet whose sequence number needs a new boot count. The first
// try must be refused, because the daemon has not saved that count yet. The answer is
// the packet signed after the worker's request is settled. It runs in a synctest bubble.
func signOnceSaved(t *testing.T, e *engine) []byte {
	t.Helper()
	if early := e.signPacket("eth0", encodeHello(t)); early != nil {
		t.Fatalf("signer emitted %d bytes before the new boot count was saved", len(early))
	}
	synctest.Wait()
	return e.signPacket("eth0", encodeHello(t))
}

// TestOSPFESNWrapPersistsBeforeRestart exercises the runtime callback, signs on both
// sides of a low-word wrap, then initializes another engine from the same store.
// MUTATION: Increment bootCount only in memory in authStore.signKey.
// RFC requirement: RFC7474-2-4 positive -- a packet sent after low-word wrap uses a durably advanced boot count, and a new engine's first packet sorts above the wrapped engine's final packet.
func TestOSPFESNWrapPersistsBeforeRestart(t *testing.T) {
	installDaemonState(t)
	synctest.Test(t, func(t *testing.T) {
		store := daemonStateClient{}
		cfg := extendedSequenceCfg()
		first := newEngine(nil)
		defer first.shutdown()
		first.state = store
		first.auth.configure(cfg)
		if err := first.initializeState(cfg); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		first.auth.sendSeq["eth0"] = ^uint32(0)
		wrapped := signOnceSaved(t, first)
		sequence, ok := packet.Verify(wrapped, packet.AuTypeCryptographicESN,
			packet.AuthKey{KeyID: 1, Algorithm: packet.AuthHMACSHA256, Secret: []byte("key")},
			first.auth.srcByIface["eth0"])
		if !ok {
			t.Fatal("wrapped packet did not authenticate")
		}
		if sequence != uint64(2)<<32 {
			t.Fatalf("wrapped sequence = %x, want 200000000", sequence)
		}
		counter, found, err := store.StateGet(context.Background(), zefs.KeyOSPFAuthBootCount.Key())
		if err != nil {
			t.Fatal(err)
		}
		if !found {
			t.Fatal("wrapped boot count was not persisted")
		}
		if len(counter) != 4 {
			t.Fatalf("persisted counter length = %d, want 4", len(counter))
		}
		if got := binary.BigEndian.Uint32(counter); got != 2 {
			t.Fatalf("persisted boot count = %d, want 2", got)
		}
		final := first.signPacket("eth0", encodeHello(t))
		finalSequence, ok := packet.Verify(final, packet.AuTypeCryptographicESN,
			packet.AuthKey{KeyID: 1, Algorithm: packet.AuthHMACSHA256, Secret: []byte("key")},
			first.auth.srcByIface["eth0"])
		if !ok {
			t.Fatal("post-wrap successor did not authenticate")
		}
		if finalSequence != sequence+1 {
			t.Fatalf("post-wrap sequence = %x, want %x", finalSequence, sequence+1)
		}
		second := newEngine(nil)
		defer second.shutdown()
		second.state = store
		second.auth.configure(cfg)
		if err := second.initializeState(cfg); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		restarted := second.signPacket("eth0", encodeHello(t))
		restartedSequence, ok := packet.Verify(restarted, packet.AuTypeCryptographicESN,
			packet.AuthKey{KeyID: 1, Algorithm: packet.AuthHMACSHA256, Secret: []byte("key")},
			second.auth.srcByIface["eth0"])
		if !ok {
			t.Fatal("restarted packet did not authenticate")
		}
		if restartedSequence != uint64(3)<<32|1 {
			t.Fatalf("restarted sequence = %x, want 300000001", restartedSequence)
		}
		if restartedSequence <= finalSequence {
			t.Fatal("restart reused the wrapped engine's sequence space")
		}
	})
}

// TestOSPFESNWrapFailureRefusesPackets keeps trying after a failed increment to
// catch a low-word reset that lets the next packet bypass the persistence gate.
// MUTATION: Advance sendSeq before checking the durable increment, or return the
// unsigned payload from signPacket when signKey refuses a configured chain.
// RFC requirement: RFC7474-2-4 negative -- unavailable, corrupt, failed, exhausted or non-increasing durable state refuses every attempted wrap packet instead of emitting a reused extended sequence.
func TestOSPFESNWrapFailureRefusesPackets(t *testing.T) {
	for _, failure := range []string{"unavailable", "corrupt", "persist-failed", "exhausted", "missing-increment", "non-increasing"} {
		t.Run(failure, func(t *testing.T) {
			installDaemonState(t)
			synctest.Test(t, func(t *testing.T) {
				store := &failingIncrementClient{}
				if failure == "exhausted" {
					if err := store.StatePut(context.Background(), zefs.KeyOSPFAuthBootCount.Key(), []byte{0xff, 0xff, 0xff, 0xfe}); err != nil {
						t.Fatal(err)
					}
				}
				cfg := extendedSequenceCfg()
				e := newEngine(nil)
				defer e.shutdown()
				e.state = store
				e.auth.configure(cfg)
				if err := e.initializeState(cfg); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				if signed := e.signPacket("eth0", encodeHello(t)); signed == nil {
					t.Fatal("the engine cannot sign before the wrap, so a refusal after it proves nothing")
				}
				e.auth.sendSeq["eth0"] = ^uint32(0)
				switch failure {
				case "missing-increment":
					e.auth.setBootCount(e.auth.bootCount, nil)
				case "non-increasing":
					e.auth.setBootCount(e.auth.bootCount, func() (uint32, error) { return 1, nil })
				case "exhausted":
					// The real daemon store refuses to increment past uint32's maximum.
				default:
					store.failWith(errors.New(failure))
				}
				// The worker meets the failure between two tries.
				for range 3 {
					if signed := e.signPacket("eth0", encodeHello(t)); signed != nil {
						t.Fatalf("signer emitted %d bytes after a failed durable increment", len(signed))
					}
					synctest.Wait()
				}
				if failure == "exhausted" {
					return
				}
				// The store works again. The two cases that replaced the engine's callback put
				// it back, and the worker's next try saves the count.
				store.failWith(nil)
				if failure == "missing-increment" || failure == "non-increasing" {
					e.auth.setBootCount(e.auth.bootCount, e.bootCounter.next)
				}
				if signed := e.signPacket("eth0", encodeHello(t)); signed != nil {
					t.Fatalf("signer emitted %d bytes before the new boot count was saved", len(signed))
				}
				time.Sleep(bootCountRetryMax)
				synctest.Wait()
				recovered := e.signPacket("eth0", encodeHello(t))
				sequence, ok := packet.Verify(recovered, packet.AuTypeCryptographicESN,
					packet.AuthKey{KeyID: 1, Algorithm: packet.AuthHMACSHA256, Secret: []byte("key")},
					e.auth.srcByIface["eth0"])
				if !ok {
					t.Fatal("signing did not resume after a successful durable increment")
				}
				if sequence != uint64(2)<<32 {
					t.Fatalf("recovered sequence = %x, want 200000000", sequence)
				}
			})
		})
	}
}
