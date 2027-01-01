// Design: docs/architecture/fleet-interface.md -- tests for the hub-backed ActivityPart
// Related: source.go -- implements fleetui.ActivityPart

package activity

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/core/opererr"
)

type rawTestDoc struct {
	plugin.DataMarker
	v any
}

func (d rawTestDoc) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.v)
}

func testJSONResponse(v any) *plugin.Response {
	return plugin.NewResponse(plugin.StatusDone, rawTestDoc{v: v})
}

type stubViewer struct {
	identity plugin.CallerIdentity
	dispatch func(ctx context.Context, line string) (*plugin.Response, error)
}

func (s *stubViewer) Identity() plugin.CallerIdentity { return s.identity }

func (s *stubViewer) Dispatch(ctx context.Context, line string) (*plugin.Response, error) {
	return s.dispatch(ctx, line)
}

type localOnlyAuthz struct {
	allowCancel bool
	allowRetry  bool
	authorizeFn func(username, remoteAddr, command string, isReadOnly bool) bool
}

func (a *localOnlyAuthz) Authorize(username, remoteAddr, command string, isReadOnly bool) bool {
	if a.authorizeFn != nil {
		return a.authorizeFn(username, remoteAddr, command, isReadOnly)
	}
	return false
}

func (a *localOnlyAuthz) AuthorizeLocalScope(_, cmd string, args []string, _ bool) bool {
	full := strings.Join(append([]string{cmd}, args...), " ")
	if strings.Contains(full, " cancel") {
		return a.allowCancel
	}
	if strings.Contains(full, " retry") {
		return a.allowRetry
	}
	return false
}

var _ aaa.LocalScopeAuthorizer = (*localOnlyAuthz)(nil)

func TestPartsRefuseARequestWithoutAViewer(t *testing.T) {
	t.Parallel()

	part := New()
	ctx := context.Background()

	_, err := part.Alarms(ctx, "")
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)

	_, err = part.AlarmHistory(ctx, "edge-01")
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)

	_, err = part.Tasks(ctx)
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)

	_, err = part.Task(ctx, "task-1", "")
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)

	_, err = part.CanCancelTask(ctx)
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)

	_, err = part.CancelTask(ctx, "task-1")
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)

	_, err = part.CanRetryTask(ctx)
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)

	_, err = part.RetryTask(ctx, "task-1")
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)

	_, err = part.DiagnosticTools(ctx)
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)

	_, err = part.RunDiagnostic(ctx, "system-version", []string{"edge-01"})
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)
}

