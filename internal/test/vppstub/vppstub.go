// Design: docs/functional-tests.md -- the GoVPP socket stub used by VPP tests.
// Related: cmd_vpp_stub_interfaces.go -- acknowledged interface state readback.
// Related: cmd_vpp_stub_acl.go -- acknowledged ACL state readback.
// Related: cmd_vpp_stub_srv6.go -- acknowledged SRv6 policy, steering, and IP table state readback.
// Related: cmd_vpp_stub_inject.go -- fault injection (no-reply and refuse).
// Related: vppstub_modules.go -- the answers about loaded plugins, crypto engines and drivers.
// Related: cmd_vpp_stub_stats_linux.go -- VPP v2 memfd stats segment server.

package vppstub

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"go.fd.io/govpp/api"
	_ "go.fd.io/govpp/binapi/acl"
	_ "go.fd.io/govpp/binapi/bond"
	_ "go.fd.io/govpp/binapi/classify"
	_ "go.fd.io/govpp/binapi/fib"
	"go.fd.io/govpp/binapi/fib_types"
	_ "go.fd.io/govpp/binapi/gre"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"
	_ "go.fd.io/govpp/binapi/ip_neighbor"
	_ "go.fd.io/govpp/binapi/ipip"
	_ "go.fd.io/govpp/binapi/ipsec"
	_ "go.fd.io/govpp/binapi/l2"
	_ "go.fd.io/govpp/binapi/lacp"
	_ "go.fd.io/govpp/binapi/lcp"
	_ "go.fd.io/govpp/binapi/memclnt"
	_ "go.fd.io/govpp/binapi/mpls"
	_ "go.fd.io/govpp/binapi/nat44_ed"
	_ "go.fd.io/govpp/binapi/pipe"
	_ "go.fd.io/govpp/binapi/policer"
	_ "go.fd.io/govpp/binapi/qos"
	_ "go.fd.io/govpp/binapi/span"
	_ "go.fd.io/govpp/binapi/sr"
	_ "go.fd.io/govpp/binapi/urpf"
	_ "go.fd.io/govpp/binapi/vlib"
	_ "go.fd.io/govpp/binapi/vrrp"
	_ "go.fd.io/govpp/binapi/vxlan"
	_ "go.fd.io/govpp/binapi/wireguard"

	_ "github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/feature"
	_ "github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/pppoe"
	"github.com/ze-software/ze/internal/core/cliio"
	"github.com/ze-software/ze/internal/core/textbuf"
	_ "github.com/ze-software/ze/internal/plugins/iface/vpp/binapi/ip6_dad"
)

const (
	sockCreateMessageID       = 15
	negotiatedIDBase          = 100
	maxVPPFrameSize           = 16 << 20
	vppStubFieldClientIndex   = "client_index"
	vppStubFieldSwIfIndex     = "sw_if_index"
	vppStubFieldEnable        = "enable"
	vppStubFieldPID           = "pid"
	vppStubFieldIsAdd         = "is_add"
	vppStubFieldSpdID         = "spd_id"
	vppStubFieldSessionID     = "session_id"
	vppStubFieldVrID          = "vr_id"
	vppStubFieldCount         = "count"
	vppStubFieldIsIP6         = "is_ip6"
	vppStubFieldIsIPv6        = "is_ipv6"
	vppStubFieldVrfID         = "vrf_id"
	vppStubFieldVNI           = "vni"
	vppStubFieldHasPrivateKey = "has_private_key"
	vppStubFieldHasPublicKey  = "has_public_key"
	vppStubFieldGenerateKey   = "generate_key"
	vppStubFieldPeerIndex     = "peer_index"
	vppStubFieldHostIfName    = "host_if_name"
	vppStubFieldPolicerIndex  = "policer_index"
	vppStubFieldID            = "id"
	vppStubFieldFlags         = "flags"
	vppStubFieldMTU           = "mtu"
	vppStubFieldBdID          = "bd_id"
	vppStubFieldPreference    = "preference"
	vppStubFieldType          = "type"
	vppStubFieldName          = "name"
	vppStubFieldTag           = "tag"
	vppStubFieldReplySuffix   = "_reply"
	vppStubErrPrefix          = "vpp stub: "
	vppStubReqFlagsErr        = "--socket and --log are required"

	vppStubStatsInjectPrefix = "stats:"
	vppStubStatsInjectFail   = ":fail:while="

	vppStubStatsGroupInterfaces  = "interfaces"
	vppStubStatsGroupNodes       = "nodes"
	vppStubStatsGroupSystem      = "system"
	vppStubStatsGroupErrors      = "errors"
	vppStubStatsGroupBufferPools = "buffer-pools"
	vppStubStatsGroupMemory      = "memory"
	vppStubStatsGroupWorkers     = "workers"
)

// vppStubStatsFaults maps a canonical VPP telemetry stat group name to the
// trigger file path that injects a failure into that group's statseg entries.
type vppStubStatsFaults map[string]string

// vppStubStatsConfig holds optional VPP v2 statseg server settings.
type vppStubStatsConfig struct {
	socketPath      string
	perNodeCounters bool
	errorBumpFile   string
	// trafficFile holds how many octets eth0 received on top of those it starts with.
	trafficFile string
	faults      vppStubStatsFaults
}

func isKnownVPPStubStatsGroup(group string) bool {
	switch group {
	case vppStubStatsGroupInterfaces,
		vppStubStatsGroupNodes,
		vppStubStatsGroupSystem,
		vppStubStatsGroupErrors,
		vppStubStatsGroupBufferPools,
		vppStubStatsGroupMemory,
		vppStubStatsGroupWorkers:
		return true
	default:
		return false
	}
}

func (faults vppStubStatsFaults) add(value string) error {
	rest, ok := strings.CutPrefix(value, vppStubStatsInjectPrefix)
	if !ok {
		return fmt.Errorf("want %s<group>%s<path>", vppStubStatsInjectPrefix, vppStubStatsInjectFail)
	}
	group, path, found := strings.Cut(rest, vppStubStatsInjectFail)
	if !found {
		return fmt.Errorf("want %s<group>%s<path>", vppStubStatsInjectPrefix, vppStubStatsInjectFail)
	}
	if !isKnownVPPStubStatsGroup(group) {
		return fmt.Errorf("unknown stats group %q in --inject %s", group, value)
	}
	if path == "" {
		return fmt.Errorf("want %s<group>%s<path>, and the path is empty", vppStubStatsInjectPrefix, vppStubStatsInjectFail)
	}
	if _, twice := faults[group]; twice {
		return fmt.Errorf("stats group %s is named twice", group)
	}
	faults[group] = path
	return nil
}

