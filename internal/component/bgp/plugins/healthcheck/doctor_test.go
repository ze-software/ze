// Design: docs/architecture/doctor-and-health-checks.md -- unit tests for bgp-healthcheck doctor checks and transient events.
// Related: doctor.go -- runtime and post-config checks for bgp-healthcheck.
// Related: probe.go, hooks.go, ip.go, healthcheck.go -- failure recording and reporting sites.

package healthcheck

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	// The fixtures write compact `nlri` rows, which ze-bgp-conf declares with
	// ze:row-codec "bgp-nlri". The daemon links the codec through bgp/config;
	// this test binary registers it the same way, from the owner's init().
	_ "github.com/ze-software/ze/internal/component/bgp/nlriconfig"
	_ "github.com/ze-software/ze/internal/component/bgp/yang"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	testProbeDNS       = "dns"
	testProbeWeb       = "web"
	testGroupDNS       = "hc-dns"
	testGroupUnused    = "hc-orphan"
	testIfaceLo        = "lo"
	testVIP1           = "192.0.2.10/32"
	testVIP2           = "192.0.2.11/32"
	testPeerIP1        = "10.0.0.1"
	testCodeAttrPrefix = "code="
)

type syncLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncLogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type fakeIssuePublisher struct {
	mu     sync.Mutex
	raised []sdk.Issue
}

func (p *fakeIssuePublisher) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	p.mu.Lock()
	p.raised = append(p.raised, issue)
	p.mu.Unlock()
	return nil
}

func (p *fakeIssuePublisher) ClearIssue(_ context.Context, _, _ string) error {
	return nil
}

func (p *fakeIssuePublisher) issues() []sdk.Issue {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]sdk.Issue, len(p.raised))
	copy(out, p.raised)
	return out
}

type failingIPManager struct {
	mu         sync.Mutex
	addErrs    map[string]error
	removeErrs map[string]error
}

func (m *failingIPManager) AddAddress(_, cidr string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.addErrs[cidr]
}

func (m *failingIPManager) RemoveAddress(_, cidr string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.removeErrs[cidr]
}

func captureHealthcheckLogs(t *testing.T) *syncLogBuffer {
	t.Helper()
	prev := logger()
	buf := &syncLogBuffer{}
	SetLogger(slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { SetLogger(prev) })
	return buf
}

func startTestIssueQueue(t *testing.T) (*fakeIssuePublisher, *issuequeue.Queue) {
	t.Helper()
	pub := &fakeIssuePublisher{}
	q := issuequeue.Start(pub)
	t.Cleanup(q.Stop)
	return pub, q
}

// TestDoctorHealthcheckRegistration verifies that bgp-healthcheck registers its
// post-config doctor check and that its runtime check refuses unknown names.
//
// VALIDATES: AC-54 check registration and Stage 1 runtime check dispatch contract.
// PREVENTS: missing post-config registration or silent acceptance of unknown doctor check names.
func TestDoctorHealthcheckRegistration(t *testing.T) {
	for _, code := range []string{
		codeDoctorBGPHealthcheckDown,
		codeDoctorBGPHealthcheckHookFailed,
		codeDoctorBGPHealthcheckWatchdogFailed,
		codeDoctorBGPHealthcheckGroupUnused,
		codeDoctorBGPHealthcheckIPUnapplied,
	} {
		require.NotNil(t, diagnostic.Lookup(code), "doctor code %s must be registered", code)
	}

	found := false
	for _, check := range registry.PluginDoctorChecks() {
		if check.Name != healthcheckConfigDoctorName {
			continue
		}
		found = true
		assert.Equal(t, "bgp-healthcheck", check.PluginName)
		assert.Equal(t, rpc.DoctorPhasePostConfig, check.Phase)
		assert.Equal(t, []string{codeDoctorBGPHealthcheckGroupUnused}, check.Codes)
		require.NotNil(t, check.Check)
	}
	require.True(t, found, "bgp-healthcheck must register post-config check %s", healthcheckConfigDoctorName)

	mgr := newTestManager()
	_, err := mgr.doctorCheck("nonexistent-check")
	require.Error(t, err)
}