func TestActivityPartSaysWhatIsMissing(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)

	t.Run("degraded alarms, history with unknown hidden state, and truncated tasks", func(t *testing.T) {
		t.Parallel()
		viewer := &stubViewer{
			dispatch: func(_ context.Context, line string) (*plugin.Response, error) {
				switch {
				case line == alarmsCommand:
					return testJSONResponse(map[string]any{
						"alarms":          []any{},
						"total":           0,
						"counts":          map[string]any{"visible": 0, "hidden": 0},
						"has-more":        false,
						"degraded":        true,
						"degraded-reason": "alarm shard write failed",
					}), nil
				case strings.HasPrefix(line, alarmHistoryCommand):
					return testJSONResponse(map[string]any{
						"device": "edge-01",
						"events": []any{
							map[string]any{
								"kind":           "component-down",
								"severity":       "critical",
								"summary":        "bgp down",
								"opened":         now.Add(-time.Hour),
								"cleared":        true,
								"cleared-at":     now.Add(-10 * time.Minute),
								"hidden":         false,
								"hidden-unknown": true,
							},
						},
						"retained-since":  now.Add(-7 * 24 * time.Hour),
						"truncated":       true,
						"degraded":        true,
						"degraded-reason": "history read degraded",
					}), nil
				case line == tasksCommand:
					return testJSONResponse(map[string]any{
						"total":           1,
						"running":         1,
						"counts":          map[string]any{"running": 1},
						"truncated":       true,
						"degraded":        true,
						"degraded-reason": "task page corrupt",
						"tasks": []any{
							map[string]any{
								"id":         "task-1",
								"kind":       "config-push",
								"kind-label": "Configuration push",
								"state":      "running",
								"actor":      "alice",
								"devices":    []string{"edge-01"},
								"counts":     map[string]any{"running": 1},
								"started-at": now.Format(time.RFC3339Nano),
							},
						},
					}), nil
				default:
					return nil, errors.New("unexpected command: " + line)
				}
			},
		}

		alarms, err := alarmsFor(t.Context(), viewer, "")
		require.NoError(t, err)
		assert.True(t, alarms.Degraded)
		assert.Equal(t, "alarm shard write failed", alarms.DegradedReason)

		hist, err := alarmHistoryFor(t.Context(), viewer, "edge-01")
		require.NoError(t, err)
		assert.True(t, hist.Truncated)
		assert.True(t, hist.Degraded)
		assert.Equal(t, "history read degraded", hist.DegradedReason)
		require.Len(t, hist.Events, 1)
		assert.Equal(t, fleetui.AlarmHiddenUnknown, hist.Events[0].Hidden)

		tasks, err := tasksFor(t.Context(), viewer)
		require.NoError(t, err)
		assert.True(t, tasks.Truncated)
		assert.True(t, tasks.Degraded)
		assert.Equal(t, "task page corrupt", tasks.DegradedReason)
		require.Len(t, tasks.Tasks, 1)
		assert.Equal(t, "Configuration push", tasks.Tasks[0].KindWords)
	})

	t.Run("expired snapshot restarts cleanly and multi-page over 1024 alarms enriches causes", func(t *testing.T) {
		t.Parallel()
		attempt := 0
		partAdapter := &viewerActivityAdapter{}

		page1Rows := make([]alarmRowWire, 0, fleetui.AlarmsMax)
		page1Rows = append(page1Rows, alarmRowWire{
			ID:       "alm-cause",
			Kind:     "device-offline",
			Severity: "critical",
			Device:   "edge-0000",
			Summary:  "Device offline",
			Since:    now.Add(-time.Hour),
		})
		for i := 1; i < fleetui.AlarmsMax; i++ {
			page1Rows = append(page1Rows, alarmRowWire{
				ID:       "alm-" + jsonNumber(i),
				Kind:     "component-degraded",
				Severity: "warning",
				Device:   "edge-device",
				Summary:  "Interface degraded",
				Since:    now,
			})
		}
		page2Rows := make([]alarmRowWire, 0, 176)
		page2Rows = append(page2Rows, alarmRowWire{
			ID:           "alm-hidden",
			Kind:         "component-down",
			Severity:     "critical",
			Device:       "edge-0000",
			Summary:      "bgp is down",
			Since:        now.Add(-30 * time.Minute),
			HiddenBehind: "alm-cause",
		})
		for i := 1; i < 176; i++ {
			page2Rows = append(page2Rows, alarmRowWire{
				ID:       "alm-p2-" + jsonNumber(i),
				Kind:     "resource-high",
				Severity: "warning",
				Device:   "edge-device",
				Summary:  "CPU high",
				Since:    now,
			})
		}

		partAdapter.alarms = func(cursor string) (fleetui.AlarmPage, error) {
			return alarmsFor(t.Context(), &stubViewer{
				dispatch: func(_ context.Context, line string) (*plugin.Response, error) {
					if cursor == "" {
						attempt++
						return testJSONResponse(map[string]any{
							"alarms":   page1Rows,
							"total":    1200,
							"counts":   map[string]any{"visible": 1199, "hidden": 1},
							"has-more": true,
							"cursor":   "p2",
						}), nil
					}
					if attempt == 1 {
						return plugin.OperatorErrorResponse(opererr.New(
							"alarm continuation snapshot has expired or is no longer cached",
							"expired",
							"restart",
						)), nil
					}
					return testJSONResponse(map[string]any{
						"alarms":   page2Rows,
						"total":    1200,
						"counts":   map[string]any{"visible": 1199, "hidden": 1},
						"has-more": false,
					}), nil
				},
			}, cursor)
		}

		all, err := fleetui.ReadAllAlarms(t.Context(), partAdapter)
		require.NoError(t, err)
		assert.Equal(t, 2, attempt)
		assert.Len(t, all.Alarms, 1200)
		assert.Equal(t, 1200, all.Total)
		assert.Equal(t, 1199, all.Shown)
		assert.Equal(t, 1, all.Hidden)

		lastHidden := all.Alarms[fleetui.AlarmsMax]
		assert.Equal(t, "alm-cause", lastHidden.HiddenBehindID)
		assert.Equal(t, "device-offline", lastHidden.HiddenBehindKind)
		assert.Equal(t, "Device offline", lastHidden.HiddenBehindSummary)
	})

	t.Run("unknown task wraps ErrObjectUnknown and local controls never call Authorize", func(t *testing.T) {
		t.Parallel()
		viewer := &stubViewer{
			dispatch: func(_ context.Context, _ string) (*plugin.Response, error) {
				return plugin.OperatorErrorResponse(opererr.New(
					"unknown fleet task task-999",
					"missing",
					"show fleet task",
				)), nil
			},
		}
		_, err := taskFor(t.Context(), viewer, "task-999", "")
		require.ErrorIs(t, err, fleetui.ErrObjectUnknown)

		remoteCalled := false
		authz := &localOnlyAuthz{
			allowCancel: true,
			allowRetry:  false,
			authorizeFn: func(_, _, _ string, _ bool) bool {
				remoteCalled = true
				return true
			},
		}
		id := plugin.CallerIdentity{Username: "alice", Authorizer: authz}
		assert.True(t, mayRunTaskAction(id, "fleet", "task", "id", "task-1", "cancel"))
		assert.False(t, mayRunTaskAction(id, "fleet", "task", "id", "task-1", "retry"))
		assert.False(t, remoteCalled)
	})

	t.Run("diagnostic tools walk schema and filter locally and RunDiagnostic decodes tool run doc", func(t *testing.T) {
		t.Parallel()

		root := config.NewSchema()
		sys := &config.ContainerNode{
			Related: []*config.RelatedTool{
				{ID: "system-version", Label: "Version", Command: "show version", Class: config.RelatedClassInspect},
				{ID: "system-health", Label: "Health", Command: "show system health", Class: config.RelatedClassDiagnose},
				{ID: "entity-only", Label: "Entity", Command: "show peer ${name}", Class: config.RelatedClassInspect},
				{ID: "non-diag", Label: "Configure", Command: "set x", Class: config.RelatedClassDanger},
				{ID: "conflict-id", Label: "One", Command: "show one", Class: config.RelatedClassInspect},
			},
		}
		dup := &config.ContainerNode{
			Related: []*config.RelatedTool{
				{ID: "conflict-id", Label: "Two", Command: "show two", Class: config.RelatedClassInspect},
				{ID: "system-version", Label: "Version", Command: "show version", Class: config.RelatedClassInspect},
			},
		}
		root.Define("system", sys)
		root.Define("routing", dup)

		remoteCalled := false
		authz := &localOnlyAuthz{
			authorizeFn: func(_, _, _ string, _ bool) bool {
				remoteCalled = true
				return true
			},
		}
		// Allow only system-health locally.
		toolAuthz := &toolAllowAuthz{allowed: map[string]bool{"system-health": true}, fallback: authz}
		tools := diagnosticToolsFromSchema(root, plugin.CallerIdentity{Username: "alice", Authorizer: toolAuthz})
		require.Len(t, tools, 1)
		assert.Equal(t, "system-health", tools[0].ID)
		assert.Equal(t, "show system health", tools[0].Command)
		assert.False(t, remoteCalled)

		var seenLines []string
		viewer := &stubViewer{
			dispatch: func(_ context.Context, line string) (*plugin.Response, error) {
				seenLines = append(seenLines, line)
				if strings.HasPrefix(line, "request fleet tool ") {
					return testJSONResponse(map[string]any{
						"id":      "T-run-1",
						"tool":    "system-version",
						"command": "show version",
						"state":   "running",
						"targets": 2,
						"devices": []string{"cpe-01", "cpe-02"},
					}), nil
				}
				return testJSONResponse(map[string]any{
					"id":         "T-run-1",
					"kind":       "diagnostic",
					"kind-label": "Run diagnostic",
					"state":      "running",
					"actor":      "alice",
					"node":       "show version",
					"can-cancel": true,
					"devices":    []string{"cpe-01", "cpe-02"},
					"counts":     map[string]any{"waiting": 2},
					"results":    []any{},
				}), nil
			},
		}
		task, err := runDiagnosticFor(t.Context(), viewer, "system-version", []string{"cpe-01", "cpe-02"})
		require.NoError(t, err)
		assert.Equal(t, "T-run-1", task.ID)
		assert.Equal(t, fleetui.TaskStateRunning, task.State)
		assert.True(t, task.CanCancel)
		assert.Equal(t, []string{"cpe-01", "cpe-02"}, task.Devices)
		assert.Equal(t, []string{
			`request fleet tool id system-version run "cpe-01 cpe-02"`,
			`show fleet task | limit id T-run-1`,
		}, seenLines)
	})
}

type toolAllowAuthz struct {
	allowed  map[string]bool
	fallback *localOnlyAuthz
}

func (a *toolAllowAuthz) Authorize(username, remoteAddr, command string, isReadOnly bool) bool {
	return a.fallback.Authorize(username, remoteAddr, command, isReadOnly)
}

func (a *toolAllowAuthz) AuthorizeLocalScope(_, cmd string, args []string, _ bool) bool {
	if cmd == "request" && len(args) >= 5 && args[0] == "fleet" && args[1] == "tool" && args[2] == "id" && args[4] == "run" {
		return a.allowed[args[3]]
	}
	return false
}

func jsonNumber(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

type viewerActivityAdapter struct {
	fleetui.ActivityPart
	alarms func(cursor string) (fleetui.AlarmPage, error)
}

func (a *viewerActivityAdapter) Alarms(_ context.Context, cursor string) (fleetui.AlarmPage, error) {
	return a.alarms(cursor)
}
