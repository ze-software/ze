package managed

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/fleet"
)

// refusedSecret stands for a secret a validation error quotes.
const refusedSecret = "quoted-configuration-secret"

// configRefusedWarnings answers the warnings the report bus holds under
// codeDoctorManagedConfigRefused.
func configRefusedWarnings() []report.Issue {
	var raised []report.Issue
	warnings := report.Warnings()
	for i := range warnings {
		if warnings[i].Code == codeDoctorManagedConfigRefused {
			raised = append(raised, warnings[i])
		}
	}
	return raised
}

// TestConfigRefusedWarningRaisesAndClears drives ValidateRawConfig with a
// configuration it refuses twice, then with one it accepts.
//
// VALIDATES: a refusal is logged under doctor-managed-config-refused with its
// cause, and held as one warning on the report bus that names the refused
// version and the command that shows the cause; the next accepted
// configuration clears it. The code is a registered event code, so the
// recent-events doctor check declares it.
// PREVENTS: a refused hub configuration only a log reader finds, the cause,
// which can quote a secret, on the report bus, and a warning that outlives the
// problem.
func TestConfigRefusedWarningRaisesAndClears(t *testing.T) {
	// Not parallel: it replaces the package's logger and resets the shared
	// report bus for the length of its run.
	lines := captureLog(t)
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	refused := []byte("refused configuration")
	h := &Handler{Validate: func(data []byte) error {
		if bytes.Equal(data, refused) {
			return errors.New("unknown keyword near " + refusedSecret)
		}
		return nil
	}}

	require.Error(t, h.ValidateRawConfig(refused))
	require.Error(t, h.ValidateRawConfig(refused))

	raised := configRefusedWarnings()
	require.Len(t, raised, 1, "two refusals must hold one warning")
	assert.Equal(t, doctorComponent, raised[0].Source)
	assert.Equal(t, configRefusedSubject, raised[0].Subject)
	assert.Equal(t, configRefusedFix, raised[0].Fix)
	assert.Contains(t, raised[0].Message, fleet.VersionHash(refused))
	assert.NotContains(t, raised[0].Message, refusedSecret, "the cause can quote a secret, so it must stay in the log")
	assert.Contains(t, lines.String(), "code="+codeDoctorManagedConfigRefused)
	assert.Contains(t, lines.String(), refusedSecret, "the device's log must carry the cause")
	assert.Contains(t, diagnostic.EventCodes(), codeDoctorManagedConfigRefused)

	require.NoError(t, h.ValidateRawConfig([]byte("accepted configuration")))
	assert.Empty(t, configRefusedWarnings(), "an accepted configuration must clear the warning")
}

// TestConfigRefusedWarningClearsOnCurrent connects a device whose hub first
// sends a configuration the device refuses, then, after a config-changed,
// answers that the hub holds the configuration the device runs.
//
// VALIDATES: the warning a refused fetch raises clears on a `current` answer,
// which validates nothing.
// PREVENTS: a warning that stays until some later push, after the hub's
// operator put back the configuration the device runs.
func TestConfigRefusedWarningClearsOnCurrent(t *testing.T) {
	// Not parallel: it resets the shared report bus for the length of its run.
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	addr, admitted := fetchHub(t)
	cfg, access, _ := fetchClient(t, addr)
	cfg.fetchTimeout = holdWait
	cfg.reportProducersFn = func() []fleet.ReportProducer { return nil }
	cfg.Handler = &Handler{Validate: func([]byte) error {
		return errors.New("unknown keyword near " + refusedSecret)
	}}
	returned := runFetchConnection(t, &cfg)
	hub := nextSession(t, admitted)

	fetch := hubRequest(t, hub)
	require.Equal(t, fleet.VerbConfigFetch, fetch.Method)
	offered := []byte(holdHubConfig)
	require.NoError(t, hub.SendResult(t.Context(), fetch.ID, fleet.ConfigFetchResponse{
		Version: fleet.VersionHash(offered),
		Config:  base64.StdEncoding.EncodeToString(offered),
	}))

	ackRequest := hubRequest(t, hub)
	require.Equal(t, fleet.VerbConfigAck, ackRequest.Method)
	var ack fleet.ConfigAck
	require.NoError(t, json.Unmarshal(ackRequest.Params, &ack))
	require.Equal(t, fleet.RejectKindVerify, ack.RejectKind)
	require.Len(t, configRefusedWarnings(), 1, "a refused fetch must raise the warning before its ack")
	require.NoError(t, hub.SendOK(t.Context(), ackRequest.ID))

	require.NoError(t, pushChanged(t, hub))
	answerFetchCurrent(t, hub)
	require.Eventually(t, func() bool {
		return len(configRefusedWarnings()) == 0
	}, holdWait, 10*time.Millisecond, "a current answer must clear the warning")

	requireStillConnected(t, returned)
	requireDeviceUnchanged(t, access)
}

