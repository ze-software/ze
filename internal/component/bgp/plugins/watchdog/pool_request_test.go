// Design: docs/architecture/api/commands.md -- request bgp watchdog announce and withdraw grammar
// Related: pool_request.go -- the request reading and the refusals under test

package watchdog

import (
	"encoding/json"
	"errors"
	"net"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	requestPeerA = "192.0.2.1"
	requestPeerB = "192.0.2.2"
)

// serveWatchdog registers srv as a running bgp-watchdog, answered in process
// over a DirectBridge as the internal plugin is, and answers a function that
// types one line at the daemon dispatcher. The line is judged by the YANG
// model (cmd_request_test.go links it) and forwarded by the plugin's own
// proxies.
func serveWatchdog(t *testing.T, srv *watchdogServer) func(line string) *plugin.Response {
	t.Helper()
	engineSide, pluginSide := net.Pipe()
	t.Cleanup(func() { _ = engineSide.Close() }) //nolint:errcheck // best-effort test cleanup
	t.Cleanup(func() { _ = pluginSide.Close() }) //nolint:errcheck // best-effort test cleanup
	conn := ipc.NewPluginConn(engineSide, engineSide)
	bridge := rpc.NewDirectBridge()
	bridge.SetExecuteCommand(func(_, command string, args []string, peer string, _ []rpc.PipeOperation) (*rpc.ExecuteCommandOutput, error) {
		status, data, err := srv.handleCommand(command, args, peer)
		if err != nil {
			return nil, rpc.NewCommandHandlerError(err)
		}
		raw, err := json.Marshal(data)
		if err != nil {
			return nil, err
		}
		return &rpc.ExecuteCommandOutput{Status: status, Data: raw}, nil
	})
	bridge.SetReady()
	conn.SetBridge(bridge)
	served := make(chan struct{})
	go func() {
		defer close(served)
		for req := range bridge.ExecuteCommandRequests() {
			out, err := bridge.RunExecuteCommand(req)
			req.Result <- rpc.ExecuteCommandResult{Output: out, Err: err}
		}
	}()
	t.Cleanup(func() {
		bridge.CloseCallbacks()
		<-served
	})

	proc := process.NewProcess(plugin.PluginConfig{Name: watchdogPluginName})
	proc.SetConn(conn)
	proc.SetRunning(true)
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	for _, result := range server.Dispatcher().Registry().Register(proc, []plugindispatch.CommandDef{
		{Name: commandRequestWatchdogAnnounce}, {Name: commandRequestWatchdogWithdraw},
	}) {
		if !result.OK {
			t.Fatalf("register %s: %s", result.Name, result.Error)
		}
	}
	return func(line string) *plugin.Response {
		t.Helper()
		ctx := &plugindispatch.CommandContext{Server: server, Sender: plugin.OperatorSender()}
		resp, err := server.Dispatcher().Dispatch(ctx, line)
		if resp != nil {
			if err != nil && resp.Error == "" {
				resp.Error = err.Error()
			}
			return resp
		}
		if err == nil {
			t.Fatalf("%q answered nothing", line)
		}
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}
	}
}

// requestServer holds the groups dns (both peers), web (peer A) and med (peer
// B), one withdrawn route each, on two peers that are up. The recorder keeps
// each command with its peer.
func requestServer(t *testing.T) (*watchdogServer, *givenRecorder) {
	t.Helper()
	recorder := &givenRecorder{}
	srv := newWatchdogServer(recorder.send, nil)
	for peer, groups := range map[string][]string{
		requestPeerA: {"dns", "web"},
		requestPeerB: {"dns", medKeyword},
	} {
		srv.peerPools[peer] = newPoolSet()
		srv.peerUp[peer] = true
		for _, group := range groups {
			entry := newTestEntryWithRoute("add "+group, "del "+group, nil)
			if err := srv.peerPools[peer].AddRoute(group, entry); err != nil {
				t.Fatal(err)
			}
		}
	}
	return srv, recorder
}