// TestDoctorHealthcheckDownAndTimeout proves AC-51: probes exiting non-zero
// with empty output still record exit status, DOWN and timing-out probes are
// reported with state, last failure, route effect, and fix, DISABLED probes
// are skipped, and recovery clears the finding.
//
// VALIDATES: AC-51 runtime doctor reporting and probe failure recording.
// PREVENTS: silent non-zero exit failures, false warnings on disabled probes, or stale findings after recovery.
func TestDoctorHealthcheckDownAndTimeout(t *testing.T) {
	logs := captureHealthcheckLogs(t)

	// Non-zero exit with empty output must record its exit status and log with AC-51 code.
	silentFail := runProbeCommandDetail(context.Background(), "exit 7", 5)
	assert.False(t, silentFail.ok)
	assert.False(t, silentFail.timedOut)
	assert.Contains(t, silentFail.failure, "exit status 7")
	assert.Contains(t, logs.String(), testCodeAttrPrefix+codeDoctorBGPHealthcheckDown)

	// Timed-out command must record timeout and timedOut=true.
	timeoutRes := runProbeCommandDetail(context.Background(), "sleep 5", 1)
	assert.False(t, timeoutRes.ok)
	assert.True(t, timeoutRes.timedOut)
	assert.Contains(t, timeoutRes.failure, "timed out")

	mgr := newTestManager()

	// Probe 1: DOWN with WithdrawOnDown=true and silent non-zero failure.
	rpDown := &runningProbe{
		config: ProbeConfig{
			Name:           testProbeDNS,
			Group:          testGroupDNS,
			WithdrawOnDown: true,
		},
	}
	rpDown.fsmState.Store(int32(StateDown))
	rpDown.recordProbeResult(silentFail)

	// Probe 2: FALLING and timing out with WithdrawOnDown=false (down-metric degradation).
	rpTimeout := &runningProbe{
		config: ProbeConfig{
			Name:           testProbeWeb,
			Group:          "hc-web",
			WithdrawOnDown: false,
			DownMetric:     1000,
		},
	}
	rpTimeout.fsmState.Store(int32(StateFalling))
	rpTimeout.recordProbeResult(timeoutRes)

	// Probe 3: DISABLED by config -- MUST NOT be reported even if state is DISABLED.
	rpDisabled := &runningProbe{
		config: ProbeConfig{
			Name:    "maint",
			Group:   "hc-maint",
			Disable: true,
		},
	}
	rpDisabled.fsmState.Store(int32(StateDisabled))

	// Probe 4: Healthy UP probe -- MUST NOT be reported.
	rpUp := &runningProbe{
		config: ProbeConfig{
			Name:  "healthy",
			Group: "hc-healthy",
		},
	}
	rpUp.fsmState.Store(int32(StateUp))

	mgr.mu.Lock()
	mgr.probes[rpDown.config.Name] = rpDown
	mgr.probes[rpTimeout.config.Name] = rpTimeout
	mgr.probes[rpDisabled.config.Name] = rpDisabled
	mgr.probes[rpUp.config.Name] = rpUp
	mgr.mu.Unlock()

	findings, err := mgr.doctorCheck(healthcheckRuntimeDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 2)

	// Sorted by probe name: "dns" then "web".
	assert.Equal(t, codeDoctorBGPHealthcheckDown, findings[0].Code)
	assert.Equal(t, string(diagnostic.SeverityWarning), findings[0].Severity)
	assert.Contains(t, findings[0].Message, testProbeDNS)
	assert.Contains(t, findings[0].Message, "DOWN")
	assert.Contains(t, findings[0].Message, "exit status 7")
	assert.Contains(t, findings[0].Message, "withdrawn")
	assert.Equal(t, fixShowHealthcheckPrefix+testProbeDNS, findings[0].Fix)

	assert.Equal(t, codeDoctorBGPHealthcheckDown, findings[1].Code)
	assert.Equal(t, string(diagnostic.SeverityWarning), findings[1].Severity)
	assert.Contains(t, findings[1].Message, testProbeWeb)
	assert.Contains(t, findings[1].Message, "FALLING")
	assert.Contains(t, findings[1].Message, "timed out")
	assert.Contains(t, findings[1].Message, "down-metric 1000")
	assert.Equal(t, fixShowHealthcheckPrefix+testProbeWeb, findings[1].Fix)

	// Recovery clears findings.
	rpDown.fsmState.Store(int32(StateUp))
	rpDown.recordProbeResult(probeResult{ok: true})
	rpTimeout.fsmState.Store(int32(StateUp))
	rpTimeout.recordProbeResult(probeResult{ok: true})

	recovered, err := mgr.doctorCheck(healthcheckRuntimeDoctorName)
	require.NoError(t, err)
	assert.Empty(t, recovered)
}