// TestClientHandleConfigChanged verifies that a config-changed notification triggers fetch.
//
// VALIDATES: Notification triggers fetch (AC-3).
// PREVENTS: Client ignoring config change notifications.
func TestClientHandleConfigChanged(t *testing.T) {
	t.Parallel()

	var fetchCalled bool
	var fetchVersion string

	h := &Handler{
		OnFetch: func(version string) {
			fetchCalled = true
			fetchVersion = version
		},
	}

	h.handleConfigChanged(fleet.ConfigChanged{Version: "abcdef0123456789"})
	assert.True(t, fetchCalled, "fetch should be triggered")
	assert.Equal(t, "abcdef0123456789", fetchVersion)
}

// TestClientValidateConfigOk verifies that valid config is accepted without caching.
//
// VALIDATES: Managed handler validates only; cache is deferred until CommitOver succeeds.
// PREVENTS: Managed push mutating local config before runtime transaction succeeds.
func TestClientValidateConfigOk(t *testing.T) {
	t.Parallel()

	configData := []byte("bgp { peer 10.0.0.1 { peer-as 65001; } }")
	encoded := base64.StdEncoding.EncodeToString(configData)

	var cacheWasCalled bool

	h := &Handler{
		Validate: func(data []byte) error {
			return nil // valid
		},
		Cache: func(data []byte) error {
			cacheWasCalled = true
			return nil
		},
	}

	ack := h.ProcessConfig(fleet.ConfigFetchResponse{
		Version: fleet.VersionHash(configData),
		Config:  encoded,
	})

	assert.True(t, ack.OK, "should accept valid config")
	assert.Equal(t, fleet.VersionHash(configData), ack.Version)
	assert.Empty(t, ack.Error)
	assert.False(t, cacheWasCalled, "cache should be deferred to CommitOver")
}

// TestClientValidateConfigBad verifies that invalid config is rejected.
//
// VALIDATES: Invalid config rejected, blob unchanged (AC-8).
// PREVENTS: Broken config being cached and applied.
func TestClientValidateConfigBad(t *testing.T) {
	t.Parallel()

	configData := []byte("invalid config {{{")
	encoded := base64.StdEncoding.EncodeToString(configData)

	var cacheWasCalled bool

	h := &Handler{
		Validate: func(data []byte) error {
			return assert.AnError // validation fails
		},
		Cache: func(data []byte) error {
			cacheWasCalled = true
			return nil
		},
	}

	ack := h.ProcessConfig(fleet.ConfigFetchResponse{
		Version: "some-version-hash",
		Config:  encoded,
	})

	assert.False(t, ack.OK, "should reject invalid config")
	assert.Equal(t, "some-version-hash", ack.Version)
	assert.Equal(t, "config failed validation", ack.Error)
	assert.Equal(t, fleet.RejectKindVerify, ack.RejectKind)
	assert.NotContains(t, ack.Error, assert.AnError.Error(), "raw validation error must not leak into ConfigAck.Error")
	assert.False(t, cacheWasCalled, "cache should not be called on invalid config")
}

// TestClientValidateConfigBadBase64 verifies that bad base64 is rejected.
//
// VALIDATES: Corrupted base64 config rejected.
// PREVENTS: Panic on decode failure.
func TestClientValidateConfigBadBase64(t *testing.T) {
	t.Parallel()

	h := &Handler{
		Validate: func(data []byte) error { return nil },
		Cache:    func(data []byte) error { return nil },
	}

	ack := h.ProcessConfig(fleet.ConfigFetchResponse{
		Version: "some-version-hash",
		Config:  "not-valid-base64!!!",
	})

	assert.False(t, ack.OK)
	assert.Contains(t, ack.Error, "decode")
}

// TestClientHandleConfigChangedNilFetch verifies nil OnFetch is safe.
//
// VALIDATES: Nil callback doesn't panic.
// PREVENTS: Crash when handler not fully wired.
func TestClientHandleConfigChangedNilFetch(t *testing.T) {
	t.Parallel()

	h := &Handler{}
	require.NotPanics(t, func() {
		h.handleConfigChanged(fleet.ConfigChanged{Version: "abc"})
	})
}
