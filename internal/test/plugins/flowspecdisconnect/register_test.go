package flowspecdisconnect

import (
	"context"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
)

func responderConfig() plugin.PluginConfig {
	return plugin.PluginConfig{Name: "ddos-flowspec", CompiledPlugin: "ddos-flowspec", SeparateProcess: true}
}

func liveResponder(t *testing.T, config plugin.PluginConfig) (*process.Process, net.Conn, net.Conn) {
	t.Helper()
	engine, child := net.Pipe()
	t.Cleanup(func() {
		_ = engine.Close()
		_ = child.Close()
	})
	proc := process.NewProcess(config)
	proc.SetRunning(true)
	proc.SetStage(plugin.StageRunning)
	proc.SetConn(ipc.NewPluginConn(engine, engine))
	return proc, engine, child
}

// Even if the manager publishes another healthy responder under the same
// endpoint before the release, only the originally captured stream sees EOF.
func TestDisconnectLeavesReplacementConnected(t *testing.T) {
	t.Chdir(t.TempDir())
	manager := process.NewProcessManager(nil)
	config := responderConfig()
	old, _, oldChild := liveResponder(t, config)
	require.NoError(t, manager.Add(keytest.Default(config.Name), old))
	captured, err := originalTransport(manager.Get(keytest.Default(config.Name)))
	require.NoError(t, err)
	next, nextEngine, nextChild := liveResponder(t, config)
	require.NoError(t, manager.Add(keytest.Default(config.Name), next))
	require.NoError(t, os.Mkdir("flowspec-disconnect.request", 0o700))
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	require.NoError(t, oldChild.SetReadDeadline(deadline))
	require.NoError(t, disconnectWhenRequested(ctx, captured))
	var buf [1]byte
	_, err = oldChild.Read(buf[:])
	require.ErrorIs(t, err, io.EOF)
	require.NoError(t, nextEngine.SetDeadline(deadline))
	require.NoError(t, nextChild.SetDeadline(deadline))
	sent := make(chan error, 1)
	go func() {
		_, writeErr := nextEngine.Write([]byte("x"))
		sent <- writeErr
	}()
	_, err = io.ReadFull(nextChild, buf[:])
	require.NoError(t, err)
	require.NoError(t, <-sent)
	require.Equal(t, byte('x'), buf[0])
}

func TestDisconnectRequiresOriginalCompiledRunningFork(t *testing.T) {
	missing, err := originalTransport(nil)
	require.ErrorContains(t, err, "absent")
	require.Nil(t, missing)
	for _, tc := range []struct {
		name   string
		config plugin.PluginConfig
		alter  func(*process.Process)
		want   string
	}{
		{name: "different endpoint", config: plugin.PluginConfig{Name: "alias", CompiledPlugin: "ddos-flowspec", SeparateProcess: true}, want: "unexpected FlowSpec endpoint"},
		{name: "foreign endpoint", config: plugin.PluginConfig{Name: "ddos-flowspec", Run: "foreign"}, want: "unexpected compiled registration"},
		{name: "other compiled plugin", config: plugin.PluginConfig{Name: "ddos-flowspec", CompiledPlugin: "other", SeparateProcess: true}, want: "unexpected compiled registration"},
		{name: "in daemon", config: plugin.PluginConfig{Name: "ddos-flowspec", CompiledPlugin: "ddos-flowspec"}, want: "separately forked"},
		{name: "stopped", config: responderConfig(), alter: func(p *process.Process) { p.SetRunning(false) }, want: "not running"},
		{name: "starting", config: responderConfig(), alter: func(p *process.Process) { p.SetStage(plugin.StageInit) }, want: "startup stage"},
		{name: "connection gone", config: responderConfig(), alter: func(p *process.Process) { p.ClearConnForTest() }, want: "no authenticated transport"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proc, _, _ := liveResponder(t, tc.config)
			if tc.alter != nil {
				tc.alter(proc)
			}
			captured, err := originalTransport(proc)
			require.ErrorContains(t, err, tc.want)
			require.Nil(t, captured)
		})
	}
}
