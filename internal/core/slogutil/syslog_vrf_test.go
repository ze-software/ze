// Design: docs/architecture/config/environment.md -- VRF-bound syslog dialing, ordered buffering, and wake
// Related: syslog.go -- ErrSyslogDeviceAbsent, SyslogPendingDevice, WakePendingSyslogInstance

package slogutil

import (
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/network/source"
)

const testVRFMgmt = "mgmt"

// TestDialSyslogUDPConnAbsentVRFFailsWithoutFallback verifies that a named VRF
// collector refuses to dial when its VRF device is absent (without falling back
// to the default instance) and enforces local source-address family checks.
func TestDialSyslogUDPConnAbsentVRFFailsWithoutFallback(t *testing.T) {
	autoSrc, err := ParseSyslogSource("auto")
	require.NoError(t, err)

	_, dialErr := dialSyslogUDPConnInDeviceWith("127.0.0.1:514", autoSrc, "nonexistent-syslog-vrf", defaultSyslogDeviceIndex)
	require.Error(t, dialErr)
	require.ErrorIs(t, dialErr, ErrSyslogDeviceAbsent)

	v4Src, err := ParseSyslogSource("127.0.0.1")
	require.NoError(t, err)
	_, famErr := dialSyslogUDPConnInDeviceWith("[::1]:514", v4Src, testVRFMgmt, func(string) (int, error) {
		return 11, nil
	})
	require.Error(t, famErr)
	require.ErrorIs(t, famErr, source.ErrSourceFamilyMismatch)
}

// TestSyslogVRFAbsentBuffersAndWakeFlushesInOrder proves records emitted while
// a collector's VRF device is absent enter SyslogPendingDevice without default
// fallback, buffer in strict order inside LogRing, and flush immediately when
// WakePendingSyslogInstance runs.
func TestSyslogVRFAbsentBuffersAndWakeFlushesInOrder(t *testing.T) {
	clearSyslogEnv(t)
	globalLogRing.Reset()
	t.Cleanup(ResetLevelRegistry)

	collector, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = collector.Close() })
	cAddr, ok := collector.LocalAddr().(*net.UDPAddr)
	require.True(t, ok)

	var vrfReady atomic.Bool
	var defaultFallbackAttempted atomic.Bool
	t.Cleanup(setSyslogTestOps(
		func(addr string, _ source.SourceAddress, instance string) (net.Conn, error) {
			if instance != testVRFMgmt {
				defaultFallbackAttempted.Store(true)
				return nil, errors.New("unexpected non-VRF dial attempt")
			}
			if !vrfReady.Load() {
				return nil, ErrSyslogDeviceAbsent
			}
			return (&net.Dialer{}).DialContext(t.Context(), "udp4", addr)
		},
		func(device string) (int, error) {
			if device == testVRFMgmt && vrfReady.Load() {
				return 41, nil
			}
			return 0, errors.New("no such interface")
		},
	))

	cfg := DefaultSystemLogConfig()
	cfg.Configured = true
	cfg.Level = levelDebug
	cfg.Syslog.Enabled = true
	cfg.Syslog.Hosts = []SyslogHostConfig{{
		Address:         "127.0.0.1",
		Port:            uint16(cAddr.Port), //nolint:gosec // Test listener port fits uint16.
		SourceAddress:   "127.0.0.1",
		NetworkInstance: testVRFMgmt,
	}}
	ApplySystemLogConfig(&cfg)

	targetID := net.JoinHostPort("127.0.0.1", strconv.Itoa(cAddr.Port))
	log := Logger("vrf.syslog.wake")
	log.Info("vrf-buffered-1")
	log.Warn("vrf-buffered-2")
	log.Error("vrf-buffered-3")

	require.NoError(t, FlushSyslogNow(t.Context()))
	assert.False(t, defaultFallbackAttempted.Load(), "missing VRF device must never fall back to default instance")

	pending := PendingSyslogTargets()
	require.Len(t, pending, 1)
	assert.Equal(t, targetID, pending[0].Target)
	assert.Equal(t, testVRFMgmt, pending[0].NetworkInstance)
	assert.Equal(t, SyslogPendingDevice, pending[0].State)
	assert.Equal(t, 3, pending[0].PendingCount)
	assert.Equal(t, missingDeviceFixText(), pending[0].Fix)

	// Make VRF device available and wake without waiting for timer backoff.
	vrfReady.Store(true)
	WakePendingSyslogInstance(testVRFMgmt)

	var packets []string
	var pktMu sync.Mutex
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buf := make([]byte, 4096)
		_ = collector.SetReadDeadline(time.Now().Add(3 * time.Second))
		for {
			n, _, readErr := collector.ReadFrom(buf)
			if readErr != nil {
				return
			}
			pktMu.Lock()
			packets = append(packets, string(buf[:n]))
			count := len(packets)
			pktMu.Unlock()
			if count >= 3 {
				return
			}
		}
	}()

	require.Eventually(t, func() bool {
		return len(PendingSyslogTargets()) == 0
	}, 2*time.Second, 20*time.Millisecond)

	<-readDone
	pktMu.Lock()
	gotPackets := append([]string(nil), packets...)
	pktMu.Unlock()
	require.GreaterOrEqual(t, len(gotPackets), 3)

	idx1 := indexContaining(gotPackets, "vrf-buffered-1")
	idx2 := indexContaining(gotPackets, "vrf-buffered-2")
	idx3 := indexContaining(gotPackets, "vrf-buffered-3")
	require.NotEqual(t, -1, idx1)
	require.NotEqual(t, -1, idx2)
	require.NotEqual(t, -1, idx3)
	assert.Less(t, idx1, idx2)
	assert.Less(t, idx2, idx3)
}