func (cfg *vppStubStatsConfig) validate() error {
	if cfg.socketPath == "" {
		if len(cfg.faults) > 0 {
			return errors.New("--inject stats:<group>:fail requires --stats-socket")
		}
		if cfg.perNodeCounters {
			return errors.New("--stats-per-node-counters requires --stats-socket")
		}
		if cfg.errorBumpFile != "" {
			return errors.New("--stats-error-bump-file requires --stats-socket")
		}
		if cfg.trafficFile != "" {
			return errors.New("--stats-traffic-file requires --stats-socket")
		}
		return nil
	}
	if _, hasNodesFault := cfg.faults[vppStubStatsGroupNodes]; hasNodesFault {
		if !cfg.perNodeCounters {
			return errors.New("--inject stats:nodes:fail requires --stats-per-node-counters")
		}
	}
	return nil
}

func writeVPPStubStderr(prefix, msg string) {
	var tb textbuf.Buffer
	tb.Str(prefix).Str(msg).Byte('\n')
	_, _ = os.Stderr.Write(tb.Bytes()) //nolint:errcheck // best-effort diagnostic stderr output
}

// messageSockclntCreate is the VPP binapi message that opens a socket client
// session, and the one message whose id is fixed rather than negotiated.
const messageSockclntCreate = "sockclnt_create"

var errVPPStubUnhandled = errors.New("vpp stub: message has no explicit handler")

type vppStubMessage struct {
	crc       string
	kind      api.MessageType
	id        uint16
	prototype api.Message
}

type vppStubState struct {
	messages        map[string]vppStubMessage
	names           map[uint16]string
	log             io.WriteCloser
	verbose         bool
	strict          bool
	mu              sync.Mutex
	sockclntCreates atomic.Int64
	unhandled       []string
	interfaces      vppStubInterfaceTable
	// acls holds the ACLs and per-interface bindings clients installed.
	acls vppStubACLTable
	// labels holds the MPLS routes and MPLS interfaces clients added.
	labels vppStubLabelTable
	// srv6 holds SRv6 policies, steering entries, and IP tables for readback.
	srv6 vppStubSRv6Table
	// routes holds IP routes, FIB sources, and IP neighbors for readback.
	routes vppStubRouteTable
	// tunnels holds GRE, VXLAN, WireGuard, SPAN, LCP, and vlib state.
	tunnels vppStubTunnelTable
	// traffic holds policers, classify tables/sessions, and feature arcs.
	traffic vppStubTrafficTable
	// nat44 holds NAT44-ED plugin, pool, interface, and mapping state.
	nat44 vppStubNAT44Table
	// protocols holds Bond, L2, QoS, uRPF, IPsec, PPPoE, and VRRP state.
	protocols vppStubProtocolTable
	// events, dadEvents, and vrrpEvents track async event subscribers.
	events     vppStubEventHub
	dadEvents  vppStubEventHub
	vrrpEvents vppStubEventHub
	// silent names the requests a test intercepts (--inject).
	silent vppStubSilence
	// modules is what the stub reports as loaded on its command line.
	modules loadedModules
}

func (state *vppStubState) recordUnhandled(name string) {
	state.mu.Lock()
	defer state.mu.Unlock()
	if !slices.Contains(state.unhandled, name) {
		state.unhandled = append(state.unhandled, name)
	}
}

func (state *vppStubState) strictError() error {
	if !state.strict {
		return nil
	}
	state.mu.Lock()
	unhandled := slices.Clone(state.unhandled)
	state.mu.Unlock()
	if len(unhandled) == 0 {
		return nil
	}
	return fmt.Errorf("vpp stub --strict: %d unhandled request(s): %s", len(unhandled), strings.Join(unhandled, ", "))
}

func (state *vppStubState) clearDeletedInterface(swIfIndex interface_types.InterfaceIndex) {
	if swIfIndex == 0 {
		return
	}
	state.acls.clearInterface(swIfIndex)
	state.labels.clearInterface(swIfIndex)
	state.tunnels.clearInterface(swIfIndex)
	state.traffic.clearInterface(swIfIndex)
	state.nat44.clearInterface(swIfIndex)
	state.protocols.clearInterface(swIfIndex)
}

