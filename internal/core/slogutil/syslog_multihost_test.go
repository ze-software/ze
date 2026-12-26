// Design: docs/architecture/config/environment.md -- multi-host syslog fan-out and offline pending buffer flush
// Related: syslog.go -- syslogDispatcher, FlushSyslogNow, PendingSyslogTargets
// Related: ring.go -- LogRing, PendingSnapshot, targetStats

package slogutil

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/network/source"
	"github.com/ze-software/ze/internal/core/opererr"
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
	restoreDNS := source.RegisterDNSClient(source.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
		if name != "collector2.example" || !collector2Online.Load() {
			return nil, 0, "SERVFAIL", errors.New("collector offline")
		}
		if qtype == source.DNSTypeA {
			return []string{"127.0.0.1"}, 60, "NOERROR", nil
		}
		return nil, 0, "NOERROR", nil
	}))
	t.Cleanup(restoreDNS)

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
// when no Ze DNS client is registered; instead they fail with
// ErrSyslogHostnameUnresolved wrapping the structured *opererr.Error
// no-DNS-server refusal so LogRing buffers records cleanly.
func TestSyslogHostnameWithoutResolverNeverReadsHostDNS(t *testing.T) {
	restoreDNS := source.RegisterDNSClient(nil)
	t.Cleanup(restoreDNS)
	src, err := ParseSyslogSource("auto")
	require.NoError(t, err)

	_, err = DialSyslogUDP("syslog.example.invalid:514", src, 24, "ze")
	require.ErrorIs(t, err, ErrSyslogHostnameUnresolved)
	opErr, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "expected structured *opererr.Error no-DNS-server refusal, got %T: %v", err, err)
	assert.Contains(t, opErr.Problem(), "syslog.example.invalid")
	assert.Contains(t, opErr.Problem(), "no DNS server")
	assert.Contains(t, opErr.Fix(), "system name-server")
}

