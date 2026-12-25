// Design: docs/architecture/config/environment.md -- syslog source-address handling
// Related: syslog.go -- ClassifySyslogDestination, ParseSyslogSource, DialSyslogUDP, newSyslogHandler
// Related: slogutil.go -- ApplyLogConfig, LogConfigEntries

package slogutil

import (
	"bytes"
	"errors"
	"log/slog"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network/source"
)

// failingConn returns an error on the first Write so the test verifies that
// SyslogUDPWriter redials with the same SourceAddress after a write failure.
type failingConn struct {
	net.Conn
	failOnce atomic.Bool
}

func (c *failingConn) Write(p []byte) (int, error) {
	if c.failOnce.CompareAndSwap(true, false) {
		return 0, errors.New("simulated write failure")
	}
	return c.Conn.Write(p)
}

// VALIDATES: AC-32 -- a host syslog destination dials through source.DialUDP
// with the configured source address, reconnects with the same source after a
// failed write, opens no socket for absent/unspecified/invalid/listener sources
// or stdout/stderr/syslog destinations, and falls back to stderr.
// PREVENTS: silent OS-chosen source addresses or sockets opened without a source.
func TestSyslogSource(t *testing.T) {
	t.Run("classify destination", func(t *testing.T) {
		assert.Equal(t, SyslogDestLocal, ClassifySyslogDestination(""))
		assert.Equal(t, SyslogDestUnix, ClassifySyslogDestination("/dev/log"))
		assert.Equal(t, SyslogDestIgnore, ClassifySyslogDestination("stdout"))
		assert.Equal(t, SyslogDestIgnore, ClassifySyslogDestination("stderr"))
		assert.Equal(t, SyslogDestIgnore, ClassifySyslogDestination("syslog"))
		assert.Equal(t, SyslogDestHost, ClassifySyslogDestination("127.0.0.1:514"))
		assert.Equal(t, SyslogDestHost, ClassifySyslogDestination("collector.example:514"))
	})

	t.Run("unusable source opens no socket and falls back to stderr", func(t *testing.T) {
		listener, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
		require.NoError(t, err)
		t.Cleanup(func() { _ = listener.Close() })

		for _, rawSrc := range []string{"", "0.0.0.0", "::", "::0", "::ffff:0:0", "not-an-ip", "listener"} {
			t.Run("src="+rawSrc, func(t *testing.T) {
				clearSyslogEnv(t)
				t.Setenv("ze.log.destination", listener.LocalAddr().String())
				t.Setenv("ze.log.source-address", rawSrc)
				resetEnvCache(t)

				h := newSyslogHandler(&slog.HandlerOptions{Level: slog.LevelInfo}, "test.syslog")
				require.IsType(t, &slog.TextHandler{}, h, "must fall back to stderr text handler")

				require.NoError(t, listener.SetReadDeadline(time.Now().Add(50*time.Millisecond)))
				var buf [128]byte
				_, _, readErr := listener.ReadFrom(buf[:])
				var netErr net.Error
				require.ErrorAs(t, readErr, &netErr)
				assert.True(t, netErr.Timeout(), "no datagram may reach collector for source %q", rawSrc)
			})
		}
	})

	t.Run("stdout stderr syslog destinations open no socket", func(t *testing.T) {
		for _, dest := range []string{"stdout", "stderr", "syslog"} {
			clearSyslogEnv(t)
			t.Setenv("ze.log.destination", dest)
			t.Setenv("ze.log.source-address", "")
			resetEnvCache(t)

			h := newSyslogHandler(&slog.HandlerOptions{Level: slog.LevelInfo}, "test.syslog")
			require.IsType(t, &slog.TextHandler{}, h)
		}
	})

	t.Run("bound source reaches collector", func(t *testing.T) {
		listener, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
		require.NoError(t, err)
		t.Cleanup(func() { _ = listener.Close() })

		clearSyslogEnv(t)
		globalLogRing.Reset()
		t.Setenv("ze.log.destination", listener.LocalAddr().String())
		t.Setenv("ze.log.source-address", "127.0.0.1")
		resetEnvCache(t)
		t.Cleanup(ResetLevelRegistry)

		logger := Logger("test.syslog.bound")
		logger.Warn("bound-line")
		require.NoError(t, FlushSyslogNow(t.Context()))

		require.NoError(t, listener.SetReadDeadline(time.Now().Add(5*time.Second)))
		buf := make([]byte, 2048)
		n, remote, readErr := listener.ReadFrom(buf)
		require.NoError(t, readErr)
		udpRemote, ok := remote.(*net.UDPAddr)
		require.True(t, ok)
		assert.Equal(t, "127.0.0.1", udpRemote.IP.String())
		assert.Contains(t, string(buf[:n]), "bound-line")
	})

	t.Run("reconnect after failed write keeps source", func(t *testing.T) {
		listener, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
		require.NoError(t, err)
		t.Cleanup(func() { _ = listener.Close() })

		src, err := ParseSyslogSource("127.0.0.1")
		require.NoError(t, err)
		writer, err := DialSyslogUDP(listener.LocalAddr().String(), src, 24, "ze")
		require.NoError(t, err)
		t.Cleanup(func() { _ = writer.Close() })

		var dialedSources []source.SourceAddress
		origDial := writer.dial
		writer.dial = func(addr string, s source.SourceAddress) (net.Conn, error) {
			dialedSources = append(dialedSources, s)
			return origDial(addr, s)
		}

		fc := &failingConn{Conn: writer.conn}
		fc.failOnce.Store(true)
		writer.conn = fc

		require.NoError(t, writer.Warning("after-reconnect"))
		require.Len(t, dialedSources, 1)
		assert.Equal(t, src, dialedSources[0])

		require.NoError(t, listener.SetReadDeadline(time.Now().Add(5*time.Second)))
		buf := make([]byte, 2048)
		n, remote, readErr := listener.ReadFrom(buf)
		require.NoError(t, readErr)
		udpRemote, ok := remote.(*net.UDPAddr)
		require.True(t, ok)
		assert.Equal(t, "127.0.0.1", udpRemote.IP.String())
		assert.Contains(t, string(buf[:n]), "after-reconnect")
	})
}

