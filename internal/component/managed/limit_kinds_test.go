package managed

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

// dispatchRefused dispatches line and answers the refusal text, requiring that
// the dispatcher refused it with an operator error: a line the dispatcher
// judges (a leftover word, a value its key's kind refuses) is refused before
// any handler runs, as an error and an error response together.
func dispatchRefused(t *testing.T, server *pluginserver.Server, ctx *plugindispatch.CommandContext, line string) string {
	t.Helper()
	resp, err := server.Dispatcher().Dispatch(ctx, line)
	require.Error(t, err, line)
	_, operator := errors.AsType[*opererr.Error](err)
	require.True(t, operator, "%s: %v is not an operator error", line, err)
	require.NotNil(t, resp, line)
	require.Equal(t, plugin.StatusError, resp.Status, line)
	return resp.Error
}

const (
	// deniedFleetDevice is the device the hub holds that each fixture's
	// restricted caller may not see.
	deniedFleetDevice = "core-01"
	// absentFleetDevice is a device no fixture's hub holds.
	absentFleetDevice = "nonexistent"
)

// requireSameUnknownDeviceRefusal dispatches head followed by a device the
// caller may not see (deniedFleetDevice) and by a device the hub does not hold
// (absentFleetDevice), and requires both refused as an unknown device in the
// same words but for the name, so the refusal tells nobody that the hidden
// device exists, and neither answers no rows.
func requireSameUnknownDeviceRefusal(t *testing.T, server *pluginserver.Server, ctx *plugindispatch.CommandContext, head string) {
	t.Helper()
	deniedResp, err := server.Dispatcher().Dispatch(ctx, head+" "+deniedFleetDevice)
	require.NoError(t, err, head)
	absentResp, err := server.Dispatcher().Dispatch(ctx, head+" "+absentFleetDevice)
	require.NoError(t, err, head)
	require.Equal(t, plugin.StatusError, deniedResp.Status, "%s %s: %s", head, deniedFleetDevice, deniedResp.Error)
	require.Equal(t, plugin.StatusError, absentResp.Status, "%s %s: %s", head, absentFleetDevice, absentResp.Error)
	assert.Contains(t, deniedResp.Error, ": unknown device", head)
	assert.Contains(t, absentResp.Error, ": unknown device", head)
	assert.Contains(t, absentResp.Error, fleetDevicesPath, head)
	assert.Equal(t,
		strings.ReplaceAll(absentResp.Error, absentFleetDevice, "<device>"),
		strings.ReplaceAll(deniedResp.Error, deniedFleetDevice, "<device>"),
		"a hidden device and an absent one must be refused in the same words")
}

// TestFleetDefaultSelectorRewritesOneWord verifies that one word typed after a
// fleet command that declares `| limit` keys is read as the value of its
// default selector, in the pipe form its handler reads.
//
// VALIDATES: AC-9 default selectors of the managed census rows (spec lines
// 793, 800, 818-821).
// PREVENTS: a fleet handler reading or refusing a positional word itself.
func TestFleetDefaultSelectorRewritesOneWord(t *testing.T) {
	for _, tc := range []struct{ typed, want string }{
		{fleetDevicesPath + " site=lon", fleetDevicesPath + " | limit label site=lon"},
		{fleetDevicePath + " edge-01", fleetDevicePath + " | limit name edge-01"},
		{fleetDeviceInventoryPath + " edge-01", fleetDeviceInventoryPath + " | limit name edge-01"},
		{fleetDeviceHealthPath + " edge-01", fleetDeviceHealthPath + " | limit name edge-01"},
		{pathDivergenceShow + " edge-01", pathDivergenceShow + " | limit name edge-01"},
		{fleetSampleLatestPath + " edge-01", fleetSampleLatestPath + " | limit device edge-01"},
		{fleetSampleSeriesPath + " edge-01", fleetSampleSeriesPath + " | limit device edge-01"},
		{fleetAuditPath + " edge-01", fleetAuditPath + " | limit device edge-01"},
		{fleetAlarmPath + " edge-01", fleetAlarmPath + " | limit device edge-01"},
		{fleetAlarmHistoryPath + " edge-01", fleetAlarmHistoryPath + " | limit name edge-01"},
	} {
		line, err := command.CanonicalLine(tc.typed)
		require.NoError(t, err, tc.typed)
		assert.Equal(t, tc.want, line, tc.typed)
	}

	// Two words are refused, with the | limit fix of the default key.
	_, err := command.CanonicalLine(fleetDevicePath + " name edge-01")
	refusal, operator := errors.AsType[*opererr.Error](err)
	require.True(t, operator, "two words after %s must be refused: %v", fleetDevicePath, err)
	assert.Contains(t, refusal.Problem(), "does not take")
	assert.Equal(t, fleetDevicePath+" | limit name name1", refusal.Fix(), "the fix pastes the name kind's example (KindExample)")
}

