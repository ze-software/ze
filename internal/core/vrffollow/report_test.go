// Design: docs/architecture/bfd.md -- waiting-listener reporting for VRF-bound management sockets
// Related: report.go -- ReportWaiting, CodeListenerInstanceDevice, CodeListenUnavailable

package vrffollow

import (
	"bytes"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

func mgmtEndpoint(t *testing.T, addr string) vrfnet.Endpoint {
	t.Helper()
	scope, err := networkinstance.NamedScope("mgmt")
	require.NoError(t, err)
	ep, err := vrfnet.NewEndpoint(scope, addr)
	require.NoError(t, err)
	return ep
}

// VALIDATES: ReportWaiting raises doctor-listener-instance-device on the report
// bus with networkinstance.MissingDeviceFix when ErrNoDevice is reported,
// switches cleanly to doctor-listen-unavailable on other bind errors, and
// clears the report-bus finding when waiting ends (cause == nil).
// PREVENTS: a missing VRF device leaving no doctor/report-bus warning, using a
// different fix text from doctor-instance-device, or leaking a stale warning
// after the device returns or the listener closes.
func TestReportWaitingMissingDeviceLifecycle(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	ep := mgmtEndpoint(t, "192.0.2.10:22")
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))
	target := WaitingReport{
		Logger:   logger,
		Source:   "ssh",
		Service:  "SSH",
		Subject:  "environment ssh server mgmt",
		Endpoint: ep,
	}

	// Missing VRF device raises doctor-listener-instance-device with the shared fix.
	ReportWaiting(target, &NoDeviceError{Endpoint: ep})
	warnings := report.Warnings()
	require.Len(t, warnings, 1)
	assert.Equal(t, "ssh", warnings[0].Source)
	assert.Equal(t, "mgmt", warnings[0].NetworkInstance)
	assert.Equal(t, CodeListenerInstanceDevice, warnings[0].Code)
	assert.Equal(t, "environment ssh server mgmt", warnings[0].Subject)
	assert.Equal(t,
		"environment ssh server mgmt: does not answer, because VRF device mgmt does not exist; a listener in a network instance is bound to the VRF device of that instance, and never answers in the main router",
		warnings[0].Message)
	assert.Equal(t, networkinstance.MissingDeviceFix(), warnings[0].Fix)
	assert.Contains(t, logBuf.String(), CodeListenerInstanceDevice)
	assert.Contains(t, logBuf.String(), networkinstance.MissingDeviceFix())

	// Transition to another bind error replaces the finding with doctor-listen-unavailable.
	logBuf.Reset()
	ReportWaiting(target, errors.New("address already in use"))
	warnings = report.Warnings()
	require.Len(t, warnings, 1)
	assert.Equal(t, CodeListenUnavailable, warnings[0].Code)
	assert.Equal(t, "ze show doctor", warnings[0].Fix)
	assert.Contains(t, warnings[0].Message, "address already in use")
	assert.Contains(t, logBuf.String(), CodeListenUnavailable)

	// Clearing (device returned and socket opened, or listener closed) removes the warning.
	logBuf.Reset()
	ReportWaiting(target, nil)
	assert.Empty(t, report.Warnings())
	assert.Contains(t, logBuf.String(), "SSH listener waits no more")
}

// VALIDATES: ReportWaiting uses "<source> <endpoint>" as the default unique
// subject when Subject is empty, and clears doctor-listener-instance-device
// directly on nil.
// PREVENTS: two listeners of the same service colliding on one report-bus key
// or leaving an orphan warning behind after Close.
func TestReportWaitingDefaultSubjectAndClear(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	ep1 := mgmtEndpoint(t, "192.0.2.10:22")
	ep2 := mgmtEndpoint(t, "192.0.2.11:22")
	w1 := WaitingReport{Source: "ssh", Service: "SSH", Endpoint: ep1}
	w2 := WaitingReport{Source: "ssh", Service: "SSH", Endpoint: ep2}

	ReportWaiting(w1, &NoDeviceError{Endpoint: ep1})
	ReportWaiting(w2, &NoDeviceError{Endpoint: ep2})
	require.Len(t, report.Warnings(), 2)

	ReportWaiting(w1, nil)
	warnings := report.Warnings()
	require.Len(t, warnings, 1)
	assert.Equal(t, "ssh "+ep2.String(), warnings[0].Subject)

	ReportWaiting(w2, nil)
	assert.Empty(t, report.Warnings())
}