// takeSent answers the commands sent since the last call, sorted, because the
// peers of a wildcard are visited in map order.
func takeSent(recorder *givenRecorder) []string {
	sent := recorder.sent
	recorder.sent = nil
	slices.Sort(sent)
	return sent
}

// TestPoolActionRunsEveryPublishedForm types each form the YANG model
// publishes, and each form a caller sends, at the daemon dispatcher.
//
// VALIDATES: the name, peer and MED reach the action whether a word is bare or
// after its keyword, and in any order.
// PREVENTS: `peer <peer>` and `name <name>` taking the keyword as the value,
// and a med typed after the peer being dropped while the answer says done.
// METHOD: type one line on a server with no route announced, and compare every
// command that left for a peer. An empty med means the route's own command.
func TestPoolActionRunsEveryPublishedForm(t *testing.T) {
	const (
		dnsA = requestPeerA + " | add dns"
		dnsB = requestPeerB + " | add dns"
	)
	cases := []struct {
		words string
		want  []string
		med   string
	}{
		{words: "dns", want: []string{dnsA, dnsB}},
		{words: "dns *", want: []string{dnsA, dnsB}},
		{words: "name dns", want: []string{dnsA, dnsB}},
		{words: "NAME dns", want: []string{dnsA, dnsB}},
		{words: "dns 192.0.2.1", want: []string{dnsA}},
		{words: "dns peer 192.0.2.1", want: []string{dnsA}},
		{words: "peer 192.0.2.1 dns", want: []string{dnsA}},
		{words: "peer 192.0.2.1 name dns", want: []string{dnsA}},
		{words: "dns if-exists", want: []string{dnsA, dnsB}},
		{words: "name med", want: []string{requestPeerB + " | add med"}},
		{words: "dns med 500", want: []string{requestPeerA, requestPeerB}, med: "med 500"},
		{words: "dns med 500 *", want: []string{requestPeerA, requestPeerB}, med: "med 500"},
		{words: "dns med 500 192.0.2.1", want: []string{requestPeerA}, med: "med 500"},
		{words: "dns 192.0.2.1 med 500", want: []string{requestPeerA}, med: "med 500"},
		{words: "med 500 name dns peer 192.0.2.1", want: []string{requestPeerA}, med: "med 500"},
	}
	for _, tc := range cases {
		t.Run(tc.words, func(t *testing.T) {
			srv, recorder := requestServer(t)
			resp := serveWatchdog(t, srv)(commandRequestWatchdogAnnounce + " " + tc.words)
			if resp.Status != plugin.StatusDone {
				t.Fatalf("answered %s: %s", resp.Status, resp.Error)
			}
			sent := takeSent(recorder)
			if tc.med == "" {
				if !slices.Equal(sent, tc.want) {
					t.Fatalf("sent %q, want %q", sent, tc.want)
				}
				return
			}
			if len(sent) != len(tc.want) {
				t.Fatalf("sent %q, want one command for each of %q", sent, tc.want)
			}
			for i, peer := range tc.want {
				if !strings.HasPrefix(sent[i], peer+" | ") {
					t.Errorf("sent %q, want a command for %s", sent[i], peer)
				}
				if !strings.Contains(sent[i], tc.med) {
					t.Errorf("sent %q, want it to carry %s", sent[i], tc.med)
				}
			}
		})
	}

	for words, want := range map[string][]string{
		"dns":                {requestPeerA + " | del dns", requestPeerB + " | del dns"},
		"dns 192.0.2.1":      {requestPeerA + " | del dns"},
		"dns peer 192.0.2.1": {requestPeerA + " | del dns"},
		"peer * name dns":    {requestPeerA + " | del dns", requestPeerB + " | del dns"},
	} {
		t.Run("withdraw "+words, func(t *testing.T) {
			srv, recorder := requestServer(t)
			dispatch := serveWatchdog(t, srv)
			if resp := dispatch(commandRequestWatchdogAnnounce + " dns"); resp.Status != plugin.StatusDone {
				t.Fatalf("announce answered %s: %s", resp.Status, resp.Error)
			}
			takeSent(recorder)
			if resp := dispatch(commandRequestWatchdogWithdraw + " " + words); resp.Status != plugin.StatusDone {
				t.Fatalf("answered %s: %s", resp.Status, resp.Error)
			}
			if sent := takeSent(recorder); !slices.Equal(sent, want) {
				t.Fatalf("sent %q, want %q", sent, want)
			}
		})
	}
}

