// Design: docs/architecture/config/environment.md -- multi-host syslog fan-out and offline pending buffer flush
// Related: syslog.go -- syslogDispatcher, SetSyslogResolver, FlushSyslogNow
// Related: ring.go -- LogRing, PendingSnapshot, targetStats

package slogutil

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: AC-9, AC-11 -- multi-host syslog binds each collector with its
// explicit source-address, delivers immediately to online collectors, buffers
// entries in LogRing for offline/unresolved collectors (without reading
// /etc/resolv.conf), and flushes buffered entries in chronological order once
// the offline collector comes online.
// PREVENTS: offline syslog collector dropping early logs, blocking online
// collectors, or silently falling back to /etc/resolv.conf.
func TestSystemLogMultiHostSyslogBuffersAndFlushesOnOnline(t *testing.T) {
	clearSyslogEnv(t)
	t.Cleanup(ResetLevelRegistry)
	t.Cleanup(func() { SetSyslogResolver(nil) })

	// Collector 1 starts online immediately on 127.0.0.1 with explicit source 127.0.0.1.
	collector1, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = collector1.Close() })
	c1Addr, ok := collector1.LocalAddr().(*net.UDPAddr)
	require.True(t, ok)

	// Collector 2 starts offline (hostname collector2.example unresolved until brought online).
	collector2, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = collector2.Close() })
	c2Addr, ok := collector2.LocalAddr().(*net.UDPAddr)
	require.True(t, ok)

	var collector2Online atomic.Bool
	SetSyslogResolver(func(_ context.Context, host string) ([]netip.Addr, error) {
		if host != "collector2.example" || !collector2Online.Load() {
			return nil, errors.New("collector offline")
		}
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	})

	globalLogRing.Reset()
	t.Setenv("ze.log", "info")
	resetEnvCache(t)

	cfg := DefaultSystemLogConfig()
	cfg.Configured = true
	cfg.Level = "info"
	cfg.Buffer = BufferConfig{MaxEntries: 256, MaxMemory: 262144}
	cfg.Stderr.Enabled = false
	cfg.Syslog = SyslogOutputConfig{
		Enabled:  true,
		Facility: "daemon",
		Hosts: []SyslogHostConfig{
			{
				Address:       "127.0.0.1",
				Port:          uint16(c1Addr.Port), //nolint:gosec // Ephemeral UDP port fits uint16.
				SourceAddress: "127.0.0.1",
			},
			{
				Address:       "collector2.example",
				Port:          uint16(c2Addr.Port), //nolint:gosec // Ephemeral UDP port fits uint16.
				SourceAddress: "auto",
				Facility:      "local6",
			},
		},
	}
	ApplySystemLogConfig(&cfg)

	logger := Logger("bgp.peer")
	const totalEntries = 10
	for i := range totalEntries {
		if i%3 == 0 {
			logger.Warn("multi-host-entry-" + strconv.Itoa(i))
		} else {
			logger.Info("multi-host-entry-" + strconv.Itoa(i))
		}
	}

	require.NoError(t, FlushSyslogNow(t.Context()))

	// Collector 1 must receive all 10 entries in chronological order from source 127.0.0.1.
	c1Msgs := readUDPDatagrams(t, collector1, totalEntries)
	for i := range totalEntries {
		assert.Contains(t, c1Msgs[i], "multi-host-entry-"+strconv.Itoa(i), "collector 1 order mismatch at %d", i)
	}

	// Collector 1 has 0 pending; Collector 2 still has all 10 entries buffered in LogRing.
	c1Target := net.JoinHostPort("127.0.0.1", strconv.Itoa(c1Addr.Port))
	c2Target := net.JoinHostPort("collector2.example", strconv.Itoa(c2Addr.Port))

	c1Pending, c1Dropped, ok := globalLogRing.targetStats(c1Target)
	require.True(t, ok)
	assert.Equal(t, 0, c1Pending)
	assert.Equal(t, uint64(0), c1Dropped)

	c2Pending, c2Dropped, ok := globalLogRing.targetStats(c2Target)
	require.True(t, ok)
	assert.Equal(t, totalEntries, c2Pending)
	assert.Equal(t, uint64(0), c2Dropped)

	// Bring collector 2 online and flush: all 10 buffered entries must arrive
	// in chronological order carrying local6 facility (22*8 = 176 + severity).
	collector2Online.Store(true)
	require.NoError(t, FlushSyslogNow(t.Context()))

	c2Msgs := readUDPDatagrams(t, collector2, totalEntries)
	for i := range totalEntries {
		assert.Contains(t, c2Msgs[i], "multi-host-entry-"+strconv.Itoa(i), "collector 2 chronological flush mismatch at %d", i)
		if i%3 == 0 {
			assert.True(t, strings.HasPrefix(c2Msgs[i], "<180>"), "local6 warning PRI want <180>, got %q", c2Msgs[i])
		} else {
			assert.True(t, strings.HasPrefix(c2Msgs[i], "<182>"), "local6 info PRI want <182>, got %q", c2Msgs[i])
		}
	}

	c2PendingAfter, _, ok := globalLogRing.targetStats(c2Target)
	require.True(t, ok)
	assert.Equal(t, 0, c2PendingAfter, "pending count must drop to 0 after chronological flush")
}

// VALIDATES: unresolved remote syslog hostnames never call /etc/resolv.conf
// when no Ze DNS resolver is installed; instead they fail with
// ErrSyslogHostnameUnresolved so LogRing buffers records cleanly.
func TestSyslogHostnameWithoutResolverNeverReadsHostDNS(t *testing.T) {
	SetSyslogResolver(nil)
	src, err := ParseSyslogSource("auto")
	require.NoError(t, err)

	_, err = DialSyslogUDP("syslog.example.invalid:514", src, 24, "ze")
	require.ErrorIs(t, err, ErrSyslogHostnameUnresolved)
}

func readUDPDatagrams(t *testing.T, conn net.PacketConn, count int) []string {
	t.Helper()
	out := make([]string, 0, count)
	buf := make([]byte, 65535)
	for i := range count {
		require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
		n, _, err := conn.ReadFrom(buf)
		require.NoError(t, err, "timed out reading datagram %d/%d", i+1, count)
		out = append(out, string(buf[:n]))
	}
	return out
}
