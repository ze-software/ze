// Design: docs/architecture/api/process-protocol.md -- OPEN policy survives its plugin (AC-11, D-A, A-5)
// Related: restart.go -- openPolicyOwedRecord, releaseOrKeepOpenPolicyCapabilities, clearOpenPolicyOwed
// Related: server.go -- PluginsWithPerPeerOpenPolicy
// Related: startup.go -- onCapabilities Stage 3 whole-owner replacement
// Related: startup_removal.go -- finishRemovalScope, unconfigureProcessless

package server

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	openPolicyPeerA    = "10.0.0.1"
	openPolicyPeerB    = "10.0.0.2"
	openPolicyPeerC    = "10.0.0.3"
	openPolicyRoleCode = uint8(9)
	openPolicyGRCode   = uint8(64)
	openPolicyRoleProv = "00"
	openPolicyRoleCust = "03"
	openPolicyRolePeer = "04"
	openPolicyTestWait = 10 * time.Second
	openPolicyTestPoll = 10 * time.Millisecond
)

// registerOpenPolicyTestPlugin registers an internal plugin that declares
// per-peer capabilities from capsFn, registers an OnValidateOpen callback when
// wantsValidateOpen is true, and ends generation 1 when crash closes (if non-nil).
func registerOpenPolicyTestPlugin(
	t *testing.T,
	name string,
	configRoots []string,
	wantsValidateOpen bool,
	crash <-chan struct{},
	capsFn func(generation int64) []sdk.CapabilityDecl,
) *atomic.Int64 {
	t.Helper()

	starts := &atomic.Int64{}
	require.NoError(t, registry.Register(registry.Registration{
		Name:        name,
		Description: "OPEN-policy owed-record test plugin",
		ConfigRoots: configRoots,
		CLIHandler:  func([]string) int { return 0 },
		RunEngine: func(conn net.Conn) int {
			gen := starts.Add(1)
			p := sdk.NewWithConn(name, conn)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if gen == 1 && crash != nil {
				go crashOnSignal(crash, cancel)
			}
			if capsFn != nil {
				p.DeclareCapabilitiesFrom(func([]sdk.ConfigSection) (sdk.CapabilityDeclaration, error) {
					return sdk.CapabilityDeclaration{Capabilities: capsFn(gen)}, nil
				})
			}
			if wantsValidateOpen {
				p.OnValidateOpen(func(*sdk.ValidateOpenInput) *sdk.ValidateOpenOutput {
					return &sdk.ValidateOpenOutput{Accept: true}
				})
			}
			if err := p.Run(ctx, &sdk.Registration{FailurePolicy: rpc.FailureIgnore}); err != nil {
				return 1
			}
			return 0
		},
	}))
	return starts
}

func hasInjectedRoleCap(caps []plugin.InjectedCapability, pluginName string, value byte) bool {
	for _, c := range caps {
		if c.Plugin == pluginName && c.Code == openPolicyRoleCode && len(c.Value) == 1 && c.Value[0] == value {
			return true
		}
	}
	return false
}