// TestSyslogVRFRuntimeLossBuffersAndRecreateFlushesInOrder verifies runtime VRF
// device deletion transitions the target to SyslogPendingDevice, closes any
// stale socket, buffers records in order, and flushes on WakePendingSyslogInstance
// once the recreated device gets a new ifindex.
func TestSyslogVRFRuntimeLossBuffersAndRecreateFlushesInOrder(t *testing.T) {
	clearSyslogEnv(t)
	globalLogRing.Reset()
	t.Cleanup(ResetLevelRegistry)

	var devIndex atomic.Int32
	devIndex.Store(10)
	var writeFailENODEV atomic.Bool

	var mu sync.Mutex
	var conns []*scriptedSyslogConn
	var delivered []string
	var dialInstances []string

	t.Cleanup(setSyslogTestOps(
		func(_ string, _ source.SourceAddress, instance string) (net.Conn, error) {
			idx := int(devIndex.Load())
			if idx == 0 {
				return nil, ErrSyslogDeviceAbsent
			}
			c := &scriptedSyslogConn{
				ifindex:    idx,
				failWrite:  &writeFailENODEV,
				onWriteMsg: func(msg string) { mu.Lock(); delivered = append(delivered, msg); mu.Unlock() },
			}
			mu.Lock()
			dialInstances = append(dialInstances, instance)
			conns = append(conns, c)
			mu.Unlock()
			return c, nil
		},
		func(device string) (int, error) {
			if device != testVRFMgmt {
				return 0, errors.New("unexpected device")
			}
			idx := int(devIndex.Load())
			if idx == 0 {
				return 0, errors.New("no such interface")
			}
			return idx, nil
		},
	))

	cfg := DefaultSystemLogConfig()
	cfg.Configured = true
	cfg.Level = levelDebug
	cfg.Syslog.Enabled = true
	cfg.Syslog.Hosts = []SyslogHostConfig{{
		Address:         "192.0.2.99",
		Port:            514,
		SourceAddress:   "auto",
		NetworkInstance: testVRFMgmt,
	}}
	ApplySystemLogConfig(&cfg)

	log := Logger("vrf.syslog.recreate")
	log.Info("before-loss")
	require.NoError(t, FlushSyslogNow(t.Context()))
	require.Empty(t, PendingSyslogTargets())

	// Delete the VRF device while caught up: socket closes and state turns SyslogPendingDevice.
	writeFailENODEV.Store(true)
	devIndex.Store(0)
	require.NoError(t, FlushSyslogNow(t.Context()))

	pending := PendingSyslogTargets()
	require.Len(t, pending, 1)
	assert.Equal(t, SyslogPendingDevice, pending[0].State)
	assert.Equal(t, testVRFMgmt, pending[0].NetworkInstance)

	mu.Lock()
	require.Len(t, conns, 1)
	firstConn := conns[0]
	mu.Unlock()
	assert.True(t, firstConn.closed.Load(), "old VRF socket must close when device disappears")

	// Emit records while VRF device is absent; they remain buffered in order.
	log.Warn("during-loss-1")
	log.Error("during-loss-2")
	require.NoError(t, FlushSyslogNow(t.Context()))

	pending = PendingSyslogTargets()
	require.Len(t, pending, 1)
	assert.Equal(t, 2, pending[0].PendingCount)

	// Recreate VRF device with a new kernel ifindex and trigger vrffollow wake.
	writeFailENODEV.Store(false)
	devIndex.Store(25)
	WakePendingSyslogInstance(testVRFMgmt)

	require.Eventually(t, func() bool {
		return len(PendingSyslogTargets()) == 0
	}, 2*time.Second, 20*time.Millisecond)

	mu.Lock()
	gotDelivered := append([]string(nil), delivered...)
	gotConns := append([]*scriptedSyslogConn(nil), conns...)
	gotDialInstances := append([]string(nil), dialInstances...)
	mu.Unlock()

	for _, inst := range gotDialInstances {
		assert.Equal(t, testVRFMgmt, inst)
	}
	require.Len(t, gotConns, 2)
	assert.Equal(t, 10, gotConns[0].ifindex)
	assert.Equal(t, 25, gotConns[1].ifindex)

	idxBefore := indexContaining(gotDelivered, "before-loss")
	idxLoss1 := indexContaining(gotDelivered, "during-loss-1")
	idxLoss2 := indexContaining(gotDelivered, "during-loss-2")
	require.NotEqual(t, -1, idxBefore)
	require.NotEqual(t, -1, idxLoss1)
	require.NotEqual(t, -1, idxLoss2)
	assert.Less(t, idxBefore, idxLoss1)
	assert.Less(t, idxLoss1, idxLoss2)
}

