// VALIDATES: spec-daemon-drain-before-stop AC-11, AC-22, AC-25, AC-31, AC-32, Q-6,
// and Q-8 -- OSPF stop drain originates MaxLinkMetric Router-LSAs and Q-8 stub /
// v3 Intra-Area-Prefix / external metrics across OSPFv2 and OSPFv3, keeps them
// across re-origination and reconciliation, leaves the NSSA translator and DR
// Network-referencing Intra-Area-Prefix-LSA untouched, surfaces draining in
// `show ospf`, and on restart kind with restarter enabled prepares a planned GR
// with reason 1 (`in-place`) or 2 (`reboot`) and waits for queued Grace-LSA
// acknowledgements across every edge case (a-h plus control).
// PREVENTS: stop drain dropping MaxLinkMetric or external steering on refresh or
// reconcile, mutating translated Type-5 or DR network prefix metrics, restart
// drain originating MaxLinkMetric or treating unqueued/torn-down Grace-LSAs as
// acknowledged.
package ospf

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/iface"
	ospfiface "github.com/ze-software/ze/internal/plugins/ospf/iface"
	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	ospfneighbor "github.com/ze-software/ze/internal/plugins/ospf/neighbor"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	ospfredistribute "github.com/ze-software/ze/internal/plugins/ospf/redistribute"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	ospfv3packet "github.com/ze-software/ze/internal/plugins/ospf/v3/packet"
	ospfv3types "github.com/ze-software/ze/internal/plugins/ospf/v3/types"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const drainAddressBackendName = "ospf-drain-address-test"

// drainAddressBackend supplies complete IPv4 and IPv6 address inventory for eth0,
// eth1, and lo so drain tests exercise real lsdbTopology() and origination without
// touching real kernel interfaces.
type drainAddressBackend struct{ rfc7474AddressBackend }

func (*drainAddressBackend) GetInterface(name string) (*iface.InterfaceInfo, error) {
	info := iface.InterfaceInfo{Name: name, OsName: name, State: "up", MTU: 1500, AddressesRead: true}
	switch name {
	case "eth0":
		info.Index = 1
		info.Addresses = []iface.AddrInfo{
			{Address: "192.0.2.1", PrefixLength: 24, Family: "ipv4"},
			{Address: "fe80::1", PrefixLength: 64, Family: "ipv6"},
			{Address: "2001:db8:1::1", PrefixLength: 64, Family: "ipv6"},
		}
	case "eth1":
		info.Index = 2
		info.Addresses = []iface.AddrInfo{
			{Address: "198.51.100.1", PrefixLength: 24, Family: "ipv4"},
			{Address: "fe80::2", PrefixLength: 64, Family: "ipv6"},
			{Address: "2001:db8:2::1", PrefixLength: 64, Family: "ipv6"},
		}
	case "lo":
		info.Index = 4
		info.Type = "loopback"
		info.Addresses = []iface.AddrInfo{
			{Address: "10.0.0.1", PrefixLength: 32, Family: "ipv4"},
			{Address: "2001:db8:ff::1", PrefixLength: 128, Family: "ipv6"},
		}
	default:
		return nil, fmt.Errorf("unknown drain test interface %s", name)
	}
	return &info, nil
}

func (b *drainAddressBackend) GetLink(name string) (*iface.InterfaceInfo, error) {
	info, err := b.GetInterface(name)
	if err != nil {
		return nil, err
	}
	info.Addresses = nil
	info.AddressesRead = false
	return info, nil
}

func (b *drainAddressBackend) ListInterfaces() ([]iface.InterfaceInfo, error) {
	var infos []iface.InterfaceInfo
	for _, name := range []string{"eth0", "eth1", "lo"} {
		info, err := b.GetInterface(name)
		if err != nil {
			return nil, err
		}
		infos = append(infos, *info)
	}
	return infos, nil
}

var registerDrainAddressBackend = sync.OnceValue(func() error {
	return iface.RegisterBackend(drainAddressBackendName, func() (iface.Backend, error) {
		return &drainAddressBackend{}, nil
	})
})

func installDrainAddressBackend(t *testing.T) {
	t.Helper()
	if err := registerDrainAddressBackend(); err != nil {
		t.Fatal(err)
	}
	previous := iface.ActiveBackendName()
	if err := iface.LoadBackend(drainAddressBackendName); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := iface.CloseBackend(); err != nil {
			t.Error(err)
		}
		if previous != "" {
			if err := iface.LoadBackend(previous); err != nil {
				t.Error(err)
			}
		}
	})
}

type drainLogBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *drainLogBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *drainLogBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *drainLogBuf) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Reset()
}

func attachDrainLog(e *engine) *drainLogBuf {
	buf := &drainLogBuf{}
	e.log = slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	return buf
}

// driveDrainNeighborFull drives peer on ifName to Full inside e.neighbors with
// optional O-bit (opaqueCapable) in Database Description.
func driveDrainNeighborFull(t *testing.T, e *engine, ifName string, localRID, peerRID types.RouterID, peerAddr netip.Addr, opaqueCapable bool) {
	t.Helper()
	opts := types.OptionE
	if opaqueCapable {
		opts |= types.OptionO
	}
	e.neighbors.ConfigureInterface(ospfneighbor.InterfaceConfig{
		Name:         ifName,
		AreaID:       types.BackboneArea,
		RouterID:     localRID,
		NetworkType:  types.NetworkPointToPoint,
		Options:      opts,
		DeadInterval: 40,
		InterfaceMTU: 1500,
	})
	e.neighbors.Hello(ospfneighbor.HelloInput{
		InterfaceName: ifName,
		AreaID:        types.BackboneArea,
		LocalRouterID: localRID,
		NeighborID:    peerRID,
		Address:       peerAddr,
		Priority:      1,
		TwoWay:        true,
		NetworkType:   types.NetworkPointToPoint,
		DeadInterval:  40,
		InterfaceMTU:  1500,
		Now:           time.Now(),
	})
	if r := e.neighbors.HandleDBDesc(ifName, peerRID, packet.DBDesc{
		InterfaceMTU: 1500,
		Options:      opts,
		Flags:        packet.DDFlagInit | packet.DDFlagMore | packet.DDFlagMaster,
		DDSequence:   11,
	}); r != "" {
		t.Fatalf("ExStart DD on %s: %s", ifName, r)
	}
	snap, ok := e.neighbors.Lookup(ifName, peerRID)
	if !ok {
		t.Fatalf("neighbor %s missing on %s after ExStart", peerRID, ifName)
	}
	seq := snap.DDSequence
	flags := uint8(0)
	if !snap.Master {
		seq++
		flags = packet.DDFlagMaster
	}
	if r := e.neighbors.HandleDBDesc(ifName, peerRID, packet.DBDesc{
		InterfaceMTU: 1500,
		Options:      opts,
		Flags:        flags,
		DDSequence:   seq,
	}); r != "" {
		t.Fatalf("Exchange DD on %s: %s", ifName, r)
	}
	waitFor(t, func() bool {
		s, ok := e.neighbors.Lookup(ifName, peerRID)
		return ok && s.State == neighborStateFull
	})
}

func setupDrainEngine(t *testing.T, v6 bool, grCfg gracefulRestartConfig) (*engine, types.RouterID, *drainLogBuf) {
	t.Helper()
	installDrainAddressBackend(t)
	now := time.Unix(1_000_000, 0)
	var e *engine
	if v6 {
		e = newEngineWithCodecAF(nil, v6Codec{}, afIPv6Unicast)
	} else {
		e = newEngine(nil)
	}
	t.Cleanup(e.shutdown)
	e.state = newFakeGRStore()
	e.gr.now = func() time.Time { return now }
	e.gr.configure(grCfg)
	t.Cleanup(e.gr.stop)

	self := types.RouterID{10, 0, 0, 1}
	e.mu.Lock()
	e.cfg.present = true
	e.cfg.RouterID = self
	e.cfg.DrainOnShutdownSec = 10
	e.cfg.Areas = []areaConfig{{AreaID: types.BackboneArea, AreaType: types.AreaTypeNormal}}
	e.running["eth0"] = interfaceConfig{
		Name:        "eth0",
		AreaID:      types.BackboneArea,
		Enabled:     true,
		NetworkType: types.NetworkPointToPoint,
		Cost:        10,
		HasCost:     true,
	}
	e.mu.Unlock()
	e.lsdb.SetSelfRouterID(self)
	if v6 {
		e.restoreInterfaceIDs(map[string]uint32{"eth0": 1, "eth1": 2})
	}
	logBuf := attachDrainLog(e)
	return e, self, logBuf
}