// TestOpenPolicyOwedAfterValidatorRetired verifies that retiring an OPEN-policy
// validator (both via rollbackReplacement/releaseStoppedProcess and via an
// ignore exit in applyFailurePolicy) keeps its per-peer capabilities injected,
// records it in openPolicyOwed, names it from PluginsWithPerPeerOpenPolicy for
// declared peers only, and reports OpenPolicyOwed in the doctor snapshot.
//
// VALIDATES: AC-11 (D-A), RFC 9234 Section 4.1 & 4.2 -- a retired OPEN-policy
// validator stays in PluginsWithPerPeerOpenPolicy and capInjector while
// configured; peers the plugin declared nothing for are not named.
// PREVENTS: fail-open OPEN acceptance and lost Role capability advertisement
// after an OPEN-policy validator exits or is retired.
func TestOpenPolicyOwedAfterValidatorRetired(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const (
		retiredName = "open-policy-retired"
		ignoredName = "open-policy-ignored"
	)

	registerOpenPolicyTestPlugin(t, retiredName, nil, true, nil, func(int64) []sdk.CapabilityDecl {
		return []sdk.CapabilityDecl{{
			Code:     openPolicyRoleCode,
			Encoding: sdk.CapEncodingHex,
			Payload:  openPolicyRoleProv,
			Peers:    []string{openPolicyPeerA},
		}}
	})
	crashIgnored := make(chan struct{})
	registerOpenPolicyTestPlugin(t, ignoredName, nil, true, crashIgnored, func(int64) []sdk.CapabilityDecl {
		return []sdk.CapabilityDecl{{
			Code:     openPolicyRoleCode,
			Encoding: sdk.CapEncodingHex,
			Payload:  openPolicyRoleCust,
			Peers:    []string{openPolicyPeerC},
		}}
	})

	s, spawner := newLifecycleStartupServer(t)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: retiredName, Internal: true, Encoder: plugin.EncodingJSON},
		{Name: ignoredName, Internal: true, Encoder: plugin.EncodingJSON},
	}))

	// Path 1: full retire through rollbackReplacement (removes slot + releases registrations).
	retiredProc := spawner.pm.Get(keytest.Default(retiredName))
	require.NotNil(t, retiredProc)
	s.rollbackReplacement(retiredProc)
	if err := spawner.pm.RecordStop(keytest.Default(retiredName), process.PluginStop{Cause: process.StopRestartFailed, Detail: "simulated retire"}); err != nil {
		t.Error(err)
	}

	assert.Nil(t, spawner.pm.Get(keytest.Default(retiredName)), "retired validator slot must be empty")
	assert.True(t, s.openPolicyOwed.owed(retiredName), "retired validator must be recorded in openPolicyOwed")
	assert.True(t, hasInjectedRoleCap(s.GetPluginCapabilitiesForSelectors(openPolicyPeerA), retiredName, 0x00),
		"per-peer Role capability must remain injected after retire (RFC 9234 S4.1)")
	assert.Equal(t, []string{retiredName}, s.PluginsWithPerPeerOpenPolicy(openPolicyPeerA),
		"PluginsWithPerPeerOpenPolicy must still name the retired validator for its peer")
	assert.Empty(t, s.PluginsWithPerPeerOpenPolicy(openPolicyPeerB),
		"peer with no declared capability must not be named by PluginsWithPerPeerOpenPolicy")

	// Path 2: ignore exit through applyFailurePolicy.
	close(crashIgnored)
	require.Eventually(t, func() bool {
		_, down := spawner.pm.StopOf(keytest.Default(ignoredName))
		return down
	}, openPolicyTestWait, openPolicyTestPoll, "ignored validator exit must record stopped")

	assert.True(t, s.openPolicyOwed.owed(ignoredName), "ignored-exit validator must be recorded in openPolicyOwed")
	assert.True(t, hasInjectedRoleCap(s.GetPluginCapabilitiesForSelectors(openPolicyPeerC), ignoredName, 0x03),
		"per-peer Role capability must remain injected after ignore exit")
	assert.Equal(t, []string{ignoredName}, s.PluginsWithPerPeerOpenPolicy(openPolicyPeerC),
		"PluginsWithPerPeerOpenPolicy must name the ignore-exited validator")

	// Doctor snapshot reports OpenPolicyOwed for both down validators.
	doctorSnap, err := s.doctorSnapshot()
	require.NoError(t, err)
	owedByName := make(map[string]bool)
	for _, st := range doctorSnap.Plugins {
		owedByName[st.Name] = st.OpenPolicyOwed
	}
	assert.True(t, owedByName[retiredName], "doctor snapshot must report OpenPolicyOwed for retired validator")
	assert.True(t, owedByName[ignoredName], "doctor snapshot must report OpenPolicyOwed for ignore-exited validator")
}

