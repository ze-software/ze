//go:build linux

// Design: docs/architecture/config/environment.md -- local syslog daemon without destination or source-address
// Related: syslog.go -- ClassifySyslogDestination, newSyslogHandler

package slogutil

import (
	"bytes"
	"net"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/test/userns"
)

// VALIDATES: AC-16 -- system { log { syslog { enabled true; local; } } } with
// no destination and no ze.log.source-address reaches the local syslog daemon
// over /dev/log.
// PREVENTS: requiring a source-address when no host destination is configured.
func TestSyslogWithoutDestinationReachesLocalDaemon(t *testing.T) {
	if !userns.Enter(t) {
		return
	}

	require.NoError(t, syscall.Mount("tmpfs", "/dev", "tmpfs", 0, "mode=0755"))
	t.Cleanup(func() {
		_ = syscall.Unmount("/dev", syscall.MNT_DETACH)
	})

	addr := &net.UnixAddr{Name: "/dev/log", Net: "unixgram"}
	conn, err := net.ListenUnixgram("unixgram", addr)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	clearSyslogEnv(t)
	var warnings bytes.Buffer
	cfg := DefaultSystemLogConfig()
	cfg.Configured = true
	cfg.Syslog.Enabled = true
	cfg.Syslog.Local = true
	applySystemLogConfigTo(&cfg, &warnings)
	assert.Empty(t, warnings.String())
	t.Cleanup(ResetLevelRegistry)
	t.Cleanup(ResetSystemLogConfig)

	logger := Logger("test.syslog.local")
	logger.Warn("local-daemon-line")

	require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
	buf := make([]byte, 2048)
	n, _, readErr := conn.ReadFrom(buf)
	require.NoError(t, readErr)
	assert.Contains(t, string(buf[:n]), "local-daemon-line")
}