func decodeV4SelfRouter(t *testing.T, e *engine, self types.RouterID) packet.RouterLSA {
	t.Helper()
	key := types.LSAKey{Type: types.LSTypeRouter, LinkStateID: types.LinkStateID(self), AdvertisingRouter: self}
	lsa, ok := e.lsdb.LookupLSA(types.BackboneArea, key)
	require.True(t, ok, "OSPFv2 self Router-LSA not installed")
	body, err := lsa.DecodeRouter()
	require.NoError(t, err)
	return body
}

func decodeV6SelfRouter(t *testing.T, e *engine, self types.RouterID) ospfv3packet.RouterLSA {
	t.Helper()
	lsa, ok := e.lsdb.LookupLSA(types.BackboneArea, v6RouterKey(self))
	require.True(t, ok, "OSPFv3 self Router-LSA not installed")
	decoded, err := ospfv3packet.DecodeLSA(lsa.RawBytes)
	require.NoError(t, err)
	body, err := decoded.DecodeRouter()
	require.NoError(t, err)
	return body
}

func decodeV6SelfIntraAreaPrefix(t *testing.T, e *engine, self types.RouterID) ospfv3packet.IntraAreaPrefixLSA {
	t.Helper()
	lsa, ok := e.lsdb.LookupLSA(types.BackboneArea, v6IntraAreaPrefixKey(self))
	require.True(t, ok, "OSPFv3 Router-referencing Intra-Area-Prefix-LSA not installed")
	decoded, err := ospfv3packet.DecodeLSA(lsa.RawBytes)
	require.NoError(t, err)
	body, err := decoded.DecodeIntraAreaPrefix()
	require.NoError(t, err)
	return body
}

func TestOSPFDrainRouterLSAMaxLinkMetric(t *testing.T) {
	peer := types.RouterID{10, 0, 0, 2}

	t.Run("wait_zero_no_origination", func(t *testing.T) {
		e, self, _ := setupDrainEngine(t, false, gracefulRestartConfig{})
		// The test pins that a wait=0 drain originates nothing. A NeighborUp would start the
		// engine's maintenance worker, whose self-LSA pass would install a Router-LSA the drain
		// did not originate.
		e.neighbors.SetEventSink(nil)
		driveDrainNeighborFull(t, e, "eth0", self, peer, netip.MustParseAddr("192.0.2.2"), true)

		err := drainOSPF(context.Background(), rpc.DrainInput{Kind: rpc.DrainKindStop}, []*engine{e}, 0)
		require.NoError(t, err)
		assert.False(t, e.draining.Load(), "wait=0 must not enter drain state")
		assert.False(t, e.processSummary().StubRouter.Active, "show ospf stub-router.active must stay false when wait=0")
		_, installed := e.lsdb.LookupLSA(types.BackboneArea, types.LSAKey{
			Type: types.LSTypeRouter, LinkStateID: types.LinkStateID(self), AdvertisingRouter: self,
		})
		assert.False(t, installed, "wait=0 must not originate a Router-LSA")
	})

	t.Run("v2_stop_drain_and_show_ospf", func(t *testing.T) {
		e, self, _ := setupDrainEngine(t, false, gracefulRestartConfig{})
		e.lsdb.SetTimers(ospflsdb.TimerConfig{MinLSInterval: time.Nanosecond})
		// The test pins the Router-LSA the stop drain originates. A NeighborUp would start the
		// engine's maintenance worker, whose self-LSA pass can read draining=false before the
		// drain and, with MinLSInterval at 1ns, replace the 0xffff LSA after it.
		e.neighbors.SetEventSink(nil)
		driveDrainNeighborFull(t, e, "eth0", self, peer, netip.MustParseAddr("192.0.2.2"), true)

		// Control: max-metric router-lsa always (without drain) sets non-stub links to
		// 0xffff and leaves the stub link at its configured cost (RFC 6987 Section 2).
		e.mu.Lock()
		e.cfg.MaxMetric.RouterLSAAlways = true
		e.mu.Unlock()
		e.originateSelfLSAs()
		alwaysBody := decodeV4SelfRouter(t, e, self)
		sawP2P, sawStub := false, false
		for _, l := range alwaysBody.Links {
			if l.Type == packet.RouterLinkTypeP2P {
				sawP2P = true
				assert.Equal(t, ospflsdb.LSInfinity, l.Metric)
			}
			if l.Type == packet.RouterLinkTypeStub {
				sawStub = true
				assert.Equal(t, types.Metric(10), l.Metric, "RFC 6987 always leaves stub cost unchanged")
			}
		}
		require.True(t, sawP2P && sawStub)

		// Clear always so StubRouter.Active proves drain alone drives it.
		e.mu.Lock()
		e.cfg.MaxMetric.RouterLSAAlways = false
		e.mu.Unlock()
		assert.False(t, e.processSummary().StubRouter.Active)

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		err := drainOSPF(ctx, rpc.DrainInput{Kind: rpc.DrainKindStop, Deadline: time.Now().Add(20 * time.Millisecond)}, []*engine{e}, 10)
		require.NoError(t, err)

		assert.True(t, e.draining.Load())
		summary := e.processSummary()
		assert.True(t, summary.StubRouter.Active, "show ospf stub-router.active must be true while draining")
		assert.Equal(t, uint32(10), summary.StubRouter.DrainOnShutdown)

		drainBody := decodeV4SelfRouter(t, e, self)
		require.NotEmpty(t, drainBody.Links)
		for _, l := range drainBody.Links {
			assert.Equal(t, ospflsdb.LSInfinity, l.Metric, "stop drain must set both non-stub and stub link %+v to 0xffff", l)
		}
	})

	t.Run("v3_stop_drain", func(t *testing.T) {
		e, self, _ := setupDrainEngine(t, true, gracefulRestartConfig{})
		e.lsdb.SetTimers(ospflsdb.TimerConfig{MinLSInterval: time.Nanosecond})
		// The test pins the self-LSAs the stop drain originates. A NeighborUp would start the
		// engine's maintenance worker, whose self-LSA pass can read draining=false before the
		// drain and, with MinLSInterval at 1ns, replace the 0xffff LSAs after it.
		e.neighbors.SetEventSink(nil)
		driveDrainNeighborFull(t, e, "eth0", self, peer, netip.MustParseAddr("fe80::2"), true)

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		err := drainOSPF(ctx, rpc.DrainInput{Kind: rpc.DrainKindStop, Deadline: time.Now().Add(20 * time.Millisecond)}, []*engine{e}, 10)
		require.NoError(t, err)

		rBody := decodeV6SelfRouter(t, e, self)
		require.Len(t, rBody.Links, 1)
		assert.Equal(t, uint16(0xffff), rBody.Links[0].Metric)

		iapBody := decodeV6SelfIntraAreaPrefix(t, e, self)
		require.NotEmpty(t, iapBody.Prefixes)
		for _, p := range iapBody.Prefixes {
			assert.Equal(t, uint16(0xffff), p.Field16)
		}
	})
}