// VALIDATES: AC-18 -- two remote syslog hosts (one reachable IP and one pending
// hostname before Ze's DNS client is ready): the reachable host receives
// entries immediately, the pending host buffers in LogRing and exposes
// SyslogPendingDNS + NoDNSServer status, once Ze's DNS client registers the
// hostname resolves and buffered entries flush in chronological order clearing
// pending status, and an unreachable third host rotates oldest non-fault
// debug/info entries before warn/error faults under max-entries/max-memory.
// PREVENTS: syslog hostnames reading /etc/resolv.conf, dropping early-boot
// logs, leaving pending status stuck after flush, or rotating faults before
// info entries under memory pressure.
func TestSyslogHostnameBuffersAndFlushes(t *testing.T) {
	clearSyslogEnv(t)
	t.Cleanup(ResetLevelRegistry)
	t.Cleanup(ResetSystemLogConfig)

	restoreDNS := source.RegisterDNSClient(nil)
	t.Cleanup(restoreDNS)

	reachable, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = reachable.Close() })
	reachAddr, ok := reachable.LocalAddr().(*net.UDPAddr)
	require.True(t, ok)

	delayed, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = delayed.Close() })
	delayAddr, ok := delayed.LocalAddr().(*net.UDPAddr)
	require.True(t, ok)

	globalLogRing.Reset()
	t.Setenv("ze.log", "info")
	resetEnvCache(t)

	cfg := DefaultSystemLogConfig()
	cfg.Configured = true
	cfg.Level = "info"
	cfg.Buffer = BufferConfig{MaxEntries: 12, MaxMemory: 65536}
	cfg.Stderr.Enabled = false
	cfg.Syslog = SyslogOutputConfig{
		Enabled:  true,
		Facility: "daemon",
		Hosts: []SyslogHostConfig{
			{
				Address:       "127.0.0.1",
				Port:          uint16(reachAddr.Port), //nolint:gosec // Ephemeral UDP port fits uint16.
				SourceAddress: "127.0.0.1",
			},
			{
				Address:       "delayed.syslog.invalid",
				Port:          uint16(delayAddr.Port), //nolint:gosec // Ephemeral UDP port fits uint16.
				SourceAddress: "auto",
			},
			{
				Address:       "never-online.syslog.invalid",
				Port:          514,
				SourceAddress: "auto",
			},
		},
	}
	ApplySystemLogConfig(&cfg)

	logger := Logger("daemon.startup")
	// Emit 4 entries before DNS is ready: 2 warn/error faults + 2 info entries.
	logger.Warn("boot-fault-0")
	logger.Info("boot-info-1")
	logger.Error("boot-fault-2")
	logger.Info("boot-info-3")

	require.NoError(t, FlushSyslogNow(t.Context()))

	// Reachable IP collector received all 4 entries immediately.
	reachMsgs := readUDPDatagrams(t, reachable, 4)
	assert.Contains(t, reachMsgs[0], "boot-fault-0")
	assert.Contains(t, reachMsgs[1], "boot-info-1")
	assert.Contains(t, reachMsgs[2], "boot-fault-2")
	assert.Contains(t, reachMsgs[3], "boot-info-3")

	// Pending hostname collectors are reported awaiting DNS with NoDNSServer=true.
	pendingBefore := PendingSyslogTargets()
	require.Len(t, pendingBefore, 2)
	byHost := make(map[string]SyslogTargetPendingStatus, len(pendingBefore))
	for _, st := range pendingBefore {
		byHost[st.Host] = st
	}
	delayedSt, ok := byHost["delayed.syslog.invalid"]
	require.True(t, ok)
	assert.Equal(t, SyslogPendingDNS, delayedSt.State)
	assert.True(t, delayedSt.NoDNSServer)
	assert.Equal(t, 4, delayedSt.PendingCount)
	assert.Contains(t, delayedSt.Fix, "system name-server")

	// Register Ze's DNS client resolving delayed.syslog.invalid (never-online stays NXDOMAIN).
	restoreReadyDNS := source.RegisterDNSClient(source.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
		if name == "delayed.syslog.invalid" {
			if qtype == source.DNSTypeA {
				return []string{"127.0.0.1"}, 60, "NOERROR", nil
			}
			return nil, 0, "NOERROR", nil
		}
		return nil, 0, "NXDOMAIN", nil
	}))
	t.Cleanup(restoreReadyDNS)

	WakePendingSyslogDNS()
	require.NoError(t, FlushSyslogNow(t.Context()))

	// Delayed host receives all 4 buffered entries in chronological order.
	delayMsgs := readUDPDatagrams(t, delayed, 4)
	assert.Contains(t, delayMsgs[0], "boot-fault-0")
	assert.Contains(t, delayMsgs[1], "boot-info-1")
	assert.Contains(t, delayMsgs[2], "boot-fault-2")
	assert.Contains(t, delayMsgs[3], "boot-info-3")

	// Pending status clears for delayed.syslog.invalid while never-online remains pending.
	pendingAfter := PendingSyslogTargets()
	require.Len(t, pendingAfter, 1)
	assert.Equal(t, "never-online.syslog.invalid", pendingAfter[0].Host)
	assert.Equal(t, SyslogPendingDNS, pendingAfter[0].State)
	assert.False(t, pendingAfter[0].NoDNSServer)

	// Push 14 more info entries (> max-entries 12) so never-online rotates
	// oldest non-fault info entries before the 2 earlier warn/error faults.
	for i := range 14 {
		logger.Info("overflow-info-" + strconv.Itoa(i))
	}
	require.NoError(t, FlushSyslogNow(t.Context()))

	retained, pendingCount, droppedCount, snapErr := globalLogRing.PendingSnapshot(0, "", "", "", "never-online.syslog.invalid")
	require.NoError(t, snapErr)
	assert.Equal(t, 12, pendingCount)
	assert.Equal(t, uint64(6), droppedCount, "18 total logged - 12 retained = 6 dropped")
	var foundFault0, foundFault2 bool
	for _, entry := range retained {
		if entry.Message == "boot-fault-0" {
			foundFault0 = true
		}
		if entry.Message == "boot-fault-2" {
			foundFault2 = true
		}
	}
	assert.True(t, foundFault0, "earliest warn fault must survive info rotation")
	assert.True(t, foundFault2, "earliest error fault must survive info rotation")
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