// TestFleetLimitKindsRefuseWhatHandlersRefused verifies that each fleet
// `| limit` key's value kind refuses, before the command runs, the values its
// handler refused, worded from the kind.
//
// VALIDATES: AC-11 and AC-13 for the managed keys.
// PREVENTS: a refused value reaching a fleet handler, or answering no rows.
func TestFleetLimitKindsRefuseWhatHandlersRefused(t *testing.T) {
	for _, tc := range []struct{ line, problem, fix string }{
		{fleetSampleLatestPath + " | limit figure bogus-metric", "unknown fleet sample figure bogus-metric", fleetSampleLatestPath + " | limit figure cpu-used"},
		{fleetSampleLatestPath + " | limit rank 5", "unknown fleet sample figure 5", fleetSampleLatestPath + " | limit rank cpu-used"},
		{fleetSampleLatestPath + " | limit label missing-equals", "invalid fleet label in | limit label", fleetSampleLatestPath + " | limit label region=west"},
		{fleetDevicesPath + " | limit label =west", "invalid fleet label in | limit label", fleetDevicesPath + " | limit label region=west"},
		{fleetSampleSeriesPath + " | limit declared yes", "unknown boolean value yes", fleetSampleSeriesPath + " | limit declared true"},
		{fleetSampleSeriesPath + " | limit until 2026-11-24T02:00:00+02:00", "invalid UTC timestamp in | limit until", fleetSampleSeriesPath + " | limit until 2026-11-24T00:00:00Z"},
		{fleetAuditPath + " | limit since yesterday", "invalid RFC 3339 timestamp in | limit since", fleetAuditPath + " | limit since 2026-11-28T00:00:00Z"},
		{fleetAuditPath + " | limit type config", "invalid fleet audit event type in | limit type", fleetAuditPath + " | limit type config.fetch"},
		{fleetAlarmPath + " | limit severity CRITICAL", "unknown alarm severity CRITICAL", fleetAlarmPath + " | limit severity critical"},
		{fleetAlarmPath + " | limit kind bogus", "unknown alarm kind bogus", fleetAlarmPath + " | limit kind device-offline"},
		{fleetAlarmPath + " | limit hidden yes", "unknown boolean value yes", fleetAlarmPath + " | limit hidden true"},
	} {
		_, err := command.CanonicalLine(tc.line)
		refusal, operator := errors.AsType[*opererr.Error](err)
		require.True(t, operator, "%s must be refused by its key's kind: %v", tc.line, err)
		assert.Equal(t, tc.problem, refusal.Problem(), tc.line)
		assert.Equal(t, tc.fix, refusal.Fix(), tc.line)
	}

	// An audit bound at another offset is accepted and read in UTC.
	line, err := command.CanonicalLine(fleetAuditPath + " | limit since 2026-11-28T02:00:00+02:00")
	require.NoError(t, err)
	assert.Contains(t, line, "| limit since 2026-11-28T00:00:00Z")
}

// TestFleetValueKindChecksMatchHandlers pins each fleet value kind's check to
// the values its handler accepted and refused before the dispatcher judged
// them (tmp AC-13 rows of the managed scope, read from the handlers).
//
// VALIDATES: AC-13: a kind accepts exactly what its handler accepted.
// PREVENTS: a kind widening or narrowing what a fleet key took.
func TestFleetValueKindChecksMatchHandlers(t *testing.T) {
	for _, tc := range []struct {
		check    command.ValueCheck
		accepted []string
		refused  []string
	}{
		{checkPageToken, []string{"aaa", "bad!!!", "eyJ0eXBlIjoib3BlbiJ9"}, []string{"", "a b"}},
		{checkSampleTime, []string{"2026-11-24T00:00:00Z", "2026-11-24T00:00:00.5+00:00"}, []string{"not-a-time", "2026-11-24T02:00:00+02:00"}},
		{checkFleetAuditTime, []string{"2026-11-28T00:00:00Z", "2026-11-28T02:00:00+02:00"}, []string{"yesterday", "2026-11-28"}},
		{checkAuditType, []string{"config.fetch", "x.y-z"}, []string{"config", "Config.Fetch", ".fetch"}},
		{checkAlarmKind, []string{managedhub.AlarmKindDeviceOffline}, []string{"bogus"}},
		{checkAlarmSeverity, []string{"critical", "warning", "informational"}, []string{"CRITICAL", "bogus"}},
		{checkSampleFigure, []string{"cpu-used"}, []string{"bogus-metric", "5"}},
		{checkFleetLabel, []string{"site=lon", "a=b=c"}, []string{"missing-equals", "=west", "site="}},
	} {
		for _, value := range tc.accepted {
			_, verdict, _ := tc.check(value)
			assert.Equal(t, command.ValueAccepted, verdict, "accepted before: %q", value)
		}
		for _, value := range tc.refused {
			_, verdict, _ := tc.check(value)
			assert.NotEqual(t, command.ValueAccepted, verdict, "refused before: %q", value)
		}
	}
}