// TestPoolActionRefusesLeftoverWords types a word no argument takes.
//
// VALIDATES: the refusal names the word and ends with a command, and no route
// moves. A bare number after the peer is such a word: med is keyword-only.
// PREVENTS: `announce dns 192.0.2.1 500` announcing without the MED the
// operator typed, and answering done.
func TestPoolActionRefusesLeftoverWords(t *testing.T) {
	for line, leftover := range map[string]string{
		commandRequestWatchdogAnnounce + " dns 192.0.2.1 500":  "500",
		commandRequestWatchdogAnnounce + " dns 192.0.2.1 junk": "junk",
		commandRequestWatchdogWithdraw + " dns 192.0.2.1 junk": "junk",
	} {
		t.Run(line, func(t *testing.T) {
			srv, recorder := requestServer(t)
			resp := serveWatchdog(t, srv)(line)
			if resp.Status != plugin.StatusError {
				t.Fatalf("answered %s, want a refusal", resp.Status)
			}
			if !strings.Contains(resp.Error, leftover) {
				t.Errorf("refusal %q does not name %q", resp.Error, leftover)
			}
			if !strings.Contains(resp.Error, "\nfix: request bgp watchdog ") {
				t.Errorf("refusal %q names no command that works", resp.Error)
			}
			if len(recorder.sent) != 0 {
				t.Errorf("a refused line sent %q", recorder.sent)
			}
		})
	}

	// A program's pre-tokenized arguments skip the dispatcher's own flag
	// refusal, so the plugin refuses such a word itself.
	srv, recorder := requestServer(t)
	status, _, err := srv.handleCommand(commandRequestWatchdogAnnounce, []string{"dns", requestPeerA, "--now"}, allPeers)
	if status != statusError || err == nil || !strings.Contains(err.Error(), "--now") {
		t.Errorf("answered %s, %v; want a refusal naming --now", status, err)
	}
	if len(recorder.sent) != 0 {
		t.Errorf("a refused line sent %q", recorder.sent)
	}
}

// TestPoolActionBindsANameSpelledLikeAKeyword moves groups named like the
// keywords of the command, with the lines the programs that send it write.
//
// VALIDATES: a name typed last, after the keyword name, is the group whatever
// it is. The if-exists lines are the ones the ExaBGP bridge sends
// (watchdogMoveCommand, internal/exabgp/bridge/bridge_watchdog.go), and the
// others the ones a healthcheck probe sends (dispatchStateAction,
// internal/component/bgp/plugins/healthcheck/healthcheck.go).
// PREVENTS: a watchdog called name or peer being read as the keyword, and its
// routes staying where they are while the answer says done.
func TestPoolActionBindsANameSpelledLikeAKeyword(t *testing.T) {
	for _, group := range []string{watchdogLeafName, watchdogLeafPeer, watchdogLeafIfExists, medKeyword} {
		t.Run(group, func(t *testing.T) {
			srv, recorder := requestServer(t)
			entry := newTestEntryWithRoute("add it", "del it", nil)
			if err := srv.peerPools[requestPeerA].AddRoute(group, entry); err != nil {
				t.Fatal(err)
			}
			if group == medKeyword {
				// requestServer gives peer B a group of that name.
				delete(srv.peerPools, requestPeerB)
			}
			dispatch := serveWatchdog(t, srv)
			for _, step := range []struct{ line, sent string }{
				{commandRequestWatchdogAnnounce + " if-exists name " + group, requestPeerA + " | add it"},
				{commandRequestWatchdogWithdraw + " if-exists name " + group, requestPeerA + " | del it"},
				{commandRequestWatchdogAnnounce + " med 100 name " + group, "med 100"},
				{commandRequestWatchdogWithdraw + " name " + group, requestPeerA + " | del it"},
			} {
				if resp := dispatch(step.line); resp.Status != plugin.StatusDone {
					t.Fatalf("%q answered %s: %s", step.line, resp.Status, resp.Error)
				}
				sent := takeSent(recorder)
				if len(sent) != 1 || !strings.Contains(sent[0], step.sent) {
					t.Errorf("%q sent %q, want the one command holding %q", step.line, sent, step.sent)
				}
			}
		})
	}
}

