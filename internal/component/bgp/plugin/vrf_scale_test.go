// Design: docs/architecture/bgp/README.md -- single-process multi-VRF BGP scale footprint (Option B2)
// Related: register.go -- BGP plugin registration and multi-VRF config roots
// Related: plan/records/ruling-vrf-single-process-protocols.md -- flat process count and shared caches across VRFs

package plugin_test

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/plugin"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/adj_rib_in"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_irr"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/rib"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/rpki"
	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/iface"
	pluginipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	_ "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/textbuf"
	_ "github.com/ze-software/ze/internal/plugins/irr"
	_ "github.com/ze-software/ze/internal/plugins/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	scaleVRFCount         = 50
	scaleBaseTableID      = uint32(1001)
	scaleSharedPeerIP     = "192.0.2.2"
	scaleSharedLocalIP    = "192.0.2.1"
	scaleInstanceRootBGP  = "network/instance/*/bgp"
	scaleCmdShowRPKI      = "show bgp rpki"
	scaleCmdShowRIB       = "request bgp rib query-routes"
	scaleCmdInjectWire    = "request bgp rib wire-inject"
	scaleRPKIVRPCount     = 64
	scaleRPKIASPACount    = 4
	scaleSharedASSet      = "AS-SHARED"
	scaleSharedIRRPrefix  = "10.0.0.0/24"
	scaleRPCTimeout       = 15 * time.Second
	scalePollTimeout      = 10 * time.Second
	scalePollInterval     = 20 * time.Millisecond
	scaleO1GoroutineBound = 32
)

// scaleVRFName formats the 1-indexed VRF name ("vrf-01" .. "vrf-50").
func scaleVRFName(index int) string {
	var tb textbuf.Buffer
	tb.Str("vrf-")
	if index < 10 {
		tb.Byte('0')
	}
	tb.Int(int64(index))
	return tb.String()
}

// scaleASSetName formats the per-VRF AS-SET name ("AS-VRF-01" .. "AS-VRF-50").
func scaleASSetName(index int) string {
	var tb textbuf.Buffer
	tb.Str("AS-VRF-")
	if index < 10 {
		tb.Byte('0')
	}
	tb.Int(int64(index))
	return tb.String()
}

// scaleVRFPrefix returns a distinct IPv4 /24 prefix per VRF ("10.<index+1>.0.0/24").
func scaleVRFPrefix(index int) string {
	var tb textbuf.Buffer
	tb.Str("10.").Int(int64(index + 1)).Str(".0.0/24")
	return tb.String()
}

// scalePeerName returns a distinct peer label for a VRF ("cust-01" .. "cust-50").
func scalePeerName(index int) string {
	var tb textbuf.Buffer
	tb.Str("cust-")
	if index < 10 {
		tb.Byte('0')
	}
	tb.Int(int64(index))
	return tb.String()
}

// scaleVRFConfigTree builds a full Ze config tree containing count named VRFs,
// each with a BGP block, overlapping peer IP, RPKI action, and IRR AS-SET.
func scaleVRFConfigTree(count int) map[string]any {
	instances := make(map[string]any, count)
	for i := 1; i <= count; i++ {
		vrf := scaleVRFName(i)
		tableID := scaleBaseTableID + uint32(i-1)
		invalidAction := "reject"
		if i%2 == 0 {
			invalidAction = "log-only"
		}
		instances[vrf] = map[string]any{
			"table": strconv.FormatUint(uint64(tableID), 10),
			"bgp": map[string]any{
				"router-id": scaleSharedLocalIP,
				"local-as":  strconv.FormatUint(uint64(65000+i), 10),
				"peer": map[string]any{
					scalePeerName(i): map[string]any{
						"connection": map[string]any{
							"remote": map[string]any{"ip": scaleSharedPeerIP},
						},
						"session": map[string]any{
							"asn": map[string]any{"remote": "65001"},
							"irr": map[string]any{"as-set": scaleASSetName(i)},
						},
						"rpki": map[string]any{
							"action": map[string]any{"invalid": invalidAction},
						},
						"filter": map[string]any{
							"import": map[string]any{
								"filters": []any{"bgp-filter-irr", "bgp-filter-irr:" + scaleSharedASSet},
								"final":   "accept",
							},
						},
					},
				},
			},
		}
	}
	return map[string]any{
		"network": map[string]any{
			"instance": instances,
		},
	}
}

// scaleStateStore backs ze-plugin-engine:state-get and state-put for in-process
// plugin runs during the scale test. Safe for concurrent use.
type scaleStateStore struct {
	mu         sync.Mutex
	values     map[string][]byte
	generation uint32
}

func newScaleStateStore() *scaleStateStore {
	return &scaleStateStore{values: make(map[string][]byte)}
}