func TestOSPFDrainSurvivesReorigination(t *testing.T) {
	peer1 := types.RouterID{10, 0, 0, 2}
	peer2 := types.RouterID{10, 0, 0, 3}

	for _, v6 := range []bool{false, true} {
		name := "v2"
		if v6 {
			name = "v3"
		}
		t.Run(name, func(t *testing.T) {
			e, self, _ := setupDrainEngine(t, v6, gracefulRestartConfig{})
			e.lsdb.SetTimers(ospflsdb.TimerConfig{MinLSInterval: time.Nanosecond})
			// The test pins its own re-origination during drain. A NeighborUp would start the
			// engine's maintenance worker, whose self-LSA pass can read draining=false before
			// activateStopDrain and, with MinLSInterval at 1ns, replace the 0xffff LSAs after it.
			e.neighbors.SetEventSink(nil)
			addr1, addr2 := netip.MustParseAddr("192.0.2.2"), netip.MustParseAddr("198.51.100.2")
			if v6 {
				addr1, addr2 = netip.MustParseAddr("fe80::2"), netip.MustParseAddr("fe80::3")
			}
			driveDrainNeighborFull(t, e, "eth0", self, peer1, addr1, true)

			e.activateStopDrain()

			// Mutate topology during the drain wait (add eth1 + Full neighbor) and re-originate.
			e.mu.Lock()
			e.running["eth1"] = interfaceConfig{
				Name:        "eth1",
				AreaID:      types.BackboneArea,
				Enabled:     true,
				NetworkType: types.NetworkPointToPoint,
				Cost:        15,
				HasCost:     true,
			}
			e.mu.Unlock()
			driveDrainNeighborFull(t, e, "eth1", self, peer2, addr2, true)
			e.originateSelfLSAs()

			if !v6 {
				body := decodeV4SelfRouter(t, e, self)
				require.GreaterOrEqual(t, len(body.Links), 4, "both interfaces must appear after re-origination")
				for _, l := range body.Links {
					assert.Equal(t, ospflsdb.LSInfinity, l.Metric, "re-origination during drain must keep 0xffff on %+v", l)
				}
				return
			}
			rBody := decodeV6SelfRouter(t, e, self)
			require.Len(t, rBody.Links, 2, "both v3 adjacencies must appear after re-origination")
			for _, l := range rBody.Links {
				assert.Equal(t, uint16(0xffff), l.Metric)
			}
			iapBody := decodeV6SelfIntraAreaPrefix(t, e, self)
			require.GreaterOrEqual(t, len(iapBody.Prefixes), 2)
			for _, p := range iapBody.Prefixes {
				assert.Equal(t, uint16(0xffff), p.Field16)
			}
		})
	}
}

func findGraceLSA(lsas []packet.LSA, v6 bool) (packet.LSA, bool) {
	for i := range lsas {
		if v6 {
			if lsas[i].Header.Type == types.LSTypeGraceV6 {
				return lsas[i], true
			}
		} else if lsas[i].OpaqueType() == packet.GraceOpaqueType {
			return lsas[i], true
		}
	}
	return packet.LSA{}, false
}

func TestOSPFDrainRestartKind(t *testing.T) {
	peer := types.RouterID{10, 0, 0, 2}

	// Reason mapping (in-place -> 1, reboot -> 2), ack wait across 2 interfaces to 1
	// neighbor, and NO MaxLinkMetric originated -- for both v2 and v3.
	for _, v6 := range []bool{false, true} {
		for _, tc := range []struct {
			name       string
			cause      rpc.DrainRestartCause
			wantReason uint8
		}{
			{name: "in-place", cause: rpc.DrainRestartInPlace, wantReason: grReasonSoftwareRestart},
			{name: "reboot", cause: rpc.DrainRestartReboot, wantReason: grReasonReload},
		} {
			familyName := "v2"
			if v6 {
				familyName = "v3"
			}
			t.Run(familyName+"_"+tc.name+"_two_ifaces_one_neighbor", func(t *testing.T) {
				e, self, logBuf := setupDrainEngine(t, v6, grTestConfig())
				e.mu.Lock()
				e.running["eth1"] = interfaceConfig{
					Name:        "eth1",
					AreaID:      types.BackboneArea,
					Enabled:     true,
					NetworkType: types.NetworkPointToPoint,
					Cost:        10,
					HasCost:     true,
				}
				e.mu.Unlock()
				addr0, addr1 := netip.MustParseAddr("192.0.2.2"), netip.MustParseAddr("198.51.100.2")
				if v6 {
					addr0, addr1 = netip.MustParseAddr("fe80::2"), netip.MustParseAddr("fe80::2")
				}
				driveDrainNeighborFull(t, e, "eth0", self, peer, addr0, true)
				driveDrainNeighborFull(t, e, "eth1", self, peer, addr1, true)

				done := make(chan error, 1)
				go func() {
					done <- drainOSPF(context.Background(), rpc.DrainInput{
						Kind:         rpc.DrainKindRestart,
						RestartCause: tc.cause,
						Deadline:     time.Now().Add(2 * time.Second),
					}, []*engine{e}, 10)
				}()

				// Wait until both interfaces have their Grace-LSA originated and pending ack.
				var hdr0, hdr1 packet.LSAHeader
				waitFor(t, func() bool {
					g0, ok0 := findGraceLSA(e.lsdb.LinkLSAs("eth0"), v6)
					g1, ok1 := findGraceLSA(e.lsdb.LinkLSAs("eth1"), v6)
					if !ok0 || !ok1 {
						return false
					}
					hdr0, hdr1 = g0.Header, g1.Header
					return e.lsdb.RetransmitPending(ospflsdb.NeighborKey{Interface: "eth0", RouterID: peer}, hdr0.Key()) &&
						e.lsdb.RetransmitPending(ospflsdb.NeighborKey{Interface: "eth1", RouterID: peer}, hdr1.Key())
				})

				// Verify the Grace-LSA reason matches cause on both interfaces.
				for _, ifName := range []string{"eth0", "eth1"} {
					glsa, found := findGraceLSA(e.lsdb.LinkLSAs(ifName), v6)
					require.True(t, found, "expected Grace-LSA on %s", ifName)
					if v6 {
						dec, err := ospfv3packet.DecodeLSA(glsa.RawBytes)
						require.NoError(t, err)
						g, err := dec.DecodeGrace()
						require.NoError(t, err)
						assert.Equal(t, tc.wantReason, g.Reason)
					} else {
						g, err := packet.DecodeGraceLSA(glsa.Body)
						require.NoError(t, err)
						assert.Equal(t, tc.wantReason, g.Reason)
					}
				}

				// Ack only eth0: drain must remain waiting for eth1.
				e.lsdb.ReceiveAck(ospflsdb.AckInput{
					Interface: "eth0", AreaID: types.BackboneArea, RouterID: peer,
					Ack: packet.LSAck{Headers: []packet.LSAHeader{hdr0}},
				})
				select {
				case err := <-done:
					t.Fatalf("drain returned after eth0 ack alone (err=%v); must wait for eth1", err)
				case <-time.After(30 * time.Millisecond):
				}

				// Ack eth1: drain must now complete promptly.
				e.lsdb.ReceiveAck(ospflsdb.AckInput{
					Interface: "eth1", AreaID: types.BackboneArea, RouterID: peer,
					Ack: packet.LSAck{Headers: []packet.LSAHeader{hdr1}},
				})
				select {
				case err := <-done:
					require.NoError(t, err)
				case <-time.After(time.Second):
					t.Fatalf("drain did not complete after both interfaces acknowledged; logs:\n%s", logBuf.String())
				}

				// Restart-kind GR must NOT activate stop drain or originate MaxLinkMetric.
				assert.False(t, e.draining.Load(), "planned GR restart must not set stop-drain state")
				assert.NotContains(t, logBuf.String(), "unacknowledged at deadline")
				assert.NotContains(t, logBuf.String(), logOSPFGraceAdjLost)
			})
		}
	}

	t.Run("deadline_logs_unacknowledged_pair", func(t *testing.T) {
		e, self, logBuf := setupDrainEngine(t, false, grTestConfig())
		driveDrainNeighborFull(t, e, "eth0", self, peer, netip.MustParseAddr("192.0.2.2"), true)

		err := drainOSPF(context.Background(), rpc.DrainInput{
			Kind:         rpc.DrainKindRestart,
			RestartCause: rpc.DrainRestartInPlace,
			Deadline:     time.Now().Add(35 * time.Millisecond),
		}, []*engine{e}, 10)
		require.NoError(t, err)

		logs := logBuf.String()
		assert.Contains(t, logs, "ospf drain: Grace-LSA unacknowledged at deadline")
		assert.Contains(t, logs, "eth0")
		assert.Contains(t, logs, peer.String())
		assert.False(t, e.draining.Load())
	})

	t.Run("teardown_during_wait_logs_adjacency_lost", func(t *testing.T) {
		e, self, logBuf := setupDrainEngine(t, false, grTestConfig())
		driveDrainNeighborFull(t, e, "eth0", self, peer, netip.MustParseAddr("192.0.2.2"), true)

		done := make(chan error, 1)
		go func() {
			done <- drainOSPF(context.Background(), rpc.DrainInput{
				Kind:         rpc.DrainKindRestart,
				RestartCause: rpc.DrainRestartInPlace,
				Deadline:     time.Now().Add(2 * time.Second),
			}, []*engine{e}, 10)
		}()

		waitFor(t, func() bool {
			lsas := e.lsdb.LinkLSAs("eth0")
			return len(lsas) == 1 && e.lsdb.RetransmitPending(ospflsdb.NeighborKey{Interface: "eth0", RouterID: peer}, lsas[0].Header.Key())
		})

		// Tear down the adjacency and link store while drain is waiting.
		e.neighbors.NeighborDown("eth0", peer)
		e.lsdb.ReleaseLink("eth0")

		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(time.Second):
			t.Fatal("drain did not return after adjacency teardown")
		}
		logs := logBuf.String()
		assert.Contains(t, logs, logOSPFGraceAdjLost)
		assert.Contains(t, logs, "eth0")
		assert.Contains(t, logs, peer.String())
	})

	t.Run("helper_only_and_no_gr_run_stop_drain", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			cfg  gracefulRestartConfig
		}{
			{
				name: "helper_only",
				cfg: gracefulRestartConfig{
					present:          true,
					RestartInterval:  120,
					RestarterSupport: grSupportDisabled,
					HelperEnabled:    true,
				},
			},
			{
				name: "no_gr",
				cfg:  gracefulRestartConfig{},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				e, self, _ := setupDrainEngine(t, false, tc.cfg)
				// The test pins the Router-LSA the stop drain originates. A NeighborUp would
				// start the engine's maintenance worker, whose self-LSA pass can read
				// draining=false before the drain and replace the 0xffff LSA after it.
				e.neighbors.SetEventSink(nil)
				driveDrainNeighborFull(t, e, "eth0", self, peer, netip.MustParseAddr("192.0.2.2"), true)

				err := drainOSPF(context.Background(), rpc.DrainInput{
					Kind:         rpc.DrainKindRestart,
					RestartCause: rpc.DrainRestartInPlace,
					Deadline:     time.Now().Add(20 * time.Millisecond),
				}, []*engine{e}, 10)
				require.NoError(t, err)

				assert.True(t, e.draining.Load(), "engine without restarter must run stop drain")
				assert.Empty(t, e.lsdb.LinkLSAs("eth0"), "must originate no Grace-LSA when restarter disabled")
				body := decodeV4SelfRouter(t, e, self)
				require.NotEmpty(t, body.Links)
				for _, l := range body.Links {
					assert.Equal(t, ospflsdb.LSInfinity, l.Metric)
				}
			})
		}
	})
}