// TestOpenPolicyOwedDuringRestartWindow verifies that between releasing the old
// generation and the replacement completing its handshake (including when a
// replacement fails before Stage 1), openPolicyOwed and the kept per-peer
// capability declarations remain intact.
//
// VALIDATES: AC-11 (D-A) -- no fail-open gap exists during a restart window or
// when a replacement generation fails before declaring Stage 1/3.
// PREVENTS: a peer OPEN arriving mid-restart seeing an empty validator set or a
// failed pre-Stage-1 replacement wiping out its predecessor's kept declarations.
func TestOpenPolicyOwedDuringRestartWindow(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const name = "open-policy-restart-window"
	registerOpenPolicyTestPlugin(t, name, nil, true, nil, func(int64) []sdk.CapabilityDecl {
		return []sdk.CapabilityDecl{{
			Code:     openPolicyRoleCode,
			Encoding: sdk.CapEncodingHex,
			Payload:  openPolicyRoleProv,
			Peers:    []string{openPolicyPeerA},
		}}
	})

	s, spawner := newLifecycleStartupServer(t)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
	}))

	oldProc := spawner.pm.Get(keytest.Default(name))
	require.NotNil(t, oldProc)

	// Simulate the restart window: stop old generation and release its
	// registrations (as restartPluginProcess does after Respawn), leaving no
	// running generation in the slot yet.
	s.takeAndStopProcess(oldProc)
	require.NoError(t, oldProc.Wait(s.Context()))
	s.releasePluginRegistrations(oldProc)

	assert.True(t, s.openPolicyOwed.owed(name), "openPolicyOwed must be set during the restart window")
	assert.True(t, hasInjectedRoleCap(s.GetPluginCapabilitiesForSelectors(openPolicyPeerA), name, 0x00),
		"per-peer Role capability must remain injected during the restart window")
	assert.Equal(t, []string{name}, s.PluginsWithPerPeerOpenPolicy(openPolicyPeerA),
		"PluginsWithPerPeerOpenPolicy must name the validator during the restart window")

	// Simulate a handshaking replacement that fails before Stage 1 (empty
	// Registration, WantsValidateOpen == false) and is rolled back.
	failedReplacement := process.NewProcess(plugin.PluginConfig{Name: name, Internal: true})
	s.rollbackReplacement(failedReplacement)

	assert.True(t, s.openPolicyOwed.owed(name), "failed pre-Stage-1 replacement must preserve openPolicyOwed")
	assert.True(t, hasInjectedRoleCap(s.GetPluginCapabilitiesForSelectors(openPolicyPeerA), name, 0x00),
		"failed pre-Stage-1 replacement must preserve predecessor's kept per-peer capabilities")
	assert.Equal(t, []string{name}, s.PluginsWithPerPeerOpenPolicy(openPolicyPeerA),
		"PluginsWithPerPeerOpenPolicy must still name the validator after a failed restart")
}

// TestOpenPolicyClearedWhenValidatorRuns verifies that once a replacement
// generation reaches StageRunning, openPolicyOwed clears while
// PluginsWithPerPeerOpenPolicy continues naming the live running validator.
//
// VALIDATES: AC-11 (D-A) -- a running replacement clears openPolicyOwed and
// clears OpenPolicyOwed in the doctor snapshot without dropping OPEN policy.
// PREVENTS: stale openPolicyOwed entries lingering after a validator recovers.
func TestOpenPolicyClearedWhenValidatorRuns(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const name = "open-policy-recovers"
	crash := make(chan struct{})
	starts := registerOpenPolicyTestPlugin(t, name, nil, true, crash, func(int64) []sdk.CapabilityDecl {
		return []sdk.CapabilityDecl{{
			Code:     openPolicyRoleCode,
			Encoding: sdk.CapEncodingHex,
			Payload:  openPolicyRoleProv,
			Peers:    []string{openPolicyPeerA},
		}}
	})

	s, spawner := newLifecycleStartupServer(t)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
	}))

	// Generation 1 exits under failure-policy ignore.
	close(crash)
	require.Eventually(t, func() bool {
		_, down := spawner.pm.StopOf(keytest.Default(name))
		return down
	}, openPolicyTestWait, openPolicyTestPoll, "validator must record stopped on ignore exit")
	require.True(t, s.openPolicyOwed.owed(name), "openPolicyOwed must be set while validator is down")

	// Restart generation 2 through the real restart path.
	require.NoError(t, s.txLock.acquire(t.Context()))
	replacement, err := s.restartPluginReplacement(keytest.Default(name))
	s.txLock.release()
	require.NoError(t, err)
	require.NotNil(t, replacement)
	require.Equal(t, int64(2), starts.Load())
	require.Equal(t, plugin.StageRunning, replacement.Stage())

	assert.False(t, s.openPolicyOwed.owed(name), "openPolicyOwed must clear once generation 2 reaches StageRunning")
	assert.Equal(t, []string{name}, s.PluginsWithPerPeerOpenPolicy(openPolicyPeerA),
		"live running validator must continue to be named by PluginsWithPerPeerOpenPolicy")

	require.Eventually(t, func() bool {
		snap, snapErr := s.doctorSnapshot()
		if snapErr != nil {
			return false
		}
		for _, st := range snap.Plugins {
			if st.Name == name {
				return !st.Down && !st.OpenPolicyOwed && st.Running
			}
		}
		return false
	}, openPolicyTestWait, openPolicyTestPoll, "doctor snapshot must report running with OpenPolicyOwed cleared")
}

