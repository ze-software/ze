// Design: docs/architecture/api/process-protocol.md -- an OPEN validator that starts while sessions are up is given their OPENs.
// Related: repeated_open.go -- the code under test.
package reactor

import (
	"context"
	"encoding/json"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	"github.com/ze-software/ze/internal/component/plugin"
	_ "github.com/ze-software/ze/internal/component/plugin/all"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// repeatedOpenGeneration is no generation the test process issues, so a request
// that carries it took it from the session.
const repeatedOpenGeneration = uint64(1) << 40

// openProbeRoot is the config root whose addition makes a commit start the
// probe that registered it.
const openProbeRoot = "repeated-open-probe-root"

// roleCustomerParams is the optional parameter of an OPEN that declares the
// RFC 9234 role Customer: parameter 2, capability 9, value 3.
var roleCustomerParams = []byte{2, 3, 9, 1, 3}

// startRepeatedOpenServer starts the real plugin server with names beside r,
// which holds one established peer named plain (10.0.0.2, AS 65001). The caller
// gives the session its OPEN (admitOpen).
func startRepeatedOpenServer(t *testing.T, tree map[string]any, names ...string) (*pluginserver.Server, *Peer) {
	t.Helper()
	peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
	peer.settings.Name = "plain"
	r := newTestReactor(t)
	r.recentUpdates = newRecentUpdateCache(16) // bgp-role registers as its consumer.
	(&reactorAPIAdapter{r: r}).SetConfigTree(tree)
	configs := make([]plugin.PluginConfig, 0, len(names))
	for _, name := range names {
		configs = append(configs, plugin.PluginConfig{Name: name, Internal: true, Encoder: "json"})
	}
	srv := flowForwardPluginServer(t, r, configs...)
	r.api = srv
	r.eventDispatcher = bgpserver.NewEventDispatcher(srv)
	peer.mu.Lock()
	peer.reactor = r
	peer.mu.Unlock()
	r.mu.Lock()
	r.peers[peer.settings.PeerKey()] = peer
	r.publishDeliveryGraphLocked()
	r.mu.Unlock()
	return srv, peer
}

// admitOpen gives the peer's session the OPEN pair of its establishment, in the
// order of validateOpenLocked: the proposal, the validation, then peerOpen, which
// a refused OPEN never reaches. It answers the verdict of the plugins.
func admitOpen(peer *Peer) error {
	session := peer.session
	declarations := session.pluginDeclarations()
	session.mu.Lock()
	session.proposal = &preparedOpen{
		message:            &message.Open{Version: 4, MyAS: 65000, HoldTime: 90, BGPIdentifier: 0x01020301},
		settings:           peer.settings,
		pluginDeclarations: declarations,
	}
	session.mu.Unlock()
	remote := &message.Open{
		Version: 4, MyAS: 65001, HoldTime: 90, BGPIdentifier: 0x0a000002, OptionalParams: roleCustomerParams,
	}
	if err := peer.validateOpen(session, "plain", remote); err != nil {
		return err
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	session.peerOpen = remote
	return nil
}

func restartPluginByCommand(t *testing.T, srv *pluginserver.Server, name string) {
	t.Helper()
	response, err := srv.Dispatcher().Dispatch(&pluginserver.CommandContext{Server: srv}, "request plugin restart "+name)
	require.NoError(t, err)
	require.NotNil(t, response)
	require.Equal(t, plugin.StatusDone, response.Status, "%+v", response)
}

// openProbe is what an OPEN validator of a test was given, by run of the plugin.
type openProbe struct {
	mu     sync.Mutex
	runs   int
	inputs map[int][]rpc.ValidateOpenInput
}

func (p *openProbe) begin() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.runs++
	return p.runs
}

func (p *openProbe) record(run int, input *rpc.ValidateOpenInput) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.inputs[run] = append(p.inputs[run], *input)
}

// given answers a copy of the requests that one run received.
func (p *openProbe) given(run int) []rpc.ValidateOpenInput {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]rpc.ValidateOpenInput(nil), p.inputs[run]...)
}

// isolateOpenProbes gives the registry and the report bus back when t ends. It
// MUST be called before the server starts, so that the server stops first.
func isolateOpenProbes(t *testing.T) {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
}