func (s *scaleStateStore) seedIRRDataset(t *testing.T, asSet, prefix string) {
	t.Helper()
	in := store.DatasetInput{
		ASSet:       asSet,
		Server:      "whois.radb.net",
		RefreshedAt: time.Unix(1_700_000_000, 0),
		CheckedAt:   time.Unix(1_700_000_600, 0),
		IPv4:        []netip.Prefix{netip.MustParsePrefix(prefix)},
	}
	dataset, err := store.NewDataset(in)
	require.NoError(t, err)
	raw := make([]byte, dataset.EncodedLen())
	dataset.WriteTo(raw, 0)
	digest := store.DatasetDigest(raw)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.generation++
	var genBuf [4]byte
	binary.BigEndian.PutUint32(genBuf[:], s.generation)
	s.values[store.GenerationKey()] = genBuf[:]

	ptr := store.Pointer{
		Server:     dataset.Server(),
		Generation: s.generation,
		Digest:     hex.EncodeToString(digest[:]),
	}
	s.values[ptr.DatasetKey(asSet)] = raw
	encodedPtr, err := store.EncodePointer(ptr)
	require.NoError(t, err)
	s.values[store.PointerKey(asSet)] = encodedPtr
}

func (s *scaleStateStore) get(key string) ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	val, ok := s.values[key]
	if !ok {
		return nil, false
	}
	return slices.Clone(val), true
}

func (s *scaleStateStore) put(key string, data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[key] = slices.Clone(data)
}

