// Design: docs/architecture/diagnostics/production-diagnostics.md -- show log recent pending-syslog view and buffer rotation
// Related: handlers.go -- handleLogRecent, parseLogRecentPipes
// Related: register.go -- pipe filters for state and host

package cmd

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// VALIDATES: AC-11 -- show log recent exposes pending-count and dropped-count
// when syslog targets exist, filters by | limit state pending and | limit host
// <addr>, preserves warn/error faults ahead of debug/info entries under
// max-entries and max-memory rotation, and refuses unknown host or state values.
// PREVENTS: offline syslog entries being hidden from operators or dropped
// silently without pending-count / dropped-count visibility.
func TestShowLogRecentPendingBufferAndRotation(t *testing.T) {
	t.Cleanup(env.ResetCache)
	t.Cleanup(slogutil.ResetLevelRegistry)
	// Register ResetSystemLogConfig last so LIFO cleanup stops syslogDispatcher
	// before env.ResetCache mutates the env cache.
	t.Cleanup(slogutil.ResetSystemLogConfig)

	t.Setenv("ze.log", "info")
	env.ResetCache()

	ring := slogutil.GlobalLogRing()
	ring.Reset()
	t.Cleanup(ring.Reset)

	// Configure a small bounded ring with an offline hostname collector (never
	// resolves while no DNS client is registered, so every record stays pending).
	restoreDNS := network.RegisterDNSClient(nil)
	t.Cleanup(restoreDNS)
	cfg := slogutil.DefaultSystemLogConfig()
	cfg.Configured = true
	cfg.Level = "info"
	cfg.Buffer = slogutil.BufferConfig{MaxEntries: 10, MaxMemory: 65536}
	cfg.Stderr.Enabled = false
	cfg.Syslog = slogutil.SyslogOutputConfig{
		Enabled:  true,
		Facility: "daemon",
		Hosts: []slogutil.SyslogHostConfig{
			{Address: "offline1.example.invalid", Port: 514, SourceAddress: "auto"},
			{Address: "offline2.example.invalid", Port: 514, SourceAddress: "auto"},
		},
	}
	slogutil.ApplySystemLogConfig(&cfg)

	logger := slogutil.Logger("bgp.peer")
	// Log 3 faults first, then 12 info records (15 total > max-entries 10).
	for i := range 3 {
		logger.Error("fault-record-" + strconv.Itoa(i))
	}
	for i := range 12 {
		logger.Info("info-record-" + strconv.Itoa(i))
	}

	// Simulate offline1 flushing all retained entries while offline2 stays offline.
	pendingFor1, okPending := ring.PendingFor("offline1.example.invalid:514", 0)
	require.True(t, okPending)
	require.NotEmpty(t, pendingFor1)
	ring.AdvanceCursor("offline1.example.invalid:514", pendingFor1[len(pendingFor1)-1].Seq)

	// Query show log recent | limit state pending | limit host offline2.example.invalid
	args := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyState, logStatePending}},
		{Name: pipeOpLimit, Args: []string{limitKeyHost, "offline2.example.invalid"}},
	})
	resp, err := handleLogRecent(nil, args)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status, "unexpected error: %s", resp.Error)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, 10, data[fieldPendingCount], "offline2 must report 10 retained pending entries")
	assert.Equal(t, uint64(5), data[fieldDroppedCount], "offline2 must report 5 dropped entries (15 logged - 10 retained)")
	assert.Equal(t, "offline2.example.invalid", data[limitKeyHost])

	rows, ok := data[fieldEntries].([]map[string]any)
	require.True(t, ok)
	require.Len(t, rows, 10)

	// Confirm all 3 error faults survived rotation ahead of older info entries.
	faultCount := 0
	for _, row := range rows {
		msg, _ := row[fieldMessage].(string)
		if strings.HasPrefix(msg, "fault-record-") {
			faultCount++
		}
	}
	assert.Equal(t, 3, faultCount, "all 3 fault records must survive non-fault rotation")

	// Query online/flushed host offline1: 0 pending, 5 dropped (from earlier rotation before flush).
	args1 := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyState, logStatePending}},
		{Name: pipeOpLimit, Args: []string{limitKeyHost, "offline1.example.invalid"}},
	})
	resp1, err := handleLogRecent(nil, args1)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp1.Status)
	data1, ok := resp1.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, 0, data1[fieldPendingCount])
	assert.Equal(t, 0, data1[fieldCount])

	// Plain show log recent (no state/host pipe) also carries pending-count and dropped-count when targets exist.
	plainResp, err := handleLogRecent(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, plainResp.Status)
	plainData, ok := plainResp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, 10, plainData[fieldPendingCount])
	assert.Equal(t, uint64(10), plainData[fieldDroppedCount], "aggregate dropped-count sums both offline targets")

	// Unknown host is refused with an operator error naming the configured hosts.
	badHostArgs := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyState, logStatePending}},
		{Name: pipeOpLimit, Args: []string{limitKeyHost, "unknown.example.invalid"}},
	})
	badHostResp, err := handleLogRecent(nil, badHostArgs)
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, badHostResp.Status)
	assert.Contains(t, badHostResp.Error, "offline1.example.invalid:514")

	// Unknown state is refused.
	badStateArgs := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyState, "flushed"}},
	})
	badStateResp, err := handleLogRecent(nil, badStateArgs)
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, badStateResp.Status)
	assert.Contains(t, badStateResp.Error, "pending")
}