// registerOpenProbe registers an internal plugin that validates OPENs. answer is
// called for each request with the number of the run, which starts at 1. roots
// are the config roots that start it. bridged false keeps it on the wire.
func registerOpenProbe(t *testing.T, name string, roots []string, bridged bool, answer func(run int) *sdk.ValidateOpenOutput) *openProbe {
	t.Helper()
	probe := &openProbe{inputs: make(map[int][]rpc.ValidateOpenInput)}
	require.NoError(t, registry.Register(registry.Registration{
		Name: name, Description: "repeated OPEN test", ConfigRoots: roots,
		RunEngine: func(conn net.Conn) int {
			run := probe.begin()
			if !bridged {
				conn = struct{ net.Conn }{conn}
			}
			p := sdk.NewWithConn(name, conn)
			defer p.Close() //nolint:errcheck // Test-owned connection teardown.
			p.OnValidateOpen(func(input *sdk.ValidateOpenInput) *sdk.ValidateOpenOutput {
				probe.record(run, input)
				return answer(run)
			})
			if err := p.Run(context.Background(), &sdk.Registration{}); err != nil {
				return 1
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	}))
	return probe
}

func acceptOpen(int) *sdk.ValidateOpenOutput {
	return &sdk.ValidateOpenOutput{Accept: true}
}

// judgeByPlugin asks a filter of the plugin about a route.
func judgeByPlugin(srv *pluginserver.Server, name string) error {
	input := rpc.FilterUpdateInput{Filter: "probe", Direction: "export"}
	route := rpc.InputFilterRoute(&input)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err := srv.CallFilterUpdate(ctx, name, &route)
	return err
}

// commitOpenProbe commits a configuration that adds openProbeRoot, as a hub
// does. The peer is one that `create bgp peer` built, so the committed
// configuration, which does not name it, keeps it.
func commitOpenProbe(t *testing.T, srv *pluginserver.Server, peer *Peer) error {
	t.Helper()
	r := peer.reactor
	r.SetTreeReloadFunc(func(map[string]any) ([]*PeerSettings, Globals, []*DynamicGroupConfig, error) {
		return nil, Globals{}, nil, nil
	})
	r.mu.Lock()
	r.createdPeers = map[netip.Addr]string{peer.settings.Address: "plain"}
	r.mu.Unlock()
	return srv.ReloadConfig(t.Context(), map[string]any{
		"bgp":         map[string]any{},
		openProbeRoot: map[string]any{"enabled": "true"},
	})
}

// TestRestartedRolePluginKnowsTheRolesOfRunningSessions restarts the real
// bgp-role, whose config lets edge's routes reach customers only, while the
// session of the customer plain is up. A second goroutine asks the export filter
// about one of edge's routes all the time.
//
// VALIDATES: each verdict before and after the restart accepts the route: the
// new run learned plain's role from the repeated OPEN before it judged a route,
// and the session is the one that was up.
// PREVENTS: a restarted bgp-role that reads each established peer as unknown and
// holds back its routes until the session restarts.
//
// MUTATION: remove the repeatOpens call of processReplaced
// (register_process_replacement.go): the route is rejected after the restart.
// Remove the setAskedOpen call before the broadcast in Peer.validateOpen
// (peer.go): no OPEN is repeated, and the same assertion fails.
func TestRestartedRolePluginKnowsTheRolesOfRunningSessions(t *testing.T) {
	const name = "bgp-role"
	srv, peer := startRepeatedOpenServer(t, map[string]any{"bgp": map[string]any{"peer": map[string]any{
		"edge": map[string]any{
			"connection": map[string]any{"remote": map[string]any{"ip": "192.0.2.1"}},
			"role":       map[string]any{"import": "customer", "export": []any{"customer"}},
		},
		"plain": map[string]any{"connection": map[string]any{"remote": map[string]any{"ip": "10.0.0.2"}}},
	}}}, name)
	session := peer.session
	require.NoError(t, admitOpen(peer))

	judge := func() (*rpc.FilterUpdateOutput, error) {
		input := rpc.FilterUpdateInput{
			Filter: "otc-egress", Direction: "export", Peer: "10.0.0.2", PeerAS: 65001,
			Fields: json.RawMessage(`{"peer-name":"plain","peer-address":"10.0.0.2","peer-as":65001,"local-as":65000,` +
				`"source-peer-name":"edge","source-peer-address":"192.0.2.1"}`),
			Raw: []byte{
				0, 0, 0, 20,
				0x40, 1, 1, 0, // ORIGIN: IGP.
				0x40, 2, 6, 2, 1, 0, 0, 0xfd, 0xea, // AS_PATH: 65002.
				0x40, 3, 4, 192, 0, 2, 1, // NEXT_HOP.
				24, 10, 0, 3, // 10.0.3.0/24.
			},
		}
		route := rpc.InputFilterRoute(&input)
		return srv.CallFilterUpdate(t.Context(), name, &route)
	}
	before, err := judge()
	require.NoError(t, err)
	require.Equal(t, rpc.FilterAccept, before.Action, "precondition: the first run knows the role")

	stop := make(chan struct{})
	var refused []rpc.FilterAction
	var judging sync.WaitGroup
	judging.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			// An error is the plugin being down, which the filter's on-error
			// decides. A verdict is this test's subject.
			if out, judgeErr := judge(); judgeErr == nil && out.Action != rpc.FilterAccept {
				refused = append(refused, out.Action)
			}
		}
	})
	original := srv.ProcessManager().Get(keytest.Default(name))
	restartPluginByCommand(t, srv, name)
	close(stop)
	judging.Wait()

	require.NotSame(t, original, srv.ProcessManager().Get(keytest.Default(name)), "the plugin was replaced")
	after, err := judge()
	require.NoError(t, err)
	require.Equal(t, rpc.FilterAccept, after.Action, "the new run knows the role that the OPEN declared")
	require.Empty(t, refused, "no route was judged without the role")
	require.Same(t, session, peer.session)
	require.Equal(t, fsm.StateEstablished, session.State())
}