func TestOSPFDrainWaitSetFromQueue(t *testing.T) {
	peer := types.RouterID{10, 0, 0, 2}

	t.Run("a_v2_non_opaque_neighbor", func(t *testing.T) {
		e, self, logBuf := setupDrainEngine(t, false, grTestConfig())
		driveDrainNeighborFull(t, e, "eth0", self, peer, netip.MustParseAddr("192.0.2.2"), false)

		results := e.grOriginateGraceLSAs(120, grReasonSoftwareRestart, false)
		pairs := buildGraceWaitSet(e, results)
		assert.Empty(t, pairs, "non-opaque neighbor must not join wait set")
		assert.Contains(t, logBuf.String(), logOSPFGraceNotQueued)
	})

	t.Run("b_retransmit_list_full", func(t *testing.T) {
		origMax := ospflsdb.MaxRetransmitPerNeighbor
		ospflsdb.MaxRetransmitPerNeighbor = 2
		t.Cleanup(func() { ospflsdb.MaxRetransmitPerNeighbor = origMax })

		e, self, logBuf := setupDrainEngine(t, false, grTestConfig())
		driveDrainNeighborFull(t, e, "eth0", self, peer, netip.MustParseAddr("192.0.2.2"), true)

		// Fill peer's retransmit list to MaxRetransmitPerNeighbor (2) via public API.
		for i := range 2 {
			_, _, err := e.lsdb.OriginateExternal(self, [4]byte{203, 0, 113, byte(i)}, [4]byte{255, 255, 255, 255}, types.OptionE, true, 20, [4]byte{}, 0)
			require.NoError(t, err)
		}

		results := e.grOriginateGraceLSAs(120, grReasonSoftwareRestart, false)
		require.Len(t, results, 1)
		require.True(t, results[0].Installed)
		pairs := buildGraceWaitSet(e, results)
		assert.Empty(t, pairs, "neighbor with full retransmit list must not join wait set")
		assert.Contains(t, logBuf.String(), logOSPFGraceNotQueued)
	})

	t.Run("c_v2_unchanged_body_reorigination", func(t *testing.T) {
		e, self, logBuf := setupDrainEngine(t, false, grTestConfig())
		driveDrainNeighborFull(t, e, "eth0", self, peer, netip.MustParseAddr("192.0.2.2"), true)

		first := e.grOriginateGraceLSAs(120, grReasonSoftwareRestart, false)
		require.Len(t, first, 1)
		require.True(t, first[0].Installed)

		second := e.grOriginateGraceLSAs(120, grReasonSoftwareRestart, false)
		require.Len(t, second, 1)
		assert.False(t, second[0].Installed, "unchanged v2 Grace-LSA body must be refused")

		pairs := buildGraceWaitSet(e, second)
		assert.Empty(t, pairs)
		assert.Contains(t, logBuf.String(), logOSPFGraceNotQueued)
	})

	t.Run("d_v3_unchanged_body_reorigination", func(t *testing.T) {
		e, self, logBuf := setupDrainEngine(t, true, grTestConfig())
		driveDrainNeighborFull(t, e, "eth0", self, peer, netip.MustParseAddr("fe80::2"), true)

		first := e.grOriginateGraceLSAs(120, grReasonSoftwareRestart, false)
		require.Len(t, first, 1)
		require.True(t, first[0].Installed)

		second := e.grOriginateGraceLSAs(120, grReasonSoftwareRestart, false)
		require.Len(t, second, 1)
		assert.False(t, second[0].Installed, "unchanged v3 Grace-LSA body must be refused")

		pairs := buildGraceWaitSet(e, second)
		assert.Empty(t, pairs)
		assert.Contains(t, logBuf.String(), logOSPFGraceNotQueued)
	})

	t.Run("e_v3_inside_min_ls_interval", func(t *testing.T) {
		e, self, logBuf := setupDrainEngine(t, true, grTestConfig())
		driveDrainNeighborFull(t, e, "eth0", self, peer, netip.MustParseAddr("fe80::2"), true)

		first := e.grOriginateGraceLSAs(120, grReasonSoftwareRestart, false)
		require.Len(t, first, 1)
		require.True(t, first[0].Installed)

		// Different reason (different body) immediately inside MinLSInterval (5s default).
		second := e.grOriginateGraceLSAs(120, grReasonReload, false)
		require.Len(t, second, 1)
		assert.False(t, second[0].Installed, "v3 Grace-LSA inside MinLSInterval must be refused")

		pairs := buildGraceWaitSet(e, second)
		assert.Empty(t, pairs)
		assert.Contains(t, logBuf.String(), logOSPFGraceNotQueued)
	})

	t.Run("f_stale_grace_queued_older_instance", func(t *testing.T) {
		origMax := ospflsdb.MaxRetransmitPerNeighbor
		t.Cleanup(func() { ospflsdb.MaxRetransmitPerNeighbor = origMax })

		e, self, logBuf := setupDrainEngine(t, false, grTestConfig())
		e.lsdb.SetTimers(ospflsdb.TimerConfig{MinLSInterval: time.Nanosecond})
		driveDrainNeighborFull(t, e, "eth0", self, peer, netip.MustParseAddr("192.0.2.2"), true)

		// First origination queues instance 1 into GraceQueued.
		first := e.grOriginateGraceLSAs(120, grReasonSoftwareRestart, false)
		require.Len(t, first, 1)
		require.True(t, first[0].Installed)
		// Ack instance 1 so it leaves the retransmit list while remaining in GraceQueued.
		e.lsdb.ReceiveAck(ospflsdb.AckInput{
			Interface: "eth0", AreaID: types.BackboneArea, RouterID: peer,
			Ack: packet.LSAck{Headers: []packet.LSAHeader{first[0].Header}},
		})

		// Fill the retransmit list so instance 2 is installed in the LSDB but NOT queued.
		ospflsdb.MaxRetransmitPerNeighbor = 2
		for i := range 2 {
			_, _, err := e.lsdb.OriginateExternal(self, [4]byte{203, 0, 114, byte(i)}, [4]byte{255, 255, 255, 255}, types.OptionE, true, 20, [4]byte{}, 0)
			require.NoError(t, err)
		}
		second := e.grOriginateGraceLSAs(180, grReasonReload, false)
		require.Len(t, second, 1)
		require.True(t, second[0].Installed)
		require.False(t, ospflsdb.SameInstance(first[0].Header, second[0].Header))

		// GraceQueued still holds instance 1, which does NOT match instance 2.
		pairs := buildGraceWaitSet(e, second)
		assert.Empty(t, pairs, "stale GraceQueued header from older instance must not satisfy newer instance")
		assert.Contains(t, logBuf.String(), logOSPFGraceNotQueued)
	})

	t.Run("g_race_ack_before_wait_set_build", func(t *testing.T) {
		e, self, logBuf := setupDrainEngine(t, false, grTestConfig())
		driveDrainNeighborFull(t, e, "eth0", self, peer, netip.MustParseAddr("192.0.2.2"), true)

		results := e.grOriginateGraceLSAs(120, grReasonSoftwareRestart, false)
		require.Len(t, results, 1)
		require.True(t, results[0].Installed)

		// LSAck arrives before buildGraceWaitSet runs.
		e.lsdb.ReceiveAck(ospflsdb.AckInput{
			Interface: "eth0", AreaID: types.BackboneArea, RouterID: peer,
			Ack: packet.LSAck{Headers: []packet.LSAHeader{results[0].Header}},
		})

		pairs := buildGraceWaitSet(e, results)
		require.Len(t, pairs, 1, "pair acked before wait-set build must still join via GraceQueued")
		assert.NotContains(t, logBuf.String(), logOSPFGraceNotQueued)

		acked, lost, timedOut := waitGraceAcks(context.Background(), []engineGraceWait{{eng: e, pairs: pairs}})
		assert.Equal(t, 1, acked)
		assert.Equal(t, 0, lost)
		assert.Equal(t, 0, timedOut)
	})

	t.Run("h_race_teardown_before_wait_set_build", func(t *testing.T) {
		e, self, logBuf := setupDrainEngine(t, false, grTestConfig())
		driveDrainNeighborFull(t, e, "eth0", self, peer, netip.MustParseAddr("192.0.2.2"), true)

		results := e.grOriginateGraceLSAs(120, grReasonSoftwareRestart, false)
		require.Len(t, results, 1)
		require.True(t, results[0].Installed)

		// Interface tears down between flood and buildGraceWaitSet.
		e.neighbors.NeighborDown("eth0", peer)
		e.lsdb.ReleaseLink("eth0")

		pairs := buildGraceWaitSet(e, results)
		require.Len(t, pairs, 1, "pair torn down before wait-set build must still join via snapshot+GraceQueued")

		acked, lost, timedOut := waitGraceAcks(context.Background(), []engineGraceWait{{eng: e, pairs: pairs}})
		assert.Equal(t, 0, acked, "torn-down adjacency must never be counted acknowledged")
		assert.Equal(t, 1, lost)
		assert.Equal(t, 0, timedOut)
		assert.Contains(t, logBuf.String(), logOSPFGraceAdjLost)
	})

	t.Run("control_acked_only_after_leaving_retransmit_while_full", func(t *testing.T) {
		e, self, _ := setupDrainEngine(t, false, grTestConfig())
		driveDrainNeighborFull(t, e, "eth0", self, peer, netip.MustParseAddr("192.0.2.2"), true)

		results := e.grOriginateGraceLSAs(120, grReasonSoftwareRestart, false)
		pairs := buildGraceWaitSet(e, results)
		require.Len(t, pairs, 1)

		// Before ack, waitGraceAcks with a short deadline times out (not yet acked).
		shortCtx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
		defer cancel()
		acked, lost, timedOut := waitGraceAcks(shortCtx, []engineGraceWait{{eng: e, pairs: pairs}})
		assert.Equal(t, 0, acked)
		assert.Equal(t, 0, lost)
		assert.Equal(t, 1, timedOut)

		// After ack while still Full, waitGraceAcks reports acked == 1.
		e.lsdb.ReceiveAck(ospflsdb.AckInput{
			Interface: "eth0", AreaID: types.BackboneArea, RouterID: peer,
			Ack: packet.LSAck{Headers: []packet.LSAHeader{results[0].Header}},
		})
		acked, lost, timedOut = waitGraceAcks(context.Background(), []engineGraceWait{{eng: e, pairs: pairs}})
		assert.Equal(t, 1, acked)
		assert.Equal(t, 0, lost)
		assert.Equal(t, 0, timedOut)
	})
}