// TestOpenPolicyClearedWhenReloadRemovesPlugin verifies that removing a down
// OPEN-policy validator in a config reload preserves openPolicyOwed and kept
// capabilities when the reload scope is rejected, and clears both only once the
// reload scope is accepted.
//
// VALIDATES: AC-11 survivor -- finishRemovalScope / unconfigureProcessless
// clears openPolicyOwed and kept capabilities on accepted reload removal, while
// a rejected reload preserves both.
// PREVENTS: either a rejected reload dropping fail-closed OPEN protection or an
// accepted removal leaving phantom OPEN-policy refusal behind forever.
func TestOpenPolicyClearedWhenReloadRemovesPlugin(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const (
		keptName = "open-policy-reload-kept"
		valName  = "open-policy-reload-removed"
		valRoot  = "open-policy-reload-root"
	)
	registerOpenPolicyTestPlugin(t, keptName, nil, false, nil, nil)
	registerOpenPolicyTestPlugin(t, valName, []string{valRoot}, true, nil, func(int64) []sdk.CapabilityDecl {
		return []sdk.CapabilityDecl{{
			Code:     openPolicyRoleCode,
			Encoding: sdk.CapEncodingHex,
			Payload:  openPolicyRoleProv,
			Peers:    []string{openPolicyPeerA},
		}}
	})

	s, spawner := newLifecycleStartupServer(t)
	s.SetShutdownFunc(func() {})
	s.reactor = &removalRecoveryReactor{tree: map[string]any{valRoot: map[string]any{"enabled": true}}}

	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: keptName, Internal: true, Encoder: plugin.EncodingJSON},
		{Name: valName, Internal: true, Encoder: plugin.EncodingJSON},
	}))

	// Retire the validator so it is processless, configured, down, and owes OPEN policy.
	proc := spawner.pm.Get(keytest.Default(valName))
	require.NotNil(t, proc)
	s.rollbackReplacement(proc)
	if err := spawner.pm.RecordStop(keytest.Default(valName), process.PluginStop{Cause: process.StopPolicyExit, Policy: "ignore"}); err != nil {
		t.Error(err)
	}
	require.True(t, s.openPolicyOwed.owed(valName))
	require.Equal(t, []string{valName}, s.PluginsWithPerPeerOpenPolicy(openPolicyPeerA))

	// Case 1: Reload removes valRoot, then the reload scope is REJECTED.
	rejectCtx, finishReject := s.DeferReloadAcceptance(t.Context())
	require.NoError(t, s.ReloadConfig(rejectCtx, map[string]any{}))

	// While pending, owed record and kept capabilities remain intact.
	assert.True(t, s.openPolicyOwed.owed(valName), "pending reload must not clear openPolicyOwed before acceptance")
	assert.Equal(t, []string{valName}, s.PluginsWithPerPeerOpenPolicy(openPolicyPeerA))

	require.NoError(t, finishReject(false))

	// After rejection, owed record, kept capabilities, and stop record MUST survive
	// and the already-down plugin must not be silently resurrected by rollback.
	assert.Contains(t, spawner.pm.ConfiguredKeys(), keytest.Default(valName), "rejected reload must keep removed down plugin configured")
	assert.Nil(t, spawner.pm.Get(keytest.Default(valName)), "rejected reload must not silently resurrect an already-down plugin")
	_, stillDownAfterReject := spawner.pm.StopOf(keytest.Default(valName))
	assert.True(t, stillDownAfterReject, "rejected reload must preserve stop record of already-down plugin")
	assert.True(t, s.openPolicyOwed.owed(valName), "rejected reload must preserve openPolicyOwed")
	assert.True(t, hasInjectedRoleCap(s.GetPluginCapabilitiesForSelectors(openPolicyPeerA), valName, 0x00),
		"rejected reload must preserve kept per-peer capabilities")
	assert.Equal(t, []string{valName}, s.PluginsWithPerPeerOpenPolicy(openPolicyPeerA),
		"rejected reload must preserve PluginsWithPerPeerOpenPolicy")

	// Case 2: Reload removes valRoot, and the reload scope is ACCEPTED.
	acceptCtx, finishAccept := s.DeferReloadAcceptance(t.Context())
	defer finishAccept(false) //nolint:errcheck // Cleanup; accepted outcome is asserted below.
	require.NoError(t, s.ReloadConfig(acceptCtx, map[string]any{}))
	require.NoError(t, finishAccept(true))

	assert.NotContains(t, spawner.pm.ConfiguredKeys(), keytest.Default(valName), "accepted reload must unconfigure removed down plugin")
	assert.False(t, s.openPolicyOwed.owed(valName), "accepted reload must clear openPolicyOwed")
	assert.Empty(t, s.GetPluginCapabilitiesForSelectors(openPolicyPeerA),
		"accepted reload must release kept per-peer capabilities")
	assert.Empty(t, s.PluginsWithPerPeerOpenPolicy(openPolicyPeerA),
		"accepted reload must clear PluginsWithPerPeerOpenPolicy for the removed validator")
}