// VALIDATES: ApplySystemLogConfig configures per-host syslog source-address
// and SystemLogEnvEntries exports level and facility settings cleanly.
// PREVENTS: syslog host source-address being treated as a subsystem log level
// or dropped from daemon configuration.
func TestApplyLogConfigCarriesSource(t *testing.T) {
	clearSyslogEnv(t)

	cfg := DefaultSystemLogConfig()
	cfg.Configured = true
	cfg.Level = "info"
	cfg.Syslog.Enabled = true
	cfg.Syslog.Facility = "local4"
	cfg.Syslog.Hosts = []SyslogHostConfig{
		{Address: "192.0.2.60", Port: 514, SourceAddress: "192.0.2.1"},
	}

	entries := SystemLogEnvEntries(&cfg)
	assert.Contains(t, entries, "ze.log=info")
	assert.Contains(t, entries, "ze.log.syslog.facility=local4")
	for _, entry := range entries {
		assert.False(t, strings.HasPrefix(entry, "ze.log.source-address=warn"), "source-address must not be treated as a log level")
	}

	var warnings bytes.Buffer
	applySystemLogConfigTo(&cfg, &warnings)
	assert.Empty(t, warnings.String(), "valid host source-address must produce no warning")
	assert.Equal(t, []string{"192.0.2.60:514"}, globalLogRing.SyslogTargets())
}

// VALIDATES: an already-set OS env key for ze.log or ze.log.syslog.facility
// wins over a subsequent ApplySystemLogConfig reload, while an unset key is
// populated.
// PREVENTS: reload overwriting operator-supplied process environment settings.
func TestLogConfigReloadKeepsSetKeys(t *testing.T) {
	clearSyslogEnv(t)
	require.NoError(t, os.Setenv("ze.log.source-address", "198.51.100.1"))
	t.Cleanup(func() { _ = os.Unsetenv("ze.log.source-address") })
	require.NoError(t, os.Setenv("ze.log", "debug"))
	t.Cleanup(func() { _ = os.Unsetenv("ze.log") })
	resetEnvCache(t)

	var warnings bytes.Buffer
	cfg := DefaultSystemLogConfig()
	cfg.Configured = true
	cfg.Level = "warn"
	cfg.Syslog.Facility = "local3"
	applySystemLogConfigTo(&cfg, &warnings)
	assert.Empty(t, warnings.String())
	assert.Equal(t, "198.51.100.1", env.Get("ze.log.source-address"), "already-set OS env key must win")
	assert.Equal(t, "debug", env.Get("ze.log"), "already-set OS env key must win")
	assert.Equal(t, "local3", env.Get(envKeySyslogFacility), "unset key must be populated")

	// A second reload leaves already-set keys intact.
	cfg2 := DefaultSystemLogConfig()
	cfg2.Configured = true
	cfg2.Level = "err"
	cfg2.Syslog.Facility = "local5"
	applySystemLogConfigTo(&cfg2, &warnings)
	assert.Equal(t, "198.51.100.1", env.Get("ze.log.source-address"))
	assert.Equal(t, "debug", env.Get("ze.log"))
	assert.Equal(t, "local3", env.Get(envKeySyslogFacility))
}