func TestGraceLSAKeyMatchesOriginateOpaque(t *testing.T) {
	for _, v6 := range []bool{false, true} {
		name := "v2"
		if v6 {
			name = "v3"
		}
		t.Run(name, func(t *testing.T) {
			e, _, _ := setupDrainEngine(t, v6, grTestConfig())
			results := e.grOriginateGraceLSAs(120, grReasonSoftwareRestart, false)
			require.Len(t, results, 1)
			require.True(t, results[0].Installed)

			lsas := e.lsdb.LinkLSAs("eth0")
			require.Len(t, lsas, 1)
			assert.Equal(t, lsas[0].Header.Key(), results[0].Header.Key())
			assert.True(t, ospflsdb.SameInstance(lsas[0].Header, results[0].Header))
		})
	}
}

func TestOSPFDrainExternalMetric(t *testing.T) {
	installDrainAddressBackend(t)

	// Site 1: OSPFv2 injectExternalLocked (Type 5 & Type 7, type 2 & type 1).
	t.Run("site1_v2_inject_external", func(t *testing.T) {
		eng, rid := newRedistEngine(t, `{"ospf":{"router-id":"10.0.0.1",`+
			`"areas":{"area":{"0.0.0.0":{"area-id":"0.0.0.0"},"0.0.0.5":{"area-id":"0.0.0.5","area-type":"nssa"}}},`+
			`"interfaces":{"interface":{"eth0":{"area":"0.0.0.0"},"eth1":{"area":"0.0.0.5"}}},`+
			`"redistribute":{"connected":{"source":"connected"}}}}`)
		t.Cleanup(eng.shutdown)
		nssa := types.AreaID{0, 0, 0, 5}
		eng.mu.Lock()
		eng.running["eth0"] = interfaceConfig{Name: "eth0", AreaID: types.BackboneArea, Enabled: true}
		eng.running["eth1"] = interfaceConfig{Name: "eth1", AreaID: nssa, Enabled: true}
		eng.mu.Unlock()
		eng.lsdb.SetTimers(ospflsdb.TimerConfig{MinLSInterval: time.Nanosecond})

		pE2 := netip.MustParsePrefix("198.51.100.0/24")
		pE1 := netip.MustParsePrefix("203.0.113.0/24")

		// Before drain: configured metrics preserved.
		require.NoError(t, eng.InjectExternal(pE2, "connected", ospfredistribute.External{Type2: true, Metric: 25, Tag: 42}))
		require.NoError(t, eng.InjectExternal(pE1, "connected", ospfredistribute.External{Type2: false, Metric: 15, Tag: 99}))
		b2, ok := externalBody(t, eng, rid, pE2.String())
		require.True(t, ok)
		assert.Equal(t, uint32(25), b2.Metric)
		assert.True(t, b2.ExternalType2)
		assert.Equal(t, uint32(42), b2.ExternalRouteTag)
		b1, ok := externalBody(t, eng, rid, pE1.String())
		require.True(t, ok)
		assert.Equal(t, uint32(15), b1.Metric)
		assert.False(t, b1.ExternalType2)
		assert.Equal(t, uint32(99), b1.ExternalRouteTag)

		// During drain: Type 5 and Type 7 carry drain metrics, E-bit / tag / FA unchanged.
		eng.draining.Store(true)
		require.NoError(t, eng.InjectExternal(pE2, "connected", ospfredistribute.External{Type2: true, Metric: 25, Tag: 42}))
		require.NoError(t, eng.InjectExternal(pE1, "connected", ospfredistribute.External{Type2: false, Metric: 15, Tag: 99}))

		b2, ok = externalBody(t, eng, rid, pE2.String())
		require.True(t, ok)
		assert.Equal(t, ospfDrainExternalMetricType2, b2.Metric)
		assert.True(t, b2.ExternalType2)
		assert.Equal(t, uint32(42), b2.ExternalRouteTag)
		assert.Equal(t, [4]byte{}, b2.ForwardingAddr)

		b1, ok = externalBody(t, eng, rid, pE1.String())
		require.True(t, ok)
		assert.Equal(t, ospfDrainExternalMetricType1, b1.Metric)
		assert.False(t, b1.ExternalType2)
		assert.Equal(t, uint32(99), b1.ExternalRouteTag)
		assert.Equal(t, [4]byte{}, b1.ForwardingAddr)

		for _, tc := range []struct {
			pfx    netip.Prefix
			type2  bool
			metric uint32
			tag    uint32
		}{
			{pE2, true, ospfDrainExternalMetricType2, 42},
			{pE1, false, ospfDrainExternalMetricType1, 99},
		} {
			t7Key := types.LSAKey{Type: types.LSTypeNSSA, LinkStateID: types.LinkStateID(tc.pfx.Addr().As4()), AdvertisingRouter: rid}
			t7LSA, found := eng.lsdb.LookupLSA(nssa, t7Key)
			require.True(t, found)
			t7Body, err := t7LSA.DecodeExternal()
			require.NoError(t, err)
			assert.Equal(t, tc.metric, t7Body.Metric)
			assert.Equal(t, tc.type2, t7Body.ExternalType2)
			assert.Equal(t, tc.tag, t7Body.ExternalRouteTag)
			assert.Equal(t, ip4Of("198.51.100.1"), t7Body.ForwardingAddr)
		}
	})

	// Site 2: OSPFv3 v6InjectExternal (AS-External 0x4005 & NSSA 0x2007, type 2 & type 1).
	t.Run("site2_v3_inject_external", func(t *testing.T) {
		eng, rid, nssa := v6DualAreaNSSAABR(t, "")
		t.Cleanup(eng.shutdown)

		pE2 := netip.MustParsePrefix("2001:db8:a0::/48")
		pE1 := netip.MustParsePrefix("2001:db8:b0::/48")

		require.NoError(t, eng.InjectExternal(pE2, "connected", ospfredistribute.External{Type2: true, Metric: 30, Tag: 77}))
		require.NoError(t, eng.InjectExternal(pE1, "connected", ospfredistribute.External{Type2: false, Metric: 12, Tag: 88}))

		eng.mu.Lock()
		lsid2 := eng.redistV6[pE2]
		lsid1 := eng.redistV6[pE1]
		eng.mu.Unlock()
		pre2, ok := decodeV6External(t, eng, types.BackboneArea, v6ExternalKey(rid, lsid2))
		require.True(t, ok)
		assert.Equal(t, uint32(30), pre2.Metric)

		eng.draining.Store(true)
		require.NoError(t, eng.InjectExternal(pE2, "connected", ospfredistribute.External{Type2: true, Metric: 30, Tag: 77}))
		require.NoError(t, eng.InjectExternal(pE1, "connected", ospfredistribute.External{Type2: false, Metric: 12, Tag: 88}))

		for _, tc := range []struct {
			lsid   types.LinkStateID
			type2  bool
			metric uint32
			tag    uint32
		}{
			{lsid2, true, ospfDrainExternalMetricType2, 77},
			{lsid1, false, ospfDrainExternalMetricType1, 88},
		} {
			extBody, found := decodeV6External(t, eng, types.BackboneArea, v6ExternalKey(rid, tc.lsid))
			require.True(t, found)
			assert.Equal(t, tc.metric, extBody.Metric)
			assert.Equal(t, tc.type2, extBody.ExternalType2)
			assert.Equal(t, tc.tag, extBody.ExternalRouteTag)

			nssaBody, found := decodeV6External(t, eng, nssa, v6NSSAKey(rid, tc.lsid))
			require.True(t, found)
			assert.Equal(t, tc.metric, nssaBody.Metric)
			assert.Equal(t, tc.type2, nssaBody.ExternalType2)
			assert.Equal(t, tc.tag, nssaBody.ExternalRouteTag)
			assert.True(t, nssaBody.HasForwardingAddr)
		}
	})

	// Site 3: originateDefaultExternal (`default-information originate` + redistributed
	// default, both type 2 & type 1, v2 & v3).
	t.Run("site3_default_external_v2_and_v3", func(t *testing.T) {
		// v2 default-information originate (type 1)
		eng1, rid1 := newRedistEngine(t, `{"ospf":{"router-id":"10.0.0.1","default-information":{"originate":true,"always":true,"metric":"5","metric-type":"type-1"}}}`)
		t.Cleanup(eng1.shutdown)
		eng1.lsdb.SetTimers(ospflsdb.TimerConfig{MinLSInterval: time.Nanosecond})
		eng1.applyDefaultInformation()
		pre, ok := externalBody(t, eng1, rid1, "0.0.0.0/0")
		require.True(t, ok)
		assert.Equal(t, uint32(5), pre.Metric)

		eng1.draining.Store(true)
		eng1.applyDefaultInformation()
		post, ok := externalBody(t, eng1, rid1, "0.0.0.0/0")
		require.True(t, ok)
		assert.Equal(t, ospfDrainExternalMetricType1, post.Metric)
		assert.False(t, post.ExternalType2)

		// v2 redistributed default (type 2, tag 55)
		eng2, rid2 := newRedistEngine(t, `{"ospf":{"router-id":"10.0.0.2","redistribute":{"static":{"source":"static"}}}}`)
		t.Cleanup(eng2.shutdown)
		eng2.lsdb.SetTimers(ospflsdb.TimerConfig{MinLSInterval: time.Nanosecond})
		eng2.draining.Store(true)
		require.NoError(t, eng2.InjectExternal(defaultV4Prefix, "static", ospfredistribute.External{Type2: true, Metric: 10, Tag: 55}))
		rdef, ok := externalBody(t, eng2, rid2, "0.0.0.0/0")
		require.True(t, ok)
		assert.Equal(t, ospfDrainExternalMetricType2, rdef.Metric)
		assert.True(t, rdef.ExternalType2)
		assert.Equal(t, uint32(55), rdef.ExternalRouteTag)

		// v3 default-information originate (type 2)
		eng3, rid3 := newV6RedistEngine(t, `{"ospf":{"router-id":"10.0.0.3","default-information":{"originate":true,"always":true,"metric":"7","metric-type":"type-2"}}}`)
		t.Cleanup(eng3.shutdown)
		eng3.lsdb.SetTimers(ospflsdb.TimerConfig{MinLSInterval: time.Nanosecond})
		eng3.draining.Store(true)
		eng3.applyDefaultInformation()
		eng3.mu.Lock()
		v6DefLSID := eng3.redistV6[defaultV6Prefix]
		eng3.mu.Unlock()
		v6Def, ok := decodeV6External(t, eng3, types.BackboneArea, v6ExternalKey(rid3, v6DefLSID))
		require.True(t, ok)
		assert.Equal(t, ospfDrainExternalMetricType2, v6Def.Metric)
		assert.True(t, v6Def.ExternalType2)
	})

	// Site 4: applyNSSADefaults (both closures v2 & v3, ABR branch AND non-ABR branch
	// with redistributed default).
	t.Run("site4_nssa_defaults_abr_and_non_abr", func(t *testing.T) {
		// ABR branch (v2): type 1 at area default-cost (7) -> 0x7fffff while draining.
		abrV2, ridV2 := newRedistEngine(t, `{"ospf":{"router-id":"10.0.1.1",`+
			`"areas":{"area":{"0.0.0.0":{"area-id":"0.0.0.0"},"0.0.0.5":{"area-id":"0.0.0.5","area-type":"nssa","default-cost":"7"}}},`+
			`"interfaces":{"interface":{"eth0":{"area":"0.0.0.0"},"eth1":{"area":"0.0.0.5"}}}}}`)
		t.Cleanup(abrV2.shutdown)
		nssa5 := types.AreaID{0, 0, 0, 5}
		abrV2.mu.Lock()
		abrV2.running["eth0"] = interfaceConfig{Name: "eth0", AreaID: types.BackboneArea, Enabled: true}
		abrV2.running["eth1"] = interfaceConfig{Name: "eth1", AreaID: nssa5, Enabled: true}
		abrV2.mu.Unlock()
		abrV2.lsdb.SetTimers(ospflsdb.TimerConfig{MinLSInterval: time.Nanosecond})
		abrV2.applyNSSADefaults()
		defKeyV2 := types.LSAKey{Type: types.LSTypeNSSA, LinkStateID: types.LinkStateID{}, AdvertisingRouter: ridV2}
		preLSA, ok := abrV2.lsdb.LookupLSA(nssa5, defKeyV2)
		require.True(t, ok)
		preBody, err := preLSA.DecodeExternal()
		require.NoError(t, err)
		assert.Equal(t, uint32(7), preBody.Metric)

		abrV2.draining.Store(true)
		abrV2.applyNSSADefaults()
		postLSA, ok := abrV2.lsdb.LookupLSA(nssa5, defKeyV2)
		require.True(t, ok)
		postBody, err := postLSA.DecodeExternal()
		require.NoError(t, err)
		assert.Equal(t, ospfDrainExternalMetricType1, postBody.Metric)
		assert.False(t, postBody.ExternalType2)

		// ABR branch (v3): type 1 at area default-cost -> 0x7fffff while draining.
		abrV3, ridV3, nssa6 := v6DualAreaNSSAABR(t, `,"default-cost":"9"`)
		t.Cleanup(abrV3.shutdown)
		abrV3.applyNSSADefaults()
		preV3, ok := decodeV6External(t, abrV3, nssa6, v6NSSAKey(ridV3, v6NSSADefaultLSID))
		require.True(t, ok)
		assert.Equal(t, uint32(9), preV3.Metric)

		abrV3.draining.Store(true)
		abrV3.applyNSSADefaults()
		postV3, ok := decodeV6External(t, abrV3, nssa6, v6NSSAKey(ridV3, v6NSSADefaultLSID))
		require.True(t, ok)
		assert.Equal(t, ospfDrainExternalMetricType1, postV3.Metric)
		assert.False(t, postV3.ExternalType2)

		// Non-ABR branch (v2) with redistributed default: type 2 -> 0xfffffe, type 1 -> 0x7fffff.
		for _, tc := range []struct {
			name   string
			type2  bool
			metric uint32
		}{
			{name: "type2", type2: true, metric: ospfDrainExternalMetricType2},
			{name: "type1", type2: false, metric: ospfDrainExternalMetricType1},
		} {
			t.Run("non_abr_v2_"+tc.name, func(t *testing.T) {
				nonABR, rid := newRedistEngine(t, `{"ospf":{"router-id":"10.0.2.1",`+
					`"areas":{"area":{"0.0.0.5":{"area-id":"0.0.0.5","area-type":"nssa"}}},`+
					`"interfaces":{"interface":{"eth1":{"area":"0.0.0.5"}}},`+
					`"redistribute":{"static":{"source":"static"}}}}`)
				t.Cleanup(nonABR.shutdown)
				nonABR.mu.Lock()
				nonABR.running["eth1"] = interfaceConfig{Name: "eth1", AreaID: nssa5, Enabled: true}
				nonABR.mu.Unlock()
				nonABR.lsdb.SetTimers(ospflsdb.TimerConfig{MinLSInterval: time.Nanosecond})

				nonABR.draining.Store(true)
				require.NoError(t, nonABR.InjectExternal(defaultV4Prefix, "static", ospfredistribute.External{Type2: tc.type2, Metric: 11, Tag: 33}))

				key := types.LSAKey{Type: types.LSTypeNSSA, LinkStateID: types.LinkStateID{}, AdvertisingRouter: rid}
				lsa, found := nonABR.lsdb.LookupLSA(nssa5, key)
				require.True(t, found)
				body, err := lsa.DecodeExternal()
				require.NoError(t, err)
				assert.Equal(t, tc.metric, body.Metric)
				assert.Equal(t, tc.type2, body.ExternalType2)
				assert.Equal(t, uint32(33), body.ExternalRouteTag)
			})
		}

		// Non-ABR branch (v3) with redistributed default (type 2 -> 0xfffffe).
		nonABRV3, ridNonV3 := newV6RedistEngine(t, `{"ospf":{"router-id":"10.0.2.2",`+
			`"areas":{"area":{"0.0.0.6":{"area-id":"0.0.0.6","area-type":"nssa"}}},`+
			`"interfaces":{"interface":{"eth1":{"area":"0.0.0.6"}}},`+
			`"redistribute":{"static":{"source":"static"}}}}`)
		t.Cleanup(nonABRV3.shutdown)
		nonABRV3.mu.Lock()
		nonABRV3.running["eth1"] = interfaceConfig{Name: "eth1", AreaID: nssa6, Enabled: true}
		nonABRV3.mu.Unlock()
		nonABRV3.lsdb.SetTimers(ospflsdb.TimerConfig{MinLSInterval: time.Nanosecond})
		nonABRV3.draining.Store(true)
		require.NoError(t, nonABRV3.InjectExternal(defaultV6Prefix, "static", ospfredistribute.External{Type2: true, Metric: 13, Tag: 66}))
		v3NonABRBody, found := decodeV6External(t, nonABRV3, nssa6, v6NSSAKey(ridNonV3, v6NSSADefaultLSID))
		require.True(t, found)
		assert.Equal(t, ospfDrainExternalMetricType2, v3NonABRBody.Metric)
		assert.True(t, v3NonABRBody.ExternalType2)
		assert.Equal(t, uint32(66), v3NonABRBody.ExternalRouteTag)
	})
}