func (s *scaleStateStore) keysWithPrefix(prefix string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var keys []string
	for k := range s.values {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

// scalePluginHarness runs one registered in-process plugin's real RunEngine
// over a muxed net.Pipe connection and serves engine-bound RPCs cleanly.
type scalePluginHarness struct {
	conn      *rpc.Conn
	pc        *pluginipc.PluginConn
	store     *scaleStateStore
	cancelSrv context.CancelFunc
	srvDone   chan struct{}
	runDone   chan int
	closed    sync.Once
}

func startScalePlugin(
	t *testing.T,
	pluginName string,
	sections []rpc.ConfigSection,
	state *scaleStateStore,
) *scalePluginHarness {
	t.Helper()

	reg := registry.Lookup(pluginName)
	require.NotNil(t, reg, "plugin %q must be registered", pluginName)
	require.NotNil(t, reg.RunEngine, "plugin %q must expose RunEngine", pluginName)

	engineConn, pluginConn := net.Pipe()
	conn := rpc.NewConn(engineConn, engineConn)
	mux := rpc.NewMuxConn(conn)
	pc := pluginipc.NewMuxPluginConn(mux)

	h := &scalePluginHarness{
		conn:    conn,
		pc:      pc,
		store:   state,
		srvDone: make(chan struct{}),
		runDone: make(chan int, 1),
	}

	go func() {
		h.runDone <- reg.RunEngine(pluginConn)
	}()

	ctx, cancel := context.WithTimeout(t.Context(), scaleRPCTimeout)
	defer cancel()

	// Stage 1: declare-registration.
	req, err := pc.ReadRequest(ctx)
	require.NoError(t, err, "%s stage 1 read", pluginName)
	require.Equal(t, rpc.MethodDeclareRegistration, req.Method)
	var decl rpc.DeclareRegistrationInput
	if len(req.Params) > 0 {
		require.NoError(t, json.Unmarshal(req.Params, &decl))
	}
	protocolVersion, err := rpc.NegotiateProtocolVersion(pluginName, decl.ProtocolVersion)
	require.NoError(t, err)
	require.NoError(t, pc.SendResult(ctx, req.ID, rpc.DeclareRegistrationOutput{
		ProtocolVersion: protocolVersion,
		PluginName:      pluginName,
	}))

	// Stage 2: configure (serving any nested engine calls).
	require.NoError(t, pc.SendConfigureServing(ctx, sections, nil, nil, nil, func(nested *rpc.Request) (bool, error) {
		if nested.Method == "ze-plugin-engine:declare-capabilities" {
			return false, nil
		}
		return true, h.answerEngineRequest(ctx, nested)
	}), "%s stage 2 configure", pluginName)

	// Stage 3: declare-capabilities.
	req, err = pc.ReadRequest(ctx)
	require.NoError(t, err, "%s stage 3 read", pluginName)
	require.Equal(t, "ze-plugin-engine:declare-capabilities", req.Method)
	require.NoError(t, pc.SendOK(ctx, req.ID))

	// Stage 4: share-registry.
	require.NoError(t, pc.SendShareRegistry(ctx, nil), "%s stage 4 share-registry", pluginName)

	// Stage 5: ready (+ optional runtime-ready initializer join).
	for {
		req, err = pc.ReadRequest(ctx)
		require.NoError(t, err, "%s stage 5 read", pluginName)
		if req.Method == "ze-plugin-engine:ready" {
			require.NoError(t, pc.SendOK(ctx, req.ID))
			break
		}
		require.NoError(t, h.answerEngineRequest(ctx, req))
	}

	if decl.StartedHandler {
		require.NoError(t, pc.SendRuntimeReadyServing(ctx, func(nested *rpc.Request) (<-chan error, error) {
			return nil, h.answerEngineRequest(ctx, nested)
		}), "%s stage 5 runtime-ready", pluginName)
	}

	// Start one background reader answering engine-bound RPCs during runtime.
	srvCtx, cancelSrv := context.WithCancel(t.Context())
	h.cancelSrv = cancelSrv
	go func() {
		defer close(h.srvDone)
		for {
			r, readErr := pc.ReadRequest(srvCtx)
			if readErr != nil {
				return
			}
			_ = h.answerEngineRequest(srvCtx, r)
		}
	}()

	// Notify post-startup so plugins using OnAllPluginsReady (such as bgp-rpki)
	// activate their background workers (RTR sessions, validation gates).
	require.NoError(t, pc.SendPostStartup(ctx), "%s post-startup", pluginName)

	t.Cleanup(func() {
		h.stop(t)
	})
	return h
}

func (h *scalePluginHarness) answerEngineRequest(ctx context.Context, req *rpc.Request) error {
	switch req.Method {
	case rpc.MethodStateGet:
		var in rpc.StateInput
		if err := json.Unmarshal(req.Params, &in); err != nil {
			return h.pc.SendError(ctx, req.ID, err.Error())
		}
		if h.store == nil {
			return h.pc.SendResult(ctx, req.ID, rpc.StateOutput{Status: rpc.StateAbsent})
		}
		data, found := h.store.get(in.Key)
		if !found {
			return h.pc.SendResult(ctx, req.ID, rpc.StateOutput{Status: rpc.StateAbsent})
		}
		return h.pc.SendResult(ctx, req.ID, rpc.StateOutput{Status: rpc.StateOK, Data: data})

	case rpc.MethodStatePut:
		var in rpc.StateInput
		if err := json.Unmarshal(req.Params, &in); err != nil {
			return h.pc.SendError(ctx, req.ID, err.Error())
		}
		if h.store != nil {
			h.store.put(in.Key, in.Data)
		}
		return h.pc.SendResult(ctx, req.ID, rpc.StateOutput{Status: rpc.StateOK})

	case rpc.MethodEmitEvent:
		return h.pc.SendResult(ctx, req.ID, rpc.EmitEventOutput{Delivered: 1})

	case rpc.MethodDispatchCommand:
		return h.pc.SendResult(ctx, req.ID, rpc.DispatchCommandOutput{Status: rpc.StatusDone})

	case rpc.MethodDispatchCommandArgs:
		head := append(rpc.AppendAnswerHead(nil, req.ID, "doc", "", nil), '\n')
		if err := h.conn.WriteRawFrame(head); err != nil {
			return err
		}
		item := append(rpc.AppendAnswerItem(nil, req.ID, json.RawMessage(`{}`)), '\n')
		if err := h.conn.WriteRawFrame(item); err != nil {
			return err
		}
		return h.conn.WriteRawFrame(append(rpc.AppendAnswerTerminator(nil, req.ID, 1, 0, ""), '\n'))

	default:
		return h.pc.SendOK(ctx, req.ID)
	}
}

func (h *scalePluginHarness) stop(t *testing.T) {
	t.Helper()
	h.closed.Do(func() {
		byeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = h.pc.SendBye(byeCtx, "scale-test-done")
		cancel()
		if h.cancelSrv != nil {
			h.cancelSrv()
		}
		_ = h.pc.Close()
		<-h.srvDone
		select {
		case code := <-h.runDone:
			assert.Zero(t, code, "plugin RunEngine must exit cleanly after bye")
		case <-time.After(5 * time.Second):
			t.Errorf("plugin RunEngine did not exit within 5s after bye")
		}
	})
}

// scaleMockRTRServer serves one RTR v2 sync snapshot (64 IPv4 VRPs + 4 ASPA
// records) on a loopback TCP listener and counts accepted sessions.
type scaleMockRTRServer struct {
	ln       net.Listener
	accepted atomic.Int64
	stopCh   chan struct{}
	wg       sync.WaitGroup
}

func startScaleMockRTRServer(t *testing.T, vrpCount, aspaCount int) (*scaleMockRTRServer, int) {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	require.True(t, ok)

	srv := &scaleMockRTRServer{
		ln:     ln,
		stopCh: make(chan struct{}),
	}
	payload := buildScaleRTRv2Snapshot(vrpCount, aspaCount)

	srv.wg.Go(func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			srv.accepted.Add(1)
			srv.wg.Go(func() {
				defer func() { _ = conn.Close() }()
				var hdr [8]byte
				if _, readErr := io.ReadFull(conn, hdr[:]); readErr != nil {
					return
				}
				if _, writeErr := conn.Write(payload); writeErr != nil {
					return
				}
				// Keep the RTR session open until test cleanup so the client
				// does not reconnect while assertions run.
				<-srv.stopCh
			})
		}
	})

	t.Cleanup(func() {
		srv.stop()
	})
	return srv, tcpAddr.Port
}