// TestNonValidatorCapabilitiesReleasedAtRetire verifies that a plugin declaring
// per-peer capabilities WITHOUT WantsValidateOpen (such as GR or softver) still
// releases its capabilities immediately at retire and never enters
// openPolicyOwed.
//
// VALIDATES: AC-11 survivor, AC-1 -- only OPEN-policy validators keep per-peer
// capabilities when down; non-validator capabilities are released at retire.
// PREVENTS: sessions advertising capabilities (like GR) with no backing plugin.
func TestNonValidatorCapabilitiesReleasedAtRetire(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const name = "non-validator-per-peer"
	registerOpenPolicyTestPlugin(t, name, nil, false, nil, func(int64) []sdk.CapabilityDecl {
		return []sdk.CapabilityDecl{{
			Code:     openPolicyGRCode,
			Encoding: sdk.CapEncodingHex,
			Payload:  "0078",
			Peers:    []string{openPolicyPeerA},
		}}
	})

	s, spawner := newLifecycleStartupServer(t)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
	}))

	require.NotEmpty(t, s.GetPluginCapabilitiesForSelectors(openPolicyPeerA),
		"non-validator capability must be injected while running")
	require.Empty(t, s.PluginsWithPerPeerOpenPolicy(openPolicyPeerA),
		"non-validator must never appear in PluginsWithPerPeerOpenPolicy")

	proc := spawner.pm.Get(keytest.Default(name))
	require.NotNil(t, proc)
	s.rollbackReplacement(proc)

	assert.False(t, s.openPolicyOwed.owed(name), "non-validator must never enter openPolicyOwed")
	assert.Empty(t, s.GetPluginCapabilitiesForSelectors(openPolicyPeerA),
		"non-validator per-peer capabilities must be released at retire")
}