func TestOSPFDrainTranslatorKeepsMetric(t *testing.T) {
	installDrainAddressBackend(t)
	eng, nssa := nssaTransEngine(t, "10.0.6.9")
	t.Cleanup(eng.shutdown)
	self := ridOf("10.0.6.9")
	asbr := ridOf("10.0.6.2")

	// Peer Type-7 LSAs (one E1 at metric 33, one E2 at metric 44).
	eng.lsdb.OriginateNSSA(nssa, asbr, ip4Of("10.20.0.0"), ip4Of("255.255.0.0"), false, 33, ip4Of("10.5.0.2"), 7, true)
	eng.lsdb.OriginateNSSA(nssa, asbr, ip4Of("10.21.0.0"), ip4Of("255.255.0.0"), true, 44, ip4Of("10.5.0.2"), 8, true)

	// Translate while draining: the NSSA translator must preserve the peer's Type-7 metrics.
	eng.draining.Store(true)
	eng.translateNSSA(transTime)

	b1, ok := externalBody(t, eng, self, "10.20.0.0/16")
	require.True(t, ok)
	assert.Equal(t, uint32(33), b1.Metric, "translator must preserve E1 source metric while draining")
	assert.False(t, b1.ExternalType2)
	assert.Equal(t, uint32(7), b1.ExternalRouteTag)

	b2, ok := externalBody(t, eng, self, "10.21.0.0/16")
	require.True(t, ok)
	assert.Equal(t, uint32(44), b2.Metric, "translator must preserve E2 source metric while draining")
	assert.True(t, b2.ExternalType2)
	assert.Equal(t, uint32(8), b2.ExternalRouteTag)
}

