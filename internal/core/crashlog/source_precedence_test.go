// Design: docs/architecture/diagnostics/crash-capture.md -- crashlog ze.log.destination and ze.log.source-address precedence

package crashlog

import (
	"bytes"
	"log/syslog"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/env"
)

// VALIDATES: AC-8 -- ze.log.destination and ze.log.source-address obey
// CLI > env > default precedence for crashlog syslog dialing, binding from the
// CLI-selected source IP and rejecting listener / source-listener values with
// a warning naming ze.log.source-address.
// PREVENTS: OS env overriding CLI --log-destination / --log-source-address or
// crashlog accepting listener-only Option A values on syslog.
func TestCrashlogAndLogSourceAddressPrecedence(t *testing.T) {
	t.Cleanup(func() {
		env.ClearCLI()
		env.ResetCache()
	})

	var lc net.ListenConfig
	conn, err := lc.ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	collectorAddr := conn.LocalAddr().String()

	// OS env holds a non-working destination and invalid listener source.
	t.Setenv("ZE_LOG_DESTINATION", "192.0.2.254:514")
	t.Setenv("ZE_LOG_SOURCE_ADDRESS", "listener")
	env.ClearCLI()
	env.ResetCache()

	// Without CLI override, listener source must be refused with warning.
	var warnBuf bytes.Buffer
	w := dialCrashSyslog(env.Get("ze.log.destination"), env.Get("ze.log.source-address"), syslog.LOG_WARNING|syslog.LOG_DAEMON, &warnBuf)
	assert.Nil(t, w, "listener source must open no socket")
	assert.Contains(t, warnBuf.String(), "ze.log.source-address")

	// CLI override beats OS env for both destination and source-address.
	env.SetCLI("ze.log.destination", collectorAddr)
	env.SetCLI("ze.log.source-address", "127.0.0.1")

	assert.Equal(t, collectorAddr, env.Get("ze.log.destination"))
	assert.Equal(t, "127.0.0.1", env.Get("ze.log.source-address"))

	warnBuf.Reset()
	w = dialCrashSyslog(env.Get("ze.log.destination"), env.Get("ze.log.source-address"), syslog.LOG_WARNING|syslog.LOG_DAEMON, &warnBuf)
	require.NotNil(t, w, "CLI-overridden host destination and 127.0.0.1 source must dial cleanly (warn=%q)", warnBuf.String())
	t.Cleanup(func() { _ = w.Close() })
	assert.Empty(t, warnBuf.String())

	require.NoError(t, w.Warning("crashlog-precedence-probe"))
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*time.Second)))
	buf := make([]byte, 2048)
	n, remote, readErr := conn.ReadFrom(buf)
	require.NoError(t, readErr)
	assert.Contains(t, string(buf[:n]), "crashlog-precedence-probe")
	udpRemote, ok := remote.(*net.UDPAddr)
	require.True(t, ok)
	assert.Equal(t, "127.0.0.1", udpRemote.IP.String())
}