func (s *scaleMockRTRServer) stop() {
	select {
	case <-s.stopCh:
	default:
		close(s.stopCh)
	}
	_ = s.ln.Close()
	s.wg.Wait()
}

// buildScaleRTRv2Snapshot builds one valid RTR v2 response frame sequence:
// Cache Response + vrpCount IPv4 Prefix PDUs + aspaCount ASPA PDUs + End of Data.
func buildScaleRTRv2Snapshot(vrpCount, aspaCount int) []byte {
	const (
		rtrV2          = uint8(2)
		pduCacheResp   = uint8(3)
		pduIPv4Prefix  = uint8(4)
		pduEndOfData   = uint8(7)
		pduASPA        = uint8(11)
		sessionID      = uint16(1)
		serialNumber   = uint32(1)
		refreshSeconds = uint32(3600)
		retrySeconds   = uint32(600)
		expireSeconds  = uint32(7200)
	)

	totalLen := 8 + vrpCount*20 + aspaCount*16 + 24
	buf := make([]byte, 0, totalLen)

	// Cache Response (8 bytes).
	var cacheResp [8]byte
	cacheResp[0] = rtrV2
	cacheResp[1] = pduCacheResp
	binary.BigEndian.PutUint16(cacheResp[2:4], sessionID)
	binary.BigEndian.PutUint32(cacheResp[4:8], 8)
	buf = append(buf, cacheResp[:]...)

	// IPv4 Prefix PDUs (20 bytes each): 10.0.<i>.0/24 maxLen=24 origin=65001.
	for i := range vrpCount {
		var pdu [20]byte
		pdu[0] = rtrV2
		pdu[1] = pduIPv4Prefix
		binary.BigEndian.PutUint32(pdu[4:8], 20)
		pdu[8] = 1  // announce
		pdu[9] = 24 // prefix length
		pdu[10] = 24
		pdu[12] = 10
		pdu[13] = 0
		pdu[14] = byte(i)
		pdu[15] = 0
		binary.BigEndian.PutUint32(pdu[16:20], 65001)
		buf = append(buf, pdu[:]...)
	}

	// ASPA PDUs (16 bytes each: 8 header + 4 customer AS + 4 provider AS).
	for i := range aspaCount {
		var pdu [16]byte
		pdu[0] = rtrV2
		pdu[1] = pduASPA
		pdu[2] = 1 // announce flag
		binary.BigEndian.PutUint32(pdu[4:8], 16)
		binary.BigEndian.PutUint32(pdu[8:12], uint32(65100+i))
		binary.BigEndian.PutUint32(pdu[12:16], uint32(65200+i))
		buf = append(buf, pdu[:]...)
	}

	// End of Data PDU (24 bytes).
	var eod [24]byte
	eod[0] = rtrV2
	eod[1] = pduEndOfData
	binary.BigEndian.PutUint16(eod[2:4], sessionID)
	binary.BigEndian.PutUint32(eod[4:8], 24)
	binary.BigEndian.PutUint32(eod[8:12], serialNumber)
	binary.BigEndian.PutUint32(eod[12:16], refreshSeconds)
	binary.BigEndian.PutUint32(eod[16:20], retrySeconds)
	binary.BigEndian.PutUint32(eod[20:24], expireSeconds)
	buf = append(buf, eod[:]...)
	return buf
}

// scaleIPv4UpdateBody builds a minimal RFC 4271 IPv4 unicast UPDATE body
// carrying ORIGIN=IGP, AS_PATH=[65001] (4-byte), NEXT_HOP=192.0.2.2, and
// NLRI=10.0.0.0/8.
func scaleIPv4UpdateBody() []byte {
	attrs := []byte{
		0x40, 0x01, 0x01, 0x00, // ORIGIN: IGP
		0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xfd, 0xe9, // AS_PATH: [65001] (4-byte)
		0x40, 0x03, 0x04, 192, 0, 2, 2, // NEXT_HOP: 192.0.2.2
	}
	nlri := []byte{8, 10} // 10.0.0.0/8
	body := make([]byte, 0, 4+len(attrs)+len(nlri))
	body = append(body, 0x00, 0x00, byte(len(attrs)>>8), byte(len(attrs)))
	body = append(body, attrs...)
	body = append(body, nlri...)
	return body
}