// TestRepeatedOpenRefusalEndsNoSession restarts an OPEN validator that refuses
// each OPEN in its second run, on both transports.
//
// VALIDATES: the second run is given the OPEN once, marked repeated, with the
// generation of the first request; no route is judged until it answered; its
// refusal leaves the session up and the plugin running, and one event names the
// plugin, the peer and the command to look at it.
// PREVENTS: a plugin restart that ends a session, a refusal nobody sees, and a
// filter that judges a route before it was told the OPENs.
//
// MUTATION: return an error for a refusal in repeatOpens (repeated_open.go): the
// restart fails. Remove the reportRepeatedOpenRefused call: no event. Remove the
// OpenPolicyHeld test of CallFilterUpdate (plugin/server/server.go): judgeErr
// does not say that the plugin was not yet told the OPENs. Remove the
// HoldOpenPolicy call of restartPluginProcess (plugin/server/reload_tx.go):
// repeatOpens returns at once, and the count of the requests fails first.
func TestRepeatedOpenRefusalEndsNoSession(t *testing.T) {
	for _, transport := range []struct {
		name    string
		bridged bool
	}{{"bridge", true}, {"wire", false}} {
		t.Run(transport.name, func(t *testing.T) {
			isolateOpenProbes(t)
			const name = "repeated-open-probe"
			var srv *pluginserver.Server
			judged := make(chan error, 1)
			probe := registerOpenProbe(t, name, nil, transport.bridged, func(run int) *sdk.ValidateOpenOutput {
				if run == 1 {
					return acceptOpen(run)
				}
				select {
				case judged <- judgeByPlugin(srv, name):
				default: // The count of the requests reports a second one.
				}
				return &sdk.ValidateOpenOutput{NotifyCode: 2, NotifySubcode: 11, Reason: "test role mismatch"}
			})
			var peer *Peer
			srv, peer = startRepeatedOpenServer(t, nil, name)
			session := peer.session
			require.NoError(t, admitOpen(peer))
			session.mu.RLock()
			asked := *session.askedOpen
			session.mu.RUnlock()
			asked.generation = repeatedOpenGeneration
			session.setAskedOpen(&asked)

			restartPluginByCommand(t, srv, name)

			inputs := probe.given(2)
			require.Len(t, inputs, 1, "each session's OPEN is given once")
			require.True(t, inputs[0].Repeated)
			require.Equal(t, "plain", inputs[0].Peer)
			require.Equal(t, repeatedOpenGeneration, inputs[0].Generation)
			require.ErrorContains(t, <-judged, "not yet told the OPENs of the running sessions")

			require.Same(t, session, peer.session)
			require.Equal(t, fsm.StateEstablished, session.State(), "a refusal ends no session")
			replacement := srv.ProcessManager().Get(keytest.Default(name))
			require.NotNil(t, replacement)
			require.True(t, replacement.Running())
			require.False(t, replacement.OpenPolicyHeld(), "the filters answer once the OPENs were told")

			var raised []report.Issue
			for _, issue := range report.Errors(0) {
				if issue.Code == bgpserver.CodeDoctorBGPRepeatedOpenRefused {
					raised = append(raised, issue)
				}
			}
			require.Len(t, raised, 1)
			require.Equal(t, "10.0.0.2 "+name, raised[0].Subject)
			require.True(t, strings.Contains(raised[0].Message, "test role mismatch"), raised[0].Message)
			require.True(t, strings.Contains(raised[0].Message, "started while the session"), raised[0].Message)
			require.Equal(t, "ze show bgp peer | limit ip 10.0.0.2", raised[0].Fix)
		})
	}
}