// TestReplacementReplacesKeptOpenPolicyDeclarations verifies A-5: when an
// OPEN-policy validator restarts after its predecessor's per-peer capability
// declarations were kept in capInjector, Stage 3 replaces the owner's whole
// declaration atomically via ReplacePluginCapabilities without self-conflict,
// updates changed values, drops stale peers, and still refuses conflicts with
// other plugins while preserving the kept declarations on error.
//
// VALIDATES: A-5, AC-11 -- Stage 3 onCapabilities uses ReplacePluginCapabilities
// so a replacement generation cleanly replaces its predecessor's kept entries.
// PREVENTS: Stage 3 failing with a capability conflict against its own down
// predecessor or retaining stale peer declarations after restart.
func TestReplacementReplacesKeptOpenPolicyDeclarations(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const name = "open-policy-replace"
	crash := make(chan struct{})
	registerOpenPolicyTestPlugin(t, name, nil, true, crash, func(gen int64) []sdk.CapabilityDecl {
		if gen == 1 {
			return []sdk.CapabilityDecl{
				{
					Code:     openPolicyRoleCode,
					Encoding: sdk.CapEncodingHex,
					Payload:  openPolicyRoleProv,
					Peers:    []string{openPolicyPeerA},
				},
				{
					Code:     openPolicyRoleCode,
					Encoding: sdk.CapEncodingHex,
					Payload:  openPolicyRoleCust,
					Peers:    []string{openPolicyPeerB},
				},
			}
		}
		// Generation 2 changes peer A's role (00 -> 03), drops stale peer B,
		// and adds peer C (04). AddPluginCapabilities would fail on peer A's
		// changed value and leave stale peer B behind.
		return []sdk.CapabilityDecl{
			{
				Code:     openPolicyRoleCode,
				Encoding: sdk.CapEncodingHex,
				Payload:  openPolicyRoleCust,
				Peers:    []string{openPolicyPeerA},
			},
			{
				Code:     openPolicyRoleCode,
				Encoding: sdk.CapEncodingHex,
				Payload:  openPolicyRolePeer,
				Peers:    []string{openPolicyPeerC},
			},
		}
	})

	s, spawner := newLifecycleStartupServer(t)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
	}))

	// Generation 1 exits -> declarations for peer A (00) and peer B (03) are kept.
	close(crash)
	require.Eventually(t, func() bool {
		_, down := spawner.pm.StopOf(keytest.Default(name))
		return down
	}, openPolicyTestWait, openPolicyTestPoll)
	require.True(t, s.openPolicyOwed.owed(name))
	require.True(t, hasInjectedRoleCap(s.GetPluginCapabilitiesForSelectors(openPolicyPeerA), name, 0x00))
	require.True(t, hasInjectedRoleCap(s.GetPluginCapabilitiesForSelectors(openPolicyPeerB), name, 0x03))

	// Restart generation 2: Stage 3 must replace predecessor's declarations cleanly.
	require.NoError(t, s.txLock.acquire(t.Context()))
	replacement, err := s.restartPluginReplacement(keytest.Default(name))
	s.txLock.release()
	require.NoError(t, err, "Stage 3 must replace kept declarations without self-conflict")
	require.Equal(t, plugin.StageRunning, replacement.Stage())

	assert.False(t, s.openPolicyOwed.owed(name))
	assert.True(t, hasInjectedRoleCap(s.GetPluginCapabilitiesForSelectors(openPolicyPeerA), name, 0x03),
		"peer A must now carry generation 2's updated Role capability value")
	assert.Empty(t, s.GetPluginCapabilitiesForSelectors(openPolicyPeerB),
		"stale peer B capability from generation 1 must be dropped")
	assert.Empty(t, s.PluginsWithPerPeerOpenPolicy(openPolicyPeerB),
		"stale peer B must no longer be named by PluginsWithPerPeerOpenPolicy")
	assert.True(t, hasInjectedRoleCap(s.GetPluginCapabilitiesForSelectors(openPolicyPeerC), name, 0x04),
		"new peer C must carry generation 2's Role capability")
	assert.Equal(t, []string{name}, s.PluginsWithPerPeerOpenPolicy(openPolicyPeerC))

	// Cross-plugin conflict at Stage 3 must still be rejected without wiping kept declarations.
	require.NoError(t, s.capInjector.AddPluginCapabilities(&plugin.PluginCapabilities{
		PluginName: "other-holder",
		Capabilities: []plugin.PluginCapability{{
			Code:     openPolicyRoleCode,
			Encoding: rpc.CapEncodingHex,
			Payload:  openPolicyRoleProv,
			Peers:    []string{"10.0.0.9"},
		}},
	}))
	sink := &engineStartupSink{s: s, proc: replacement}
	conflictErr := sink.onCapabilities(&rpc.DeclareCapabilitiesInput{
		Capabilities: []rpc.CapabilityDecl{{
			Code:     openPolicyRoleCode,
			Encoding: rpc.CapEncodingHex,
			Payload:  openPolicyRoleCust,
			Peers:    []string{"10.0.0.9"},
		}},
	})
	require.Error(t, conflictErr, "Stage 3 must still reject conflicts with another plugin")
	assert.Contains(t, conflictErr.Error(), "capability conflict")
	assert.True(t, hasInjectedRoleCap(s.GetPluginCapabilitiesForSelectors(openPolicyPeerA), name, 0x03),
		"failed Stage 3 replacement must leave existing declarations untouched")
}