func indexContaining(items []string, substr string) int {
	for i, item := range items {
		if strings.Contains(item, substr) {
			return i
		}
	}
	return -1
}

type scriptedSyslogConn struct {
	ifindex    int
	failWrite  *atomic.Bool
	closed     atomic.Bool
	onWriteMsg func(string)
}

func (c *scriptedSyslogConn) Read([]byte) (int, error)         { return 0, net.ErrClosed }
func (c *scriptedSyslogConn) Close() error                     { c.closed.Store(true); return nil }
func (c *scriptedSyslogConn) LocalAddr() net.Addr              { return &net.UDPAddr{} }
func (c *scriptedSyslogConn) RemoteAddr() net.Addr             { return &net.UDPAddr{} }
func (c *scriptedSyslogConn) SetDeadline(time.Time) error      { return nil }
func (c *scriptedSyslogConn) SetReadDeadline(time.Time) error  { return nil }
func (c *scriptedSyslogConn) SetWriteDeadline(time.Time) error { return nil }
func (c *scriptedSyslogConn) Write(p []byte) (int, error) {
	if c.failWrite != nil && c.failWrite.Load() {
		return 0, syscall.ENODEV
	}
	if c.onWriteMsg != nil {
		c.onWriteMsg(string(p))
	}
	return len(p), nil
}
