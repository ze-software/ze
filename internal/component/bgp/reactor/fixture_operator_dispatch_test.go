// Design: docs/architecture/aaa-tacacs.md -- operator commands are authorized and accounted at dispatch.
// Related: llgr_lifecycle_writer_test.go -- the fixture's operator command helpers.
package reactor

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginmgr "github.com/ze-software/ze/internal/component/plugin/manager"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
)

// operatorDeniedCommand changes the plugin's state when it runs, so a refusal
// that still reached the plugin is visible; operatorAdmittedCommand only reads.
const (
	operatorDeniedCommand   = "request bgp adj-rib-in enable-validation"
	operatorAdmittedCommand = "show rib | limit protocol bgp | adj-rib-in | status"
)

// operatorPolicy refuses operatorDeniedCommand and admits every other line, so
// the plugin's own dispatches at startup still run. Safe for concurrent use.
type operatorPolicy struct {
	mu     sync.Mutex
	judged []string
}

// operatorAccountingRecord is one START or STOP the dispatcher sent.
type operatorAccountingRecord struct {
	phase   string
	command string
}

// operatorAccounting records every START and STOP. Safe for concurrent use.
type operatorAccounting struct {
	mu      sync.Mutex
	records []operatorAccountingRecord
}

// Authorize records the line it judged and refuses operatorDeniedCommand.
func (p *operatorPolicy) Authorize(_, _, command string, _ bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.judged = append(p.judged, command)
	return command != operatorDeniedCommand
}

// lines answers every line judged so far.
func (p *operatorPolicy) lines() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.judged)
}

// CommandStart records the START of command; its task id is the command.
func (a *operatorAccounting) CommandStart(_, _, command string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.records = append(a.records, operatorAccountingRecord{phase: "start", command: command})
	return command
}

// CommandStop records the STOP of command.
func (a *operatorAccounting) CommandStop(_, _, _, command string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.records = append(a.records, operatorAccountingRecord{phase: "stop", command: command})
}

// of answers the records of one command line, in the order they were sent.
func (a *operatorAccounting) of(command string) []operatorAccountingRecord {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []operatorAccountingRecord
	for _, record := range a.records {
		if record.command == command {
			out = append(out, record)
		}
	}
	return out
}

// TestFixtureOperatorCommandIsAuthorizedAndAccounted asks whether a command the
// reactor fixtures issue as the operator crosses the admission an operator's
// command crosses: accounting of every line, then authorization before the
// command's owner is asked (Dispatcher.Dispatch).
//
// VALIDATES: llgrWriterDispatch sends START and STOP for a refused and an
// admitted line, the authorizer judges each, and a refused line never reaches
// its plugin.
// PREVENTS: a fixture route that skips authorization and accounting, so a
// reactor test runs a command no operator could run.
func TestFixtureOperatorCommandIsAuthorizedAndAccounted(t *testing.T) {
	require.False(t, ribevents.ValidationEnabled(), "the fixture must start without another validation owner")
	policy := &operatorPolicy{}
	accounting := &operatorAccounting{}
	srv := operatorAAAServer(t, policy, accounting)

	response, err := llgrWriterDispatch(t, srv, operatorDeniedCommand)
	require.ErrorIs(t, err, plugindispatch.ErrUnauthorized)
	require.NotNil(t, response)
	require.Equal(t, plugin.StatusError, response.Status)
	require.False(t, ribevents.ValidationEnabled(), "a refused command must not reach its plugin")
	require.Contains(t, policy.lines(), operatorDeniedCommand)
	require.Equal(t, []operatorAccountingRecord{
		{phase: "start", command: operatorDeniedCommand},
		{phase: "stop", command: operatorDeniedCommand},
	}, accounting.of(operatorDeniedCommand), "a refused command is still accounted")

	fixtureRIBCommand(t, srv, operatorAdmittedCommand)
	require.Contains(t, policy.lines(), operatorAdmittedCommand)
	require.Equal(t, []operatorAccountingRecord{
		{phase: "start", command: operatorAdmittedCommand},
		{phase: "stop", command: operatorAdmittedCommand},
	}, accounting.of(operatorAdmittedCommand))
}

// operatorAAAServer runs the bgp-adj-rib-in plugin under a reactor with no
// peer, its dispatcher holding policy and accounting before any plugin starts,
// as the hub installs them before it serves (installNoBGPAAADispatch,
// cmd/ze/hub/main.go). Installing them later would race the plugin's own
// dispatches, which read both.
func operatorAAAServer(t *testing.T, policy *operatorPolicy, accounting *operatorAccounting) *pluginserver.Server {
	t.Helper()
	r := New(&Config{ListenAddr: "127.0.0.1:0"})
	configs := []plugin.PluginConfig{{Name: "bgp-adj-rib-in", Internal: true, Encoder: "json"}}
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{Plugins: configs}, &reactorAPIAdapter{r: r})
	require.NoError(t, err)
	srv.Dispatcher().SetAuthorizer(policy)
	srv.Dispatcher().SetAccountingHook(accounting)
	mgr := pluginmgr.NewManager()
	require.NoError(t, mgr.StartAll(context.Background(), nil, nil))
	srv.SetProcessSpawner(mgr)
	require.NoError(t, srv.StartWithContext(context.Background()))
	t.Cleanup(srv.Stop)
	require.Eventually(t, func() bool {
		pm := srv.ProcessManager()
		return pm != nil && pm.Get("bgp-adj-rib-in") != nil
	}, 5*time.Second, 10*time.Millisecond, "plugin bgp-adj-rib-in never spawned")
	// Stop clears the manager's process map; keep the handles to join them.
	processes := srv.ProcessManager().AllProcesses()
	r.SetPluginServer(srv)
	require.NoError(t, r.StartWithContext(context.Background()))
	t.Cleanup(func() {
		stopAndWait(t, r)
		srv.Stop()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, proc := range processes {
			require.NoError(t, proc.WaitEngine(ctx), "the plugin engine survived fixture cleanup")
			require.NoError(t, proc.Wait(ctx), "the plugin workers survived fixture cleanup")
		}
		require.NoError(t, srv.Wait(ctx), "the server handlers survived fixture cleanup")
		// A refused enable-validation sets no owner; this restores the next
		// test's baseline only if the refusal failed and the plugin ran it.
		ribevents.RegisterValidationLookup(nil, nil)
	})
	startBorrowedPeers(t, r, srv)
	return srv
}