// RunCLI executes the `le test vpp stub` CLI entrypoint and returns its exit
// code.
func RunCLI(args []string) int {
	flags := flag.NewFlagSet("le test vpp stub", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	socketPath := flags.String("socket", "", "Unix socket path")
	logPath := flags.String("log", "", "JSONL log path")
	deadlineSeconds := flags.Float64("deadline", 30, "maximum lifetime in seconds")
	verbose := flags.Bool("verbose", false, "log requests to stderr")
	flags.BoolVar(verbose, "v", false, "log requests to stderr")
	strict := flags.Bool("strict", false, "fail nonzero on exit if any request hits the unhandled fallback")
	statsSocket := flags.String("stats-socket", "", "optional Unix SOCK_SEQPACKET path serving VPP v2 memfd statseg")
	statsPerNode := flags.Bool("stats-per-node-counters", false, "populate /sys/node/ counters in the statseg")
	statsErrorBump := flags.String("stats-error-bump-file", "", "optional file path whose presence/integer contents advance /err/ counters")
	statsTraffic := flags.String("stats-traffic-file", "", "optional file path whose integer contents are octets that eth0 received on top of those it starts with")
	silent := make(vppStubSilence)
	statsFaults := make(vppStubStatsFaults)
	flags.Func("inject", "a fault, <message>:no-reply|refuse|refuse-once|retval=<i32>:after=<uint>:while=<path> or stats:<group>:fail:while=<path> (repeatable)", func(value string) error {
		if strings.HasPrefix(value, vppStubStatsInjectPrefix) {
			return statsFaults.add(value)
		}
		return silent.add(value)
	})
	var lateIfaces []vppStubLateIface
	flags.Func("late-iface", "reveal an interface on sw_interface_dump once trigger file exists: <name>:when=<path> (repeatable)", func(value string) error {
		spec, err := parseVPPStubLateIface(value)
		if err != nil {
			return err
		}
		lateIfaces = append(lateIfaces, spec)
		return nil
	})
	var noCarriers []vppStubNoCarrier
	flags.Func("no-carrier", "take the link of <port> away while <path> exists: <port>:while=<path> (repeatable)", func(value string) error {
		spec, err := parseVPPStubNoCarrier(value)
		if err != nil {
			return err
		}
		noCarriers = append(noCarriers, spec)
		return nil
	})
	var modules Modules
	modules.registerFlags(flags)
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *socketPath == "" {
		writeVPPStubStderr(vppStubErrPrefix, vppStubReqFlagsErr)
		return 2
	}
	if *logPath == "" {
		writeVPPStubStderr(vppStubErrPrefix, vppStubReqFlagsErr)
		return 2
	}
	if flags.NArg() != 0 {
		writeVPPStubStderr(vppStubErrPrefix, vppStubReqFlagsErr)
		return 2
	}
	statsCfg := vppStubStatsConfig{
		socketPath:      *statsSocket,
		perNodeCounters: *statsPerNode,
		errorBumpFile:   *statsErrorBump,
		trafficFile:     *statsTraffic,
		faults:          statsFaults,
	}
	if err := statsCfg.validate(); err != nil {
		writeVPPStubStderr(vppStubErrPrefix, err.Error())
		return 2
	}
	if err := runVPPStubWithInterfaces(*socketPath, *logPath, time.Duration(*deadlineSeconds*float64(time.Second)), *verbose, *strict, silent, &statsCfg, lateIfaces, noCarriers, modules); err != nil {
		writeVPPStubStderr(vppStubErrPrefix, err.Error())
		return 1
	}
	return 0
}

// Options configures an in-process GoVPP binary-API emulator started via Start.
type Options struct {
	SocketPath           string
	LogPath              string
	Deadline             time.Duration
	Verbose              bool
	Strict               bool
	StatsSocket          string
	StatsPerNodeCounters bool
	StatsErrorBumpFile   string
	Inject               []string
	LateIfaces           []string
	NoCarriers           []string
	InitialIPTables      []uint32
	OmitMessages         []string
	Modules              Modules
}

// Server is a running in-process GoVPP binary-API emulator.
type Server struct {
	socketPath string
	logPath    string
	ownDir     string
	state      *vppStubState
	stats      io.Closer
	listener   net.Listener
	cancel     context.CancelFunc
	done       chan struct{}
	wg         sync.WaitGroup
	closeOnce  sync.Once
	connMu     sync.Mutex
	activeConn net.Conn
	serveMu    sync.Mutex
	serveErr   error
}

func startWithConfigs(
	ctx context.Context,
	socketPath, logPath string,
	deadline time.Duration,
	verbose, strict bool,
	silent vppStubSilence,
	statsCfg *vppStubStatsConfig,
	initialIPTables []uint32,
	omitMessages []string,
	lateIfaces []vppStubLateIface,
	noCarriers []vppStubNoCarrier,
	modules Modules,
	ownDir string,
) (*Server, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	baseCtx, baseCancel := context.WithCancel(ctx)
	runCtx := baseCtx
	cancel := baseCancel
	if deadline > 0 {
		dCtx, dCancel := context.WithTimeout(baseCtx, deadline)
		runCtx = dCtx
		cancel = func() {
			dCancel()
			baseCancel()
		}
	}

	state, err := newVPPStubState(logPath, verbose)
	if err != nil {
		cancel()
		return nil, err
	}
	state.strict = strict
	for _, name := range omitMessages {
		msg, held := state.messages[name]
		if !held {
			cancel()
			_ = state.log.Close()
			return nil, fmt.Errorf("vpp stub: omit unknown message %q", name)
		}
		delete(state.names, msg.id)
		delete(state.messages, name)
	}
	if err := silent.check(state.messages); err != nil {
		cancel()
		_ = state.log.Close()
		return nil, err
	}
	if state.modules, err = modules.load(); err != nil {
		cancel()
		_ = state.log.Close()
		return nil, err
	}
	state.silent = silent
	state.interfaces.lateIfaces = slices.Clone(lateIfaces)
	state.interfaces.noCarriers = slices.Clone(noCarriers)
	state.interfaces.initNoCarrier()

	srv := &Server{
		socketPath: socketPath,
		logPath:    logPath,
		ownDir:     ownDir,
		state:      state,
		cancel:     cancel,
		done:       make(chan struct{}),
	}
	for _, tableID := range initialIPTables {
		srv.AddIPTable(tableID)
	}

	if statsCfg != nil && statsCfg.socketPath != "" {
		statsCloser, statsErr := startVPPStubStats(runCtx, statsCfg, verbose)
		if statsErr != nil {
			cancel()
			_ = state.log.Close()
			return nil, statsErr
		}
		srv.stats = statsCloser
	}

	_ = os.Remove(socketPath)
	var listenConfig net.ListenConfig
	listener, err := listenConfig.Listen(runCtx, "unix", socketPath)
	if err != nil {
		cancel()
		if srv.stats != nil {
			_ = srv.stats.Close()
		}
		_ = state.log.Close()
		return nil, err
	}
	if err := os.Chmod(socketPath, 0o600); err != nil {
		cancel()
		_ = listener.Close()
		_ = os.Remove(socketPath)
		if srv.stats != nil {
			_ = srv.stats.Close()
		}
		_ = state.log.Close()
		return nil, err
	}
	srv.listener = listener

	if verbose {
		var tb textbuf.Buffer
		tb.Str("vpp stub: listening on ").Str(socketPath).Str(" (")
		if statsCfg != nil && statsCfg.socketPath != "" {
			tb.Str("stats=").Str(statsCfg.socketPath).Str(", ")
		}
		tb.Str("log=").Str(logPath).Str(", deadline=").Str(deadline.String()).Str(")\n")
		_, _ = os.Stderr.Write(tb.Bytes()) //nolint:errcheck // best-effort diagnostic stderr output
	}

	srv.wg.Go(func() { srv.closeOnDone(runCtx) })
	srv.wg.Go(func() { srv.serve(runCtx) })
	if len(noCarriers) > 0 {
		srv.wg.Go(func() { srv.watchNoCarriers(runCtx) })
	}
	return srv, nil
}

// Start launches an in-process GoVPP binary-API emulator ready to accept
// connections on SocketPath() before returning.
func Start(ctx context.Context, opts Options) (*Server, error) { //nolint:gocritic // hugeParam: Start takes Options by value for existing callers
	if ctx == nil {
		ctx = context.Background()
	}
	var ownDir string
	socketPath := opts.SocketPath
	logPath := opts.LogPath
	if socketPath == "" || logPath == "" {
		var err error
		ownDir, err = os.MkdirTemp("/tmp", "vpps-")
		if err != nil {
			return nil, fmt.Errorf("vpp stub: create temp dir: %w", err)
		}
		if socketPath == "" {
			socketPath = filepath.Join(ownDir, "api.sock")
		}
		if logPath == "" {
			logPath = filepath.Join(ownDir, "stub.jsonl")
		}
	}

	silent := make(vppStubSilence)
	statsFaults := make(vppStubStatsFaults)
	for _, value := range opts.Inject {
		if strings.HasPrefix(value, vppStubStatsInjectPrefix) {
			if err := statsFaults.add(value); err != nil {
				if ownDir != "" {
					_ = os.RemoveAll(ownDir)
				}
				return nil, err
			}
			continue
		}
		if err := silent.add(value); err != nil {
			if ownDir != "" {
				_ = os.RemoveAll(ownDir)
			}
			return nil, err
		}
	}
	statsCfg := &vppStubStatsConfig{
		socketPath:      opts.StatsSocket,
		perNodeCounters: opts.StatsPerNodeCounters,
		errorBumpFile:   opts.StatsErrorBumpFile,
		faults:          statsFaults,
	}
	if err := statsCfg.validate(); err != nil {
		if ownDir != "" {
			_ = os.RemoveAll(ownDir)
		}
		return nil, err
	}

	var lateIfaces []vppStubLateIface
	for _, value := range opts.LateIfaces {
		spec, parseErr := parseVPPStubLateIface(value)
		if parseErr != nil {
			if ownDir != "" {
				_ = os.RemoveAll(ownDir)
			}
			return nil, parseErr
		}
		lateIfaces = append(lateIfaces, spec)
	}

	var noCarriers []vppStubNoCarrier
	for _, value := range opts.NoCarriers {
		spec, parseErr := parseVPPStubNoCarrier(value)
		if parseErr != nil {
			if ownDir != "" {
				_ = os.RemoveAll(ownDir)
			}
			return nil, parseErr
		}
		noCarriers = append(noCarriers, spec)
	}

	srv, err := startWithConfigs(ctx, socketPath, logPath, opts.Deadline, opts.Verbose, opts.Strict, silent, statsCfg, opts.InitialIPTables, opts.OmitMessages, lateIfaces, noCarriers, opts.Modules, ownDir)
	if err != nil {
		if ownDir != "" {
			_ = os.RemoveAll(ownDir)
		}
		return nil, err
	}
	return srv, nil
}

func (s *Server) closeOnDone(runCtx context.Context) {
	<-runCtx.Done()
	_ = s.listener.Close()
	s.connMu.Lock()
	c := s.activeConn
	s.connMu.Unlock()
	if c != nil {
		_ = c.Close()
	}
}

func (s *Server) serve(runCtx context.Context) {
	defer close(s.done)
	for {
		connection, err := s.listener.Accept()
		if err != nil {
			if runCtx.Err() != nil {
				s.serveMu.Lock()
				s.serveErr = s.state.strictError()
				s.serveMu.Unlock()
				return
			}
			s.serveMu.Lock()
			s.serveErr = err
			s.serveMu.Unlock()
			return
		}
		s.connMu.Lock()
		s.activeConn = connection
		s.connMu.Unlock()
		if err := serveVPPClient(s.state, connection); err != nil && s.state.verbose {
			writeVPPStubStderr("vpp stub: client error: ", err.Error())
		}
		s.connMu.Lock()
		if s.activeConn == connection {
			s.activeConn = nil
		}
		s.connMu.Unlock()
		_ = connection.Close()
	}
}

// SocketPath returns the Unix socket path the emulator listens on.
func (s *Server) SocketPath() string { return s.socketPath }

// LogPath returns the JSONL log path recorded by the emulator.
func (s *Server) LogPath() string { return s.logPath }

// StrictError returns any unhandled request error collected under Strict mode.
func (s *Server) StrictError() error {
	return s.state.strictError()
}

// SockclntCreateCount returns how many sockclnt_create handshakes the stub served.
func (s *Server) SockclntCreateCount() int {
	return int(s.state.sockclntCreates.Load())
}

// FIBSources returns the names of all registered FIB sources in VPP stub order.
func (s *Server) FIBSources() []string {
	s.state.routes.mu.Lock()
	defer s.state.routes.mu.Unlock()
	out := make([]string, 0, len(s.state.routes.sources))
	for _, src := range s.state.routes.sources {
		out = append(out, strings.TrimRight(src.Name, "\x00"))
	}
	return out
}

func vppTableName(prefix string, tableID uint32) string {
	var tb textbuf.Buffer
	tb.Str(prefix).Uint(uint64(tableID))
	return tb.String()
}

// AddIPTable registers IPv4 and IPv6 tableID entries in the stub SRv6/IP table inventory.
func (s *Server) AddIPTable(tableID uint32) {
	s.state.srv6.mu.Lock()
	defer s.state.srv6.mu.Unlock()
	s.state.srv6.ensureSeededLocked()
	s.state.srv6.ipTables[vppStubIPTableKey{isIP6: false, tableID: tableID}] = ip.IPTable{
		TableID: tableID,
		IsIP6:   false,
		Name:    vppTableName("ipv4-VRF:", tableID),
	}
	s.state.srv6.ipTables[vppStubIPTableKey{isIP6: true, tableID: tableID}] = ip.IPTable{
		TableID: tableID,
		IsIP6:   true,
		Name:    vppTableName("ipv6-VRF:", tableID),
	}
}

// IPTableIDs returns the sorted unique IP table IDs held by the stub.
func (s *Server) IPTableIDs() []uint32 {
	s.state.srv6.mu.Lock()
	defer s.state.srv6.mu.Unlock()
	s.state.srv6.ensureSeededLocked()
	seen := make(map[uint32]struct{}, len(s.state.srv6.ipTables))
	out := make([]uint32, 0, len(s.state.srv6.ipTables))
	for k := range s.state.srv6.ipTables {
		if _, ok := seen[k.tableID]; ok {
			continue
		}
		seen[k.tableID] = struct{}{}
		out = append(out, k.tableID)
	}
	slices.Sort(out)
	return out
}

// Wait waits for the emulator accept loop to exit and returns its final error.
func (s *Server) Wait() error {
	<-s.done
	s.serveMu.Lock()
	defer s.serveMu.Unlock()
	return s.serveErr
}

// DropActiveConnection closes the currently connected API client socket while
// leaving the listener and all in-memory stub state intact for reconnection.
func (s *Server) DropActiveConnection() {
	if s == nil {
		return
	}
	s.connMu.Lock()
	c := s.activeConn
	s.activeConn = nil
	s.connMu.Unlock()
	if c != nil {
		_ = c.Close()
	}
}

// Close shuts down the emulator listener, stats server, log file, and any temp dir it created.
func (s *Server) Close() error {
	var closeErr error
	s.closeOnce.Do(func() {
		s.cancel()
		if s.listener != nil {
			_ = s.listener.Close()
		}
		s.wg.Wait()
		if s.stats != nil {
			closeErr = errors.Join(closeErr, s.stats.Close())
		}
		if s.state != nil && s.state.log != nil {
			closeErr = errors.Join(closeErr, s.state.log.Close())
		}
		if s.socketPath != "" {
			_ = os.Remove(s.socketPath)
		}
		if s.ownDir != "" {
			_ = os.RemoveAll(s.ownDir)
		}
	})
	return closeErr
}

func newVPPStubState(logPath string, verbose bool) (*vppStubState, error) {
	messages := make(map[string]vppStubMessage)
	for _, packageMessages := range api.GetRegisteredMessages() {
		for _, message := range packageMessages {
			messages[message.GetMessageName()] = vppStubMessage{
				crc:       message.GetCrcString(),
				kind:      message.GetMessageType(),
				prototype: message,
			}
		}
	}
	if _, ok := messages["sockclnt_create_reply"]; !ok {
		return nil, errors.New("registered binapi lacks sockclnt_create_reply")
	}
	names := make([]string, 0, len(messages))
	for name := range messages {
		names = append(names, name)
	}
	slices.Sort(names)
	byID := make(map[uint16]string, len(names)+1)
	byID[sockCreateMessageID] = messageSockclntCreate
	next := uint16(negotiatedIDBase)
	for _, name := range names {
		if name == messageSockclntCreate {
			message := messages[name]
			message.id = sockCreateMessageID
			messages[name] = message
			continue
		}
		message := messages[name]
		message.id = next
		messages[name] = message
		byID[next] = name
		next++
	}
	logFile, err := cliio.Create(logPath)
	if err != nil {
		return nil, err
	}
	state := &vppStubState{messages: messages, names: byID, log: logFile, verbose: verbose}
	state.interfaces.hasIPTable = state.srv6.hasIPTable
	return state, nil
}

func watchVPPStubSignals(ctx context.Context, sigCh <-chan os.Signal, srv *Server) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-sigCh:
			srv.DropActiveConnection()
		}
	}
}