// TestDoctorHealthcheckHookFailed proves AC-52: a state hook command that exits
// non-zero or times out logs under codeDoctorBGPHealthcheckHookFailed and raises
// a transient event via issuequeue naming probe and hook.
//
// VALIDATES: AC-52 hook failure and timeout logging plus issuequeue event delivery.
// PREVENTS: silent hook failures or missing probe/hook context in doctor recent events.
func TestDoctorHealthcheckHookFailed(t *testing.T) {
	logs := captureHealthcheckLogs(t)
	pub, q := startTestIssueQueue(t)

	// Failing hook command.
	runSingleHookWithTimeout(testProbeDNS, "exit 3", "DOWN", 5*time.Second, q)
	// Timed-out hook command.
	runSingleHookWithTimeout(testProbeWeb, "sleep 5", "UP", 50*time.Millisecond, q)
	// Succeeding hook command raises nothing.
	runSingleHookWithTimeout(testProbeDNS, "true", "UP", 5*time.Second, q)

	q.Flush()

	issues := pub.issues()
	require.Len(t, issues, 2)

	assert.Equal(t, rpc.ReportError, issues[0].Severity)
	assert.Equal(t, codeDoctorBGPHealthcheckHookFailed, issues[0].Code)
	assert.Contains(t, issues[0].Subject, testProbeDNS)
	assert.Contains(t, issues[0].Message, testProbeDNS)
	assert.Contains(t, issues[0].Message, "exit 3")
	assert.Equal(t, fixShowErrors, issues[0].Fix)

	assert.Equal(t, rpc.ReportError, issues[1].Severity)
	assert.Equal(t, codeDoctorBGPHealthcheckHookFailed, issues[1].Code)
	assert.Contains(t, issues[1].Subject, testProbeWeb)
	assert.Contains(t, issues[1].Message, testProbeWeb)
	assert.Contains(t, issues[1].Message, "sleep 5")
	assert.Contains(t, issues[1].Message, "timed out")
	assert.Equal(t, fixShowErrors, issues[1].Fix)

	assert.Contains(t, logs.String(), testCodeAttrPrefix+codeDoctorBGPHealthcheckHookFailed)
}

// TestDoctorHealthcheckWatchdogFailed proves AC-53: when healthcheck cannot
// drive bgp-watchdog (dispatch error or non-done status), it logs with
// codeDoctorBGPHealthcheckWatchdogFailed and raises a transient error event
// stating the state change did not reach the route.
//
// VALIDATES: AC-53 dispatch failure and unexpected status reporting.
// PREVENTS: silent loss of route announce/withdraw transitions when bgp-watchdog fails.
func TestDoctorHealthcheckWatchdogFailed(t *testing.T) {
	logs := captureHealthcheckLogs(t)
	pub, q := startTestIssueQueue(t)

	mgr := newTestManager()
	mgr.issues = q

	// Case 1: dispatch returns error.
	mgr.dispatchFn = func(_ context.Context, _ string, _ []string, _ string) (string, json.RawMessage, error) {
		return "", nil, errors.New("plugin bgp-watchdog not connected")
	}
	dns := &runningProbe{config: ProbeConfig{Name: testProbeDNS}}
	web := &runningProbe{config: ProbeConfig{Name: testProbeWeb}}
	mgr.dispatchCommand(context.Background(), dns, "request bgp watchdog announce", []string{testGroupDNS})

	// Case 2: dispatch returns non-done status.
	mgr.dispatchFn = func(_ context.Context, _ string, _ []string, _ string) (string, json.RawMessage, error) {
		return statusError, nil, nil
	}
	mgr.dispatchCommand(context.Background(), web, "request bgp watchdog withdraw", []string{"hc-web"})

	// Case 3: dispatch succeeds -- no additional event.
	mgr.dispatchFn = func(_ context.Context, _ string, _ []string, _ string) (string, json.RawMessage, error) {
		return statusDone, nil, nil
	}
	// A fresh probe: dns has reported its failure, so a wrong report for it
	// would be held back and this case could not fail.
	fresh := &runningProbe{config: ProbeConfig{Name: testProbeDNS}}
	mgr.dispatchCommand(context.Background(), fresh, "request bgp watchdog announce", []string{testGroupDNS})

	q.Flush()

	issues := pub.issues()
	require.Len(t, issues, 2)

	assert.Equal(t, rpc.ReportError, issues[0].Severity)
	assert.Equal(t, codeDoctorBGPHealthcheckWatchdogFailed, issues[0].Code)
	assert.Equal(t, testProbeDNS, issues[0].Subject)
	assert.Contains(t, issues[0].Message, "did not reach the route")
	assert.Contains(t, issues[0].Message, "not connected")
	assert.Equal(t, fixShowDoctor, issues[0].Fix)

	assert.Equal(t, rpc.ReportError, issues[1].Severity)
	assert.Equal(t, codeDoctorBGPHealthcheckWatchdogFailed, issues[1].Code)
	assert.Equal(t, testProbeWeb, issues[1].Subject)
	assert.Contains(t, issues[1].Message, "did not reach the route")
	assert.Contains(t, issues[1].Message, statusError)
	assert.Equal(t, fixShowDoctor, issues[1].Fix)

	assert.Contains(t, logs.String(), testCodeAttrPrefix+codeDoctorBGPHealthcheckWatchdogFailed)
}