// TestPoolActionUnknownGroup asks for a group the selected peers do not carry.
//
// VALIDATES: the refusal names the group and the known ones, if-exists turns
// it into a success that moves nothing, also when a peer the command does not
// select carries the group, and a group with nothing left to move is a success
// with no flag.
// PREVENTS: a mistyped group answering done with peers 0.
func TestPoolActionUnknownGroup(t *testing.T) {
	srv, recorder := requestServer(t)
	dispatch := serveWatchdog(t, srv)

	for line, wants := range map[string][]string{
		commandRequestWatchdogAnnounce + " ghost":              {"ghost", "dns, med, web", "fix: " + commandRequestWatchdogAnnounce},
		commandRequestWatchdogWithdraw + " ghost":              {"ghost", "dns, med, web", "fix: " + commandRequestWatchdogWithdraw},
		commandRequestWatchdogAnnounce + " ghost 192.0.2.1":    {"ghost", "dns, med, web"},
		commandRequestWatchdogAnnounce + " web peer 192.0.2.2": {"192.0.2.2", "fix: " + commandRequestWatchdogAnnounce + " web"},
	} {
		resp := dispatch(line)
		if resp.Status != plugin.StatusError {
			t.Errorf("%q answered %s, want a refusal", line, resp.Status)
		}
		for _, want := range wants {
			if !strings.Contains(resp.Error, want) {
				t.Errorf("%q: refusal %q does not hold %q", line, resp.Error, want)
			}
		}
	}

	for _, line := range []string{
		commandRequestWatchdogAnnounce + " name ghost if-exists",
		commandRequestWatchdogWithdraw + " name ghost if-exists",
		commandRequestWatchdogAnnounce + " ghost peer 192.0.2.1 if-exists",
		commandRequestWatchdogAnnounce + " web peer 192.0.2.2 if-exists",
	} {
		if resp := dispatch(line); resp.Status != plugin.StatusDone {
			t.Errorf("%q answered %s: %s", line, resp.Status, resp.Error)
		}
	}
	if len(recorder.sent) != 0 {
		t.Fatalf("an unknown group sent %q", recorder.sent)
	}

	if resp := dispatch(commandRequestWatchdogWithdraw + " dns"); resp.Status != plugin.StatusDone {
		t.Errorf("withdrawing a group already withdrawn answered %s: %s", resp.Status, resp.Error)
	}
	if len(recorder.sent) != 0 {
		t.Errorf("withdrawing a group already withdrawn sent %q", recorder.sent)
	}
}

// TestPoolActionAfterAReloadRemovedTheGroup removes the only group with a
// reload, then rolls that reload back.
//
// VALIDATES: the removed group is unknown, so a hand-typed announce or
// withdrawal of it is refused as one of a group no configuration held is. A
// rollback makes the group known again.
// PREVENTS: a withdrawal of a name no peer has answering done.
func TestPoolActionAfterAReloadRemovedTheGroup(t *testing.T) {
	srv, tx, recorder := announcedServer(t, "10.0.0.0/24")
	dispatch := serveWatchdog(t, srv)
	removeGroupByReload(t, tx)
	if sent := recorder.take(); countContaining(sent, "del 10.0.0.0/24") != 1 {
		t.Fatalf("the reload sent %q, want the one withdraw", sent)
	}

	for _, line := range []string{
		commandRequestWatchdogWithdraw + " dnsr",
		commandRequestWatchdogAnnounce + " dnsr",
		commandRequestWatchdogWithdraw + " ghost",
	} {
		if resp := dispatch(line); resp.Status != plugin.StatusError {
			t.Errorf("%q answered %s, want a refusal", line, resp.Status)
		}
	}
	if sent := recorder.take(); len(sent) != 0 {
		t.Errorf("the refused lines sent %q", sent)
	}

	if err := tx.rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	recorder.take()
	if resp := dispatch(commandRequestWatchdogWithdraw + " dnsr"); resp.Status != plugin.StatusDone {
		t.Errorf("withdrawing the restored group answered %s: %s", resp.Status, resp.Error)
	}
	if sent := recorder.take(); countContaining(sent, "del 10.0.0.0/24") != 1 {
		t.Errorf("withdrawing the restored group sent %q, want the one withdraw", sent)
	}
}