func runVPPStub(socketPath, logPath string, deadline time.Duration, verbose, strict bool, silent vppStubSilence, statsCfg *vppStubStatsConfig) error {
	return runVPPStubWithInterfaces(socketPath, logPath, deadline, verbose, strict, silent, statsCfg, nil, nil, Modules{})
}

func runVPPStubWithInterfaces(socketPath, logPath string, deadline time.Duration, verbose, strict bool, silent vppStubSilence, statsCfg *vppStubStatsConfig, lateIfaces []vppStubLateIface, noCarriers []vppStubNoCarrier, modules Modules) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	srv, err := startWithConfigs(ctx, socketPath, logPath, deadline, verbose, strict, silent, statsCfg, nil, nil, lateIfaces, noCarriers, modules, "")
	if err != nil {
		return err
	}
	sigCh := make(chan os.Signal, 4)
	signal.Notify(sigCh, syscall.SIGUSR1)
	defer signal.Stop(sigCh)
	go watchVPPStubSignals(ctx, sigCh, srv)
	waitErr := srv.Wait()
	_ = srv.Close()
	return waitErr
}

func (state *vppStubState) writeLog(name string, context uint32, fields map[string]any) error {
	entry := map[string]any{"ts": time.Now().UTC().Format(time.RFC3339Nano), "msg": name, "context": context, "fields": fields}
	encoded, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if _, err := state.log.Write(append(encoded, '\n')); err != nil {
		return err
	}
	if state.verbose {
		var tb textbuf.Buffer
		tb.Str("vpp stub: ").Str(name).Byte(' ').Str(string(encoded)).Byte('\n')
		_, _ = os.Stderr.Write(tb.Bytes()) //nolint:errcheck // best-effort diagnostic stderr output
	}
	return nil
}