func TestOSPFDrainExternalSurvivesReconcile(t *testing.T) {
	installDrainAddressBackend(t)
	eng, rid := newRedistEngine(t, `{"ospf":{"router-id":"10.0.0.1",`+
		`"areas":{"area":{"0.0.0.0":{"area-id":"0.0.0.0"}}},`+
		`"interfaces":{"interface":{"eth0":{"area":"0.0.0.0"}}},`+
		`"redistribute":{"connected":{"source":"connected"}}}}`)
	t.Cleanup(eng.shutdown)
	eng.mu.Lock()
	eng.running["eth0"] = interfaceConfig{Name: "eth0", AreaID: types.BackboneArea, Enabled: true}
	eng.mu.Unlock()
	eng.lsdb.SetTimers(ospflsdb.TimerConfig{MinLSInterval: time.Nanosecond})

	p1 := netip.MustParsePrefix("198.51.100.0/24")
	p2 := netip.MustParsePrefix("203.0.113.0/24")
	p3 := netip.MustParsePrefix("192.0.2.0/24")

	require.NoError(t, eng.InjectExternal(p1, "connected", ospfredistribute.External{Type2: true, Metric: 20, Tag: 9}))
	require.NoError(t, eng.InjectExternal(p2, "connected", ospfredistribute.External{Type2: false, Metric: 15, Tag: 11}))

	// Enter stop drain: reconcileExternalImports re-originates remembered imports at drain metrics.
	eng.activateStopDrain()

	b1, ok := externalBody(t, eng, rid, p1.String())
	require.True(t, ok)
	assert.Equal(t, ospfDrainExternalMetricType2, b1.Metric)
	assert.Equal(t, uint32(9), b1.ExternalRouteTag)

	b2, ok := externalBody(t, eng, rid, p2.String())
	require.True(t, ok)
	assert.Equal(t, ospfDrainExternalMetricType1, b2.Metric)
	assert.Equal(t, uint32(11), b2.ExternalRouteTag)

	// Remembered import table retains configured metrics (never overwritten with drain values).
	eng.nssaMu.Lock()
	assert.Equal(t, uint32(20), eng.externalImports[p1].ext.Metric)
	assert.Equal(t, uint32(15), eng.externalImports[p2].ext.Metric)
	eng.nssaMu.Unlock()

	// Route injected during the drain wait carries the drain metric, and a subsequent
	// reconcile pass keeps all three at drain metrics.
	require.NoError(t, eng.InjectExternal(p3, "connected", ospfredistribute.External{Type2: true, Metric: 25, Tag: 13}))
	eng.reconcileExternalImports()

	b3, ok := externalBody(t, eng, rid, p3.String())
	require.True(t, ok)
	assert.Equal(t, ospfDrainExternalMetricType2, b3.Metric)
	assert.Equal(t, uint32(13), b3.ExternalRouteTag)

	b1After, ok := externalBody(t, eng, rid, p1.String())
	require.True(t, ok)
	assert.Equal(t, ospfDrainExternalMetricType2, b1After.Metric)
	b2After, ok := externalBody(t, eng, rid, p2.String())
	require.True(t, ok)
	assert.Equal(t, ospfDrainExternalMetricType1, b2After.Metric)
}