// TestPluginStartedDuringTheBroadcastIsToldTheOpen starts a new run of a
// validator while the first request for a session's OPEN waits for the answer of
// another validator. The broadcast read the running processes before, so it does
// not know the new run, and the session has no peerOpen yet.
//
// VALIDATES: the new run is given the OPEN, once, marked repeated and with the
// generation of the broadcast.
// PREVENTS: a run that neither the broadcast nor repeatOpens tells the OPEN, and
// that holds back the peer's routes until the session restarts.
//
// MUTATION: move the setAskedOpen call of Peer.validateOpen (peer.go) below
// BroadcastValidateOpen, or make validatedOpen (repeated_open.go) answer false
// while session.peerOpen is nil: the new run is given no OPEN.
func TestPluginStartedDuringTheBroadcastIsToldTheOpen(t *testing.T) {
	isolateOpenProbes(t)
	const blocker, name = "repeated-open-blocker", "repeated-open-probe"
	entered := make(chan struct{})
	release := make(chan struct{})
	var enterOnce, releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	registerOpenProbe(t, blocker, nil, true, func(run int) *sdk.ValidateOpenOutput {
		enterOnce.Do(func() { close(entered) })
		<-release
		return acceptOpen(run)
	})
	probe := registerOpenProbe(t, name, nil, true, acceptOpen)
	srv, peer := startRepeatedOpenServer(t, nil, blocker, name)
	t.Cleanup(unblock)
	session := peer.session

	admitted := make(chan error, 1)
	go func() { admitted <- admitOpen(peer) }()
	select {
	case <-entered:
	case err := <-admitted:
		t.Fatalf("the validation ended before the blocker was asked: %v", err)
	}

	restartPluginByCommand(t, srv, name)
	told := probe.given(2)
	unblock()
	require.NoError(t, <-admitted)

	require.Len(t, told, 1, "the run that started during the broadcast is told the OPEN")
	require.True(t, told[0].Repeated)
	require.Equal(t, "plain", told[0].Peer)
	session.mu.RLock()
	asked := session.askedOpen
	session.mu.RUnlock()
	require.NotNil(t, asked)
	require.Equal(t, asked.generation, told[0].Generation)
	require.Len(t, probe.given(2), 1, "the broadcast does not reach the new run")
}

// TestRefusedOpenIsNotRepeated restarts a validator after it refused a session's
// OPEN, before the session is gone.
//
// VALIDATES: the new run is given no OPEN that the plugins refused.
// PREVENTS: a plugin that learns from an OPEN whose session never came up.
//
// MUTATION: remove the setAskedOpen(nil) call of Peer.validateOpen (peer.go): the
// second run is given the refused OPEN.
func TestRefusedOpenIsNotRepeated(t *testing.T) {
	isolateOpenProbes(t)
	const name = "repeated-open-probe"
	probe := registerOpenProbe(t, name, nil, true, func(run int) *sdk.ValidateOpenOutput {
		if run == 1 {
			return &sdk.ValidateOpenOutput{NotifyCode: 2, NotifySubcode: 11, Reason: "test role mismatch"}
		}
		return acceptOpen(run)
	})
	srv, peer := startRepeatedOpenServer(t, nil, name)
	require.ErrorContains(t, admitOpen(peer), "test role mismatch")
	require.Len(t, probe.given(1), 1, "precondition: the first run was asked")

	restartPluginByCommand(t, srv, name)
	require.Empty(t, probe.given(2))
}