// TestDoctorHealthcheckGroupUnused proves AC-54: the post-config doctor check
// reports a warning for any probe whose group matches no watchdog pool on any
// BGP peer, and stays silent when a standalone or grouped peer configures it.
//
// VALIDATES: AC-54 post-config group-unused check on both subtree and config.Tree inputs.
// PREVENTS: probes driving nonexistent watchdog pools without operator warning.
func TestDoctorHealthcheckGroupUnused(t *testing.T) {
	// Empty/nil context returns nothing.
	assert.Empty(t, checkHealthcheckGroupsConfig(registry.DoctorCheckContext{}))

	// Valid config where peer configures hc-dns: clean.
	validConf := `
bgp {
	healthcheck {
		probe dns {
			command "true"
			group hc-dns
		}
	}
	peer peer1 {
		connection {
			remote { ip 10.0.0.1 }
			local { ip 10.0.0.2 }
		}
		session {
			asn { local 65000; remote 65001; }
			router-id 1.2.3.4;
		}
		update {
			attribute { origin igp; next-hop 1.2.3.4; }
			nlri { ipv4/unicast add 10.0.0.0/24; }
			watchdog { name hc-dns; withdraw true; }
		}
	}
}
`
	validTree, err := config.ParseTreeWithYANG(validConf, nil)
	require.NoError(t, err)
	assert.Empty(t, checkHealthcheckGroupsConfig(registry.DoctorCheckContext{Tree: validTree}))

	// Unused group config: probe targets hc-orphan, peer configures hc-dns.
	unusedConf := `
bgp {
	healthcheck {
		probe dns {
			command "true"
			group hc-orphan
		}
	}
	peer peer1 {
		connection {
			remote { ip 10.0.0.1 }
			local { ip 10.0.0.2 }
		}
		session {
			asn { local 65000; remote 65001; }
			router-id 1.2.3.4;
		}
		update {
			attribute { origin igp; next-hop 1.2.3.4; }
			nlri { ipv4/unicast add 10.0.0.0/24; }
			watchdog { name hc-dns; withdraw true; }
		}
	}
}
`
	unusedTree, err := config.ParseTreeWithYANG(unusedConf, nil)
	require.NoError(t, err)

	findings := checkHealthcheckGroupsConfig(registry.DoctorCheckContext{Tree: unusedTree})
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPHealthcheckGroupUnused, findings[0].Code)
	assert.Equal(t, string(diagnostic.SeverityWarning), findings[0].Severity)
	assert.Contains(t, findings[0].Message, testProbeDNS)
	assert.Contains(t, findings[0].Message, testGroupUnused)
	assert.Contains(t, findings[0].Message, "zero peers")
	assert.Equal(t, fixSetHealthcheckGroupPrefix+testProbeDNS+fixSetHealthcheckGroupSuffix, findings[0].Fix)

	// Group with a watchdog pool but zero peers still counts as unused,
	// whereas a grouped peer inheriting the group's watchdog pool satisfies it.
	subtreeEmptyGroup := map[string]any{
		"healthcheck": map[string]any{
			"probe": map[string]any{
				testProbeDNS: map[string]any{"command": "true", "group": testGroupDNS},
			},
		},
		"group": map[string]any{
			"empty": map[string]any{
				"update": map[string]any{
					"default": map[string]any{
						"watchdog": map[string]any{"name": testGroupDNS},
					},
				},
			},
		},
	}
	require.Len(t, healthcheckUnusedGroupFindings(subtreeEmptyGroup), 1)

	subtreeGroupedPeer := map[string]any{
		"healthcheck": map[string]any{
			"probe": map[string]any{
				testProbeDNS: map[string]any{"command": "true", "group": testGroupDNS},
			},
		},
		"group": map[string]any{
			"edge": map[string]any{
				"update": map[string]any{
					"default": map[string]any{
						"watchdog": map[string]any{"name": testGroupDNS},
					},
				},
				"peer": map[string]any{
					"p1": map[string]any{
						"connection": map[string]any{"remote": map[string]any{"ip": testPeerIP1}},
					},
				},
			},
		},
	}
	assert.Empty(t, healthcheckUnusedGroupFindings(subtreeGroupedPeer))
}