func readVPPFrame(reader *bufio.Reader) ([]byte, error) {
	header := make([]byte, 16)
	if _, err := io.ReadFull(reader, header); err != nil {
		return nil, err
	}
	length := binary.BigEndian.Uint32(header[8:12])
	if length < 2 {
		return nil, fmt.Errorf("vpp stub: short frame length %d", length)
	}
	if length > maxVPPFrameSize {
		return nil, fmt.Errorf("vpp stub: frame length %d exceeds limit %d", length, maxVPPFrameSize)
	}
	body := make([]byte, length)
	_, err := io.ReadFull(reader, body)
	return body, err
}

// vppStubConn serializes frame writes on one accepted client connection so
// asynchronous link-carrier events never interleave with replies or dumps.
type vppStubConn struct {
	net.Conn
	writeMu sync.Mutex
}

func (c *vppStubConn) writeFrame(payload []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return writeRawVPPFrame(c.Conn, payload)
}

func (c *vppStubConn) writeEventFrame(payload []byte, timeout time.Duration) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.Conn.SetWriteDeadline(time.Now().Add(timeout)) //nolint:errcheck // best-effort per-event write timeout.
	err := writeRawVPPFrame(c.Conn, payload)
	_ = c.Conn.SetWriteDeadline(time.Time{}) //nolint:errcheck // restore blocking writes on subscriber connection.
	return err
}

func writeRawVPPFrame(writer io.Writer, payload []byte) error {
	header := make([]byte, 16)
	binary.BigEndian.PutUint32(header[8:12], uint32(len(payload))) //nolint:gosec // frame allocation already bounds length to int.
	if _, err := writer.Write(header); err != nil {
		return err
	}
	_, err := writer.Write(payload)
	return err
}

func writeVPPFrame(writer io.Writer, payload []byte) error {
	if c, ok := writer.(*vppStubConn); ok {
		return c.writeFrame(payload)
	}
	return writeRawVPPFrame(writer, payload)
}

func (state *vppStubState) reply(name string, context uint32, body []byte) ([]byte, error) {
	message, ok := state.messages[name]
	if !ok {
		return nil, fmt.Errorf("reply %s is not registered", name)
	}
	var offset int
	switch message.kind {
	case api.RequestMessage:
		offset = 10
	case api.ReplyMessage, api.EventMessage:
		offset = 6
	case api.OtherMessage:
		// The 2-octet message ID is the whole header.
		offset = 2
	default:
		// The registry's message-kind set is open; retain the minimal header for unknown kinds.
		offset = 2
	}
	payload := make([]byte, offset+len(body))
	binary.BigEndian.PutUint16(payload, message.id)
	if offset == 10 {
		binary.BigEndian.PutUint32(payload[2:6], 1)
		binary.BigEndian.PutUint32(payload[6:10], context)
	}
	if offset == 6 {
		binary.BigEndian.PutUint32(payload[2:6], context)
	}
	copy(payload[offset:], body)
	return payload, nil
}

func (state *vppStubState) requestHeader(id uint16) int {
	name := state.names[id]
	message, ok := state.messages[name]
	if !ok {
		return 10
	}
	if message.kind == api.RequestMessage {
		return 10
	}
	if message.kind == api.ReplyMessage {
		return 6
	}
	if message.kind == api.EventMessage {
		return 6
	}
	return 2
}