// TestCommittedPluginIsToldTheOpensOfRunningSessions commits a configuration
// that starts an OPEN validator for the first time, while a session is up.
//
// VALIDATES: the plugin is given the session's OPEN once, marked repeated; no
// route is judged before it answered; afterwards its filters answer, and the
// session is the one that was up.
// PREVENTS: a plugin that a commit adds and that reads each established peer as
// unknown.
//
// MUTATION: remove the HoldOpenPolicy loop under `!selected.initialBoot` in
// runPluginPhaseWithin (plugin/server/startup.go): the plugin is given no OPEN.
func TestCommittedPluginIsToldTheOpensOfRunningSessions(t *testing.T) {
	isolateOpenProbes(t)
	const name = "repeated-open-probe"
	var srv *pluginserver.Server
	judged := make(chan error, 1)
	probe := registerOpenProbe(t, name, []string{openProbeRoot}, true, func(run int) *sdk.ValidateOpenOutput {
		select {
		case judged <- judgeByPlugin(srv, name):
		default: // The count of the requests reports a second one.
		}
		return acceptOpen(run)
	})
	var peer *Peer
	srv, peer = startRepeatedOpenServer(t, map[string]any{"bgp": map[string]any{}})
	session := peer.session
	require.NoError(t, admitOpen(peer))
	require.Nil(t, srv.ProcessManager().Get(keytest.Default(name)), "precondition: the boot did not start the plugin")

	require.NoError(t, commitOpenProbe(t, srv, peer))

	inputs := probe.given(1)
	require.Len(t, inputs, 1, "the session's OPEN is given once")
	require.True(t, inputs[0].Repeated)
	require.Equal(t, "plain", inputs[0].Peer)
	require.ErrorContains(t, <-judged, "not yet told the OPENs of the running sessions")
	started := srv.ProcessManager().Get(keytest.Default(name))
	require.NotNil(t, started)
	require.True(t, started.Running())
	require.False(t, started.OpenPolicyHeld(), "the filters answer once the OPENs were told")
	require.Same(t, session, peer.session)
	require.Equal(t, fsm.StateEstablished, session.State())
}

// TestCommittedPluginThatIgnoresTheOpenIsStopped commits a configuration that
// starts an OPEN validator which never answers the repeated OPEN. It takes the
// 5 seconds that a validator has to answer.
//
// VALIDATES: the commit fails and names the cause, the plugin is stopped, and the
// session stays up.
// PREVENTS: a plugin that judges routes without the OPENs, and a silent plugin
// that costs a session.
//
// MUTATION: ignore the error of RepeatValidateOpen in repeatOpens
// (repeated_open.go): the commit succeeds and the plugin runs.
func TestCommittedPluginThatIgnoresTheOpenIsStopped(t *testing.T) {
	isolateOpenProbes(t)
	const name = "repeated-open-probe"
	release := make(chan struct{})
	registerOpenProbe(t, name, []string{openProbeRoot}, true, func(run int) *sdk.ValidateOpenOutput {
		<-release
		return acceptOpen(run)
	})
	srv, peer := startRepeatedOpenServer(t, map[string]any{"bgp": map[string]any{}})
	// After the server's own cleanup is registered, so the handler ends first.
	t.Cleanup(func() { close(release) })
	session := peer.session
	require.NoError(t, admitOpen(peer))

	require.ErrorContains(t, commitOpenProbe(t, srv, peer), "was not told the OPENs of the running sessions")

	require.Nil(t, srv.ProcessManager().Get(keytest.Default(name)), "the plugin is stopped")
	require.Same(t, session, peer.session)
	require.Equal(t, fsm.StateEstablished, session.State())
}

// VALIDATES: all OPENs together take half of what the start has left, and 30
// seconds at most, however many sessions run.
// PREVENTS: a restart whose budget ends in the OPENs, which leaves the plugin down.
//
// MUTATION: answer openRepeatMax always in openRepeatWait.
func TestOpenRepeatWaitLeavesHalfOfTheStart(t *testing.T) {
	now := time.Now()
	short, cancel := context.WithDeadline(context.Background(), now.Add(20*time.Second))
	defer cancel()
	require.Equal(t, 10*time.Second, openRepeatWait(short, now))
	long, cancelLong := context.WithDeadline(context.Background(), now.Add(time.Hour))
	defer cancelLong()
	require.Equal(t, openRepeatMax, openRepeatWait(long, now))
	require.Equal(t, openRepeatMax, openRepeatWait(context.Background(), now))
}