// TestDoctorHealthcheckIPUnapplied proves AC-55: service IPs that fail to add
// or fail to remove are logged under codeDoctorBGPHealthcheckIPUnapplied and
// reported by the runtime doctor check until recovered.
//
// VALIDATES: AC-55 runtime IP tracking, failure reporting, and recovery clearing.
// PREVENTS: silent VIP drift between healthcheck state and host interface addresses.
func TestDoctorHealthcheckIPUnapplied(t *testing.T) {
	logs := captureHealthcheckLogs(t)

	ipMgr := &failingIPManager{
		addErrs: map[string]error{
			testVIP2: errors.New("permission denied"),
		},
		removeErrs: map[string]error{},
	}
	ipt := newIPTracker(ipMgr, testIfaceLo, []string{testVIP1, testVIP2})
	ipt.addAll()

	mgr := newTestManager()
	rp := &runningProbe{
		config: ProbeConfig{
			Name:        testProbeDNS,
			Group:       testGroupDNS,
			IPInterface: testIfaceLo,
			IPDynamic:   true,
			IPs:         []string{testVIP1, testVIP2},
		},
	}
	rp.fsmState.Store(int32(StateUp))
	rp.setIPTracker(ipt)

	mgr.mu.Lock()
	mgr.probes[rp.config.Name] = rp
	mgr.mu.Unlock()

	// Missing VIP2 must be reported, VIP1 (added) must not.
	findings, err := mgr.doctorCheck(healthcheckRuntimeDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPHealthcheckIPUnapplied, findings[0].Code)
	assert.Equal(t, string(diagnostic.SeverityWarning), findings[0].Severity)
	assert.Contains(t, findings[0].Message, testVIP2)
	assert.Contains(t, findings[0].Message, testIfaceLo)
	assert.Contains(t, findings[0].Message, "not added")
	assert.Contains(t, findings[0].Message, "permission denied")
	assert.Equal(t, "ze show interface | limit name "+testIfaceLo+" | extensive", findings[0].Fix)
	assert.Contains(t, logs.String(), testCodeAttrPrefix+codeDoctorBGPHealthcheckIPUnapplied)

	// Recovery on add retry clears the finding.
	ipMgr.mu.Lock()
	delete(ipMgr.addErrs, testVIP2)
	ipMgr.mu.Unlock()
	ipt.addAll()

	clean, err := mgr.doctorCheck(healthcheckRuntimeDoctorName)
	require.NoError(t, err)
	assert.Empty(t, clean)

	// Failed remove on dynamic DOWN reports unremoved VIP1.
	ipMgr.mu.Lock()
	ipMgr.removeErrs[testVIP1] = errors.New("device busy")
	ipMgr.mu.Unlock()
	ipt.removeAll()

	unremoved, err := mgr.doctorCheck(healthcheckRuntimeDoctorName)
	require.NoError(t, err)
	require.Len(t, unremoved, 1)
	assert.Equal(t, codeDoctorBGPHealthcheckIPUnapplied, unremoved[0].Code)
	assert.Contains(t, unremoved[0].Message, testVIP1)
	assert.Contains(t, unremoved[0].Message, testIfaceLo)
	assert.Contains(t, unremoved[0].Message, "not removed")
	assert.Contains(t, unremoved[0].Message, "device busy")

	// Recovery on remove retry clears the finding.
	ipMgr.mu.Lock()
	delete(ipMgr.removeErrs, testVIP1)
	ipMgr.mu.Unlock()
	ipt.removeAll()

	recovered, err := mgr.doctorCheck(healthcheckRuntimeDoctorName)
	require.NoError(t, err)
	assert.Empty(t, recovered)
}