// scaleIRRRouteFields encodes the filter-update Fields JSON for a peer
// announcing one IPv4 unicast prefix.
func scaleIRRRouteFields(peerName, prefix string) json.RawMessage {
	payload := map[string]any{
		"peer-name": peerName,
		"prefix": map[string][]string{
			"ipv4/unicast": {prefix},
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		panic("BUG: scaleIRRRouteFields marshal failed: " + err.Error())
	}
	return raw
}

// VALIDATES: AC-54 of spec-vrf-4e-2-bgp-vrf-engine and
// plan/records/ruling-vrf-single-process-protocols.md — 50 named VRFs with BGP
// peers stay flat in plugin/process count, share one multi-VRF reactor, share
// one bgp-rib process and its attribute tables, share one bgp-rpki process with one RTR
// session / ROACache / aSPACache, and share one bgp-filter-irr process with one
// compiled dataset cache, one interest key, and O(1) coordinator goroutines.
// PREVENTS: Per-VRF process multiplication, per-VRF RPKI/IRR cache duplication,
// per-VRF interest-key fan-out, and unbounded goroutine growth at 50-VRF scale.
func TestBGP50VRFScaleFootprint(t *testing.T) {
	t.Run("FlatPluginProcessCount", func(t *testing.T) {
		tree1 := scaleVRFConfigTree(1)
		tree50 := scaleVRFConfigTree(scaleVRFCount)

		plugins1, err := registry.ResolveDependencies([]string{"network-instance"}, nil, config.ConfigNeedHolds(tree1))
		require.NoError(t, err)
		plugins50, err := registry.ResolveDependencies([]string{"network-instance"}, nil, config.ConfigNeedHolds(tree50))
		require.NoError(t, err)

		assert.Equal(t, plugins1, plugins50, "plugin/process list must stay identical between 1 VRF and 50 VRFs")
		assert.Contains(t, plugins50, "bgp")
		assert.Contains(t, plugins50, "bgp-rib")
		assert.Contains(t, plugins50, "bgp-rpki")
		assert.Contains(t, plugins50, "bgp-filter-irr")

		entries, err := config.DeclaredRootEntries(nil, tree50, []string{"bgp", scaleInstanceRootBGP})
		require.NoError(t, err)
		namedCount := 0
		for _, entry := range entries {
			if entry.NetworkInstance == "" {
				continue
			}
			namedCount++
			assert.Equal(t, scaleInstanceRootBGP, entry.Root)
			assert.GreaterOrEqual(t, entry.Table, scaleBaseTableID)
			assert.Less(t, entry.Table, scaleBaseTableID+scaleVRFCount)
		}
		assert.Equal(t, scaleVRFCount, namedCount, "all 50 VRF bgp sections must be projected cleanly")
	})

	t.Run("SingleReactor50VRFs", func(t *testing.T) {
		r := reactor.New(&reactor.Config{
			RouterID: 0x0a000001,
			LocalAS:  65000,
		})
		r.KeepGTSMFromKernel()

		beforeGoroutines := runtime.NumGoroutine()
		peerAddr := netip.MustParseAddr(scaleSharedPeerIP)
		localAddr := netip.MustParseAddr(scaleSharedLocalIP)

		for i := 1; i <= scaleVRFCount; i++ {
			vrf := scaleVRFName(i)
			tableID := scaleBaseTableID + uint32(i-1)
			localAS := uint32(65000 + i)
			require.NoError(t, r.ConfigureInstance(vrf, tableID, vrf, nil, &reactor.Config{
				RouterID: uint32(0x0a000000 + i),
				LocalAS:  localAS,
			}))
			require.NoError(t, r.AddPeerInInstance(vrf, &reactor.PeerSettings{
				Name:          scalePeerName(i),
				Address:       peerAddr,
				LocalAddress:  localAddr,
				Port:          179,
				LocalAS:       localAS,
				GlobalLocalAS: localAS,
				PeerAS:        65001,
			}))
		}

		assert.Len(t, r.Peers(), scaleVRFCount, "one multi-VRF reactor must host all 50 overlapping peers")
		for i := 1; i <= scaleVRFCount; i++ {
			vrf := scaleVRFName(i)
			assert.Len(t, r.PeersInInstance(vrf), 1, "VRF %s must hold its own isolated peer", vrf)
		}

		goroutineDelta := runtime.NumGoroutine() - beforeGoroutines
		assert.LessOrEqual(t, goroutineDelta, scaleO1GoroutineBound,
			"configuring 50 VRFs on one Reactor must keep goroutine growth O(1)")

		for i := 1; i <= scaleVRFCount; i++ {
			require.NoError(t, r.RemoveInstance(scaleVRFName(i)))
		}
		assert.Empty(t, r.Peers(), "tearing down all 50 VRFs must leave zero peers")
	})

	t.Run("SingleBGPRIBSharedAttrPool50VRFs", func(t *testing.T) {
		redistevents.RegisterProtocol("bmp")

		sections := make([]rpc.ConfigSection, 0, scaleVRFCount+1)
		sections = append(sections, rpc.ConfigSection{
			Root: "bgp",
			Data: `{"bgp":{"router-id":"192.0.2.1","local-as":65000}}`,
		})
		for i := 1; i <= scaleVRFCount; i++ {
			vrf := scaleVRFName(i)
			tableID := scaleBaseTableID + uint32(i-1)
			sections = append(sections, rpc.ConfigSection{
				Root:            scaleInstanceRootBGP,
				NetworkInstance: vrf,
				Table:           tableID,
				Data:            `{"network":{"instance":{"` + vrf + `":{"bgp":{"router-id":"192.0.2.1","local-as":65000}}}}}`,
			})
		}

		h := startScalePlugin(t, "bgp-rib", sections, nil)

		// The paths that the one process found in its AS path table already.
		pathHits := func() uint64 {
			for _, table := range pool.AllNamedPools() {
				if table.Name() == "as-path" {
					return table.Figures().Hits
				}
			}
			t.Fatal("bgp-rib has no table of AS paths")
			return 0
		}
		dedupBefore := pathHits()
		encodedBody := base64.StdEncoding.EncodeToString(scaleIPv4UpdateBody())

		ctx, cancel := context.WithTimeout(t.Context(), scaleRPCTimeout)
		defer cancel()

		for i := 1; i <= scaleVRFCount; i++ {
			vrf := scaleVRFName(i)
			tableID := scaleBaseTableID + uint32(i-1)
			out, err := h.pc.SendExecuteCommand(ctx, &rpc.ExecuteCommandInput{
				Command:       scaleCmdInjectWire,
				Args:          []string{strconv.FormatUint(uint64(tableID), 10), "bmp", "mon:" + scaleSharedPeerIP, encodedBody},
				Instance:      vrf,
				InstanceTable: tableID,
			})
			require.NoError(t, err, "wire-inject into %s (table %d)", vrf, tableID)
			require.Equal(t, rpc.StatusDone, out.Status, "wire-inject status for %s", vrf)
		}

		// Unconfigured table 1555 must be refused by the single bgp-rib process.
		refused, err := h.pc.SendExecuteCommand(ctx, &rpc.ExecuteCommandInput{
			Command: scaleCmdInjectWire,
			Args:    []string{"1555", "bmp", "mon:" + scaleSharedPeerIP, encodedBody},
		})
		if err != nil {
			assert.Contains(t, err.Error(), "no RIB configured for table-id 1555",
				"unconfigured table 1555 refusal must explain the missing RIB")
		} else {
			assert.Equal(t, rpc.StatusError, refused.Status, "unconfigured table 1555 must be refused")
		}

		assert.GreaterOrEqual(t, pathHits()-dedupBefore, uint64(scaleVRFCount-1),
			"all 50 VRFs inside one bgp-rib process must share each AS_PATH through one table")

		for _, idx := range []int{1, scaleVRFCount} {
			vrf := scaleVRFName(idx)
			tableID := scaleBaseTableID + uint32(idx-1)
			out, cmdErr := h.pc.SendExecuteCommand(ctx, &rpc.ExecuteCommandInput{
				Command:       scaleCmdShowRIB,
				Instance:      vrf,
				InstanceTable: tableID,
			})
			require.NoError(t, cmdErr)
			assert.Equal(t, rpc.StatusDone, out.Status, "show rib in %s must succeed", vrf)
		}

		h.stop(t)
	})

	t.Run("SingleBGPRPKISharedCache50VRFs", func(t *testing.T) {
		mockRTR, rtrPort := startScaleMockRTRServer(t, scaleRPKIVRPCount, scaleRPKIASPACount)
		beforeGoroutines := runtime.NumGoroutine()

		sections := make([]rpc.ConfigSection, 0, scaleVRFCount+1)
		sections = append(sections, rpc.ConfigSection{
			Root: "bgp",
			Data: `{"bgp":{"rpki":{` +
				`"cache-server":{"127.0.0.1":{"port":"` + strconv.Itoa(rtrPort) + `","source-address":"auto","trusted-network":"true"}},` +
				`"action":{"invalid":"accept","not-found":"accept"},` +
				`"aspa":{"validation":"true","action":{"invalid":"reject","unknown":"accept"}}` +
				`}}}`,
		})
		for i := 1; i <= scaleVRFCount; i++ {
			vrf := scaleVRFName(i)
			tableID := scaleBaseTableID + uint32(i-1)
			action := "reject"
			if i%2 == 0 {
				action = "log-only"
			}
			sections = append(sections, rpc.ConfigSection{
				Root:            scaleInstanceRootBGP,
				NetworkInstance: vrf,
				Table:           tableID,
				Data: `{"network":{"instance":{"` + vrf + `":{"bgp":{"peer":{"` + scalePeerName(i) + `":{` +
					`"connection":{"remote":{"ip":"` + scaleSharedPeerIP + `"}},` +
					`"rpki":{"action":{"invalid":"` + action + `"}}` +
					`}}}}}}}`,
			})
		}

		h := startScalePlugin(t, "bgp-rpki", sections, nil)

		type rpkiStatusDoc struct {
			VRPCountIPv4 int `json:"vrp-count-ipv4"`
			ASPARecords  int `json:"aspa-records"`
			PeerActions  []struct {
				Peer    string `json:"peer"`
				Invalid struct {
					Action string `json:"action"`
				} `json:"invalid"`
			} `json:"peer-actions"`
		}

		queryStatus := func(vrf string, tableID uint32) (rpkiStatusDoc, error) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			out, err := h.pc.SendExecuteCommand(ctx, &rpc.ExecuteCommandInput{
				Command:       scaleCmdShowRPKI,
				Pipe:          []rpc.PipeOperation{{Name: "status"}},
				Instance:      vrf,
				InstanceTable: tableID,
			})
			if err != nil {
				return rpkiStatusDoc{}, err
			}
			if out.Status != rpc.StatusDone {
				return rpkiStatusDoc{}, errors.New("status returned " + out.Status)
			}
			var doc rpkiStatusDoc
			if err := json.Unmarshal(out.Data, &doc); err != nil {
				return rpkiStatusDoc{}, err
			}
			return doc, nil
		}

		require.Eventually(t, func() bool {
			doc, err := queryStatus(scaleVRFName(1), scaleBaseTableID)
			return err == nil && doc.VRPCountIPv4 == scaleRPKIVRPCount && doc.ASPARecords == scaleRPKIASPACount
		}, scalePollTimeout, scalePollInterval, "single bgp-rpki process must sync all 64 VRPs and 4 ASPA records")

		for _, tc := range []struct {
			index      int
			wantAction string
		}{
			{index: 1, wantAction: "reject"},
			{index: 25, wantAction: "reject"},
			{index: 50, wantAction: "log-only"},
		} {
			vrf := scaleVRFName(tc.index)
			tableID := scaleBaseTableID + uint32(tc.index-1)
			doc, err := queryStatus(vrf, tableID)
			require.NoError(t, err, "query RPKI status in %s", vrf)
			assert.Equal(t, scaleRPKIVRPCount, doc.VRPCountIPv4, "shared VRP count in %s", vrf)
			assert.Equal(t, scaleRPKIASPACount, doc.ASPARecords, "shared ASPA count in %s", vrf)
			require.Len(t, doc.PeerActions, 1, "peer-actions in %s", vrf)
			assert.Equal(t, scaleSharedPeerIP, doc.PeerActions[0].Peer)
			assert.Equal(t, tc.wantAction, doc.PeerActions[0].Invalid.Action)
		}

		assert.Equal(t, int64(1), mockRTR.accepted.Load(),
			"50 VRFs must share ONE RTR session / ROACache / aSPACache (flat cache count = 1)")

		goroutineDelta := runtime.NumGoroutine() - beforeGoroutines
		assert.LessOrEqual(t, goroutineDelta, scaleO1GoroutineBound,
			"bgp-rpki goroutine count must stay O(1) across 50 VRFs, not scale 50x")

		h.stop(t)
	})

	t.Run("SingleBGPFilterIRRSharedDatasets50VRFs", func(t *testing.T) {
		state := newScaleStateStore()
		state.seedIRRDataset(t, scaleSharedASSet, scaleSharedIRRPrefix)
		wantSets := make([]string, 0, scaleVRFCount+1)
		wantSets = append(wantSets, scaleSharedASSet)
		for i := 1; i <= scaleVRFCount; i++ {
			asSet := scaleASSetName(i)
			state.seedIRRDataset(t, asSet, scaleVRFPrefix(i))
			wantSets = append(wantSets, asSet)
		}
		slices.Sort(wantSets)

		sections := make([]rpc.ConfigSection, 0, scaleVRFCount+1)
		sections = append(sections, rpc.ConfigSection{
			Root: "bgp",
			Data: `{"bgp":{}}`,
		})
		for i := 1; i <= scaleVRFCount; i++ {
			vrf := scaleVRFName(i)
			tableID := scaleBaseTableID + uint32(i-1)
			payload := map[string]any{
				"network": map[string]any{
					"instance": map[string]any{
						vrf: map[string]any{
							"bgp": map[string]any{
								"peer": map[string]any{
									scalePeerName(i): map[string]any{
										"connection": map[string]any{"remote": map[string]any{"ip": scaleSharedPeerIP}},
										"session": map[string]any{
											"asn": map[string]any{"remote": "65001"},
											"irr": map[string]any{"as-set": scaleASSetName(i)},
										},
										"filter": map[string]any{
											"import": map[string]any{
												"filters": []any{"bgp-filter-irr", "bgp-filter-irr:" + scaleSharedASSet},
												"final":   "accept",
											},
										},
									},
								},
							},
						},
					},
				},
			}
			raw, err := json.Marshal(payload)
			require.NoError(t, err)
			sections = append(sections, rpc.ConfigSection{
				Root:            scaleInstanceRootBGP,
				NetworkInstance: vrf,
				Table:           tableID,
				Data:            string(raw),
			})
		}

		beforeGoroutines := runtime.NumGoroutine()
		h := startScalePlugin(t, "bgp-filter-irr", sections, state)

		interestKey := zefs.KeyIRRInterest.Key("bgp-filter-irr")
		require.Eventually(t, func() bool {
			_, found := state.get(interestKey)
			return found
		}, scalePollTimeout, scalePollInterval, "bgp-filter-irr must publish its single shared interest key")

		interestKeys := state.keysWithPrefix("meta/irr-interest/")
		assert.Equal(t, []string{interestKey}, interestKeys,
			"50 VRFs must share ONE meta/irr-interest/bgp-filter-irr key")

		rawInterest, found := state.get(interestKey)
		require.True(t, found)
		decodedInterest, err := store.DecodeInterest(rawInterest)
		require.NoError(t, err)
		assert.Equal(t, wantSets, decodedInterest.ASSets,
			"the single interest key must contain the exact sorted union of AS-SHARED + 50 per-VRF AS-SETs")

		ctx, cancel := context.WithTimeout(t.Context(), scaleRPCTimeout)
		defer cancel()

		checkFilter := func(vrf, peerName, filterName, prefix string, want rpc.FilterAction) {
			t.Helper()
			out, filterErr := h.pc.SendFilterUpdate(ctx, &rpc.FilterUpdateInput{
				NetworkInstance: vrf,
				Filter:          filterName,
				Direction:       "import",
				Peer:            scaleSharedPeerIP,
				PeerAS:          65001,
				Fields:          scaleIRRRouteFields(peerName, prefix),
			})
			require.NoError(t, filterErr, "filter-update %s/%s prefix %s", vrf, filterName, prefix)
			assert.Equal(t, want, out.Action, "filter verdict for %s/%s prefix %s", vrf, filterName, prefix)
		}

		// Verify strict per-VRF isolation on overlapping peer 192.0.2.2 + shared AS-SHARED dataset.
		checkFilter(scaleVRFName(1), scalePeerName(1), "default", scaleVRFPrefix(1), rpc.FilterAccept)
		checkFilter(scaleVRFName(1), scalePeerName(1), "default", scaleVRFPrefix(scaleVRFCount), rpc.FilterReject)
		checkFilter(scaleVRFName(1), scalePeerName(1), scaleSharedASSet, scaleSharedIRRPrefix, rpc.FilterAccept)

		checkFilter(scaleVRFName(scaleVRFCount), scalePeerName(scaleVRFCount), "default", scaleVRFPrefix(scaleVRFCount), rpc.FilterAccept)
		checkFilter(scaleVRFName(scaleVRFCount), scalePeerName(scaleVRFCount), "default", scaleVRFPrefix(1), rpc.FilterReject)
		checkFilter(scaleVRFName(scaleVRFCount), scalePeerName(scaleVRFCount), scaleSharedASSet, scaleSharedIRRPrefix, rpc.FilterAccept)

		goroutineDelta := runtime.NumGoroutine() - beforeGoroutines
		assert.LessOrEqual(t, goroutineDelta, scaleO1GoroutineBound,
			"bgp-filter-irr coordinator goroutines must stay O(1) across 50 VRFs, not scale 50x")

		h.stop(t)
	})
}