// removeGroupByReload commits a configuration in which the peer of
// announcedServer has no group.
func removeGroupByReload(t *testing.T, tx *watchdogConfigTx) {
	t.Helper()
	if err := tx.verify(poolSection("")); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := tx.apply(); err != nil {
		t.Fatalf("apply: %v", err)
	}
}

// TestHealthcheckExitWithdrawAroundAReload sends the withdraw a healthcheck
// probe sends when it stops (dispatchStateAction, StateExit,
// internal/component/bgp/plugins/healthcheck/healthcheck.go).
//
// VALIDATES: whichever of the two plugins applies a reload first, and whether
// that reload removes the group or keeps it, the withdraw is a success and the
// peer gets one withdraw of the route.
// PREVENTS: a reload that removes a probe and its group reporting that the
// probe could not drive bgp-watchdog, and a route left announced by a probe
// that is gone.
func TestHealthcheckExitWithdrawAroundAReload(t *testing.T) {
	exitWithdraw := commandRequestWatchdogWithdraw + " if-exists name dnsr"
	cases := []struct {
		name          string
		before, after bool // the reload removes the group before, or after, the withdraw
	}{
		{name: "the group is removed first", before: true},
		{name: "the probe stops first", after: true},
		{name: "the reload keeps the group"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, tx, recorder := announcedServer(t, "10.0.0.0/24")
			dispatch := serveWatchdog(t, srv)
			if tc.before {
				removeGroupByReload(t, tx)
			}
			if resp := dispatch(exitWithdraw); resp.Status != plugin.StatusDone {
				t.Errorf("the exit withdraw answered %s: %s", resp.Status, resp.Error)
			}
			if tc.after {
				removeGroupByReload(t, tx)
			}
			if sent := recorder.take(); countContaining(sent, "del 10.0.0.0/24") != 1 || len(sent) != 1 {
				t.Errorf("sent %q, want one withdraw of the route", sent)
			}
		})
	}
}

// TestUnknownGroupErrorBounds reads the refusal with no group at all and with
// more groups than one refusal lists.
//
// VALIDATES: with none, the fix is the configuration that makes one; past
// listedGroupsMax, the rest are counted rather than listed.
// PREVENTS: a refusal that names no fix on an empty configuration, or that
// prints every group of a large one.
func TestUnknownGroupErrorBounds(t *testing.T) {
	srv := newWatchdogServer(func(_, _ string) error { return nil }, nil)
	err := srv.unknownGroupError("ghost", allPeers, true)
	if !errors.Is(err, ErrWatchdogNotFound) {
		t.Errorf("%v does not wrap ErrWatchdogNotFound", err)
	}
	if !strings.Contains(err.Error(), "watchdog { name ghost; }") {
		t.Errorf("refusal %q does not give the configuration to write", err)
	}

	pools := newPoolSet()
	for i := range listedGroupsMax + 2 {
		group := "group-" + string(rune('a'+i))
		if addErr := pools.AddRoute(group, newPoolEntry("10.0.0.0/24#0", "a", "w")); addErr != nil {
			t.Fatal(addErr)
		}
	}
	srv.peerPools[requestPeerA] = pools
	refusal := srv.unknownGroupError("ghost", allPeers, true).Error()
	if !strings.Contains(refusal, "group-j and 2 more") {
		t.Errorf("refusal %q does not count the groups it leaves out", refusal)
	}
	if strings.Contains(refusal, "group-k") {
		t.Errorf("refusal %q lists more than %d groups", refusal, listedGroupsMax)
	}
}
