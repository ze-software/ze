// Design: docs/architecture/bfd.md -- vrffollow device arrival wake for VRF-bound syslog targets
// Design: docs/guide/logging.md -- syslog restart diff and doctor-log-syslog-pending per instance
// Related: listener_follow.go -- syslogWatchedInstances, registerSyslogVRFFollower
// Related: log_restart_report.go -- compareSyslogHosts, describeSyslogTargets
// Related: log_syslog_pending.go -- syncSyslogPendingReports, formatSyslogPendingDiagnostic

package hub

import (
	"log/slog"
	"maps"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/vrffollow"
)

const testHubSyslogVRF = "vrf-syslog-test"

// TestLogRestartReportIncludesSyslogNetworkInstance verifies that
// compareSyslogHosts normalizes default vs "" as equal and flags a
// network-instance change on an existing syslog collector under
// doctor-log-syslog-restart.
func TestLogRestartReportIncludesSyslogNetworkInstance(t *testing.T) {
	t.Cleanup(resetLogRestartReport)

	resetLogRestartReport()
	handler := &capturedLogHandler{}
	logger := slog.New(handler)

	bootCfg := syslogHostCfg(slogutil.SyslogHostConfig{
		Address:         "192.0.2.50",
		Port:            514,
		SourceAddress:   "auto",
		NetworkInstance: "default",
	})
	recordBootSystemLog(bootCfg, bootCfg, "", "", logger)

	// Explicit default and omitted network-instance compare equal.
	sameCfg := syslogHostCfg(slogutil.SyslogHostConfig{
		Address:       "192.0.2.50",
		Port:          514,
		SourceAddress: "auto",
	})
	reconcileLogSyslogRestartReport(sameCfg, logger)
	assert.Empty(t, activeLogSyslogRestartWarnings())
	assert.Empty(t, checkLogSyslogRestart(diagnostic.DoctorCheckContext{}))

	// Moving collector into mgmt raises restart warning naming network-instance.
	vrfCfg := syslogHostCfg(slogutil.SyslogHostConfig{
		Address:         "192.0.2.50",
		Port:            514,
		SourceAddress:   "auto",
		NetworkInstance: "mgmt",
	})
	reconcileLogSyslogRestartReport(vrfCfg, logger)
	warnings := activeLogSyslogRestartWarnings()
	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0], "network-instance mgmt")

	// Restoring default clears the restart report.
	reconcileLogSyslogRestartReport(sameCfg, logger)
	assert.Empty(t, activeLogSyslogRestartWarnings())
}

// TestDoctorLogSyslogPendingDeviceReportAndClear verifies SyslogPendingDevice
// raises an instance-scoped doctor-log-syslog-pending warning naming the VRF
// and MissingDeviceFix, and clears cleanly once resolved.
func TestDoctorLogSyslogPendingDeviceReportAndClear(t *testing.T) {
	t.Cleanup(func() { syncSyslogPendingReports(nil) })

	syncSyslogPendingReports([]slogutil.SyslogTargetPendingStatus{{
		Target:          "192.0.2.50:514",
		Host:            "192.0.2.50",
		NetworkInstance: "mgmt",
		State:           slogutil.SyslogPendingDevice,
		PendingCount:    4,
		Fix:             networkinstance.MissingDeviceFix(),
	}})

	issue, found := findReportWarning(codeDoctorLogSyslogPending, "192.0.2.50:514")
	require.True(t, found)
	assert.Equal(t, "mgmt", issue.NetworkInstance)
	assert.Contains(t, issue.Message, "network-instance mgmt device")
	assert.Contains(t, issue.Message, "4 buffered entries")
	assert.Equal(t, networkinstance.MissingDeviceFix(), issue.Fix)

	// Clearing resolves the instance-scoped warning cleanly.
	syncSyslogPendingReports(nil)
	_, found = findReportWarning(codeDoctorLogSyslogPending, "192.0.2.50:514")
	assert.False(t, found)
}

// TestRegisterSyslogVRFFollowerWakesInstanceOnArrivalAndRecreation verifies that
// syslogWatchedInstances deduplicates named instances and registerSyslogVRFFollower
// wakes the syslog dispatcher via vrffollow whenever the VRF device arrives or
// changes kernel ifindex.
func TestRegisterSyslogVRFFollowerWakesInstanceOnArrivalAndRecreation(t *testing.T) {
	t.Cleanup(slogutil.ResetSystemLogConfig)

	cfg := syslogHostCfg(
		slogutil.SyslogHostConfig{Address: "192.0.2.50", Port: 514, SourceAddress: "auto", NetworkInstance: "default"},
		slogutil.SyslogHostConfig{Address: "192.0.2.51", Port: 514, SourceAddress: "auto", NetworkInstance: testHubSyslogVRF},
		slogutil.SyslogHostConfig{Address: "192.0.2.52", Port: 514, SourceAddress: "auto", NetworkInstance: testHubSyslogVRF},
	)
	assert.Equal(t, []string{testHubSyslogVRF}, syslogWatchedInstances(&cfg))

	var linksMu sync.Mutex
	links := map[string]int{}

	var hookCalls atomic.Int32
	restoreHook := slogutil.SetSyslogPendingHook(func(statuses []slogutil.SyslogTargetPendingStatus) {
		syncSyslogPendingReports(statuses)
		hookCalls.Add(1)
	})
	t.Cleanup(func() {
		restoreHook()
		syncSyslogPendingReports(nil)
	})

	slogutil.ApplySystemLogConfig(&cfg)
	require.NoError(t, slogutil.FlushSyslogNow(t.Context()))
	beforeArrival := hookCalls.Load()

	follower := vrffollow.NewFollower(vrffollow.FollowerInputs{
		Clock:  clock.RealClock{},
		Looked: func(error) {},
		Links: func() (map[string]int, error) {
			linksMu.Lock()
			defer linksMu.Unlock()
			out := make(map[string]int, len(links))
			maps.Copy(out, links)
			return out, nil
		},
	})
	stopFollower := follower.Start()
	defer stopFollower()

	stopSyslogFollow := registerSyslogVRFFollower(follower, &cfg)
	defer stopSyslogFollow()

	// VRF device arrives at ifindex 77: follower wakes syslog dispatcher.
	linksMu.Lock()
	links[testHubSyslogVRF] = 77
	linksMu.Unlock()
	follower.Look()

	require.Eventually(t, func() bool {
		return hookCalls.Load() > beforeArrival
	}, 2*time.Second, 20*time.Millisecond)

	// Device is recreated with a new ifindex 88: follower wakes dispatcher again.
	beforeRecreate := hookCalls.Load()
	linksMu.Lock()
	links[testHubSyslogVRF] = 88
	linksMu.Unlock()
	follower.Look()

	require.Eventually(t, func() bool {
		return hookCalls.Load() > beforeRecreate
	}, 2*time.Second, 20*time.Millisecond)

	issue, found := findReportWarning(codeDoctorLogSyslogPending, "192.0.2.51:514")
	require.True(t, found)
	assert.Equal(t, testHubSyslogVRF, issue.NetworkInstance)
}