func serveVPPClient(state *vppStubState, connection net.Conn) error {
	conn := &vppStubConn{Conn: connection}
	defer func() {
		state.events.remove(conn)
		state.dadEvents.remove(conn)
		state.vrrpEvents.remove(conn)
	}()
	reader := bufio.NewReader(conn)
	for {
		frame, err := readVPPFrame(reader)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if len(frame) < 2 {
			return fmt.Errorf("short request body: %d bytes", len(frame))
		}
		id := binary.BigEndian.Uint16(frame)
		headerLength := state.requestHeader(id)
		if len(frame) < headerLength {
			return fmt.Errorf("short request body for header: %d < %d", len(frame), headerLength)
		}
		var contextID, clientIndex uint32
		if headerLength == 10 {
			clientIndex = binary.BigEndian.Uint32(frame[2:6])
			contextID = binary.BigEndian.Uint32(frame[6:10])
		}
		if headerLength == 6 {
			contextID = binary.BigEndian.Uint32(frame[2:6])
		}
		name := state.names[id]
		if name == "" {
			var tb textbuf.Buffer
			tb.Str("unknown_").Uint(uint64(id))
			name = tb.String()
		}
		fault, faultRetval, err := state.silent.active(name)
		if err != nil {
			return err
		}
		switch fault {
		case vppStubFaultUnspecified:
		case vppStubFaultNoReply:
			// The change is not made either, so what the stub holds is what it
			// answered for.
			if err := state.writeLog(name, contextID, map[string]any{vppStubFieldClientIndex: clientIndex, "withheld": true}); err != nil {
				return err
			}
			continue
		case vppStubFaultRefuse, vppStubFaultRefuseOnce, vppStubFaultRetvalAfter:
			// The change is not made either, so what the stub holds is what it
			// answered for.
			if err := state.writeLog(name, contextID, map[string]any{vppStubFieldClientIndex: clientIndex, "refused": true, vppStubFieldRetval: faultRetval}); err != nil {
				return err
			}
			replyBody, err := refusalReplyBodyWithRetval(state.messages[name+vppStubFieldReplySuffix], faultRetval)
			if err != nil {
				return err
			}
			reply, err := state.reply(name+vppStubFieldReplySuffix, contextID, replyBody)
			if err != nil {
				return err
			}
			if err := writeVPPFrame(conn, reply); err != nil {
				return err
			}
			continue
		default:
			return fmt.Errorf("unknown stub fault kind %d for %s", fault, name)
		}
		reqBody := frame[headerLength:]
		handled, dumpErr := state.serveConnectionScopedOrDump(conn, name, contextID, reqBody)
		if dumpErr != nil {
			if !errors.Is(dumpErr, errVPPStubUnhandled) {
				return dumpErr
			}
		}
		if handled {
			continue
		}
		body, closeConnection, ifEvent, err := state.handle(name, contextID, reqBody)
		if errors.Is(err, errVPPStubUnhandled) {
			state.recordUnhandled(name)
			if err := state.writeLog(name, contextID, map[string]any{vppStubFieldClientIndex: clientIndex, "unhandled": true}); err != nil {
				return err
			}
			replyName := name + vppStubFieldReplySuffix
			if replyMsg, ok := state.messages[replyName]; ok {
				body, err = state.reply(replyName, contextID, defaultReplyBody(replyMsg))
			} else {
				body, err = nil, nil
			}
			if err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		if body != nil {
			if err := writeVPPFrame(conn, body); err != nil {
				return err
			}
		}
		if ifEvent != nil {
			state.emitSwInterfaceEvent(ifEvent)
		}
		if closeConnection {
			return nil
		}
	}
}

func (state *vppStubState) serveConnectionScopedOrDump(
	connection net.Conn,
	name string,
	contextID uint32,
	body []byte,
) (bool, error) {
	switch name {
	case "want_interface_events":
		reply, err := state.handleWantInterfaceEvents(connection, contextID, body)
		if err != nil {
			return true, err
		}
		return true, writeVPPFrame(connection, reply)
	case "want_ip6_dad_events":
		reply, err := state.handleWantIP6DadEvents(connection, contextID, body)
		if err != nil {
			return true, err
		}
		return true, writeVPPFrame(connection, reply)
	case "want_vrrp_vr_events":
		reply, err := state.handleWantVRRPVREvents(connection, contextID, body)
		if err != nil {
			return true, err
		}
		return true, writeVPPFrame(connection, reply)
	case "mpls_route_dump":
		return true, state.serveMPLSRouteDump(connection, &state.labels, contextID)
	case "mpls_interface_dump":
		return true, state.serveMPLSInterfaceDump(connection, contextID, body)
	case "sw_interface_dump", "ip_address_dump", "ipip_tunnel_dump", "pipe_dump":
		return true, state.serveInterfaceDump(connection, name, contextID, body)
	case "acl_dump", "acl_interface_list_dump":
		return true, state.serveACLDump(connection, name, contextID, body)
	case "sr_policies_dump", "sr_steering_pol_dump", "ip_table_dump":
		return true, state.serveSRv6Dump(connection, name, contextID, body)
	case "fib_source_dump", "ip_route_dump", "ip_route_v2_dump", "ip_neighbor_dump":
		return true, state.serveRouteOrNeighborDump(connection, name, contextID, body)
	case "gre_tunnel_dump", "vxlan_tunnel_v2_dump", "wireguard_interface_dump",
		"wireguard_peers_dump", "sw_interface_span_dump", "lcp_itf_pair_get_v2":
		return true, state.serveTunnelDump(connection, name, contextID, body)
	case "policer_dump", "policer_dump_v2", "classify_session_dump":
		return true, state.serveTrafficDump(connection, name, contextID, body)
	case "nat44_address_dump", "nat44_interface_addr_dump", "nat44_interface_dump",
		"nat44_static_mapping_dump", "nat44_ed_output_interface_get",
		"nat44_ed_vrf_tables_dump", vppStubMsgNat44VRFTablesV2Dump:
		return true, state.serveNAT44Dump(connection, name, contextID, body)
	case "sw_bond_interface_dump", "sw_member_interface_dump", "sw_interface_lacp_dump",
		"bridge_domain_dump", "l2_xconnect_dump", "qos_record_dump", "urpf_interface_dump",
		"ipsec_sa_v3_dump", "ipsec_sa_v5_dump", "ipsec_spd_dump", "ipsec_spds_dump",
		"ipsec_spd_interface_dump",
		"pppoe_session_dump", "pppoe_cp_binding_dump", "vrrp_vr_dump":
		return true, state.serveProtocolDump(connection, name, contextID, body)
	default:
		return false, errVPPStubUnhandled
	}
}

func (state *vppStubState) handle(name string, contextID uint32, body []byte) ([]byte, bool, *interfaces.SwInterfaceEvent, error) {
	fields := make(map[string]any)
	replyName := name + vppStubFieldReplySuffix
	replyBody := []byte{0, 0, 0, 0}
	closeConnection := false
	var ifEvent *interfaces.SwInterfaceEvent
	switch name {
	case messageSockclntCreate:
		state.sockclntCreates.Add(1)
		replyName = "sockclnt_create_reply"
		replyBody = state.sockCreateReplyBody()
	case "sockclnt_delete":
		closeConnection = true
	case "control_ping":
		replyName = "control_ping_reply"
		replyBody = make([]byte, 12)
		binary.BigEndian.PutUint32(replyBody[4:8], 1)
		binary.BigEndian.PutUint32(replyBody[8:12], uint32(os.Getpid())) //nolint:gosec // process ids fit uint32 on supported systems.
	case "cli_inband":
		var err error
		fields, replyBody, err = state.modules.answerCLI(body)
		if err != nil {
			return nil, false, nil, err
		}
	case "ip_route_add_del":
		var err error
		fields, replyBody, err = state.routes.mutateRouteV1(body)
		if err != nil {
			return nil, false, nil, err
		}
	case "ip_route_add_del_v2":
		var err error
		fields, replyBody, err = state.routes.mutateRouteV2(body)
		if err != nil {
			return nil, false, nil, err
		}
	case "fib_source_add":
		var err error
		fields, replyBody, err = state.routes.addFibSource(body)
		if err != nil {
			return nil, false, nil, err
		}
	case "ip_route_lookup_v2":
		var err error
		fields, replyBody, err = state.routes.lookupV2(body)
		if err != nil {
			return nil, false, nil, err
		}
	case "ip_neighbor_add_del":
		var err error
		fields, replyBody, err = state.routes.mutateNeighbor(body)
		if err != nil {
			return nil, false, nil, err
		}
	case "mpls_route_add_del":
		fields = decodeMPLSRoute(body)
		state.labels.record(body)
		replyBody = make([]byte, 8)
	case "mpls_table_add_del":
		// mt_is_add (u8), then mpls_table: mt_table_id (u32), mt_name.
		if len(body) >= 5 {
			fields[vppStubFieldIsAdd] = body[0] != 0
			fields[vppStubFieldTableID] = binary.BigEndian.Uint32(body[1:5])
		}
	case "sw_interface_set_mpls_enable":
		if len(body) >= 5 {
			swIdx := interface_types.InterfaceIndex(binary.BigEndian.Uint32(body))
			enable := body[4] != 0
			fields[vppStubFieldSwIfIndex] = swIdx
			fields[vppStubFieldEnable] = enable
			state.labels.setInterfaceMPLS(swIdx, enable)
		}
	case "acl_add_replace", "acl_del", "acl_interface_set_acl_list", "acl_stats_intf_counters_enable":
		var err error
		fields, replyBody, err = state.acls.mutate(name, body, state.interfaces.exists)
		if err != nil {
			return nil, false, nil, err
		}
	case "sr_policy_add", "sr_policy_del", "sr_steering_add_del", "ip_table_add_del":
		var err error
		fields, replyBody, err = state.srv6.mutate(name, body)
		if err != nil {
			return nil, false, nil, err
		}
	case "create_loopback", "delete_loopback", "create_vlan_subif", "delete_subif",
		"ipip_add_tunnel", "ipip_del_tunnel", "pipe_create", "sw_interface_set_flags",
		"sw_interface_set_mac_address", "sw_interface_add_del_address",
		"sw_interface_tag_add_del", "hw_interface_set_mtu", "sw_interface_set_mtu",
		"sw_interface_clear_stats", "sw_interface_get_table", "sw_interface_set_table",
		"ip6_dad_enable_disable":
		var deletedIdx interface_types.InterfaceIndex
		var err error
		fields, replyBody, deletedIdx, ifEvent, err = state.interfaces.mutate(name, body)
		if err != nil {
			return nil, false, nil, err
		}
		state.clearDeletedInterface(deletedIdx)
	case "pipe_delete":
		var deletedIndices []interface_types.InterfaceIndex
		var err error
		fields, replyBody, deletedIndices, ifEvent, err = state.interfaces.mutatePipeDelete(body)
		if err != nil {
			return nil, false, nil, err
		}
		for _, idx := range deletedIndices {
			state.clearDeletedInterface(idx)
		}
	case "gre_tunnel_add_del", "vxlan_add_del_tunnel_v3", "add_node_next",
		"wireguard_interface_create", "wireguard_interface_delete",
		"wireguard_peer_add", "wireguard_peer_remove",
		"sw_interface_span_enable_disable", "lcp_itf_pair_add_del", "lcp_default_ns_get",
		"lcp_osi_proto_enable":
		var deletedIdx interface_types.InterfaceIndex
		var err error
		fields, replyBody, deletedIdx, err = state.tunnels.mutate(name, body, &state.interfaces)
		if err != nil {
			return nil, false, nil, err
		}
		state.clearDeletedInterface(deletedIdx)
	case "policer_add", "policer_add_del", "policer_update", "policer_del",
		"policer_input_v2", "policer_output_v2", "policer_output",
		"classify_table_ids", "classify_add_del_table", "classify_add_del_session",
		"classify_table_info", "policer_classify_set_interface",
		"feature_enable_disable", "feature_is_enabled":
		var err error
		fields, replyBody, err = state.traffic.mutate(name, body)
		if err != nil {
			return nil, false, nil, err
		}
	case "nat44_ed_plugin_enable_disable", "nat44_forwarding_enable_disable",
		"nat44_add_del_address_range", "nat44_add_del_interface_addr",
		"nat44_add_del_static_mapping_v2", "nat44_ed_add_del_output_interface",
		"nat44_interface_add_del_feature", "nat44_show_running_config",
		"nat44_ed_add_del_vrf_table", "nat44_ed_add_del_vrf_route":
		var err error
		fields, replyBody, err = state.nat44.mutate(name, body)
		if err != nil {
			return nil, false, nil, err
		}
	case "bond_create2", "bond_delete", "bond_add_member", "bond_detach_member",
		"bridge_domain_add_del_v2", "sw_interface_set_l2_bridge",
		"qos_egress_map_update", "qos_egress_map_delete",
		"qos_mark_enable_disable", "qos_record_enable_disable",
		"urpf_update", "ipsec_sad_entry_add_del_v3", "ipsec_spd_add_del",
		"ipsec_spd_entry_add_del_v2", "ipsec_interface_add_del_spd",
		"pppoe_add_del_session", "pppoe_add_del_cp",
		"vrrp_vr_add_del", "vrrp_vr_start_stop", "vrrp_vr_track_if_add_del":
		var deletedIdx interface_types.InterfaceIndex
		var err error
		fields, replyBody, deletedIdx, err = state.protocols.mutate(name, body, &state.interfaces, &state.traffic)
		if err != nil {
			return nil, false, nil, err
		}
		state.clearDeletedInterface(deletedIdx)
	default:
		return nil, false, nil, errVPPStubUnhandled
	}
	if err := state.writeLog(name, contextID, fields); err != nil {
		return nil, false, nil, err
	}
	reply, err := state.reply(replyName, contextID, replyBody)
	return reply, closeConnection, ifEvent, err
}

func (state *vppStubState) sockCreateReplyBody() []byte {
	names := make([]string, 0, len(state.messages))
	for name := range state.messages {
		names = append(names, name)
	}
	slices.Sort(names)
	if slices.Contains(names, "sockclnt_delete") {
		names = append(slices.DeleteFunc(names, func(name string) bool { return name == "sockclnt_delete" }), "sockclnt_delete")
	}
	body := make([]byte, 10+66*len(names))
	binary.BigEndian.PutUint32(body[4:8], 1)
	binary.BigEndian.PutUint16(body[8:10], uint16(len(names))) //nolint:gosec // registered message count is bounded well below uint16.
	for index, name := range names {
		at := 10 + 66*index
		message := state.messages[name]
		binary.BigEndian.PutUint16(body[at:at+2], message.id)
		copy(body[at+2:at+66], name+"_"+message.crc)
	}
	return body
}

// vppStubFibSourceID is the FIB source id the stub gives every
// fib_source_add.
const vppStubFibSourceID = 20

// Where the first fib_path of an ip_route_add_del body starts: is_add,
// is_multipath, then the route's table_id, stats_index, prefix and n_paths
// (offset 28). ip_route_v2 adds the src byte after n_paths.
// Each fib_path is 167 octets on the wire: sw_if_index (4), table_id (4),
// rpf_id (4), weight (1), preference (1), type (4), flags (4), proto (4),
// nh (28: 16-octet address + 3 u32), n_labels (1), label_stack[16] (16*7=112).
const (
	ipRoutePathsV1          = 29
	ipRoutePathsV2          = 30
	fibPathSize             = 167
	fibPathWeightOffset     = 12
	fibPathPreferenceOffset = 13
	fibPathTypeOffset       = 14
	fibPathTypeEnd          = 18
	fibPathProtoOffset      = 22
	fibPathAddrOffset       = 26
	fibPathAddrEnd          = 42
	fibPathLabelsOffset     = 54
)

// decodeIPRoute decodes an ip_route_add_del or ip_route_add_del_v2 body
// whose first path starts at pathOffset. Every decodable fib_path is logged
// under "paths", while top-level "next_hop", "preference", "type", and
// "labels" keep path 0's values for existing stub log consumers.
func decodeIPRoute(body []byte, pathOffset int) map[string]any {
	fields := make(map[string]any)
	if len(body) < pathOffset {
		return fields
	}
	fields[vppStubFieldIsAdd] = body[0] != 0
	fields["is_multipath"] = body[1] != 0
	fields[vppStubFieldTableID] = binary.BigEndian.Uint32(body[2:6])
	fields[vppStubFieldPrefix] = vppAddress(body[10], body[11:27]) + "/" + strconv.Itoa(int(body[27]))
	fields["n_paths"] = body[28]
	nPaths := int(body[28])
	if nPaths == 0 {
		return fields
	}
	maxPaths := min(nPaths, (len(body)-pathOffset)/fibPathSize+1)
	paths := make([]map[string]any, 0, maxPaths)
	for index := range maxPaths {
		at := pathOffset + index*fibPathSize
		entry, ok := decodeFIBPath(body, at)
		if !ok {
			break
		}
		paths = append(paths, entry)
	}
	if len(paths) > 0 {
		fields["paths"] = paths
		fields["next_hop"] = paths[0]["next_hop"]
		fields[vppStubFieldPreference] = paths[0][vppStubFieldPreference]
		fields[vppStubFieldType] = paths[0][vppStubFieldType]
	}
	if len(body) >= pathOffset+fibPathLabelsOffset+1 {
		fields["labels"] = vppLabels(body, pathOffset)
	}
	return fields
}

func decodeFIBPath(body []byte, at int) (map[string]any, bool) {
	if at < 0 {
		return nil, false
	}
	if at+fibPathAddrEnd > len(body) {
		return nil, false
	}
	pathType := fib_types.FibPathType(binary.BigEndian.Uint32(body[at+fibPathTypeOffset : at+fibPathTypeEnd]))
	proto := byte(binary.BigEndian.Uint32(body[at+fibPathProtoOffset : at+fibPathAddrOffset]))
	entry := map[string]any{
		"next_hop":             vppAddress(proto, body[at+fibPathAddrOffset:at+fibPathAddrEnd]),
		"weight":               body[at+fibPathWeightOffset],
		vppStubFieldPreference: body[at+fibPathPreferenceOffset],
		vppStubFieldType:       pathType.String(),
	}
	if labels := vppLabels(body, at); len(labels) > 0 {
		entry["labels"] = labels
	}
	return entry, true
}
func decodeMPLSRoute(body []byte) map[string]any {
	fields := make(map[string]any)
	if len(body) < 14 {
		return fields
	}
	fields[vppStubFieldIsAdd] = body[0] != 0
	fields[vppStubFieldTableID] = binary.BigEndian.Uint32(body[2:6])
	fields["label"] = binary.BigEndian.Uint32(body[6:10])
	fields["eos"] = body[10]
	fields["n_paths"] = body[13]
	if body[13] > 0 && len(body) >= 56 {
		fields["next_hop"] = vppAddress(byte(binary.BigEndian.Uint32(body[36:40])), body[40:56])
	}
	if body[13] > 0 && len(body) >= 69 {
		fields["out_labels"] = vppLabels(body, 14)
	}
	return fields
}
func vppLabels(body []byte, pathOffset int) []uint32 {
	countAt := pathOffset + 54
	if countAt >= len(body) {
		return nil
	}
	count := min(int(body[countAt]), 16)
	labels := make([]uint32, 0, count)
	for index := range count {
		at := pathOffset + 55 + 7*index
		if at+7 <= len(body) {
			labels = append(labels, binary.BigEndian.Uint32(body[at+1:at+5]))
		}
	}
	return labels
}
func decodeRouteLookup(body []byte) (map[string]any, []byte) {
	fields := make(map[string]any)
	if len(body) >= 23 {
		var tb textbuf.Buffer
		fields[vppStubFieldTableID] = binary.BigEndian.Uint32(body)
		fields["exact"] = body[4]
		fields[vppStubFieldPrefix] = tb.Str(vppAddress(body[5], body[6:22])).Byte('/').Uint(uint64(body[22])).String()
	}
	reply := make([]byte, 199)
	prefix, _ := fields[vppStubFieldPrefix].(string)
	if !strings.HasPrefix(prefix, "10.") {
		binary.BigEndian.PutUint32(reply, uint32(0xffffffff))
		return fields, reply
	}
	copy(reply[13:17], net.ParseIP("10.20.0.0").To4())
	reply[29] = 24
	reply[30] = 1
	reply[31] = 19
	reply[44] = 1
	copy(reply[58:62], net.ParseIP("192.168.1.1").To4())
	return fields, reply
}
func vppAddress(family byte, data []byte) string {
	if family == 0 && len(data) >= 4 {
		return net.IP(data[:4]).String()
	}
	if len(data) >= 16 {
		return net.IP(data[:16]).String()
	}
	return "<invalid>"
}