func TestOSPFv3DrainIntraAreaPrefixMetric(t *testing.T) {
	e, self, _ := setupDrainEngine(t, true, gracefulRestartConfig{})
	// The test pins v6OriginateSelf's flag-to-metric mapping. A NeighborUp would start the
	// engine's maintenance worker, which re-originates from engine state (draining=false)
	// and, with MinLSInterval at 1ns, could replace the 0xffff LSA before the decode.
	e.neighbors.SetEventSink(nil)
	e.lsdb.SetTimers(ospflsdb.TimerConfig{MinLSInterval: time.Nanosecond})
	area := types.BackboneArea
	peer := types.RouterID{10, 0, 0, 2}

	// Configure eth0 as a broadcast interface where self is elected DR via BackupSeen,
	// and eth1 as a point-to-point interface whose prefix appears in the Router-referencing
	// Intra-Area-Prefix-LSA.
	ifc := ospfiface.New(ospfiface.Config{
		Name:          "eth0",
		AreaID:        area,
		AreaType:      types.AreaTypeNormal,
		RouterID:      self,
		NetworkType:   types.NetworkBroadcast,
		HelloInterval: 10,
		DeadInterval:  40,
		Priority:      10,
		IsV6:          true,
		InterfaceID:   1,
	}, nil, ospfiface.NopMetrics())
	ifc.Start()
	t.Cleanup(ifc.Stop)
	// Priority-0 neighbor declaring BDR triggers BackupSeen and immediately elects self
	// (the only eligible candidate, Priority 10) as DR.
	reason := ifc.ReceiveHello(peer, packet.Hello{
		HelloInterval: 10,
		Options:       types.OptionE,
		Priority:      0,
		DeadInterval:  40,
		BDR:           [4]byte(peer),
		Neighbors:     []types.RouterID{self},
	}, time.Now())
	require.Empty(t, reason)
	require.Equal(t, self, ifc.DR(), "eth0 must elect self as DR")

	e.mu.Lock()
	e.interfaces["eth0"] = ifc
	e.running["eth0"] = interfaceConfig{
		Name:        "eth0",
		AreaID:      area,
		Enabled:     true,
		NetworkType: types.NetworkBroadcast,
		Cost:        10,
		HasCost:     true,
		Priority:    10,
	}
	e.running["eth1"] = interfaceConfig{
		Name:        "eth1",
		AreaID:      area,
		Enabled:     true,
		NetworkType: types.NetworkPointToPoint,
		Cost:        12,
		HasCost:     true,
	}
	e.mu.Unlock()

	driveDrainNeighborFull(t, e, "eth0", self, peer, netip.MustParseAddr("fe80::2"), true)
	driveDrainNeighborFull(t, e, "eth1", self, types.RouterID{10, 0, 0, 3}, netip.MustParseAddr("fe80::3"), true)

	// Install a neighbor Link-LSA on eth0 so the DR Network-referencing Intra-Area-Prefix-LSA
	// carries a real transit-network prefix.
	neighborPrefix, ok := netipToV6Prefix(netip.MustParsePrefix("2001:db8:99::/64"), 0)
	require.True(t, ok)
	neighborLink := v6NeighborLinkLSA(t, peer, 22, netip.MustParseAddr("fe80::2"), []ospfv3packet.Prefix{neighborPrefix})
	require.Empty(t, e.lsdb.ReceiveUpdate(ospflsdb.ReceiveInput{
		Interface: "eth0",
		AreaID:    area,
		RouterID:  peer,
		Src:       netip.MustParseAddr("fe80::2"),
		Update:    packet.LSUpdate{LSAs: []packet.LSA{neighborLink}},
	}))

	// RFC 6987 control (maxMetric=true, maxMetricStub=false): Router-referencing
	// Intra-Area-Prefix-LSA keeps each interface's configured cost (10 on eth0, 12 on eth1).
	e.v6OriginateSelf(self, true, false)
	ctrlIAP := decodeV6SelfIntraAreaPrefix(t, e, self)
	wantCtrl := map[netip.Prefix]uint16{
		netip.MustParsePrefix("2001:db8:1::/64"): 10,
		netip.MustParsePrefix("2001:db8:2::/64"): 12,
	}
	require.Len(t, ctrlIAP.Prefixes, len(wantCtrl))
	for _, p := range ctrlIAP.Prefixes {
		pfx, ok := v6PrefixToNetip(p, afIPv6Unicast)
		require.True(t, ok)
		want, known := wantCtrl[pfx]
		require.True(t, known, "unexpected prefix %s in Router-referencing Intra-Area-Prefix-LSA", pfx)
		assert.Equal(t, want, p.Field16, "maxMetric alone must leave Router-referencing prefix %s metric at configured cost", pfx)
	}

	// Stop drain (maxMetric=true, maxMetricStub=true): Router-referencing Intra-Area-Prefix-LSA
	// prefixes move to 0xffff, while the DR Network-referencing Intra-Area-Prefix-LSA stays untouched.
	e.v6OriginateSelf(self, true, true)
	drainIAP := decodeV6SelfIntraAreaPrefix(t, e, self)
	require.NotEmpty(t, drainIAP.Prefixes)
	for _, p := range drainIAP.Prefixes {
		assert.Equal(t, uint16(0xffff), p.Field16, "stop drain must set Router-referencing Intra-Area-Prefix metric to 0xffff")
	}

	// Find the DR Network-referencing Intra-Area-Prefix-LSA (LSID = eth0 InterfaceID = 1).
	netIAPKey := v6NetworkIntraAreaPrefixKey(self, 1)
	netLSA, found := e.lsdb.LookupLSA(area, netIAPKey)
	require.True(t, found, "DR Network-referencing Intra-Area-Prefix-LSA must be originated")
	decNet, err := ospfv3packet.DecodeLSA(netLSA.RawBytes)
	require.NoError(t, err)
	netIAP, err := decNet.DecodeIntraAreaPrefix()
	require.NoError(t, err)
	assert.Equal(t, ospfv3types.LSTypeNetwork, netIAP.ReferencedLSType)
	require.NotEmpty(t, netIAP.Prefixes)
	for _, p := range netIAP.Prefixes {
		assert.Equal(t, uint16(0), p.Field16, "DR Network-referencing Intra-Area-Prefix metric must stay untouched (0) during drain")
	}
}
